// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"encoding/json"

	"github.com/rshade/finfocus/internal/support"
)

// Pulumi plan operations that cost diff knows how to price.
const (
	// DiffOperationCreate is a new resource, including an empty operation.
	DiffOperationCreate = "create"
	// DiffOperationUpdate is an in-place update or a replacement.
	DiffOperationUpdate = "update"
	// DiffOperationDelete is a resource leaving the stack.
	DiffOperationDelete = "delete"
	// DiffOperationSame is a resource the plan leaves unchanged. Its price still
	// changes when a resource it references does.
	DiffOperationSame = "same"
)

// DiffEntry is the before/after projected cost of one resource.
type DiffEntry struct {
	BaselineUnavailable bool                  `json:"-"`
	Operation           string                `json:"operation"`
	ResourceType        string                `json:"resourceType"`
	ResourceID          string                `json:"resourceId"`
	Before              *CostResult           `json:"before,omitempty"`
	After               *CostResult           `json:"after,omitempty"`
	DeltaMonthly        float64               `json:"deltaMonthly"`
	Currency            string                `json:"currency,omitempty"`
	PricingSpec         *PricingSpecView      `json:"pricing_spec,omitempty"`
	Lifetime            *support.LifetimeCost `json:"lifetime,omitempty"`
	// Policy is nil for a delete and when no policy source was asked.
	Policy *ResourcePolicy `json:"policy,omitempty"`
	// stackAfter is After repriced against the full inventory, set only when a
	// plan resource's references resolve differently there. After stays
	// plan-scoped for the plan totals and budgets.
	stackAfter *CostResult
	// listAfter is After at list price, set only when After is billed. Cost
	// history records list prices whatever the basis.
	listAfter *CostResult
}

// beforeError says why an update or delete has no old price, so its $0 before
// cost is unknown rather than free. It is nil for a create, which has no old
// side, and for an unchanged resource, whose before side repeats After.
func (e *DiffEntry) beforeError() *StructuredError {
	if e.Before == nil || (e.Operation != DiffOperationUpdate && e.Operation != DiffOperationDelete) {
		return nil
	}
	return e.Before.Error
}

// DiffSummary is the plan-level before, after, and delta totals.
type DiffSummary struct {
	BaselineUnavailable bool `json:"-"`
	// StackTotal includes the plan and unchanged state inventory, each resource once.
	StackTotal float64 `json:"-"`
	// StackCurrency is the common currency of plan and state entries, or empty
	// when their currencies differ. Currency remains the plan-only currency.
	StackCurrency string `json:"-"`
	// StackResources counts the entries included in StackTotal.
	StackResources int `json:"-"`
	// StackComplete reports whether stack state was available. Callers supply
	// the authoritative load status when no state-origin entries were appended.
	StackComplete bool `json:"-"`
	// StackIncompleteReason is a sanitized state availability category.
	StackIncompleteReason string `json:"-"`
	// OmittedUnchanged counts unchanged resources omitted by an incomplete preview.
	OmittedUnchanged int     `json:"-"`
	TotalBefore      float64 `json:"totalBefore"`
	TotalAfter       float64 `json:"totalAfter"`
	TotalDelta       float64 `json:"totalDelta"`
	Currency         string  `json:"currency,omitempty"`
	Creates          int     `json:"creates"`
	Updates          int     `json:"updates"`
	Deletes          int     `json:"deletes"`
	Unchanged        int     `json:"unchanged"`
}

// DiffResult is the projected cost diff for a set of resources.
type DiffResult struct {
	PluginStartupErrors []PluginStartupError
	// IncludeStack enables the Pulumi stack metadata object in projected output.
	IncludeStack bool
	// StackUnchanged holds state-origin entries excluded from plan totals.
	StackUnchanged []DiffEntry
	Entries        []DiffEntry
	Summary        DiffSummary
	Errors         []ErrorDetail
	// StackErrors holds pricing failures of state-origin resources. Errors keeps
	// plan resources only, as in v0.5.2; the stack output reports these.
	StackErrors []ErrorDetail
	// BasisErrors are failed billed-rate lookups. Each of those rows kept its
	// list price, so they are notes, not pricing errors: they never mark a
	// row as failed or change the exit code.
	BasisErrors []ErrorDetail
	// Profile is the resolved usage profile for this diff. "default" is no preference.
	Profile string
	// Basis is the projected basis this diff was priced with, list or billed.
	// Each entry's own basis says which one it took.
	Basis string
	// EmptyPlan is set by the caller when the plan held nothing to price, so a
	// $0 total is not mistaken for an estimate.
	EmptyPlan bool
	// Lifetime holds the aggregated lifetime cost across non-deleted entries
	// when requested via --lifetime. Nil leaves output unchanged.
	Lifetime *LifetimeSummary
	// Policy summarizes the policy sources' answers. Nil leaves output unchanged.
	Policy *PolicyReport
}

// AfterCosts returns the after-change cost of every entry.
// Delete entries contribute a zero cost so the sum matches TotalAfter.
func (d *DiffResult) AfterCosts() []CostResult {
	if d == nil {
		return nil
	}
	out := make([]CostResult, 0, len(d.Entries))
	for i := range d.Entries {
		if d.Entries[i].After != nil {
			out = append(out, *d.Entries[i].After)
		}
	}
	return out
}

// BeforeCosts returns the before-change cost of every entry. A create
// contributes a synthetic zero with no basis, so it adds nothing to a mix.
func (d *DiffResult) BeforeCosts() []CostResult {
	if d == nil {
		return nil
	}
	out := make([]CostResult, 0, len(d.Entries))
	for i := range d.Entries {
		if d.Entries[i].Before != nil {
			out = append(out, *d.Entries[i].Before)
		}
	}
	return out
}

// ListAfterCosts is AfterCosts at list price: a billed entry contributes its
// list result, which keeps its error when no plugin priced it. Cost history
// reads these, so a billed projection never changes what history stores.
func (d *DiffResult) ListAfterCosts() []CostResult {
	if d == nil {
		return nil
	}
	out := make([]CostResult, 0, len(d.Entries))
	for i := range d.Entries {
		cost := d.Entries[i].After
		if d.Entries[i].listAfter != nil {
			cost = d.Entries[i].listAfter
		}
		if cost != nil {
			out = append(out, *cost)
		}
	}
	return out
}

// StackAfterCosts returns the projected cost of every live resource after the
// change: the plan entries, then the unchanged deployed resources the diff held
// back in StackUnchanged. A forecast covers this whole inventory, so a preview
// that changes one resource still forecasts the stack it belongs to. Prices
// are the stack total's: a plan entry whose references resolve differently
// against the full inventory carries that repriced cost, so the result does not
// depend on whether the preview listed unchanged resources. A deleted resource
// is not live and is left out.
func (d *DiffResult) StackAfterCosts() []CostResult {
	if d == nil {
		return nil
	}
	out := make([]CostResult, 0, len(d.Entries)+len(d.StackUnchanged))
	for i := range d.Entries {
		entry := &d.Entries[i]
		if entry.Operation == DiffOperationDelete {
			continue
		}
		cost := entry.After
		if entry.stackAfter != nil {
			cost = entry.stackAfter
		}
		if cost != nil {
			out = append(out, *cost)
		}
	}
	for i := range d.StackUnchanged {
		if d.StackUnchanged[i].After != nil {
			out = append(out, *d.StackUnchanged[i].After)
		}
	}
	return out
}

func normalizeDiffOperation(op string) string {
	switch op {
	case "", DiffOperationCreate:
		return DiffOperationCreate
	case DiffOperationUpdate, "replace", "create-replacement":
		return DiffOperationUpdate
	case DiffOperationDelete, "delete-replaced":
		return DiffOperationDelete
	case DiffOperationSame:
		return DiffOperationSame
	default:
		return DiffOperationCreate
	}
}

func monthlyOf(cost *CostResult) float64 {
	if cost == nil {
		return 0
	}
	return cost.Monthly
}

// MarshalJSON preserves the native schema and writes null for an unknown change.
func (e *DiffEntry) MarshalJSON() ([]byte, error) {
	type entry DiffEntry
	if !e.BaselineUnavailable {
		return json.Marshal(entry(*e))
	}
	return json.Marshal(struct {
		entry

		Delta       *float64         `json:"deltaMonthly"`
		Before      *CostResult      `json:"before"`
		BeforeError *StructuredError `json:"beforeError"`
	}{entry: entry(*e), BeforeError: e.beforeError()})
}

// MarshalJSON withholds totals that require an unavailable baseline.
func (s DiffSummary) MarshalJSON() ([]byte, error) {
	type summary DiffSummary
	if !s.BaselineUnavailable {
		return json.Marshal(summary(s))
	}
	return json.Marshal(struct {
		summary

		Before *float64 `json:"totalBefore"`
		Delta  *float64 `json:"totalDelta"`
	}{summary: summary(s)})
}

// PluginStartupError describes a failed launch independent of any resource.
type PluginStartupError struct {
	Name    string `json:"name"`
	Message string `json:"message"`
}
