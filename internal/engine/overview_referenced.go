// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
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
	if row.Status != StatusActive {
		return
	}
	row.currentPriceUnknown = row.referencedInputsChanged() && row.BaselineProjectedCost == nil
	if row.ProjectedCost == nil || overviewListPriceHolds(row.BaselineProjectedCost, row.ProjectedCost) {
		row.BaselineProjectedCost = nil
	}
}

// spentAtKnownPrice reports whether the row has the price its spend so far was
// charged at. Without it, a planned change would look like drift. A billed
// projection is that price. When projections use billed rates but this row's
// price moves, its baseline is the list price, not the rate it is billed at.
func spentAtKnownPrice(row *OverviewRow, eng overviewEnricher, identity ResourceDescriptor) bool {
	if row.Status != StatusActive || row.ProjectedCost.Basis == basisBilled {
		return true
	}
	if row.currentPriceUnknown {
		return false
	}
	source, ok := eng.(overviewBasisSource)
	billed := ok && source.ProjectedBasis() == config.ProjectedBasisBilled && cloudIdentity(identity.Properties) != ""
	return !billed || !row.PriceMovedByReference()
}
