package blame

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/history"
)

func estimated(from int, amounts ...float64) []history.DailyPoint {
	return series(from, history.DailyProvenanceEstimated, amounts...)
}

func unknown(from int, amounts ...float64) []history.DailyPoint {
	return series(from, history.DailyProvenanceUnknown, amounts...)
}

func TestProvenanceIsNeverMixed(t *testing.T) {
	t.Parallel()

	backfill := append(estimated(14, 1, 1, 1, 1, 1, 1), billed(20, 30, 30, 30)...)
	assert.Empty(t, score(testQuery(nil), backfill, noProof), "estimates are not a baseline for a bill")

	mixed := append(unknown(14, 1, 1, 1, 1, 1, 1), billed(20, 30, 30, 30)...)
	assert.Empty(t, score(testQuery(nil), mixed, noProof))

	legacy := append(estimated(13, 1, 1), unknown(15, 5, 5, 5, 5, 5, 9)...)
	result := scoreSeries(testQuery(nil), scoreNow(), legacy, quiet(noProof))
	require.Len(t, result.shifts, 1)
	assert.Equal(t, history.DailyProvenanceUnknown, result.provenance)
	assert.InDelta(t, 5, result.shifts[0].baseline, 0)

	only := scoreSeries(testQuery(nil), scoreNow(), estimated(15, 5, 5, 5, 5, 5, 9), quiet(noProof))
	require.Len(t, only.shifts, 1)
	assert.Equal(t, history.DailyProvenanceEstimated, only.provenance)
}

func TestBilledAndUnknownStopAtTheSettledCutoff(t *testing.T) {
	t.Parallel()
	explicit := testQuery(func(q *Query) { q.To, q.ToExplicit = dec(29).Add(-time.Second), true })
	for name, points := range map[string][]history.DailyPoint{
		"billed":  billed(20, 10, 10, 10, 10, 10, 10, 10, 30),
		"unknown": unknown(20, 10, 10, 10, 10, 10, 10, 10, 30),
	} {
		assert.Empty(t, score(explicit, points, noProof), name)
	}
}

func TestEstimatedRunsThroughTheLastCompleteDay(t *testing.T) {
	t.Parallel()
	points := estimated(20, 10, 10, 10, 10, 10, 10, 10, 10, 30, 90)
	result := scoreSeries(testQuery(nil), scoreNow(), points, quiet(noProof))
	assert.Equal(t, []int{28}, shiftDays(result.shifts), "today is not complete")
	assert.True(t, result.scored)

	capped := testQuery(func(q *Query) { q.To, q.ToExplicit = dec(28).Add(-time.Second), true })
	assert.Empty(t, score(capped, points, noProof), "an explicit --to still ends the series")
}

func TestLifecycleNeedsProof(t *testing.T) {
	t.Parallel()
	created := func(day time.Time, kind lifecycleKind) bool {
		return kind == lifecycleCreated && day.Equal(dec(22))
	}
	deleted := func(day time.Time, kind lifecycleKind) bool {
		return kind == lifecycleDeleted && day.Equal(dec(25))
	}

	assert.Empty(
		t,
		score(testQuery(nil), billed(22, 30, 30, 30), noProof),
		"a first observed day is not a new resource",
	)
	onset := score(testQuery(nil), billed(22, 30, 30, 30), created)
	require.Len(t, onset, 1)
	assert.Equal(t, dec(22), onset[0].day)
	assert.Zero(t, onset[0].baseline)
	assert.InDelta(t, 30, onset[0].observed, 0)
	assert.Nil(t, onset[0].window)
	assert.Empty(t, score(testQuery(nil), billed(22, .5, .5), created), "below --min-delta")

	assert.Empty(t, score(testQuery(nil), billed(20, 30, 30, 30, 30, 30), noProof), "an ended series is a gap")
	drop := score(testQuery(nil), billed(20, 30, 30, 30, 30, 30), deleted)
	require.Len(t, drop, 1)
	assert.Equal(t, dec(25), drop[0].day)
	assert.InDelta(t, 30, drop[0].baseline, 0)
	assert.Zero(t, drop[0].observed)
	assert.Empty(t, score(testQuery(func(q *Query) { q.Direction = DirectionIncrease }),
		billed(20, 30, 30, 30, 30, 30), deleted))
}

func TestPartialCreationDayStartsTheWarmUp(t *testing.T) {
	t.Parallel()
	created := func(day time.Time, kind lifecycleKind) bool {
		return kind == lifecycleCreated && day.Equal(dec(22))
	}
	got := score(testQuery(nil), billed(22, .2, 30, 30), created)
	require.Len(t, got, 1, "created minutes before midnight, the first full day is the shift")
	assert.Equal(t, dec(23), got[0].day)
}
