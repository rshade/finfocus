// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"fmt"
	"time"
)

// billingSettledDelay is how long a provider bill takes to post. The settled
// cutoff is the last UTC midnight at least this long before now. One delay
// covers every plugin; a plugin cannot name its own.
const billingSettledDelay = 48 * time.Hour

// noteStillPosting marks a plugin total for a window with no settled time.
const noteStillPosting = "The bill for these days may still be posting"

// SettledCutoff is the last UTC midnight at least billingSettledDelay before now.
func SettledCutoff(now time.Time) time.Time {
	boundary := now.UTC().Add(-billingSettledDelay)
	return time.Date(boundary.Year(), boundary.Month(), boundary.Day(), 0, 0, 0, 0, time.UTC)
}

// actualSettlement is one plugin total and the window that total covers.
// Total is the cost of [CoveredFrom, CoveredTo]. A caller that stops the
// plugin at the cutoff passes that cutoff as CoveredTo; this does not
// re-price a total that already includes time after the cutoff.
type actualSettlement struct {
	Total         float64
	Observations  []DailyObservation
	RequestedFrom time.Time
	RequestedTo   time.Time
	CoveredFrom   time.Time
	CoveredTo     time.Time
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
	sums := make(map[time.Time]float64, len(in.Observations))
	estimated := make(map[time.Time]bool)
	for _, obs := range in.Observations {
		day := utcMidnight(obs.Timestamp)
		if calculated && !in.Cutoff.IsZero() && !day.Before(in.Cutoff) {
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

// estimatesUnsettled reports whether the state estimate is tried before any
// plugin: a bill that is still posting would read as a low actual cost. A
// resource with no creation time has no state estimate and stays in its batch.
func estimatesUnsettled(request ActualCostRequest, resource ResourceDescriptor) bool {
	if request.SkipStateEstimate || !hasNoSettledTime(request, resource) {
		return false
	}
	created, err := ExtractCreatedTimestamp(resource)
	return err == nil && !created.IsZero()
}

// actualQueryEnd is the end to send the plugin: the cutoff when the resource
// has settled time before it, otherwise the requested end. The last time a
// removed resource was seen does not shorten it, because the resource can have
// been billed after that.
func actualQueryEnd(request ActualCostRequest, resource ResourceDescriptor) time.Time {
	if !settlementChangesResult(request) || hasNoSettledTime(request, resource) {
		return request.To
	}
	return request.SettledCutoff
}

// postedResult turns a plugin's own estimate into "no cost data" when only
// posted cost was asked for.
func postedResult(request ActualCostRequest, result *CostResult, err error) (*CostResult, error) {
	if err == nil && request.BilledOnly && result != nil && result.Provenance == CostProvenanceEstimated {
		return nil, ErrNoCostData
	}
	return result, err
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
	cutoff := request.SettledCutoff
	billedOnly := request.BilledOnly
	if request.ExactWindow {
		cutoff = time.Time{}
		billedOnly = false
	}
	settled := settleActualCost(actualSettlement{
		Total:         result.TotalCost,
		Observations:  result.DailyObservations,
		RequestedFrom: request.From,
		RequestedTo:   request.To,
		CoveredFrom:   coveredFrom,
		CoveredTo:     coveredTo,
		ResourceEnd:   resourceLastSeen(resource),
		Cutoff:        cutoff,
		BilledOnly:    billedOnly,
	})
	if result.Provenance == CostProvenanceEstimated {
		// The plugin computed this number, so no part of it is a bill.
		settled.BilledCost, settled.CalculatedCost = 0, 0
		settled.BilledThrough = time.Time{}
		settled.Notes = actualWindowNote(request.From, settled.End, time.Time{}, false)
	}
	result.TotalCost = settled.TotalCost
	result.BilledCost = settled.BilledCost
	result.CalculatedCost = settled.CalculatedCost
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

// aggregateSettlement adds the billed and calculated parts and the daily series
// of results to a group. The series is kept only when every row with a cost has
// one; a partial series would add up to less than the group's total.
func aggregateSettlement(group *CostResult, results []CostResult) {
	complete, hasRate := true, false
	for _, result := range results {
		group.BilledCost += result.BilledCost
		group.CalculatedCost += result.CalculatedCost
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
