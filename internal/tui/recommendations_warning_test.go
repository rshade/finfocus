package tui

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/rshade/finfocus/internal/engine"
)

func TestGolden_RecommendationDetail_SupportWarning(t *testing.T) {
	t.Parallel()

	rec := engine.Recommendation{ResourceID: "db-1", SupportWarning: "ends 2027-06-01"}
	testGolden(t, "recommendation_detail_support_warning", RenderRecommendationDetail(rec, 80))
	assert.NotContains(t, RenderRecommendationDetail(engine.Recommendation{ResourceID: "db-1"}, 80), "Warning:")
}
