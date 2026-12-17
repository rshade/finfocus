package forecast

import (
	"slices"
	"strings"
	"time"

	"github.com/rshade/finfocus/internal/support"
)

// ResourceLifecycle is the complete reported calendar for one forecast resource.
type ResourceLifecycle struct {
	ResourceID       string             `json:"resourceId"`
	SupportLifecycle *support.Lifecycle `json:"supportLifecycle"`
}

// applySupport uses the same dated-step calculation as user drivers. The
// events retain their actual dates even when the next sample is a month later.
func applySupport(changes []support.Change, series ...*Series) {
	for _, change := range changes {
		if change.Delta != nil {
			Step{Month: change.Start, Amount: *change.Delta}.apply(series)
		}
	}
}

func orderSupport(changes []support.Change, records []ResourceLifecycle) {
	slices.SortStableFunc(changes, func(a, b support.Change) int {
		if c := a.Start.Compare(b.Start); c != 0 {
			return c
		}
		return strings.Compare(a.ResourceID, b.ResourceID)
	})
	slices.SortStableFunc(
		records,
		func(a, b ResourceLifecycle) int { return strings.Compare(a.ResourceID, b.ResourceID) },
	)
}

// WithSupportBaseline attaches the plan forecast and its known support
// changes to the statistical forecast and confidence bounds.
func (p *Projection) WithSupportBaseline(base Projection) {
	p.Baseline = Series{Name: SeriesBaseline, Points: base.Forecast.Points}
	p.SupportChanges = base.SupportChanges
	p.SupportLifecycles = base.SupportLifecycles
	applySupport(base.SupportChanges, &p.Forecast, &p.Lower, &p.Upper)
}

func (r Resource) supportSeries(id string, start time.Time, points []Point) ([]support.Change, []Point) {
	changes := r.SupportLifecycle.Changes(id, start, points[len(points)-1].Time)
	s := Series{Points: points}
	applySupport(changes, &s)
	for i := range s.Points {
		s.Points[i].Value = max(0, s.Points[i].Value)
	}
	return changes, s.Points
}
