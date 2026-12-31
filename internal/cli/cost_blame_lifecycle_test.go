package cli

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
)

// recreatedDB is a stack whose database costs $10 a day on December 13 to 17 and
// from December 21 on. Update 6 deleted it on the 18th and update 7 created it
// again on the 21st.
func recreatedDB(t *testing.T) costBlameDeps {
	t.Helper()
	with := stackExportJSON(t, bucketExport(), dbExport("db", "db-1", nil, nil))
	without := stackExportJSON(t, bucketExport())
	client := &exportsClient{exports: map[int][]byte{5: with, 6: without, 7: with}}
	urn := blameURN(blameDBType, "db")
	points := steppedDays(urn, 27, 26, 10, 10)
	return costBlameDeps{
		snapshot: snapshotOf(t, with), now: blameNow(),
		daily: (&fakeDaily{
			stored: append(points[:5:5], points[8:]...), priced: &engine.CostResultWithErrors{},
		}).deps(),
		history: blameHistoryDeps{stack: devStack(), cloud: cloudListing(client,
			cloudUpdate(6, "update", "succeeded", december(18).Add(time.Hour)),
			cloudUpdate(7, "update", "succeeded", december(21).Add(time.Hour)))},
	}
}

func TestCostBlameDeletedAndCreatedAgain(t *testing.T) {
	t.Parallel()
	type cause struct {
		date, operation string
		delta           float64
	}
	down := cause{"2026-12-18", blame.OperationDelete, -10}
	up := cause{"2026-12-21", blame.OperationCreate, 10}
	for name, tc := range map[string]struct {
		raw  blame.RawQuery
		want []cause
	}{
		"all":      {blame.RawQuery{From: "2026-12-14", Direction: "all"}, []cause{up, down}},
		"increase": {blame.RawQuery{From: "2026-12-14"}, []cause{up}},
		"decrease": {blame.RawQuery{From: "2026-12-14", Direction: "decrease"}, []cause{down}},
		"deleted before the window": {
			blame.RawQuery{From: "2026-12-20", CorrelationWindow: "24h"}, []cause{up},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			report, err := executeCostBlame(t.Context(), blameQuery(t, tc.raw), recreatedDB(t))
			require.NoError(t, err)
			var got []cause
			for _, inflection := range report.Inflections {
				require.Len(t, inflection.Causes, 1)
				found := inflection.Causes[0]
				got = append(got, cause{inflection.Date, found.Operation, found.DailyDelta})
			}
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestCostBlameGapsWaitForTheShifts(t *testing.T) {
	t.Parallel()
	small := stackExportJSON(t, dbExport("db", "db-1", map[string]any{"instanceClass": "small"}, nil))
	large := stackExportJSON(t, dbExport("db", "db-1", map[string]any{"instanceClass": "large"}, nil))
	client := &exportsClient{exports: map[int][]byte{1: small, 2: large}}
	updates := []history.CloudUpdate{
		cloudUpdate(2, "update", "succeeded", december(21).Add(time.Hour)),
	}
	// More updates than one report compares, all of them near the gap only.
	for version := 3; version <= maxComparedUpdates+10; version++ {
		client.exports[version] = large
		updates = append(updates, cloudUpdate(version, "update", "succeeded",
			december(25).Add(time.Duration(version)*time.Minute)))
	}
	points := steppedDays(blameURN(blameDBType, "db"), 21, 26, 10, 40)
	report, err := executeCostBlame(t.Context(), blameQuery(t, blame.RawQuery{}), costBlameDeps{
		snapshot: snapshotOf(t, large), now: blameNow(),
		daily: (&fakeDaily{
			stored: append(points[:11:11], points[13:]...), priced: &engine.CostResultWithErrors{},
		}).deps(),
		history: blameHistoryDeps{stack: devStack(), cloud: cloudListing(client, updates...)},
	})
	require.NoError(t, err)
	require.Len(t, report.Inflections, 1)
	cause := report.Inflections[0].Causes[0]
	assert.Equal(t, blame.Direct, cause.Classification)
	assert.Equal(t, 2, cause.PrimaryUpdate.Version)
}

func TestGapDays(t *testing.T) {
	t.Parallel()
	gap := []blame.DayGap{{Before: december(14), After: december(18)}}
	every := []time.Time{december(14), december(15), december(18), december(19)}
	for name, tc := range map[string]struct {
		created string
		want    []time.Time
	}{
		"creation time unknown":     {"", every},
		"created before the gap":    {"2026-12-14T23:00:00Z", nil},
		"created again in the gap":  {"2026-12-17T23:00:00Z", every},
		"created again after a gap": {"2026-12-22T01:00:00Z", every},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := dbResource("db")
			db.Properties = map[string]any{engine.PropertyPulumiCreated: tc.created}
			scored := map[string]blame.DaySpan{db.ID: {First: december(13), Last: december(24), Gaps: gap}}
			assert.Equal(t, tc.want, gapDays([]engine.ResourceDescriptor{db, dbResource("unbilled")}, scored))
		})
	}
}

func TestLaterCreationHidesNoLifecycleDay(t *testing.T) {
	t.Parallel()
	db := dbResource("db")
	db.Properties = map[string]any{engine.PropertyPulumiCreated: "2026-12-28T01:00:00Z"}
	resources := []engine.ResourceDescriptor{db}
	scored := map[string]blame.DaySpan{db.ID: {First: december(15), Last: december(20)}}
	assert.Equal(t, []time.Time{december(15), december(16)},
		arrivalDays(resources, scored, december(13), blame.DefaultCorrelationWindow))
	assert.Equal(t, []time.Time{december(21)}, departureDays(resources, scored))
}
