package engine

import "maps"

// PluginBreakdown is a copy of the monthly components the plugin reported, or
// nil when it reported none. Displays read this instead of Breakdown, which
// can hold a component that core made up: an hourly unit_price, or a base_cost
// that repeats the monthly cost.
func (r *CostResult) PluginBreakdown() map[string]float64 {
	if r == nil || !r.BreakdownReported || len(r.Breakdown) == 0 {
		return nil
	}
	return maps.Clone(r.Breakdown)
}
