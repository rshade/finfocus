package engine

import (
	"time"

	"github.com/rshade/finfocus/internal/support"
)

// supportTable is shared by the two projected table layouts. Its zero value
// leaves the table unchanged for results from plugins without calendars.
type supportTable struct {
	at      time.Time
	present bool
	summary support.Summary
}

func newSupportTable(costs []CostResult) supportTable {
	table := supportTable{at: time.Now()}
	for i := range costs {
		table.add(&costs[i], firstCurrency(&costs[i]))
	}
	return table
}

func (s *supportTable) add(cost *CostResult, currency string) {
	if cost == nil || cost.SupportLifecycle == nil {
		return
	}
	s.present = true
	s.summary.Add(cost.SupportLifecycle, currency, s.at)
}

// diffSupportTable counts precisely the after rows printed by the diff. A
// separately repriced stackAfter belongs to the forecast and stack total.
func diffSupportTable(diff *DiffResult, at time.Time) supportTable {
	table := supportTable{at: at}
	addEntries := func(entries []DiffEntry) {
		for _, entry := range entries {
			table.add(entry.After, entry.supportCurrency())
		}
	}
	addEntries(diff.Entries)
	if diff.IncludeStack && diff.Summary.StackComplete {
		addEntries(diff.StackUnchanged)
	}
	return table
}

// supportCurrency matches the displayed diff currency, which can come from
// the before side when the plugin omitted the after currency.
func (entry *DiffEntry) supportCurrency() string {
	if entry.Currency != "" {
		return entry.Currency
	}
	return firstCurrency(entry.After, entry.Before)
}

func (s *supportTable) cell(cost *CostResult, currency string) string {
	if cost == nil || cost.SupportLifecycle == nil {
		return "-"
	}
	return cost.SupportLifecycle.Display(s.at, currency)
}
