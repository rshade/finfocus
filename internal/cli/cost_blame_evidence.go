package cli

import (
	"context"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
)

// blameCostEvidence says which wiring resources cost nothing, so that a cause
// can be traced across them. Rows that a filter left out are priced here, which
// keeps the paths the same with and without a filter.
func blameCostEvidence(ctx context.Context, deps costBlameDeps) (map[string]blame.CostEvidence, error) {
	if deps.snapshot == nil {
		return map[string]blame.CostEvidence{}, nil
	}
	unknown := make(map[string]bool)
	for _, urn := range blame.ConnectorCandidates(deps.snapshot.Graph()) {
		unknown[urn] = true
	}
	evidence := make(map[string]blame.CostEvidence, len(unknown))
	if len(unknown) == 0 || deps.plugins == nil {
		return evidence, nil
	}
	err := deps.plugins(ctx, func(eng *engine.Engine, _ []*pluginhost.Client) error {
		record := func(row *engine.OverviewRow) {
			if unknown[row.URN] {
				evidence[row.URN] = blame.CostEvidence{ZeroCost: costsNothing(ctx, eng, row)}
				delete(unknown, row.URN)
			}
		}
		for i := range deps.rows {
			record(&deps.rows[i])
		}
		if len(unknown) == 0 || eng == nil {
			return nil
		}
		var unpriced []engine.OverviewRow
		for _, row := range deps.snapshot.DeployedRows(ctx) {
			if unknown[row.URN] {
				unpriced = append(unpriced, row)
			}
		}
		progress := make(chan engine.OverviewRowUpdate, len(unpriced))
		priced := engine.EnrichOverviewRows(ctx, unpriced, eng, deps.dates, progress)
		for i := range priced {
			record(&priced[i])
		}
		return nil
	})
	return evidence, err
}

// costsNothing needs a statement from a plugin: a $0 price, non-billable pricing
// metadata, or a decline. A failed call proves nothing.
func costsNothing(ctx context.Context, eng *engine.Engine, row *engine.OverviewRow) bool {
	if row.ActualLookupFailed() || row.ProjectedLookupFailed() || row.ProjectedPricingFailed {
		return false
	}
	if row.ActualCost != nil && row.ActualCost.MTDCost != 0 {
		return false
	}
	if price := row.ListProjectedCost(); price != nil {
		return price.MonthlyCost == 0
	}
	return len(row.Unpriced) > 0 || eng.ResourceBillability(ctx, engine.ResourceDescriptor{
		ID: row.URN, Type: row.Type, Provider: row.Provider, Properties: row.Properties,
	}) == engine.NonBillable
}
