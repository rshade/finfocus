package blame

import (
	"math"
	"slices"
	"time"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
)

const (
	minBaselinePoints = 5
	maxBaselineDays   = 14
	// madScale makes the median absolute deviation comparable to a standard
	// deviation, and robustThreshold is the score that counts as a shift. Both
	// match the robust-median rule of "cost anomalies".
	madScale        = 0.6745
	robustThreshold = 3.5
	// flatShift applies when every baseline day costs the same, so the score is
	// undefined. warmUpShift applies until a new level has minBaselinePoints days.
	flatShift    = 0.05
	warmUpShift  = 0.10
	minimumLevel = 0.01
)

// lifecycleKind is the evidence a $0 baseline or a $0 day needs. A replacement is
// evidence of neither: the resource had a cost before it.
type lifecycleKind int

const (
	lifecycleCreated lifecycleKind = iota
	lifecycleDeleted
	lifecycleReplaced
)

// lifecycleProof reports whether the resource was created, deleted, or replaced inside the
// correlation window of day, and nothing later in that window undid it. An event
// before since belongs to an earlier life of the resource and proves nothing.
type lifecycleProof func(since, day time.Time, kind lifecycleKind) bool

// shift is one day whose cost left its baseline. When only part of that day was
// billed at the new rate, observed is the cost of the day after.
type shift struct {
	day      time.Time
	baseline float64
	observed float64
	currency string
	// window is the first and last day of the baseline, and nil for a new resource.
	window *engine.DateRange
	// proven is true for a proven creation or deletion.
	proven bool
}

type seriesScore struct {
	shifts     []shift
	provenance history.DailyProvenance
	// scored is true when a day inside the reported window was compared.
	scored bool
	// replaced is true when the days with cost begin at a replacement inside the
	// reported window, so what the resource cost before it is not known.
	replaced bool
}

type dayCost struct {
	day    time.Time
	amount float64
}

// seriesEvidence is what the deployment history says about one resource.
type seriesEvidence struct {
	proof lifecycleProof
	// mayChangeOn reports whether an update on that UTC day changed the
	// resource, or could have.
	mayChangeOn func(day time.Time) bool
}

// scoreSeries finds the days on which one resource's cost shifted. It reads the
// days before the window too, so a level that began earlier is not reported as
// new, and it filters by window and direction only after every day is scored.
func scoreSeries(query Query, now time.Time, points []history.DailyPoint, evidence seriesEvidence) seriesScore {
	provenance := scoredProvenance(points)
	limit := scoreLimit(query, now, provenance)
	days, currency := qualifyingDays(points, provenance, limit)
	result := seriesScore{provenance: provenance}
	if len(days) == 0 {
		return result
	}
	tracker := baselineTracker{seriesEvidence: evidence, minDelta: query.MinDelta}
	for i, current := range days {
		compared := tracker.next(current)
		result.scored = result.scored || compared && insideWindow(query, current.day, limit)
		gone := nextDay(current.day)
		if i+1 < len(days) && days[i+1].day.Equal(gone) || !gone.Before(limit) {
			continue
		}
		ended := tracker.end(gone)
		result.scored = result.scored || ended && insideWindow(query, gone, limit)
	}
	for _, found := range tracker.shifts {
		if insideWindow(query, found.day, limit) && matchesDirection(query.Direction, found.observed-found.baseline) {
			found.currency = currency
			result.shifts = append(result.shifts, *found)
		}
	}
	result.replaced = slices.ContainsFunc(tracker.replaced, func(day time.Time) bool {
		return insideWindow(query, day, limit)
	}) && slices.ContainsFunc(days, func(d dayCost) bool { return tracker.reportable(d.amount) })
	return result
}

// scoredProvenance picks the one provenance a resource is scored on. A bill
// beats a day of unknown origin, which beats an estimate.
func scoredProvenance(points []history.DailyPoint) history.DailyProvenance {
	best := history.DailyProvenanceEstimated
	for _, point := range points {
		switch history.NormalizeDailyProvenance(point.Provenance) {
		case history.DailyProvenanceBilled:
			return history.DailyProvenanceBilled
		case history.DailyProvenanceUnknown:
			best = history.DailyProvenanceUnknown
		case history.DailyProvenanceEstimated:
		}
	}
	return best
}

// scoreLimit is the first day that is not scored. A bill, and a day that may be
// one, ends at the settled cutoff. An estimate does not post late, so it runs
// through the last complete day unless the caller gave an end.
func scoreLimit(query Query, now time.Time, provenance history.DailyProvenance) time.Time {
	limit := engine.SettledCutoff(now)
	if provenance == history.DailyProvenanceEstimated {
		limit = utcDay(now)
	}
	if provenance == history.DailyProvenanceEstimated && !query.ToExplicit {
		return limit
	}
	if end := query.To.Add(time.Second); end.Before(limit) {
		return utcDay(end)
	}
	return limit
}

// DaySpan is the first and the last of a resource's days, and the gaps between
// them that a deletion and a new creation could explain.
type DaySpan struct {
	First time.Time
	Last  time.Time
	Gaps  []DayGap
}

// DayGap is a run of missing days, given by the days on each side of it.
type DayGap struct {
	Before time.Time
	After  time.Time
}

// ScoredSpans returns the days of each resource that Analyze scores. Days of
// another provenance, and days still posting, are not among them. A resource
// that never costs the minimum delta has no gaps, because its deletion and its
// creation are both too small to report.
func ScoredSpans(query Query, now time.Time, daily []history.DailyPoint) map[string]DaySpan {
	spans := make(map[string]DaySpan)
	for urn, points := range pointsByResource(daily) {
		provenance := scoredProvenance(points)
		days, _ := qualifyingDays(points, provenance, scoreLimit(query, now, provenance))
		if len(days) > 0 {
			spans[urn] = DaySpan{
				First: days[0].day, Last: days[len(days)-1].day, Gaps: reportableGaps(days, query.MinDelta),
			}
		}
	}
	return spans
}

func reportableGaps(days []dayCost, minDelta float64) []DayGap {
	if !slices.ContainsFunc(days, func(d dayCost) bool { return reaches(math.Abs(d.amount), minDelta) }) {
		return nil
	}
	var gaps []DayGap
	for i := 1; i < len(days); i++ {
		if !days[i].day.Equal(nextDay(days[i-1].day)) {
			gaps = append(gaps, DayGap{Before: days[i-1].day, After: days[i].day})
		}
	}
	return gaps
}

func pointsByResource(daily []history.DailyPoint) map[string][]history.DailyPoint {
	points := make(map[string][]history.DailyPoint)
	for _, point := range daily {
		points[point.ResourceID] = append(points[point.ResourceID], point)
	}
	return points
}

func insideWindow(query Query, day, limit time.Time) bool {
	return !day.Before(query.From) && day.Before(limit)
}

func qualifyingDays(
	points []history.DailyPoint, provenance history.DailyProvenance, limit time.Time,
) ([]dayCost, string) {
	amounts := make(map[time.Time]float64, len(points))
	currency := ""
	for _, point := range points {
		day := utcDay(point.Day)
		if history.NormalizeDailyProvenance(point.Provenance) != provenance || !day.Before(limit) {
			continue
		}
		amounts[day] += point.Amount
		if currency == "" {
			currency = point.Currency
		}
	}
	days := make([]dayCost, 0, len(amounts))
	for day, amount := range amounts {
		days = append(days, dayCost{day: day, amount: amount})
	}
	slices.SortFunc(days, func(a, b dayCost) int { return a.day.Compare(b.day) })
	return days, currency
}

// baselineTracker holds the days a new day is compared with. After a shift it
// starts over at the new level, and warming stays true until that level has
// enough days for the rolling rule.
type baselineTracker struct {
	seriesEvidence

	minDelta float64
	days     []dayCost
	warming  bool
	shifts   []*shift
	// partial is the last shift while the day after it can still show that its
	// own day held only part of the change.
	partial *shift
	// pending is true when partial is a creation too small to report so far.
	pending bool
	// exists is false before the first day and after a proven deletion. Only
	// then does a proven creation mean that the cost before it was $0.
	exists bool
	// began is the first day with cost since then.
	began time.Time
	// replaced lists the first days with cost that a replacement explains.
	replaced []time.Time
}

// start begins a resource proven new, whose cost before this day was $0.
func (t *baselineTracker) start(current dayCost) {
	t.reset(current)
	found := &shift{day: current.day, observed: current.amount, proven: true}
	if t.reportable(current.amount) {
		t.record(found)
		return
	}
	t.partial, t.pending = found, true
}

// completeStart reports a creation that was too small on its own day, once the
// first full day shows what the resource costs.
func (t *baselineTracker) completeStart(current dayCost) bool {
	if !t.pending || !t.completes(current) || !t.reportable(current.amount) {
		return false
	}
	created := t.partial
	created.observed = current.amount
	t.reset(current)
	t.shifts = append(t.shifts, created)
	return true
}

// end closes the days before gone, the first day without a cost, when the
// resource is proven deleted, and reports whether it is. Without that proof the
// missing days are a gap, and the baseline stays.
func (t *baselineTracker) end(gone time.Time) bool {
	deletedBefore := t.proof(t.began, gone.AddDate(0, 0, -1), lifecycleDeleted)
	deleted := t.proof(t.began, gone, lifecycleDeleted)
	if !deletedBefore && !deleted {
		return false
	}
	if !t.completeEnd(gone, deletedBefore) && deleted {
		t.forgetBefore(gone)
		if baseline := medianCost(t.days); t.reportable(baseline) {
			t.record(&shift{day: gone, baseline: baseline, window: t.window(), proven: true})
		}
	}
	t.days, t.partial, t.pending, t.exists = nil, nil, false, false
	return true
}

// completeEnd joins a drop on the last day with cost to the deletion that
// caused it. An update that may have changed the resource that day is a cause of
// its own, unless the deletion was done by then.
func (t *baselineTracker) completeEnd(gone time.Time, deletedBefore bool) bool {
	if !t.continues(dayCost{day: gone}) || !deletedBefore && t.mayChangeOn(t.partial.day) {
		return false
	}
	if !deletedBefore && t.mayChangeOn(gone) {
		// The deletion finished on gone, so only that day's window holds it.
		t.partial.day = gone
	}
	t.partial.observed, t.partial.proven = 0, true
	return true
}

// reportable reports whether a cost that starts at $0 or ends there is a shift.
func (t *baselineTracker) reportable(amount float64) bool {
	return amount != 0 && reaches(math.Abs(amount), t.minDelta)
}

// next adds one day and reports whether it was compared with a baseline.
func (t *baselineTracker) next(current dayCost) bool {
	if !t.exists {
		t.exists, t.began = true, current.day
		if t.proof(time.Time{}, current.day, lifecycleCreated) {
			t.start(current)
			return true
		}
		if t.proof(time.Time{}, current.day, lifecycleReplaced) {
			t.replaced = append(t.replaced, current.day)
		}
	}
	if t.completeStart(current) {
		return true
	}
	if len(t.days) >= minBaselinePoints {
		t.warming = false
	}
	t.forgetBefore(current.day)
	if len(t.days) == 0 {
		t.warming = false
	}
	if !t.warming && len(t.days) < minBaselinePoints {
		t.days = append(t.days, current)
		return false
	}
	if !t.shifted(current.amount) {
		t.partial, t.pending = nil, false
		t.days = append(t.days, current)
		return true
	}
	if t.completes(current) {
		t.partial.observed = current.amount
		t.partial.proven = t.partial.proven || t.closes(current)
		t.reset(current)
		return true
	}
	found := &shift{
		day: current.day, baseline: medianCost(t.days), observed: current.amount,
		window: t.window(), proven: t.closes(current),
	}
	t.reset(current)
	t.record(found)
	return true
}

// closes reports whether current is a day billed at $0 because the resource is
// proven deleted.
func (t *baselineTracker) closes(current dayCost) bool {
	return current.amount == 0 && t.proof(t.began, current.day, lifecycleDeleted)
}

// forgetBefore drops the days too old to be a baseline for day.
func (t *baselineTracker) forgetBefore(day time.Time) {
	oldest := day.AddDate(0, 0, -maxBaselineDays)
	t.days = slices.DeleteFunc(t.days, func(d dayCost) bool { return d.day.Before(oldest) })
}

func (t *baselineTracker) record(found *shift) {
	t.shifts = append(t.shifts, found)
	t.partial = found
}

// completes reports whether current is the first full day of the last shift: the
// cost moved further the same way on the next day, and no update on that day
// could be a second cause. A change during a day bills part of it at each rate.
func (t *baselineTracker) completes(current dayCost) bool {
	return t.continues(current) && !t.mayChangeOn(current.day)
}

// continues reports whether current directly follows the last shift and moves
// further the same way. Any cost continues a creation whose own day cost nothing.
func (t *baselineTracker) continues(current dayCost) bool {
	if t.partial == nil || !current.day.Equal(nextDay(t.partial.day)) {
		return false
	}
	first, second := t.partial.observed-t.partial.baseline, current.amount-t.partial.observed
	return first*second > 0 || first == 0 && second != 0
}

func (t *baselineTracker) shifted(amount float64) bool {
	baseline := medianCost(t.days)
	delta := math.Abs(amount - baseline)
	if !reaches(delta, t.minDelta) {
		return false
	}
	relative := delta / math.Max(math.Abs(baseline), minimumLevel)
	if t.warming {
		return reaches(relative, warmUpShift)
	}
	deviations := make([]float64, len(t.days))
	for i, day := range t.days {
		deviations[i] = math.Abs(day.amount - baseline)
	}
	if mad := median(deviations); mad > tolerance {
		return reaches(madScale*delta/mad, robustThreshold)
	}
	return reaches(relative, flatShift)
}

func (t *baselineTracker) reset(current dayCost) {
	t.days = []dayCost{current}
	t.warming = true
	t.partial, t.pending = nil, false
}

func (t *baselineTracker) window() *engine.DateRange {
	return &engine.DateRange{Start: t.days[0].day, End: t.days[len(t.days)-1].day}
}

func medianCost(days []dayCost) float64 {
	amounts := make([]float64, len(days))
	for i, day := range days {
		amounts[i] = day.amount
	}
	return median(amounts)
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	slices.Sort(values)
	middle := len(values) / 2 //nolint:mnd // the middle of a sorted list
	if len(values)%2 == 1 {
		return values[middle]
	}
	return (values[middle-1] + values[middle]) / 2 //nolint:mnd // the mean of two values
}

func matchesDirection(direction Direction, delta float64) bool {
	switch direction {
	case DirectionIncrease:
		return delta > 0
	case DirectionDecrease:
		return delta < 0
	case DirectionAll:
		return delta != 0
	default:
		return false
	}
}

func nextDay(day time.Time) time.Time { return day.AddDate(0, 0, 1) }

func utcDay(at time.Time) time.Time {
	at = at.UTC()
	return time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.UTC)
}
