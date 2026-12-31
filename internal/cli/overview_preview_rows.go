package cli

import (
	"context"
	"slices"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/stackload"
)

// applyPreviewToRows applies an on-demand preview to rows priced from deployed
// state: each row's status, property diffs, and projected properties, the ref
// tags resolved over the previewed inventory, then a new price for every row
// the preview turned into an update or a replacement, or that references a
// resource the preview changes. The web and the TUI both
// call it, so the two surfaces price a preview the same way, and the way
// overview --pulumi-json does. A nil engine applies the preview without
// pricing. It returns the indices of the repriced rows.
func applyPreviewToRows(
	ctx context.Context,
	rows []engine.OverviewRow,
	snapshot *stackload.Snapshot,
	eng *engine.Engine,
	dateRange engine.DateRange,
) []int {
	if snapshot == nil {
		return nil
	}
	engine.ApplyChangesToRows(rows, engine.BuildStatusByURN(snapshot.Steps))
	engine.ApplyPropertyDiffsToRows(rows, engine.BuildPropertyDiffsByURN(snapshot.Steps))
	engine.ApplyProjectedPropertiesToRows(rows, engine.BuildProjectedPropertiesByURN(snapshot.Steps))
	snapshot.ApplyRefTags(ctx, rows)
	return engine.RepricePreviewChanges(ctx, rows, eng, dateRange)
}

// plannedCreates is what the web and the TUI need to add the resources that only
// an on-demand preview holds.
type plannedCreates struct {
	snapshot   *stackload.Snapshot
	clients    []*pluginhost.Client
	engine     *engine.Engine
	dateRange  engine.DateRange
	filter     []string
	dismissals map[string]*config.DismissalRecord
}

// rowsAfter returns a priced row for each planned create that rows does not hold,
// through the merge a startup preview uses. The launch filters apply to the new
// rows, as they did to the deployed ones. Call it after applyPreviewToRows.
func (c plannedCreates) rowsAfter(ctx context.Context, rows []engine.OverviewRow) ([]engine.OverviewRow, error) {
	if c.snapshot == nil {
		return nil, nil
	}
	merged := engine.AppendPlanOnlyRows(slices.Clone(rows), c.snapshot.Steps)
	added, err := validateAndApplyOverviewFilters(merged[len(rows):], c.filter)
	if err != nil {
		return nil, err
	}
	c.snapshot.ApplyRefTags(ctx, added)
	added = resolveOverviewRows(ctx, c.clients, added, false)
	if len(added) > 0 && c.engine != nil {
		engine.EnrichOverviewRows(ctx, added, c.engine, c.dateRange, nil)
	}
	if len(c.dismissals) > 0 {
		for i := range added {
			engine.ApplyDismissalDeltaToRow(&added[i], c.dismissals)
		}
	}
	return added, nil
}

// previewPricingFailed reports a preview row whose projected price could not
// be fetched, which leaves the preview unloaded so it can run again.
func previewPricingFailed(row *engine.OverviewRow) bool {
	return row.ProjectedLookupFailed() || row.ProjectedPricingFailed
}
