package tui

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/rshade/finfocus/internal/engine"
)

func TestGolden_RecommendationDetail_Impact(t *testing.T) {
	t.Parallel()

	rec := engine.Recommendation{ResourceID: "i-1", ImpactDetail: &engine.RecommendationImpactDetail{
		CurrentImpactMetrics: []engine.ImpactMetric{
			{Kind: "METRIC_KIND_CARBON_FOOTPRINT", Value: 1200, Unit: "gCO2e"},
		},
		ProjectedImpactMetrics: []engine.ImpactMetric{
			{Kind: "METRIC_KIND_CARBON_FOOTPRINT", Value: 800, Unit: "gCO2e"},
		},
	}}
	testGolden(t, "recommendation_detail_impact", RenderRecommendationDetail(rec, 80))
	assert.NotContains(t, RenderRecommendationDetail(engine.Recommendation{ResourceID: "i-1"}, 80), "Impact:")
}
