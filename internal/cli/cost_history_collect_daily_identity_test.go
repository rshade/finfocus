package cli

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
