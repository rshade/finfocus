package proto

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

func TestMapProjectedProtoCostBreakdown(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		resp      *pbc.GetProjectedCostResponse
		want      map[string]float64
		wantUnit  float64
		reported  bool
		checkCopy bool
	}{
		{
			name: "plugin breakdown carried and cloned",
			resp: &pbc.GetProjectedCostResponse{
				Currency:      "USD",
				CostPerMonth:  100,
				UnitPrice:     0.14,
				CostBreakdown: map[string]float64{"compute": 60, "storage": 40},
			},
			want:      map[string]float64{"compute": 60, "storage": 40},
			wantUnit:  0.14,
			reported:  true,
			checkCopy: true,
		},
		{
			name: "a plugin's only component may be named unit_price",
			resp: &pbc.GetProjectedCostResponse{
				Currency:      "USD",
				CostPerMonth:  100,
				UnitPrice:     0.14,
				CostBreakdown: map[string]float64{"unit_price": 100},
			},
			want:     map[string]float64{"unit_price": 100},
			wantUnit: 0.14,
			reported: true,
		},
		{
			name: "empty breakdown falls back to unit_price",
			resp: &pbc.GetProjectedCostResponse{
				Currency:      "USD",
				CostPerMonth:  100,
				UnitPrice:     0.14,
				CostBreakdown: map[string]float64{},
			},
			want:     map[string]float64{"unit_price": 0.14},
			wantUnit: 0.14,
		},
		{
			name: "nil breakdown falls back to unit_price",
			resp: &pbc.GetProjectedCostResponse{
				Currency:     "USD",
				CostPerMonth: 100,
				UnitPrice:    0.14,
			},
			want:     map[string]float64{"unit_price": 0.14},
			wantUnit: 0.14,
		},
		{
			name: "breakdown with a value that is not a number is not used",
			resp: &pbc.GetProjectedCostResponse{
				Currency:      "USD",
				CostPerMonth:  100,
				UnitPrice:     0.14,
				CostBreakdown: map[string]float64{"compute": 100, "license": math.NaN()},
			},
			want:     map[string]float64{"unit_price": 0.14},
			wantUnit: 0.14,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := mapProjectedProto(tt.resp)
			require.NotNil(t, got)
			assert.Equal(t, tt.want, got.CostBreakdown)
			assert.Equal(t, tt.reported, got.BreakdownReported)
			assert.InDelta(t, tt.wantUnit, got.HourlyCost, 1e-12)

			if tt.checkCopy {
				got.CostBreakdown["compute"] = 999
				assert.InDelta(t, 60.0, tt.resp.GetCostBreakdown()["compute"], 1e-12)
			}
		})
	}
}
