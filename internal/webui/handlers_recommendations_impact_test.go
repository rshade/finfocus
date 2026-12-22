package webui

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/viewmodel"
)

func TestRecommendationsAPI_ImpactMetrics(t *testing.T) {
	t.Parallel()

	recWithMetrics := engine.Recommendation{
		ID:               "rec-carbon",
		ResourceID:       "i-carbon",
		Type:             "RIGHTSIZE",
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

	recPlain := engine.Recommendation{
		ID:               "rec-plain",
		ResourceID:       "i-plain",
		Type:             "RIGHTSIZE",
		Description:      "Plain",
		EstimatedSavings: 10,
		Currency:         "USD",
	}

	session := NewSession(
		context.Background(),
		SessionOptions{
			Recommendations: func(_ context.Context, _ bool) (*engine.RecommendationsResult, error) {
				return &engine.RecommendationsResult{
					Recommendations: []engine.Recommendation{recWithMetrics, recPlain},
				}, nil
			},
		},
	)
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "dev")
	s := newRunningServer(t, Options{Session: session})

	// Query endpoint returns both metric lists on the item and itemImpact.
	resp := overviewRequest(t, s, "POST", "/api/recommendations/query", `{"sort":"savings"}`)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var page viewmodel.RecommendationPage
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&page))
	require.Len(t, page.Items, 2)
	require.NotNil(t, page.Items[0].ImpactDetail)
	require.Len(t, page.Items[0].ImpactDetail.CurrentImpactMetrics, 1)
	require.Len(t, page.Items[0].ImpactDetail.ProjectedImpactMetrics, 1)
	require.Len(t, page.ItemImpact, 2)
	assert.Equal(t, "carbon -400 gCO2e (billed->estimated)", page.ItemImpact[0])
	assert.Empty(t, page.ItemImpact[1])

	// Item detail endpoint returns impactChanges and impactDisplay.
	itemResp := overviewRequest(t, s, "GET", "/api/recommendations/item?id=rec-carbon", "")
	require.Equal(t, http.StatusOK, itemResp.StatusCode)
	var detail map[string]any
	require.NoError(t, json.NewDecoder(itemResp.Body).Decode(&detail))
	assert.Equal(t, "carbon -400 gCO2e (billed->estimated)", detail["impactDisplay"])
	changes, ok := detail["impactChanges"].([]any)
	require.True(t, ok)
	require.Len(t, changes, 1)
	first, ok := changes[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "METRIC_KIND_CARBON_FOOTPRINT", first["kind"])
	assert.InDelta(t, -400.0, first["delta"], 1e-9)

	// Plain item omits impactChanges and impactDisplay.
	plainResp := overviewRequest(t, s, "GET", "/api/recommendations/item?id=rec-plain", "")
	require.Equal(t, http.StatusOK, plainResp.StatusCode)
	var plainDetail map[string]any
	require.NoError(t, json.NewDecoder(plainResp.Body).Decode(&plainDetail))
	assert.NotContains(t, plainDetail, "impactChanges")
	assert.NotContains(t, plainDetail, "impactDisplay")
}
