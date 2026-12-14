package viewmodel

import (
	"fmt"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/engine"
)

// BudgetThresholdDisplay contains safe alert presentation with no notification destinations.
type BudgetThresholdDisplay struct {
	Text     string `json:"text"`
	Critical bool   `json:"critical"`
}

// BudgetDetailDisplay is the safe, formatted subset of a budget used in both UIs.
// GroupDisplay names the kind of config scope the entry covers ("Global",
// "Providers", "Tags", "Types"); it is empty for plugin budgets and when every
// listed entry is of one kind.
type BudgetDetailDisplay struct {
	GroupDisplay        string                   `json:"groupDisplay"`
	Name                string                   `json:"name"`
	Health              pbc.BudgetHealthStatus   `json:"-"`
	HealthDisplay       string                   `json:"healthDisplay"`
	LimitDisplay        string                   `json:"limitDisplay"`
	CurrentSpendDisplay string                   `json:"currentSpendDisplay"`
	ForecastedDisplay   string                   `json:"forecastedDisplay"`
	UtilizationDisplay  string                   `json:"utilizationDisplay"`
	Thresholds          []BudgetThresholdDisplay `json:"thresholds"`
}

// BudgetDisplay shares footer aggregation and safe detail formatting with the TUI.
// FooterNote explains the footer when its amounts come from the global budget
// while its health covers several scopes; it is empty otherwise.
type BudgetDisplay struct {
	Health         pbc.BudgetHealthStatus `json:"-"`
	HealthDisplay  string                 `json:"healthDisplay"`
	AmountsDisplay string                 `json:"amountsDisplay"`
	FooterDisplay  string                 `json:"footerDisplay"`
	FooterNote     string                 `json:"footerNote"`
	Details        []BudgetDetailDisplay  `json:"details"`
}

// BuildBudgetDisplay projects safe numerical and status fields, excluding notification configuration.
// The footer amounts come from result.Headline when it is set, and otherwise
// sum the listed budgets.
func BuildBudgetDisplay(result *engine.BudgetResult) BudgetDisplay {
	display := BudgetDisplay{Details: []BudgetDetailDisplay{}}
	if result == nil || (len(result.Budgets) == 0 && result.Headline == nil) {
		return display
	}
	display.Health = pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_OK
	if result.Summary != nil {
		display.Health = result.Summary.OverallHealth
	}
	display.HealthDisplay = engine.HealthStatusLabel(display.Health)
	var spend, limit float64
	groups := make([]string, 0, len(result.Budgets))
	for _, budget := range result.Budgets {
		amount, status := budget.GetAmount(), budget.GetStatus()
		if amount == nil || status == nil {
			continue
		}
		if result.Headline == nil && amount.GetLimit() > 0 {
			spend += status.GetCurrentSpend()
			limit += amount.GetLimit()
		}
		detail := budgetDetailDisplay(budget)
		display.Details = append(display.Details, detail)
		groups = append(groups, budgetScopeGroup(budget))
	}
	if distinctGroups(groups) > 1 {
		for i := range display.Details {
			display.Details[i].GroupDisplay = groups[i]
		}
	}
	if headline := result.Headline; headline != nil {
		spend = headline.GetStatus().GetCurrentSpend()
		limit = headline.GetAmount().GetLimit()
	}
	mixed := result.Summary != nil && len(result.Summary.ByCurrency) > 1
	if !mixed && limit > 0 {
		display.AmountsDisplay = fmt.Sprintf(
			"%s / %s (%.1f%%)",
			engine.FormatOverviewCurrency(spend),
			engine.FormatOverviewCurrency(limit),
			spend/limit*percentScale,
		)
	}
	display.FooterDisplay = "Budget: " + display.HealthDisplay
	if display.AmountsDisplay != "" {
		display.FooterDisplay += " " + display.AmountsDisplay
	}
	display.FooterNote = footerNote(result, display.AmountsDisplay != "")
	return display
}

// footerNote says what the footer reads when a global headline stands in for
// several scopes. Plugin budgets have no headline, and their amounts sum.
func footerNote(result *engine.BudgetResult, hasAmounts bool) string {
	if result.Headline == nil || result.Summary == nil {
		return ""
	}
	scopes := result.Summary.GetTotalBudgets()
	if scopes <= 1 {
		return ""
	}
	health := fmt.Sprintf("Health is the worst of %d budget scopes.", scopes)
	if !hasAmounts {
		return health
	}
	return "Spend and limit are the global budget's. " + health
}

// budgetScopeGroup names the heading a config budget is listed under, or ""
// for a budget with no scope.
func budgetScopeGroup(budget *pbc.Budget) string {
	kind, _ := engine.BudgetScopeType(budget)
	switch kind {
	case engine.ScopeTypeGlobal:
		return "Global"
	case engine.ScopeTypeProvider:
		return "Providers"
	case engine.ScopeTypeTag:
		return "Tags"
	case engine.ScopeTypeType:
		return "Types"
	default:
		return ""
	}
}

// distinctGroups counts the scope kinds among the listed entries; a plugin
// budget's empty group counts as one more kind.
func distinctGroups(groups []string) int {
	seen := make(map[string]struct{}, len(groups))
	for _, group := range groups {
		seen[group] = struct{}{}
	}
	return len(seen)
}

func budgetDetailDisplay(budget *pbc.Budget) BudgetDetailDisplay {
	amount, status := budget.GetAmount(), budget.GetStatus()
	name := budget.GetName()
	if name == "" {
		name = budget.GetId()
	}
	detail := BudgetDetailDisplay{
		Name:                name,
		Health:              status.GetHealth(),
		HealthDisplay:       engine.HealthStatusLabel(status.GetHealth()),
		LimitDisplay:        engine.FormatOverviewCurrency(amount.GetLimit()),
		CurrentSpendDisplay: engine.FormatOverviewCurrency(status.GetCurrentSpend()),
		UtilizationDisplay:  fmt.Sprintf("%.1f%%", status.GetPercentageUsed()),
		Thresholds:          []BudgetThresholdDisplay{},
	}
	if status.GetForecastedSpend() > 0 {
		detail.ForecastedDisplay = engine.FormatOverviewCurrency(status.GetForecastedSpend())
	}
	for _, threshold := range budget.GetThresholds() {
		if threshold.GetTriggered() {
			detail.Thresholds = append(
				detail.Thresholds,
				BudgetThresholdDisplay{
					Text: fmt.Sprintf(
						"%.0f%% threshold triggered (%s)",
						threshold.GetPercentage(),
						threshold.GetType().String(),
					),
					Critical: threshold.GetPercentage() >= percentScale,
				},
			)
		}
	}
	return detail
}
