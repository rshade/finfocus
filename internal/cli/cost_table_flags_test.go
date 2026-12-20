package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/cli"
	"github.com/rshade/finfocus/internal/engine"
)

func TestCostCommands_TableFlags(t *testing.T) {
	t.Parallel()

	projected := cli.NewCostProjectedCmd()
	breakdown := projected.Flags().Lookup("show-breakdown")
	require.NotNil(t, breakdown)
	assert.Equal(t, "bool", breakdown.Value.Type())
	assert.Equal(t, "false", breakdown.DefValue)

	actual := cli.NewCostActualCmd()
	for _, name := range []string{"show-breakdown", "show-confidence"} {
		flag := actual.Flags().Lookup(name)
		require.NotNil(t, flag, name)
		assert.Equal(t, "bool", flag.Value.Type())
		assert.Equal(t, "false", flag.DefValue)
	}
	estimate := actual.Flags().Lookup("estimate-confidence")
	require.NotNil(t, estimate)
}

func TestRenderActualCostOutput_TableFlags(t *testing.T) {
	t.Parallel()

	output := renderActual(t, "table", false, true, true)
	assert.Contains(t, output, "Confidence")
	assert.Contains(t, output, "HIGH")
	assert.Contains(t, output, "  ├─ compute")
	assert.Contains(t, output, "  └─ storage")

	confidenceOnly := renderActual(t, "table", false, false, true)
	assert.Contains(t, confidenceOnly, "Confidence")
	assert.Contains(t, confidenceOnly, "HIGH")
	assert.NotContains(t, confidenceOnly, "├─")

	breakdownOnly := renderActual(t, "table", false, true, false)
	assert.NotContains(t, breakdownOnly, "Confidence")
	assert.NotContains(t, breakdownOnly, "HIGH")
	assert.Contains(t, breakdownOnly, "  └─ storage")
}

func TestRenderActualCostOutput_EstimateConfidenceStillFillsTableColumn(t *testing.T) {
	t.Parallel()

	output := renderActual(t, "table", true, true, false)
	assert.Contains(t, output, "Confidence")
	assert.Contains(t, output, "HIGH")
	assert.Contains(t, output, "  ├─ compute")
}

func TestRenderActualCostOutput_JSONIgnoresTableFlags(t *testing.T) {
	t.Parallel()

	withFlags := renderActual(t, "json", false, true, true)
	withoutFlags := renderActual(t, "json", false, false, false)
	assert.Equal(t, withoutFlags, withFlags)
	assert.NotContains(t, withFlags, "├─")
	assert.NotContains(t, withFlags, `"high"`)

	kept := renderActual(t, "json", true, false, false)
	assert.Contains(t, kept, `"high"`)
	assert.NotContains(t, kept, "├─")

	withTableFlags := renderActual(t, "ndjson", false, true, true)
	baseline := renderActual(t, "ndjson", false, false, false)
	assert.Equal(t, baseline, withTableFlags)
	assert.NotContains(t, withTableFlags, "├─")
}

func TestRenderActualCostOutput_CalculatedWarning(t *testing.T) {
	t.Parallel()

	const warning = "Warning: costs after 2026-12-14 are calculated, not a bill."
	view := calculatedActualView()

	var tableOut, tableErr bytes.Buffer
	tableCmd := &cobra.Command{}
	tableCmd.SetOut(&tableOut)
	tableCmd.SetErr(&tableErr)
	require.NoError(t, cli.RenderActualCostOutput(
		context.Background(), tableCmd, "table", view, "", false, false, false,
	))
	assert.Contains(t, tableOut.String(), warning)
	assert.NotContains(t, tableErr.String(), "Warning:")

	var groupedOut bytes.Buffer
	grouped := &cobra.Command{}
	grouped.SetOut(&groupedOut)
	require.NoError(t, cli.RenderActualCostOutput(
		context.Background(), grouped, "table", view, "daily", false, false, false,
	))
	assert.Contains(t, groupedOut.String(), warning)

	var jsonOut, jsonErr bytes.Buffer
	jsonCmd := &cobra.Command{}
	jsonCmd.SetOut(&jsonOut)
	jsonCmd.SetErr(&jsonErr)
	require.NoError(t, cli.RenderActualCostOutput(
		context.Background(), jsonCmd, "json", view, "", false, false, false,
	))
	assert.NotContains(t, jsonOut.String(), "Warning:")
	assert.Contains(t, jsonErr.String(), warning)
	var decoded []engine.CostResult
	require.NoError(t, json.Unmarshal(jsonOut.Bytes(), &decoded))
	require.Len(t, decoded, 1)
	assert.InDelta(t, 2.7456, decoded[0].BilledCost, 1e-9)
	assert.InDelta(t, 0.5166, decoded[0].CalculatedCost, 1e-9)
	assert.Equal(t, "2026-12-14", decoded[0].BilledThrough)
	assert.Contains(t, decoded[0].Notes, "Billed through 2026-12-14; the rest is calculated, not a bill.")
	assert.NotContains(t, jsonOut.String(), `"warning"`)

	var ndjsonErr bytes.Buffer
	ndjsonCmd := &cobra.Command{}
	var ndjsonOut bytes.Buffer
	ndjsonCmd.SetOut(&ndjsonOut)
	ndjsonCmd.SetErr(&ndjsonErr)
	require.NoError(t, cli.RenderActualCostOutput(
		context.Background(), ndjsonCmd, "ndjson", view, "", false, false, false,
	))
	assert.NotContains(t, ndjsonOut.String(), "Warning:")
	assert.Contains(t, ndjsonOut.String(), `"billedThrough"`)
	assert.Contains(t, ndjsonErr.String(), warning)
}

func calculatedActualView() *engine.CostResultWithErrors {
	start := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	return &engine.CostResultWithErrors{
		Results: []engine.CostResult{{
			ResourceType:   "aws:ec2/instance:Instance",
			ResourceID:     "web",
			Adapter:        "aws-ce",
			Currency:       "USD",
			TotalCost:      3.2622,
			BilledCost:     2.7456,
			CalculatedCost: 0.5166,
			BilledThrough:  "2026-12-14",
			Hourly:         0.0104,
			Monthly:        7.592,
			DayRate:        0.2496,
			Notes: "Actual cost from 2026-12-04 to 2026-12-17. " +
				"Billed through 2026-12-14; the rest is calculated, not a bill.",
			StartDate: start,
			EndDate:   time.Date(2026, 12, 17, 1, 40, 0, 0, time.UTC),
		}},
	}
}

func renderActual(t *testing.T, format string, estimate, showBreakdown, showConfidence bool) string {
	t.Helper()
	cmd := &cobra.Command{}
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	err := cli.RenderActualCostOutput(
		context.Background(), cmd, format, projectedView(), "", estimate, showBreakdown, showConfidence,
	)
	require.NoError(t, err)
	return buf.String()
}

func projectedView() *engine.CostResultWithErrors {
	return &engine.CostResultWithErrors{
		Results: []engine.CostResult{{
			ResourceType: "aws:ec2/instance:Instance",
			ResourceID:   "web",
			Adapter:      "aws-plugin",
			Currency:     "USD",
			Monthly:      100,
			TotalCost:    100,
			CostPeriod:   "1 month",
			Confidence:   engine.ConfidenceHigh,
			Breakdown: map[string]float64{
				"storage": 40,
				"compute": 60,
				"":        9,
			},
		}},
	}
}
