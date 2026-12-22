package engine

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/proto"
)

func TestConvertProtoRecommendation_ImpactMetrics(t *testing.T) {
	t.Parallel()

	rec := &proto.Recommendation{
		ID:         "rec-1",
		ResourceID: "i-1",
		ActionType: "RIGHTSIZE",
		Impact: &proto.RecommendationImpact{
			EstimatedSavings: 50,
			Currency:         "USD",
			CurrentImpactMetrics: []proto.ImpactMetric{
				{
					Kind:       "METRIC_KIND_CARBON_FOOTPRINT",
					Value:      1200,
					Unit:       "gCO2e",
					Provenance: "COST_PROVENANCE_BILLED",
				},
			},
			ProjectedImpactMetrics: []proto.ImpactMetric{
				{
					Kind:       "METRIC_KIND_CARBON_FOOTPRINT",
					Value:      800,
					Unit:       "gCO2e",
					Provenance: "COST_PROVENANCE_ESTIMATED",
				},
			},
		},
	}

	got := convertProtoRecommendation(rec)
	require.NotNil(t, got.ImpactDetail)
	require.Len(t, got.ImpactDetail.CurrentImpactMetrics, 1)
	require.Len(t, got.ImpactDetail.ProjectedImpactMetrics, 1)
	assert.Equal(t, ImpactMetric{
		Kind:       "METRIC_KIND_CARBON_FOOTPRINT",
		Value:      1200,
		Unit:       "gCO2e",
		Provenance: "COST_PROVENANCE_BILLED",
	}, got.ImpactDetail.CurrentImpactMetrics[0])
	assert.Equal(t, ImpactMetric{
		Kind:       "METRIC_KIND_CARBON_FOOTPRINT",
		Value:      800,
		Unit:       "gCO2e",
		Provenance: "COST_PROVENANCE_ESTIMATED",
	}, got.ImpactDetail.ProjectedImpactMetrics[0])
}

func TestImpactMetricChangesAndDisplay(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		detail      *RecommendationImpactDetail
		wantLen     int
		wantDeltas  []*float64
		wantDisplay string
	}{
		{
			name:        "nil detail",
			detail:      nil,
			wantLen:     0,
			wantDisplay: "",
		},
		{
			name:        "empty metric lists",
			detail:      &RecommendationImpactDetail{CurrentCost: 100},
			wantLen:     0,
			wantDisplay: "",
		},
		{
			name: "reduction below six decimals keeps its direction",
			detail: &RecommendationImpactDetail{
				CurrentImpactMetrics: []ImpactMetric{
					{Kind: "METRIC_KIND_ENERGY_CONSUMPTION", Value: 0.0000004, Unit: "kWh"},
				},
				ProjectedImpactMetrics: []ImpactMetric{
					{Kind: "METRIC_KIND_ENERGY_CONSUMPTION", Value: 0, Unit: "kWh"},
				},
			},
			wantLen:     1,
			wantDeltas:  []*float64{floatPtr(-0.0000004)},
			wantDisplay: "energy -4e-07 kWh",
		},
		{
			name: "carbon reduction without provenance",
			detail: &RecommendationImpactDetail{
				CurrentImpactMetrics: []ImpactMetric{
					{Kind: "METRIC_KIND_CARBON_FOOTPRINT", Value: 1200, Unit: "gCO2e"},
				},
				ProjectedImpactMetrics: []ImpactMetric{
					{Kind: "METRIC_KIND_CARBON_FOOTPRINT", Value: 800, Unit: "gCO2e"},
				},
			},
			wantLen:     1,
			wantDeltas:  []*float64{floatPtr(-400)},
			wantDisplay: "carbon -400 gCO2e",
		},
		{
			name: "carbon reduction same provenance",
			detail: &RecommendationImpactDetail{
				CurrentImpactMetrics: []ImpactMetric{
					{
						Kind:       "METRIC_KIND_CARBON_FOOTPRINT",
						Value:      1200,
						Unit:       "gCO2e",
						Provenance: "COST_PROVENANCE_ESTIMATED",
					},
				},
				ProjectedImpactMetrics: []ImpactMetric{
					{
						Kind:       "METRIC_KIND_CARBON_FOOTPRINT",
						Value:      800,
						Unit:       "gCO2e",
						Provenance: "COST_PROVENANCE_ESTIMATED",
					},
				},
			},
			wantLen:     1,
			wantDeltas:  []*float64{floatPtr(-400)},
			wantDisplay: "carbon -400 gCO2e (estimated)",
		},
		{
			name: "mixed provenance",
			detail: &RecommendationImpactDetail{
				CurrentImpactMetrics: []ImpactMetric{
					{
						Kind:       "METRIC_KIND_CARBON_FOOTPRINT",
						Value:      1200,
						Unit:       "gCO2e",
						Provenance: "COST_PROVENANCE_BILLED",
					},
				},
				ProjectedImpactMetrics: []ImpactMetric{
					{
						Kind:       "METRIC_KIND_CARBON_FOOTPRINT",
						Value:      800,
						Unit:       "gCO2e",
						Provenance: "COST_PROVENANCE_ESTIMATED",
					},
				},
			},
			wantLen:     1,
			wantDeltas:  []*float64{floatPtr(-400)},
			wantDisplay: "carbon -400 gCO2e (billed->estimated)",
		},
		{
			name: "provenance on the current side only",
			detail: &RecommendationImpactDetail{
				CurrentImpactMetrics: []ImpactMetric{
					{
						Kind:       "METRIC_KIND_CARBON_FOOTPRINT",
						Value:      1200,
						Unit:       "gCO2e",
						Provenance: "COST_PROVENANCE_ESTIMATED",
					},
				},
				ProjectedImpactMetrics: []ImpactMetric{
					{Kind: "METRIC_KIND_CARBON_FOOTPRINT", Value: 800, Unit: "gCO2e"},
				},
			},
			wantLen:     1,
			wantDeltas:  []*float64{floatPtr(-400)},
			wantDisplay: "carbon -400 gCO2e (current: estimated)",
		},
		{
			name: "provenance on the projected side only",
			detail: &RecommendationImpactDetail{
				CurrentImpactMetrics: []ImpactMetric{
					{Kind: "METRIC_KIND_CARBON_FOOTPRINT", Value: 1200, Unit: "gCO2e"},
				},
				ProjectedImpactMetrics: []ImpactMetric{
					{
						Kind:       "METRIC_KIND_CARBON_FOOTPRINT",
						Value:      800,
						Unit:       "gCO2e",
						Provenance: "COST_PROVENANCE_ESTIMATED",
					},
				},
			},
			wantLen:     1,
			wantDeltas:  []*float64{floatPtr(-400)},
			wantDisplay: "carbon -400 gCO2e (projected: estimated)",
		},
		{
			name: "one side only current and projected",
			detail: &RecommendationImpactDetail{
				CurrentImpactMetrics: []ImpactMetric{
					{
						Kind:       "METRIC_KIND_ENERGY_CONSUMPTION",
						Value:      10.5,
						Unit:       "kWh",
						Provenance: "COST_PROVENANCE_BILLED",
					},
				},
				ProjectedImpactMetrics: []ImpactMetric{
					{
						Kind:  "METRIC_KIND_WATER_USAGE",
						Value: 25,
						Unit:  "L",
					},
				},
			},
			wantLen:     2,
			wantDeltas:  []*float64{nil, nil},
			wantDisplay: "energy 10.5 kWh [billed] (current), water 25 L (projected)",
		},
		{
			name: "mismatched units produce no delta",
			detail: &RecommendationImpactDetail{
				CurrentImpactMetrics: []ImpactMetric{
					{Kind: "METRIC_KIND_CARBON_FOOTPRINT", Value: 1200, Unit: "gCO2e"},
				},
				ProjectedImpactMetrics: []ImpactMetric{
					{Kind: "METRIC_KIND_CARBON_FOOTPRINT", Value: 0.8, Unit: "kgCO2e"},
				},
			},
			wantLen:     1,
			wantDeltas:  []*float64{nil},
			wantDisplay: "carbon 1200 gCO2e -> 0.8 kgCO2e",
		},
		{
			name: "positive increase and zero real value",
			detail: &RecommendationImpactDetail{
				CurrentImpactMetrics: []ImpactMetric{
					{Kind: "METRIC_KIND_CARBON_FOOTPRINT", Value: 0, Unit: "gCO2e"},
					{Kind: "METRIC_KIND_ENERGY_CONSUMPTION", Value: 5, Unit: "kWh"},
				},
				ProjectedImpactMetrics: []ImpactMetric{
					{Kind: "METRIC_KIND_CARBON_FOOTPRINT", Value: 150, Unit: "gCO2e"},
					{Kind: "METRIC_KIND_ENERGY_CONSUMPTION", Value: 5, Unit: "kWh"},
				},
			},
			wantLen:     2,
			wantDeltas:  []*float64{floatPtr(150), floatPtr(0)},
			wantDisplay: "carbon +150 gCO2e, energy 0 kWh",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			changes := tt.detail.ImpactMetricChanges()
			require.Len(t, changes, tt.wantLen)
			for i, wantDelta := range tt.wantDeltas {
				if wantDelta == nil {
					assert.Nil(t, changes[i].Delta)
				} else {
					require.NotNil(t, changes[i].Delta)
					assert.InDelta(t, *wantDelta, *changes[i].Delta, 1e-9)
				}
			}
			assert.Equal(t, tt.wantDisplay, tt.detail.ImpactDisplay())
		})
	}
}
