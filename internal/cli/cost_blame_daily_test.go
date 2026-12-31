package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
)

// blameNow() is noon on 2026-12-29, so bills are settled through 2026-12-26.
func blameNow() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) }

func december(day int) time.Time { return time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC) }

func blameQuery(t *testing.T, raw blame.RawQuery) blame.Query {
	t.Helper()
	query, err := blame.ParseQuery(raw, blameNow())
	require.NoError(t, err)
	return query
}

func dbResource(name string) engine.ResourceDescriptor {
	return engine.ResourceDescriptor{ID: blameURN(blameDBType, name), Type: blameDBType, Provider: "aws"}
}

// storedDays gives a resource $1 a day over December days [from, to].
func storedDays(name string, from, to int, written time.Time, provenance history.DailyProvenance) []history.DailyPoint {
	var points []history.DailyPoint
	for day := from; day <= to; day++ {
		points = append(points, history.DailyPoint{
			ResourceID: blameURN(blameDBType, name), CloudIdentity: name, Day: december(day),
			Currency: "USD", Amount: 1, WrittenAt: written, Provenance: provenance,
		})
	}
	return points
}

func livePrice(from, to int, billed bool) engine.CostResult {
	result := engine.CostResult{ResourceID: blameURN(blameDBType, "db"), Currency: "USD", CloudIdentity: "db"}
	for day := from; day <= to; day++ {
		result.DailyObservations = append(result.DailyObservations, engine.DailyObservation{
			Timestamp: december(day), Cost: 2, Currency: "USD", Billed: billed, Estimated: !billed,
		})
	}
	return result
}

// fakeDaily records what the plugins were asked for.
type fakeDaily struct {
	stored    []history.DailyPoint
	storedErr error
	priced    *engine.CostResultWithErrors
	priceErr  error
	asked     []string
	from, to  time.Time
}

func (f *fakeDaily) deps() blameDailyDeps {
	return blameDailyDeps{
		stored: func(context.Context) ([]history.DailyPoint, error) { return f.stored, f.storedErr },
		price: func(
			_ context.Context, resources []engine.ResourceDescriptor, from, to time.Time,
		) (*engine.CostResultWithErrors, error) {
			for _, resource := range resources {
				f.asked = append(f.asked, resource.ID)
			}
			f.from, f.to = from, to
			return f.priced, f.priceErr
		},
	}
}

func (f *fakeDaily) load(t *testing.T, resources ...engine.ResourceDescriptor) blameDaily {
	t.Helper()
	daily, err := loadBlameDaily(
		context.Background(), f.deps(), blameQuery(t, blame.RawQuery{}), blameNow(), resources)
	require.NoError(t, err)
	return daily
}

func TestBlameLoadSpan(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		raw      blame.RawQuery
		from, to time.Time
	}{
		"default":                  {blame.RawQuery{}, december(13), december(29)},
		"explicit from":            {blame.RawQuery{From: "2026-12-15"}, december(8), december(29)},
		"from inside a day":        {blame.RawQuery{From: "2026-12-15T06:00:00Z"}, december(9), december(29)},
		"date-only to":             {blame.RawQuery{From: "2026-12-15", To: "2026-12-22"}, december(8), december(23)},
		"to inside a day":          {blame.RawQuery{From: "2026-12-15", To: "2026-12-22T06:00:00Z"}, december(8), december(22)},
		"to later than a full day": {blame.RawQuery{From: "2026-12-15", To: "2026-12-29"}, december(8), december(29)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			span := blameLoadSpan(blameQuery(t, tc.raw), blameNow())
			assert.Equal(t, daySpan{start: tc.from, end: tc.to}, span)
		})
	}
}

func TestLoadBlameDailyUsesCollectedDaysAlone(t *testing.T) {
	t.Parallel()
	fake := &fakeDaily{stored: append(
		storedDays("db", 1, 26, blameNow(), history.DailyProvenanceBilled),
		storedDays("other", 13, 26, blameNow(), history.DailyProvenanceBilled)...)}
	daily := fake.load(t, dbResource("db"))
	assert.Empty(t, fake.asked, "days after the settled day are not missing for a billed resource")
	assert.Equal(t, blame.SourceStored, daily.source)
	assert.Len(t, daily.points, 14, "only the loaded span of the wanted resource")
	assert.Empty(t, daily.notes)
}

func TestLoadBlameDailyFetchesOnlyTheGap(t *testing.T) {
	t.Parallel()
	young := dbResource("young")
	young.Properties = map[string]any{engine.PropertyPulumiCreated: "2026-12-24T05:00:00Z"}
	fake := &fakeDaily{
		stored: append(append(
			storedDays("db", 13, 20, blameNow(), history.DailyProvenanceBilled),
			storedDays("full", 13, 26, blameNow(), history.DailyProvenanceUnknown)...),
			storedDays("young", 24, 26, blameNow(), history.DailyProvenanceBilled)...),
		priced: &engine.CostResultWithErrors{Results: []engine.CostResult{livePrice(20, 28, true)}},
	}
	daily := fake.load(t, dbResource("db"), dbResource("full"), young)
	assert.Equal(t, []string{blameURN(blameDBType, "db"), blameURN(blameDBType, "young")}, fake.asked,
		"a creation time can be an import, so the days before it are asked for")
	assert.Equal(t, december(13), fake.from)
	assert.Equal(t, december(27), fake.to)
	assert.Equal(t, blame.SourceMerged, daily.source)
	for _, point := range daily.points {
		if point.ResourceID == blameURN(blameDBType, "db") && !point.Day.After(december(20)) {
			assert.InDelta(t, 1, point.Amount, 0, "a settled stored day wins on %s", point.Day)
		}
	}
}

func TestLoadBlameDailyDropsDaysCollectedTooEarly(t *testing.T) {
	t.Parallel()
	// Written on 2026-12-24, when bills were settled through 2026-12-21.
	early := time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)
	for _, provenance := range []history.DailyProvenance{
		history.DailyProvenanceBilled, history.DailyProvenanceUnknown,
	} {
		stored := append(
			storedDays("db", 13, 23, early, provenance),
			storedDays("db", 24, 26, blameNow(), provenance)...)
		answered := &fakeDaily{
			stored: stored,
			priced: &engine.CostResultWithErrors{Results: []engine.CostResult{livePrice(22, 23, true)}},
		}
		daily := answered.load(t, dbResource("db"))
		first, last := december(22), december(24)
		if provenance == history.DailyProvenanceUnknown {
			first, last = december(13), december(27)
		}
		assert.Equal(t, first, answered.from, "bills are asked for on every day that has none")
		assert.Equal(t, last, answered.to)
		assert.Len(t, daily.points, 14)
		if provenance == history.DailyProvenanceBilled {
			assert.Empty(t, daily.notes)
		} else {
			require.Len(t, daily.notes, 1)
			assert.Contains(t, daily.notes[0], "1 resource has both billed days and days not marked as billed")
		}

		silent := &fakeDaily{stored: stored, priced: &engine.CostResultWithErrors{}}
		daily = silent.load(t, dbResource("db"))
		assert.Len(t, daily.points, 12, "an unusable day is a gap, not a partial bill")
		require.Len(t, daily.notes, 1)
		assert.Contains(t, daily.notes[0], "2 stored days were collected before the bill finished posting")
	}
}

func TestLoadBlameDailyEstimatesRunThroughYesterday(t *testing.T) {
	t.Parallel()
	fake := &fakeDaily{priced: &engine.CostResultWithErrors{
		Results: []engine.CostResult{livePrice(13, 29, false)},
	}}
	daily := fake.load(t, dbResource("db"))
	assert.Equal(t, december(13), fake.from)
	assert.Equal(t, december(29), fake.to)
	assert.Equal(t, blame.SourceLivePlugin, daily.source)
	require.Len(t, daily.points, 16)
	assert.Equal(t, december(28), daily.points[15].Day)
	assert.Equal(t, history.DailyProvenanceEstimated, daily.points[0].Provenance)
}

func TestLoadBlameDailyBillReplacesAStoredEstimate(t *testing.T) {
	t.Parallel()
	fake := &fakeDaily{
		stored: storedDays("db", 13, 25, blameNow(), history.DailyProvenanceEstimated),
		priced: &engine.CostResultWithErrors{Results: []engine.CostResult{livePrice(25, 26, true)}},
	}
	daily := fake.load(t, dbResource("db"))
	assert.Equal(t, december(13), fake.from, "an estimate is no baseline for the bill of the missing day")
	require.Len(t, daily.points, 14)
	for _, point := range daily.points {
		if point.Day.Equal(december(25)) {
			assert.InDelta(t, 2, point.Amount, 0)
			assert.Equal(t, history.DailyProvenanceBilled, point.Provenance)
		}
	}
	assert.Equal(t, blame.SourceMerged, daily.source)
}

func TestLoadBlameDailyWithoutDays(t *testing.T) {
	t.Parallel()
	total := engine.CostResult{ResourceID: blameURN(blameDBType, "db"), Currency: "USD", TotalCost: 40}
	fake := &fakeDaily{priced: &engine.CostResultWithErrors{Results: []engine.CostResult{total}}}
	daily := fake.load(t, dbResource("db"))
	assert.Equal(t, blame.SourceUnavailable, daily.source)
	assert.Empty(t, daily.points)
	assert.Zero(t, daily.failed)
	require.Len(t, daily.notes, 1)
	assert.Contains(t, daily.notes[0], "finfocus cost history collect-daily")
}

func lookupError(name string) engine.ErrorDetail {
	return engine.ErrorDetail{ResourceID: blameURN(blameDBType, name), Error: errors.New("SECRET account 1234")}
}

func TestLoadBlameDailyCountsFailures(t *testing.T) {
	t.Parallel()
	fake := &fakeDaily{
		priced: &engine.CostResultWithErrors{
			// The first plugin failed for "db" and the second one priced it.
			Results: []engine.CostResult{livePrice(13, 26, true)},
			Errors:  []engine.ErrorDetail{lookupError("db"), lookupError("broken"), lookupError("broken")},
		},
	}
	daily := fake.load(t, dbResource("db"), dbResource("broken"))
	assert.Equal(t, 1, daily.failed)
	assert.Contains(t, strings.Join(daily.notes, " "), "failed for 1 resource,")
	assert.NotContains(t, strings.Join(daily.notes, " "), "SECRET")
}

func TestLoadBlameDailyFailsWhenNothingAnswers(t *testing.T) {
	t.Parallel()
	query := blameQuery(t, blame.RawQuery{})
	failing := &engine.CostResultWithErrors{Errors: []engine.ErrorDetail{lookupError("db")}}

	fake := &fakeDaily{priced: failing}
	_, err := loadBlameDaily(
		context.Background(), fake.deps(), query, blameNow(), []engine.ResourceDescriptor{dbResource("db")})
	require.ErrorIs(t, err, errAllCostLookupsFailed)
	assert.NotContains(t, err.Error(), "SECRET")

	fake = &fakeDaily{priced: failing, stored: storedDays("db", 13, 20, blameNow(), history.DailyProvenanceBilled)}
	daily := fake.load(t, dbResource("db"))
	assert.Equal(t, blame.SourceStored, daily.source)
	assert.Zero(t, daily.failed, "a stored day answers for the resource")

	fake = &fakeDaily{priceErr: context.Canceled}
	_, err = loadBlameDaily(
		context.Background(), fake.deps(), query, blameNow(), []engine.ResourceDescriptor{dbResource("db")})
	require.ErrorIs(t, err, context.Canceled)
}

func TestLoadBlameDailyIgnoresAnUnreadableStore(t *testing.T) {
	t.Parallel()
	fake := &fakeDaily{
		storedErr: errors.New("SECRET /path"),
		priced:    &engine.CostResultWithErrors{Results: []engine.CostResult{livePrice(13, 26, true)}},
	}
	daily := fake.load(t, dbResource("db"))
	assert.Equal(t, blame.SourceLivePlugin, daily.source)
	assert.Equal(t, []string{"The stored daily costs could not be read, so they were not used."}, daily.notes)
}

func TestReadDailyPointsLeavesTheFileUntouched(t *testing.T) {
	t.Parallel()
	target := historyTarget{Path: t.TempDir() + "/shop@dev.daily.db", Project: "shop", Stack: "dev"}
	missing, err := readDailyPoints(target)
	require.NoError(t, err)
	assert.Empty(t, missing)
	assert.NoFileExists(t, target.Path)

	db, err := history.OpenDailyDB(target.Path, target.Project, target.Stack)
	require.NoError(t, err)
	points := append(storedDays("db", 1, 1, blameNow(), history.DailyProvenanceBilled),
		storedDays("db", 1, 1, blameNow(), history.DailyProvenanceBilled)...)
	points[1].CloudIdentity = "db-replacement"
	_, err = db.Replace(points)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	raw, err := readDailyPoints(target)
	require.NoError(t, err)
	assert.Len(t, raw, 2, "points are not folded by resource")
	folded, err := readDailySeries(target)
	require.NoError(t, err)
	assert.Len(t, folded, 1)
}

func TestLoadBlameDailySeparatesNoDataFromFailure(t *testing.T) {
	t.Parallel()
	refuse := func(name string, code codes.Code) engine.ErrorDetail {
		return engine.ErrorDetail{
			ResourceID: blameURN(blameDBType, name),
			Error:      fmt.Errorf("plugin call failed: %w", status.Error(code, "SECRET account")),
		}
	}
	fake := &fakeDaily{priced: &engine.CostResultWithErrors{Errors: []engine.ErrorDetail{
		refuse("vpc", codes.InvalidArgument), refuse("alb", codes.NotFound),
	}}}
	daily := fake.load(t, dbResource("vpc"), dbResource("alb"))
	assert.Zero(t, daily.failed, "a plugin that has no cost for a resource has not failed")
	assert.Contains(t, daily.notes,
		"The plugins have no cost data for 2 resources, so no change there is listed.")
	assert.NotContains(t, strings.Join(daily.notes, " "), "SECRET")

	fake.priced.Errors = append(fake.priced.Errors, refuse("alb", codes.Unavailable))
	daily, err := loadBlameDaily(t.Context(), blameDailyDeps{
		stored: fake.deps().stored, price: fake.deps().price,
	}, blameQuery(t, blame.RawQuery{}), blameNow(), []engine.ResourceDescriptor{dbResource("vpc"), dbResource("alb")})
	require.NoError(t, err, "one plugin answered")
	assert.Equal(t, 1, daily.failed)
}
