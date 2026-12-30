package cli

import (
	"context"
	"slices"
	"time"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/engine"
)

// costBlame answers the dashboard's `cost blame` query for the session stack.
// The launch filters come before the query's own. It opens neither the cache
// nor the resource history: both belong to the process.
func (d *webData) costBlame(
	ctx context.Context, query blame.Query, rows []engine.OverviewRow,
) (blame.Report, error) {
	unlock, err := d.lock(ctx)
	if err != nil {
		return blame.Report{}, err
	}
	defer unlock()
	query.Filter = slices.Concat(d.params.filter, query.Filter)
	now := d.forecastNow
	if now.IsZero() {
		now = time.Now()
	}
	result := OverviewPipelineResult{
		Engine: d.eng, Clients: d.clients, Rows: rows, StackName: d.forecastStack(),
	}
	if d.hasInput {
		result.TerraformResources = d.inputDeployed
	} else if d.snapshot != nil {
		result.Snapshot, result.ProjectDir = d.snapshot, d.snapshot.ProjectDir
	}
	return executeCostBlame(ctx, query, newCostBlameDeps(ctx, blameSource{
		result: result, params: d.params, config: d.historyConfig(),
		stores: &sharedStores{cache: d.cache, history: d.history},
		dates:  d.dates, now: now, historyDir: d.historyDirOverride,
	}))
}
