package engine

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/pluginhost"
)

func estimateFallbackResult(t *testing.T, rpcErr error) *EstimateResult {
	t.Helper()
	mock := &estimateMockPlugin{
		estimateCostFunc: func(_ context.Context, _ *pbc.EstimateCostRequest, _ ...grpc.CallOption) (*pbc.EstimateCostResponse, error) {
			return nil, rpcErr
		},
	}
	eng := New([]*pluginhost.Client{{Name: "aws-public", API: mock}}, &mockSpecLoader{})
	result, err := eng.EstimateCost(context.Background(), &EstimateRequest{
		Resource: &ResourceDescriptor{
			Provider:   "aws",
			Type:       "aws:ec2/instance:Instance",
			ID:         "i-reason",
			Properties: map[string]any{"instanceType": "t3.micro"},
		},
		PropertyOverrides: map[string]string{"instanceType": "m5.large"},
	})
	require.NoError(t, err)
	require.NotNil(t, result)
	return result
}

func TestEstimateCost_FallbackReason(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "unimplemented says the RPC is not available",
			err:  status.Error(codes.Unimplemented, "EstimateCost not implemented"),
			want: "plugin EstimateCost not available",
		},
		{
			name: "invalid argument carries the plugin's rejection",
			err:  status.Error(codes.InvalidArgument, "region is required for EstimateCost"),
			want: "plugin EstimateCost failed: aws-public: region is required for EstimateCost",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := estimateFallbackResult(t, tt.err)
			assert.True(t, result.UsedFallback)
			assert.Equal(t, tt.want, result.FallbackReason)
			assert.Equal(t, tt.want, result.FallbackNote())
		})
	}
}

func TestEstimateCost_FallbackReasonKeepsRejectionOverUnimplemented(t *testing.T) {
	t.Parallel()

	rejecting := &estimateMockPlugin{
		estimateCostFunc: func(_ context.Context, _ *pbc.EstimateCostRequest, _ ...grpc.CallOption) (*pbc.EstimateCostResponse, error) {
			return nil, status.Error(codes.InvalidArgument, "region is required for EstimateCost")
		},
	}
	unimplemented := &estimateMockPlugin{
		estimateCostFunc: func(_ context.Context, _ *pbc.EstimateCostRequest, _ ...grpc.CallOption) (*pbc.EstimateCostResponse, error) {
			return nil, status.Error(codes.Unimplemented, "EstimateCost not implemented")
		},
	}
	eng := New([]*pluginhost.Client{
		{Name: "a-rejects", API: rejecting},
		{Name: "b-unimplemented", API: unimplemented},
	}, &mockSpecLoader{})

	result, err := eng.EstimateCost(context.Background(), &EstimateRequest{
		Resource: &ResourceDescriptor{
			Provider:   "aws",
			Type:       "aws:ec2/instance:Instance",
			ID:         "i-reason",
			Properties: map[string]any{"instanceType": "t3.micro"},
		},
		PropertyOverrides: map[string]string{"instanceType": "m5.large"},
	})
	require.NoError(t, err)
	assert.Equal(t, "plugin EstimateCost failed: a-rejects: region is required for EstimateCost", result.FallbackReason)
}

func TestEstimateCost_NoPluginFallbackReason(t *testing.T) {
	t.Parallel()

	eng := New(nil, &mockSpecLoader{})
	result, err := eng.EstimateCost(context.Background(), &EstimateRequest{
		Resource: &ResourceDescriptor{
			Provider:   "aws",
			Type:       "aws:ec2/instance:Instance",
			ID:         "i-reason",
			Properties: map[string]any{"instanceType": "t3.micro"},
		},
		PropertyOverrides: map[string]string{"instanceType": "m5.large"},
	})
	require.NoError(t, err)
	assert.Equal(t, "no plugin available", result.FallbackNote())
}

func TestEstimateResult_FallbackNote(t *testing.T) {
	t.Parallel()

	assert.Empty(t, (*EstimateResult)(nil).FallbackNote())
	assert.Empty(t, (&EstimateResult{FallbackReason: "stale"}).FallbackNote())
	assert.Equal(t, "plugin EstimateCost not available", (&EstimateResult{UsedFallback: true}).FallbackNote())
}

func unpriced(message string) *CostResult {
	return &CostResult{Error: &StructuredError{Code: "NO_COST_DATA", Message: message}}
}

func TestEstimateResult_UnpricedReasons(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		result *EstimateResult
		want   []string
	}{
		{name: "nil result", result: nil, want: nil},
		{name: "both priced", result: &EstimateResult{Baseline: &CostResult{}, Modified: &CostResult{}}, want: nil},
		{
			name:   "same reason on both sides is listed once",
			result: &EstimateResult{Baseline: unpriced("region required"), Modified: unpriced("region required")},
			want:   []string{"region required"},
		},
		{
			name:   "modified only",
			result: &EstimateResult{Baseline: &CostResult{}, Modified: unpriced("region required")},
			want:   []string{"region required"},
		},
		{
			name:   "baseline only",
			result: &EstimateResult{Baseline: unpriced("no sku"), Modified: &CostResult{}},
			want:   []string{"no sku"},
		},
		{
			name:   "different reasons",
			result: &EstimateResult{Baseline: unpriced("no sku"), Modified: unpriced("region required")},
			want:   []string{"no sku", "region required"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.result.UnpricedReasons())
		})
	}
}

func TestEstimateResult_ModifiedUnpricedReason(t *testing.T) {
	t.Parallel()

	assert.Empty(t, (*EstimateResult)(nil).ModifiedUnpricedReason())
	assert.Equal(t, "no modified cost returned", (&EstimateResult{}).ModifiedUnpricedReason())
	assert.Empty(t, (&EstimateResult{Modified: &CostResult{}}).ModifiedUnpricedReason())
	region := &EstimateResult{Modified: unpriced("region required")}
	assert.Equal(t, "region required", region.ModifiedUnpricedReason())
	blank := &CostResult{Error: &StructuredError{Code: "NO_COST_DATA"}, Notes: "declined"}
	assert.Equal(t, "declined", (&EstimateResult{Modified: blank}).ModifiedUnpricedReason())
}
