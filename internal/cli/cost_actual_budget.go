package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/rshade/finfocus/internal/engine"
)

// actualCostFetcher prices an actual-cost request; *engine.Engine satisfies it.
type actualCostFetcher interface {
	GetActualCostWithOptionsAndErrors(
		ctx context.Context,
		request engine.ActualCostRequest,
	) (*engine.CostResultWithErrors, error)
}

// actualBudgetSpend returns what `cost actual` compares with its budgets.
// Budgets are monthly and the forecast extrapolates by day of month, so the
// amount must be the current calendar month to date, whatever window the
// command shows. No budget means no extra query.
func actualBudgetSpend(
	ctx context.Context,
	fetcher actualCostFetcher,
	params costActualParams,
	request engine.ActualCostRequest,
	shown []engine.CostResult,
) (budgetSpend, error) {
	if !budgetConfigured() {
		return budgetSpend{Results: shown, Total: sumTotalCosts(shown), Basis: engine.SpendBasisMonthToDate}, nil
	}
	return monthToDateSpend(ctx, fetcher, params, request, shown, time.Now())
}

// monthToDateSpend reuses shown when the request already covers the month to
// date, and otherwise prices the same request again over [first of the month
// at local midnight, now]. The local zone is the one the budget forecast takes
// the day of month from.
func monthToDateSpend(
	ctx context.Context,
	fetcher actualCostFetcher,
	params costActualParams,
	request engine.ActualCostRequest,
	shown []engine.CostResult,
	now time.Time,
) (budgetSpend, error) {
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	if isMonthToDateWindow(params, request.From, monthStart) {
		return budgetSpend{Results: shown, Total: sumTotalCosts(shown), Basis: engine.SpendBasisMonthToDate}, nil
	}

	monthRequest := request
	monthRequest.From = monthStart
	monthRequest.To = now
	priced, err := fetcher.GetActualCostWithOptionsAndErrors(ctx, monthRequest)
	if err != nil {
		return budgetSpend{}, fmt.Errorf("fetching month-to-date actual costs for the budget: %w", err)
	}
	return budgetSpend{
		Results: priced.Results,
		Total:   sumTotalCosts(priced.Results),
		Basis:   engine.SpendBasisMonthToDate,
		Period: fmt.Sprintf("%s to %s (month to date)",
			monthStart.Format(time.DateOnly), now.Format(time.DateOnly)),
	}, nil
}

// isMonthToDateWindow reports whether the requested window already is the
// month to date: --to was left at now, and --from is the first of this month,
// either as that date (which parses as UTC midnight) or as local midnight.
func isMonthToDateWindow(params costActualParams, from, monthStart time.Time) bool {
	if params.toStr != "" {
		return false
	}
	return from.Equal(monthStart) || params.fromStr == monthStart.Format(time.DateOnly)
}
