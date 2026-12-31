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

// lifecycleKind is the evidence a $0 baseline or a $0 day needs.
type lifecycleKind int

const (
	lifecycleCreated lifecycleKind = iota
	lifecycleDeleted
)

// lifecycleProof reports whether the resource was created or deleted inside the
// correlation window of day.
type lifecycleProof func(day time.Time, kind lifecycleKind) bool

// shift is one day whose cost left its baseline. When only part of that day was
// billed at the new rate, observed is the cost of the day after.
type shift struct {
	day      time.Time
	baseline float64
	observed float64
	currency string
	// window is the first and last day of the baseline, and nil for a new resource.
	window *engine.DateRange
}

type seriesScore struct {
	shifts     []shift
	provenance history.DailyProvenance
	// scored is true when a day inside the reported window was compared.
	scored bool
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
	tracker := baselineTracker{minDelta: query.MinDelta, mayChangeOn: evidence.mayChangeOn}
	for i, current := range days {
		compared := true
		if i == 0 && evidence.proof(current.day, lifecycleCreated) {
			tracker.start(current)
		} else {
			compared = tracker.next(current)
		}
		result.scored = result.scored || compared && insideWindow(query, current.day, limit)
	}
	gone := days[len(days)-1].day.AddDate(0, 0, 1)
	if gone.Before(limit) && evidence.proof(gone, lifecycleDeleted) {
		tracker.end(gone)
		result.scored = result.scored || insideWindow(query, gone, limit)
	}
	for _, found := range tracker.shifts {
		if insideWindow(query, found.day, limit) && matchesDirection(query.Direction, found.observed-found.baseline) {
			found.currency = currency
			result.shifts = append(result.shifts, *found)
		}
	}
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

// DaySpan is the first and the last of a resource's days.
type DaySpan struct {
	First time.Time
	Last  time.Time
}

// ScoredSpans returns the days of each resource that Analyze scores. Days of
// another provenance, and days still posting, are not among them.
func ScoredSpans(query Query, now time.Time, daily []history.DailyPoint) map[string]DaySpan {
	spans := make(map[string]DaySpan)
	for urn, points := range pointsByResource(daily) {
		provenance := scoredProvenance(points)
		days, _ := qualifyingDays(points, provenance, scoreLimit(query, now, provenance))
		if len(days) > 0 {
			spans[urn] = DaySpan{First: days[0].day, Last: days[len(days)-1].day}
		}
	}
	return spans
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
	minDelta    float64
	mayChangeOn func(day time.Time) bool
	days        []dayCost
	warming     bool
	shifts      []*shift
	// partial is the last shift while the day after it can still show that its
	// own day held only part of the change.
	partial *shift
}

// start begins a resource proven new, whose cost before this day was $0.
func (t *baselineTracker) start(current dayCost) {
	t.reset(current)
	if math.Abs(current.amount) >= t.minDelta && current.amount != 0 {
		t.record(&shift{day: current.day, observed: current.amount})
	}
}

// end closes a resource proven deleted, whose cost on day is $0.
func (t *baselineTracker) end(day time.Time) {
	if t.completes(dayCost{day: day}) {
		t.partial.observed = 0
		return
	}
	baseline := medianCost(t.days)
	if len(t.days) == 0 || math.Abs(baseline) < t.minDelta || baseline == 0 {
		return
	}
	t.record(&shift{day: day, baseline: baseline, window: t.window()})
}

// next adds one day and reports whether it was compared with a baseline.
func (t *baselineTracker) next(current dayCost) bool {
	oldest := current.day.AddDate(0, 0, -maxBaselineDays)
	if len(t.days) >= minBaselinePoints {
		t.warming = false
	}
	t.days = slices.DeleteFunc(t.days, func(d dayCost) bool { return d.day.Before(oldest) })
	if len(t.days) == 0 {
		t.warming = false
	}
	if !t.warming && len(t.days) < minBaselinePoints {
		t.days = append(t.days, current)
		return false
	}
	if !t.shifted(current.amount) {
		t.partial = nil
		t.days = append(t.days, current)
		return true
	}
	if t.completes(current) {
		t.partial.observed = current.amount
		t.partial = nil
		t.reset(current)
		return true
	}
	found := &shift{day: current.day, baseline: medianCost(t.days), observed: current.amount, window: t.window()}
	t.reset(current)
	t.record(found)
	return true
}

func (t *baselineTracker) record(found *shift) {
	t.shifts = append(t.shifts, found)
	t.partial = found
}

// completes reports whether current is the first full day of the last shift: the
// cost moved further the same way on the next day, and no update on that day
// could be a second cause. A change during a day bills part of it at each rate.
func (t *baselineTracker) completes(current dayCost) bool {
	if t.partial == nil || !current.day.Equal(t.partial.day.AddDate(0, 0, 1)) {
		return false
	}
	first, second := t.partial.observed-t.partial.baseline, current.amount-t.partial.observed
	return first*second > 0 && !t.mayChangeOn(current.day)
}

func (t *baselineTracker) shifted(amount float64) bool {
	baseline := medianCost(t.days)
	delta := math.Abs(amount - baseline)
	if delta < t.minDelta {
		return false
	}
	relative := delta / math.Max(math.Abs(baseline), minimumLevel)
	if t.warming {
		return relative >= warmUpShift
	}
	deviations := make([]float64, len(t.days))
	for i, day := range t.days {
		deviations[i] = math.Abs(day.amount - baseline)
	}
	if mad := median(deviations); mad > 0 {
		return madScale*delta/mad >= robustThreshold
	}
	return relative >= flatShift
}

func (t *baselineTracker) reset(current dayCost) {
	t.days = []dayCost{current}
	t.warming = true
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

func utcDay(at time.Time) time.Time {
	at = at.UTC()
	return time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.UTC)
}
