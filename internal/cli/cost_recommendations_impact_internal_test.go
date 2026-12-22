package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
)

func carbonImpactRecommendation() engine.Recommendation {
	return engine.Recommendation{
		ID:               "rec-carbon",
		ResourceID:       "i-carbon",
		Type:             "RECOMMENDATION_ACTION_TYPE_RIGHTSIZE",
		Description:      "Downsize instance",
		EstimatedSavings: 40,
		Currency:         "USD",
		ImpactDetail: &engine.RecommendationImpactDetail{
			ProjectionPeriod: "monthly",
			CurrentImpactMetrics: []engine.ImpactMetric{
				{
					Kind:       "METRIC_KIND_CARBON_FOOTPRINT",
					Value:      1200,
					Unit:       "gCO2e",
					Provenance: "COST_PROVENANCE_BILLED",
				},
			},
			ProjectedImpactMetrics: []engine.ImpactMetric{
				{
					Kind:       "METRIC_KIND_CARBON_FOOTPRINT",
					Value:      800,
					Unit:       "gCO2e",
					Provenance: "COST_PROVENANCE_ESTIMATED",
				},
			},
		},
	}
}

func TestRenderRecommendationsTable_ImpactColumn(t *testing.T) {
	t.Parallel()

	result := &engine.RecommendationsResult{
		Recommendations: []engine.Recommendation{
			carbonImpactRecommendation(),
			{
				ID:               "rec-one-side",
				ResourceID:       "i-one",
				Type:             "RIGHTSIZE",
				Description:      "One-sided metric",
				EstimatedSavings: 10,
				Currency:         "USD",
				ImpactDetail: &engine.RecommendationImpactDetail{
					CurrentImpactMetrics: []engine.ImpactMetric{
						{Kind: "METRIC_KIND_WATER_USAGE", Value: 50, Unit: "L"},
					},
				},
			},
		},
	}

	var buf bytes.Buffer
	require.NoError(t, renderRecommendationsTableWithVerbose(&buf, result, true))
	lines := strings.Split(buf.String(), "\n")

	var header, carbonRow, oneRow string
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "RESOURCE"):
			header = line
		case strings.HasPrefix(line, "i-carbon"):
			carbonRow = line
		case strings.HasPrefix(line, "i-one"):
			oneRow = line
		}
	}
	require.NotEmpty(t, header)
	assert.True(t, strings.HasSuffix(strings.TrimRight(header, " "), "IMPACT"))
	assert.Contains(t, carbonRow, "carbon -400 gCO2e (billed->estimated)")
	assert.Contains(t, oneRow, "water 50 L (current)")
}

func TestRenderRecommendationsTable_NoImpactNoColumn(t *testing.T) {
	t.Parallel()

	result := &engine.RecommendationsResult{
		Recommendations: []engine.Recommendation{
			{
				ID:               "rec-plain",
				ResourceID:       "i-plain",
				Type:             "RIGHTSIZE",
				Description:      "Downsize",
				EstimatedSavings: 5,
				Currency:         "USD",
			},
		},
	}

	var buf bytes.Buffer
	require.NoError(t, renderRecommendationsTableWithVerbose(&buf, result, true))
	assert.NotContains(t, buf.String(), "IMPACT")
}

func TestRenderRecommendationsJSON_ImpactMetrics(t *testing.T) {
	t.Parallel()

	result := &engine.RecommendationsResult{
		Recommendations: []engine.Recommendation{
			carbonImpactRecommendation(),
			{
				ID:               "rec-plain",
				ResourceID:       "i-plain",
				Type:             "RIGHTSIZE",
				Description:      "Downsize",
				EstimatedSavings: 5,
				Currency:         "USD",
				ImpactDetail:     &engine.RecommendationImpactDetail{CurrentCost: 10},
			},
		},
	}

	var buf bytes.Buffer
	require.NoError(t, renderRecommendationsJSON(&buf, result, nil))
	var out struct {
		Recommendations []map[string]any `json:"recommendations"`
	}
	require.NoError(t, json.Unmarshal(buf.Bytes(), &out))
	require.Len(t, out.Recommendations, 2)

	impact, ok := out.Recommendations[0]["impact"].(map[string]any)
	require.True(t, ok)
	cur, ok := impact["current_impact_metrics"].([]any)
	require.True(t, ok)
	require.Len(t, cur, 1)
	proj, ok := impact["projected_impact_metrics"].([]any)
	require.True(t, ok)
	require.Len(t, proj, 1)
	for name, metric := range map[string]any{"billed": cur[0], "estimated": proj[0]} {
		fields, isObject := metric.(map[string]any)
		require.True(t, isObject)
		assert.Equal(t, "COST_PROVENANCE_"+strings.ToUpper(name), fields["provenance"])
		assert.Contains(t, fields, "value")
	}
	changes, ok := impact["impact_metric_changes"].([]any)
	require.True(t, ok)
	require.Len(t, changes, 1)
	change, ok := changes[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "METRIC_KIND_CARBON_FOOTPRINT", change["kind"])
	assert.Equal(t, "gCO2e", change["unit"])
	assert.InDelta(t, -400.0, change["delta"], 1e-9)
	assert.Equal(t, cur[0], change["current"])
	assert.Equal(t, proj[0], change["projected"])

	plainImpact, ok := out.Recommendations[1]["impact"].(map[string]any)
	require.True(t, ok)
	assert.NotContains(t, plainImpact, "current_impact_metrics")
	assert.NotContains(t, plainImpact, "projected_impact_metrics")
	assert.NotContains(t, plainImpact, "impact_metric_changes")

	var ndjson bytes.Buffer
	require.NoError(t, renderRecommendationsNDJSON(&ndjson, result, nil))
	ndjsonLines := strings.Split(strings.TrimSpace(ndjson.String()), "\n")
	require.Len(t, ndjsonLines, 3)
	assert.Contains(t, ndjsonLines[1], `"current_impact_metrics":[`)
	assert.Contains(t, ndjsonLines[1], `"projected_impact_metrics":[`)
	assert.Contains(t, ndjsonLines[1], `"delta":-400`)
}

func TestRenderRecommendationsJSON_OneSidedImpactOmitsTheMissingSide(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	require.NoError(t, renderRecommendationsJSON(&buf, &engine.RecommendationsResult{
		Recommendations: []engine.Recommendation{{
			ID: "rec-one", ResourceID: "i-one", Type: "RIGHTSIZE", Currency: "USD",
			ImpactDetail: &engine.RecommendationImpactDetail{
				ProjectedImpactMetrics: []engine.ImpactMetric{{Kind: "METRIC_KIND_WATER_USAGE", Value: 0, Unit: "L"}},
			},
		}},
	}, nil))
	var out struct {
		Recommendations []struct {
			Impact struct {
				Changes []map[string]any `json:"impact_metric_changes"`
			} `json:"impact"`
		} `json:"recommendations"`
	}
	require.NoError(t, json.Unmarshal(buf.Bytes(), &out))
	require.Len(t, out.Recommendations, 1)
	assert.Equal(t, []map[string]any{{
		"kind":      "METRIC_KIND_WATER_USAGE",
		"unit":      "L",
		"projected": map[string]any{"kind": "METRIC_KIND_WATER_USAGE", "value": 0.0, "unit": "L"},
	}}, out.Recommendations[0].Impact.Changes)
}
