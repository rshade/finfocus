package engine

import (
	"context"
	"fmt"
	"strings"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
)

// BudgetScopeMetadataKey is the pbc.Budget metadata key that carries a config
// budget's scope identifier (ScopedBudgetStatus.ScopeIdentifier).
const BudgetScopeMetadataKey = "scope"

const (
	configBudgetSource = "config"
	globalBudgetID     = "config-global"
	globalBudgetName   = "Global Budget"
	globalScope        = "global"
)

// BuildScopedBudgetResult converts evaluated scoped budgets into the
// BudgetResult that overview's JSON, TUI, and web footer read. Entries follow
// ScopedBudgetResult.AllScopes order: global, providers, tags, types.
//
// include selects which entries are listed; nil lists every scope. The summary
// and its overall health always cover every scope, and Headline is always the
// global budget, so a selection changes only the list. Each entry keeps the
// health the scoped evaluation assigned, which is the health budget exit codes
// use. A disabled scope (amount 0) is left out of the list and the summary.
// Returns nil when result holds no enabled scope.
func BuildScopedBudgetResult(
	ctx context.Context,
	result *ScopedBudgetResult,
	include func(*ScopedBudgetStatus) bool,
) *BudgetResult {
	if result == nil {
		return nil
	}
	scopes := result.AllScopes()

	currency := defaultCurrency
	if result.Global != nil && result.Global.Currency != "" {
		currency = result.Global.Currency
	}

	all := make([]*pbc.Budget, 0, len(scopes))
	shown := make([]*pbc.Budget, 0, len(scopes))
	var headline *pbc.Budget
	for _, status := range scopes {
		if status.Budget.IsDisabled() {
			continue
		}
		budget := scopedStatusToProto(status, currency)
		all = append(all, budget)
		if status.ScopeType == ScopeTypeGlobal {
			headline = budget
		}
		if include == nil || include(status) {
			shown = append(shown, budget)
		}
	}
	if len(all) == 0 {
		return nil
	}

	return &BudgetResult{
		Budgets:  shown,
		Summary:  CalculateExtendedSummary(ctx, all),
		Headline: headline,
	}
}

// scopedStatusToProto converts one evaluated scope to a config pbc.Budget. A
// scope without its own currency inherits the global one, as config documents.
func scopedStatusToProto(status *ScopedBudgetStatus, globalCurrency string) *pbc.Budget {
	currency := status.Currency
	if currency == "" {
		currency = globalCurrency
	}
	id, name := scopedBudgetIdentity(status)
	budget := &pbc.Budget{
		Id:       id,
		Name:     name,
		Source:   configBudgetSource,
		Metadata: map[string]string{BudgetScopeMetadataKey: status.ScopeIdentifier()},
		Amount: &pbc.BudgetAmount{
			Limit:    status.Budget.Amount,
			Currency: currency,
		},
		Status: &pbc.BudgetStatus{
			CurrentSpend:         status.CurrentSpend,
			PercentageUsed:       status.Percentage,
			ForecastedSpend:      status.ForecastedSpend,
			PercentageForecasted: status.ForecastPercentage,
			Health:               status.Health,
		},
		Thresholds: thresholdsFromAlerts(status.Alerts),
	}
	ApplyDefaultThresholds(budget)
	return budget
}

// BudgetScopeType reports the kind of scope a config budget entry covers, read
// from the identifier ScopedBudgetStatus.ScopeIdentifier stored in its
// metadata. Plugin budgets report false, whatever their metadata holds.
func BudgetScopeType(budget *pbc.Budget) (ScopeType, bool) {
	if budget.GetSource() != configBudgetSource {
		return "", false
	}
	scope := budget.GetMetadata()[BudgetScopeMetadataKey]
	if scope == globalScope {
		return ScopeTypeGlobal, true
	}
	kind, key, found := strings.Cut(scope, ":")
	scopeType := ScopeType(kind)
	if !found || key == "" || scopeType == ScopeTypeGlobal || !scopeType.IsValid() {
		return "", false
	}
	return scopeType, true
}

// scopedBudgetIdentity returns the entry ID and display name for a scope. The
// global scope keeps the ID the global-only config budget has always used.
func scopedBudgetIdentity(status *ScopedBudgetStatus) (string, string) {
	var label string
	switch status.ScopeType {
	case ScopeTypeGlobal:
		return globalBudgetID, globalBudgetName
	case ScopeTypeProvider:
		label = "Provider"
	case ScopeTypeTag:
		label = "Tag"
	case ScopeTypeType:
		label = "Type"
	}
	return fmt.Sprintf("config-%s-%s", status.ScopeType, status.ScopeKey),
		fmt.Sprintf("%s: %s", label, status.ScopeKey)
}

// thresholdsFromAlerts maps evaluated alert thresholds to proto thresholds.
// Notification destinations are not copied: a pbc threshold has no field for
// them.
func thresholdsFromAlerts(alerts []ThresholdStatus) []*pbc.BudgetThreshold {
	thresholds := make([]*pbc.BudgetThreshold, 0, len(alerts))
	for _, alert := range alerts {
		thresholdType := pbc.ThresholdType_THRESHOLD_TYPE_ACTUAL
		if alert.Type == config.AlertTypeForecasted {
			thresholdType = pbc.ThresholdType_THRESHOLD_TYPE_FORECASTED
		}
		thresholds = append(thresholds, &pbc.BudgetThreshold{
			Percentage: alert.Threshold,
			Type:       thresholdType,
			Triggered:  alert.Status == ThresholdStatusExceeded,
		})
	}
	return thresholds
}
