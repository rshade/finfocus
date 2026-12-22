// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

// settledBillPlugin returns either a fixed window total or a constant hourly
// rate for whatever window it was asked. It records every end it was given.
type settledBillPlugin struct {
	mockBatchCostSourceClient

	mu         sync.Mutex
	fixed      float64
	rate       float64
	price      func(from, to time.Time) float64
	provenance pbc.CostProvenance
	unmarked   bool
	oneTotal   bool
	freeList   bool // the list price is $0, as for a usage-priced resource
	fail       error
	empty      bool
	ends       []time.Time
	projected  int
}

// mark is the provenance on every row: BILLED unless the test says otherwise.
func (p *settledBillPlugin) mark() pbc.CostProvenance {
	if p.unmarked {
		return pbc.CostProvenance_COST_PROVENANCE_UNSPECIFIED
	}
	if p.provenance == pbc.CostProvenance_COST_PROVENANCE_UNSPECIFIED {
		return pbc.CostProvenance_COST_PROVENANCE_BILLED
	}
	return p.provenance
}

func (p *settledBillPlugin) amount(from, to time.Time) float64 {
	hours := max(to.Sub(from).Hours(), 0)
	switch {
	case p.price != nil:
		return p.price(from, to)
	case p.rate != 0:
		return p.rate * hours
	default:
		return p.fixed
	}
}

func (p *settledBillPlugin) record(end time.Time) {
	p.mu.Lock()
	p.ends = append(p.ends, end.UTC())
	p.mu.Unlock()
}

func (p *settledBillPlugin) recordedEnds() []time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]time.Time, len(p.ends))
	copy(out, p.ends)
	return out
}

func (p *settledBillPlugin) GetActualCost(
	_ context.Context, in *proto.GetActualCostRequest, _ ...grpc.CallOption,
) (*proto.GetActualCostResponse, error) {
	from := time.Unix(in.StartTime, 0).UTC()
	to := time.Unix(in.EndTime, 0).UTC()
	p.record(to)
	if p.fail != nil {
		return nil, p.fail
	}
	if p.empty {
		return &proto.GetActualCostResponse{}, nil
	}
	total := p.amount(from, to)
	return &proto.GetActualCostResponse{
		Results: []*proto.ActualCostResult{{
			Currency:     "USD",
			TotalCost:    total,
			Provenance:   p.mark(),
			Observations: p.dayPoints(from, to, total),
		}},
	}, nil
}

func (p *settledBillPlugin) GetProjectedCost(
	_ context.Context, _ *proto.GetProjectedCostRequest, _ ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	p.mu.Lock()
	p.projected++
	p.mu.Unlock()
	hourly := 0.25
	if p.freeList {
		hourly = 0
	}
	return &proto.GetProjectedCostResponse{
		Results: []*proto.CostResult{{
			Currency:    "USD",
			HourlyCost:  hourly,
			MonthlyCost: hourly * hoursPerMonth,
		}},
	}, nil
}

func (p *settledBillPlugin) BatchCost(
	_ context.Context, in *pbc.BatchCostRequest, _ ...grpc.CallOption,
) (*pbc.BatchCostResponse, error) {
	if in.GetEnd() != nil {
		p.record(in.GetEnd().AsTime())
	}
	if p.fail != nil {
		return nil, p.fail
	}
	results := make([]*pbc.ResourceCostResult, len(in.GetResources()))
	from, to := in.GetStart().AsTime(), in.GetEnd().AsTime()
	total := p.amount(from, to)
	for i, res := range in.GetResources() {
		results[i] = &pbc.ResourceCostResult{
			Resource: res,
			Result: &pbc.ResourceCostResult_CostData{
				CostData: &pbc.CostData{
					Data: &pbc.CostData_ActualCost{
						ActualCost: &pbc.ActualCostData{
							Results: p.batchRows(from, to, total),
						},
					},
				},
			},
		}
	}
	return &pbc.BatchCostResponse{Results: results}, nil
}

// dayPoints is one amount per UTC day. A fixed total is the settled bill, so it
// is spread over the days before the cutoff and nothing has posted after it.
func (p *settledBillPlugin) dayPoints(from, to time.Time, total float64) []proto.ActualCostPoint {
	if p.oneTotal {
		return nil
	}
	end := to
	if cutoff := SettledCutoff(issueNow()); p.rate == 0 && p.price == nil && cutoff.After(from) {
		end = earlierTime(to, cutoff)
	}
	var points []proto.ActualCostPoint
	for day := utcMidnight(from); day.Before(end); day = day.AddDate(0, 0, 1) {
		start, stop := day, earlierTime(day.AddDate(0, 0, 1), end)
		if start.Before(from) {
			start = from
		}
		cost := total * stop.Sub(start).Hours() / end.Sub(from).Hours()
		if p.price != nil {
			cost = p.price(start, stop)
		}
		points = append(points, proto.ActualCostPoint{
			Timestamp: day, Cost: cost, Currency: "USD", Provenance: p.mark(),
		})
	}
	return points
}

func (p *settledBillPlugin) batchRows(from, to time.Time, total float64) []*pbc.ActualCostResult {
	points := p.dayPoints(from, to, total)
	if len(points) == 0 {
		return []*pbc.ActualCostResult{{Cost: total, Provenance: p.mark()}}
	}
	rows := make([]*pbc.ActualCostResult, len(points))
	for i, point := range points {
		rows[i] = &pbc.ActualCostResult{
			Timestamp: timestamppb.New(point.Timestamp), Cost: point.Cost, Provenance: point.Provenance,
		}
	}
	return rows
}

func settledLiveResource(id string, created time.Time) ResourceDescriptor {
	return ResourceDescriptor{
		ID:       id,
		Type:     "aws:ec2/instance:Instance",
		Provider: "aws",
		Properties: map[string]any{
			PropertyPulumiCreated: created.UTC().Format(time.RFC3339),
			"instanceType":        "t3.micro",
			"availabilityZone":    "us-east-1a",
		},
	}
}

func issueNow() time.Time {
	return time.Date(2026, 12, 17, 1, 40, 0, 0, time.UTC)
}

func engineAt(plugin proto.CostSourceClient, batch bool, now time.Time) *Engine {
	var client *pluginhost.Client
	if batch {
		client = makeBatchCapableClient("aws-ce", plugin)
	} else {
		client = makeNonBatchClient("aws-ce", plugin)
	}
	eng := New([]*pluginhost.Client{client}, nil)
	eng.clock = func() time.Time { return now }
	return eng
}

func TestActualCost_IssueSample(t *testing.T) {
	t.Parallel()

	from, to, cutoff := issueActualWindow()
	cases := []struct {
		name   string
		billed float64
	}{
		{name: "t3.micro", billed: 2.7456},
		{name: "t2.micro", billed: 3.0624},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			plugin := &settledBillPlugin{fixed: tc.billed}
			eng := engineAt(plugin, false, issueNow())
			result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
				Resources: []ResourceDescriptor{settledLiveResource("i-micro", from.Add(-time.Hour))},
				From:      from,
				To:        to,
			})
			require.NoError(t, err)
			require.Len(t, result.Results, 1)
			got := result.Results[0]
			ends := plugin.recordedEnds()
			require.Len(t, ends, 1)
			assert.True(t, ends[0].Equal(to), "plugin end %s", ends[0])

			span := cutoff.Sub(from)
			tail := to.Sub(cutoff)
			wantCalc := tc.billed * float64(tail) / float64(span)
			assert.InDelta(t, tc.billed, got.BilledCost, 1e-9)
			assert.InDelta(t, wantCalc, got.CalculatedCost, 1e-9)
			assert.InDelta(t, tc.billed+wantCalc, got.TotalCost, 1e-9)
			assert.Equal(t, "2026-12-14", got.BilledThrough)
			assert.Contains(t, got.Notes, "Billed through 2026-12-14; the rest is calculated, not a bill.")
			assert.InDelta(t, tc.billed/span.Hours(), got.Hourly, 1e-12)
			assert.InDelta(t, got.Hourly*hoursPerMonth, got.Monthly, 1e-9)
			assert.Len(t, got.DailyCosts, 14)
			assert.Empty(t, got.DailyObservations)
			assert.InDelta(t, got.TotalCost, SpendBasisMonthToDate.CostOf(got), 1e-12)
		})
	}
}

func TestActualCost_BatchMatchesUnary(t *testing.T) {
	t.Parallel()

	from, to, _ := issueActualWindow()
	resource := settledLiveResource("i-micro", from.Add(-time.Hour))
	request := ActualCostRequest{Resources: []ResourceDescriptor{resource}, From: from, To: to}
	unaryPlugin := &settledBillPlugin{fixed: 2.7456}
	batchPlugin := &settledBillPlugin{fixed: 2.7456}
	unaryEng := engineAt(unaryPlugin, false, issueNow())
	unary, err := unaryEng.GetActualCostWithOptionsAndErrors(context.Background(), request)
	require.NoError(t, err)
	batchEng := engineAt(batchPlugin, true, issueNow())
	batched, err := batchEng.GetActualCostWithOptionsAndErrors(context.Background(), request)
	require.NoError(t, err)
	require.Len(t, unary.Results, 1)
	require.Len(t, batched.Results, 1)
	assert.InDelta(t, unary.Results[0].TotalCost, batched.Results[0].TotalCost, 1e-9)
	assert.InDelta(t, unary.Results[0].CalculatedCost, batched.Results[0].CalculatedCost, 1e-9)
	assert.InDelta(t, unary.Results[0].BilledCost, batched.Results[0].BilledCost, 1e-9)
	assert.InDelta(t, unary.Results[0].Hourly, batched.Results[0].Hourly, 1e-12)
	assert.Equal(t, unary.Results[0].BilledThrough, batched.Results[0].BilledThrough)
	assert.Equal(t, unaryPlugin.recordedEnds(), batchPlugin.recordedEnds())
}

func TestActualCost_WindowBeforeCutoffIsUnchanged(t *testing.T) {
	t.Parallel()

	from := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 9, 8, 0, 0, 0, 0, time.UTC)
	plugin := &settledBillPlugin{oneTotal: true, fixed: 10}
	eng := engineAt(plugin, false, issueNow())
	result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
		Resources: []ResourceDescriptor{settledLiveResource("i-old", from.Add(-time.Hour))},
		From:      from,
		To:        to,
	})
	require.NoError(t, err)
	require.Len(t, result.Results, 1)
	got := result.Results[0]
	ends := plugin.recordedEnds()
	require.Len(t, ends, 1)
	assert.True(t, ends[0].Equal(to))
	assert.InDelta(t, 10.0, got.TotalCost, 1e-9)
	assert.Zero(t, got.BilledCost)
	assert.Zero(t, got.CalculatedCost)
	assert.Empty(t, got.BilledThrough)
	assert.NotContains(t, got.Notes, "calculated")
	assert.Empty(t, got.DailyCosts)
	periods, _ := groupResultsByPeriod(result.Results, GroupByDaily)
	assert.Len(t, periods, 1)
}

func TestActualCost_CreatedAfterCutoffStaysAnEstimate(t *testing.T) {
	t.Parallel()

	from, to, cutoff := issueActualWindow()
	created := cutoff.Add(3 * time.Hour)
	plugin := &settledBillPlugin{fixed: 9}
	eng := engineAt(plugin, false, issueNow())
	result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
		Resources: []ResourceDescriptor{settledLiveResource("i-new", created)},
		From:      from,
		To:        to,
	})
	require.NoError(t, err)
	require.Len(t, result.Results, 1)
	got := result.Results[0]
	assert.Len(t, plugin.recordedEnds(), 1)
	assert.Equal(t, adapterEstimate, got.Adapter)
	assert.Zero(t, got.CalculatedCost)
	assert.Zero(t, got.BilledCost)
	assert.Empty(t, got.BilledThrough)
	assert.NotContains(t, got.Notes, "calculated, not a bill")
	assert.Positive(t, got.TotalCost)
}

func TestActualCost_CreatedInsideSettledSpanUsesCreation(t *testing.T) {
	t.Parallel()

	from, to, cutoff := issueActualWindow()
	created := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	const billed = 1.2
	plugin := &settledBillPlugin{fixed: billed}
	eng := engineAt(plugin, false, issueNow())
	result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
		Resources: []ResourceDescriptor{settledLiveResource("i-mid", created)},
		From:      from,
		To:        to,
	})
	require.NoError(t, err)
	require.Len(t, result.Results, 1)
	got := result.Results[0]
	ends := plugin.recordedEnds()
	require.Len(t, ends, 1)
	assert.True(t, ends[0].Equal(to))
	span := cutoff.Sub(created)
	wantCalc := billed * float64(to.Sub(cutoff)) / float64(span)
	assert.InDelta(t, billed/span.Hours(), got.Hourly, 1e-12)
	assert.InDelta(t, wantCalc, got.CalculatedCost, 1e-9)
	assert.InDelta(t, billed+wantCalc, got.TotalCost, 1e-9)
}

func TestActualCost_ZeroRefusalAndNoDataAreNotCalculated(t *testing.T) {
	t.Parallel()

	from, to, _ := issueActualWindow()
	resource := settledLiveResource("i-zero", from.Add(-time.Hour))
	t.Run("billed zero", func(t *testing.T) {
		t.Parallel()
		plugin := &settledBillPlugin{fixed: 0, provenance: pbc.CostProvenance_COST_PROVENANCE_BILLED}
		eng := engineAt(plugin, false, issueNow())
		result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
			Resources: []ResourceDescriptor{resource},
			From:      from,
			To:        to,
		})
		require.NoError(t, err)
		require.Len(t, result.Results, 1)
		got := result.Results[0]
		assert.Zero(t, got.TotalCost)
		assert.Zero(t, got.CalculatedCost)
		assert.Empty(t, got.BilledThrough)
		assert.NotEqual(t, adapterEstimate, got.Adapter)
		assert.NotContains(t, got.Notes, "calculated")
		require.Len(t, plugin.recordedEnds(), 1)
		assert.True(t, plugin.recordedEnds()[0].Equal(to))
	})
	t.Run("refusal", func(t *testing.T) {
		t.Parallel()
		plugin := &settledBillPlugin{fail: status.Error(codes.Unavailable, "billing down")}
		eng := engineAt(plugin, false, issueNow())
		result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
			Resources: []ResourceDescriptor{resource},
			From:      from,
			To:        to,
		})
		require.NoError(t, err)
		require.NotEmpty(t, result.Errors)
		for _, got := range result.Results {
			assert.Zero(t, got.CalculatedCost)
			assert.NotContains(t, got.Notes, "calculated, not a bill")
		}
		require.Len(t, plugin.recordedEnds(), 1)
		assert.True(t, plugin.recordedEnds()[0].Equal(to))
	})
	t.Run("no data", func(t *testing.T) {
		t.Parallel()
		plugin := &settledBillPlugin{empty: true}
		eng := engineAt(plugin, false, issueNow())
		result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
			Resources: []ResourceDescriptor{resource},
			From:      from,
			To:        to,
		})
		require.NoError(t, err)
		for _, got := range result.Results {
			assert.Zero(t, got.CalculatedCost)
			assert.NotContains(t, got.Notes, "calculated, not a bill")
		}
		require.Len(t, plugin.recordedEnds(), 1)
		assert.True(t, plugin.recordedEnds()[0].Equal(to))
	})
}

func TestActualCost_SteadyBillMatchesTheFullWindow(t *testing.T) {
	t.Parallel()

	from, to, cutoff := issueActualWindow()
	const rate = 0.01
	plugin := &settledBillPlugin{rate: rate}
	eng := engineAt(plugin, false, issueNow())
	result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
		Resources: []ResourceDescriptor{settledLiveResource("i-list", from.Add(-time.Hour))},
		From:      from,
		To:        to,
	})
	require.NoError(t, err)
	require.Len(t, result.Results, 1)
	got := result.Results[0]
	require.Len(t, plugin.recordedEnds(), 1)
	assert.True(t, plugin.recordedEnds()[0].Equal(to))
	assert.InDelta(t, rate*to.Sub(from).Hours(), got.TotalCost, 1e-9)
	assert.InDelta(t, rate*cutoff.Sub(from).Hours(), got.BilledCost, 1e-9)
	assert.InDelta(t, rate, got.Hourly, 1e-12)
	assert.Positive(t, got.CalculatedCost)
}

func TestActualCost_BilledBasisOmitsTheTail(t *testing.T) {
	t.Parallel()

	from, to, _ := issueActualWindow()
	plugin := &settledBillPlugin{fixed: 2.7456}
	eng := engineAt(plugin, false, issueNow())
	result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
		Resources:  []ResourceDescriptor{settledLiveResource("i-billed", from.Add(-time.Hour))},
		From:       from,
		To:         to,
		BilledOnly: true,
	})
	require.NoError(t, err)
	require.Len(t, result.Results, 1)
	got := result.Results[0]
	assert.InDelta(t, 2.7456, got.TotalCost, 1e-9)
	assert.InDelta(t, 2.7456, got.BilledCost, 1e-9)
	assert.Zero(t, got.CalculatedCost)
	assert.Equal(t, "2026-12-14", got.BilledThrough)
	assert.NotContains(t, got.Notes, "calculated")
	assert.InDelta(t, got.TotalCost, SpendBasisMonthToDate.CostOf(got), 1e-12)
}

func TestActualCost_CacheSeparatesCutoffAndBasis(t *testing.T) {
	t.Parallel()

	from, to, _ := issueActualWindow()
	resource := settledLiveResource("i-cache", from.Add(-time.Hour))
	plugin := &settledBillPlugin{fixed: 2.7456}
	eng := engineAt(plugin, false, issueNow())
	eng.cache = newMockCache(true)
	request := ActualCostRequest{Resources: []ResourceDescriptor{resource}, From: from, To: to}
	first, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), request)
	require.NoError(t, err)
	eng.clock = func() time.Time { return issueNow().Add(24 * time.Hour) }
	second, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), request)
	require.NoError(t, err)
	assert.Len(t, plugin.recordedEnds(), 2)
	assert.NotEqual(t, first.Results[0].CalculatedCost, second.Results[0].CalculatedCost)

	billed, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
		Resources:  []ResourceDescriptor{resource},
		From:       from,
		To:         to,
		BilledOnly: true,
	})
	require.NoError(t, err)
	assert.Len(t, plugin.recordedEnds(), 3)
	assert.Zero(t, billed.Results[0].CalculatedCost)
	assert.InDelta(t, 2.7456, billed.Results[0].TotalCost, 1e-9)
}

func TestActualCostCacheKey_OmitsSettlementForASettledWindow(t *testing.T) {
	t.Parallel()

	from, to, cutoff := issueActualWindow()
	resource := settledLiveResource("i-key", from.Add(-time.Hour))
	extending := ActualCostRequest{
		Resources:     []ResourceDescriptor{resource},
		From:          from,
		To:            to,
		SettledCutoff: cutoff,
	}
	nextDay := extending
	nextDay.SettledCutoff = cutoff.AddDate(0, 0, 1)
	assert.NotEqual(t, generateActualCostCacheKey(extending), generateActualCostCacheKey(nextDay))

	billed := extending
	billed.BilledOnly = true
	assert.NotEqual(t, generateActualCostCacheKey(extending), generateActualCostCacheKey(billed))

	pastFrom := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	pastTo := time.Date(2026, 9, 8, 0, 0, 0, 0, time.UTC)
	past := ActualCostRequest{
		Resources:     []ResourceDescriptor{resource},
		From:          pastFrom,
		To:            pastTo,
		SettledCutoff: cutoff,
	}
	unstamped := past
	unstamped.SettledCutoff = time.Time{}
	assert.Equal(t, generateActualCostCacheKey(unstamped), generateActualCostCacheKey(past))

	exact := extending
	exact.ExactWindow = true
	plain := extending
	plain.SettledCutoff = time.Time{}
	assert.Equal(t, generateActualCostCacheKey(plain), generateActualCostCacheKey(exact))

	after := ActualCostRequest{
		Resources:     []ResourceDescriptor{resource},
		From:          cutoff.Add(time.Hour),
		To:            cutoff.Add(24 * time.Hour),
		SettledCutoff: cutoff,
	}
	afterPlain := after
	afterPlain.SettledCutoff = time.Time{}
	assert.NotEqual(t, generateActualCostCacheKey(afterPlain), generateActualCostCacheKey(after),
		"an estimate for a window with no settled time must not outlive its cutoff")
}

func TestActualCost_DeletionIsNotExtended(t *testing.T) {
	t.Parallel()

	from, to, cutoff := issueActualWindow()
	const billed = 2.7456
	t.Run("after the cutoff", func(t *testing.T) {
		t.Parallel()
		deleted := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
		resource := settledLiveResource("i-gone", from.Add(-time.Hour))
		resource.Properties[PropertyPulumiLastSeen] = deleted.Format(time.RFC3339)
		plugin := &settledBillPlugin{fixed: billed}
		eng := engineAt(plugin, false, issueNow())
		result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
			Resources: []ResourceDescriptor{resource},
			From:      from,
			To:        to,
		})
		require.NoError(t, err)
		require.Len(t, result.Results, 1)
		got := result.Results[0]
		wantCalc := billed * float64(deleted.Sub(cutoff)) / float64(cutoff.Sub(from))
		assert.InDelta(t, wantCalc, got.CalculatedCost, 1e-9)
		assert.InDelta(t, billed+wantCalc, got.TotalCost, 1e-9)
		assert.True(t, got.EndDate.Equal(deleted))
	})
	t.Run("last seen before the cutoff still asks for the whole bill", func(t *testing.T) {
		t.Parallel()
		seen := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
		resource := settledLiveResource("i-oldgone", from.Add(-time.Hour))
		resource.Properties[PropertyPulumiLastSeen] = seen.Format(time.RFC3339)
		plugin := &settledBillPlugin{fixed: billed}
		eng := engineAt(plugin, false, issueNow())
		result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
			Resources: []ResourceDescriptor{resource},
			From:      from,
			To:        to,
		})
		require.NoError(t, err)
		require.Len(t, result.Results, 1)
		got := result.Results[0]
		ends := plugin.recordedEnds()
		require.Len(t, ends, 1)
		assert.True(t, ends[0].Equal(to), "plugin end %s", ends[0])
		assert.InDelta(t, billed, got.TotalCost, 1e-9)
		assert.Zero(t, got.CalculatedCost)
		assert.NotContains(t, got.Notes, "calculated")
	})
}

func TestActualCost_DailySeriesFeedsGroupBy(t *testing.T) {
	t.Parallel()

	from, to, _ := issueActualWindow()
	plugin := &settledBillPlugin{fixed: 2.7456}
	eng := engineAt(plugin, false, issueNow())
	result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
		Resources: []ResourceDescriptor{settledLiveResource("i-days", from.Add(-time.Hour))},
		From:      from,
		To:        to,
	})
	require.NoError(t, err)
	require.Len(t, result.Results, 1)
	got := result.Results[0]
	require.Len(t, got.DailyCosts, 14)
	require.Len(t, got.DailyCostEstimated, 14)
	for i := range 11 {
		assert.False(t, got.DailyCostEstimated[i])
	}
	for i := 11; i < 14; i++ {
		assert.True(t, got.DailyCostEstimated[i])
	}
	// The plugin stamped eleven real days. A one-bucket window total must not
	// be what filled them: the first day is that day's share, and the tail is
	// the billed rate rather than another even split of the whole total.
	assert.InDelta(t, 2.7456/11, got.DailyCosts[0], 1e-12)
	assert.NotEqual(t, got.DailyCosts[0], got.DailyCosts[13])
	periods, _ := groupResultsByPeriod([]CostResult{got}, GroupByDaily)
	assert.Contains(t, periods, "2026-12-04")
	assert.Contains(t, periods, "2026-12-17")
	assert.InDelta(t, got.DailyCosts[0], periods["2026-12-04"]["aws"], 1e-12)
	months, _ := groupResultsByPeriod([]CostResult{got}, GroupByMonthly)
	assert.Contains(t, months, "2026-12")
}

func TestActualCost_OneWindowBucketIsNotGroupedAsADay(t *testing.T) {
	t.Parallel()

	from, to, _ := issueActualWindow()
	plugin := &settledBillPlugin{
		fixed: 2.7456,
	}
	plugin.oneTotal = true
	eng := engineAt(plugin, false, issueNow())
	// Rebuild the plugin response by asking the engine, then confirm group-by
	// did not invent a day from a single window total. The plugin above sends
	// no observations; the single-bucket case is covered by settleActualCost.
	result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
		Resources: []ResourceDescriptor{settledLiveResource("i-bucket", from.Add(-time.Hour))},
		From:      from,
		To:        to,
	})
	require.NoError(t, err)
	require.Len(t, result.Results, 1)
	assert.Empty(t, result.Results[0].DailyCosts)
	periods, _ := groupResultsByPeriod(result.Results, GroupByDaily)
	require.Len(t, periods, 1)
	assert.Contains(t, periods, "2026-12-04 to 2026-12-17", "a window total is not one day's cost")
	months, _ := groupResultsByPeriod(result.Results, GroupByMonthly)
	assert.Contains(t, months, "2026-12")
}

func TestActualCost_ExactWindowKeepsThePluginWindow(t *testing.T) {
	t.Parallel()

	from, to, _ := issueActualWindow()
	plugin := &settledBillPlugin{fixed: 2.7456}
	eng := engineAt(plugin, false, issueNow())
	result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
		Resources:               []ResourceDescriptor{settledLiveResource("i-exact", from.Add(-time.Hour))},
		From:                    from,
		To:                      to,
		ExactWindow:             true,
		RetainDailyObservations: true,
		SkipStateEstimate:       true,
	})
	require.NoError(t, err)
	require.Len(t, result.Results, 1)
	got := result.Results[0]
	ends := plugin.recordedEnds()
	require.Len(t, ends, 1)
	assert.True(t, ends[0].Equal(to), "plugin end %s", ends[0])
	assert.InDelta(t, 2.7456, got.TotalCost, 1e-9)
	assert.Zero(t, got.CalculatedCost)
	assert.Empty(t, got.BilledThrough)
	assert.NotContains(t, got.Notes, "calculated")
	require.NotEmpty(t, got.DailyObservations)
	for _, observation := range got.DailyObservations {
		assert.False(t, observation.Estimated)
		assert.True(t, observation.Timestamp.Before(to))
	}
}

func TestLookupBilledRate_DoesNotUseCalculatedCost(t *testing.T) {
	t.Parallel()

	plugin := &settledBillPlugin{rate: 0.1}
	eng := engineAt(plugin, false, issueNow())
	resource := settledLiveResource("i-rate", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	rate, detail := lookupBilledRate(context.Background(), eng, resource, issueNow())
	require.Nil(t, detail)
	require.NotNil(t, rate)
	_, today := billedWindowFor(issueNow())
	ends := plugin.recordedEnds()
	require.NotEmpty(t, ends)
	assert.True(t, ends[0].Equal(today), "billed lookup end %s, want %s", ends[0], today)
	assert.InDelta(t, 0.1*hoursPerMonth, rate.monthly, 1e-6)
}

func TestActualCost_OverviewMatchesCostActual(t *testing.T) {
	t.Parallel()

	from, to, cutoff := issueActualWindow()
	tests := map[string]time.Time{
		"created before the window":     from.Add(-time.Hour),
		"created in the settled part":   from.Add(50 * time.Hour),
		"created after the cutoff":      cutoff.Add(3 * time.Hour),
		"created exactly at the cutoff": cutoff,
	}
	for name, created := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			resource := settledLiveResource("i-same", created)
			actual, err := engineAt(&settledBillPlugin{fixed: 9}, false, issueNow()).
				GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
					Resources: []ResourceDescriptor{resource}, From: from, To: to,
				})
			require.NoError(t, err)
			require.Len(t, actual.Results, 1)

			row := OverviewRow{URN: resource.ID, Type: resource.Type, CreatedAt: &created}
			rowErr := enrichActualCost(context.Background(), &row,
				engineAt(&settledBillPlugin{fixed: 9}, false, issueNow()), resource, DateRange{Start: from, End: to})
			require.Nil(t, rowErr)
			require.NotNil(t, row.ActualCost)
			assert.InDelta(t, actual.Results[0].TotalCost, row.ActualCost.MTDCost, 1e-9)
			assert.InDelta(t, actual.Results[0].CalculatedCost, row.ActualCost.CalculatedCost, 1e-9)
			assert.Equal(t, actual.Results[0].Adapter == adapterEstimate, row.actualFromEstimate)
			assert.Equal(t, created.Before(cutoff), row.ActualCost.CalculatedCost != 0)
		})
	}
}

func TestActualCost_WindowWithNoSettledTime(t *testing.T) {
	t.Parallel()

	_, to, cutoff := issueActualWindow()
	window := ActualCostRequest{From: cutoff.Add(time.Hour), To: to}

	t.Run("an estimate comes before a bill that is still posting", func(t *testing.T) {
		t.Parallel()
		for _, batch := range []bool{false, true} {
			plugin := &settledBillPlugin{fixed: 0.01}
			request := window
			request.Resources = []ResourceDescriptor{settledLiveResource("i-recent", cutoff.Add(-48*time.Hour))}
			got, err := engineAt(plugin, batch, issueNow()).
				GetActualCostWithOptionsAndErrors(context.Background(), request)
			require.NoError(t, err)
			require.Len(t, got.Results, 1)
			assert.Equal(t, adapterEstimate, got.Results[0].Adapter)
			assert.Len(t, plugin.recordedEnds(), 1)
		}
	})

	t.Run("without an estimate the plugin is asked and the row says so", func(t *testing.T) {
		t.Parallel()
		plugin := &settledBillPlugin{fixed: 0.01}
		request := window
		resource := settledLiveResource("i-nocreated", cutoff)
		delete(resource.Properties, PropertyPulumiCreated)
		request.Resources = []ResourceDescriptor{resource}
		got, err := engineAt(plugin, false, issueNow()).
			GetActualCostWithOptionsAndErrors(context.Background(), request)
		require.NoError(t, err)
		require.Len(t, got.Results, 1)
		assert.InDelta(t, 0.01, got.Results[0].TotalCost, 1e-12)
		assert.Contains(t, got.Results[0].Notes, noteStillPosting)
		ends := plugin.recordedEnds()
		require.Len(t, ends, 1)
		assert.True(t, ends[0].Equal(to))
	})
}

func TestActualCost_BilledBasisNeverReturnsAnEstimate(t *testing.T) {
	t.Parallel()

	from, to, cutoff := issueActualWindow()
	for name, created := range map[string]time.Time{
		"billed zero in the settled part": from.Add(-time.Hour),
		"created after the cutoff":        cutoff.Add(3 * time.Hour),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := engineAt(&settledBillPlugin{}, false, issueNow()).
				GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
					Resources:  []ResourceDescriptor{settledLiveResource("i-billed", created)},
					From:       from,
					To:         to,
					BilledOnly: true,
				})
			require.NoError(t, err)
			for _, result := range got.Results {
				assert.NotEqual(t, adapterEstimate, result.Adapter)
				assert.Zero(t, result.TotalCost)
			}
		})
	}
}

func TestAggregateResults_KeepsTheCalculatedPart(t *testing.T) {
	t.Parallel()

	daily := CostResult{
		TotalCost: 3, BilledCost: 2, CalculatedCost: 1, BilledThrough: "2026-12-14", Hourly: 0.5,
		DailyCosts: []float64{2, 1}, DailyCostEstimated: []bool{false, true},
	}
	total := CostResult{
		TotalCost: 5, BilledCost: 4, CalculatedCost: 1, BilledThrough: "2026-12-14", Hourly: 0.25, DayRate: 6,
	}

	group := AggregateResultsInternal([]CostResult{daily, daily}, "aws")
	assert.Equal(t, []float64{4, 2}, group.DailyCosts)
	assert.Equal(t, []bool{false, true}, group.DailyCostEstimated)

	mixed := AggregateResultsInternal([]CostResult{daily, total}, "aws")
	assert.InDelta(t, 6, mixed.BilledCost, 1e-12)
	assert.InDelta(t, 2, mixed.CalculatedCost, 1e-12)
	assert.NotEmpty(t, ActualCostWarnings([]CostResult{mixed}), "a group keeps the warning")
	assert.Empty(t, mixed.DailyCosts, "a partial series would not add up to the total")
	assert.InDelta(t, 18, mixed.DayRate, 1e-12)
}

func TestAggregateResults_KeepsThePluginEstimate(t *testing.T) {
	t.Parallel()

	bill := CostResult{TotalCost: 2, BilledCost: 2}
	estimate := CostResult{TotalCost: 3, EstimatedCost: 3, PluginEstimated: true}
	free := CostResult{PluginEstimated: true}

	group := AggregateResultsInternal([]CostResult{bill, estimate, estimate}, "aws")
	assert.InDelta(t, 6, group.EstimatedCost, 1e-12)
	assert.True(t, group.PluginEstimated)

	assert.True(
		t,
		AggregateResultsInternal([]CostResult{bill, free}, "aws").PluginEstimated,
		"a $0 estimate keeps the mark",
	)
	assert.False(t, AggregateResultsInternal([]CostResult{bill, bill}, "aws").PluginEstimated)
}

func TestGetWindowCost_IsNotCalculated(t *testing.T) {
	t.Parallel()

	from, to, _ := issueActualWindow()
	plugin := &settledBillPlugin{fixed: 2.7456}
	got, err := engineAt(plugin, false, issueNow()).GetWindowCost(
		context.Background(), []ResourceDescriptor{settledLiveResource("i-node", from.Add(-time.Hour))}, from, to,
	)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.InDelta(t, 2.7456, got[0].TotalCost, 1e-12)
	ends := plugin.recordedEnds()
	require.Len(t, ends, 1)
	assert.True(t, ends[0].Equal(to))
}

func TestActualCost_BilledBasisLeavesOutPluginEstimates(t *testing.T) {
	t.Parallel()

	from, to, _ := issueActualWindow()
	for _, batch := range []bool{false, true} {
		plugin := &settledBillPlugin{fixed: 4, provenance: pbc.CostProvenance_COST_PROVENANCE_ESTIMATED}
		got, err := engineAt(plugin, batch, issueNow()).
			GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
				Resources:  []ResourceDescriptor{settledLiveResource("i-est", from.Add(-time.Hour))},
				From:       from,
				To:         to,
				BilledOnly: true,
			})
		require.NoError(t, err)
		assert.Empty(t, got.Results)
	}
}

func TestActualCost_PluginEstimateIsNotCalledBilled(t *testing.T) {
	t.Parallel()

	from, to, _ := issueActualWindow()
	const rate = 0.01
	plugin := &settledBillPlugin{rate: rate, provenance: pbc.CostProvenance_COST_PROVENANCE_ESTIMATED}
	got, err := engineAt(plugin, false, issueNow()).
		GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
			Resources: []ResourceDescriptor{settledLiveResource("i-est", from.Add(-time.Hour))},
			From:      from,
			To:        to,
		})
	require.NoError(t, err)
	require.Len(t, got.Results, 1)
	result := got.Results[0]
	assert.InDelta(t, rate*to.Sub(from).Hours(), result.TotalCost, 1e-9, "the whole window is priced")
	assert.Equal(t, CostProvenanceEstimated, result.Provenance)
	assert.Zero(t, result.BilledCost)
	assert.Empty(t, result.BilledThrough)
	assert.NotContains(t, result.Notes, "Billed through")
}

func TestActualCost_DailyGroupsUseUTCDays(t *testing.T) {
	t.Parallel()

	zone := time.FixedZone("CST", -6*60*60)
	from := time.Date(2026, 11, 30, 20, 0, 0, 0, zone)
	periods, _ := groupResultsByPeriod([]CostResult{{
		ResourceType: "aws:ec2/instance:Instance", StartDate: from, TotalCost: 3, DailyCosts: []float64{1, 2},
	}}, GroupByDaily)
	assert.Contains(t, periods, "2026-12-01")
	assert.Contains(t, periods, "2026-12-02")
	assert.NotContains(t, periods, "2026-11-30")
}
