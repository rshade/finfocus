// Package support reads the support calendars supplied by pricing plugins.
package support

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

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

// MarshalJSON uses timestamps and symbolic enum names from the wire contract.
func (l *Lifecycle) MarshalJSON() ([]byte, error) { return protojson.Marshal(l.record) }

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
	Delta      *float64  `json:"deltaMonthly,omitempty"`
}

func phaseName(phase pbc.SupportPhase) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimPrefix(phase.String(), "SUPPORT_PHASE_")), "_", " ")
}

func (l *Lifecycle) changeAt(id string, i int) Change {
	windows := l.record.GetPhases()
	w := windows[i]
	c := Change{ResourceID: id, Start: w.GetStart().AsTime(), Phase: w.GetPhase().String()}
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
	reported, implied, mismatch := pluginsdk.SupportPhaseMismatch(l.record, at)
	phase := reported
	if phase == pbc.SupportPhase_SUPPORT_PHASE_UNSPECIFIED {
		phase = implied
	}
	label := "phase unknown"
	if phase != pbc.SupportPhase_SUPPORT_PHASE_UNSPECIFIED {
		label = phaseName(phase)
	}
	if mismatch && implied > reported {
		label += " (past support end)"
	}
	if change, ok := l.next("", at); ok {
		label += " → " + change.description(currency)
	}
	return label
}

func (l *Lifecycle) next(id string, at time.Time) (Change, bool) {
	if l != nil {
		for i, w := range l.record.GetPhases() {
			if s := w.GetStart(); s != nil && s.AsTime().After(at) {
				return l.changeAt(id, i), true
			}
		}
	}
	return Change{}, false
}

func (c Change) description(currency string) string {
	label := fmt.Sprintf(
		"%s %s",
		phaseName(pbc.SupportPhase(pbc.SupportPhase_value[c.Phase])),
		c.Start.UTC().Format(time.DateOnly),
	)
	if c.Delta != nil {
		return fmt.Sprintf("%s (%+.2f %s/month)", label, *c.Delta, currency)
	}
	return label + " (price change unknown)"
}

// Display labels this timeline event separately from growth.
func (c Change) Display(currency string) string {
	return fmt.Sprintf("Support change: %s — %s", c.ResourceID, c.description(currency))
}

const upcomingDays = 90

type group struct{ phase, currency string }
type totals struct {
	count, unknown int
	delta          float64
}

// Summary counts each resource's next transition, grouped by phase and currency.
type Summary struct{ groups map[group]totals }

// Add counts one resource if its next dated transition is within 90 days.
func (s *Summary) Add(l *Lifecycle, currency string, at time.Time) {
	c, ok := l.next("", at)
	if !ok || c.Start.After(at.UTC().AddDate(0, 0, upcomingDays)) {
		return
	}
	if s.groups == nil {
		s.groups = make(map[group]totals)
	}
	key := group{c.Phase, currency}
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
		noun := "resources enter"
		if t.count == 1 {
			noun = "resource enters"
		}
		text := fmt.Sprintf(
			"%d %s %s within 90 days",
			t.count,
			noun,
			phaseName(pbc.SupportPhase(pbc.SupportPhase_value[k.phase])),
		)
		if t.unknown < t.count {
			text += fmt.Sprintf(": %+.2f %s/month", t.delta, k.currency)
		} else if k.currency != "" {
			text += ": " + k.currency
		}
		if t.unknown > 0 {
			text += fmt.Sprintf(" (%d with unknown price change)", t.unknown)
		}
		notes = append(notes, text)
	}
	slices.Sort(notes)
	return notes
}
