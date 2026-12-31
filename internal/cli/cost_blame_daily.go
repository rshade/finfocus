package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/logging"
)

// blameBaselineDays is how many days before the first reported day are loaded
// for its baseline.
const blameBaselineDays = 7

// errAllCostLookupsFailed carries no plugin error text, which can name accounts.
var errAllCostLookupsFailed = errors.New(
	"every actual cost lookup failed and no stored daily cost is usable; see the log for the errors")

// blameDailyDeps reads daily costs. Neither function writes.
type blameDailyDeps struct {
	// stored returns the collected points before they are folded by resource.
	stored func(context.Context) ([]history.DailyPoint, error)
	// price asks the plugins for the day buckets of [from, to).
	price func(
		ctx context.Context, resources []engine.ResourceDescriptor, from, to time.Time,
	) (*engine.CostResultWithErrors, error)
}

// blameDaily is the daily series to score and where it came from.
type blameDaily struct {
	points []history.DailyPoint
	source string
	// failed counts resources whose lookup failed, and noData those that the
	// plugins answered without a cost.
	failed int
	noData int
	notes  []string
}

// daySpan holds the UTC days from start up to but not including end.
type daySpan struct{ start, end time.Time }

func (s daySpan) contains(day time.Time) bool { return !day.Before(s.start) && day.Before(s.end) }

// blameLoadSpan is the span to read: the baseline days, then the window. With no
// explicit end it runs through the last complete day, for the resources that
// only have estimates.
func blameLoadSpan(query blame.Query, now time.Time) daySpan {
	first := utcDayFloor(query.From)
	if first.Before(query.From) {
		first = first.AddDate(0, 0, 1)
	}
	end := utcDayFloor(now)
	if query.ToExplicit {
		if asked := utcDayFloor(query.To.Add(time.Second)); asked.Before(end) {
			end = asked
		}
	}
	return daySpan{start: first.AddDate(0, 0, -blameBaselineDays), end: end}
}

type urnDay struct {
	urn string
	day time.Time
}

func dayOf(point history.DailyPoint) urnDay {
	return urnDay{urn: point.ResourceID, day: point.Day.UTC()}
}

// loadBlameDaily returns one point per resource and day. Collected days come
// first, and the plugins are asked only for what is missing.
func loadBlameDaily(
	ctx context.Context,
	deps blameDailyDeps,
	query blame.Query,
	now time.Time,
	resources []engine.ResourceDescriptor,
) (blameDaily, error) {
	span := blameLoadSpan(query, now)
	var result blameDaily
	raw, err := deps.stored(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return blameDaily{}, ctx.Err()
		}
		logging.FromContext(ctx).Debug().Ctx(ctx).Err(err).
			Str("component", "cli").Str("operation", "cost_blame").Msg("stored daily costs unreadable")
		result.notes = append(result.notes, "The stored daily costs could not be read, so they were not used.")
	}
	trusted, dropped := trustedDays(raw, resources, span)
	stored := history.SeriesByResource(trusted)

	missing, gap := missingDays(resources, stored, span, engine.SettledCutoff(now))
	var live []history.DailyPoint
	if len(missing) > 0 {
		priced, priceErr := deps.price(ctx, missing, gap.start, gap.end)
		if priceErr != nil {
			return blameDaily{}, fmt.Errorf("fetching daily costs: %w", priceErr)
		}
		live = result.addLive(priced, missing, stored, span, now)
		if result.failed > 0 && result.noData == 0 && len(live) == 0 && len(stored) == 0 && !anyAnswered(priced) {
			return blameDaily{}, errAllCostLookupsFailed
		}
	}
	result.merge(stored, dropGuessedDays(live, resources))
	result.noteDropped(dropped, engine.SettledCutoff(now))
	result.noteUnbilled()
	return result, nil
}

// trustedDays splits the stored points of resources in span into usable ones and
// the days that are not. A day whose bill was still posting when it was
// collected is dropped whole: part of it would look like a cheaper day.
func trustedDays(
	points []history.DailyPoint, resources []engine.ResourceDescriptor, span daySpan,
) ([]history.DailyPoint, map[urnDay]struct{}) {
	wanted := countDescriptors(resources)
	dropped := make(map[urnDay]struct{})
	var inSpan []history.DailyPoint
	for _, point := range points {
		if wanted[point.ResourceID] == 0 || !span.contains(point.Day.UTC()) {
			continue
		}
		inSpan = append(inSpan, point)
		complete := engine.SettledCutoff(point.WrittenAt)
		if point.Provenance == history.DailyProvenanceEstimated {
			complete = utcDayFloor(point.WrittenAt)
		}
		if !point.Day.Before(complete) {
			dropped[dayOf(point)] = struct{}{}
		}
	}
	trusted := make([]history.DailyPoint, 0, len(inSpan))
	for _, point := range inSpan {
		if _, bad := dropped[dayOf(point)]; !bad {
			trusted = append(trusted, point)
		}
	}
	return trusted, dropped
}

// missingDays returns the resources that lack a day in span, and the span that
// covers what they lack. A day before the creation time counts too: Pulumi records
// the import time there for an imported resource. A day after cutoff is not
// missing for a resource with a bill, whose later days are never scored. Bills are
// compared only with bills, so once a resource has one, or is asked about at all,
// each of its days without a bill is missing.
func missingDays(
	resources []engine.ResourceDescriptor, stored []history.DailyPoint, span daySpan, cutoff time.Time,
) ([]engine.ResourceDescriptor, daySpan) {
	known := newStoredCoverage(stored)
	var missing []engine.ResourceDescriptor
	var gap daySpan
	for _, resource := range resources {
		if engine.IsPulumiInternalType(resource.Type) {
			continue
		}
		lacks := known.lacks(resource.ID, span, cutoff)
		if lacks.start.IsZero() {
			continue
		}
		missing = append(missing, resource)
		if gap.start.IsZero() || lacks.start.Before(gap.start) {
			gap.start = lacks.start
		}
		if lacks.end.After(gap.end) {
			gap.end = lacks.end
		}
	}
	return missing, gap
}

// storedCoverage says which days of which resources are stored.
type storedCoverage struct {
	have, bills     map[urnDay]struct{}
	settles, billed map[string]bool
}

func newStoredCoverage(stored []history.DailyPoint) storedCoverage {
	known := storedCoverage{
		have: make(map[urnDay]struct{}, len(stored)), bills: make(map[urnDay]struct{}, len(stored)),
		settles: make(map[string]bool), billed: make(map[string]bool),
	}
	for _, point := range stored {
		known.have[dayOf(point)] = struct{}{}
		if point.Provenance != history.DailyProvenanceEstimated {
			known.settles[point.ResourceID] = true
		}
		if point.Provenance == history.DailyProvenanceBilled {
			known.bills[dayOf(point)] = struct{}{}
			known.billed[point.ResourceID] = true
		}
	}
	return known
}

// lacks returns the days to ask for, zero when there are none.
func (c storedCoverage) lacks(urn string, span daySpan, cutoff time.Time) daySpan {
	if c.settles[urn] && cutoff.Before(span.end) {
		span.end = cutoff
	}
	if !c.billed[urn] && missingSpan(urn, span, c.have).start.IsZero() {
		return daySpan{}
	}
	return missingSpan(urn, span, c.bills)
}

// missingSpan runs from the first to the last day of span that have lacks for
// urn. It is zero when nothing is missing.
func missingSpan(urn string, span daySpan, have map[urnDay]struct{}) daySpan {
	var gap daySpan
	for day := span.start; day.Before(span.end); day = day.AddDate(0, 0, 1) {
		if _, ok := have[urnDay{urn, day}]; ok {
			continue
		}
		if gap.start.IsZero() {
			gap.start = day
		}
		gap.end = day.AddDate(0, 0, 1)
	}
	return gap
}

// createdTime is the time the cloud resource was created, and zero when Pulumi
// recorded none.
func createdTime(resource engine.ResourceDescriptor) time.Time {
	text, _ := resource.Properties[engine.PropertyPulumiCreated].(string)
	created, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return time.Time{}
	}
	return created.UTC()
}

// addLive returns the plugins' day buckets and counts the resources nobody
// answered for.
func (d *blameDaily) addLive(
	priced *engine.CostResultWithErrors,
	resources []engine.ResourceDescriptor,
	stored []history.DailyPoint,
	span daySpan,
	now time.Time,
) []history.DailyPoint {
	collected, report := collectDailyPoints(priced, resources, now)
	live := make([]history.DailyPoint, 0, len(collected))
	for _, point := range collected {
		if span.contains(point.Day.UTC()) {
			live = append(live, point)
		}
	}
	noData := resourcesWithoutData(priced)
	unanswered, unbilled := make(map[string]struct{}), make(map[string]struct{})
	for _, failure := range report.Errors {
		switch {
		case resourceStored(stored, failure.Resource):
		case noData[failure.Resource]:
			unbilled[failure.Resource] = struct{}{}
		default:
			unanswered[failure.Resource] = struct{}{}
		}
	}
	d.failed = len(unanswered)
	if d.failed > 0 {
		d.notes = append(d.notes, fmt.Sprintf(
			"The cost lookup failed for %s, so any change there is not listed.",
			pluralize(d.failed, "resource", "resources")))
	}
	d.noData = len(unbilled)
	if d.noData > 0 {
		d.notes = append(d.notes, fmt.Sprintf(
			"The plugins have no cost data for %s, so no change there is listed.",
			pluralize(d.noData, "resource", "resources")))
	}
	return history.SeriesByResource(live)
}

// resourcesWithoutData returns the resources whose every error is an answer: the
// plugin has no cost for the resource, or does not price its type.
func resourcesWithoutData(priced *engine.CostResultWithErrors) map[string]bool {
	answered := make(map[string]bool)
	if priced == nil {
		return answered
	}
	for _, detail := range priced.Errors {
		answer := errors.Is(detail.Error, engine.ErrNoCostData) || slices.Contains(
			[]codes.Code{codes.NotFound, codes.InvalidArgument, codes.Unimplemented}, status.Code(detail.Error))
		before, seen := answered[detail.ResourceID]
		answered[detail.ResourceID] = answer && (before || !seen)
	}
	return answered
}

// anyAnswered reports whether a plugin returned a cost, even one without days.
func anyAnswered(priced *engine.CostResultWithErrors) bool {
	if priced == nil {
		return false
	}
	for i := range priced.Results {
		if priced.Results[i].Error == nil {
			return true
		}
	}
	return false
}

// dropGuessedDays leaves out estimates of days before a resource's creation time.
// Only a charge proves that an imported resource existed then.
func dropGuessedDays(points []history.DailyPoint, resources []engine.ResourceDescriptor) []history.DailyPoint {
	created := make(map[string]time.Time, len(resources))
	for _, resource := range resources {
		day := utcDayFloor(createdTime(resource))
		if known, ok := created[resource.ID]; !ok || day.Before(known) {
			created[resource.ID] = day
		}
	}
	return slices.DeleteFunc(points, func(point history.DailyPoint) bool {
		return point.Provenance == history.DailyProvenanceEstimated && point.Day.Before(created[point.ResourceID])
	})
}

// noteUnbilled says that days without a bill are left out of a billed series.
func (d *blameDaily) noteUnbilled() {
	billed, mixed := make(map[string]bool), make(map[string]struct{})
	for _, point := range d.points {
		if point.Provenance == history.DailyProvenanceBilled {
			billed[point.ResourceID] = true
		}
	}
	for _, point := range d.points {
		if billed[point.ResourceID] && point.Provenance != history.DailyProvenanceBilled {
			mixed[point.ResourceID] = struct{}{}
		}
	}
	if len(mixed) > 0 {
		d.notes = append(d.notes, fmt.Sprintf(
			"%s both billed days and days not marked as billed. Only the billed days were compared, "+
				"so an earlier change can be missing.",
			pluralize(len(mixed), "resource has", "resources have")))
	}
}

// merge keeps the stored value of a day over a live one, except a day without a
// bill that has one now.
func (d *blameDaily) merge(stored, live []history.DailyPoint) {
	billedNow := make(map[urnDay]struct{})
	for _, point := range live {
		if point.Provenance == history.DailyProvenanceBilled {
			billedNow[dayOf(point)] = struct{}{}
		}
	}
	taken := make(map[urnDay]struct{}, len(stored))
	for _, point := range stored {
		if _, ok := billedNow[dayOf(point)]; ok && point.Provenance != history.DailyProvenanceBilled {
			continue
		}
		taken[dayOf(point)] = struct{}{}
		d.points = append(d.points, point)
	}
	used := false
	for _, point := range live {
		if _, ok := taken[dayOf(point)]; !ok {
			used = true
			d.points = append(d.points, point)
		}
	}
	switch {
	case used && len(taken) > 0:
		d.source = blame.SourceMerged
	case used:
		d.source = blame.SourceLivePlugin
	case len(taken) > 0:
		d.source = blame.SourceStored
	default:
		d.source = blame.SourceUnavailable
		d.notes = append(d.notes, "No daily costs were found. "+
			"Use a plugin that reports daily costs, or run finfocus cost history collect-daily.")
	}
}

// noteDropped says how many stored days became gaps. A day that is not settled
// yet is left out: no source has its final bill.
func (d *blameDaily) noteDropped(dropped map[urnDay]struct{}, cutoff time.Time) {
	for _, point := range d.points {
		delete(dropped, dayOf(point))
	}
	gaps := make(map[time.Time]struct{})
	for lost := range dropped {
		if lost.day.Before(cutoff) {
			gaps[lost.day] = struct{}{}
		}
	}
	if len(gaps) > 0 {
		d.notes = append(d.notes, fmt.Sprintf(
			"%s collected before the bill finished posting and not used. "+
				"Run finfocus cost history collect-daily to collect again.",
			pluralize(len(gaps), "stored day was", "stored days were")))
	}
}
