package support

import (
	"fmt"
	"strings"
	"time"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

// DefaultLifetimeHorizonMonths is the default lifetime projection horizon in
// months, matching the maximum horizon of cost forecast.
const DefaultLifetimeHorizonMonths = 36

// ErrInvalidHorizon is returned for a lifetime horizon out of range.
var ErrInvalidHorizon = fmt.Errorf("lifetime horizon must be 1 to %d months", MaxLifetimeHorizonMonths)

// MaxLifetimeHorizonMonths is the longest lifetime horizon.
const MaxLifetimeHorizonMonths = 120

// LifetimeCost holds the projected cost of a resource from a reference time
// through its end of support or the requested horizon, whichever comes first.
// EstimatedMonths and EstimatedCost are the months whose support phase or price
// is not known; they are not counted as standard or extended.
type LifetimeCost struct {
	StandardMonths  int        `json:"standardMonths"`
	StandardCost    float64    `json:"standardCost"`
	ExtendedMonths  int        `json:"extendedMonths"`
	ExtendedCost    float64    `json:"extendedCost"`
	EstimatedMonths int        `json:"estimatedMonths"`
	EstimatedCost   float64    `json:"estimatedCost"`
	TotalCost       float64    `json:"totalCost"`
	HorizonMonths   int        `json:"horizonMonths"`
	UsedLifecycle   bool       `json:"usedLifecycle"`
	EndDate         *time.Time `json:"endDate,omitempty"`
}

// ValidateLifetimeHorizon rejects a horizon outside 1 to
// MaxLifetimeHorizonMonths.
func ValidateLifetimeHorizon(months int) error {
	if months <= 0 || months > MaxLifetimeHorizonMonths {
		return fmt.Errorf("%w: got %d", ErrInvalidHorizon, months)
	}
	return nil
}

// CalculateLifetimeCost charges one monthly price for each month that starts
// before the horizon, counted from now, and stops at end of life.
//
// A month belongs to the phase in effect on its first day. Its price is
// monthlyCost, the price quoted for today, plus the difference between that
// phase window's price and the current window's. So the first month is always
// the quoted price, as in cost forecast. A price never goes below zero. A month
// in a later window whose price difference is not known keeps the price of the
// month before and counts as estimated.
func CalculateLifetimeCost(
	monthlyCost float64,
	lc *Lifecycle,
	now time.Time,
	horizonMonths int,
) (LifetimeCost, error) {
	if err := ValidateLifetimeHorizon(horizonMonths); err != nil {
		return LifetimeCost{}, err
	}
	result := LifetimeCost{HorizonMonths: horizonMonths, UsedLifecycle: lc != nil && lc.record != nil}
	if !result.UsedLifecycle {
		result.addMonths(pbc.SupportPhase_SUPPORT_PHASE_UNSPECIFIED, horizonMonths, monthlyCost)
		return result, nil
	}

	now = now.UTC()
	result.EndDate = lc.endOfLifeDate()
	today, todayDated := lc.containingWindow(now)
	todayPrice, price := lc.windowPrice(now), monthlyCost
	for month := range horizonMonths {
		at := addMonthsClamped(now, month)
		phase := lc.phaseOn(at)
		if phase == pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE ||
			result.EndDate != nil && !at.Before(*result.EndDate) {
			break
		}
		window, dated := lc.containingWindow(at)
		if then := lc.windowPrice(at); then != nil && todayPrice != nil {
			price = max(0, monthlyCost+*then-*todayPrice)
		} else if window != today || dated != todayDated {
			phase = pbc.SupportPhase_SUPPORT_PHASE_UNSPECIFIED
		}
		result.addMonths(phase, 1, price)
	}
	return result, nil
}

func (lc *LifetimeCost) addMonths(phase pbc.SupportPhase, months int, price float64) {
	cost := float64(months) * price
	lc.TotalCost += cost
	switch phase {
	case pbc.SupportPhase_SUPPORT_PHASE_STANDARD:
		lc.StandardMonths += months
		lc.StandardCost += cost
	case pbc.SupportPhase_SUPPORT_PHASE_EXTENDED:
		lc.ExtendedMonths += months
		lc.ExtendedCost += cost
	case pbc.SupportPhase_SUPPORT_PHASE_UNSPECIFIED, pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE:
		lc.EstimatedMonths += months
		lc.EstimatedCost += cost
	}
}

// Display summarizes the total and how its months split. A caller that shows the
// currency elsewhere passes "". It names the horizon only through the months it
// counted.
func (lc *LifetimeCost) Display(currency string) string {
	if lc == nil {
		return ""
	}
	var parts []string
	for _, part := range []struct {
		months int
		label  string
	}{{lc.StandardMonths, "std"}, {lc.ExtendedMonths, "ext"}, {lc.EstimatedMonths, "est"}} {
		if part.months > 0 {
			parts = append(parts, fmt.Sprintf("%dm %s", part.months, part.label))
		}
	}
	if len(parts) == 0 {
		parts = append(parts, "past end of life")
	}
	amount := strings.TrimSpace(fmt.Sprintf("%.2f %s", lc.TotalCost, currency))
	return fmt.Sprintf("%s (%s)", amount, strings.Join(parts, " + "))
}

// phaseOn is the phase of the window containing at. When no window does, the
// phase the plugin reports as current holds only until the first dated window
// starts. End of life has no later phase, so it always holds.
func (l *Lifecycle) phaseOn(at time.Time) pbc.SupportPhase {
	windows := l.record.GetPhases()
	if i, ok := l.containingWindow(at); ok {
		return windows[i].GetPhase()
	}
	current := l.record.GetCurrentPhase()
	if current == pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE {
		return current
	}
	phase := pbc.SupportPhase_SUPPORT_PHASE_UNSPECIFIED
	for _, w := range windows {
		switch {
		case w.GetStart() != nil && at.Before(w.GetStart().AsTime()):
			phase = current
		case w.GetStart() != nil || w.GetEnd() != nil:
			return pbc.SupportPhase_SUPPORT_PHASE_UNSPECIFIED
		}
	}
	return phase
}

// windowPrice is the monthly price of the window containing at, nil when there
// is no such window or it has no price. A zero price is a price.
func (l *Lifecycle) windowPrice(at time.Time) *float64 {
	if i, ok := l.containingWindow(at); ok {
		return l.record.GetPhases()[i].MonthlyCost
	}
	return nil
}

// endOfLifeDate returns the start time of the earliest END_OF_LIFE phase
// window, if present.
func (l *Lifecycle) endOfLifeDate() *time.Time {
	if l == nil || l.record == nil {
		return nil
	}
	var earliest *time.Time
	for _, w := range l.record.GetPhases() {
		if w.GetPhase() != pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE || w.GetStart() == nil {
			continue
		}
		t := w.GetStart().AsTime().UTC()
		if earliest == nil || t.Before(*earliest) {
			earliest = &t
		}
	}
	return earliest
}

func addMonthsClamped(t time.Time, months int) time.Time {
	y, m, d := t.Date()
	target := time.Date(y, m+time.Month(months), 1, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
	lastDay := time.Date(target.Year(), target.Month()+1, 0, 0, 0, 0, 0, t.Location()).Day()
	if d > lastDay {
		d = lastDay
	}
	return time.Date(target.Year(), target.Month(), d, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
}
