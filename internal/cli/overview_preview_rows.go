package cli

import (
	"context"

	"github.com/rshade/finfocus/internal/engine"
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

// previewPricingFailed reports a preview row whose projected price could not
// be fetched, which leaves the preview unloaded so it can run again.
func previewPricingFailed(row *engine.OverviewRow) bool {
	return row.ProjectedLookupFailed() || row.ProjectedPricingFailed
}
