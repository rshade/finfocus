package cli

import (
	"context"
	"slices"
	"time"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
)

// costBlame answers the dashboard's `cost blame` query for the session stack.
// The launch filters come before the query's own. It opens neither the cache
// nor the resource history: both belong to the process.
func (d *webData) costBlame(
	ctx context.Context, query blame.Query, rows []engine.OverviewRow,
) (blame.Report, error) {
	source, err := d.blameSource(ctx, rows)
	if err != nil {
		return blame.Report{}, err
	}
	query.Filter = slices.Concat(d.params.filter, query.Filter)
	return executeCostBlame(ctx, query, newCostBlameDeps(ctx, source))
}

// blameSource copies what a report reads from the session, and releases the
// query gate before any history is read.
func (d *webData) blameSource(ctx context.Context, rows []engine.OverviewRow) (blameSource, error) {
	unlock, err := d.lock(ctx)
	if err != nil {
		return blameSource{}, err
	}
	defer unlock()
	now := d.forecastNow
	if now.IsZero() {
		now = time.Now()
	}
	result := OverviewPipelineResult{Rows: rows, StackName: d.forecastStack()}
	if d.hasInput {
		result.TerraformResources = d.inputDeployed
	} else if d.snapshot != nil {
		result.Snapshot, result.ProjectDir = d.snapshot, d.snapshot.ProjectDir
	}
	return blameSource{
		result: result, params: d.params, config: d.historyConfig(), plugins: d.withPlugins,
		stores: &sharedStores{cache: d.cache, history: d.history},
		dates:  d.dates, now: now, historyDir: d.historyDirOverride,
	}, nil
}

// withPlugins runs use under the query gate, because a settings change closes
// the plugins it replaces.
func (d *webData) withPlugins(ctx context.Context, use func(*engine.Engine, []*pluginhost.Client) error) error {
	unlock, err := d.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	return use(d.eng, d.clients)
}
