// Package blame attributes shifts in daily actual spend to the stack updates
// that caused them.
//
// Analyze scores each resource's daily costs, matches every shift against the
// deployments in its correlation window, and classifies it as direct (the
// resource itself changed), indirect (a resource wired to it changed), or
// unattributed. An indirect cause is a structural candidate: the dependency
// graph records wiring, not traffic.
//
// The package does no I/O and formats nothing. Callers load the daily costs,
// deployments, and graph, and internal/viewmodel fills the display strings.
package blame
