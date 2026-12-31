package blame

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/sourcepos"
)

// Analyze finds the days on which spend shifted and explains each shift. Equal
// inputs give equal reports. The display fields are left empty.
func Analyze(in Input) Report {
	cutoff := engine.SettledCutoff(in.Now)
	report := Report{
		Stack:                    in.Stack,
		Window:                   engine.DateRange{Start: in.Query.From, End: in.Query.To},
		Direction:                in.Query.Direction,
		CorrelationWindowSeconds: int64(in.Query.CorrelationWindow / time.Second),
		MinDelta:                 in.Query.MinDelta,
		Availability:             in.Availability,
		Inflections:              []SpendInflection{},
	}
	report.Availability.Notes = slices.Clone(in.Availability.Notes)
	report.Availability.SettledThrough = cutoff.AddDate(0, 0, -1).Format(time.DateOnly)
	report.Availability.DependencyGraph = in.Graph.Available

	work := newAnalysis(in)
	targets := reportedTargets(in)
	report.Considered = len(targets)
	postsLate := len(work.daily) == 0
	hidden := 0
	pastCutoff := in.Query.ToExplicit && !in.Query.To.Before(cutoff)
	var replaced []string
	for _, target := range targets {
		points := work.daily[target.URN]
		if len(points) == 0 {
			continue
		}
		evidence := work.correlator.evidence(target)
		scored := scoreSeries(in.Query, in.Now, points, evidence)
		hidden += hiddenShifts(in.Query, in.Now, points, evidence, scored.shifts)
		if scored.provenance != history.DailyProvenanceEstimated {
			postsLate = true
		} else if scored.scored && !in.Query.ToExplicit {
			report.Window.End = utcDay(in.Now).Add(-time.Second)
			pastCutoff = true
		}
		if scored.replaced {
			replaced = append(replaced, target.URN)
		}
		for _, found := range scored.shifts {
			work.add(target, found, scored.provenance)
		}
	}
	if postsLate && pastCutoff {
		report.Availability.Notes = append(report.Availability.Notes, fmt.Sprintf(
			"Bills after %s are still posting, so later billed days were not compared.",
			report.Availability.SettledThrough,
		))
	}
	if hidden > 0 {
		report.Availability.Notes = append(report.Availability.Notes, hiddenNote(hidden))
	}
	if len(replaced) > 0 {
		report.Availability.Notes = append(report.Availability.Notes, replacedNote(replaced))
	}
	report.Inflections = append(report.Inflections, work.inflections()...)
	if len(report.Inflections) > 0 {
		report.Currency = report.Inflections[0].Currency
	}
	return report
}

// replacedNote names the first of urns, so the list stays short.
func replacedNote(urns []string) string {
	names := urns[0]
	if more := len(urns) - 1; more > 0 {
		names = fmt.Sprintf("%s and %d more", names, more)
	}
	return fmt.Sprintf("No daily cost from before the replacement was found for %s, "+
		"so a cost change there is not listed.", names)
}

func reportedTargets(in Input) []Target {
	seen := make(map[string]bool, len(in.Targets))
	var targets []Target
	for _, target := range in.Targets {
		if seen[target.URN] || in.Query.URN != "" && target.URN != in.Query.URN {
			continue
		}
		seen[target.URN] = true
		targets = append(targets, target)
	}
	return targets
}

// analysis holds the indexes that every shift of one report shares.
type analysis struct {
	correlator *correlator
	graph      engine.DependencyGraph
	paths      *pathFinder
	daily      map[string][]history.DailyPoint
	locations  map[string]sourcepos.Location
	declared   map[declaration][]string
	days       map[time.Time]*SpendInflection
}

// declaration identifies a source line, whatever the column.
type declaration struct {
	file string
	line int
}

func newAnalysis(in Input) *analysis {
	work := &analysis{
		correlator: newCorrelator(in.Query.CorrelationWindow, in.Availability.DeploymentHistory, in.Deployments),
		graph:      in.Graph,
		paths:      newPathFinder(in.Graph, in.Costs),
		daily:      pointsByResource(in.Daily),
		locations:  in.Locations,
		declared:   make(map[declaration][]string),
		days:       make(map[time.Time]*SpendInflection),
	}
	for _, urn := range sortedKeys(in.Locations) {
		site := declaration{file: in.Locations[urn].File, line: in.Locations[urn].Line}
		work.declared[site] = append(work.declared[site], urn)
	}
	return work
}

func (a *analysis) add(target Target, found shift, provenance history.DailyProvenance) {
	delta := found.observed - found.baseline
	cause := AttributionCause{
		URN:            target.URN,
		ResourceType:   target.Type,
		Provenance:     provenance,
		BaselineDaily:  found.baseline,
		ObservedDaily:  found.observed,
		DailyDelta:     delta,
		MonthlyDelta:   monthly(delta),
		BaselineWindow: found.window,
	}
	if found.baseline != 0 {
		change := delta / math.Abs(found.baseline) * percent
		cause.PercentChange = &change
	}
	a.explain(&cause, found)
	day, known := a.days[found.day]
	if !known {
		day = &SpendInflection{Date: found.day.Format(time.DateOnly), Currency: found.currency}
		a.days[found.day] = day
	}
	day.Causes = append(day.Causes, cause)
}

func (a *analysis) explain(cause *AttributionCause, found shift) {
	kind := shiftKind{onset: found.baseline == 0, drop: found.observed == 0}
	result := a.correlator.attribute(cause.URN, found.day, kind)
	cause.CandidateUpdates = result.candidates
	if result.classification == Direct {
		cause.Classification = Direct
		cause.PrimaryUpdate = result.primary
		cause.Operation = result.change.operation
		cause.Transitions = result.change.transitions
		cause.ChangedInputs = result.change.inputs
		cause.Location = a.site(cause.URN)
		return
	}
	if drivers := a.drivers(cause.URN, found.day); len(drivers) > 0 {
		cause.Classification = Indirect
		cause.IndirectDrivers = drivers
		cause.CandidateUpdates = slices.DeleteFunc(cause.CandidateUpdates, func(event DeploymentEvent) bool {
			return event.Result != ResultFailed
		})
		return
	}
	cause.Classification = Unattributed
	cause.UnattributedReason = result.reason
}

// drivers lists the changed resources linked to urn, closest first.
func (a *analysis) drivers(urn string, day time.Time) []IndirectDriver {
	changed := a.correlator.changedNear(day)
	if len(changed) == 0 {
		return nil
	}
	var drivers []IndirectDriver
	for start, link := range a.paths.pathsTo(urn) {
		linked, ok := changed[start]
		if !ok {
			continue
		}
		drivers = append(drivers, IndirectDriver{
			URN:           start,
			ResourceType:  a.graph.Nodes[start].Type,
			Operation:     linked.change.operation,
			Update:        linked.update,
			Transitions:   linked.change.transitions,
			ChangedInputs: linked.change.inputs,
			Hops:          link.hops(),
			ConnectorURNs: link.connectors,
			Reverse:       link.reverse,
			Path:          link.path,
			Location:      a.site(start),
		})
	}
	slices.SortFunc(drivers, func(a, b IndirectDriver) int {
		return cmp.Or(cmp.Compare(a.Hops, b.Hops), cmp.Compare(a.URN, b.URN))
	})
	return drivers
}

func (a *analysis) site(urn string) *DeclarationSite {
	location, known := a.locations[urn]
	if !known || location.File == "" {
		return nil
	}
	site := &DeclarationSite{File: location.File, Line: location.Line, Column: location.Column}
	if shared := a.declared[declaration{file: location.File, line: location.Line}]; len(shared) > 1 {
		site.SharedCount = len(shared)
		site.SharedURNs = slices.Clone(shared)
	}
	return site
}

func (a *analysis) inflections() []SpendInflection {
	found := make([]SpendInflection, 0, len(a.days))
	for _, day := range a.days {
		slices.SortFunc(day.Causes, func(a, b AttributionCause) int {
			return cmp.Or(cmp.Compare(math.Abs(b.DailyDelta), math.Abs(a.DailyDelta)), cmp.Compare(a.URN, b.URN))
		})
		setShares(day)
		day.MonthlyDelta = monthly(day.DailyDelta)
		found = append(found, *day)
	}
	slices.SortFunc(found, func(a, b SpendInflection) int { return cmp.Compare(b.Date, a.Date) })
	return found
}

// setShares gives each cause its part of the day's shifts in its own direction.
func setShares(day *SpendInflection) {
	var increases, decreases float64
	for _, cause := range day.Causes {
		day.DailyDelta += cause.DailyDelta
		if cause.DailyDelta > 0 {
			increases += cause.DailyDelta
		} else {
			decreases += cause.DailyDelta
		}
	}
	if math.Abs(day.DailyDelta) < tolerance {
		return
	}
	for i := range day.Causes {
		total := increases
		if day.Causes[i].DailyDelta < 0 {
			total = decreases
		}
		share := day.Causes[i].DailyDelta / total * percent
		day.Causes[i].SharePercent = &share
	}
}

func monthly(daily float64) float64 { return daily * engine.HoursPerMonth / hoursPerDay }
