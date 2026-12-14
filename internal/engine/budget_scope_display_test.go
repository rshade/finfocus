package engine_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
)

func fiveScopeResult() *engine.ScopedBudgetResult {
	basis := engine.SpendBasisFullPeriod
	global := engine.CalculateProviderBudgetStatus(
		"", &config.ScopedBudget{Amount: 500, Currency: "USD"}, 120, basis)
	global.ScopeType = engine.ScopeTypeGlobal
	tag := config.TagBudget{
		Selector:     "team:platform",
		ScopedBudget: config.ScopedBudget{Amount: 100},
	}
	return &engine.ScopedBudgetResult{
		Global: global,
		ByProvider: map[string]*engine.ScopedBudgetStatus{
			"azure": engine.CalculateProviderBudgetStatus("azure", &config.ScopedBudget{Amount: 150}, 0, basis),
			"aws":   engine.CalculateProviderBudgetStatus("aws", &config.ScopedBudget{Amount: 300}, 120, basis),
		},
		ByTag: []*engine.ScopedBudgetStatus{engine.CalculateTagBudgetStatus(&tag, 40, basis)},
		ByType: map[string]*engine.ScopedBudgetStatus{
			"aws:ec2/instance:Instance": engine.CalculateTypeBudgetStatus(
				"aws:ec2/instance:Instance", &config.ScopedBudget{Amount: 80}, 76, basis),
		},
	}
}

func TestBuildScopedBudgetResult_ConvertsEveryScopeInOrder(t *testing.T) {
	t.Parallel()

	result := engine.BuildScopedBudgetResult(context.Background(), fiveScopeResult(), nil)
	require.NotNil(t, result)
	require.Len(t, result.Budgets, 5)

	want := []struct{ id, name, scope string }{
		{"config-global", "Global Budget", "global"},
		{"config-provider-aws", "Provider: aws", "provider:aws"},
		{"config-provider-azure", "Provider: azure", "provider:azure"},
		{"config-tag-team:platform", "Tag: team:platform", "tag:team:platform"},
		{"config-type-aws:ec2/instance:Instance", "Type: aws:ec2/instance:Instance", "type:aws:ec2/instance:Instance"},
	}
	for i, w := range want {
		budget := result.Budgets[i]
		assert.Equal(t, w.id, budget.GetId())
		assert.Equal(t, w.name, budget.GetName())
		assert.Equal(t, "config", budget.GetSource())
		assert.Equal(t, w.scope, budget.GetMetadata()["scope"])
		assert.NotEmpty(t, budget.GetThresholds(), "%s has thresholds", w.id)
	}

	aws := result.Budgets[1]
	assert.InDelta(t, 300.0, aws.GetAmount().GetLimit(), 1e-9)
	assert.InDelta(t, 120.0, aws.GetStatus().GetCurrentSpend(), 1e-9)
	assert.InDelta(t, 40.0, aws.GetStatus().GetPercentageUsed(), 1e-9)
	assert.Equal(t, pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_OK, aws.GetStatus().GetHealth())

	typ := result.Budgets[4]
	assert.Equal(t, pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_CRITICAL, typ.GetStatus().GetHealth())

	require.NotNil(t, result.Headline)
	assert.Equal(t, "config-global", result.Headline.GetId())
	require.NotNil(t, result.Summary)
	assert.Equal(t, pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_CRITICAL, result.Summary.OverallHealth)
}

func TestBuildScopedBudgetResult_ScopesInheritGlobalCurrency(t *testing.T) {
	t.Parallel()

	scoped := fiveScopeResult()
	result := engine.BuildScopedBudgetResult(context.Background(), scoped, nil)
	require.NotNil(t, result)
	for _, budget := range result.Budgets {
		assert.Equal(t, "USD", budget.GetAmount().GetCurrency(), budget.GetId())
	}

	scoped.Global.Currency = ""
	result = engine.BuildScopedBudgetResult(context.Background(), scoped, nil)
	require.NotNil(t, result)
	for _, budget := range result.Budgets {
		assert.Equal(t, "USD", budget.GetAmount().GetCurrency(), "%s defaults to USD", budget.GetId())
	}
}

func TestBuildScopedBudgetResult_KeepsEvaluatedHealth(t *testing.T) {
	t.Parallel()

	scoped := fiveScopeResult()
	scoped.ByProvider["aws"].Health = pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_EXCEEDED

	result := engine.BuildScopedBudgetResult(context.Background(), scoped, nil)
	require.NotNil(t, result)
	aws := result.Budgets[1]
	assert.InDelta(t, 40.0, aws.GetStatus().GetPercentageUsed(), 1e-9)
	assert.Equal(t, pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_EXCEEDED, aws.GetStatus().GetHealth())

	health := engine.CalculateBudgetHealthResults(context.Background(), result.Budgets)
	assert.Equal(t, pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_EXCEEDED, health[1].Health)
	assert.Equal(t, pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_EXCEEDED, result.Summary.OverallHealth)
}

func TestBuildScopedBudgetResult_SelectionFiltersEntriesOnly(t *testing.T) {
	t.Parallel()

	providersOnly := func(s *engine.ScopedBudgetStatus) bool { return s.ScopeType == engine.ScopeTypeProvider }
	result := engine.BuildScopedBudgetResult(context.Background(), fiveScopeResult(), providersOnly)
	require.NotNil(t, result)

	ids := make([]string, 0, len(result.Budgets))
	for _, budget := range result.Budgets {
		ids = append(ids, budget.GetId())
	}
	assert.Equal(t, []string{"config-provider-aws", "config-provider-azure"}, ids)

	require.NotNil(t, result.Headline, "the footer keeps the global budget when the selection hides it")
	assert.Equal(t, "config-global", result.Headline.GetId())
	assert.Equal(t, pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_CRITICAL, result.Summary.OverallHealth,
		"overall health covers the hidden type budget")
}

func TestBuildScopedBudgetResult_ForecastedAlertBecomesForecastThreshold(t *testing.T) {
	t.Parallel()

	budget := &config.ScopedBudget{
		Amount:   100,
		Currency: "USD",
		Alerts:   []config.AlertConfig{{Threshold: 90, Type: config.AlertTypeForecasted}},
	}
	global := engine.CalculateProviderBudgetStatus("", budget, 95, engine.SpendBasisFullPeriod)
	global.ScopeType = engine.ScopeTypeGlobal

	result := engine.BuildScopedBudgetResult(
		context.Background(), &engine.ScopedBudgetResult{Global: global}, nil)
	require.NotNil(t, result)
	require.Len(t, result.Budgets, 1)
	thresholds := result.Budgets[0].GetThresholds()
	require.Len(t, thresholds, 1)
	assert.InDelta(t, 90.0, thresholds[0].GetPercentage(), 1e-9)
	assert.Equal(t, pbc.ThresholdType_THRESHOLD_TYPE_FORECASTED, thresholds[0].GetType())
	assert.True(t, thresholds[0].GetTriggered())
}

// TestBuildScopedBudgetResult_SkipsDisabledScopes verifies that a scope with
// amount 0, which config treats as disabled, is neither listed nor counted in
// the summary, and that a result holding only disabled scopes builds nothing.
func TestBuildScopedBudgetResult_SkipsDisabledScopes(t *testing.T) {
	t.Parallel()

	basis := engine.SpendBasisFullPeriod
	scoped := fiveScopeResult()
	scoped.ByProvider["gcp"] = engine.CalculateProviderBudgetStatus("gcp", &config.ScopedBudget{}, 0, basis)
	scoped.ByType["aws:s3/bucket:Bucket"] = engine.CalculateTypeBudgetStatus(
		"aws:s3/bucket:Bucket", &config.ScopedBudget{}, 0, basis)

	result := engine.BuildScopedBudgetResult(context.Background(), scoped, nil)
	require.NotNil(t, result)
	ids := make([]string, 0, len(result.Budgets))
	for _, budget := range result.Budgets {
		ids = append(ids, budget.GetId())
	}
	assert.NotContains(t, ids, "config-provider-gcp")
	assert.NotContains(t, ids, "config-type-aws:s3/bucket:Bucket")
	assert.Len(t, ids, 5)
	require.NotNil(t, result.Summary)
	assert.Equal(t, int32(5), result.Summary.GetTotalBudgets())

	disabledGlobal := engine.CalculateProviderBudgetStatus("", &config.ScopedBudget{}, 0, basis)
	disabledGlobal.ScopeType = engine.ScopeTypeGlobal
	onlyDisabled := &engine.ScopedBudgetResult{
		Global: disabledGlobal,
		ByProvider: map[string]*engine.ScopedBudgetStatus{
			"gcp": engine.CalculateProviderBudgetStatus("gcp", &config.ScopedBudget{}, 0, basis),
		},
	}
	assert.Nil(t, engine.BuildScopedBudgetResult(context.Background(), onlyDisabled, nil))
}

func TestBuildScopedBudgetResult_NilOrEmpty(t *testing.T) {
	t.Parallel()

	assert.Nil(t, engine.BuildScopedBudgetResult(context.Background(), nil, nil))
	assert.Nil(t, engine.BuildScopedBudgetResult(context.Background(), &engine.ScopedBudgetResult{}, nil))
}

func TestBudgetScopeType(t *testing.T) {
	t.Parallel()

	scoped := func(scope string) *pbc.Budget {
		return &pbc.Budget{Source: "config", Metadata: map[string]string{engine.BudgetScopeMetadataKey: scope}}
	}
	pluginScoped := &pbc.Budget{
		Source:   "aws-budgets",
		Metadata: map[string]string{engine.BudgetScopeMetadataKey: "global"},
	}
	tests := []struct {
		name   string
		budget *pbc.Budget
		want   engine.ScopeType
		ok     bool
	}{
		{"global", scoped("global"), engine.ScopeTypeGlobal, true},
		{"provider", scoped("provider:aws"), engine.ScopeTypeProvider, true},
		{"tag selector with colons", scoped("tag:team:platform"), engine.ScopeTypeTag, true},
		{"resource type with colons", scoped("type:aws:ec2/instance:Instance"), engine.ScopeTypeType, true},
		{"plugin budget has no scope", &pbc.Budget{Id: "plugin"}, "", false},
		{"plugin budget with scope metadata", pluginScoped, "", false},
		{"nil budget", nil, "", false},
		{"unknown kind", scoped("region:us-east-1"), "", false},
		{"kind without key", scoped("provider"), "", false},
		{"kind with an empty key", scoped("provider:"), "", false},
		{"global with a key", scoped("global:x"), "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := engine.BudgetScopeType(tt.budget)
			assert.Equal(t, tt.ok, ok)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestBuildScopedBudgetResult_EntriesReportTheirScopeType(t *testing.T) {
	t.Parallel()

	result := engine.BuildScopedBudgetResult(context.Background(), fiveScopeResult(), nil)
	require.NotNil(t, result)
	var kinds []engine.ScopeType
	for _, budget := range result.Budgets {
		kind, ok := engine.BudgetScopeType(budget)
		require.True(t, ok, budget.GetId())
		kinds = append(kinds, kind)
	}
	assert.Equal(t, []engine.ScopeType{
		engine.ScopeTypeGlobal, engine.ScopeTypeProvider, engine.ScopeTypeProvider,
		engine.ScopeTypeTag, engine.ScopeTypeType,
	}, kinds)
}
