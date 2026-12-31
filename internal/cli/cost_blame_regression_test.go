package cli

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/pulumicloud"
)

// addedDB is a stack that gained a database in update 6 on December 24.
// Pulumi records the same thing for a new database and for an imported one.
func addedDB(t *testing.T, created string) costBlameDeps {
	t.Helper()
	db := dbExport("db", "db-1", map[string]any{"instanceClass": "db.r6g.2xlarge"}, nil)
	if created != "" {
		db["created"] = created
	}
	after := stackExportJSON(t, bucketExport(), db)
	client := &exportsClient{exports: map[int][]byte{5: stackExportJSON(t, bucketExport()), 6: after}}
	return costBlameDeps{
		snapshot: snapshotOf(t, after), now: blameNow(),
		history: blameHistoryDeps{
			stack: devStack(),
			cloud: cloudListing(client, cloudUpdate(6, "update", "succeeded", december(24).Add(time.Hour))),
		},
	}
}

func priceAnswer(result engine.CostResult) blameDailyDeps {
	return (&fakeDaily{priced: &engine.CostResultWithErrors{Results: []engine.CostResult{result}}}).deps()
}

func TestCostBlameImportIsNotNewSpend(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		result engine.CostResult
		want   int
	}{
		"billed before the import":         {livePrice(13, 26, true), 0},
		"created, no earlier bill":         {livePrice(24, 26, true), 1},
		"created, plugin guesses backward": {livePrice(13, 28, false), 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			deps := addedDB(t, "2026-12-24T01:00:00Z")
			deps.daily = priceAnswer(tc.result)
			report, err := executeCostBlame(t.Context(), blameQuery(t, blame.RawQuery{}), deps)
			require.NoError(t, err)
			require.Len(t, report.Inflections, tc.want)
			if tc.want > 0 {
				cause := report.Inflections[0].Causes[0]
				assert.Equal(t, "2026-12-24", report.Inflections[0].Date)
				assert.Equal(t, blame.OperationCreate, cause.Operation)
				assert.Zero(t, cause.BaselineDaily)
			}
		})
	}
}

func TestCostBlameAsksForDaysBeforeTheCreationTime(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	deps := addedDB(t, "2026-12-26T01:00:00Z")
	clients := []*pluginhost.Client{newResolverTestClient(false, steppedBillClient{})}
	live := newCostBlameDeps(t.Context(), blameSource{
		result: OverviewPipelineResult{
			Snapshot: deps.snapshot, Engine: engine.New(clients, nil), Clients: clients, ProjectDir: t.TempDir(),
		},
		params: overviewParams{pulumiState: "state.json"}, now: blameNow(), historyDir: t.TempDir(),
	})
	daily, err := loadBlameDaily(t.Context(), live.daily, blameQuery(t, blame.RawQuery{}), blameNow(),
		resourcesWithURN(deps.snapshot.ActualDescriptors(), blameURN(blameDBType, "db")))
	require.NoError(t, err)
	require.NotEmpty(t, daily.points)
	assert.Equal(t, december(13), daily.points[0].Day, "core must not cut the request at the creation time")
}

func TestCostBlameFindsACreationWithoutATimestamp(t *testing.T) {
	t.Parallel()
	deps := addedDB(t, "")
	deps.daily = priceAnswer(livePrice(24, 26, true))
	report, err := executeCostBlame(t.Context(), blameQuery(t, blame.RawQuery{}), deps)
	require.NoError(t, err)
	require.Len(t, report.Inflections, 1)
	assert.Equal(t, blame.Direct, report.Inflections[0].Causes[0].Classification)

	deps.history = blameHistoryDeps{stack: devStack()}
	report, err = executeCostBlame(t.Context(), blameQuery(t, blame.RawQuery{}), deps)
	require.NoError(t, err)
	assert.Empty(t, report.Inflections, "a first observed day proves nothing on its own")
}

func TestCostBlameComparesTheDayAfterAnArrival(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		created     string
		first, full float64
	}{
		"creation time unknown":                {"", 6, 24},
		"creation time known, small first day": {"2026-12-24T18:00:00Z", .54, 1.08},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			deps := addedDB(t, tc.created)
			arrival := livePrice(24, 26, true)
			for i := range arrival.DailyObservations {
				arrival.DailyObservations[i].Cost = tc.full
			}
			arrival.DailyObservations[0].Cost = tc.first
			deps.daily = priceAnswer(arrival)
			bucket := stackExportJSON(t, bucketExport())
			after := stackExportJSON(t, bucketExport(),
				dbExport("db", "db-1", map[string]any{"instanceClass": "db.r6g.2xlarge"}, nil))
			deps.history.cloud = cloudListing(&exportsClient{exports: map[int][]byte{5: bucket, 6: after, 7: after}},
				cloudUpdate(6, "update", "succeeded", december(24).Add(18*time.Hour)),
				cloudUpdate(7, "update", "succeeded", december(25).Add(time.Hour)))
			report, err := executeCostBlame(t.Context(), blameQuery(t, blame.RawQuery{CorrelationWindow: "24h"}), deps)
			require.NoError(t, err)
			require.Len(t, report.Inflections, 1, "update 7 changed something else, so the next day is no second shift")
			assert.Equal(t, "2026-12-24", report.Inflections[0].Date)
			assert.InDelta(t, tc.full, report.Inflections[0].Causes[0].ObservedDaily, 1e-9)
		})
	}
}

func TestCostBlameSecretChangeIsUnverified(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		field      string
		reason     string
		candidates int
	}{
		"another value":   {"plaintext", blame.ReasonUnverifiedUpdate, 1},
		"encrypted again": {"ciphertext", blame.ReasonNoDeployment, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			secret := func(value string) []byte {
				return stackExportJSON(t, dbExport("db", "db-1", map[string]any{
					"instanceClass": map[string]any{blameSecretKey: blameSecretMark, tc.field: value},
				}, nil))
			}
			after := secret("db.new")
			client := &exportsClient{exports: map[int][]byte{5: secret("db.old"), 6: after}}
			report, err := executeCostBlame(t.Context(), blameQuery(t, blame.RawQuery{}), costBlameDeps{
				snapshot: snapshotOf(t, after), now: blameNow(),
				daily: (&fakeDaily{stored: steppedDays(blameURN(blameDBType, "db"), 24, 28, 10, 40)}).deps(),
				history: blameHistoryDeps{
					stack: devStack(),
					cloud: cloudListing(client, cloudUpdate(6, "update", "succeeded", december(24).Add(time.Hour))),
				},
			})
			require.NoError(t, err)
			require.Len(t, report.Inflections, 1)
			cause := report.Inflections[0].Causes[0]
			assert.Equal(t, blame.Unattributed, cause.Classification)
			assert.Equal(t, tc.reason, cause.UnattributedReason)
			assert.Len(t, cause.CandidateUpdates, tc.candidates)
			assert.Empty(t, cause.ChangedInputs)
		})
	}
}

func TestLoadBlameDailyAsksForBillsOfUnmarkedDays(t *testing.T) {
	t.Parallel()
	stored := append(
		storedDays("db", 13, 22, blameNow(), history.DailyProvenanceUnknown),
		storedDays("db", 23, 26, blameNow(), history.DailyProvenanceBilled)...)
	fake := &fakeDaily{stored: stored, priced: &engine.CostResultWithErrors{
		Results: []engine.CostResult{livePrice(13, 22, true)},
	}}
	daily := fake.load(t, dbResource("db"))
	assert.Equal(t, december(13), fake.from)
	assert.Equal(t, december(23), fake.to)
	require.Len(t, daily.points, 14)
	for _, point := range daily.points {
		assert.Equal(t, history.DailyProvenanceBilled, point.Provenance, point.Day)
	}
	assert.Empty(t, daily.notes)

	silent := &fakeDaily{stored: stored, priced: &engine.CostResultWithErrors{}}
	assert.Contains(t, silent.load(t, dbResource("db")).notes,
		"1 resource has both billed days and days not marked as billed. "+
			"Only the billed days were compared, so an earlier change can be missing.")
}

// gateProbe reports whether the dashboard's query gate is free during a download.
type gateProbe struct {
	pulumicloud.Client

	data *webData
	free chan bool
}

func (p gateProbe) ExportVersion(context.Context, pulumicloud.StackRef, int) ([]byte, error) {
	select {
	case p.data.gate <- struct{}{}:
		<-p.data.gate
		p.free <- true
	default:
		p.free <- false
	}
	return nil, pulumicloud.ErrNotFound
}

func TestWebBlameFreesTheGateDuringDownloads(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	export, _ := resizedDB(t)
	data := blameSession(t, t.TempDir(), overviewParams{pulumiState: "state.json"},
		OverviewPipelineResult{Snapshot: snapshotOf(t, export)})
	source, err := data.blameSource(t.Context(), nil)
	require.NoError(t, err)
	deps := newCostBlameDeps(t.Context(), source)
	probe := gateProbe{data: data, free: make(chan bool, 2)}
	deps.history = blameHistoryDeps{
		stack: devStack(),
		cloud: cloudListing(probe, cloudUpdate(6, "update", "succeeded", december(24).Add(time.Hour))),
	}
	deps.daily = (&fakeDaily{stored: steppedDays(blameURN(blameDBType, "db"), 24, 28, 10, 40)}).deps()
	_, err = executeCostBlame(t.Context(), blameQuery(t, blame.RawQuery{}), deps)
	require.NoError(t, err)
	assert.True(t, <-probe.free)
	assert.True(t, <-probe.free)

	require.NoError(t, source.plugins(t.Context(), func(*engine.Engine, []*pluginhost.Client) error {
		assert.Len(t, data.gate, 1, "a settings change must not close plugins in use")
		return nil
	}))
	assert.Empty(t, data.gate)
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	data.gate <- struct{}{}
	require.ErrorIs(t, source.plugins(canceled, nil), context.Canceled)
}

// billedFrom costs each amount on one day, starting on a December day.
func billedFrom(from int, costs ...float64) blameDailyDeps {
	result := livePrice(from, from+len(costs)-1, true)
	for i, cost := range costs {
		result.DailyObservations[i].Cost = cost
	}
	return priceAnswer(result)
}

// createdThenChanged is a stack whose database, with no recorded creation time,
// was created by update 6 and changed by update 7.
func createdThenChanged(t *testing.T, created, changed int) costBlameDeps {
	t.Helper()
	database := func(class string) []byte {
		return stackExportJSON(t, bucketExport(), dbExport("db", "db-1", map[string]any{"instanceClass": class}, nil))
	}
	deps := addedDB(t, "")
	deps.history.cloud = cloudListing(
		&exportsClient{exports: map[int][]byte{
			5: stackExportJSON(t, bucketExport()), 6: database("db.first"), 7: database("db.second"),
		}},
		cloudUpdate(6, "update", "succeeded", december(created).Add(time.Hour)),
		cloudUpdate(7, "update", "succeeded", december(changed).Add(time.Hour)))
	return deps
}

func TestCostBlameScoresFromAnExportOnlyCreation(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		created, changed int
		costs            []float64
		raw              blame.RawQuery
		day              string
		delta            float64
	}{
		"decrease the day after": {
			24, 25, []float64{40, 10}, blame.RawQuery{Direction: "decrease"}, "2026-12-25", -30,
		},
		"decrease days after": {
			21, 25, []float64{40, 40, 40, 40, 10, 10}, blame.RawQuery{Direction: "decrease", CorrelationWindow: "24h"},
			"2026-12-25", -30,
		},
		"created before the window": {
			19, 20, []float64{10, 40, 40, 40, 40}, blame.RawQuery{From: "2026-12-20"}, "2026-12-20", 30,
		},
		"created outside the first correlation window": {
			17, 20, []float64{10, 10, 10, 40, 40}, blame.RawQuery{From: "2026-12-20", CorrelationWindow: "24h"},
			"2026-12-20", 30,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			deps := createdThenChanged(t, tc.created, tc.changed)
			deps.daily = billedFrom(tc.created, tc.costs...)
			report, err := executeCostBlame(t.Context(), blameQuery(t, tc.raw), deps)
			require.NoError(t, err)
			require.Len(t, report.Inflections, 1)
			assert.Equal(t, tc.day, report.Inflections[0].Date)
			cause := report.Inflections[0].Causes[0]
			assert.Equal(t, blame.Direct, cause.Classification)
			assert.Equal(t, []string{"instanceClass"}, cause.ChangedInputs)
			assert.InDelta(t, tc.delta, cause.DailyDelta, 1e-9)
		})
	}
}

func TestCostBlameEstimatesDoNotHideALifecycle(t *testing.T) {
	t.Parallel()
	estimates := func(from, to int) []history.DailyPoint {
		return storedDays("db", from, to, blameNow(), history.DailyProvenanceEstimated)
	}
	t.Run("creation", func(t *testing.T) {
		t.Parallel()
		deps := addedDB(t, "")
		bills := livePrice(24, 26, true)
		deps.daily = (&fakeDaily{
			stored: estimates(14, 17), priced: &engine.CostResultWithErrors{Results: []engine.CostResult{bills}},
		}).deps()
		report, err := executeCostBlame(t.Context(), blameQuery(t, blame.RawQuery{}), deps)
		require.NoError(t, err)
		require.Len(t, report.Inflections, 1)
		assert.Equal(t, "2026-12-24", report.Inflections[0].Date)
	})
	t.Run("deletion", func(t *testing.T) {
		t.Parallel()
		before := stackExportJSON(t, bucketExport(), dbExport("db", "db-1", nil, nil))
		after := stackExportJSON(t, bucketExport())
		bills := steppedDays(blameURN(blameDBType, "db"), 25, 23, 10, 10)
		report, err := executeCostBlame(
			t.Context(),
			blameQuery(t, blame.RawQuery{Direction: "decrease"}),
			costBlameDeps{
				snapshot: snapshotOf(t, after), store: departedStore{}, now: blameNow(),
				daily: (&fakeDaily{
					stored: append(bills, estimates(24, 26)...), priced: &engine.CostResultWithErrors{},
				}).deps(),
				history: blameHistoryDeps{
					stack: devStack(),
					cloud: cloudListing(&exportsClient{exports: map[int][]byte{5: before, 6: after}},
						cloudUpdate(6, "update", "succeeded", december(23).Add(23*time.Hour))),
				},
			},
		)
		require.NoError(t, err)
		require.Len(t, report.Inflections, 1)
		assert.Equal(t, "2026-12-24", report.Inflections[0].Date)
		assert.Equal(t, blame.OperationDelete, report.Inflections[0].Causes[0].Operation)
	})
}

func TestArrivalDays(t *testing.T) {
	t.Parallel()
	scored := map[string]blame.DaySpan{
		dbResource("present").ID: {First: december(13), Last: december(20)},
		dbResource("arrived").ID: {First: december(14), Last: december(20)},
		dbResource("dated").ID:   {First: december(15), Last: december(20)},
		dbResource("older").ID:   {First: december(17), Last: december(20)},
	}
	dated := dbResource("dated")
	dated.Properties = map[string]any{engine.PropertyPulumiCreated: "2026-12-15T00:00:00Z"}
	older := dbResource("older")
	older.Properties = map[string]any{engine.PropertyPulumiCreated: "2026-12-01T00:00:00Z"}
	resources := []engine.ResourceDescriptor{
		dbResource("present"),
		dbResource("arrived"),
		dated,
		older,
		dbResource("unbilled"),
	}
	days := arrivalDays(resources, scored, december(13), blame.DefaultCorrelationWindow)
	assert.Equal(t, []time.Time{december(14), december(15), december(16)}, days,
		"a known creation time leaves only the day after to check, and an old one nothing")
}
