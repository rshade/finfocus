package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
)

func anomalyEngineRecommendation() engine.Recommendation {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	detected := time.Date(2026, 12, 3, 6, 0, 0, 0, time.UTC)
	expected, observed, deviation := 0.0, 120.0, 4.2
	return engine.Recommendation{
		ID:       "anom-1",
		Type:     "RECOMMENDATION_ACTION_TYPE_INVESTIGATE",
		Category: "RECOMMENDATION_CATEGORY_ANOMALY",
		Source:   "flexera",
		ActionDetail: &engine.RecommendationActionDetail{Anomaly: &engine.AnomalyActionDetail{
			WindowStart:     &start,
			WindowEnd:       &end,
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
	}
}

// wantAnomalyActionJSON is the snake_case action_detail of
// anomalyEngineRecommendation, matching the other arms' naming.
const wantAnomalyActionJSON = `{"anomaly":{
	"window_start":"2026-12-01T00:00:00Z",
	"window_end":"2026-12-03T00:00:00Z",
	"detected_at":"2026-12-03T06:00:00Z",
	"expected_cost":0,
	"observed_cost":120,
	"deviation":4.2,
	"deviation_unit":"stddev",
	"detection_method":"ai_model",
	"anomaly_type":"cost spike",
	"metric":"BilledCost",
	"dimensions":{"account":"123456789012"}
}}`

func TestRenderRecommendationsJSON_AnomalyActionDetail(t *testing.T) {
	t.Parallel()

	result := &engine.RecommendationsResult{Recommendations: []engine.Recommendation{anomalyEngineRecommendation()}}
	var buf bytes.Buffer
	require.NoError(t, renderRecommendationsJSON(&buf, result, nil))

	var decoded struct {
		Recommendations []struct {
			ActionDetail json.RawMessage `json:"action_detail"`
		} `json:"recommendations"`
	}
	require.NoError(t, json.Unmarshal(buf.Bytes(), &decoded))
	require.Len(t, decoded.Recommendations, 1)
	assert.JSONEq(t, wantAnomalyActionJSON, string(decoded.Recommendations[0].ActionDetail))
}

func TestRenderRecommendationsNDJSON_AnomalyActionDetail(t *testing.T) {
	t.Parallel()

	result := &engine.RecommendationsResult{Recommendations: []engine.Recommendation{anomalyEngineRecommendation()}}
	var buf bytes.Buffer
	require.NoError(t, renderRecommendationsNDJSON(&buf, result, nil))

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	require.Len(t, lines, 2)
	var rec struct {
		ActionDetail json.RawMessage `json:"action_detail"`
	}
	require.NoError(t, json.Unmarshal([]byte(lines[1]), &rec))
	assert.JSONEq(t, wantAnomalyActionJSON, string(rec.ActionDetail))
}

func TestNewActionDetailJSON_OngoingAnomalyOmitsEnd(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	got := newActionDetailJSON(&engine.RecommendationActionDetail{
		Anomaly: &engine.AnomalyActionDetail{WindowStart: &start},
	})
	data, err := json.Marshal(got)
	require.NoError(t, err)
	assert.JSONEq(t, `{"anomaly":{"window_start":"2026-12-01T00:00:00Z"}}`, string(data))
}
