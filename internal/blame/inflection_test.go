package blame

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestScoreMedianAndMAD(t *testing.T) {
	t.Parallel()
	// Median 10, median absolute deviation 1, so a score of 3.5 is reached at 10 + 3.5/0.6745.
	baseline := []float64{9, 11, 10, 9, 11, 10, 10.5, 9.5}
	for name, tc := range map[string]struct {
		amount float64
		want   []int
	}{
		"below threshold": {13.8, []int{}},
		"above threshold": {13.95, []int{21}},
		"drop":            {6.05, []int{21}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := score(testQuery(nil), billed(13, append(append([]float64{}, baseline...), tc.amount)...), noProof)
			assert.Equal(t, tc.want, shiftDays(got))
		})
	}
}

func TestScoreReportsBaselineAndWindow(t *testing.T) {
	t.Parallel()
	got := score(testQuery(nil), billed(13, 9.8, 9.8, 9.8, 9.8, 9.8, 9.8, 9.8, 39.1), noProof)
	require.Len(t, got, 1)
	assert.Equal(t, dec(20), got[0].day)
	assert.InDelta(t, 9.8, got[0].baseline, 1e-9)
	assert.InDelta(t, 39.1, got[0].observed, 1e-9)
	require.NotNil(t, got[0].window)
	assert.Equal(t, dec(13), got[0].window.Start)
	assert.Equal(t, dec(19), got[0].window.End)
	assert.Equal(t, "USD", got[0].currency)
}

func TestScoreFlatSeriesNeedsFivePercent(t *testing.T) {
	t.Parallel()
	flat := func(level, next float64) []shift {
		return score(testQuery(nil), billed(15, level, level, level, level, level, next), noProof)
	}
	assert.Empty(t, flat(100, 104.9), "above --min-delta but under 5%")
	assert.Len(t, flat(100, 105), 1)
	assert.Len(t, flat(0, 1), 1, "a known $0 level is a real baseline")
}

func TestScoreMinDelta(t *testing.T) {
	t.Parallel()
	points := billed(15, 2, 2, 2, 2, 2, 3)
	assert.Len(t, score(testQuery(nil), points, noProof), 1, "exactly --min-delta qualifies")
	assert.Empty(t, score(testQuery(func(q *Query) { q.MinDelta = 1.01 }), points, noProof))
	small := billed(15, .02, .02, .02, .02, .02, .05)
	assert.Empty(t, score(testQuery(nil), small, noProof))
	assert.Len(t, score(testQuery(func(q *Query) { q.MinDelta = 0 }), small, noProof), 1)
	assert.Empty(t, score(testQuery(func(q *Query) { q.MinDelta = 0 }), billed(15, 2, 2, 2, 2, 2, 2), noProof))
}

func TestScoreDirection(t *testing.T) {
	t.Parallel()
	points := billed(13, 10, 10, 10, 10, 10, 10, 10, 2, 2, 2, 10)
	direction := func(d Direction) []int {
		return shiftDays(score(testQuery(func(q *Query) { q.Direction = d }), points, noProof))
	}
	assert.Equal(t, []int{20, 23}, direction(DirectionAll))
	assert.Equal(t, []int{23}, direction(DirectionIncrease), "the hidden drop still resets the baseline")
	assert.Equal(t, []int{20}, direction(DirectionDecrease))
}

func TestScoreGapsAndBaselineSize(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []int{22}, shiftDays(score(testQuery(nil), billed(15, 10, 10, -1, 10, -1, 10, 10, 30), noProof)),
		"five points around two gaps are a baseline, and a gap is not $0")
	assert.Empty(t, score(testQuery(nil), billed(16, 10, 10, 10, 10, 30), noProof), "four points are not enough")

	// The first six days sit at 50. A baseline over all of them would hide the step.
	amounts := []float64{50, 50, 50, 50, 50, 50, 50, 50, 50, 50, 50, 50, 50, 50, 50, 50}
	long := append(append([]float64{}, amounts...), 50, 50, 50, 50, 50, 90)
	got := score(testQuery(nil), billed(1, long...), noProof)
	require.Len(t, got, 1)
	assert.Equal(t, dec(8), got[0].window.Start, "at most 14 days back")
	assert.Equal(t, dec(21), got[0].window.End)
}

func TestScoreEmitsOnlyWholeDaysInsideTheWindow(t *testing.T) {
	t.Parallel()
	early := billed(12, 10, 10, 10, 10, 10, 10, 10, 30, 30, 30)
	assert.Empty(t, score(testQuery(nil), early, noProof), "a step on the 19th is the plateau of the 20th")

	points := billed(13, 10, 10, 10, 10, 10, 10, 10, 30)
	assert.Empty(t, score(testQuery(func(q *Query) { q.From = dec(20).Add(1) }), points, noProof))
	assert.Empty(
		t,
		score(testQuery(func(q *Query) { q.To, q.ToExplicit = dec(20).Add(12*3600e9), true }), points, noProof),
	)
}
