package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/pluginhost"
	pulumidetect "github.com/rshade/finfocus/internal/pulumi"
	"github.com/rshade/finfocus/internal/resourcetype"
	"github.com/rshade/finfocus/internal/stackload"
	"github.com/rshade/finfocus/internal/tui"
)

// Pipeline phase numbers emitted via [OverviewPipeline.OnPhase]. They are
// 1-based so they line up with the phase checklist shown to users (the TUI
// adapter subtracts 1 for its 0-based phase indices, and the web SSE contract
// uses 1..7 directly).
const (
	// OverviewPhaseLoadStackState loads the Pulumi stack state (export or file).
	OverviewPhaseLoadStackState = 1
	// OverviewPhaseDetectChanges runs lightweight change detection.
	OverviewPhaseDetectChanges = 2
	// OverviewPhaseRunPreview runs pulumi preview, reads a supplied plan, or
	// reports that the run stays on current state.
	OverviewPhaseRunPreview = 3
	// OverviewPhaseMergeResources merges state and plan into overview rows.
	OverviewPhaseMergeResources = 4
	// OverviewPhaseStartPlugins opens the cost plugin clients.
	OverviewPhaseStartPlugins = 5
	// OverviewPhasePrepareEngine constructs the cost engine.
	OverviewPhasePrepareEngine = 6
	// OverviewPhaseEnrichResources enriches each row with cost data.
	OverviewPhaseEnrichResources = 7
)

// Phase names emitted with the phase events. They are the exact strings the
// TUI loading checklist has always shown.
const (
	overviewPhaseLoadStackStateName  = "Loading stack state..."
	overviewPhaseDetectChangesName   = "Detecting changes..."
	overviewPhaseSkipDetectionName   = "Skipping change detection (--state-only)..."
	overviewPhaseRunPreviewName      = "Running pulumi preview..."
	overviewPhaseReadPlanName        = "Reading plan..."
	overviewPhasePlanLoadedName      = "Plan already loaded..."
	overviewPhaseSkipPreviewName     = "Skipping preview (current state only)..."
	overviewPhasePreviewFailedName   = "Preview unavailable; showing current state"
	overviewPhaseMergeResourcesName  = "Merging resources..."
	overviewPhaseStartPluginsName    = "Starting cost plugins..."
	overviewPhasePrepareEngineName   = "Preparing cost engine..."
	overviewPhaseEnrichResourcesName = "Enriching resources..."
)

// PhaseError wraps an error with the pipeline phase at which it occurred, so
// [OverviewPipeline.OnError] can report the failing phase even when the
// failure surfaces several calls below the phase boundary.
type PhaseError struct {
	Phase int
	Err   error
}

// Error returns the wrapped error's message.
func (e *PhaseError) Error() string { return e.Err.Error() }

// Unwrap exposes the wrapped error for [errors.Is] and [errors.As].
func (e *PhaseError) Unwrap() error { return e.Err }

// OverviewPipelineData is the output of the loading phases (1-3): the merged,
// filtered rows plus the stack metadata later phases and renderers need.
type OverviewPipelineData struct {
	Snapshot           *stackload.Snapshot
	TerraformResources []engine.ResourceDescriptor
	// ParsedResources is a parser project's input. It is non-nil, though maybe
	// empty, only for one.
	ParsedResources []engine.ResourceDescriptor
	Rows            []engine.OverviewRow
	PlanSteps       []engine.PlanStep
	StackName       string
	ProjectDir      string
	IsStateOnly     bool
	HasChanges      bool
	ChangeCount     int
	DetectErrMsg    string
	SourceWarning   string
}

// OverviewPipelineResult is the final pipeline state delivered via
// [OverviewPipeline.OnReady] and [OverviewPipeline.Result]. Rows are the
// enriched, cluster-expanded rows; the dismissal delta and per-row deltas are
// applied per the pipeline's mode (see overviewPipelineConfig).
type OverviewPipelineResult struct {
	Snapshot           *stackload.Snapshot
	TerraformResources []engine.ResourceDescriptor
	ParsedResources    []engine.ResourceDescriptor
	Rows               []engine.OverviewRow
	Engine             *engine.Engine
	Clients            []*pluginhost.Client
	StackName          string
	ProjectDir         string
	HasChanges         bool
	ChangeCount        int
	IsStateOnly        bool
	ResourceCount      int
	ExpansionNotes     []string
	Budget             *engine.BudgetResult
	BudgetErr          error
	RowsEnriched       int
}

// inputResources returns the resources of a run over a Terraform root or a
// parser project, and whether the run is one. Terraform input also has a
// Snapshot, which adapts its plan to overview rows and is no Pulumi stack.
func (r OverviewPipelineResult) inputResources() ([]engine.ResourceDescriptor, bool) {
	if r.ParsedResources != nil {
		return r.ParsedResources, true
	}
	return r.TerraformResources, r.TerraformResources != nil
}

// deployedInput copies the resources of input that exist before its plan is
// applied, with the properties they have then.
func deployedInput(input []engine.ResourceDescriptor) []engine.ResourceDescriptor {
	var deployed []engine.ResourceDescriptor
	for _, resource := range cloneWebResources(input) {
		if resource.Operation == engine.DiffOperationCreate {
			continue
		}
		if resource.OldProperties != nil {
			resource.Properties = deepCopyProperties(resource.OldProperties)
		}
		deployed = append(deployed, resource)
	}
	return deployed
}

// OverviewPipelineLoader performs the data-loading phases (1-3) and reports
// each phase through p.emitPhase. Three loaders cover the three frontends:
// [tuiOverviewLoader] (state-first with change detection and on-demand
// preview), [plainOverviewLoader] (the non-interactive CLI path with its
// preview prompt), and [autoDetectOverviewLoader] (the --web path).
type OverviewPipelineLoader func(ctx context.Context, p *OverviewPipeline) (*OverviewPipelineData, error)

// overviewPipelineConfig parameterizes a pipeline run. The zero-value
// behavior (nil seams) is the production wiring; the function seams exist so
// tests can drive the pipeline deterministically.
type overviewPipelineConfig struct {
	parser    *costProjectedParams
	cmd       *cobra.Command
	params    overviewParams
	dateRange engine.DateRange
	audit     *auditContext
	loader    OverviewPipelineLoader
	// passphrases receives passphrases for encrypted stacks. Nil disables the
	// passphrase check entirely (the plain CLI path expects
	// PULUMI_CONFIG_PASSPHRASE in the environment).
	passphrases <-chan string
	// retryPassphrase and transientPassphrase restrict web unlock secrets to a loading call.
	retryPassphrase     bool
	transientPassphrase bool
	// wantBudget fetches budgets after enrichment.
	wantBudget bool
	// budgetLive launches the plugin budget fetch concurrently with
	// enrichment (TUI and web); false fetches synchronously after expansion
	// (plain path).
	budgetLive bool
	// budgetFallback evaluates config-based budgets when plugins return none
	// (TUI and web); the plain path reports plugin budgets only.
	budgetFallback bool
	// dismissalRows applies the dismissal delta to the pipeline's own row
	// slice after enrichment (plain and web final rows). The TUI receives the
	// delta on the per-row events instead, so it leaves this false to keep
	// the expansion replacement semantics unchanged.
	dismissalRows bool
	// stores supplies the process-wide cache and history. Nil keeps the
	// single-run behavior: the pipeline opens and closes history per call.
	stores *sharedStores
	// billedDays keeps the billed days that Run fetches. Nil keeps none.
	billedDays *billedDaySaver
	// skipIdentityRecording keeps the run from recording the resource identities
	// it loads in the resource history. The history can still be read.
	skipIdentityRecording bool

	openPlugins func(ctx context.Context, adapter string, audit *auditContext) ([]*pluginhost.Client, func(), error)
	// autoInstall, when non-nil, replaces the flag, environment, and config.
	autoInstall *bool
	// installPublicPlugins opts this run into public pricing plugin
	// auto-install. Overview and the web dashboard set it. A pipeline reused
	// by anomalies, compare, or push leaves it false, so those commands
	// neither install nor reject a bad FINFOCUS_AUTO_INSTALL.
	installPublicPlugins bool
	// installPublic, when non-nil, replaces the production public-plugin installer.
	installPublic  publicInstaller
	newEngine      func(ctx context.Context, cmd *cobra.Command, clients []*pluginhost.Client) (*engine.Engine, func())
	enrichRows     func(ctx context.Context, rows []engine.OverviewRow, eng *engine.Engine, dateRange engine.DateRange, progressChan chan<- engine.OverviewRowUpdate) []engine.OverviewRow
	expandClusters func(ctx context.Context, rows []engine.OverviewRow, clients []*pluginhost.Client, pricer engine.ResourcePricer, cfg *config.Config) ([]engine.OverviewRow, []string)
}

// OverviewPipeline is the event-driven overview orchestration shared by the
// TUI, the plain CLI, and the web UI (research Decision 2). It runs the seven
// overview phases — load stack state, detect changes, run preview, merge
// resources, start plugins, prepare the engine, enrich resources (with cluster
// expansion and budget fetch) — and reports every step through the callback
// fields below. Plugin processes start before stack loading so startup
// overlaps that work, unless public-plugin auto-install is on for a Pulumi or
// Terraform project. That open waits until the plan's providers are known. A
// parser project still opens first, then reopens when a public plugin was
// installed. Phase events stay in order: phase 5 is reported when the open is
// joined.
// All callbacks are optional; nil callbacks are skipped. Callbacks run on the
// goroutine that called [OverviewPipeline.Run] and must not block.
type OverviewPipeline struct {
	// OnPhase fires when a phase starts: phase is 1-based (1..7), name is the
	// user-facing phase label.
	OnPhase func(phase int, name string)
	// OnGraph fires just before OnDataReady with the snapshot's dependency
	// graph, and again after an on-demand preview replaces the snapshot; a run
	// with no snapshot (Terraform) delivers the zero graph.
	OnGraph func(graph engine.DependencyGraph)
	// OnDataReady fires once the engine exists: rows are a copy of the
	// merged, pre-enrichment rows.
	OnDataReady func(rows []engine.OverviewRow, totalCount int, stackName string)
	// OnStateOnly fires after OnDataReady when the run is state-only; it
	// carries the short change-detection error message ("" when none).
	OnStateOnly func(detectErrMsg string)
	// OnSourceWarning reports an incomplete preview-only inventory before rows
	// are displayed. When unset, the warning is written to the command's stderr.
	OnSourceWarning func(message string)
	// OnRow fires per enriched row with the dismissal delta and the
	// pre-computed cost delta applied.
	OnRow func(index int, row engine.OverviewRow)
	// OnProgress fires every progressReportInterval rows and on the last row.
	OnProgress func(loaded, total int)
	// OnAllRowsLoaded fires once enrichment completes (not on cancellation).
	OnAllRowsLoaded func()
	// OnExpansion fires when cluster expansion changed the row set or left a
	// note (such as why live expansion was skipped); rows
	// replaces the full row list.
	OnExpansion func(rows []engine.OverviewRow, notes []string)
	// OnBudget fires once the budget fetch resolves (plugin budgets, or the
	// config fallback when enabled).
	OnBudget func(result *engine.BudgetResult, err error)
	// OnError fires once for a fatal phase failure with the 1-based phase
	// number; Run returns the same error.
	OnError func(phase int, err error)
	// OnReady fires last on success with the final pipeline state.
	OnReady func(result OverviewPipelineResult)
	// OnPassphraseRequired fires when the stack is passphrase-encrypted and
	// no passphrase is available; Run blocks until one arrives on the
	// configured passphrases channel (or the context is cancelled).
	OnPassphraseRequired func()
	// OnPreviewReady fires from RunPreview with the on-demand preview result
	// (the TUI's OverviewChangesReadyMsg payload).
	OnPreviewReady func(msg tui.OverviewChangesReadyMsg)
	// ConfirmEnrichment, when set, runs after plugins open (phase 5) and
	// before the engine is created (phase 6): the plain CLI's pre-flight
	// confirmation. proceed=false stops the pipeline without error.
	ConfirmEnrichment func(ctx context.Context, data OverviewPipelineData, clientCount int) (proceed bool, err error)

	cfg overviewPipelineConfig

	mu              sync.Mutex
	passphrase      *string
	passphraseStack string
	lastPhase       int
	cleanup         func()
	budgetDone      <-chan struct{}
	result          OverviewPipelineResult
	expansionNotes  []string
	rowsEnriched    int
	// fallbackBudget is set when the last budget event came from the config
	// fallback, so it must follow the row set when rows are added later.
	fallbackBudget bool
}

// newOverviewPipeline builds a pipeline. cfg.loader defaults to
// [tuiOverviewLoader] when nil.
func newOverviewPipeline(cfg overviewPipelineConfig) *OverviewPipeline {
	if cfg.loader == nil {
		cfg.loader = tuiOverviewLoader
	}
	return &OverviewPipeline{cfg: cfg}
}

// Passphrase returns the passphrase resolved before the loading phases, or
// nil when none was needed. Loaders thread it to Pulumi subprocess calls.
func (p *OverviewPipeline) Passphrase() *string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.passphrase
}

// Cleanup returns the combined plugin/cache cleanup, or nil when the run
// stopped before plugins opened. It is safe to call after Run returns.
func (p *OverviewPipeline) Cleanup() func() {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cleanup
}

// Result returns the final pipeline state captured when OnReady fired.
func (p *OverviewPipeline) Result() OverviewPipelineResult {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.result
}

// Engine returns the shared engine once phase 5 has constructed it, or nil
// before that point. It is available when OnDataReady fires and safe to read
// from HTTP handler goroutines while the pipeline is still enriching rows.
func (p *OverviewPipeline) Engine() *engine.Engine {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.result.Engine
}

// emitPhase reports a phase start and records it so failures can be
// attributed to the phase in flight.
func (p *OverviewPipeline) emitPhase(phase int, name string) {
	p.mu.Lock()
	p.lastPhase = phase
	p.mu.Unlock()
	if p.OnPhase != nil {
		p.OnPhase(phase, name)
	}
}

// emitError reports a fatal failure: the phase comes from a [PhaseError] when
// err carries one, otherwise from the last phase emitted.
func (p *OverviewPipeline) emitError(err error) {
	p.mu.Lock()
	phase := p.lastPhase
	p.mu.Unlock()
	if phaseErr, ok := errors.AsType[*PhaseError](err); ok {
		phase = phaseErr.Phase
	}
	if p.OnError != nil {
		p.OnError(phase, err)
	}
}

// Run executes the pipeline to completion (or the first fatal error),
// emitting events through the configured callbacks. Fatal errors are reported
// via OnError and returned; recoverable per-row failures surface on the rows
// themselves, as engine.EnrichOverviewRows records them.
//
// Plugin opening starts immediately and overlaps passphrase resolution and
// stack loading, except when public-plugin auto-install is on and the input
// is not a parser project. Then the open waits until the load succeeds. The
// two sides do not share writes. A plugin failure cancels the load, and a
// load failure cancels plugin startup when an open is already in flight.
// Clients are released before Run returns unless both succeeded.
//
// With a billed-day saver, the billed days it fetched are written last, after
// OnReady has shown the result.
func (p *OverviewPipeline) Run(ctx context.Context) error {
	if p.cfg.billedDays == nil {
		return p.run(ctx)
	}
	recording, fetches := collectActualFetches(ctx)
	if err := p.run(recording); err != nil {
		return err
	}
	// The run is complete, so closing the view now must not lose its days.
	p.cfg.billedDays.save(context.WithoutCancel(ctx), fetches)
	return nil
}

func (p *OverviewPipeline) run(ctx context.Context) error {
	// runCtx cancels only the load. Plugin processes keep a child of ctx so
	// joining the load cannot kill them; see startPluginOpen.
	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()

	enabled := false
	if p.cfg.installPublicPlugins || p.cfg.autoInstall != nil {
		var resolveErr error
		enabled, resolveErr = p.autoInstallOn()
		if resolveErr != nil {
			return toValidationError(ctx, resolveErr)
		}
	}
	// Providers are unknown until the plan loads. A parser project still needs
	// the plugins that are already installed in order to parse.
	delayOpen := enabled && p.cfg.parser == nil

	var opened *pluginOpen
	if !delayOpen {
		opened = p.startPluginOpen(ctx, cancelRun)
	}

	if target := p.cfg.parser; target != nil {
		p.emitPhase(OverviewPhaseLoadStackState, "Loading parser input...")
		return p.finishLoaded(
			ctx,
			opened,
			&OverviewPipelineData{StackName: filepath.Base(target.inputPath), ProjectDir: target.inputPath},
			enabled,
		)
	}
	pw, passphraseErr := p.resolvePassphrase(runCtx)
	if passphraseErr != nil {
		if delayOpen {
			return p.failLoad(passphraseErr, OverviewPhaseLoadStackState)
		}
		return p.finishEarly(opened, passphraseErr, OverviewPhaseLoadStackState)
	}
	p.mu.Lock()
	p.passphrase = pw
	p.mu.Unlock()

	data, loadErr := p.loadWithPassphraseRetry(runCtx)
	if p.cfg.transientPassphrase {
		p.clearPassphrase()
	}
	if loadErr != nil {
		if delayOpen {
			return p.failLoad(loadErr, 0)
		}
		return p.finishEarly(opened, loadErr, 0)
	}
	if delayOpen {
		if _, installErr := p.installPlanProviders(ctx, p.planProviders(data)); installErr != nil {
			return installErr
		}
		opened = p.startPluginOpen(ctx, cancelRun)
	}
	return p.finishLoaded(ctx, opened, data, enabled)
}

// finishLoaded joins a successful stack load with plugin startup and runs
// engine preparation, enrichment, and the ready event.
func (p *OverviewPipeline) finishLoaded(
	ctx context.Context, opened *pluginOpen, data *OverviewPipelineData, autoInstall bool,
) error {
	clients, pluginCleanup, pluginErr := opened.wait()
	if pluginErr != nil {
		pluginCleanup()
		p.emitError(&PhaseError{Phase: OverviewPhaseStartPlugins, Err: pluginErr})
		return pluginErr
	}
	clients, pluginCleanup, parserErr := p.loadParserAndInstall(ctx, data, clients, pluginCleanup, autoInstall)
	if parserErr != nil {
		return parserErr
	}

	// Capture the stack identity early so RunPreview works while enrichment
	// is still in flight (the TUI 'p' key is live as soon as OnStateOnly fires).
	p.mu.Lock()
	p.result.StackName = data.StackName
	p.result.ProjectDir = data.ProjectDir
	p.result.Snapshot = data.Snapshot
	p.result.TerraformResources = data.TerraformResources
	p.result.ParsedResources = data.ParsedResources
	p.mu.Unlock()

	clients, eng, proceed, startErr := p.startEngine(ctx, data, clients, pluginCleanup)
	if startErr != nil {
		return startErr
	}
	if !proceed {
		return nil
	}

	var budgetChan <-chan budgetFetchResult
	if p.cfg.wantBudget && p.cfg.budgetLive {
		var budgetDone <-chan struct{}
		budgetChan, budgetDone = launchBudgetFetch(ctx, eng)
		p.budgetDone = budgetDone
		// Join this run's fetch before Run returns. Plugin cleanup runs after
		// that, and the result buffer lets the producer exit without a receiver.
		defer func() { <-budgetDone }()
	}

	p.emitPhase(OverviewPhaseEnrichResources, overviewPhaseEnrichResourcesName)
	rows, priceErr := p.priceRows(ctx, data.Rows, clients, eng, p.cfg.dateRange, true)
	if priceErr != nil {
		p.emitError(priceErr)
		return priceErr
	}

	var budget *engine.BudgetResult
	var budgetErr error
	if p.cfg.wantBudget {
		budget, budgetErr = p.deliverBudget(ctx, eng, budgetChan, rows)
	}
	if err := ctx.Err(); err != nil {
		p.emitError(err)
		return err
	}

	p.mu.Lock()
	p.result = OverviewPipelineResult{
		Snapshot:           p.result.Snapshot,
		TerraformResources: data.TerraformResources,
		ParsedResources:    data.ParsedResources,
		Rows:               rows,
		Engine:             eng,
		Clients:            clients,
		StackName:          data.StackName,
		ProjectDir:         data.ProjectDir,
		HasChanges:         data.HasChanges,
		ChangeCount:        data.ChangeCount,
		IsStateOnly:        data.IsStateOnly,
		ResourceCount:      len(data.Rows),
		ExpansionNotes:     p.expansionNotes,
		Budget:             budget,
		BudgetErr:          budgetErr,
		RowsEnriched:       p.rowsEnriched,
	}
	result := p.result
	p.mu.Unlock()
	if p.OnReady != nil {
		p.OnReady(result)
	}
	return nil
}

// pluginOpen is an in-flight openPlugins call overlapped with stack loading.
// Its context is a child of the caller's context and is canceled only when
// startup fails or the owner releases the clients. Canceling it at the end of
// a successful wait would kill plugin processes before enrichment.
type pluginOpen struct {
	cancel context.CancelFunc
	done   chan pluginOpenResult
}

type pluginOpenResult struct {
	clients []*pluginhost.Client
	cleanup func()
	err     error
}

// startPluginOpen launches plugins immediately. A startup error cancels
// cancelLoad so passphrase resolution and stack loading unblock.
func (p *OverviewPipeline) startPluginOpen(parent context.Context, cancelLoad context.CancelFunc) *pluginOpen {
	pluginCtx, cancel := context.WithCancel(parent)
	op := &pluginOpen{cancel: cancel, done: make(chan pluginOpenResult, 1)}
	go func() {
		clients, cleanup, err := p.openPlugins(pluginCtx)
		if err != nil {
			cancelLoad()
		}
		op.done <- pluginOpenResult{clients: clients, cleanup: cleanup, err: err}
	}()
	return op
}

// stop cancels startup, waits for it, and releases any clients that opened.
func (op *pluginOpen) stop() error {
	op.cancel()
	res := <-op.done
	if res.cleanup != nil {
		res.cleanup()
	}
	return res.err
}

// wait returns the opened clients. cleanup closes them and then cancels the
// launch context, so a successful open stays alive until the pipeline owner
// releases it.
func (op *pluginOpen) wait() ([]*pluginhost.Client, func(), error) {
	res := <-op.done
	cleanup := func() {
		if res.cleanup != nil {
			res.cleanup()
		}
		op.cancel()
	}
	return res.clients, cleanup, res.err
}

// loadParserAndInstall parses a parser project, then installs any missing
// public pricing plugin and reopens clients when that install changed the set.
// A non-parser run returns the clients it was given.
func (p *OverviewPipeline) loadParserAndInstall(
	ctx context.Context,
	data *OverviewPipelineData,
	clients []*pluginhost.Client,
	pluginCleanup func(),
	autoInstall bool,
) ([]*pluginhost.Client, func(), error) {
	target := p.cfg.parser
	if target == nil {
		return clients, pluginCleanup, nil
	}
	rows, resources, err := p.loadParserRows(ctx, *target, clients)
	if err != nil {
		if pluginCleanup != nil {
			pluginCleanup()
		}
		p.emitError(&PhaseError{Phase: OverviewPhaseLoadStackState, Err: err})
		return nil, nil, err
	}
	data.Rows, data.ParsedResources = rows, resources
	if !autoInstall {
		return clients, pluginCleanup, nil
	}
	installed, installErr := p.installPlanProviders(ctx, p.planProviders(data))
	if installErr != nil {
		if pluginCleanup != nil {
			pluginCleanup()
		}
		return nil, nil, installErr
	}
	clients, pluginCleanup, reopenErr := p.reopenIfInstalled(ctx, clients, pluginCleanup, installed)
	if reopenErr != nil {
		if pluginCleanup != nil {
			pluginCleanup()
		}
		p.emitError(&PhaseError{Phase: OverviewPhaseStartPlugins, Err: reopenErr})
		return nil, nil, reopenErr
	}
	return clients, pluginCleanup, nil
}

// failLoad reports a load failure when plugin startup has not begun.
func (p *OverviewPipeline) failLoad(primary error, fallbackPhase int) error {
	if fallbackPhase != 0 {
		if _, ok := errors.AsType[*PhaseError](primary); !ok {
			p.emitError(&PhaseError{Phase: fallbackPhase, Err: primary})
			return primary
		}
	}
	p.emitError(primary)
	return primary
}

// autoInstallOn reports the resolved public-plugin switch.
func (p *OverviewPipeline) autoInstallOn() (bool, error) {
	if p.cfg.autoInstall != nil {
		return *p.cfg.autoInstall, nil
	}
	return autoInstallEnabled(p.cfg.cmd)
}

// installPlanProviders installs missing public pricing plugins for providers.
func (p *OverviewPipeline) installPlanProviders(ctx context.Context, providers []string) (bool, error) {
	if p.cfg.installPublic != nil {
		return p.cfg.installPublic(ctx, p.cfg.params.adapter, providers)
	}
	return installPublicPricingPlugins(ctx, p.cfg.cmd, p.cfg.params.adapter, providers)
}

// planProviders collects provider names from the loaded plan.
func (p *OverviewPipeline) planProviders(data *OverviewPipelineData) []string {
	if data == nil {
		return nil
	}
	providers := providersFromRows(data.Rows)
	providers = append(providers, providersFromDescriptors(data.TerraformResources)...)
	providers = append(providers, providersFromDescriptors(data.ParsedResources)...)
	return providers
}

// reopenIfInstalled closes the current clients and opens plugins again after
// a public pricing plugin was installed.
func (p *OverviewPipeline) reopenIfInstalled(
	ctx context.Context,
	clients []*pluginhost.Client,
	cleanup func(),
	installed bool,
) ([]*pluginhost.Client, func(), error) {
	if !installed {
		return clients, cleanup, nil
	}
	if cleanup != nil {
		cleanup()
	}
	return p.openPlugins(ctx)
}

// finishEarly stops plugin startup and reports the originating failure.
// fallbackPhase labels a plain error (passphrase resolution). A load error
// already carries its phase. A real plugin error replaces a cancellation it
// caused.
func (p *OverviewPipeline) finishEarly(op *pluginOpen, primary error, fallbackPhase int) error {
	pluginErr := op.stop()
	if pluginOpenIsCause(primary, pluginErr) {
		p.emitError(&PhaseError{Phase: OverviewPhaseStartPlugins, Err: pluginErr})
		return pluginErr
	}
	if fallbackPhase != 0 {
		if _, ok := errors.AsType[*PhaseError](primary); !ok {
			p.emitError(&PhaseError{Phase: fallbackPhase, Err: primary})
			return primary
		}
	}
	p.emitError(primary)
	return primary
}

// pluginOpenIsCause is true when plugin startup failed on its own and the
// load side only observed that cancellation.
func pluginOpenIsCause(primary, pluginErr error) bool {
	if pluginErr == nil || errors.Is(pluginErr, context.Canceled) {
		return false
	}
	return primary == nil || errors.Is(primary, context.Canceled)
}

// startEngine runs phases 4-5: the optional pre-flight confirmation, engine
// construction, and the data-ready/state-only events. clients were opened
// concurrently with stack loading. proceed is false when the confirmation
// declined; the pipeline then stops quietly (no error, no ready event).
func (p *OverviewPipeline) startEngine(
	ctx context.Context, data *OverviewPipelineData,
	clients []*pluginhost.Client, pluginCleanup func(),
) ([]*pluginhost.Client, *engine.Engine, bool, error) {
	p.emitPhase(OverviewPhaseStartPlugins, overviewPhaseStartPluginsName)
	if pluginCleanup == nil {
		pluginCleanup = func() {}
	}

	if p.ConfirmEnrichment != nil {
		proceed, confirmErr := p.ConfirmEnrichment(ctx, *data, len(clients))
		if confirmErr != nil {
			pluginCleanup()
			p.emitError(&PhaseError{Phase: OverviewPhaseStartPlugins, Err: confirmErr})
			return nil, nil, false, confirmErr
		}
		if !proceed {
			pluginCleanup()
			return nil, nil, false, nil
		}
	}

	p.emitPhase(OverviewPhasePrepareEngine, overviewPhasePrepareEngineName)
	data.Rows = resolveOverviewRows(ctx, clients, data.Rows, overviewUsesTerraform(p.cfg.params))
	eng, cacheCleanup := p.newEngine(ctx, clients)
	if err := applyProjectionSettings(p.cfg.cmd, eng, usageProfileSource(p.cfg.params.cfg)); err != nil {
		cacheCleanup()
		pluginCleanup()
		p.emitError(&PhaseError{Phase: OverviewPhasePrepareEngine, Err: err})
		return nil, nil, false, err
	}
	p.mu.Lock()
	p.result.Engine = eng
	p.cleanup = func() { cacheCleanup(); pluginCleanup() }
	p.mu.Unlock()

	if data.SourceWarning != "" {
		if p.OnSourceWarning != nil {
			p.OnSourceWarning(data.SourceWarning)
		} else if p.cfg.cmd != nil {
			fmt.Fprintln(p.cfg.cmd.ErrOrStderr(), "Warning: "+data.SourceWarning)
		}
	}
	if p.OnGraph != nil {
		var graph engine.DependencyGraph
		if data.Snapshot != nil {
			graph = data.Snapshot.Graph()
		}
		p.OnGraph(graph)
	}
	if p.OnDataReady != nil {
		p.OnDataReady(slices.Clone(data.Rows), len(data.Rows), data.StackName)
	}
	if data.IsStateOnly && p.OnStateOnly != nil {
		p.OnStateOnly(data.DetectErrMsg)
	}
	return clients, eng, true, nil
}

// previewStack names the stack a live preview targets. An explicit --stack wins
// over the display name derived from a state file's name.
func (p *OverviewPipeline) previewStack(displayName string) string {
	if p.cfg.params.stack != "" {
		return p.cfg.params.stack
	}
	return displayName
}

// RunPricedPreview runs the on-demand pulumi preview for the TUI 'p' key and
// reports the result via OnPreviewReady. It waits for the pipeline to finish
// (done closes when Run returns), so the rows it prices are the final ones,
// then prices the rows the preview changes through applyPreviewToRows and the
// resources it adds through plannedCreates, the steps the web runs, and returns
// them as PricedRows and AddedRows. The fallback budget is
// evaluated again over the previewed rows, as the web preview does. A failed
// preview returns the empty message and the unchanged rows. The rows are the ones
// the model shows once it applies the message.
func (p *OverviewPipeline) RunPricedPreview(
	ctx context.Context, done <-chan struct{},
) (tui.OverviewChangesReadyMsg, []engine.OverviewRow) {
	select {
	case <-done:
	case <-ctx.Done():
		return tui.OverviewChangesReadyMsg{}, nil
	}
	msg, err := p.RunPreviewWithError(ctx)
	if err != nil {
		return msg, p.Result().Rows
	}
	result := p.Result()
	rows := slices.Clone(result.Rows)
	repriced := applyPreviewToRows(ctx, rows, result.Snapshot, result.Engine, p.cfg.dateRange)
	added, err := plannedCreates{
		snapshot: result.Snapshot, clients: result.Clients, engine: result.Engine,
		dateRange: p.cfg.dateRange, filter: p.cfg.params.filter,
		dismissals: loadDismissalRecordsForOverview(ctx),
	}.rowsAfter(ctx, rows)
	if err != nil {
		logging.FromContext(ctx).Warn().Ctx(ctx).Err(err).Str("component", "cli").
			Str("operation", "overview_preview_creates").Msg("planned resources were not added")
	}
	existing := len(rows)
	rows = append(rows, added...)
	if len(repriced)+len(added) > 0 && result.Engine != nil {
		result.Engine.LoadPreviewLicenses(ctx, rows, result.Rows)
	}
	for _, i := range repriced {
		msg.PricedRows = append(msg.PricedRows, rows[i])
	}
	msg.AddedRows = rows[existing:]
	p.RefreshFallbackBudget(ctx, rows)
	return msg, rows
}

// CheckPolicies asks the policy sources about rows, weighted by the prices they
// hold. It is separate from Run because a slow source must not hold up the
// costs, and because the other commands on this pipeline show no policies. A
// caller runs it once the costs are out. The result is nil without a source.
func (p *OverviewPipeline) CheckPolicies(
	ctx context.Context, rows []engine.OverviewRow,
) (*engine.OverviewPolicies, error) {
	result := p.Result()
	return result.Engine.CheckOverviewPolicies(ctx, rows, policySources(result.Clients))
}

// resolvePassphrase runs the encrypted-stack check when the pipeline accepts
// passphrases; without a channel it is a no-op (plain CLI semantics).
func (p *OverviewPipeline) resolvePassphrase(ctx context.Context) (*string, error) {
	if p.cfg.passphrases == nil {
		return nil, nil //nolint:nilnil // nil passphrase = check disabled, nil error = no failure.
	}
	return resolveOverviewPassphrase(ctx, p.cfg.params, p.cfg.passphrases, func(stack string) {
		p.mu.Lock()
		p.passphraseStack = stack
		p.mu.Unlock()
		if p.OnPassphraseRequired != nil {
			p.OnPassphraseRequired()
		}
	})
}

// PassphraseStack names the stack a passphrase prompt is for: the stack the
// encrypted-stack check resolved (which covers the workspace's selected stack
// when --stack is absent), else the --stack value.
func (p *OverviewPipeline) PassphraseStack() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.passphraseStack != "" {
		return p.passphraseStack
	}
	return p.cfg.params.stack
}

// openPlugins runs the configured (or production) plugin opener.
func (p *OverviewPipeline) openPlugins(ctx context.Context) ([]*pluginhost.Client, func(), error) {
	if p.cfg.openPlugins != nil {
		return p.cfg.openPlugins(ctx, p.cfg.params.adapter, p.cfg.audit)
	}
	return openPlugins(ctx, p.cfg.params.adapter, p.cfg.audit)
}

// openHistory returns the history store the pipeline records into and its
// cleanup. With injected stores it returns the shared handle with a no-op
// cleanup, even when that handle is nil, so a stack never opens the file a
// second time. Without them it opens and closes the file per call. A run that
// skips identity recording gets no store.
func (p *OverviewPipeline) openHistory(ctx context.Context, cfg *config.Config) (history.Store, func()) {
	if p.cfg.skipIdentityRecording {
		return nil, func() {}
	}
	if p.cfg.stores != nil {
		return p.cfg.stores.historyStore(), func() {}
	}
	return initHistoryFromConfig(ctx, cfg, config.GetResolvedProjectDir())
}

// newEngine runs the configured (or production) engine constructor.
func (p *OverviewPipeline) newEngine(ctx context.Context, clients []*pluginhost.Client) (*engine.Engine, func()) {
	if p.cfg.newEngine != nil {
		return p.cfg.newEngine(ctx, p.cfg.cmd, clients)
	}
	if p.cfg.stores != nil {
		return newEngineWithStores(ctx, clients, p.cfg.params.cfg, p.cfg.stores), func() {}
	}
	eng, _, cacheCleanup := newEngineWithCache(ctx, p.cfg.cmd, clients, nil)
	return eng, cacheCleanup
}

// priceRows runs phase 6's pricing: enrichment over dateRange, the optional
// dismissal pass, and cluster expansion. With notify set it also emits the
// row, progress, and expansion events; without it nothing is emitted and the
// pipeline's expansion notes are left alone.
func (p *OverviewPipeline) priceRows(
	ctx context.Context,
	rows []engine.OverviewRow,
	clients []*pluginhost.Client,
	eng *engine.Engine,
	dateRange engine.DateRange,
	notify bool,
) ([]engine.OverviewRow, error) {
	rows = p.enrich(ctx, rows, eng, dateRange, notify)
	if err := ctx.Err(); err != nil {
		return rows, err
	}
	if eng != nil && notify {
		eng.LoadLicenseAvailability(ctx, rows)
		if err := ctx.Err(); err != nil {
			return rows, err
		}
	}
	return p.expand(ctx, rows, clients, eng, notify), nil
}

// PriceDeployedRows prices the snapshot's deployed state over dateRange with
// the same steps Run uses for a state-only overview, emitting no events. The
// dashboard's push uses it so it publishes what `finfocus cost push` would.
func (p *OverviewPipeline) PriceDeployedRows(
	ctx context.Context,
	snapshot *stackload.Snapshot,
	clients []*pluginhost.Client,
	eng *engine.Engine,
	dateRange engine.DateRange,
) ([]engine.OverviewRow, error) {
	if snapshot == nil || !snapshot.StateStatus.Loaded {
		return nil, errors.New("deployed stack state is not loaded")
	}
	rows := resolveOverviewRows(ctx, clients, snapshot.DeployedRows(ctx), false)
	return p.priceRows(ctx, rows, clients, eng, dateRange, false)
}

// enrich prices rows over dateRange and applies the optional dismissal pass to
// the pipeline's own row slice. With notify set, each row event carries the
// dismissal delta and pre-computed cost delta, and progress events fire.
func (p *OverviewPipeline) enrich(
	ctx context.Context,
	rows []engine.OverviewRow,
	eng *engine.Engine,
	dateRange engine.DateRange,
	notify bool,
) []engine.OverviewRow {
	log := logging.FromContext(ctx)

	enrichFn := p.cfg.enrichRows
	if enrichFn == nil {
		enrichFn = engine.EnrichOverviewRows
	}
	if !notify {
		rows = enrichFn(ctx, rows, eng, dateRange, nil)
		if p.cfg.dismissalRows && ctx.Err() == nil {
			rows = applyDismissalDeltaToRows(ctx, rows)
		}
		return rows
	}

	dismissalRecords := loadDismissalRecordsForOverview(ctx)
	progressChan := make(chan engine.OverviewRowUpdate, len(rows))
	enrichedRows := make(chan []engine.OverviewRow, 1)
	// Enrichment runs in its own goroutine so subscribers (the TUI event
	// loop, an SSE stream) stay responsive while rows are priced.
	go func() {
		enrichedRows <- enrichFn(ctx, rows, eng, dateRange, progressChan)
	}()

	loadedCount := 0
	for update := range progressChan {
		if ctx.Err() != nil {
			continue
		}
		loadedCount++
		p.handleRowUpdate(ctx, update, dismissalRecords, loadedCount, len(rows))
	}
	// Closing the progress channel may precede the worker's return. Wait for
	// the enrichment call itself before accessing rows or releasing plugins.
	rows = <-enrichedRows

	select {
	case <-ctx.Done():
		return rows
	default:
		if p.OnAllRowsLoaded != nil {
			p.OnAllRowsLoaded()
		}
	}

	if p.cfg.dismissalRows {
		rows = applyDismissalDeltaToRows(ctx, rows)
	}

	log.Info().
		Ctx(ctx).
		Str("component", "cli").
		Str("operation", "overview_pipeline").
		Int("total_rows", len(rows)).
		Msg("enrichment complete")
	return rows
}

// handleRowUpdate processes one enriched row: the dismissal delta and the
// pre-computed cost delta go onto the emitted row so every frontend reads the
// same values as the CLI renderers, then the row and progress events fire.
func (p *OverviewPipeline) handleRowUpdate(
	ctx context.Context,
	update engine.OverviewRowUpdate,
	dismissalRecords map[string]*config.DismissalRecord,
	loadedCount, total int,
) {
	engine.ApplyDismissalDeltaToRow(&update.Row, dismissalRecords)
	if d, ok := engine.CalculateRowDelta(update.Row, time.Now().Day()); ok {
		val := d
		update.Row.ComputedDelta = &val
	}

	p.mu.Lock()
	p.rowsEnriched = loadedCount
	p.mu.Unlock()
	if p.OnRow != nil {
		p.OnRow(update.Index, update.Row)
	}

	if loadedCount%progressReportInterval != 0 && loadedCount != total {
		return
	}
	if p.OnProgress != nil {
		p.OnProgress(loadedCount, total)
	}
	percent := 0
	if total > 0 {
		percent = (loadedCount * 100) / total //nolint:mnd // Percentage calculation.
	}
	logging.FromContext(ctx).Debug().
		Ctx(ctx).
		Str("component", "cli").
		Str("operation", "overview_pipeline").
		Int("loaded", loadedCount).
		Int("total", total).
		Int("percent", percent).
		Msg("enrichment progress")
}

// expand runs cluster expansion after enrichment. With notify set and the
// row set changed or a note left, it records the notes and emits the
// expansion event. A note with unchanged rows explains why expansion was
// skipped.
func (p *OverviewPipeline) expand(
	ctx context.Context,
	rows []engine.OverviewRow,
	clients []*pluginhost.Client,
	pricer engine.ResourcePricer,
	notify bool,
) []engine.OverviewRow {
	expandFn := p.cfg.expandClusters
	if expandFn == nil {
		expandFn = expandOverviewClusters
	}
	expandedRows, notes := expandFn(ctx, rows, clients, pricer, p.cfg.params.cfg)
	if !overviewRowsExpanded(expandedRows) && len(notes) == 0 {
		return rows
	}
	if !notify {
		return expandedRows
	}
	p.mu.Lock()
	p.expansionNotes = notes
	p.mu.Unlock()
	if p.OnExpansion != nil {
		p.OnExpansion(expandedRows, notes)
	}
	return expandedRows
}

// deliverBudget resolves the budget fetch and emits the budget event. With a
// live channel the fetch was launched concurrently with enrichment; without
// one the fetch runs synchronously here (plain path). When the config
// fallback is enabled and plugins returned no budgets, config-based budgets
// are evaluated against the enriched total.
func (p *OverviewPipeline) deliverBudget(
	ctx context.Context,
	eng *engine.Engine,
	budgetChan <-chan budgetFetchResult,
	rows []engine.OverviewRow,
) (*engine.BudgetResult, error) {
	var br budgetFetchResult
	if budgetChan != nil {
		select {
		case <-ctx.Done():
			// The caller joins budgetDone before closing plugins. This return
			// only skips the budget event.
			return nil, ctx.Err()
		case br = <-budgetChan:
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	} else {
		result, err := eng.GetBudgets(ctx, nil)
		if err != nil {
			logging.FromContext(ctx).Warn().
				Ctx(ctx).
				Str("component", "cli").
				Str("operation", "overview_budget_fetch").
				Err(err).
				Msg("budget fetch failed (non-fatal)")
		}
		br = budgetFetchResult{result: result, err: err}
	}

	p.mu.Lock()
	p.fallbackBudget = false
	p.mu.Unlock()
	if p.cfg.budgetFallback && (br.result == nil || len(br.result.Budgets) == 0) {
		configResult := overviewConfigBudget(ctx, configuredBudgets(), rows, p.cfg.params.budgetScope)
		if configResult != nil {
			p.mu.Lock()
			p.fallbackBudget = true
			p.mu.Unlock()
			if p.OnBudget != nil {
				p.OnBudget(configResult, nil)
			}
			return configResult, nil
		}
	}
	if p.OnBudget != nil {
		p.OnBudget(br.result, br.err)
	}
	return br.result, br.err
}

// RefreshFallbackBudget re-evaluates the config-based budget against rows after
// the row set grew (an on-demand preview added plan-only creates). It does
// nothing when the budget came from plugins, whose figures do not depend on
// the rows.
func (p *OverviewPipeline) RefreshFallbackBudget(ctx context.Context, rows []engine.OverviewRow) {
	p.mu.Lock()
	fallback := p.fallbackBudget
	p.mu.Unlock()
	if !fallback || p.OnBudget == nil {
		return
	}
	if result := overviewConfigBudget(ctx, configuredBudgets(), rows, p.cfg.params.budgetScope); result != nil {
		p.OnBudget(result, nil)
	}
}

// configuredBudgets returns the merged config's budgets, or nil.
func configuredBudgets() *config.BudgetsConfig {
	if cfg := config.GetGlobalConfig(); cfg != nil {
		return cfg.Cost.Budgets
	}
	return nil
}

// overviewConfigBudget evaluates the configured budgets against the overview
// rows for display. With provider, tag, or type budgets it runs the scoped
// evaluation the budget exit path runs, so shown health matches the exit
// decision, and lists the scopes --budget-scope selects (every scope when
// empty). With only a global budget it evaluates that budget against the
// projected total. Returns nil when no budget is enabled.
func overviewConfigBudget(
	ctx context.Context,
	budgetsCfg *config.BudgetsConfig,
	rows []engine.OverviewRow,
	scope string,
) *engine.BudgetResult {
	scoped := scopedBudgetResult(ctx, budgetsCfg, overviewBudgetSpend(rows), BudgetFlagOverrides{})
	if scoped != nil {
		return engine.BuildScopedBudgetResult(ctx, scoped, NewBudgetScopeFilter(scope).Includes)
	}
	return engine.BuildConfigBudgetResult(ctx, budgetsCfg, sumOverviewProjectedCost(rows))
}

// tuiOverviewLoader is the state-first TUI loading flow: stack export (or
// explicit files), lightweight change detection, optional preview, merge, and
// filters.
func tuiOverviewLoader(ctx context.Context, p *OverviewPipeline) (*OverviewPipelineData, error) {
	// A supplied preview is already materialized; standalone plans need no state
	// export before displaying their rows.
	if p.cfg.params.pulumiJSON != "" && p.cfg.params.pulumiState == "" {
		return plainOverviewLoader(ctx, p)
	}
	if _, terraformInput, err := overviewTerraformSource(p.cfg.params); err != nil {
		if errors.Is(err, ErrNoProjectMarker) {
			err = toValidationError(ctx, err)
		}
		return nil, &PhaseError{Phase: OverviewPhaseLoadStackState, Err: err}
	} else if terraformInput {
		return plainOverviewLoader(ctx, p)
	}
	return pulumiTUIOverviewLoader(ctx, p)
}

// pulumiTUIOverviewLoader retains Pulumi state export and on-demand preview behavior.
func pulumiTUIOverviewLoader(ctx context.Context, p *OverviewPipeline) (*OverviewPipelineData, error) {
	params := p.cfg.params
	log := logging.FromContext(ctx)
	pw := p.Passphrase()

	p.emitPhase(OverviewPhaseLoadStackState, overviewPhaseLoadStackStateName)
	snapshot, stateErr := loadOverviewSnapshot(ctx, params, pw, true)
	if stateErr != nil {
		return nil, &PhaseError{
			Phase: OverviewPhaseLoadStackState,
			Err: pulumiInputError(ctx, fmt.Errorf("resolve overview data: %w", stateErr),
				params.pulumiState, params.pulumiJSON),
		}
	}

	if params.pulumiState != "" {
		snapshot.ProjectDir = filepath.Dir(params.pulumiState)
	}
	stateResources, manifestTime, projectDir, stackName := snapshot.State, snapshot.ManifestTime, snapshot.ProjectDir, snapshot.StackName

	// Record state resources to history store (fire-and-forget).
	historyStore, historyCleanup := p.openHistory(ctx, params.cfg)
	defer historyCleanup()
	recordHistorySnapshot(ctx, historyStore, stateResources)

	var isStateOnly bool
	var detectErr error
	if params.stateOnly {
		log.Info().Ctx(ctx).Msg("--state-only: skipping change detection")
		p.emitPhase(OverviewPhaseDetectChanges, overviewPhaseSkipDetectionName)
		isStateOnly = true
	} else {
		p.emitPhase(OverviewPhaseDetectChanges, overviewPhaseDetectChangesName)
		signal, dErr := pulumidetect.DetectChanges(ctx, manifestTime, projectDir)
		detectErr = dErr
		if detectErr != nil {
			log.Warn().Ctx(ctx).Err(detectErr).
				Msg("change detection failed; will fall back to state-only unless --yes was set")
		}
		isStateOnly = resolveIsStateOnly(params, signal, detectErr)
	}

	if isStateOnly {
		p.emitPhase(OverviewPhaseRunPreview, overviewPhaseSkipPreviewName)
	} else {
		previewName := overviewPhaseRunPreviewName
		if params.pulumiJSON != "" {
			previewName = overviewPhaseReadPlanName
		}
		p.emitPhase(OverviewPhaseRunPreview, previewName)
		snapshot, stateErr = loadTUIOverviewPreview(ctx, p, snapshot, pw)
		if stateErr != nil {
			return nil, &PhaseError{Phase: OverviewPhaseRunPreview, Err: stateErr}
		}
		isStateOnly = !snapshot.PlanStatus.Loaded
		if isStateOnly {
			detectErr = errors.New("preview unavailable; showing current state")
		}
	}

	p.emitPhase(OverviewPhaseMergeResources, overviewPhaseMergeResourcesName)
	rows, mergeErr := snapshot.Rows(ctx)
	if mergeErr != nil {
		return nil, &PhaseError{Phase: OverviewPhaseMergeResources, Err: mergeErr}
	}
	planSteps := snapshot.Steps
	hasChanges, changeCount := snapshot.PendingChanges(ctx)

	// Record plan lineage to history store (fire-and-forget).
	if !isStateOnly && len(planSteps) > 0 {
		recordHistoryPlanLineage(ctx, historyStore, planSteps)
	}

	log.Debug().Ctx(ctx).Str("stack", stackName).
		Bool("has_changes", hasChanges).Int("change_count", changeCount).
		Bool("is_state_only", isStateOnly).Msg("overview data phase complete")

	rows, filterErr := validateAndApplyOverviewFilters(rows, params.filter)
	if filterErr != nil {
		return nil, &PhaseError{Phase: OverviewPhaseMergeResources, Err: filterErr}
	}

	return &OverviewPipelineData{
		Snapshot:     snapshot,
		Rows:         rows,
		PlanSteps:    planSteps,
		StackName:    stackName,
		ProjectDir:   projectDir,
		IsStateOnly:  isStateOnly,
		HasChanges:   hasChanges,
		ChangeCount:  changeCount,
		DetectErrMsg: shortErrMsg(detectErr),
	}, nil
}

// loadTUIOverviewPreview keeps interactive project sessions usable when preview
// fails: the session falls back to current state, which the caller reports as
// state-only so the on-demand preview can retry. That fallback is not a load
// failure. A passphrase the preview rejects is returned instead when the
// pipeline can ask again, because stack export does not decrypt secrets and so
// accepts a wrong passphrase that only the preview catches.
func loadTUIOverviewPreview(
	ctx context.Context,
	p *OverviewPipeline,
	base *stackload.Snapshot,
	pw *string,
) (*stackload.Snapshot, error) {
	preview, err := stackload.LoadPlan(ctx, stackload.Source{
		PlanPath:   p.cfg.params.pulumiJSON,
		ProjectDir: base.ProjectDir,
		Stack:      p.previewStack(base.StackName),
		Passphrase: pw,
	})
	if err == nil {
		return base.WithPlan(preview.Plan), nil
	}
	if p.cfg.params.pulumiJSON != "" || ctx.Err() != nil {
		return nil, pulumiInputError(ctx, err, "", p.cfg.params.pulumiJSON)
	}
	if pw != nil && p.cfg.retryPassphrase && p.cfg.passphrases != nil && rejectedPassphrase(err) {
		return nil, err
	}
	// The phase and error events carry no Pulumi stderr. The warn line reaches
	// the web Logs view, so Pulumi's output goes only to debug.
	logger := logging.FromContext(ctx)
	logger.Warn().Ctx(ctx).Err(stackload.Redacted(err)).
		Str("component", "cli").Str("operation", "overview_preview").Str("stack", base.StackName).
		Msg("pulumi preview failed; showing current state")
	logger.Debug().Ctx(ctx).Err(err).
		Str("component", "cli").Str("operation", "overview_preview").Str("stack", base.StackName).
		Msg("pulumi preview failure detail")
	p.emitPhase(OverviewPhaseRunPreview, overviewPhasePreviewFailedName)
	return base, nil
}

// plainOverviewLoader is the non-interactive CLI loading flow: explicit files
// or state-first auto-detect with the preview prompt, merge, and filters.
func plainOverviewLoader(ctx context.Context, p *OverviewPipeline) (*OverviewPipelineData, error) {
	params := p.cfg.params

	p.emitPhase(OverviewPhaseLoadStackState, overviewPhaseLoadStackStateName)
	snapshot, terraformResources, isStateOnly, err := loadPlainOverviewSnapshot(ctx, p.cfg.cmd, params, p.Passphrase())
	if err != nil {
		wrappedErr := pulumiInputError(ctx, fmt.Errorf("resolve overview data: %w", err),
			params.pulumiState, params.pulumiJSON)
		if p.cfg.audit != nil {
			p.cfg.audit.logFailure(ctx, wrappedErr)
		}
		return nil, &PhaseError{Phase: OverviewPhaseLoadStackState, Err: wrappedErr}
	}

	stateResources, planSteps, stackName := snapshot.State, snapshot.Steps, snapshot.StackName

	// Record state resources and plan lineage to history store (fire-and-forget).
	historyStore, historyCleanup := p.openHistory(ctx, params.cfg)
	defer historyCleanup()
	recordHistorySnapshot(ctx, historyStore, stateResources)
	if !isStateOnly {
		recordHistoryPlanLineage(ctx, historyStore, planSteps)
	}

	p.emitPhase(OverviewPhaseDetectChanges, overviewPhaseDetectChangesName)
	hasChanges, changeCount := snapshot.PendingChanges(ctx)
	// The plan, if any, was already obtained while loading the source.
	previewName := overviewPhasePlanLoadedName
	if isStateOnly {
		previewName = overviewPhaseSkipPreviewName
	}
	p.emitPhase(OverviewPhaseRunPreview, previewName)
	p.emitPhase(OverviewPhaseMergeResources, overviewPhaseMergeResourcesName)
	rows, err := snapshot.Rows(ctx)
	if err != nil {
		return nil, &PhaseError{Phase: OverviewPhaseMergeResources, Err: fmt.Errorf("merging resources: %w", err)}
	}

	rows, err = validateAndApplyOverviewFilters(rows, params.filter)
	if err != nil {
		return nil, &PhaseError{Phase: OverviewPhaseMergeResources, Err: err}
	}

	return &OverviewPipelineData{
		Snapshot:           snapshot,
		TerraformResources: terraformResources,
		ProjectDir:         snapshot.ProjectDir,
		Rows:               rows,
		PlanSteps:          planSteps,
		StackName:          stackName,
		IsStateOnly:        isStateOnly,
		HasChanges:         hasChanges,
		ChangeCount:        changeCount,
		SourceWarning:      overviewStateNotice(snapshot),
	}, nil
}

// overviewStateNotice uses only safe availability categories, never backend errors.
func overviewStateNotice(snapshot *stackload.Snapshot) string {
	if snapshot == nil || snapshot.StateStatus.Loaded || !snapshot.PlanStatus.Loaded {
		return ""
	}
	return fmt.Sprintf(
		"Stack state unavailable (%s); showing preview resources only; "+
			"unchanged resources may be missing (%d omitted by preview).",
		snapshot.StateStatus.Reason, snapshot.OmittedUnchanged,
	)
}

// autoDetectOverviewLoader keeps project launches state-first and delegates
// explicit files to the common plain loader.
func autoDetectOverviewLoader(ctx context.Context, p *OverviewPipeline) (*OverviewPipelineData, error) {
	if p.cfg.params.pulumiState == "" && p.cfg.params.pulumiJSON == "" {
		return tuiOverviewLoader(ctx, p)
	}
	return plainOverviewLoader(ctx, p)
}

// clearPassphrase releases the reference once the subprocess operation returns.
func (p *OverviewPipeline) clearPassphrase() { p.mu.Lock(); p.passphrase = nil; p.mu.Unlock() }

func (p *OverviewPipeline) loadWithPassphraseRetry(ctx context.Context) (*OverviewPipelineData, error) {
	for {
		data, err := p.cfg.loader(ctx, p)
		if err == nil || !p.cfg.retryPassphrase || p.cfg.passphrases == nil ||
			(!rejectedPassphrase(err) || p.Passphrase() == nil) {
			return data, err
		}
		p.clearPassphrase()
		// Stack export or the startup preview can reject the passphrase; the
		// retry is reported against the phase that did.
		phase := OverviewPhaseLoadStackState
		if phaseErr, ok := errors.AsType[*PhaseError](err); ok {
			phase = phaseErr.Phase
		}
		p.emitError(
			&PhaseError{
				Phase: phase,
				Err:   errors.New("unable to decrypt stack; try the passphrase again"),
			},
		)
		if p.OnPassphraseRequired != nil {
			p.OnPassphraseRequired()
		}
		select {
		case pw, ok := <-p.cfg.passphrases:
			if !ok {
				return nil, errors.New("passphrase input closed")
			}
			p.mu.Lock()
			p.passphrase = &pw
			p.mu.Unlock()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// rejectedPassphrase reports whether err means the passphrase was wrong. A
// state error is redacted to its category, so the category decides there. A
// preview error keeps Pulumi's message, and its category also matches any
// mention of a password (a missing secret config value), so only the message
// decides.
func rejectedPassphrase(err error) bool {
	if loadErr, ok := errors.AsType[*stackload.Error](err); ok && loadErr.Operation != stackload.OperationPlan &&
		loadErr.Reason == stackload.ReasonPassphraseRequired {
		return true
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "incorrect passphrase") || strings.Contains(message, "invalid passphrase") ||
		strings.Contains(message, "failed to decrypt") ||
		strings.Contains(message, "decrypting secrets") ||
		strings.Contains(message, "unable to decrypt stack")
}

// RunPreviewWithError invokes the shared preview core and surfaces failures to
// the HTTP transport. Web passphrases are requested for this operation only.
func (p *OverviewPipeline) RunPreviewWithError(ctx context.Context) (tui.OverviewChangesReadyMsg, error) {
	p.mu.Lock()
	result := p.result
	p.mu.Unlock()
	retryAttempt := false
	for {
		msg, hadPassphrase, err := p.previewAttempt(ctx, result, retryAttempt)
		retry := err != nil && p.cfg.retryPassphrase && p.cfg.transientPassphrase && p.cfg.passphrases != nil &&
			hadPassphrase &&
			rejectedPassphrase(err)
		if !retry {
			if err == nil && p.OnPreviewReady != nil {
				p.OnPreviewReady(msg)
			}
			return msg, err
		}
		p.emitError(
			&PhaseError{
				Phase: OverviewPhaseRunPreview,
				Err:   errors.New("unable to decrypt stack; try the passphrase again"),
			},
		)
		retryAttempt = true
	}
}

// previewAttempt scopes the passphrase to one subprocess call. Returning only
// whether one was provided releases the rejected secret before the next prompt.
func (p *OverviewPipeline) previewAttempt(
	ctx context.Context,
	result OverviewPipelineResult,
	retry bool,
) (tui.OverviewChangesReadyMsg, bool, error) {
	pw := p.Passphrase()
	if p.cfg.transientPassphrase {
		var err error
		if retry {
			pw, err = p.waitForPassphraseRetry(ctx)
		} else {
			pw, err = p.resolvePassphrase(ctx)
		}
		if err != nil {
			return tui.OverviewChangesReadyMsg{}, false, err
		}
	}
	projectDir := result.ProjectDir
	if projectDir == "" && p.cfg.params.pulumiState != "" {
		projectDir = filepath.Dir(p.cfg.params.pulumiState)
	}
	preview, err := stackload.LoadPlan(
		ctx,
		stackload.Source{
			PlanPath:   p.cfg.params.pulumiJSON,
			ProjectDir: projectDir,
			Stack:      p.previewStack(result.StackName),
			Passphrase: pw,
		},
	)
	if err != nil {
		return tui.OverviewChangesReadyMsg{}, pw != nil, err
	}
	base := result.Snapshot
	if base == nil {
		base = &stackload.Snapshot{}
	}
	snapshot := base.WithPlan(preview.Plan)
	p.mu.Lock()
	p.result.Snapshot = snapshot
	p.mu.Unlock()
	if p.OnGraph != nil {
		p.OnGraph(snapshot.Graph())
	}
	historyStore, historyCleanup := p.openHistory(ctx, p.cfg.params.cfg)
	recordHistoryPlanLineage(ctx, historyStore, snapshot.Steps)
	historyCleanup()
	hasChanges, changeCount := snapshot.PendingChanges(ctx)
	return tui.OverviewChangesReadyMsg{
		StatusByURN: engine.BuildStatusByURN(
			snapshot.Steps,
		), PropertyDiffsByURN: engine.BuildPropertyDiffsByURN(snapshot.Steps),
		ProjectedPropsByURN: engine.BuildProjectedPropertiesByURN(
			snapshot.Steps,
		), HasChanges: hasChanges, ChangeCount: changeCount,
	}, pw != nil, nil
}

func (p *OverviewPipeline) waitForPassphraseRetry(ctx context.Context) (*string, error) {
	if p.OnPassphraseRequired != nil {
		p.OnPassphraseRequired()
	}
	select {
	case pw, ok := <-p.cfg.passphrases:
		if !ok {
			return nil, errors.New("passphrase input closed")
		}
		return &pw, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// resolveOverviewRows resolves row types through plugins when the input is
// Terraform or any row carries a token Pulumi's Terraform bridge generated
// (Pulumi HCL's default provider path). Other Pulumi rows are returned as they
// are, so a native stack costs no extra work.
func resolveOverviewRows(
	ctx context.Context, clients []*pluginhost.Client, rows []engine.OverviewRow, terraformInput bool,
) []engine.OverviewRow {
	if terraformInput || slices.ContainsFunc(rows, func(row engine.OverviewRow) bool {
		_, bridged := resourcetype.BridgedTerraformType(row.Type)
		return bridged
	}) {
		return resolveTerraformOverviewRows(ctx, clients, rows)
	}
	return rows
}

// resolveTerraformOverviewRows applies plugin-owned type and property mappings
// to current and projected values before any row reaches pricing or the TUI.
func resolveTerraformOverviewRows(
	ctx context.Context, clients []*pluginhost.Client, rows []engine.OverviewRow,
) []engine.OverviewRow {
	descriptors := make([]engine.ResourceDescriptor, len(rows))
	for i, row := range rows {
		properties := row.ProjectedProperties
		if properties == nil {
			properties = row.Properties
		}
		provider := row.Provider
		if provider == "" {
			provider = engine.ExtractProviderFromResourceType(row.Type)
		}
		descriptors[i] = engine.ResourceDescriptor{
			ID: row.URN, Type: row.Type, Provider: provider,
			Properties: properties, OldProperties: row.Properties,
		}
	}
	resolved := resolveResourceTypes(ctx, clients, nil, descriptors)
	out := slices.Clone(rows)
	for i, resource := range resolved {
		out[i].Type = resource.Type
		out[i].Properties = resource.OldProperties
		if rows[i].ProjectedProperties != nil {
			out[i].ProjectedProperties = resource.Properties
		}
	}
	return out
}
