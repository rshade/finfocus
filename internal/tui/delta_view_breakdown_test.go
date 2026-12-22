package tui

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/rshade/finfocus/internal/engine"
)

func TestSnapshotPricing_KeepsThePluginBreakdown(t *testing.T) {
	t.Parallel()

	components := map[string]float64{"compute": 60, "storage": 40}
	kept := snapshotPricing(&engine.CostResult{Breakdown: components, BreakdownReported: true}).costResult(100, "USD")
	assert.Equal(t, components, kept.Breakdown)

	madeUp := snapshotPricing(&engine.CostResult{Breakdown: map[string]float64{"unit_price": 0.14}})
	assert.Nil(t, madeUp.costResult(100, "USD").Breakdown)
}

func TestGolden_EstimateBreakdown(t *testing.T) {
	t.Parallel()

	model := &EstimateModel{
		resource: &engine.ResourceDescriptor{Provider: "aws", Type: "aws:ec2/instance:Instance", ID: "web"},
	}
	model.applyResult(&engine.EstimateResult{
		Baseline: &engine.CostResult{
			Monthly: 100, Currency: "USD", Breakdown: map[string]float64{"compute": 60, "storage": 40},
			BreakdownReported: true,
		},
		Modified: &engine.CostResult{
			Monthly: 150, Currency: "USD", Breakdown: map[string]float64{"compute": 100, "storage": 50},
			BreakdownReported: true,
		},
	})
	testGolden(t, "estimate_breakdown", model.View().Content)
}

func TestEstimateView_BreakdownUsesTheEstimateCurrency(t *testing.T) {
	t.Parallel()

	side := func(monthly float64) *engine.CostResult {
		return &engine.CostResult{
			Monthly: monthly, Currency: "EUR", Breakdown: map[string]float64{"compute": monthly},
			BreakdownReported: true,
		}
	}
	model := &EstimateModel{resource: &engine.ResourceDescriptor{ID: "web"}}
	model.applyResult(&engine.EstimateResult{Baseline: side(100), Modified: side(150)})

	view := model.View().Content
	assert.Contains(t, view, "compute: €100.00/mo")
	assert.Contains(t, view, "compute: €150.00/mo")
}
