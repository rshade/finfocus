// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/proto"
)

// issueActualWindow is the run checked by hand in issue 2560:
// 2026-12-04 through 2026-12-17 01:40 UTC. The settled cutoff for that
// instant is 2026-12-15 00:00 UTC, eleven whole days of bill.
func issueActualWindow() (time.Time, time.Time, time.Time) {
	from := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 17, 1, 40, 0, 0, time.UTC)
	cutoff := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	return from, to, cutoff
}

func TestSettledCutoff_LastMidnightAtLeast48Hours(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 17, 1, 40, 0, 0, time.UTC)
	assert.Equal(t, time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), SettledCutoff(now))

	// A midnight exactly 48 hours before now is settled. One second earlier
	// drops back to the previous midnight.
	exact := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	assert.Equal(t, time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), SettledCutoff(exact))
	assert.Equal(t, time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC), SettledCutoff(exact.Add(-time.Second)))

	local := time.Date(2026, 12, 16, 19, 40, 0, 0, time.FixedZone("CST", -6*60*60))
	assert.True(t, SettledCutoff(local).Equal(time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)))
}

func TestSettleActualCost_IssueSample(t *testing.T) {
	t.Parallel()

	from, to, cutoff := issueActualWindow()
	billedSpan := cutoff.Sub(from)
	tailSpan := to.Sub(cutoff)
	cases := []struct {
		name       string
		billed     float64
		shownCalc  float64
		shownTotal float64
	}{
		{name: "t3.micro", billed: 2.7456, shownCalc: 0.5166, shownTotal: 3.2622},
		{name: "t2.micro", billed: 3.0624, shownCalc: 0.5762, shownTotal: 3.6386},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := settleActualCost(actualSettlement{
				Total:         tc.billed,
				RequestedFrom: from,
				RequestedTo:   to,
				CoveredFrom:   from,
				CoveredTo:     cutoff,
				Cutoff:        cutoff,
			})
			wantCalc := tc.billed * float64(tailSpan) / float64(billedSpan)
			assert.InDelta(t, tc.billed, got.BilledCost, 1e-9)
			assert.InDelta(t, wantCalc, got.CalculatedCost, 1e-9)
			assert.InDelta(t, tc.billed+wantCalc, got.TotalCost, 1e-9)
			assert.InDelta(t, tc.shownCalc, got.CalculatedCost, 0.0001)
			assert.InDelta(t, tc.shownTotal, got.TotalCost, 0.0001)
			assert.True(t, got.Calculated)
			assert.Equal(t, cutoff, got.BilledThrough)
			assert.InDelta(t, tc.billed/billedSpan.Hours(), got.Hourly, 1e-12)
			assert.InDelta(t, got.Hourly*hoursPerMonth, got.Monthly, 1e-9)
			assert.Contains(t, got.Notes, "Actual cost from 2026-12-04 to 2026-12-17")
			assert.Contains(t, got.Notes, "Billed through 2026-12-14; the rest is calculated, not a bill.")
			assert.Nil(t, got.DailyCosts)
			assert.Nil(t, got.DailyCostEstimated)
			assert.InDelta(t, got.Hourly*hoursPerDay, got.DayRate, 1e-12)
		})
	}
}

func TestSettleActualCost_WindowEndsBeforeCutoff(t *testing.T) {
	t.Parallel()

	from := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 9, 8, 0, 0, 0, 0, time.UTC)
	_, _, cutoff := issueActualWindow()
	got := settleActualCost(actualSettlement{
		Total:         10,
		RequestedFrom: from,
		RequestedTo:   to,
		CoveredFrom:   from,
		CoveredTo:     to,
		Cutoff:        cutoff,
	})
	assert.InDelta(t, 10.0, got.TotalCost, 1e-9)
	assert.Zero(t, got.BilledCost)
	assert.Zero(t, got.CalculatedCost)
	assert.True(t, got.BilledThrough.IsZero())
	assert.False(t, got.Calculated)
	assert.Equal(t, to, got.End)
	assert.Contains(t, got.Notes, "Actual cost from 2026-09-01 to 2026-09-08")
	assert.NotContains(t, got.Notes, "calculated")
	assert.NotContains(t, got.Notes, "Billed through")
	assert.Nil(t, got.DailyCosts)
	assert.InDelta(t, 10.0/to.Sub(from).Hours()*hoursPerDay, got.DayRate, 1e-12)
	assert.InDelta(t, 10.0/to.Sub(from).Hours(), got.Hourly, 1e-12)
}

func TestSettleActualCost_WindowStartsAfterCutoffKeepsPluginTotal(t *testing.T) {
	t.Parallel()

	_, _, cutoff := issueActualWindow()
	from := cutoff.Add(24 * time.Hour)
	to := from.Add(24 * time.Hour)
	const total = 50.0
	got := settleActualCost(actualSettlement{
		Total:         total,
		RequestedFrom: from,
		RequestedTo:   to,
		CoveredFrom:   from,
		CoveredTo:     to,
		Cutoff:        cutoff,
	})
	assert.InDelta(t, total, got.TotalCost, 1e-9)
	assert.Zero(t, got.CalculatedCost)
	assert.False(t, got.Calculated)
	assert.True(t, got.BilledThrough.IsZero())
	assert.InDelta(t, total/24.0, got.Hourly, 1e-12)
	assert.NotContains(t, got.Notes, "calculated")
}

func TestSettleActualCost_CreatedInsideSettledSpan(t *testing.T) {
	t.Parallel()

	from, to, cutoff := issueActualWindow()
	created := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	const billed = 1.2
	got := settleActualCost(actualSettlement{
		Total:         billed,
		RequestedFrom: from,
		RequestedTo:   to,
		CoveredFrom:   created,
		CoveredTo:     cutoff,
		Cutoff:        cutoff,
	})
	billedSpan := cutoff.Sub(created)
	tailSpan := to.Sub(cutoff)
	wantCalc := billed * float64(tailSpan) / float64(billedSpan)
	assert.InDelta(t, wantCalc, got.CalculatedCost, 1e-9)
	assert.InDelta(t, billed+wantCalc, got.TotalCost, 1e-9)
	assert.InDelta(t, billed/billedSpan.Hours(), got.Hourly, 1e-12)
	assert.True(t, got.Calculated)
}

func TestSettleActualCost_BilledZeroIsNotCalculated(t *testing.T) {
	t.Parallel()

	from, to, cutoff := issueActualWindow()
	got := settleActualCost(actualSettlement{
		Total:         0,
		RequestedFrom: from,
		RequestedTo:   to,
		CoveredFrom:   from,
		CoveredTo:     cutoff,
		Cutoff:        cutoff,
	})
	assert.Zero(t, got.TotalCost)
	assert.Zero(t, got.BilledCost)
	assert.Zero(t, got.CalculatedCost)
	assert.False(t, got.Calculated)
	assert.True(t, got.BilledThrough.IsZero())
	assert.NotContains(t, got.Notes, "calculated")
	assert.Nil(t, got.DailyCosts)
	assert.Zero(t, got.DayRate)
	assert.Zero(t, got.Hourly)
}

func TestSettleActualCost_ListPriceKeepsTheFullWindowTotal(t *testing.T) {
	t.Parallel()

	from, to, cutoff := issueActualWindow()
	const rate = 0.01
	billedHours := cutoff.Sub(from).Hours()
	got := settleActualCost(actualSettlement{
		Total:         rate * billedHours,
		RequestedFrom: from,
		RequestedTo:   to,
		CoveredFrom:   from,
		CoveredTo:     cutoff,
		Cutoff:        cutoff,
	})
	assert.InDelta(t, rate*to.Sub(from).Hours(), got.TotalCost, 1e-9)
	assert.InDelta(t, rate, got.Hourly, 1e-12)
	assert.True(t, got.Calculated)
}

func TestSettleActualCost_BilledOnlyStopsAtTheCutoff(t *testing.T) {
	t.Parallel()

	from, to, cutoff := issueActualWindow()
	const billed = 2.7456
	got := settleActualCost(actualSettlement{
		Total:         billed,
		RequestedFrom: from,
		RequestedTo:   to,
		CoveredFrom:   from,
		CoveredTo:     cutoff,
		Cutoff:        cutoff,
		BilledOnly:    true,
	})
	assert.InDelta(t, billed, got.TotalCost, 1e-9)
	assert.InDelta(t, billed, got.BilledCost, 1e-9)
	assert.Zero(t, got.CalculatedCost)
	assert.False(t, got.Calculated)
	assert.Equal(t, cutoff, got.BilledThrough)
	assert.Equal(t, cutoff, got.End)
	assert.Contains(t, got.Notes, "Actual cost from 2026-12-04 to 2026-12-15")
	assert.Contains(t, got.Notes, "Billed through 2026-12-14.")
	assert.NotContains(t, got.Notes, "calculated")
	assert.InDelta(t, billed/cutoff.Sub(from).Hours(), got.Hourly, 1e-12)
}

func TestSettleActualCost_DeletionStopsTheExtension(t *testing.T) {
	t.Parallel()

	from, to, cutoff := issueActualWindow()
	t.Run("after the cutoff", func(t *testing.T) {
		t.Parallel()
		deleted := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
		const billed = 2.7456
		got := settleActualCost(actualSettlement{
			Total:         billed,
			RequestedFrom: from,
			RequestedTo:   to,
			CoveredFrom:   from,
			CoveredTo:     cutoff,
			Cutoff:        cutoff,
			ResourceEnd:   deleted,
		})
		tail := deleted.Sub(cutoff)
		wantCalc := billed * float64(tail) / float64(cutoff.Sub(from))
		assert.InDelta(t, wantCalc, got.CalculatedCost, 1e-9)
		assert.InDelta(t, billed+wantCalc, got.TotalCost, 1e-9)
		assert.Equal(t, deleted, got.End)
		assert.True(t, got.Calculated)
	})
	t.Run("at or before the cutoff", func(t *testing.T) {
		t.Parallel()
		seen := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
		const billed = 1.5
		got := settleActualCost(actualSettlement{
			Total:         billed,
			RequestedFrom: from,
			RequestedTo:   to,
			CoveredFrom:   from,
			CoveredTo:     cutoff,
			Cutoff:        cutoff,
			ResourceEnd:   seen,
		})
		assert.InDelta(t, billed, got.TotalCost, 1e-9)
		assert.InDelta(t, billed, got.BilledCost, 1e-9)
		assert.False(t, got.Calculated)
		assert.Zero(t, got.CalculatedCost)
		assert.Equal(t, cutoff, got.End)
		assert.NotContains(t, got.Notes, "calculated")
	})
}

func TestSettleActualCost_OneWindowBucketIsNotADay(t *testing.T) {
	t.Parallel()

	from, to, cutoff := issueActualWindow()
	const billed = 2.7456
	got := settleActualCost(actualSettlement{
		Total: billed,
		Observations: []DailyObservation{{
			Timestamp: from,
			Cost:      billed,
			Currency:  "USD",
		}},
		RequestedFrom: from,
		RequestedTo:   to,
		CoveredFrom:   from,
		CoveredTo:     cutoff,
		Cutoff:        cutoff,
	})
	assert.Nil(t, got.DailyCosts)
	assert.Nil(t, got.DailyCostEstimated)
	assert.InDelta(t, got.Hourly*hoursPerDay, got.DayRate, 1e-12)
	assert.True(t, got.Calculated)
}

func TestSettleActualCost_OneDayWindowKeepsThatDay(t *testing.T) {
	t.Parallel()

	from := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	got := settleActualCost(actualSettlement{
		Total: 5,
		Observations: []DailyObservation{{
			Timestamp: from,
			Cost:      5,
			Currency:  "USD",
		}},
		RequestedFrom: from,
		RequestedTo:   to,
		CoveredFrom:   from,
		CoveredTo:     to,
		Cutoff:        time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
	})
	assert.Equal(t, []float64{5}, got.DailyCosts)
	assert.Equal(t, []bool{false}, got.DailyCostEstimated)
	assert.Zero(t, got.DayRate)
	assert.False(t, got.Calculated)
}

func TestSettleActualCost_DailySeriesMarksEstimatedDays(t *testing.T) {
	t.Parallel()

	from, to, cutoff := issueActualWindow()
	const perDay = 0.2496
	observations := make([]DailyObservation, 0, 11)
	for day := from; day.Before(cutoff); day = day.AddDate(0, 0, 1) {
		observations = append(observations, DailyObservation{
			Timestamp: day,
			Cost:      perDay,
			Currency:  "USD",
		})
	}
	const billed = perDay * 11
	got := settleActualCost(actualSettlement{
		Total:         billed,
		Observations:  observations,
		RequestedFrom: from,
		RequestedTo:   to,
		CoveredFrom:   from,
		CoveredTo:     cutoff,
		Cutoff:        cutoff,
	})
	requireDailyLen := 14 // Dec 4 through the partial Dec 17
	assert.Len(t, got.DailyCosts, requireDailyLen)
	assert.Len(t, got.DailyCostEstimated, requireDailyLen)
	hourly := billed / cutoff.Sub(from).Hours()
	for i := range 11 {
		assert.InDelta(t, perDay, got.DailyCosts[i], 1e-12)
		assert.False(t, got.DailyCostEstimated[i])
	}
	assert.InDelta(t, hourly*hoursPerDay, got.DailyCosts[11], 1e-12)
	assert.InDelta(t, hourly*hoursPerDay, got.DailyCosts[12], 1e-12)
	partial := time.Date(2026, 12, 17, 1, 40, 0, 0, time.UTC).Sub(time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC))
	assert.InDelta(t, hourly*partial.Hours(), got.DailyCosts[13], 1e-12)
	assert.True(t, got.DailyCostEstimated[11])
	assert.True(t, got.DailyCostEstimated[12])
	assert.True(t, got.DailyCostEstimated[13])
	assert.Zero(t, got.DayRate)
}

func TestSettleActualCost_SameDayBucketsOfALongWindowAreNotDaily(t *testing.T) {
	t.Parallel()

	from, to, cutoff := issueActualWindow()
	got := settleActualCost(actualSettlement{
		Total: 2,
		Observations: []DailyObservation{
			{Timestamp: from, Cost: 1.25, Currency: "USD"},
			{Timestamp: from.Add(time.Hour), Cost: 0.75, Currency: "USD"},
		},
		RequestedFrom: from,
		RequestedTo:   to,
		CoveredFrom:   from,
		CoveredTo:     cutoff,
		Cutoff:        cutoff,
	})
	assert.Nil(t, got.DailyCosts)
	assert.InDelta(t, got.Hourly*hoursPerDay, got.DayRate, 1e-12)
}

func TestSettleActualCost_EstimatedPluginDayIsMarked(t *testing.T) {
	t.Parallel()

	from, to, cutoff := issueActualWindow()
	got := settleActualCost(actualSettlement{
		Total:         3,
		RequestedFrom: from,
		RequestedTo:   to,
		CoveredFrom:   from,
		CoveredTo:     cutoff,
		Cutoff:        cutoff,
		Observations: []DailyObservation{
			{Timestamp: from, Cost: 1},
			{Timestamp: from.AddDate(0, 0, 1), Cost: 2, Estimated: true},
		},
	})
	require.Len(t, got.DailyCostEstimated, 14)
	assert.False(t, got.DailyCostEstimated[0])
	assert.True(t, got.DailyCostEstimated[1])
}

const testIssueDailyCost = 0.2496

func makeDailyObservations(start time.Time, days int) []DailyObservation {
	obs := make([]DailyObservation, 0, days)
	for i := range days {
		obs = append(obs, DailyObservation{
			Timestamp: start.AddDate(0, 0, i),
			Cost:      testIssueDailyCost,
			Currency:  "USD",
			Billed:    true,
		})
	}
	return obs
}

func TestSettleActualCost_MidDayStartWithWholeDayRows(t *testing.T) {
	t.Parallel()

	// Issue #2602 evidence: finfocus-demo dev demo-instance, --to 2026-12-17, aws-ce v0.1.6.
	// 10 whole UTC days (Dec 7..16) at $0.2496/day = $2.496 total, $0.0104/hr, $7.592/month.
	dayStart := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	const perDay = testIssueDailyCost
	const total = perDay * 10
	const wantHourly = 0.0104
	const wantMonthly = 7.592
	obs := makeDailyObservations(dayStart, 10)
	created := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name string
		from time.Time
	}{
		{name: "midnight UTC", from: dayStart},
		{name: "06:00 UTC (US Central midnight)", from: dayStart.Add(6 * time.Hour)},
		{name: "18:00 UTC", from: dayStart.Add(18 * time.Hour)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := settleActualCost(actualSettlement{
				Total:         total,
				Observations:  obs,
				RequestedFrom: tt.from,
				RequestedTo:   to,
				CoveredFrom:   tt.from,
				CoveredTo:     to,
				CreatedAt:     created,
			})
			assert.InDelta(t, wantHourly, got.Hourly, 1e-6)
			assert.InDelta(t, wantMonthly, got.Monthly, 1e-3)
			assert.InDelta(t, total, got.TotalCost, 1e-9)
		})
	}
}

func TestSettleActualCost_MidDayStartPreservesPartialAndHourlyRates(t *testing.T) {
	t.Parallel()

	dayStart := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	midDay := dayStart.Add(6 * time.Hour)
	const perDay = testIssueDailyCost
	const hourlyRate = 0.0104
	const wantMonthly = 7.592

	t.Run("resource created inside first UTC day", func(t *testing.T) {
		t.Parallel()
		firstDayPartial := hourlyRate * 18 // only ran 18 hours on Dec 7
		obs := append(
			[]DailyObservation{{Timestamp: dayStart, Cost: firstDayPartial, Currency: "USD", Billed: true}},
			makeDailyObservations(dayStart.AddDate(0, 0, 1), 9)...,
		)
		got := settleActualCost(actualSettlement{
			Total:         firstDayPartial + 9*perDay,
			Observations:  obs,
			RequestedFrom: dayStart,
			RequestedTo:   to,
			CoveredFrom:   midDay,
			CoveredTo:     to,
			CreatedAt:     midDay,
		})
		assert.InDelta(t, hourlyRate, got.Hourly, 1e-6)
		assert.InDelta(t, wantMonthly, got.Monthly, 1e-3)
	})

	t.Run("resource without createdAt but partial first day", func(t *testing.T) {
		t.Parallel()
		firstDayPartial := hourlyRate * 18
		obs := append(
			[]DailyObservation{{Timestamp: dayStart, Cost: firstDayPartial, Currency: "USD", Billed: true}},
			makeDailyObservations(dayStart.AddDate(0, 0, 1), 9)...,
		)
		got := settleActualCost(actualSettlement{
			Total:         firstDayPartial + 9*perDay,
			Observations:  obs,
			RequestedFrom: midDay,
			RequestedTo:   to,
			CoveredFrom:   midDay,
			CoveredTo:     to,
		})
		assert.InDelta(t, hourlyRate, got.Hourly, 1e-6)
		assert.InDelta(t, wantMonthly, got.Monthly, 1e-3)
	})

	t.Run("hourly plugin timestamps starting at mid-day", func(t *testing.T) {
		t.Parallel()
		// First day billed hourly starting at 06:00Z, even if total equals a full day.
		obs := []DailyObservation{
			{Timestamp: midDay, Cost: perDay, Currency: "USD", Billed: true},
			{Timestamp: dayStart.AddDate(0, 0, 1), Cost: perDay, Currency: "USD", Billed: true},
			{Timestamp: dayStart.AddDate(0, 0, 2), Cost: perDay, Currency: "USD", Billed: true},
		}
		threeDayEnd := dayStart.AddDate(0, 0, 3)
		got := settleActualCost(actualSettlement{
			Total:         3 * perDay,
			Observations:  obs,
			RequestedFrom: midDay,
			RequestedTo:   threeDayEnd,
			CoveredFrom:   midDay,
			CoveredTo:     threeDayEnd,
		})
		wantHourly := (3 * perDay) / threeDayEnd.Sub(midDay).Hours()
		assert.InDelta(t, wantHourly, got.Hourly, 1e-9)
	})

	t.Run("mid-day start past cutoff uses full-day rate for calculated tail", func(t *testing.T) {
		t.Parallel()
		cutoff := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
		tailTo := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
		obs := makeDailyObservations(dayStart, 8) // Dec 7..14
		const billed = 8 * perDay
		got := settleActualCost(actualSettlement{
			Total:         billed,
			Observations:  obs,
			RequestedFrom: midDay,
			RequestedTo:   tailTo,
			CoveredFrom:   midDay,
			CoveredTo:     cutoff,
			Cutoff:        cutoff,
		})
		assert.InDelta(t, hourlyRate, got.Hourly, 1e-6)
		assert.InDelta(t, wantMonthly, got.Monthly, 1e-3)
		assert.InDelta(t, 2*perDay, got.CalculatedCost, 1e-6)
	})
}

func TestApplyActualSettlement_MidDayStartUsesCreationTime(t *testing.T) {
	t.Parallel()

	dayStart := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	midDay := dayStart.Add(6 * time.Hour)
	to := dayStart.AddDate(0, 0, 10)
	const total = testIssueDailyCost * 10

	tests := []struct {
		name       string
		properties map[string]any
		wantHours  float64
	}{
		{
			name:       "created inside the first day counts from creation",
			properties: map[string]any{PropertyPulumiCreated: midDay.Format(time.RFC3339)},
			wantHours:  234,
		},
		{
			name: "imported resource ignores its import time",
			properties: map[string]any{
				PropertyPulumiCreated:  midDay.Format(time.RFC3339),
				PropertyPulumiExternal: "true",
			},
			wantHours: 240,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := &CostResult{TotalCost: total, DailyObservations: makeDailyObservations(dayStart, 10)}
			applyActualSettlement(result, ResourceDescriptor{Properties: tt.properties},
				ActualCostRequest{From: midDay, To: to}, midDay, to)
			assert.InDelta(t, total/tt.wantHours, result.Hourly, 1e-9)
		})
	}
}

func TestSettleActualCost_PartialLastDayIsNotAFullDay(t *testing.T) {
	t.Parallel()

	const hourlyRate = 0.0104
	dayStart := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	from := dayStart.Add(6 * time.Hour)
	to := dayStart.AddDate(0, 0, 2).Add(time.Hour)
	obs := makeDailyObservations(dayStart, 3)
	obs[0].Cost = hourlyRate * 18
	obs[2].Cost = hourlyRate

	got := settleActualCost(actualSettlement{
		Total:         hourlyRate * 43,
		Observations:  obs,
		RequestedFrom: from,
		RequestedTo:   to,
		CoveredFrom:   from,
		CoveredTo:     to,
	})
	assert.InDelta(t, hourlyRate, got.Hourly, 1e-9)
}

func TestApplyActualSettlement_PluginEstimateSplit(t *testing.T) {
	t.Parallel()

	day1 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	day2 := day1.AddDate(0, 0, 1)
	day3 := day1.AddDate(0, 0, 2)
	cutoff := day3
	to := day3.AddDate(0, 0, 1)

	tests := []struct {
		name              string
		result            CostResult
		cutoff            time.Time
		wantEstimated     float64
		wantBilled        float64
		wantCalculated    float64
		wantPluginEstFlag bool
	}{
		{
			name: "plugin estimated full row without observations",
			result: CostResult{
				TotalCost:  14.10,
				Provenance: CostProvenanceEstimated,
			},
			cutoff:            cutoff,
			wantEstimated:     14.10,
			wantPluginEstFlag: true,
		},
		{
			name: "plugin estimated zero dollar row without observations",
			result: CostResult{
				TotalCost:  0,
				Provenance: CostProvenanceEstimated,
			},
			cutoff:            cutoff,
			wantEstimated:     0,
			wantPluginEstFlag: true,
		},
		{
			name: "mixed billed and estimated days past cutoff",
			result: CostResult{
				TotalCost:  3.0,
				Provenance: CostProvenanceBilled,
				marked:     proto.MarkedCosts{Billed: 1.0, Estimated: 2.0, HasEstimated: true},
				DailyObservations: []DailyObservation{
					{Timestamp: day1, Cost: 1.0, Billed: true},
					{Timestamp: day2, Cost: 2.0, Estimated: true},
				},
			},
			cutoff:            cutoff,
			wantBilled:        1.0,
			wantEstimated:     2.0,
			wantPluginEstFlag: true,
		},
		{
			name: "mixed billed and estimated days before cutoff",
			result: CostResult{
				TotalCost:  3.0,
				Provenance: CostProvenanceBilled,
				marked:     proto.MarkedCosts{Billed: 1.25, Estimated: 1.75, HasEstimated: true},
				DailyObservations: []DailyObservation{
					{Timestamp: day1, Cost: 1.25, Billed: true},
					{Timestamp: day2, Cost: 1.75, Estimated: true},
				},
			},
			wantBilled:        1.25,
			wantEstimated:     1.75,
			wantPluginEstFlag: true,
		},
		{
			name: "fully billed settled days with estimated day after cutoff is not plugin estimated",
			result: CostResult{
				TotalCost:  2.5,
				Provenance: CostProvenanceBilled,
				marked:     proto.MarkedCosts{Billed: 2.0, Estimated: 0.5, HasEstimated: true},
				DailyObservations: []DailyObservation{
					{Timestamp: day1, Cost: 1.0, Billed: true},
					{Timestamp: day2, Cost: 1.0, Billed: true},
					{Timestamp: day3, Cost: 0.5, Estimated: true},
				},
			},
			cutoff:            cutoff,
			wantBilled:        2.0,
			wantCalculated:    1.0,
			wantEstimated:     0,
			wantPluginEstFlag: false,
		},
		{
			name: "estimated bucket that never became a day",
			result: CostResult{
				TotalCost:  5.0,
				Provenance: CostProvenanceBilled,
				marked:     proto.MarkedCosts{Billed: 3.0, Estimated: 2.0, HasEstimated: true},
			},
			cutoff:            cutoff,
			wantBilled:        3.0,
			wantEstimated:     2.0,
			wantPluginEstFlag: true,
		},
		{
			name: "unspecified provenance without estimated days",
			result: CostResult{
				TotalCost:  5.0,
				Provenance: CostProvenanceUnspecified,
			},
			cutoff:            cutoff,
			wantEstimated:     0,
			wantPluginEstFlag: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			res := tt.result
			applyActualSettlement(&res, ResourceDescriptor{}, ActualCostRequest{
				From:          day1,
				To:            to,
				SettledCutoff: tt.cutoff,
			}, day1, to)
			assert.Equal(t, tt.wantPluginEstFlag, res.PluginEstimated)
			assert.InDelta(t, tt.wantEstimated, res.EstimatedCost, 1e-9)
			assert.InDelta(t, tt.wantBilled, res.BilledCost, 1e-9)
			assert.InDelta(t, tt.wantCalculated, res.CalculatedCost, 1e-9)
		})
	}
}
