package support

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

func TestLifecyclePricesAndPresence(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	price := 0.0
	higher := 20.0
	l := FromProto(
		&pbc.SupportLifecycle{CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, Phases: []*pbc.SupportPhaseWindow{
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: timestamppb.New(start), MonthlyCost: &price},
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: timestamppb.New(start), MonthlyCost: &higher},
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE, Start: timestamppb.New(start.AddDate(0, 1, 0))},
		}},
	)
	require.NotNil(t, l)
	changes := l.Changes("db", start.Add(-time.Hour), start.AddDate(0, 1, 0))
	require.Len(t, changes, 2)
	require.NotNil(t, changes[0].Delta)
	assert.InDelta(t, 20.0, *changes[0].Delta, 1e-9)
	assert.Nil(t, changes[1].Delta)
	assert.Contains(t, l.Display(start.Add(-time.Hour), "EUR"), "2026-12-15")
	encoded, err := json.Marshal(l)
	require.NoError(t, err)
	assert.Contains(t, string(encoded), `"monthlyCost":0`)
	var restored Lifecycle
	require.NoError(t, json.Unmarshal(encoded, &restored))
	assert.Equal(t, changes, restored.Changes("db", start.Add(-time.Hour), start.AddDate(0, 1, 0)))
	assert.Nil(t, FromProto(nil))
}

func TestSummaryBoundariesAndUnknownPrices(t *testing.T) {
	t.Parallel()
	at := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	until := at.AddDate(0, 0, 90)
	free, paid := 0.0, 12.5
	first := &pbc.SupportPhaseWindow{
		Phase:       pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
		End:         timestamppb.New(until),
		MonthlyCost: &free,
	}
	w := &pbc.SupportPhaseWindow{
		Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
		Start:       timestamppb.New(until),
		MonthlyCost: &paid,
	}
	l := FromProto(&pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{first, w}})
	require.NotNil(t, l)
	var summary Summary
	summary.Add(l, "EUR", at.Add(-time.Second))
	summary.Add(l, "EUR", until)
	summary.Add(nil, "USD", at)
	assert.Empty(t, summary.Notes())
	summary.Add(l, "EUR", at)
	summary.Add(l, "USD", at)
	assert.Equal(
		t,
		[]string{
			"1 resource enters extended within 90 days: +12.50 EUR/month",
			"1 resource enters extended within 90 days: +12.50 USD/month",
		},
		summary.Notes(),
	)
	// Neither a temporal gap nor a completely undated previous window provides a known price immediately before the change.
	for _, end := range []*timestamppb.Timestamp{nil, timestamppb.New(until.Add(-time.Second))} {
		prior := &pbc.SupportPhaseWindow{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: end, MonthlyCost: &free}
		gapped := FromProto(&pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{prior, w}})
		c := gapped.Changes("db", at, until)
		require.Len(t, c, 1)
		assert.Nil(t, c[0].Delta)
		summary.Add(gapped, "EUR", at)
		summary.Add(gapped, "GBP", at)
	}
	notes := summary.Notes()
	assert.Contains(
		t,
		notes,
		"3 resources enter extended within 90 days: +12.50 EUR/month (2 with unknown price change)",
	)
	assert.Contains(t, notes, "2 resources enter extended within 90 days (price change unknown)")
	for _, note := range notes {
		assert.NotContains(t, note, "GBP")
	}
	assert.Nil(t, FromProto(&pbc.SupportLifecycle{Version: "hint with no product"}))
	var record Lifecycle
	require.Error(t, json.Unmarshal([]byte(`{"currentPhase":"INVALID"}`), &record))
	require.Error(t, json.Unmarshal([]byte(`{"version":"only"}`), &record))
}

func TestLifecycleDisplayUsesReportedPhaseAndCalendar(t *testing.T) {
	t.Parallel()
	at := time.Date(2030, 2, 1, 0, 0, 0, 0, time.UTC)
	start := timestamppb.New(at.AddDate(0, -1, 0))
	extended := &pbc.SupportPhaseWindow{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: start}
	cases := []struct {
		name   string
		record *pbc.SupportLifecycle
		want   string
	}{
		{"absent", nil, ""},
		{"phase unknown", &pbc.SupportLifecycle{Product: "fixture-db"}, "phase unknown"},
		{"derive from dates", &pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{extended}}, "extended"},
		{
			"report past support end",
			&pbc.SupportLifecycle{
				CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
				Phases:       []*pbc.SupportPhaseWindow{extended},
			},
			"standard (past support end)",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			l := FromProto(tc.record)
			assert.Equal(t, tc.want, l.Display(at, "USD"))
			assert.Empty(t, l.Changes("db", at, at.AddDate(0, 1, 0)))
		})
	}
}

func TestSummaryUnknownOnlyOmitsCurrency(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	start := at.AddDate(0, 0, 30)
	price := 10.0
	l := FromProto(&pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{
		{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: timestamppb.New(start), MonthlyCost: &price},
		{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: timestamppb.New(start)},
	}})
	require.NotNil(t, l)

	var one Summary
	one.Add(l, "USD", at)
	assert.Equal(t, []string{
		"1 resource enters extended within 90 days (price change unknown)",
	}, one.Notes())

	var many Summary
	many.Add(l, "USD", at)
	many.Add(l, "USD", at)
	assert.Equal(t, []string{
		"2 resources enter extended within 90 days (price change unknown)",
	}, many.Notes())
}

func TestLifecycleDisplayNamesYearBoundaries(t *testing.T) {
	t.Parallel()
	standardEnd := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	year3 := time.Date(2028, 3, 1, 0, 0, 0, 0, time.UTC)
	eol := time.Date(2029, 3, 1, 0, 0, 0, 0, time.UTC)
	standardPrice, year12, year3Price := 54.86, 200.0, 346.0
	l := FromProto(&pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
		Phases: []*pbc.SupportPhaseWindow{
			{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
				End:         timestamppb.New(standardEnd),
				MonthlyCost: &standardPrice,
			},
			{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
				Start:       timestamppb.New(standardEnd),
				End:         timestamppb.New(year3),
				MonthlyCost: &year12,
			},
			{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
				Start:       timestamppb.New(year3),
				End:         timestamppb.New(eol),
				MonthlyCost: &year3Price,
			},
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE, Start: timestamppb.New(eol)},
		},
	})
	require.NotNil(t, l)

	during := time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)
	const year3Cell = "extended years 1-2 → extended year 3, 2028-03-01 (+146.00 USD/month)"
	assert.Equal(t, year3Cell, l.Display(during, "USD"))

	changes := l.Changes("db", during, year3)
	require.Len(t, changes, 1)
	assert.Equal(t,
		"Support change: db — extended year 3, 2028-03-01 (+146.00 USD/month)",
		changes[0].Display("USD"),
	)
	encoded, err := json.Marshal(changes[0])
	require.NoError(t, err)
	assert.Contains(t, string(encoded), `"phaseLabel":"extended year 3"`)

	duringYear3 := time.Date(2028, 6, 1, 0, 0, 0, 0, time.UTC)
	assert.Equal(t,
		"extended year 3 → end of life 2029-03-01 (price change unknown)",
		l.Display(duringYear3, "USD"),
	)

	// The reported phase is not the window that contains the date, so it stays the plain name.
	reported := FromProto(&pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
		Phases:       l.record.GetPhases(),
	})
	require.NotNil(t, reported)
	assert.Equal(t,
		"standard (past support end) → extended year 3, 2028-03-01 (+146.00 USD/month)",
		reported.Display(during, "USD"),
	)
}

func TestLifecycleDisplayNamesUnpricedExtendedRun(t *testing.T) {
	t.Parallel()
	extended := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	year3 := time.Date(2029, 3, 1, 0, 0, 0, 0, time.UTC)
	eol := time.Date(2030, 3, 1, 0, 0, 0, 0, time.UTC)
	price := 54.86
	l := FromProto(&pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{
		{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: timestamppb.New(extended), MonthlyCost: &price},
		{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: timestamppb.New(extended), End: timestamppb.New(year3)},
		{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: timestamppb.New(year3), End: timestamppb.New(eol)},
		{Phase: pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE, Start: timestamppb.New(eol)},
	}})
	require.NotNil(t, l)
	at := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	assert.Equal(t,
		"standard → extended years 1-2, 2027-03-01 (price change unknown)",
		l.Display(at, "USD"),
	)
	var summary Summary
	summary.Add(l, "USD", at)
	assert.Equal(t, []string{
		"1 resource enters extended years 1-2 within 90 days (price change unknown)",
	}, summary.Notes())
}

func TestLifecycleDisplayUsesPeriodWhenDatesAreNotWholeYears(t *testing.T) {
	t.Parallel()
	first := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	second := time.Date(2027, 2, 14, 0, 0, 0, 0, time.UTC)
	eol := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	standardPrice, period1, period2 := 100.0, 130.0, 160.0
	l := FromProto(&pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{
		{
			Phase:       pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
			End:         timestamppb.New(first),
			MonthlyCost: &standardPrice,
		},
		{
			Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
			Start:       timestamppb.New(first),
			MonthlyCost: &period1,
		},
		{
			Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
			Start:       timestamppb.New(second),
			MonthlyCost: &period2,
		},
		{Phase: pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE, Start: timestamppb.New(eol)},
	}})
	require.NotNil(t, l)
	at := time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	got := l.Display(at, "EUR")
	assert.Equal(t, "extended period 1 → extended period 2, 2027-02-14 (+30.00 EUR/month)", got)
	assert.NotContains(t, got, "year")

	changes := l.Changes("db", first.Add(-time.Hour), second)
	require.Len(t, changes, 2)
	assert.Equal(t, "Support change: db — extended period 1, 2027-01-01 (+30.00 EUR/month)", changes[0].Display("EUR"))
	assert.Equal(t, "Support change: db — extended period 2, 2027-02-14 (+30.00 EUR/month)", changes[1].Display("EUR"))
}

func TestLifecycleDisplayUsesPeriodWhenRunHasNoStart(t *testing.T) {
	t.Parallel()
	mid := time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2028, 6, 1, 0, 0, 0, 0, time.UTC)
	first, second := 10.0, 20.0
	l := FromProto(&pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{
		{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, End: timestamppb.New(mid), MonthlyCost: &first},
		{
			Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
			Start:       timestamppb.New(mid),
			End:         timestamppb.New(end),
			MonthlyCost: &second,
		},
	}})
	require.NotNil(t, l)
	got := l.Display(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), "EUR")
	assert.Equal(t, "extended period 1 → extended period 2, 2027-06-01 (+10.00 EUR/month)", got)
	assert.NotContains(t, got, "year")
}

func TestLifecycleDisplayKeepsPlainNameForOneWindowPerPhase(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	eol := start.AddDate(1, 0, 0)
	price, higher := 0.0, 20.0
	l := FromProto(&pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{
		{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: timestamppb.New(start), MonthlyCost: &price},
		{
			Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
			Start:       timestamppb.New(start),
			End:         timestamppb.New(eol),
			MonthlyCost: &higher,
		},
		{Phase: pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE, Start: timestamppb.New(eol)},
	}})
	require.NotNil(t, l)
	at := start.Add(-time.Hour)
	got := l.Display(at, "EUR")
	assert.Equal(t, "standard → extended 2026-12-15 (+20.00 EUR/month)", got)
	assert.NotContains(t, got, "period")
	assert.NotContains(t, got, "year")

	changes := l.Changes("db", at, eol)
	require.Len(t, changes, 2)
	encoded, err := json.Marshal(changes[0])
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), "phaseLabel")
	assert.Equal(t, "Support change: db — extended 2026-12-15 (+20.00 EUR/month)", changes[0].Display("EUR"))
	assert.Equal(t, "Support change: db — end of life 2027-12-15 (price change unknown)", changes[1].Display("EUR"))
}

func TestLifecycleDisplayKeepsPlainNameWhenSamePhaseIsNotConsecutive(t *testing.T) {
	t.Parallel()
	first := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	mid := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	last := time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC)
	extended, standard, again := 10.0, 5.0, 20.0
	l := FromProto(&pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{
		{
			Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
			Start:       timestamppb.New(first),
			End:         timestamppb.New(mid),
			MonthlyCost: &extended,
		},
		{
			Phase:       pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
			Start:       timestamppb.New(mid),
			End:         timestamppb.New(last),
			MonthlyCost: &standard,
		},
		{
			Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
			Start:       timestamppb.New(last),
			MonthlyCost: &again,
		},
	}})
	require.NotNil(t, l)
	got := l.Display(time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), "USD")
	assert.Equal(t, "extended → standard 2027-01-01 (-5.00 USD/month)", got)
	assert.NotContains(t, got, "period")
	assert.NotContains(t, got, "year")
}

func TestSummarySeparatesSamePhaseMoves(t *testing.T) {
	t.Parallel()
	at := time.Date(2027, 12, 15, 0, 0, 0, 0, time.UTC)
	year12Start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	year3Start := time.Date(2028, 3, 1, 0, 0, 0, 0, time.UTC)
	eol := time.Date(2029, 3, 1, 0, 0, 0, 0, time.UTC)
	year12, year3 := 200.0, 346.0
	moves := FromProto(&pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
		Phases: []*pbc.SupportPhaseWindow{
			{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
				Start:       timestamppb.New(year12Start),
				End:         timestamppb.New(year3Start),
				MonthlyCost: &year12,
			},
			{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
				Start:       timestamppb.New(year3Start),
				End:         timestamppb.New(eol),
				MonthlyCost: &year3,
			},
		},
	})
	require.NotNil(t, moves)

	enterAt := time.Date(2028, 2, 1, 0, 0, 0, 0, time.UTC)
	before, after := 0.0, 10.0
	enters := FromProto(&pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{
		{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: timestamppb.New(enterAt), MonthlyCost: &before},
		{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: timestamppb.New(enterAt), MonthlyCost: &after},
	}})
	require.NotNil(t, enters)

	var summary Summary
	summary.Add(moves, "USD", at)
	summary.Add(enters, "USD", at)
	assert.Equal(t, []string{
		"1 resource enters extended within 90 days: +10.00 USD/month",
		"1 resource moves to extended year 3 within 90 days: +146.00 USD/month",
	}, summary.Notes())

	var plural Summary
	plural.Add(moves, "USD", at)
	plural.Add(moves, "USD", at)
	assert.Equal(t, []string{
		"2 resources move to extended year 3 within 90 days: +292.00 USD/month",
	}, plural.Notes())
}

func TestYearLabelsWithoutExplicitEnds(t *testing.T) {
	t.Parallel()
	annual := func(firstYear int, prices ...float64) *Lifecycle {
		var windows []*pbc.SupportPhaseWindow
		for i := range prices {
			windows = append(windows, &pbc.SupportPhaseWindow{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
				Start:       timestamppb.New(time.Date(firstYear+i, 3, 1, 0, 0, 0, 0, time.UTC)),
				MonthlyCost: &prices[i],
			})
		}
		windows = append(windows, &pbc.SupportPhaseWindow{
			Phase: pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE,
			Start: timestamppb.New(time.Date(firstYear+len(prices), 3, 1, 0, 0, 0, 0, time.UTC)),
		})
		return FromProto(&pbc.SupportLifecycle{Phases: windows})
	}
	at := time.Date(2027, 12, 15, 0, 0, 0, 0, time.UTC)
	toYear3, toYear2 := annual(2026, 100, 110, 130), annual(2027, 100, 110, 130)

	assert.Equal(t, "extended year 2 → extended year 3, 2028-03-01 (+20.00 USD/month)", toYear3.Display(at, "USD"))
	assert.Equal(t, "extended year 1 → extended year 2, 2028-03-01 (+10.00 USD/month)", toYear2.Display(at, "USD"))

	var summary Summary
	summary.Add(toYear3, "USD", at)
	summary.Add(toYear2, "USD", at)
	assert.Equal(t, []string{
		"1 resource moves to extended year 2 within 90 days: +10.00 USD/month",
		"1 resource moves to extended year 3 within 90 days: +20.00 USD/month",
	}, summary.Notes(), "moves to different windows of one phase stay apart")
}

func TestLifecycleDisplayYearLabelRequiresTheSameClockTime(t *testing.T) {
	t.Parallel()
	anchor := time.Date(2026, 3, 1, 15, 0, 0, 0, time.UTC)
	sameClock := time.Date(2028, 3, 1, 15, 0, 0, 0, time.UTC)
	otherClock := time.Date(2028, 3, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2029, 3, 1, 15, 0, 0, 0, time.UTC)
	low, high := 200.0, 346.0
	matched := FromProto(&pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{
		{
			Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
			Start:       timestamppb.New(anchor),
			End:         timestamppb.New(sameClock),
			MonthlyCost: &low,
		},
		{
			Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
			Start:       timestamppb.New(sameClock),
			End:         timestamppb.New(end),
			MonthlyCost: &high,
		},
	}})
	require.NotNil(t, matched)
	assert.Equal(t,
		"extended years 1-2 → extended year 3, 2028-03-01 (+146.00 USD/month)",
		matched.Display(time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC), "USD"),
	)

	shifted := FromProto(&pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{
		{
			Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
			Start:       timestamppb.New(anchor),
			End:         timestamppb.New(otherClock),
			MonthlyCost: &low,
		},
		{
			Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
			Start:       timestamppb.New(otherClock),
			End:         timestamppb.New(end),
			MonthlyCost: &high,
		},
	}})
	require.NotNil(t, shifted)
	got := shifted.Display(time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC), "USD")
	assert.Equal(t, "extended period 1 → extended period 2, 2028-03-01 (+146.00 USD/month)", got)
	assert.NotContains(t, got, "year")
}

func TestCompareAndTransitionDisplay(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	later := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	muchLater := time.Date(2029, 3, 1, 0, 0, 0, 0, time.UTC)
	saving := -30.0
	increase := 30.0
	zero := 0.0
	tiny := -0.001

	extendedNow := FromProto(&pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
	})
	standardNow := FromProto(&pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
	})
	standardThenExtended := FromProto(&pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
		Phases: []*pbc.SupportPhaseWindow{
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: timestamppb.New(later)},
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: timestamppb.New(later)},
		},
	})
	standardThenExtendedLater := FromProto(&pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
		Phases: []*pbc.SupportPhaseWindow{
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: timestamppb.New(muchLater)},
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: timestamppb.New(muchLater)},
		},
	})
	standardThenEOL := FromProto(&pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
		Phases: []*pbc.SupportPhaseWindow{
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: timestamppb.New(later)},
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE, Start: timestamppb.New(later)},
		},
	})
	extendedThenEOF := FromProto(&pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
		Phases: []*pbc.SupportPhaseWindow{
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, End: timestamppb.New(later)},
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE, Start: timestamppb.New(later)},
		},
	})

	standardPrice, extendedPrice := 100.0, 140.0
	pricedExtended := FromProto(&pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
		Phases: []*pbc.SupportPhaseWindow{
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: timestamppb.New(later), MonthlyCost: &standardPrice},
			{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
				Start:       timestamppb.New(later),
				MonthlyCost: &extendedPrice,
			},
		},
	})

	standardThenGap := FromProto(&pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
		Phases: []*pbc.SupportPhaseWindow{
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: timestamppb.New(later.AddDate(0, -2, 0))},
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: timestamppb.New(muchLater)},
		},
	})
	barelyMore := 100.001
	tinyIncrease := FromProto(&pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
		Phases: []*pbc.SupportPhaseWindow{
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: timestamppb.New(later), MonthlyCost: &standardPrice},
			{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
				Start:       timestamppb.New(later),
				MonthlyCost: &barelyMore,
			},
		},
	})
	firstPrice, secondPrice := 100.0, 140.0
	twoExtendedPeriods := func(second, end time.Time) *Lifecycle {
		return FromProto(&pbc.SupportLifecycle{
			CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
			Phases: []*pbc.SupportPhaseWindow{
				{
					Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
					End:         timestamppb.New(second),
					MonthlyCost: &firstPrice,
				},
				{
					Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
					Start:       timestamppb.New(second),
					End:         timestamppb.New(end),
					MonthlyCost: &secondPrice,
				},
				{Phase: pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE, Start: timestamppb.New(end)},
			},
		})
	}

	ended := at.AddDate(0, -1, 0)
	pastStandard := func(eol time.Time) *Lifecycle {
		return FromProto(&pbc.SupportLifecycle{
			CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
			Phases: []*pbc.SupportPhaseWindow{
				{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: timestamppb.New(ended)},
				{
					Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
					Start: timestamppb.New(ended),
					End:   timestamppb.New(eol),
				},
				{Phase: pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE, Start: timestamppb.New(eol)},
			},
		})
	}

	var nilTransition *Transition
	assert.Empty(t, nilTransition.Display())

	cases := []struct {
		name         string
		before       *Lifecycle
		after        *Lifecycle
		currency     string
		monthlyDelta *float64
		wantNil      bool
		wantDisplay  string
		wantChanged  bool
	}{
		{name: "both nil", wantNil: true},
		{name: "before nil", after: standardNow, wantNil: true},
		{name: "after nil", before: extendedNow, wantNil: true},
		{
			name:         "unchanged",
			before:       standardNow,
			after:        standardNow,
			currency:     "USD",
			monthlyDelta: &zero,
			wantNil:      true,
		},
		{
			name:        "same date with another destination",
			before:      standardThenExtended,
			after:       standardThenEOL,
			currency:    "USD",
			wantDisplay: "Support: standard (next change 2027-03-01: extended → end of life)",
		},
		{
			name:         "extended to standard saving USD",
			before:       extendedNow,
			after:        standardNow,
			currency:     "USD",
			monthlyDelta: &saving,
			wantChanged:  true,
			wantDisplay:  "Support: extended → standard, saves $30.00/month",
		},
		{
			name:         "extended to standard saving EUR",
			before:       extendedNow,
			after:        standardNow,
			currency:     "EUR",
			monthlyDelta: &saving,
			wantChanged:  true,
			wantDisplay:  "Support: extended → standard, saves 30.00 EUR/month",
		},
		{
			name:         "extended with next date to standard with next date",
			before:       extendedThenEOF,
			after:        standardThenExtendedLater,
			currency:     "USD",
			monthlyDelta: &saving,
			wantChanged:  true,
			wantDisplay:  "Support: extended → standard, saves $30.00/month (next change 2029-03-01)",
		},
		{
			name:         "standard to extended adds USD",
			before:       standardNow,
			after:        extendedNow,
			currency:     "USD",
			monthlyDelta: &increase,
			wantChanged:  true,
			wantDisplay:  "Support: standard → extended, adds $30.00/month",
		},
		{
			name:         "phase unchanged next date shifted",
			before:       standardThenExtended,
			after:        standardThenExtendedLater,
			currency:     "USD",
			monthlyDelta: &zero,
			wantChanged:  false,
			wantDisplay:  "Support: standard (next change 2027-03-01 → 2029-03-01)",
		},
		{
			name:         "same phase avoids the baseline's priced extended support",
			before:       pricedExtended,
			after:        standardThenExtendedLater,
			currency:     "USD",
			monthlyDelta: &saving,
			wantDisplay: "Support: standard, avoids $40.00/month from 2027-03-01" +
				" (next change 2027-03-01 → 2029-03-01)",
		},
		{
			name:        "a calendar with no next date does not prove the increase is avoided",
			before:      pricedExtended,
			after:       standardNow,
			currency:    "USD",
			wantDisplay: "Support: standard (next change 2027-03-01 → unknown)",
		},
		{
			name:         "a move into the phase the increase starts avoids nothing",
			before:       pricedExtended,
			after:        extendedNow,
			currency:     "USD",
			monthlyDelta: &increase,
			wantChanged:  true,
			wantDisplay:  "Support: standard → extended, adds $30.00/month",
		},
		{
			name:        "a move into the later period of one phase avoids nothing",
			before:      twoExtendedPeriods(later, muchLater),
			after:       twoExtendedPeriods(at.AddDate(0, -1, 0), muchLater),
			currency:    "USD",
			wantChanged: true,
			wantDisplay: "Support: extended period 1 → extended period 2 (next change 2029-03-01)",
		},
		{
			name:     "the same period of one phase avoids the next one's price",
			before:   twoExtendedPeriods(later, muchLater),
			after:    twoExtendedPeriods(later.AddDate(1, 0, 0), muchLater),
			currency: "USD",
			wantDisplay: "Support: extended period 1, avoids $40.00/month from 2027-03-01" +
				" (next change 2027-03-01 → 2028-03-01)",
		},
		{
			name:         "a baseline past its reported phase moves to that phase",
			before:       pastStandard(later),
			after:        standardThenExtendedLater,
			currency:     "USD",
			monthlyDelta: &saving,
			wantChanged:  true,
			wantDisplay: "Support: standard (past support end) → standard, saves $30.00/month" +
				" (next change 2029-03-01)",
		},
		{
			name:        "a move to a side past its reported phase avoids nothing",
			before:      pricedExtended,
			after:       pastStandard(muchLater),
			currency:    "USD",
			wantChanged: true,
			wantDisplay: "Support: standard → standard (past support end) (next change 2029-03-01)",
		},
		{
			name:         "a saving under half a cent is not printed",
			before:       extendedNow,
			after:        standardNow,
			currency:     "USD",
			monthlyDelta: &tiny,
			wantChanged:  true,
			wantDisplay:  "Support: extended → standard",
		},
		{
			name:        "an avoided increase under half a cent is not printed",
			before:      tinyIncrease,
			after:       standardThenExtendedLater,
			currency:    "USD",
			wantDisplay: "Support: standard (next change 2027-03-01 → 2029-03-01)",
		},
		{
			name:        "a gap in the calendar at the increase does not prove it is avoided",
			before:      pricedExtended,
			after:       standardThenGap,
			currency:    "USD",
			wantDisplay: "Support: standard (next change 2027-03-01 → 2029-03-01)",
		},
		{
			name:         "phase unchanged next date unknown",
			before:       standardThenExtended,
			after:        standardNow,
			currency:     "USD",
			monthlyDelta: &tiny,
			wantChanged:  false,
			wantDisplay:  "Support: standard (next change 2027-03-01 → unknown)",
		},
		{
			name:         "phase unchanged next date added",
			before:       standardNow,
			after:        standardThenExtendedLater,
			currency:     "USD",
			monthlyDelta: &zero,
			wantChanged:  false,
			wantDisplay:  "Support: standard (next change 2029-03-01)",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := Compare(tc.before, tc.after, at, tc.currency, tc.monthlyDelta)
			if tc.wantNil {
				assert.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			assert.Equal(t, tc.wantChanged, got.PhaseChanged)
			assert.Equal(t, tc.wantDisplay, got.Display())
		})
	}
}

func TestCompareDropsNonFiniteAmounts(t *testing.T) {
	t.Parallel()

	extended := FromProto(&pbc.SupportLifecycle{CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED})
	standard := FromProto(&pbc.SupportLifecycle{CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD})
	for _, amount := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		transition := Compare(extended, standard, time.Now(), "USD", &amount)
		require.NotNil(t, transition)
		assert.Nil(t, transition.MonthlyDelta)
		_, err := json.Marshal(transition)
		require.NoError(t, err)
	}
}

func TestStandardSupportEnd(t *testing.T) {
	t.Parallel()
	t1 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2027, 6, 30, 0, 0, 0, 0, time.UTC)
	t3 := time.Date(2028, 6, 30, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name      string
		lifecycle *Lifecycle
		wantEnd   time.Time
		wantOK    bool
	}{
		{
			name:      "nil lifecycle",
			lifecycle: nil,
			wantOK:    false,
		},
		{
			name: "explicit standard end",
			lifecycle: FromProto(&pbc.SupportLifecycle{
				Phases: []*pbc.SupportPhaseWindow{
					{
						Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
						Start: timestamppb.New(t1),
						End:   timestamppb.New(t2),
					},
					{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: timestamppb.New(t2)},
				},
			}),
			wantEnd: t2,
			wantOK:  true,
		},
		{
			name: "implicit standard end from next window start",
			lifecycle: FromProto(&pbc.SupportLifecycle{
				Phases: []*pbc.SupportPhaseWindow{
					{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, Start: timestamppb.New(t1)},
					{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: timestamppb.New(t2)},
				},
			}),
			wantEnd: t2,
			wantOK:  true,
		},
		{
			name: "a later standard window with an unknown end leaves the end unknown",
			lifecycle: FromProto(&pbc.SupportLifecycle{
				Phases: []*pbc.SupportPhaseWindow{
					{
						Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
						Start: timestamppb.New(t1),
						End:   timestamppb.New(t2),
					},
					{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, Start: timestamppb.New(t2)},
					{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED},
				},
			}),
			wantOK: false,
		},
		{
			name: "multiple standard windows uses latest end",
			lifecycle: FromProto(&pbc.SupportLifecycle{
				Phases: []*pbc.SupportPhaseWindow{
					{
						Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
						Start: timestamppb.New(t1),
						End:   timestamppb.New(t2),
					},
					{
						Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
						Start: timestamppb.New(t2),
						End:   timestamppb.New(t3),
					},
					{Phase: pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE, Start: timestamppb.New(t3)},
				},
			}),
			wantEnd: t3,
			wantOK:  true,
		},
		{
			name: "open-ended standard window returns false",
			lifecycle: FromProto(&pbc.SupportLifecycle{
				Phases: []*pbc.SupportPhaseWindow{
					{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, Start: timestamppb.New(t1)},
				},
			}),
			wantOK: false,
		},
		{
			name: "no standard window returns false",
			lifecycle: FromProto(&pbc.SupportLifecycle{
				Phases: []*pbc.SupportPhaseWindow{
					{
						Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
						Start: timestamppb.New(t1),
						End:   timestamppb.New(t2),
					},
				},
			}),
			wantOK: false,
		},
		{
			name: "undated standard window followed by undated window returns false",
			lifecycle: FromProto(&pbc.SupportLifecycle{
				Phases: []*pbc.SupportPhaseWindow{
					{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD},
					{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED},
				},
			}),
			wantOK: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := tc.lifecycle.StandardSupportEnd()
			assert.Equal(t, tc.wantOK, ok)
			if tc.wantOK {
				assert.Equal(t, tc.wantEnd, got)
			}
		})
	}
}
