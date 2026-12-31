// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus-spec/sdk/go/registry"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine/batch"
	"github.com/rshade/finfocus/internal/engine/cache"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/internal/resourcetype"
)

// HoursPerMonth is the canonical number of hours in a standard business month
// used for all monthly cost projections.
const HoursPerMonth = 730

const (
	hoursPerDay                 = 24
	hoursPerMonth               = HoursPerMonth
	daysPerMonth                = 30    // Approximate days per month
	avgDaysPerMonth             = 30.44 // Accurate average days per month for conversions
	minProviderServiceParts     = 2     // For "provider:service"
	minProviderServiceTypeParts = 3     // For "provider:service:type"
	filterKeyValueParts         = 2     // For "key=value"
	defaultDatabaseMonthlyCost  = 50.0  // Default monthly cost for database resources
	defaultStorageMonthlyCost   = 5.0   // Default monthly cost for storage resources
	defaultComputeMonthlyCost   = 20.0  // Default monthly cost for compute resources
	defaultServiceName          = "default"
	defaultCurrency             = "USD" // Default currency for cost calculations
	batchProcessingThreshold    = 100   // Threshold for enabling batch processing

	// pulumiInternalPrefix identifies Pulumi's internal resource types (e.g.,
	// "pulumi:pulumi:Stack") that should be excluded from cost calculations
	// since they represent framework bookkeeping, not billable cloud resources.
	pulumiInternalPrefix = "pulumi:"

	// matchSourceAutomatic marks plugin matches produced without a router.
	matchSourceAutomatic = "automatic"
	// adapterNone marks placeholder cost results when no plugin or spec provided pricing.
	adapterNone = "none"
	// cachedAdapterSuffix is added to the plugin name of a result read from the cache.
	cachedAdapterSuffix = " (cached)"
	// adapterEstimate marks actual cost results estimated from state.
	adapterEstimate = "estimate"
	// noteNoPricingInfo is the message used for placeholder cost results without pricing data.
	noteNoPricingInfo = "No pricing information available"
	// noteNoActualCostData is the placeholder note when no plugin returned actual cost.
	noteNoActualCostData = "No actual cost data available"
)

const (
	// defaultConcurrencyMultiplier is the default multiplier for NumCPU to determine worker count.
	defaultConcurrencyMultiplier = 2
	// envConcurrencyMultiplier is the environment variable to override the default multiplier.
	envConcurrencyMultiplier = "FINFOCUS_CONCURRENCY_MULTIPLIER"
)

// ContextKey is a custom type for context keys to avoid collisions.
type ContextKey string

const (
	// ContextKeyUtilization is the context key for passing utilization rate.
	ContextKeyUtilization ContextKey = "utilization"

	// Timeout constants for engine operations.
	defaultQueryTimeout = 60 * time.Second // Overall query timeout.
	perResourceTimeout  = 5 * time.Second  // Per-resource calculation timeout.
	minBatchTimeout     = perResourceTimeout
	maxBatchTimeout     = 60 * time.Second
)

var (
	// ErrNoCostData is returned when no cost data is available for a resource.
	ErrNoCostData = errors.New("no cost data available")
	// ErrMixedCurrencies is returned when cross-provider aggregation encounters multiple currencies.
	ErrMixedCurrencies = errors.New("mixed currencies not supported in cross-provider aggregation")
	// ErrInvalidGroupBy is returned when a non-time-based grouping is used for cross-provider aggregation.
	ErrInvalidGroupBy = errors.New("invalid groupBy type for cross-provider aggregation")
	// ErrEmptyResults is returned when aggregation is attempted on empty results.
	ErrEmptyResults = errors.New("empty results provided for aggregation")
	// ErrInvalidDateRange is returned when the end date is before the start date.
	ErrInvalidDateRange = errors.New("invalid date range: end date must be after start date")
)

// SpecLoader is an interface for loading pricing specifications from local YAML files.
type SpecLoader interface {
	LoadSpec(provider, service, sku string) (any, error)
}

// PluginMatch represents a matched plugin from the router.
// This mirrors router.PluginMatch to avoid circular imports.
type PluginMatch struct {
	Client      *pluginhost.Client
	Priority    int
	Fallback    bool
	MatchReason string
	Source      string
}

// Router selects appropriate plugins for resources.
// This interface is implemented by the router package.
type Router interface {
	// SelectPlugins returns plugins that match a resource for a given feature.
	// Results are ordered by priority (highest first).
	SelectPlugins(ctx context.Context, resource ResourceDescriptor, feature string) []PluginMatch

	// ShouldFallback returns true if fallback is enabled for a plugin.
	ShouldFallback(pluginName string) bool
}

// Engine orchestrates cost calculations between plugins and local pricing specifications.
type Engine struct {
	clients               []*pluginhost.Client
	loader                SpecLoader
	cache                 cache.Cache
	history               history.Store          // Optional history store; if nil, no history tracking
	router                Router                 // Optional router; nil uses advertised-provider fallback
	dismissalStore        *config.DismissalStore // Optional dismissal store; if nil, created on demand
	jobs                  int                    // Override worker count; 0 means auto (default)
	pricingSpecFallback   bool                   // GetPricingSpec after a projected-cost miss; default off
	usageProfile          pbc.UsageProfile       // workload hint; zero is no preference
	explainPricing        bool                   // --explain display; does not change the calculated cost
	pricingSpecTimeout    time.Duration          // GetPricingSpec deadline; zero uses perResourceTimeout
	supportsTimeout       time.Duration          // Supports deadline; zero uses perResourceTimeout
	policyPricingTimeout  time.Duration          // policy check pricing deadline; zero uses defaultPolicyPricingTimeout
	policySources         []*pluginhost.Client   // sources a projected diff asks; empty means no policy results
	policyReportTimeout   time.Duration          // limit for policy results in a report; zero uses defaultQueryTimeout
	pricingDiscoveryMu    sync.Mutex             // Guards pricingDiscoveryCache
	pricingDiscoveryCache map[string]PricingDiscovery
	supportsCache         map[supportsCacheKey]supportsResult // Supports() cache, per client
	supportsMu            sync.RWMutex                        // Guards supportsCache
	envDigest             string                              // Identity and settings digest of the cost clients this engine retained
	projectedBasis        config.ProjectedBasis               // list (default) or billed; see WithProjectedBasis
	clock                 func() time.Time                    // nil uses time.Now; tests pin the billed window
	commitments           commitmentIndex                     // contract commitment ends, read once per engine
}

// supportsCacheKey keys a Supports() answer by the client that gave it, so two
// installs reporting one name never share an answer, and by the question
// asked: provider, type, region, SKU, feature[, attrs digest][, penv digest].
type supportsCacheKey struct {
	client *pluginhost.Client
	query  string
}

// supportsResult is the cached answer of a plugin's Supports() RPC.
type supportsResult struct {
	supported bool
	reason    string // decline reason, only set when supported is false
}

// pluginDecline records that a plugin declined to serve a resource via
// Supports(), along with the plugin-provided reason, so the reason can be
// surfaced in placeholder results when no plugin serves the resource.
type pluginDecline struct {
	plugin string
	reason string
}

// New creates a new Engine with the given plugin clients and spec loader.
func New(clients []*pluginhost.Client, loader SpecLoader) *Engine {
	return &Engine{
		clients:   clients,
		loader:    loader,
		cache:     nil, // Cache is optional, set via WithCache
		envDigest: pluginhost.CombinedDigest(clients),
	}
}

// WithCache sets the cache store for the engine.
// This is optional - if not set, no caching will be performed.
func (e *Engine) WithCache(cacheStore cache.Cache) *Engine {
	e.cache = cacheStore
	return e
}

// WithHistory sets the history store for the engine.
// This is optional - if not set, no resource history tracking will be performed.
func (e *Engine) WithHistory(store history.Store) *Engine {
	e.history = store
	return e
}

// WithRouter sets the router for intelligent plugin selection.
// This is optional. When unset, each resource is offered only to clients
// whose advertised providers include its cloud, or that advertise no providers.
func (e *Engine) WithRouter(router Router) *Engine {
	e.router = router
	return e
}

// WithDismissalStore sets the dismissal store for the engine.
// This is optional - if not set, a store is created on demand per call.
func (e *Engine) WithDismissalStore(store *config.DismissalStore) *Engine {
	e.dismissalStore = store
	return e
}

// WithUsageProfile sets the workload hint sent on projected-cost and
// recommendation requests. An unknown value is no preference. The zero value
// leaves the plugin request unset and the cache key unchanged.
func (e *Engine) WithUsageProfile(profile pbc.UsageProfile) *Engine {
	if e == nil {
		return nil
	}
	if !pluginsdk.IsValidUsageProfile(profile) {
		profile = pbc.UsageProfile_USAGE_PROFILE_UNSPECIFIED
	}
	e.usageProfile = profile
	return e
}

// WithJobs sets an explicit worker count override for concurrent operations.
// When jobs > 0, this value is used instead of the auto-calculated worker count.
// When jobs == 0 (default), the auto calculation based on NumCPU is used.
// Negative inputs are normalized to 0 (auto).
func (e *Engine) WithJobs(jobs int) *Engine {
	if jobs < 0 {
		jobs = 0
	}
	e.jobs = jobs
	return e
}

func (e *Engine) getConcurrencyMultiplier() int {
	if val := os.Getenv(envConcurrencyMultiplier); val != "" {
		if i, err := strconv.Atoi(val); err == nil && i > 0 {
			return i
		}
	}
	return defaultConcurrencyMultiplier
}

// checkPluginSupports calls the plugin's Supports() RPC to check if it
// supports the given resource (provider, type, SKU, and region) for the
// requested feature. Returns true if the plugin supports it, or if the RPC
// call fails in a way that is not an explicit validation decline (fail-open
// covers plugins built on finfocus-spec SDKs older than v0.6.2 that don't
// implement Supports yet, Unimplemented, and transient RPC failures). It also
// fails open when the plugin is built on finfocus-spec v0.6.2+ but never
// registered a SupportsProvider: the SDK itself then answers Supported:false
// with pluginsdk.DefaultSupportsNotImplementedReason (see sdk.go), which is
// not a real capability decision and previously caused such plugins to be
// silently dropped from every resource they'd have otherwise served.
//
// codes.InvalidArgument is a decline: the plugin rejected the descriptor, so
// the result is cached as unsupported and no pricing RPC follows. Unavailable,
// DeadlineExceeded, and Canceled stay fail-open and are not cached, because a
// later call may succeed. Other RPC errors, including Unimplemented, stay
// fail-open and are cached as supported.
//
// The returned reason is the plugin's human-readable decline reason; it is
// only non-empty for a genuine decline (Supported:false with a real reason,
// or InvalidArgument), never for any fail-open case.
func (e *Engine) checkPluginSupports(
	ctx context.Context,
	client *pluginhost.Client,
	resource ResourceDescriptor,
	feature string,
) (bool, string) {
	// The same descriptor GetProjectedCost sends, so a region inherited from a
	// referenced resource reaches Supports too. A region-bound plugin that saw an
	// empty region would decline a child it could price.
	descriptor := proto.PrepareProjectedDescriptor(
		ctx, resource.ID, resource.Provider, resource.Type, ConvertToProto(resource.Properties),
		BuildAttributes(ctx, resource.Properties))
	sku, region := descriptor.GetSku(), descriptor.GetRegion()
	keyParts := []string{resource.Provider, resource.Type, region, sku, feature}
	// A plugin may answer from attributes alone, and resources without a SKU
	// or region would otherwise share one answer.
	if suffix := attrsCacheSuffix(descriptor.GetAttributes()); suffix != "" {
		keyParts = append(keyParts, "attrs-"+suffix)
	}
	if client.DeliveredDigest != "" {
		keyParts = append(keyParts, "penv-"+client.DeliveredDigest)
	}
	cacheKey := supportsCacheKey{client: client, query: strings.Join(keyParts, ":")}

	e.supportsMu.RLock()
	if result, ok := e.supportsCache[cacheKey]; ok {
		e.supportsMu.RUnlock()
		return result.supported, result.reason
	}
	e.supportsMu.RUnlock()

	supportsCtx, cancel := context.WithTimeout(ctx, e.supportsDeadline())
	defer cancel()
	resp, err := client.API.Supports(supportsCtx, &pbc.SupportsRequest{
		Resource: &pbc.ResourceDescriptor{
			Provider:     resource.Provider,
			ResourceType: resource.Type,
			Sku:          sku,
			Region:       region,
			Tags:         descriptor.GetTags(),
			Attributes:   descriptor.GetAttributes(),
		},
		Capability: supportsCapability(feature),
	})
	verdict := classifySupports(resp, err)
	switch verdict.kind {
	case supportsKindNotImplemented:
		// The plugin never implemented SupportsProvider; the SDK's generic
		// fallback answered on its behalf, so fail open.
		logging.FromContext(ctx).Debug().
			Str("component", "engine").
			Str("plugin", client.Name).
			Str("resource_type", resource.Type).
			Str("resource_region", region).
			Str("feature", feature).
			Msg("plugin has no Supports implementation, failing open")
	case supportsKindDeclined:
		logging.FromContext(ctx).Debug().
			Str("component", "engine").
			Str("plugin", client.Name).
			Str("resource_type", resource.Type).
			Str("resource_region", region).
			Str("feature", feature).
			Str("reason", verdict.reason).
			Msg("plugin does not support feature, skipping")
	case supportsKindSupported, supportsKindFailOpen, supportsKindInvalidArgument:
	}
	if verdict.cache {
		e.cacheSupportsResult(cacheKey, supportsResult{supported: verdict.supported, reason: verdict.reason})
	}
	return verdict.supported, verdict.reason
}

// supportsCapability maps an engine feature to the capability sent in
// SupportsRequest, so a plugin can answer per operation. The cache key already
// carries the feature, which fixes the capability. BatchCost asks the projected
// question because a projected batch replaces per-resource projected pricing.
// An actual batch routes on BatchCost but checks ActualCosts
// (batchSupportsFeature).
// Features with no capability send UNSPECIFIED, which a plugin answers as
// "any capability", as it did before the field existed.
func supportsCapability(feature string) pbc.PluginCapability {
	switch feature {
	case "ProjectedCosts", batchCostFeature:
		return pbc.PluginCapability_PLUGIN_CAPABILITY_PROJECTED_COSTS
	case actualCostsFeature:
		return pbc.PluginCapability_PLUGIN_CAPABILITY_ACTUAL_COSTS
	case carbonFeature:
		return pbc.PluginCapability_PLUGIN_CAPABILITY_CARBON
	case recommendationsFeature:
		return pbc.PluginCapability_PLUGIN_CAPABILITY_RECOMMENDATIONS
	case pricingSpecFeature:
		return pbc.PluginCapability_PLUGIN_CAPABILITY_PRICING_SPEC
	default:
		return pbc.PluginCapability_PLUGIN_CAPABILITY_UNSPECIFIED
	}
}

type supportsKind int

const (
	supportsKindSupported supportsKind = iota
	supportsKindDeclined
	supportsKindInvalidArgument
	supportsKindNotImplemented
	supportsKindFailOpen
)

type supportsVerdict struct {
	kind      supportsKind
	supported bool
	reason    string
	cache     bool
}

// classifySupports turns a Supports() response or error into a verdict. A
// reason is only set for a genuine decline. Transient RPC failures
// (Unavailable, DeadlineExceeded, Canceled) fail open and are not cached.
func classifySupports(resp *pbc.SupportsResponse, err error) supportsVerdict {
	if err != nil {
		if status.Code(err) == codes.InvalidArgument {
			reason := status.Convert(err).Message()
			if reason == "" {
				reason = err.Error()
			}
			return supportsVerdict{kind: supportsKindInvalidArgument, reason: reason, cache: true}
		}
		return supportsVerdict{
			kind:      supportsKindFailOpen,
			supported: true,
			cache:     !supportsFailureIsTransient(err),
		}
	}
	if resp.GetSupported() {
		return supportsVerdict{kind: supportsKindSupported, supported: true, cache: true}
	}
	if resp.GetReason() == pluginsdk.DefaultSupportsNotImplementedReason {
		return supportsVerdict{kind: supportsKindNotImplemented, supported: true, cache: true}
	}
	return supportsVerdict{kind: supportsKindDeclined, reason: resp.GetReason(), cache: true}
}

// supportsFailureIsTransient reports RPC failures that may succeed on a later
// call. They stay fail-open and are not stored as a supported answer.
func supportsFailureIsTransient(err error) bool {
	code := status.Code(err)
	return code == codes.Unavailable || code == codes.DeadlineExceeded || code == codes.Canceled
}

// cacheSupportsResult stores a Supports() result in the engine's cache.
func (e *Engine) cacheSupportsResult(key supportsCacheKey, result supportsResult) {
	e.supportsMu.Lock()
	defer e.supportsMu.Unlock()
	if e.supportsCache == nil {
		e.supportsCache = make(map[supportsCacheKey]supportsResult)
	}
	e.supportsCache[key] = result
}

const (
	// maxDeclineReasons caps how many plugin decline reasons are appended to a
	// placeholder note, keeping the note readable when many plugins decline.
	maxDeclineReasons = 3
	// maxDeclineReasonLen caps the length of a single decline reason in a
	// placeholder note.
	maxDeclineReasonLen = 160
)

// summarizeDeclines formats collected plugin declines as
// "plugin1: reason1; plugin2: reason2" (or "and N more" past the cap).
func summarizeDeclines(declines []pluginDecline) string {
	parts := declineParts(declines[:min(len(declines), maxDeclineReasons)])
	if len(declines) > maxDeclineReasons {
		parts = append(parts, fmt.Sprintf("and %d more", len(declines)-maxDeclineReasons))
	}
	return strings.Join(parts, "; ")
}

// declineParts formats each decline as "plugin: reason", or the plugin name
// alone when it gave no reason.
func declineParts(declines []pluginDecline) []string {
	var parts []string
	for _, d := range declines {
		if reason := truncateDeclineReason(d.reason); reason == "" {
			parts = append(parts, d.plugin)
		} else {
			parts = append(parts, d.plugin+": "+reason)
		}
	}
	return parts
}

// truncateDeclineReason shortens reason to maxDeclineReasonLen bytes without
// splitting a UTF-8 rune. Reasons that exceed the cap gain a trailing "...".
func truncateDeclineReason(reason string) string {
	if len(reason) <= maxDeclineReasonLen {
		return reason
	}
	cut := maxDeclineReasonLen
	for cut > 0 && !utf8.RuneStart(reason[cut]) {
		cut--
	}
	return reason[:cut] + "..."
}

// declineNotes appends plugin Supports() decline reasons to a placeholder
// note, so users can distinguish "every plugin inspected the resource and
// declined for a specific reason" from "no plugin exists for this type".
// Returns base unchanged when there are no declines.
func declineNotes(base string, declines []pluginDecline) string {
	if len(declines) == 0 {
		return base
	}
	return base + " (declined by " + summarizeDeclines(declines) + ")"
}

// filterUnsupportedPlugins removes plugins that declare they don't support
// the given resource (provider, type, SKU, and region) for the requested
// feature via the Supports() RPC. It also returns the (plugin, reason) pairs
// for every genuine decline so callers can surface them when no plugin ends
// up serving the resource. An InvalidArgument from Supports is a decline.
// Fail-open cases (other RPC errors, unimplemented SupportsProvider) produce
// no decline entries.
func (e *Engine) filterUnsupportedPlugins(
	ctx context.Context,
	matches []PluginMatch,
	resource ResourceDescriptor,
	feature string,
) ([]PluginMatch, []pluginDecline) {
	filtered := make([]PluginMatch, 0, len(matches))
	var declines []pluginDecline
	for _, match := range matches {
		if match.Client == nil || !advertisesFeature(match.Client, feature) {
			continue
		}
		if asksForPrice(feature) && !clientAdvertisesSupportedResource(match.Client, resource) {
			declines = append(declines, pluginDecline{
				plugin: match.Client.Name,
				reason: pluginhost.SupportedResourcesSkipReason,
			})
			continue
		}
		supported, reason := e.checkPluginSupports(ctx, match.Client, resource, feature)
		if supported {
			filtered = append(filtered, match)
			continue
		}
		declines = append(declines, pluginDecline{plugin: match.Client.Name, reason: reason})
	}
	return filtered, declines
}

// asksForPrice reports whether feature is a price lookup. The
// supported_resources hint lists what a plugin prices, so it does not decide
// whether the plugin has carbon data or recommendations for a resource.
func asksForPrice(feature string) bool {
	return feature != carbonFeature && feature != recommendationsFeature
}

// clientAdvertisesSupportedResource checks the plugin's supported_resources
// hint (type, region, and billing mode) before calling Supports. It returns
// true when no hint applies (nil metadata, empty map, missing cloud key, or
// omitted dimension). A resource that names no region is not judged by the
// shell's AWS_REGION. The check belongs here and not in the router: an empty
// route falls back to every client that advertises the provider, including ones
// the routing configuration excluded. Supports remains the final authority.
func clientAdvertisesSupportedResource(client *pluginhost.Client, resource ResourceDescriptor) bool {
	if client == nil || client.Metadata == nil || len(client.Metadata.SupportedResources) == 0 {
		return true
	}
	provider := resourcetype.ExtractProvider(resource.Type)
	if provider == "" {
		provider = resourcetype.NormalizeProvider(resource.Provider)
	}
	region := proto.DeclaredRegion(provider, ConvertToProto(resource.Properties))
	billingMode := extractManifestBillingMode(resource.Properties)
	return client.AdvertisesResource(provider, resource.Type, region, billingMode)
}

// extractManifestBillingMode returns a manifest billing mode from the
// resource's billing_mode or billingMode property, or "" when absent or not a
// recognized manifest billing mode.
func extractManifestBillingMode(props map[string]any) string {
	for _, key := range []string{"billing_mode", "billingMode"} {
		val, ok := props[key]
		if !ok {
			continue
		}
		mode, isStr := val.(string)
		if !isStr || mode == "" {
			continue
		}
		if registry.IsValidManifestBillingMode(mode) {
			return mode
		}
	}
	return ""
}

// advertisesFeature reports whether client may be offered feature: it must
// advertise the capability the Supports request names (supportsCapability),
// so a usage source or a scorer is never asked to price and its decline never
// reaches an unpriced note. pluginhost.Client.AdvertisesCapability holds the
// rule the router shares, including fail-open for a plugin that lists no
// capabilities. Carbon is opt-in: a plugin must list carbon.
func advertisesFeature(client *pluginhost.Client, feature string) bool {
	if feature == carbonFeature {
		return client.HasCapability(capabilityCarbon)
	}
	return client.AdvertisesCapability(supportsCapability(feature))
}

// matchesAdvertisingFeature copies matches whose plugin advertises feature.
// A nil client is kept for the caller to judge.
func matchesAdvertisingFeature(matches []PluginMatch, feature string) []PluginMatch {
	kept := make([]PluginMatch, 0, len(matches))
	for _, match := range matches {
		if match.Client != nil && !advertisesFeature(match.Client, feature) {
			continue
		}
		kept = append(kept, match)
	}
	return kept
}

// clientsAdvertisingProvider keeps clients the all-clients fallback may call.
// A plugin with no metadata, an empty SupportedProviders list, or a "*" or
// blank entry advertises no restriction and is kept. A non-empty list is
// kept when it names the provider extracted from the resource type or, when
// that name differs, ResourceDescriptor.Provider. Terraform labels an
// unmapped type "custom", so a plugin that advertises custom still receives
// it. Names compare through resourcetype.NormalizeProvider, the only alias
// table.
func clientsAdvertisingProvider(
	clients []*pluginhost.Client,
	resource ResourceDescriptor,
) []*pluginhost.Client {
	kept := make([]*pluginhost.Client, 0, len(clients))
	for _, client := range clients {
		if clientAdvertisesResource(client, resource) {
			kept = append(kept, client)
		}
	}
	return kept
}

// clientAdvertisesResource reports whether client may be offered resource.
func clientAdvertisesResource(client *pluginhost.Client, resource ResourceDescriptor) bool {
	fromType := resourcetype.ExtractProvider(resource.Type)
	if clientAdvertisesProvider(client, fromType) {
		return true
	}
	named := resourcetype.NormalizeProvider(resource.Provider)
	if named == "" || named == fromType {
		return false
	}
	return clientAdvertisesProvider(client, named)
}

// clientAdvertisesProvider reports whether client may be offered provider.
// A nil client is kept so later filters see the same set as before this check.
func clientAdvertisesProvider(client *pluginhost.Client, provider string) bool {
	if client == nil || client.Metadata == nil {
		return true
	}
	supported := client.Metadata.SupportedProviders
	if len(supported) == 0 {
		return true
	}
	for _, name := range supported {
		if name == "" || name == "*" {
			return true
		}
		if resourcetype.NormalizeProvider(name) == provider {
			return true
		}
	}
	return false
}

// automaticMatches builds fallback matches. Every match allows fallback.
func automaticMatches(clients []*pluginhost.Client) []PluginMatch {
	matches := make([]PluginMatch, len(clients))
	for i, client := range clients {
		matches[i] = PluginMatch{
			Client:      client,
			Priority:    0,
			Fallback:    true,
			MatchReason: matchSourceAutomatic,
			Source:      matchSourceAutomatic,
		}
	}
	return matches
}

// selectPluginMatchesForResource returns the full PluginMatch list for a resource.
// This includes fallback configuration and priority information for each plugin.
// Plugins that do not advertise the feature are omitted (advertisesFeature).
//
// Parameters:
//   - ctx: Context for cancellation and tracing
//   - resource: The resource to find plugins for
//   - feature: The feature being requested (e.g., "ProjectedCosts", "ActualCosts")
//
// Returns:
//   - []PluginMatch: Matched plugins with metadata, ordered by priority. nil
//     when the resource is intentionally filtered (e.g., internal Pulumi
//     types); an empty non-nil slice when plugins exist but all declined.
//   - []pluginDecline: Supports() decline reasons collected while filtering,
//     so callers can explain why no plugin served the resource.
func (e *Engine) selectPluginMatchesForResource(
	ctx context.Context,
	resource ResourceDescriptor,
	feature string,
) ([]PluginMatch, []pluginDecline) {
	return e.selectPluginMatches(ctx, resource, feature, feature)
}

// selectPluginMatches routes on feature and filters the matches with the
// Supports question for supportsFeature. Batch grouping routes on BatchCost
// and asks the question of the query it serves; every other caller passes the
// same feature twice.
func (e *Engine) selectPluginMatches(
	ctx context.Context,
	resource ResourceDescriptor,
	feature string,
	supportsFeature string,
) ([]PluginMatch, []pluginDecline) {
	log := logging.FromContext(ctx)

	// If no router is configured, offer clients that advertise this provider.
	if e.router == nil {
		// Filter internal Pulumi types when no router is configured
		if IsPulumiInternalType(resource.Type) {
			log.Debug().
				Ctx(ctx).
				Str("component", "engine").
				Str("operation", "select_plugins").
				Str("resource_type", resource.Type).
				Msg("skipping internal Pulumi type (no router)")
			return nil, nil
		}

		candidates := clientsAdvertisingProvider(e.clients, resource)
		log.Debug().
			Ctx(ctx).
			Str("component", "engine").
			Str("operation", "select_plugins").
			Str("resource_type", resource.Type).
			Int("client_count", len(candidates)).
			Msg("no router configured, using clients that advertise the provider")

		return e.filterUnsupportedPlugins(ctx, automaticMatches(candidates), resource, supportsFeature)
	}

	// Use router for intelligent plugin selection
	matches := e.router.SelectPlugins(ctx, resource, feature)
	if len(matches) == 0 {
		// Filter internal Pulumi types — do not fall back to all clients
		if IsPulumiInternalType(resource.Type) {
			log.Debug().
				Ctx(ctx).
				Str("component", "engine").
				Str("operation", "select_plugins").
				Str("resource_type", resource.Type).
				Msg("skipping internal Pulumi type (router returned no matches)")
			return nil, nil
		}

		candidates := clientsAdvertisingProvider(e.clients, resource)
		log.Debug().
			Ctx(ctx).
			Str("component", "engine").
			Str("operation", "select_plugins").
			Str("resource_type", resource.Type).
			Int("client_count", len(candidates)).
			Msg("router returned no matches, falling back to clients that advertise the provider")

		return e.filterUnsupportedPlugins(ctx, automaticMatches(candidates), resource, supportsFeature)
	}

	// filterUnsupportedPlugins drops plugins that do not advertise the
	// feature after this empty check, so an explicit route that names only
	// such a plugin stays empty and does not fall back to every other client.
	log.Debug().
		Ctx(ctx).
		Str("component", "engine").
		Str("operation", "select_plugins").
		Str("resource_type", resource.Type).
		Int("matched_count", len(matches)).
		Msg("router selected plugins")

	return e.filterUnsupportedPlugins(ctx, matches, resource, supportsFeature)
}

func (e *Engine) getWorkerCount(jobCount int) int {
	if jobCount == 0 {
		return 0
	}
	if e.jobs > 0 {
		// Use explicit override, but cap at resource count
		if e.jobs < jobCount {
			return e.jobs
		}
		return jobCount
	}
	numWorkers := min(jobCount, runtime.NumCPU()*e.getConcurrencyMultiplier())
	return numWorkers
}

// GetProjectedCost calculates projected costs for the given resources using plugins or specs.
//
//nolint:gocognit,gocyclo,cyclop,nestif,funlen // Comprehensive cost calculation with batch and per-resource paths.
func (e *Engine) GetProjectedCost(
	ctx context.Context,
	resources []ResourceDescriptor,
) ([]CostResult, error) {
	log := logging.FromContext(ctx)
	start := time.Now()

	// Apply overall query timeout if not already set
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultQueryTimeout)
		defer cancel()
	}

	log.Debug().
		Ctx(ctx).
		Str("component", "engine").
		Str("operation", "get_projected_cost").
		Int("resource_count", len(resources)).
		Int("plugin_count", len(e.clients)).
		Msg("starting projected cost calculation")

	// Validate all resources before processing
	for i, resource := range resources {
		if err := resource.Validate(); err != nil {
			return nil, fmt.Errorf("invalid resource at index %d: %w", i, err)
		}
	}
	ApplyCrossResourceRefs(ctx, resources)

	type job struct {
		index    int
		resource ResourceDescriptor
	}

	type workerResult struct {
		index   int
		results []CostResult
	}

	batchHandled := make(map[int][]CostResult) // index → results for batch-handled resources
	// rateLimitedPlugins records a plugin that rate-limited a batch for a
	// resource. The unary worker must not call that plugin again.
	rateLimitedPlugins := make(map[int]*pluginhost.Client)

	// BatchCostRequest has no usage profile. A set profile must use the unary RPC.
	if e.hasBatchCapableClient() && e.usageProfile == pbc.UsageProfile_USAGE_PROFILE_UNSPECIFIED {
		batchGroups := e.groupResourcesByPlugin(ctx, resources, pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED)
		for _, pluginBatch := range batchGroups {
			if !pluginBatch.hasBatch {
				continue // Non-batch plugins go through per-resource worker pool
			}

			// Pre-check cache: separate cached from uncached
			var uncached []indexedResource
			for _, ir := range pluginBatch.resources {
				if cached := e.tryProjectedCostCache(ctx, ir.resource); cached != nil {
					batchHandled[ir.index] = cached
					continue
				}
				uncached = append(uncached, ir)
			}

			if len(uncached) == 0 {
				continue
			}

			log.Debug().
				Ctx(ctx).
				Str("component", "engine").
				Str("operation", "batch_projected_cost").
				Str("plugin", pluginBatch.plugin.Name).
				Int("total_resources", len(pluginBatch.resources)).
				Int("cached", len(pluginBatch.resources)-len(uncached)).
				Int("uncached", len(uncached)).
				Msg("executing batch projected cost")

			batchResults, batchErr := e.executeBatchForPlugin(
				ctx, pluginBatch.plugin, uncached,
				batchOptions{queryType: pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED},
			)
			if batchErr != nil && ctx.Err() != nil {
				break
			}
			if batchErr != nil {
				// Batch-level error: fall back to per-resource worker pool for all resources
				log.Warn().
					Ctx(ctx).
					Str("component", "engine").
					Str("plugin", pluginBatch.plugin.Name).
					Err(batchErr).
					Int("resource_count", len(uncached)).
					Msg("batch cost failed, falling back to per-resource queries")
				continue
			}

			// Process batch results: successful results are stored and marked handled;
			// errors and skips fall through to the per-resource worker pool.
			// Rate-limited rows stay out of that pool for this plugin.
			for _, br := range batchResults {
				if br.rateLimited {
					rateLimitedPlugins[br.index] = pluginBatch.plugin
					continue
				}
				if br.skip {
					log.Warn().
						Ctx(ctx).
						Str("component", "engine").
						Str("resource_type", resources[br.index].Type).
						Str("resource_id", resources[br.index].ID).
						Msg("resource type unsupported in batch, skipping")
					// Leave unhandled — falls through to per-resource worker pool
					// (same behavior as per-resource validation skip)
					continue
				}
				if br.err != nil {
					log.Warn().
						Ctx(ctx).
						Str("component", "engine").
						Str("resource_type", resources[br.index].Type).
						Str("resource_id", resources[br.index].ID).
						Err(br.err).
						Msg("per-resource error in batch result")
					// Leave unhandled so per-resource worker pool can retry
					continue
				}
				if br.result != nil {
					costResults := []CostResult{*br.result}
					if !hasOnlyPlaceholderResults(costResults) {
						e.storeProjectedCostCache(ctx, resources[br.index], costResults)
					}
					batchHandled[br.index] = costResults
				}
			}
		}
	}

	remainingCount := len(resources) - len(batchHandled)

	numWorkers := e.getWorkerCount(remainingCount)
	if numWorkers == 0 && len(batchHandled) == 0 {
		return []CostResult{}, nil
	}

	jobs := make(chan job, remainingCount)
	resultsChan := make(chan workerResult, remainingCount)
	var wg sync.WaitGroup

	// Worker function
	worker := func() {
		defer wg.Done()
		for j := range jobs {
			// Check context cancellation
			if ctx.Err() != nil {
				return
			}

			resource := j.resource

			// Check projected cost cache before querying plugins
			if cached := e.tryProjectedCostCache(ctx, resource); cached != nil {
				e.enrichProjectedCarbon(ctx, resource, cached)
				resultsChan <- workerResult{index: j.index, results: cached}
				continue
			}

			var resourceResults []CostResult
			var pluginErrs []ErrorDetail
			chainStopped := false

			// Select plugin matches using router (if configured) or all clients
			selectedMatches, declines := e.selectPluginMatchesForResource(ctx, resource, "ProjectedCosts")
			if selectedMatches == nil {
				continue // Resource intentionally filtered (e.g., internal Pulumi type)
			}

			for i, match := range selectedMatches {
				client := match.Client
				if rateLimitedPlugins[j.index] == client {
					pluginErrs = append(pluginErrs, ErrorDetail{
						ResourceType: resource.Type,
						ResourceID:   resource.ID,
						PluginName:   client.Name,
						Error:        fmt.Errorf("plugin call failed: %w", errBatchRateLimited),
						Timestamp:    time.Now(),
					})
					if !match.Fallback {
						chainStopped = true
						break
					}
					if i < len(selectedMatches)-1 {
						log.Info().
							Ctx(ctx).
							Str("component", "engine").
							Str("resource_type", resource.Type).
							Str("failed_plugin", client.Name).
							Str("next_plugin", selectedMatches[i+1].Client.Name).
							Msg("plugin rate limited, falling back to next priority plugin")
					}
					continue
				}
				log.Debug().
					Ctx(ctx).
					Str("component", "engine").
					Str("resource_type", resource.Type).
					Str("resource_id", resource.ID).
					Str("plugin", client.Name).
					Int("priority", match.Priority).
					Msg("querying plugin for projected cost")

				// Each attempt gets its own timeout. A rate-limit wait uses the
				// parent context so the retry is not already out of time.
				result, err := e.projectedFromPlugin(ctx, client, resource, perResourceTimeout)
				if err != nil {
					if ctx.Err() != nil {
						chainStopped = true
						break
					}
					pluginErrs = append(pluginErrs, ErrorDetail{
						ResourceType: resource.Type,
						ResourceID:   resource.ID,
						PluginName:   client.Name,
						Error:        fmt.Errorf("plugin call failed: %w", err),
						Timestamp:    time.Now(),
					})
					// Check if fallback is enabled for this plugin
					if !match.Fallback {
						log.Info().
							Ctx(ctx).
							Str("component", "engine").
							Str("resource_type", resource.Type).
							Str("plugin", client.Name).
							Err(err).
							Msg(stoppedChainMessage(err))
						chainStopped = true
						break // Stop trying more plugins
					}
					// Log fallback event at INFO level per FR-020
					if i < len(selectedMatches)-1 {
						nextPlugin := selectedMatches[i+1].Client.Name
						log.Info().
							Ctx(ctx).
							Str("component", "engine").
							Str("resource_type", resource.Type).
							Str("failed_plugin", client.Name).
							Str("next_plugin", nextPlugin).
							Err(err).
							Msg(fallbackMessage(err))
					} else {
						log.Debug().
							Ctx(ctx).
							Str("component", "engine").
							Str("resource_type", resource.Type).
							Str("plugin", client.Name).
							Err(err).
							Msg("last plugin failed, no more plugins to try")
					}
					continue
				}
				if result != nil {
					log.Debug().
						Ctx(ctx).
						Str("component", "engine").
						Str("resource_type", resource.Type).
						Str("plugin", client.Name).
						Float64("monthly_cost", result.Monthly).
						Msg("plugin returned cost data")
					resourceResults = append(resourceResults, *result)
					break // Use first successful result, matching actual cost behavior
				}
			}

			if len(resourceResults) == 0 {
				resourceResults = append(resourceResults,
					e.projectedFallbackResult(
						ctx, resource, e.fallbackSpecMatches(ctx, resource, chainStopped), declines, pluginErrs,
					))
			}

			// Store successful results in cache (skip placeholder-only results)
			if len(resourceResults) > 0 && !hasOnlyPlaceholderResults(resourceResults) {
				e.storeProjectedCostCache(ctx, resource, resourceResults)
			}

			e.enrichProjectedCarbon(ctx, resource, resourceResults)
			resultsChan <- workerResult{index: j.index, results: resourceResults}
		}
	}

	// Start workers
	if numWorkers > 0 {
		for range numWorkers {
			wg.Add(1)
			go worker()
		}
	}

	// Submit only non-batch-handled resources as jobs
	for i, resource := range resources {
		if _, handled := batchHandled[i]; !handled {
			jobs <- job{index: i, resource: resource}
		}
	}
	close(jobs)

	// Wait for workers in a goroutine to close resultsChan
	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	// Collect worker results
	var collectedResults []workerResult
	for res := range resultsChan {
		collectedResults = append(collectedResults, res)
	}

	// Enrich completed batch prices with the same bounded concurrency as workers.
	e.enrichBatchProjectedCarbon(ctx, resources, batchHandled)

	// Merge batch-handled results into collected results
	for idx, batchRes := range batchHandled {
		if batchRes != nil {
			collectedResults = append(collectedResults, workerResult{index: idx, results: batchRes})
		}
	}

	if ctx.Err() != nil {
		log.Warn().
			Ctx(ctx).
			Str("component", "engine").
			Int("processed", len(collectedResults)).
			Int("total", len(resources)).
			Msg("query timeout reached, returning partial results")
	}

	// Sort by index to preserve order
	sort.Slice(collectedResults, func(i, j int) bool {
		return collectedResults[i].index < collectedResults[j].index
	})

	var results []CostResult
	var resultResources []ResourceDescriptor
	for _, cr := range collectedResults {
		for _, r := range cr.results {
			results = append(results, r)
			resultResources = append(resultResources, resources[cr.index])
		}
	}

	// Before the cancellation check, so a context that ends during a source
	// lookup is reported like one that ends during pricing.
	e.enrichProjectedSources(ctx, resultResources, results)

	if ctx.Err() != nil {
		return results, fmt.Errorf("projected cost calculation cancelled: %w", ctx.Err())
	}

	log.Info().
		Ctx(ctx).
		Str("component", "engine").
		Str("operation", "get_projected_cost").
		Int("result_count", len(results)).
		Dur("duration_ms", time.Since(start)).
		Msg("projected cost calculation complete")

	return results, nil
}

// GetProjectedCostWithErrors calculates projected costs with comprehensive error tracking.
//
//nolint:funlen,gocognit // Parallel implementation requires worker setup
func (e *Engine) GetProjectedCostWithErrors(
	ctx context.Context,
	resources []ResourceDescriptor,
) (*CostResultWithErrors, error) {
	ApplyCrossResourceRefs(ctx, resources)

	type job struct {
		index    int
		resource ResourceDescriptor
	}

	type workerResult struct {
		index   int
		results []CostResult
		errors  []ErrorDetail
	}

	numWorkers := e.getWorkerCount(len(resources))
	if numWorkers == 0 {
		return &CostResultWithErrors{}, nil
	}

	jobs := make(chan job, len(resources))
	resultsChan := make(chan workerResult, len(resources))
	var wg sync.WaitGroup

	worker := func() {
		defer wg.Done()
		for j := range jobs {
			if ctx.Err() != nil {
				return
			}

			resource := j.resource

			// Check projected cost cache before querying plugins
			if cached := e.tryProjectedCostCache(ctx, resource); cached != nil {
				carbonErrors := e.enrichProjectedCarbon(ctx, resource, cached)
				resultsChan <- workerResult{
					index:   j.index,
					results: cached,
					errors:  carbonErrors,
				}
				continue
			}

			var resourceResults []CostResult
			var resourceErrors []ErrorDetail

			// Select plugin matches using router (if configured) or all clients
			selectedMatches, declines := e.selectPluginMatchesForResource(ctx, resource, "ProjectedCosts")
			if selectedMatches == nil {
				continue // Resource intentionally filtered (e.g., internal Pulumi type)
			}

			// Try each selected plugin with fallback chain logic
			fallbackChainBroken := false
			for i, match := range selectedMatches {
				if fallbackChainBroken {
					break
				}

				client := match.Client
				pluginResult, err := e.projectedFromPlugin(ctx, client, resource, 0)
				if err != nil {
					if ctx.Err() != nil {
						fallbackChainBroken = true
						break
					}
					nextPlugin := ""
					if i < len(selectedMatches)-1 {
						nextPlugin = selectedMatches[i+1].Client.Name
					}
					if notePluginFailure(ctx, resource.Type, client.Name, nextPlugin, match.Fallback, err) {
						fallbackChainBroken = true
					}

					// Track error
					resourceErrors = append(resourceErrors, ErrorDetail{
						ResourceType: resource.Type,
						ResourceID:   resource.ID,
						PluginName:   client.Name,
						Error:        fmt.Errorf("plugin call failed: %w", err),
						Timestamp:    time.Now(),
					})
					continue
				}
				if pluginResult != nil {
					engineResult := *pluginResult
					resourceResults = append(resourceResults, engineResult)
					break // Use first successful result, matching actual cost behavior
				}
			}

			if len(resourceResults) == 0 {
				resourceResults = append(
					resourceResults,
					e.projectedFallbackResult(
						ctx,
						resource,
						e.fallbackSpecMatches(ctx, resource, fallbackChainBroken),
						declines,
						resourceErrors,
					),
				)
			}

			// Store successful results in cache (skip placeholder-only results)
			if len(resourceResults) > 0 && !hasOnlyPlaceholderResults(resourceResults) {
				e.storeProjectedCostCache(ctx, resource, resourceResults)
			}

			resourceErrors = append(resourceErrors, e.enrichProjectedCarbon(ctx, resource, resourceResults)...)
			resultsChan <- workerResult{
				index:   j.index,
				results: resourceResults,
				errors:  resourceErrors,
			}
		}
	}

	for range numWorkers {
		wg.Add(1)
		go worker()
	}

	for i, resource := range resources {
		jobs <- job{index: i, resource: resource}
	}
	close(jobs)

	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	var collectedResults []workerResult
	for res := range resultsChan {
		collectedResults = append(collectedResults, res)
	}

	sort.Slice(collectedResults, func(i, j int) bool {
		return collectedResults[i].index < collectedResults[j].index
	})

	finalResult := &CostResultWithErrors{
		Results: []CostResult{},
		Errors:  []ErrorDetail{},
	}

	var resultResources []ResourceDescriptor
	for _, cr := range collectedResults {
		for _, r := range cr.results {
			finalResult.Results = append(finalResult.Results, r)
			resultResources = append(resultResources, resources[cr.index])
		}
		finalResult.Errors = append(finalResult.Errors, cr.errors...)
	}

	e.enrichProjectedSources(ctx, resultResources, finalResult.Results)

	if ctx.Err() != nil {
		return finalResult, ctx.Err()
	}
	return finalResult, nil
}

// GetActualCost retrieves historical actual costs from plugins for the specified time range.
func (e *Engine) GetActualCost(
	ctx context.Context,
	resources []ResourceDescriptor,
	from, to time.Time,
) ([]CostResult, error) {
	return e.GetActualCostWithOptions(ctx, ActualCostRequest{
		Resources: resources,
		From:      from,
		To:        to,
	})
}

// GetActualCostWithOptions retrieves actual costs with advanced filtering, grouping, and time range options.
// Matches are ranked the same way as GetActualCostWithOptionsAndErrors: billed, then unspecified, then estimated.
// A billed batch result is final, and so is a pre-flight validation placeholder, which no other plugin
// can price differently. Any other batch result is that plugin's answer, and the search continues.
//
//nolint:funlen,gocognit,gocyclo,cyclop,nestif // Comprehensive cost calculation with batch and per-resource paths.
func (e *Engine) GetActualCostWithOptions(
	ctx context.Context,
	request ActualCostRequest,
) ([]CostResult, error) {
	log := logging.FromContext(ctx)
	start := time.Now()
	adapterAllows := e.adapterFilter(request.Adapter)

	// Apply overall query timeout if not already set
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultQueryTimeout)
		defer cancel()
	}

	log.Debug().
		Ctx(ctx).
		Str("component", "engine").
		Str("operation", "get_actual_cost").
		Int("resource_count", len(request.Resources)).
		Str("from", request.From.Format("2006-01-02")).
		Str("to", request.To.Format("2006-01-02")).
		Str("group_by", request.GroupBy).
		Msg("starting actual cost calculation")

	// Validate resource types before cache lookup
	if err := validateActualCostResourceTypes(request.Resources); err != nil {
		return nil, err
	}
	request = e.prepareActualRequest(request)
	request.Resources = withReferencedInputs(ctx, request.Resources)

	// Check actual cost cache after validation
	if cached := e.tryActualCostCache(ctx, request); cached != nil {
		dropDailyObservations(cached, request.RetainDailyObservations)
		log.Debug().Ctx(ctx).Str("component", "engine").
			Msg("returning cached actual cost results")
		return cached, nil
	}

	type job struct {
		index    int
		resource ResourceDescriptor
	}

	type workerResult struct {
		index        int
		result       *CostResult
		partialError error
	}

	batchHandled := make(map[int]*CostResult) // index → billed batch result, which ends the search
	// rateLimitedPlugins records a plugin that rate-limited a batch for a
	// resource. The unary worker must not call that plugin again. Any other
	// batch failure leaves the resource to the per-resource worker pool.
	// A batch result that is neither billed nor a validation failure stays in
	// verdicts. The worker ranks it with the later plugins instead of treating
	// it as the only answer.
	rateLimitedPlugins := make(map[int]*pluginhost.Client)
	verdicts := e.batchActualCosts(ctx, request)
	for idx, verdict := range verdicts {
		switch {
		case verdict.result != nil && isFinalBatchResult(verdict.result):
			batchHandled[idx] = verdict.result
		case errors.Is(verdict.err, errBatchRateLimited):
			rateLimitedPlugins[idx] = verdict.plugin
		}
	}

	remainingCount := len(request.Resources) - len(batchHandled)

	numWorkers := e.getWorkerCount(remainingCount)
	if numWorkers == 0 && len(batchHandled) == 0 {
		return []CostResult{}, nil
	}

	jobs := make(chan job, remainingCount)
	resultsChan := make(chan workerResult, remainingCount)
	var wg sync.WaitGroup

	worker := func() {
		defer wg.Done()
		for j := range jobs {
			if ctx.Err() != nil {
				return
			}

			resource := j.resource

			// Filter by tags if specified
			if len(request.Tags) > 0 && !MatchesTags(resource, request.Tags) {
				log.Debug().
					Ctx(ctx).
					Str("component", "engine").
					Str("resource_type", resource.Type).
					Str("resource_id", resource.ID).
					Msg("resource filtered out by tags")
				resultsChan <- workerResult{index: j.index, result: nil}
				continue
			}

			var resourceResult *CostResult
			var partialErr error
			// noData is a plugin that returned no rows. It blocks the cache
			// only when no plugin answers.
			var noData error
			var bestRank int

			// Select plugin matches using router (if configured) or all clients
			selectedMatches, declines := e.selectPluginMatchesForResource(ctx, resource, actualCostsFeature)
			if selectedMatches == nil {
				// Send nil result to preserve index alignment in resultsChan.
				// Downstream consumers expect one result per worker slot; the
				// nil signals that this resource was intentionally filtered
				// (e.g., internal Pulumi type) and is excluded when results
				// are collected.
				resultsChan <- workerResult{index: j.index, result: nil}
				continue
			}

			fallbackChainBroken := false
			for i, match := range selectedMatches {
				if fallbackChainBroken {
					break
				}

				client := match.Client

				// Apply explicit adapter filter if specified
				if !adapterAllows(client) {
					continue
				}
				if rateLimitedPlugins[j.index] == client {
					limitErr := fmt.Errorf("plugin %s: %w", client.Name, errBatchRateLimited)
					if partialErr == nil {
						partialErr = limitErr
					} else {
						partialErr = errors.Join(partialErr, limitErr)
					}
					if !match.Fallback {
						break
					}
					if i < len(selectedMatches)-1 {
						log.Info().
							Ctx(ctx).
							Str("component", "engine").
							Str("resource_type", resource.Type).
							Str("failed_plugin", client.Name).
							Str("next_plugin", selectedMatches[i+1].Client.Name).
							Msg("plugin rate limited, falling back to next priority plugin")
					}
					continue
				}

				log.Debug().
					Ctx(ctx).
					Str("component", "engine").
					Str("resource_type", resource.Type).
					Str("resource_id", resource.ID).
					Str("plugin", client.Name).
					Int("priority", match.Priority).
					Msg("querying plugin for actual cost")

				// Each attempt gets its own timeout. A rate-limit wait uses the
				// parent context so the retry is not already out of time.
				// A batch verdict replaces that plugin's unary call.
				var result *CostResult
				var err error
				if verdicts[j.index].answers(client) && verdicts[j.index].result != nil {
					result, err = verdicts[j.index].outcome()
				} else {
					result, err = e.actualFromPlugin(ctx, client, resource, request, perResourceTimeout)
				}
				if err != nil {
					if ctx.Err() != nil {
						break
					}
					// Check if fallback is enabled for this plugin
					if !match.Fallback {
						log.Info().
							Ctx(ctx).
							Str("component", "engine").
							Str("resource_type", resource.Type).
							Str("plugin", client.Name).
							Err(err).
							Msg(stoppedChainMessage(err))
						fallbackChainBroken = true
					} else if i < len(selectedMatches)-1 {
						// Log fallback event at INFO level per FR-020
						nextPlugin := selectedMatches[i+1].Client.Name
						log.Info().
							Ctx(ctx).
							Str("component", "engine").
							Str("resource_type", resource.Type).
							Str("failed_plugin", client.Name).
							Str("next_plugin", nextPlugin).
							Err(err).
							Msg(fallbackMessage(err))
					}

					// No rows is not a failure once any plugin has answered,
					// including when this plugin was asked first.
					if isNoActualCostData(err) {
						if resourceResult == nil {
							newErr := fmt.Errorf("plugin %s: %w", client.Name, err)
							if noData == nil {
								noData = newErr
							} else {
								noData = errors.Join(noData, newErr)
							}
						}
						continue
					}

					newErr := fmt.Errorf("plugin %s: %w", client.Name, err)
					if partialErr == nil {
						partialErr = newErr
					} else {
						partialErr = errors.Join(partialErr, newErr)
					}
					continue
				}
				if result != nil {
					log.Debug().
						Ctx(ctx).
						Str("component", "engine").
						Str("resource_type", resource.Type).
						Str("plugin", client.Name).
						Float64("total_cost", result.TotalCost).
						Msg("plugin returned actual cost data")
					candidate := copyActualResult(result)
					rank := actualProvenanceRank(candidate.Provenance)
					if resourceResult != nil && rank >= bestRank {
						continue
					}
					resourceResult = candidate
					bestRank = rank
					if rank == actualProvenanceBilledRank {
						break
					}
				}
			}

			// Keep a no-rows failure only when nothing answered. A later price
			// drops it so the request can be cached.
			if resourceResult == nil && noData != nil {
				if partialErr == nil {
					partialErr = noData
				} else {
					partialErr = errors.Join(partialErr, noData)
				}
			}

			// If no plugin provided data, create a placeholder result
			if resourceResult == nil {
				log.Warn().
					Ctx(ctx).
					Str("component", "engine").
					Str("resource_type", resource.Type).
					Str("resource_id", resource.ID).
					Msg("no actual cost data available from plugins")

				resourceResult = &CostResult{
					ResourceType: resource.Type,
					ResourceID:   resource.ID,
					Adapter:      adapterNone,
					Currency:     defaultCurrency,
					TotalCost:    0,
					Notes:        declineNotes(noteNoActualCostData, declines),
					StartDate:    request.From,
					EndDate:      request.To,
					CostPeriod:   FormatPeriod(request.From, request.To),
				}
			}

			resultsChan <- workerResult{index: j.index, result: resourceResult, partialError: partialErr}
		}
	}

	// Start workers
	if numWorkers > 0 {
		for range numWorkers {
			wg.Add(1)
			go worker()
		}
	}

	// Submit only non-batch-handled resources as jobs
	for i, resource := range request.Resources {
		if _, handled := batchHandled[i]; !handled {
			jobs <- job{index: i, resource: resource}
		}
	}
	close(jobs)

	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	var collectedResults []workerResult
	var partialErrors []error

	for res := range resultsChan {
		collectedResults = append(collectedResults, res)
		if res.partialError != nil {
			partialErrors = append(partialErrors, res.partialError)
		}
	}

	// Merge batch-handled results into collected results
	for idx, batchRes := range batchHandled {
		if batchRes != nil {
			collectedResults = append(collectedResults, workerResult{index: idx, result: batchRes})
		}
	}

	if ctx.Err() != nil {
		log.Warn().
			Ctx(ctx).
			Str("component", "engine").
			Int("processed", len(collectedResults)).
			Int("total", len(request.Resources)).
			Msg("query timeout reached, returning partial results")
		return nil, fmt.Errorf("actual cost calculation cancelled: %w", ctx.Err())
	}

	sort.Slice(collectedResults, func(i, j int) bool {
		return collectedResults[i].index < collectedResults[j].index
	})

	var results []CostResult
	for _, cr := range collectedResults {
		if cr.result != nil {
			stampCloudResource(cr.result, request.Resources[cr.index].Properties)
			results = append(results, *cr.result)
		}
	}
	dropDailyObservations(results, request.RetainDailyObservations)

	// Log partial errors
	if len(partialErrors) > 0 {
		log.Warn().
			Ctx(ctx).
			Str("component", "engine").
			Int("error_count", len(partialErrors)).
			Msg("some plugins returned errors during actual cost calculation")
	}

	// Store results in cache only when no partial errors occurred
	if len(partialErrors) == 0 {
		e.storeActualCostCache(ctx, request, results)
	}

	log.Info().
		Ctx(ctx).
		Str("component", "engine").
		Str("operation", "get_actual_cost").
		Int("result_count", len(results)).
		Dur("duration_ms", time.Since(start)).
		Msg("actual cost calculation complete")

	return results, nil
}

// GetActualCostWithOptionsAndErrors retrieves actual costs with comprehensive error tracking.
// It returns results for all resources (with placeholders for failures) and aggregated error details.
func (e *Engine) GetActualCostWithOptionsAndErrors(
	ctx context.Context,
	request ActualCostRequest,
) (*CostResultWithErrors, error) {
	type job struct {
		index    int
		resource ResourceDescriptor
	}

	type workerResult struct {
		index  int
		result *CostResult
		errors []ErrorDetail
	}

	// Validate resource types before cache lookup
	if err := validateActualCostResourceTypes(request.Resources); err != nil {
		return nil, err
	}
	request = e.prepareActualRequest(request)
	request.Resources = withReferencedInputs(ctx, request.Resources)

	// Check actual cost cache after validation
	if cached := e.tryActualCostCache(ctx, request); cached != nil {
		dropDailyObservations(cached, request.RetainDailyObservations)
		return &CostResultWithErrors{Results: cached, Errors: []ErrorDetail{}}, nil
	}

	// A batch verdict stands in for that plugin's unary call in the pool.
	verdicts := e.batchActualCosts(ctx, request)

	numWorkers := e.getWorkerCount(len(request.Resources))
	if numWorkers == 0 {
		return &CostResultWithErrors{}, nil
	}

	jobs := make(chan job, len(request.Resources))
	resultsChan := make(chan workerResult, len(request.Resources))
	var wg sync.WaitGroup

	worker := func() {
		for j := range jobs {
			if ctx.Err() != nil {
				return
			}

			if len(request.Tags) > 0 && !MatchesTags(j.resource, request.Tags) {
				resultsChan <- workerResult{index: j.index}
				continue
			}
			resourceResult, errors := e.getActualCostForResource(ctx, j.resource, request, verdicts[j.index])
			resultsChan <- workerResult{index: j.index, result: resourceResult, errors: errors}
		}
	}

	for range numWorkers {
		wg.Go(worker)
	}

	for i, resource := range request.Resources {
		jobs <- job{index: i, resource: resource}
	}
	close(jobs)

	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	collectedResults := make([]workerResult, len(request.Resources))
	for res := range resultsChan {
		collectedResults[res.index] = res
	}

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	result := &CostResultWithErrors{
		Results: []CostResult{},
		Errors:  []ErrorDetail{},
	}

	fetched := make([]*CostResult, len(request.Resources))
	for i, cr := range collectedResults {
		if cr.result != nil {
			stampCloudResource(cr.result, request.Resources[i].Properties)
			result.Results = append(result.Results, *cr.result)
		}
		fetched[i] = cr.result
		result.Errors = append(result.Errors, cr.errors...)
	}
	e.recordActualCosts(ctx, request, fetched)

	// Day buckets are for daily collection. Other callers get the results they
	// always had, and their cache entries carry no buckets.
	dropDailyObservations(result.Results, request.RetainDailyObservations)

	// Store results in cache only when no errors occurred
	e.storeActualCostCacheIfClean(ctx, request, result)

	return result, nil
}

// stampCloudResource records which cloud resource an actual cost was asked for.
func stampCloudResource(result *CostResult, properties map[string]any) {
	result.CloudIdentity = cloudIdentity(properties)
	result.CloudARN = cloudARN(properties)
}

// dropDailyObservations clears the plugin day buckets, and the cloud identity
// that names their owner, unless the caller, a daily collection, asked to
// retain them.
func dropDailyObservations(results []CostResult, retain bool) {
	if retain {
		return
	}
	for i := range results {
		results[i].DailyObservations = nil
		results[i].CloudIdentity, results[i].CloudARN = "", ""
	}
}

// estimateForPostingBill is the state estimate that replaces a bill with no
// settled day, which reads low. It is nil when the bill stays. A $0 estimate
// only means there is no usage to price, and the part already billed is the
// better figure.
func (e *Engine) estimateForPostingBill(
	ctx context.Context, resource ResourceDescriptor, request ActualCostRequest, bill *CostResult,
) *CostResult {
	if request.SkipStateEstimate || bill.Provenance != CostProvenanceBilled || !hasNoSettledTime(request, resource) {
		return nil
	}
	estimate := e.tryStateBasedEstimation(ctx, resource, request)
	if estimate == nil || estimate.TotalCost <= 0 {
		return nil
	}
	return estimate
}

// getActualCostForResource processes a single resource for actual cost with error tracking.
// When batch answers a plugin, its verdict replaces that plugin's unary call and
// is ranked with the other matches. Matches are already in priority order.
// A billed result ends the search. An estimated result does not: the estimate
// fills the gap until a bill exists. Equal rank keeps the earlier match.
// Projected cost does not use this rank.
//
//nolint:gocognit,funlen // Cost calculation with fallback chain requires multiple nested conditions.
func (e *Engine) getActualCostForResource(
	ctx context.Context,
	resource ResourceDescriptor,
	request ActualCostRequest,
	batch actualBatchVerdict,
) (*CostResult, []ErrorDetail) {
	adapterAllows := e.adapterFilter(request.Adapter)
	var errors []ErrorDetail
	// noData is a plugin that returned no rows. It is a failure only when no
	// plugin answers. A later price drops it, so the resource is not marked failed.
	var noData []ErrorDetail
	var resourceResult *CostResult
	var bestRank int
	log := logging.FromContext(ctx)

	// Select plugin matches using router (if configured) or all clients
	selectedMatches, declines := e.selectPluginMatchesForResource(ctx, resource, actualCostsFeature)
	if selectedMatches == nil {
		return nil, nil // Resource intentionally filtered (e.g., internal Pulumi type)
	}
	fallbackChainBroken := false
	for i, match := range selectedMatches {
		if fallbackChainBroken {
			break
		}

		client := match.Client

		// Apply explicit adapter filter if specified
		if !adapterAllows(client) {
			continue
		}

		var costResult *CostResult
		var err error
		if batch.answers(client) {
			costResult, err = batch.outcome()
		} else {
			costResult, err = e.actualFromPlugin(ctx, client, resource, request, 0)
		}
		costResult, err = postedResult(request, resource, costResult, err)
		if isNotMarkedBilled(err) {
			// An answer the billed basis leaves out is not a plugin failure, so
			// a match without fallback does not stop the search for a bill.
			noData = keepNoActualCostData(noData, resource, client.Name, err, resourceResult != nil)
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			nextPlugin := ""
			if i < len(selectedMatches)-1 {
				nextPlugin = selectedMatches[i+1].Client.Name
			}
			if notePluginFailure(ctx, resource.Type, client.Name, nextPlugin, match.Fallback, err) {
				fallbackChainBroken = true
			}

			// No rows is not a failure once any plugin has answered, including
			// when this plugin was asked first. A real failure stays.
			if isNoActualCostData(err) {
				noData = keepNoActualCostData(noData, resource, client.Name, err, resourceResult != nil)
				continue
			}

			errors = append(errors, ErrorDetail{
				ResourceType: resource.Type,
				ResourceID:   resource.ID,
				PluginName:   client.Name,
				Error:        fmt.Errorf("plugin call failed: %w", err),
				Timestamp:    time.Now(),
			})
			continue
		}
		if costResult == nil {
			continue
		}
		candidate := copyActualResult(costResult)
		rank := actualProvenanceRank(candidate.Provenance)
		if resourceResult != nil && rank >= bestRank {
			continue
		}
		resourceResult = candidate
		bestRank = rank
		if rank == actualProvenanceBilledRank {
			break
		}
	}

	if resourceResult == nil {
		errors = append(errors, noData...)
	}

	if resourceResult != nil {
		if estimate := e.estimateForPostingBill(ctx, resource, request, resourceResult); estimate != nil {
			return estimate, errors
		}
		// If the plugin returned $0 actual cost with no breakdown, try state-based
		// estimation as a fallback. The plugin may not have billing data (e.g. AWS
		// Cost Explorer returns $0 for some resource types) but we can still estimate
		// cost from the projected hourly rate × uptime. A window price keeps the
		// plugin total, including zero.
		// A billed $0 is the bill. An estimate or an unset $0 with no breakdown
		// can still be replaced by the state estimate, which is the gap filler
		// when no plugin has a better result.
		if !request.SkipStateEstimate && resourceResult.TotalCost == 0 && len(resourceResult.Breakdown) == 0 &&
			resourceResult.Provenance != CostProvenanceBilled {
			stateResult := e.tryStateBasedEstimation(ctx, resource, request)
			if stateResult != nil && stateResult.TotalCost > 0 {
				log.Debug().Ctx(ctx).
					Str("component", "engine").
					Str("operation", "get_actual_cost").
					Str("resource_type", resource.Type).
					Str("resource_id", resource.ID).
					Float64("estimated_cost", stateResult.TotalCost).
					Msg("plugin returned $0 actual cost, using state-based estimation")
				return stateResult, errors
			}
		}
		return resourceResult, errors
	}

	// Try state-based cost estimation as fallback. Window pricing skips it so a
	// missing plugin total is unpriced rather than a projected month.
	if !request.SkipStateEstimate {
		if stateResult := e.tryStateBasedEstimation(ctx, resource, request); stateResult != nil {
			return stateResult, errors
		}
	}

	// Without --fallback-estimate, warn and skip resources with no cost data.
	// This avoids polluting output with misleading $0 results.
	if !request.FallbackEstimate {
		warn := log.Warn().Ctx(ctx).
			Str("component", "engine").
			Str("operation", "get_actual_cost").
			Str("resource_type", resource.Type).
			Str("resource_id", resource.ID)
		if len(declines) > 0 {
			warn = warn.Str("decline_reasons", summarizeDeclines(declines))
		}
		warn.Msg("no actual cost data available (use --fallback-estimate to include $0 placeholders)")
		return nil, errors
	}

	// Create placeholder result (gated behind --fallback-estimate)
	notes := noteNoActualCostData
	if len(errors) > 0 {
		notes = "ERROR: " + truncateDeclineReason(errors[0].Error.Error())
	} else {
		notes = declineNotes(notes, declines)
	}

	return &CostResult{
		ResourceType: resource.Type,
		ResourceID:   resource.ID,
		Adapter:      adapterNone,
		Currency:     defaultCurrency,
		TotalCost:    0,
		Confidence:   ConfidenceUnknown,
		Notes:        notes,
		StartDate:    request.From,
		EndDate:      request.To,
		CostPeriod:   FormatPeriod(request.From, request.To),
	}, errors
}

// tryStateBasedEstimation attempts to calculate costs using state-based estimation.
// The rate is the projected monthly cost over HoursPerMonth: a projected
// result's Hourly is the plugin's unit_price, which is in the plugin's billing
// unit and not always hourly. A resource that did not exist before the window
// ends gets $0 over the requested window.
// Returns nil if state-based estimation is not possible for this resource,
// including when no plugin returns a projected price.
func (e *Engine) tryStateBasedEstimation(
	ctx context.Context,
	resource ResourceDescriptor,
	request ActualCostRequest,
) *CostResult {
	log := logging.FromContext(ctx)

	created, extractErr := ExtractCreatedTimestamp(resource)
	if extractErr != nil {
		log.Debug().Ctx(ctx).Str("resource_id", resource.ID).Err(extractErr).
			Msg("cannot extract created timestamp, skipping state-based estimation")
		return nil
	}

	if created.IsZero() {
		return nil
	}

	ref := time.Now()
	if !request.To.IsZero() && request.To.Before(time.Now()) {
		ref = request.To
	}

	projected, rateErr := e.projectedResultForEstimate(ctx, resource)
	if rateErr != nil {
		log.Debug().Ctx(ctx).Str("resource_id", resource.ID).Err(rateErr).
			Msg("cannot get projected cost for state-based estimation")
		return nil
	}
	hourlyRate := projected.Monthly / HoursPerMonth

	isExternal := IsExternalResource(resource)
	if !created.Before(ref) {
		return estimateCreatedAfterWindow(resource, request.From, ref, isExternal)
	}

	start := created
	if !request.From.IsZero() && request.From.After(created) {
		start = request.From
	}

	stateCost := CalculateStateCost(StateCostInput{
		Resource:   resource,
		HourlyRate: hourlyRate,
		CreatedAt:  start,
		IsExternal: isExternal,
	}, ref)

	notes := stateCost.Notes
	if notes != "" {
		notes += "; " + UptimeAssumptionNote
	} else {
		notes = UptimeAssumptionNote
	}

	return &CostResult{
		ResourceType: resource.Type,
		ResourceID:   resource.ID,
		Adapter:      adapterEstimate,
		Currency:     defaultCurrency,
		Monthly:      projected.Monthly,
		Hourly:       hourlyRate,
		TotalCost:    stateCost.TotalCost,
		Confidence:   DetermineConfidence(false, isExternal),
		Notes:        notes,
		StartDate:    start,
		EndDate:      ref,
		CostPeriod:   FormatPeriod(start, ref),
	}
}

// estimateCreatedAfterWindow is the $0 state estimate over [from, ref] for a
// resource that did not exist before ref. Monthly stays 0: readers such as
// formatCostDisplay and calculateCostForPeriod show Monthly in place of a $0
// TotalCost, which would report a run rate as spend in the window.
func estimateCreatedAfterWindow(resource ResourceDescriptor, from, ref time.Time, isExternal bool) *CostResult {
	notes := noteCreatedAfterWindow
	if isExternal {
		notes += "; " + noteImportedResource
	}
	return &CostResult{
		ResourceType: resource.Type,
		ResourceID:   resource.ID,
		Adapter:      adapterEstimate,
		Currency:     defaultCurrency,
		Confidence:   DetermineConfidence(false, isExternal),
		Notes:        notes,
		StartDate:    from,
		EndDate:      ref,
		CostPeriod:   FormatPeriod(from, ref),
	}
}

// projectedResultForEstimate returns the first projected result a matching
// plugin gives for a resource. A $0 month is a price and is returned as is.
func (e *Engine) projectedResultForEstimate(
	ctx context.Context,
	resource ResourceDescriptor,
) (*CostResult, error) {
	matches, _ := e.selectPluginMatchesForResource(ctx, resource, "ProjectedCosts")
	for _, match := range matches {
		if ctx.Err() != nil {
			break
		}
		// Actual cost's projected lookup must not carry a planning hint.
		costResult, err := retryRateLimited(ctx, 0, func(attemptCtx context.Context) (*CostResult, error) {
			return e.getProjectedCostFromPlugin(
				attemptCtx, match.Client, resource, pbc.UsageProfile_USAGE_PROFILE_UNSPECIFIED,
			)
		})
		if err != nil {
			continue
		}
		if costResult != nil {
			return costResult, nil
		}
	}
	return nil, errors.New("no plugin returned projected cost")
}

func (e *Engine) getProjectedCostFromPlugin(
	ctx context.Context,
	client *pluginhost.Client,
	resource ResourceDescriptor,
	profile pbc.UsageProfile,
) (*CostResult, error) {
	// Try to get pricing from plugin first
	req := &proto.GetProjectedCostRequest{
		Resources: []*proto.ResourceDescriptor{
			{
				ID:         resource.ID,
				Type:       resource.Type,
				Provider:   resource.Provider,
				Properties: ConvertToProto(resource.Properties),
				Attributes: BuildAttributes(ctx, resource.Properties),
			},
		},
		UsageProfile: profile,
	}

	// Note: Utilization from ctx (ContextKeyUtilization) is available for future use
	// when adapter supports passing it via gRPC metadata.

	resp, err := client.API.GetProjectedCost(ctx, req)
	if err != nil {
		return nil, pluginStatusError(err)
	}
	if resp == nil || len(resp.Results) == 0 || resp.Results[0] == nil {
		return nil, ErrNoCostData
	}

	return mapProtoCostResultToEngine(resource, client.Name, resp.Results[0]), nil
}

// pluginRPCError renders a plugin's gRPC status as "<Code>: <message>"
// (e.g. "InvalidArgument: region is required for GetProjectedCost") instead of
// "rpc error: code = ... desc = ...", and keeps the status for status.Code.
type pluginRPCError struct {
	st *status.Status
}

func (e *pluginRPCError) Error() string {
	return e.st.Code().String() + ": " + e.st.Message()
}

func (e *pluginRPCError) GRPCStatus() *status.Status {
	return e.st
}

// pluginStatusError wraps a gRPC status error in pluginRPCError; other errors,
// such as [context.DeadlineExceeded], pass through unchanged.
func pluginStatusError(err error) error {
	st, ok := status.FromError(err)
	if !ok {
		return err
	}
	return &pluginRPCError{st: st}
}

func (e *Engine) getProjectedCostFromSpec(
	ctx context.Context,
	resource ResourceDescriptor,
) *CostResult {
	service := extractService(resource.Type)
	sku := extractSKU(resource)

	spec := e.loadSpecWithFallback(ctx, resource.Provider, service, sku)
	if spec == nil {
		return nil
	}

	monthly, hourly := calculateCostsFromSpec(spec, resource)
	return e.createSpecBasedResult(resource, spec, monthly, hourly)
}

func (e *Engine) loadSpecWithFallback(
	ctx context.Context,
	provider, service, sku string,
) *PricingSpec {
	// Try provider-service-sku pattern first
	if sku != "" {
		if spec := e.tryLoadSpec(ctx, provider, service, sku); spec != nil {
			return spec
		}
	}

	// Fallback to provider-service-default pattern
	if spec := e.tryLoadSpec(ctx, provider, service, defaultServiceName); spec != nil {
		return spec
	}

	// Last resort: try common resource patterns
	commonSKUs := []string{"standard", "basic"}
	for _, commonSKU := range commonSKUs {
		if spec := e.tryLoadSpec(ctx, provider, service, commonSKU); spec != nil {
			return spec
		}
	}

	return nil
}

func (e *Engine) tryLoadSpec(ctx context.Context, provider, service, sku string) *PricingSpec {
	if loader, ok := e.loader.(interface {
		LoadSpecWithContext(ctx context.Context, provider, service, sku string) (any, error)
	}); ok {
		specData, err := loader.LoadSpecWithContext(ctx, provider, service, sku)
		if err != nil {
			return nil
		}
		if spec, isSpec := specData.(*PricingSpec); isSpec {
			return spec
		}
		return nil
	}

	specData, err := e.loader.LoadSpec(provider, service, sku)
	if err != nil {
		return nil
	}
	if spec, isSpec := specData.(*PricingSpec); isSpec {
		return spec
	}
	return nil
}

func (e *Engine) createSpecBasedResult(
	resource ResourceDescriptor,
	spec *PricingSpec,
	monthly, hourly float64,
) *CostResult {
	return &CostResult{
		ResourceType: resource.Type,
		ResourceID:   resource.ID,
		Adapter:      "local-spec",
		Currency:     spec.Currency,
		Monthly:      monthly,
		Hourly:       hourly,
		Notes: fmt.Sprintf(
			"Calculated from local spec: %s-%s-%s",
			spec.Provider,
			spec.Service,
			spec.SKU,
		),
		Breakdown: map[string]float64{
			"base_cost": monthly,
		},
	}
}

func (e *Engine) getActualCostFromPlugin(
	ctx context.Context,
	client *pluginhost.Client,
	resource ResourceDescriptor,
	from, to time.Time,
) (*CostResult, error) {
	req := &proto.GetActualCostRequest{
		ResourceIDs:  []string{resource.ID},
		StartTime:    from.Unix(),
		EndTime:      to.Unix(),
		Properties:   withoutRefInputs(resource.Properties),
		Provider:     resource.Provider,
		ResourceType: resource.Type,
		Resource: &proto.ResourceDescriptor{
			ID:         resource.ID,
			Type:       resource.Type,
			Provider:   resource.Provider,
			Properties: ConvertToProto(resource.Properties),
			Attributes: BuildAttributes(ctx, resource.Properties),
		},
	}

	resp, err := client.API.GetActualCost(ctx, req)
	if err != nil {
		return nil, pluginStatusError(err)
	}

	if len(resp.Results) == 0 {
		return nil, ErrNoCostData
	}

	result := resp.Results[0]
	var sustainability map[string]SustainabilityMetric
	if len(result.Sustainability) > 0 {
		sustainability = make(map[string]SustainabilityMetric, len(result.Sustainability))
		for key, metric := range result.Sustainability {
			sustainability[key] = SustainabilityMetric{Value: metric.Value, Unit: metric.Unit}
		}
	}
	cost := &CostResult{
		ResourceType:      resource.Type,
		ResourceID:        resource.ID,
		Adapter:           client.Name,
		Currency:          result.Currency,
		TotalCost:         result.TotalCost,
		DailyObservations: observationsFromProto(result.Observations),
		Breakdown:         result.CostBreakdown,
		Sustainability:    sustainability,
		ExpiresAt:         result.ExpiresAt,
		Provenance:        costProvenanceFromProto(result.Provenance),
		marked:            result.Marked,
	}
	// The caller passes the plugin window. actualFromPlugin applies the
	// requested window, including a calculated tail, on top of this.
	applyActualSettlement(cost, resource, ActualCostRequest{From: from, To: to}, from, to)
	return cost, nil
}

func observationsFromProto(points []proto.ActualCostPoint) []DailyObservation {
	if len(points) == 0 {
		return nil
	}
	out := make([]DailyObservation, len(points))
	for i, point := range points {
		out[i] = DailyObservation{
			Timestamp:     point.Timestamp,
			Cost:          point.Cost,
			Currency:      point.Currency,
			Estimated:     point.Provenance == pbc.CostProvenance_COST_PROVENANCE_ESTIMATED,
			Billed:        point.Provenance == pbc.CostProvenance_COST_PROVENANCE_BILLED,
			Source:        point.Source,
			CommitmentIDs: point.CommitmentIDs,
		}
	}
	return out
}

// deriveActualCostWindow computes the rate fields and the note for a plugin
// window that is already the whole requested window. Daily costs stay empty
// unless the caller has day buckets; settleActualCost owns that rule.
func deriveActualCostWindow(
	totalCost float64, from, to time.Time,
) (float64, float64, []float64, string) {
	settled := settleActualCost(actualSettlement{
		Total:         totalCost,
		RequestedFrom: from,
		RequestedTo:   to,
		CoveredFrom:   from,
		CoveredTo:     to,
	})
	return settled.Monthly, settled.Hourly, settled.DailyCosts, settled.Notes
}

// ConvertToProto converts a map[string]interface{} to map[string]string for gRPC.
// Every top-level key is still the collapsed ConvertValueToString value, except
// credential-like keys and Pulumi secrets, which are never sent to a plugin.
// Nested maps and arrays also contribute dotted scalar keys (sku.capacity,
// rootBlockDevice.0.volumeType). EstimateCost does not use this function.
func ConvertToProto(properties map[string]any) map[string]string {
	result := make(map[string]string)
	tagProps := properties
	if _, ok := properties["terraform:unknownProperties"]; ok {
		tagProps = make(map[string]any, len(properties)-1)
		for key, value := range properties {
			if key != "terraform:unknownProperties" {
				tagProps[key] = value
			}
		}
	}
	for k, v := range tagProps {
		if isRefInputsKey(k) || isCredentialKey(k) || history.IsPulumiSecret(v) {
			continue
		}
		result[k] = ConvertValueToString(v)
	}
	addDottedTags(result, tagProps)
	return result
}

// ConvertValueToString converts an interface{} value to a string representation.
// It handles nested maps and slices that may come from protobuf Struct conversions.
// A Pulumi secret converts to "", and credential-like keys and secrets inside a
// map or slice are left out, so the text never carries a secret's plaintext or
// ciphertext.
//
//nolint:gocognit // Complexity is inherent to handling multiple types in a type switch
func ConvertValueToString(v any) string {
	if v == nil || history.IsPulumiSecret(v) {
		return ""
	}
	v = withoutCredentials(v)

	switch val := v.(type) {
	case string:
		return val
	case float64:
		// Protobuf numbers are always float64
		// Check if it's actually an integer
		if val == float64(int64(val)) {
			return strconv.FormatInt(int64(val), 10)
		}
		return strconv.FormatFloat(val, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(val)
	case map[string]any:
		// Try common nested patterns from protobuf Struct
		// Pattern 1: {"value": "..."} - common in Pulumi outputs
		if value, ok := val["value"]; ok {
			return ConvertValueToString(value)
		}
		// Pattern 2: {"id": "..."} - common for resource references
		if id, ok := val["id"]; ok {
			return ConvertValueToString(id)
		}
		// Pattern 3: {"name": "..."} - common for named resources
		if name, ok := val["name"]; ok {
			return ConvertValueToString(name)
		}
		// Pattern 4: Single key map - extract the value
		if len(val) == 1 {
			for _, innerVal := range val {
				return ConvertValueToString(innerVal)
			}
		}
		// Fallback: convert to string representation
		return fmt.Sprintf("%v", val)
	case []any:
		// For arrays, try to extract first element if single-element array
		if len(val) == 1 {
			return ConvertValueToString(val[0])
		}
		// For multi-element arrays, join as comma-separated
		if len(val) > 0 {
			parts := make([]string, len(val))
			for i, elem := range val {
				parts[i] = ConvertValueToString(elem)
			}
			return strings.Join(parts, ",")
		}
		return ""
	default:
		return fmt.Sprintf("%v", v)
	}
}

// withoutCredentials copies maps and slices at any depth without
// credential-like keys and Pulumi secret values. Other values are returned as is.
func withoutCredentials(v any) any {
	switch typed := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			if isCredentialKey(key) || history.IsPulumiSecret(item) {
				continue
			}
			out[key] = withoutCredentials(item)
		}
		return out
	case []any:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			if history.IsPulumiSecret(item) {
				continue
			}
			out = append(out, withoutCredentials(item))
		}
		return out
	default:
		return v
	}
}

func extractService(resourceType string) string {
	// Extract service from resource type like "aws:ec2/instance:Instance" -> "ec2"
	parts := strings.Split(resourceType, ":")
	if len(parts) >= minProviderServiceParts {
		servicePath := parts[1]
		// Handle service/type format (e.g., "ec2/instance" -> "ec2")
		if slashPos := strings.Index(servicePath, "/"); slashPos > 0 {
			return servicePath[:slashPos]
		}
		return servicePath
	}
	return defaultServiceName
}

func extractSKU(resource ResourceDescriptor) string {
	// Try to extract SKU from resource properties first
	if sku := extractSKUFromProperties(resource.Properties); sku != "" {
		return sku
	}

	// Fallback to extracting from resource type
	return extractSKUFromType(resource.Type)
}

func extractSKUFromProperties(properties map[string]any) string {
	if properties == nil {
		return ""
	}

	skuKeys := []string{"instanceType", "sku", "size", "type"}
	for _, key := range skuKeys {
		if skuStr, found := getStringProperty(properties, key); found {
			return skuStr
		}
	}
	return ""
}

func extractSKUFromType(resourceType string) string {
	parts := strings.Split(resourceType, ":")
	if len(parts) >= minProviderServiceTypeParts {
		return strings.ToLower(parts[2])
	}
	return ""
}

func getStringProperty(properties map[string]any, key string) (string, bool) {
	if sku, ok := properties[key]; ok {
		if skuStr, isStr := sku.(string); isStr {
			return skuStr, true
		}
	}
	return "", false
}

func calculateCostsFromSpec(spec *PricingSpec, resource ResourceDescriptor) (float64, float64) {
	// Try to extract cost information from spec pricing
	if spec.Pricing != nil {
		if monthlyRate, hourlyRate, found := tryExtractCostsFromPricing(spec.Pricing, resource); found {
			return monthlyRate, hourlyRate
		}
	}

	// Ultimate fallback - conservative estimate based on resource type
	monthly := getDefaultMonthlyByType(resource.Type)
	hourly := monthly / hoursPerMonth
	return monthly, hourly
}

func tryExtractCostsFromPricing(
	pricing map[string]any,
	resource ResourceDescriptor,
) (float64, float64, bool) {
	// Try direct monthly estimate first
	if monthly, hourly, found := tryMonthlyEstimate(pricing); found {
		return monthly, hourly, true
	}

	// Try hourly rates
	if monthly, hourly, found := tryHourlyRates(pricing); found {
		return monthly, hourly, true
	}

	// Try storage-based pricing
	if monthly, hourly, found := tryStoragePricing(pricing, resource); found {
		return monthly, hourly, true
	}

	// Fallback to any numeric value
	return tryFallbackNumericValue(pricing)
}

func tryMonthlyEstimate(pricing map[string]any) (float64, float64, bool) {
	if monthlyFloat, ok := getFloatFromPricing(pricing, "monthlyEstimate"); ok {
		monthly := monthlyFloat
		hourly := monthly / hoursPerMonth
		return monthly, hourly, true
	}
	return 0, 0, false
}

// tryHourlyRates attempts to extract an hourly rate from the given pricing map
// and derives a monthly estimate from it.
//
// The function looks for known hourly keys ("onDemandHourly", "hourlyRate") and,
// if found, returns the computed monthly cost (hourly * hoursPerMonth), the
// hourly rate, and true. If no hourly rate is present, it returns 0, 0, false.
//
// pricing: a map of pricing fields keyed by string; values are expected to contain
// numeric float64 entries for hourly rates.
//
// Returns the monthly estimate, the hourly rate, and a boolean indicating whether
// a valid hourly rate was found.
func tryHourlyRates(pricing map[string]any) (float64, float64, bool) {
	hourlyKeys := []string{"onDemandHourly", "hourlyRate"}
	for _, key := range hourlyKeys {
		if hourlyFloat, ok := getFloatFromPricing(pricing, key); ok {
			hourly := hourlyFloat
			monthly := hourly * hoursPerMonth
			return monthly, hourly, true
		}
	}
	return 0, 0, false
}

// tryStoragePricing determines monthly and hourly costs for a storage resource when
// pricing contains a per-GB-per-month value.
//
// It returns the computed monthly cost (sizeGB * pricePerGBMonth), the hourly
// equivalent (monthly divided by hoursPerMonth), and `true` if both a storage size
// and a `pricePerGBMonth` numeric value were available. If the resource lacks a
// size or the pricing does not contain `pricePerGBMonth` as a float64, it returns
// zeros and `false`.
func tryStoragePricing(
	pricing map[string]any,
	resource ResourceDescriptor,
) (float64, float64, bool) {
	sizeGB, hasSize := getStorageSize(resource)
	if !hasSize {
		return 0, 0, false
	}

	if priceFloat, ok := getFloatFromPricing(pricing, "pricePerGBMonth"); ok {
		monthly := sizeGB * priceFloat
		hourly := monthly / hoursPerMonth
		return monthly, hourly, true
	}
	return 0, 0, false
}

func tryFallbackNumericValue(pricing map[string]any) (float64, float64, bool) {
	for _, value := range pricing {
		if floatValue, ok := value.(float64); ok && floatValue > 0 {
			monthly := floatValue * hoursPerMonth // Assume it's hourly
			hourly := floatValue
			return monthly, hourly, true
		}
	}
	return 0, 0, false
}

func getFloatFromPricing(pricing map[string]any, key string) (float64, bool) {
	if value, ok := pricing[key]; ok {
		if floatValue, isFloat := value.(float64); isFloat {
			return floatValue, true
		}
	}
	return 0, false
}

func getDefaultMonthlyByType(resourceType string) float64 {
	resourceTypeLower := strings.ToLower(resourceType)
	switch {
	case strings.Contains(resourceTypeLower, "database") ||
		strings.Contains(resourceTypeLower, "rds") ||
		strings.Contains(resourceTypeLower, ":db:") ||
		strings.Contains(resourceTypeLower, "sql"):
		return defaultDatabaseMonthlyCost
	case strings.Contains(resourceTypeLower, "storage") ||
		strings.Contains(resourceTypeLower, "s3"):
		return defaultStorageMonthlyCost
	default:
		return defaultComputeMonthlyCost
	}
}

func getStorageSize(resource ResourceDescriptor) (float64, bool) {
	if resource.Properties == nil {
		return 0, false
	}

	// Check common size property names
	sizeKeys := []string{"size", "sizeGb", "volumeSize", "allocatedStorage"}
	for _, key := range sizeKeys {
		if value, ok := resource.Properties[key]; ok {
			if size, parsed := parseFloatValue(value); parsed {
				return size, true
			}
		}
	}

	return 0, false
}

// parseFloatValue attempts to convert value to a float64.
// It accepts a float64, an int (converted to float64), or a numeric string.
// It returns the converted float64 and true on success, or 0 and false if conversion fails.
func parseFloatValue(value any) (float64, bool) {
	if sizeFloat, ok := value.(float64); ok {
		return sizeFloat, true
	}
	if sizeInt, ok := value.(int); ok {
		return float64(sizeInt), true
	}
	if sizeStr, ok := value.(string); ok {
		// Try to parse size from string
		if parsed, err := strconv.ParseFloat(sizeStr, 64); err == nil {
			return parsed, true
		}
	}
	return 0, false
}

// AggregateResults aggregates a slice of CostResult into an AggregatedResults summary.
//
// AggregateResults computes total monthly and hourly costs, and builds maps of monthly
// costs grouped by provider, service, and adapter. The returned AggregatedResults
// contains the original Resources slice and a CostSummary populated with:
//   - Currency: taken from the first result (or defaultCurrency when input is empty).
//   - TotalMonthly and TotalHourly: summed across all results.
//   - ByProvider, ByService, ByAdapter: maps of monthly totals keyed by provider, service,
//     and adapter respectively.
//
// If the input slice is empty, AggregateResults returns an AggregatedResults with an
// AggregateResults aggregates a slice of CostResult into an AggregatedResults summary.
//
// If results is empty, it returns an AggregatedResults with zero totals, empty maps,
// an empty Resources slice, and Currency set to defaultCurrency. For a non-empty
// input, totals (TotalMonthly, TotalHourly) are summed across results, ByProvider,
// ByService, and ByAdapter maps accumulate monthly totals, Currency is taken from the
// first result, and Resources contains the original input slice.
func AggregateResults(results []CostResult) *AggregatedResults {
	if len(results) == 0 {
		return &AggregatedResults{
			Summary: CostSummary{
				Currency:   defaultCurrency,
				ByProvider: make(map[string]float64),
				ByService:  make(map[string]float64),
				ByAdapter:  make(map[string]float64),
				Resources:  []CostResult{},
			},
			Resources: []CostResult{},
		}
	}

	summary := CostSummary{
		Currency:   results[0].Currency, // Use currency from first result
		ByProvider: make(map[string]float64),
		ByService:  make(map[string]float64),
		ByAdapter:  make(map[string]float64),
		Resources:  results,
	}

	for _, result := range results {
		// Aggregate totals
		summary.TotalMonthly += result.Monthly
		summary.TotalHourly += result.Hourly

		// Aggregate by provider
		provider := resourcetype.ExtractProvider(result.ResourceType)
		summary.ByProvider[provider] += result.Monthly

		// Aggregate by service
		service := extractService(result.ResourceType)
		summary.ByService[service] += result.Monthly

		// Aggregate by adapter
		summary.ByAdapter[result.Adapter] += result.Monthly
	}
	summary.Spot = SpotExposureFromCosts(results)

	return &AggregatedResults{
		Summary:   summary,
		Resources: results,
	}
}

// extractStringProperty returns the first non-empty string value found in properties for the supplied keys,
// checked in the order they are provided. It returns an empty string if none of the keys exist or none map to
// a non-empty string.
func extractStringProperty(properties map[string]any, keys ...string) string {
	for _, key := range keys {
		if v, ok := properties[key]; ok {
			if s, isStr := v.(string); isStr && s != "" {
				return s
			}
		}
	}
	return ""
}

// FilterResources selects resources that match the provided filter expression.
// The filter is a single key=value expression (for example "provider=aws" or "tag:env=prod").
// An empty filter returns the input slice unchanged.
// The returned slice contains only the resources that satisfy the filter.
func FilterResources(resources []ResourceDescriptor, filter string) []ResourceDescriptor {
	if filter == "" {
		return resources
	}

	var filtered []ResourceDescriptor
	for _, resource := range resources {
		if matchesFilter(resource, filter) {
			filtered = append(filtered, resource)
		}
	}
	return filtered
}

// ValidateFilter validates the syntax of a filter expression.
// It returns an error if the filter is malformed: missing '=' separator,
// or if either the key or value is empty (for example: `type=aws:ec2/instance` or `tag:env=prod`).
func ValidateFilter(filter string) error {
	if filter == "" {
		return nil
	}
	parts := strings.SplitN(filter, "=", filterKeyValueParts)
	if len(parts) != filterKeyValueParts {
		return errors.New(
			"invalid filter syntax: expected 'key=value' (e.g., 'type=aws:ec2/instance' or 'tag:env=prod')",
		)
	}
	if strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return errors.New("filter key and value must be non-empty")
	}
	return nil
}

// matchesFilter reports whether the given resource satisfies the simple filter expression.
// The filter must be in the form "key=value". If the filter is empty or malformed, the
// function returns true (resource is included).
//
// Matching is case-insensitive and uses substring matching (contains).
// Supported builtin keys:
//   - "type": matches against ResourceDescriptor.Type
//   - "provider": matches the provider extracted from the type
//   - "service": matches the service extracted from the type
//   - "id": matches ResourceDescriptor.ID
//
// Any other key is evaluated against the resource's properties via matchesProperties.
func matchesFilter(resource ResourceDescriptor, filter string) bool {
	// Parse filter format like "type=aws:ec2/instance" or "provider=aws"
	parts := strings.SplitN(filter, "=", filterKeyValueParts)
	if len(parts) != filterKeyValueParts {
		return true // Invalid filter, include all
	}

	key := strings.ToLower(strings.TrimSpace(parts[0]))
	value := strings.ToLower(strings.TrimSpace(parts[1]))

	switch key {
	case "type":
		return strings.Contains(strings.ToLower(resource.Type), value)
	case "provider":
		return resourcetype.ExtractProvider(resource.Type) == resourcetype.NormalizeProvider(value)
	case "service":
		service := extractService(resource.Type)
		return strings.Contains(strings.ToLower(service), value)
	case "id":
		return strings.Contains(strings.ToLower(resource.ID), value)
	default:
		return matchesProperties(resource, key, value)
	}
}

// matchesProperties reports whether the properties of resource match the provided key and value.
// It performs case-insensitive comparisons. If key has the prefix "tag:", the prefix is removed
// and the function searches the "tags" or "labels" property (map or aws-native list form). The value is
// matched as a case-insensitive substring of the property's string representation or of a map
// entry's string value.
// resource: the resource whose Properties map is inspected.
// key: the property key to match; may be prefixed with "tag:" to force searching tags/labels.
// value: the substring to search for within the property's value.
// Returns true if a matching property or tag/label entry is found, false otherwise.
func matchesProperties(resource ResourceDescriptor, key, value string) bool {
	if resource.Properties == nil {
		return false
	}

	propKey := key
	if after, ok := strings.CutPrefix(key, "tag:"); ok {
		propKey = after
	}

	for k, v := range resource.Properties {
		if strings.ToLower(k) == propKey {
			if strings.Contains(strings.ToLower(fmt.Sprintf("%v", v)), value) {
				return true
			}
		}
	}
	return slices.ContainsFunc(resourceTagSets(resource), func(tags map[string]string) bool {
		return matchInMap(tags, propKey, value)
	})
}

// resourceTagSets returns the tags a tag selector matches against: one map
// for each "tags" or "labels" property (any case), read through
// history.TagMap, so the map form and the aws-native list form both count and
// credential-named keys and Pulumi secret values never do.
func resourceTagSets(resource ResourceDescriptor) []map[string]string {
	var sets []map[string]string
	for k, v := range resource.Properties {
		if kl := strings.ToLower(k); kl == "tags" || kl == "labels" {
			sets = append(sets, history.TagMap(v))
		}
	}
	return sets
}

// matchInMap reports whether m contains an entry whose key equals propKey (case-insensitive)
// and whose value contains value as a substring (case-insensitive).
//
// propKey and value are matched against the map contents in a case-insensitive manner; if a
// matching key is found and its stringified value contains the provided value, the function
// returns true, otherwise it returns false.
func matchInMap(m map[string]string, propKey, value string) bool {
	for mk, mv := range m {
		if strings.ToLower(mk) == propKey && strings.Contains(strings.ToLower(mv), value) {
			return true
		}
	}
	return false
}

// MatchesTags reports whether the resource carries every tag in tags, with
// the key and the value matched exactly. It reads the same tags and labels as
// the --filter tag:key=value selector (resourceTagSets). A top-level property
// that only shares a tag's name does not match.
func MatchesTags(resource ResourceDescriptor, tags map[string]string) bool {
	if len(tags) == 0 {
		return true
	}

	sets := resourceTagSets(resource)
	for key, expectedValue := range tags {
		if !slices.ContainsFunc(sets, func(set map[string]string) bool {
			value, ok := set[key]
			return ok && value == expectedValue
		}) {
			return false
		}
	}
	return true
}

// FormatPeriod labels the length of the window from..to with its largest unit
// (days, hours, or minutes) followed by the next smaller unit when that part is
// not zero, for example "10 days", "1 day 12 hours", "6 hours", or
// "2 hours 30 minutes". Smaller remainders are dropped. A positive window
// shorter than a minute is "under 1 minute"; an empty or reversed one is
// "0 minutes".
func FormatPeriod(from, to time.Time) string {
	d := to.Sub(from)
	if d <= 0 {
		return countUnit(0, "minute")
	}
	if d < time.Minute {
		return "under 1 minute"
	}

	const day = hoursPerDay * time.Hour
	switch {
	case d >= day:
		return joinUnits(int(d/day), "day", int(d%day/time.Hour), "hour")
	case d >= time.Hour:
		return joinUnits(int(d/time.Hour), "hour", int(d%time.Hour/time.Minute), "minute")
	default:
		return countUnit(int(d/time.Minute), "minute")
	}
}

func joinUnits(major int, majorUnit string, minor int, minorUnit string) string {
	if minor == 0 {
		return countUnit(major, majorUnit)
	}
	return countUnit(major, majorUnit) + " " + countUnit(minor, minorUnit)
}

func countUnit(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return strconv.Itoa(n) + " " + unit + "s"
}

// DisplayActualResults prepares per-resource actual rows for a listing.
// Daily and monthly rows stay per resource so period aggregation can read
// each one. Other groupings are GroupResults, in group-key order.
func DisplayActualResults(results []CostResult, groupBy GroupBy) []CostResult {
	if groupBy == GroupByNone || groupBy.IsTimeBasedGrouping() {
		return results
	}
	return (&Engine{}).GroupResults(results, groupBy)
}

// GroupResults groups cost results by the specified grouping strategy.
// A group of one row keeps that row. Groups are returned in key order.
func (e *Engine) GroupResults(results []CostResult, groupBy GroupBy) []CostResult {
	if groupBy == GroupByNone {
		return results
	}

	groups := make(map[string][]CostResult)

	for _, result := range results {
		var key string
		switch groupBy {
		case GroupByNone:
			// Should not reach here since we return early if GroupByNone
			key = defaultServiceName
		case GroupByResource:
			key = fmt.Sprintf("%s/%s", result.ResourceType, result.ResourceID)
		case GroupByType:
			key = result.ResourceType
		case GroupByProvider:
			key = resourcetype.ExtractProvider(result.ResourceType)
		case GroupByDate:
			key = result.StartDate.Format("2006-01-02")
		case GroupByDaily:
			key = result.StartDate.Format("2006-01-02")
		case GroupByMonthly:
			key = result.StartDate.Format("2006-01")
		default:
			key = defaultServiceName
		}

		groups[key] = append(groups[key], result)
	}

	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	grouped := make([]CostResult, 0, len(keys))
	for _, groupKey := range keys {
		groupResults := groups[groupKey]
		if len(groupResults) == 1 {
			grouped = append(grouped, groupResults[0])
			continue
		}
		grouped = append(grouped, AggregateResultsInternal(groupResults, groupKey))
	}

	return grouped
}

// AggregateResultsInternal aggregates multiple CostResult entries into a single CostResult that represents the grouped resources.
//
// AggregateResultsInternal sums numeric totals (Monthly, Hourly, TotalCost), merges Breakdown maps by summing values for matching keys,
// sums the billed and calculated parts and the daily series (aggregateSettlement), and preserves HistoryImport across
// aggregated entries. The returned result preserves Currency, StartDate, EndDate, and CostPeriod from the first entry, and sets ResourceType
// to the provided groupName, ResourceID to "aggregated-N-resources", Adapter to "aggregated", and Notes to indicate the number of aggregated resources.
//
// Parameters:
//   - results: slice of CostResult entries to aggregate. If empty, an empty CostResult is returned.
//   - groupName: name to assign to the aggregated ResourceType.
//
// Returns:
//
//	The aggregated CostResult combining all provided entries.
func AggregateResultsInternal(results []CostResult, groupName string) CostResult {
	if len(results) == 0 {
		return CostResult{}
	}

	first := results[0]
	aggregated := CostResult{
		ResourceType: groupName,
		ResourceID:   fmt.Sprintf("aggregated-%d-resources", len(results)),
		Adapter:      "aggregated",
		Currency:     first.Currency,
		StartDate:    first.StartDate,
		EndDate:      first.EndDate,
		CostPeriod:   first.CostPeriod,
		Breakdown:    make(map[string]float64),
	}

	for _, result := range results {
		aggregated.HistoryImport = mergeHistoryImportStatus(aggregated.HistoryImport, result.HistoryImport)
		aggregated.Monthly += result.Monthly
		aggregated.Hourly += result.Hourly
		aggregated.TotalCost += result.TotalCost

		// Merge breakdowns
		for key, value := range result.Breakdown {
			aggregated.Breakdown[key] += value
		}
	}
	aggregateSettlement(&aggregated, results)

	aggregated.Notes = fmt.Sprintf("Aggregated costs from %d resources", len(results))
	return aggregated
}

func mergeHistoryImportStatus(dst, src *HistoryImportStatus) *HistoryImportStatus {
	if src == nil {
		return dst
	}
	if dst == nil {
		copied := *src
		return &copied
	}
	dst.Incomplete = dst.Incomplete || src.Incomplete
	if src.UnreadableUpdates > dst.UnreadableUpdates {
		dst.UnreadableUpdates = src.UnreadableUpdates
	}
	return dst
}

// CreateCrossProviderAggregation creates daily/monthly cross-provider aggregation from cost results.
//
// This function aggregates costs across multiple cloud providers and time periods, enabling
// comprehensive cost analysis and reporting. It supports both daily and monthly aggregation
// with built-in currency validation and input validation.
//
// Parameters:
//   - results: Slice of CostResult objects containing cost data from various providers.
//     Each result must have consistent currency and valid date ranges.
//   - groupBy: Must be GroupByDaily or GroupByMonthly. Other grouping types will return ErrInvalidGroupBy.
//
// Returns:
//   - []CrossProviderAggregation: Sorted aggregations by time period, each containing:
//   - Period: Date ("2006-01-02") for daily or month ("2006-01") for monthly
//   - Providers: Map of provider names to their costs for that period
//   - Total: Sum of all provider costs for the period
//   - Currency: Consistent currency across all results
//   - error: Various validation errors:
//   - ErrEmptyResults: If results slice is empty
//   - ErrInvalidGroupBy: If groupBy is not time-based (daily/monthly)
//   - ErrMixedCurrencies: If results contain different currencies
//   - ErrInvalidDateRange: If any result has EndDate before StartDate
//
// Usage Examples:
//
//	// Daily aggregation across AWS and Azure costs
//	results := []CostResult{
//		{ResourceType: "aws:ec2:Instance", TotalCost: 100.0, Currency: "USD", StartDate: jan1, EndDate: jan2},
//		{ResourceType: "azure:compute:VirtualMachine", TotalCost: 150.0, Currency: "USD", StartDate: jan1, EndDate: jan2},
//	}
//	aggregations, err := CreateCrossProviderAggregation(results, GroupByDaily)
//	if err != nil {
//		return fmt.Errorf("aggregation failed: %w", err)
//	}
//	// Result: [{Period: "2024-01-01", Providers: {"aws": 100.0, "azure": 150.0}, Total: 250.0, Currency: "USD"}]
//
//	// Monthly aggregation for cost trend analysis
//	aggregations, err := CreateCrossProviderAggregation(results, GroupByMonthly)
//	// Result: [{Period: "2024-01", Providers: {"aws": 3100.0, "azure": 4650.0}, Total: 7750.0, Currency: "USD"}]
//
// Error Scenarios:
//   - Mixed currencies: Results with different currencies (USD vs EUR) will fail validation
//   - Invalid grouping: Using GroupByResource or GroupByType will return ErrInvalidGroupBy
//   - Date validation: Results with EndDate before StartDate will fail
//   - Empty input: Empty results slice returns ErrEmptyResults
//
// Performance Considerations:
//   - Efficient for datasets up to 10,000 cost results
//   - Memory usage scales linearly with unique time periods
//
// CreateCrossProviderAggregation groups cost results into time-based cross-provider aggregations.
//
// CreateCrossProviderAggregation validates the input results and the provided time-based grouping, ensures all results use a single currency, then groups costs by period (daily or monthly) and provider. It produces a sorted slice of CrossProviderAggregation entries where each entry contains the period string, per-provider totals, the period total, and the common currency.
//
// Parameters:
//   - results: the list of CostResult entries to aggregate.
//   - groupBy: a time-based GroupBy value (daily or monthly) that determines the period granularity.
//
// Returns:
//   - a sorted slice of CrossProviderAggregation entries ordered by period.
//
// CreateCrossProviderAggregation groups a slice of CostResult entries by the specified time period
// and returns cross-provider aggregations for each period sorted by period key.
//
// The function accepts:
//   - results: the cost results to aggregate (must be non-empty).
//   - groupBy: the time-based grouping to apply (daily or monthly).
//
// It validates inputs, enforces that all results use a single currency (empty currency values
// are treated as the package default), and groups costs by period and provider. Each returned
// CrossProviderAggregation contains the period key, per-provider totals, the overall total, and
// the resolved currency.
//
// Possible errors:
//   - ErrEmptyResults if `results` is empty.
//   - ErrInvalidGroupBy if `groupBy` is not a time-based grouping.
//   - ErrInvalidDateRange if any result has an EndDate not after its StartDate.
//
// - the results contain more than one distinct currency (ErrMixedCurrencies).
func CreateCrossProviderAggregation(
	results []CostResult,
	groupBy GroupBy,
) ([]CrossProviderAggregation, error) {
	// Input validation
	if err := validateAggregationInputs(results, groupBy); err != nil {
		return nil, err
	}

	// Validate currency consistency
	if err := validateCurrencyConsistency(results); err != nil {
		return nil, err
	}

	// Group results by time period
	periods, baseCurrency := groupResultsByPeriod(results, groupBy)

	// Convert to sorted aggregations
	aggregations := createSortedAggregations(periods, baseCurrency)

	return aggregations, nil
}

// validateAggregationInputs validates the inputs for cross-provider aggregation.
//
// This function performs comprehensive input validation to ensure cross-provider
// aggregation can proceed safely with valid data.
//
// Parameters:
//   - results: Cost results to validate. Must be non-empty slice.
//   - groupBy: Grouping type. Must be time-based (GroupByDaily or GroupByMonthly).
//
// Returns:
//   - error: Specific validation errors:
//   - ErrEmptyResults: If results slice is empty or nil
//   - ErrInvalidGroupBy: If groupBy is not time-based grouping
//   - ErrInvalidDateRange: If any result has invalid date range (EndDate ≤ StartDate)
//
// Validation Rules:
//  1. Results slice must contain at least one element
//  2. GroupBy must be GroupByDaily or GroupByMonthly (checked via IsTimeBasedGrouping())
//  3. All results with both StartDate and EndDate must have EndDate after StartDate
//  4. Zero dates (time.IsZero()) are allowed and skipped during validation
//
// Usage Example:
//
//	// Validate before aggregation
//	if err := validateAggregationInputs(results, GroupByDaily); err != nil {
//		return fmt.Errorf("invalid aggregation inputs: %w", err)
//
// validateAggregationInputs checks that the inputs for cross-provider aggregation are valid.
// It returns ErrEmptyResults if no results are provided, ErrInvalidGroupBy if the provided
// groupBy is not a time-based grouping, and ErrInvalidDateRange if any result has both
// validateAggregationInputs verifies that the inputs to cross-provider aggregation are valid.
// It returns an error if the results slice is empty, if the provided GroupBy is not a time-based
// grouping, or if any CostResult has both StartDate and EndDate set where EndDate is not after StartDate.
// Parameters:
//   - results: slice of CostResult entries to validate.
//   - groupBy: grouping mode to validate for time-based grouping requirements.
//
// Returns:
//   - nil if all inputs are valid.
//   - ErrEmptyResults if results is empty.
//   - ErrInvalidGroupBy if groupBy is not time-based.
//   - ErrInvalidDateRange if any result has an EndDate that is not after its StartDate.
func validateAggregationInputs(results []CostResult, groupBy GroupBy) error {
	if len(results) == 0 {
		return ErrEmptyResults
	}

	if !groupBy.IsTimeBasedGrouping() {
		return ErrInvalidGroupBy
	}

	// Validate date ranges in results
	for _, result := range results {
		if !result.EndDate.IsZero() && !result.StartDate.IsZero() {
			if !result.EndDate.After(result.StartDate) {
				return ErrInvalidDateRange
			}
		}
	}

	return nil
}

// validateCurrencyConsistency ensures all results use the same currency.
//
// Cross-provider aggregation requires consistent currency to produce meaningful
// cost totals. This function validates that all cost results use the same currency,
// with automatic defaulting to USD for empty currency fields.
//
// Parameters:
//   - results: Slice of CostResult objects to validate for currency consistency.
//
// Returns:
//   - error: Currency validation error:
//   - nil: All results use consistent currency
//   - ErrMixedCurrencies: Results contain different currencies with details
//
// Currency Handling Rules:
//  1. Empty currency strings are automatically treated as USD (defaultCurrency)
//  2. First result's currency (or USD if empty) becomes the baseline
//  3. All subsequent results must match the baseline currency
//  4. Comparison is case-sensitive ("USD" ≠ "usd")
//  5. Empty results slice passes validation (returns nil)
//
// Usage Examples:
//
//	// Valid: All USD currencies
//	results := []CostResult{
//		{Currency: "USD", TotalCost: 100.0},
//		{Currency: "USD", TotalCost: 200.0},
//		{Currency: "", TotalCost: 50.0}, // Treated as USD
//	}
//	err := validateCurrencyConsistency(results) // Returns nil
//
//	// Invalid: Mixed currencies
//	results := []CostResult{
//		{Currency: "USD", TotalCost: 100.0},
//		{Currency: "EUR", TotalCost: 200.0},
//	}
//	err := validateCurrencyConsistency(results)
//	// Returns: ErrMixedCurrencies: found USD and EUR
//
// Error Message Format:
//
// validateCurrencyConsistency checks that all CostResult entries use the same currency.
// It treats an empty currency on any result as the package default currency (`defaultCurrency`).
// If results is empty the function returns nil.
// validateCurrencyConsistency checks that all CostResult entries use the same currency.
// It treats an empty Currency on a result as the package-level defaultCurrency.
// If results is empty or all currencies (after applying the default) match, it returns nil.
// If more than one distinct currency is found, it returns ErrMixedCurrencies wrapped with
// details of the differing currencies.
func validateCurrencyConsistency(results []CostResult) error {
	if len(results) == 0 {
		return nil
	}

	baseCurrency := results[0].Currency
	if baseCurrency == "" {
		baseCurrency = defaultCurrency // Default to USD if empty
	}

	for _, result := range results {
		currency := result.Currency
		if currency == "" {
			currency = defaultCurrency // Default to USD if empty
		}
		if currency != baseCurrency {
			return fmt.Errorf("%w: found %s and %s", ErrMixedCurrencies, baseCurrency, currency)
		}
	}

	return nil
}

// groupResultsByPeriod groups results by time period and returns the base currency.
//
// This function organizes cost results into time-based buckets (daily or monthly)
// and aggregates costs by cloud provider within each period. It forms the core
// data structure for cross-provider cost analysis and reporting.
//
// Parameters:
//   - results: Slice of CostResult objects with valid StartDate fields.
//   - groupBy: Time-based grouping (GroupByDaily or GroupByMonthly).
//
// Returns:
//   - map[string]map[string]float64: Nested map structure:
//   - Outer key: Time period ("2006-01-02" for daily, "2006-01" for monthly)
//   - Inner key: Provider name extracted from ResourceType ("aws", "azure", "gcp")
//   - Inner value: Aggregated cost for that provider in that period
//   - string: Base currency from first result (or USD if first result has empty currency)
//
// Period Formatting:
//   - Daily: "2024-01-15" (YYYY-MM-DD format)
//   - Monthly: "2024-01" (YYYY-MM format)
//
// Cost Calculation Logic:
//  1. Uses TotalCost if available (actual historical costs)
//  2. Falls back to Monthly cost if TotalCost is zero
//  3. For daily grouping, converts monthly estimate to daily (Monthly ÷ 30.44)
//  4. Aggregates multiple results for same provider/period
//
// Provider Extraction:
//   - Extracts from ResourceType: "aws:ec2:Instance" → "aws"
//   - Handles malformed types: "invalid" → "unknown"
//
// Usage Example:
//
//	results := []CostResult{
//		{ResourceType: "aws:ec2:Instance", TotalCost: 100.0, Currency: "USD", StartDate: jan15},
//		{ResourceType: "azure:compute:VM", TotalCost: 150.0, Currency: "USD", StartDate: jan15},
//		{ResourceType: "aws:s3:Bucket", TotalCost: 25.0, Currency: "USD", StartDate: jan16},
//	}
//	periods, currency := groupResultsByPeriod(results, GroupByDaily)
//	// Result:
//	// periods = {
//	//   "2024-01-15": {"aws": 100.0, "azure": 150.0},
//	//   "2024-01-16": {"aws": 25.0}
//	// }
//
// distributeDailyCosts adds the entries from result.DailyCosts into the periods map for the specified provider,
// grouping each daily cost into either a daily ("YYYY-MM-DD") or monthly ("YYYY-MM") period based on groupBy.
// The function mutates the provided periods map and creates nested maps as needed.
// Parameters:
//   - periods: map keyed by period string to a map of provider -> accumulated cost.
//   - result: CostResult whose StartDate and DailyCosts define the per-day values to distribute.
//   - provider: provider identifier used as the key within each period's nested map.
//   - groupBy: determines whether costs are grouped by day (GroupByDaily) or by month (GroupByMonthly).
func distributeDailyCosts(
	periods map[string]map[string]float64,
	result CostResult,
	provider string,
	groupBy GroupBy,
) {
	firstDay := utcMidnight(result.StartDate) // the series holds UTC days
	for i, dc := range result.DailyCosts {
		day := firstDay.AddDate(0, 0, i)
		var p string
		if groupBy == GroupByDaily {
			p = day.Format("2006-01-02")
		} else { // GroupByMonthly
			p = day.Format("2006-01")
		}
		if periods[p] == nil {
			periods[p] = make(map[string]float64)
		}
		periods[p][provider] += dc
	}
}

// groupResultsByPeriod groups cost results into time periods and accumulates costs per provider.
// It returns a map keyed by a formatted period string (e.g., "YYYY-MM-DD" for daily, "YYYY-MM" for monthly)
// whose values are maps from provider name to aggregated cost for that period.
// The second return value is the base currency chosen from the first result (or the package default if empty or no results).
//
// Parameters:
//   - results: slice of CostResult entries to group. Each entry's StartDate and ResourceType are used to determine the period and provider.
//   - groupBy: grouping period (daily or monthly) used to format the period keys.
//
// Returns:
//   - periods: map[period]string -> map[provider]string -> total cost for that provider in the period.
//
// groupResultsByPeriod groups CostResult entries by the time period indicated by groupBy and aggregates costs per provider for each period.
// Results that include DailyCosts are distributed across periods by day; otherwise each result's cost is attributed to the period computed from its StartDate.
// The function returns a map keyed by period string (period -> provider -> aggregated cost) and the base currency used for the aggregation.
// The base currency is taken from the first result's Currency if present, otherwise the package defaultCurrency is used.
// Parameters:
//   - results: slice of CostResult to group and aggregate.
//
// groupResultsByPeriod groups cost results into time-based periods and sums costs per provider.
// It assigns each CostResult's cost to a period derived from its StartDate using the given
// groupBy granularity (daily or monthly). If a result contains DailyCosts and a valid
// StartDate, those daily amounts are distributed across the corresponding periods; otherwise
// the result's total cost or monthly projection is used for the single period containing
// StartDate.
// Parameters:
//   - results: slice of CostResult entries to group.
//   - groupBy: grouping granularity (e.g., GroupByDaily or GroupByMonthly) used to format
//     period keys and compute period costs.
//
// Returns a map keyed by period string to a map of provider -> aggregated cost, and the
// base currency determined from the first result (or defaultCurrency when absent or when
// results is empty).
func groupResultsByPeriod(
	results []CostResult,
	groupBy GroupBy,
) (map[string]map[string]float64, string) {
	periods := make(map[string]map[string]float64) // period -> provider -> cost
	baseCurrency := defaultCurrency                // Default currency

	if len(results) > 0 {
		baseCurrency = results[0].Currency
		if baseCurrency == "" {
			baseCurrency = defaultCurrency
		}
	}

	for _, result := range results {
		provider := resourcetype.ExtractProvider(result.ResourceType)

		// Prefer distributing per-day amounts when available
		if len(result.DailyCosts) > 0 && !result.StartDate.IsZero() {
			distributeDailyCosts(periods, result, provider, groupBy)
			continue
		}

		// Fallback: treat the whole result as a single-period amount
		period := windowPeriod(result, groupBy)
		if periods[period] == nil {
			periods[period] = make(map[string]float64)
		}
		cost := calculateCostForPeriod(result, groupBy)
		periods[period][provider] += cost
	}

	return periods, baseCurrency
}

// formatPeriodForGrouping formats a date according to the grouping type.
//
// This function converts [time.Time] values into string periods suitable for
// grouping and sorting in cross-provider aggregations.
//
// Parameters:
//   - date: Time value to format (typically from CostResult.StartDate).
//   - groupBy: Determines output format (GroupByDaily or GroupByMonthly).
//
// Returns:
//   - string: Formatted period:
//   - GroupByDaily: "2006-01-02" (ISO date format)
//   - GroupByMonthly: "2006-01" (year-month format)
//   - Other groupBy values: Default to monthly format
//
// Format Examples:
//   - Daily: [time.Date](2024, 1, 15, 10, 30, 0, 0, [time.UTC]) → "2024-01-15"
//   - Monthly: [time.Date](2024, 1, 15, 10, 30, 0, 0, [time.UTC]) → "2024-01"
//
// Usage in Aggregation:
//   - Periods are used as map keys for grouping
//   - String format ensures consistent sorting
//
// formatPeriodForGrouping returns a period string for the given date suitable for grouping.
// formatPeriodForGrouping returns a period string for the given date based on groupBy.
// For GroupByDaily it returns "YYYY-MM-DD"; for other time-based groupings it returns "YYYY-MM".
// date is the time to format and groupBy selects the time resolution used for formatting.
func formatPeriodForGrouping(date time.Time, groupBy GroupBy) string {
	if groupBy == GroupByDaily {
		return date.Format("2006-01-02")
	}
	return date.Format("2006-01")
}

// windowPeriod labels an amount that has no daily series. A total that covers
// several days or months is labeled with its whole range, such as
// "2026-12-04 to 2026-12-16", so it does not read as the cost of the first one.
func windowPeriod(result CostResult, groupBy GroupBy) string {
	first := formatPeriodForGrouping(result.StartDate, groupBy)
	if result.TotalCost == 0 || !result.EndDate.After(result.StartDate) {
		return first
	}
	lastInstant := result.EndDate.Add(-time.Nanosecond).In(result.StartDate.Location())
	if last := formatPeriodForGrouping(lastInstant, groupBy); last != first {
		return first + " to " + last
	}
	return first
}

// calculateCostForPeriod calculates the appropriate cost for a given period.
//
// This function determines the most accurate cost value for aggregation based
// on available cost data and the time period being aggregated.
//
// Parameters:
//   - result: CostResult containing cost data and metadata.
//   - groupBy: Time period type (GroupByDaily or GroupByMonthly).
//
// Returns:
//   - float64: Calculated cost appropriate for the time period:
//   - For actual costs: Uses TotalCost (historical data from cloud APIs)
//   - For projected costs: Uses Monthly cost with daily conversion if needed
//   - Zero if no cost data available
//
// Cost Selection Logic:
//  1. **Actual Costs (Preferred)**: Uses TotalCost if > 0 (historical data)
//  2. **Projected Costs (Fallback)**: Uses Monthly if TotalCost is 0
//  3. **Daily Conversion**: For GroupByDaily, converts Monthly ÷ 30.44 (avgDaysPerMonth)
//  4. **Zero Fallback**: Returns 0 if no cost data available
//
// Conversion Constants:
//   - avgDaysPerMonth = 30.44 (accurate average for monthly→daily conversion)
//   - Maintains precision for financial calculations
//
// Usage Examples:
//
//	// Actual cost (historical data)
//	result := CostResult{TotalCost: 150.0, Monthly: 3100.0}
//	cost := calculateCostForPeriod(result, GroupByDaily)   // Returns 150.0
//	cost = calculateCostForPeriod(result, GroupByMonthly) // Returns 150.0
//
//	// Projected cost (estimated)
//	result := CostResult{TotalCost: 0, Monthly: 3100.0}
//	cost := calculateCostForPeriod(result, GroupByDaily)   // Returns 101.81 (3100/30.44)
//
// calculateCostForPeriod computes the cost to use for a given time grouping for a single CostResult.
// It prefers an explicit per-day breakdown: if DailyCosts is present it returns the sum of those values.
// If DailyCosts is empty it uses TotalCost when non-zero.
// If TotalCost is zero and Monthly is available it uses Monthly, converting Monthly to a daily estimate when groupBy is GroupByDaily.
// calculateCostForPeriod computes the cost for the specified grouping period using a CostResult.
// It prefers per-day entries when present, falls back to TotalCost, and otherwise derives a period
// estimate from Monthly (converting to a daily value when groupBy is GroupByDaily).
//
// Parameters:
//   - result: the CostResult containing potential DailyCosts, TotalCost, and Monthly values.
//   - groupBy: the grouping granularity used to interpret Monthly values (daily vs. monthly).
//
// Returns:
//   - the cost for the requested period as a float64. Returns 0 if no suitable cost fields are available.
func calculateCostForPeriod(result CostResult, groupBy GroupBy) float64 {
	// Use DailyCosts when available for more accurate cost calculations
	if len(result.DailyCosts) > 0 {
		// For all grouping types, sum all daily costs to get total period cost
		var totalCost float64
		for _, dailyCost := range result.DailyCosts {
			totalCost += dailyCost
		}
		return totalCost
	}

	// Fallback to TotalCost if available, otherwise use Monthly projection
	cost := result.TotalCost
	if cost == 0 && result.Monthly > 0 {
		if groupBy == GroupByDaily {
			// Convert monthly to daily estimate
			cost = result.Monthly / avgDaysPerMonth
		} else {
			cost = result.Monthly
		}
	}
	return cost
}

// createSortedAggregations creates sorted aggregations from period data.
//
// This function converts the grouped period data into a sorted slice of
// CrossProviderAggregation objects suitable for reporting and analysis.
//
// Parameters:
//   - periods: Nested map from groupResultsByPeriod():
//   - Key: Time period string ("2006-01-02" or "2006-01")
//   - Value: Map of provider names to aggregated costs
//   - baseCurrency: Currency code to apply to all aggregations (e.g., "USD")
//
// Returns:
//   - []CrossProviderAggregation: Sorted slice with each element containing:
//   - Period: Time period string
//   - Providers: Map of provider names to costs
//   - Total: Sum of all provider costs for the period
//   - Currency: Consistent currency across all aggregations
//
// Processing Steps:
//  1. **Iterate**: Process each period in the input map
//  2. **Calculate Totals**: Sum all provider costs within each period
//  3. **Build Objects**: Create CrossProviderAggregation with complete data
//  4. **Sort**: Order by period string (lexicographic = chronological)
//
// Sorting Behavior:
//   - Daily periods: "2024-01-01" < "2024-01-02" < "2024-01-15"
//   - Monthly periods: "2024-01" < "2024-02" < "2024-12"
//   - Lexicographic string comparison ensures chronological order
//
// Usage Example:
//
//	periods := map[string]map[string]float64{
//		"2024-01-02": {"aws": 100.0, "azure": 200.0},
//		"2024-01-01": {"aws": 150.0, "gcp": 75.0},
//	}
//	aggregations := createSortedAggregations(periods, "USD")
//	// Result: [
//	//   {Period: "2024-01-01", Providers: {"aws": 150.0, "gcp": 75.0}, Total: 225.0, Currency: "USD"},
//	//   {Period: "2024-01-02", Providers: {"aws": 100.0, "azure": 200.0}, Total: 300.0, Currency: "USD"}
//
// createSortedAggregations converts a map of period -> provider -> cost into a slice of
// CrossProviderAggregation entries and returns them sorted by the Period string in ascending order.
// The `periods` parameter maps a period identifier (e.g., "YYYY-MM-DD" or "YYYY-MM") to a map
// of provider names to their aggregated cost for that period. The `baseCurrency` value is set
// as the Currency for every returned aggregation.
// The returned slice contains one CrossProviderAggregation per period with Providers populated,
// createSortedAggregations builds a sorted slice of CrossProviderAggregation from a map of periods to provider costs.
//
// The `periods` parameter is a map where each key is a period string (e.g., "2025-10-01" or "2025-10") and the value
// is a map of provider name to cost for that period. For each period an aggregation is produced with `Total` set to the
// sum of all provider costs and `Currency` set to `baseCurrency`.
//
// The resulting slice is sorted by the `Period` field in ascending (lexicographic) order. If `periods` is empty, an
// createSortedAggregations converts a map of period -> provider -> cost into a
// sorted slice of CrossProviderAggregation entries.
//
// The `periods` parameter maps a period string (e.g., "YYYY-MM" or "YYYY-MM-DD")
// to a map of provider names and their aggregated cost for that period. The
// `baseCurrency` parameter is used as the Currency value for every aggregation.
// The returned slice is sorted in ascending order by the Period field. If
// `periods` is empty an empty slice is returned.
func createSortedAggregations(
	periods map[string]map[string]float64,
	baseCurrency string,
) []CrossProviderAggregation {
	var aggregations []CrossProviderAggregation

	for period, providers := range periods {
		total := 0.0
		for _, cost := range providers {
			total += cost
		}

		aggregations = append(aggregations, CrossProviderAggregation{
			Period:    period,
			Providers: providers,
			Total:     total,
			Currency:  baseCurrency,
		})
	}

	// Sort aggregations by period
	sort.Slice(aggregations, func(i, j int) bool {
		return aggregations[i].Period < aggregations[j].Period
	})

	return aggregations
}

// convertProtoRecommendation converts a proto recommendation to an engine Recommendation,
// retaining every field the plugin reported. Unspecified category and priority enums
// become empty strings.
// The plugin is expected to populate ResourceID from the Id field sent in ResourceDescriptor.
func convertProtoRecommendation(rec *proto.Recommendation) Recommendation {
	engineRec := Recommendation{
		ID:               rec.ID,
		ResourceID:       rec.ResourceID,
		Type:             rec.ActionType,
		Category:         specifiedEnum(rec.Category),
		Priority:         specifiedEnum(rec.Priority),
		ConfidenceScore:  rec.ConfidenceScore,
		Source:           rec.Source,
		CreatedAt:        rec.CreatedAt,
		Metadata:         rec.Metadata,
		Description:      rec.Description,
		Reasoning:        rec.Reasoning,
		PrimaryReason:    specifiedEnum(rec.PrimaryReason),
		SecondaryReasons: rec.SecondaryReasons,
		ActionDetail:     convertProtoActionDetail(rec.ActionDetail),

		PricingCategory:      PricingCategory(rec.PricingCategory),
		SpotInterruptionRisk: rec.SpotInterruptionRisk,
	}

	if engineRec.Type == "" {
		engineRec.Type = rec.Category
	}

	if rec.Impact != nil {
		engineRec.EstimatedSavings = rec.Impact.EstimatedSavings
		engineRec.Currency = rec.Impact.Currency
		engineRec.ImpactDetail = &RecommendationImpactDetail{
			ProjectionPeriod:       rec.Impact.ProjectionPeriod,
			CurrentCost:            rec.Impact.CurrentCost,
			ProjectedCost:          rec.Impact.ProjectedCost,
			SavingsPercentage:      rec.Impact.SavingsPercentage,
			ImplementationCost:     rec.Impact.ImplementationCost,
			MigrationEffortHours:   rec.Impact.MigrationEffortHours,
			CurrentImpactMetrics:   convertProtoImpactMetrics(rec.Impact.CurrentImpactMetrics),
			ProjectedImpactMetrics: convertProtoImpactMetrics(rec.Impact.ProjectedImpactMetrics),
		}
	}

	if rec.Resource != nil {
		engineRec.ResourceInfo = convertProtoRecommendationResource(rec.Resource)
	}

	return engineRec
}

func convertProtoRecommendationResource(res *proto.RecommendationResource) *RecommendationResourceInfo {
	info := &RecommendationResourceInfo{
		Name:             res.Name,
		Provider:         res.Provider,
		ResourceType:     res.ResourceType,
		Region:           res.Region,
		SKU:              res.SKU,
		Tags:             res.Tags,
		SupportLifecycle: res.SupportLifecycle,
		Vulnerabilities:  res.Vulnerabilities,
	}
	if res.Utilization != nil {
		info.Utilization = convertProtoRecommendationUtilization(res.Utilization)
	}
	return info
}

func convertProtoRecommendationUtilization(u *proto.RecommendationUtilization) *RecommendationUtilizationInfo {
	if u == nil {
		return nil
	}
	return &RecommendationUtilizationInfo{
		CPUPercent:     u.CPUPercent,
		MemoryPercent:  u.MemoryPercent,
		StoragePercent: u.StoragePercent,
		NetworkInMbps:  u.NetworkInMbps,
		NetworkOutMbps: u.NetworkOutMbps,
		CustomMetrics:  u.CustomMetrics,
	}
}

func convertProtoKubernetesResources(res *proto.KubernetesResourceValues) *KubernetesResourceValues {
	if res == nil {
		return nil
	}
	return &KubernetesResourceValues{CPU: res.CPU, Memory: res.Memory}
}

// convertProtoActionDetail maps the adapter's action detail to the engine type.
// It returns nil when the recommendation carries no action detail.
func convertProtoActionDetail(d *proto.RecommendationActionDetail) *RecommendationActionDetail {
	if d == nil {
		return nil
	}
	switch {
	case d.Rightsize != nil:
		return &RecommendationActionDetail{Rightsize: &RightsizeActionDetail{
			CurrentSKU:              d.Rightsize.CurrentSKU,
			RecommendedSKU:          d.Rightsize.RecommendedSKU,
			CurrentInstanceType:     d.Rightsize.CurrentInstanceType,
			RecommendedInstanceType: d.Rightsize.RecommendedInstanceType,
			ProjectedUtilization:    convertProtoRecommendationUtilization(d.Rightsize.ProjectedUtilization),
		}}
	case d.Terminate != nil:
		return &RecommendationActionDetail{Terminate: &TerminateActionDetail{
			TerminationReason: d.Terminate.TerminationReason,
			IdleDays:          d.Terminate.IdleDays,
		}}
	case d.Commitment != nil:
		return &RecommendationActionDetail{Commitment: &CommitmentActionDetail{
			CommitmentType:      d.Commitment.CommitmentType,
			Term:                d.Commitment.Term,
			PaymentOption:       d.Commitment.PaymentOption,
			RecommendedQuantity: d.Commitment.RecommendedQuantity,
			Scope:               d.Commitment.Scope,
		}}
	case d.Kubernetes != nil:
		return &RecommendationActionDetail{Kubernetes: &KubernetesActionDetail{
			ClusterID:           d.Kubernetes.ClusterID,
			Namespace:           d.Kubernetes.Namespace,
			ControllerKind:      d.Kubernetes.ControllerKind,
			ControllerName:      d.Kubernetes.ControllerName,
			ContainerName:       d.Kubernetes.ContainerName,
			CurrentRequests:     convertProtoKubernetesResources(d.Kubernetes.CurrentRequests),
			RecommendedRequests: convertProtoKubernetesResources(d.Kubernetes.RecommendedRequests),
			CurrentLimits:       convertProtoKubernetesResources(d.Kubernetes.CurrentLimits),
			RecommendedLimits:   convertProtoKubernetesResources(d.Kubernetes.RecommendedLimits),
			Algorithm:           d.Kubernetes.Algorithm,
		}}
	case d.Modify != nil:
		return &RecommendationActionDetail{Modify: &ModifyActionDetail{
			ModificationType:  d.Modify.ModificationType,
			CurrentConfig:     d.Modify.CurrentConfig,
			RecommendedConfig: d.Modify.RecommendedConfig,
		}}
	case d.Anomaly != nil:
		return &RecommendationActionDetail{Anomaly: &AnomalyActionDetail{
			WindowStart:     d.Anomaly.WindowStart,
			WindowEnd:       d.Anomaly.WindowEnd,
			DetectedAt:      d.Anomaly.DetectedAt,
			ExpectedCost:    d.Anomaly.ExpectedCost,
			ObservedCost:    d.Anomaly.ObservedCost,
			Deviation:       d.Anomaly.Deviation,
			DeviationUnit:   d.Anomaly.DeviationUnit,
			DetectionMethod: d.Anomaly.DetectionMethod,
			AnomalyType:     d.Anomaly.AnomalyType,
			Metric:          d.Anomaly.Metric,
			Dimensions:      shownDimensions(d.Anomaly.Dimensions),
		}}
	default:
		return nil
	}
}

// shownDimensions copies a plugin's anomaly dimensions without the
// credential-like and "__" keys (IsHiddenPropertyKey), so no output, CLI or
// web, prints them. Nil when nothing is left.
func shownDimensions(dimensions map[string]string) map[string]string {
	var shown map[string]string
	for key, value := range dimensions {
		if IsHiddenPropertyKey(key) {
			continue
		}
		if shown == nil {
			shown = make(map[string]string, len(dimensions))
		}
		shown[key] = value
	}
	return shown
}

// specifiedEnum returns "" for proto enum names that denote the UNSPECIFIED value.
func specifiedEnum(name string) string {
	if strings.HasSuffix(name, "_UNSPECIFIED") {
		return ""
	}
	return name
}

// GetRecommendationsForResources fetches cost optimization recommendations for the given resources.
// For large datasets (>100 resources), it uses batch processing to improve performance and memory usage.
// Plugin-side dismissals stay omitted. Callers that set --include-dismissed use
// GetRecommendationsForResourcesWithDismissed.
func (e *Engine) GetRecommendationsForResources(
	ctx context.Context,
	resources []ResourceDescriptor,
) (*RecommendationsResult, error) {
	return e.getRecommendationsForResources(ctx, resources, false, "")
}

// GetRecommendationsForResourcesWithDismissed is GetRecommendationsForResources with
// include_dismissed set, so a plugin that stores dismissals returns them.
// The host's excluded recommendation IDs are still sent, and those IDs stay omitted.
func (e *Engine) GetRecommendationsForResourcesWithDismissed(
	ctx context.Context,
	resources []ResourceDescriptor,
) (*RecommendationsResult, error) {
	return e.getRecommendationsForResources(ctx, resources, true, "")
}

// GetRecommendationsIncludingID is GetRecommendationsForResourcesWithDismissed
// with id left out of the excluded recommendation IDs. Plugins omit an excluded
// ID even with include_dismissed set, so this is how a host finds a
// recommendation it has already dismissed.
func (e *Engine) GetRecommendationsIncludingID(
	ctx context.Context,
	resources []ResourceDescriptor,
	id string,
) (*RecommendationsResult, error) {
	return e.getRecommendationsForResources(ctx, resources, true, id)
}

func (e *Engine) getRecommendationsForResources(
	ctx context.Context,
	resources []ResourceDescriptor,
	includeDismissed bool,
	keepID string,
) (*RecommendationsResult, error) {
	log := logging.FromContext(ctx)
	result := &RecommendationsResult{
		Currency: defaultCurrency,
		Profile:  config.UsageProfileLabel(e.usageProfile),
	}

	if len(resources) == 0 {
		return result, nil
	}

	excludedIDs := loadExcludedRecommendationIDs(ctx, e.dismissalStore)
	if keepID != "" {
		excludedIDs = slices.DeleteFunc(excludedIDs, func(id string) bool { return id == keepID })
	}

	// Compute cache key once for both read and write paths.
	recommendationsCacheKey := e.recommendationsCacheKey(resources, excludedIDs, includeDismissed)

	if cached := e.cachedRecommendations(ctx, recommendationsCacheKey); cached != nil {
		return cached, nil
	}

	for _, target := range e.routeRecommendationTargets(ctx, resources) {
		e.fetchRecommendationsFromTarget(ctx, target, result, excludedIDs, includeDismissed)
	}
	SortRecommendations(result.Recommendations)
	result.TotalSavings = AchievableSavings(result.Recommendations)

	// Store result in cache if enabled. A result with plugin errors is not stored: a
	// recovered plugin must be queried again rather than replay its earlier failure.
	if e.cache != nil && e.cache.IsEnabled() && len(result.Errors) == 0 {
		resultData, marshalErr := json.Marshal(result)
		if marshalErr == nil {
			if setErr := e.cache.Set(recommendationsCacheKey, json.RawMessage(resultData)); setErr != nil {
				log.Warn().
					Ctx(ctx).
					Str("component", "engine").
					Str("operation", "recommendations.cache.store_failed").
					Err(setErr).
					Msg("failed to store recommendations in cache")
			} else {
				log.Debug().
					Ctx(ctx).
					Str("component", "engine").
					Str("operation", "recommendations.cache.store").
					Str("cache_key", recommendationsCacheKey).
					Msg("stored recommendations in cache")
			}
		}
	}

	return result, nil
}

// cachedRecommendations returns the stored result for key, or nil when none is usable.
// A result that recorded plugin errors is not usable, so the plugins are queried again.
func (e *Engine) cachedRecommendations(ctx context.Context, key string) *RecommendationsResult {
	if e.cache == nil || !e.cache.IsEnabled() {
		return nil
	}
	entry, err := e.cache.Get(key)
	if err != nil || entry == nil {
		return nil
	}
	log := logging.FromContext(ctx)
	log.Debug().
		Ctx(ctx).
		Str("component", "engine").
		Str("operation", "recommendations.cache.hit").
		Str("cache_key", key).
		Msg("cache hit for recommendations")
	var cached RecommendationsResult
	if unmarshalErr := json.Unmarshal(entry.Data, &cached); unmarshalErr != nil {
		log.Warn().
			Ctx(ctx).
			Str("component", "engine").
			Str("operation", "recommendations.cache.unmarshal_failed").
			Msg("failed to unmarshal cached recommendations")
		return nil
	}
	if len(cached.Errors) > 0 {
		log.Debug().
			Ctx(ctx).
			Str("component", "engine").
			Str("operation", "recommendations.cache.bypass_errors").
			Str("cache_key", key).
			Msg("bypassing cached recommendations that recorded plugin errors")
		return nil
	}
	SortRecommendations(cached.Recommendations)
	cached.TotalSavings = AchievableSavings(cached.Recommendations)
	return &cached
}

// fetchRecommendationsFromTarget queries one plugin for its routed resources, using batch
// processing for large sets, and records a failure on result.Errors instead of aborting.
func (e *Engine) fetchRecommendationsFromTarget(
	ctx context.Context,
	target recommendationTarget,
	result *RecommendationsResult,
	excludedIDs []string,
	includeDismissed bool,
) {
	log := logging.FromContext(ctx)
	client := target.client
	useBatchProcessing := len(target.resources) > batchProcessingThreshold

	log.Info().
		Ctx(ctx).
		Str("component", "engine").
		Str("plugin", client.Name).
		Int("resource_count", len(target.resources)).
		Bool("batch_processing", useBatchProcessing).
		Msg("fetching recommendations from plugin")

	var recs []*proto.Recommendation
	var err error
	if useBatchProcessing {
		recs, err = e.fetchRecommendationsWithBatching(ctx, client, target.resources, excludedIDs, includeDismissed)
	} else {
		recs, err = e.fetchRecommendationsSequential(ctx, client, target.resources, excludedIDs, includeDismissed)
	}
	appendRecommendations(result, recs)
	if err == nil {
		return
	}

	log.Warn().
		Ctx(ctx).
		Str("component", "engine").
		Str("plugin", client.Name).
		Bool("batch_processing", useBatchProcessing).
		Err(err).
		Msg("failed to fetch recommendations")

	result.Errors = append(result.Errors, RecommendationError{
		PluginName: client.Name,
		Error:      err.Error(),
	})
}

// generateRecommendationsCacheKey generates a cache key for the given resources and
// excluded (dismissed) recommendation IDs.
// Format: recommendations/multi/{sorted-types}/{inputs-hash}, where the hash covers the
// identity, provider, type and plugin-visible properties of every resource plus the
// excluded IDs.
func (e *Engine) generateRecommendationsCacheKey(resources []ResourceDescriptor, excludedIDs []string) string {
	resourceTypes := make([]string, 0, len(resources))
	inputs := make([]cache.RecommendationInput, 0, len(resources))
	for _, r := range resources {
		resourceTypes = append(resourceTypes, r.Type)
		inputs = append(inputs, cache.RecommendationInput{
			ID:         r.ID,
			Provider:   r.Provider,
			Type:       r.Type,
			Properties: ConvertToProto(r.Properties),
			Attributes: attributesCacheSuffix(r.Properties),
		})
	}
	return cache.BuildRecommendationsKey(resourceTypes, cache.HashRecommendationInputs(inputs, excludedIDs))
}

// recommendationsCacheKey is the projected recommendations cache key. A request that
// asks plugins to include their own dismissals uses a distinct suffix so it cannot
// read or write the default entry.
func (e *Engine) recommendationsCacheKey(
	resources []ResourceDescriptor,
	excludedIDs []string,
	includeDismissed bool,
) string {
	key := e.generateRecommendationsCacheKey(resources, excludedIDs)
	if includeDismissed {
		key += "/include-dismissed"
	}
	// The same clients digest as projected and actual cost. Recommendations
	// otherwise reuse one plugin's answer after --adapter or an uninstall.
	return key + recommendationsCacheFormat + pluginEnvCacheSuffix(e.envDigest) + e.usageProfileCacheSuffix()
}

// recommendationsCacheFormat versions the stored RecommendationsResult JSON. It
// changes when a stored field is added, or when what a key holds changes, so an
// entry written by an earlier release is never read. /recs-v2 retired entries
// that held only each plugin's first page. /recs-v3 retired answers given
// before targets carried attributes, which can lack recommendations a plugin
// finds only through them. /recs-v4 retires answers given while targets could
// carry Pulumi's unknown placeholder as a tag, which a plugin could read as an
// id or ARN. /recs-v5 retires entries that held ANOMALY recommendations
// without their anomaly detail, which cost anomalies would count as skipped.
// /recs-v6 retires entries stored without their sustainability impact metrics.
// /recs-v7 retires entries that dropped the resource's support lifecycle and
// vulnerability counts, which a scorer would read as unknown. /recs-v8 retires
// answers given before targets carried the properties of referenced resources.
const recommendationsCacheFormat = "/recs-v8"

// recommendationTarget is a plugin together with the resources routed to it.
type recommendationTarget struct {
	client    *pluginhost.Client
	resources []ResourceDescriptor
}

// routeRecommendationTargets assigns each resource to the plugins selected for
// FeatureRecommendations, so a plugin only receives resources it is routed and
// supports. Targets are per client, so two installs reporting one name each get only
// their own resources. A resource goes to only the first of its matches (priority
// order) per reported name: installs sharing a name, such as one per region, would
// return the same recommendations twice. Targets follow e.clients order; plugins with
// no routed resources are omitted.
func (e *Engine) routeRecommendationTargets(
	ctx context.Context,
	resources []ResourceDescriptor,
) []recommendationTarget {
	byClient := make(map[*pluginhost.Client][]ResourceDescriptor, len(e.clients))
	for _, resource := range resources {
		matches, _ := e.selectPluginMatchesForResource(ctx, resource, recommendationsFeature)
		for i, match := range matches {
			if slices.ContainsFunc(matches[:i], func(earlier PluginMatch) bool {
				return earlier.Client.Name == match.Client.Name
			}) {
				continue
			}
			byClient[match.Client] = append(byClient[match.Client], resource)
		}
	}

	targets := make([]recommendationTarget, 0, len(byClient))
	for _, client := range e.clients {
		if rs, ok := byClient[client]; ok {
			targets = append(targets, recommendationTarget{client: client, resources: rs})
		}
	}
	return targets
}

// recommendationsRequest builds the plugin request for one recommendations fetch.
// includeDismissed asks the plugin to return recommendations it has dismissed.
// excluded IDs are still sent, and a plugin that honors both omits those IDs.
// Each target carries its properties twice, as the flattened tags and as the
// redacted attributes actual-cost descriptors carry, because the tag cap drops
// nested values from resources with many properties.
func (e *Engine) recommendationsRequest(
	ctx context.Context,
	resources []ResourceDescriptor,
	excludedIDs []string,
	includeDismissed bool,
) *proto.GetRecommendationsRequest {
	targetResources := make([]*proto.ResourceDescriptor, 0, len(resources))
	for _, r := range resources {
		targetResources = append(targetResources, &proto.ResourceDescriptor{
			ID:         r.ID,
			Type:       r.Type,
			Provider:   r.Provider,
			Properties: ConvertToProto(r.Properties),
			Attributes: BuildAttributes(ctx, r.Properties),
		})
	}
	req := &proto.GetRecommendationsRequest{
		TargetResources:  targetResources,
		ProjectionPeriod: "monthly",
		IncludeDismissed: includeDismissed,
		UsageProfile:     e.usageProfile,
	}
	if len(excludedIDs) > 0 {
		req.ExcludedRecommendationIDs = excludedIDs
	}
	return req
}

// maxRecommendationPages bounds how many pages one plugin request may return. A plugin
// that keeps issuing tokens cannot hold a recommendations run open indefinitely.
const maxRecommendationPages = 100

// recommendationPageTimeout bounds one GetRecommendations page RPC. A plugin that returns
// a token and then stalls fails its request instead of hanging the run. It is deliberately
// far above perResourceTimeout: one page covers up to batchProcessingThreshold targets and
// every plugin source, so a legitimate page takes seconds (aws-ce measured 2.7s for 3 targets).
var recommendationPageTimeout = 2 * time.Minute //nolint:gochecknoglobals // tests shorten it

// fetchRecommendationPages returns every recommendation for one request by following
// NextPageToken until it is empty. A token that repeats or a page past the cap is a
// misbehaving plugin and fails the whole request, as does an error on any page.
func (e *Engine) fetchRecommendationPages(
	ctx context.Context,
	client *pluginhost.Client,
	req *proto.GetRecommendationsRequest,
) ([]*proto.Recommendation, error) {
	var recs []*proto.Recommendation
	seenTokens := make(map[string]bool)
	for page := 1; page <= maxRecommendationPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		pageCtx, cancel := context.WithTimeout(ctx, recommendationPageTimeout)
		resp, err := client.API.GetRecommendations(pageCtx, req)
		cancel()
		if err != nil {
			return nil, fmt.Errorf("page %d: %w", page, err)
		}
		recs = append(recs, resp.Recommendations...)

		next := resp.NextPageToken
		if next == "" {
			return recs, nil
		}
		if seenTokens[next] {
			return nil, fmt.Errorf("page %d: plugin repeated page token", page)
		}
		seenTokens[next] = true

		nextReq := *req
		nextReq.PageToken = next
		req = &nextReq
	}
	return nil, fmt.Errorf("recommendations exceed %d-page limit", maxRecommendationPages)
}

// appendRecommendations converts plugin recommendations and appends them to result.
// The first non-empty currency seen across all rows becomes the result currency, USD
// included, so a later page or plugin cannot replace it. defaultCurrency applies only
// when no row names one.
func appendRecommendations(result *RecommendationsResult, recs []*proto.Recommendation) {
	currencySelected := false
	for _, existing := range result.Recommendations {
		if existing.Currency != "" {
			currencySelected = true
			break
		}
	}
	for _, rec := range recs {
		engineRec := convertProtoRecommendation(rec)
		if !currencySelected && engineRec.Currency != "" {
			result.Currency = engineRec.Currency
			currencySelected = true
		}
		result.Recommendations = append(result.Recommendations, engineRec)
	}
}

// fetchRecommendationsSequential fetches recommendations without batching (for small datasets).
func (e *Engine) fetchRecommendationsSequential(
	ctx context.Context,
	client *pluginhost.Client,
	resources []ResourceDescriptor,
	excludedIDs []string,
	includeDismissed bool,
) ([]*proto.Recommendation, error) {
	log := logging.FromContext(ctx)

	req := e.recommendationsRequest(ctx, resources, excludedIDs, includeDismissed)
	recs, err := e.fetchRecommendationPages(ctx, client, req)
	if err != nil {
		return nil, err
	}

	log.Info().
		Ctx(ctx).
		Str("component", "engine").
		Str("plugin", client.Name).
		Int("recommendation_count", len(recs)).
		Msg("received recommendations from plugin")

	return recs, nil
}

// fetchRecommendationsWithBatching fetches recommendations using batch processing for large datasets.
// Batches are independent requests over disjoint resources. Each batch pages to completion or
// fails as a whole, and the batches that completed before a failure are returned with the error;
// later batches do not run.
func (e *Engine) fetchRecommendationsWithBatching(
	ctx context.Context,
	client *pluginhost.Client,
	resources []ResourceDescriptor,
	excludedIDs []string,
	includeDismissed bool,
) ([]*proto.Recommendation, error) {
	log := logging.FromContext(ctx)

	processor, err := batch.NewProcessor[ResourceDescriptor](batchProcessingThreshold)
	if err != nil {
		return nil, fmt.Errorf("failed to create batch processor: %w", err)
	}

	var recs []*proto.Recommendation
	err = processor.Process(
		ctx,
		resources,
		func(ctx context.Context, batchResources []ResourceDescriptor, batchIndex int) error {
			req := e.recommendationsRequest(ctx, batchResources, excludedIDs, includeDismissed)

			batchRecs, recErr := e.fetchRecommendationPages(ctx, client, req)
			if recErr != nil {
				log.Warn().
					Ctx(ctx).
					Str("component", "engine").
					Str("plugin", client.Name).
					Int("batch_index", batchIndex).
					Int("batch_size", len(batchResources)).
					Err(recErr).
					Msg("failed to fetch recommendations for batch")
				return fmt.Errorf("batch %d failed: %w", batchIndex, recErr)
			}

			log.Debug().
				Ctx(ctx).
				Str("component", "engine").
				Str("plugin", client.Name).
				Int("batch_index", batchIndex).
				Int("recommendation_count", len(batchRecs)).
				Msg("received recommendations for batch")

			recs = append(recs, batchRecs...)
			return nil
		},
	)
	if err != nil {
		return recs, err
	}

	log.Info().
		Ctx(ctx).
		Str("component", "engine").
		Str("plugin", client.Name).
		Int("total_recommendations", len(recs)).
		Msg("completed batch processing")

	return recs, nil
}

// MergeRecommendations merges recommendations into CostResults by matching ResourceID.
func MergeRecommendations(
	costs []CostResult,
	recommendations []Recommendation,
) []CostResult {
	if len(recommendations) == 0 {
		return costs
	}

	// Index recommendations by ResourceID
	recMap := make(map[string][]Recommendation)
	for _, rec := range recommendations {
		if rec.ResourceID != "" {
			recMap[rec.ResourceID] = append(recMap[rec.ResourceID], rec)
		}
	}

	merged := make([]CostResult, len(costs))
	for i, cost := range costs {
		// Copy cost result
		res := cost
		if recs, ok := recMap[cost.ResourceID]; ok {
			res.Recommendations = recs
		}
		merged[i] = res
	}

	return merged
}

// DismissRecommendation dismisses a recommendation by ID. When a connected plugin
// advertises the dismiss_recommendations capability, the DismissRecommendation RPC
// is called first. The dismissal is always persisted locally regardless of plugin result.
//
//nolint:funlen // Orchestration function with plugin iteration and local persistence.
func (e *Engine) DismissRecommendation(
	ctx context.Context,
	store *config.DismissalStore,
	req DismissRequest,
) (*DismissResult, error) {
	log := logging.FromContext(ctx)
	result := &DismissResult{
		RecommendationID: req.RecommendationID,
	}

	if req.RecommendationID == "" {
		return nil, errors.New("recommendation ID is required")
	}
	if store == nil {
		return nil, errors.New("dismissal store is required")
	}

	// Check if already dismissed
	if existing, ok := store.Get(req.RecommendationID); ok {
		// Allow overwriting (direct state transitions: Dismissed->Snoozed, re-snooze, etc.)
		log.Debug().
			Ctx(ctx).
			Str("recommendation_id", req.RecommendationID).
			Str("existing_status", string(existing.Status)).
			Msg("overwriting existing dismissal record")
	}

	// Parse the reason string to proto enum for plugin RPC
	reasonEnum, parseErr := proto.ParseDismissalReason(req.Reason)
	if parseErr != nil {
		return nil, fmt.Errorf("invalid dismissal reason: %w", parseErr)
	}

	// Validate "other" reason requires a custom note
	if strings.EqualFold(req.Reason, "other") && strings.TrimSpace(req.CustomReason) == "" {
		return nil, errors.New("custom note is required when reason is 'other'")
	}

	// Try plugin dismissal for each plugin with dismiss capability
	for _, client := range e.clients {
		if !client.HasCapability(capabilityDismissRecommendations) {
			continue
		}

		log.Info().
			Ctx(ctx).
			Str("plugin", client.Name).
			Str("recommendation_id", req.RecommendationID).
			Msg("sending dismiss request to plugin")

		protoReq := &proto.DismissRecommendationRequest{
			RecommendationID: req.RecommendationID,
			Reason:           reasonEnum,
			CustomReason:     req.CustomReason,
			ExpiresAt:        req.ExpiresAt,
		}

		resp, err := client.API.DismissRecommendation(ctx, protoReq)
		if err != nil {
			log.Warn().
				Ctx(ctx).
				Str("plugin", client.Name).
				Err(err).
				Msg("plugin dismiss RPC failed, continuing with local persistence")
			result.PluginFailed = true
			result.Warning = fmt.Sprintf("plugin %s dismiss failed: %v", client.Name, err)
			continue
		}

		if resp.Success {
			result.PluginDismissed = true
			result.PluginName = client.Name
			result.PluginMessage = resp.Message

			log.Info().
				Ctx(ctx).
				Str("plugin", client.Name).
				Str("recommendation_id", req.RecommendationID).
				Msg("plugin accepted dismissal")
		}
	}

	// Always persist locally
	now := time.Now()
	status := config.StatusDismissed
	action := config.ActionDismissed
	if req.ExpiresAt != nil {
		status = config.StatusSnoozed
		action = config.ActionSnoozed
	}

	record := &config.DismissalRecord{
		RecommendationID: req.RecommendationID,
		Status:           status,
		Reason:           reasonEnum.String(),
		CustomReason:     req.CustomReason,
		DismissedAt:      now,
		ExpiresAt:        req.ExpiresAt,
		History: []config.LifecycleEvent{
			{
				Action:       action,
				Reason:       reasonEnum.String(),
				CustomReason: req.CustomReason,
				Timestamp:    now,
				ExpiresAt:    req.ExpiresAt,
			},
		},
	}

	// Preserve existing history and snapshot if overwriting. A re-snooze whose
	// lookup found nothing must not erase the details recorded earlier.
	if existing, ok := store.Get(req.RecommendationID); ok {
		record.History = append(existing.History, record.History...)
		record.LastKnown = existing.LastKnown
	}

	// A fresh snapshot replaces the earlier one
	if req.Recommendation != nil {
		record.LastKnown = NewRecommendationSnapshot(req.Recommendation)
	}

	if err := store.Set(record); err != nil {
		return nil, fmt.Errorf("persisting dismissal locally: %w", err)
	}

	if err := store.Save(); err != nil {
		return nil, fmt.Errorf("saving dismissal state: %w", err)
	}

	result.LocalPersisted = true
	return result, nil
}

// UndismissRecommendation re-enables a previously dismissed or snoozed recommendation.
func (e *Engine) UndismissRecommendation(
	ctx context.Context,
	store *config.DismissalStore,
	recommendationID string,
) (*UndismissResult, error) {
	log := logging.FromContext(ctx)
	result := &UndismissResult{
		RecommendationID: recommendationID,
	}

	if recommendationID == "" {
		return nil, errors.New("recommendation ID is required")
	}
	if store == nil {
		return nil, errors.New("dismissal store is required")
	}

	existing, ok := store.Get(recommendationID)
	if !ok {
		result.WasDismissed = false
		result.Message = fmt.Sprintf("recommendation %s is not dismissed", recommendationID)
		return result, nil
	}

	// Add undismissed lifecycle event
	existing.History = append(existing.History, config.LifecycleEvent{
		Action:    config.ActionUndismissed,
		Reason:    existing.Reason,
		Timestamp: time.Now(),
	})

	// Mark as active instead of deleting (preserves audit trail)
	existing.Status = config.StatusActive
	existing.ExpiresAt = nil

	if err := store.Set(existing); err != nil {
		return nil, fmt.Errorf("updating dismissal record: %w", err)
	}

	if err := store.Save(); err != nil {
		return nil, fmt.Errorf("saving dismissal state: %w", err)
	}

	result.WasDismissed = true
	result.Message = fmt.Sprintf("recommendation %s has been undismissed", recommendationID)

	log.Info().
		Ctx(ctx).
		Str("recommendation_id", recommendationID).
		Msg("recommendation undismissed")

	return result, nil
}

// loadExcludedRecommendationIDs loads the dismissal store and returns excluded recommendation IDs.
// If an existing store is provided, it is used directly; otherwise a new one is created.
func loadExcludedRecommendationIDs(ctx context.Context, existing *config.DismissalStore) []string {
	log := logging.FromContext(ctx)

	dismissalStore := existing
	if dismissalStore == nil {
		var storeErr error
		dismissalStore, storeErr = config.NewDismissalStore("")
		if storeErr != nil {
			return nil
		}

		if loadErr := dismissalStore.Load(); loadErr != nil {
			log.Warn().Ctx(ctx).Err(loadErr).
				Msg("failed to load dismissal state, continuing without exclusions")
			return nil
		}
	}

	// Clean expired snoozes before extracting IDs
	cleaned, cleanErr := dismissalStore.CleanExpiredSnoozes()
	if cleanErr != nil {
		log.Warn().Ctx(ctx).Err(cleanErr).Msg("failed to clean expired snoozes")
	} else if cleaned > 0 {
		if saveErr := dismissalStore.Save(); saveErr != nil {
			log.Warn().Ctx(ctx).Err(saveErr).
				Msg("failed to save dismissal state after cleaning expired snoozes")
		}
	}

	excludedIDs := dismissalStore.GetDismissedIDs()
	if len(excludedIDs) > 0 {
		log.Debug().Ctx(ctx).
			Int("excluded_count", len(excludedIDs)).
			Msg("excluding dismissed recommendation IDs from query")
	}

	return excludedIDs
}

// recommendationsFeature is the router feature name used to select recommendation plugins.
const recommendationsFeature = "Recommendations"

// actualCostsFeature is the router feature name used to select actual cost plugins.
const actualCostsFeature = "ActualCosts"

// capabilityRecommendations is the capability string for recommendation support.
const capabilityRecommendations = "recommendations"

// capabilityDismissRecommendations is the capability string for dismiss support.
const capabilityDismissRecommendations = "dismiss_recommendations"

// validateActualCostResourceTypes checks that all resources in a request have non-empty
// Type fields. Unlike full Validate(), this skips property key validation because actual
// cost resources from Pulumi state may contain keys with ':' (e.g., "pulumi:cloudId").
func validateActualCostResourceTypes(resources []ResourceDescriptor) error {
	for i, resource := range resources {
		if resource.Type == "" {
			return fmt.Errorf("invalid resource at index %d: %w: resource type is required",
				i, ErrResourceValidation)
		}
	}
	return nil
}

// hasOnlyPlaceholderResults reports whether every CostResult in results is a placeholder.
// A placeholder is identified by Adapter equal to adapterNone or by a non-nil Error. It
// returns true when all entries meet this condition, false if any entry contains real data.
func hasOnlyPlaceholderResults(results []CostResult) bool {
	for i := range results {
		if results[i].Adapter != adapterNone && results[i].Error == nil {
			return false
		}
	}
	return true
}

// pricingSpecCacheSuffix separates cache entries priced with the plugin
// pricing-spec fallback from those priced without it.
const pricingSpecCacheSuffix = "/pricing-spec"

// projectedCostCacheKey is the key this engine reads and writes for one
// resource. With the pricing-spec fallback on, the result can come from
// GetPricingSpec, so it must not share an entry with a run that has it off.
func (e *Engine) projectedCostCacheKey(resource ResourceDescriptor) (string, error) {
	key, err := generateProjectedCostResourceKey(resource)
	if err != nil {
		return "", err
	}
	key += pluginEnvCacheSuffix(e.envDigest)
	if e.pricingSpecFallback {
		key += pricingSpecCacheSuffix
	}
	key += e.usageProfileCacheSuffix()
	return key, nil
}

func (e *Engine) usageProfileCacheSuffix() string {
	if e == nil {
		return ""
	}
	label := config.UsageProfileLabel(e.usageProfile)
	if label == "default" {
		return ""
	}
	return "/profile-" + label
}

// projectedGrowthCacheSuffix versions cached projected results for GrowthType.
const projectedGrowthCacheSuffix = "/growth-v1"

// projectedPricingCacheSuffix versions cached projected results for
// PricingCategory and SpotInterruptionRisk.
// v2 also keeps the support lifecycle. v3 also keeps the plugin's cost
// breakdown: a v2 entry holds only the made-up unit price.
// v4 keeps included license identity and price comparisons.
const projectedPricingCacheSuffix = "/pricing-v4"

// ProjectedResourceCacheKey returns the projected-cost cache key for one resource.
// Callers that seed the cache, including overview, must use this key. It includes
// a digest of the flattened tag map.
func ProjectedResourceCacheKey(resource ResourceDescriptor) (string, error) {
	return generateProjectedCostResourceKey(resource)
}

// generateProjectedCostResourceKey builds a deterministic cache key for a projected cost lookup.
// The key has the format "projected/{provider}/{type}/{region}/{sku}/tags-{digest}".
// Region is extracted from "availabilityZone" or "region"; SKU from "instanceType", "type", or "sku".
// The digest covers the flattened tag map, so nested fields such as sku.capacity do not collide.
// When the resource has ref.* properties, "/refs-{digest}" is appended after the tag digest.
// When the resource sends attributes, "/attrs-{digest}" follows, since the tag digest cannot
// see values below the dotted-tag depth cap.
// Returns an error if resource.Type is empty.
func generateProjectedCostResourceKey(resource ResourceDescriptor) (string, error) {
	if resource.Type == "" {
		return "", errors.New("resource type is required for cache key generation")
	}

	region := extractStringProperty(resource.Properties, "availabilityZone", "region")
	sku := extractStringProperty(resource.Properties, "instanceType", "type", "sku")

	key := cache.BuildProjectedKey(resource.Provider, resource.Type, region, sku)
	key += "/tags-" + tagCacheSuffix(ConvertToProto(resource.Properties))
	if suffix := refCacheSuffix(resource.Properties); suffix != "" {
		key += "/refs-" + suffix
	}
	if suffix := attributesCacheSuffix(resource.Properties); suffix != "" {
		key += "/attrs-" + suffix
	}
	// Entries written before CostResult.GrowthType existed omit the field, and
	// an empty type is also a valid "no growth" answer. A new suffix misses
	// those entries so the next lookup stores the plugin's model.
	key += projectedGrowthCacheSuffix
	// Entries written before CostResult.PricingCategory existed hold no spot
	// data. Reading one back would show a spot resource as on-demand.
	key += projectedPricingCacheSuffix
	return key, nil
}

// generateActualCostCacheKey builds a deterministic cache key for an actual cost request.
// The returned key encodes a prefix of the form "actual/{provider}/{types}/{from}/{to}/{filter-hash}"
// and incorporates request-level options to ensure uniqueness.
//
// The function derives the provider from the first resource's Provider field, or "multi" if none
// is available. It collects all resource types, and includes a hashed filter map that contains:
// - fallback_estimate flag
// - adapter (when set)
// - sorted resource IDs (when present)
// - all request tags (prefixed with "tag:")
//
// GroupBy is not part of the key. The fetch stores per-resource rows, and
// grouping is applied when those rows are shown.
//
// The resulting string is suitable for use as a cache key and is deterministic for equivalent
// request contents.
func generateActualCostCacheKey(request ActualCostRequest) string {
	// Collect resource types.
	resourceTypes := make([]string, 0, len(request.Resources))
	for _, r := range request.Resources {
		resourceTypes = append(resourceTypes, r.Type)
	}

	// Determine provider from resources.
	// Uses the first resource's provider when available; defaults to "multi" for
	// empty or multi-provider requests. This is an approximation — requests
	// spanning multiple providers will use the first resource's provider in the
	// key, but uniqueness is still preserved because sorted resourceIDs and
	// filters (including tags and adapter) are hashed into the key via
	// cache.BuildActualKey.
	provider := "multi"
	if len(request.Resources) > 0 && request.Resources[0].Provider != "" {
		provider = request.Resources[0].Provider
	}

	return cache.BuildActualKey(provider, resourceTypes, request.From, request.To, actualCostCacheFilters(request))
}

// actualCostCacheFilters returns the request fields hashed into the actual
// cost cache key: tags, adapter, resource IDs, descriptor digests, and the
// options that change what an entry holds.
func actualCostCacheFilters(request ActualCostRequest) map[string]string {
	filters := make(map[string]string)
	filters["fallback_estimate"] = strconv.FormatBool(request.FallbackEstimate)
	// A window price and a state-based estimate share From/To. Keep them apart
	// so one cannot be served as the other. The default (false) leaves the
	// existing key unchanged.
	if request.SkipStateEstimate {
		filters["skip_state_estimate"] = strconv.FormatBool(request.SkipStateEstimate)
	}
	// Collecting plugin day buckets must not reuse a total-only cache entry,
	// which has no observations. Cost actual leaves this unset, so its key
	// stays the same. v2 buckets carry Estimated and CommitmentIDs; a v1 entry
	// would read every bucket as billed. v3 entries carry CloudIdentity; a v2
	// entry would store its days with no owner.
	if request.RetainDailyObservations {
		filters["daily_observations"] = "v3"
	}
	// The same window without this starts at the creation time.
	if request.BeforeCreation {
		filters["before_creation"] = strconv.FormatBool(request.BeforeCreation)
	}
	// A calculated tail and a billed-only row hold different totals, and
	// yesterday's cutoff is not today's. A window that does not cross the
	// cutoff keeps the key it had before settlement existed.
	if settlementChangesResult(request) {
		filters["settled_cutoff"] = request.SettledCutoff.UTC().Format(time.RFC3339)
		if request.BilledOnly {
			filters["actual_basis"] = "billed"
		} else {
			filters["actual_basis"] = "calculated"
		}
	}
	if request.Adapter != "" {
		filters["adapter"] = request.Adapter
	}
	// Include resource IDs in filter hash for determinism.
	resourceIDs := make([]string, 0, len(request.Resources))
	for _, r := range request.Resources {
		if r.ID != "" {
			resourceIDs = append(resourceIDs, r.ID)
		}
	}
	if len(resourceIDs) > 0 {
		sort.Strings(resourceIDs)
		filters["resource_ids"] = strings.Join(resourceIDs, ",")
	}
	for k, v := range request.Tags {
		filters["tag:"+k] = v
	}
	// The tag filter once compared top-level properties instead of the
	// resource's tags (#2536), so an entry stored under that rule holds the
	// wrong rows. Requests without a tag filter keep their existing keys.
	if len(request.Tags) > 0 {
		filters["tag_match"] = "tags-v2"
	}
	// Plugins may price actual cost from the resource descriptor, so a changed
	// declared input must not reuse an older answer. Resources that send no
	// descriptor content add nothing, which keeps their existing keys.
	var descriptorDigests []string
	for _, r := range request.Resources {
		if suffix := actualDescriptorCacheSuffix(r); suffix != "" {
			descriptorDigests = append(descriptorDigests, r.ID+"="+suffix)
		}
	}
	if len(descriptorDigests) > 0 {
		sort.Strings(descriptorDigests)
		filters["descriptor"] = strings.Join(descriptorDigests, ",")
	}
	return filters
}

func pluginEnvCacheSuffix(digest string) string {
	if digest == "" {
		return ""
	}
	return "/penv-" + digest
}

func (e *Engine) actualCostCacheKey(request ActualCostRequest) string {
	return generateActualCostCacheKey(request) + pluginEnvCacheSuffix(e.envDigest)
}

// actualDescriptorCacheSuffix digests what GetActualCostRequest.resource
// carries for r: its flattened tags, which include ref.* references, and its
// attributes. It is empty when no descriptor is sent (no provider or type) or
// the descriptor would carry neither.
func actualDescriptorCacheSuffix(r ResourceDescriptor) string {
	if r.Provider == "" || r.Type == "" {
		return ""
	}
	tags := ConvertToProto(r.Properties)
	attrs := attributesCacheSuffix(r.Properties)
	if len(tags) == 0 && attrs == "" {
		return ""
	}
	return "tags-" + tagCacheSuffix(tags) + "/attrs-" + attrs
}

// tryProjectedCostCache attempts to retrieve cached projected cost results for the
// given resource. Returns the cached results if found, or nil on cache miss/error.
// The key has no resource ID, so identical resources share one entry; each hit
// is re-keyed to the requesting resource's ID.
func (e *Engine) tryProjectedCostCache(ctx context.Context, resource ResourceDescriptor) []CostResult {
	if e.cache == nil || !e.cache.IsEnabled() {
		return nil
	}

	key, err := e.projectedCostCacheKey(resource)
	if err != nil {
		return nil
	}

	entry, err := e.cache.Get(key)
	if err != nil {
		return nil
	}

	var results []CostResult
	if unmarshalErr := json.Unmarshal(entry.Data, &results); unmarshalErr != nil {
		log := logging.FromContext(ctx)
		log.Warn().Ctx(ctx).Err(unmarshalErr).
			Str("component", "engine").
			Str("operation", "tryProjectedCostCache:unmarshal").
			Str("resource_type", resource.Type).
			Msg("failed to unmarshal cached projected cost")
		return nil
	}

	for i := range results {
		results[i].ResourceID = resource.ID
		results[i].Adapter += cachedAdapterSuffix
	}

	return results
}

// storeProjectedCostCache stores projected cost results in the cache.
func (e *Engine) storeProjectedCostCache(ctx context.Context, resource ResourceDescriptor, results []CostResult) {
	if e.cache == nil || !e.cache.IsEnabled() {
		return
	}

	key, err := e.projectedCostCacheKey(resource)
	if err != nil {
		return
	}

	data, marshalErr := json.Marshal(results)
	if marshalErr != nil {
		log := logging.FromContext(ctx)
		log.Warn().Ctx(ctx).Err(marshalErr).
			Str("component", "engine").
			Str("operation", "storeProjectedCostCache:marshal").
			Str("resource_type", resource.Type).
			Msg("failed to marshal projected cost results")
		return
	}

	// Use first result's ExpiresAt for projected cost (single resource per cache key)
	var expiresAt *time.Time
	if len(results) > 0 {
		expiresAt = results[0].ExpiresAt
	}

	e.storeCacheEntry(ctx, key, data, expiresAt, "storeProjectedCostCache")
}

// tryActualCostCache attempts to retrieve cached actual cost results for the given
// request. Returns the cached results if found, or nil on cache miss/error.
func (e *Engine) tryActualCostCache(ctx context.Context, request ActualCostRequest) []CostResult {
	if e.cache == nil || !e.cache.IsEnabled() {
		return nil
	}

	key := e.actualCostCacheKey(request)

	entry, err := e.cache.Get(key)
	if err != nil {
		return nil
	}

	var results []CostResult
	if unmarshalErr := json.Unmarshal(entry.Data, &results); unmarshalErr != nil {
		log := logging.FromContext(ctx)
		log.Warn().Ctx(ctx).Err(unmarshalErr).
			Str("component", "engine").
			Str("operation", "tryActualCostCache:unmarshal").
			Msg("failed to unmarshal cached actual cost results")
		return nil
	}

	// The label is rebuilt from the stored bounds so an entry written by an
	// older FormatPeriod does not keep its old text.
	for i := range results {
		results[i].Adapter += cachedAdapterSuffix
		if results[i].CostPeriod != "" && !results[i].StartDate.IsZero() && !results[i].EndDate.IsZero() {
			results[i].CostPeriod = FormatPeriod(results[i].StartDate, results[i].EndDate)
		}
	}

	return results
}

// storeActualCostCacheIfClean stores actual cost results only when no errors occurred.
// This prevents caching partial/incorrect results from transient plugin failures.
func (e *Engine) storeActualCostCacheIfClean(
	ctx context.Context, request ActualCostRequest, result *CostResultWithErrors,
) {
	if len(result.Errors) == 0 {
		e.storeActualCostCache(ctx, request, result.Results)
	}
}

// storeActualCostCache stores actual cost results in the cache.
func (e *Engine) storeActualCostCache(ctx context.Context, request ActualCostRequest, results []CostResult) {
	if e.cache == nil || !e.cache.IsEnabled() {
		return
	}

	key := e.actualCostCacheKey(request)

	data, marshalErr := json.Marshal(results)
	if marshalErr != nil {
		log := logging.FromContext(ctx)
		log.Warn().Ctx(ctx).Err(marshalErr).
			Str("component", "engine").
			Str("operation", "storeActualCostCache:marshal").
			Msg("failed to marshal actual cost results")
		return
	}

	// Use earliest ExpiresAt across all results (conservative: shortest TTL wins).
	// When the batch is mixed (some nil, some past), only consider future timestamps
	// to prevent one stale result from skipping caching for results with no hint.
	// When ALL timestamps are past, the earliest past value is used (triggering skip).
	var earliest *time.Time
	hasNilExpiry := false
	for i := range results {
		if results[i].ExpiresAt == nil {
			hasNilExpiry = true
		} else if earliest == nil || results[i].ExpiresAt.Before(*earliest) {
			earliest = results[i].ExpiresAt
		}
	}
	// If batch mixes nil-expiry results with a past-only earliest, ignore the
	// past timestamp so nil-expiry results can still benefit from default TTL.
	if hasNilExpiry && earliest != nil && time.Until(*earliest) <= 0 {
		earliest = nil
	}

	e.storeCacheEntry(ctx, key, data, earliest, "storeActualCostCache")
}

// storeCacheEntry stores data in the cache, using plugin TTL hints when present.
// When expiresAt is nil, uses the store's default TTL via Set().
// When expiresAt is in the past, skips caching entirely.
// When expiresAt is in the future, uses SetWithTTL() with the calculated TTL.
func (e *Engine) storeCacheEntry(
	ctx context.Context, key string, data json.RawMessage,
	expiresAt *time.Time, operation string,
) {
	if expiresAt == nil {
		if setErr := e.cache.Set(key, data); setErr != nil {
			log := logging.FromContext(ctx)
			log.Warn().Ctx(ctx).Err(setErr).
				Str("component", "engine").
				Str("operation", operation+":set").
				Msg("failed to cache cost results")
		}
		return
	}

	ttlSeconds, skip, capped := cache.CalculatePluginTTL(expiresAt, 0)
	log := logging.FromContext(ctx)
	if skip {
		log.Debug().Ctx(ctx).
			Str("component", "engine").
			Str("operation", operation).
			Msg("caching skipped: plugin expires_at is in the past")
		return
	}

	if capped {
		log.Warn().Ctx(ctx).
			Str("component", "engine").
			Str("operation", operation).
			Int("capped_ttl_seconds", ttlSeconds).
			Msg("plugin TTL capped at maximum")
	}
	log.Debug().Ctx(ctx).
		Str("component", "engine").
		Str("operation", operation).
		Int("plugin_ttl_seconds", ttlSeconds).
		Msg("using plugin TTL hint")

	if setErr := e.cache.SetWithTTL(key, data, ttlSeconds); setErr != nil {
		log.Warn().Ctx(ctx).Err(setErr).
			Str("component", "engine").
			Str("operation", operation+":setWithTTL").
			Msg("failed to cache cost results with plugin TTL")
	}
}
