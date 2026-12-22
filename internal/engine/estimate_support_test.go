package engine

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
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
	assert.Nil(t, result.SupportTransition)
	require.NotNil(t, result.Modified.SupportLifecycle)
	assert.Equal(
		t,
		"standard → extended 2099-01-01 (+30.00 EUR/month)",
		result.Modified.SupportLifecycle.Display(time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), "EUR"),
	)
}

func TestEstimateCostComputesSupportTransition(t *testing.T) {
	t.Parallel()
	future := time.Date(2099, 11, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name           string
		baselineResp   *pbc.EstimateCostResponse
		modifiedResp   *pbc.EstimateCostResponse
		wantTransition bool
		wantDisplay    string
	}{
		{
			name: "version upgrade extended to standard saves monthly cost",
			baselineResp: &pbc.EstimateCostResponse{
				Currency:    "USD",
				CostMonthly: 130,
				SupportLifecycle: &pbc.SupportLifecycle{
					CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
				},
			},
			modifiedResp: &pbc.EstimateCostResponse{
				Currency:    "USD",
				CostMonthly: 100,
				SupportLifecycle: &pbc.SupportLifecycle{
					CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
					Phases: []*pbc.SupportPhaseWindow{
						{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: timestamppb.New(future)},
						{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: timestamppb.New(future)},
					},
				},
			},
			wantTransition: true,
			wantDisplay:    "Support: extended → standard, saves $30.00/month (next change 2099-11-01)",
		},
		{
			name: "no lifecycle data leaves transition nil",
			baselineResp: &pbc.EstimateCostResponse{
				Currency:    "USD",
				CostMonthly: 130,
			},
			modifiedResp: &pbc.EstimateCostResponse{
				Currency:    "USD",
				CostMonthly: 100,
			},
			wantTransition: false,
		},
		{
			name: "identical lifecycle leaves transition nil",
			baselineResp: &pbc.EstimateCostResponse{
				Currency:    "USD",
				CostMonthly: 100,
				SupportLifecycle: &pbc.SupportLifecycle{
					CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
				},
			},
			modifiedResp: &pbc.EstimateCostResponse{
				Currency:    "USD",
				CostMonthly: 120,
				SupportLifecycle: &pbc.SupportLifecycle{
					CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
				},
			},
			wantTransition: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mock := &estimateMockPlugin{
				estimateCostFunc: func(_ context.Context, in *pbc.EstimateCostRequest, _ ...grpc.CallOption) (*pbc.EstimateCostResponse, error) {
					if in.GetAttributes().GetFields()["engineVersion"].GetStringValue() == "16" {
						return tc.modifiedResp, nil
					}
					return tc.baselineResp, nil
				},
			}
			eng := New([]*pluginhost.Client{{Name: "lifecycle", API: mock}}, &mockSpecLoader{})
			result, err := eng.EstimateCost(context.Background(), &EstimateRequest{
				Resource: &ResourceDescriptor{
					Provider:   "aws",
					Type:       "aws:rds/instance:Instance",
					ID:         "app-db",
					Properties: map[string]any{"engine": "postgres", "engineVersion": "13"},
				},
				PropertyOverrides: map[string]string{"engineVersion": "16"},
			})
			require.NoError(t, err)
			require.NotNil(t, result)

			if !tc.wantTransition {
				assert.Nil(t, result.SupportTransition)
				return
			}
			require.NotNil(t, result.SupportTransition)
			assert.True(t, result.SupportTransition.PhaseChanged)
			assert.Equal(t, tc.wantDisplay, result.SupportTransition.Display())
		})
	}
}

// versionCalendarSource is a lifecycle source that puts version 16 in standard
// support and every other version in extended support.
func versionCalendarSource(t *testing.T) *pluginhost.Client {
	t.Helper()

	conn := startEngineTestGRPC(t, func(s *grpc.Server) {
		pbc.RegisterSupportLifecycleSourceServiceServer(s, &engineFakeLifecycleSrv{
			fn: func(_ context.Context, req *pbc.GetSupportLifecyclesRequest) (*pbc.GetSupportLifecyclesResponse, error) {
				resp := &pbc.GetSupportLifecyclesResponse{}
				for _, item := range req.GetItems() {
					phase, version := pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, "13"
					if item.GetResource().GetAttributes().GetFields()["engineVersion"].GetStringValue() == "16" {
						phase, version = pbc.SupportPhase_SUPPORT_PHASE_STANDARD, "16"
					}
					resp.Results = append(resp.Results, &pbc.SupportLifecycleResult{
						Result: &pbc.SupportLifecycleResult_Lifecycle{
							Lifecycle: &pbc.SupportLifecycle{
								Product: "postgresql", Version: version, CurrentPhase: phase,
								Phases: []*pbc.SupportPhaseWindow{{
									Phase: phase,
									Start: timestamppb.New(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)),
									End:   timestamppb.New(time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)),
								}},
							},
						},
					})
				}
				return resp, nil
			},
		})
	})
	return &pluginhost.Client{
		Name: "lifecycle-src", Conn: conn,
		Metadata: &proto.PluginMetadata{Capabilities: []string{pluginhost.CapabilityLifecycleSource}},
	}
}

func postgresUpgrade(overrides map[string]string) *EstimateRequest {
	return &EstimateRequest{
		Resource: &ResourceDescriptor{
			Provider: "aws", Type: "aws:rds/instance:Instance", ID: "app-db",
			Properties: map[string]any{"engine": "postgres", "engineVersion": "13", "size": "small"},
		},
		PropertyOverrides: overrides,
	}
}

func TestEstimateCostTransitionUsesLifecycleSource(t *testing.T) {
	t.Parallel()

	mock := &estimateMockPlugin{
		estimateCostFunc: func(context.Context, *pbc.EstimateCostRequest, ...grpc.CallOption) (*pbc.EstimateCostResponse, error) {
			return &pbc.EstimateCostResponse{Currency: "USD", CostMonthly: 100}, nil
		},
	}
	eng := New([]*pluginhost.Client{{Name: "pricer", API: mock}, versionCalendarSource(t)}, &mockSpecLoader{})
	result, err := eng.EstimateCost(context.Background(), postgresUpgrade(map[string]string{"engineVersion": "16"}))
	require.NoError(t, err)
	require.NotNil(t, result.SupportTransition)
	assert.Equal(t, "Support: extended → standard", result.SupportTransition.Display())
}

// projectedOnlyPlugin has no EstimateCost, so estimates fall back to its
// projected price: 130 for version 13 and 100 for any other.
type projectedOnlyPlugin struct{ *estimateMockPlugin }

func (projectedOnlyPlugin) GetProjectedCost(
	_ context.Context, in *proto.GetProjectedCostRequest, _ ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	out := &proto.GetProjectedCostResponse{}
	for _, resource := range in.Resources {
		monthly := 100.0
		if resource.Properties["engineVersion"] == "13" {
			monthly = 130
		}
		out.Results = append(out.Results, &proto.CostResult{Currency: "USD", MonthlyCost: monthly})
	}
	return out, nil
}

func TestEstimateFallbacksReportTheSupportTransition(t *testing.T) {
	t.Parallel()

	noEstimate := &estimateMockPlugin{
		estimateCostFunc: func(context.Context, *pbc.EstimateCostRequest, ...grpc.CallOption) (*pbc.EstimateCostResponse, error) {
			return nil, status.Error(codes.Unimplemented, "no EstimateCost")
		},
	}
	pricer := &pluginhost.Client{Name: "pricer", API: projectedOnlyPlugin{noEstimate}}
	source := versionCalendarSource(t)
	source.API = noEstimate
	eng := New([]*pluginhost.Client{pricer, source}, &mockSpecLoader{})

	for name, estimate := range map[string]func(*EstimateRequest) (*EstimateResult, error){
		"automatic": func(request *EstimateRequest) (*EstimateResult, error) {
			return eng.EstimateCost(context.Background(), request)
		},
		"selected provider": func(request *EstimateRequest) (*EstimateResult, error) {
			return eng.estimateSelectedFallback(context.Background(), pricer, request)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			result, err := estimate(postgresUpgrade(map[string]string{"engineVersion": "16"}))
			require.NoError(t, err)
			assert.True(t, result.UsedFallback)
			assert.Equal(t, "Support: extended → standard, saves $30.00/month", result.SupportTransition.Display())

			// Part of the difference belongs to the other property.
			both, err := estimate(postgresUpgrade(map[string]string{"engineVersion": "16", "size": "large"}))
			require.NoError(t, err)
			require.NotNil(t, both.SupportTransition)
			assert.Nil(t, both.SupportTransition.MonthlyDelta)
			assert.InDelta(t, -30.0, both.TotalChange, 1e-9)
			assert.Equal(t, "Support: extended → standard", both.SupportTransition.Display())

			// An override that repeats the current value changes nothing.
			repeated, err := estimate(postgresUpgrade(map[string]string{"engineVersion": "16", "size": "small"}))
			require.NoError(t, err)
			assert.Equal(t, "Support: extended → standard, saves $30.00/month", repeated.SupportTransition.Display())
		})
	}
}

// unpricedUpgradePlugin prices version 13 and fails on any other.
type unpricedUpgradePlugin struct{ projectedOnlyPlugin }

func (p unpricedUpgradePlugin) GetProjectedCost(
	ctx context.Context, in *proto.GetProjectedCostRequest, opts ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	if in.Resources[0].Properties["engineVersion"] != "13" {
		return nil, status.Error(codes.Internal, "no price")
	}
	return p.projectedOnlyPlugin.GetProjectedCost(ctx, in, opts...)
}

func TestEstimateClaimsNoSavingForAnUnpricedSide(t *testing.T) {
	t.Parallel()

	noEstimate := &estimateMockPlugin{
		estimateCostFunc: func(context.Context, *pbc.EstimateCostRequest, ...grpc.CallOption) (*pbc.EstimateCostResponse, error) {
			return nil, status.Error(codes.Unimplemented, "no EstimateCost")
		},
	}
	source := versionCalendarSource(t)
	source.API = noEstimate
	pricer := &pluginhost.Client{Name: "pricer", API: unpricedUpgradePlugin{projectedOnlyPlugin{noEstimate}}}
	eng := New([]*pluginhost.Client{pricer, source}, &mockSpecLoader{})

	result, err := eng.EstimateCost(context.Background(), postgresUpgrade(map[string]string{"engineVersion": "16"}))
	require.NoError(t, err)
	require.NotEmpty(t, result.UnpricedReasons())
	require.NotNil(t, result.SupportTransition)
	assert.Equal(t, "Support: extended → standard", result.SupportTransition.Display())
}

func TestEstimateReportsCancellationDuringTheSourceLookup(t *testing.T) {
	t.Parallel()

	for name, estimate := range map[string]func(context.Context, *Engine) (*EstimateResult, error){
		"estimate": func(ctx context.Context, eng *Engine) (*EstimateResult, error) {
			return eng.EstimateCost(ctx, postgresUpgrade(map[string]string{"engineVersion": "16"}))
		},
		"selected provider": func(ctx context.Context, eng *Engine) (*EstimateResult, error) {
			return eng.estimateSelectedFallback(ctx, eng.clients[0], postgresUpgrade(map[string]string{"engineVersion": "16"}))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			conn := startEngineTestGRPC(t, func(s *grpc.Server) {
				pbc.RegisterSupportLifecycleSourceServiceServer(s, &engineFakeLifecycleSrv{
					fn: func(context.Context, *pbc.GetSupportLifecyclesRequest) (*pbc.GetSupportLifecyclesResponse, error) {
						cancel()
						return nil, status.Error(codes.Canceled, "caller left")
					},
				})
			})
			source := &pluginhost.Client{
				Name: "lifecycle-src", Conn: conn,
				Metadata: &proto.PluginMetadata{Capabilities: []string{pluginhost.CapabilityLifecycleSource}},
			}
			pricer := projectedOnlyPlugin{&estimateMockPlugin{
				estimateCostFunc: func(context.Context, *pbc.EstimateCostRequest, ...grpc.CallOption) (*pbc.EstimateCostResponse, error) {
					return &pbc.EstimateCostResponse{Currency: "USD", CostMonthly: 100}, nil
				},
			}}
			eng := New([]*pluginhost.Client{{Name: "pricer", API: pricer}, source}, &mockSpecLoader{})

			result, err := estimate(ctx, eng)
			require.ErrorIs(t, err, context.Canceled)
			assert.Nil(t, result)
		})
	}
}
