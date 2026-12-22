// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"
)

// billingSettledDelay is how long a provider bill takes to post. The settled
// cutoff is the last UTC midnight at least this long before now. One delay
// covers every bill; a plugin cannot name its own. Only a cost the plugin marked
// BILLED has a posting delay.
const billingSettledDelay = 48 * time.Hour

const (
	// noteStillPosting marks a billed total that holds days still posting.
	noteStillPosting = "The bill for these days may still be posting"
	// notePartlyBilled marks a total whose settled days are not all BILLED.
	notePartlyBilled = "Only part of this is marked as a bill"
	// notePluginEstimate marks a cost the plugin computed.
	notePluginEstimate = "Estimated by the plugin, not a bill"
	// settledTotalTolerance absorbs float noise when day amounts are compared
	// with the total they add up to.
	settledTotalTolerance = 1e-6
)

// errNotMarkedBilled is a cost the billed basis leaves out.
var errNotMarkedBilled = fmt.Errorf("%w: the plugin did not mark its cost as billed", ErrNoCostData)

func isNotMarkedBilled(err error) bool {
	return errors.Is(err, errNotMarkedBilled)
}

// SettledCutoff is the last UTC midnight at least billingSettledDelay before now.
func SettledCutoff(now time.Time) time.Time {
	boundary := now.UTC().Add(-billingSettledDelay)
	return time.Date(boundary.Year(), boundary.Month(), boundary.Day(), 0, 0, 0, 0, time.UTC)
}

// actualSettlement is one plugin total and the window that total covers.
// Total is the cost of [CoveredFrom, CoveredTo]. A caller passes a Cutoff only
// for a bill, with the part of it before that cutoff as Total; this does not
// re-price a total that already includes time after the cutoff.
type actualSettlement struct {
	Total         float64
	Observations  []DailyObservation
	RequestedFrom time.Time
	RequestedTo   time.Time
	// CoveredFrom/CoveredTo bound the interval that Total represents.
	CoveredFrom time.Time
	CoveredTo   time.Time
	// CreatedAt is the resource's creation time when known (zero for external
	// or unknown resources). A resource created after UTC midnight on its first
	// day was only billed for the hours it ran, not the whole day.
	CreatedAt time.Time
	// ResourceEnd stops the calculated tail, never the billed part. Zero means
	// the resource is still live through RequestedTo.
	ResourceEnd time.Time
	Cutoff      time.Time
	BilledOnly  bool
}

// settledActual is the actual-cost row after the billed window is applied.
type settledActual struct {
	TotalCost          float64
	BilledCost         float64
	CalculatedCost     float64
	BilledThrough      time.Time
	Hourly             float64
	Monthly            float64
	DayRate            float64
	DailyCosts         []float64
	DailyCostEstimated []bool
	Notes              string
	// Calculated is true when a tail was added past the cutoff.
	Calculated bool
	End        time.Time
}

// settleActualCost derives the rate from the billed part and, when the
// requested window runs past the cutoff, adds that rate for the rest.
// hourly and monthly always come from the billed part. A zero total is left
// as it is: a billed $0, a refusal, and no data are not rates to extend.
func settleActualCost(in actualSettlement) settledActual {
	coveredFrom := in.CoveredFrom
	if coveredFrom.IsZero() {
		coveredFrom = in.RequestedFrom
	}
	billedEnd := in.CoveredTo
	if billedEnd.IsZero() {
		billedEnd = in.RequestedTo
	}
	pastCutoff := !in.Cutoff.IsZero() && in.RequestedTo.After(in.Cutoff)
	settling := pastCutoff && in.Cutoff.After(coveredFrom)
	if settling {
		billedEnd = earlierTime(billedEnd, in.Cutoff)
	}
	coveredFrom = coveredStartForDailyRows(in, coveredFrom, billedEnd)
	billedSpan := max(billedEnd.Sub(coveredFrom), 0)
	hourly := 0.0
	if billedSpan > 0 {
		hourly = in.Total / billedSpan.Hours()
	}

	displayEnd := in.RequestedTo
	var billedThrough time.Time
	calculated := 0.0
	if settling && in.Total != 0 && billedSpan > 0 {
		billedThrough = in.Cutoff
		displayEnd = in.Cutoff
		tailEnd := earlierTime(in.RequestedTo, in.ResourceEnd)
		if !in.BilledOnly && tailEnd.After(in.Cutoff) {
			displayEnd = tailEnd
			calculated = in.Total * float64(tailEnd.Sub(in.Cutoff)) / float64(billedSpan)
		}
	}
	extended := calculated != 0

	out := settledActual{
		TotalCost:      in.Total + calculated,
		CalculatedCost: calculated,
		BilledThrough:  billedThrough,
		Calculated:     extended,
		Hourly:         hourly,
		Monthly:        hourly * hoursPerMonth,
		End:            displayEnd,
		Notes:          actualWindowNote(in.RequestedFrom, displayEnd, billedThrough, extended),
	}
	if !billedThrough.IsZero() {
		out.BilledCost = in.Total
	}
	if pastCutoff && !settling {
		out.Notes += ". " + noteStillPosting
	}
	out.DailyCosts, out.DailyCostEstimated, out.DayRate = settledDailyCosts(
		in, coveredFrom, billedEnd, displayEnd, hourly, extended,
	)
	return out
}

// billedThroughDate is the last whole UTC day before the cutoff. The cutoff is
// a midnight, so the day it opens is not billed.
func billedThroughDate(cutoff time.Time) string {
	return lastCoveredDay(cutoff).Format(time.DateOnly)
}

func earlierTime(end, bound time.Time) time.Time {
	if !bound.IsZero() && bound.Before(end) {
		return bound
	}
	return end
}

// CalculatedActualNote is the row sentence when a cost continues past the
// billed date. Empty when billedThrough is empty.
func CalculatedActualNote(billedThrough string) string {
	if billedThrough == "" {
		return ""
	}
	return fmt.Sprintf("Billed through %s; the rest is calculated, not a bill.", billedThrough)
}

// ActualCostWarning is the footer and stderr sentence for that same date.
// It is not a JSON field.
func ActualCostWarning(billedThrough string) string {
	if billedThrough == "" {
		return ""
	}
	return fmt.Sprintf("Warning: costs after %s are calculated, not a bill.", billedThrough)
}

// ActualCostWarnings is one warning per distinct billed-through date on
// results that include a calculated amount. Tables print them in the footer.
// JSON and NDJSON print them on stderr.
func ActualCostWarnings(results []CostResult) []string {
	seen := map[string]struct{}{}
	var lines []string
	for _, result := range results {
		if result.CalculatedCost == 0 || result.BilledThrough == "" {
			continue
		}
		if _, ok := seen[result.BilledThrough]; ok {
			continue
		}
		seen[result.BilledThrough] = struct{}{}
		lines = append(lines, ActualCostWarning(result.BilledThrough))
	}
	return lines
}

func actualWindowNote(from, to, billedThrough time.Time, calculated bool) string {
	note := fmt.Sprintf(
		"Actual cost from %s to %s",
		from.UTC().Format("2006-01-02"),
		to.UTC().Format("2006-01-02"),
	)
	switch {
	case calculated:
		note += ". " + CalculatedActualNote(billedThroughDate(billedThrough))
	case !billedThrough.IsZero():
		note += fmt.Sprintf(". Billed through %s.", billedThroughDate(billedThrough))
	}
	return note
}

// settledDailyCosts keeps a real plugin day series and marks days after the
// cutoff estimated. One bucket stamped on the first day of a longer window is
// the window total, not that day's cost, so the series is left out.
func settledDailyCosts(
	in actualSettlement,
	coveredFrom, billedEnd, displayEnd time.Time,
	hourly float64,
	calculated bool,
) ([]float64, []bool, float64) {
	if !realDailySeries(in.Observations, coveredFrom, billedEnd) {
		if hourly == 0 {
			return nil, nil, 0
		}
		return nil, nil, hourly * hoursPerDay
	}
	// The total holds only the days before the cutoff, so later ones stay out
	// of the series even when a $0 bill leaves no rate to continue.
	cutAtCutoff := in.Cutoff.After(coveredFrom)
	sums := make(map[time.Time]float64, len(in.Observations))
	estimated := make(map[time.Time]bool)
	for _, obs := range in.Observations {
		day := utcMidnight(obs.Timestamp)
		if cutAtCutoff && !day.Before(in.Cutoff) {
			continue
		}
		sums[day] += obs.Cost
		estimated[day] = estimated[day] || obs.Estimated
	}
	startDay := utcMidnight(in.RequestedFrom)
	last := lastCoveredDay(displayEnd)
	if last.Before(startDay) {
		if hourly == 0 {
			return nil, nil, 0
		}
		return nil, nil, hourly * hoursPerDay
	}
	costs := make([]float64, 0, int(last.Sub(startDay).Hours()/hoursPerDay)+1)
	marks := make([]bool, 0, cap(costs))
	for day := startDay; !day.After(last); day = day.AddDate(0, 0, 1) {
		if calculated && !day.Before(in.Cutoff) {
			costs = append(costs, hourly*estimatedDayHours(day, in.Cutoff, displayEnd))
			marks = append(marks, true)
			continue
		}
		costs = append(costs, sums[day])
		marks = append(marks, estimated[day])
	}
	return costs, marks, 0
}

func estimatedDayHours(day, cutoff, displayEnd time.Time) float64 {
	dayStart := day
	dayEnd := day.Add(hoursPerDay * time.Hour)
	if cutoff.After(dayStart) {
		dayStart = cutoff
	}
	if dayEnd.After(displayEnd) {
		dayEnd = displayEnd
	}
	hours := dayEnd.Sub(dayStart).Hours()
	if hours < 0 {
		return 0
	}
	return hours
}

// coveredStartForDailyRows widens coveredFrom back to UTC midnight of its day
// when the plugin returned whole-day rows covering that entire day (such as
// AWS Cost Explorer). It leaves coveredFrom alone when the resource was created
// after that midnight, when observations have non-midnight (sub-day) timestamps
// on the first day, when there are no complete later days to compare against,
// or when the first day's cost is closer to the partial-day fraction than to a
// full day's cost.
func coveredStartForDailyRows(
	in actualSettlement,
	coveredFrom, billedEnd time.Time,
) time.Time {
	startDay := utcMidnight(coveredFrom)
	if coveredFrom.UTC().Equal(startDay) {
		return coveredFrom
	}
	if !in.CreatedAt.IsZero() && in.CreatedAt.After(startDay) {
		return coveredFrom
	}
	if !realDailySeries(in.Observations, coveredFrom, billedEnd) {
		return coveredFrom
	}

	cutAtCutoff := !in.Cutoff.IsZero() && in.Cutoff.After(coveredFrom)
	firstDayCost, fullDayCosts, ok := collectWholeDayCosts(in.Observations, startDay, billedEnd, in.Cutoff, cutAtCutoff)
	if !ok || len(fullDayCosts) == 0 {
		return coveredFrom
	}
	var fullDaySum float64
	for _, cost := range fullDayCosts {
		fullDaySum += cost
	}
	fullDayAvg := fullDaySum / float64(len(fullDayCosts))
	if fullDayAvg <= 0 {
		return coveredFrom
	}
	remainingHours := startDay.Add(hoursPerDay * time.Hour).Sub(coveredFrom.UTC()).Hours()
	partialExpected := fullDayAvg * (remainingHours / hoursPerDay)
	if math.Abs(firstDayCost-fullDayAvg) < math.Abs(firstDayCost-partialExpected) {
		return startDay
	}
	return coveredFrom
}

// collectWholeDayCosts sums the start day and each complete later UTC day from
// observations. It returns ok=false when the start day has no observation or
// carries a non-midnight (sub-day) timestamp.
func collectWholeDayCosts(
	observations []DailyObservation,
	startDay, billedEnd, cutoff time.Time,
	cutAtCutoff bool,
) (float64, map[time.Time]float64, bool) {
	var firstDayCost float64
	hasFirstDay := false
	fullDayCosts := make(map[time.Time]float64)

	for _, obs := range observations {
		ts := obs.Timestamp.UTC()
		day := utcMidnight(ts)
		if cutAtCutoff && !day.Before(cutoff) {
			continue
		}
		if day.Equal(startDay) {
			if !ts.Equal(startDay) {
				return 0, nil, false
			}
			hasFirstDay = true
			firstDayCost += obs.Cost
			continue
		}
		if day.After(startDay) && !day.Add(hoursPerDay*time.Hour).After(billedEnd) {
			fullDayCosts[day] += obs.Cost
		}
	}
	return firstDayCost, fullDayCosts, hasFirstDay
}

// realDailySeries reports whether observations are one cost per day. A single
// UTC day of buckets is that day's cost only when the billed window is at most
// one day; aws-ce stamps a whole-window total on the first day.
func realDailySeries(observations []DailyObservation, coveredFrom, coveredTo time.Time) bool {
	if len(observations) == 0 {
		return false
	}
	days := make(map[time.Time]struct{}, len(observations))
	for _, observation := range observations {
		days[utcMidnight(observation.Timestamp)] = struct{}{}
	}
	if len(days) > 1 {
		return true
	}
	span := coveredTo.Sub(coveredFrom)
	return span > 0 && span <= hoursPerDay*time.Hour
}

func lastCoveredDay(end time.Time) time.Time {
	midnight := utcMidnight(end)
	if end.UTC().Equal(midnight) {
		return midnight.AddDate(0, 0, -1)
	}
	return midnight
}

func utcMidnight(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// prepareActualRequest stamps the settled cutoff from the engine clock. An
// exact window is left alone so history and billed-rate lookups keep the
// plugin window they asked for.
func (e *Engine) prepareActualRequest(request ActualCostRequest) ActualCostRequest {
	if request.BilledOnly {
		// A list-price estimate is not posted cost.
		request.SkipStateEstimate = true
	}
	if request.ExactWindow || !request.SettledCutoff.IsZero() {
		return request
	}
	request.SettledCutoff = SettledCutoff(e.now())
	return request
}

// settlementChangesResult reports whether the cutoff changes what a row holds.
// A window that ends by the cutoff keeps its existing cache key.
func settlementChangesResult(request ActualCostRequest) bool {
	return !request.ExactWindow && !request.SettledCutoff.IsZero() && request.To.After(request.SettledCutoff)
}

// hasNoSettledTime reports whether all of the resource's time in the window is
// after the cutoff, so no part of its bill has settled.
func hasNoSettledTime(request ActualCostRequest, resource ResourceDescriptor) bool {
	if !settlementChangesResult(request) {
		return false
	}
	start, existed := resourceActualStart(resource, request.From, request.To)
	return existed && !start.Before(request.SettledCutoff)
}

// postedResult turns a cost that is not a marked bill into "no cost data" when
// only posted cost was asked for. A resource that did not exist in the window
// has no plugin cost to mark: its $0 is core's own.
func postedResult(
	request ActualCostRequest, resource ResourceDescriptor, result *CostResult, err error,
) (*CostResult, error) {
	if err != nil || !request.BilledOnly || result == nil || isSettledBill(result, request.SettledCutoff) {
		return result, err
	}
	if _, existed := resourceActualStart(resource, request.From, request.To); !existed {
		return result, nil
	}
	return nil, errNotMarkedBilled
}

// isSettledBill reports whether every settled amount of a result is marked
// BILLED. Provenance alone is a rank, which one billed row is enough for, so a
// response that mixes rows is read day by day. Days after the cutoff do not
// count: a bill may end with the plugin's estimate for today. When no day is
// before the cutoff there is nothing settled to cut to, so every day counts.
func isSettledBill(result *CostResult, cutoff time.Time) bool {
	if result.Provenance != CostProvenanceBilled {
		return false
	}
	isSettled := func(day DailyObservation) bool {
		return cutoff.IsZero() || day.Timestamp.Before(cutoff)
	}
	anySettled := slices.ContainsFunc(result.DailyObservations, isSettled)
	return !slices.ContainsFunc(result.DailyObservations, func(day DailyObservation) bool {
		return !day.Billed && (!anySettled || isSettled(day))
	})
}

// settledPart is the part of a bill before the cutoff, added up from the
// plugin's own days. ok is false when the days do not add up to the total, as
// for a plugin that sends one amount for the whole window: how much of that is
// settled is not known.
func settledPart(result *CostResult, cutoff, coveredFrom, coveredTo time.Time) (float64, bool) {
	if !realDailySeries(result.DailyObservations, coveredFrom, coveredTo) {
		return 0, false
	}
	settled, all := 0.0, 0.0
	for _, day := range result.DailyObservations {
		all += day.Cost
		if day.Timestamp.Before(cutoff) {
			settled += day.Cost
		}
	}
	return settled, math.Abs(all-result.TotalCost) <= settledTotalTolerance*max(1, math.Abs(result.TotalCost))
}

// settledBreakdown is the plugin's own split of the days before the cutoff.
func settledBreakdown(observations []DailyObservation, cutoff time.Time) map[string]float64 {
	out := make(map[string]float64)
	for _, day := range observations {
		if day.Source != "" && day.Timestamp.Before(cutoff) {
			out[day.Source] += day.Cost
		}
	}
	return out
}

// BilledBasisWarnings says, per plugin, how many resources the billed basis left
// out because the plugin did not mark their cost as billed. Without it those
// rows are silently missing from JSON and FinFocus Web.
func BilledBasisWarnings(details []ErrorDetail) []string {
	left := map[string]int{}
	for _, detail := range details {
		if isNotMarkedBilled(detail.Error) {
			left[detail.PluginName]++
		}
	}
	lines := make([]string, 0, len(left))
	for _, plugin := range slices.Sorted(maps.Keys(left)) {
		lines = append(lines, fmt.Sprintf("Warning: --basis billed leaves out %s: %s does not mark its cost as billed.",
			countUnit(left[plugin], "resource"), plugin))
	}
	return lines
}

// resourceLastSeen reads pulumi:lastSeen. A missing or unparseable value means
// the resource is still on the stack.
func resourceLastSeen(resource ResourceDescriptor) time.Time {
	raw, ok := resource.Properties[PropertyPulumiLastSeen].(string)
	if !ok {
		return time.Time{}
	}
	seen, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}
	}
	return seen
}

// settlementFor picks what settleActualCost works from. A cutoff is returned
// only for a bill, because only a bill posts late. Any other cost is the
// plugin's own figure for the whole window and is kept as it is, with a note
// that says what is not known about it.
func settlementFor(
	result *CostResult,
	resource ResourceDescriptor,
	request ActualCostRequest,
	coveredFrom, coveredTo time.Time,
) (float64, time.Time, string) {
	switch {
	case result.Provenance == CostProvenanceEstimated:
		return result.TotalCost, time.Time{}, notePluginEstimate
	case !settlementChangesResult(request):
		return result.TotalCost, time.Time{}, ""
	case result.Provenance == CostProvenanceUnspecified:
		return result.TotalCost, time.Time{}, unmarkedNote(request.SettledCutoff)
	case !isSettledBill(result, request.SettledCutoff):
		return result.TotalCost, time.Time{}, notePartlyBilled
	case hasNoSettledTime(request, resource):
		return result.TotalCost, request.SettledCutoff, ""
	}
	settled, ok := settledPart(result, request.SettledCutoff, coveredFrom, coveredTo)
	if !ok {
		return result.TotalCost, time.Time{}, noteStillPosting
	}
	return settled, request.SettledCutoff, ""
}

// unmarkedNote is the row sentence for a cost whose plugin did not say whether
// it is a bill, in a window that runs past the cutoff.
func unmarkedNote(cutoff time.Time) string {
	return fmt.Sprintf(
		"The plugin did not mark this as a bill or an estimate; if it is a bill, costs after %s may still be posting",
		billedThroughDate(cutoff),
	)
}

// applyActualSettlement writes the shared actual-cost figures onto result.
// Unary and batch paths both call it, and nowhere else derives the tail.
func applyActualSettlement(
	result *CostResult,
	resource ResourceDescriptor,
	request ActualCostRequest,
	coveredFrom, coveredTo time.Time,
) {
	if result == nil {
		return
	}
	total, cutoff, note := settlementFor(result, resource, request, coveredFrom, coveredTo)
	billedPart, estimatedPart, pluginEstimated := pluginEstimateSplit(result, cutoff)
	var createdAt time.Time
	if !IsExternalResource(resource) {
		if created, err := ExtractCreatedTimestamp(resource); err == nil {
			createdAt = created
		}
	}
	settled := settleActualCost(actualSettlement{
		Total:         total,
		Observations:  result.DailyObservations,
		RequestedFrom: request.From,
		RequestedTo:   request.To,
		CoveredFrom:   coveredFrom,
		CoveredTo:     coveredTo,
		CreatedAt:     createdAt,
		ResourceEnd:   resourceLastSeen(resource),
		Cutoff:        cutoff,
		BilledOnly:    request.BilledOnly,
	})
	if note != "" {
		settled.Notes += ". " + note
	}
	if cutoff.After(coveredFrom) && len(result.Breakdown) > 0 {
		result.Breakdown = settledBreakdown(result.DailyObservations, cutoff)
	}
	result.TotalCost = settled.TotalCost
	result.BilledCost = settled.BilledCost
	result.CalculatedCost = settled.CalculatedCost
	result.EstimatedCost = estimatedPart
	result.PluginEstimated = pluginEstimated
	if pluginEstimated && result.BilledCost == 0 {
		result.BilledCost = billedPart
	}
	result.Hourly = settled.Hourly
	result.Monthly = settled.Monthly
	result.DayRate = settled.DayRate
	result.DailyCosts = settled.DailyCosts
	result.DailyCostEstimated = settled.DailyCostEstimated
	result.Notes = settled.Notes
	result.StartDate = request.From
	result.EndDate = settled.End
	result.CostPeriod = FormatPeriod(request.From, settled.End)
	if settled.BilledThrough.IsZero() {
		result.BilledThrough = ""
	} else {
		result.BilledThrough = billedThroughDate(settled.BilledThrough)
	}
}

// pluginEstimateSplit reports whether a plugin marked any included part of
// result as ESTIMATED, and returns the billed and estimated sums. When cutoff
// is non-zero, core settled the bill and discarded days at or after cutoff, so
// the result is not a plugin estimate.
func pluginEstimateSplit(result *CostResult, cutoff time.Time) (float64, float64, bool) {
	if !cutoff.IsZero() {
		return 0, 0, false
	}
	if result.Provenance == CostProvenanceEstimated {
		return 0, result.TotalCost, true
	}
	if !result.marked.HasEstimated {
		return 0, 0, false
	}
	return result.marked.Billed, result.marked.Estimated, true
}

// aggregateSettlement adds the billed, calculated, and estimated parts and the
// daily series of results to a group. The series is kept only when every row
// with a cost has one; a partial series would add up to less than the group's
// total.
func aggregateSettlement(group *CostResult, results []CostResult) {
	complete, hasRate := true, false
	for _, result := range results {
		group.BilledCost += result.BilledCost
		group.CalculatedCost += result.CalculatedCost
		group.EstimatedCost += result.EstimatedCost
		group.PluginEstimated = group.PluginEstimated || result.PluginEstimated
		if result.BilledThrough != "" && (group.BilledThrough == "" || result.BilledThrough < group.BilledThrough) {
			group.BilledThrough = result.BilledThrough
		}
		hasRate = hasRate || result.DayRate != 0 || len(result.DailyCosts) > 0
		if len(result.DailyCosts) == 0 && result.TotalCost != 0 {
			complete = false
		}
	}
	if !complete {
		if hasRate {
			group.DayRate = group.Hourly * hoursPerDay
		}
		return
	}
	sumDailySeries(group, results)
}

// sumDailySeries adds the daily series of results by day. A day is marked
// estimated when any row's day is.
func sumDailySeries(group *CostResult, results []CostResult) {
	for _, result := range results {
		for len(group.DailyCosts) < len(result.DailyCosts) {
			group.DailyCosts = append(group.DailyCosts, 0)
		}
		for i, cost := range result.DailyCosts {
			group.DailyCosts[i] += cost
		}
		for len(group.DailyCostEstimated) < len(result.DailyCostEstimated) {
			group.DailyCostEstimated = append(group.DailyCostEstimated, false)
		}
		for i, estimated := range result.DailyCostEstimated {
			group.DailyCostEstimated[i] = group.DailyCostEstimated[i] || estimated
		}
	}
}
