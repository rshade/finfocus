// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/pluginhost"
)

func settledRun(t *testing.T, plugin *settledBillPlugin, batch, billedOnly bool) *CostResultWithErrors {
	t.Helper()
	from, to, _ := issueActualWindow()
	got, err := engineAt(plugin, batch, issueNow()).
		GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
			Resources:  []ResourceDescriptor{settledLiveResource("i-mark", from.Add(-time.Hour))},
			From:       from,
			To:         to,
			BilledOnly: billedOnly,
		})
	require.NoError(t, err)
	require.Len(t, plugin.recordedEnds(), 1, "every plugin is asked once")
	assert.True(t, plugin.recordedEnds()[0].Equal(to), "and for the whole window")
	return got
}

// risingPrice is $1 a day through the cutoff and $20 a day after it.
func risingPrice(from, to time.Time) float64 {
	_, _, cutoff := issueActualWindow()
	settled := earlierTime(to, cutoff)
	if settled.Before(from) {
		settled = from
	}
	return settled.Sub(from).Hours()/24 + 20*to.Sub(settled).Hours()/24
}

func TestActualCost_OnlyAMarkedBillIsSettled(t *testing.T) {
	t.Parallel()

	from, to, _ := issueActualWindow()
	tests := map[string]struct {
		provenance pbc.CostProvenance
		unmarked   bool
		oneTotal   bool
		total      float64
		billed     float64
		billedTo   string
		calculated bool
		note       string
	}{
		"a bill is cut at the settled day and continued at its rate": {
			total: 11 * to.Sub(from).Hours() / (11 * 24), billed: 11, billedTo: "2026-12-14", calculated: true,
			note: "Billed through 2026-12-14; the rest is calculated, not a bill.",
		},
		"a bill sent as one total is kept whole": {
			oneTotal: true,
			total:    risingPrice(from, to), note: noteStillPosting,
		},
		"an unmarked cost is the plugin's own figure": {
			unmarked: true,
			total:    risingPrice(from, to),
			note: "The plugin did not mark this as a bill or an estimate; " +
				"if it is a bill, costs after 2026-12-14 may still be posting",
		},
		"an unmarked total is the plugin's own figure": {
			unmarked: true, oneTotal: true,
			total: risingPrice(from, to), note: "did not mark this as a bill or an estimate",
		},
		"an estimate is the plugin's own figure": {
			provenance: pbc.CostProvenance_COST_PROVENANCE_ESTIMATED,
			total:      risingPrice(from, to), note: notePluginEstimate,
		},
	}
	for name, tt := range tests {
		for mode, batch := range map[string]bool{"unary": false, "batch": true} {
			t.Run(name+"/"+mode, func(t *testing.T) {
				t.Parallel()
				plugin := &settledBillPlugin{
					price: risingPrice, provenance: tt.provenance,
					unmarked: tt.unmarked, oneTotal: tt.oneTotal,
				}
				got := settledRun(t, plugin, batch, false)
				require.Len(t, got.Results, 1)
				row := got.Results[0]
				assert.InDelta(t, tt.total, row.TotalCost, 1e-6)
				assert.InDelta(t, tt.billed, row.BilledCost, 1e-6)
				assert.Equal(t, tt.billedTo, row.BilledThrough)
				assert.Equal(t, tt.calculated, row.CalculatedCost != 0)
				assert.Contains(t, row.Notes, tt.note)
			})
		}
	}
}

func TestActualCost_BilledBasisNeedsAMarkedBill(t *testing.T) {
	t.Parallel()

	for _, batch := range []bool{false, true} {
		unmarked := settledRun(t, &settledBillPlugin{fixed: 4, unmarked: true}, batch, true)
		assert.Empty(t, unmarked.Results)
		assert.Equal(t,
			[]string{"Warning: --basis billed leaves out 1 resource: aws-ce does not mark its cost as billed."},
			BilledBasisWarnings(unmarked.Errors))

		billed := settledRun(t, &settledBillPlugin{fixed: 4}, batch, true)
		require.Len(t, billed.Results, 1)
		assert.InDelta(t, 4, billed.Results[0].BilledCost, 1e-9)
		assert.Empty(t, BilledBasisWarnings(billed.Errors))
	}
}

// One billed day is enough to rank a response as a bill, not to call the
// estimated days in it billed.
func TestIsSettledBill_ReadsEveryDayBeforeTheCutoff(t *testing.T) {
	t.Parallel()

	cutoff := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	day := func(offset int, billed bool) DailyObservation {
		return DailyObservation{Timestamp: cutoff.AddDate(0, 0, offset), Cost: 1, Billed: billed, Estimated: !billed}
	}
	tests := map[string]struct {
		days []DailyObservation
		want bool
	}{
		"all billed":                          {days: []DailyObservation{day(-2, true), day(-1, true)}, want: true},
		"today is estimated":                  {days: []DailyObservation{day(-1, true), day(1, false)}, want: true},
		"a settled day is estimated":          {days: []DailyObservation{day(-2, true), day(-1, false)}},
		"one total":                           {want: true},
		"nothing settled, all billed":         {days: []DailyObservation{day(0, true), day(1, true)}, want: true},
		"nothing settled, today is estimated": {days: []DailyObservation{day(0, true), day(1, false)}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			result := &CostResult{Provenance: CostProvenanceBilled, DailyObservations: tt.days}
			assert.Equal(t, tt.want, isSettledBill(result, cutoff))
		})
	}
}

// The list price of a usage-priced resource is $0. It must not replace a bill.
func TestActualCost_AZeroEstimateDoesNotReplaceAPostingBill(t *testing.T) {
	t.Parallel()

	_, to, cutoff := issueActualWindow()
	for _, batch := range []bool{false, true} {
		plugin := &settledBillPlugin{fixed: 5, freeList: true}
		got, err := engineAt(plugin, batch, issueNow()).
			GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
				Resources: []ResourceDescriptor{settledLiveResource("bucket", cutoff.Add(time.Hour))},
				From:      cutoff.AddDate(0, 0, -5),
				To:        to,
			})
		require.NoError(t, err)
		require.Len(t, got.Results, 1)
		assert.InDelta(t, 5, got.Results[0].TotalCost, 1e-9)
		assert.Contains(t, got.Results[0].Notes, noteStillPosting)
	}
}

// A settled $0 has no rate to continue, and the days after the cutoff are not
// part of the total, so they must not show up in its daily series.
func TestApplyActualSettlement_ZeroSettledBillKeepsPostingDaysOut(t *testing.T) {
	t.Parallel()

	from, to, cutoff := issueActualWindow()
	result := &CostResult{Provenance: CostProvenanceBilled, TotalCost: 12}
	for day := from; day.Before(to); day = day.AddDate(0, 0, 1) {
		cost := 0.0
		if day.Equal(cutoff) {
			cost = 12
		}
		result.DailyObservations = append(result.DailyObservations,
			DailyObservation{Timestamp: day, Cost: cost, Billed: true})
	}
	request := ActualCostRequest{From: from, To: to, SettledCutoff: cutoff}

	applyActualSettlement(result, settledLiveResource("i-zero", from), request, from, to)

	assert.Zero(t, result.TotalCost)
	require.NotEmpty(t, result.DailyCosts)
	for _, cost := range result.DailyCosts {
		assert.Zero(t, cost)
	}
}

func TestApplyActualSettlement_BreakdownIsCutWithTheTotal(t *testing.T) {
	t.Parallel()

	from, to, cutoff := issueActualWindow()
	result := &CostResult{
		Provenance: CostProvenanceBilled, TotalCost: 120,
		Breakdown: map[string]float64{"compute": 90, "storage": 30},
		DailyObservations: []DailyObservation{
			{Timestamp: from, Cost: 80, Billed: true, Source: "compute"},
			{Timestamp: from.AddDate(0, 0, 1), Cost: 20, Billed: true, Source: "storage"},
			{Timestamp: cutoff, Cost: 10, Billed: true, Source: "compute"},
			{Timestamp: cutoff, Cost: 10, Billed: true, Source: "storage"},
		},
	}
	request := ActualCostRequest{From: from, To: to, SettledCutoff: cutoff, BilledOnly: true}

	applyActualSettlement(result, settledLiveResource("i-split", from), request, from, to)

	assert.InDelta(t, 100, result.TotalCost, 1e-9)
	assert.Equal(t, map[string]float64{"compute": 80, "storage": 20}, result.Breakdown)
}

// fallback: false stops the search on a plugin failure. An estimate the billed
// basis leaves out is an answer, not a failure, so the next plugin's bill is used.
func TestActualCost_BilledBasisLooksPastAnEstimateWithoutFallback(t *testing.T) {
	t.Parallel()

	estimate := makeNonBatchClient("aws-public", &provenancePlugin{
		total: 14.10, provenance: pbc.CostProvenance_COST_PROVENANCE_ESTIMATED,
	})
	bill := makeNonBatchClient("cloudzero", &provenancePlugin{
		total: 19.56, provenance: pbc.CostProvenance_COST_PROVENANCE_BILLED,
	})
	eng := New([]*pluginhost.Client{estimate, bill}, nil).WithRouter(&mockRouter{
		selectPluginsFunc: func(context.Context, ResourceDescriptor, string) []PluginMatch {
			return []PluginMatch{
				{Client: estimate, Priority: 30, Fallback: false},
				{Client: bill, Priority: 10, Fallback: true},
			}
		},
	})
	from, to := provenanceWindow()
	got, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
		Resources:  []ResourceDescriptor{{Type: "aws:ec2/instance:Instance", ID: "i-pri", Provider: "aws"}},
		From:       from,
		To:         to,
		BilledOnly: true,
	})
	require.NoError(t, err)
	require.Len(t, got.Results, 1)
	assert.Equal(t, "cloudzero", got.Results[0].Adapter)
	assert.InDelta(t, 19.56, got.Results[0].TotalCost, 1e-9)
	assert.Empty(t, got.Errors)
}
