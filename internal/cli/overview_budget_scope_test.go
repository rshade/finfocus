package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
)

const scopedEC2 = "aws:ec2/instance:Instance"

// scopedBudgetRows prices an EC2 instance tagged team:platform at 76 and an
// S3 bucket at 24, so global and aws read 100, the tag and type read 76.
func scopedBudgetRows() []engine.OverviewRow {
	return []engine.OverviewRow{
		{
			URN:                 "urn:pulumi:dev::app::" + scopedEC2 + "::web",
			Type:                scopedEC2,
			ProjectedCost:       &engine.ProjectedCostData{MonthlyCost: 76, Currency: "USD"},
			ProjectedProperties: map[string]any{"tags": map[string]any{"team": "platform"}},
		},
		{
			URN:           "urn:pulumi:dev::app::aws:s3/bucket:Bucket::logs",
			Type:          "aws:s3/bucket:Bucket",
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 24, Currency: "USD"},
		},
	}
}

func budgetIDs(result *engine.BudgetResult) []string {
	ids := make([]string, 0, len(result.Budgets))
	for _, budget := range result.Budgets {
		ids = append(ids, budget.GetId())
	}
	return ids
}

func budgetSpendByID(result *engine.BudgetResult) map[string]float64 {
	spend := make(map[string]float64, len(result.Budgets))
	for _, budget := range result.Budgets {
		spend[budget.GetId()] = budget.GetStatus().GetCurrentSpend()
	}
	return spend
}

// fiveScopeIDs lists fiveBudgetConfig's entry IDs in AllScopes order.
func fiveScopeIDs() []string {
	return []string{
		"config-global",
		"config-provider-aws",
		"config-provider-azure",
		"config-tag-team:platform",
		"config-type-" + scopedEC2,
	}
}

func TestOverviewConfigBudget_EveryScope(t *testing.T) {
	t.Parallel()

	result := overviewConfigBudget(context.Background(), fiveBudgetConfig(), scopedBudgetRows(), "")
	require.NotNil(t, result)
	assert.Equal(t, fiveScopeIDs(), budgetIDs(result))

	spend := budgetSpendByID(result)
	assert.InDelta(t, 100.0, spend["config-global"], 1e-9)
	assert.InDelta(t, 100.0, spend["config-provider-aws"], 1e-9)
	assert.InDelta(t, 0.0, spend["config-provider-azure"], 1e-9)
	assert.InDelta(t, 76.0, spend["config-tag-team:platform"], 1e-9)
	assert.InDelta(t, 76.0, spend["config-type-"+scopedEC2], 1e-9)

	require.NotNil(t, result.Headline)
	assert.Equal(t, "config-global", result.Headline.GetId())
	for _, budget := range result.Budgets {
		assert.Equal(t, "USD", budget.GetAmount().GetCurrency(),
			"%s inherits the global currency", budget.GetId())
	}

	health := engine.CalculateBudgetHealthResults(context.Background(), result.Budgets)
	scopes := make([]string, 0, len(health))
	for _, entry := range health {
		scopes = append(scopes, entry.Scope)
	}
	assert.Equal(t, []string{
		"global", "provider:aws", "provider:azure", "tag:team:platform", "type:" + scopedEC2,
	}, scopes)
}

func TestOverviewConfigBudget_HealthMatchesExitEvaluation(t *testing.T) {
	t.Parallel()

	cfg := fiveBudgetConfig()
	rows := scopedBudgetRows()
	result := overviewConfigBudget(context.Background(), cfg, rows, "")
	require.NotNil(t, result)
	exit := scopedBudgetResult(context.Background(), cfg, overviewBudgetSpend(rows), BudgetFlagOverrides{})
	require.NotNil(t, exit)

	byScope := make(map[string]*engine.ScopedBudgetStatus)
	for _, status := range exit.AllScopes() {
		byScope[status.ScopeIdentifier()] = status
	}
	for _, budget := range result.Budgets {
		status := byScope[budget.GetMetadata()[engine.BudgetScopeMetadataKey]]
		require.NotNil(t, status, budget.GetId())
		assert.Equal(t, status.Health, budget.GetStatus().GetHealth(), budget.GetId())
	}
	assert.Equal(t, exit.OverallHealth, result.Summary.OverallHealth)
}

func TestOverviewConfigBudget_GlobalOnlyAndNone(t *testing.T) {
	t.Parallel()

	globalOnly := &config.BudgetsConfig{Global: &config.ScopedBudget{Amount: 500, Currency: "USD"}}
	result := overviewConfigBudget(context.Background(), globalOnly, scopedBudgetRows(), "provider")
	require.NotNil(t, result)
	assert.Equal(t, []string{"config-global"}, budgetIDs(result), "a global-only config ignores the selection")
	assert.Nil(t, result.Headline)
	assert.InDelta(t, 100.0, result.Budgets[0].GetStatus().GetCurrentSpend(), 1e-9)

	assert.Nil(t, overviewConfigBudget(context.Background(), nil, scopedBudgetRows(), ""))
	assert.Nil(t, overviewConfigBudget(context.Background(), &config.BudgetsConfig{}, scopedBudgetRows(), ""))
}

//nolint:paralleltest // SetGlobalConfig replaces the process-wide global config singleton
func TestConfiguredBudgets(t *testing.T) {
	t.Cleanup(config.ResetGlobalConfigForTest)
	budgets := fiveBudgetConfig()
	config.SetGlobalConfig(&config.Config{Cost: config.CostConfig{Budgets: budgets}})
	assert.Same(t, budgets, configuredBudgets())

	config.SetGlobalConfig(&config.Config{})
	assert.Nil(t, configuredBudgets(), "no cost.budgets section")
}

// Serial: sets FINFOCUS_HOME and the process-wide config singleton.
func TestOverviewPipeline_DeliverBudgetScopedFallback(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Cleanup(config.ResetGlobalConfigForTest)
	config.SetGlobalConfig(&config.Config{Cost: config.CostConfig{Budgets: fiveBudgetConfig()}})
	ctx := context.Background()

	deliver := func(pipe *OverviewPipeline, fetched budgetFetchResult, rows []engine.OverviewRow) *pipelineEvents {
		events := &pipelineEvents{}
		events.attach(pipe)
		ch := make(chan budgetFetchResult, 1)
		ch <- fetched
		_, _ = pipe.deliverBudget(ctx, nil, ch, rows)
		return events
	}

	//nolint:paralleltest // the parent sets FINFOCUS_HOME and the process-wide config
	t.Run("no plugin budgets lists every scope", func(t *testing.T) {
		pipe := newOverviewPipeline(overviewPipelineConfig{wantBudget: true, budgetFallback: true})
		events := deliver(pipe, budgetFetchResult{}, scopedBudgetRows())
		require.Len(t, events.budgets, 1)
		assert.Equal(t, fiveScopeIDs(), budgetIDs(events.budgets[0]))
		require.NotNil(t, events.budgets[0].Headline)

		grown := append(slices.Clone(scopedBudgetRows()), engine.OverviewRow{
			URN:           "urn:pulumi:dev::app::azure:storage/account:Account::sa",
			Type:          "azure:storage/account:Account",
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 30, Currency: "USD"},
		})
		pipe.RefreshFallbackBudget(ctx, grown)
		require.Len(t, events.budgets, 2)
		spend := budgetSpendByID(events.budgets[1])
		assert.InDelta(t, 130.0, spend["config-global"], 1e-9)
		assert.InDelta(t, 30.0, spend["config-provider-azure"], 1e-9)
	})

	//nolint:paralleltest // the parent sets FINFOCUS_HOME and the process-wide config
	t.Run("plugin budgets pass through unchanged", func(t *testing.T) {
		plugin := &engine.BudgetResult{Budgets: []*pbc.Budget{{Id: "kc-1", Source: "kubecost"}}}
		pipe := newOverviewPipeline(overviewPipelineConfig{wantBudget: true, budgetFallback: true})
		events := deliver(pipe, budgetFetchResult{result: plugin}, scopedBudgetRows())
		require.Len(t, events.budgets, 1)
		assert.Same(t, plugin, events.budgets[0])
		assert.Nil(t, events.budgets[0].Headline)
	})
}

func TestRenderOverviewJSON_ScopedBudgets(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	rows := scopedBudgetRows()
	budget := overviewConfigBudget(ctx, fiveBudgetConfig(), rows, "")
	require.NotNil(t, budget)

	cmd := &cobra.Command{}
	cmd.SetContext(ctx)
	var out bytes.Buffer
	cmd.SetOut(&out)
	require.NoError(t, renderOverviewJSON(cmd, engine.ComputeOverviewResult(rows, 15), engine.StackContext{}, budget))

	var doc struct {
		Budgets []struct {
			BudgetID string  `json:"budgetID"`
			Scope    string  `json:"scope"`
			Limit    float64 `json:"limit"`
		} `json:"budgets"`
		BudgetDisplay struct {
			FooterDisplay string `json:"footerDisplay"`
			FooterNote    string `json:"footerNote"`
			Details       []struct {
				GroupDisplay string `json:"groupDisplay"`
			} `json:"details"`
		} `json:"budgetDisplay"`
	}
	require.NoError(t, json.Unmarshal(out.Bytes(), &doc))
	require.Len(t, doc.Budgets, 5)
	assert.Equal(t, "config-global", doc.Budgets[0].BudgetID)
	assert.Equal(t, "global", doc.Budgets[0].Scope)
	assert.Equal(t, "provider:aws", doc.Budgets[1].Scope)
	assert.Equal(t, "type:"+scopedEC2, doc.Budgets[4].Scope)
	assert.InDelta(t, 80.0, doc.Budgets[4].Limit, 1e-9)
	assert.Equal(t, "Budget: CRITICAL $100.00 / $500.00 (20.0%)", doc.BudgetDisplay.FooterDisplay,
		"the footer reads the global budget; the type budget at 95% sets the health")
	assert.Equal(t, "Spend and limit are the global budget's. Health is the worst of 5 budget scopes.",
		doc.BudgetDisplay.FooterNote)
	groups := make([]string, 0, len(doc.BudgetDisplay.Details))
	for _, detail := range doc.BudgetDisplay.Details {
		groups = append(groups, detail.GroupDisplay)
	}
	assert.Equal(t, []string{"Global", "Providers", "Providers", "Tags", "Types"}, groups)
}

func TestOverviewConfigBudget_SelectionListsChosenScopes(t *testing.T) {
	t.Parallel()

	cases := []struct {
		scope string
		want  []string
	}{
		{"provider", []string{"config-provider-aws", "config-provider-azure"}},
		{"provider=AWS", []string{"config-provider-aws"}},
		{"global,type", []string{"config-global", "config-type-" + scopedEC2}},
		{"tag=team:platform", []string{"config-tag-team:platform"}},
	}
	for _, tc := range cases {
		t.Run(tc.scope, func(t *testing.T) {
			t.Parallel()
			result := overviewConfigBudget(context.Background(), fiveBudgetConfig(), scopedBudgetRows(), tc.scope)
			require.NotNil(t, result)
			assert.Equal(t, tc.want, budgetIDs(result))
			require.NotNil(t, result.Headline)
			assert.Equal(t, "config-global", result.Headline.GetId())
			assert.Equal(t, pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_CRITICAL, result.Summary.OverallHealth,
				"the type budget at 95% counts even when hidden")
		})
	}
}

// Serial: sets FINFOCUS_HOME and the process-wide config singleton.
func TestOverviewPipeline_DeliverBudgetHonorsScopeButNotForPlugins(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Cleanup(config.ResetGlobalConfigForTest)
	config.SetGlobalConfig(&config.Config{Cost: config.CostConfig{Budgets: fiveBudgetConfig()}})
	ctx := context.Background()

	deliver := func(fetched budgetFetchResult) *engine.BudgetResult {
		pipe := newOverviewPipeline(overviewPipelineConfig{
			params:         overviewParams{budgetScope: "provider"},
			wantBudget:     true,
			budgetFallback: true,
		})
		ch := make(chan budgetFetchResult, 1)
		ch <- fetched
		result, err := pipe.deliverBudget(ctx, nil, ch, scopedBudgetRows())
		require.NoError(t, err)
		return result
	}

	scoped := deliver(budgetFetchResult{})
	require.NotNil(t, scoped)
	assert.Equal(t, []string{"config-provider-aws", "config-provider-azure"}, budgetIDs(scoped))

	plugin := &engine.BudgetResult{Budgets: []*pbc.Budget{
		{Id: "kc-global", Source: "kubecost"},
		{Id: "kc-team", Source: "kubecost", Metadata: map[string]string{"scope": "tag:team:platform"}},
	}}
	got := deliver(budgetFetchResult{result: plugin})
	assert.Same(t, plugin, got, "--budget-scope never filters plugin budgets")
	assert.Equal(t, []string{"kc-global", "kc-team"}, budgetIDs(got))
	assert.Nil(t, got.Headline)
}

// finalizeScopedOverview runs finalizeOverviewOutput with the given budgets
// config, output format, and --budget-scope value. It touches the process-wide
// config, so its callers do not run in parallel.
func finalizeScopedOverview(
	t *testing.T, budgets *config.BudgetsConfig, output, scope string,
) (string, error) {
	t.Helper()
	t.Cleanup(config.ResetGlobalConfigForTest)
	config.SetGlobalConfig(&config.Config{Cost: config.CostConfig{Budgets: budgets}})

	ctx := context.Background()
	cmd, out := overviewCmd(strings.NewReader(""))
	cmd.Flags().String("budget-scope", "", "")
	if scope != "" {
		require.NoError(t, cmd.Flags().Set("budget-scope", scope))
	}
	params := overviewParams{output: output, budgetScope: scope, cfg: &config.Config{}}
	err := finalizeOverviewOutput(
		ctx, cmd, params, OverviewPipelineResult{Rows: scopedBudgetRows(), StackName: "dev"},
		engine.DateRange{}, newAuditContext(ctx, "overview", nil),
	)
	return out.String(), err
}

// Serial: sets FINFOCUS_HOME and the process-wide config singleton.
func TestFinalizeOverviewOutput_ScopeNeverChangesExit(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())

	exceeded := fiveBudgetConfig()
	exceeded.Types[scopedEC2] = &config.ScopedBudget{Amount: 50}
	exceeded.ExitOnThreshold = true

	for _, output := range []string{outputFormatJSON, outputFormatTable} {
		_, without := finalizeScopedOverview(t, exceeded, output, "")
		require.Error(t, without, "%s: the exceeded type budget fails the run", output)
		_, with := finalizeScopedOverview(t, exceeded, output, "global")
		require.Error(t, with, "%s: hiding the type budget keeps the exit", output)
		assert.Equal(t, without.Error(), with.Error(), output)
	}

	within := fiveBudgetConfig()
	within.Types[scopedEC2] = &config.ScopedBudget{Amount: 200}
	within.ExitOnThreshold = true
	_, err := finalizeScopedOverview(t, within, outputFormatTable, "type")
	require.NoError(t, err)
}

// Serial: sets FINFOCUS_HOME and the process-wide config singleton.
func TestFinalizeOverviewOutput_PlainBudgetBlock(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())

	out, err := finalizeScopedOverview(t, fiveBudgetConfig(), outputFormatTable, "")
	require.NoError(t, err)
	table := strings.Index(out, "SUMMARY")
	block := strings.Index(out, "BUDGET STATUS")
	require.GreaterOrEqual(t, table, 0)
	require.Greater(t, block, table, "the budget block follows the table")
	for _, section := range []string{"GLOBAL", "BY PROVIDER", "BY TAG", "BY TYPE", "Overall Health: CRITICAL"} {
		assert.Contains(t, out[block:], section)
	}

	out, err = finalizeScopedOverview(t, fiveBudgetConfig(), outputFormatTable, "global,type")
	require.NoError(t, err)
	block = strings.Index(out, "BUDGET STATUS")
	require.GreaterOrEqual(t, block, 0)
	assert.Contains(t, out[block:], "GLOBAL")
	assert.Contains(t, out[block:], "BY TYPE")
	assert.NotContains(t, out[block:], "BY PROVIDER")
	assert.NotContains(t, out[block:], "BY TAG")

	globalOnly := &config.BudgetsConfig{Global: &config.ScopedBudget{Amount: 500, Currency: "USD"}}
	out, err = finalizeScopedOverview(t, globalOnly, outputFormatTable, "")
	require.NoError(t, err)
	assert.Contains(t, out, "BUDGET STATUS")
	assert.Contains(t, out, "$500.00")

	out, err = finalizeScopedOverview(t, nil, outputFormatTable, "")
	require.NoError(t, err)
	assert.NotContains(t, out, "BUDGET STATUS", "no budget, no block")

	for _, output := range []string{outputFormatJSON, "ndjson"} {
		out, err = finalizeScopedOverview(t, fiveBudgetConfig(), output, "")
		require.NoError(t, err)
		assert.NotContains(t, out, "BUDGET STATUS", output)
	}
}
