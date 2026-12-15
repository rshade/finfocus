package engine

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/proto"
)

func TestConvertProtoRecommendation_KeepsAnomalyDetail(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	detected := time.Date(2026, 12, 2, 9, 30, 0, 0, time.UTC)
	expected, observed, deviation := 40.0, 120.0, 4.2
	rec := convertProtoRecommendation(&proto.Recommendation{
		ID:         "anom-1",
		Category:   "RECOMMENDATION_CATEGORY_ANOMALY",
		ActionType: "RECOMMENDATION_ACTION_TYPE_INVESTIGATE",
		ActionDetail: &proto.RecommendationActionDetail{Anomaly: &proto.AnomalyActionDetail{
			WindowStart:     &start,
			DetectedAt:      &detected,
			ExpectedCost:    &expected,
			ObservedCost:    &observed,
			Deviation:       &deviation,
			DeviationUnit:   "stddev",
			DetectionMethod: "ai_model",
			AnomalyType:     "cost spike",
			Metric:          "BilledCost",
			Dimensions:      map[string]string{"account": "123456789012"},
		}},
	})

	require.NotNil(t, rec.ActionDetail)
	got := rec.ActionDetail.Anomaly
	require.NotNil(t, got)
	assert.Equal(t, &start, got.WindowStart)
	assert.Nil(t, got.WindowEnd)
	assert.Equal(t, &detected, got.DetectedAt)
	assert.Equal(t, &expected, got.ExpectedCost)
	assert.Equal(t, &observed, got.ObservedCost)
	assert.Equal(t, &deviation, got.Deviation)
	assert.Equal(t, "stddev", got.DeviationUnit)
	assert.Equal(t, "ai_model", got.DetectionMethod)
	assert.Equal(t, "cost spike", got.AnomalyType)
	assert.Equal(t, "BilledCost", got.Metric)
	assert.Equal(t, map[string]string{"account": "123456789012"}, got.Dimensions,
		"dimension keys are data, so web redaction must keep them")

	data, err := json.Marshal(rec.ActionDetail)
	require.NoError(t, err)
	var decoded map[string]map[string]any
	require.NoError(t, json.Unmarshal(data, &decoded))
	require.Contains(t, decoded, "anomaly")
	anomaly := decoded["anomaly"]
	for _, key := range []string{
		"windowStart", "detectedAt", "expectedCost", "observedCost", "deviation",
		"deviationUnit", "detectionMethod", "anomalyType", "metric", "dimensions",
	} {
		assert.Contains(t, anomaly, key)
	}
	assert.NotContains(t, anomaly, "windowEnd", "an ongoing anomaly has no end in JSON")
}

func TestConvertProtoRecommendation_ZeroExpectedCostIsKept(t *testing.T) {
	t.Parallel()

	zero := 0.0
	rec := convertProtoRecommendation(&proto.Recommendation{
		ActionDetail: &proto.RecommendationActionDetail{Anomaly: &proto.AnomalyActionDetail{ExpectedCost: &zero}},
	})

	data, err := json.Marshal(rec.ActionDetail)
	require.NoError(t, err)
	assert.JSONEq(t, `{"anomaly":{"expectedCost":0}}`, string(data))
}

func TestConvertProtoRecommendation_DropsCredentialDimensions(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	convert := func(dimensions map[string]string) map[string]string {
		rec := convertProtoRecommendation(&proto.Recommendation{
			ID: "anom-1", Category: "RECOMMENDATION_CATEGORY_ANOMALY",
			ActionDetail: &proto.RecommendationActionDetail{Anomaly: &proto.AnomalyActionDetail{
				WindowStart: &start, Dimensions: dimensions,
			}},
		})
		require.NotNil(t, rec.ActionDetail)
		require.NotNil(t, rec.ActionDetail.Anomaly)
		return rec.ActionDetail.Anomaly.Dimensions
	}

	assert.Equal(t, map[string]string{"service": "Amazon EC2"},
		convert(map[string]string{"service": "Amazon EC2", "apiToken": "secret", "__internal": "x"}))
	assert.Nil(t, convert(map[string]string{"password": "hunter2"}), "nothing left is no dimensions")
}
