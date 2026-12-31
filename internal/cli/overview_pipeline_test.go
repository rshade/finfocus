package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rshade/ax-go"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/esc"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
	pulumidetect "github.com/rshade/finfocus/internal/pulumi"
	"github.com/rshade/finfocus/internal/tui"
)

// pipelineEvents records every callback a pipeline emits, in emission order.
type pipelineEvents struct {
	phases        []int
	phaseNames    []string
	dataReady     []engine.OverviewRow
	dataReadyName string
	stateOnly     []string
	rows          map[int]engine.OverviewRow
	rowOrder      []int
	progress      [][2]int
	allLoaded     int
	expansions    [][]engine.OverviewRow
	expansionNote [][]string
	budgets       []*engine.BudgetResult
	budgetErrs    []error
	errors        []int
	errs          []error
	ready         []OverviewPipelineResult
	passphraseReq int
	previewReady  int
}

func (e *pipelineEvents) attach(p *OverviewPipeline) {
	p.OnPhase = func(phase int, name string) {
		e.phases = append(e.phases, phase)
		e.phaseNames = append(e.phaseNames, name)
	}
	p.OnDataReady = func(rows []engine.OverviewRow, _ int, stackName string) {
		e.dataReady = rows
		e.dataReadyName = stackName
	}
	p.OnStateOnly = func(detectErrMsg string) { e.stateOnly = append(e.stateOnly, detectErrMsg) }
	p.OnRow = func(index int, row engine.OverviewRow) {
		if e.rows == nil {
			e.rows = map[int]engine.OverviewRow{}
		}
		e.rows[index] = row
		e.rowOrder = append(e.rowOrder, index)
	}
	p.OnProgress = func(loaded, total int) { e.progress = append(e.progress, [2]int{loaded, total}) }
	p.OnAllRowsLoaded = func() { e.allLoaded++ }
	p.OnExpansion = func(rows []engine.OverviewRow, notes []string) {
		e.expansions = append(e.expansions, rows)
		e.expansionNote = append(e.expansionNote, notes)
	}
	p.OnBudget = func(result *engine.BudgetResult, err error) {
		e.budgets = append(e.budgets, result)
		e.budgetErrs = append(e.budgetErrs, err)
	}
	p.OnError = func(phase int, err error) {
		e.errors = append(e.errors, phase)
		e.errs = append(e.errs, err)
	}
	p.OnReady = func(result OverviewPipelineResult) { e.ready = append(e.ready, result) }
	p.OnPassphraseRequired = func() { e.passphraseReq++ }
	p.OnPreviewReady = func(_ tui.OverviewChangesReadyMsg) { e.previewReady++ }
}

// writePulumiProject writes a minimal Pulumi project (and, when encrypted is
// true, a dev stack settings file carrying an encryptionsalt) into dir.
func writePulumiProject(t *testing.T, dir string, encrypted bool) {
	t.Helper()
	require.NoError(t, os.WriteFile(
		filepath.Join(dir, "Pulumi.yaml"), []byte("name: test\nruntime: yaml\n"), 0o600,
	))
	if encrypted {
		require.NoError(t, os.WriteFile(
			filepath.Join(dir, "Pulumi.dev.yaml"), []byte("encryptionsalt: v1:abc123\n"), 0o600,
		))
	}
}

// fakePipelineLoader emits phases 1-4 through the pipeline and returns the
// given rows, mimicking a completed stack load.
func fakePipelineLoader(rows []engine.OverviewRow) OverviewPipelineLoader {
	return func(_ context.Context, p *OverviewPipeline) (*OverviewPipelineData, error) {
		p.emitPhase(OverviewPhaseLoadStackState, overviewPhaseLoadStackStateName)
		p.emitPhase(OverviewPhaseDetectChanges, overviewPhaseDetectChangesName)
		p.emitPhase(OverviewPhaseRunPreview, overviewPhaseRunPreviewName)
		p.emitPhase(OverviewPhaseMergeResources, overviewPhaseMergeResourcesName)
		return &OverviewPipelineData{
			Rows:       rows,
			StackName:  "dev",
			ProjectDir: ".",
		}, nil
	}
}

func fakePipelineRows() []engine.OverviewRow {
	return []engine.OverviewRow{
		{URN: "urn:pulumi:dev::app::aws:s3/bucket:Bucket::logs", Type: "aws:s3/bucket:Bucket",
			Status: engine.StatusActive},
		{URN: "urn:pulumi:dev::app::aws:ec2/instance:Instance::web", Type: "aws:ec2/instance:Instance",
			Status: engine.StatusActive},
	}
}

// passThroughEnrichment mimics the engine.EnrichOverviewRows contract: one
// update per row on the channel, closed before returning.
func passThroughEnrichment(
	_ context.Context,
	rows []engine.OverviewRow,
	_ *engine.Engine,
	_ engine.DateRange,
	ch chan<- engine.OverviewRowUpdate,
) []engine.OverviewRow {
	for i := range rows {
		ch <- engine.OverviewRowUpdate{Index: i, Row: rows[i]}
	}
	close(ch)
	return rows
}

func fakeNewEngine(
	_ context.Context, _ *cobra.Command, _ []*pluginhost.Client,
) (*engine.Engine, func()) {
	return engine.New(nil, nil), func() {}
}

func fakeOpenPlugins(
	_ context.Context, _ string, _ *auditContext,
) ([]*pluginhost.Client, func(), error) {
	return nil, func() {}, nil
}

func TestOverviewPipelineCarriesESCSource(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	src := esc.NewSource(esc.Options{Budget: time.Second, Getenv: func(string) string { return "" }})
	ctx := esc.WithSource(context.Background(), src)
	var phases []int
	var saw bool
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params: overviewParams{cfg: &config.Config{}},
		loader: fakePipelineLoader(fakePipelineRows()),
		openPlugins: func(openCtx context.Context, _ string, _ *auditContext) ([]*pluginhost.Client, func(), error) {
			_, saw = esc.SourceFromContext(openCtx)
			return nil, func() {}, nil
		},
		newEngine:  fakeNewEngine,
		enrichRows: passThroughEnrichment,
	})
	pipe.OnPhase = func(phase int, _ string) { phases = append(phases, phase) }
	require.NoError(t, pipe.Run(ctx))
	assert.True(t, saw)
	assert.Equal(t, []int{1, 2, 3, 4, 5, 6, 7}, phases)
}

func TestOverviewPipeline_EngineAvailableBeforeDataReady(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params:      overviewParams{cfg: &config.Config{}},
		loader:      fakePipelineLoader(fakePipelineRows()),
		openPlugins: fakeOpenPlugins,
		newEngine:   fakeNewEngine,
		enrichRows:  passThroughEnrichment,
	})
	var readyEngine *engine.Engine
	pipe.OnDataReady = func(_ []engine.OverviewRow, _ int, _ string) {
		readyEngine = pipe.Engine()
	}
	require.NoError(t, pipe.Run(context.Background()))
	require.NotNil(t, readyEngine, "data-ready consumers need the constructed engine")
	assert.Same(t, pipe.Result().Engine, readyEngine)
}

// TestOverviewPipeline_PhasesInOrder runs the real TUI loader against a
// state-only fixture and asserts phase events 1..7 arrive in order.
func TestOverviewPipeline_PhasesInOrder(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	t.Cleanup(config.ResetGlobalConfigForTest)
	config.SetGlobalConfig(&config.Config{})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd, _ := overviewCmd(nil)
	pipe := newOverviewPipeline(overviewPipelineConfig{
		cmd: cmd,
		params: overviewParams{
			pulumiState: overviewFixture(t, "state-no-changes.json"),
			stateOnly:   true,
			cfg:         &config.Config{},
		},
		dateRange: engine.DateRange{Start: time.Now().Add(-72 * time.Hour), End: time.Now()},
		audit:     newAuditContext(ctx, "overview", nil),
		loader:    tuiOverviewLoader,
	})
	events := &pipelineEvents{}
	events.attach(pipe)

	require.NoError(t, pipe.Run(ctx))
	require.Empty(t, events.errors, "no error events expected: %v", events.errs)
	assert.Equal(t,
		[]int{
			OverviewPhaseLoadStackState, OverviewPhaseDetectChanges, OverviewPhaseRunPreview,
			OverviewPhaseMergeResources, OverviewPhaseStartPlugins, OverviewPhasePrepareEngine,
			OverviewPhaseEnrichResources,
		},
		events.phases,
		"phase events must be emitted 1..7 in order",
	)
	assert.Equal(t, overviewPhaseSkipPreviewName, events.phaseNames[OverviewPhaseRunPreview-1],
		"a state-only run reports the preview phase as skipped")
	assert.Equal(t, 1, events.allLoaded)
	require.Len(t, events.ready, 1)
	assert.NotEmpty(t, events.ready[0].Rows)
	assert.Equal(t, "state-no-changes", events.dataReadyName)
	// State-only mode must surface the state-only event exactly once.
	assert.Len(t, events.stateOnly, 1)
	if cleanup := pipe.Cleanup(); cleanup != nil {
		cleanup()
	}
}

// TestOverviewPipeline_RowEventsMatchEnrichment proves each OnRow event
// carries exactly what engine.EnrichOverviewRows produced for that index
// (plus the pipeline's pre-computed delta).
func TestOverviewPipeline_RowEventsMatchEnrichment(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	t.Cleanup(config.ResetGlobalConfigForTest)
	config.SetGlobalConfig(&config.Config{})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dateRange := engine.DateRange{Start: time.Now().Add(-72 * time.Hour), End: time.Now()}
	cmd, _ := overviewCmd(nil)
	pipe := newOverviewPipeline(overviewPipelineConfig{
		cmd: cmd,
		params: overviewParams{
			pulumiState: overviewFixture(t, "state-no-changes.json"),
			stateOnly:   true,
			cfg:         &config.Config{},
		},
		dateRange: dateRange,
		audit:     newAuditContext(ctx, "overview", nil),
		loader:    tuiOverviewLoader,
	})
	events := &pipelineEvents{}
	events.attach(pipe)

	require.NoError(t, pipe.Run(ctx))
	require.NotEmpty(t, events.dataReady, "OnDataReady must deliver the pre-enrichment rows")
	if cleanup := pipe.Cleanup(); cleanup != nil {
		cleanup()
	}

	// Independently enrich the same rows the pipeline started from.
	want := make([]engine.OverviewRow, len(events.dataReady))
	copy(want, events.dataReady)
	want = engine.EnrichOverviewRows(ctx, want, engine.New(nil, nil), dateRange, nil)

	require.Len(t, events.rows, len(want), "one OnRow event per row")
	indices := make([]int, len(want))
	for i := range want {
		indices[i] = i
	}
	assert.ElementsMatch(t, indices, events.rowOrder)
	for i := range want {
		got, ok := events.rows[i]
		require.True(t, ok, "missing OnRow for index %d", i)
		gotDelta := got.ComputedDelta
		got.ComputedDelta = nil
		assert.Equal(t, want[i], got, "row %d must match engine.EnrichOverviewRows output", i)
		if d, dok := engine.CalculateRowDelta(want[i], time.Now().Day()); dok {
			require.NotNil(t, gotDelta, "row %d must carry the pre-computed delta", i)
			assert.InDelta(t, d, *gotDelta, 1e-9)
		}
	}
	// Progress events end at the row total.
	if assert.NotEmpty(t, events.progress) {
		last := events.progress[len(events.progress)-1]
		assert.Equal(t, [2]int{len(want), len(want)}, last)
	}
}

// TestOverviewPipeline_ExpansionEvent verifies the expansion event carries
// exactly the rows and notes expandOverviewClusters returned, and that no
// event fires when expansion changes nothing and leaves no note.
//
//nolint:paralleltest // Subtests share the parent-scoped process-wide environment.
func TestOverviewPipeline_ExpansionEvent(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	ctx := context.Background()

	expanded := append(fakePipelineRows(), engine.OverviewRow{
		URN: "urn:pulumi:dev::app::kubernetes:core/v1:Pod::web-0", Type: "kubernetes:core/v1:Pod",
		Status: engine.StatusActive, ParentURN: "urn:pulumi:dev::app::aws:eks/cluster:Cluster::eks",
		ExpansionSource: engine.ExpansionSourceProjected,
	})
	notes := []string{"live cluster data preferred for eks"}

	tests := []struct {
		name          string
		expandRows    []engine.OverviewRow
		expandNotes   []string
		wantExpansion bool
	}{
		{name: "changed row set emits expansion", expandRows: expanded, expandNotes: notes, wantExpansion: true},
		{name: "unchanged row set emits nothing", expandRows: fakePipelineRows()},
		{
			name: "unchanged row set with a note emits the note", expandRows: fakePipelineRows(),
			expandNotes: []string{"live cluster expansion skipped for eks"}, wantExpansion: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pipe := newOverviewPipeline(overviewPipelineConfig{
				params:      overviewParams{cfg: &config.Config{}},
				loader:      fakePipelineLoader(fakePipelineRows()),
				audit:       newAuditContext(ctx, "overview", nil),
				openPlugins: fakeOpenPlugins,
				newEngine:   fakeNewEngine,
				enrichRows:  passThroughEnrichment,
				expandClusters: func(
					_ context.Context, _ []engine.OverviewRow, _ []*pluginhost.Client,
					_ engine.ResourcePricer, _ *config.Config,
				) ([]engine.OverviewRow, []string) {
					return tt.expandRows, tt.expandNotes
				},
			})
			events := &pipelineEvents{}
			events.attach(pipe)

			require.NoError(t, pipe.Run(ctx))
			if tt.wantExpansion {
				require.Len(t, events.expansions, 1)
				assert.Equal(t, tt.expandRows, events.expansions[0],
					"expansion event must carry the rows expandOverviewClusters returned")
				assert.Equal(t, tt.expandNotes, events.expansionNote[0])
				require.Len(t, events.ready, 1)
				assert.Equal(t, tt.expandRows, events.ready[0].Rows)
			} else {
				assert.Empty(t, events.expansions)
				require.Len(t, events.ready, 1)
				assert.Len(t, events.ready[0].Rows, len(fakePipelineRows()))
			}
		})
	}
}

// TestOverviewPipeline_ErrorCarriesPhase verifies fatal failures emit exactly
// one error event tagged with the phase that failed, and stop the pipeline.
//
//nolint:paralleltest // Subtests share the parent-scoped process-wide environment.
func TestOverviewPipeline_ErrorCarriesPhase(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	ctx := context.Background()
	boom := errors.New("boom")

	tests := []struct {
		name      string
		mutate    func(*overviewPipelineConfig)
		wantPhase int
	}{
		{
			name: "loader failure at merge phase",
			mutate: func(cfg *overviewPipelineConfig) {
				cfg.loader = func(_ context.Context, p *OverviewPipeline) (*OverviewPipelineData, error) {
					p.emitPhase(OverviewPhaseLoadStackState, overviewPhaseLoadStackStateName)
					p.emitPhase(OverviewPhaseDetectChanges, overviewPhaseDetectChangesName)
					return nil, &PhaseError{Phase: OverviewPhaseMergeResources, Err: boom}
				}
			},
			wantPhase: OverviewPhaseMergeResources,
		},
		{
			name: "plugin open failure",
			mutate: func(cfg *overviewPipelineConfig) {
				cfg.openPlugins = func(
					_ context.Context, _ string, _ *auditContext,
				) ([]*pluginhost.Client, func(), error) {
					return nil, nil, boom
				}
			},
			wantPhase: OverviewPhaseStartPlugins,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := overviewPipelineConfig{
				params:      overviewParams{cfg: &config.Config{}},
				loader:      fakePipelineLoader(fakePipelineRows()),
				audit:       newAuditContext(ctx, "overview", nil),
				openPlugins: fakeOpenPlugins,
				newEngine:   fakeNewEngine,
				enrichRows:  passThroughEnrichment,
			}
			tt.mutate(&cfg)
			pipe := newOverviewPipeline(cfg)
			events := &pipelineEvents{}
			events.attach(pipe)

			err := pipe.Run(ctx)
			require.ErrorIs(t, err, boom)
			require.Len(t, events.errors, 1, "exactly one error event")
			assert.Equal(t, tt.wantPhase, events.errors[0], "error event must carry the failed phase")
			require.ErrorIs(t, events.errs[0], boom)
			assert.Empty(t, events.ready, "a failed pipeline must not emit ready")
		})
	}
}

// TestOverviewPipeline_PluginOpenOverlapsLoad proves plugin startup is in
// flight while stack loading is still blocked, and that cleanup waits until
// the pipeline owner releases a successful run.
func TestOverviewPipeline_PluginOpenOverlapsLoad(t *testing.T) {
	t.Parallel()

	loadEntered := make(chan struct{})
	pluginsEntered := make(chan struct{})
	release := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	var cleaned atomic.Int32

	pipe := newOverviewPipeline(overviewPipelineConfig{
		params: overviewParams{cfg: &config.Config{}},
		loader: func(ctx context.Context, p *OverviewPipeline) (*OverviewPipelineData, error) {
			close(loadEntered)
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			p.emitPhase(OverviewPhaseLoadStackState, overviewPhaseLoadStackStateName)
			p.emitPhase(OverviewPhaseDetectChanges, overviewPhaseDetectChangesName)
			p.emitPhase(OverviewPhaseRunPreview, overviewPhaseRunPreviewName)
			p.emitPhase(OverviewPhaseMergeResources, overviewPhaseMergeResourcesName)
			return &OverviewPipelineData{Rows: fakePipelineRows(), StackName: "dev", ProjectDir: "."}, nil
		},
		openPlugins: func(ctx context.Context, _ string, _ *auditContext) ([]*pluginhost.Client, func(), error) {
			close(pluginsEntered)
			select {
			case <-release:
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			}
			return nil, func() { cleaned.Add(1) }, nil
		},
		newEngine:  fakeNewEngine,
		enrichRows: passThroughEnrichment,
	})
	events := &pipelineEvents{}
	events.attach(pipe)

	done := make(chan error, 1)
	go func() { done <- pipe.Run(context.Background()) }()

	select {
	case <-loadEntered:
	case <-time.After(2 * time.Second):
		require.Fail(t, "load did not start")
	}
	select {
	case <-pluginsEntered:
	case <-time.After(2 * time.Second):
		require.Fail(t, "plugins did not start while load was in flight")
	}
	close(release)

	require.NoError(t, <-done)
	assert.Equal(t, []int{
		OverviewPhaseLoadStackState, OverviewPhaseDetectChanges, OverviewPhaseRunPreview,
		OverviewPhaseMergeResources, OverviewPhaseStartPlugins, OverviewPhasePrepareEngine,
		OverviewPhaseEnrichResources,
	}, events.phases)
	assert.Equal(t, int32(0), cleaned.Load(), "successful startup stays open until the owner releases it")
	require.NotNil(t, pipe.Cleanup())
	pipe.Cleanup()()
	assert.Equal(t, int32(1), cleaned.Load())
}

// TestOverviewPipeline_PluginErrorCancelsLoad verifies a plugin failure
// unblocks stack loading and is the error Run returns.
func TestOverviewPipeline_PluginErrorCancelsLoad(t *testing.T) {
	t.Parallel()

	boom := errors.New("plugin boom")
	loadCancelled := make(chan struct{})
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params: overviewParams{cfg: &config.Config{}},
		loader: func(ctx context.Context, p *OverviewPipeline) (*OverviewPipelineData, error) {
			p.emitPhase(OverviewPhaseLoadStackState, overviewPhaseLoadStackStateName)
			select {
			case <-ctx.Done():
				close(loadCancelled)
				return nil, ctx.Err()
			case <-time.After(5 * time.Second):
				return nil, errors.New("load was not cancelled")
			}
		},
		openPlugins: func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
			return nil, nil, boom
		},
		newEngine:  fakeNewEngine,
		enrichRows: passThroughEnrichment,
	})
	events := &pipelineEvents{}
	events.attach(pipe)

	err := pipe.Run(context.Background())
	require.ErrorIs(t, err, boom)
	select {
	case <-loadCancelled:
	default:
		require.Fail(t, "load was not cancelled")
	}
	require.Len(t, events.errors, 1)
	assert.Equal(t, OverviewPhaseStartPlugins, events.errors[0])
	assert.Nil(t, pipe.Cleanup())
	assert.Empty(t, events.ready)
}

// TestOverviewPipeline_LoadErrorCancelsPluginOpen verifies a load failure
// cancels plugin startup and releases any cleanup the open returned.
func TestOverviewPipeline_LoadErrorCancelsPluginOpen(t *testing.T) {
	t.Parallel()

	boom := errors.New("load boom")
	pluginsCancelled := make(chan struct{})
	var cleaned atomic.Int32
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params: overviewParams{cfg: &config.Config{}},
		loader: func(context.Context, *OverviewPipeline) (*OverviewPipelineData, error) {
			return nil, &PhaseError{Phase: OverviewPhaseMergeResources, Err: boom}
		},
		openPlugins: func(ctx context.Context, _ string, _ *auditContext) ([]*pluginhost.Client, func(), error) {
			select {
			case <-ctx.Done():
				close(pluginsCancelled)
				return nil, func() { cleaned.Add(1) }, ctx.Err()
			case <-time.After(5 * time.Second):
				return nil, func() { cleaned.Add(1) }, errors.New("plugins were not cancelled")
			}
		},
		newEngine:  fakeNewEngine,
		enrichRows: passThroughEnrichment,
	})
	events := &pipelineEvents{}
	events.attach(pipe)

	err := pipe.Run(context.Background())
	require.ErrorIs(t, err, boom)
	select {
	case <-pluginsCancelled:
	default:
		require.Fail(t, "plugin open was not cancelled")
	}
	assert.Equal(t, int32(1), cleaned.Load())
	require.Len(t, events.errors, 1)
	assert.Equal(t, OverviewPhaseMergeResources, events.errors[0])
	assert.Nil(t, pipe.Cleanup())
	assert.Empty(t, events.ready)
}

// TestOverviewPipeline_LoadErrorReleasesOpenedPlugins verifies plugins that
// finished opening before the load failed are still closed, and are not left
// for a later Cleanup call.
func TestOverviewPipeline_LoadErrorReleasesOpenedPlugins(t *testing.T) {
	t.Parallel()

	boom := errors.New("load boom")
	var cleaned atomic.Int32
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params: overviewParams{cfg: &config.Config{}},
		loader: func(context.Context, *OverviewPipeline) (*OverviewPipelineData, error) {
			return nil, &PhaseError{Phase: OverviewPhaseLoadStackState, Err: boom}
		},
		openPlugins: func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
			return nil, func() { cleaned.Add(1) }, nil
		},
		newEngine:  fakeNewEngine,
		enrichRows: passThroughEnrichment,
	})

	err := pipe.Run(context.Background())
	require.ErrorIs(t, err, boom)
	assert.Equal(t, int32(1), cleaned.Load())
	assert.Nil(t, pipe.Cleanup())
}

// TestOverviewPipeline_BudgetAndReady verifies the budget event fires with
// the plugin fetch result and the ready event carries the final row set.
func TestOverviewPipeline_BudgetAndReady(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	t.Cleanup(config.ResetGlobalConfigForTest)
	config.SetGlobalConfig(&config.Config{})
	ctx := context.Background()

	pipe := newOverviewPipeline(overviewPipelineConfig{
		params:         overviewParams{cfg: &config.Config{}},
		loader:         fakePipelineLoader(fakePipelineRows()),
		audit:          newAuditContext(ctx, "overview", nil),
		openPlugins:    fakeOpenPlugins,
		newEngine:      fakeNewEngine,
		enrichRows:     passThroughEnrichment,
		wantBudget:     true,
		budgetLive:     true,
		budgetFallback: false,
	})
	events := &pipelineEvents{}
	events.attach(pipe)

	require.NoError(t, pipe.Run(ctx))
	require.Len(t, events.budgets, 1, "budget event must fire once")
	require.NotNil(t, events.budgets[0])
	require.NoError(t, events.budgetErrs[0])
	require.Len(t, events.ready, 1)
	assert.Equal(t, len(fakePipelineRows()), events.ready[0].RowsEnriched)
	assert.Equal(t, len(fakePipelineRows()), events.ready[0].ResourceCount)
}

// TestOverviewPipeline_PassphraseRequired drives an encrypted-stack project
// and asserts the pipeline asks for the passphrase once and threads the
// submitted value to the loader.
//
// Not parallel: changes the working directory and the Pulumi runner.
func TestOverviewPipeline_PassphraseRequired(t *testing.T) {
	unsetPassphraseEnv(t)
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")

	project := t.TempDir()
	t.Chdir(project)
	installFakePulumi(t)
	writePulumiProject(t, project, true)
	t.Cleanup(pulumidetect.SetRunnerForTest(scriptedPulumi{}))

	passphrases := make(chan string, 1)
	passphrases <- "stack-secret"
	var gotPassphrase *string
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params:      overviewParams{cfg: &config.Config{}},
		passphrases: passphrases,
		audit:       newAuditContext(context.Background(), "overview", nil),
		loader: func(_ context.Context, p *OverviewPipeline) (*OverviewPipelineData, error) {
			gotPassphrase = p.Passphrase()
			return &OverviewPipelineData{Rows: fakePipelineRows(), StackName: "dev"}, nil
		},
		openPlugins: fakeOpenPlugins,
		newEngine:   fakeNewEngine,
		enrichRows:  passThroughEnrichment,
	})
	events := &pipelineEvents{}
	events.attach(pipe)

	require.NoError(t, pipe.Run(context.Background()))
	assert.Equal(t, 1, events.passphraseReq, "passphrase_required must fire exactly once")
	require.NotNil(t, gotPassphrase)
	assert.Equal(t, "stack-secret", *gotPassphrase)
}

// TestOverviewPipeline_RunPreview verifies a state-only session exposes the
// on-demand preview and reports the result on the preview-ready callback.
func TestOverviewPipeline_RunPreview(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	ctx := context.Background()

	pipe := newOverviewPipeline(overviewPipelineConfig{
		params: overviewParams{
			pulumiJSON: overviewFixture(t, "plan-no-changes.json"),
			cfg:        &config.Config{},
		},
		audit: newAuditContext(ctx, "overview", nil),
		loader: func(_ context.Context, _ *OverviewPipeline) (*OverviewPipelineData, error) {
			return &OverviewPipelineData{
				Rows: fakePipelineRows(), StackName: "dev", ProjectDir: t.TempDir(), IsStateOnly: true,
			}, nil
		},
		openPlugins: fakeOpenPlugins,
		newEngine:   fakeNewEngine,
		enrichRows:  passThroughEnrichment,
	})
	events := &pipelineEvents{}
	events.attach(pipe)

	require.NoError(t, pipe.Run(ctx))
	require.Len(t, events.stateOnly, 1, "state-only event must fire")

	msg, _ := pipe.RunPricedPreview(ctx, closedChannel())
	assert.False(t, msg.HasChanges)
	assert.Empty(t, msg.StatusByURN)
	assert.Equal(t, 1, events.previewReady, "preview-ready callback must fire once")
}

// TestOverviewPipeline_RunPricedPreviewPricesChangedRows verifies the TUI
// preview waits for the pipeline to finish, then returns the rows the preview
// changes priced from their after state, with the deployed price as baseline.
func TestOverviewPipeline_RunPricedPreviewPricesChangedRows(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	const urn = "urn:pulumi:dev::app::aws:ec2/instance:Instance::web"
	planPath := filepath.Join(t.TempDir(), "plan.json")
	plan := `{"steps":[{"op":"update","urn":"` + urn + `",` +
		`"oldState":{"urn":"` + urn + `","type":"aws:ec2/instance:Instance","inputs":{"instanceType":"t3.micro"}},` +
		`"newState":{"urn":"` + urn + `","type":"aws:ec2/instance:Instance","inputs":{"instanceType":"m5.large"}}}]}`
	require.NoError(t, os.WriteFile(planPath, []byte(plan), 0o600))
	ctx := context.Background()
	newPipe := func() *OverviewPipeline {
		return newOverviewPipeline(overviewPipelineConfig{
			params: overviewParams{pulumiJSON: planPath, cfg: &config.Config{}},
			audit:  newAuditContext(ctx, "overview", nil),
			loader: func(_ context.Context, _ *OverviewPipeline) (*OverviewPipelineData, error) {
				return &OverviewPipelineData{
					Rows: []engine.OverviewRow{{
						URN: urn, Type: "aws:ec2/instance:Instance", Status: engine.StatusActive,
						Properties: map[string]any{"instanceType": "t3.micro"},
					}},
					StackName: "dev", ProjectDir: t.TempDir(), IsStateOnly: true,
				}, nil
			},
			openPlugins: fakeOpenPlugins,
			newEngine: func(context.Context, *cobra.Command, []*pluginhost.Client) (*engine.Engine, func()) {
				return engine.New([]*pluginhost.Client{{Name: "fixture", API: &skuPreviewClient{}}}, nil), func() {}
			},
			enrichRows: passThroughEnrichment,
		})
	}

	//nolint:paralleltest // The parent sets FINFOCUS_HOME with t.Setenv.
	t.Run("prices the changed rows once the pipeline is done", func(t *testing.T) {
		pipe := newPipe()
		events := &pipelineEvents{}
		events.attach(pipe)
		done := make(chan struct{})
		got := make(chan tui.OverviewChangesReadyMsg, 1)
		go func() {
			msg, _ := pipe.RunPricedPreview(ctx, done)
			got <- msg
		}()

		select {
		case <-got:
			require.FailNow(t, "the preview must wait for the pipeline")
		case <-time.After(50 * time.Millisecond):
		}
		require.NoError(t, pipe.Run(ctx))
		close(done)
		msg := <-got

		assert.Equal(t, 1, events.previewReady)
		require.Len(t, msg.PricedRows, 1)
		row := msg.PricedRows[0]
		assert.Equal(t, engine.StatusUpdating, row.Status)
		require.NotNil(t, row.ProjectedCost)
		assert.InDelta(t, 40, row.ProjectedCost.MonthlyCost, 0.001)
		baseline, ok := engine.GetBaselineProjectedMonthlyCost(row)
		require.True(t, ok)
		assert.InDelta(t, 10, baseline, 0.001)
	})

	//nolint:paralleltest // Sets the global config.
	t.Run("the fallback budget follows the after price", func(t *testing.T) {
		t.Cleanup(config.ResetGlobalConfigForTest)
		config.SetGlobalConfig(&config.Config{Cost: config.CostConfig{
			Budgets: &config.BudgetsConfig{Global: &config.ScopedBudget{Amount: 100, Currency: "USD"}},
		}})
		pipe := newPipe()
		pipe.cfg.wantBudget, pipe.cfg.budgetLive, pipe.cfg.budgetFallback = true, true, true
		events := &pipelineEvents{}
		events.attach(pipe)
		require.NoError(t, pipe.Run(ctx))
		sent := len(events.budgets)

		pipe.RunPricedPreview(ctx, closedChannel())

		require.Len(t, events.budgets, sent+1)
		assert.InDelta(t, 40, events.budgets[sent].Budgets[0].GetStatus().GetCurrentSpend(), 0.001)
	})

	//nolint:paralleltest // The parent sets FINFOCUS_HOME with t.Setenv.
	t.Run("cancellation releases the wait", func(t *testing.T) {
		pipe := newPipe()
		events := &pipelineEvents{}
		events.attach(pipe)
		canceled, cancel := context.WithCancel(ctx)
		cancel()

		msg, _ := pipe.RunPricedPreview(canceled, make(chan struct{}))

		assert.Empty(t, msg.PricedRows)
		assert.Zero(t, events.previewReady)
	})
}

// TestOverviewPipeline_ConfirmDeclined verifies a declined pre-flight
// confirmation stops the pipeline quietly: no error, no ready, no enrichment.
func TestOverviewPipeline_ConfirmDeclined(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	ctx := context.Background()
	var enriched atomic.Int64

	pipe := newOverviewPipeline(overviewPipelineConfig{
		params:      overviewParams{cfg: &config.Config{}},
		loader:      fakePipelineLoader(fakePipelineRows()),
		audit:       newAuditContext(ctx, "overview", nil),
		openPlugins: fakeOpenPlugins,
		newEngine:   fakeNewEngine,
		enrichRows: func(
			ctx context.Context, rows []engine.OverviewRow, eng *engine.Engine,
			dr engine.DateRange, ch chan<- engine.OverviewRowUpdate,
		) []engine.OverviewRow {
			enriched.Add(1)
			return passThroughEnrichment(ctx, rows, eng, dr, ch)
		},
	})
	events := &pipelineEvents{}
	events.attach(pipe)
	pipe.ConfirmEnrichment = func(_ context.Context, _ OverviewPipelineData, clientCount int) (bool, error) {
		assert.Zero(t, clientCount)
		return false, nil
	}

	require.NoError(t, pipe.Run(ctx))
	assert.Zero(t, enriched.Load(), "declined confirmation must skip enrichment")
	assert.Empty(t, events.ready)
	assert.Empty(t, events.errors)
	// Plugins were opened, so a cleanup must be available and safe to call.
	if cleanup := pipe.Cleanup(); cleanup != nil {
		cleanup()
	}
}

// TestOverviewPipeline_AutoDetectLoader runs the web/auto-detect loader
// against a scripted Pulumi project and checks it resolves project, stack,
// and state through the same seam as finfocus overview.
//
// Not parallel: changes the working directory and the Pulumi runner.
func TestOverviewPipeline_AutoDetectLoader(t *testing.T) {
	unsetPassphraseEnv(t)
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	t.Cleanup(config.ResetGlobalConfigForTest)
	config.SetGlobalConfig(&config.Config{})

	project := t.TempDir()
	t.Chdir(project)
	installFakePulumi(t)
	writePulumiProject(t, project, false)

	export, err := os.ReadFile(overviewFixture(t, "state-no-changes.json"))
	require.NoError(t, err)
	preview, err := os.ReadFile(overviewFixture(t, "plan-no-changes.json"))
	require.NoError(t, err)
	t.Cleanup(pulumidetect.SetRunnerForTest(scriptedPulumi{export: export, preview: preview}))

	ctx := context.Background()
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params:      overviewParams{stack: "dev", cfg: &config.Config{}},
		passphrases: make(chan string, 1),
		audit:       newAuditContext(ctx, "overview", nil),
		loader:      autoDetectOverviewLoader,
		openPlugins: fakeOpenPlugins,
		newEngine:   fakeNewEngine,
		enrichRows:  passThroughEnrichment,
	})
	events := &pipelineEvents{}
	events.attach(pipe)

	require.NoError(t, pipe.Run(ctx))
	assert.Equal(t, "dev", events.dataReadyName)
	assert.NotEmpty(t, events.dataReady)
	require.Len(t, events.ready, 1)
	assert.Equal(t, "dev", events.ready[0].StackName)
	assert.Equal(t, project, events.ready[0].ProjectDir)
}

func TestOverviewPipeline_CancellationWaitsForEnrichment(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	workerStarted := make(chan struct{})
	releaseWorker := make(chan struct{})
	expanded := false
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params:      overviewParams{cfg: &config.Config{}},
		loader:      fakePipelineLoader(fakePipelineRows()),
		openPlugins: fakeOpenPlugins,
		newEngine:   fakeNewEngine,
		enrichRows: func(_ context.Context, rows []engine.OverviewRow, _ *engine.Engine,
			_ engine.DateRange, ch chan<- engine.OverviewRowUpdate) []engine.OverviewRow {
			cancel()
			ch <- engine.OverviewRowUpdate{Index: 0, Row: rows[0]}
			close(ch)
			close(workerStarted)
			<-releaseWorker
			return rows
		},
		expandClusters: func(_ context.Context, rows []engine.OverviewRow, _ []*pluginhost.Client,
			_ engine.ResourcePricer, _ *config.Config) ([]engine.OverviewRow, []string) {
			expanded = true
			return rows, nil
		},
	})
	events := &pipelineEvents{}
	events.attach(pipe)
	done := make(chan error, 1)
	go func() { done <- pipe.Run(ctx) }()
	<-workerStarted
	select {
	case err := <-done:
		assert.Fail(t, "pipeline returned before enrichment finished", "error: %v", err)
		done <- err
	case <-time.After(50 * time.Millisecond):
	}
	close(releaseWorker)
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(5 * time.Second):
		require.FailNow(t, "pipeline did not finish after enrichment stopped")
	}
	assert.False(t, expanded, "cancelled enrichment must not expand clusters")
	assert.Empty(t, events.ready, "cancelled enrichment must not report success")
	assert.Equal(t, []int{OverviewPhaseEnrichResources}, events.errors)
	assert.Zero(t, events.allLoaded)
}

func TestOverviewPipeline_ExplicitStateWithPassphrase(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	t.Setenv("PULUMI_CONFIG_PASSPHRASE", "test-passphrase")
	t.Chdir(t.TempDir())
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params:      overviewParams{pulumiState: overviewFixture(t, "state-no-changes.json"), cfg: &config.Config{}},
		loader:      autoDetectOverviewLoader,
		passphrases: make(chan string, 1),
		openPlugins: fakeOpenPlugins,
		newEngine:   fakeNewEngine,
		enrichRows:  passThroughEnrichment,
	})
	require.NoError(t, pipe.Run(context.Background()))
	assert.NotEmpty(t, pipe.Result().Rows)
	assert.Empty(t, pipe.Result().ProjectDir)
}

func TestOverviewPipeline_PreviewFileKeepsProjectIdentity(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	t.Setenv("PULUMI_CONFIG_PASSPHRASE", "test-passphrase")
	project := t.TempDir()
	t.Chdir(project)
	installFakePulumi(t)
	writePulumiProject(t, project, false)
	export, err := os.ReadFile(overviewFixture(t, "state-no-changes.json"))
	require.NoError(t, err)
	t.Cleanup(pulumidetect.SetRunnerForTest(scriptedPulumi{export: export}))
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params: overviewParams{
			pulumiJSON: overviewFixture(t, "plan-no-changes.json"), stack: "dev", cfg: &config.Config{},
		},
		loader:      autoDetectOverviewLoader,
		passphrases: make(chan string, 1),
		openPlugins: fakeOpenPlugins,
		newEngine:   fakeNewEngine,
		enrichRows:  passThroughEnrichment,
	})
	require.NoError(t, pipe.Run(context.Background()))
	assert.Equal(t, project, pipe.Result().ProjectDir)
	assert.Equal(t, "dev", pipe.Result().StackName)
	assert.NotEmpty(t, pipe.Result().Rows)
}

// Changes cwd and passphrase environment for encrypted stack detection.
func TestOverviewPipelineRetriesRejectedPassphrase(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	unsetPassphraseEnv(t)
	project := t.TempDir()
	t.Chdir(project)
	writePulumiProject(t, project, true)
	installFakePulumi(t)
	t.Cleanup(pulumidetect.SetRunnerForTest(scriptedPulumi{}))
	passphrases := make(chan string, 2)
	passphrases <- "bad-secret"
	passphrases <- "correct-secret"
	calls := 0
	prompts := 0
	var events []string
	p := newOverviewPipeline(
		overviewPipelineConfig{
			params:              overviewParams{stack: "dev", cfg: &config.Config{}},
			passphrases:         passphrases,
			retryPassphrase:     true,
			transientPassphrase: true,
			openPlugins:         fakeOpenPlugins,
			newEngine:           fakeNewEngine,
			enrichRows:          passThroughEnrichment,
			loader: func(_ context.Context, p *OverviewPipeline) (*OverviewPipelineData, error) {
				calls++
				if *p.Passphrase() == "bad-secret" {
					return nil, &PhaseError{
						Phase: 1,
						Err:   errors.New("decrypting secrets: incorrect passphrase bad-secret"),
					}
				}
				return &OverviewPipelineData{Rows: []engine.OverviewRow{}, StackName: "dev"}, nil
			},
		},
	)
	p.OnPassphraseRequired = func() { prompts++ }
	p.OnError = func(_ int, err error) { events = append(events, err.Error()) }
	require.NoError(t, p.Run(context.Background()))
	assert.Equal(t, 2, calls)
	assert.Equal(t, 2, prompts)
	require.Len(t, events, 1)
	assert.NotContains(t, events[0], "bad-secret")
	assert.Nil(t, p.Passphrase())
	if cleanup := p.Cleanup(); cleanup != nil {
		cleanup()
	}
}
func TestRunOverviewPipelineReleasesResources(t *testing.T) {
	t.Parallel()
	for _, cancelled := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "cancelled"}[cancelled], func(t *testing.T) {
			t.Parallel()
			pluginClosed := false
			cacheClosed := false
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			p := newOverviewPipeline(
				overviewPipelineConfig{
					loader: fakePipelineLoader([]engine.OverviewRow{{URN: "urn::test", Type: "aws:ec2:Instance"}}),
					params: overviewParams{cfg: &config.Config{}},
					openPlugins: func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
						return nil, func() { pluginClosed = true }, nil
					},
					newEngine: func(context.Context, *cobra.Command, []*pluginhost.Client) (*engine.Engine, func()) {
						return engine.New(nil, nil), func() { cacheClosed = true }
					},
					enrichRows: func(_ context.Context, rows []engine.OverviewRow, _ *engine.Engine, _ engine.DateRange, progress chan<- engine.OverviewRowUpdate) []engine.OverviewRow {
						close(progress)
						if cancelled {
							cancel()
						}
						return rows
					},
				},
			)
			err := runOverviewPipeline(ctx, p)
			if cancelled {
				require.ErrorIs(t, err, context.Canceled)
			} else {
				require.NoError(t, err)
			}
			assert.True(t, pluginClosed)
			assert.True(t, cacheClosed)
		})
	}
}

// Uses isolated cwd, config, and fake Pulumi discovery.
func TestExplicitPlanWithoutProjectLoadsPlainAndWeb(t *testing.T) {
	unsetPassphraseEnv(t)
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	t.Chdir(t.TempDir())
	installFakePulumi(t)
	path := overviewFixture(t, "plan-mixed-changes.json")
	params := overviewParams{pulumiJSON: path, cfg: &config.Config{}}
	_, steps, _, err := testResolveOverviewData(context.Background(), params)
	require.NoError(t, err)
	require.NotEmpty(t, steps)
	p := newOverviewPipeline(
		overviewPipelineConfig{
			params:      params,
			loader:      autoDetectOverviewLoader,
			openPlugins: fakeOpenPlugins,
			newEngine:   fakeNewEngine,
			enrichRows:  passThroughEnrichment,
		},
	)
	require.NoError(t, runOverviewPipeline(context.Background(), p))
	assert.NotEmpty(t, p.Result().Rows)
}

// Changes cwd and Pulumi command runner.
func TestWebAutoDetectUsesStateWhenPreviewUnavailable(t *testing.T) {
	unsetPassphraseEnv(t)
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	project := t.TempDir()
	t.Chdir(project)
	installFakePulumi(t)
	writePulumiProject(t, project, false)
	state, err := os.ReadFile(overviewFixture(t, "state-no-changes.json"))
	require.NoError(t, err)
	t.Cleanup(pulumidetect.SetRunnerForTest(scriptedPulumi{export: state}))
	p := newOverviewPipeline(
		overviewPipelineConfig{
			params:      overviewParams{stack: "dev", cfg: &config.Config{}},
			loader:      autoDetectOverviewLoader,
			openPlugins: fakeOpenPlugins,
			newEngine:   fakeNewEngine,
			enrichRows:  passThroughEnrichment,
		},
	)
	require.NoError(t, runOverviewPipeline(context.Background(), p))
	assert.NotEmpty(t, p.Result().Rows)
	assert.True(t, p.Result().IsStateOnly)
}

// Changes cwd, passphrase environment and Pulumi command runner.
func TestWebPreviewRequestsFreshScopedPassphrase(t *testing.T) {
	unsetPassphraseEnv(t)
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	project := t.TempDir()
	t.Chdir(project)
	installFakePulumi(t)
	writePulumiProject(t, project, true)
	t.Cleanup(pulumidetect.SetRunnerForTest(scriptedPulumi{}))
	passphrases := make(chan string, 2)
	passphrases <- "load-secret"
	passphrases <- "preview-secret"
	prompts := 0
	p := newOverviewPipeline(
		overviewPipelineConfig{
			params: overviewParams{
				stack:      "dev",
				pulumiJSON: overviewFixture(t, "plan-mixed-changes.json"),
				cfg:        &config.Config{},
			},
			passphrases:         passphrases,
			transientPassphrase: true,
			openPlugins:         fakeOpenPlugins,
			newEngine:           fakeNewEngine,
			enrichRows:          passThroughEnrichment,
			loader: func(context.Context, *OverviewPipeline) (*OverviewPipelineData, error) {
				return &OverviewPipelineData{ProjectDir: project, StackName: "dev", Rows: fakePipelineRows()}, nil
			},
		},
	)
	p.OnPassphraseRequired = func() { prompts++ }
	p.OnDataReady = func([]engine.OverviewRow, int, string) {
		assert.Nil(t, p.Passphrase(), "unlock secret must be released before enrichment")
	}
	require.NoError(t, runOverviewPipeline(context.Background(), p))
	_, err := p.RunPreviewWithError(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 2, prompts)
	assert.Nil(t, p.Passphrase())
}

type previewPassphraseRunner struct {
	preview []byte
	calls   int
}

func (r *previewPassphraseRunner) Run(
	ctx context.Context,
	dir, name string,
	env []string,
	args ...string,
) ([]byte, []byte, error) {
	if strings.Contains(strings.Join(args, " "), "preview") {
		r.calls++
		if slices.Contains(env, "PULUMI_CONFIG_PASSPHRASE=bad-preview-secret") {
			return nil, []byte("incorrect passphrase bad-preview-secret"), errors.New("exit status 1")
		}
	}
	return (scriptedPulumi{preview: r.preview}).Run(ctx, dir, name, env, args...)
}

// Changes cwd, passphrase environment and Pulumi command runner.
func TestWebPreviewRetriesRejectedPassphrase(t *testing.T) {
	unsetPassphraseEnv(t)
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	project := t.TempDir()
	t.Chdir(project)
	installFakePulumi(t)
	writePulumiProject(t, project, true)
	preview, err := os.ReadFile(overviewFixture(t, "plan-mixed-changes.json"))
	require.NoError(t, err)
	runner := &previewPassphraseRunner{preview: preview}
	t.Cleanup(pulumidetect.SetRunnerForTest(runner))
	passphrases := make(chan string, 3)
	passphrases <- "load-secret"
	passphrases <- "bad-preview-secret"
	passphrases <- "correct-preview-secret"
	p := newOverviewPipeline(
		overviewPipelineConfig{
			params:              overviewParams{stack: "dev", cfg: &config.Config{}},
			passphrases:         passphrases,
			transientPassphrase: true,
			retryPassphrase:     true,
			openPlugins:         fakeOpenPlugins,
			newEngine:           fakeNewEngine,
			enrichRows:          passThroughEnrichment,
			loader: func(context.Context, *OverviewPipeline) (*OverviewPipelineData, error) {
				return &OverviewPipelineData{ProjectDir: project, StackName: "dev", Rows: fakePipelineRows()}, nil
			},
		},
	)
	require.NoError(t, runOverviewPipeline(context.Background(), p))
	var events []string
	p.OnPassphraseRequired = func() { events = append(events, "passphrase_required") }
	p.OnError = func(phase int, err error) {
		assert.Equal(t, OverviewPhaseRunPreview, phase)
		assert.NotContains(t, err.Error(), "bad-preview-secret")
		events = append(events, "error")
	}
	_, err = p.RunPreviewWithError(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{"passphrase_required", "error", "passphrase_required"}, events)
	assert.Equal(t, 2, runner.calls)
	assert.Nil(t, p.Passphrase())
}

func TestOverviewPipeline_ExplicitStateWithoutPlanIsStateOnly(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	t.Chdir(t.TempDir())
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params:      overviewParams{pulumiState: overviewFixture(t, "state-no-changes.json"), cfg: &config.Config{}},
		loader:      autoDetectOverviewLoader,
		openPlugins: fakeOpenPlugins,
		newEngine:   fakeNewEngine,
		enrichRows:  passThroughEnrichment,
	})
	events := &pipelineEvents{}
	events.attach(pipe)
	require.NoError(t, pipe.Run(context.Background()))
	assert.Equal(t, []string{""}, events.stateOnly, "state with no plan must offer the on-demand preview")
}

func TestOverviewPipeline_ExplicitStateAndPlanIsNotStateOnly(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	t.Chdir(t.TempDir())
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params: overviewParams{
			pulumiState: overviewFixture(t, "state-no-changes.json"),
			pulumiJSON:  overviewFixture(t, "plan-no-changes.json"),
			cfg:         &config.Config{},
		},
		loader:      autoDetectOverviewLoader,
		openPlugins: fakeOpenPlugins,
		newEngine:   fakeNewEngine,
		enrichRows:  passThroughEnrichment,
	})
	events := &pipelineEvents{}
	events.attach(pipe)
	require.NoError(t, pipe.Run(context.Background()))
	assert.Empty(t, events.stateOnly)
	require.Len(t, events.phaseNames, OverviewPhaseEnrichResources)
	assert.Equal(t, overviewPhasePlanLoadedName, events.phaseNames[OverviewPhaseRunPreview-1])
}

// TestOverviewPipeline_PreviewPhaseLabelForPlanFiles pins the phase 3 label for
// supplied plans: the TUI loader reads the file during phase 3, while a plan
// without state is loaded with the source in phase 1.
func TestOverviewPipeline_PreviewPhaseLabelForPlanFiles(t *testing.T) {
	tests := []struct {
		name      string
		withState bool
		want      string
	}{
		{name: "state and plan read the plan in phase 3", withState: true, want: overviewPhaseReadPlanName},
		{name: "plan alone is loaded with the source", withState: false, want: overviewPhasePlanLoadedName},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("FINFOCUS_HOME", t.TempDir())
			t.Setenv(config.HistoryEnvEnabled, "false")
			t.Chdir(t.TempDir())
			params := overviewParams{
				pulumiJSON: overviewFixture(t, "plan-no-changes.json"), yes: true, cfg: &config.Config{},
			}
			if tt.withState {
				params.pulumiState = overviewFixture(t, "state-no-changes.json")
			}
			pipe := newOverviewPipeline(overviewPipelineConfig{
				params:      params,
				loader:      tuiOverviewLoader,
				openPlugins: fakeOpenPlugins,
				newEngine:   fakeNewEngine,
				enrichRows:  passThroughEnrichment,
			})
			events := &pipelineEvents{}
			events.attach(pipe)
			require.NoError(t, pipe.Run(context.Background()))
			require.Len(t, events.phaseNames, OverviewPhaseEnrichResources)
			assert.Equal(t, tt.want, events.phaseNames[OverviewPhaseRunPreview-1])
		})
	}
}

func TestOverviewPipeline_RefreshFallbackBudgetTracksAddedRows(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	t.Cleanup(config.ResetGlobalConfigForTest)
	config.SetGlobalConfig(&config.Config{Cost: config.CostConfig{
		Budgets: &config.BudgetsConfig{Global: &config.ScopedBudget{Amount: 100, Currency: "USD"}},
	}})
	ctx := context.Background()
	rows := fakePipelineRows()
	rows[0].ProjectedCost = &engine.ProjectedCostData{MonthlyCost: 10, Currency: "USD"}

	pipe := newOverviewPipeline(overviewPipelineConfig{
		params:         overviewParams{cfg: &config.Config{}},
		loader:         fakePipelineLoader(rows),
		audit:          newAuditContext(ctx, "overview", nil),
		openPlugins:    fakeOpenPlugins,
		newEngine:      fakeNewEngine,
		enrichRows:     passThroughEnrichment,
		wantBudget:     true,
		budgetLive:     true,
		budgetFallback: true,
	})
	events := &pipelineEvents{}
	events.attach(pipe)
	require.NoError(t, pipe.Run(ctx))
	require.Len(t, events.budgets, 1)
	require.NotNil(t, events.budgets[0])
	before := events.budgets[0].Budgets[0].GetStatus().GetCurrentSpend()
	assert.InDelta(t, 10, before, 0.001)

	grown := append(slices.Clone(rows), engine.OverviewRow{
		URN: "urn:new", ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 60, Currency: "USD"},
	})
	pipe.RefreshFallbackBudget(ctx, grown)
	require.Len(t, events.budgets, 2)
	assert.InDelta(t, 70, events.budgets[1].Budgets[0].GetStatus().GetCurrentSpend(), 0.001)
}

type recordingPulumi struct {
	preview []byte
	args    *[]string
}

func (r recordingPulumi) Run(_ context.Context, _, _ string, _ []string, args ...string) ([]byte, []byte, error) {
	*r.args = append([]string(nil), args...)
	return r.preview, nil, nil
}

func TestOverviewPipeline_ExplicitStatePreviewHonorsStackFlag(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	t.Chdir(t.TempDir())
	preview, err := os.ReadFile(overviewFixture(t, "plan-no-changes.json"))
	require.NoError(t, err)
	var previewArgs []string
	t.Cleanup(pulumidetect.SetRunnerForTest(recordingPulumi{preview: preview, args: &previewArgs}))

	pipe := newOverviewPipeline(overviewPipelineConfig{
		params: overviewParams{
			pulumiState: overviewFixture(t, "state-no-changes.json"), stack: "dev", cfg: &config.Config{},
		},
		loader:      autoDetectOverviewLoader,
		openPlugins: fakeOpenPlugins,
		newEngine:   fakeNewEngine,
		enrichRows:  passThroughEnrichment,
	})
	require.NoError(t, pipe.Run(context.Background()))
	require.NotEqual(t, "dev", pipe.Result().StackName, "the file name drives the display name")

	_, err = pipe.RunPreviewWithError(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{"--stack", "dev"}, previewArgs[len(previewArgs)-2:])
}

func TestOverviewPipeline_TUIInitialPreviewHonorsStackFlag(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	t.Chdir(t.TempDir())
	preview, err := os.ReadFile(overviewFixture(t, "plan-no-changes.json"))
	require.NoError(t, err)
	var previewArgs []string
	t.Cleanup(pulumidetect.SetRunnerForTest(recordingPulumi{preview: preview, args: &previewArgs}))

	pipe := newOverviewPipeline(overviewPipelineConfig{
		params: overviewParams{
			pulumiState: overviewFixture(t, "state-no-changes.json"), stack: "dev", yes: true, cfg: &config.Config{},
		},
		loader:      tuiOverviewLoader,
		openPlugins: fakeOpenPlugins,
		newEngine:   fakeNewEngine,
		enrichRows:  passThroughEnrichment,
	})
	events := &pipelineEvents{}
	events.attach(pipe)
	require.NoError(t, pipe.Run(context.Background()))
	require.NotEmpty(t, previewArgs, "--yes runs the initial preview")
	assert.Equal(t, []string{"--stack", "dev"}, previewArgs[len(previewArgs)-2:])
	require.Len(t, events.phases, OverviewPhaseEnrichResources)
	assert.Equal(t, OverviewPhaseRunPreview, events.phases[OverviewPhaseRunPreview-1])
	assert.Equal(t, overviewPhaseRunPreviewName, events.phaseNames[OverviewPhaseRunPreview-1])
}

func TestOverviewPipeline_DeliverBudgetResetsFallbackFlag(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Cleanup(config.ResetGlobalConfigForTest)
	config.SetGlobalConfig(&config.Config{Cost: config.CostConfig{
		Budgets: &config.BudgetsConfig{Global: &config.ScopedBudget{Amount: 100, Currency: "USD"}},
	}})
	ctx := context.Background()
	pipe := newOverviewPipeline(overviewPipelineConfig{budgetFallback: true})
	var seen int
	pipe.OnBudget = func(*engine.BudgetResult, error) { seen++ }

	empty := make(chan budgetFetchResult, 1)
	empty <- budgetFetchResult{result: &engine.BudgetResult{}}
	_, err := pipe.deliverBudget(ctx, nil, empty, nil)
	require.NoError(t, err)
	require.Equal(t, 1, seen)

	plugin := make(chan budgetFetchResult, 1)
	plugin <- budgetFetchResult{result: &engine.BudgetResult{Budgets: fallbackBudgetResult(t).Budgets}}
	_, err = pipe.deliverBudget(ctx, nil, plugin, nil)
	require.NoError(t, err)
	require.Equal(t, 2, seen)

	pipe.RefreshFallbackBudget(ctx, nil)
	assert.Equal(t, 2, seen, "plugin budgets must not be replaced by the config fallback")
}

func fallbackBudgetResult(t *testing.T) *engine.BudgetResult {
	t.Helper()
	cfg := config.GetGlobalConfig()
	result := engine.BuildConfigBudgetResult(context.Background(), cfg.Cost.Budgets, 1)
	require.NotNil(t, result)
	return result
}

// TestOverviewPipeline_PluginErrorBeatsKilledStackList cancels an in-flight
// `pulumi stack ls` by failing plugin startup. The killed process reports
// "signal: killed" and does not carry the cancellation, but the run must
// still report the plugin failure.
//
// Not parallel: changes the working directory, PATH, and runs a subprocess.
func TestOverviewPipeline_PluginErrorBeatsKilledStackList(t *testing.T) {
	requirePOSIXShell(t)
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	project := t.TempDir()
	t.Chdir(project)
	require.NoError(t, os.WriteFile(
		filepath.Join(project, "Pulumi.yaml"), []byte("name: test\nruntime: yaml\n"), 0o600,
	))

	started := filepath.Join(t.TempDir(), "started")
	binDir := t.TempDir()
	script := fmt.Sprintf(`#!/bin/sh
if printf '%%s\n' "$*" | grep -q 'stack ls'; then
  echo started > '%s'
  exec sleep 60
fi
exit 0
`, started)
	require.NoError(t, os.WriteFile(filepath.Join(binDir, "pulumi"), []byte(script), 0o755))
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	pluginErr := errors.New("plugin boom")
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params: overviewParams{cfg: &config.Config{}, stateOnly: true},
		openPlugins: func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
			deadline := time.Now().Add(5 * time.Second)
			for {
				if _, err := os.Stat(started); err == nil {
					break
				}
				if time.Now().After(deadline) {
					return nil, nil, errors.New("stack ls did not start")
				}
				time.Sleep(10 * time.Millisecond)
			}
			return nil, func() {}, pluginErr
		},
		newEngine:  fakeNewEngine,
		enrichRows: passThroughEnrichment,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	err := pipe.Run(ctx)
	require.ErrorIs(t, err, pluginErr)
	assert.NotContains(t, err.Error(), "signal:")
}

// TestOverviewPipeline_IndependentLoadErrorWins keeps a stack-load failure that
// is not the cancellation caused by a plugin error.
func TestOverviewPipeline_IndependentLoadErrorWins(t *testing.T) {
	t.Parallel()

	loadErr := errors.New("schema mismatch")
	pluginErr := errors.New("plugin boom")
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params: overviewParams{cfg: &config.Config{}},
		loader: func(context.Context, *OverviewPipeline) (*OverviewPipelineData, error) {
			return nil, &PhaseError{Phase: OverviewPhaseMergeResources, Err: loadErr}
		},
		openPlugins: func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
			return nil, func() {}, pluginErr
		},
		newEngine:  fakeNewEngine,
		enrichRows: passThroughEnrichment,
	})

	err := pipe.Run(context.Background())
	require.ErrorIs(t, err, loadErr)
	assert.NotErrorIs(t, err, pluginErr)
}

// TestOverviewPipeline_RunPreviewResendsGraph verifies the dependency graph
// is delivered again after a preview replaces the snapshot, so the TUI's
// blast radius follows the preview.
func TestOverviewPipeline_RunPreviewResendsGraph(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	ctx := context.Background()

	pipe := newOverviewPipeline(overviewPipelineConfig{
		params: overviewParams{
			pulumiJSON: overviewFixture(t, "plan-no-changes.json"),
			cfg:        &config.Config{},
		},
		audit: newAuditContext(ctx, "overview", nil),
		loader: func(_ context.Context, _ *OverviewPipeline) (*OverviewPipelineData, error) {
			return &OverviewPipelineData{
				Rows: fakePipelineRows(), StackName: "dev", ProjectDir: t.TempDir(), IsStateOnly: true,
			}, nil
		},
		openPlugins: fakeOpenPlugins,
		newEngine:   fakeNewEngine,
		enrichRows:  passThroughEnrichment,
	})
	var graphs int
	pipe.OnGraph = func(engine.DependencyGraph) { graphs++ }

	require.NoError(t, pipe.Run(ctx))
	require.Equal(t, 1, graphs, "the graph is sent when rows are published")

	pipe.RunPricedPreview(ctx, closedChannel())

	assert.Equal(t, 2, graphs, "the graph is sent again after the preview")
}

func closedChannel() <-chan struct{} {
	done := make(chan struct{})
	close(done)
	return done
}

func TestOverviewPipeline_AutoInstallWaitsForPlan(t *testing.T) {
	t.Parallel()

	on := true
	var mu sync.Mutex
	var order []string
	record := func(step string) {
		mu.Lock()
		order = append(order, step)
		mu.Unlock()
	}
	var opened atomic.Bool
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params:      overviewParams{cfg: &config.Config{}},
		autoInstall: &on,
		loader: func(context.Context, *OverviewPipeline) (*OverviewPipelineData, error) {
			require.False(t, opened.Load(), "plugins stay closed until the plan is known")
			record("load")
			return &OverviewPipelineData{
				Rows: fakePipelineRows(), StackName: "dev", ProjectDir: ".",
			}, nil
		},
		installPublic: func(_ context.Context, _ string, providers []string) (bool, error) {
			require.Contains(t, providers, "aws")
			record("install")
			return true, nil
		},
		openPlugins: func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
			opened.Store(true)
			record("open")
			return nil, func() {}, nil
		},
		newEngine:  fakeNewEngine,
		enrichRows: passThroughEnrichment,
	})

	require.NoError(t, pipe.Run(context.Background()))
	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, []string{"load", "install", "open"}, order)
}

func TestOverviewPipeline_AutoInstallLoadErrorSkipsPlugins(t *testing.T) {
	t.Parallel()

	on := true
	loadErr := errors.New("schema mismatch")
	var opened atomic.Bool
	var installed atomic.Bool
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params:      overviewParams{cfg: &config.Config{}},
		autoInstall: &on,
		loader: func(context.Context, *OverviewPipeline) (*OverviewPipelineData, error) {
			return nil, &PhaseError{Phase: OverviewPhaseMergeResources, Err: loadErr}
		},
		installPublic: func(context.Context, string, []string) (bool, error) {
			installed.Store(true)
			return false, nil
		},
		openPlugins: func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
			opened.Store(true)
			return nil, func() {}, nil
		},
		newEngine:  fakeNewEngine,
		enrichRows: passThroughEnrichment,
	})

	err := pipe.Run(context.Background())
	require.ErrorIs(t, err, loadErr)
	assert.False(t, opened.Load(), "a failed load does not open plugins")
	assert.False(t, installed.Load(), "a failed load does not install plugins")
}

func TestOverviewPipeline_AutoInstallErrorSkipsOpen(t *testing.T) {
	t.Parallel()

	on := true
	installErr := errors.New("install refused")
	var opened atomic.Bool
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params:      overviewParams{cfg: &config.Config{}},
		autoInstall: &on,
		loader:      fakePipelineLoader(fakePipelineRows()),
		installPublic: func(context.Context, string, []string) (bool, error) {
			return false, installErr
		},
		openPlugins: func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
			opened.Store(true)
			return nil, func() {}, nil
		},
		newEngine:  fakeNewEngine,
		enrichRows: passThroughEnrichment,
	})

	err := pipe.Run(context.Background())
	require.ErrorIs(t, err, installErr)
	assert.False(t, opened.Load(), "a failed install does not open plugins")
}

// The bad value is process-wide, so this test stays sequential.
func TestOverviewPipeline_AutoInstallBadEnv(t *testing.T) {
	t.Setenv(config.EnvAutoInstall, "yes")

	var opened atomic.Bool
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params:               overviewParams{cfg: &config.Config{}},
		installPublicPlugins: true,
		loader:               fakePipelineLoader(fakePipelineRows()),
		openPlugins: func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
			opened.Store(true)
			return nil, func() {}, nil
		},
		newEngine:  fakeNewEngine,
		enrichRows: passThroughEnrichment,
	})

	err := pipe.Run(context.Background())
	require.Error(t, err)
	assert.Equal(t, ax.ExitValidation, ax.ErrorExitCode(err))
	require.ErrorContains(t, err, config.EnvAutoInstall)
	assert.False(t, opened.Load(), "a bad auto-install value does not open plugins")
}

func TestOverviewPipeline_SharedRunLeavesAutoInstallAlone(t *testing.T) {
	t.Run("enabled", func(t *testing.T) {
		t.Setenv(config.EnvAutoInstall, "true")
		assertSharedRunSkipsInstall(t)
	})
	t.Run("bad", func(t *testing.T) {
		t.Setenv(config.EnvAutoInstall, "yes")
		assertSharedRunSkipsInstall(t)
	})
}

func assertSharedRunSkipsInstall(t *testing.T) {
	t.Helper()
	var installed atomic.Bool
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params: overviewParams{cfg: &config.Config{}},
		loader: fakePipelineLoader(fakePipelineRows()),
		installPublic: func(context.Context, string, []string) (bool, error) {
			installed.Store(true)
			return true, nil
		},
		openPlugins: fakeOpenPlugins,
		newEngine:   fakeNewEngine,
		enrichRows:  passThroughEnrichment,
	})

	require.NoError(t, pipe.Run(context.Background()))
	assert.False(t, installed.Load(), "a pipeline that did not opt in does not install")
}

func TestOverviewPipeline_ReopenIfInstalled(t *testing.T) {
	t.Parallel()

	var opens atomic.Int32
	pipe := newOverviewPipeline(overviewPipelineConfig{
		openPlugins: func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
			opens.Add(1)
			return nil, func() {}, nil
		},
	})

	var oldRan atomic.Bool
	oldCleanup := func() { oldRan.Store(true) }
	_, cleanup, err := pipe.reopenIfInstalled(context.Background(), nil, oldCleanup, false)
	require.NoError(t, err)
	assert.Equal(t, int32(0), opens.Load())
	assert.False(t, oldRan.Load())
	require.NotNil(t, cleanup)
	cleanup()
	assert.True(t, oldRan.Load())

	oldRan.Store(false)
	_, _, err = pipe.reopenIfInstalled(context.Background(), nil, oldCleanup, true)
	require.NoError(t, err)
	assert.True(t, oldRan.Load(), "the previous clients are closed before the reopen")
	assert.Equal(t, int32(1), opens.Load())

	boom := errors.New("reopen failed")
	pipe.cfg.openPlugins = func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
		return nil, nil, boom
	}
	_, _, err = pipe.reopenIfInstalled(context.Background(), nil, func() {}, true)
	require.ErrorIs(t, err, boom)
}

// licensedPreviewClient prices every resource with an included license.
type licensedPreviewClient struct{ skuPreviewClient }

func (c *licensedPreviewClient) GetProjectedCost(
	ctx context.Context, in *proto.GetProjectedCostRequest, opts ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	out, err := c.skuPreviewClient.GetProjectedCost(ctx, in, opts...)
	for _, result := range out.Results {
		result.License = &proto.IncludedLicense{Publisher: "Vendor", Product: "Database", Edition: "Pro"}
	}
	return out, err
}

type entitlementConn struct{ grpc.ClientConnInterface }

func (entitlementConn) Invoke(_ context.Context, _ string, _, out any, _ ...grpc.CallOption) error {
	units := 4.0
	out.(*pbc.GetLicenseEntitlementsResponse).Entitlements = []*pbc.LicenseEntitlement{{
		Publisher: "Vendor", Product: "Database", Edition: "Pro", AgreementId: "one",
		Metric: pbc.LicenseMetric_LICENSE_METRIC_CORE, Available: &units,
	}}
	return nil
}

// TestOverviewPipeline_RunPricedPreviewAddsPlannedCreates verifies the TUI
// preview returns the resources only the plan holds, priced, filtered, and
// completed as the web preview adds them.
func TestOverviewPipeline_RunPricedPreviewAddsPlannedCreates(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	config.SetResolvedProjectDir("")
	t.Cleanup(config.ResetGlobalConfigForTest)
	config.SetGlobalConfig(&config.Config{Cost: config.CostConfig{
		Budgets: &config.BudgetsConfig{Global: &config.ScopedBudget{Amount: 100, Currency: "USD"}},
	}})
	const prefix = "urn:pulumi:dev::app::"
	const web, extra = prefix + "aws:ec2/instance:Instance::web", prefix + "aws:ec2/instance:Instance::extra"
	const bucket = prefix + "aws:s3/bucket:Bucket::logs"
	create := func(urn, typ string) string {
		return `{"op":"create","urn":"` + urn + `","newState":{"urn":"` + urn + `","type":"` + typ +
			`","custom":true,"inputs":{"instanceType":"m5.large"}}}`
	}
	planPath := filepath.Join(t.TempDir(), "plan.json")
	require.NoError(t, os.WriteFile(planPath, []byte(`{"steps":[`+
		create(extra, "aws:ec2/instance:Instance")+`,`+create(bucket, "aws:s3/bucket:Bucket")+`]}`), 0o600))
	conn := &mandatoryFailConn{}
	clients := []*pluginhost.Client{
		{Name: "pricing", API: &licensedPreviewClient{}}, policyClient(conn),
		{
			Name: "licenses", API: &noPriceAPI{}, Conn: entitlementConn{},
			Metadata: &proto.PluginMetadata{Capabilities: []string{pluginhost.CapabilityLicenseEntitlements}},
		},
	}
	store, err := loadDismissalStore()
	require.NoError(t, err)
	require.NoError(t, store.Set(&config.DismissalRecord{
		RecommendationID: "rec-1", Status: config.StatusDismissed, Reason: "other", DismissedAt: time.Now(),
		LastKnown: &config.LastKnownRecommendation{ResourceID: extra, Description: "Rightsize"},
	}))
	require.NoError(t, store.Save())
	ctx := t.Context()
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params: overviewParams{
			pulumiJSON: planPath, cfg: &config.Config{}, filter: []string{"type=aws:ec2/instance:Instance"},
		},
		audit: newAuditContext(ctx, "overview", nil),
		loader: func(context.Context, *OverviewPipeline) (*OverviewPipelineData, error) {
			return &OverviewPipelineData{
				Rows: []engine.OverviewRow{{
					URN: web, Type: "aws:ec2/instance:Instance", Status: engine.StatusActive,
					Properties: map[string]any{"instanceType": "t3.micro"},
				}},
				StackName: "dev", ProjectDir: t.TempDir(), IsStateOnly: true,
			}, nil
		},
		openPlugins: func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
			return clients, func() {}, nil
		},
		newEngine: func(context.Context, *cobra.Command, []*pluginhost.Client) (*engine.Engine, func()) {
			return engine.New(clients, nil), func() {}
		},
		enrichRows: passThroughEnrichment,
	})
	pipe.cfg.wantBudget, pipe.cfg.budgetLive, pipe.cfg.budgetFallback = true, true, true
	events := &pipelineEvents{}
	events.attach(pipe)
	require.NoError(t, pipe.Run(ctx))

	sent := len(events.budgets)
	msg, rows := pipe.RunPricedPreview(ctx, closedChannel())

	require.Len(t, msg.AddedRows, 1, "the launch filter drops the bucket")
	assert.Equal(t, extra, msg.AddedRows[0].URN)
	assert.Equal(t, engine.StatusCreating, msg.AddedRows[0].Status)
	require.NotNil(t, msg.AddedRows[0].ProjectedCost)
	assert.InDelta(t, 40, msg.AddedRows[0].ProjectedCost.MonthlyCost, 0.001)
	assert.NotEmpty(t, msg.AddedRows[0].AvailableLicenses)
	_, dismissed := engine.CountRecsActiveAndDismissed(msg.AddedRows[0].Recommendations)
	assert.Equal(t, 1, dismissed)
	require.Len(t, rows, 2)
	require.Len(t, events.budgets, sent+1)
	assert.InDelta(t, 40, events.budgets[sent].Budgets[0].GetStatus().GetCurrentSpend(), 0.001)

	policies := overviewPoliciesMsg(ctx, pipe, rows, true).Policies
	require.NotNil(t, policies)
	assert.Contains(t, policies.ByURN, extra, "a new resource is checked before it is deployed")
}
