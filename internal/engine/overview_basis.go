// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"context"
	"time"

	"github.com/rshade/finfocus/internal/config"
)

// overviewBasisSource is what Overview needs from an engine to apply the
// projected basis. *Engine implements it. An enricher without it, such as a
// test double, projects list price.
type overviewBasisSource interface {
	ProjectedBasis() config.ProjectedBasis
	commitmentEnds(ctx context.Context) map[string]time.Time
	now() time.Time
}

// applyOverviewBasis labels the row's projected cost and, when the engine
// projects billed, replaces it with the billed rate under the rule the
// projected comparison uses: an unchanged row, or an update whose list price
// holds, with no failed list lookup. identity carries the deployed cloud id.
// Overview leaves a delete on its actual run-rate, as before.
func applyOverviewBasis(ctx context.Context, row *OverviewRow, eng overviewEnricher, identity ResourceDescriptor) {
	if row.ProjectedCost != nil {
		row.ProjectedCost.Basis = basisList
	}
	source, ok := eng.(overviewBasisSource)
	if !ok || source.ProjectedBasis() != config.ProjectedBasisBilled || !overviewRowBillable(*row, identity) {
		return
	}
	if row.External {
		identity.Properties = withExternalMark(identity.Properties)
	}
	rate, failure := lookupBilledRate(ctx, eng, identity, source.now())
	if failure != nil {
		row.BasisError = failure.Error.Error()
		return
	}
	if rate == nil || (row.ProjectedCost != nil && row.ProjectedCost.Currency != rate.currency) {
		return
	}
	var ends map[string]time.Time
	if len(rate.commitmentIDs) > 0 {
		ends = source.commitmentEnds(ctx)
	}
	window := rate.window
	billed := &ProjectedCostData{
		MonthlyCost:  rate.monthly,
		Currency:     rate.currency,
		Basis:        basisBilled,
		BilledWindow: &window,
		Commitments:  billedCommitments(rate.commitmentIDs, ends, source.now()),
	}
	if row.ProjectedCost != nil {
		billed.PricingCategory = row.ProjectedCost.PricingCategory
		billed.SpotInterruptionRisk = row.ProjectedCost.SpotInterruptionRisk
	}
	row.listProjected = row.ProjectedCost
	row.ProjectedCost = billed
	if row.Status == StatusUpdating {
		baseline := *billed
		row.BaselineProjectedCost = &baseline
	}
}

// withExternalMark copies properties and marks the resource imported, so the
// billed lookup does not read its import time as a creation time.
func withExternalMark(properties map[string]any) map[string]any {
	marked := cloneProperties(properties)
	if marked == nil {
		marked = map[string]any{}
	}
	marked[PropertyPulumiExternal] = true
	return marked
}

// overviewRowBillable applies the billed rule to an Overview row.
func overviewRowBillable(row OverviewRow, identity ResourceDescriptor) bool {
	if row.ProjectedError != nil || row.ProjectedPricingFailed || cloudIdentity(identity.Properties) == "" {
		return false
	}
	return overviewStatusBillable(row.Status, row.BaselineProjectedCost, row.ProjectedCost)
}

// overviewStatusBillable is the status part of the billed rule: an unchanged
// row or an update, when its list price holds. baseline and projected are the
// row's list-price amounts.
func overviewStatusBillable(status ResourceStatus, baseline, projected *ProjectedCostData) bool {
	switch status {
	case StatusActive:
		// It has a baseline only when a resource it references moves its price.
		return baseline == nil || overviewListPriceHolds(baseline, projected)
	case StatusUpdating:
		return overviewListPriceHolds(baseline, projected)
	case StatusCreating, StatusDeleting, StatusReplacing:
		return false
	default:
		return false
	}
}

// restoreListProjection takes a billed row back to its list price when a
// status change makes it ineligible for the bill. A preview that lands after
// enrichment can turn an unchanged row into an update, replacement, create, or
// delete, and the list amount kept behind the bill is its only price then.
// A row no plugin list-priced has none to restore and becomes unpriced. An
// unchanged row that a preview turns into an update keeps the bill until
// RepricePreviewChanges prices its after side and applies the rule again.
func restoreListProjection(row *OverviewRow, status ResourceStatus) {
	if row.ProjectedCost == nil || row.ProjectedCost.Basis != basisBilled {
		return
	}
	baseline := row.BaselineProjectedCost
	if baseline == nil || baseline.Basis == basisBilled {
		baseline = row.listProjected
	}
	if overviewStatusBillable(status, baseline, row.listProjected) {
		return
	}
	row.ProjectedCost = row.listProjected
	row.listProjected = nil
	if row.BaselineProjectedCost != nil && row.BaselineProjectedCost.Basis == basisBilled {
		row.BaselineProjectedCost = nil
		if row.ProjectedCost != nil {
			restored := *row.ProjectedCost
			row.BaselineProjectedCost = &restored
		}
	}
}

func overviewListPriceHolds(before, after *ProjectedCostData) bool {
	if before == nil || after == nil {
		return false
	}
	return listPriceHolds(
		&CostResult{Monthly: before.MonthlyCost, Currency: before.Currency},
		&CostResult{Monthly: after.MonthlyCost, Currency: after.Currency},
	)
}

// OverviewListCosts returns the list-price projected cost of each row that
// counts toward the projected total, in the shape the projected budget input
// uses. Cost history records these, so a billed Overview never changes what
// history stores.
func OverviewListCosts(rows []OverviewRow) []CostResult {
	var costs []CostResult
	for i := range rows {
		row := &rows[i]
		list := row.ListProjectedCost()
		if list == nil || !row.CountsProjected() {
			continue
		}
		costs = append(costs, CostResult{
			ResourceType: row.Type,
			ResourceID:   row.URN,
			Currency:     list.Currency,
			Monthly:      list.MonthlyCost,
		})
	}
	return costs
}
