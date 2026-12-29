// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

func billedNow() time.Time { return time.Date(2026, 12, 16, 15, 30, 0, 0, time.UTC) }

// billedDay is a day before the settled cutoff of billedNow.
func billedDay(daysBefore int) time.Time {
	return time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -daysBefore)
}

func TestBilledRateFromObservations(t *testing.T) {
	t.Parallel()

	from, today := billedWindowFor(billedNow())
	require.Equal(t, time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), from)
	require.Equal(t, billedDay(0), today)

	tests := []struct {
		name        string
		obs         []DailyObservation
		ok          bool
		monthly     float64
		days        int
		commitments []string
	}{
		{
			name: "two complete days scale to a 730-hour month",
			obs: []DailyObservation{
				{Timestamp: billedDay(2), Cost: 2, Currency: "USD", Billed: true},
				{Timestamp: billedDay(1), Cost: 4, Currency: "USD", Billed: true},
			},
			ok: true, monthly: 3.0 * 730 / 24, days: 2,
		},
		{
			name: "today and estimated days do not count",
			obs: []DailyObservation{
				{Timestamp: billedDay(2), Cost: 2, Billed: true},
				{Timestamp: billedDay(1), Cost: 99, Estimated: true},
				{Timestamp: billedDay(0), Cost: 99, Billed: true},
			},
			ok: false,
		},
		{
			name: "a day the plugin did not mark is not a billed day",
			obs: []DailyObservation{
				{Timestamp: billedDay(3), Cost: 2},
				{Timestamp: billedDay(2), Cost: 2},
				{Timestamp: billedDay(1), Cost: 4, Billed: true},
			},
			ok: false,
		},
		{
			name: "buckets on one day add up",
			obs: []DailyObservation{
				{Timestamp: billedDay(3), Cost: 1, CommitmentIDs: []string{"sp-1"}, Billed: true},
				{
					Timestamp:     billedDay(3).Add(time.Hour),
					Cost:          1,
					CommitmentIDs: []string{"sp-1", "ri-2"},
					Billed:        true,
				},
				{Timestamp: billedDay(2), Cost: 4, Billed: true},
			},
			ok: true, monthly: 3.0 * 730 / 24, days: 2, commitments: []string{"ri-2", "sp-1"},
		},
		{
			name: "days before the window do not count",
			obs: []DailyObservation{
				{Timestamp: billedDay(billedWindowDays + 1), Cost: 5, Billed: true},
				{Timestamp: billedDay(1), Cost: 5, Billed: true},
			},
			ok: false,
		},
		{
			name: "mixed currencies keep list price",
			obs: []DailyObservation{
				{Timestamp: billedDay(2), Cost: 2, Currency: "USD", Billed: true},
				{Timestamp: billedDay(1), Cost: 2, Currency: "EUR", Billed: true},
			},
			ok: false,
		},
		{
			name: "a date with an estimated bucket is incomplete in full",
			obs: []DailyObservation{
				{Timestamp: billedDay(4), Cost: 1, Billed: true},
				{Timestamp: billedDay(4).Add(time.Hour), Cost: 50, Estimated: true},
				{Timestamp: billedDay(3), Cost: 4, Billed: true},
				{Timestamp: billedDay(2), Cost: 4, Billed: true},
			},
			ok: true, monthly: 4.0 * 730 / 24, days: 2,
		},
		{
			name: "one complete date beside an incomplete one is not enough",
			obs: []DailyObservation{
				{Timestamp: billedDay(2), Cost: 1, Billed: true},
				{Timestamp: billedDay(2).Add(time.Hour), Cost: 1, Estimated: true},
				{Timestamp: billedDay(1), Cost: 4, Billed: true},
			},
			ok: false,
		},
		{
			name: "a billed zero is a bill",
			obs: []DailyObservation{
				{Timestamp: billedDay(2), Cost: 0, Billed: true},
				{Timestamp: billedDay(1), Cost: 0, Billed: true},
			},
			ok: true, monthly: 0, days: 2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rate, ok := billedRateFromObservations(tt.obs, from, today)
			require.Equal(t, tt.ok, ok)
			if !tt.ok {
				return
			}
			assert.InDelta(t, tt.monthly, rate.monthly, 1e-9)
			assert.Equal(t, tt.days, rate.window.Days)
			assert.Equal(t, "USD", rate.currency)
			assert.Equal(t, tt.commitments, rate.commitmentIDs)
		})
	}
}

func replacementOf(resource ResourceDescriptor) ResourceDescriptor {
	resource.Replacement = true
	return resource
}

func TestDiffBilledSide(t *testing.T) {
	t.Parallel()

	priced := func(monthly float64) *CostResult { return &CostResult{Monthly: monthly, Currency: "USD"} }
	withIDs := func(op, forward, prior string) ResourceDescriptor {
		resource := ResourceDescriptor{Operation: op, Properties: map[string]any{}}
		if forward != "" {
			resource.Properties[PropertyPulumiCloudID] = forward
		}
		if prior != "" {
			resource.OldProperties = map[string]any{PropertyPulumiCloudID: prior}
		}
		return resource
	}

	tests := []struct {
		name          string
		op            string
		resource      ResourceDescriptor
		before, after *CostResult
		want          billedSide
	}{
		{"unchanged with a cloud id", DiffOperationSame, withIDs("same", "i-1", ""), nil, priced(10), billedBoth},
		{"unchanged without list price", DiffOperationSame, withIDs("same", "i-1", ""), nil, nil, billedBoth},
		{"unchanged whose reference moves its price", DiffOperationSame,
			withIDs("same", "i-1", ""), priced(10), priced(40), billedNone},
		{"unchanged whose reference keeps its price", DiffOperationSame,
			withIDs("same", "i-1", ""), priced(10), priced(10), billedBoth},
		{"unchanged whose before price failed", DiffOperationSame,
			withIDs("same", "i-1", ""), &CostResult{Notes: "ERROR: down"}, priced(10), billedBoth},
		{"unchanged without a cloud id", DiffOperationSame, withIDs("same", "", ""), nil, priced(10), billedNone},
		{"unknown id is no id", DiffOperationSame,
			withIDs("same", proto.UnknownPulumiValue, ""), nil, priced(10), billedNone},
		{
			"price-stable update",
			DiffOperationUpdate,
			withIDs("update", "i-1", "i-1"),
			priced(10),
			priced(10),
			billedBoth,
		},
		{
			"price-moving update",
			DiffOperationUpdate,
			withIDs("update", "i-1", "i-1"),
			priced(10),
			priced(40),
			billedNone,
		},
		{"update whose list price failed", DiffOperationUpdate, withIDs("update", "i-1", "i-1"),
			priced(10), &CostResult{Notes: "ERROR: down"}, billedNone},
		{"replacement with the same id stays list", DiffOperationUpdate,
			replacementOf(withIDs("update", "i-1", "i-1")), priced(10), priced(10), billedNone},
		{"replacement has no forward id", DiffOperationUpdate,
			withIDs("update", "", "i-1"), priced(10), priced(10), billedNone},
		{"replacement with a new id", DiffOperationUpdate,
			withIDs("update", "i-2", "i-1"), priced(10), priced(10), billedNone},
		{"delete reads the removed resource", DiffOperationDelete,
			withIDs("delete", "", "i-1"), priced(10), nil, billedBefore},
		{"create never", DiffOperationCreate, withIDs("create", "i-1", ""), nil, priced(10), billedNone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, diffBilledSide(tt.op, tt.resource, tt.before, tt.after))
		})
	}
}

// billedPlugin prices list from instanceType and returns day buckets by
// cloud id, marked BILLED unless a bucket says otherwise. Actual-cost calls are
// counted.
type billedPlugin struct {
	*skuPricePlugin

	mu          sync.Mutex
	buckets     map[string][]proto.ActualCostPoint
	failActual  map[string]bool
	actualCalls int
	billedCalls int
}

func (p *billedPlugin) GetActualCost(
	_ context.Context, in *proto.GetActualCostRequest, _ ...grpc.CallOption,
) (*proto.GetActualCostResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.actualCalls++
	from, today := billedWindowFor(billedNow())
	if in.StartTime == from.Unix() && in.EndTime == today.Unix() {
		p.billedCalls++
	}
	id, _ := in.Properties[PropertyPulumiCloudID].(string)
	if p.failActual[id] {
		return nil, errors.New("cost explorer throttled")
	}
	points := p.buckets[id]
	if len(points) == 0 {
		return &proto.GetActualCostResponse{}, nil
	}
	total := 0.0
	marked := make([]proto.ActualCostPoint, len(points))
	for i, point := range points {
		total += point.Cost
		if point.Provenance == pbc.CostProvenance_COST_PROVENANCE_UNSPECIFIED {
			point.Provenance = pbc.CostProvenance_COST_PROVENANCE_BILLED
		}
		marked[i] = point
	}
	return &proto.GetActualCostResponse{Results: []*proto.ActualCostResult{{
		Currency: "USD", TotalCost: total, Observations: marked,
	}}}, nil
}

func (p *billedPlugin) calls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.actualCalls
}

func (p *billedPlugin) billedWindowCalls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.billedCalls
}

func twoBilledDays(perDay float64, commitment string) []proto.ActualCostPoint {
	var ids []string
	if commitment != "" {
		ids = []string{commitment}
	}
	return []proto.ActualCostPoint{
		{Timestamp: billedDay(2), Cost: perDay, Currency: "USD", CommitmentIDs: ids},
		{Timestamp: billedDay(1), Cost: perDay, Currency: "USD", CommitmentIDs: ids},
	}
}

func billedEngine(plugin *billedPlugin, basis config.ProjectedBasis) *Engine {
	eng := New([]*pluginhost.Client{{Name: "billing", API: plugin}}, nil).WithProjectedBasis(basis)
	eng.clock = billedNow
	return eng
}

func billedResource(id, op, sku, oldSKU, cloudID, oldCloudID string) ResourceDescriptor {
	resource := diffResource(id, op, sku, oldSKU)
	if cloudID != "" {
		resource.Properties[PropertyPulumiCloudID] = cloudID
	}
	if oldCloudID != "" {
		if resource.OldProperties == nil {
			resource.OldProperties = map[string]any{}
		}
		resource.OldProperties[PropertyPulumiCloudID] = oldCloudID
	}
	return resource
}

func TestGetProjectedCostDiff_BilledBasis(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	prices := map[string]float64{"t3.micro": 10, "m5.large": 40}
	// 1.2 a day is 36.5 a month.
	billedMonthly := 1.2 * 730 / 24

	t.Run("only rows whose list price holds take the bill", func(t *testing.T) {
		t.Parallel()
		plugin := &billedPlugin{
			skuPricePlugin: newSKUPricePlugin(prices, nil),
			buckets: map[string][]proto.ActualCostPoint{
				"i-kept": twoBilledDays(1.2, ""), "i-stable": twoBilledDays(1.2, ""),
				"i-resized": twoBilledDays(1.2, ""), "i-replaced": twoBilledDays(1.2, ""),
				"i-gone": twoBilledDays(1.2, ""),
			},
		}
		eng := billedEngine(plugin, config.ProjectedBasisBilled)
		resources := []ResourceDescriptor{
			billedResource("new", DiffOperationCreate, "t3.micro", "", "", ""),
			billedResource("kept", DiffOperationSame, "t3.micro", "", "i-kept", ""),
			billedResource("stable", DiffOperationUpdate, "t3.micro", "t3.micro", "i-stable", "i-stable"),
			billedResource("resized", DiffOperationUpdate, "m5.large", "t3.micro", "i-resized", "i-resized"),
			billedResource("replaced", DiffOperationUpdate, "t3.micro", "t3.micro", "", "i-replaced"),
			billedResource("gone", DiffOperationDelete, "", "m5.large", "", "i-gone"),
		}

		diff, err := eng.GetProjectedCostDiff(ctx, resources)
		require.NoError(t, err)
		require.Len(t, diff.Entries, 6)
		byID := map[string]DiffEntry{}
		for _, entry := range diff.Entries {
			byID[entry.ResourceID] = entry
		}

		assert.Equal(t, basisList, byID["new"].After.ProjectedBasis)
		assert.InDelta(t, 10, byID["new"].After.Monthly, 1e-9)

		for _, id := range []string{"kept", "stable"} {
			entry := byID[id]
			assert.Equal(t, basisBilled, entry.After.ProjectedBasis, id)
			assert.Equal(t, basisBilled, entry.Before.ProjectedBasis, id)
			assert.InDelta(t, billedMonthly, entry.After.Monthly, 1e-9, id)
			assert.InDelta(t, 0, entry.DeltaMonthly, 1e-9, id)
			require.NotNil(t, entry.After.BilledWindow, id)
			assert.Equal(t, BilledWindow{From: billedDay(2), To: billedDay(1), Days: 2}, *entry.After.BilledWindow)
		}

		assert.Equal(t, basisList, byID["resized"].After.ProjectedBasis, "a price-moving update stays list")
		assert.InDelta(t, 30, byID["resized"].DeltaMonthly, 1e-9)
		assert.Equal(t, basisList, byID["replaced"].After.ProjectedBasis, "a replacement stays list")

		assert.Equal(t, basisBilled, byID["gone"].Before.ProjectedBasis, "a delete's baseline is its bill")
		assert.InDelta(t, -billedMonthly, byID["gone"].DeltaMonthly, 1e-9)

		assert.InDelta(t, 10+billedMonthly*2+40+10, diff.Summary.TotalAfter, 1e-9)
		assert.Empty(t, diff.BasisErrors)
		assert.Empty(t, diff.Errors)

		history := 0.0
		for _, cost := range diff.ListAfterCosts() {
			assert.NotEqual(t, basisBilled, cost.ProjectedBasis, cost.ResourceID)
			history += cost.Monthly
		}
		assert.InDelta(t, 10+10+10+40+10, history, 1e-9, "cost history records list prices")
	})

	t.Run("list basis never reads a bill", func(t *testing.T) {
		t.Parallel()
		plugin := &billedPlugin{
			skuPricePlugin: newSKUPricePlugin(prices, nil),
			buckets: map[string][]proto.ActualCostPoint{
				"i-kept": twoBilledDays(1.2, ""),
			},
		}
		eng := billedEngine(plugin, config.ProjectedBasisList)
		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
			billedResource("kept", DiffOperationSame, "t3.micro", "", "i-kept", ""),
		})
		require.NoError(t, err)
		assert.Zero(t, plugin.calls())
		assert.Equal(t, basisList, diff.Entries[0].After.ProjectedBasis)
		assert.InDelta(t, 10, diff.Entries[0].After.Monthly, 1e-9)
	})

	t.Run("a failed bill keeps list price and is only a note", func(t *testing.T) {
		t.Parallel()
		plugin := &billedPlugin{
			skuPricePlugin: newSKUPricePlugin(prices, nil),
			failActual:     map[string]bool{"i-kept": true},
		}
		eng := billedEngine(plugin, config.ProjectedBasisBilled)
		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
			billedResource("kept", DiffOperationSame, "t3.micro", "", "i-kept", ""),
		})
		require.NoError(t, err)
		assert.Equal(t, basisList, diff.Entries[0].After.ProjectedBasis)
		assert.InDelta(t, 10, diff.Entries[0].After.Monthly, 1e-9)
		assert.Empty(t, diff.Errors, "a billed lookup failure is not a pricing error")
		require.Len(t, diff.BasisErrors, 1)
		assert.Contains(t, diff.BasisErrors[0].Error.Error(), "kept list price")
		stack := diff.StackAfterCosts()
		require.Len(t, stack, 1)
		assert.True(t, stack[0].BilledRateFailed, "the forecast reads the failure from the costs alone")
		assert.Equal(t, BilledRateUnavailableNote, BilledRateWarning(stack[0]))
	})

	t.Run("an unchanged row with no list price takes the bill alone", func(t *testing.T) {
		t.Parallel()
		plugin := &billedPlugin{
			skuPricePlugin: newSKUPricePlugin(prices, nil),
			buckets: map[string][]proto.ActualCostPoint{
				"i-unpriced": twoBilledDays(1.2, ""),
			},
		}
		plugin.emptyUnknown = true
		eng := billedEngine(plugin, config.ProjectedBasisBilled)
		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
			billedResource("unpriced", DiffOperationSame, "x9.unknown", "", "i-unpriced", ""),
		})
		require.NoError(t, err)
		require.Len(t, diff.Entries, 1)
		assert.Equal(t, basisBilled, diff.Entries[0].After.ProjectedBasis)
		assert.InDelta(t, billedMonthly, diff.Entries[0].After.Monthly, 1e-9)
		assert.Nil(t, diff.Entries[0].After.Error)

		history := diff.ListAfterCosts()
		require.Len(t, history, 1)
		require.NotNil(t, history[0].Error, "history skips a row no plugin list-priced")
		assert.Equal(t, ErrCodeNoCostData, history[0].Error.Code)
	})

	t.Run("one plugin's bill stands when another actual-cost plugin fails", func(t *testing.T) {
		t.Parallel()
		plugin := &billedPlugin{
			skuPricePlugin: newSKUPricePlugin(prices, nil),
			buckets:        map[string][]proto.ActualCostPoint{"i-kept": twoBilledDays(1.2, "")},
		}
		throttled := &billedPlugin{
			skuPricePlugin: newSKUPricePlugin(prices, nil),
			failActual:     map[string]bool{"i-kept": true},
		}
		eng := New([]*pluginhost.Client{{Name: "a-throttled", API: throttled}, {Name: "billing", API: plugin}}, nil).
			WithProjectedBasis(config.ProjectedBasisBilled)
		eng.clock = billedNow
		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
			billedResource("kept", DiffOperationSame, "t3.micro", "", "i-kept", ""),
		})
		require.NoError(t, err)
		require.Len(t, diff.Entries, 1)
		assert.Equal(t, basisBilled, diff.Entries[0].After.ProjectedBasis)
		assert.InDelta(t, billedMonthly, diff.Entries[0].After.Monthly, 1e-9)
		assert.Empty(t, diff.BasisErrors)
	})

	t.Run("a fallback plugin's failure does not keep a priced row off its bill", func(t *testing.T) {
		t.Parallel()
		plugin := &billedPlugin{
			skuPricePlugin: newSKUPricePlugin(prices, nil),
			buckets:        map[string][]proto.ActualCostPoint{"i-kept": twoBilledDays(1.2, "")},
		}
		down := &billedPlugin{skuPricePlugin: newSKUPricePlugin(prices, map[string]bool{"kept": true})}
		eng := New([]*pluginhost.Client{{Name: "a-down", API: down}, {Name: "billing", API: plugin}}, nil).
			WithProjectedBasis(config.ProjectedBasisBilled)
		eng.clock = billedNow
		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
			billedResource("kept", DiffOperationSame, "t3.micro", "", "i-kept", ""),
		})
		require.NoError(t, err)
		require.Len(t, diff.Entries, 1)
		require.NotEmpty(t, diff.Errors, "the first plugin's failure is still reported")
		assert.Equal(t, basisBilled, diff.Entries[0].After.ProjectedBasis)
		assert.InDelta(t, billedMonthly, diff.Entries[0].After.Monthly, 1e-9)
	})

	t.Run("an unchanged row with no list price and a failed bill stays unpriced and says why", func(t *testing.T) {
		t.Parallel()
		plugin := &billedPlugin{
			skuPricePlugin: newSKUPricePlugin(prices, nil),
			buckets:        map[string][]proto.ActualCostPoint{"i-unpriced": twoBilledDays(1.2, "")},
			failActual:     map[string]bool{"i-unpriced": true},
		}
		plugin.emptyUnknown = true
		eng := billedEngine(plugin, config.ProjectedBasisBilled)
		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
			billedResource("unpriced", DiffOperationSame, "x9.unknown", "", "i-unpriced", ""),
		})
		require.NoError(t, err)
		require.Len(t, diff.Entries, 1)
		assert.Equal(t, basisList, diff.Entries[0].After.ProjectedBasis)
		assert.Zero(t, diff.Entries[0].After.Monthly)
		require.Len(t, diff.BasisErrors, 1)
		assert.Contains(t, diff.BasisErrors[0].Error.Error(), "billed rate unavailable")
	})

	t.Run("a failed list lookup keeps its failure", func(t *testing.T) {
		t.Parallel()
		plugin := &billedPlugin{
			skuPricePlugin: newSKUPricePlugin(prices, map[string]bool{"down": true}),
			buckets:        map[string][]proto.ActualCostPoint{"i-down": twoBilledDays(1.2, "")},
		}
		eng := billedEngine(plugin, config.ProjectedBasisBilled)
		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
			billedResource("down", DiffOperationSame, "t3.micro", "", "i-down", ""),
		})
		require.NoError(t, err)
		require.Len(t, diff.Entries, 1)
		assert.Equal(t, basisList, diff.Entries[0].After.ProjectedBasis)
		assert.NotEmpty(t, diff.Errors)
		assert.Zero(t, plugin.calls(), "no bill is read for a row whose list lookup failed")
	})

	t.Run("one complete day is not enough", func(t *testing.T) {
		t.Parallel()
		plugin := &billedPlugin{
			skuPricePlugin: newSKUPricePlugin(prices, nil),
			buckets: map[string][]proto.ActualCostPoint{
				"i-kept": {
					{Timestamp: billedDay(1), Cost: 1.2, Currency: "USD"},
					{
						Timestamp: billedDay(0), Cost: 1.2, Currency: "USD",
						Provenance: pbc.CostProvenance_COST_PROVENANCE_ESTIMATED,
					},
				},
			},
		}
		eng := billedEngine(plugin, config.ProjectedBasisBilled)
		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
			billedResource("kept", DiffOperationSame, "t3.micro", "", "i-kept", ""),
		})
		require.NoError(t, err)
		assert.Equal(t, basisList, diff.Entries[0].After.ProjectedBasis)
		assert.Empty(t, diff.BasisErrors)
	})

	t.Run("the stack total and forecast read the billed amount", func(t *testing.T) {
		t.Parallel()
		plugin := &billedPlugin{
			skuPricePlugin: newSKUPricePlugin(prices, nil),
			buckets: map[string][]proto.ActualCostPoint{
				"i-state": twoBilledDays(1.2, ""),
			},
		}
		eng := billedEngine(plugin, config.ProjectedBasisBilled)
		state := billedResource("state", DiffOperationSame, "m5.large", "", "i-state", "")
		state.Origin = OriginState
		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
			billedResource("new", DiffOperationCreate, "t3.micro", "", "", ""),
			state,
		})
		require.NoError(t, err)
		assert.InDelta(t, 10+billedMonthly, diff.Summary.StackTotal, 1e-9)
		total := 0.0
		for _, cost := range diff.StackAfterCosts() {
			total += cost.Monthly
		}
		assert.InDelta(t, 10+billedMonthly, total, 1e-9)
	})

	t.Run("a billed plan row keeps its bill when its references reprice against the stack", func(t *testing.T) {
		t.Parallel()
		plugin := &billedRegionPlugin{bills: &billedPlugin{
			skuPricePlugin: newSKUPricePlugin(nil, nil),
			buckets:        map[string][]proto.ActualCostPoint{"pool-1": twoBilledDays(1.2, "")},
		}}
		eng := New([]*pluginhost.Client{{Name: "azure", API: plugin}}, nil).
			WithProjectedBasis(config.ProjectedBasisBilled)
		eng.clock = billedNow
		pool := referencedNodePool(DiffOperationSame, "Standard_D4s_v3", "")
		pool.Origin = OriginPlan
		pool.Properties[PropertyPulumiCloudID] = "pool-1"
		cluster := referencedCluster(DiffOperationSame)
		cluster.Origin = OriginState
		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{pool, cluster})
		require.NoError(t, err)

		// The cluster is $1 at list price; the pool would reprice to $10.
		assert.InDelta(t, billedMonthly+1, diff.Summary.StackTotal, 1e-9)
		total := 0.0
		for _, cost := range diff.StackAfterCosts() {
			total += cost.Monthly
			if cost.ResourceID == nodePoolURN {
				assert.Equal(t, basisBilled, cost.ProjectedBasis)
			}
		}
		assert.InDelta(t, billedMonthly+1, total, 1e-9)
	})
}

// billedRegionPlugin prices like regionPricedPlugin and answers bills from
// bills.
type billedRegionPlugin struct {
	regionPricedPlugin

	bills *billedPlugin
}

func (p *billedRegionPlugin) GetActualCost(
	ctx context.Context, in *proto.GetActualCostRequest, opts ...grpc.CallOption,
) (*proto.GetActualCostResponse, error) {
	return p.bills.GetActualCost(ctx, in, opts...)
}

func TestBilledCommitments(t *testing.T) {
	t.Parallel()

	soon := billedNow().Add(30 * 24 * time.Hour)
	later := billedNow().Add(200 * 24 * time.Hour)
	got := billedCommitments(
		[]string{"ri-soon", "sp-later", "sp-unknown"},
		map[string]time.Time{"ri-soon": soon, "sp-later": later},
		billedNow(),
	)
	require.Len(t, got, 3)
	assert.True(t, got[0].EndsSoon)
	assert.Equal(t, soon, *got[0].EndsAt)
	assert.False(t, got[1].EndsSoon)
	assert.Nil(t, got[2].EndsAt, "no end date is invented")
	assert.False(t, got[2].EndsSoon)
	assert.Nil(t, billedCommitments(nil, nil, billedNow()))
}

func TestDiffBilledCandidates_MissingListResult(t *testing.T) {
	t.Parallel()

	resource := billedResource("kept", DiffOperationSame, "t3.micro", "", "i-kept", "")
	ops := []string{DiffOperationSame}
	failed := []ErrorDetail{{ResourceType: resource.Type, ResourceID: resource.ID, Error: errors.New("plugin down")}}
	empty := []ErrorDetail{{ResourceType: resource.Type, ResourceID: resource.ID, Error: ErrNoCostData}}

	assert.Empty(
		t,
		diffBilledCandidates([]ResourceDescriptor{resource}, ops, []*CostResult{nil}, []*CostResult{nil}, failed),
		"a side whose pricing call failed without a result keeps its failure",
	)
	assert.Len(
		t,
		diffBilledCandidates([]ResourceDescriptor{resource}, ops, []*CostResult{nil}, []*CostResult{nil}, empty),
		1,
		"an empty plugin answer is not a failure",
	)
}

func TestListAfterCosts_BilledEntryWithNoListResult(t *testing.T) {
	t.Parallel()

	resource := billedResource("kept", DiffOperationSame, "t3.micro", "", "i-kept", "")
	billed := &CostResult{
		ResourceType:   resource.Type,
		ResourceID:     resource.ID,
		Monthly:        36.5,
		ProjectedBasis: basisBilled,
	}
	diff := assembleDiff([]ResourceDescriptor{resource}, []string{DiffOperationSame},
		[]*CostResult{billed}, []*CostResult{billed}, []*CostResult{nil}, nil)

	history := diff.ListAfterCosts()
	require.Len(t, history, 1)
	require.NotNil(t, history[0].Error, "history never records the bill in place of a missing list price")
	assert.Equal(t, ErrCodeNoCostData, history[0].Error.Code)
}

func TestBilledEligibleFrom(t *testing.T) {
	t.Parallel()

	from, _ := billedWindowFor(billedNow())
	tests := []struct {
		name    string
		created time.Time
		want    time.Time
	}{
		{"no creation time", time.Time{}, from},
		{"created before the window", from.AddDate(0, 0, -3), from},
		{"created at UTC midnight keeps that day", billedDay(4), billedDay(4)},
		{"created mid-day drops the clipped day", billedDay(4).Add(9 * time.Hour), billedDay(3)},
		{"created in a non-UTC zone is read in UTC",
			time.Date(2026, 12, 9, 20, 0, 0, 0, time.FixedZone("west", -8*3600)), billedDay(3)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, billedEligibleFrom(from, tt.created))
		})
	}
}

func TestBilledCost_TakesTheBillingAdapter(t *testing.T) {
	t.Parallel()

	list := &CostResult{Adapter: "list-plugin", Monthly: 10, Currency: "USD"}
	rate := billedRate{monthly: 5, currency: "USD", adapter: "billing-plugin"}

	out := billedCost(list, ResourceDescriptor{Type: "aws:ec2/instance:Instance", ID: "web"}, rate, nil)

	assert.Equal(t, "billing-plugin", out.Adapter)
	assert.Equal(t, "list-plugin", list.Adapter, "the list result is not changed")
}

type deadlineLookup struct{ deadline time.Time }

func (l *deadlineLookup) GetActualCostWithOptionsAndErrors(
	ctx context.Context, _ ActualCostRequest,
) (*CostResultWithErrors, error) {
	l.deadline, _ = ctx.Deadline()
	return &CostResultWithErrors{}, nil
}

func TestLookupBilledRate_BoundsTheLookup(t *testing.T) {
	t.Parallel()

	resource := ResourceDescriptor{Type: "aws:ec2/instance:Instance", ID: "web"}

	t.Run("a context with no deadline gets the default query timeout", func(t *testing.T) {
		t.Parallel()
		lookup := &deadlineLookup{}
		_, failure := lookupBilledRate(context.Background(), lookup, resource, billedNow())
		require.Nil(t, failure)
		require.False(t, lookup.deadline.IsZero())
		assert.WithinDuration(t, time.Now().Add(defaultQueryTimeout), lookup.deadline, 5*time.Second)
	})

	t.Run("a later caller deadline is capped at the default query timeout", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(time.Hour))
		defer cancel()
		lookup := &deadlineLookup{}
		_, failure := lookupBilledRate(ctx, lookup, resource, billedNow())
		require.Nil(t, failure)
		assert.WithinDuration(t, time.Now().Add(defaultQueryTimeout), lookup.deadline, 5*time.Second)
	})

	t.Run("an earlier caller deadline is kept", func(t *testing.T) {
		t.Parallel()
		want := time.Now().Add(time.Second)
		ctx, cancel := context.WithDeadline(context.Background(), want)
		defer cancel()
		lookup := &deadlineLookup{}
		_, failure := lookupBilledRate(ctx, lookup, resource, billedNow())
		require.Nil(t, failure)
		assert.True(t, lookup.deadline.Equal(want))
	})
}

type windowLookup struct {
	results []CostResult
	request ActualCostRequest
}

func (l *windowLookup) GetActualCostWithOptionsAndErrors(
	_ context.Context, request ActualCostRequest,
) (*CostResultWithErrors, error) {
	l.request = request
	return &CostResultWithErrors{Results: l.results}, nil
}

func TestLookupBilledRate_EligibleWindow(t *testing.T) {
	t.Parallel()

	buckets := []DailyObservation{
		{Timestamp: billedDay(3), Cost: 2, Currency: "USD", Billed: true},
		{Timestamp: billedDay(2), Cost: 1.2, Currency: "USD", Billed: true},
	}
	midDay := billedDay(3).Add(10 * time.Hour)
	lookupFor := func(properties map[string]any) *billedRate {
		lookup := &windowLookup{results: []CostResult{{DailyObservations: buckets, Adapter: "billing"}}}
		rate, failure := lookupBilledRate(context.Background(), lookup,
			ResourceDescriptor{Type: "aws:ec2/instance:Instance", ID: "web", Properties: properties}, billedNow())
		require.Nil(t, failure)
		return rate
	}

	t.Run("a resource created mid-day does not count its partial first day", func(t *testing.T) {
		t.Parallel()
		rate := lookupFor(map[string]any{PropertyPulumiCreated: midDay.Format(time.RFC3339)})
		assert.Nil(t, rate, "one complete day is below the minimum")
	})

	t.Run("a billed day that is still posting does not lower the rate", func(t *testing.T) {
		t.Parallel()
		lookup := &windowLookup{results: []CostResult{{Adapter: "billing", DailyObservations: []DailyObservation{
			{Timestamp: billedDay(2), Cost: 2.4, Currency: "USD", Billed: true},
			{Timestamp: billedDay(1), Cost: 2.4, Currency: "USD", Billed: true},
			{Timestamp: billedDay(0), Cost: 2.4, Currency: "USD", Billed: true},
			{Timestamp: billedDay(-1), Cost: 0.3, Currency: "USD", Billed: true},
		}}}}
		rate, failure := lookupBilledRate(context.Background(), lookup,
			ResourceDescriptor{Type: "aws:ec2/instance:Instance", ID: "web"}, billedNow())
		require.Nil(t, failure)
		require.NotNil(t, rate)
		assert.InDelta(t, 73.0, rate.monthly, 1e-9)
		assert.Equal(t, billedDay(1), rate.window.To, "the last settled day")
	})

	t.Run("an imported resource keeps the whole window", func(t *testing.T) {
		t.Parallel()
		rate := lookupFor(map[string]any{
			PropertyPulumiCreated:  midDay.Format(time.RFC3339),
			PropertyPulumiExternal: "true",
		})
		require.NotNil(t, rate, "the creation time of an imported resource is its import time")
		assert.Equal(t, "billing", rate.adapter)
	})
}

type cancelingBilledPlugin struct {
	*billedPlugin

	cancel context.CancelFunc
}

func (p *cancelingBilledPlugin) GetActualCost(
	ctx context.Context, in *proto.GetActualCostRequest, opts ...grpc.CallOption,
) (*proto.GetActualCostResponse, error) {
	p.cancel()
	return p.billedPlugin.GetActualCost(ctx, in, opts...)
}

func TestGetProjectedCostDiff_BilledReplacementWithSameID(t *testing.T) {
	t.Parallel()

	prices := map[string]float64{"t3.micro": 10}
	newPlugin := func() *billedPlugin {
		return &billedPlugin{
			skuPricePlugin: newSKUPricePlugin(prices, nil),
			buckets:        map[string][]proto.ActualCostPoint{"i-1": twoBilledDays(1.2, "")},
		}
	}

	t.Run("a collapsed replacement keeps list price even with an equal cloud id", func(t *testing.T) {
		t.Parallel()
		plugin := newPlugin()
		created := billedResource("web", opCreateReplacement, "t3.micro", "t3.micro", "i-1", "i-1")
		removed := billedResource("web", opDeleteReplaced, "", "t3.micro", "", "i-1")
		diff, err := billedEngine(plugin, config.ProjectedBasisBilled).
			GetProjectedCostDiff(context.Background(), []ResourceDescriptor{created, removed})
		require.NoError(t, err)
		require.Len(t, diff.Entries, 1)
		assert.Equal(t, basisList, diff.Entries[0].After.ProjectedBasis)
		assert.Equal(t, basisList, diff.Entries[0].Before.ProjectedBasis)
		assert.Zero(t, plugin.billedWindowCalls())
	})

	t.Run("a single replace step keeps list price", func(t *testing.T) {
		t.Parallel()
		plugin := newPlugin()
		step := billedResource("web", opReplace, "t3.micro", "t3.micro", "i-1", "i-1")
		diff, err := billedEngine(plugin, config.ProjectedBasisBilled).
			GetProjectedCostDiff(context.Background(), []ResourceDescriptor{step})
		require.NoError(t, err)
		require.Len(t, diff.Entries, 1)
		assert.Equal(t, basisList, diff.Entries[0].After.ProjectedBasis)
		assert.Zero(t, plugin.billedWindowCalls())
	})

	t.Run("an ordinary update with the same id still reads the bill", func(t *testing.T) {
		t.Parallel()
		plugin := newPlugin()
		step := billedResource("web", DiffOperationUpdate, "t3.micro", "t3.micro", "i-1", "i-1")
		diff, err := billedEngine(plugin, config.ProjectedBasisBilled).
			GetProjectedCostDiff(context.Background(), []ResourceDescriptor{step})
		require.NoError(t, err)
		require.Len(t, diff.Entries, 1)
		assert.Equal(t, basisBilled, diff.Entries[0].After.ProjectedBasis)
		assert.Equal(t, "billing", diff.Entries[0].After.Adapter, "a billed amount names the plugin that billed it")
	})
}

func TestGetProjectedCostDiff_BilledLookupCanceledByCaller(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	plugin := &cancelingBilledPlugin{
		billedPlugin: &billedPlugin{
			skuPricePlugin: newSKUPricePlugin(map[string]float64{"t3.micro": 10}, nil),
			buckets:        map[string][]proto.ActualCostPoint{"i-1": twoBilledDays(1.2, "")},
		},
		cancel: cancel,
	}
	eng := New([]*pluginhost.Client{{Name: "billing", API: plugin}}, nil).
		WithProjectedBasis(config.ProjectedBasisBilled)
	eng.clock = billedNow

	_, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
		billedResource("web", DiffOperationSame, "t3.micro", "", "i-1", ""),
	})

	require.ErrorIs(t, err, context.Canceled)
}

func TestBilledWindowFor_EndsAtTheSettledCutoff(t *testing.T) {
	t.Parallel()

	for _, hour := range []int{0, 4, 23} {
		now := time.Date(2026, 12, 20, hour, 5, 0, 0, time.UTC)
		from, to := billedWindowFor(now)
		assert.Equal(t, SettledCutoff(now), to)
		assert.False(t, from.Before(now.AddDate(0, 0, -14)), "a 14-day plugin refuses %s at %s", from, now)

		observations := []DailyObservation{{Timestamp: to, Cost: 0.1, Billed: true}}
		for day := from; day.Before(to); day = day.AddDate(0, 0, 1) {
			observations = append(observations, DailyObservation{Timestamp: day, Cost: 2.4, Billed: true})
		}
		rate, ok := billedRateFromObservations(observations, from, to)
		require.True(t, ok)
		assert.InDelta(t, 73.0, rate.monthly, 1e-9, "a partly posted day must not lower the rate")
	}
}
