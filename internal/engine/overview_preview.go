// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"context"
	"sync"
)

// RepricePreviewChanges prices again each row that an on-demand preview turned
// into an update or a replacement, and each unchanged row that references a
// resource the preview changes, the way EnrichOverviewRows prices such a row: the projected cost from ProjectedProperties, the baseline from the
// deployed properties, then the basis, drift, errors, and warnings. The rows
// were priced from deployed state, so the actual cost and recommendations they
// already carry are kept, and so is a failed actual lookup. Callers apply the
// preview's statuses, property diffs, projected properties, and ref tags first.
// It returns the indices of the repriced rows.
func RepricePreviewChanges(ctx context.Context, rows []OverviewRow, eng *Engine, dateRange DateRange) []int {
	if eng == nil {
		return nil
	}
	return repricePreviewChanges(ctx, rows, eng, dateRange)
}

func repricePreviewChanges(ctx context.Context, rows []OverviewRow, eng overviewEnricher, dateRange DateRange) []int {
	var changed []int
	for i := range rows {
		if rows[i].pricedBeforeChange() {
			changed = append(changed, i)
		}
	}
	slots := make(chan struct{}, overviewConcurrencyLimit)
	var wg sync.WaitGroup
	for _, i := range changed {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			repriceRow(ctx, &rows[i], eng, dateRange)
		})
	}
	wg.Wait()
	return changed
}

// repriceRow drops the row's projected side, which was priced from the
// deployed properties, and prices it again.
func repriceRow(ctx context.Context, row *OverviewRow, eng overviewEnricher, dateRange DateRange) {
	row.ProjectedCost, row.BaselineProjectedCost, row.listProjected = nil, nil, nil
	row.ProjectedError, row.ProjectedPricingFailed, row.BasisError = nil, false, ""
	row.CostDrift, row.ComputedDelta, row.Error = nil, nil, nil
	current, actualResource, projected := overviewRowDescriptors(*row)
	projectedErr := enrichProjection(ctx, row, eng, current, projected)
	finishOverviewRow(ctx, row, eng, actualResource, row.ActualError, projectedErr, dateRange)
}
