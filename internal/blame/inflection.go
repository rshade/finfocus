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

// shift is one day whose cost left its baseline.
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

// scoreSeries finds the days on which one resource's cost shifted. It reads the
// days before the window too, so a level that began earlier is not reported as
// new, and it filters by direction only after a shift resets the baseline.
func scoreSeries(query Query, now time.Time, points []history.DailyPoint, proof lifecycleProof) seriesScore {
	provenance := scoredProvenance(points)
	limit := scoreLimit(query, now, provenance)
	days, currency := qualifyingDays(points, provenance, limit)
	result := seriesScore{provenance: provenance}
	if len(days) == 0 {
		return result
	}
	tracker := baselineTracker{minDelta: query.MinDelta}
	report := func(found *shift, day time.Time) {
		inside := insideWindow(query, day, limit)
		if found == nil || !inside || !matchesDirection(query.Direction, found.observed-found.baseline) {
			return
		}
		found.currency = currency
		result.shifts = append(result.shifts, *found)
	}
	for i, current := range days {
		if i == 0 && proof(current.day, lifecycleCreated) {
			report(tracker.start(current), current.day)
			result.scored = result.scored || insideWindow(query, current.day, limit)
			continue
		}
		compared, found := tracker.next(current)
		result.scored = result.scored || compared && insideWindow(query, current.day, limit)
		report(found, current.day)
	}
	gone := days[len(days)-1].day.AddDate(0, 0, 1)
	if gone.Before(limit) && proof(gone, lifecycleDeleted) {
		report(tracker.end(gone), gone)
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
	minDelta float64
	days     []dayCost
	warming  bool
}

// start begins a resource proven new, whose cost before this day was $0.
func (t *baselineTracker) start(current dayCost) *shift {
	t.reset(current)
	if math.Abs(current.amount) < t.minDelta || current.amount == 0 {
		return nil
	}
	return &shift{day: current.day, observed: current.amount}
}

// end closes a resource proven deleted, whose cost on day is $0.
func (t *baselineTracker) end(day time.Time) *shift {
	baseline := medianCost(t.days)
	if len(t.days) == 0 || math.Abs(baseline) < t.minDelta || baseline == 0 {
		return nil
	}
	return &shift{day: day, baseline: baseline, window: t.window()}
}

func (t *baselineTracker) next(current dayCost) (bool, *shift) {
	if t.warming && len(t.days) >= minBaselinePoints {
		t.warming = false
	}
	if !t.warming {
		oldest := current.day.AddDate(0, 0, -maxBaselineDays)
		t.days = slices.DeleteFunc(t.days, func(d dayCost) bool { return d.day.Before(oldest) })
		if len(t.days) < minBaselinePoints {
			t.days = append(t.days, current)
			return false, nil
		}
	}
	if !t.shifted(current.amount) {
		t.days = append(t.days, current)
		return true, nil
	}
	found := &shift{day: current.day, baseline: medianCost(t.days), observed: current.amount, window: t.window()}
	t.reset(current)
	return true, found
}

func (t *baselineTracker) shifted(amount float64) bool {
	baseline := medianCost(t.days)
	delta := math.Abs(amount - baseline)
	if delta < t.minDelta {
		return false
	}
	relative := delta / math.Max(baseline, minimumLevel)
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
