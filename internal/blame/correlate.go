package blame

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
)

// minMonthlyChange ignores a checkpoint price that moved by less than a cent.
const minMonthlyChange = 0.01

// shiftKind says whether a shift starts or ends a resource's cost, which
// decides which unverified updates could explain it.
type shiftKind struct {
	onset bool
	drop  bool
}

// alteration is what one update verifiably did to one resource.
type alteration struct {
	operation   string
	transitions []PricingTransition
	inputs      []string
}

// attribution explains one shift.
type attribution struct {
	classification Classification
	primary        *DeploymentEvent
	change         alteration
	candidates     []DeploymentEvent
	reason         string
}

// correlator matches shifts with the updates of their correlation window.
type correlator struct {
	window      time.Duration
	unavailable bool
	// deployments is ordered newest first.
	deployments []Deployment
}

func newCorrelator(window time.Duration, source string, deployments []Deployment) *correlator {
	ordered := slices.Clone(deployments)
	slices.SortStableFunc(ordered, func(a, b Deployment) int {
		return cmp.Or(b.Timestamp.Compare(a.Timestamp), cmp.Compare(b.Version, a.Version))
	})
	return &correlator{window: window, unavailable: source == SourceUnavailable, deployments: ordered}
}

// contains reports whether at falls in the window that ends with day.
func (c *correlator) contains(day, at time.Time) bool {
	return InWindow(day, at, c.window)
}

// InWindow reports whether an update at at can explain a shift on day: it lies
// in the window that ends with day, a UTC midnight.
func InWindow(day, at time.Time, window time.Duration) bool {
	dayEnd := day.AddDate(0, 0, 1).Add(-time.Nanosecond)
	return at.After(dayEnd.Add(-window)) && !at.After(dayEnd)
}

func (c *correlator) near(day time.Time) []Deployment {
	var found []Deployment
	for _, deployment := range c.deployments {
		if c.contains(day, deployment.Timestamp) {
			found = append(found, deployment)
		}
	}
	return found
}

func (c *correlator) evidence(target Target) seriesEvidence {
	return seriesEvidence{proof: c.proof(target), mayChangeOn: func(day time.Time) bool {
		return slices.ContainsFunc(c.deployments, func(deployment Deployment) bool {
			if !utcDay(deployment.Timestamp).Equal(day) {
				return false
			}
			_, altered := deployment.shows(target.URN)
			return altered || deployment.mayHaveChanged(target.URN, shiftKind{})
		})
	}}
}

// lifecycleEvent is one proven creation, replacement, or deletion of a resource.
type lifecycleEvent struct {
	at   time.Time
	kind lifecycleKind
}

func (c *correlator) proof(target Target) lifecycleProof {
	events := c.lifecycle(target)
	return func(since, day time.Time, kind lifecycleKind) bool {
		for _, event := range events {
			switch {
			case event.at.Before(since) || !c.contains(day, event.at),
				kind == lifecycleCreated && event.kind == lifecycleReplaced:
				// A replacement does not say when the resource was first created.
			case event.kind == kind:
				return true
			case kind == lifecycleDeleted || event.at.Before(day):
				// The resource was back by then, or gone before the day began. One
				// deleted during the day can still have cost something on it.
				return false
			}
		}
		return false
	}
}

// lifecycle lists the creations, replacements, and deletions of target, newest
// first. A failed update counts, because the comparison shows what it did before
// it stopped. Pulumi records a new creation time for a replacement too, so that
// time is a replacement when one explains it.
func (c *correlator) lifecycle(target Target) []lifecycleEvent {
	var events []lifecycleEvent
	// madeBy is what the first update to finish after the creation time did.
	madeBy := lifecycleCreated
	for _, deployment := range c.deployments {
		change, shown := deployment.shows(target.URN)
		if !shown || change.operation == OperationUpdate {
			continue
		}
		event := lifecycleEvent{at: deployment.Timestamp, kind: lifecycleCreated}
		switch change.operation {
		case OperationDelete:
			event.kind = lifecycleDeleted
		case OperationReplace:
			event.kind = lifecycleReplaced
		}
		// Pulumi records the end of an update in whole seconds.
		if event.kind != lifecycleDeleted && event.at.Add(time.Second).After(target.Created) {
			madeBy = event.kind
		}
		events = append(events, event)
	}
	if !target.Created.IsZero() {
		events = append(events, lifecycleEvent{at: target.Created, kind: madeBy})
	}
	slices.SortStableFunc(events, func(a, b lifecycleEvent) int { return b.at.Compare(a.at) })
	return events
}

// attribute explains a shift from the resource's own changes. The caller looks
// for a linked resource when the result is Unattributed.
func (c *correlator) attribute(urn string, day time.Time, kind shiftKind) attribution {
	direct := attribution{classification: Direct}
	var unexplained []DeploymentEvent
	for _, deployment := range c.near(day) {
		change, altered := deployment.alters(urn)
		switch {
		case deployment.Result == ResultFailed:
			direct.candidates = append(direct.candidates, deployment.DeploymentEvent)
			unexplained = append(unexplained, deployment.DeploymentEvent)
		case altered && direct.primary == nil:
			direct.primary, direct.change = &deployment.DeploymentEvent, change
		case altered:
			direct.candidates = append(direct.candidates, deployment.DeploymentEvent)
		case deployment.mayHaveChanged(urn, kind):
			unexplained = append(unexplained, deployment.DeploymentEvent)
			if direct.primary == nil {
				// It is newer than the primary update, so it may be the real cause.
				direct.candidates = append(direct.candidates, deployment.DeploymentEvent)
			}
		}
	}
	if direct.primary != nil {
		return direct
	}
	result := attribution{classification: Unattributed, candidates: unexplained, reason: ReasonNoDeployment}
	switch {
	case len(unexplained) > 0:
		result.reason = ReasonUnverifiedUpdate
	case c.unavailable:
		result.reason = ReasonHistoryUnavailable
	}
	return result
}

// linkedChange is the most recent change of one resource in a window.
type linkedChange struct {
	update DeploymentEvent
	change alteration
}

func (c *correlator) changedNear(day time.Time) map[string]linkedChange {
	found := make(map[string]linkedChange)
	for _, deployment := range c.near(day) {
		for urn := range deployment.Changes {
			change, altered := deployment.alters(urn)
			if _, known := found[urn]; known || !altered {
				continue
			}
			found[urn] = linkedChange{update: deployment.DeploymentEvent, change: change}
		}
	}
	return found
}

// alters returns what a succeeded update did to urn, and false when it did
// nothing that can be shown. A failed update is never a cause.
func (d Deployment) alters(urn string) (alteration, bool) {
	if d.Result == ResultFailed {
		return alteration{}, false
	}
	return d.shows(urn)
}

// shows is alters for an update of any result.
func (d Deployment) shows(urn string) (alteration, bool) {
	summary, listed := d.Changes[urn]
	if !listed {
		return alteration{}, false
	}
	change := alteration{
		operation: summary.Operation, transitions: summary.transitions(), inputs: safeInputNames(summary.ChangedInputs),
	}
	if summary.Operation == OperationUpdate {
		return change, len(change.transitions) > 0 || len(change.inputs) > 0
	}
	return change, true
}

// mayHaveChanged reports whether an update could explain a shift of urn although
// nothing it did there can be shown: it changed only something hidden, or it was
// not compared and its operation counts allow it. A failed update can have
// changed a resource without recording it, so comparing it rules nothing out.
func (d Deployment) mayHaveChanged(urn string, kind shiftKind) bool {
	if d.Changes[urn].Undisclosed {
		return true
	}
	if d.Verified && d.Result != ResultFailed {
		return false
	}
	counts := d.ResourceChanges
	return len(counts) == 0 || counts[OperationUpdate] > 0 || counts[OperationReplace] > 0 ||
		kind.onset && counts[OperationCreate] > 0 || kind.drop && counts[OperationDelete] > 0
}

// transitions lists the pricing fields that changed. A value missing on one side
// of an update is unknown, not a change. A new or deleted resource shows only
// its SKU and price, because every other field is new or gone too.
func (s ResourceChangeSummary) transitions() []PricingTransition {
	lifecycle := s.Operation == OperationCreate || s.Operation == OperationDelete
	var found []PricingTransition
	add := func(field, before, after string) {
		if before != after && (lifecycle || before != "" && after != "") {
			found = append(found, PricingTransition{Field: field, Before: before, After: after})
		}
	}
	add(FieldSKU, s.BeforeSKU, s.AfterSKU)
	if !lifecycle {
		add(FieldRegion, s.BeforeRegion, s.AfterRegion)
		add(FieldType, s.BeforeType, s.Type)
		add(FieldCloudID, s.BeforeCloudID, s.AfterCloudID)
	}
	if s.BeforeMonthly == nil || s.AfterMonthly == nil ||
		reaches(math.Abs(*s.AfterMonthly-*s.BeforeMonthly), minMonthlyChange) {
		add(FieldProjectedMonthly, plainAmount(s.BeforeMonthly), plainAmount(s.AfterMonthly))
	}
	return found
}

func plainAmount(amount *float64) string {
	if amount == nil {
		return ""
	}
	return strconv.FormatFloat(*amount, 'f', -1, 64)
}

// safeInputNames applies the shared name rules again, so a reader that forgot
// them cannot leak a name.
func safeInputNames(names []string) []string {
	safe := slices.DeleteFunc(slices.Clone(names), func(name string) bool {
		return config.IsCredentialName(name) || engine.IsHiddenPropertyKey(name)
	})
	slices.Sort(safe)
	return slices.Compact(safe)
}
