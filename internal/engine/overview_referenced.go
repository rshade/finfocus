// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import "reflect"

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

// dropSettledBaseline removes the baseline of an unchanged row whose price did
// not move, so the row keeps its drift and its bill like any other.
func dropSettledBaseline(row *OverviewRow) {
	if row.Status != StatusActive {
		return
	}
	if row.ProjectedCost == nil || overviewListPriceHolds(row.BaselineProjectedCost, row.ProjectedCost) {
		row.BaselineProjectedCost = nil
	}
}
