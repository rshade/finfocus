package engine

// RecommendationSummary is the shared JSON and NDJSON recommendation summary.
type RecommendationSummary struct {
	TotalCount        int                `json:"total_count"`
	TotalSavings      float64            `json:"total_savings"`
	Currency          string             `json:"currency"`
	CountByActionType map[string]int     `json:"count_by_action_type"`
	SavingsByAction   map[string]float64 `json:"savings_by_action_type"`
	// TotalAnomalyOverspend is the overspend ANOMALY recommendations report:
	// the sum of the magnitudes of their negative EstimatedSavings. It is
	// never negative and is omitted when zero, as in finfocus-spec's
	// RecommendationSummary.total_anomaly_overspend.
	TotalAnomalyOverspend float64 `json:"total_anomaly_overspend,omitempty"`
}

// BuildRecommendationSummary preserves the CLI summary counts, savings and currency.
// TotalSavings is the achievable total (AchievableSavings), not the sum of
// SavingsByAction, which counts every recommendation of a type.
// ANOMALY recommendations are counted but are not savings: they are in neither
// TotalSavings nor SavingsByAction, and their overspend is summed into
// TotalAnomalyOverspend.
func BuildRecommendationSummary(recommendations []Recommendation) RecommendationSummary {
	summary := RecommendationSummary{
		TotalCount:        len(recommendations),
		Currency:          defaultCurrency,
		CountByActionType: map[string]int{},
		SavingsByAction:   map[string]float64{},
	}
	for _, rec := range recommendations {
		summary.CountByActionType[rec.Type]++
		if rec.Currency != "" {
			summary.Currency = rec.Currency
		}
		if rec.IsAnomaly() {
			summary.TotalAnomalyOverspend += max(-rec.EstimatedSavings, 0)
			continue
		}
		summary.SavingsByAction[rec.Type] += rec.EstimatedSavings
	}
	summary.TotalSavings = AchievableSavings(recommendations)
	return summary
}
