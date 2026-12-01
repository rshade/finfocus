package engine

import (
	"cmp"
	"slices"
)

// CompareRecommendations is the canonical recommendation order: estimated savings
// descending, then the resource's logical name, full resource ID, action type, and
// description ascending. Every surface lists recommendations in this order, and a
// user-chosen sort breaks its ties with it. Recommendation.ID is never compared,
// because a plugin may mint a new one on every call.
func CompareRecommendations(a, b Recommendation) int {
	return cmp.Or(
		cmp.Compare(b.EstimatedSavings, a.EstimatedSavings),
		cmp.Compare(ExtractResourceDisplayName(a.ResourceID), ExtractResourceDisplayName(b.ResourceID)),
		cmp.Compare(a.ResourceID, b.ResourceID),
		cmp.Compare(a.Type, b.Type),
		cmp.Compare(a.Description, b.Description),
	)
}

// SortRecommendations puts recs in the canonical order in place. Rows equal under
// CompareRecommendations keep their arrival order.
func SortRecommendations(recs []Recommendation) {
	slices.SortStableFunc(recs, CompareRecommendations)
}
