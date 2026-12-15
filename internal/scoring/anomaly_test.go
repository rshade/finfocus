package scoring

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
)

const anomalyCategory = "RECOMMENDATION_CATEGORY_ANOMALY"

func anomalyRecommendation(id, resourceID string) engine.Recommendation {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	detected := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	expected, observed, deviation := 40.0, 120.0, -1.5
	r := rec(id, resourceID)
	r.Category = anomalyCategory
	r.Type = "RECOMMENDATION_ACTION_TYPE_INVESTIGATE"
	r.ActionDetail = &engine.RecommendationActionDetail{Anomaly: &engine.AnomalyActionDetail{
		WindowStart:     &start,
		DetectedAt:      &detected,
		ExpectedCost:    &expected,
		ObservedCost:    &observed,
		Deviation:       &deviation,
		DeviationUnit:   "stddev",
		DetectionMethod: "ai_model",
		AnomalyType:     "cost spike",
		Metric:          "BilledCost",
		Dimensions:      map[string]string{"resource": resourceID, "service": "Amazon EC2"},
	}}
	return r
}

func TestToProto_AnomalyActionDetail(t *testing.T) {
	t.Parallel()

	t.Run("raw mode sends the vendor detail unchanged", func(t *testing.T) {
		t.Parallel()
		ids, err := newIdentifiers(config.ScoringIdentifierRaw)
		require.NoError(t, err)

		got, ok := toProto(anomalyRecommendation("a1", rawInstance), ids)
		require.True(t, ok)

		assert.Equal(t, pbc.RecommendationCategory_RECOMMENDATION_CATEGORY_ANOMALY, got.GetCategory())
		a := got.GetAnomaly()
		require.NotNil(t, a)
		assert.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), a.GetWindowStart().AsTime())
		assert.Nil(t, a.GetWindowEnd(), "an ongoing anomaly sends no end")
		assert.Equal(t, time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), a.GetDetectedAt().AsTime())
		require.NotNil(t, a.ExpectedCost)
		assert.InDelta(t, 40.0, a.GetExpectedCost(), 1e-9)
		assert.InDelta(t, 120.0, a.GetObservedCost(), 1e-9)
		assert.InDelta(t, -1.5, a.GetDeviation(), 1e-9)
		assert.Equal(t, "stddev", a.GetDeviationUnit())
		assert.Equal(t, "ai_model", a.GetDetectionMethod())
		assert.Equal(t, "cost spike", a.GetAnomalyType())
		assert.Equal(t, "BilledCost", a.GetMetric())
		assert.Equal(t, map[string]string{"resource": rawInstance, "service": "Amazon EC2"}, a.GetDimensions())
	})

	t.Run("pseudonymized dimension values are scrubbed", func(t *testing.T) {
		t.Parallel()
		ids, err := newIdentifiers(config.ScoringIdentifierPseudonymized)
		require.NoError(t, err)

		got, ok := toProto(anomalyRecommendation("a2", rawInstance), ids)
		require.True(t, ok)

		dims := got.GetAnomaly().GetDimensions()
		assert.NotContains(t, dims["resource"], rawInstance)
		assert.Equal(t, "Amazon EC2", dims["service"])
	})
}

// TestScore_AllowlistKeepsAnomalyCategoryOnTheRecommendation checks the
// claim in issue #2379: an allowlist without "category" clears it only on the
// message sent to the scorer. The recommendation FinFocus lists keeps it.
func TestScore_AllowlistKeepsAnomalyCategoryOnTheRecommendation(t *testing.T) {
	t.Parallel()

	scorer := &fakeScorer{}
	svc := newService(t, scorer, Options{FieldAllowlist: []string{"impact"}})
	input := []engine.Recommendation{anomalyRecommendation("a3", "i-3")}

	_, err := svc.Score(context.Background(), input, false)
	require.NoError(t, err)

	sent := scorer.sentRecommendations()
	require.Len(t, sent, 1)
	assert.Equal(t, pbc.RecommendationCategory_RECOMMENDATION_CATEGORY_UNSPECIFIED, sent[0].GetCategory(),
		"the user's allowlist governs what the scorer receives")
	assert.Equal(t, anomalyCategory, input[0].Category)
	require.NotNil(t, input[0].ActionDetail)
	assert.NotNil(t, input[0].ActionDetail.Anomaly)
}
