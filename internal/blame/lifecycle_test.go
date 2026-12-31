package blame

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/history"
)

// move is one expected shift: its December day and the daily cost around it.
type move struct {
	day      int
	from, to float64
}

func moves(shifts []shift) []move {
	found := make([]move, 0, len(shifts))
	for _, s := range shifts {
		found = append(found, move{s.day.Day(), s.baseline, s.observed})
	}
	return found
}

func isDay(day int) func(time.Time) bool {
	return func(at time.Time) bool { return at.Equal(dec(day)) }
}

// proven is proof of a creation or a deletion for exactly the given days.
func proven(days map[int]lifecycleKind) lifecycleProof {
	return func(_, at time.Time, asked lifecycleKind) bool {
		kind, known := days[at.Day()]
		return known && kind == asked
	}
}

// early is a query whose window holds every day these tests use.
func early() Query { return testQuery(func(q *Query) { q.From = dec(1) }) }

func TestCreationPartwayThroughADay(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		amounts []float64
		busy    int
		want    []move
	}{
		"first day under the minimum":       {[]float64{.54, 1.08, 1.08, 1.08, 1.08}, 0, []move{{21, 0, 1.08}}},
		"a large step after a small day":    {[]float64{.4, 24, 24}, 0, []move{{21, 0, 24}}},
		"full day under the minimum":        {[]float64{.4, .9, .9, .9}, 0, []move{}},
		"no bill on the second day":         {[]float64{.4, -1, 24, 24}, 0, []move{{23, .4, 24}}},
		"an update on the second day":       {[]float64{.4, 24, 24}, 22, []move{{22, .4, 24}}},
		"small step, update the second day": {[]float64{.54, 1.08, 1.08}, 22, []move{}},
		"nothing on the first day":          {[]float64{0, 10, 10}, 0, []move{{21, 0, 10}}},
		"nothing, then under the minimum":   {[]float64{0, .4, .4}, 0, []move{}},
		"nothing, update the second day":    {[]float64{0, 10, 10}, 22, []move{{22, 0, 10}}},
		"completed once":                    {[]float64{.4, 24, 48}, 0, []move{{21, 0, 24}, {23, 24, 48}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			evidence := seriesEvidence{proof: provenOn(dec(21), lifecycleCreated), mayChangeOn: isDay(tc.busy)}
			got := scoreSeries(testQuery(nil), scoreNow(), billed(21, tc.amounts...), evidence).shifts
			assert.Equal(t, tc.want, moves(got))
			if len(got) > 0 && got[0].day.Equal(dec(21)) {
				assert.Nil(t, got[0].window, "a new resource has no baseline days")
			}
		})
	}
}

func TestDeletedAndCreatedAgain(t *testing.T) {
	t.Parallel()
	points := billed(10, 10, 10, 10, 10, 10, -1, -1, -1, 10, 10, 10)
	partial := billed(9, 10, 10, 10, 10, 10, 5, -1, -1, -1, .4, 10, 10)
	for name, tc := range map[string]struct {
		points []history.DailyPoint
		proof  map[int]lifecycleKind
		want   []move
	}{
		"both proven": {
			points, map[int]lifecycleKind{15: lifecycleDeleted, 18: lifecycleCreated}, []move{{15, 10, 0}, {18, 0, 10}},
		},
		"both partway through a day": {
			partial, map[int]lifecycleKind{14: lifecycleDeleted, 18: lifecycleCreated}, []move{{14, 10, 0}, {18, 0, 10}},
		},
		"only the deletion": {points, map[int]lifecycleKind{15: lifecycleDeleted}, []move{{15, 10, 0}}},
		"only the creation": {points, map[int]lifecycleKind{18: lifecycleCreated}, []move{}},
		"neither":           {points, nil, []move{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, moves(score(early(), tc.points, proven(tc.proof))))
		})
	}
}

func TestPartialLastDayIsOneDrop(t *testing.T) {
	t.Parallel()
	deletion := func(at time.Time) Deployment { return update(9, at, changes{testURN: {Operation: OperationDelete}}) }
	resize := update(8, dec(20).Add(time.Hour), changes{testURN: skuChange(testURN)})
	for name, tc := range map[string]struct {
		window      time.Duration
		deployments []Deployment
		want        []move
	}{
		"deleted that day": {
			48 * time.Hour, []Deployment{deletion(dec(20).Add(12 * time.Hour))}, []move{{20, 10, 0}},
		},
		"deleted that day, one-day window": {
			24 * time.Hour, []Deployment{deletion(dec(20).Add(12 * time.Hour))}, []move{{20, 10, 0}},
		},
		"deletion finished the next day": {
			48 * time.Hour, []Deployment{deletion(dec(21).Add(time.Minute))}, []move{{21, 10, 0}},
		},
		"changed, then deleted the day after": {
			48 * time.Hour, []Deployment{resize, deletion(dec(21).Add(time.Hour))}, []move{{20, 10, 5}, {21, 5, 0}},
		},
		"not deleted": {48 * time.Hour, nil, []move{{20, 10, 5}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			evidence := newCorrelator(tc.window, SourcePulumiCloud, tc.deployments).evidence(Target{URN: testURN})
			got := scoreSeries(testQuery(nil), scoreNow(), billed(15, 10, 10, 10, 10, 10, 5), evidence)
			assert.Equal(t, tc.want, moves(got.shifts))
		})
	}
}

func TestOneDeletionEndsOneRun(t *testing.T) {
	t.Parallel()
	deletion := func(version, day int) Deployment {
		return update(version, dec(day).Add(time.Hour), changes{testURN: {Operation: OperationDelete}})
	}
	points := billed(10, 10, 10, 10, 10, 10, -1, -1, -1, 10, -1, -1, 10, 10, -1)
	for name, tc := range map[string]struct {
		deployments []Deployment
		want        []move
	}{
		"one deletion":  {[]Deployment{deletion(5, 15)}, []move{{15, 10, 0}}},
		"two deletions": {[]Deployment{deletion(5, 15), deletion(6, 19)}, []move{{15, 10, 0}, {19, 10, 0}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			evidence := newCorrelator(720*time.Hour, SourcePulumiCloud, tc.deployments).evidence(Target{URN: testURN})
			assert.Equal(t, tc.want, moves(scoreSeries(early(), scoreNow(), points, evidence).shifts))
		})
	}
}

func TestEarlierDeletionLeavesALaterDropAsItIs(t *testing.T) {
	t.Parallel()
	deletion := update(5, dec(6).Add(time.Hour), changes{testURN: {Operation: OperationDelete}})
	evidence := newCorrelator(720*time.Hour, SourcePulumiCloud, []Deployment{deletion}).evidence(Target{URN: testURN})
	points := billed(1, 10, 10, 10, 10, 10, -1, -1, 10, 10, 10, 10, 10, 5)
	got := scoreSeries(early(), scoreNow(), points, evidence)
	assert.Equal(t, []move{{6, 10, 0}, {13, 10, 5}}, moves(got.shifts))
}

func TestDeletionForgetsOldDays(t *testing.T) {
	t.Parallel()
	points := billed(3, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10)
	got := score(early(), points, provenOn(dec(18), lifecycleDeleted))
	require.Equal(t, []move{{18, 10, 0}}, moves(got))
	assert.Equal(t, dec(4), got[0].window.Start, "14 days before the deletion")
}

func TestLaterEventsUndoAProof(t *testing.T) {
	t.Parallel()
	month := 720 * time.Hour
	deleted := func(version, day int) Deployment {
		return update(version, dec(day).Add(10*time.Hour), changes{testURN: {Operation: OperationDelete}})
	}
	created := func(version, day int) Deployment {
		return update(version, dec(day).Add(12*time.Hour), changes{testURN: {Operation: OperationCreate}})
	}
	for name, tc := range map[string]struct {
		target      Target
		deployments []Deployment
		day         int
		kind        lifecycleKind
		want        bool
	}{
		"created again before the day": {
			Target{URN: testURN}, []Deployment{deleted(4, 15), created(5, 18)}, 20, lifecycleDeleted, false,
		},
		"created again by its timestamp": {
			Target{URN: testURN, Created: dec(18)}, []Deployment{deleted(4, 15)}, 20, lifecycleDeleted, false,
		},
		"created again after the day": {
			Target{URN: testURN, Created: dec(18)}, []Deployment{deleted(4, 15), created(5, 18)}, 15, lifecycleDeleted, true,
		},
		"deleted since the creation": {
			Target{URN: testURN}, []Deployment{created(4, 10), deleted(5, 15)}, 18, lifecycleCreated, false,
		},
		"created and deleted within the day": {
			Target{URN: testURN}, []Deployment{created(4, 17), deleted(5, 18)}, 18, lifecycleCreated, true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			past := newCorrelator(month, SourcePulumiCloud, tc.deployments)
			assert.Equal(t, tc.want, past.proof(tc.target)(time.Time{}, dec(tc.day), tc.kind))
		})
	}
}

func TestFailedUpdateProvesALifecycle(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		operation  string
		points     []history.DailyPoint
		date       string
		base, seen float64
	}{
		"deletion": {OperationDelete, billed(15, 10, 10, 10, 10, 10, 5), "2026-12-20", 10, 0},
		"creation": {OperationCreate, billed(20, .4, 10, 10), "2026-12-20", 0, 10},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			partial := failed(6, dec(20).Add(12*time.Hour))
			partial.Changes, partial.Verified = changes{testURN: {Operation: tc.operation}}, true
			in := input(tc.points, testURN)
			in.Query = testQuery(nil)
			in.Deployments = []Deployment{partial}
			report := Analyze(in)
			require.Len(t, report.Inflections, 1)
			assert.Equal(t, tc.date, report.Inflections[0].Date)
			cause := report.Inflections[0].Causes[0]
			assert.InDelta(t, tc.base, cause.BaselineDaily, 0)
			assert.InDelta(t, tc.seen, cause.ObservedDaily, 0)
			assert.Equal(t, Unattributed, cause.Classification)
			assert.Equal(t, ReasonUnverifiedUpdate, cause.UnattributedReason)
			assert.Nil(t, cause.PrimaryUpdate)
			assert.Equal(t, []int{6}, versions(cause.CandidateUpdates))
		})
	}
}

func TestComparedFailedUpdateRulesNothingOut(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		changed changes
		counts  map[string]int
		want    bool
	}{
		"changed it":           {changes{testURN: skuChange(testURN)}, map[string]int{"same": 1}, true},
		"may have updated it":  {nil, map[string]int{"update": 1}, true},
		"recorded no counts":   {nil, nil, true},
		"only created another": {nil, map[string]int{"create": 1}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			partial := failed(6, dec(21).Add(time.Hour))
			partial.Changes, partial.ResourceChanges, partial.Verified = tc.changed, tc.counts, true
			evidence := newCorrelator(DefaultCorrelationWindow, SourcePulumiCloud, []Deployment{partial}).
				evidence(Target{URN: testURN})
			assert.Equal(t, tc.want, evidence.mayChangeOn(dec(21)))
		})
	}
}

func TestScoredSpansListsGapsWorthChecking(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		points []history.DailyPoint
		want   []DayGap
	}{
		"gaps":               {billed(10, 10, -1, 10, 10, -1, -1, 10), []DayGap{{dec(10), dec(12)}, {dec(13), dec(16)}}},
		"no gap":             {billed(10, 10, 10, 10), nil},
		"never costs enough": {billed(10, .1, -1, .1), nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, ScoredSpans(testQuery(nil), scoreNow(), tc.points)[testURN].Gaps)
		})
	}
}
