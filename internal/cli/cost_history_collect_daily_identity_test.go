package cli

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	bolt "go.etcd.io/bbolt"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
)

func identifiedDay(identity string, day time.Time, cost float64, billed bool) engine.CostResult {
	return engine.CostResult{
		ResourceID: "urn:web", CloudIdentity: identity,
		DailyObservations: []engine.DailyObservation{{
			Timestamp: day, Cost: cost, Currency: "USD", Billed: billed, Estimated: !billed,
		}},
	}
}

// collectResults runs collect-daily over a store in dir with scripted results.
func collectResults(t *testing.T, dir string, now time.Time, results ...engine.CostResult) dailyCollectReport {
	t.Helper()
	resources := make([]engine.ResourceDescriptor, len(results))
	for i := range results {
		resources[i].ID = results[i].ResourceID
	}
	deps := dailyCollectDeps{
		now: func() time.Time { return now },
		load: func(context.Context, *cobra.Command) ([]engine.ResourceDescriptor, error) {
			return resources, nil
		},
		price: func(
			context.Context, *cobra.Command, []engine.ResourceDescriptor, time.Time, time.Time,
		) (*engine.CostResultWithErrors, error) {
			return &engine.CostResultWithErrors{Results: results}, nil
		},
		cfg: config.New(), dir: dir, project: "demo", stack: "dev",
	}
	cmd, stdout, _ := dailyCmd(t, "--output", "json")
	require.NoError(t, runDailyCollect(cmd, deps))
	var report dailyCollectReport
	require.NoError(t, json.Unmarshal(stdout.Bytes(), &report))
	return report
}

func dailySeries(t *testing.T, dir string) []history.DailyPoint {
	t.Helper()
	name, err := history.DailyFileNameFor("demo", "dev")
	require.NoError(t, err)
	points, err := readDailySeries(historyTarget{Path: filepath.Join(dir, name), Project: "demo", Stack: "dev"})
	require.NoError(t, err)
	return points
}

func TestCollectDaily_StoresAReplacementApart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	report := collectResults(t, dir, day.AddDate(0, 0, 3),
		identifiedDay("i-old", day, 7, true),
		identifiedDay("i-new", day, 3, true),
		identifiedDay("i-new", day.AddDate(0, 0, 1), 2, true),
	)
	assert.Equal(t, 1, report.StoredResources)
	assert.Equal(t, 3, report.StoredPoints)

	series := dailySeries(t, dir)
	require.Len(t, series, 2, "cost anomalies reads one point per URN and day")
	assert.InDelta(t, 10, series[0].Amount, 0)
	assert.InDelta(t, 2, series[1].Amount, 0)

	amounts := map[string][]float64{}
	for _, point := range readDaily(t, dir) {
		amounts[point.CloudIdentity] = append(amounts[point.CloudIdentity], point.Amount)
	}
	assert.Equal(t, map[string][]float64{"i-old": {7}, "i-new": {3, 2}}, amounts)
}

func arnDay(identity, arn string, day time.Time, cost float64) engine.CostResult {
	result := identifiedDay(identity, day, cost, true)
	result.CloudARN = arn
	return result
}

// Collecting again gives one resource one record per day, whether or not the
// state names its ARN this time.
func TestCollectDaily_AnARNThatComesAndGoes(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	for i, arn := range []string{"", "arn:web", "", "arn:web"} {
		collectResults(t, dir, day.AddDate(0, 0, 3+i), arnDay("i-web", arn, day, 5))
		assert.InDelta(t, 5, dailySeries(t, dir)[0].Amount, 0)
	}
	points := readDaily(t, dir)
	require.Len(t, points, 1)
	assert.Equal(t, "arn:web", points[0].ARN)
}

// A database replaced under the same name has a new id and the old ARN, and
// the bill is looked up by ARN, so both ids get the whole bill.
func TestCollectDaily_AReplacementWithTheSameARNSharesTheBill(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	before, after := arnDay("db-old", "arn:db", day, 5), arnDay("db-new", "arn:db", day, 5)

	t.Run("collected one after the other", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		collectResults(t, dir, day.AddDate(0, 0, 3), before)
		collectResults(t, dir, day.AddDate(0, 0, 4), after)
		assert.InDelta(t, 5, dailySeries(t, dir)[0].Amount, 0)
		require.Len(t, readDaily(t, dir), 2)
	})
	t.Run("both in one state", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		collectResults(t, dir, day.AddDate(0, 0, 3), before, after)
		assert.InDelta(t, 5, dailySeries(t, dir)[0].Amount, 0)
		require.Len(t, readDaily(t, dir), 2)
	})
}

func TestCollectDailyPoints_ARowWithNoCloudID(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	mixed := identifiedDay("", day, 9, true)
	mixed.DailyObservations = append(mixed.DailyObservations, identifiedDay("", day, 1, false).DailyObservations...)
	tests := []struct {
		name   string
		result engine.CostResult
		errors int
	}{
		{"a bill is reported", identifiedDay("", day, 9, true), 1},
		{"a bill on a partly estimated day is reported", mixed, 1},
		{"an estimate is not an error", identifiedDay("", day, 9, false), 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			owned := identifiedDay("i-web", day, 5, true)
			for _, results := range [][]engine.CostResult{{tc.result, owned}, {owned, tc.result}} {
				points, report := collectDailyPoints(
					&engine.CostResultWithErrors{Results: results}, nil, day.AddDate(0, 0, 3))
				require.Len(t, points, 1, "the resource with an id keeps its bill")
				assert.Equal(t, "i-web", points[0].CloudIdentity)
				assert.Empty(t, report.skippedIDs, "the URN has a stored day")
				require.Len(t, report.Errors, tc.errors)
				for _, item := range report.Errors {
					assert.Contains(t, item.Message, "no cloud id or ARN")
				}
			}
		})
	}
}

func TestCollectDaily_ReportsABillWithNoCloudID(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	deps := dailyCollectDeps{
		now: func() time.Time { return day.AddDate(0, 0, 3) },
		load: func(context.Context, *cobra.Command) ([]engine.ResourceDescriptor, error) {
			return []engine.ResourceDescriptor{{ID: "urn:web"}, {ID: "urn:web"}}, nil
		},
		price: func(
			context.Context, *cobra.Command, []engine.ResourceDescriptor, time.Time, time.Time,
		) (*engine.CostResultWithErrors, error) {
			return &engine.CostResultWithErrors{Results: []engine.CostResult{
				identifiedDay("", day, 9, true), identifiedDay("i-web", day, 5, true),
			}}, nil
		},
		cfg: config.New(), dir: dir, project: "demo", stack: "dev",
	}
	const message = "urn:web has no cloud id or ARN, so its billed days were not stored"

	cmd, stdout, stderr := dailyCmd(t, "--output", "json")
	require.ErrorContains(t, runDailyCollect(cmd, deps), "1 resources failed")
	assert.Contains(t, stdout.String(), `"storedPoints":1`)
	assert.Contains(t, stdout.String(), `"errors":[{"resource":"urn:web","message":"`+message+`"}]`)
	assert.Contains(t, stderr.String(), message)

	cmd, stdout, stderr = dailyCmd(t)
	require.ErrorContains(t, runDailyCollect(cmd, deps), "1 resources failed")
	assert.Contains(t, stdout.String(), "Stored 1 resources (1 points).")
	assert.Contains(t, stderr.String(), message)
}

func TestCollectDailyPoints_ARowWithNoCloudIDMakesItsDaysIncomplete(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	next := day.AddDate(0, 0, 1)
	for _, billed := range []bool{true, false} {
		owned := identifiedDay("i-web", day, 7, true)
		owned.DailyObservations = append(
			owned.DailyObservations, identifiedDay("", next, 7, true).DailyObservations...)
		ownerless := identifiedDay("", day, 3, billed)
		other := identifiedDay("i-api", day, 5, true)
		other.ResourceID = "urn:api"
		for _, results := range [][]engine.CostResult{{ownerless, owned, other}, {other, owned, ownerless}} {
			points, _ := collectDailyPoints(
				&engine.CostResultWithErrors{Results: results}, nil, day.AddDate(0, 0, 3))
			incomplete := map[string]bool{}
			for _, point := range points {
				incomplete[point.ResourceID+" "+point.Day.Format(time.DateOnly)] = point.Incomplete
			}
			assert.Equal(t, map[string]bool{
				"urn:web 2026-12-03": true, "urn:web 2026-12-04": false, "urn:api 2026-12-03": false,
			}, incomplete)
		}
	}
}

// The version 1 record holds the sum of both rows. One of them can't be stored,
// so the other must not become the day's total.
func TestCollectDaily_ABillWithNoCloudIDKeepsTheMigratedTotal(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	seedDailyV1(t, dir, "urn:web\x002026-12-03\x00USD",
		`{"amount":10,"written_at":"2026-12-05T00:00:00Z","provenance":"billed"}`)
	deps := dailyCollectDeps{
		now: func() time.Time { return day.AddDate(0, 0, 3) },
		load: func(context.Context, *cobra.Command) ([]engine.ResourceDescriptor, error) {
			return []engine.ResourceDescriptor{{ID: "urn:web"}, {ID: "urn:web"}}, nil
		},
		price: func(
			context.Context, *cobra.Command, []engine.ResourceDescriptor, time.Time, time.Time,
		) (*engine.CostResultWithErrors, error) {
			return &engine.CostResultWithErrors{Results: []engine.CostResult{
				identifiedDay("i-web", day, 7, true), identifiedDay("", day, 3, true),
			}}, nil
		},
		cfg: config.New(), dir: dir, project: "demo", stack: "dev",
	}
	cmd, stdout, stderr := dailyCmd(t, "--output", "json")
	require.ErrorContains(t, runDailyCollect(cmd, deps), "1 resources failed")
	assert.Contains(t, stdout.String(), `"keptDays":1`)
	assert.Contains(t, stderr.String(), "urn:web has no cloud id or ARN")

	series := dailySeries(t, dir)
	require.Len(t, series, 1)
	assert.InDelta(t, 10, series[0].Amount, 0)
}

// seedDailyV1 writes a version 1 daily file with one record.
func seedDailyV1(t *testing.T, dir, key, value string) {
	t.Helper()
	name, err := history.DailyFileNameFor("demo", "dev")
	require.NoError(t, err)
	db, err := bolt.Open(filepath.Join(dir, name), 0o600, nil)
	require.NoError(t, err)
	require.NoError(t, db.Update(func(tx *bolt.Tx) error {
		meta, metaErr := tx.CreateBucket([]byte("meta"))
		require.NoError(t, metaErr)
		require.NoError(t, meta.Put([]byte("daily_schema"), binary.BigEndian.AppendUint64(nil, 1)))
		points, pointsErr := tx.CreateBucket([]byte("daily_points"))
		require.NoError(t, pointsErr)
		return points.Put([]byte(key), []byte(value))
	}))
	require.NoError(t, db.Close())
}
