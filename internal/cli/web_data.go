package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/engine/cache"
	"github.com/rshade/finfocus/internal/esc"
	"github.com/rshade/finfocus/internal/forecast"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/pluginhost"
	pulumidetect "github.com/rshade/finfocus/internal/pulumi"
	"github.com/rshade/finfocus/internal/stackload"
	"github.com/rshade/finfocus/internal/webui"
)

// webData owns the shared CLI domain pipelines. Its immutable source snapshot is
// captured before engine publication; the gate bounds concurrent plugin queries.
type webData struct {
	cmd     *cobra.Command
	params  overviewParams
	dates   engine.DateRange
	audit   *auditContext
	eng     *engine.Engine
	history history.Store
	cache   cache.Cache
	clients []*pluginhost.Client
	// addedScorer is a scorer in clients that was opened only for scoring.
	addedScorer  *pluginhost.Client
	snapshot     *stackload.Snapshot
	publishGraph func(engine.DependencyGraph)
	// inputPlanned and inputDeployed are the resources of a session with no
	// Pulumi snapshot: a Terraform plan or state, or a parser project.
	// hasInput says the session is one, since either list may be empty.
	inputPlanned  []engine.ResourceDescriptor
	inputDeployed []engine.ResourceDescriptor
	hasInput      bool
	// terraformSource turns on what only Terraform has, such as its history.
	terraformSource bool
	gate            chan struct{}
	trends          map[string]string
	totalTrend      string
	resolveScorer   func(context.Context, string, config.ResolvedScoring,
		[]*pluginhost.Client, *auditContext) (*pluginhost.Client, string, func())
	fetchRecommendations func(context.Context, *cobra.Command, *engine.Engine,
		[]engine.ResourceDescriptor, bool) (*engine.RecommendationsResult, error)
	scoreRecommendations func(context.Context, *cobra.Command, costRecommendationsParams,
		config.ResolvedScoring, []*pluginhost.Client, cache.Cache, *auditContext, scoringStack,
		*engine.RecommendationsResult) (bool, func(), error)
	mergeDismissed func(context.Context, *engine.RecommendationsResult) error
	loadDismissals func(context.Context) map[string]*config.DismissalRecord
	priceForecast  func(context.Context) ([]engine.CostResult, error)
	readHistory    func(string) ([]history.CostSnapshot, error)
	// historyDirOverride replaces the cost history directory; empty uses the
	// CLI's resolution (environment, config with the project-tier gate, default).
	historyDirOverride string
	// mergedCfg is the project-merged config the CLI history commands read.
	// params.cfg is config.New(), which has no project overlay.
	mergedCfg     *config.Config
	forecastNow   time.Time
	reloadCleanup func()
	replaced      bool
	escMu         sync.Mutex
	escSource     *esc.Source
	failMu        sync.Mutex
	// startupFailures are the plugins of the current set that did not start.
	startupFailures []engine.PluginStartupError
	// stores is the process-wide cache and history. When set, newEngine opens
	// nothing and never closes them; the owner of the stores does.
	stores *sharedStores
	// billedDays keeps the billed days this stack's queries fetch.
	billedDays *billedDaySaver

	// push is the dashboard's Pulumi Cloud push; nil unless --allow-push.
	push *webPush
}

func newWebData(cmd *cobra.Command, params overviewParams, dates engine.DateRange, audit *auditContext) *webData {
	if params.cfg == nil {
		params.cfg = config.New()
	}
	data := &webData{
		cmd: cmd, params: params, dates: dates, audit: audit, gate: make(chan struct{}, 1),
		resolveScorer: resolveScorerClient, fetchRecommendations: fetchRecommendationsWithProgress,
		scoreRecommendations: runScoringStep, mergeDismissed: mergeDismissedRecommendations,
		loadDismissals: loadDismissalRecordsForOverview, readHistory: readForecastHistory,
		billedDays: overviewBilledDays(cmd, params),
	}
	data.priceForecast = data.sessionForecastCosts
	if cmd != nil {
		data.noteESC(cmd.Context())
	}
	return data
}

// withStores makes the data path use the process-wide cache and history
// instead of opening its own.
func (d *webData) withStores(stores *sharedStores) *webData {
	d.stores = stores
	return d
}

// ESCSource returns the session's current ESC resolver.
func (d *webData) ESCSource() *esc.Source {
	if d == nil {
		return nil
	}
	d.escMu.Lock()
	defer d.escMu.Unlock()
	return d.escSource
}

func (d *webData) noteESC(ctx context.Context) {
	src, ok := esc.SourceFromContext(ctx)
	if !ok {
		return
	}
	d.escMu.Lock()
	d.escSource = src
	d.escMu.Unlock()
}

// bindStackESC scopes the session's ESC source to its own stack, read from that
// stack's Pulumi.<stack>.yaml, and returns ctx carrying it. The source in the
// command context was built from the raw --stack flag, which is empty or a
// list for a multi-stack run. Without a named stack, or without a project
// above the working directory, ctx and the current source are unchanged.
func (d *webData) bindStackESC(ctx context.Context) context.Context {
	root := d.ESCSource()
	if root == nil || strings.TrimSpace(d.params.stack) == "" || d.params.workspaceStack {
		return ctx
	}
	cwd, err := os.Getwd()
	if err != nil {
		return ctx
	}
	projectDir, err := pulumidetect.FindProject(cwd)
	if err != nil {
		return ctx
	}
	scoped := stackESCSource(ctx, root, projectDir, d.params.stack)
	d.escMu.Lock()
	d.escSource = scoped
	d.escMu.Unlock()
	return esc.WithSource(ctx, scoped)
}

func (d *webData) freshESC(ctx context.Context) context.Context {
	d.escMu.Lock()
	current := d.escSource
	d.escMu.Unlock()
	if current == nil {
		if src, ok := esc.SourceFromContext(ctx); ok {
			current = src
		}
	}
	if current == nil {
		return ctx
	}
	next := current.Fresh()
	d.escMu.Lock()
	d.escSource = next
	d.escMu.Unlock()
	return esc.WithSource(ctx, next)
}

// bindPipelineSource publishes source data before query callbacks become available.
func (d *webData) bindPipelineSource(ctx context.Context, pipe *OverviewPipeline) {
	onDataReady := pipe.OnDataReady
	pipe.OnDataReady = func(rows []engine.OverviewRow, total int, stack string) {
		result := pipe.Result()
		if err := d.setPipelineSource(ctx, result); err != nil {
			return
		}
		d.publishSnapshotGraph(result.Snapshot)
		if onDataReady != nil {
			onDataReady(rows, total, stack)
		}
	}
	onReady := pipe.OnReady
	pipe.OnReady = func(result OverviewPipelineResult) {
		d.capturePushRows(ctx, func(priceCtx context.Context, period engine.DateRange) ([]engine.OverviewRow, error) {
			return pipe.PriceDeployedRows(priceCtx, result.Snapshot, result.Clients, result.Engine, period)
		})
		if onReady != nil {
			onReady(result)
		}
	}
}

// commitPreview publishes a preview's source, then applies it to the deployed
// rows and prices the rows it changes or adds. The dependency graph is
// published only when those rows priced, so a failed preview never pairs the
// new graph with the rows the session keeps.
func (d *webData) commitPreview(
	ctx context.Context,
	result OverviewPipelineResult,
	rows []engine.OverviewRow,
) ([]engine.OverviewRow, error) {
	if err := d.setPipelineSource(ctx, result); err != nil {
		return nil, err
	}
	merged, err := d.appendPreviewRows(ctx, rows)
	if err != nil {
		return nil, err
	}
	d.publishSnapshotGraph(result.Snapshot)
	return merged, nil
}

// publishSnapshotGraph hands the snapshot's dependency graph to the session.
func (d *webData) publishSnapshotGraph(snapshot *stackload.Snapshot) {
	if d.publishGraph != nil && snapshot != nil {
		d.publishGraph(snapshot.Graph())
	}
}

// setPipelineSource publishes the pipeline's source under the query gate.
func (d *webData) setPipelineSource(ctx context.Context, result OverviewPipelineResult) error {
	unlock, err := d.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	d.snapshot = result.Snapshot
	d.terraformSource = result.TerraformResources != nil
	input := result.TerraformResources
	if result.ParsedResources != nil {
		input = result.ParsedResources
	}
	d.hasInput = input != nil
	d.inputPlanned = cloneWebResources(input)
	d.inputDeployed = nil
	for _, resource := range cloneWebResources(input) {
		if resource.Operation == engine.DiffOperationCreate {
			continue
		}
		if resource.OldProperties != nil {
			resource.Properties = deepCopyProperties(resource.OldProperties)
		}
		d.inputDeployed = append(d.inputDeployed, resource)
	}
	return nil
}

var errPreviewPricing = errors.New("preview rows could not be priced")

// appendPreviewRows applies the preview to the deployed rows and prices the
// updates and replacements it makes (applyPreviewToRows, the step the TUI
// runs), then adds plan-only creates through the merge the CLI Overview uses,
// applies the launch filters to the added rows, and prices those. The query
// gate stays held until pricing finishes, like a query lease, so a settings
// save, install, or remove cannot reload and close the clients mid-pricing. A
// row left unpriced by a failure returns the rows with errPreviewPricing so the
// preview is not marked loaded and can run again.
func (d *webData) appendPreviewRows(ctx context.Context, rows []engine.OverviewRow) ([]engine.OverviewRow, error) {
	unlock, err := d.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()

	var steps []engine.PlanStep
	if d.snapshot != nil {
		steps = d.snapshot.Steps
	}
	prior := slices.Clone(rows)
	repriced := applyPreviewToRows(ctx, rows, d.snapshot, d.eng, d.dates)
	failed := 0
	for _, i := range repriced {
		if previewPricingFailed(&rows[i]) {
			failed++
		}
	}
	merged := engine.AppendPlanOnlyRows(rows, steps)
	added, err := validateAndApplyOverviewFilters(merged[len(rows):], d.params.filter)
	if err != nil {
		return nil, err
	}
	if d.snapshot != nil {
		d.snapshot.ApplyRefTags(ctx, added)
	}
	added = resolveOverviewRows(ctx, d.clients, added, false)
	if len(added) > 0 && d.eng != nil {
		engine.EnrichOverviewRows(ctx, added, d.eng, d.dates, nil)
	}
	failed += countPricingFailures(added)
	if d.loadDismissals != nil {
		if records := d.loadDismissals(ctx); len(records) > 0 {
			for i := range added {
				engine.ApplyDismissalDeltaToRow(&added[i], records)
			}
		}
	}
	out := slices.Concat(merged[:len(rows)], added)
	if failed > 0 {
		logging.FromContext(ctx).Warn().
			Ctx(ctx).
			Str("component", "webui").
			Str("operation", "append_preview_rows").
			Int("failed_rows", failed).
			Int("added_rows", len(added)).
			Int("repriced_rows", len(repriced)).
			Msg("preview rows could not be priced; preview not marked loaded")
		return out, errPreviewPricing
	}
	if d.eng != nil {
		d.eng.LoadPreviewLicenses(ctx, out, prior)
	}
	return out, nil
}

func countPricingFailures(rows []engine.OverviewRow) int {
	failed := 0
	for i := range rows {
		if previewPricingFailed(&rows[i]) {
			failed++
		}
	}
	return failed
}

func (d *webData) newEngine(
	ctx context.Context,
	cmd *cobra.Command,
	clients []*pluginhost.Client,
) (*engine.Engine, func()) {
	cleanup := func() {}
	if d.stores != nil {
		d.eng = newEngineWithStores(ctx, clients, d.params.cfg, d.stores)
		d.history, d.cache = d.stores.historyStore(), d.stores.cacheStore()
	} else {
		d.eng, d.history, d.cache, cleanup = newEngineWithCacheAndHistory(ctx, cmd, clients, nil, d.params.cfg)
	}
	d.clients = append([]*pluginhost.Client(nil), clients...)
	d.addedScorer = nil
	scorerCleanup := func() {}
	if cfg := d.params.cfg.Scoring.Resolve(); cfg.Enabled {
		scorer, _, release := d.resolveScorer(ctx, d.params.adapter, cfg, clients, d.audit)
		scorerCleanup = release
		if scorer != nil && !slices.Contains(d.clients, scorer) {
			d.clients = append(d.clients, scorer)
			d.addedScorer = scorer
		}
	}
	d.trends, d.totalTrend = costTableTrends(cmd)
	return d.eng, func() { scorerCleanup(); cleanup() }
}

// reloadPlugins opens a new plugin set for cost queries. The first call leaves
// the overview pipeline's original clients open; later calls close only the
// set this method installed.
func (d *webData) reloadPlugins(ctx context.Context) error {
	unlock, err := d.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	ctx = d.freshESC(ctx)
	clients, pluginCleanup, err := d.openPlugins(ctx, d.params.adapter, d.audit)
	if err != nil {
		return err
	}
	// Reuse the cache and history the overview pipeline already holds. Opening
	// a second Bolt file fails while that process keeps the lock, and the new
	// engine would then answer cost queries with neither store.
	cfg := d.params.cfg
	eng, err := d.buildQueryEngine(ctx, cfg, clients, nil)
	if err != nil {
		pluginCleanup()
		return err
	}
	if d.cache != nil {
		eng = eng.WithCache(d.cache)
	}
	scorerCleanup := func() {}
	nextClients := append([]*pluginhost.Client(nil), clients...)
	var addedScorer *pluginhost.Client
	if resolved := cfg.Scoring.Resolve(); resolved.Enabled {
		scorer, _, release := d.resolveScorer(ctx, d.params.adapter, resolved, clients, d.audit)
		scorerCleanup = release
		if scorer != nil && !slices.Contains(nextClients, scorer) {
			nextClients = append(nextClients, scorer)
			addedScorer = scorer
		}
	}
	d.eng = eng
	d.clients, d.addedScorer = nextClients, addedScorer
	next := func() {
		scorerCleanup()
		pluginCleanup()
	}
	if d.replaced && d.reloadCleanup != nil {
		d.reloadCleanup()
	}
	d.reloadCleanup = next
	d.replaced = true
	return nil
}

// closeReloaded releases plugins opened by reloadPlugins. It does not take the
// query gate; the server has already stopped.
func (d *webData) closeReloaded() {
	if !d.replaced || d.reloadCleanup == nil {
		return
	}
	d.reloadCleanup()
	d.reloadCleanup = nil
	d.replaced = false
}

func (d *webData) lock(ctx context.Context) (func(), error) {
	select {
	case d.gate <- struct{}{}:
		return func() { <-d.gate }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func cloneWebResources(resources []engine.ResourceDescriptor) []engine.ResourceDescriptor {
	out := append([]engine.ResourceDescriptor(nil), resources...)
	for i := range out {
		out[i].Properties = deepCopyProperties(out[i].Properties)
		out[i].OldProperties = deepCopyProperties(out[i].OldProperties)
		if out[i].Refs != nil {
			refs := make(map[string][]string, len(out[i].Refs))
			for key, urns := range out[i].Refs {
				refs[key] = append([]string(nil), urns...)
			}
			out[i].Refs = refs
		}
	}
	return out
}

func (d *webData) loadResources(_ context.Context) ([]engine.ResourceDescriptor, error) {
	if d.hasInput {
		return cloneWebResources(d.inputDeployed), nil
	}
	if d.snapshot == nil {
		return nil, errors.New("stack source unavailable")
	}
	return d.snapshot.ActualDescriptors(), nil
}

func (d *webData) liveResources() ([]engine.ResourceDescriptor, error) {
	planned, err := d.plannedResources()
	if err != nil {
		return nil, err
	}
	return liveDescriptors(planned), nil
}

// plannedResources retains deleted targets until references have been resolved.
func (d *webData) plannedResources() ([]engine.ResourceDescriptor, error) {
	if d.hasInput {
		return cloneWebResources(d.inputPlanned), nil
	}
	if d.snapshot == nil {
		return nil, errors.New("stack source unavailable")
	}
	return d.snapshot.Descriptors(), nil
}

// liveDescriptors is what exists once the plan is applied.
func liveDescriptors(planned []engine.ResourceDescriptor) []engine.ResourceDescriptor {
	// Pricing descriptors preserve individual preview operations. The live web
	// inventory instead represents each resource after the preview is applied:
	// one descriptor per replacement, with deletions left out.
	var resources []engine.ResourceDescriptor
	for _, resource := range collapseLiveReplacements(planned) {
		if resource.Operation == engine.DiffOperationDelete {
			continue
		}
		resources = append(resources, resource)
	}
	return resources
}

func (d *webData) actualCosts(
	ctx context.Context,
	group string,
	tags map[string]string,
	billedOnly bool,
) (*engine.CostResultWithErrors, error) {
	unlock, err := d.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	resources, err := d.loadResources(ctx)
	if err != nil {
		return nil, err
	}
	engine.ResolveInventoryRefs(ctx, resources)
	recordDescriptorHistory(ctx, d.history, resources)
	resources = enrichWithHistoricalResources(ctx, d.history, resources, d.dates.Start, d.dates.End)
	resources, err = d.filterResources(resources)
	if err != nil {
		return nil, err
	}
	resources = resolveResourceTypes(ctx, d.clients, d.cache, resources)
	request := buildActualCostRequest(
		costActualParams{adapter: d.params.adapter, groupBy: group},
		resources,
		d.dates.Start,
		d.dates.End,
	)
	request.Tags = tags
	request.BilledOnly = billedOnly
	recording, fetches := collectActualFetches(ctx)
	result, err := d.eng.GetActualCostWithOptionsAndErrors(recording, request)
	if err != nil {
		return nil, err
	}
	d.billedDays.saveInBackground(ctx, fetches)
	fetchAndMergeRecommendations(ctx, d.eng, resources, result.Results)
	return result, nil
}

func (d *webData) recommendations(ctx context.Context, include bool) (*engine.RecommendationsResult, error) {
	unlock, err := d.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	inventory, err := d.liveResources()
	if err != nil {
		return nil, err
	}
	resources, err := d.filterResources(inventory)
	if err != nil {
		return nil, err
	}
	// Progress/scorer output belongs to the terminal CLI. Use an isolated writer
	// while retaining the exact fetch, annotate, score and dismissal-merge pipeline.
	silent := &cobra.Command{}
	silent.SetOut(io.Discard)
	silent.SetErr(io.Discard)
	resources = prepareRecommendationResources(ctx, d.clients, d.cache, resources)
	result, err := d.fetchRecommendations(ctx, silent, d.eng, resources, include)
	if err != nil || result == nil {
		return result, err
	}
	annotateActiveStatus(result)
	params := costRecommendationsParams{includeDismissed: include}
	_, cleanup, err := d.scoreRecommendations(
		ctx,
		silent,
		params,
		d.params.cfg.Scoring.Resolve(),
		d.clients,
		d.cache,
		d.audit,
		scoringStack{eng: d.eng, inventory: inventory, selected: resources},
		result,
	)
	defer cleanup()
	if err != nil {
		return nil, err
	}
	snapshot := d.snapshot
	if d.hasInput {
		snapshot = nil
	}
	completeRecommendations(ctx, "web_recommendations", include, d.mergeDismissed, snapshot, result)
	warnAboutCommitmentSupport(ctx, d.eng, inventory, resources, result)
	return result, nil
}

// anomalyRecommendations is the Anomalies view's recommendation provider:
// the fetch `cost anomalies` makes (fetchAnomalyRecommendations), over the
// same inventory (anomalyInventory) and the rows the view selects from. Unlike recommendations
// it never runs the scorer and never merges dismissed records.
func (d *webData) anomalyRecommendations(
	ctx context.Context,
	rows []engine.OverviewRow,
) (*engine.RecommendationsResult, error) {
	unlock, err := d.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	resources, snapshot := anomalyInventory(d.snapshot, cloneWebResources(d.inputPlanned), d.hasInput)
	return fetchAnomalyRecommendations(ctx, d.eng, d.clients, d.cache, resources, rows, snapshot)
}

func (d *webData) tableTrends() (map[string]string, string) { return d.trends, d.totalTrend }

// recommendationHistory reads one recommendation's lifecycle through the
// dashboard engine and the same dismissal store the CLI history command uses.
func (d *webData) recommendationHistory(
	ctx context.Context,
	id string,
) ([]config.LifecycleEvent, []string, error) {
	eng, release, err := d.queryEngine(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer release()
	store, err := loadDismissalStore()
	if err != nil {
		return nil, nil, err
	}
	return eng.GetRecommendationHistory(ctx, store, id)
}

// queryEngine returns the engine cost and estimate queries should use. After a
// plugin reload this is the replacement, not the overview pipeline's original.
func (d *webData) queryEngine(ctx context.Context) (*engine.Engine, func(), error) {
	unlock, err := d.lock(ctx)
	if err != nil {
		return nil, nil, err
	}
	if d.eng == nil {
		unlock()
		return nil, nil, errors.New("overview data unavailable")
	}
	return d.eng, unlock, nil
}

// estimateResources loads real source descriptors independently of synthetic
// overview cluster rows. Preview properties are overlaid by the session transport.
func (d *webData) estimateResources(ctx context.Context) ([]engine.ResourceDescriptor, error) {
	unlock, err := d.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	resources, err := d.liveResources()
	if err != nil {
		return nil, err
	}

	resources, err = d.filterResources(resources)
	if err != nil {
		return nil, err
	}
	return prepareEstimateResources(ctx, d.clients, resources), nil
}

// forecast answers the dashboard's `cost forecast` query for the session stack.
// It prices the resources the session already holds with its query engine and
// builds the document through the same buildForecast the CLI calls.
func (d *webData) forecast(ctx context.Context, query webui.ForecastQuery) (forecast.Document, error) {
	settings, err := webForecastSettings(query, d.params.cfg)
	if err != nil {
		return forecast.Document{}, err
	}
	settings.now = d.forecastNow
	costs, stack, err := d.forecastInputs(ctx)
	if err != nil {
		return forecast.Document{}, err
	}
	built, err := buildForecast(costs, settings, func() ([]history.CostSnapshot, error) {
		return d.readHistory(stack)
	})
	if err != nil {
		return forecast.Document{}, err
	}
	return built.document(), nil
}

// forecastInputs prices the forecast and captures the stack under the query
// gate, then releases it: the model fit and the history read need neither
// the session engine nor its clients.
func (d *webData) forecastInputs(ctx context.Context) ([]engine.CostResult, string, error) {
	unlock, err := d.lock(ctx)
	if err != nil {
		return nil, "", err
	}
	defer unlock()
	costs, err := d.priceForecast(ctx)
	if err != nil {
		return nil, "", err
	}
	return costs, d.forecastStack(), nil
}

// webForecastSettings validates a dashboard query with the CLI's rules and
// order: growth, then months.
func webForecastSettings(query webui.ForecastQuery, cfg *config.Config) (forecastSettings, error) {
	growthType, rate, err := forecast.ParseGrowth(query.GrowthType, query.GrowthRate)
	if err != nil {
		return forecastSettings{}, err
	}
	months := forecast.DefaultMonths
	if query.Months != nil {
		months = *query.Months
	}
	if err = forecast.ValidateMonths(months); err != nil {
		return forecastSettings{}, err
	}
	settings := forecastSettings{
		months:     months,
		growthType: growthType,
		rate:       rate,
		noHistory:  query.NoHistory,
		cfg:        cfg,
	}
	inputs := forecastModelInputs{
		model:      query.Model,
		confidence: query.Confidence,
		growthCap:  query.GrowthCap,
		steps:      query.Steps,
		excludes:   query.Exclude,
	}
	if query.SpendHistory != nil {
		inputs.spendCSV = strings.NewReader(*query.SpendHistory)
	}
	if err = parseForecastModel(inputs, &settings); err != nil {
		return forecastSettings{}, err
	}
	return settings, nil
}

// sessionForecastCosts prices sessionForecastResources with the session query
// engine. The caller holds the query gate.
func (d *webData) sessionForecastCosts(ctx context.Context) ([]engine.CostResult, error) {
	if d.eng == nil {
		return nil, errors.New("overview data unavailable")
	}
	resources, err := d.sessionForecastResources(ctx)
	if err != nil {
		return nil, err
	}
	diff, err := d.eng.GetProjectedCostDiff(ctx, resources)
	if err != nil {
		return nil, fmt.Errorf("calculating projected costs: %w", err)
	}
	return diff.StackAfterCosts(), nil
}

// sessionForecastResources is the membership `cost forecast` prices: the whole
// live inventory (#1903), or a Terraform session's planned resources, after the
// launch filters.
func (d *webData) sessionForecastResources(ctx context.Context) ([]engine.ResourceDescriptor, error) {
	var resources []engine.ResourceDescriptor
	switch {
	case d.hasInput:
		resources = cloneWebResources(d.inputPlanned)
	case d.snapshot != nil:
		resources = d.snapshot.Descriptors()
	default:
		return nil, errors.New("stack source unavailable")
	}
	resources, err := d.filterResources(resources)
	if err != nil {
		return nil, err
	}
	return resolveResourceTypes(ctx, d.clients, d.cache, resources), nil
}

func (d *webData) forecastStack() string {
	if d.snapshot != nil && d.snapshot.StackName != "" {
		return d.snapshot.StackName
	}
	return d.params.stack
}

// openPlugins opens the session's plugin set and records the plugins of that
// set which failed to start.
func (d *webData) openPlugins(
	ctx context.Context, adapter string, audit *auditContext,
) ([]*pluginhost.Client, func(), error) {
	var failures []engine.PluginStartupError
	clients, cleanup, err := projectedOpener(&failures)(ctx, adapter, audit)
	if err != nil {
		return nil, nil, err
	}
	d.failMu.Lock()
	defer d.failMu.Unlock()
	d.startupFailures = failures
	return clients, cleanup, nil
}

func (d *webData) pluginStartupFailures() []engine.PluginStartupError {
	d.failMu.Lock()
	defer d.failMu.Unlock()
	return slices.Clone(d.startupFailures)
}

// buildQueryEngine builds an engine over clients with cfg's routing and pricing
// settings. It has no cache: the caller attaches one only when it prices the way
// the session engine does.
func (d *webData) buildQueryEngine(
	ctx context.Context, cfg *config.Config, clients []*pluginhost.Client, loader engine.SpecLoader,
) (*engine.Engine, error) {
	eng := buildEngine(ctx, clients, loader, cfg)
	if err := applyProjectionSettings(d.cmd, eng, usageProfileSource(cfg)); err != nil {
		return nil, err
	}
	return eng, nil
}

// pricingClients are the clients the session engine prices with.
func (d *webData) pricingClients() []*pluginhost.Client {
	return slices.DeleteFunc(slices.Clone(d.clients), func(c *pluginhost.Client) bool {
		return c == d.addedScorer
	})
}
