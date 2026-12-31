package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
)

// hourlyRate is the t3.large on-demand rate from issue #2275.
const hourlyRate = 0.0832

// planMonthlyCLI is the t3.large monthly estimate from issue #2271.
const planMonthlyCLI = 60.736

// windowFetcher prices every request at hourlyRate times its length, the way a
// list-price plugin prices one instance, and records each request.
type windowFetcher struct {
	requests   []engine.ActualCostRequest
	err        error
	itemErrors []engine.ErrorDetail
}

func (f *windowFetcher) GetActualCostWithOptionsAndErrors(
	_ context.Context,
	request engine.ActualCostRequest,
) (*engine.CostResultWithErrors, error) {
	f.requests = append(f.requests, request)
	if f.err != nil {
		return nil, f.err
	}
	hours := request.To.Sub(request.From).Hours()
	return &engine.CostResultWithErrors{Results: []engine.CostResult{{
		ResourceType: "aws:ec2/instance:Instance",
		Currency:     "USD",
		TotalCost:    hours * hourlyRate,
		Monthly:      hourlyRate * 730,
	}}, Errors: f.itemErrors}, nil
}

func (f *windowFetcher) shown(t *testing.T, from, to time.Time) []engine.CostResult {
	t.Helper()
	priced, err := f.GetActualCostWithOptionsAndErrors(
		context.Background(),
		engine.ActualCostRequest{From: from, To: to},
	)
	require.NoError(t, err)
	f.requests = nil
	return priced.Results
}

func TestMonthToDateSpend(t *testing.T) {
	t.Parallel()

	zone := time.FixedZone("CST", -6*60*60)
	now := time.Date(2026, 11, 19, 20, 36, 0, 0, zone)
	monthStart := time.Date(2026, 11, 1, 0, 0, 0, 0, zone)
	monthToDate := now.Sub(monthStart).Hours() * hourlyRate
	utcFirst := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name      string
		params    costActualParams
		from, to  time.Time
		wantTotal float64
		wantQuery bool
	}{
		{
			name: "auto-detected window starting three months ago",
			from: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC), to: now,
			wantTotal: monthToDate, wantQuery: true,
		},
		{
			name:   "from in the previous month",
			params: costActualParams{fromStr: "2026-10-15"},
			from:   time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC), to: now,
			wantTotal: monthToDate, wantQuery: true,
		},
		{
			name:   "to in the past",
			params: costActualParams{fromStr: "2026-11-01", toStr: "2026-11-10"},
			from:   utcFirst, to: time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC),
			wantTotal: monthToDate, wantQuery: true,
		},
		{
			name:   "from the first of the month as a date",
			params: costActualParams{fromStr: "2026-11-01"},
			from:   utcFirst, to: now,
			wantTotal: now.Sub(utcFirst).Hours() * hourlyRate,
		},
		{
			name:   "from local midnight on the first",
			params: costActualParams{fromStr: monthStart.Format(time.RFC3339)},
			from:   monthStart, to: now,
			wantTotal: monthToDate,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fetcher := &windowFetcher{}
			shown := fetcher.shown(t, tc.from, tc.to)
			var warn bytes.Buffer

			spend, err := monthToDateSpend(
				context.Background(), &warn, fetcher, tc.params, adapterRequest("aws-public"),
				engine.ActualCostRequest{From: tc.from}, shown, 0, now,
			)

			require.NoError(t, err)
			assert.Equal(t, engine.SpendBasisMonthToDate, spend.Basis)
			assert.InDelta(t, tc.wantTotal, spend.Total, 1e-9)
			if !tc.wantQuery {
				assert.Empty(t, fetcher.requests, "a month-to-date window is reused")
				assert.Empty(t, spend.Period)
				assert.Empty(t, warn.String())
				return
			}
			require.Len(t, fetcher.requests, 1)
			assert.True(t, fetcher.requests[0].From.Equal(monthStart))
			assert.True(t, fetcher.requests[0].To.Equal(now))
			assert.Equal(t, "aws-public", fetcher.requests[0].Adapter)
			assert.Equal(t, "2026-11-01 to 2026-11-19 (month to date)", spend.Period)
			assert.Empty(t, warn.String())

			status, evalErr := engine.NewBudgetEngineWithTime(func() time.Time { return now }).Evaluate(
				config.BudgetConfig{Amount: 100, Currency: "USD"}, spend.Total, "USD", spend.Basis,
			)
			require.NoError(t, evalErr)
			assert.InDelta(t, monthToDate, status.CurrentSpend, 1e-9)
			assert.InDelta(t, monthToDate/19*30, status.ForecastedSpend, 1e-9)
		})
	}
}

func TestMonthToDateSpendFetchError(t *testing.T) {
	t.Parallel()

	fetcher := &windowFetcher{err: errors.New("plugin unavailable")}
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)

	_, err := monthToDateSpend(context.Background(), io.Discard, fetcher, costActualParams{},
		adapterRequest(""), engine.ActualCostRequest{From: now.AddDate(0, -3, 0)}, nil, 0, now)

	require.ErrorContains(t, err, "plugin unavailable")
}

func TestMonthToDateSpendWarnsAboutUnpricedResources(t *testing.T) {
	t.Parallel()

	fetcher := &windowFetcher{itemErrors: []engine.ErrorDetail{{ResourceID: "web", Error: errors.New("rate limited")}}}
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	var warn bytes.Buffer

	spend, err := monthToDateSpend(context.Background(), &warn, fetcher, costActualParams{},
		adapterRequest(""), engine.ActualCostRequest{From: now.AddDate(0, -3, 0)}, nil, 0, now)

	require.NoError(t, err)
	assert.Equal(t, "Warning: 1 resource(s) could not be priced for the month-to-date budget; "+
		"budget totals may be incomplete.\n", warn.String())
	assert.NotEmpty(t, spend.Period, "the budget is still evaluated")
}

func TestMonthToDateSpendReuseWarnsAboutUnpricedResources(t *testing.T) {
	t.Parallel()

	fetcher := &windowFetcher{}
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	shown := []engine.CostResult{{ResourceID: "urn:web", TotalCost: 12.5, Currency: "USD"}}
	var warn bytes.Buffer

	spend, err := monthToDateSpend(
		context.Background(),
		&warn,
		fetcher,
		costActualParams{},
		adapterRequest(""),
		engine.ActualCostRequest{From: startOfMonth(now)},
		shown,
		1,
		now,
	)

	require.NoError(t, err)
	assert.Empty(t, fetcher.requests)
	assert.InDelta(t, 12.5, spend.Total, 1e-9)
	assert.Equal(t, shown, spend.Results)
	assert.Equal(t, "Warning: 1 resource(s) could not be priced for the month-to-date budget; "+
		"budget totals may be incomplete.\n", warn.String())
}

func TestCoverMonthToDate(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	monthStart := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	retention90 := now.AddDate(0, 0, -90)
	retention7 := now.AddDate(0, 0, -7)
	tests := []struct {
		name             string
		from, to, cutoff time.Time
		wantFrom, wantTo time.Time
	}{
		{"older window keeps its start", now.AddDate(0, -3, 0), now, retention90, now.AddDate(0, -3, 0), now},
		{"later start widens to the month", now.AddDate(0, 0, -1), now, retention90, monthStart, now},
		{"past end widens to now", monthStart, monthStart.AddDate(0, 0, 9), retention90, monthStart, now},
		{
			"previous month only covers both", now.AddDate(0, -1, -5), now.AddDate(0, -1, 0), retention90,
			now.AddDate(0, -1, -5), now,
		},
		{"short retention keeps the start", now.AddDate(0, 0, -1), now, retention7, now.AddDate(0, 0, -1), now},
		{
			"a start before the cutoff is the user's",
			now.AddDate(0, 0, -10),
			now,
			retention7,
			now.AddDate(0, 0, -10),
			now,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			from, to := coverMonthToDate(tc.from, tc.to, now, tc.cutoff)
			assert.True(t, from.Equal(tc.wantFrom), "from %s", from)
			assert.True(t, to.Equal(tc.wantTo), "to %s", to)
		})
	}
}

// adapterRequest builds requests the way actualWindow.request does, without
// history or filters.
func adapterRequest(adapter string) windowRequest {
	return func(_ context.Context, from, to time.Time) (engine.ActualCostRequest, error) {
		return engine.ActualCostRequest{From: from, To: to, Adapter: adapter}, nil
	}
}

func TestActualWindowEnrichesHistoryForItsOwnWindow(t *testing.T) {
	t.Parallel()

	ctx := context.WithValue(context.Background(), historyStackContextKey{},
		history.StackContext{Organization: "acme", Project: "demo", Stack: "dev"})
	stack, ok := detectHistoryStackContext(ctx)
	require.True(t, ok)
	store, err := history.NewBoltStore(ctx, t.TempDir(), true, 90)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	// Fixed: the shown window must start after the entry's LastSeen, which a
	// wall clock in the first hour of a month does not guarantee.
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.Local)
	monthStart := startOfMonth(now)
	require.NoError(t, store.Upsert(stack.Hash(), history.ResourceHistoryEntry{
		URN: "urn:pulumi:dev::demo::aws:ec2/instance:Instance::gone", CloudID: "i-gone",
		Type: "aws:ec2/instance:Instance", Provider: "aws",
		FirstSeen: monthStart.Unix(), LastSeen: monthStart.Add(time.Hour).Unix(),
		Source: history.SourceStateSnapshot,
	}))
	window := actualWindow{historyStore: store}

	shown, err := window.request(ctx, now.Add(-time.Minute), now)
	require.NoError(t, err)
	month, err := window.request(ctx, monthStart, now)
	require.NoError(t, err)

	assert.Empty(t, shown.Resources, "deleted before the shown window")
	require.Len(t, month.Resources, 1, "active during the month, so the budget prices it")
	assert.Equal(t, "i-gone", month.Resources[0].Properties["pulumi:cloudId"])
}

func TestScopedBudgetsCountByBasis(t *testing.T) {
	t.Parallel()

	costs := []engine.CostResult{{
		ResourceType: "aws:ec2/instance:Instance", Currency: "USD", TotalCost: 38.16, Monthly: 61.13,
	}}
	cfg := &config.BudgetsConfig{
		Global:    &config.ScopedBudget{Amount: 100, Currency: "USD"},
		Providers: map[string]*config.ScopedBudget{"aws": {Amount: 100, Currency: "USD"}},
		Types:     map[string]*config.ScopedBudget{"aws:ec2/instance:Instance": {Amount: 100, Currency: "USD"}},
	}
	eval := engine.NewScopedBudgetEvaluator(cfg)

	for basis, want := range map[engine.SpendBasis]float64{
		engine.SpendBasisMonthToDate: 38.16,
		engine.SpendBasisFullPeriod:  61.13,
	} {
		spend := budgetSpend{Results: costs, Basis: basis}
		result := evaluateScopedBudgets(context.Background(), eval, cfg, spend, BudgetFlagOverrides{})

		for _, scope := range []*engine.ScopedBudgetStatus{
			result.Global, result.ByProvider["aws"], result.ByType["aws:ec2/instance:Instance"],
		} {
			require.NotNil(t, scope)
			assert.InDelta(t, want, scope.CurrentSpend, 1e-9)
			assert.Equal(t, basis, scope.Basis)
		}
		if basis == engine.SpendBasisFullPeriod {
			assert.InDelta(t, want, result.Global.ForecastedSpend, 1e-9)
		}
	}
}

//nolint:paralleltest // SetGlobalConfig replaces the process-wide global config singleton
func TestActualBudgetSpendGlobalAndScopedAgree(t *testing.T) {
	t.Cleanup(config.ResetGlobalConfigForTest)
	results := []engine.CostResult{{
		ResourceType: "aws:ec2/instance:Instance", Currency: "USD", TotalCost: 38.16, Monthly: 61.13,
	}}
	spend := budgetSpend{Results: results, Total: sumTotalCosts(results), Basis: engine.SpendBasisMonthToDate}
	global := &config.ScopedBudget{Amount: 100, Currency: "USD"}

	config.SetGlobalConfig(&config.Config{Cost: config.CostConfig{Budgets: &config.BudgetsConfig{Global: global}}})
	legacy, err := evaluateBudgetWithScope(&cobra.Command{}, spend, "USD", BudgetFlagOverrides{})
	require.NoError(t, err)
	require.NotNil(t, legacy.LegacyStatus)

	config.SetGlobalConfig(&config.Config{Cost: config.CostConfig{Budgets: &config.BudgetsConfig{
		Global:    global,
		Providers: map[string]*config.ScopedBudget{"aws": {Amount: 100, Currency: "USD"}},
	}}})
	cmd := &cobra.Command{}
	cmd.SetContext(context.Background())
	scoped, err := evaluateBudgetWithScope(cmd, spend, "USD", BudgetFlagOverrides{})
	require.NoError(t, err)
	require.NotNil(t, scoped.ScopedResult)

	assert.InDelta(t, legacy.LegacyStatus.CurrentSpend, scoped.ScopedResult.Global.CurrentSpend, 1e-9)
	assert.InDelta(t, legacy.LegacyStatus.ForecastedSpend, scoped.ScopedResult.Global.ForecastedSpend, 0.01)
}

//nolint:paralleltest // SetGlobalConfig replaces the process-wide global config singleton
func TestActualBudgetSpendWithoutBudgetMakesNoQuery(t *testing.T) {
	t.Cleanup(config.ResetGlobalConfigForTest)
	config.SetGlobalConfig(&config.Config{})
	fetcher := &windowFetcher{}
	shown := []engine.CostResult{{TotalCost: 221.86, Currency: "USD"}}
	request := engine.ActualCostRequest{From: time.Now().AddDate(0, -3, 0), To: time.Now()}

	spend, err := actualBudgetSpend(context.Background(), &cobra.Command{}, fetcher, actualWindow{}, request, shown, 0)

	require.NoError(t, err)
	assert.Empty(t, fetcher.requests)
	assert.InDelta(t, 221.86, spend.Total, 1e-9)
}

func TestBudgetBoxLabelsProjectedCost(t *testing.T) {
	t.Parallel()

	status := &engine.BudgetStatus{
		Basis:              engine.SpendBasisFullPeriod,
		Budget:             config.BudgetConfig{Amount: 90, Currency: "USD", Period: "monthly"},
		CurrentSpend:       planMonthlyCLI,
		Percentage:         planMonthlyCLI / 90 * 100,
		ForecastedSpend:    planMonthlyCLI,
		ForecastPercentage: planMonthlyCLI / 90 * 100,
		Alerts:             []engine.ThresholdStatus{{Threshold: 80.0, Status: engine.ThresholdStatusOK}},
		Currency:           "USD",
	}

	var plain bytes.Buffer
	require.NoError(t, renderPlainBudget(&plain, status))
	assert.Contains(t, plain.String(), "Projected: $60.74 (67.5%)")
	assert.NotContains(t, plain.String(), "Current Spend")
	assert.NotContains(t, plain.String(), "Forecasted")

	var styled bytes.Buffer
	require.NoError(t, renderStyledBudget(&styled, status, false))
	assert.Contains(t, styled.String(), "Projected: $60.74 (67.5%)")
	assert.NotContains(t, styled.String(), "Current Spend")
	assert.NotContains(t, styled.String(), "Forecasted")
}

func TestScopedStatusLinesLabelProjectedCost(t *testing.T) {
	t.Parallel()

	for basis, label := range map[engine.SpendBasis]string{
		engine.SpendBasisFullPeriod:  "Projected: $60.74 (60.7%)",
		engine.SpendBasisMonthToDate: "Spend: $60.74 (60.7%)",
	} {
		status := &engine.ScopedBudgetStatus{
			Basis: basis, Budget: config.ScopedBudget{Amount: 100}, Currency: "USD",
			CurrentSpend: planMonthlyCLI, Percentage: planMonthlyCLI,
		}

		var plain bytes.Buffer
		require.NoError(t, renderPlainScopedStatusLine(&plain, status))
		assert.Contains(t, plain.String(), "| "+label+" |")
		assert.Contains(t, renderScopedStatusLine(status, false), "|  "+label)
	}
}

func TestWriteBudgetPreambleNamesBudgetPeriod(t *testing.T) {
	t.Parallel()

	cmd := &cobra.Command{}
	var out bytes.Buffer
	cmd.SetOut(&out)

	writeBudgetPreamble(cmd, budgetSpend{Period: "2026-11-01 to 2026-11-19 (month to date)"})
	assert.Equal(t, "\nBudget period: 2026-11-01 to 2026-11-19 (month to date)\n", out.String())

	out.Reset()
	writeBudgetPreamble(cmd, budgetSpend{})
	assert.Equal(t, "\n", out.String())
}

func TestCollectExceededAlertsMarksProjectedCost(t *testing.T) {
	t.Parallel()

	alert := engine.ThresholdStatus{
		Threshold: 100, Type: config.AlertTypeForecasted, Status: engine.ThresholdStatusExceeded,
		Notifications: dest("https://a.example"),
	}
	for basis, want := range map[engine.SpendBasis]bool{
		engine.SpendBasisFullPeriod:  true,
		engine.SpendBasisMonthToDate: false,
	} {
		legacy := &engine.BudgetStatus{
			Basis: basis, Budget: config.BudgetConfig{Amount: 90, Currency: "USD"},
			CurrentSpend: 95, Percentage: 105, ForecastedSpend: 95, ForecastPercentage: 105,
			Currency: "USD", Alerts: []engine.ThresholdStatus{alert},
		}
		scoped := scopedStatus(engine.ScopeTypeProvider, "aws", "USD", alert)
		scoped.Basis = basis

		for _, result := range []*BudgetRenderResult{
			{LegacyStatus: legacy},
			{ScopedResult: &engine.ScopedBudgetResult{ByProvider: map[string]*engine.ScopedBudgetStatus{"aws": scoped}}},
		} {
			alerts := collectExceededAlerts(result, "USD", time.Now())
			require.Len(t, alerts, 1)
			assert.Equal(t, want, alerts[0].Event.Projected)
		}
	}
}
