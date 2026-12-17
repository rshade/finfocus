// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/proto"
)

func TestBasisDisplay(t *testing.T) {
	t.Parallel()

	window := &BilledWindow{From: billedDay(14), To: billedDay(1), Days: 14}
	tests := []struct {
		name   string
		basis  string
		window *BilledWindow
		want   string
	}{
		{"list", basisList, nil, "list"},
		{"billed with window", basisBilled, window, "billed · 2026-11-30 to 2026-12-13 (14 days)"},
		{"billed without window", basisBilled, nil, "billed"},
		{"unlabeled", "", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, BasisDisplay(tt.basis, tt.window))
		})
	}
}

func TestCommitmentNote(t *testing.T) {
	t.Parallel()

	ends := time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name        string
		commitments []BilledCommitment
		want        string
	}{
		{"none", nil, ""},
		{
			"one without an end",
			[]BilledCommitment{{ID: "ri-1"}},
			"Billed under commitment ri-1; the rate may change when it ends.",
		},
		{
			"two, one ending soon",
			[]BilledCommitment{{ID: "ri-1", EndsAt: &ends, EndsSoon: true}, {ID: "sp-2"}},
			"Warning: commitment ri-1 ends within 90 days. " +
				"Billed under commitments ri-1 (ends 2027-01-15), sp-2; the rate may change when they end.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, CommitmentNote(tt.commitments))
		})
	}
}

func TestBasisMixNote(t *testing.T) {
	t.Parallel()

	assert.Empty(t, BasisMixNote([]CostResult{{ProjectedBasis: basisList}, {ProjectedBasis: basisList}}))
	assert.Empty(t, BasisMixNote([]CostResult{{ProjectedBasis: basisBilled}}))
	assert.Equal(t, "Total mixes bases: 1 billed, 2 list price.", BasisMixNote([]CostResult{
		{ProjectedBasis: basisBilled}, {ProjectedBasis: basisList}, {ProjectedBasis: basisList},
	}))
	placeholder := CostResult{ProjectedBasis: basisList, Error: &StructuredError{Code: ErrCodeNoCostData}}
	assert.Empty(t, BasisMixNote([]CostResult{{ProjectedBasis: basisBilled}, placeholder}),
		"an unpriced placeholder adds nothing to the total")
	assert.Equal(t, basisBilled, CostsBasis([]CostResult{{ProjectedBasis: basisBilled}, placeholder}))
}

func TestRenderProjectedDiff_NamesBasis(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	plugin := &billedPlugin{
		skuPricePlugin: newSKUPricePlugin(map[string]float64{"t3.micro": 10}, nil),
		buckets: map[string][]proto.ActualCostPoint{
			"i-kept": twoBilledDays(1.2, "ri-1"),
			"i-gone": twoBilledDays(1.2, ""),
		},
		failActual: map[string]bool{"i-gone": true},
	}
	eng := billedEngine(plugin, config.ProjectedBasisBilled)
	diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
		billedResource("kept", DiffOperationSame, "t3.micro", "", "i-kept", ""),
		billedResource("gone", DiffOperationSame, "t3.micro", "", "i-gone", ""),
		billedResource("new", DiffOperationCreate, "t3.micro", "", "", ""),
	})
	require.NoError(t, err)

	var table bytes.Buffer
	require.NoError(t, RenderProjectedDiff(&table, OutputTable, diff, false))
	out := table.String()
	assert.Contains(t, out, "Basis: billed where at least 2 complete billed days exist, list otherwise")
	assert.Contains(t, out, "Total mixes bases: 1 billed, 2 list price.")
	assert.Contains(t, out, "billed · 2026-12-12 to 2026-12-13 (2 days) · Billed under commitment ri-1")
	assert.Contains(t, out, "BILLED RATE NOTES")
	assert.NotContains(t, out, "ERRORS")

	var doc bytes.Buffer
	require.NoError(t, RenderProjectedDiff(&doc, OutputJSON, diff, false))
	var parsed struct {
		Finfocus struct {
			Basis       string `json:"basis"`
			BasisNote   string `json:"basisNote"`
			BasisErrors []struct {
				ResourceID string `json:"resourceId"`
			} `json:"basisErrors"`
			Resources []struct {
				ResourceID   string             `json:"resourceId"`
				Basis        string             `json:"basis"`
				BilledWindow *BilledWindow      `json:"billedWindow"`
				Commitments  []BilledCommitment `json:"commitments"`
			} `json:"resources"`
		} `json:"finfocus"`
	}
	require.NoError(t, json.Unmarshal(doc.Bytes(), &parsed))
	assert.Equal(t, basisBilled, parsed.Finfocus.Basis)
	assert.Equal(t, "Total mixes bases: 1 billed, 2 list price.", parsed.Finfocus.BasisNote)
	require.Len(t, parsed.Finfocus.BasisErrors, 1)
	bases := map[string]string{}
	for _, resource := range parsed.Finfocus.Resources {
		bases[resource.ResourceID] = resource.Basis
		if resource.Basis == basisBilled {
			require.NotNil(t, resource.BilledWindow)
			assert.Equal(t, 2, resource.BilledWindow.Days)
			require.Len(t, resource.Commitments, 1)
			assert.Equal(t, "ri-1", resource.Commitments[0].ID)
		}
	}
	assert.Equal(t, map[string]string{"kept": basisBilled, "gone": basisList, "new": basisList}, bases)
}

func billedDeleteAndListUpdate(t *testing.T) *DiffResult {
	t.Helper()
	plugin := &billedPlugin{
		skuPricePlugin: newSKUPricePlugin(map[string]float64{"t3.micro": 10, "m5.large": 40}, nil),
		buckets:        map[string][]proto.ActualCostPoint{"i-gone": twoBilledDays(1.2, "ri-1")},
	}
	diff, err := billedEngine(plugin, config.ProjectedBasisBilled).GetProjectedCostDiff(
		context.Background(), []ResourceDescriptor{
			billedResource("gone", DiffOperationDelete, "", "t3.micro", "", "i-gone"),
			billedResource("resized", DiffOperationUpdate, "m5.large", "t3.micro", "i-resized", "i-resized"),
		})
	require.NoError(t, err)
	return diff
}

func TestRenderProjectedDiff_BeforeTotalNamesItsOwnMix(t *testing.T) {
	t.Parallel()

	diff := billedDeleteAndListUpdate(t)
	require.Empty(t, BasisMixNote(diff.AfterCosts()), "the after side holds only a list price and a synthetic zero")

	var table bytes.Buffer
	require.NoError(t, RenderProjectedDiff(&table, OutputTable, diff, false))
	assert.Contains(t, table.String(), "Before total mixes bases: 1 billed, 1 list price.")
	assert.NotContains(t, table.String(), "\tTotal mixes bases")

	var doc bytes.Buffer
	require.NoError(t, RenderProjectedDiff(&doc, OutputJSON, diff, false))
	var parsed struct {
		Finfocus struct {
			BasisNote       string `json:"basisNote"`
			BeforeBasisNote string `json:"beforeBasisNote"`
		} `json:"finfocus"`
	}
	require.NoError(t, json.Unmarshal(doc.Bytes(), &parsed))
	assert.Equal(t, "Before total mixes bases: 1 billed, 1 list price.", parsed.Finfocus.BeforeBasisNote)
	assert.Empty(t, parsed.Finfocus.BasisNote)
}

func TestRenderProjectedDiff_DeleteKeepsItsBeforeSideBasis(t *testing.T) {
	t.Parallel()

	var doc bytes.Buffer
	require.NoError(t, RenderProjectedDiff(&doc, OutputJSON, billedDeleteAndListUpdate(t), false))
	var parsed struct {
		Finfocus struct {
			Resources []struct {
				ResourceID         string             `json:"resourceId"`
				Operation          string             `json:"operation"`
				Basis              string             `json:"basis"`
				BeforeBasis        string             `json:"beforeBasis"`
				BeforeBilledWindow *BilledWindow      `json:"beforeBilledWindow"`
				BeforeCommitments  []BilledCommitment `json:"beforeCommitments"`
				BilledWindow       *BilledWindow      `json:"billedWindow"`
				Commitments        []BilledCommitment `json:"commitments"`
			} `json:"resources"`
		} `json:"finfocus"`
	}
	require.NoError(t, json.Unmarshal(doc.Bytes(), &parsed))
	for _, resource := range parsed.Finfocus.Resources {
		if resource.Operation != DiffOperationDelete {
			assert.Empty(t, resource.BeforeBasis, "equal sides repeat nothing: %s", resource.ResourceID)
			continue
		}
		assert.Empty(t, resource.Basis, "the synthetic zero after side has no basis")
		assert.Nil(t, resource.BilledWindow)
		assert.Equal(t, basisBilled, resource.BeforeBasis)
		require.NotNil(t, resource.BeforeBilledWindow)
		assert.Equal(t, 2, resource.BeforeBilledWindow.Days)
		require.Len(t, resource.BeforeCommitments, 1)
		assert.Equal(t, "ri-1", resource.BeforeCommitments[0].ID)
	}
}

func TestRenderProjectedDiff_NoChangesPathPrintsBasisErrors(t *testing.T) {
	t.Parallel()

	diff := &DiffResult{
		IncludeStack: true, EmptyPlan: true,
		Summary: DiffSummary{StackComplete: true, StackTotal: 12, StackCurrency: "USD", StackResources: 1},
		BasisErrors: []ErrorDetail{{
			ResourceType: "aws:ec2/instance:Instance", ResourceID: "web",
			Error: errors.New("billed rate unavailable, kept list price: throttled"),
		}},
	}

	var table bytes.Buffer
	require.NoError(t, RenderProjectedDiff(&table, OutputTable, diff, false))
	assert.Contains(t, table.String(), "No changes. Projected monthly cost is zero.")
	assert.Contains(t, table.String(), "BILLED RATE NOTES")
	assert.Contains(t, table.String(), "throttled")
	assert.NotContains(t, table.String(), "ERRORS\n")
}

func TestSameBasisProvenance(t *testing.T) {
	t.Parallel()

	window := func(days int) *BilledWindow { return &BilledWindow{Days: days} }
	commitment := func(id string) []BilledCommitment { return []BilledCommitment{{ID: id}} }
	billed := func(w *BilledWindow, c []BilledCommitment) *CostResult {
		return &CostResult{ProjectedBasis: basisBilled, BilledWindow: w, Commitments: c}
	}

	tests := []struct {
		name          string
		before, after *CostResult
		want          bool
	}{
		{"identical billed provenance", billed(window(2), commitment("a")), billed(window(2), commitment("a")), true},
		{"both billed with different windows", billed(window(2), nil), billed(window(5), nil), false},
		{
			"both billed with different commitments",
			billed(window(2), commitment("a")), billed(window(2), commitment("b")), false,
		},
		{"billed before and list after", billed(window(2), nil), &CostResult{ProjectedBasis: basisList}, false},
		{"no after side", billed(window(2), nil), nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, sameBasisProvenance(tt.before, tt.after))
		})
	}
}
