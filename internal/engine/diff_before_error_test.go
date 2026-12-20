// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

const (
	oldSKU      = "old"
	newSKU      = "new"
	freeSKU     = "free"
	declinedSKU = "declined"
	failingSKU  = "failing"
)

// sidePricePlugin prices a resource by SKU, declines declinedSKU, and fails for
// failingSKU, so either side of one update can go wrong on its own.
type sidePricePlugin struct {
	*skuPricePlugin
}

func (p sidePricePlugin) Supports(
	_ context.Context, in *pbc.SupportsRequest, _ ...grpc.CallOption,
) (*pbc.SupportsResponse, error) {
	if in.GetResource().GetSku() == declinedSKU {
		return &pbc.SupportsResponse{Reason: "unknown sku"}, nil
	}
	return &pbc.SupportsResponse{Supported: true}, nil
}

func (p sidePricePlugin) GetProjectedCost(
	ctx context.Context, in *proto.GetProjectedCostRequest, opts ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	if len(in.Resources) > 0 && in.Resources[0].Properties["instanceType"] == failingSKU {
		return nil, errors.New("plugin down")
	}
	return p.skuPricePlugin.GetProjectedCost(ctx, in, opts...)
}

func sidePriceDiff(t *testing.T, resources ...ResourceDescriptor) *DiffResult {
	t.Helper()
	plugin := sidePricePlugin{newSKUPricePlugin(map[string]float64{oldSKU: 90, newSKU: 99, freeSKU: 0}, nil)}
	eng := New([]*pluginhost.Client{{Name: "prices", API: plugin}}, nil)
	diff, err := eng.GetProjectedCostDiff(context.Background(), resources)
	require.NoError(t, err)
	return diff
}

func TestProjectedDiffJSONBeforeError(t *testing.T) {
	t.Parallel()
	const (
		declined = "No pricing information available (declined by prices: unknown sku)"
		failed   = "No pricing information available (plugin call failed: plugin down)"
	)
	for _, tt := range []struct {
		name         string
		resource     ResourceDescriptor
		before       float64
		delta        float64
		wantMessage  string
		wantRowError bool
	}{
		{name: "update declined", resource: diffResource("web", DiffOperationUpdate, newSKU, declinedSKU),
			delta: 99, wantMessage: declined},
		{name: "update failed", resource: diffResource("web", DiffOperationUpdate, newSKU, failingSKU),
			delta: 99, wantMessage: failed},
		{name: "delete declined", resource: diffResource("web", DiffOperationDelete, declinedSKU, declinedSKU),
			wantMessage: declined},
		{name: "delete failed", resource: diffResource("web", DiffOperationDelete, failingSKU, failingSKU),
			wantMessage: failed},
		{name: "update with neither side priced",
			resource:    diffResource("web", DiffOperationUpdate, declinedSKU, declinedSKU),
			wantMessage: declined, wantRowError: true},
		{name: "update priced", resource: diffResource("web", DiffOperationUpdate, newSKU, oldSKU),
			before: 90, delta: 9},
		{name: "update with only the new side declined",
			resource: diffResource("web", DiffOperationUpdate, declinedSKU, oldSKU),
			before:   90, delta: -90, wantRowError: true},
		{name: "update from a free price", resource: diffResource("web", DiffOperationUpdate, newSKU, freeSKU),
			delta: 99},
		{name: "delete priced", resource: diffResource("web", DiffOperationDelete, oldSKU, oldSKU),
			before: 90, delta: -90},
		{name: "create", resource: diffResource("web", DiffOperationCreate, newSKU, ""), delta: 99},
		{name: "create declined", resource: diffResource("web", DiffOperationCreate, declinedSKU, ""),
			wantRowError: true},
		{name: "unchanged", resource: diffResource("web", DiffOperationSame, newSKU, ""), before: 99},
		{name: "unchanged declined", resource: diffResource("web", DiffOperationSame, declinedSKU, ""),
			wantRowError: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			require.NoError(t, RenderProjectedDiff(&out, OutputJSON, sidePriceDiff(t, tt.resource), false))
			var doc struct {
				FinFocus struct {
					Diff      DiffSummary `json:"diff"`
					Resources []struct {
						Error         *StructuredError `json:"error"`
						BeforeError   *StructuredError `json:"beforeError"`
						BeforeMonthly float64          `json:"beforeMonthly"`
						DeltaMonthly  float64          `json:"deltaMonthly"`
					} `json:"resources"`
				} `json:"finfocus"`
			}
			require.NoError(t, json.Unmarshal(out.Bytes(), &doc))
			require.Len(t, doc.FinFocus.Resources, 1)
			row := doc.FinFocus.Resources[0]

			assert.InDelta(t, tt.before, row.BeforeMonthly, 1e-9)
			assert.InDelta(t, tt.delta, row.DeltaMonthly, 1e-9)
			assert.InDelta(t, tt.before, doc.FinFocus.Diff.TotalBefore, 1e-9)
			assert.InDelta(t, tt.delta, doc.FinFocus.Diff.TotalDelta, 1e-9)
			assert.Equal(t, tt.wantRowError, row.Error != nil)
			if tt.wantMessage == "" {
				assert.NotContains(t, out.String(), "beforeError")
				return
			}
			assert.Equal(t, &StructuredError{
				Code: ErrCodeNoCostData, Message: tt.wantMessage, ResourceType: "aws:ec2/instance:Instance",
			}, row.BeforeError)
		})
	}
}

func TestProjectedDiffTableCountsMissingOldPrices(t *testing.T) {
	t.Parallel()
	priced := diffResource("priced", DiffOperationUpdate, newSKU, oldSKU)
	update := diffResource("update", DiffOperationUpdate, newSKU, declinedSKU)
	gone := diffResource("gone", DiffOperationDelete, failingSKU, failingSKU)
	for _, tt := range []struct {
		name      string
		resources []ResourceDescriptor
		want      string
	}{
		{"every old price known", []ResourceDescriptor{priced}, "Change     +9.00 USD"},
		{"one missing", []ResourceDescriptor{priced, update},
			"Change     +108.00 USD (not exact: 1 resource has no old price)"},
		{"two missing", []ResourceDescriptor{priced, update, gone},
			"Change     +108.00 USD (not exact: 2 resources have no old price)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			require.NoError(t, RenderProjectedDiff(&out, OutputTable, sidePriceDiff(t, tt.resources...), false))
			t.Log(out.String())
			assert.Contains(t, strings.Split(out.String(), "\n"), tt.want)
		})
	}
}
