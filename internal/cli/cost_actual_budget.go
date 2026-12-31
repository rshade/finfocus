package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
)

// actualCostFetcher prices an actual-cost request; *engine.Engine satisfies it.
type actualCostFetcher interface {
	GetActualCostWithOptionsAndErrors(
		ctx context.Context,
		request engine.ActualCostRequest,
	) (*engine.CostResultWithErrors, error)
}

// windowRequest builds the actual-cost request for [from, to]; actualWindow.request satisfies it.
type windowRequest func(ctx context.Context, from, to time.Time) (engine.ActualCostRequest, error)

// actualBudgetSpend returns what `cost actual` compares with its budgets.
// Budgets are monthly and the forecast extrapolates by day of month, so the
// amount must be the current calendar month to date, whatever window the
// command shows. No budget means no extra query.
func actualBudgetSpend(
	ctx context.Context,
	cmd *cobra.Command,
	fetcher actualCostFetcher,
	window actualWindow,
	shownRequest engine.ActualCostRequest,
	shown []engine.CostResult,
	shownErrors int,
) (budgetSpend, error) {
	if !budgetConfigured() {
		return budgetSpend{Results: shown, Total: sumTotalCosts(shown), Basis: engine.SpendBasisMonthToDate}, nil
	}
	return monthToDateSpend(ctx, cmd.ErrOrStderr(), fetcher, window.params, window.request,
		shownRequest, shown, shownErrors, time.Now())
}

// monthToDateSpend reuses shown when the shown window already covers the month
// to date. Shown rows stay per resource when the command groups them for
// display. Otherwise it prices a request built for [first of the month at
// local midnight, now]. The local zone is the one the budget forecast takes
// the day of month from. Resources the reused shown query or the month-to-date
// query could not price are reported on warn, and the budget is still
// evaluated. Tag budgets match the tags of the resources the priced request
// held.
func monthToDateSpend(
	ctx context.Context,
	warn io.Writer,
	fetcher actualCostFetcher,
	params costActualParams,
	requestFor windowRequest,
	shownRequest engine.ActualCostRequest,
	shown []engine.CostResult,
	shownErrors int,
	now time.Time,
) (budgetSpend, error) {
	monthStart := startOfMonth(now)
	if isMonthToDateWindow(params, shownRequest.From, monthStart) {
		warnIncompleteBudgetSpend(warn, shownErrors)
		return budgetSpend{
			Results: shown,
			Total:   sumTotalCosts(shown),
			Basis:   engine.SpendBasisMonthToDate,
			Tags:    engine.BudgetTagIndex(shownRequest.Resources),
		}, nil
	}

	request, err := requestFor(ctx, monthStart, now)
	if err != nil {
		return budgetSpend{}, fmt.Errorf("building the month-to-date budget query: %w", err)
	}
	request.GroupBy = ""
	priced, err := fetcher.GetActualCostWithOptionsAndErrors(ctx, request)
	if err != nil {
		return budgetSpend{}, fmt.Errorf("fetching month-to-date actual costs for the budget: %w", err)
	}
	warnIncompleteBudgetSpend(warn, len(priced.Errors))
	return budgetSpend{
		Results: priced.Results,
		Total:   sumTotalCosts(priced.Results),
		Basis:   engine.SpendBasisMonthToDate,
		Tags:    engine.BudgetTagIndex(request.Resources),
		Period: fmt.Sprintf("%s to %s (month to date)",
			monthStart.Format(time.DateOnly), now.Format(time.DateOnly)),
	}, nil
}

func warnIncompleteBudgetSpend(warn io.Writer, failed int) {
	if failed > 0 {
		fmt.Fprintf(warn, "Warning: %d resource(s) could not be priced for the month-to-date budget; "+
			"budget totals may be incomplete.\n", failed)
	}
}

// startOfMonth is local midnight on the first of now's month, where the
// budget's month to date begins.
func startOfMonth(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
}

// monthToDateImportWindow widens a Cloud import so the budget's month to
// date is inside it when retention allows. With no budget the window is
// unchanged. The cutoff is the retention for the history directory, the
// same number cleanup uses.
func monthToDateImportWindow(ctx context.Context, from, to, now time.Time) (time.Time, time.Time) {
	if !budgetConfigured() {
		return from, to
	}
	cfg := config.GetGlobalConfig()
	days := resolvedHistoryRetention(
		ctx, cfg, config.GetResolvedProjectDir(), configuredHistoryDirectory(cfg),
	)
	return coverMonthToDate(from, to, now, now.AddDate(0, 0, -days))
}

// coverMonthToDate widens [from, to] to also cover the month to date, so one
// Cloud history import serves both the shown query and the budget query. The
// start widens only when the whole month is inside retention: a start at or
// before the cutoff would be clamped by the import, which then reports that
// the user's --from moved.
func coverMonthToDate(from, to, now, cutoff time.Time) (time.Time, time.Time) {
	if start := startOfMonth(now); start.After(cutoff) && start.Before(from) {
		from = start
	}
	if now.After(to) {
		to = now
	}
	return from, to
}

// isMonthToDateWindow reports whether the shown window already is the month
// to date: --to was left at now, and --from is the first of this month,
// either as that date (which parses as UTC midnight) or as local midnight.
func isMonthToDateWindow(params costActualParams, from, monthStart time.Time) bool {
	if params.toStr != "" {
		return false
	}
	return from.Equal(monthStart) || params.fromStr == monthStart.Format(time.DateOnly)
}
