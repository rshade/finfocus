package cli

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
)

func tagBudget(selector string, priority int, amount float64) config.TagBudget {
	return config.TagBudget{
		Selector:     selector,
		Priority:     priority,
		ScopedBudget: config.ScopedBudget{Amount: amount, Currency: "USD"},
	}
}

func tagSpendBySelector(result *engine.ScopedBudgetResult) map[string]float64 {
	out := make(map[string]float64, len(result.ByTag))
	for _, status := range result.ByTag {
		out[status.ScopeKey] = status.CurrentSpend
	}
	return out
}

func TestEvaluateScopedBudgets_TagAllocation(t *testing.T) {
	t.Parallel()

	const ec2 = "aws:ec2/instance:Instance"
	costs := []engine.CostResult{
		{ResourceID: "urn:web", ResourceType: ec2, Currency: "USD", Monthly: 100, TotalCost: 40},
		{ResourceID: "urn:db", ResourceType: ec2, Currency: "USD", Monthly: 50, TotalCost: 20},
		{ResourceID: "urn:untagged", ResourceType: ec2, Currency: "USD", Monthly: 25, TotalCost: 10},
	}
	tags := map[string]map[string]string{
		"urn:web": {"team": "platform", "env": "prod"},
		"urn:db":  {"team": "data", "env": "prod"},
	}

	tests := []struct {
		name         string
		budgets      []config.TagBudget
		basis        engine.SpendBasis
		wantSpend    map[string]float64
		wantWarnings int
	}{
		{
			name:      "selector receives the cost of matching resources",
			budgets:   []config.TagBudget{tagBudget("team:platform", 100, 80)},
			basis:     engine.SpendBasisFullPeriod,
			wantSpend: map[string]float64{"team:platform": 100},
		},
		{
			name:      "month to date counts total cost",
			budgets:   []config.TagBudget{tagBudget("team:platform", 100, 80)},
			basis:     engine.SpendBasisMonthToDate,
			wantSpend: map[string]float64{"team:platform": 40},
		},
		{
			name: "the highest priority match takes the whole cost",
			budgets: []config.TagBudget{
				tagBudget("env:prod", 50, 500),
				tagBudget("team:platform", 100, 80),
			},
			basis:     engine.SpendBasisFullPeriod,
			wantSpend: map[string]float64{"team:platform": 100, "env:prod": 50},
		},
		{
			name:      "wildcard selector",
			budgets:   []config.TagBudget{tagBudget("team:*", 10, 500)},
			basis:     engine.SpendBasisFullPeriod,
			wantSpend: map[string]float64{"team:*": 150},
		},
		{
			name: "a priority tie goes to the first selector alphabetically, with a warning",
			budgets: []config.TagBudget{
				tagBudget("team:platform", 100, 80),
				tagBudget("env:prod", 100, 500),
			},
			basis:        engine.SpendBasisFullPeriod,
			wantSpend:    map[string]float64{"env:prod": 150, "team:platform": 0},
			wantWarnings: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := &config.BudgetsConfig{
				Global: &config.ScopedBudget{Amount: 10000, Currency: "USD"},
				Tags:   tt.budgets,
			}
			eval := engine.NewScopedBudgetEvaluator(cfg)
			spend := budgetSpend{Results: costs, Basis: tt.basis, Tags: tags}

			result := evaluateScopedBudgets(context.Background(), eval, cfg, spend, BudgetFlagOverrides{})

			got := tagSpendBySelector(result)
			require.Len(t, got, len(tt.wantSpend))
			for selector, want := range tt.wantSpend {
				assert.InDelta(t, want, got[selector], 1e-9, selector)
			}
			assert.Len(t, result.Warnings, tt.wantWarnings)
		})
	}
}

func TestEvaluateScopedBudgets_TagBudgetExceeds(t *testing.T) {
	t.Parallel()

	cfg := &config.BudgetsConfig{
		Global: &config.ScopedBudget{Amount: 10000, Currency: "USD"},
		Tags:   []config.TagBudget{tagBudget("team:platform", 100, 5)},
	}
	spend := budgetSpend{
		Results: []engine.CostResult{{
			ResourceID: "urn:web", ResourceType: "aws:ec2/instance:Instance", Currency: "USD", Monthly: 7.59,
		}},
		Basis: engine.SpendBasisFullPeriod,
		Tags:  map[string]map[string]string{"urn:web": {"team": "platform"}},
	}

	result := evaluateScopedBudgets(
		context.Background(), engine.NewScopedBudgetEvaluator(cfg), cfg, spend, BudgetFlagOverrides{},
	)

	require.Len(t, result.ByTag, 1)
	assert.True(t, result.ByTag[0].IsOverBudget())
	assert.True(t, result.HasCriticalBudgets())
	assert.Contains(t, result.CriticalScopes, "tag:team:platform")
}

func TestEvaluateScopedBudgets_DisabledTagBudgetTakesNoCost(t *testing.T) {
	t.Parallel()

	cfg := &config.BudgetsConfig{
		Global: &config.ScopedBudget{Amount: 10000, Currency: "USD"},
		Tags:   []config.TagBudget{tagBudget("env:prod", 100, 0), tagBudget("team:platform", 10, 80)},
	}
	spend := budgetSpend{
		Results: []engine.CostResult{{
			ResourceID: "urn:web", ResourceType: "aws:ec2/instance:Instance", Currency: "USD", Monthly: 100,
		}},
		Basis: engine.SpendBasisFullPeriod,
		Tags:  map[string]map[string]string{"urn:web": {"team": "platform", "env": "prod"}},
	}

	result := evaluateScopedBudgets(
		context.Background(), engine.NewScopedBudgetEvaluator(cfg), cfg, spend, BudgetFlagOverrides{},
	)

	assert.Equal(t, map[string]float64{"team:platform": 100}, tagSpendBySelector(result))
}

func TestMonthToDateSpendCarriesTagsOfThePricedRequest(t *testing.T) {
	t.Parallel()

	tagged := func(team string) []engine.ResourceDescriptor {
		return []engine.ResourceDescriptor{{
			ID: "urn:web", Type: "aws:ec2/instance:Instance",
			Properties: map[string]any{"tags": map[string]any{"team": team}},
		}}
	}
	requestFor := windowRequest(func(_ context.Context, from, to time.Time) (engine.ActualCostRequest, error) {
		return engine.ActualCostRequest{From: from, To: to, Resources: tagged("month")}, nil
	})
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)

	t.Run("shown window is the month to date", func(t *testing.T) {
		t.Parallel()
		shown := engine.ActualCostRequest{From: startOfMonth(now), Resources: tagged("shown")}

		spend, err := monthToDateSpend(context.Background(), io.Discard, &windowFetcher{}, costActualParams{},
			requestFor, shown, nil, 0, now)

		require.NoError(t, err)
		assert.Equal(t, map[string]map[string]string{"urn:web": {"team": "shown"}}, spend.Tags)
	})

	t.Run("month to date is priced separately", func(t *testing.T) {
		t.Parallel()
		shown := engine.ActualCostRequest{From: now.AddDate(0, -3, 0), Resources: tagged("shown")}

		spend, err := monthToDateSpend(context.Background(), io.Discard, &windowFetcher{}, costActualParams{},
			requestFor, shown, nil, 0, now)

		require.NoError(t, err)
		assert.Equal(t, map[string]map[string]string{"urn:web": {"team": "month"}}, spend.Tags)
	})
}

func TestOverviewBudgetSpendReadsProjectedTags(t *testing.T) {
	t.Parallel()

	priced := &engine.ProjectedCostData{MonthlyCost: 10, Currency: "USD"}
	rows := []engine.OverviewRow{
		{
			URN: "urn:updated", Type: "aws:ec2/instance:Instance", ProjectedCost: priced,
			Properties:          map[string]any{"tags": map[string]any{"team": "before"}},
			ProjectedProperties: map[string]any{"tags": map[string]any{"team": "after"}},
		},
		{
			URN: "urn:active", Type: "aws:ec2/instance:Instance", ProjectedCost: priced,
			Properties: map[string]any{"tags": map[string]any{"team": "platform"}},
		},
	}

	spend := overviewBudgetSpend(rows)

	assert.Equal(t, engine.SpendBasisFullPeriod, spend.Basis)
	assert.InDelta(t, 20, spend.Total, 1e-9)
	assert.Equal(t, map[string]map[string]string{
		"urn:updated": {"team": "after"},
		"urn:active":  {"team": "platform"},
	}, spend.Tags)
}

func TestMonthToDateSpendReusesPerResourceRowsWhenGrouped(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	resources := []engine.ResourceDescriptor{{
		ID: "urn:web", Type: "aws:ec2/instance:Instance",
		Properties: map[string]any{"tags": map[string]any{"team": "shown"}},
	}}
	shownResults := []engine.CostResult{{ResourceID: "urn:web", TotalCost: 12}}

	t.Run("month to date reuses the shown rows", func(t *testing.T) {
		t.Parallel()
		fetcher := &windowFetcher{}
		requestFor := windowRequest(func(_ context.Context, from, to time.Time) (engine.ActualCostRequest, error) {
			return engine.ActualCostRequest{From: from, To: to, GroupBy: "type"}, nil
		})
		shown := engine.ActualCostRequest{
			From: startOfMonth(now), GroupBy: "type", Resources: resources,
		}
		var warn bytes.Buffer

		spend, err := monthToDateSpend(context.Background(), &warn, fetcher, costActualParams{},
			requestFor, shown, shownResults, 0, now)

		require.NoError(t, err)
		assert.Empty(t, fetcher.requests)
		assert.Empty(t, warn.String())
		assert.Equal(t, shownResults, spend.Results)
		assert.InDelta(t, 12.0, spend.Total, 1e-9)
		assert.Equal(t, map[string]map[string]string{"urn:web": {"team": "shown"}}, spend.Tags)
	})

	t.Run("grouped month to date warns when shown query had pricing errors", func(t *testing.T) {
		t.Parallel()
		fetcher := &windowFetcher{}
		requestFor := windowRequest(func(_ context.Context, from, to time.Time) (engine.ActualCostRequest, error) {
			return engine.ActualCostRequest{From: from, To: to, GroupBy: "type"}, nil
		})
		shown := engine.ActualCostRequest{
			From: startOfMonth(now), GroupBy: "type", Resources: resources,
		}
		var warn bytes.Buffer

		spend, err := monthToDateSpend(context.Background(), &warn, fetcher, costActualParams{},
			requestFor, shown, shownResults, 2, now)

		require.NoError(t, err)
		assert.Empty(t, fetcher.requests)
		assert.Equal(t, "Warning: 2 resource(s) could not be priced for the month-to-date budget; "+
			"budget totals may be incomplete.\n", warn.String())
		assert.Equal(t, shownResults, spend.Results)
		assert.InDelta(t, 12.0, spend.Total, 1e-9)
		assert.Equal(t, map[string]map[string]string{"urn:web": {"team": "shown"}}, spend.Tags)
	})

	t.Run("a grouped window outside the month still fetches per resource", func(t *testing.T) {
		t.Parallel()
		fetcher := &windowFetcher{}
		requestFor := windowRequest(func(_ context.Context, from, to time.Time) (engine.ActualCostRequest, error) {
			return engine.ActualCostRequest{From: from, To: to, GroupBy: "type", Resources: resources}, nil
		})
		shown := engine.ActualCostRequest{
			From: now.AddDate(0, -3, 0), GroupBy: "type", Resources: resources,
		}

		_, err := monthToDateSpend(context.Background(), io.Discard, fetcher, costActualParams{},
			requestFor, shown, shownResults, 0, now)

		require.NoError(t, err)
		require.Len(t, fetcher.requests, 1)
		assert.Empty(t, fetcher.requests[0].GroupBy)
	})
}
