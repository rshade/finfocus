// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

// provenancePlugin is one actual-cost plugin with a fixed total and provenance.
type provenancePlugin struct {
	mockCostSourceClient

	total      float64
	provenance pbc.CostProvenance
	monthly    float64
	breakdown  map[string]float64
	empty      bool
	fail       error
	hang       bool
	calls      atomic.Int32
}

func (p *provenancePlugin) GetActualCost(
	ctx context.Context, _ *proto.GetActualCostRequest, _ ...grpc.CallOption,
) (*proto.GetActualCostResponse, error) {
	p.calls.Add(1)
	if p.hang {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if p.fail != nil {
		return nil, p.fail
	}
	if p.empty {
		return &proto.GetActualCostResponse{}, nil
	}
	return &proto.GetActualCostResponse{Results: []*proto.ActualCostResult{{
		Currency:      "USD",
		TotalCost:     p.total,
		Provenance:    p.provenance,
		CostBreakdown: p.breakdown,
	}}}, nil
}

func (p *provenancePlugin) GetProjectedCost(
	_ context.Context, _ *proto.GetProjectedCostRequest, _ ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	if p.monthly == 0 {
		return &proto.GetProjectedCostResponse{}, nil
	}
	return &proto.GetProjectedCostResponse{Results: []*proto.CostResult{{
		Currency: "USD", MonthlyCost: p.monthly, HourlyCost: p.monthly / HoursPerMonth,
	}}}, nil
}

func provenanceClients(plugins ...*provenancePlugin) []*pluginhost.Client {
	names := []string{"aws-public", "cloudzero", "flexera"}
	clients := make([]*pluginhost.Client, len(plugins))
	for i, plugin := range plugins {
		name := names[i]
		clients[i] = makeNonBatchClient(name, plugin)
	}
	return clients
}

func provenanceWindow() (time.Time, time.Time) {
	return time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
}

func provenanceCreated() time.Time {
	from, _ := provenanceWindow()
	return from.Add(-24 * time.Hour)
}

func runProvenance(t *testing.T, clients []*pluginhost.Client, resource ResourceDescriptor) *CostResultWithErrors {
	t.Helper()
	from, to := provenanceWindow()
	eng := New(clients, nil)
	result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
		Resources: []ResourceDescriptor{resource},
		From:      from,
		To:        to,
	})
	require.NoError(t, err)
	return result
}

func TestActualCostPrefersBilledOverEarlierEstimate(t *testing.T) {
	t.Parallel()

	estimate := &provenancePlugin{
		total: 14.10, provenance: pbc.CostProvenance_COST_PROVENANCE_ESTIMATED,
	}
	billed := &provenancePlugin{
		total: 19.56, provenance: pbc.CostProvenance_COST_PROVENANCE_BILLED,
	}
	result := runProvenance(t, provenanceClients(estimate, billed), ResourceDescriptor{
		Type: "aws:ec2/instance:Instance", ID: "i-win", Provider: "aws",
	})

	require.Len(t, result.Results, 1)
	assert.Equal(t, "cloudzero", result.Results[0].Adapter)
	assert.InDelta(t, 19.56, result.Results[0].TotalCost, 1e-9)
	assert.Equal(t, int32(1), estimate.calls.Load())
	assert.Equal(t, int32(1), billed.calls.Load())
	assert.Empty(t, result.Errors)
}

func TestActualCostUnspecifiedBeatsEstimate(t *testing.T) {
	t.Parallel()

	estimate := &provenancePlugin{
		total: 14.10, provenance: pbc.CostProvenance_COST_PROVENANCE_ESTIMATED,
		breakdown: map[string]float64{"aws-public-fallback billed": 14.10},
	}
	unset := &provenancePlugin{total: 3.50}
	result := runProvenance(t, provenanceClients(estimate, unset), ResourceDescriptor{
		Type: "aws:ec2/instance:Instance", ID: "i-nat", Provider: "aws",
	})

	require.Len(t, result.Results, 1)
	assert.Equal(t, "cloudzero", result.Results[0].Adapter)
	assert.InDelta(t, 3.50, result.Results[0].TotalCost, 1e-9)
	assert.Equal(t, int32(1), estimate.calls.Load())
	assert.Equal(t, int32(1), unset.calls.Load())
}

func TestActualCostEqualRankKeepsEarlierPlugin(t *testing.T) {
	t.Parallel()

	first := &provenancePlugin{total: 10}
	second := &provenancePlugin{total: 99}
	result := runProvenance(t, provenanceClients(first, second), ResourceDescriptor{
		Type: "aws:ec2/instance:Instance", ID: "i-tie", Provider: "aws",
	})

	require.Len(t, result.Results, 1)
	assert.Equal(t, "aws-public", result.Results[0].Adapter)
	assert.InDelta(t, 10.0, result.Results[0].TotalCost, 1e-9)
	assert.Equal(t, int32(1), first.calls.Load())
	assert.Equal(t, int32(1), second.calls.Load(), "an unset result does not end the search")
}

func TestActualCostBilledResultStopsTheSearch(t *testing.T) {
	t.Parallel()

	billed := &provenancePlugin{
		total: 19.56, provenance: pbc.CostProvenance_COST_PROVENANCE_BILLED,
	}
	later := &provenancePlugin{
		total: 1, provenance: pbc.CostProvenance_COST_PROVENANCE_BILLED,
	}
	result := runProvenance(t, provenanceClients(billed, later), ResourceDescriptor{
		Type: "aws:ec2/instance:Instance", ID: "i-stop", Provider: "aws",
	})

	require.Len(t, result.Results, 1)
	assert.Equal(t, "aws-public", result.Results[0].Adapter)
	assert.InDelta(t, 19.56, result.Results[0].TotalCost, 1e-9)
	assert.Equal(t, int32(1), billed.calls.Load())
	assert.Equal(t, int32(0), later.calls.Load())
}

func TestActualCostLowerPriorityBillBeatsHigherPriorityEstimate(t *testing.T) {
	t.Parallel()

	estimate := &provenancePlugin{
		total: 14.10, provenance: pbc.CostProvenance_COST_PROVENANCE_ESTIMATED,
	}
	billed := &provenancePlugin{
		total: 19.56, provenance: pbc.CostProvenance_COST_PROVENANCE_BILLED,
	}
	estimateClient := makeNonBatchClient("aws-public", estimate)
	billedClient := makeNonBatchClient("cloudzero", billed)
	eng := New([]*pluginhost.Client{estimateClient, billedClient}, nil).WithRouter(&mockRouter{
		selectPluginsFunc: func(context.Context, ResourceDescriptor, string) []PluginMatch {
			return []PluginMatch{
				{Client: estimateClient, Priority: 30, Fallback: true},
				{Client: billedClient, Priority: 10, Fallback: true},
			}
		},
	})
	from, to := provenanceWindow()
	result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
		Resources: []ResourceDescriptor{{
			Type: "aws:ec2/instance:Instance", ID: "i-pri", Provider: "aws",
		}},
		From: from, To: to,
	})
	require.NoError(t, err)

	require.Len(t, result.Results, 1)
	assert.Equal(t, "cloudzero", result.Results[0].Adapter)
	assert.InDelta(t, 19.56, result.Results[0].TotalCost, 1e-9)
	assert.Equal(t, int32(1), estimate.calls.Load())
	assert.Equal(t, int32(1), billed.calls.Load())
}

func TestActualCostEstimatedZeroDoesNotHideLaterBill(t *testing.T) {
	t.Parallel()

	from, _ := provenanceWindow()
	estimate := &provenancePlugin{
		provenance: pbc.CostProvenance_COST_PROVENANCE_ESTIMATED,
		monthly:    730,
	}
	billed := &provenancePlugin{
		total: 19.56, provenance: pbc.CostProvenance_COST_PROVENANCE_BILLED,
	}
	result := runProvenance(t, provenanceClients(estimate, billed), estimateResource(from.Add(-24*time.Hour)))

	require.Len(t, result.Results, 1)
	assert.Equal(t, "cloudzero", result.Results[0].Adapter)
	assert.InDelta(t, 19.56, result.Results[0].TotalCost, 1e-9)
}

func TestActualCostBilledZeroSkipsStateEstimate(t *testing.T) {
	t.Parallel()

	from, _ := provenanceWindow()
	billed := &provenancePlugin{
		provenance: pbc.CostProvenance_COST_PROVENANCE_BILLED,
		monthly:    730,
	}
	result := runProvenance(t, provenanceClients(billed), estimateResource(from.Add(-24*time.Hour)))

	require.Len(t, result.Results, 1)
	assert.Equal(t, "aws-public", result.Results[0].Adapter)
	assert.InDelta(t, 0.0, result.Results[0].TotalCost, 1e-9)
}

func TestActualCostNoRowsAfterAnAnswerIsNotAnError(t *testing.T) {
	t.Parallel()

	estimate := &provenancePlugin{
		total: 14.10, provenance: pbc.CostProvenance_COST_PROVENANCE_ESTIMATED,
	}
	empty := &provenancePlugin{empty: true}
	result := runProvenance(t, provenanceClients(estimate, empty), ResourceDescriptor{
		Type: "aws:ec2/instance:Instance", ID: "i-free", Provider: "aws",
	})

	require.Len(t, result.Results, 1)
	assert.Equal(t, "aws-public", result.Results[0].Adapter)
	assert.InDelta(t, 14.10, result.Results[0].TotalCost, 1e-9)
	assert.Empty(t, result.Errors)
	assert.Equal(t, int32(1), empty.calls.Load())
}

func TestActualCostNoRowsBeforeAnAnswerIsNotAnError(t *testing.T) {
	t.Parallel()

	empty := &provenancePlugin{empty: true}
	billed := &provenancePlugin{
		total: 19.56, provenance: pbc.CostProvenance_COST_PROVENANCE_BILLED,
	}
	result := runProvenance(t, provenanceClients(empty, billed), ResourceDescriptor{
		Type: "aws:ec2/instance:Instance", ID: "i-eip", Provider: "aws",
	})

	require.Len(t, result.Results, 1)
	assert.Equal(t, "cloudzero", result.Results[0].Adapter)
	assert.InDelta(t, 19.56, result.Results[0].TotalCost, 1e-9)
	assert.Empty(t, result.Errors)
	assert.Equal(t, int32(1), empty.calls.Load())
	assert.Equal(t, int32(1), billed.calls.Load())
}

func TestActualCostNoRowsFromEveryPluginStaysAnError(t *testing.T) {
	t.Parallel()

	first := &provenancePlugin{empty: true}
	second := &provenancePlugin{empty: true}
	result := runProvenance(t, provenanceClients(first, second), ResourceDescriptor{
		Type: "aws:ec2/instance:Instance", ID: "i-none", Provider: "aws",
	})

	require.NotEmpty(t, result.Errors)
	assert.ErrorIs(t, result.Errors[0].Error, ErrNoCostData)
}

func TestActualCostEarlierPluginFailureStaysWithTheLaterPrice(t *testing.T) {
	t.Parallel()

	failed := &provenancePlugin{fail: errors.New("billing down")}
	estimate := &provenancePlugin{
		total: 14.10, provenance: pbc.CostProvenance_COST_PROVENANCE_ESTIMATED,
	}
	result := runProvenance(t, provenanceClients(failed, estimate), ResourceDescriptor{
		Type: "aws:ec2/instance:Instance", ID: "i-down-first", Provider: "aws",
	})

	require.Len(t, result.Results, 1)
	assert.Equal(t, "cloudzero", result.Results[0].Adapter)
	require.Len(t, result.Errors, 1)
	assert.Equal(t, "aws-public", result.Errors[0].PluginName)
	assert.ErrorContains(t, result.Errors[0].Error, "billing down")
}

func TestActualCostLaterPluginFailureStaysWithTheEstimate(t *testing.T) {
	t.Parallel()

	estimate := &provenancePlugin{
		total: 14.10, provenance: pbc.CostProvenance_COST_PROVENANCE_ESTIMATED,
	}
	failed := &provenancePlugin{fail: errors.New("billing down")}
	result := runProvenance(t, provenanceClients(estimate, failed), ResourceDescriptor{
		Type: "aws:ec2/instance:Instance", ID: "i-down", Provider: "aws",
	})

	require.Len(t, result.Results, 1)
	assert.Equal(t, "aws-public", result.Results[0].Adapter)
	assert.InDelta(t, 14.10, result.Results[0].TotalCost, 1e-9)
	require.Len(t, result.Errors, 1)
	assert.Equal(t, "cloudzero", result.Errors[0].PluginName)
	assert.ErrorContains(t, result.Errors[0].Error, "billing down")
}

func TestActualCostProvenanceIsNotCachedJSON(t *testing.T) {
	t.Parallel()

	body, err := json.Marshal(CostResult{
		Adapter:    "cloudzero",
		TotalCost:  19.56,
		Provenance: CostProvenanceBilled,
	})
	require.NoError(t, err)
	assert.NotContains(t, string(body), "Provenance")
	assert.NotContains(t, string(body), "provenance")

	var decoded CostResult
	require.NoError(t, json.Unmarshal(body, &decoded))
	assert.Equal(t, CostProvenanceUnspecified, decoded.Provenance)
}

func TestActualCostWithOptionsKeepsTheEarlierEqualRank(t *testing.T) {
	t.Parallel()

	first := &provenancePlugin{total: 10}
	second := &provenancePlugin{total: 99}
	from, to := provenanceWindow()
	results, err := New(provenanceClients(first, second), nil).GetActualCostWithOptions(
		context.Background(), ActualCostRequest{
			Resources: []ResourceDescriptor{{
				Type: "aws:ec2/instance:Instance", ID: "i-opt-tie", Provider: "aws",
			}},
			From: from, To: to,
		})
	require.NoError(t, err)

	require.Len(t, results, 1)
	assert.Equal(t, "aws-public", results[0].Adapter)
	assert.InDelta(t, 10.0, results[0].TotalCost, 1e-9)
	assert.Equal(t, int32(1), second.calls.Load())
}

func TestActualCostWithOptionsPrefersBilledOverEarlierEstimate(t *testing.T) {
	t.Parallel()

	estimate := &provenancePlugin{
		total: 14.10, provenance: pbc.CostProvenance_COST_PROVENANCE_ESTIMATED,
	}
	billed := &provenancePlugin{
		total: 19.56, provenance: pbc.CostProvenance_COST_PROVENANCE_BILLED,
	}
	from, to := provenanceWindow()
	results, err := New(provenanceClients(estimate, billed), nil).GetActualCostWithOptions(
		context.Background(), ActualCostRequest{
			Resources: []ResourceDescriptor{{
				Type: "aws:ec2/instance:Instance", ID: "i-opt", Provider: "aws",
			}},
			From: from, To: to,
		})
	require.NoError(t, err)

	require.Len(t, results, 1)
	assert.Equal(t, "cloudzero", results[0].Adapter)
	assert.InDelta(t, 19.56, results[0].TotalCost, 1e-9)
	assert.Equal(t, int32(1), estimate.calls.Load())
	assert.Equal(t, int32(1), billed.calls.Load())
}

func TestActualCostWithOptionsBatchEstimateDoesNotHideLaterBill(t *testing.T) {
	t.Parallel()

	unaryCalls := 0
	estimate := &mockBatchCostSourceClient{
		getActualCostFunc: func(
			context.Context, *proto.GetActualCostRequest, ...grpc.CallOption,
		) (*proto.GetActualCostResponse, error) {
			unaryCalls++
			return &proto.GetActualCostResponse{}, nil
		},
		batchCostFunc: func(
			_ context.Context, in *pbc.BatchCostRequest, _ ...grpc.CallOption,
		) (*pbc.BatchCostResponse, error) {
			results := make([]*pbc.ResourceCostResult, len(in.GetResources()))
			for i, res := range in.GetResources() {
				results[i] = &pbc.ResourceCostResult{
					Resource: res,
					Result: &pbc.ResourceCostResult_CostData{CostData: &pbc.CostData{
						Data: &pbc.CostData_ActualCost{ActualCost: &pbc.ActualCostData{
							Results: []*pbc.ActualCostResult{{
								Cost:       14.10,
								Provenance: pbc.CostProvenance_COST_PROVENANCE_ESTIMATED,
							}},
						}},
					}},
				}
			}
			return &pbc.BatchCostResponse{Results: results}, nil
		},
	}
	billed := &provenancePlugin{
		total: 19.56, provenance: pbc.CostProvenance_COST_PROVENANCE_BILLED,
	}
	from, to := provenanceWindow()
	results, err := New([]*pluginhost.Client{
		makeBatchCapableClient("aws-public", estimate),
		makeNonBatchClient("cloudzero", billed),
	}, nil).GetActualCostWithOptions(context.Background(), ActualCostRequest{
		Resources: []ResourceDescriptor{instanceWithProps("i-batch", nil)},
		From:      from, To: to,
	})
	require.NoError(t, err)

	require.Len(t, results, 1)
	assert.Equal(t, "cloudzero", results[0].Adapter)
	assert.InDelta(t, 19.56, results[0].TotalCost, 1e-9)
	assert.Zero(t, unaryCalls, "the batch answer stands in for the estimate plugin")
	assert.Equal(t, int32(1), billed.calls.Load())
}

func TestActualCostBilledBatchZeroSkipsStateEstimate(t *testing.T) {
	t.Parallel()

	from, _ := provenanceWindow()
	billedBatch := &mockBatchCostSourceClient{
		getProjectedCostFunc: func(
			context.Context, *proto.GetProjectedCostRequest, ...grpc.CallOption,
		) (*proto.GetProjectedCostResponse, error) {
			return &proto.GetProjectedCostResponse{Results: []*proto.CostResult{{
				Currency: "USD", MonthlyCost: 730, HourlyCost: 1,
			}}}, nil
		},
		batchCostFunc: func(
			_ context.Context, in *pbc.BatchCostRequest, _ ...grpc.CallOption,
		) (*pbc.BatchCostResponse, error) {
			results := make([]*pbc.ResourceCostResult, len(in.GetResources()))
			for i, res := range in.GetResources() {
				results[i] = &pbc.ResourceCostResult{
					Resource: res,
					Result: &pbc.ResourceCostResult_CostData{CostData: &pbc.CostData{
						Data: &pbc.CostData_ActualCost{ActualCost: &pbc.ActualCostData{
							Results: []*pbc.ActualCostResult{{
								Cost:       0,
								Provenance: pbc.CostProvenance_COST_PROVENANCE_BILLED,
							}},
						}},
					}},
				}
			}
			return &pbc.BatchCostResponse{Results: results}, nil
		},
	}
	later := &provenancePlugin{
		total: 99, provenance: pbc.CostProvenance_COST_PROVENANCE_BILLED,
	}
	result := runProvenance(t, []*pluginhost.Client{
		makeBatchCapableClient("aws-public", billedBatch),
		makeNonBatchClient("cloudzero", later),
	}, estimateResource(from.Add(-24*time.Hour)))

	require.Len(t, result.Results, 1)
	assert.Equal(t, "aws-public", result.Results[0].Adapter)
	assert.InDelta(t, 0.0, result.Results[0].TotalCost, 1e-9)
	assert.Equal(t, CostProvenanceBilled, result.Results[0].Provenance)
	assert.Equal(t, int32(0), later.calls.Load())
	assert.Empty(t, result.Errors)
}

func TestActualCostKeepsAnEstimateWhenALaterPluginHangs(t *testing.T) {
	t.Parallel()

	estimate := &provenancePlugin{
		total: 14.10, provenance: pbc.CostProvenance_COST_PROVENANCE_ESTIMATED,
	}
	hung := &provenancePlugin{hang: true}
	result := runProvenance(t, []*pluginhost.Client{
		makeNonBatchClient("aws-public", estimate),
		makeNonBatchClient("cloudzero", hung),
	}, estimateResource(provenanceCreated()))

	require.Len(t, result.Results, 1)
	assert.Equal(t, "aws-public", result.Results[0].Adapter)
	assert.InDelta(t, 14.10, result.Results[0].TotalCost, 1e-9)
	assert.Equal(t, int32(1), hung.calls.Load())
}
