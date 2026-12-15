package proto

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

func TestConvertRecommendationActionDetail_Anomaly(t *testing.T) {
	t.Parallel()

	t.Run("every field the vendor sent is kept", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		end := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
		detected := time.Date(2026, 12, 3, 6, 0, 0, 0, time.UTC)
		expected, observed, deviation := 0.0, 120.5, -2.5
		rec := &pbc.Recommendation{
			Category:   pbc.RecommendationCategory_RECOMMENDATION_CATEGORY_ANOMALY,
			ActionType: pbc.RecommendationActionType_RECOMMENDATION_ACTION_TYPE_INVESTIGATE,
			ActionDetail: &pbc.Recommendation_Anomaly{Anomaly: &pbc.AnomalyAction{
				WindowStart:     timestamppb.New(start),
				WindowEnd:       timestamppb.New(end),
				DetectedAt:      timestamppb.New(detected),
				ExpectedCost:    &expected,
				ObservedCost:    &observed,
				Deviation:       &deviation,
				DeviationUnit:   "stddev",
				DetectionMethod: "ai_model",
				AnomalyType:     "cost spike",
				Metric:          "BilledCost",
				Dimensions:      map[string]string{"account": "123456789012", "service": "Amazon EC2"},
			}},
		}

		detail := convertRecommendationActionDetail(rec)
		require.NotNil(t, detail)
		got := detail.Anomaly
		require.NotNil(t, got)
		require.NotNil(t, got.WindowStart)
		require.NotNil(t, got.WindowEnd)
		require.NotNil(t, got.DetectedAt)
		assert.True(t, start.Equal(*got.WindowStart))
		assert.True(t, end.Equal(*got.WindowEnd))
		assert.True(t, detected.Equal(*got.DetectedAt))
		require.NotNil(t, got.ExpectedCost, "a reported zero is a value, not absence")
		assert.InDelta(t, 0.0, *got.ExpectedCost, 1e-9)
		require.NotNil(t, got.ObservedCost)
		assert.InDelta(t, 120.5, *got.ObservedCost, 1e-9)
		require.NotNil(t, got.Deviation)
		assert.InDelta(t, -2.5, *got.Deviation, 1e-9)
		assert.Equal(t, "stddev", got.DeviationUnit)
		assert.Equal(t, "ai_model", got.DetectionMethod)
		assert.Equal(t, "cost spike", got.AnomalyType)
		assert.Equal(t, "BilledCost", got.Metric)
		assert.Equal(t, map[string]string{"account": "123456789012", "service": "Amazon EC2"}, got.Dimensions)
		assert.Nil(t, detail.Rightsize)
		assert.Nil(t, detail.Modify)
	})

	t.Run("absent times and costs stay absent", func(t *testing.T) {
		t.Parallel()
		rec := &pbc.Recommendation{
			ActionDetail: &pbc.Recommendation_Anomaly{Anomaly: &pbc.AnomalyAction{}},
		}

		detail := convertRecommendationActionDetail(rec)
		require.NotNil(t, detail)
		got := detail.Anomaly
		require.NotNil(t, got)
		assert.Nil(t, got.WindowStart)
		assert.Nil(t, got.WindowEnd, "an ongoing anomaly has no end")
		assert.Nil(t, got.DetectedAt)
		assert.Nil(t, got.ExpectedCost)
		assert.Nil(t, got.ObservedCost)
		assert.Nil(t, got.Deviation)
		assert.Empty(t, got.Dimensions)
	})
}
