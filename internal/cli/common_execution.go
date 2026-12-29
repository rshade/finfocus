package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/engine/cache"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/ingest"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/pluginhost"
	pulumidetect "github.com/rshade/finfocus/internal/pulumi"
	"github.com/rshade/finfocus/internal/registry"
	"github.com/rshade/finfocus/internal/router"
)

// auditContext holds common context for audit logging within a cost command.
type auditContext struct {
	logger  logging.AuditLogger
	traceID string
	params  map[string]string
	start   time.Time
	command string
}

// Audit parameter keys shared by the cost and overview commands.
const (
	auditKeyOutput      = "output"
	auditKeyPulumiJSON  = "pulumi_json"
	auditKeyPulumiState = "pulumi_state"
)

// newAuditContext creates a new audit context.
func newAuditContext(ctx context.Context, command string, params map[string]string) *auditContext {
	return &auditContext{
		logger:  logging.AuditLoggerFromContext(ctx),
		traceID: logging.TraceIDFromContext(ctx),
		params:  params,
		start:   time.Now(),
		command: command,
	}
}

// logFailure logs an audit entry for a failed operation.
func (a *auditContext) logFailure(ctx context.Context, err error) {
	entry := logging.NewAuditEntry(a.command, a.traceID).
		WithParameters(a.params).
		WithError(err.Error()).
		WithDuration(a.start)
	a.logger.Log(ctx, *entry)
}

// logConfigSave records a configuration write. keys are setting names; values
// are never included.
func (a *auditContext) logConfigSave(ctx context.Context, tier string, keys []string) {
	if a == nil || a.logger == nil {
		return
	}
	entry := logging.NewAuditEntry("config save", a.traceID).
		WithParameters(map[string]string{
			"tier": tier,
			"keys": strings.Join(keys, ","),
		}).
		WithSuccess(len(keys), 0).
		WithDuration(a.start)
	a.logger.Log(ctx, *entry)
}

// logSuccess logs an audit entry for a successful operation.
func (a *auditContext) logSuccess(ctx context.Context, count int, cost float64) {
	entry := logging.NewAuditEntry(a.command, a.traceID).
		WithParameters(a.params).
		WithSuccess(count, cost).
		WithDuration(a.start)
	a.logger.Log(ctx, *entry)
}

// loadAndMapWithAudit runs load then mapFn, logging and auditing failures.
// kind labels the source (e.g. "Pulumi plan", "terraform state") in log
// messages and wrapped errors. The audit parameter may be nil.
func loadAndMapWithAudit[S any](
	ctx context.Context,
	audit *auditContext,
	kind, path string,
	load func() (S, error),
	mapFn func(S) ([]engine.ResourceDescriptor, error),
) ([]engine.ResourceDescriptor, error) {
	log := logging.FromContext(ctx)

	src, err := load()
	if err != nil {
		log.Error().Ctx(ctx).Err(err).Str("path", path).Msg("failed to load " + kind)
		if audit != nil {
			audit.logFailure(ctx, err)
		}
		return nil, fmt.Errorf("loading %s: %w", kind, err)
	}

	resources, err := mapFn(src)
	if err != nil {
		log.Error().Ctx(ctx).Err(err).Str("path", path).Msg("failed to map " + kind + " resources")
		if audit != nil {
			audit.logFailure(ctx, err)
		}
		return nil, fmt.Errorf("mapping %s: %w", kind, err)
	}
	log.Debug().Ctx(ctx).Int("resource_count", len(resources)).Msg("resources loaded from " + kind)

	return resources, nil
}

// loadAndMapResources loads a Pulumi plan from planPath and returns its mapped resources.
// If loading or mapping fails the error is logged, audit.logFailure is invoked when audit is non-nil,
// and a wrapped error is returned.
// Parameters:
//   - ctx: context for cancellation and logging.
//   - planPath: filesystem path to the Pulumi plan to load.
//   - audit: optional auditContext used to record failures; may be nil.
//
// Returns the slice of mapped ResourceDescriptor on success, or an error describing the failure.
func loadAndMapResources(
	ctx context.Context,
	planPath string,
	audit *auditContext,
) ([]engine.ResourceDescriptor, error) {
	return loadAndMapWithAudit(ctx, audit, "Pulumi plan", planPath,
		func() (*ingest.PulumiPlan, error) {
			return ingest.LoadPulumiPlanWithContext(ctx, planPath)
		},
		func(plan *ingest.PulumiPlan) ([]engine.ResourceDescriptor, error) {
			return ingest.MapResources(plan.GetResourcesWithContext(ctx))
		})
}

// loadAndMapTerraformResources loads a Terraform state file from statePath and
// returns its managed resources mapped to ResourceDescriptors. Type resolution
// to Pulumi tokens happens separately via resolveResourceTypes once plugin
// clients are available. If loading or mapping fails the error is logged,
// audit.logFailure is invoked when audit is non-nil, and a wrapped error is
// returned. The audit parameter may be nil.
func loadAndMapTerraformResources(
	ctx context.Context,
	statePath string,
	audit *auditContext,
) ([]engine.ResourceDescriptor, error) {
	return loadAndMapWithAudit(ctx, audit, "terraform state", statePath,
		func() (*ingest.TerraformState, error) {
			return ingest.LoadTerraformState(statePath)
		},
		func(state *ingest.TerraformState) ([]engine.ResourceDescriptor, error) {
			managed := state.GetManagedResources()
			if len(managed) == 0 {
				logging.FromContext(ctx).Warn().Ctx(ctx).Str("state_path", statePath).
					Msg("no managed resources found in terraform state")
				return []engine.ResourceDescriptor{}, nil
			}
			return ingest.MapTerraformResources(managed)
		})
}

// openPlugins opens the requested adapter plugins and returns the plugin clients,
// a cleanup function to release plugin resources, and an error if opening fails.
// The ctx is used for plugin initialization and cancellation. The adapter string
// selects which adapter plugins to load. The provided audit context is recorded
// when a failure occurs.
// Returns the loaded plugin clients, a cleanup function that should be called
// when the callers are finished with the plugins, and a non-nil error if opening
// openPlugins opens plugins for the specified adapter using the default registry.
// It returns the loaded plugin clients, a cleanup function that is guaranteed to be non-nil, and an error.
// If plugin opening fails the error is logged and, if audit is non-nil, recorded via audit.logFailure.
//
// Parameters:
//   - ctx: context for plugin operations and logging.
//   - adapter: name of the plugin adapter to open.
//   - audit: optional audit context used to record failures; may be nil.
//
// Returns:
//   - []*pluginhost.Client: slice of opened plugin clients (nil on error).
//   - func(): cleanup function to release plugin resources (never nil).
//   - error: non-nil if opening plugins failed.
func openPlugins(ctx context.Context, adapter string, audit *auditContext) ([]*pluginhost.Client, func(), error) {
	return openPluginsHinting(ctx, adapter, audit, true)
}

// openPluginsHinting is openPlugins with a switch for the no-plugins setup hint.
// Commands that work without any plugin turn the hint off.
func openPluginsHinting(
	ctx context.Context,
	adapter string,
	audit *auditContext,
	hintWhenEmpty bool,
) ([]*pluginhost.Client, func(), error) {
	return openPluginsReporting(ctx, adapter, audit, hintWhenEmpty, nil)
}

func openPluginsReporting(
	ctx context.Context, adapter string, audit *auditContext, hintWhenEmpty bool, report func(string, error),
) ([]*pluginhost.Client, func(), error) {
	log := logging.FromContext(ctx)

	reg := registry.NewDefault()
	clients, cleanup, err := reg.OpenWithReporter(ctx, adapter, report)
	if err != nil {
		log.Error().Ctx(ctx).Err(err).Str("adapter", adapter).Msg("failed to open plugins")
		if audit != nil {
			audit.logFailure(ctx, err)
		}
		return nil, nil, fmt.Errorf("opening plugins: %w", err)
	}
	if cleanup == nil {
		cleanup = func() {}
	}
	log.Debug().Ctx(ctx).Int("plugin_count", len(clients)).Msg("plugins opened")
	pluginhost.ReplacePluginEnvDigests(clients)
	warnUnmatchedAdapter(ctx, adapter, clients)
	if hintWhenEmpty && len(clients) == 0 && adapter == "" {
		warnIfNoPluginsInstalled(ctx, reg)
	}

	return clients, cleanup, nil
}

// recommendationFetcher abstracts recommendation retrieval for testability.
type recommendationFetcher interface {
	GetRecommendationsForResources(
		ctx context.Context, resources []engine.ResourceDescriptor,
	) (*engine.RecommendationsResult, error)
}

// fetchAndMergeRecommendations fetches recommendations for the given resources
// and merges them into the corresponding cost results by ResourceID.
// It tries multiple ID formats (URN, cloud ID, ARN) to handle plugins that
// return recommendations keyed by cloud-native identifiers rather than Pulumi URNs.
// Errors are logged at WARN level but never propagated (FR-006).
func fetchAndMergeRecommendations(ctx context.Context, fetcher recommendationFetcher,
	resources []engine.ResourceDescriptor, results []engine.CostResult) {
	log := logging.FromContext(ctx)
	recsResult, err := fetcher.GetRecommendationsForResources(ctx, resources)
	if err != nil {
		log.Warn().Ctx(ctx).Err(err).
			Str("operation", "fetch_and_merge_recommendations").
			Msg("failed to fetch recommendations for detail view")
		return
	}
	if recsResult == nil || len(recsResult.Recommendations) == 0 {
		return
	}

	recMap := make(map[string][]engine.Recommendation)
	for _, rec := range recsResult.Recommendations {
		if rec.ResourceID == "" {
			log.Warn().Ctx(ctx).
				Str("operation", "fetch_and_merge_recommendations").
				Str("recommendation_type", rec.Type).
				Msg("skipping recommendation with empty ResourceID")
			continue
		}
		recMap[rec.ResourceID] = append(recMap[rec.ResourceID], rec)
	}

	// Build reverse-lookup maps from cloud-native IDs to result indices.
	// Resources and results share the same ID (URN), so we correlate via that.
	altIDToResultIdx := buildAltIDIndex(resources, results)

	merged := 0
	for i := range results {
		if recs, found := recMap[results[i].ResourceID]; found {
			results[i].Recommendations = recs
			merged += len(recs)
		}
	}

	// Second pass: match unmatched recommendations via cloud ID / ARN lookup.
	if merged < len(recsResult.Recommendations) {
		for recID, recs := range recMap {
			if idx, found := altIDToResultIdx[recID]; found {
				if len(results[idx].Recommendations) == 0 {
					results[idx].Recommendations = recs
					merged += len(recs)
				}
			}
		}
	}

	log.Debug().Ctx(ctx).
		Str("operation", "fetch_and_merge_recommendations").
		Int("recommendations_count", len(recsResult.Recommendations)).
		Int("merged_count", merged).
		Msg("merged recommendations into cost results")
}

// buildAltIDIndex builds a map from alternative resource identifiers (cloud ID,
// ARN) to cost result indices. This allows matching plugin recommendations that
// use cloud-native IDs instead of Pulumi URNs.
func buildAltIDIndex(
	resources []engine.ResourceDescriptor,
	results []engine.CostResult,
) map[string]int {
	// Map URN → result index for correlation.
	urnToIdx := make(map[string]int, len(results))
	for i, r := range results {
		urnToIdx[r.ResourceID] = i
	}

	altMap := make(map[string]int)
	for _, res := range resources {
		idx, ok := urnToIdx[res.ID]
		if !ok {
			continue
		}
		// Extract cloud-native identifiers from resource properties.
		for _, key := range []string{"pulumi:cloudId", "pulumi:arn", "id", "arn"} {
			if v, exists := res.Properties[key]; exists {
				if s, isStr := v.(string); isStr && s != "" {
					altMap[s] = idx
				}
			}
		}
	}
	return altMap
}

// detectPulumiProject locates the Pulumi binary, discovers the project directory,
// detectPulumiProject detects the Pulumi CLI, locates the Pulumi project directory starting
// from the current working directory, and resolves the Pulumi stack name.
// If the provided stack is empty, the current stack for the detected project is auto-detected.
//
// ctx provides cancellation and carries logger/trace information used by detection.
// stack is an optional stack name; when empty the function will query the Pulumi project for
// the current stack.
//
// Returns the project directory and the resolved stack name. An error is returned if the
// Pulumi binary cannot be found, the project directory cannot be located, or the current
// stack cannot be determined.
func detectPulumiProject(ctx context.Context, stack string) (string, string, error) {
	return detectPulumiProjectFrom(ctx, stack, ".")
}

// detectPulumiProjectFrom starts discovery at startDir; an empty directory uses
// the working directory.
func detectPulumiProjectFrom(ctx context.Context, stack, startDir string) (string, string, error) {
	log := logging.FromContext(ctx)

	if _, binErr := pulumidetect.FindBinary(); binErr != nil {
		return "", "", fmt.Errorf("find pulumi binary: %w", binErr)
	}

	if startDir == "" {
		startDir = "."
	}
	projectDir, err := pulumidetect.FindProject(startDir)
	if err != nil {
		return "", "", fmt.Errorf("find pulumi project: %w", err)
	}
	log.Debug().Ctx(ctx).
		Str("component", "pulumi").
		Str("operation", "detect_project").
		Str("project_dir", projectDir).
		Msg("detected Pulumi project")

	if stack == "" {
		detected, stackErr := pulumidetect.GetCurrentStack(ctx, projectDir)
		if stackErr != nil {
			return "", "", fmt.Errorf("detect current stack in %s: %w", projectDir, stackErr)
		}
		stack = detected
	}
	log.Debug().Ctx(ctx).
		Str("component", "pulumi").
		Str("operation", "detect_project").
		Str("stack", stack).
		Msg("using Pulumi stack")

	return projectDir, stack, nil
}

// resolveResourcesFromPulumi reads the deployed view through the shared loader.
func resolveResourcesFromPulumi(ctx context.Context, stack string) ([]engine.ResourceDescriptor, error) {
	return loadDeployedPulumi(ctx, stack)
}

// newEngineWithCache creates an Engine, wires the router and an optional cache.Cache.
// An optional cfg may be passed to reuse an already-loaded configuration; if nil,
// config.New() is called internally.
// newEngineWithCache creates an Engine configured with the supplied plugin clients and spec loader,
// wiring an optional router and cache based on the provided configuration.
//
// If a non-nil config is supplied via `cfgs`, it will be used; otherwise a default config is created.
// The returned cleanup function must be invoked by the caller to release any underlying cache resources
// (it is a no-op when no cache was created).
//
// Parameters:
//   - ctx: request context used for logging and configuration resolution.
//   - cmd: Cobra command used to read CLI flags that influence cache initialization.
//   - clients: plugin host clients used by the Engine.
//   - loader: specification loader used by the Engine.
//   - cfgs: optional variadic configuration; the first non-nil entry is used.
//
// Returns:
//   - *engine.Engine: the constructed engine instance.
//   - cache.Cache: the cache store (nil when caching is disabled).
//   - func(): a cleanup function that closes the cache store when one was created; calling it is safe and recommended.
func newEngineWithCache(
	ctx context.Context,
	cmd *cobra.Command,
	clients []*pluginhost.Client,
	loader engine.SpecLoader,
	cfgs ...*config.Config,
) (*engine.Engine, cache.Cache, func()) {
	var cfg *config.Config
	if len(cfgs) > 0 && cfgs[0] != nil {
		cfg = cfgs[0]
	} else {
		cfg = config.New()
	}
	eng := buildEngine(ctx, clients, loader, cfg)

	cacheStore := initCacheFromConfig(ctx, cmd, cfg)
	cacheCleanup := func() {}
	if cacheStore != nil {
		eng = eng.WithCache(cacheStore)
		cacheCleanup = func() {
			if closeErr := cacheStore.Close(); closeErr != nil {
				log := logging.FromContext(ctx)
				log.Warn().Ctx(ctx).Err(closeErr).
					Str("component", "cache").
					Msg("failed to close cache store")
			}
		}
	}
	return eng, cacheStore, cacheCleanup
}

// buildEngine creates an Engine with the router and pricing-spec fallback that
// every caller shares. It opens no store.
func buildEngine(
	ctx context.Context,
	clients []*pluginhost.Client,
	loader engine.SpecLoader,
	cfg *config.Config,
) *engine.Engine {
	return engine.New(clients, loader).
		WithRouter(createRouterForEngine(ctx, cfg, clients)).
		WithPricingSpecFallback(cfg.Cost.PricingSpecFallback)
}

// newEngineWithStores creates an Engine without a spec loader that uses the process-wide stores and
// opens nothing itself. A nil stores value, or a nil cache in it, leaves the
// engine without a cache. The caller owns the stores and closes them.
func newEngineWithStores(
	ctx context.Context,
	clients []*pluginhost.Client,
	cfg *config.Config,
	stores *sharedStores,
) *engine.Engine {
	if cfg == nil {
		cfg = config.New()
	}
	eng := buildEngine(ctx, clients, nil, cfg)
	if cacheStore := stores.cacheStore(); cacheStore != nil {
		eng = eng.WithCache(cacheStore)
	}
	return eng
}

// newEngineWithCacheAndHistory creates an Engine configured with cache and history store.
// It returns the engine, the history store (may be nil), the cache store (may be nil),
// and a combined cleanup function.
// The history store is returned separately so callers can use it for read/write operations.
func newEngineWithCacheAndHistory(
	ctx context.Context,
	cmd *cobra.Command,
	clients []*pluginhost.Client,
	loader engine.SpecLoader,
	cfgs ...*config.Config,
) (*engine.Engine, history.Store, cache.Cache, func()) {
	var cfg *config.Config
	if len(cfgs) > 0 && cfgs[0] != nil {
		cfg = cfgs[0]
	} else {
		cfg = config.New()
	}

	eng, cacheStore, cacheCleanup := newEngineWithCache(ctx, cmd, clients, loader, cfg)

	historyStore, historyCleanup := initHistoryFromConfig(ctx, cfg, config.GetResolvedProjectDir())

	combinedCleanup := func() {
		historyCleanup()
		cacheCleanup()
	}

	return eng, historyStore, cacheStore, combinedCleanup
}

// InitCache creates a cache.Cache instance based on configuration precedence:
// CLI flag (--cache-ttl) > env var (FINFOCUS_CACHE_TTL) > config file > default.
// Returns nil when caching is disabled (TTL<=0) or initialization fails.
// When --cache-ttl is explicitly set to 0, caching is disabled regardless of config/env.
func InitCache(ctx context.Context, cmd *cobra.Command) cache.Cache {
	return initCacheFromConfig(ctx, cmd, config.New())
}

// initCacheFromConfig is the internal implementation of InitCache that accepts
// initCacheFromConfig initializes a cache store using values from the provided
// configuration, environment, and CLI flags.
//
// The cache TTL is resolved with the following precedence: CLI flag "--cache-ttl"
// (if explicitly set) > environment variable FINFOCUS_CACHE_TTL (or legacy name)
// > cfg.Cost.Cache.TTLSeconds > default (0). A TTL less than or equal to zero
// disables caching and causes the function to return nil.
//
// The cache directory is resolved via resolveCacheDir with precedence of explicit
// env var, configured project directory, then a home-directory fallback. The
// configured max size (cfg.Cost.Cache.MaxSizeMB) is used directly (0 means
// unlimited).
//
// On success, a BoltDB-backed cache store is returned. When the LRU tier is
// enabled, that store is wrapped in memory. If initialization fails
// (including when the cache database is locked), the function logs a warning and
// returns nil to proceed without caching.
func initCacheFromConfig(ctx context.Context, cmd *cobra.Command, cfg *config.Config) cache.Cache {
	log := logging.FromContext(ctx)

	// Determine cache TTL with precedence: CLI flag > env var > config > default (0)
	cacheTTL := 0

	// Start with config value
	if cfg.Cost.Cache.Enabled && cfg.Cost.Cache.TTLSeconds > 0 {
		cacheTTL = cfg.Cost.Cache.TTLSeconds
	}

	// Override with env var if set (any valid integer, including 0 to disable)
	envName := cache.EnvTTLSeconds
	envVal := os.Getenv(envName)
	if envVal == "" {
		envName = cache.EnvTTLSecondsLegacy
		envVal = os.Getenv(envName)
	}
	if envVal != "" {
		if ttl, err := strconv.Atoi(envVal); err == nil {
			cacheTTL = ttl
		} else {
			log.Warn().
				Ctx(ctx).
				Err(err).
				Str("component", "cache").
				Str("operation", "init").
				Str("env_var", envName).
				Str("value", envVal).
				Msg("invalid cache TTL env var, ignoring")
		}
	}

	// Override with CLI flag if explicitly set by user
	if cmd.Flags().Changed("cache-ttl") {
		if flagTTL, flagErr := cmd.Flags().GetInt("cache-ttl"); flagErr == nil {
			cacheTTL = flagTTL
			log.Debug().
				Ctx(ctx).
				Str("component", "cache").
				Str("operation", "init").
				Int("cache_ttl", cacheTTL).
				Msg("cache TTL overridden by --cache-ttl flag")
		}
	}

	// TTL<=0 means caching is disabled
	if cacheTTL <= 0 {
		return nil
	}

	// Determine cache directory using project-dir resolution:
	// 1. FINFOCUS_CACHE_DIR env var (explicit override)
	// 2. Resolved project dir ({projectDir}/.finfocus/)
	// 3. ~/.finfocus/ (global fallback)
	cacheDir := resolveCacheDir(ctx, cfg)

	// Use configured max size directly (0 means unlimited)
	cacheMaxSize := cfg.Cost.Cache.MaxSizeMB

	cacheStore, err := cache.NewBoltStore(ctx, cacheDir, true, cacheTTL, cacheMaxSize)
	if err != nil {
		if errors.Is(err, cache.ErrCacheLocked) {
			log.Warn().
				Ctx(ctx).
				Str("component", "cache").
				Str("operation", "init").
				Msg("cache database locked, proceeding without cache")
		} else {
			log.Warn().
				Ctx(ctx).
				Err(err).
				Str("component", "cache").
				Str("operation", "init").
				Msg("cache initialization failed, proceeding without cache")
		}
		return nil
	}

	log.Debug().
		Ctx(ctx).
		Str("component", "cache").
		Str("operation", "init").
		Int("cache_ttl", cacheTTL).
		Str("cache_dir", cacheDir).
		Msg("cache initialized with BoltDB backend")

	return wrapCacheWithLRU(ctx, cfg, cacheStore)
}

// cacheLRUSettings resolves the optional memory tier. Environment variables
// win over the config file. Callers that have not applied env overrides still
// honor the environment. Invalid values are ignored.
func cacheLRUSettings(cfg *config.Config) (bool, int) {
	enabled := cfg != nil && cfg.Cost.Cache.LRUEnabled
	maxItems := 0
	if cfg != nil {
		maxItems = cfg.Cost.Cache.LRUMaxItems
	}
	if raw := os.Getenv(cache.EnvLRUEnabled); raw != "" {
		if parsed, err := strconv.ParseBool(raw); err == nil {
			enabled = parsed
		}
	}
	if raw := os.Getenv(cache.EnvLRUMaxItems); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			maxItems = n
		}
	}
	return enabled, maxItems
}

// wrapCacheWithLRU puts an in-memory LRU in front of store when the tier is
// enabled. A wrap failure keeps the BoltDB store.
func wrapCacheWithLRU(ctx context.Context, cfg *config.Config, store cache.Cache) cache.Cache {
	enabled, maxItems := cacheLRUSettings(cfg)
	if !enabled {
		return store
	}
	tiered, err := cache.NewTieredStore(store, maxItems)
	if err != nil {
		logging.FromContext(ctx).Warn().
			Ctx(ctx).
			Err(err).
			Str("component", "cache").
			Str("operation", "init").
			Msg("in-memory cache tier failed, using BoltDB only")
		return store
	}
	logging.FromContext(ctx).Debug().
		Ctx(ctx).
		Str("component", "cache").
		Str("operation", "init").
		Int("lru_max_items", maxItems).
		Msg("in-memory LRU tier enabled")
	return tiered
}

// resolveCacheDir determines the cache directory using the resolution chain:
// env var (cache.EnvCacheDir) → config setting (cfg.Cost.Cache.Directory) →
// config.GetResolvedProjectDir(). Note that GetResolvedProjectDir already
// returns the full project ".finfocus" path, so no extra ".finfocus" segment
// is appended. If none of these yield a directory, it falls back to ~/.finfocus/cache.
func resolveCacheDir(ctx context.Context, cfg *config.Config) string {
	log := logging.FromContext(ctx)
	if dir := os.Getenv(cache.EnvCacheDir); dir != "" {
		return dir
	}
	if cfg.Cost.Cache.Directory != "" {
		return cfg.Cost.Cache.Directory
	}
	if projectDir := config.GetResolvedProjectDir(); projectDir != "" {
		return projectDir
	}
	homeDir, homeErr := os.UserHomeDir()
	if homeErr != nil {
		// Resolve to an absolute path so BoltDB never lands in an unpredictable CWD.
		abs, absErr := filepath.Abs(filepath.Join(".finfocus", "cache"))
		if absErr != nil {
			abs = filepath.Join(os.TempDir(), "finfocus-cache")
		}
		log.Warn().
			Ctx(ctx).
			Err(homeErr).
			Str("component", "cache").
			Str("operation", "init").
			Str("fallback_path", abs).
			Msg("failed to determine home directory, using absolute fallback cache path")
		return abs
	}
	return filepath.Join(homeDir, ".finfocus", "cache")
}

// extractCurrencyFromResults determines a canonical currency for a set of cost results.
// It scans results for the first non-empty currency and returns that currency along with
// a boolean indicating whether more than one distinct non-empty currency was observed.
// If no result contains a currency, it returns defaultCurrency and false.
//
// Parameters:
//   - results: slice of CostResult to inspect for currency information.
//
// Returns:
//   - string: the chosen currency (first non-empty found or defaultCurrency if none found).
//   - bool: true if multiple distinct non-empty currencies were detected, false otherwise.
func extractCurrencyFromResults(results []engine.CostResult) (string, bool) {
	currency := ""
	mixedCurrencies := false

	for _, r := range results {
		if r.Currency != "" {
			if currency == "" {
				currency = r.Currency
			} else if r.Currency != currency {
				mixedCurrencies = true
				break
			}
		}
	}

	if currency == "" {
		currency = defaultCurrency
	}

	return currency, mixedCurrencies
}

// printTimingOutput writes a brief timing summary to stderr via cmd when the output
// format is a table. It writes the number of resources analyzed, the elapsed time
// since start, and the resources-per-second rate. If the output format is not table
// (for example JSON or NDJSON), the function does nothing.
func printTimingOutput(cmd *cobra.Command, start time.Time, resourceCount int, output string) {
	if engine.OutputFormat(output) != engine.OutputTable {
		return
	}
	elapsed := time.Since(start)
	throughput := 0.0
	if elapsed.Seconds() > 0 {
		throughput = float64(resourceCount) / elapsed.Seconds()
	}
	cmd.PrintErrf("\nAnalyzed %d resources in %.1fs (%.1f resources/sec)\n",
		resourceCount, elapsed.Seconds(), throughput)
}

// evaluateBudgetStatus evaluates budgets and renders budget status output.
func evaluateBudgetStatus(cmd *cobra.Command, spend budgetSpend, overrides BudgetFlagOverrides) error {
	return evaluateBudgetStatusWithRender(cmd, spend, true, overrides)
}

// evaluateBudgetStatusForOutput evaluates budgets and renders the budget status
// banner only for table output: the banner is human text, and appending it to a
// JSON/NDJSON payload would make the payload unparseable.
func evaluateBudgetStatusForOutput(
	cmd *cobra.Command,
	spend budgetSpend,
	output string,
	overrides BudgetFlagOverrides,
) error {
	render := engine.OutputFormat(config.GetOutputFormat(output)) == engine.OutputTable
	return evaluateBudgetStatusWithRender(cmd, spend, render, overrides)
}

// evaluateBudgetStatusWithoutRender evaluates budgets for exit-code behavior
// without rendering budget status output.
func evaluateBudgetStatusWithoutRender(cmd *cobra.Command, spend budgetSpend, overrides BudgetFlagOverrides) error {
	return evaluateBudgetStatusWithRender(cmd, spend, false, overrides)
}

// evaluateBudgetStatusWithRender evaluates budgets and optionally renders status output.
// Budget alert notifications are sent after evaluation and before the exit
// check, even when rendering the banner failed; they never change the returned error.
func evaluateBudgetStatusWithRender(
	cmd *cobra.Command,
	spend budgetSpend,
	render bool,
	overrides BudgetFlagOverrides,
) error {
	currency, mixedCurrencies := extractCurrencyFromResults(spend.Results)
	if mixedCurrencies {
		return nil
	}

	var (
		budgetResult *BudgetRenderResult
		budgetErr    error
	)
	if render {
		scopeFilter := getBudgetScopeFilter(cmd)
		budgetResult, budgetErr = renderBudgetWithScope(cmd, spend, currency, scopeFilter, overrides)
	} else {
		budgetResult, budgetErr = evaluateBudgetWithScope(cmd, spend, currency, overrides)
	}
	if budgetResult != nil {
		notifyBudgetAlerts(cmd, budgetResult, currency)
	}

	return checkBudgetExitFromResult(cmd, budgetResult, budgetErr)
}

// createRouterForEngine creates an engine.Router from the user's routing
// configuration. It returns nil when cfg is nil, cfg.Routing is nil, or when
// router creation fails (logged at WARN level). A nil return is safe:
// the engine then offers each resource only to clients that advertise its
// provider, or that advertise no providers.
//
// ctx is used for logging and cancellation.
// cfg is the application config; callers that already hold one should pass it to
// avoid a redundant config.New() call.
// clients are plugin host clients supplied to the router builder.
func createRouterForEngine(ctx context.Context, cfg *config.Config, clients []*pluginhost.Client) engine.Router {
	log := logging.FromContext(ctx)

	if cfg == nil || cfg.Routing == nil {
		return nil
	}

	r, err := router.NewRouter(
		router.WithClients(clients),
		router.WithConfig(cfg.Routing),
	)
	if err != nil {
		log.Warn().Ctx(ctx).Err(err).
			Str("component", "cli").
			Str("operation", "create_router").
			Msg("failed to create router, using advertised-provider matching")
		return nil
	}
	warnUnmatchedRoutes(ctx, r.UnmatchedEntries())

	return router.NewEngineAdapter(r)
}

// warnUnmatchedAdapter warns when no opened plugin answers to the --adapter
// value by install name, catalog alias, or reported name, so a typo does not
// return an empty result silently.
func warnUnmatchedAdapter(ctx context.Context, adapter string, clients []*pluginhost.Client) {
	if adapter == "" {
		return
	}
	for _, client := range clients {
		if client.MatchesName(adapter) {
			return
		}
	}
	logging.FromContext(ctx).Warn().Ctx(ctx).
		Str("component", "cli").
		Str("adapter", adapter).
		Msg("no loaded plugin answers to the --adapter value")
}

// warnUnmatchedRoutes warns about routing entries that refer to no loaded
// plugin, since their restrictions then apply to nothing. An entry naming an
// installed plugin that is not loaded (--adapter narrowed the set, or it
// failed to start, which is logged where it fails) is not warned about.
func warnUnmatchedRoutes(ctx context.Context, unmatched []string) {
	if len(unmatched) == 0 {
		return
	}
	installed := installedPluginNames()
	log := logging.FromContext(ctx)
	for _, name := range unmatched {
		if installed[name] {
			continue
		}
		log.Warn().Ctx(ctx).
			Str("component", "cli").
			Str("operation", "create_router").
			Str("plugin", name).
			Msg("routing entry matches no loaded plugin; its feature and pattern restrictions are not applied")
	}
}

// installedPluginNames returns the install names and catalog aliases of the
// installed plugins, read without launching any. A listing error yields an
// empty set, so every unmatched entry is reported.
func installedPluginNames() map[string]bool {
	names := make(map[string]bool)
	plugins, _, err := registry.NewDefault().ListLatestPlugins()
	if err != nil {
		return names
	}
	for _, plugin := range plugins {
		names[plugin.Name] = true
		for _, alias := range registry.CatalogAliases(plugin.Name) {
			names[alias] = true
		}
	}
	return names
}

// sumTotalCosts returns the sum of TotalCost across all results.
func sumTotalCosts(results []engine.CostResult) float64 {
	return engine.SumActualCosts(results)
}
