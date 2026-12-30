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

// TestReferencedChangePricesUnchangedRow covers a row the preview leaves
// unchanged while it changes a resource the row references. skuPricePlugin
// prices by instanceType, so the tags carry that key directly. A preview loaded
// up front and one run on demand must agree.
func TestReferencedChangePricesUnchangedRow(t *testing.T) {
	t.Parallel()
	const billed = 1.2 * 730 / 24
	ctx := context.Background()
	dates := DateRange{Start: billedDay(13), End: billedNow()}
	tags := func(sku string) map[string]any { return map[string]any{"instanceType": sku} }
	for name, tc := range map[string]struct {
		basis      config.ProjectedBasis
		before     string
		after      string
		projected  float64
		wantBasis  string
		moved      bool
		freshCalls int
	}{
		"price moves":            {config.ProjectedBasisList, "t3.micro", "m5.large", 40, basisList, true, 2},
		"price moves, billed":    {config.ProjectedBasisBilled, "t3.micro", "m5.large", 40, basisList, true, 2},
		"price holds":            {config.ProjectedBasisList, "t3.micro", "t3a.micro", 10, basisList, false, 2},
		"price holds, billed":    {config.ProjectedBasisBilled, "t3.micro", "t3a.micro", billed, basisBilled, false, 2},
		"nothing changes":        {config.ProjectedBasisList, "t3.micro", "t3.micro", 10, basisList, false, 1},
		"nothing changes,billed": {config.ProjectedBasisBilled, "t3.micro", "t3.micro", billed, basisBilled, false, 1},
	} {
		newEngine := func() (*Engine, *billedPlugin) {
			plugin := &billedPlugin{
				skuPricePlugin: newSKUPricePlugin(
					map[string]float64{"t3.micro": 10, "t3a.micro": 10, "m5.large": 40}, nil),
				buckets: map[string][]proto.ActualCostPoint{"i-1": twoBilledDays(1.2, "")},
			}
			return billedEngine(plugin, tc.basis), plugin
		}
		row := overviewBilledRow("group", "i-1", StatusActive, "", "")
		row.RefTags, row.BaselineRefTags = tags(tc.after), tags(tc.before)

		freshEngine, freshPlugin := newEngine()
		fresh := []OverviewRow{row}
		enrichOverviewRow(ctx, &fresh[0], freshEngine, dates)
		assert.Equal(t, tc.freshCalls, freshPlugin.callsFor("group"), "%s: price requests", name)

		laterEngine, _ := newEngine()
		later := []OverviewRow{row}
		later[0].RefTags = tags(tc.before)
		enrichOverviewRow(ctx, &later[0], laterEngine, dates)
		later[0].RefTags = tags(tc.after)
		RepricePreviewChanges(ctx, later, laterEngine, dates)

		for path, rows := range map[string][]OverviewRow{"loaded": fresh, "on demand": later} {
			label := name + ", " + path
			require.NotNil(t, rows[0].ProjectedCost, label)
			assert.InDelta(t, tc.projected, rows[0].ProjectedCost.MonthlyCost, 1e-9, label)
			assert.Equal(t, tc.wantBasis, rows[0].ProjectedCost.Basis, label)
			assert.Equal(t, tc.moved, rows[0].PriceMovedByReference(), label)
			total, _ := CalculateProjectedDelta(rows, 14)
			if !tc.moved {
				assert.Zero(t, total, "%s: drift is not a planned change", label)
				continue
			}
			delta, ok := CalculateRowDelta(rows[0], 14)
			require.True(t, ok, label)
			assert.InDelta(t, 30, delta, 1e-9, label)
			assert.InDelta(t, 30, total, 1e-9, label)
		}
	}
}

// The spend so far is compared with the price it was billed at, so a planned
// change to a referenced resource is not reported as drift.
func TestReferencedChangeIsNotDrift(t *testing.T) {
	t.Parallel()
	dates := DateRange{Start: billedDay(1), End: billedNow()}
	elapsed := dates.End.Sub(dates.Start).Hours() / hoursPerDay
	month := float64(daysInCurrentMonth(dates.End))
	row := OverviewRow{
		Status:                StatusActive,
		ActualCost:            &ActualCostData{MTDCost: 10 * elapsed / month, Currency: "USD"},
		ProjectedCost:         &ProjectedCostData{MonthlyCost: 40, Currency: "USD"},
		BaselineProjectedCost: &ProjectedCostData{MonthlyCost: 10, Currency: "USD"},
	}
	enrichCostDrift(&row, dates)
	assert.False(t, row.CostDrift != nil && row.CostDrift.IsWarning, "spend matches the current price")

	row.CostDrift, row.BaselineProjectedCost = nil, nil
	enrichCostDrift(&row, dates)
	require.NotNil(t, row.CostDrift, "control: without a planned change the same gap is drift")
	assert.True(t, row.CostDrift.IsWarning)
}

func TestReferencedChangeWithoutBothPrices(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dates := DateRange{Start: billedDay(13), End: billedNow()}
	for name, skus := range map[string][2]string{
		"no current price": {"unpriced", "m5.large"}, "no new price": {"m5.large", "unpriced"},
	} {
		plugin := newSKUPricePlugin(map[string]float64{"m5.large": 40}, nil)
		plugin.emptyUnknown = true
		eng := New([]*pluginhost.Client{{Name: "pricing", API: plugin}}, nil)
		row := overviewBilledRow("group", "", StatusActive, "", "")
		row.BaselineRefTags = map[string]any{"instanceType": skus[0]}
		row.RefTags = map[string]any{"instanceType": skus[1]}
		enrichOverviewRow(ctx, &row, eng, dates)
		assert.False(t, row.PriceMovedByReference(), name)
		assert.Nil(t, row.BaselineProjectedCost, name)
		_, ok := CalculateRowDelta(row, 14)
		assert.False(t, ok, name)
	}
}

// An update can list no input change of its own while a resource it references
// changes its price.
func TestReferencedChangeOnUpdateWithoutPropertyDiffs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dates := DateRange{Start: billedDay(13), End: billedNow()}
	for name, tc := range map[string]struct {
		after string
		delta float64
		ok    bool
	}{
		"reference changes":   {"m5.large", 30, true},
		"reference unchanged": {"t3.micro", 0, false},
		"new price missing":   {"unpriced", 0, false},
	} {
		plugin := newSKUPricePlugin(map[string]float64{"t3.micro": 10, "m5.large": 40}, nil)
		plugin.emptyUnknown = true
		eng := New([]*pluginhost.Client{{Name: "pricing", API: plugin}}, nil)
		row := overviewBilledRow("group", "", StatusUpdating, "", "")
		row.BaselineRefTags = map[string]any{"instanceType": "t3.micro"}
		row.RefTags = map[string]any{"instanceType": tc.after}
		enrichOverviewRow(ctx, &row, eng, dates)
		delta, ok := CalculateRowDelta(row, 14)
		assert.Equal(t, tc.ok, ok, name)
		assert.InDelta(t, tc.delta, delta, 1e-9, name)
		total, _ := CalculateProjectedDelta([]OverviewRow{row}, 14)
		assert.InDelta(t, tc.delta, total, 1e-9, name)
	}
}

// A row's spend is compared only with a price it was charged at. When that
// price is not known, a planned change must not be reported as drift.
func TestReferencedChangeDriftNeedsCurrentPrice(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dates := DateRange{Start: billedDay(1), End: billedNow()}
	for name, tc := range map[string]struct {
		basis     config.ProjectedBasis
		before    string
		wantDrift bool
	}{
		"list, current price known":   {config.ProjectedBasisList, "t3.micro", true},
		"list, current price missing": {config.ProjectedBasisList, "unpriced", false},
		"billed, discounted":          {config.ProjectedBasisBilled, "t3.micro", false},
	} {
		plugin := &billedPlugin{
			skuPricePlugin: newSKUPricePlugin(map[string]float64{"t3.micro": 100, "m5.large": 400}, nil),
			buckets:        map[string][]proto.ActualCostPoint{"i-1": twoBilledDays(1.2, "")},
		}
		plugin.emptyUnknown = true
		row := overviewBilledRow("group", "i-1", StatusActive, "", "")
		row.BaselineRefTags = map[string]any{"instanceType": tc.before}
		row.RefTags = map[string]any{"instanceType": "m5.large"}
		enrichOverviewRow(ctx, &row, billedEngine(plugin, tc.basis), dates)
		require.NotNil(t, row.ActualCost, name)
		assert.Equal(t, tc.wantDrift, row.CostDrift != nil, name)
	}
}
