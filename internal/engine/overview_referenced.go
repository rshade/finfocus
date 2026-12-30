// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"context"
	"reflect"

	"github.com/rshade/finfocus/internal/config"
)

// referencedInputsChanged reports a row whose references resolve to something
// else after the preview, whether or not the row itself changes.
func (r *OverviewRow) referencedInputsChanged() bool {
	return !reflect.DeepEqual(r.RefTags, r.BaselineRefTags)
}

// hasPricedChange reports an update or a replacement with something that can
// change its price: a property of its own, or, when both sides are priced, a
// resource it references.
func (r *OverviewRow) hasPricedChange() bool {
	return len(r.PropertyDiffs) > 0 ||
		(r.BaselineProjectedCost != nil && r.ProjectedCost != nil && r.referencedInputsChanged())
}

// pricedBeforeChange reports a row that needs a price for its current state as
// well as its projected one. Enrichment calls it while other goroutines write the
// row's costs, so it reads only the status and tags.
func (r *OverviewRow) pricedBeforeChange() bool {
	return r.Status == StatusUpdating || r.Status == StatusReplacing ||
		(r.Status == StatusActive && r.referencedInputsChanged())
}

// PriceMovedByReference reports an unchanged row whose price the preview changes
// through a resource it references. Pricing keeps BaselineProjectedCost on an
// unchanged row only in that case.
func (r *OverviewRow) PriceMovedByReference() bool {
	return r.Status == StatusActive && r.BaselineProjectedCost != nil && r.ProjectedCost != nil
}

// settleReferencedPrices compares the two prices of an unchanged row. A baseline
// equal to the projected price is dropped, so the row keeps its drift and its
// bill like any other. A missing one is recorded: the projected price is then
// not known to be what the row costs now.
func settleReferencedPrices(row *OverviewRow) {
	row.currentPriceUnknown, row.billedCurrentPrice = false, nil
	if row.Status != StatusActive {
		return
	}
	row.currentPriceUnknown = row.referencedInputsChanged() && row.BaselineProjectedCost == nil
	if row.ProjectedCost == nil || overviewListPriceHolds(row.BaselineProjectedCost, row.ProjectedCost) {
		row.BaselineProjectedCost = nil
	}
}

// findBilledCurrentPrice looks up the bill of an unchanged row whose price moves,
// when projections use billed rates. The row projects its new list price, but
// its spend so far was charged at the billed rate. A row with no bill was
// charged at list price, its baseline.
func findBilledCurrentPrice(ctx context.Context, row *OverviewRow, eng overviewEnricher, identity ResourceDescriptor) {
	source, ok := eng.(overviewBasisSource)
	if !ok || source.ProjectedBasis() != config.ProjectedBasisBilled || !row.PriceMovedByReference() ||
		cloudIdentity(identity.Properties) == "" {
		return
	}
	if row.External {
		identity.Properties = withExternalMark(identity.Properties)
	}
	rate, failure := lookupBilledRate(ctx, eng, identity, source.now())
	switch {
	case failure != nil:
		row.currentPriceUnknown = true
	case rate != nil && rate.currency == row.BaselineProjectedCost.Currency:
		row.billedCurrentPrice = &rate.monthly
	}
}

// spendPrice is the monthly price the row's spend so far was charged at. ok is
// false when that is not known, and a planned change would look like drift.
func (r *OverviewRow) spendPrice() (float64, bool) {
	switch {
	case r.Status != StatusActive || r.ProjectedCost.Basis == basisBilled:
		return r.ProjectedCost.MonthlyCost, true
	case r.currentPriceUnknown:
		return 0, false
	case r.billedCurrentPrice != nil:
		return *r.billedCurrentPrice, true
	case r.PriceMovedByReference():
		return r.BaselineProjectedCost.MonthlyCost, true
	default:
		return r.ProjectedCost.MonthlyCost, true
	}
}
