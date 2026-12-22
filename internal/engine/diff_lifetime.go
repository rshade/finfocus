package engine

import (
	"fmt"
	"io"
	"time"

	"github.com/rshade/finfocus/internal/support"
)

// LifetimeSummary adds up the lifetime cost of the plan's resources over one
// horizon. EstimatedCost is the part no support phase is known for.
type LifetimeSummary struct {
	HorizonMonths int     `json:"horizonMonths"`
	StandardCost  float64 `json:"standardCost"`
	ExtendedCost  float64 `json:"extendedCost"`
	EstimatedCost float64 `json:"estimatedCost"`
	TotalCost     float64 `json:"totalCost"`
	Currency      string  `json:"currency,omitempty"`
}

// PopulateDiffLifetime sets the lifetime cost of every entry that remains after
// the plan, unchanged stack resources included, and stores the plan's total in
// diff.Lifetime. Like the plan totals, that total leaves StackUnchanged out.
func PopulateDiffLifetime(diff *DiffResult, now time.Time, horizonMonths int) error {
	if diff == nil {
		return fmt.Errorf("populating lifetime cost: %w", ErrEmptyResults)
	}
	if err := support.ValidateLifetimeHorizon(horizonMonths); err != nil {
		return fmt.Errorf("populating lifetime cost: %w", err)
	}
	if err := setLifetimes(diff.StackUnchanged, now, horizonMonths); err != nil {
		return err
	}
	if err := setLifetimes(diff.Entries, now, horizonMonths); err != nil {
		return err
	}
	summary := &LifetimeSummary{HorizonMonths: horizonMonths, Currency: diff.Summary.Currency}
	for i := range diff.Entries {
		if lifetime := diff.Entries[i].Lifetime; lifetime != nil {
			summary.StandardCost += lifetime.StandardCost
			summary.ExtendedCost += lifetime.ExtendedCost
			summary.EstimatedCost += lifetime.EstimatedCost
			summary.TotalCost += lifetime.TotalCost
		}
	}
	diff.Lifetime = summary
	return nil
}

// setLifetimes leaves an entry with no after price without a lifetime cost, so
// an unpriced resource does not read as free.
func setLifetimes(entries []DiffEntry, now time.Time, horizonMonths int) error {
	for i := range entries {
		entry := &entries[i]
		if entry.Operation == DiffOperationDelete || entry.After == nil ||
			entry.After.Error != nil || entry.After.Adapter == adapterNone {
			continue
		}
		lifetime, err := support.CalculateLifetimeCost(
			entry.After.Monthly, entry.After.SupportLifecycle, now, horizonMonths)
		if err != nil {
			return fmt.Errorf("calculating lifetime cost for %s: %w", entry.ResourceID, err)
		}
		entry.Lifetime = &lifetime
	}
	return nil
}

func writeLifetimeSummary(w io.Writer, lifetime *LifetimeSummary) {
	if lifetime == nil {
		return
	}
	fmt.Fprintf(w, "Lifetime Horizon\t%d months\n", lifetime.HorizonMonths)
	for _, line := range []struct {
		label string
		cost  float64
	}{
		{"Standard", lifetime.StandardCost},
		{"Extended", lifetime.ExtendedCost},
		{"Estimated", lifetime.EstimatedCost},
		{"Total", lifetime.TotalCost},
	} {
		fmt.Fprintf(w, "Lifetime %s\t%.2f %s\n", line.label, line.cost, lifetime.Currency)
	}
}

// overviewLifetimeDisplay is an overview row's lifetime cost over the default
// horizon, or "" when the resource reports no support dates.
func overviewLifetimeDisplay(cost *ProjectedCostData, now time.Time) string {
	if cost.SupportLifecycle == nil {
		return ""
	}
	lifetime, err := support.CalculateLifetimeCost(
		cost.MonthlyCost, cost.SupportLifecycle, now, support.DefaultLifetimeHorizonMonths)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s over %d months", lifetime.Display(cost.Currency), lifetime.HorizonMonths)
}
