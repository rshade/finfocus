package viewmodel

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/engine"
)

func TestBudgetDisplaySafeSections(t *testing.T) {
	t.Parallel()
	assert.Empty(t, BuildBudgetDisplay(nil).FooterDisplay)
	assert.Empty(t, BuildBudgetDisplay(&engine.BudgetResult{}).Details)
	result := &engine.BudgetResult{
		Budgets: []*pbc.Budget{
			nil,
			{Id: "incomplete"},
			{
				Id:     "fallback",
				Amount: &pbc.BudgetAmount{Limit: 100.1234, Currency: "USD"},
				Status: &pbc.BudgetStatus{
					CurrentSpend:    75.6789,
					ForecastedSpend: 90.1234,
					PercentageUsed:  75.5856,
					Health:          pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_WARNING,
				},
				Thresholds: []*pbc.BudgetThreshold{
					{Percentage: 75, Triggered: true},
					{Percentage: 100, Triggered: true},
					{Percentage: 110},
				},
			},
			{
				Name:   "disabled",
				Amount: &pbc.BudgetAmount{Limit: 0},
				Status: &pbc.BudgetStatus{CurrentSpend: 900},
			},
		},
	}
	display := BuildBudgetDisplay(result)
	assert.Equal(t, "Budget: OK $75.68 / $100.12 (75.6%)", display.FooterDisplay)
	require.Len(t, display.Details, 2)
	assert.Equal(t, "fallback", display.Details[0].Name)
	assert.Equal(t, "$90.12", display.Details[0].ForecastedDisplay)
	assert.Equal(t, "75.6%", display.Details[0].UtilizationDisplay)
	require.Len(t, display.Details[0].Thresholds, 2)
	assert.False(t, display.Details[0].Thresholds[0].Critical)
	assert.True(t, display.Details[0].Thresholds[1].Critical)
	assert.Empty(t, display.Details[1].ForecastedDisplay)
	result.Summary = &engine.ExtendedBudgetSummary{
		OverallHealth: pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_WARNING,
		ByCurrency:    map[string]*pbc.BudgetSummary{"USD": {}, "EUR": {}},
	}
	mixed := BuildBudgetDisplay(result)
	assert.Equal(t, "Budget: WARNING", mixed.FooterDisplay)
	assert.Empty(t, mixed.AmountsDisplay)
	result.Summary = nil
	result.Budgets = result.Budgets[3:]
	assert.Equal(t, "Budget: OK", BuildBudgetDisplay(result).FooterDisplay)
}

func TestBudgetDisplayHeadlineAmounts(t *testing.T) {
	t.Parallel()

	entry := func(id string, spend, limit float64, health pbc.BudgetHealthStatus) *pbc.Budget {
		return &pbc.Budget{
			Id:     id,
			Name:   id,
			Amount: &pbc.BudgetAmount{Limit: limit, Currency: "USD"},
			Status: &pbc.BudgetStatus{CurrentSpend: spend, PercentageUsed: spend / limit * 100, Health: health},
		}
	}
	global := entry("global", 120, 500, pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_OK)
	aws := entry("aws", 120, 300, pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_OK)
	typ := entry("type", 76, 80, pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_CRITICAL)
	summary := &engine.ExtendedBudgetSummary{
		OverallHealth: pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_CRITICAL,
		ByCurrency:    map[string]*pbc.BudgetSummary{"USD": {}},
	}

	scoped := BuildBudgetDisplay(&engine.BudgetResult{
		Budgets:  []*pbc.Budget{global, aws, typ},
		Summary:  summary,
		Headline: global,
	})
	assert.Equal(t, "Budget: CRITICAL $120.00 / $500.00 (24.0%)", scoped.FooterDisplay,
		"amounts come from the global budget, not the sum of overlapping scopes")
	require.Len(t, scoped.Details, 3)

	hidden := BuildBudgetDisplay(&engine.BudgetResult{
		Budgets:  []*pbc.Budget{aws},
		Summary:  summary,
		Headline: global,
	})
	assert.Equal(t, "Budget: CRITICAL $120.00 / $500.00 (24.0%)", hidden.FooterDisplay,
		"a selection that hides the global entry keeps the global footer")
	require.Len(t, hidden.Details, 1)

	none := BuildBudgetDisplay(&engine.BudgetResult{Summary: summary, Headline: global})
	assert.Equal(t, "Budget: CRITICAL $120.00 / $500.00 (24.0%)", none.FooterDisplay,
		"a selection that lists nothing keeps the footer")
	assert.Empty(t, none.Details)

	summed := BuildBudgetDisplay(&engine.BudgetResult{Budgets: []*pbc.Budget{aws, typ}, Summary: summary})
	assert.Equal(t, "Budget: CRITICAL $196.00 / $380.00 (51.6%)", summed.FooterDisplay,
		"without a headline the footer sums, as before")
}

func TestBudgetDisplayGroupsConfigScopesByKind(t *testing.T) {
	t.Parallel()

	scoped := func(scope string) *pbc.Budget {
		return &pbc.Budget{
			Id:       scope,
			Name:     scope,
			Source:   "config",
			Metadata: map[string]string{engine.BudgetScopeMetadataKey: scope},
			Amount:   &pbc.BudgetAmount{Limit: 100, Currency: "USD"},
			Status:   &pbc.BudgetStatus{},
		}
	}
	groups := func(display BudgetDisplay) []string {
		names := make([]string, 0, len(display.Details))
		for _, detail := range display.Details {
			names = append(names, detail.GroupDisplay)
		}
		return names
	}

	every := BuildBudgetDisplay(&engine.BudgetResult{Budgets: []*pbc.Budget{
		scoped("global"), scoped("provider:aws"), scoped("provider:azure"),
		scoped("tag:team:platform"), scoped("type:aws:ec2/instance:Instance"),
	}})
	assert.Equal(t, []string{"Global", "Providers", "Providers", "Tags", "Types"}, groups(every))

	oneKind := BuildBudgetDisplay(&engine.BudgetResult{Budgets: []*pbc.Budget{
		scoped("provider:aws"), scoped("provider:azure"),
	}})
	assert.Equal(t, []string{"", ""}, groups(oneKind), "a single kind needs no headings")

	plugin := BuildBudgetDisplay(&engine.BudgetResult{Budgets: []*pbc.Budget{
		{Id: "team", Amount: &pbc.BudgetAmount{Limit: 10}, Status: &pbc.BudgetStatus{}},
		{Id: "org", Amount: &pbc.BudgetAmount{Limit: 20}, Status: &pbc.BudgetStatus{}},
	}})
	assert.Equal(t, []string{"", ""}, groups(plugin), "plugin budgets have no scope and stay ungrouped")
}

func TestBudgetDisplayFooterNoteNamesTheHeadline(t *testing.T) {
	t.Parallel()

	entry := func(id string, currency string) *pbc.Budget {
		return &pbc.Budget{
			Id:     id,
			Amount: &pbc.BudgetAmount{Limit: 100, Currency: currency},
			Status: &pbc.BudgetStatus{CurrentSpend: 10, Health: pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_OK},
		}
	}
	global, aws, typ := entry("global", "USD"), entry("aws", "USD"), entry("type", "USD")
	all := []*pbc.Budget{global, aws, typ}
	summary := engine.CalculateExtendedSummary(context.Background(), all)

	scoped := BuildBudgetDisplay(&engine.BudgetResult{Budgets: all, Summary: summary, Headline: global})
	assert.Equal(t, "Spend and limit are the global budget's. Health is the worst of 3 budget scopes.",
		scoped.FooterNote)

	selected := BuildBudgetDisplay(&engine.BudgetResult{
		Budgets: []*pbc.Budget{aws}, Summary: summary, Headline: global,
	})
	assert.Equal(t, scoped.FooterNote, selected.FooterNote, "the note counts every scope, not only those listed")

	mixedSummary := engine.CalculateExtendedSummary(context.Background(), []*pbc.Budget{global, entry("eur", "EUR")})
	mixed := BuildBudgetDisplay(&engine.BudgetResult{Budgets: all, Summary: mixedSummary, Headline: global})
	assert.Empty(t, mixed.AmountsDisplay)
	assert.Equal(t, "Health is the worst of 2 budget scopes.", mixed.FooterNote,
		"without amounts the note speaks only to health")

	globalOnly := engine.CalculateExtendedSummary(context.Background(), []*pbc.Budget{global})
	assert.Empty(t, BuildBudgetDisplay(&engine.BudgetResult{
		Budgets: []*pbc.Budget{global}, Summary: globalOnly, Headline: global,
	}).FooterNote, "one scope needs no note")

	assert.Empty(t, BuildBudgetDisplay(&engine.BudgetResult{Budgets: all, Summary: summary}).FooterNote,
		"plugin budgets sum their amounts, so the note does not apply")
}
