package cli

import (
	"context"
	"time"

	"github.com/rshade/finfocus/internal/cloudhistory"
	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/pluginhost"
	pulumidetect "github.com/rshade/finfocus/internal/pulumi"
)

// blameSource is what the command and the dashboard hold when a report starts.
type blameSource struct {
	result OverviewPipelineResult
	params overviewParams
	// config is the project-merged configuration.
	config *config.Config
	stores *sharedStores
	dates  engine.DateRange
	now    time.Time
	// plugins replaces the plugins of result when set.
	plugins pluginUse
	// historyDir replaces the configured cost history directory when set.
	historyDir string
}

// newCostBlameDeps points the report's readers at the stack of source.
func newCostBlameDeps(ctx context.Context, source blameSource) costBlameDeps {
	result := source.result
	input, hasInput := result.inputResources()
	if hasInput {
		input, result.Snapshot = deployedInput(input), nil
	}
	deps := costBlameDeps{
		plugins: source.plugins, snapshot: result.Snapshot, input: input,
		rows: result.Rows, dates: source.dates, store: source.stores.historyStore(),
		stack: result.StackName, now: source.now,
	}
	if deps.plugins == nil {
		deps.plugins = func(_ context.Context, use func(*engine.Engine, []*pluginhost.Client) error) error {
			return use(result.Engine, result.Clients)
		}
	}
	deps.daily.price = func(
		ctx context.Context, resources []engine.ResourceDescriptor, from, to time.Time,
	) (*engine.CostResultWithErrors, error) {
		var priced *engine.CostResultWithErrors
		err := deps.plugins(ctx, func(eng *engine.Engine, clients []*pluginhost.Client) error {
			request := dailyActualRequest(
				resolveResourceTypes(ctx, clients, source.stores.cacheStore(), resources), from, to)
			request.BeforeCreation = true
			var priceErr error
			priced, priceErr = eng.GetActualCostWithOptionsAndErrors(ctx, request)
			return priceErr
		})
		return priced, err
	}
	project, stack := snapshotIdentity(result.Snapshot)
	deps.daily.stored = func(ctx context.Context) ([]history.DailyPoint, error) {
		name := stack
		if name == "" {
			name = result.StackName
		}
		target, ok, err := dailySeriesTarget(ctx, source.historyDir, name, project, result.Snapshot != nil)
		if err != nil || !ok {
			return nil, err
		}
		return readDailyPoints(target)
	}
	if result.Snapshot == nil {
		return deps
	}
	if source.params.pulumiState != "" || deps.stack == "" {
		// A state file's name is not a stack name, so --stack doesn't apply either.
		deps.stack, source.params.stack = stack, ""
	}
	deps.history = blameHistorySources(ctx, source, history.StackContext{Project: project, Stack: stack})
	return deps
}

// blameHistorySources reads the history of the project's stack. Without a
// project it falls back to the stack that the input itself names.
func blameHistorySources(
	ctx context.Context, source blameSource, named history.StackContext,
) blameHistoryDeps {
	projectDir := source.result.ProjectDir
	if projectDir == "" {
		projectDir = "."
	}
	deps := blameHistoryDeps{stack: named}
	root, selected := projectStack(ctx, projectDir, source.params.stack)
	if selected.Stack != "" {
		deps.stack = selected
		deps.page = stackHistoryPages(selected.Stack, pulumidetect.FindBinary, execCommand)
	}
	deps.checkpoints = func(context.Context) ([]history.CostSnapshot, []history.CostAnnotation, error) {
		return readCostCheckpoints(source.historyDir, deps.stack)
	}
	if store := source.stores.historyStore(); store != nil && store.IsEnabled() {
		deps.identities = func(from, to time.Time) ([]history.ResourceHistoryEntry, error) {
			return store.GetAllForStack(deps.stack.Hash(), from.Unix(), to.Unix())
		}
	}
	mode := config.Off
	if source.config != nil {
		mode = source.config.Cost.History.PulumiCloud.Enabled
	}
	deps.required = mode == config.Required
	if mode != config.Off {
		deps.cloud = func(ctx context.Context) (cloudhistory.UpdateListing, cloudhistory.Request, error) {
			return listCloudUpdates(ctx, cloudUpdateQuery{
				Config: source.config, Store: source.stores.historyStore(),
				ProjectDir: root, Stack: selected.Stack, Now: source.now,
			})
		}
	}
	return deps
}

// stackHistoryPages reads the stack's update list through the Pulumi CLI.
func stackHistoryPages(
	stack string,
	find func() (string, error),
	run func(context.Context, string, ...string) ([]byte, error),
) func(context.Context, int) ([]byte, error) {
	complete := false
	return func(ctx context.Context, number int) ([]byte, error) {
		if complete {
			return []byte("[]"), nil
		}
		bin, err := find()
		if err != nil {
			return nil, err
		}
		raw, last, err := pulumiExporter{bin: bin, stack: stack, run: run}.historyPage(ctx, number)
		complete = last
		return raw, err
	}
}

// projectStack returns the project above dir and its stack: the named one, else
// the selected one. Both are empty outside a Pulumi project.
func projectStack(ctx context.Context, dir, name string) (string, history.StackContext) {
	root, err := pulumidetect.FindProject(dir)
	if err != nil {
		return dir, history.StackContext{}
	}
	project, err := pulumidetect.GetProjectName(root)
	if err != nil {
		return root, history.StackContext{}
	}
	if name == "" {
		if name, err = pulumidetect.GetCurrentStack(ctx, root); err != nil {
			logBlameSource(ctx, err, "current stack unknown")
			return root, history.StackContext{}
		}
	}
	return root, history.StackContext{Project: project, Stack: name}
}

func readCostCheckpoints(
	dir string, stack history.StackContext,
) ([]history.CostSnapshot, []history.CostAnnotation, error) {
	target, err := resolveHistoryTargetFor(dir, stack.Stack, stack.Project)
	if err != nil {
		return nil, nil, err
	}
	db, err := openHistoryTargetReadOnly(target)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = db.Close() }()
	snapshots, err := db.Snapshots(time.Time{}, time.Time{})
	if err != nil {
		return nil, nil, err
	}
	annotations, err := db.Annotations(time.Time{}, time.Time{})
	return snapshots, annotations, err
}
