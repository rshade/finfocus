package engine

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/pluginhost"
)

func TestEstimateCostMapsSupportLifecycle(t *testing.T) {
	t.Parallel()
	standard, extended := 100.0, 130.0
	start := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	mock := &estimateMockPlugin{
		estimateCostFunc: func(_ context.Context, in *pbc.EstimateCostRequest, _ ...grpc.CallOption) (*pbc.EstimateCostResponse, error) {
			resp := &pbc.EstimateCostResponse{Currency: "EUR", CostMonthly: 100}
			if in.GetAttributes().GetFields()["size"].GetStringValue() == "large" {
				resp.SupportLifecycle = &pbc.SupportLifecycle{
					CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
					Phases: []*pbc.SupportPhaseWindow{
						{
							Phase:       pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
							End:         timestamppb.New(start),
							MonthlyCost: &standard,
						},
						{
							Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
							Start:       timestamppb.New(start),
							MonthlyCost: &extended,
						},
					},
				}
			}
			return resp, nil
		},
	}
	eng := New([]*pluginhost.Client{{Name: "lifecycle", API: mock}}, &mockSpecLoader{})
	result, err := eng.EstimateCost(context.Background(), &EstimateRequest{
		Resource: &ResourceDescriptor{
			Provider:   "fixture",
			Type:       "fixture:db/instance:Instance",
			ID:         "db",
			Properties: map[string]any{"size": "small"},
		},
		PropertyOverrides: map[string]string{"size": "large"},
	})
	require.NoError(t, err)
	require.NotNil(t, result)

	assert.Nil(t, result.Baseline.SupportLifecycle)
	require.NotNil(t, result.Modified.SupportLifecycle)
	assert.Equal(
		t,
		"standard → extended 2099-01-01 (+30.00 EUR/month)",
		result.Modified.SupportLifecycle.Display(time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), "EUR"),
	)
}
