// Package support reads the support calendars supplied by pricing plugins.
package support

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	plugintesting "github.com/rshade/finfocus-spec/sdk/go/testing"
)

// Lifecycle preserves the plugin message, including optional zero prices, in
// the same protobuf JSON representation in CLI, web and cached cost results.
type Lifecycle struct{ record *pbc.SupportLifecycle }

// FromProto retains a valid advisory record. Invalid advisory data cannot
// prevent the independently priced resource from rendering.
func FromProto(record *pbc.SupportLifecycle) *Lifecycle {
	if record == nil || plugintesting.ValidateSupportLifecycle(record) != nil {
		return nil
	}
	return &Lifecycle{record: record}
}

// ToProto returns a copy of the plugin's record, or nil when there is none.
func (l *Lifecycle) ToProto() *pbc.SupportLifecycle {
	if l == nil || l.record == nil {
		return nil
	}
	return proto.CloneOf(l.record)
}

// ProductHint returns the pricing plugin's product and version hints, or empty
// strings when no lifecycle record is present.
func (l *Lifecycle) ProductHint() (string, string) {
	if l == nil || l.record == nil {
		return "", ""
	}
	return l.record.GetProduct(), l.record.GetVersion()
}

// IsComplete reports whether the lifecycle already carries at least one phase
// window, a start date on every window, an end date (or following start) on
// every non-last window, and an END_OF_LIFE window. Incomplete lifecycles are
// eligible to be filled by a lifecycle source plugin.
func (l *Lifecycle) IsComplete() bool {
	if l == nil || l.record == nil {
		return false
	}
	windows := l.record.GetPhases()
	if len(windows) == 0 {
		return false
	}
	hasEOL := false
	for i, w := range windows {
		if w.GetStart() == nil {
			return false
		}
		if i < len(windows)-1 && w.GetEnd() == nil && windows[i+1].GetStart() == nil {
			return false
		}
		if w.GetPhase() == pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE {
			hasEOL = true
		}
	}
	return hasEOL
}

// MergeProto fills missing support dates from source using
// pluginsdk.MergeSupportLifecycle. The pricing plugin's current phase and
// per-window monthly costs are preserved; source values never override a price
// or phase. It reports whether anything was skipped during merging.
func MergeProto(plugin *Lifecycle, source *pbc.SupportLifecycle) (*Lifecycle, bool) {
	if source == nil {
		return plugin, false
	}
	var pluginProto *pbc.SupportLifecycle
	if plugin != nil {
		pluginProto = plugin.record
	}
	merged, warns := pluginsdk.MergeSupportLifecycle(pluginProto, source)
	validated := FromProto(merged)
	if validated == nil {
		return plugin, true
	}
	return validated, warns
}

// MarshalJSON uses timestamps and symbolic enum names from the wire contract.
func (l *Lifecycle) MarshalJSON() ([]byte, error) { return protojson.Marshal(l.record) }

// StandardSupportEnd returns the exclusive end timestamp of the latest
// standard-support window in this lifecycle, if known. It returns false when
// the lifecycle is nil, has no standard-support window, or has one that is
// open-ended or whose end is unknown.
func (l *Lifecycle) StandardSupportEnd() (time.Time, bool) {
	if l == nil || l.record == nil {
		return time.Time{}, false
	}
	windows := l.record.GetPhases()
	var latest time.Time
	found := false
	for i, w := range windows {
		if w.GetPhase() != pbc.SupportPhase_SUPPORT_PHASE_STANDARD {
			continue
		}
		end, open, known := effectiveEnd(windows, i)
		if open || !known {
			return time.Time{}, false
		}
		if !found || end.After(latest) {
			latest = end
			found = true
		}
	}
	return latest, found
}

// UnmarshalJSON reads a lifecycle from cached results.
func (l *Lifecycle) UnmarshalJSON(data []byte) error {
	var record pbc.SupportLifecycle
	if err := protojson.Unmarshal(data, &record); err != nil {
		return fmt.Errorf("decoding support lifecycle: %w", err)
	}
	if err := plugintesting.ValidateSupportLifecycle(&record); err != nil {
		return fmt.Errorf("invalid cached support lifecycle: %w", err)
	}
	l.record = &record
	return nil
}

// Change is a dated transition and, if known, the difference between the
// whole-resource prices directly before and after its inclusive start.
type Change struct {
	ResourceID string    `json:"resourceId"`
	Start      time.Time `json:"start"`
	Phase      string    `json:"phase"`
	// PhaseLabel names a window in a run of consecutive windows of one phase.
	// It is empty when the plain phase name is enough, so a one-window phase
	// keeps the JSON it had before labels existed.
	PhaseLabel string   `json:"phaseLabel,omitempty"`
	Delta      *float64 `json:"deltaMonthly,omitempty"`
	// samePhase is true when this window continues the previous window's phase.
	// It stays off the wire: a JSON bool would appear on every same-phase line.
	samePhase bool
}

func phaseName(phase pbc.SupportPhase) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimPrefix(phase.String(), "SUPPORT_PHASE_")), "_", " ")
}

func (l *Lifecycle) changeAt(id string, i int) Change {
	windows := l.record.GetPhases()
	w := windows[i]
	c := Change{ResourceID: id, Start: w.GetStart().AsTime(), Phase: w.GetPhase().String()}
	if label := l.windowLabel(i); label != phaseName(w.GetPhase()) {
		c.PhaseLabel = label
	}
	if i > 0 && windows[i-1].GetPhase() == w.GetPhase() {
		c.samePhase = true
	}
	if i > 0 && w.MonthlyCost != nil {
		prev := windows[i-1]
		// An absent end on an earlier window runs to the following start.
		if prev.MonthlyCost != nil && immediatelyPrecedes(prev, c.Start) {
			delta := w.GetMonthlyCost() - prev.GetMonthlyCost()
			c.Delta = &delta
		}
	}
	return c
}

func immediatelyPrecedes(w *pbc.SupportPhaseWindow, at time.Time) bool {
	if start := w.GetStart(); start != nil && !start.AsTime().Before(at) {
		return false
	}
	if end := w.GetEnd(); end != nil {
		return end.AsTime().Equal(at)
	}
	return w.GetStart() != nil
}

// Changes returns all dated starts after from, through and including until.
func (l *Lifecycle) Changes(id string, from, until time.Time) []Change {
	if l == nil {
		return nil
	}
	var changes []Change
	for i, w := range l.record.GetPhases() {
		if w.GetStart() == nil {
			continue
		}
		at := w.GetStart().AsTime()
		if at.After(from) && !at.After(until) {
			changes = append(changes, l.changeAt(id, i))
		}
	}
	return changes
}

// Display gives the reported phase and the next dated transition, including
// its price change when both neighboring windows carry a price.
func (l *Lifecycle) Display(at time.Time, currency string) string {
	if l == nil {
		return ""
	}
	_, label := l.currentPhase(at)
	if change, ok := l.next(at); ok {
		label += " → " + change.description(currency)
	}
	return label
}

func (l *Lifecycle) next(at time.Time) (Change, bool) {
	if l != nil {
		for i, w := range l.record.GetPhases() {
			if s := w.GetStart(); s != nil && s.AsTime().After(at) {
				return l.changeAt("", i), true
			}
		}
	}
	return Change{}, false
}

func (c Change) description(currency string) string {
	sep := " "
	name := c.destination()
	if c.PhaseLabel != "" {
		sep = ", "
	}
	label := name + sep + c.Start.UTC().Format(time.DateOnly)
	if c.Delta != nil {
		return fmt.Sprintf("%s (%+.2f %s/month)", label, *c.Delta, currency)
	}
	return label + unknownPriceChange
}

func (c Change) destination() string {
	if c.PhaseLabel != "" {
		return c.PhaseLabel
	}
	return phaseName(pbc.SupportPhase(pbc.SupportPhase_value[c.Phase]))
}

// Display labels this timeline event separately from growth.
func (c Change) Display(currency string) string {
	return fmt.Sprintf("Support change: %s — %s", c.ResourceID, c.description(currency))
}

const (
	upcomingDays       = 90
	unknownPriceChange = " (price change unknown)"
)

type group struct {
	label, currency string
	same            bool
}
type totals struct {
	count, unknown int
	delta          float64
}

// Summary counts each resource's next transition, grouped by destination
// label, currency, and whether the move stays in the same phase.
type Summary struct{ groups map[group]totals }

// Add counts one resource if its next dated transition is within 90 days.
func (s *Summary) Add(l *Lifecycle, currency string, at time.Time) {
	c, ok := l.next(at)
	if !ok || c.Start.After(at.UTC().AddDate(0, 0, upcomingDays)) {
		return
	}
	if s.groups == nil {
		s.groups = make(map[group]totals)
	}
	key := group{c.destination(), currency, c.samePhase}
	t := s.groups[key]
	t.count++
	if c.Delta != nil {
		t.delta += *c.Delta
	} else {
		t.unknown++
	}
	s.groups[key] = t
}

// Notes returns stable, currency-separated footer lines.
func (s *Summary) Notes() []string {
	var notes []string
	for k, t := range s.groups {
		text := fmt.Sprintf("%d %s %s within 90 days", t.count, countVerb(t.count, k.same), k.label)
		switch {
		case t.unknown < t.count:
			text += fmt.Sprintf(": %+.2f %s/month", t.delta, k.currency)
			if t.unknown > 0 {
				text += fmt.Sprintf(" (%d with unknown price change)", t.unknown)
			}
		case t.unknown > 0:
			text += unknownPriceChange
		}
		notes = append(notes, text)
	}
	slices.Sort(notes)
	return notes
}

func countVerb(count int, same bool) string {
	switch {
	case count == 1 && same:
		return "resource moves to"
	case same:
		return "resources move to"
	case count == 1:
		return "resource enters"
	default:
		return "resources enter"
	}
}

// phaseAt uses the run label of the window that contains at when that window
// is the phase being displayed. A reported phase that disagrees with the
// dates keeps the plain name.
func (l *Lifecycle) phaseAt(at time.Time, phase pbc.SupportPhase) string {
	if i, ok := l.containingWindow(at); ok && l.record.GetPhases()[i].GetPhase() == phase {
		return l.windowLabel(i)
	}
	return phaseName(phase)
}

// containingWindow is the one window whose dates contain at. More than one
// match settles nothing, matching pluginsdk.SupportPhaseAt. Those helpers
// are not exported.
func (l *Lifecycle) containingWindow(at time.Time) (int, bool) {
	windows := l.record.GetPhases()
	index, seen := 0, false
	for i := range windows {
		if !containsAt(windows, i, at) {
			continue
		}
		if seen {
			return 0, false
		}
		index, seen = i, true
	}
	return index, seen
}

func (l *Lifecycle) covers(at time.Time) bool {
	_, ok := l.containingWindow(at)
	return ok
}

func containsAt(windows []*pbc.SupportPhaseWindow, i int, at time.Time) bool {
	w := windows[i]
	if w.GetStart() == nil && w.GetEnd() == nil {
		return false
	}
	if start := w.GetStart(); start != nil && at.Before(start.AsTime()) {
		return false
	}
	end, open, known := effectiveEnd(windows, i)
	if !known {
		return false
	}
	return open || at.Before(end)
}

func effectiveEnd(windows []*pbc.SupportPhaseWindow, i int) (time.Time, bool, bool) {
	if end := windows[i].GetEnd(); end != nil {
		return end.AsTime(), false, true
	}
	if i == len(windows)-1 {
		return time.Time{}, true, true
	}
	if next := windows[i+1].GetStart(); next != nil {
		return next.AsTime(), false, true
	}
	return time.Time{}, false, false
}

func (l *Lifecycle) windowLabel(i int) string {
	windows := l.record.GetPhases()
	name := phaseName(windows[i].GetPhase())
	start, end := runBounds(windows, i)
	if start == end {
		return name
	}
	if span, ok := yearSpan(windows, start, i); ok {
		return name + " " + span
	}
	return fmt.Sprintf("%s period %d", name, i-start+1)
}

func runBounds(windows []*pbc.SupportPhaseWindow, i int) (int, int) {
	phase := windows[i].GetPhase()
	start, end := i, i
	for start > 0 && windows[start-1].GetPhase() == phase {
		start--
	}
	for end+1 < len(windows) && windows[end+1].GetPhase() == phase {
		end++
	}
	return start, end
}

func yearSpan(windows []*pbc.SupportPhaseWindow, runStart, i int) (string, bool) {
	anchor := windows[runStart].GetStart()
	start := windows[i].GetStart()
	if anchor == nil || start == nil {
		return "", false
	}
	startYears, ok := wholeYearsAfter(anchor.AsTime(), start.AsTime())
	if !ok {
		return "", false
	}
	end, open, known := effectiveEnd(windows, i)
	if !known || open {
		return "", false
	}
	endYears, ok := wholeYearsAfter(anchor.AsTime(), end)
	if !ok || endYears <= startYears {
		return "", false
	}
	first := startYears + 1
	if first == endYears {
		return fmt.Sprintf("year %d", endYears), true
	}
	return fmt.Sprintf("years %d-%d", first, endYears), true
}

func wholeYearsAfter(anchor, at time.Time) (int, bool) {
	a, b := anchor.UTC(), at.UTC()
	if b.Before(a) {
		return 0, false
	}
	if b.Month() != a.Month() || b.Day() != a.Day() || b.Hour() != a.Hour() ||
		b.Minute() != a.Minute() || b.Second() != a.Second() || b.Nanosecond() != a.Nanosecond() {
		return 0, false
	}
	return b.Year() - a.Year(), true
}

// Transition describes the support lifecycle change between a baseline and
// modified resource state (for example, after a version upgrade in What-If).
type Transition struct {
	BeforePhase string     `json:"beforePhase"`
	AfterPhase  string     `json:"afterPhase"`
	BeforeNext  *time.Time `json:"beforeNextDate,omitempty"`
	AfterNext   *time.Time `json:"afterNextDate,omitempty"`
	// BeforeNextPhase and AfterNextPhase name the phase each next date starts.
	BeforeNextPhase string `json:"beforeNextPhase,omitempty"`
	AfterNextPhase  string `json:"afterNextPhase,omitempty"`
	// MonthlyDelta is today's price difference. It is set only when the phase
	// changed and the caller could attribute the difference to one property.
	MonthlyDelta *float64 `json:"monthlyDelta,omitempty"`
	// AvoidedMonthly is the increase the baseline's own calendar prices at
	// BeforeNext, when the modified side's next change is dated later and its
	// calendar covers that date. A side with no next date may be incomplete, so
	// it proves nothing, and a move to a later or an unknown phase, or to
	// another period of the same phase, avoids nothing.
	AvoidedMonthly *float64 `json:"avoidedMonthly,omitempty"`
	Currency       string   `json:"currency,omitempty"`
	PhaseChanged   bool     `json:"phaseChanged"`
}

// currentPhase returns the phase at the given time and its label. The label
// names the reported phase. When the dates are already past that phase, it says
// so, and the returned phase is the later one the dates imply.
func (l *Lifecycle) currentPhase(at time.Time) (pbc.SupportPhase, string) {
	reported, implied, mismatch := pluginsdk.SupportPhaseMismatch(l.record, at)
	phase := reported
	if phase == pbc.SupportPhase_SUPPORT_PHASE_UNSPECIFIED {
		phase = implied
	}
	if phase == pbc.SupportPhase_SUPPORT_PHASE_UNSPECIFIED {
		return pbc.SupportPhase_SUPPORT_PHASE_UNSPECIFIED, "phase unknown"
	}
	label := l.phaseAt(at, phase)
	if mismatch && implied > reported {
		return implied, label + " (past support end)"
	}
	return phase, label
}

// Compare compares baseline and modified support lifecycles at the given time.
// It returns nil when either lifecycle is nil or when neither the current phase
// nor the next dated transition changed. monthlyDelta is today's price
// difference, or nil when it covers more than the property that changed.
func Compare(
	before, after *Lifecycle,
	at time.Time,
	currency string,
	monthlyDelta *float64,
) *Transition {
	if before == nil || after == nil {
		return nil
	}
	beforePhase, beforeLabel := before.currentPhase(at)
	afterPhase, afterLabel := after.currentPhase(at)
	t := &Transition{
		BeforePhase:  beforeLabel,
		AfterPhase:   afterLabel,
		Currency:     currency,
		PhaseChanged: beforePhase != afterPhase || beforeLabel != afterLabel,
	}
	beforeNext, hasBeforeNext := before.next(at)
	if hasBeforeNext {
		start := beforeNext.Start.UTC()
		t.BeforeNext, t.BeforeNextPhase = &start, beforeNext.destination()
	}
	if afterNext, ok := after.next(at); ok {
		start := afterNext.Start.UTC()
		t.AfterNext, t.AfterNextPhase = &start, afterNext.destination()
	}
	if !t.PhaseChanged && t.sameNextDate() && t.BeforeNextPhase == t.AfterNextPhase {
		return nil
	}
	if t.PhaseChanged {
		t.MonthlyDelta = finiteCopy(monthlyDelta)
	}
	noWorse := afterPhase != pbc.SupportPhase_SUPPORT_PHASE_UNSPECIFIED &&
		(afterPhase < beforePhase || !t.PhaseChanged)
	if hasBeforeNext && noWorse && t.AfterNext != nil && t.AfterNext.After(*t.BeforeNext) &&
		after.covers(*t.BeforeNext) {
		if increase := finiteCopy(beforeNext.Delta); increase != nil && *increase > 0 {
			t.AvoidedMonthly = increase
		}
	}
	return t
}

func finiteCopy(value *float64) *float64 {
	if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) {
		return nil
	}
	return new(*value)
}

// minShownAmount is the smallest amount that does not print as 0.00.
const minShownAmount = 0.005

// Display formats a summary line for the transition, or "" if t is nil. Today's
// price difference is never dated; only an increase the baseline's calendar
// prices has a start date.
func (t *Transition) Display() string {
	if t == nil {
		return ""
	}
	var b strings.Builder
	if t.PhaseChanged {
		fmt.Fprintf(&b, "Support: %s → %s", t.BeforePhase, t.AfterPhase)
	} else {
		fmt.Fprintf(&b, "Support: %s", t.AfterPhase)
	}
	if t.MonthlyDelta != nil && math.Abs(*t.MonthlyDelta) >= minShownAmount {
		verb := "adds"
		if *t.MonthlyDelta < 0 {
			verb = "saves"
		}
		fmt.Fprintf(&b, ", %s %s", verb, formatMonthlyAmount(*t.MonthlyDelta, t.Currency))
	}
	if t.AvoidedMonthly != nil && t.BeforeNext != nil && *t.AvoidedMonthly >= minShownAmount {
		fmt.Fprintf(&b, ", avoids %s from %s",
			formatMonthlyAmount(*t.AvoidedMonthly, t.Currency), t.BeforeNext.UTC().Format(time.DateOnly))
	}
	b.WriteString(t.nextChange())
	return b.String()
}

func (t *Transition) sameNextDate() bool {
	if t.BeforeNext == nil || t.AfterNext == nil {
		return t.BeforeNext == t.AfterNext
	}
	return t.BeforeNext.Equal(*t.AfterNext)
}

func (t *Transition) nextChange() string {
	switch {
	case t.AfterNext != nil && !t.PhaseChanged && t.sameNextDate():
		return fmt.Sprintf(" (next change %s: %s → %s)",
			t.AfterNext.UTC().Format(time.DateOnly), t.BeforeNextPhase, t.AfterNextPhase)
	case t.AfterNext != nil && t.BeforeNext != nil && !t.PhaseChanged:
		return fmt.Sprintf(" (next change %s → %s)",
			t.BeforeNext.UTC().Format(time.DateOnly), t.AfterNext.UTC().Format(time.DateOnly))
	case t.AfterNext != nil:
		return fmt.Sprintf(" (next change %s)", t.AfterNext.UTC().Format(time.DateOnly))
	case t.BeforeNext != nil && !t.PhaseChanged:
		return fmt.Sprintf(" (next change %s → unknown)", t.BeforeNext.UTC().Format(time.DateOnly))
	default:
		return ""
	}
}

func formatMonthlyAmount(amount float64, currency string) string {
	abs := math.Abs(amount)
	if currency == "" || currency == "USD" {
		return fmt.Sprintf("$%.2f/month", abs)
	}
	return fmt.Sprintf("%.2f %s/month", abs, currency)
}
