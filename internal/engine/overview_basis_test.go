// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

func overviewBilledRow(urn, cloudID string, status ResourceStatus, sku, newSKU string) OverviewRow {
	row := OverviewRow{
		URN:        urn,
		Type:       "aws:ec2/instance:Instance",
		ResourceID: cloudID,
		Status:     status,
		Properties: map[string]any{"instanceType": sku},
	}
	if newSKU != "" {
		row.ProjectedProperties = map[string]any{"instanceType": newSKU}
		row.PropertyDiffs = []PropertyDiff{{Key: "tags.team", OldValue: "a", NewValue: "b"}}
	}
	return row
}

func TestEnrichOverviewRow_BilledBasis(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	prices := map[string]float64{"t3.micro": 10, "m5.large": 40}
	billedMonthly := 1.2 * 730 / 24
	dates := DateRange{Start: billedDay(13), End: billedNow()}
	newPlugin := func() *billedPlugin {
		return &billedPlugin{
			skuPricePlugin: newSKUPricePlugin(prices, nil),
			buckets: map[string][]proto.ActualCostPoint{
				"i-active": twoBilledDays(1.2, ""), "i-stable": twoBilledDays(1.2, ""),
				"i-resized": twoBilledDays(1.2, ""), "i-replaced": twoBilledDays(1.2, ""),
			},
		}
	}

	t.Run("matches the projected comparison", func(t *testing.T) {
		t.Parallel()
		eng := billedEngine(newPlugin(), config.ProjectedBasisBilled)
		rows := []OverviewRow{
			overviewBilledRow("active", "i-active", StatusActive, "t3.micro", ""),
			overviewBilledRow("stable", "i-stable", StatusUpdating, "t3.micro", "t3.micro"),
			overviewBilledRow("resized", "i-resized", StatusUpdating, "t3.micro", "m5.large"),
			overviewBilledRow("replaced", "i-replaced", StatusReplacing, "t3.micro", "t3.micro"),
			overviewBilledRow("new", "", StatusCreating, "t3.micro", ""),
		}
		for i := range rows {
			enrichOverviewRow(ctx, &rows[i], eng, dates)
		}

		for _, row := range rows[:2] {
			require.NotNil(t, row.ProjectedCost, row.URN)
			assert.Equal(t, basisBilled, row.ProjectedCost.Basis, row.URN)
			assert.InDelta(t, billedMonthly, row.ProjectedCost.MonthlyCost, 1e-9, row.URN)
			require.NotNil(t, row.ProjectedCost.BilledWindow, row.URN)
			assert.Nil(t, row.Error, row.URN)
		}
		delta, ok := CalculateRowDelta(rows[1], 14)
		require.True(t, ok)
		assert.InDelta(t, 0, delta, 1e-9, "a price-stable update shows no change")

		for _, row := range rows[2:] {
			require.NotNil(t, row.ProjectedCost, row.URN)
			assert.Equal(t, basisList, row.ProjectedCost.Basis, row.URN)
		}
		assert.InDelta(t, 40, rows[2].ProjectedCost.MonthlyCost, 1e-9)

		history := OverviewListCosts(rows)
		require.Len(t, history, len(rows))
		for _, cost := range history {
			assert.NotEqual(t, billedMonthly, cost.Monthly, "cost history records list prices: %s", cost.ResourceID)
		}
		assert.InDelta(t, 10, history[0].Monthly, 1e-9)
	})

	t.Run("list basis reads no bill", func(t *testing.T) {
		t.Parallel()
		plugin := newPlugin()
		eng := billedEngine(plugin, config.ProjectedBasisList)
		row := overviewBilledRow("active", "i-active", StatusActive, "t3.micro", "")
		enrichOverviewRow(ctx, &row, eng, dates)
		assert.Zero(t, plugin.billedWindowCalls())
		require.NotNil(t, row.ProjectedCost)
		assert.Equal(t, basisList, row.ProjectedCost.Basis)
		assert.InDelta(t, 10, row.ProjectedCost.MonthlyCost, 1e-9)
	})

	t.Run("a failed bill keeps list price and does not mark the row", func(t *testing.T) {
		t.Parallel()
		plugin := newPlugin()
		plugin.failActual = map[string]bool{"i-active": true}
		eng := billedEngine(plugin, config.ProjectedBasisBilled)
		row := overviewBilledRow("active", "i-active", StatusActive, "t3.micro", "")
		enrichOverviewRow(ctx, &row, eng, dates)
		require.NotNil(t, row.ProjectedCost)
		assert.Equal(t, basisList, row.ProjectedCost.Basis)
		assert.InDelta(t, 10, row.ProjectedCost.MonthlyCost, 1e-9)
		assert.Contains(t, row.BasisError, "kept list price")
		assert.Nil(t, row.ProjectedError)
		assert.False(t, row.ProjectedLookupFailed())
	})

	t.Run("a row with no list price takes the bill alone", func(t *testing.T) {
		t.Parallel()
		plugin := newPlugin()
		plugin.emptyUnknown = true
		eng := billedEngine(plugin, config.ProjectedBasisBilled)
		row := overviewBilledRow("active", "i-active", StatusActive, "unlisted", "")
		enrichOverviewRow(ctx, &row, eng, dates)
		require.NotNil(t, row.ProjectedCost)
		assert.Equal(t, basisBilled, row.ProjectedCost.Basis)
		assert.InDelta(t, billedMonthly, row.ProjectedCost.MonthlyCost, 1e-9)
		assert.Empty(t, row.BasisError)
		assert.Nil(t, row.ListProjectedCost())
		assert.Empty(t, OverviewListCosts([]OverviewRow{row}), "history skips a row no plugin list-priced")
	})

	t.Run("a fallback plugin's failure does not keep a priced row off its bill", func(t *testing.T) {
		t.Parallel()
		down := &billedPlugin{skuPricePlugin: newSKUPricePlugin(prices, map[string]bool{"active": true})}
		eng := New([]*pluginhost.Client{{Name: "a-down", API: down}, {Name: "billing", API: newPlugin()}}, nil).
			WithProjectedBasis(config.ProjectedBasisBilled)
		eng.clock = billedNow
		row := overviewBilledRow("active", "i-active", StatusActive, "t3.micro", "")
		enrichOverviewRow(ctx, &row, eng, dates)
		require.NotNil(t, row.ProjectedCost)
		assert.Equal(t, basisBilled, row.ProjectedCost.Basis)
		assert.InDelta(t, billedMonthly, row.ProjectedCost.MonthlyCost, 1e-9)
	})

	t.Run("a row with no list price and a failed bill stays unpriced and says why", func(t *testing.T) {
		t.Parallel()
		plugin := newPlugin()
		plugin.failActual = map[string]bool{"i-active": true}
		plugin.emptyUnknown = true
		eng := billedEngine(plugin, config.ProjectedBasisBilled)
		row := overviewBilledRow("active", "i-active", StatusActive, "unlisted", "")
		enrichOverviewRow(ctx, &row, eng, dates)
		if row.ProjectedCost != nil {
			assert.Equal(t, basisList, row.ProjectedCost.Basis)
			assert.Zero(t, row.ProjectedCost.MonthlyCost)
		}
		assert.Contains(t, row.BasisError, "billed rate unavailable")
	})
}

func TestComputeOverviewResult_NamesBasis(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	plugin := &billedPlugin{
		skuPricePlugin: newSKUPricePlugin(map[string]float64{"t3.micro": 10}, nil),
		buckets: map[string][]proto.ActualCostPoint{
			"i-billed": twoBilledDays(1.2, "ri-1"),
			"i-failed": twoBilledDays(1.2, ""),
		},
		failActual: map[string]bool{"i-failed": true},
	}
	eng := billedEngine(plugin, config.ProjectedBasisBilled)
	dates := DateRange{Start: billedDay(13), End: billedNow()}
	rows := []OverviewRow{
		overviewBilledRow("billed", "i-billed", StatusActive, "t3.micro", ""),
		overviewBilledRow("failed", "i-failed", StatusActive, "t3.micro", ""),
		overviewBilledRow("new", "", StatusCreating, "t3.micro", ""),
	}
	for i := range rows {
		enrichOverviewRow(ctx, &rows[i], eng, dates)
	}

	result := ComputeOverviewResult(rows, 14)
	byURN := map[string]OverviewRowResult{}
	for _, row := range result.Rows {
		byURN[row.URN] = row
	}
	assert.Equal(t, "billed · 2026-12-12 to 2026-12-13 (2 days)", byURN["billed"].BasisDisplay)
	assert.Equal(t, "Billed under commitment ri-1; the rate may change when it ends.", byURN["billed"].BasisNote)
	assert.Equal(t, basisList, byURN["failed"].BasisDisplay)
	assert.Equal(t, BilledRateUnavailableNote, byURN["failed"].BasisNote)
	assert.Equal(t, basisList, byURN["new"].BasisDisplay)
	assert.Empty(t, byURN["new"].BasisNote)
	assert.Contains(t, result.Summary.Display().Notes, "Total mixes bases: 1 billed, 2 list price.")
	assert.Contains(t, result.Summary.Display().Notes, "Billed rate unavailable for 1 resource; list price applies.")

	var table bytes.Buffer
	require.NoError(t, RenderOverviewAsTable(&table, result, StackContext{}))
	billedLine, listLine := "", ""
	for _, line := range strings.Split(table.String(), "\n") {
		switch {
		case strings.HasPrefix(line, "billed"):
			billedLine = line
		case strings.HasPrefix(line, "new"):
			listLine = line
		}
	}
	assert.Contains(t, billedLine, " billed")
	lines := strings.Split(table.String(), "\n")
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, "billed"):
			assert.Equal(t, "Billed under commitment ri-1; the rate may change when it ends.",
				strings.TrimSpace(lines[i+1]), "the commitment note sits under its row")
		case strings.HasPrefix(line, "failed"):
			assert.Equal(t, BilledRateUnavailableNote, strings.TrimSpace(lines[i+1]))
		}
	}
	assert.NotContains(t, listLine, " billed")

	statusColumn := strings.Index(lines[0], "STATUS")
	require.Positive(t, statusColumn)
	for _, line := range lines {
		for _, prefix := range []string{"billed", "failed", "new"} {
			if strings.HasPrefix(line, prefix) {
				assert.Positive(t, statusColumn, prefix)
				assert.Equal(t, byte(' '), line[statusColumn-1], "%s: STATUS stays aligned past a note", prefix)
				assert.NotEqual(t, byte(' '), line[statusColumn], "%s: STATUS stays aligned past a note", prefix)
			}
		}
	}
}

func TestOverviewTotals_UnavailableTotalsStillNameBilledFailures(t *testing.T) {
	t.Parallel()

	plugin := &billedPlugin{
		skuPricePlugin: newSKUPricePlugin(map[string]float64{"t3.micro": 10}, nil),
		buckets:        map[string][]proto.ActualCostPoint{"i-active": twoBilledDays(1.2, "")},
		failActual:     map[string]bool{"i-active": true},
	}
	plugin.emptyUnknown = true
	eng := billedEngine(plugin, config.ProjectedBasisBilled)
	row := overviewBilledRow("active", "i-active", StatusActive, "unlisted", "")
	enrichOverviewRow(context.Background(), &row, eng, DateRange{Start: billedDay(13), End: billedNow()})
	require.NotEmpty(t, row.BasisError)

	result := ComputeOverviewResult([]OverviewRow{row}, 14)
	display := result.Summary.Display()

	assert.Equal(t, overviewTotalUnavailable, display.Projected)
	assert.Contains(t, display.Notes, "Billed rate unavailable for 1 resource; list price applies.")
}

func TestApplyChangesToRows_RepricesBilledRowsThePreviewMakesIneligible(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	plugin := &billedPlugin{
		skuPricePlugin: newSKUPricePlugin(map[string]float64{"t3.micro": 10}, nil),
		buckets: map[string][]proto.ActualCostPoint{
			"i-kept": twoBilledDays(1.2, ""), "i-new": twoBilledDays(1.2, ""),
			"i-gone": twoBilledDays(1.2, ""), "i-edit": twoBilledDays(1.2, ""),
		},
	}
	eng := billedEngine(plugin, config.ProjectedBasisBilled)
	dates := DateRange{Start: billedDay(13), End: billedNow()}
	rows := []OverviewRow{
		overviewBilledRow("kept", "i-kept", StatusActive, "t3.micro", ""),
		overviewBilledRow("new", "i-new", StatusActive, "t3.micro", ""),
		overviewBilledRow("gone", "i-gone", StatusActive, "t3.micro", ""),
		overviewBilledRow("edit", "i-edit", StatusActive, "t3.micro", ""),
	}
	for i := range rows {
		enrichOverviewRow(ctx, &rows[i], eng, dates)
		require.Equal(t, basisBilled, rows[i].ProjectedCost.Basis, rows[i].URN)
	}
	billedMonthly := rows[0].ProjectedCost.MonthlyCost

	ApplyChangesToRows(rows, map[string]ResourceStatus{
		"kept": StatusActive, "new": StatusCreating, "gone": StatusDeleting, "edit": StatusUpdating,
	})

	for _, row := range []OverviewRow{rows[0], rows[3]} {
		assert.Equal(t, basisBilled, row.ProjectedCost.Basis, "%s keeps the bill: nothing reprices it", row.URN)
		assert.InDelta(t, billedMonthly, row.ProjectedCost.MonthlyCost, 1e-9, row.URN)
	}
	for _, row := range rows[1:3] {
		assert.Equal(t, basisList, row.ProjectedCost.Basis, row.URN)
		assert.InDelta(t, 10, row.ProjectedCost.MonthlyCost, 1e-9, row.URN)
		assert.Nil(t, row.ProjectedCost.BilledWindow, row.URN)
		assert.Empty(t, row.ProjectedCost.Commitments, row.URN)
	}
}

func TestApplyChangesToRows_PreviewOnBilledEdgeRows(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dates := DateRange{Start: billedDay(13), End: billedNow()}
	newPlugin := func() *billedPlugin {
		return &billedPlugin{
			skuPricePlugin: newSKUPricePlugin(map[string]float64{"t3.micro": 10}, nil),
			buckets:        map[string][]proto.ActualCostPoint{"i-1": twoBilledDays(1.2, "")},
		}
	}

	t.Run("a row no plugin list-priced loses its bill when the preview makes it ineligible", func(t *testing.T) {
		t.Parallel()
		plugin := newPlugin()
		plugin.emptyUnknown = true
		eng := billedEngine(plugin, config.ProjectedBasisBilled)
		rows := []OverviewRow{
			overviewBilledRow("create", "i-1", StatusActive, "unlisted", ""),
			overviewBilledRow("edit", "i-1", StatusActive, "unlisted", ""),
			overviewBilledRow("same", "i-1", StatusActive, "unlisted", ""),
		}
		for i := range rows {
			enrichOverviewRow(ctx, &rows[i], eng, dates)
			require.Equal(t, basisBilled, rows[i].ProjectedCost.Basis, rows[i].URN)
		}

		ApplyChangesToRows(rows, map[string]ResourceStatus{
			"create": StatusCreating, "edit": StatusUpdating, "same": StatusActive,
		})

		assert.Nil(t, rows[0].ProjectedCost, "a created row has no price to restore")
		assert.Nil(t, rows[1].ProjectedCost, "an update needs two list prices to take the bill")
		require.NotNil(t, rows[2].ProjectedCost)
		assert.Equal(t, basisBilled, rows[2].ProjectedCost.Basis)
	})

	t.Run("a billed update that becomes a replacement drops both billed amounts", func(t *testing.T) {
		t.Parallel()
		eng := billedEngine(newPlugin(), config.ProjectedBasisBilled)
		row := overviewBilledRow("web", "i-1", StatusUpdating, "t3.micro", "t3.micro")
		enrichOverviewRow(ctx, &row, eng, dates)
		require.Equal(t, basisBilled, row.ProjectedCost.Basis)
		require.NotNil(t, row.BaselineProjectedCost)
		require.Equal(t, basisBilled, row.BaselineProjectedCost.Basis)
		rows := []OverviewRow{row}

		ApplyChangesToRows(rows, map[string]ResourceStatus{"web": StatusReplacing})

		require.NotNil(t, rows[0].ProjectedCost)
		assert.Equal(t, basisList, rows[0].ProjectedCost.Basis)
		assert.InDelta(t, 10, rows[0].ProjectedCost.MonthlyCost, 1e-9)
		require.NotNil(t, rows[0].BaselineProjectedCost)
		assert.Equal(t, basisList, rows[0].BaselineProjectedCost.Basis)
		assert.Nil(t, rows[0].BaselineProjectedCost.BilledWindow)
	})

	t.Run("an imported row keeps its bill when the import time falls inside the window", func(t *testing.T) {
		t.Parallel()
		eng := billedEngine(newPlugin(), config.ProjectedBasisBilled)
		row := overviewBilledRow("web", "i-1", StatusActive, "t3.micro", "")
		imported := billedDay(2).Add(10 * time.Hour)
		row.CreatedAt = &imported
		row.External = true
		enrichOverviewRow(ctx, &row, eng, dates)
		require.NotNil(t, row.ProjectedCost)
		assert.Equal(t, basisBilled, row.ProjectedCost.Basis)
	})
}

func TestRenderOverviewAsTable_NoteDoesNotShiftLaterColumns(t *testing.T) {
	t.Parallel()

	row := func(name, resourceType, note string) OverviewRowResult {
		return OverviewRowResult{
			URN: name, ResourceDisplay: name, Type: resourceType, StatusDisplay: "active",
			ActualDisplay: "$1.00", ProjectedDisplay: "$2.00", DeltaDisplay: "-", DriftDisplay: "-",
			RecsDisplay: "-", Warnings: nil, BasisNote: note,
		}
	}
	result := OverviewResult{Rows: []OverviewRowResult{
		row("a", "aws:ec2/instance:Instance", "Billed under commitment ri-1."),
		row("b", "aws:s3/bucket:Bucket", BilledRateUnavailableNote),
		row("c", "aws:ec2/instance:Instance", ""),
	}}

	var table bytes.Buffer
	require.NoError(t, RenderOverviewAsTable(&table, result, StackContext{}))

	lines := strings.Split(table.String(), "\n")
	statusColumn := strings.Index(lines[0], "STATUS")
	require.Positive(t, statusColumn)
	rows := 0
	for _, line := range lines[2:] {
		if len(line) < 2 || line[0] < 'a' || line[0] > 'c' || line[1] != ' ' {
			continue
		}
		rows++
		assert.Equal(t, "active", line[statusColumn:statusColumn+len("active")], line)
	}
	assert.Equal(t, 3, rows)
	assert.Contains(t, table.String(), "\n  Billed under commitment ri-1.\n")
	assert.Contains(t, table.String(), "\n  "+BilledRateUnavailableNote+"\n")
}
