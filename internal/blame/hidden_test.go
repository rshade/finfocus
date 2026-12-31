package blame

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/history"
)

const oneHidden = "1 shift below the minimum daily change is not listed. " +
	"To list every shift, run finfocus cost blame with --min-delta 0."

func TestHiddenShiftsAreCounted(t *testing.T) {
	t.Parallel()
	deleted := update(9, dec(21).Add(time.Hour), changes{testURN: {Operation: OperationDelete}})
	tiny := []float64{.04, .04, .04, .04}
	for name, tc := range map[string]struct {
		points      []history.DailyPoint
		direction   Direction
		created     time.Time
		deployments []Deployment
		want        int
	}{
		"increase":                    {points: billed(15, 2, 2, 2, 2, 2, 2.5, 2.5), direction: DirectionIncrease, want: 1},
		"decrease":                    {points: billed(15, 2, 2, 2, 2, 2, 1.5, 1.5), direction: DirectionDecrease, want: 1},
		"up and back down":            {points: billed(15, 2, 2, 2, 2, 2, 2.5, 2), direction: DirectionAll, want: 2},
		"decrease, increase asked":    {points: billed(15, 2, 2, 2, 2, 2, 1.5, 1.5), direction: DirectionIncrease},
		"before the window":           {points: billed(13, 2, 2, 2, 2, 2, 2.5, 2.5, 2.5, 2.5), direction: DirectionAll},
		"still posting":               {points: billed(22, 2, 2, 2, 2, 2, 2.5), direction: DirectionAll},
		"creation":                    {points: billed(21, tiny...), direction: DirectionIncrease, created: dec(21), want: 1},
		"creation during a day":       {points: billed(21, .02, .04, .04, .04), direction: DirectionIncrease, created: dec(21), want: 1},
		"step over two days":          {points: billed(15, 2, 2, 2, 2.5, 2.5, 2.6, 3.2, 3.2), direction: DirectionAll, want: 1},
		"creation without proof":      {points: billed(21, .5, .5, .5, .5), direction: DirectionAll},
		"deletion":                    {billed(18, tiny...), DirectionAll, time.Time{}, []Deployment{deleted}, 1},
		"deletion during a day":       {billed(16, .06, .06, .06, .06, .06, .03), DirectionAll, time.Time{}, []Deployment{deleted}, 1},
		"deletion billed at $0":       {billed(16, .04, .04, .04, .04, .04, 0, 0), DirectionAll, time.Time{}, []Deployment{deleted}, 1},
		"deletion billed down to $0":  {billed(16, .06, .06, .06, .06, .06, .03, 0, 0), DirectionAll, time.Time{}, []Deployment{deleted}, 1},
		"deletion, increase asked":    {billed(18, tiny...), DirectionIncrease, time.Time{}, []Deployment{deleted}, 0},
		"deletion without proof":      {points: billed(18, .5, .5, .5, .5), direction: DirectionAll},
		"at the noise floor":          {points: billed(15, 1, 1, 1, 1, 1, 1.1, 1.1), direction: DirectionAll, want: 1},
		"under the noise floor":       {points: billed(15, 1, 1, 1, 1, 1, 1.09, 1.09), direction: DirectionAll},
		"cents that vary":             {points: billed(15, .05, .05, .05, .05, .05, .06, .05, .07), direction: DirectionAll},
		"cents to nothing, no proof":  {points: billed(15, .04, .04, .04, .04, .04, 0, 0), direction: DirectionAll},
		"under the relative rule too": {points: billed(15, 10, 10, 10, 10, 10, 10.4, 10.4), direction: DirectionAll},
		"flat":                        {points: billed(15, 2, 2, 2, 2, 2, 2, 2), direction: DirectionAll},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := input(tc.points, testURN)
			in.Query.Direction = tc.direction
			in.Targets[0].Created = tc.created
			in.Deployments = tc.deployments
			report := Analyze(in)
			assert.Empty(t, report.Inflections)
			var want []string
			if tc.want > 0 {
				want = []string{hiddenNote(tc.want)}
			}
			assert.Equal(t, want, report.Availability.Notes)
		})
	}
}

func TestHiddenShiftsLeaveTheShownOnesAlone(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		points   []history.DailyPoint
		created  time.Time
		minDelta float64
		date     string
		delta    float64
		hidden   bool
	}{
		// A baseline reset by the small shift on December 20 would make this 6.5.
		"small shift first": {
			points: billed(15, 2, 2, 2, 2, 2, 2.5, 2.5, 9), minDelta: 1, date: "2026-12-22", delta: 7, hidden: true,
		},
		"shown on its second day": {
			points: billed(15, 2, 2, 2, 2, 2, 2.7, 3.4, 3.4), minDelta: 1, date: "2026-12-21", delta: 1.4,
		},
		"creation shown by its full day": {
			points: billed(21, .95, 1, 1), created: dec(21), minDelta: 1, date: "2026-12-21", delta: 1,
		},
		"no minimum": {
			points: billed(15, 2, 2, 2, 2, 2, 2.5, 2.5), date: "2026-12-20", delta: .5,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := input(tc.points, testURN)
			in.Query.MinDelta = tc.minDelta
			in.Targets[0].Created = tc.created
			report := Analyze(in)
			require.Len(t, report.Inflections, 1)
			assert.Equal(t, tc.date, report.Inflections[0].Date)
			assert.InDelta(t, tc.delta, report.Inflections[0].DailyDelta, 1e-9)
			assert.InDelta(t, tc.minDelta, report.MinDelta, 0)
			if tc.hidden {
				assert.Equal(t, []string{oneHidden}, report.Availability.Notes)
			} else {
				assert.Empty(t, report.Availability.Notes)
			}
		})
	}
}

func TestHiddenShiftsShareOneNote(t *testing.T) {
	t.Parallel()
	in := input(join(step("a", 2, 2.5), step("b", 2, 2.5), step("c", 2, 9), step("other", 2, 2.5)), "a", "b", "c")
	in.Availability.Notes = []string{"earlier note"}
	report := Analyze(in)
	require.Len(t, report.Inflections, 1)
	assert.Equal(t, []string{"c"}, causeURNs(report.Inflections[0]))
	assert.Equal(t, []string{"earlier note", "2 shifts below the minimum daily change are not listed. " +
		"To list every shift, run finfocus cost blame with --min-delta 0."}, report.Availability.Notes)
	assert.Equal(t, []string{"earlier note"}, in.Availability.Notes)
}
