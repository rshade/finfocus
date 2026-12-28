// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	protobuf "google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/greenops"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

// mockBatchCostSourceClient implements proto.CostSourceClient for batch testing.
type mockBatchCostSourceClient struct {
	batchCostFunc            func(ctx context.Context, in *pbc.BatchCostRequest, opts ...grpc.CallOption) (*pbc.BatchCostResponse, error)
	getProjectedCostFunc     func(ctx context.Context, in *proto.GetProjectedCostRequest, opts ...grpc.CallOption) (*proto.GetProjectedCostResponse, error)
	getActualCostFunc        func(ctx context.Context, in *proto.GetActualCostRequest, opts ...grpc.CallOption) (*proto.GetActualCostResponse, error)
	resolveResourceTypesFunc func(ctx context.Context, in *pbc.ResolveResourceTypesRequest, opts ...grpc.CallOption) (*pbc.ResolveResourceTypesResponse, error)
}

func (m *mockBatchCostSourceClient) Name(
	_ context.Context, _ *proto.Empty, _ ...grpc.CallOption,
) (*proto.NameResponse, error) {
	return &proto.NameResponse{Name: "mock-batch"}, nil
}

func (m *mockBatchCostSourceClient) GetProjectedCost(
	ctx context.Context, in *proto.GetProjectedCostRequest, opts ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	if m.getProjectedCostFunc != nil {
		return m.getProjectedCostFunc(ctx, in, opts...)
	}
	return &proto.GetProjectedCostResponse{}, nil
}

func (m *mockBatchCostSourceClient) GetActualCost(
	ctx context.Context, in *proto.GetActualCostRequest, opts ...grpc.CallOption,
) (*proto.GetActualCostResponse, error) {
	if m.getActualCostFunc != nil {
		return m.getActualCostFunc(ctx, in, opts...)
	}
	return &proto.GetActualCostResponse{}, nil
}

func (m *mockBatchCostSourceClient) GetRecommendations(
	_ context.Context, _ *proto.GetRecommendationsRequest, _ ...grpc.CallOption,
) (*proto.GetRecommendationsResponse, error) {
	return &proto.GetRecommendationsResponse{}, nil
}

func (m *mockBatchCostSourceClient) GetPluginInfo(
	_ context.Context, _ *proto.Empty, _ ...grpc.CallOption,
) (*pbc.GetPluginInfoResponse, error) {
	return &pbc.GetPluginInfoResponse{}, nil
}

func (m *mockBatchCostSourceClient) GetBudgets(
	_ context.Context, _ *pbc.GetBudgetsRequest, _ ...grpc.CallOption,
) (*pbc.GetBudgetsResponse, error) {
	return &pbc.GetBudgetsResponse{}, nil
}

func (m *mockBatchCostSourceClient) DryRun(
	_ context.Context, _ *pbc.DryRunRequest, _ ...grpc.CallOption,
) (*pbc.DryRunResponse, error) {
	return &pbc.DryRunResponse{}, nil
}

func (m *mockBatchCostSourceClient) DismissRecommendation(
	_ context.Context, _ *proto.DismissRecommendationRequest, _ ...grpc.CallOption,
) (*proto.DismissRecommendationResponse, error) {
	return &proto.DismissRecommendationResponse{}, nil
}

func (m *mockBatchCostSourceClient) Supports(
	_ context.Context, _ *pbc.SupportsRequest, _ ...grpc.CallOption,
) (*pbc.SupportsResponse, error) {
	return &pbc.SupportsResponse{Supported: true}, nil
}

func (m *mockBatchCostSourceClient) EstimateCost(
	_ context.Context, _ *pbc.EstimateCostRequest, _ ...grpc.CallOption,
) (*pbc.EstimateCostResponse, error) {
	return nil, status.Error(codes.Unimplemented, "EstimateCost not implemented")
}

func (m *mockBatchCostSourceClient) BatchCost(
	ctx context.Context, in *pbc.BatchCostRequest, opts ...grpc.CallOption,
) (*pbc.BatchCostResponse, error) {
	if m.batchCostFunc != nil {
		return m.batchCostFunc(ctx, in, opts...)
	}
	return &pbc.BatchCostResponse{}, nil
}

func (m *mockBatchCostSourceClient) ResolveResourceTypes(
	ctx context.Context, in *pbc.ResolveResourceTypesRequest, opts ...grpc.CallOption,
) (*pbc.ResolveResourceTypesResponse, error) {
	if m.resolveResourceTypesFunc != nil {
		return m.resolveResourceTypesFunc(ctx, in, opts...)
	}
	return &pbc.ResolveResourceTypesResponse{}, nil
}

func (m *mockBatchCostSourceClient) GetPricingSpec(
	_ context.Context, _ *pbc.GetPricingSpecRequest, _ ...grpc.CallOption,
) (*pbc.GetPricingSpecResponse, error) {
	return &pbc.GetPricingSpecResponse{}, nil
}

func (m *mockBatchCostSourceClient) GetRecommendationHistory(
	_ context.Context,
	_ *proto.GetRecommendationHistoryRequest,
	_ ...grpc.CallOption,
) (*proto.GetRecommendationHistoryResponse, error) {
	return nil, status.Error(codes.Unimplemented, "GetRecommendationHistory not implemented")
}

// makeBatchCapableClient creates a pluginhost.Client with batch_cost capability.
func makeBatchCapableClient(name string, api proto.CostSourceClient) *pluginhost.Client {
	return &pluginhost.Client{
		Name: name,
		Metadata: &proto.PluginMetadata{
			Capabilities: []string{"projected_costs", "actual_costs", "batch_cost"},
		},
		API:   api,
		Close: func() error { return nil },
	}
}

// makeNonBatchClient creates a pluginhost.Client without batch_cost capability.
func makeNonBatchClient(name string, api proto.CostSourceClient) *pluginhost.Client {
	return &pluginhost.Client{
		Name: name,
		Metadata: &proto.PluginMetadata{
			Capabilities: []string{"projected_costs", "actual_costs"},
		},
		API:   api,
		Close: func() error { return nil },
	}
}

// makeTestResources creates n test resources with aws:ec2:Instance type.
// Resources include instanceType and availabilityZone so they pass pluginsdk validation.
func makeTestResources(n int) []ResourceDescriptor {
	resources := make([]ResourceDescriptor, n)
	for i := range n {
		resources[i] = ResourceDescriptor{
			Type:     "aws:ec2:Instance",
			ID:       fmt.Sprintf("i-%03d", i),
			Provider: "aws",
			Properties: map[string]interface{}{
				"instanceType":     "t3.micro",
				"availabilityZone": "us-east-1a",
			},
		}
	}
	return resources
}

// makeValidResource creates an indexedResource that passes pluginsdk validation
// (has provider, type, SKU via instanceType, and region via availabilityZone).
func makeValidIndexedResource(index int, id string) indexedResource {
	return indexedResource{
		index: index,
		resource: ResourceDescriptor{
			Type:     "aws:ec2:Instance",
			ID:       id,
			Provider: "aws",
			Properties: map[string]interface{}{
				"instanceType":     "t3.micro",
				"availabilityZone": "us-east-1a",
			},
		},
	}
}

// makeInvalidIndexedResource creates an indexedResource that fails projected validation
// (empty provider triggers ErrProjectedCostProviderEmpty).
func makeInvalidIndexedResource(index int, id string) indexedResource {
	return indexedResource{
		index: index,
		resource: ResourceDescriptor{
			Type:       "aws:ec2:Instance",
			ID:         id,
			Provider:   "",
			Properties: map[string]interface{}{},
		},
	}
}

// makeValidIndexedResources creates n validation-passing indexed resources.
func makeValidIndexedResources(n int) []indexedResource {
	resources := make([]indexedResource, n)
	for i := range n {
		resources[i] = makeValidIndexedResource(i, fmt.Sprintf("i-%d", i))
	}
	return resources
}

// projectedBatchResult builds a projected-cost batch response entry for one resource.
func projectedBatchResult(res *pbc.ResourceDescriptor, monthly, unitPrice float64) *pbc.ResourceCostResult {
	return &pbc.ResourceCostResult{
		Resource: res,
		Result: &pbc.ResourceCostResult_CostData{
			CostData: &pbc.CostData{
				Data: &pbc.CostData_ProjectedCost{
					ProjectedCost: &pbc.GetProjectedCostResponse{
						Currency:     "USD",
						CostPerMonth: monthly,
						UnitPrice:    unitPrice,
					},
				},
			},
		},
	}
}

//nolint:paralleltest // table cases share the parent-scoped fixture start = timestamppb.New(...)
func TestBuildBatchCostRequest_Validation_Table(t *testing.T) {
	now := timestamppb.Now()
	start := timestamppb.New(now.AsTime().Add(-24 * time.Hour))

	// invalidActualResource has a valid provider/SKU but empty ID, which fails
	// actual cost validation (ErrActualCostResourceIDEmpty).
	invalidActualResource := indexedResource{
		index: 1,
		resource: ResourceDescriptor{
			Type:       "aws:ec2:Instance",
			ID:         "",
			Provider:   "aws",
			Properties: map[string]interface{}{"instanceType": "t3.micro", "availabilityZone": "us-east-1a"},
		},
	}

	tests := []struct {
		name             string
		resources        []indexedResource
		opts             batchOptions
		wantRequestNil   bool
		wantValidLen     int
		wantValidIndices []int // expected original indices of valid resources
		wantInvalidLen   int
		wantInvalidField string // "result" or "actualResult" — which field holds the placeholder
	}{
		{
			name: "projected mixed valid and invalid",
			resources: []indexedResource{
				makeValidIndexedResource(0, "i-valid-0"),
				makeInvalidIndexedResource(1, "i-invalid-1"),
				makeValidIndexedResource(2, "i-valid-2"),
			},
			opts:             batchOptions{queryType: pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED},
			wantValidLen:     2,
			wantValidIndices: []int{0, 2},
			wantInvalidLen:   1,
			wantInvalidField: "result",
		},
		{
			name: "actual with empty ID fails validation",
			resources: []indexedResource{
				makeValidIndexedResource(0, "i-valid-0"),
				invalidActualResource,
			},
			opts:             batchOptions{queryType: pbc.CostQueryType_COST_QUERY_TYPE_ACTUAL, start: start, end: now},
			wantValidLen:     1,
			wantValidIndices: []int{0},
			wantInvalidLen:   1,
			wantInvalidField: "actualResult",
		},
		{
			name: "all invalid produces nil request",
			resources: []indexedResource{
				makeInvalidIndexedResource(0, "i-bad-0"),
				makeInvalidIndexedResource(1, "i-bad-1"),
			},
			opts:             batchOptions{queryType: pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED},
			wantRequestNil:   true,
			wantValidLen:     0,
			wantValidIndices: nil,
			wantInvalidLen:   2,
			wantInvalidField: "result",
		},
		{
			name: "all valid produces zero invalid results",
			resources: []indexedResource{
				makeValidIndexedResource(0, "i-ok-0"),
				makeValidIndexedResource(1, "i-ok-1"),
				makeValidIndexedResource(2, "i-ok-2"),
			},
			opts:           batchOptions{queryType: pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED},
			wantValidLen:   3,
			wantInvalidLen: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			built := buildBatchCostRequest(context.Background(), tc.resources, tc.opts)

			// Request presence
			if tc.wantRequestNil {
				assert.Nil(t, built.request)
			} else {
				require.NotNil(t, built.request)
				assert.Len(t, built.request.GetResources(), tc.wantValidLen)
			}

			// Valid resources
			assert.Len(t, built.validResources, tc.wantValidLen)
			for i, wantIdx := range tc.wantValidIndices {
				assert.Equal(t, wantIdx, built.validResources[i].index)
			}

			// Invalid results
			assert.Len(t, built.invalidResults, tc.wantInvalidLen)
			for _, inv := range built.invalidResults {
				switch tc.wantInvalidField {
				case "result":
					require.NotNil(t, inv.result)
					assert.Nil(t, inv.actualResult)
					assert.Equal(t, "USD", inv.result.Currency)
					assert.InDelta(t, 0.0, inv.result.Monthly, 0.001)
					assert.Contains(t, inv.result.Notes, "VALIDATION:")
					require.NotNil(t, inv.result.Error)
					assert.Equal(t, ErrCodeValidationError, inv.result.Error.Code)
				case "actualResult":
					assert.Nil(t, inv.result)
					require.NotNil(t, inv.actualResult)
					assert.Equal(t, "USD", inv.actualResult.Currency)
					assert.Contains(t, inv.actualResult.Notes, "VALIDATION:")
					require.NotNil(t, inv.actualResult.Error)
					assert.Equal(t, ErrCodeValidationError, inv.actualResult.Error.Code)
				}
			}
		})
	}
}

func TestExecuteBatchForPlugin_ValidationSkipsRPC(t *testing.T) {
	t.Parallel()

	batchCalled := false
	mockAPI := &mockBatchCostSourceClient{
		batchCostFunc: func(_ context.Context, _ *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
			batchCalled = true
			return &pbc.BatchCostResponse{}, nil
		},
	}
	client := makeBatchCapableClient("test-plugin", mockAPI)
	eng := New([]*pluginhost.Client{client}, nil)

	// All resources invalid (empty provider)
	resources := []indexedResource{
		makeInvalidIndexedResource(0, "i-bad-0"),
		makeInvalidIndexedResource(1, "i-bad-1"),
	}

	opts := batchOptions{queryType: pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED}
	results, err := eng.executeBatchForPlugin(context.Background(), client, resources, opts)
	require.NoError(t, err)
	assert.False(t, batchCalled, "BatchCost RPC should not be called when all resources fail validation")

	// All results are validation placeholders
	require.Len(t, results, 2)
	for _, r := range results {
		require.NotNil(t, r.result)
		assert.Contains(t, r.result.Notes, "VALIDATION:")
	}
}

func TestExecuteBatchForPlugin_MixedValidation(t *testing.T) {
	t.Parallel()

	var capturedReq *pbc.BatchCostRequest
	mockAPI := &mockBatchCostSourceClient{
		// Return ID-specific costs so assertions can verify correct request→result mapping.
		// Position i in the request gets CostPerMonth = 10*(i+1), UnitPrice = (i+1)*0.01.
		batchCostFunc: func(_ context.Context, req *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
			capturedReq = req
			results := make([]*pbc.ResourceCostResult, len(req.GetResources()))
			for i, res := range req.GetResources() {
				results[i] = &pbc.ResourceCostResult{
					Resource: res,
					Result: &pbc.ResourceCostResult_CostData{
						CostData: &pbc.CostData{
							Data: &pbc.CostData_ProjectedCost{
								ProjectedCost: &pbc.GetProjectedCostResponse{
									Currency:     "USD",
									CostPerMonth: float64(10 * (i + 1)),
									UnitPrice:    float64(i+1) * 0.01,
								},
							},
						},
					},
				}
			}
			return &pbc.BatchCostResponse{Results: results}, nil
		},
	}
	client := makeBatchCapableClient("test-plugin", mockAPI)
	eng := New([]*pluginhost.Client{client}, nil)

	resources := []indexedResource{
		makeValidIndexedResource(0, "i-valid-0"),
		makeInvalidIndexedResource(1, "i-invalid-1"),
		makeValidIndexedResource(2, "i-valid-2"),
		makeInvalidIndexedResource(3, "i-invalid-3"),
	}

	opts := batchOptions{queryType: pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED}
	results, err := eng.executeBatchForPlugin(context.Background(), client, resources, opts)
	require.NoError(t, err)
	require.Len(t, results, 4)

	// Verify only valid resource IDs were sent in the batch request
	require.NotNil(t, capturedReq)
	require.Len(t, capturedReq.GetResources(), 2)
	assert.Equal(t, "i-valid-0", capturedReq.GetResources()[0].GetId())
	assert.Equal(t, "i-valid-2", capturedReq.GetResources()[1].GetId())

	// Build a map of index -> result for easier assertions
	byIndex := make(map[int]batchResult)
	for _, r := range results {
		byIndex[r.index] = r
	}

	// Valid resources got ID-specific results (position 0 → 10.0, position 1 → 20.0)
	r0 := byIndex[0]
	require.NotNil(t, r0.result)
	assert.InDelta(t, 10.0, r0.result.Monthly, 0.001)
	assert.Empty(t, r0.result.Notes)

	r2 := byIndex[2]
	require.NotNil(t, r2.result)
	assert.InDelta(t, 20.0, r2.result.Monthly, 0.001)

	// Invalid resources got validation placeholders
	r1 := byIndex[1]
	require.NotNil(t, r1.result)
	assert.Contains(t, r1.result.Notes, "VALIDATION:")
	require.NotNil(t, r1.result.Error)
	assert.Equal(t, ErrCodeValidationError, r1.result.Error.Code)

	r3 := byIndex[3]
	require.NotNil(t, r3.result)
	assert.Contains(t, r3.result.Notes, "VALIDATION:")
}

// T011: Unit tests for chunkResources.
func TestChunkResources(t *testing.T) {
	t.Parallel()

	makeIndexed := func(n int) []indexedResource {
		result := make([]indexedResource, n)
		for i := range n {
			result[i] = indexedResource{
				index:    i,
				resource: ResourceDescriptor{Type: "aws:ec2:Instance", ID: fmt.Sprintf("i-%d", i)},
			}
		}
		return result
	}

	t.Run("50 resources with chunk size 100 produces 1 chunk", func(t *testing.T) {
		t.Parallel()
		chunks := chunkResources(makeIndexed(50), 100)
		require.Len(t, chunks, 1)
		assert.Len(t, chunks[0], 50)
	})

	t.Run("200 resources with chunk size 100 produces 2 chunks", func(t *testing.T) {
		t.Parallel()
		chunks := chunkResources(makeIndexed(200), 100)
		require.Len(t, chunks, 2)
		assert.Len(t, chunks[0], 100)
		assert.Len(t, chunks[1], 100)
	})

	t.Run("101 resources produces 2 chunks of 100 and 1", func(t *testing.T) {
		t.Parallel()
		chunks := chunkResources(makeIndexed(101), 100)
		require.Len(t, chunks, 2)
		assert.Len(t, chunks[0], 100)
		assert.Len(t, chunks[1], 1)
	})

	t.Run("chunk size 0 uses default of 100", func(t *testing.T) {
		t.Parallel()
		chunks := chunkResources(makeIndexed(150), 0)
		require.Len(t, chunks, 2)
		assert.Len(t, chunks[0], 100)
		assert.Len(t, chunks[1], 50)
	})

	t.Run("empty input returns nil", func(t *testing.T) {
		t.Parallel()
		chunks := chunkResources(nil, 100)
		assert.Nil(t, chunks)
	})

	t.Run("preserves order", func(t *testing.T) {
		t.Parallel()
		indexed := makeIndexed(5)
		chunks := chunkResources(indexed, 3)
		require.Len(t, chunks, 2)
		assert.Equal(t, 0, chunks[0][0].index)
		assert.Equal(t, 1, chunks[0][1].index)
		assert.Equal(t, 2, chunks[0][2].index)
		assert.Equal(t, 3, chunks[1][0].index)
		assert.Equal(t, 4, chunks[1][1].index)
	})
}

// T012: Unit tests for groupResourcesByPlugin.
func TestGroupResourcesByPlugin(t *testing.T) {
	t.Parallel()

	t.Run("all resources match one plugin", func(t *testing.T) {
		t.Parallel()
		mockAPI := &mockBatchCostSourceClient{}
		client := makeBatchCapableClient("aws-plugin", mockAPI)
		eng := New([]*pluginhost.Client{client}, nil)

		resources := makeTestResources(5)
		groups := eng.groupResourcesByPlugin(
			context.Background(),
			resources,
			pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED,
		)

		require.Len(t, groups, 1)
		batch := groups[0]
		assert.Len(t, batch.resources, 5)
		assert.True(t, batch.hasBatch)
		assert.Equal(t, client, batch.plugin)
	})

	t.Run("resources split across 2 plugins", func(t *testing.T) {
		t.Parallel()
		awsAPI := &mockBatchCostSourceClient{}
		azureAPI := &mockBatchCostSourceClient{}
		awsClient := makeBatchCapableClient("aws-plugin", awsAPI)
		azureClient := makeBatchCapableClient("azure-plugin", azureAPI)
		eng := New([]*pluginhost.Client{awsClient, azureClient}, nil)

		resources := []ResourceDescriptor{
			{
				Type:       "aws:ec2:Instance",
				ID:         "i-1",
				Provider:   "aws",
				Properties: map[string]interface{}{"instanceType": "t3.micro", "availabilityZone": "us-east-1a"},
			},
			{
				Type:       "azure:compute:VirtualMachine",
				ID:         "vm-1",
				Provider:   "azure",
				Properties: map[string]interface{}{"vmSize": "Standard_B1s"},
			},
			{Type: "aws:s3:Bucket", ID: "b-1", Provider: "aws", Properties: map[string]interface{}{}},
		}

		groups := eng.groupResourcesByPlugin(
			context.Background(),
			resources,
			pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED,
		)

		// Without a router, all resources go to all clients (first client wins).
		// Both plugins will be in the matches for each resource, but grouping uses primary (first).
		// With no router, selectPluginMatchesForResource returns all clients, so first = awsClient.
		// All 3 resources will be grouped under the first client since there's no router to differentiate.
		require.NotEmpty(t, groups)
	})

	t.Run("internal Pulumi types are filtered", func(t *testing.T) {
		t.Parallel()
		mockAPI := &mockBatchCostSourceClient{}
		client := makeBatchCapableClient("aws-plugin", mockAPI)
		eng := New([]*pluginhost.Client{client}, nil)

		resources := []ResourceDescriptor{
			{
				Type:       "aws:ec2:Instance",
				ID:         "i-1",
				Provider:   "aws",
				Properties: map[string]interface{}{"instanceType": "t3.micro", "availabilityZone": "us-east-1a"},
			},
			{Type: "pulumi:pulumi:Stack", ID: "stack", Provider: "pulumi", Properties: map[string]interface{}{}},
			{Type: "pulumi:providers:aws", ID: "provider", Provider: "pulumi", Properties: map[string]interface{}{}},
		}

		groups := eng.groupResourcesByPlugin(
			context.Background(),
			resources,
			pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED,
		)

		// Only the ec2 resource should be included, pulumi internals are filtered
		total := 0
		for _, batch := range groups {
			total += len(batch.resources)
		}
		assert.Equal(t, 1, total)
	})

	t.Run("batch capability detection", func(t *testing.T) {
		t.Parallel()
		batchAPI := &mockBatchCostSourceClient{}
		nonBatchAPI := &mockBatchCostSourceClient{}
		batchClient := makeBatchCapableClient("batch-plugin", batchAPI)
		nonBatchClient := makeNonBatchClient("legacy-plugin", nonBatchAPI)

		eng := New([]*pluginhost.Client{batchClient, nonBatchClient}, nil)
		resources := makeTestResources(1)

		groups := eng.groupResourcesByPlugin(
			context.Background(),
			resources,
			pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED,
		)
		// Both clients match (no router), but first client is used for primary grouping
		require.NotEmpty(t, groups)
		for _, batch := range groups {
			// Verify hasBatch is set based on the actual client's capabilities
			switch batch.plugin.Name {
			case "batch-plugin":
				assert.True(t, batch.hasBatch)
			case "legacy-plugin":
				assert.False(t, batch.hasBatch)
			}
		}
	})
}

// T013: Unit tests for executeBatchForPlugin.
func TestExecuteBatchForPlugin(t *testing.T) {
	t.Parallel()

	t.Run("single chunk success with projected query", testBatchSingleChunkProjected)
	t.Run("actual query type with date range", testBatchActualQueryDateRange)
	t.Run("multi-chunk with max_batch_size adjustment", testBatchMultiChunkMaxBatchSize)
	t.Run("re-chunked tail spanning multiple future chunks is fully processed", testBatchRechunkedTail)
	t.Run("response count mismatch returns error", testBatchResponseCountMismatch)
}

func testBatchSingleChunkProjected(t *testing.T) {
	t.Parallel()
	var capturedReq *pbc.BatchCostRequest
	mockAPI := &mockBatchCostSourceClient{
		batchCostFunc: func(_ context.Context, in *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
			capturedReq = in
			results := make([]*pbc.ResourceCostResult, len(in.GetResources()))
			for i, res := range in.GetResources() {
				results[i] = projectedBatchResult(res, float64(10*(i+1)), float64(i+1)*0.01)
			}
			return &pbc.BatchCostResponse{Results: results}, nil
		},
	}
	client := makeBatchCapableClient("test-plugin", mockAPI)
	eng := New([]*pluginhost.Client{client}, nil)

	results, err := eng.executeBatchForPlugin(
		context.Background(), client, makeValidIndexedResources(3),
		batchOptions{queryType: pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED},
	)
	require.NoError(t, err)
	require.Len(t, results, 3)

	// Verify query type was passed correctly
	require.NotNil(t, capturedReq)
	assert.Equal(t, pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED, capturedReq.GetQueryType())
	assert.False(t, capturedReq.GetDryRun())

	// Verify results mapped correctly
	for i, br := range results {
		assert.Equal(t, i, br.index)
		require.NotNil(t, br.result)
		assert.InDelta(t, float64(10*(i+1)), br.result.Monthly, 0.001)
		assert.Equal(t, "test-plugin", br.result.Adapter)
		assert.Equal(t, "aws:ec2:Instance", br.result.ResourceType)
	}
}

func testBatchActualQueryDateRange(t *testing.T) {
	t.Parallel()
	var capturedReq *pbc.BatchCostRequest
	now := time.Now()
	start := timestamppb.New(now.Add(-24 * time.Hour))
	end := timestamppb.New(now)

	mockAPI := &mockBatchCostSourceClient{
		batchCostFunc: func(_ context.Context, in *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
			capturedReq = in
			results := make([]*pbc.ResourceCostResult, len(in.GetResources()))
			for i, res := range in.GetResources() {
				results[i] = &pbc.ResourceCostResult{
					Resource: res,
					Result: &pbc.ResourceCostResult_CostData{
						CostData: &pbc.CostData{
							Data: &pbc.CostData_ActualCost{
								ActualCost: &pbc.ActualCostData{
									Results: []*pbc.ActualCostResult{
										{Cost: float64(i+1) * 5.0, Source: "aws-ce"},
									},
								},
							},
						},
					},
				}
			}
			return &pbc.BatchCostResponse{Results: results}, nil
		},
	}
	client := makeBatchCapableClient("test-plugin", mockAPI)
	eng := New([]*pluginhost.Client{client}, nil)

	results, err := eng.executeBatchForPlugin(
		context.Background(), client, makeValidIndexedResources(1),
		batchOptions{
			queryType: pbc.CostQueryType_COST_QUERY_TYPE_ACTUAL,
			start:     start,
			end:       end,
		},
	)
	require.NoError(t, err)
	require.Len(t, results, 1)

	// Verify actual query parameters
	require.NotNil(t, capturedReq)
	assert.Equal(t, pbc.CostQueryType_COST_QUERY_TYPE_ACTUAL, capturedReq.GetQueryType())
	assert.NotNil(t, capturedReq.GetStart())
	assert.NotNil(t, capturedReq.GetEnd())

	// Verify actual result mapped
	require.NotNil(t, results[0].actualResult)
	assert.InDelta(t, 5.0, results[0].actualResult.TotalCost, 0.001)

	// Verify rate fields derived from the request time window (24h)
	from, to := start.AsTime(), end.AsTime()
	assert.InDelta(t, 5.0/24.0*hoursPerMonth, results[0].actualResult.Monthly, 0.001)
	assert.InDelta(t, 5.0/24.0, results[0].actualResult.Hourly, 0.001)
	// No plugin days: the 24h total is not shown as one day's cost.
	assert.Empty(t, results[0].actualResult.DailyCosts)
	assert.InDelta(t, 5.0, results[0].actualResult.DayRate, 0.001)
	assert.Equal(t, FormatPeriod(from, to), results[0].actualResult.CostPeriod)
	assert.Equal(t, from, results[0].actualResult.StartDate)
	assert.Equal(t, to, results[0].actualResult.EndDate)
	assert.Contains(t, results[0].actualResult.Notes, "Actual cost from")
}

func testBatchMultiChunkMaxBatchSize(t *testing.T) {
	t.Parallel()
	callCount := 0
	mockAPI := &mockBatchCostSourceClient{
		batchCostFunc: func(_ context.Context, in *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
			callCount++
			results := make([]*pbc.ResourceCostResult, len(in.GetResources()))
			for i, res := range in.GetResources() {
				results[i] = projectedBatchResult(res, 10.0, 0)
			}
			resp := &pbc.BatchCostResponse{Results: results}
			// First response hints at smaller batch size
			if callCount == 1 {
				resp.MaxBatchSize = 50
			}
			return resp, nil
		},
	}
	client := makeBatchCapableClient("test-plugin", mockAPI)
	eng := New([]*pluginhost.Client{client}, nil)

	// Create 150 resources which will be initially chunked at 100
	results, err := eng.executeBatchForPlugin(
		context.Background(), client, makeValidIndexedResources(150),
		batchOptions{queryType: pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED},
	)
	require.NoError(t, err)
	assert.Len(t, results, 150)
	// First chunk = 100, then remaining 50 re-chunked at max_batch_size=50 → 1 more chunk
	// Total: 2 calls (100 + 50)
	assert.Equal(t, 2, callCount)
}

func testBatchRechunkedTail(t *testing.T) {
	t.Parallel()
	var chunkSizes []int
	mockAPI := &mockBatchCostSourceClient{
		batchCostFunc: func(_ context.Context, in *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
			chunkSizes = append(chunkSizes, len(in.GetResources()))
			results := make([]*pbc.ResourceCostResult, len(in.GetResources()))
			for i, res := range in.GetResources() {
				results[i] = projectedBatchResult(res, 10.0, 0)
			}
			resp := &pbc.BatchCostResponse{Results: results}
			// First response hints at smaller batch size
			if len(chunkSizes) == 1 {
				resp.MaxBatchSize = 50
			}
			return resp, nil
		},
	}
	client := makeBatchCapableClient("test-plugin", mockAPI)
	eng := New([]*pluginhost.Client{client}, nil)

	// 250 resources: initial chunks are [100, 100, 50]. After the first call hints
	// MaxBatchSize=50, the remaining 150 resources must be re-chunked into
	// [50, 50, 50] and all of them processed — a for-range loop would skip the tail.
	results, err := eng.executeBatchForPlugin(
		context.Background(), client, makeValidIndexedResources(250),
		batchOptions{queryType: pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED},
	)
	require.NoError(t, err)
	assert.Len(t, results, 250)

	// Every resource index must be present exactly once
	seen := make(map[int]bool, 250)
	for _, br := range results {
		seen[br.index] = true
	}
	assert.Len(t, seen, 250)

	// Calls: 100 (initial), then re-chunked tail at max_batch_size=50 → 50+50+50
	assert.Equal(t, []int{100, 50, 50, 50}, chunkSizes)
}

func testBatchResponseCountMismatch(t *testing.T) {
	t.Parallel()
	mockAPI := &mockBatchCostSourceClient{
		batchCostFunc: func(_ context.Context, _ *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
			// Return fewer results than requested
			return &pbc.BatchCostResponse{
				Results: []*pbc.ResourceCostResult{
					projectedBatchResult(&pbc.ResourceDescriptor{Id: "r1"}, 10.0, 0),
				},
			}, nil
		},
	}
	client := makeBatchCapableClient("test-plugin", mockAPI)
	eng := New([]*pluginhost.Client{client}, nil)

	_, err := eng.executeBatchForPlugin(
		context.Background(), client, makeValidIndexedResources(3),
		batchOptions{queryType: pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED},
	)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "count mismatch")
}

// T014: Integration test for batch path in GetProjectedCost.
// This tests the full flow but since batch integration into GetProjectedCost
// is a later task (T022), this test validates the batch helper functions
// compose correctly end-to-end.
func TestBatchProjectedCostIntegration(t *testing.T) {
	t.Parallel()

	t.Run("50 resources batch-capable plugin returns all results", func(t *testing.T) {
		t.Parallel()
		mockAPI := &mockBatchCostSourceClient{
			batchCostFunc: func(_ context.Context, in *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
				results := make([]*pbc.ResourceCostResult, len(in.GetResources()))
				for i, res := range in.GetResources() {
					results[i] = &pbc.ResourceCostResult{
						Resource: res,
						Result: &pbc.ResourceCostResult_CostData{
							CostData: &pbc.CostData{
								Data: &pbc.CostData_ProjectedCost{
									ProjectedCost: &pbc.GetProjectedCostResponse{
										Currency:     "USD",
										CostPerMonth: float64(i + 1),
										UnitPrice:    0.01,
									},
								},
							},
						},
					}
				}
				return &pbc.BatchCostResponse{Results: results}, nil
			},
		}

		client := makeBatchCapableClient("test-plugin", mockAPI)
		eng := New([]*pluginhost.Client{client}, nil)

		resources := makeTestResources(50)

		// Group, then execute batch
		groups := eng.groupResourcesByPlugin(
			context.Background(),
			resources,
			pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED,
		)
		require.NotEmpty(t, groups)

		for _, batch := range groups {
			require.True(t, batch.hasBatch)
			results, err := eng.executeBatchForPlugin(
				context.Background(), batch.plugin, batch.resources,
				batchOptions{queryType: pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED},
			)
			require.NoError(t, err)
			assert.Len(t, results, 50)

			// Verify each result has correct index and data
			for _, br := range results {
				require.NotNil(t, br.result)
				assert.Equal(t, "test-plugin", br.result.Adapter)
				assert.Equal(t, "USD", br.result.Currency)
			}
		}
	})
}

// T015: Integration test for batch path with actual cost queries.
func TestBatchActualCostIntegration(t *testing.T) {
	t.Parallel()

	t.Run("resources with date range passed correctly", func(t *testing.T) {
		t.Parallel()
		now := time.Now()
		start := timestamppb.New(now.Add(-7 * 24 * time.Hour))
		end := timestamppb.New(now)

		var capturedReqs []*pbc.BatchCostRequest
		mockAPI := &mockBatchCostSourceClient{
			batchCostFunc: func(_ context.Context, in *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
				capturedReqs = append(capturedReqs, in)
				results := make([]*pbc.ResourceCostResult, len(in.GetResources()))
				for i, res := range in.GetResources() {
					results[i] = &pbc.ResourceCostResult{
						Resource: res,
						Result: &pbc.ResourceCostResult_CostData{
							CostData: &pbc.CostData{
								Data: &pbc.CostData_ActualCost{
									ActualCost: &pbc.ActualCostData{
										Results: []*pbc.ActualCostResult{
											{Cost: 25.0, Source: "aws-ce"},
										},
									},
								},
							},
						},
					}
				}
				return &pbc.BatchCostResponse{Results: results}, nil
			},
		}

		client := makeBatchCapableClient("test-plugin", mockAPI)
		eng := New([]*pluginhost.Client{client}, nil)

		resources := makeTestResources(5)
		groups := eng.groupResourcesByPlugin(
			context.Background(),
			resources,
			pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED,
		)

		for _, batch := range groups {
			results, err := eng.executeBatchForPlugin(
				context.Background(), batch.plugin, batch.resources,
				batchOptions{
					queryType: pbc.CostQueryType_COST_QUERY_TYPE_ACTUAL,
					start:     start,
					end:       end,
				},
			)
			require.NoError(t, err)
			assert.Len(t, results, 5)

			// Verify ACTUAL query type and timestamps passed
			require.Len(t, capturedReqs, 1)
			assert.Equal(t, pbc.CostQueryType_COST_QUERY_TYPE_ACTUAL, capturedReqs[0].GetQueryType())
			assert.NotNil(t, capturedReqs[0].GetStart())
			assert.NotNil(t, capturedReqs[0].GetEnd())

			// Verify actual results mapped
			for _, br := range results {
				require.NotNil(t, br.actualResult)
				assert.InDelta(t, 25.0, br.actualResult.TotalCost, 0.001)
			}
		}
	})
}

// seedProjectedCostCache pre-populates the cache with projected cost results for a resource.
// The key is the one eng reads, including the retained-client digest.
func seedProjectedCostCache(
	t *testing.T,
	eng *Engine,
	mc *mockCache,
	resource ResourceDescriptor,
	results []CostResult,
) {
	t.Helper()
	key, err := eng.projectedCostCacheKey(resource)
	require.NoError(t, err)
	data, err := json.Marshal(results)
	require.NoError(t, err)
	err = mc.Set(key, data)
	require.NoError(t, err)
}

// makeUniqueTestResources creates n test resources with distinct SKUs so each
// generates a unique projected cost cache key.
func makeUniqueTestResources(n int) []ResourceDescriptor {
	resources := make([]ResourceDescriptor, n)
	for i := range n {
		resources[i] = ResourceDescriptor{
			Type:     "aws:ec2:Instance",
			ID:       fmt.Sprintf("i-%03d", i),
			Provider: "aws",
			Properties: map[string]interface{}{
				"instanceType":     fmt.Sprintf("t3.sku%d", i), // unique SKU per resource
				"availabilityZone": "us-east-1a",
			},
		}
	}
	return resources
}

// T016: Unit test for cache pre-check in batch path.
func TestBatchCachePreCheck(t *testing.T) {
	t.Parallel()

	t.Run("cached resources excluded from batch request", func(t *testing.T) {
		t.Parallel()
		var capturedReq *pbc.BatchCostRequest
		mockAPI := &mockBatchCostSourceClient{
			batchCostFunc: func(_ context.Context, in *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
				capturedReq = in
				results := make([]*pbc.ResourceCostResult, len(in.GetResources()))
				for i, res := range in.GetResources() {
					results[i] = &pbc.ResourceCostResult{
						Resource: res,
						Result: &pbc.ResourceCostResult_CostData{
							CostData: &pbc.CostData{
								Data: &pbc.CostData_ProjectedCost{
									ProjectedCost: &pbc.GetProjectedCostResponse{
										Currency:     "USD",
										CostPerMonth: 10.0,
										UnitPrice:    0.01,
									},
								},
							},
						},
					}
				}
				return &pbc.BatchCostResponse{Results: results}, nil
			},
		}
		client := makeBatchCapableClient("test-plugin", mockAPI)
		mc := newMockCache(true)
		eng := New([]*pluginhost.Client{client}, nil).WithCache(mc)

		// Create 10 resources with unique SKUs (distinct cache keys)
		resources := makeUniqueTestResources(10)

		// Pre-cache 3 of them (indices 0, 3, 7)
		cachedIndices := []int{0, 3, 7}
		for _, idx := range cachedIndices {
			seedProjectedCostCache(t, eng, mc, resources[idx], []CostResult{
				{
					ResourceType: resources[idx].Type,
					ResourceID:   resources[idx].ID,
					Adapter:      "test-plugin",
					Currency:     "USD",
					Monthly:      99.0,
				},
			})
		}

		// Execute GetProjectedCost — batch path should exclude cached resources
		results, err := eng.GetProjectedCost(context.Background(), resources)
		require.NoError(t, err)
		assert.Len(t, results, 10)

		// Verify batch request contained only 7 (uncached) resources
		require.NotNil(t, capturedReq, "expected BatchCost RPC to be called")
		assert.Len(t, capturedReq.GetResources(), 7, "batch should contain only uncached resources")

		// Verify cached results have "(cached)" suffix
		cachedCount := 0
		for _, r := range results {
			if r.Adapter == "test-plugin (cached)" {
				cachedCount++
			}
		}
		assert.Equal(t, 3, cachedCount, "3 resources should come from cache")
	})
}

// T024: Unit test for non-batch plugin fallback.
func TestNonBatchPluginFallback(t *testing.T) {
	t.Parallel()

	t.Run("non-batch plugin uses per-resource worker pool", func(t *testing.T) {
		t.Parallel()
		batchCalled := false

		mockAPI := &mockBatchCostSourceClient{
			batchCostFunc: func(_ context.Context, _ *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
				batchCalled = true
				return &pbc.BatchCostResponse{}, nil
			},
		}

		// Use a non-batch client so batch path is skipped
		client := makeNonBatchClient("legacy-plugin", mockAPI)
		eng := New([]*pluginhost.Client{client}, nil)

		resources := makeTestResources(5)
		results, err := eng.GetProjectedCost(context.Background(), resources)
		require.NoError(t, err)

		// BatchCost should NOT have been called for non-batch plugin
		assert.False(t, batchCalled, "BatchCost should not be called for non-batch plugin")

		// All resources should have results (from per-resource path)
		assert.Len(t, results, 5)
	})
}

// T025: Unit test for batch-level gRPC error fallback.
func TestBatchGRPCErrorFallback(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		grpcCode codes.Code
	}{
		{"Unimplemented", codes.Unimplemented},
		{"Unavailable", codes.Unavailable},
		{"Internal", codes.Internal},
	}

	for _, tc := range tests {
		t.Run(tc.name+"_falls_back_to_per_resource", func(t *testing.T) {
			t.Parallel()
			batchCallCount := 0
			mockAPI := &mockBatchCostSourceClient{
				batchCostFunc: func(_ context.Context, _ *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
					batchCallCount++
					return nil, status.Error(tc.grpcCode, "batch not available")
				},
			}

			client := makeBatchCapableClient("failing-plugin", mockAPI)
			eng := New([]*pluginhost.Client{client}, nil)

			resources := makeTestResources(5)
			results, err := eng.GetProjectedCost(context.Background(), resources)
			require.NoError(t, err)

			// Batch was attempted
			assert.Equal(t, 1, batchCallCount, "batch RPC should have been attempted")

			// All resources should still have results (from per-resource fallback)
			assert.Len(t, results, 5, "all resources should get results via per-resource fallback")
		})
	}

	t.Run("DeadlineExceeded_with_context_still_valid_falls_back", func(t *testing.T) {
		t.Parallel()
		mockAPI := &mockBatchCostSourceClient{
			batchCostFunc: func(_ context.Context, _ *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
				return nil, status.Error(codes.DeadlineExceeded, "deadline exceeded")
			},
		}

		client := makeBatchCapableClient("timeout-plugin", mockAPI)
		eng := New([]*pluginhost.Client{client}, nil)

		resources := makeTestResources(3)
		// Use a context with a generous deadline so it's still valid after batch failure
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		results, err := eng.GetProjectedCost(ctx, resources)
		require.NoError(t, err)

		// Should fall back to per-resource since overall context is still alive
		assert.Len(t, results, 3)
	})
}

// T026: Unit test for response count mismatch fallback.
func TestBatchResponseCountMismatchFallback(t *testing.T) {
	t.Parallel()

	t.Run("mismatch triggers fallback to per-resource queries", func(t *testing.T) {
		t.Parallel()
		batchCallCount := 0
		mockAPI := &mockBatchCostSourceClient{
			batchCostFunc: func(_ context.Context, _ *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
				batchCallCount++
				// Return fewer results than requested — triggers count mismatch error
				return &pbc.BatchCostResponse{
					Results: []*pbc.ResourceCostResult{
						{
							Resource: &pbc.ResourceDescriptor{Id: "r-only-one"},
							Result: &pbc.ResourceCostResult_CostData{
								CostData: &pbc.CostData{
									Data: &pbc.CostData_ProjectedCost{
										ProjectedCost: &pbc.GetProjectedCostResponse{
											Currency:     "USD",
											CostPerMonth: 10.0,
										},
									},
								},
							},
						},
					},
				}, nil
			},
		}

		client := makeBatchCapableClient("mismatch-plugin", mockAPI)
		eng := New([]*pluginhost.Client{client}, nil)

		resources := makeTestResources(5)
		results, err := eng.GetProjectedCost(context.Background(), resources)
		require.NoError(t, err)

		// Batch was attempted once
		assert.Equal(t, 1, batchCallCount, "batch RPC should have been attempted")

		// All resources should still have results via per-resource fallback
		assert.Len(t, results, 5, "all resources should get results via per-resource fallback after mismatch")
	})
}

// T031: Unit test for mixed success/error batch results.
func TestBatchMixedSuccessError(t *testing.T) {
	t.Parallel()

	t.Run("7 succeed 3 fail with mixed error types", func(t *testing.T) {
		t.Parallel()
		mockAPI := &mockBatchCostSourceClient{
			batchCostFunc: func(_ context.Context, in *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
				results := make([]*pbc.ResourceCostResult, len(in.GetResources()))
				for i, res := range in.GetResources() {
					switch i {
					case 2:
						// Resource error: internal failure
						results[i] = &pbc.ResourceCostResult{
							Resource: res,
							Result: &pbc.ResourceCostResult_Error{
								Error: &pbc.ResourceError{
									Code:    int32(codes.Internal),
									Message: "pricing lookup failed",
								},
							},
						}
					case 5:
						// Resource error: unavailable
						results[i] = &pbc.ResourceCostResult{
							Resource: res,
							Result: &pbc.ResourceCostResult_Error{
								Error: &pbc.ResourceError{
									Code:    int32(codes.Unavailable),
									Message: "service temporarily unavailable",
								},
							},
						}
					case 8:
						// Resource error: resource type unsupported
						results[i] = &pbc.ResourceCostResult{
							Resource: res,
							Result: &pbc.ResourceCostResult_Error{
								Error: &pbc.ResourceError{
									Code:                    int32(codes.Unimplemented),
									Message:                 "unsupported resource type",
									ResourceTypeUnsupported: true,
								},
							},
						}
					default:
						// Success
						results[i] = &pbc.ResourceCostResult{
							Resource: res,
							Result: &pbc.ResourceCostResult_CostData{
								CostData: &pbc.CostData{
									Data: &pbc.CostData_ProjectedCost{
										ProjectedCost: &pbc.GetProjectedCostResponse{
											Currency:     "USD",
											CostPerMonth: float64(i+1) * 10,
											UnitPrice:    0.01,
										},
									},
								},
							},
						}
					}
				}
				return &pbc.BatchCostResponse{Results: results}, nil
			},
		}
		client := makeBatchCapableClient("test-plugin", mockAPI)
		eng := New([]*pluginhost.Client{client}, nil)

		resources := makeTestResources(10)
		results, err := eng.GetProjectedCost(context.Background(), resources)
		require.NoError(t, err)

		// All 10 resources should have some result:
		// - 7 successful results from batch
		// - 1 skipped (resource_type_unsupported at index 8) → per-resource fallback placeholder
		// - 2 errors (indices 2, 5) → per-resource fallback
		assert.Len(t, results, 10)

		// Verify successful batch results have correct adapter
		successCount := 0
		for _, r := range results {
			if r.Adapter == "test-plugin" && r.Monthly > 0 {
				successCount++
			}
		}
		assert.GreaterOrEqual(t, successCount, 7, "at least 7 resources should have successful batch results")
	})
}

// T032: Unit test for resource_type_unsupported skip behavior.
func TestBatchResourceTypeUnsupportedSkip(t *testing.T) {
	t.Parallel()

	t.Run("unsupported resource type is skipped with WARN log", func(t *testing.T) {
		t.Parallel()
		mockAPI := &mockBatchCostSourceClient{
			batchCostFunc: func(_ context.Context, in *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
				results := make([]*pbc.ResourceCostResult, len(in.GetResources()))
				for i, res := range in.GetResources() {
					if i == 1 {
						// Mark as unsupported
						results[i] = &pbc.ResourceCostResult{
							Resource: res,
							Result: &pbc.ResourceCostResult_Error{
								Error: &pbc.ResourceError{
									Code:                    int32(codes.Unimplemented),
									Message:                 "resource type not supported",
									ResourceTypeUnsupported: true,
								},
							},
						}
					} else {
						results[i] = &pbc.ResourceCostResult{
							Resource: res,
							Result: &pbc.ResourceCostResult_CostData{
								CostData: &pbc.CostData{
									Data: &pbc.CostData_ProjectedCost{
										ProjectedCost: &pbc.GetProjectedCostResponse{
											Currency:     "USD",
											CostPerMonth: 15.0,
											UnitPrice:    0.02,
										},
									},
								},
							},
						}
					}
				}
				return &pbc.BatchCostResponse{Results: results}, nil
			},
		}
		client := makeBatchCapableClient("test-plugin", mockAPI)
		eng := New([]*pluginhost.Client{client}, nil)

		resources := makeTestResources(3)
		results, err := eng.GetProjectedCost(context.Background(), resources)
		require.NoError(t, err)

		// All 3 resources should have results:
		// - 2 successful from batch
		// - 1 skipped (index 1) → marked as handled, will get per-resource fallback result
		assert.Len(t, results, 3)

		// The skipped resource (index 1) should not have a batch result error —
		// it should be silently skipped (same as per-resource validation skip behavior)
		for _, r := range results {
			assert.NotContains(t, r.Notes, "resource type not supported",
				"unsupported type errors should not propagate as notes")
		}
	})
}

// T033: Unit test for all-fail batch — all resources return ResourceError.
func TestBatchAllResourcesFail(t *testing.T) {
	t.Parallel()

	t.Run("all resources return errors are handled individually", func(t *testing.T) {
		t.Parallel()
		mockAPI := &mockBatchCostSourceClient{
			batchCostFunc: func(_ context.Context, in *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
				results := make([]*pbc.ResourceCostResult, len(in.GetResources()))
				for i, res := range in.GetResources() {
					results[i] = &pbc.ResourceCostResult{
						Resource: res,
						Result: &pbc.ResourceCostResult_Error{
							Error: &pbc.ResourceError{
								Code:    int32(codes.Internal),
								Message: fmt.Sprintf("error for resource %d", i),
							},
						},
					}
				}
				return &pbc.BatchCostResponse{Results: results}, nil
			},
		}
		client := makeBatchCapableClient("test-plugin", mockAPI)
		eng := New([]*pluginhost.Client{client}, nil)

		resources := makeTestResources(5)
		results, err := eng.GetProjectedCost(context.Background(), resources)
		require.NoError(t, err)

		// All 5 resources should have results — errors are handled per-resource
		// and fall back to per-resource worker pool (which also produces results)
		assert.Len(t, results, 5, "all resources should have results even when all batch entries fail")
	})
}

// T034: Unit test for nil/empty CostData fallback.
func TestBatchNilCostDataFallback(t *testing.T) {
	t.Parallel()

	t.Run("nil CostData queued for fallback", func(t *testing.T) {
		t.Parallel()
		batchCallCount := 0
		mockAPI := &mockBatchCostSourceClient{
			batchCostFunc: func(_ context.Context, in *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
				batchCallCount++
				results := make([]*pbc.ResourceCostResult, len(in.GetResources()))
				for i, res := range in.GetResources() {
					switch i {
					case 1:
						// Nil CostData — not an error, just empty
						results[i] = &pbc.ResourceCostResult{
							Resource: res,
							Result: &pbc.ResourceCostResult_CostData{
								CostData: nil,
							},
						}
					case 2:
						// CostData present but with nil projected cost
						results[i] = &pbc.ResourceCostResult{
							Resource: res,
							Result: &pbc.ResourceCostResult_CostData{
								CostData: &pbc.CostData{},
							},
						}
					default:
						// Normal success
						results[i] = &pbc.ResourceCostResult{
							Resource: res,
							Result: &pbc.ResourceCostResult_CostData{
								CostData: &pbc.CostData{
									Data: &pbc.CostData_ProjectedCost{
										ProjectedCost: &pbc.GetProjectedCostResponse{
											Currency:     "USD",
											CostPerMonth: 20.0,
											UnitPrice:    0.03,
										},
									},
								},
							},
						}
					}
				}
				return &pbc.BatchCostResponse{Results: results}, nil
			},
		}
		client := makeBatchCapableClient("test-plugin", mockAPI)
		eng := New([]*pluginhost.Client{client}, nil)

		resources := makeTestResources(4)
		results, err := eng.GetProjectedCost(context.Background(), resources)
		require.NoError(t, err)

		// Batch was called
		assert.Equal(t, 1, batchCallCount)

		// All 4 resources should have results:
		// - 2 successful from batch (indices 0, 3)
		// - 2 with nil data (indices 1, 2) → fall through to per-resource worker pool
		assert.Len(t, results, 4, "all resources should have results including nil-data fallbacks")
	})
}

// T030: Unit test for deadline-aware fallback.
func TestBatchDeadlineExceededPropagation(t *testing.T) {
	t.Parallel()

	t.Run("DeadlineExceeded_with_expired_context_propagates_error", func(t *testing.T) {
		t.Parallel()
		mockAPI := &mockBatchCostSourceClient{
			batchCostFunc: func(_ context.Context, _ *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
				return nil, status.Error(codes.DeadlineExceeded, "deadline exceeded")
			},
		}

		client := makeBatchCapableClient("timeout-plugin", mockAPI)
		eng := New([]*pluginhost.Client{client}, nil)

		resources := makeTestResources(3)

		// Use an already-expired context — the deadline has truly passed
		ctx, cancel := context.WithTimeout(context.Background(), 1*time.Nanosecond)
		time.Sleep(5 * time.Millisecond) // Ensure context is expired
		defer cancel()

		_, err := eng.GetProjectedCost(ctx, resources)
		// With an expired context, the error should propagate (not silently fall back)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "cancelled")
	})
}

// Tests for mapProtoCostResultToEngine — covers sustainability and structured error branches.
func TestMapProtoCostResultToEngine(t *testing.T) {
	t.Parallel()

	resource := ResourceDescriptor{
		Type:     "aws:ec2:Instance",
		ID:       "i-test-001",
		Provider: "aws",
	}

	t.Run("basic fields mapped correctly", func(t *testing.T) {
		t.Parallel()
		result := &proto.CostResult{
			Currency:    "USD",
			MonthlyCost: 150.0,
			HourlyCost:  0.205,
			Notes:       "on-demand pricing",
		}
		engineResult := mapProtoCostResultToEngine(resource, "test-plugin", result)
		assert.Equal(t, "aws:ec2:Instance", engineResult.ResourceType)
		assert.Equal(t, "i-test-001", engineResult.ResourceID)
		assert.Equal(t, "test-plugin", engineResult.Adapter)
		assert.Equal(t, "USD", engineResult.Currency)
		assert.InDelta(t, 150.0, engineResult.Monthly, 0.001)
		assert.InDelta(t, 0.205, engineResult.Hourly, 0.001)
		assert.Equal(t, "on-demand pricing", engineResult.Notes)
		assert.Nil(t, engineResult.Error)
		assert.Empty(t, engineResult.Sustainability)
		assert.Empty(t, engineResult.GrowthType)
	})

	t.Run("growth type is copied", func(t *testing.T) {
		t.Parallel()
		result := &proto.CostResult{
			Currency:    "USD",
			MonthlyCost: 40,
			GrowthType:  "linear",
		}
		engineResult := mapProtoCostResultToEngine(resource, "test-plugin", result)
		assert.Equal(t, "linear", engineResult.GrowthType)
		assert.InDelta(t, 40.0, engineResult.Monthly, 0.001)
	})

	t.Run("structured error mapped", func(t *testing.T) {
		t.Parallel()
		result := &proto.CostResult{
			Currency:    "USD",
			MonthlyCost: 0,
			StructuredError: &proto.StructuredError{
				Code:         "PLUGIN_ERROR",
				Message:      "pricing lookup failed",
				ResourceType: "aws:ec2:Instance",
			},
		}
		engineResult := mapProtoCostResultToEngine(resource, "test-plugin", result)
		require.NotNil(t, engineResult.Error)
		assert.Equal(t, "PLUGIN_ERROR", engineResult.Error.Code)
		assert.Equal(t, "pricing lookup failed", engineResult.Error.Message)
		assert.Equal(t, "aws:ec2:Instance", engineResult.Error.ResourceType)
	})

	t.Run("sustainability metrics mapped", func(t *testing.T) {
		t.Parallel()
		result := &proto.CostResult{
			Currency:    "USD",
			MonthlyCost: 100.0,
			Sustainability: map[string]proto.SustainabilityMetric{
				"carbon": {Value: 12.5, Unit: "kg CO2e/month"},
				"energy": {Value: 45.0, Unit: "kWh/month"},
			},
		}
		engineResult := mapProtoCostResultToEngine(resource, "test-plugin", result)
		require.Len(t, engineResult.Sustainability, 2)
		assert.InDelta(t, 12.5, engineResult.Sustainability["carbon"].Value, 0.001)
		assert.Equal(t, "kg CO2e/month", engineResult.Sustainability["carbon"].Unit)
		assert.InDelta(t, 45.0, engineResult.Sustainability["energy"].Value, 0.001)
		assert.Equal(t, "kWh/month", engineResult.Sustainability["energy"].Unit)
	})

	t.Run("expires_at mapped", func(t *testing.T) {
		t.Parallel()
		expiry := time.Date(2026, 4, 2, 12, 0, 0, 0, time.UTC)
		result := &proto.CostResult{
			Currency:    "USD",
			MonthlyCost: 50.0,
			ExpiresAt:   &expiry,
		}
		engineResult := mapProtoCostResultToEngine(resource, "test-plugin", result)
		require.NotNil(t, engineResult.ExpiresAt)
		assert.Equal(t, expiry, *engineResult.ExpiresAt)
	})

	t.Run("cost breakdown mapped", func(t *testing.T) {
		t.Parallel()
		result := &proto.CostResult{
			Currency:    "USD",
			MonthlyCost: 200.0,
			CostBreakdown: map[string]float64{
				"compute": 150.0,
				"storage": 50.0,
			},
		}
		engineResult := mapProtoCostResultToEngine(resource, "test-plugin", result)
		require.Len(t, engineResult.Breakdown, 2)
		assert.InDelta(t, 150.0, engineResult.Breakdown["compute"], 0.001)
		assert.InDelta(t, 50.0, engineResult.Breakdown["storage"], 0.001)
	})
}

// Tests for mapProtoActualCostResultToEngine — covers sustainability and ExpiresAt branches.
func TestMapProtoActualCostResultToEngine(t *testing.T) {
	t.Parallel()

	resource := ResourceDescriptor{
		Type:     "aws:s3:Bucket",
		ID:       "my-bucket",
		Provider: "aws",
	}

	t.Run("basic fields mapped correctly", func(t *testing.T) {
		t.Parallel()
		result := &proto.ActualCostResult{
			Currency:  "USD",
			TotalCost: 42.50,
			CostBreakdown: map[string]float64{
				"storage":  30.0,
				"requests": 12.5,
			},
		}
		engineResult := mapProtoActualCostResultToEngine(resource, "cost-plugin", result, time.Time{}, time.Time{})
		assert.Equal(t, "aws:s3:Bucket", engineResult.ResourceType)
		assert.Equal(t, "my-bucket", engineResult.ResourceID)
		assert.Equal(t, "cost-plugin", engineResult.Adapter)
		assert.Equal(t, "USD", engineResult.Currency)
		assert.InDelta(t, 42.50, engineResult.TotalCost, 0.001)
		require.Len(t, engineResult.Breakdown, 2)
		assert.Empty(t, engineResult.Sustainability)
	})

	t.Run("sustainability metrics mapped", func(t *testing.T) {
		t.Parallel()
		result := &proto.ActualCostResult{
			Currency:  "USD",
			TotalCost: 100.0,
			Sustainability: map[string]proto.SustainabilityMetric{
				"water": {Value: 5.0, Unit: "gallons"},
			},
		}
		engineResult := mapProtoActualCostResultToEngine(resource, "cost-plugin", result, time.Time{}, time.Time{})
		require.Len(t, engineResult.Sustainability, 1)
		assert.InDelta(t, 5.0, engineResult.Sustainability["water"].Value, 0.001)
		assert.Equal(t, "gallons", engineResult.Sustainability["water"].Unit)
	})

	t.Run("expires_at mapped", func(t *testing.T) {
		t.Parallel()
		expiry := time.Date(2026, 4, 5, 0, 0, 0, 0, time.UTC)
		result := &proto.ActualCostResult{
			Currency:  "USD",
			TotalCost: 75.0,
			ExpiresAt: &expiry,
		}
		engineResult := mapProtoActualCostResultToEngine(resource, "cost-plugin", result, time.Time{}, time.Time{})
		require.NotNil(t, engineResult.ExpiresAt)
		assert.Equal(t, expiry, *engineResult.ExpiresAt)
	})

	t.Run("zero time window leaves rate fields empty", func(t *testing.T) {
		t.Parallel()
		result := &proto.ActualCostResult{
			Currency:  "USD",
			TotalCost: 42.50,
		}
		engineResult := mapProtoActualCostResultToEngine(resource, "cost-plugin", result, time.Time{}, time.Time{})
		assert.Zero(t, engineResult.Monthly)
		assert.Zero(t, engineResult.Hourly)
		assert.Empty(t, engineResult.DailyCosts)
		assert.Empty(t, engineResult.Notes)
		assert.True(t, engineResult.StartDate.IsZero())
		assert.True(t, engineResult.EndDate.IsZero())
		assert.Empty(t, engineResult.CostPeriod)
	})

	t.Run("rate fields derived from time window", func(t *testing.T) {
		t.Parallel()
		from := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
		to := time.Date(2026, 3, 8, 0, 0, 0, 0, time.UTC) // 7-day window
		result := &proto.ActualCostResult{
			Currency:  "USD",
			TotalCost: 70.0,
			Observations: []proto.ActualCostPoint{{
				Timestamp: from.Add(24 * time.Hour),
				Cost:      3,
				Currency:  "EUR",
			}},
		}
		engineResult := mapProtoActualCostResultToEngine(resource, "cost-plugin", result, from, to)

		// 7-day window: monthly = 70 / (7*24) * 730, hourly = 70 / (7*24).
		assert.InDelta(t, 70.0/(7*24)*hoursPerMonth, engineResult.Monthly, 0.001)
		assert.InDelta(t, 70.0/(7*24), engineResult.Hourly, 0.001)
		// One observation over seven days is the window total stamped on a day,
		// the shape aws-ce sends, not seven equal daily costs.
		assert.Empty(t, engineResult.DailyCosts)
		assert.InDelta(t, engineResult.Hourly*hoursPerDay, engineResult.DayRate, 0.001)
		require.Len(t, engineResult.DailyObservations, 1)
		assert.InDelta(t, 3, engineResult.DailyObservations[0].Cost, 0)
		assert.Equal(t, "EUR", engineResult.DailyObservations[0].Currency)
		assert.Equal(t, "Actual cost from 2026-03-01 to 2026-03-08", engineResult.Notes)
		assert.Equal(t, from, engineResult.StartDate)
		assert.Equal(t, to, engineResult.EndDate)
		assert.Equal(t, FormatPeriod(from, to), engineResult.CostPeriod)
	})

	t.Run("sub-day window projects monthly from hourly rate", func(t *testing.T) {
		t.Parallel()
		from := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
		to := from.Add(12 * time.Hour)
		result := &proto.ActualCostResult{
			Currency:  "USD",
			TotalCost: 10.0,
		}
		engineResult := mapProtoActualCostResultToEngine(resource, "cost-plugin", result, from, to)

		assert.InDelta(t, (10.0/12.0)*hoursPerMonth, engineResult.Monthly, 0.001)
		assert.InDelta(t, 10.0/12.0, engineResult.Hourly, 0.001)
		assert.Empty(t, engineResult.DailyCosts)
	})
}

// TestMapProtoActualCostResultToEngine_ParityWithPerResourcePath verifies the batch
// actual-cost mapper derives the same rate fields as the non-batch path
// (getActualCostFromPlugin) for the same time window and total cost.
func TestMapProtoActualCostResultToEngine_ParityWithPerResourcePath(t *testing.T) {
	t.Parallel()

	for _, duration := range []time.Duration{
		12 * time.Hour, 24 * time.Hour, 24*time.Hour + 48*time.Minute,
		36 * time.Hour, 47*time.Hour + 54*time.Minute, 48 * time.Hour,
		(21*24 + 6) * time.Hour,
	} {
		t.Run(duration.String(), func(t *testing.T) {
			t.Parallel()

			resource := ResourceDescriptor{
				Type:     "aws:ec2:Instance",
				ID:       "i-parity",
				Provider: "aws",
			}
			from := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
			to := from.Add(duration)
			const hourlyRate = 0.0832
			totalCost := hourlyRate * duration.Hours()

			// Batch path
			batch := mapProtoActualCostResultToEngine(resource, "parity-plugin",
				&proto.ActualCostResult{Currency: "USD", TotalCost: totalCost}, from, to)

			// Non-batch path via a mock plugin
			mockAPI := &mockBatchCostSourceClient{
				getActualCostFunc: func(_ context.Context, _ *proto.GetActualCostRequest, _ ...grpc.CallOption) (*proto.GetActualCostResponse, error) {
					return &proto.GetActualCostResponse{
						Results: []*proto.ActualCostResult{{Currency: "USD", TotalCost: totalCost}},
					}, nil
				},
			}
			client := makeBatchCapableClient("parity-plugin", mockAPI)
			eng := New([]*pluginhost.Client{client}, nil)

			single, err := eng.getActualCostFromPlugin(context.Background(), client, resource, from, to)
			require.NoError(t, err)

			assert.InDelta(t, 60.736, single.Monthly, 1e-9)
			assert.InDelta(t, 60.736, batch.Monthly, 1e-9)
			assert.InDelta(t, single.Hourly, batch.Hourly, 1e-9)
			assert.Equal(t, single.DailyCosts, batch.DailyCosts)
			assert.Equal(t, single.Notes, batch.Notes)
			assert.Equal(t, single.StartDate, batch.StartDate)
			assert.Equal(t, single.EndDate, batch.EndDate)
			assert.Equal(t, single.CostPeriod, batch.CostPeriod)
			assert.InDelta(t, single.TotalCost, batch.TotalCost, 1e-9)
			assert.Equal(t, single.Currency, batch.Currency)
		})
	}
}

// TestBatchChunkTimeout covers the per-chunk BatchCost RPC timeout computation:
// scaling by resource count, clamping to min/max, and capping by the parent
// context's remaining deadline.
func TestBatchChunkTimeout(t *testing.T) {
	t.Parallel()

	t.Run("no parent deadline", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			name          string
			resourceCount int
			want          time.Duration
		}{
			{"zero resources clamps to min", 0, minBatchTimeout},
			{"one resource", 1, perResourceTimeout},
			{"twelve resources at max", 12, maxBatchTimeout},
			{"large chunk clamps to max", 100, maxBatchTimeout},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tt.want, batchChunkTimeout(context.Background(), tt.resourceCount))
			})
		}
	})

	t.Run("parent deadline sooner than chunk timeout", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
		defer cancel()

		got := batchChunkTimeout(ctx, 100)
		assert.LessOrEqual(t, got, 1*time.Second)
		assert.Greater(t, got, 500*time.Millisecond)
	})

	t.Run("parent deadline later than chunk timeout", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()

		assert.Equal(t, perResourceTimeout, batchChunkTimeout(ctx, 1))
	})
}

// TestBatchChunkTimeoutAppliedToRPC verifies executeBatchForPlugin bounds each
// BatchCost RPC with a per-chunk deadline capped by the parent context's deadline.
//
//nolint:paralleltest // subtests share the parent-scoped fixture resources (composite value mutated by a subtest)
func TestBatchChunkTimeoutAppliedToRPC(t *testing.T) {
	newMockAPI := func(capturedDeadline *time.Time, hasDeadline *bool) *mockBatchCostSourceClient {
		return &mockBatchCostSourceClient{
			batchCostFunc: func(ctx context.Context, in *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
				*capturedDeadline, *hasDeadline = ctx.Deadline()
				results := make([]*pbc.ResourceCostResult, len(in.GetResources()))
				for i, res := range in.GetResources() {
					results[i] = &pbc.ResourceCostResult{
						Resource: res,
						Result: &pbc.ResourceCostResult_CostData{
							CostData: &pbc.CostData{
								Data: &pbc.CostData_ProjectedCost{
									ProjectedCost: &pbc.GetProjectedCostResponse{
										Currency:     "USD",
										CostPerMonth: 10.0,
									},
								},
							},
						},
					}
				}
				return &pbc.BatchCostResponse{Results: results}, nil
			},
		}
	}
	resources := []indexedResource{
		{
			index: 0,
			resource: ResourceDescriptor{
				Type:       "aws:ec2:Instance",
				ID:         "i-0",
				Provider:   "aws",
				Properties: map[string]interface{}{"instanceType": "t3.micro", "availabilityZone": "us-east-1a"},
			},
		},
	}

	t.Run("batch cost call carries per-chunk deadline", func(t *testing.T) {
		var (
			deadline    time.Time
			hasDeadline bool
		)
		client := makeBatchCapableClient("test-plugin", newMockAPI(&deadline, &hasDeadline))
		eng := New([]*pluginhost.Client{client}, nil)

		_, err := eng.executeBatchForPlugin(
			context.Background(), client, resources,
			batchOptions{queryType: pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED},
		)
		require.NoError(t, err)
		require.True(t, hasDeadline, "BatchCost call must carry a deadline")
		remaining := time.Until(deadline)
		assert.LessOrEqual(t, remaining, perResourceTimeout) // 1 resource → 5s timeout
		assert.Greater(t, remaining, perResourceTimeout-time.Second)
	})

	t.Run("chunk deadline capped by parent deadline", func(t *testing.T) {
		var (
			deadline    time.Time
			hasDeadline bool
		)
		client := makeBatchCapableClient("test-plugin", newMockAPI(&deadline, &hasDeadline))
		eng := New([]*pluginhost.Client{client}, nil)

		parentDeadline := time.Now().Add(1 * time.Second)
		ctx, cancel := context.WithDeadline(context.Background(), parentDeadline)
		defer cancel()

		_, err := eng.executeBatchForPlugin(
			ctx, client, resources,
			batchOptions{queryType: pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED},
		)
		require.NoError(t, err)
		require.True(t, hasDeadline)
		assert.LessOrEqual(t, time.Until(deadline), time.Until(parentDeadline)+50*time.Millisecond)
	})
}

// largeIndexedResources returns n valid resources whose attributes are each
// about 60 KiB. The bulk sits in strings longer than the dotted-tag value cap,
// so it reaches attributes but not tags.
func largeIndexedResources(n int) []indexedResource {
	blob := make([]any, 200)
	for i := range blob {
		blob[i] = strings.Repeat("x", 300)
	}
	resources := makeValidIndexedResources(n)
	for i := range resources {
		resources[i].resource.Properties["spec"] = map[string]any{"name": "big", "data": blob}
	}
	return resources
}

func requestBytes(req *pbc.BatchCostRequest) int {
	total := 0
	for _, descriptor := range req.GetResources() {
		total += protobuf.Size(descriptor)
	}
	return total
}

func TestBuildBatchCostRequestAttributes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		opts batchOptions
	}{
		{"projected", batchOptions{queryType: pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED}},
		{"actual", batchOptions{
			queryType: pbc.CostQueryType_COST_QUERY_TYPE_ACTUAL,
			start:     timestamppb.New(time.Now().Add(-24 * time.Hour)),
			end:       timestamppb.Now(),
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name+" carries attributes", func(t *testing.T) {
			t.Parallel()
			built := buildBatchCostRequest(context.Background(), makeValidIndexedResources(2), tt.opts)
			require.NotNil(t, built.request)
			for _, descriptor := range built.request.GetResources() {
				value, ok := pluginsdk.AttributeValue(descriptor.GetAttributes(), "instanceType")
				require.True(t, ok)
				assert.Equal(t, "t3.micro", value.GetStringValue())
			}
		})
	}
}

func TestSplitBatchBySize(t *testing.T) {
	t.Parallel()

	t.Run("a single resource always forms a part", func(t *testing.T) {
		t.Parallel()
		built := buildBatchCostRequest(context.Background(), makeValidIndexedResources(3),
			batchOptions{queryType: pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED})

		parts := splitBatchBySize(built, 1)

		require.Len(t, parts, 3)
		for i, part := range parts {
			require.Len(t, part.request.GetResources(), 1)
			require.Len(t, part.validResources, 1)
			assert.Equal(t, i, part.validResources[0].index)
			assert.Equal(t, part.validResources[0].resource.ID, part.request.GetResources()[0].GetId())
		}
	})

	t.Run("under the budget stays whole", func(t *testing.T) {
		t.Parallel()
		built := buildBatchCostRequest(context.Background(), makeValidIndexedResources(5),
			batchOptions{queryType: pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED})

		parts := splitBatchBySize(built, maxBatchRequestBytes)

		require.Len(t, parts, 1)
		assert.Same(t, built.request, parts[0].request)
	})
}

func TestExecuteBatchForPluginSplitsBySize(t *testing.T) {
	t.Parallel()

	var mu sync.Mutex
	var sizes, counts []int
	var ids []string
	mockAPI := &mockBatchCostSourceClient{
		batchCostFunc: func(_ context.Context, in *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
			mu.Lock()
			defer mu.Unlock()
			sizes = append(sizes, requestBytes(in))
			counts = append(counts, len(in.GetResources()))
			results := make([]*pbc.ResourceCostResult, len(in.GetResources()))
			for i, res := range in.GetResources() {
				ids = append(ids, res.GetId())
				results[i] = projectedBatchResult(res, 1.0, 0)
			}
			return &pbc.BatchCostResponse{Results: results}, nil
		},
	}
	client := makeBatchCapableClient("test-plugin", mockAPI)
	eng := New([]*pluginhost.Client{client}, nil)
	resources := largeIndexedResources(100)

	results, err := eng.executeBatchForPlugin(context.Background(), client, resources,
		batchOptions{queryType: pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED})
	require.NoError(t, err)

	assert.Greater(t, len(sizes), 1, "100 resources of 60 KiB must not go in one request")
	for _, size := range sizes {
		assert.Less(t, size, maxBatchRequestBytes)
	}
	want := make([]string, len(resources))
	for i, r := range resources {
		want[i] = r.resource.ID
	}
	assert.Equal(t, want, ids, "resources keep their order across split requests")
	require.Len(t, results, 100)
	seen := make(map[int]bool, len(results))
	for _, br := range results {
		seen[br.index] = true
		require.NotNil(t, br.result)
		assert.Equal(t, resources[br.index].resource.ID, br.result.ResourceID)
	}
	assert.Len(t, seen, 100)
}

func TestExecuteBatchForPluginSizeSplitKeepsMaxBatchSizeHint(t *testing.T) {
	t.Parallel()

	var counts []int
	mockAPI := &mockBatchCostSourceClient{
		batchCostFunc: func(_ context.Context, in *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
			counts = append(counts, len(in.GetResources()))
			results := make([]*pbc.ResourceCostResult, len(in.GetResources()))
			for i, res := range in.GetResources() {
				results[i] = projectedBatchResult(res, 1.0, 0)
			}
			return &pbc.BatchCostResponse{Results: results, MaxBatchSize: 10}, nil
		},
	}
	client := makeBatchCapableClient("test-plugin", mockAPI)
	eng := New([]*pluginhost.Client{client}, nil)

	results, err := eng.executeBatchForPlugin(context.Background(), client, largeIndexedResources(150),
		batchOptions{queryType: pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED})
	require.NoError(t, err)

	assert.Len(t, results, 150)
	require.NotEmpty(t, counts)
	total := 0
	for _, n := range counts {
		total += n
	}
	assert.Equal(t, 150, total)
	assert.Greater(t, counts[0], 10, "the first request is sent before any hint")
	for _, n := range counts[1:] {
		assert.LessOrEqual(t, n, 10, "everything after the hint, split parts included, is re-chunked at 10")
	}
}

func TestCarbonBatchFreshAndCached(t *testing.T) {
	t.Parallel()
	api := &mockBatchCostSourceClient{
		batchCostFunc: func(_ context.Context, req *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
			var results []*pbc.ResourceCostResult
			for _, resource := range req.GetResources() {
				results = append(
					results,
					&pbc.ResourceCostResult{
						Resource: resource,
						Result: &pbc.ResourceCostResult_CostData{
							CostData: &pbc.CostData{
								Data: &pbc.CostData_ProjectedCost{
									ProjectedCost: &pbc.GetProjectedCostResponse{CostPerMonth: 73, Currency: "USD"},
								},
							},
						},
					},
				)
			}
			return &pbc.BatchCostResponse{Results: results}, nil
		},
	}
	carbon := &carbonTestAPI{result: carbonTestResult(100, "g")}
	eng := New(
		[]*pluginhost.Client{carbonTestClient("carbon", carbon, "carbon"), makeBatchCapableClient("money", api)},
		nil,
	).WithCache(newMockCache(true))
	resource := carbonTestResource()
	for _, grams := range []float64{100, 200} {
		carbon.result = carbonTestResult(grams, "g")
		results, err := eng.GetProjectedCost(context.Background(), []ResourceDescriptor{resource})
		require.NoError(t, err)
		require.Len(t, results, 1)
		assert.InDelta(t, 73, results[0].Monthly, 1e-9)
		assert.InDelta(t, grams, results[0].Sustainability[greenops.CarbonMetricKey].Value, 1e-9)
	}
	assert.EqualValues(t, 2, carbon.calls.Load())
}

func TestCarbonBatchEnrichesConcurrently(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	releaseQueries := sync.OnceFunc(func() { close(release) })
	defer releaseQueries()
	carbon := &carbonTestAPI{query: func(ctx context.Context) (*proto.GetProjectedCostResponse, error) {
		started <- struct{}{}
		select {
		case <-release:
			return &proto.GetProjectedCostResponse{Results: []*proto.CostResult{carbonTestResult(100, "g")}}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}}
	api := &mockBatchCostSourceClient{
		batchCostFunc: func(_ context.Context, req *pbc.BatchCostRequest, _ ...grpc.CallOption) (*pbc.BatchCostResponse, error) {
			results := make([]*pbc.ResourceCostResult, 0, len(req.GetResources()))
			for _, resource := range req.GetResources() {
				results = append(
					results,
					&pbc.ResourceCostResult{
						Resource: resource,
						Result: &pbc.ResourceCostResult_CostData{
							CostData: &pbc.CostData{
								Data: &pbc.CostData_ProjectedCost{
									ProjectedCost: &pbc.GetProjectedCostResponse{CostPerMonth: 73, Currency: "USD"},
								},
							},
						},
					},
				)
			}
			return &pbc.BatchCostResponse{Results: results}, nil
		},
	}
	eng := New(
		[]*pluginhost.Client{makeBatchCapableClient("money", api), carbonTestClient("carbon", carbon, "carbon")},
		nil,
	).WithJobs(2)
	first, second := carbonTestResource(), carbonTestResource()
	second.ID = "vm-2"
	done := make(chan []CostResult, 1)
	go func() { results, _ := eng.GetProjectedCost(ctx, []ResourceDescriptor{first, second}); done <- results }()
	for range 2 {
		select {
		case <-started:
		case <-ctx.Done():
			require.FailNow(t, "batch carbon queries must start concurrently before either completes")
		}
	}
	assert.EqualValues(t, 2, carbon.calls.Load())
	releaseQueries()
	results := <-done
	require.Len(t, results, 2)
	for _, result := range results {
		assert.InDelta(t, 73, result.Monthly, 1e-9)
	}
}
