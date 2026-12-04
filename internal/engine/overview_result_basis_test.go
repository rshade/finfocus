package engine

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOverviewResult_FailedLookupKeepsOtherBasis(t *testing.T) {
	t.Parallel()
	dr := DateRange{Start: time.Now().Add(-48 * time.Hour), End: time.Now()}
	ok := func(monthly, total float64) *CostResultWithErrors {
		return &CostResultWithErrors{Results: []CostResult{{Monthly: monthly, TotalCost: total, Currency: "USD"}}}
	}
	enrich := func(urn string, m *mockEnricher) OverviewRow {
		row := OverviewRow{URN: urn, Type: "aws:ec2/instance:Instance", Status: StatusActive}
		enrichOverviewRow(context.Background(), &row, m, dr)
		return row
	}
	a := enrich("urn:a", &mockEnricher{actualErr: errors.New("billing down"), projectedResult: ok(40, 0)})
	b := enrich("urn:b", &mockEnricher{actualResult: ok(0, 2), projectedResult: ok(5, 0)})
	c := enrich("urn:c", &mockEnricher{actualResult: ok(0, 3), projectedErr: errors.New("pricing down")})

	res := ComputeOverviewResult([]OverviewRow{a, b, c}, 2)
	assert.InDelta(t, 45.0, res.Summary.TotalProjected, 1e-9)
	assert.InDelta(t, 5.0, res.Summary.TotalActual, 1e-9)
	assert.Equal(t, TotalCoverage{Priced: 2, Unpriced: 1}, res.Summary.ProjectedCoverage)
	assert.Equal(t, TotalCoverage{Priced: 2, Unpriced: 1}, res.Summary.ActualCoverage)
	assert.Equal(t, "ERR", res.Rows[0].ActualDisplay)
	assert.Equal(t, "$40.00", res.Rows[0].ProjectedDisplay)
	assert.Equal(t, "$3.00", res.Rows[2].ActualDisplay)
	assert.Equal(t, "ERR", res.Rows[2].ProjectedDisplay)
	assert.Len(t, res.Summary.Errors, 2)
}

func lookupErr(urn, msg string) *OverviewRowError {
	return &OverviewRowError{URN: urn, ErrorType: ErrorTypeNetwork, Message: msg}
}

func TestOverviewResult_BothLookupsFailed(t *testing.T) {
	t.Parallel()
	dr := DateRange{Start: time.Now().Add(-48 * time.Hour), End: time.Now()}
	row := OverviewRow{URN: "urn:both", Type: "aws:ec2/instance:Instance", Status: StatusActive}
	enrichOverviewRow(context.Background(), &row, &mockEnricher{
		actualErr:    errors.New("billing down"),
		projectedErr: errors.New("pricing down"),
	}, dr)

	res := ComputeOverviewResult([]OverviewRow{row}, 2)
	assert.Equal(t, "ERR", res.Rows[0].ActualDisplay)
	assert.Equal(t, "ERR", res.Rows[0].ProjectedDisplay)
	assert.True(t, res.Rows[0].HasError)
	assert.Equal(t, TotalCoverage{Unpriced: 1}, res.Summary.ActualCoverage)
	assert.Equal(t, TotalCoverage{Unpriced: 1}, res.Summary.ProjectedCoverage)
	require.Len(t, res.Summary.Errors, 2)
	assert.Contains(t, res.Summary.Errors[0].Message, "billing down")
	assert.Contains(t, res.Summary.Errors[1].Message, "pricing down")
}

func TestOverviewResult_ErrorWithoutBasisFailsBoth(t *testing.T) {
	t.Parallel()
	row := OverviewRow{
		URN: "urn:err", Type: "aws:ec2/instance:Instance", Status: StatusActive,
		ActualCost:    &ActualCostData{MTDCost: 4, Currency: "USD"},
		ProjectedCost: &ProjectedCostData{MonthlyCost: 8, Currency: "USD"},
		Error:         lookupErr("urn:err", "boom"),
	}
	priced := OverviewRow{
		URN: "urn:ok", Type: "aws:ec2/instance:Instance", Status: StatusActive,
		ActualCost:    &ActualCostData{MTDCost: 1, Currency: "USD"},
		ProjectedCost: &ProjectedCostData{MonthlyCost: 2, Currency: "USD"},
	}

	assert.True(t, row.ActualLookupFailed())
	assert.True(t, row.ProjectedLookupFailed())
	assert.False(t, row.CountsProjected())

	res := ComputeOverviewResult([]OverviewRow{row, priced}, 2)
	assert.Equal(t, "ERR", res.Rows[0].ActualDisplay)
	assert.Equal(t, "ERR", res.Rows[0].ProjectedDisplay)
	assert.Equal(t, "-", res.Rows[0].DeltaDisplay)
	assert.Equal(t, "-", res.Rows[0].DriftDisplay)
	assert.InDelta(t, 1.0, res.Summary.TotalActual, 1e-9)
	assert.InDelta(t, 2.0, res.Summary.TotalProjected, 1e-9)
	assert.Equal(t, TotalCoverage{Priced: 1, Unpriced: 1}, res.Summary.ActualCoverage)
	assert.Equal(t, TotalCoverage{Priced: 1, Unpriced: 1}, res.Summary.ProjectedCoverage)
	require.Len(t, res.Summary.Errors, 1)
	assert.Equal(t, "boom", res.Summary.Errors[0].Message)
}

func TestOverviewResult_FailedLookupHidesRecommendations(t *testing.T) {
	t.Parallel()
	failure := lookupErr("urn:a", "billing down")
	row := OverviewRow{
		URN: "urn:a", Type: "aws:ec2/instance:Instance", Status: StatusActive,
		ProjectedCost:   &ProjectedCostData{MonthlyCost: 40, Currency: "USD"},
		Recommendations: []Recommendation{{ResourceID: "urn:a", EstimatedSavings: 12, Currency: "USD"}},
		ActualError:     failure,
		Error:           failure,
	}

	res := ComputeOverviewResult([]OverviewRow{row}, 2)
	assert.Equal(t, "$40.00", res.Rows[0].ProjectedDisplay)
	assert.Equal(t, "-", res.Rows[0].RecsDisplay)
	assert.Equal(t, 1, res.Rows[0].ActiveRecs)
	assert.InDelta(t, 0.0, res.Summary.TotalSavings, 1e-9)
}

func TestCalculateRowDelta_FailedBasis(t *testing.T) {
	t.Parallel()
	updating := func(mutate func(*OverviewRow)) OverviewRow {
		row := OverviewRow{
			URN: "urn:upd", Type: "aws:ec2/instance:Instance", Status: StatusUpdating,
			ProjectedCost: &ProjectedCostData{MonthlyCost: 40, Currency: "USD"},
			PropertyDiffs: []PropertyDiff{{Key: "instanceType", OldValue: "t3.small", NewValue: "t3.large"}},
		}
		mutate(&row)
		return row
	}
	actualFailed := func(row *OverviewRow) {
		row.ActualError = lookupErr(row.URN, "billing down")
		row.Error = row.ActualError
	}

	tests := []struct {
		name        string
		row         OverviewRow
		wantDelta   float64
		wantOK      bool
		wantDisplay string
	}{
		{
			name:        "actual failed without a baseline",
			row:         updating(actualFailed),
			wantDisplay: "-",
		},
		{
			name: "actual failed with a baseline",
			row: updating(func(row *OverviewRow) {
				actualFailed(row)
				row.BaselineProjectedCost = &ProjectedCostData{MonthlyCost: 10, Currency: "USD"}
			}),
			wantDelta:   30,
			wantOK:      true,
			wantDisplay: "+$30.00",
		},
		{
			name: "projected failed",
			row: updating(func(row *OverviewRow) {
				row.ProjectedError = lookupErr(row.URN, "pricing down")
				row.Error = row.ProjectedError
				row.BaselineProjectedCost = &ProjectedCostData{MonthlyCost: 10, Currency: "USD"}
			}),
			wantDisplay: "-",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			delta, ok := CalculateRowDelta(tt.row, 2)
			assert.Equal(t, tt.wantOK, ok)
			assert.InDelta(t, tt.wantDelta, delta, 1e-9)

			res := ComputeOverviewResult([]OverviewRow{tt.row}, 2)
			assert.Equal(t, tt.wantDisplay, res.Rows[0].DeltaDisplay)
			assert.InDelta(t, tt.wantDelta, res.Summary.TotalDelta, 1e-9)
		})
	}
}

func TestOverviewSpotItems_ActualFailureKeepsSpotShare(t *testing.T) {
	t.Parallel()
	spot := spotOverviewRow("urn:spot", PricingCategoryDynamic, 0.2)
	spot.Status = StatusActive
	spot.ActualError = lookupErr(spot.URN, "billing down")
	spot.Error = spot.ActualError
	plain := spotOverviewRow("urn:plain", PricingCategoryStandard, 0)
	plain.Status = StatusActive
	failed := spotOverviewRow("urn:failed", PricingCategoryDynamic, 0.9)
	failed.Status = StatusActive
	failed.ProjectedError = lookupErr(failed.URN, "pricing down")
	failed.Error = failed.ProjectedError

	rows := []OverviewRow{spot, plain, failed}
	items := overviewSpotItems(rows)
	require.Len(t, items, 2)
	assert.InDelta(t, 25.0, items[0].Cost, 1e-9)

	res := ComputeOverviewResult(rows, 2)
	require.NotNil(t, res.Summary.Spot)
	assert.Equal(t, 1, res.Summary.Spot.SpotResources)
	assert.InDelta(t, 50.0, res.Summary.Spot.TotalCost, 1e-9)
	assert.InDelta(t, res.Summary.TotalProjected, res.Summary.Spot.TotalCost, 1e-9)
	assert.NotEmpty(t, res.Rows[0].SpotDisplay)
	assert.Empty(t, res.Rows[2].SpotDisplay)
}

func TestBuildOverviewJSONOutput_FailedLookupBasis(t *testing.T) {
	t.Parallel()
	dr := DateRange{Start: time.Now().Add(-48 * time.Hour), End: time.Now()}
	row := OverviewRow{URN: "urn:a", Type: "aws:ec2/instance:Instance", Status: StatusActive}
	enrichOverviewRow(context.Background(), &row, &mockEnricher{
		actualErr: errors.New("billing down"),
		projectedResult: &CostResultWithErrors{
			Results: []CostResult{{Monthly: 40, Currency: "USD"}},
		},
	}, dr)
	both := OverviewRow{URN: "urn:b", Type: "aws:ec2/instance:Instance", Status: StatusActive}
	enrichOverviewRow(context.Background(), &both, &mockEnricher{
		actualErr:    errors.New("billing down"),
		projectedErr: errors.New("pricing down"),
	}, dr)

	result := ComputeOverviewResult([]OverviewRow{row, both}, 2)
	output, err := BuildOverviewJSONOutput(context.Background(), result, StackContext{StackName: "dev"}, nil)
	require.NoError(t, err)

	require.Len(t, output.Resources, 2)
	assert.Equal(t, "ERR", output.Resources[0].Display.Actual)
	assert.Equal(t, "$40.00", output.Resources[0].Display.Projected)
	require.NotNil(t, output.Resources[0].Error)
	assert.Contains(t, output.Resources[0].Error.Message, "billing down")
	require.NotNil(t, output.Resources[1].Error)
	assert.Contains(t, output.Resources[1].Error.Message, "billing down")

	require.Len(t, output.Errors, 3)
	for _, rowErr := range output.Errors {
		assert.NotEmpty(t, rowErr.URN)
		assert.NotEmpty(t, rowErr.Message)
	}

	encoded, err := json.Marshal(output)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), "actualError")
	assert.NotContains(t, string(encoded), "projectedError")
}
