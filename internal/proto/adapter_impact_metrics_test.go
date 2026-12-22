package proto

import (
	"context"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

func TestGetRecommendations_ImpactMetrics(t *testing.T) {
	t.Parallel()

	mockClient := &mockPbcCostSourceServiceClient{
		getRecommendationsFunc: func(
			_ context.Context, _ *pbc.GetRecommendationsRequest, _ ...grpc.CallOption,
		) (*pbc.GetRecommendationsResponse, error) {
			return &pbc.GetRecommendationsResponse{
				Recommendations: []*pbc.Recommendation{
					{
						Id:          "rec-impact",
						Category:    pbc.RecommendationCategory_RECOMMENDATION_CATEGORY_COST,
						ActionType:  pbc.RecommendationActionType_RECOMMENDATION_ACTION_TYPE_RIGHTSIZE,
						Description: "Downsize instance",
						Impact: &pbc.RecommendationImpact{
							EstimatedSavings: 40,
							Currency:         "USD",
							ProjectionPeriod: "monthly",
							CurrentImpactMetrics: []*pbc.ImpactMetric{
								{
									Kind:       pbc.MetricKind_METRIC_KIND_CARBON_FOOTPRINT,
									Value:      1200,
									Unit:       "gCO2e",
									Provenance: pbc.CostProvenance_COST_PROVENANCE_BILLED,
								},
								{
									Kind:       pbc.MetricKind_METRIC_KIND_ENERGY_CONSUMPTION,
									Value:      0,
									Unit:       "kWh",
									Provenance: pbc.CostProvenance_COST_PROVENANCE_UNSPECIFIED,
								},
								{
									Kind:  pbc.MetricKind_METRIC_KIND_WATER_USAGE,
									Value: math.NaN(),
									Unit:  "L",
								},
								{Kind: pbc.MetricKind_METRIC_KIND_WATER_USAGE, Value: -20, Unit: "L"},
								nil,
							},
							ProjectedImpactMetrics: []*pbc.ImpactMetric{
								{
									Kind:       pbc.MetricKind_METRIC_KIND_CARBON_FOOTPRINT,
									Value:      800,
									Unit:       "gCO2e",
									Provenance: pbc.CostProvenance_COST_PROVENANCE_ESTIMATED,
								},
								{
									Kind:       pbc.MetricKind_METRIC_KIND_WATER_USAGE,
									Value:      math.Inf(1),
									Unit:       "L",
									Provenance: pbc.CostProvenance_COST_PROVENANCE_ESTIMATED,
								},
							},
						},
					},
					{
						Id:          "rec-none",
						Category:    pbc.RecommendationCategory_RECOMMENDATION_CATEGORY_COST,
						ActionType:  pbc.RecommendationActionType_RECOMMENDATION_ACTION_TYPE_RIGHTSIZE,
						Description: "No metrics",
						Impact: &pbc.RecommendationImpact{
							EstimatedSavings: 10,
							Currency:         "USD",
						},
					},
				},
			}, nil
		},
	}

	adapter := &clientAdapter{client: mockClient}
	resp, err := adapter.GetRecommendations(context.Background(), &GetRecommendationsRequest{})
	require.NoError(t, err)
	require.Len(t, resp.Recommendations, 2)

	got := resp.Recommendations[0].Impact
	require.NotNil(t, got)
	require.Len(t, got.CurrentImpactMetrics, 2)
	assert.Equal(t, ImpactMetric{
		Kind:       "METRIC_KIND_CARBON_FOOTPRINT",
		Value:      1200,
		Unit:       "gCO2e",
		Provenance: "COST_PROVENANCE_BILLED",
	}, got.CurrentImpactMetrics[0])
	assert.Equal(t, ImpactMetric{
		Kind:       "METRIC_KIND_ENERGY_CONSUMPTION",
		Value:      0,
		Unit:       "kWh",
		Provenance: "",
	}, got.CurrentImpactMetrics[1])

	require.Len(t, got.ProjectedImpactMetrics, 1)
	assert.Equal(t, ImpactMetric{
		Kind:       "METRIC_KIND_CARBON_FOOTPRINT",
		Value:      800,
		Unit:       "gCO2e",
		Provenance: "COST_PROVENANCE_ESTIMATED",
	}, got.ProjectedImpactMetrics[0])

	plain := resp.Recommendations[1].Impact
	require.NotNil(t, plain)
	assert.Nil(t, plain.CurrentImpactMetrics)
	assert.Nil(t, plain.ProjectedImpactMetrics)
}
