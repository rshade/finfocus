package viewmodel

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/rshade/finfocus/internal/engine"
)

func TestBuildOverviewDetailDisplay_ProjectedBreakdownComponents(t *testing.T) {
	t.Parallel()

	row := engine.OverviewRowResult{
		ProjectedCost: &engine.ProjectedCostData{
			MonthlyCost: 100,
			Currency:    "USD",
			Breakdown:   map[string]float64{"compute": 60, "storage": 40},
		},
	}
	display := BuildOverviewDetailDisplay(row, 15, true)
	assert.Equal(t, []CostBreakdown{
		{Name: "compute", CostDisplay: "$60.00"},
		{Name: "storage", CostDisplay: "$40.00"},
	}, display.ProjectedBreakdown)
}

func TestBuildEstimateDisplay_CostBreakdown(t *testing.T) {
	t.Parallel()

	withBreakdown := BuildEstimateDisplay(context.Background(), nil, &engine.EstimateResult{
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
	}, nil, EstimateInputContext{})

	assert.Equal(t, []CostBreakdown{
		{Name: "compute", CostDisplay: "$60.00"},
		{Name: "storage", CostDisplay: "$40.00"},
	}, withBreakdown.BaselineBreakdown)
	assert.Equal(t, []CostBreakdown{
		{Name: "compute", CostDisplay: "$100.00"},
		{Name: "storage", CostDisplay: "$50.00"},
	}, withBreakdown.ModifiedBreakdown)

	withoutBreakdown := BuildEstimateDisplay(context.Background(), nil, &engine.EstimateResult{
		Baseline:    &engine.CostResult{Monthly: 100, Currency: "USD"},
		Modified:    &engine.CostResult{Monthly: 150, Currency: "USD"},
		TotalChange: 50,
	}, nil, EstimateInputContext{})
	assert.Nil(t, withoutBreakdown.BaselineBreakdown)
	assert.Nil(t, withoutBreakdown.ModifiedBreakdown)
}

func TestBuildEstimateDisplay_BreakdownUsesTheEstimateCurrency(t *testing.T) {
	t.Parallel()

	display := BuildEstimateDisplay(context.Background(), nil, &engine.EstimateResult{
		Baseline: &engine.CostResult{
			Monthly: 100, Currency: "EUR", Breakdown: map[string]float64{"compute": 100},
			BreakdownReported: true,
		},
		Modified: &engine.CostResult{
			Monthly: 150, Currency: "EUR", Breakdown: map[string]float64{"compute": 150},
			BreakdownReported: true,
		},
	}, nil, EstimateInputContext{})
	assert.Equal(t, "€100.00/mo (EUR)", display.Baseline)
	assert.Equal(t, []CostBreakdown{{Name: "compute", CostDisplay: "€100.00"}}, display.BaselineBreakdown)
	assert.Equal(t, []CostBreakdown{{Name: "compute", CostDisplay: "€150.00"}}, display.ModifiedBreakdown)
}
