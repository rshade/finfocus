// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package proto

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

func TestBestActualProvenance(t *testing.T) {
	t.Parallel()

	billed := pbc.CostProvenance_COST_PROVENANCE_BILLED
	estimated := pbc.CostProvenance_COST_PROVENANCE_ESTIMATED
	unset := pbc.CostProvenance_COST_PROVENANCE_UNSPECIFIED

	tests := []struct {
		name string
		rows []*pbc.ActualCostResult
		want pbc.CostProvenance
	}{
		{name: "empty", want: unset},
		{name: "unset", rows: []*pbc.ActualCostResult{{Cost: 1}}, want: unset},
		{name: "estimate", rows: []*pbc.ActualCostResult{{Cost: 1, Provenance: estimated}}, want: estimated},
		{name: "bill", rows: []*pbc.ActualCostResult{{Cost: 1, Provenance: billed}}, want: billed},
		{
			name: "bill beats a later estimate in the same response",
			rows: []*pbc.ActualCostResult{
				{Cost: 10, Provenance: billed},
				{Cost: 1, Provenance: estimated},
			},
			want: billed,
		},
		{
			name: "unset beats an estimate",
			rows: []*pbc.ActualCostResult{
				{Cost: 1, Provenance: estimated},
				{Cost: 2},
			},
			want: unset,
		},
		{
			name: "unknown value ranks as unset and beats an estimate",
			rows: []*pbc.ActualCostResult{
				{Cost: 1, Provenance: estimated},
				{Cost: 2, Provenance: 9},
			},
			want: unset,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, bestActualProvenance(tt.rows))
		})
	}
}

func TestMapBatchActualResultsKeepsBestProvenance(t *testing.T) {
	t.Parallel()

	resp := &pbc.BatchCostResponse{
		Results: []*pbc.ResourceCostResult{{
			Resource: &pbc.ResourceDescriptor{Id: "i-1", ResourceType: "aws:ec2:Instance"},
			Result: &pbc.ResourceCostResult_CostData{CostData: &pbc.CostData{
				Data: &pbc.CostData_ActualCost{ActualCost: &pbc.ActualCostData{
					Results: []*pbc.ActualCostResult{
						{Cost: 10, Source: "list-price", Provenance: pbc.CostProvenance_COST_PROVENANCE_ESTIMATED},
						{
							Cost: 19.56, Source: "invoice",
							Provenance: pbc.CostProvenance_COST_PROVENANCE_BILLED,
							ExpiresAt:  timestamppb.Now(),
						},
					},
				}},
			}},
		}},
	}

	mapped := MapBatchActualResults(resp)
	require.Len(t, mapped, 1)
	require.NotNil(t, mapped[0].ActualResult)
	assert.InDelta(t, 29.56, mapped[0].ActualResult.TotalCost, 1e-9)
	assert.Equal(t, pbc.CostProvenance_COST_PROVENANCE_BILLED, mapped[0].ActualResult.Provenance)
	assert.Contains(t, mapped[0].ActualResult.CostBreakdown, "list-price")
}

func TestClientAdapter_GetActualCost_KeepsBestProvenance(t *testing.T) {
	t.Parallel()

	mockGRPC := &mockPbcCostSourceServiceClient{
		getActualCostFunc: func(
			_ context.Context, _ *pbc.GetActualCostRequest, _ ...grpc.CallOption,
		) (*pbc.GetActualCostResponse, error) {
			return &pbc.GetActualCostResponse{Results: []*pbc.ActualCostResult{
				{Cost: 10, Provenance: pbc.CostProvenance_COST_PROVENANCE_ESTIMATED},
				{Cost: 19.56, Provenance: pbc.CostProvenance_COST_PROVENANCE_BILLED},
			}}, nil
		},
	}
	adapter := &clientAdapter{client: mockGRPC}
	now := time.Now()
	resp, err := adapter.GetActualCost(context.Background(), &GetActualCostRequest{
		ResourceIDs: []string{"i-1"},
		StartTime:   now.Add(-time.Hour).Unix(),
		EndTime:     now.Unix(),
		Provider:    "aws",
	})
	require.NoError(t, err)
	require.Len(t, resp.Results, 1)
	assert.InDelta(t, 29.56, resp.Results[0].TotalCost, 1e-9)
	assert.Equal(t, pbc.CostProvenance_COST_PROVENANCE_BILLED, resp.Results[0].Provenance)
}
