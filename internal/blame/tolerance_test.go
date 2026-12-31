package blame

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestThresholdsIncludeTheirOwnValue(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		amounts  []float64
		minDelta float64
		want     []int
	}{
		"minimum delta":        {[]float64{1.3, 1.3, 1.3, 1.3, 1.3, 2.3}, 1, []int{20}},
		"a cent under it":      {[]float64{1.3, 1.3, 1.3, 1.3, 1.3, 2.29}, 1, []int{}},
		"five percent":         {[]float64{4.6, 4.6, 4.6, 4.6, 4.6, 4.83}, 0, []int{20}},
		"ten percent, warm-up": {[]float64{1, 1, 1, 1, 1, 4.1, 4.51}, 0.2, []int{20, 21}},
		"noise in the baseline": {
			[]float64{0.29999999999999993, 0.29999999999999993, 0.3, 0.30000000000000004, 0.30000000000000004, 0.301},
			0, []int{},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			query := testQuery(func(q *Query) { q.MinDelta = tc.minDelta })
			busy := seriesEvidence{proof: noProof, mayChangeOn: isDay(21)}
			assert.Equal(t, tc.want, shiftDays(scoreSeries(query, scoreNow(), billed(15, tc.amounts...), busy).shifts))
		})
	}
}

func TestMonthlyChangeOfOneCentCounts(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		after float64
		want  int
	}{
		"one cent":       {10.01, 1},
		"one cent less":  {9.99, 1},
		"under one cent": {10.009, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			change := ResourceChangeSummary{
				Operation:     OperationUpdate,
				BeforeMonthly: ptr(10),
				AfterMonthly:  ptr(tc.after),
			}
			assert.Len(t, change.transitions(), tc.want)
		})
	}
}
