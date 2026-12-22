package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/tui"
)

func TestRenderEstimateResultTable_CostBreakdown(t *testing.T) {
	t.Parallel()

	result := &engine.EstimateResult{
		Resource: &engine.ResourceDescriptor{Provider: "aws", Type: "aws:ec2:Instance", ID: "i-1"},
		Baseline: &engine.CostResult{
			Monthly:           100,
			Currency:          "USD",
			Breakdown:         map[string]float64{"compute": 60, "storage": 40},
			BreakdownReported: true,
		},
		Modified: &engine.CostResult{
			Monthly:           150,
			Currency:          "USD",
			Breakdown:         map[string]float64{"compute": 100, "storage": 50},
			BreakdownReported: true,
		},
		TotalChange: 50,
	}

	var out bytes.Buffer
	require.NoError(t, renderEstimateResultTable(&out, result))
	text := out.String()
	assert.Contains(t, text, "Baseline:  $100.00/mo (USD)\n  compute: $60.00/mo\n  storage: $40.00/mo\n")
	assert.Contains(t, text, "Modified:  $150.00/mo (USD)\n  compute: $100.00/mo\n  storage: $50.00/mo\n")
}

func TestRenderEstimateResultTable_NoBreakdownUnchanged(t *testing.T) {
	t.Parallel()

	result := &engine.EstimateResult{
		Resource:    &engine.ResourceDescriptor{Provider: "aws", Type: "aws:ec2:Instance", ID: "i-1"},
		Baseline:    &engine.CostResult{Monthly: 100, Currency: "USD"},
		Modified:    &engine.CostResult{Monthly: 150, Currency: "USD"},
		TotalChange: 50,
	}

	var out bytes.Buffer
	require.NoError(t, renderEstimateResultTable(&out, result))
	text := out.String()
	assert.Contains(t, text, "Baseline:  $100.00/mo (USD)\nModified:  $150.00/mo (USD)\n")
}

// GetProjectedCost results without a breakdown carry core's made-up unit_price,
// an hourly rate that must not be printed as a monthly component.
func TestRenderEstimate_HidesTheMadeUpUnitPrice(t *testing.T) {
	t.Parallel()

	side := func(monthly float64) *engine.CostResult {
		return &engine.CostResult{Monthly: monthly, Currency: "USD", Breakdown: map[string]float64{"unit_price": 0.14}}
	}
	result := &engine.EstimateResult{
		Resource: &engine.ResourceDescriptor{ID: "i-1"}, Baseline: side(100), Modified: side(150), TotalChange: 50,
	}

	var out bytes.Buffer
	require.NoError(t, renderEstimateResultTable(&out, result))
	writeEstimateResourceDetail(&out, result)
	assert.NotContains(t, out.String(), "unit_price")
	assert.NotContains(t, out.String(), "Modified cost:")
}

func TestWriteEstimateResourceDetail_CostBreakdown(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	writeEstimateResourceDetail(&out, &engine.EstimateResult{
		Resource: &engine.ResourceDescriptor{ID: "i-1"},
		Modified: &engine.CostResult{
			Monthly: 150, Breakdown: map[string]float64{"storage": 50, "compute": 100},
			BreakdownReported: true,
		},
	})
	assert.Contains(t, out.String(), "    Modified cost:\n      compute: $100.00/mo\n      storage: $50.00/mo\n")
}

func TestRenderEstimateResultJSON_CarriesBreakdown(t *testing.T) {
	t.Parallel()

	result := &engine.EstimateResult{
		Resource: &engine.ResourceDescriptor{Provider: "aws", Type: "aws:ec2:Instance", ID: "i-1"},
		Baseline: &engine.CostResult{
			Monthly:           100,
			Currency:          "USD",
			Breakdown:         map[string]float64{"compute": 60, "storage": 40},
			BreakdownReported: true,
		},
		Modified: &engine.CostResult{
			Monthly:           150,
			Currency:          "USD",
			Breakdown:         map[string]float64{"compute": 100, "storage": 50},
			BreakdownReported: true,
		},
		TotalChange: 50,
	}

	var out bytes.Buffer
	require.NoError(t, renderEstimateResultJSON(&out, result))

	var decoded struct {
		Baseline struct {
			Breakdown map[string]float64 `json:"breakdown"`
		} `json:"baseline"`
		Modified struct {
			Breakdown map[string]float64 `json:"breakdown"`
		} `json:"modified"`
	}
	require.NoError(t, json.Unmarshal(out.Bytes(), &decoded))
	assert.Equal(t, map[string]float64{"compute": 60, "storage": 40}, decoded.Baseline.Breakdown)
	assert.Equal(t, map[string]float64{"compute": 100, "storage": 50}, decoded.Modified.Breakdown)
}

func TestInteractiveEstimateFinalOutput_CarriesBreakdown(t *testing.T) {
	t.Parallel()

	resource := &engine.ResourceDescriptor{Provider: "aws", Type: "aws:ec2:Instance", ID: "i-1"}
	model := tui.NewEstimateModel(context.Background(), resource, &engine.EstimateResult{
		Resource: resource,
		Baseline: &engine.CostResult{
			Monthly: 100, Currency: "USD", Breakdown: map[string]float64{"compute": 60, "storage": 40},
			BreakdownReported: true,
		},
		Modified: &engine.CostResult{
			Monthly: 150, Currency: "USD", Breakdown: map[string]float64{"compute": 100, "storage": 50},
			BreakdownReported: true,
		},
		TotalChange: 50,
	})
	final := model.GetResult()

	var table bytes.Buffer
	require.NoError(t, renderEstimateResultTable(&table, final))
	assert.Contains(t, table.String(), "Baseline:  $100.00/mo (USD)\n  compute: $60.00/mo\n  storage: $40.00/mo\n")
	assert.Contains(t, table.String(), "Modified:  $150.00/mo (USD)\n  compute: $100.00/mo\n  storage: $50.00/mo\n")

	var document bytes.Buffer
	require.NoError(t, renderEstimateResultJSON(&document, final))
	var decoded engine.EstimateResult
	require.NoError(t, json.Unmarshal(document.Bytes(), &decoded))
	assert.Equal(t, map[string]float64{"compute": 60, "storage": 40}, decoded.Baseline.Breakdown)
	assert.Equal(t, map[string]float64{"compute": 100, "storage": 50}, decoded.Modified.Breakdown)
}
