package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

func TestEstimateResponseToCostResultCostBreakdown(t *testing.T) {
	t.Parallel()

	resource := &ResourceDescriptor{Type: "aws:ec2/instance:Instance", ID: "i-1"}

	tests := []struct {
		name      string
		breakdown map[string]float64
		want      map[string]float64
		checkCopy bool
	}{
		{
			name:      "carries and clones plugin breakdown",
			breakdown: map[string]float64{"compute": 60, "storage": 40},
			want:      map[string]float64{"compute": 60, "storage": 40},
			checkCopy: true,
		},
		{
			name:      "empty breakdown stays nil",
			breakdown: map[string]float64{},
			want:      nil,
		},
		{
			name:      "infinite component drops the breakdown",
			breakdown: map[string]float64{"compute": 100, "license": math.Inf(1)},
			want:      nil,
		},
		{
			name:      "nil breakdown stays nil",
			breakdown: nil,
			want:      nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			resp := &pbc.EstimateCostResponse{
				Currency:      "USD",
				CostMonthly:   100,
				CostBreakdown: tt.breakdown,
			}
			got := estimateResponseToCostResult(resp, resource)
			require.NotNil(t, got)
			assert.Equal(t, tt.want, got.Breakdown)
			assert.Equal(t, tt.want, got.PluginBreakdown())
			_, err := json.Marshal(got)
			require.NoError(t, err)

			if tt.checkCopy {
				got.Breakdown["compute"] = 999
				assert.InDelta(t, 60.0, resp.GetCostBreakdown()["compute"], 1e-12)
			}
		})
	}
}

func TestTryEstimateCostRPC_CarriesBreakdown(t *testing.T) {
	t.Parallel()

	callCount := 0
	mock := &estimateMockPlugin{
		estimateCostFunc: func(
			_ context.Context, _ *pbc.EstimateCostRequest, _ ...grpc.CallOption,
		) (*pbc.EstimateCostResponse, error) {
			callCount++
			if callCount == 1 {
				return &pbc.EstimateCostResponse{
					Currency:      "USD",
					CostMonthly:   100,
					CostBreakdown: map[string]float64{"compute": 60, "storage": 40},
				}, nil
			}
			return &pbc.EstimateCostResponse{
				Currency:      "USD",
				CostMonthly:   150,
				CostBreakdown: map[string]float64{"compute": 100, "storage": 50},
			}, nil
		},
	}

	eng := New([]*pluginhost.Client{{Name: "test-plugin", API: mock}}, &mockSpecLoader{})
	res, err := eng.EstimateCost(context.Background(), &EstimateRequest{
		Resource: &ResourceDescriptor{
			Provider:   "aws",
			Type:       "aws:ec2/instance:Instance",
			ID:         "i-breakdown",
			Properties: map[string]any{"instanceType": "t3.micro"},
		},
		PropertyOverrides: map[string]string{"instanceType": "m5.large"},
	})
	require.NoError(t, err)
	require.NotNil(t, res)
	assert.Equal(t, map[string]float64{"compute": 60, "storage": 40}, res.Baseline.Breakdown)
	assert.Equal(t, map[string]float64{"compute": 100, "storage": 50}, res.Modified.Breakdown)
}

func TestCostResultPluginBreakdown(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    map[string]float64
		reported bool
		want     map[string]float64
	}{
		{name: "nil", input: nil},
		{name: "empty but reported", input: map[string]float64{}, reported: true},
		{name: "core's unit_price", input: map[string]float64{"unit_price": 0.14}},
		{name: "core's base_cost", input: map[string]float64{"base_cost": 7.59}},
		{
			name: "plugin's only component is named unit_price", reported: true,
			input: map[string]float64{"unit_price": 100}, want: map[string]float64{"unit_price": 100},
		},
		{
			name: "plugin's only component is named base_cost", reported: true,
			input: map[string]float64{"base_cost": 100}, want: map[string]float64{"base_cost": 100},
		},
		{
			name: "several components", reported: true,
			input: map[string]float64{"compute": 60, "storage": 40},
			want:  map[string]float64{"compute": 60, "storage": 40},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := &CostResult{Breakdown: tt.input, BreakdownReported: tt.reported}
			assert.Equal(t, tt.want, result.PluginBreakdown())
		})
	}
}

// Whether a plugin sent the breakdown must survive the cache: the component's
// name alone can't tell it from one that core made up.
func TestGetProjectedCost_BreakdownOriginSurvivesTheCache(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name   string
		result proto.CostResult
		want   map[string]float64
	}{
		{
			name: "plugin's only component is named base_cost",
			result: proto.CostResult{
				CostBreakdown: map[string]float64{"base_cost": 100}, BreakdownReported: true,
			},
			want: map[string]float64{"base_cost": 100},
		},
		{
			name:   "core's unit_price",
			result: proto.CostResult{CostBreakdown: map[string]float64{"unit_price": 0.14}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tt.result.Currency, tt.result.MonthlyCost = "USD", 100
			client := makeNonBatchClient("test-plugin", &mockBatchCostSourceClient{
				getProjectedCostFunc: func(
					_ context.Context, _ *proto.GetProjectedCostRequest, _ ...grpc.CallOption,
				) (*proto.GetProjectedCostResponse, error) {
					return &proto.GetProjectedCostResponse{Results: []*proto.CostResult{&tt.result}}, nil
				},
			})
			eng := New([]*pluginhost.Client{client}, nil).WithCache(newRecCache(t))

			for _, adapter := range []string{"test-plugin", "test-plugin (cached)"} {
				results, err := eng.GetProjectedCost(context.Background(), makeTestResources(1))
				require.NoError(t, err)
				require.Len(t, results, 1)
				assert.Equal(t, adapter, results[0].Adapter)
				assert.Equal(t, tt.want, results[0].PluginBreakdown())
			}
		})
	}
}

func TestRenderProjectedDiff_ShowsCostBreakdownComponents(t *testing.T) {
	t.Parallel()

	diff := &DiffResult{
		Entries: []DiffEntry{{
			Operation:    DiffOperationCreate,
			ResourceType: "aws:ec2/instance:Instance",
			ResourceID:   "web",
			Currency:     "USD",
			After: &CostResult{
				ResourceType: "aws:ec2/instance:Instance",
				ResourceID:   "web",
				Currency:     "USD",
				Monthly:      100,
				Breakdown:    map[string]float64{"compute": 60, "storage": 40},
			},
			DeltaMonthly: 100,
		}},
		Summary: DiffSummary{
			TotalAfter: 100,
			TotalDelta: 100,
			Currency:   "USD",
			Creates:    1,
		},
	}

	var tableBuf bytes.Buffer
	require.NoError(t, RenderProjectedDiff(&tableBuf, OutputTable, diff, true))
	assert.Contains(t, tableBuf.String(), "compute")
	assert.Contains(t, tableBuf.String(), "60.00")
	assert.Contains(t, tableBuf.String(), "storage")
	assert.Contains(t, tableBuf.String(), "40.00")
	assert.NotContains(t, tableBuf.String(), "unit_price")

	var jsonBuf bytes.Buffer
	require.NoError(t, RenderProjectedDiff(&jsonBuf, OutputJSON, diff, false))
	var doc struct {
		Finfocus struct {
			Resources []struct {
				Breakdown map[string]float64 `json:"breakdown"`
			} `json:"resources"`
		} `json:"finfocus"`
	}
	require.NoError(t, json.Unmarshal(jsonBuf.Bytes(), &doc))
	require.Len(t, doc.Finfocus.Resources, 1)
	assert.Equal(t, map[string]float64{"compute": 60, "storage": 40}, doc.Finfocus.Resources[0].Breakdown)
}
