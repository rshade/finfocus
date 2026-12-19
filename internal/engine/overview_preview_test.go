// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

// previewRow is a deployed t3.micro instance priced the way a state-only
// overview prices it, then turned into status by a preview that sets the
// instance type to newSKU.
func previewRow(
	ctx context.Context,
	t *testing.T,
	eng *Engine,
	urn, cloudID string,
	status ResourceStatus,
	newSKU string,
	dates DateRange,
) OverviewRow {
	t.Helper()
	row := overviewBilledRow(urn, cloudID, StatusActive, "t3.micro", "")
	enrichOverviewRow(ctx, &row, eng, dates)
	require.NotNil(t, row.ProjectedCost, urn)
	rows := []OverviewRow{row}
	ApplyChangesToRows(rows, map[string]ResourceStatus{urn: status})
	ApplyProjectedPropertiesToRows(rows, map[string]map[string]any{urn: {"instanceType": newSKU}})
	ApplyPropertyDiffsToRows(rows, map[string][]PropertyDiff{
		urn: {{Key: "instanceType", OldValue: "t3.micro", NewValue: newSKU}},
	})
	return rows[0]
}

func TestRepricePreviewChanges(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	prices := map[string]float64{"t3.micro": 10, "m5.large": 40}
	dates := DateRange{Start: billedDay(13), End: billedNow()}
	listEngine := func(plugin *skuPricePlugin) *Engine {
		return New([]*pluginhost.Client{{Name: "pricing", API: plugin}}, nil)
	}

	t.Run("an update and a replacement are priced from their projected properties", func(t *testing.T) {
		t.Parallel()
		eng := listEngine(newSKUPricePlugin(prices, nil))
		recs := []Recommendation{{ResourceID: "resized", Description: "kept"}}
		rows := []OverviewRow{
			previewRow(ctx, t, eng, "resized", "", StatusUpdating, "m5.large", dates),
			previewRow(ctx, t, eng, "replaced", "", StatusReplacing, "m5.large", dates),
			previewRow(ctx, t, eng, "same", "", StatusActive, "m5.large", dates),
		}
		rows[0].Recommendations = recs
		rows[0].ActualCost = &ActualCostData{MTDCost: 3, Currency: "USD", Period: dates}
		stale := 99.0
		rows[0].ComputedDelta = &stale
		rows[1].ProjectedPricingFailed = true

		repriced := RepricePreviewChanges(ctx, rows, eng, dates)

		assert.Equal(t, []int{0, 1}, repriced)
		for _, row := range rows[:2] {
			require.NotNil(t, row.ProjectedCost, row.URN)
			assert.InDelta(t, 40, row.ProjectedCost.MonthlyCost, 1e-9, row.URN)
			require.NotNil(t, row.BaselineProjectedCost, row.URN)
			assert.InDelta(t, 10, row.BaselineProjectedCost.MonthlyCost, 1e-9, row.URN)
			delta, ok := CalculateRowDelta(row, 14)
			require.True(t, ok, row.URN)
			assert.InDelta(t, 30, delta, 1e-9, row.URN)
		}
		assert.Nil(t, rows[0].ComputedDelta, "the delta is computed again from the new prices")
		assert.False(t, rows[1].ProjectedPricingFailed, "a deployed pricing failure does not outlive the reprice")
		assert.Equal(t, recs, rows[0].Recommendations)
		require.NotNil(t, rows[0].ActualCost)
		assert.InDelta(t, 3, rows[0].ActualCost.MTDCost, 1e-9)
		assert.InDelta(t, 10, rows[2].ProjectedCost.MonthlyCost, 1e-9, "an unchanged row is not repriced")
	})

	t.Run("a replacement that keeps the instance type has no cost change", func(t *testing.T) {
		t.Parallel()
		eng := listEngine(newSKUPricePlugin(prices, nil))
		rows := []OverviewRow{previewRow(ctx, t, eng, "ami", "", StatusReplacing, "t3.micro", dates)}
		rows[0].PropertyDiffs = []PropertyDiff{{Key: "ami", OldValue: "ami-1", NewValue: "ami-2"}}
		rows[0].ActualCost = &ActualCostData{MTDCost: 9, Currency: "USD", Period: dates}

		RepricePreviewChanges(ctx, rows, eng, dates)

		delta, ok := CalculateRowDelta(rows[0], 14)
		require.True(t, ok)
		assert.InDelta(t, 0, delta, 1e-9, "no drift fallback once the baseline is priced")
	})

	t.Run("a failed price leaves the row unpriced with no delta", func(t *testing.T) {
		t.Parallel()
		plugin := newSKUPricePlugin(prices, map[string]bool{})
		eng := listEngine(plugin)
		rows := []OverviewRow{previewRow(ctx, t, eng, "down", "", StatusUpdating, "m5.large", dates)}
		stale := 5.0
		rows[0].ComputedDelta = &stale
		plugin.mu.Lock()
		plugin.fail["down"] = true
		plugin.mu.Unlock()

		RepricePreviewChanges(ctx, rows, eng, dates)

		row := rows[0]
		assert.Nil(t, row.ProjectedCost, "the deployed price is not kept as the after price")
		assert.Nil(t, row.BaselineProjectedCost)
		assert.True(t, row.ProjectedLookupFailed() || row.ProjectedPricingFailed)
		assert.False(t, row.CountsProjected())
		assert.Nil(t, row.ComputedDelta)
		PopulateComputedDeltas(rows, 14)
		assert.Nil(t, rows[0].ComputedDelta)
	})

	t.Run("billed rows that a preview changes apply the billed rule to the new prices", func(t *testing.T) {
		t.Parallel()
		plugin := &billedPlugin{
			skuPricePlugin: newSKUPricePlugin(prices, nil),
			buckets: map[string][]proto.ActualCostPoint{
				"i-replaced": twoBilledDays(1.2, ""), "i-resized": twoBilledDays(1.2, ""),
				"i-stable": twoBilledDays(1.2, ""),
			},
		}
		eng := billedEngine(plugin, config.ProjectedBasisBilled)
		rows := []OverviewRow{
			previewRow(ctx, t, eng, "replaced", "i-replaced", StatusReplacing, "m5.large", dates),
			previewRow(ctx, t, eng, "resized", "i-resized", StatusUpdating, "m5.large", dates),
			previewRow(ctx, t, eng, "stable", "i-stable", StatusUpdating, "t3.micro", dates),
		}
		require.Equal(t, basisList, rows[0].ProjectedCost.Basis, "a replacement drops the bill")
		require.Equal(t, basisBilled, rows[1].ProjectedCost.Basis, "nothing has priced the resize yet")

		RepricePreviewChanges(ctx, rows, eng, dates)

		for _, row := range rows[:2] {
			require.NotNil(t, row.ProjectedCost, row.URN)
			assert.Equal(t, basisList, row.ProjectedCost.Basis, row.URN)
			assert.InDelta(t, 40, row.ProjectedCost.MonthlyCost, 1e-9, row.URN)
			require.NotNil(t, row.BaselineProjectedCost, row.URN)
			assert.InDelta(t, 10, row.BaselineProjectedCost.MonthlyCost, 1e-9, row.URN)
			assert.Nil(t, row.ListProjectedCost().BilledWindow, row.URN)
		}
		stable := rows[2]
		require.NotNil(t, stable.ProjectedCost)
		assert.Equal(t, basisBilled, stable.ProjectedCost.Basis, "an update whose list price holds keeps the bill")
		delta, ok := CalculateRowDelta(stable, 14)
		require.True(t, ok)
		assert.InDelta(t, 0, delta, 1e-9)
	})
}

// An AWS update priced from the preview's config region while the deployed
// side has none keeps no delta after the reprice (#2405), including one left
// over from the deployed pricing.
func TestRepricePreviewChanges_RegionUnestablishedKeepsNoDelta(t *testing.T) {
	t.Setenv("AWS_REGION", "us-east-1")
	t.Setenv("AWS_DEFAULT_REGION", "")

	ctx := context.Background()
	dates := DateRange{Start: billedDay(13), End: billedNow()}
	eng := New([]*pluginhost.Client{{
		Name: "pricing",
		API:  newSKUPricePlugin(map[string]float64{"t3.micro": 10, "m5.large": 40}, nil),
	}}, nil)
	rows := []OverviewRow{previewRow(ctx, t, eng, "web", "", StatusUpdating, "m5.large", dates)}
	rows[0].ProjectedProperties[proto.ProviderRegionProperty] = "eu-west-1"
	stale := 12.0
	rows[0].ComputedDelta = &stale

	RepricePreviewChanges(ctx, rows, eng, dates)
	PopulateComputedDeltas(rows, 14)

	require.NotNil(t, rows[0].ProjectedCost)
	assert.Nil(t, rows[0].ComputedDelta)
}
