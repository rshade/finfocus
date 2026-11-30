package engine

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
)

// planMonthly is the t3.large monthly estimate from issue #2271.
const planMonthly = 60.736

func TestEvaluateFullPeriodBasisIsDateIndependent(t *testing.T) {
	t.Parallel()

	days := []time.Time{
		time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC),
		time.Date(2026, 11, 15, 9, 0, 0, 0, time.UTC),
		time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC),
		time.Date(2026, 2, 1, 9, 0, 0, 0, time.UTC),
	}
	tests := []struct {
		name      string
		projected float64
		want      ThresholdStatusValue
	}{
		{name: "under budget", projected: planMonthly, want: ThresholdStatusOK},
		{name: "at budget", projected: 90, want: ThresholdStatusExceeded},
		{name: "over budget", projected: 95, want: ThresholdStatusExceeded},
	}
	budget := config.BudgetConfig{
		Amount: 90, Currency: "USD", Period: "monthly", ExitOnThreshold: true, ExitCode: 10,
		Alerts: []config.AlertConfig{{Threshold: 100, Type: config.AlertTypeForecasted}},
	}

	for _, tc := range tests {
		for _, day := range days {
			t.Run(tc.name+" "+day.Format(time.DateOnly), func(t *testing.T) {
				t.Parallel()
				eng := NewBudgetEngineWithTime(func() time.Time { return day })

				status, err := eng.Evaluate(budget, tc.projected, "USD", SpendBasisFullPeriod)

				require.NoError(t, err)
				assert.Equal(t, SpendBasisFullPeriod, status.Basis)
				assert.InDelta(t, tc.projected, status.ForecastedSpend, 1e-9)
				assert.InDelta(t, status.Percentage, status.ForecastPercentage, 1e-9)
				require.Len(t, status.Alerts, 1)
				assert.Equal(t, tc.want, status.Alerts[0].Status)
				assert.Equal(t, tc.want == ThresholdStatusExceeded, status.ShouldExit())
			})
		}
	}
}

func TestEvaluateMonthToDateBasisExtrapolates(t *testing.T) {
	t.Parallel()

	day19 := time.Date(2026, 11, 19, 20, 36, 0, 0, time.UTC)
	eng := NewBudgetEngineWithTime(func() time.Time { return day19 })

	status, err := eng.Evaluate(config.BudgetConfig{Amount: 100, Currency: "USD"}, 38, "USD", SpendBasisMonthToDate)

	require.NoError(t, err)
	assert.Equal(t, SpendBasisMonthToDate, status.Basis)
	assert.InDelta(t, 38.0/19*30, status.ForecastedSpend, 1e-9)
}

func TestScopedStatusForecastFollowsBasis(t *testing.T) {
	t.Parallel()

	budget := &config.ScopedBudget{
		Amount: 90, Currency: "USD",
		Alerts: []config.AlertConfig{{Threshold: 100, Type: config.AlertTypeForecasted}},
	}
	tagBudget := &config.TagBudget{Selector: "team:platform", ScopedBudget: *budget}
	build := map[string]func(SpendBasis) *ScopedBudgetStatus{
		"provider": func(b SpendBasis) *ScopedBudgetStatus {
			return CalculateProviderBudgetStatus("aws", budget, planMonthly, b)
		},
		"type": func(b SpendBasis) *ScopedBudgetStatus {
			return CalculateTypeBudgetStatus("aws:ec2/instance:Instance", budget, planMonthly, b)
		},
		"tag": func(b SpendBasis) *ScopedBudgetStatus {
			return CalculateTagBudgetStatus(tagBudget, planMonthly, b)
		},
	}

	for name, fn := range build {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			full := fn(SpendBasisFullPeriod)
			assert.Equal(t, SpendBasisFullPeriod, full.Basis)
			assert.InDelta(t, planMonthly, full.ForecastedSpend, 1e-9)
			assert.InDelta(t, full.Percentage, full.ForecastPercentage, 1e-9)
			require.Len(t, full.Alerts, 1)
			assert.Equal(t, ThresholdStatusOK, full.Alerts[0].Status)

			mtd := fn(SpendBasisMonthToDate)
			want, _ := calculateForecast(budget.Amount, planMonthly, mtd.EvaluatedAt)
			assert.InDelta(t, want, mtd.ForecastedSpend, 1e-9)
		})
	}
}

func TestSpendBasisCostOf(t *testing.T) {
	t.Parallel()

	result := CostResult{TotalCost: 38.16, Monthly: 61.13}
	assert.InDelta(t, 38.16, SpendBasisMonthToDate.CostOf(result), 1e-9)
	assert.InDelta(t, 61.13, SpendBasisFullPeriod.CostOf(result), 1e-9)
}

func TestBuildConfigBudgetResultForecastIsProjectedTotal(t *testing.T) {
	t.Parallel()

	result := BuildConfigBudgetResult(context.Background(), &config.BudgetsConfig{
		Global: &config.ScopedBudget{Amount: 90, Currency: "USD"},
	}, planMonthly)

	require.NotNil(t, result)
	require.Len(t, result.Budgets, 1)
	status := result.Budgets[0].GetStatus()
	assert.InDelta(t, planMonthly, status.GetForecastedSpend(), 1e-9)
	assert.InDelta(t, status.GetPercentageUsed(), status.GetPercentageForecasted(), 1e-9)
}
