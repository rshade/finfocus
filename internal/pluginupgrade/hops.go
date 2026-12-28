// Package pluginupgrade moves a FinFocus plugin project from one
// finfocus-spec version to a newer one. It detects the version a plugin
// builds against, plans the hops between that version and a target, and
// applies the edits that need no judgment. Everything else is listed as a
// manual step with a migration guide, which the finfocus-plugin-upgrade agent
// skill works through.
package pluginupgrade

const (
	// Module is the finfocus-spec Go module path.
	Module = "github.com/rshade/finfocus-spec"

	// minimumVersion is the oldest release this package upgrades from: the
	// first published under the finfocus-spec module path.
	minimumVersion = "v0.5.0"

	// GuideBaseURL is where the migration guides are published.
	GuideBaseURL = "https://github.com/rshade/finfocus/blob/main/agent-skills/finfocus-plugin-upgrade/references/"
)

// Hop is the step up to one finfocus-spec release that requires action from
// a plugin author. Releases between hops need no action beyond the go.mod
// version.
type Hop struct {
	To        string   `json:"to"`
	MinGo     string   `json:"min_go,omitempty"`
	Summary   string   `json:"summary"`
	Automatic []string `json:"automatic,omitempty"`
	Manual    []string `json:"manual,omitempty"`
	Guide     string   `json:"guide"`
	GuideURL  string   `json:"guide_url"`
}

// hops is ordered by To. Each entry needs a guide named Guide in
// agent-skills/finfocus-plugin-upgrade/references/; TestHopsMatchGuides
// enforces it, and TestHopsReachCoreSpecVersion requires a hop for the
// finfocus-spec version core builds against.
//
//nolint:gochecknoglobals // Immutable migration table; Hops returns copies.
var hops = []Hop{
	{
		To:      "v0.5.7",
		MinGo:   "1.25.7",
		Summary: "DryRun handlers take a context",
		Manual: []string{
			"Change HandleDryRun(req) to HandleDryRun(ctx context.Context, req) on DryRunHandler implementations",
		},
		Guide: "to-v0.5.7.md",
	},
	{
		To:      "v0.6.0",
		Summary: "Batch validation returns a result type; validation errors are typed",
		Manual: []string{
			"Update callers of pluginsdk.ValidateBatchCostRequest: it returns (BatchCostValidationResult, error)",
			"Replace string matching on validation errors with errors.Is against the ValidationError sentinels",
			"Expect oversized ResourceDescriptor fields to be rejected by validation",
		},
		Guide: "to-v0.6.0.md",
	},
	{
		To:        "v0.6.1",
		MinGo:     "1.27.1",
		Summary:   "Go 1.27.1 required",
		Automatic: []string{"Raise the go directive to 1.27.1"},
		Manual:    []string{"Update the Go version in CI workflows and Dockerfiles to 1.27.1"},
		Guide:     "to-v0.6.1.md",
	},
	{
		To:      "v0.6.2",
		Summary: "Supports answers reach the host; capabilities are checked",
		Manual: []string{
			"Implement SupportsProvider: the default answer now reaches hosts as Supported:false " +
				"(finfocus core fails open on it; other hosts may not)",
			"If GetPluginInfo sets Capabilities by hand, make sure it lists every implemented service",
		},
		Guide: "to-v0.6.2.md",
	},
	{
		To:      "v0.7.0",
		Summary: "Additive release; no changes required",
		Guide:   "to-v0.7.0.md",
	},
	{
		To:      "v0.7.1",
		Summary: "Additive release; one scorer field deprecated",
		Manual: []string{
			"Scorer plugins only: set ScorerInfo.ProviderRequestIds and keep ProviderRequestId as its first entry " +
				"(the single field is deprecated, so staticcheck flags it)",
		},
		Guide: "to-v0.7.1.md",
	},
	{
		To:      "v0.7.2",
		Summary: "Additive release; manifests are validated more strictly; provider means the cloud",
		Manual: []string{
			"If manifest validation reports two keys for one field, keep one key",
			"Plugins that list a package name such as azure-native in GetPluginInfo.providers can list " +
				"the cloud only; core now sends aws, azure, or gcp as the provider and keeps the package in resource_type",
		},
		Guide: "to-v0.7.2.md",
	},
	{
		To:      "v0.7.3",
		Summary: "Additive release; ResourceDescriptor.attributes; tag values up to 2048 bytes",
		Guide:   "to-v0.7.3.md",
	},
	{
		To:      "v0.7.4",
		Summary: "Additive release; GetActualCostRequest.resource",
		Guide:   "to-v0.7.4.md",
	},
	{
		To:      "v0.7.5",
		Summary: "Additive release; include_dismissed on recommendations; handler status codes preserved",
		Manual: []string{
			"Recommendation plugins that store dismissals: omit dismissed recommendations unless the host sets " +
				"include_dismissed; excluded_recommendation_ids still wins",
			"Handlers: pluginsdk now preserves your gRPC status codes instead of wrapping them as Internal; " +
				"do not return upstream call statuses as is",
		},
		Guide: "to-v0.7.5.md",
	},
	{
		To:      "v0.7.6",
		Summary: "Additive release; plugins can advertise their settings in GetPluginInfo",
		Manual: []string{
			"Optional: declare the environment variables your plugin reads with pluginsdk.WithSettings so the host " +
				"can list and inject them; a malformed settings list is rejected, so run your conformance tests",
		},
		Guide: "to-v0.7.6.md",
	},
	{
		To:      "v0.7.7",
		Summary: "Additive release; spot on-demand equivalent cost; optional cost parsing and recommendation history",
		Manual: []string{
			"Spot pricing plugins: set the on-demand equivalent (pluginsdk.WithProjectedCostOnDemandEquivalent / " +
				"WithOnDemandEquivalent) on DYNAMIC results; a value on any other category fails validation",
			"Plugins that list PLUGIN_CAPABILITY_COST_PARSE: advertise pluginsdk.WithParseLimits or " +
				"GetPluginInfo is rejected",
		},
		Guide: "to-v0.7.7.md",
	},
	{
		To:      "v0.7.8",
		Summary: "Additive release; optional ParsedResource.action hint",
		Manual: []string{
			"Cost-parse plugins that set ParsedResource.action: use only defined ParseAction values, " +
				"because response validation rejects an unknown number",
		},
		Guide: "to-v0.7.8.md",
	},
	{
		To:      "v0.7.9",
		Summary: "Additive release; conformance honors the capabilities a plugin declares",
		Manual: []string{
			"If GetPluginInfo sets Capabilities by hand, list every implemented service and rerun conformance: " +
				"the suite now requires Unimplemented for each unlisted actual-cost, projected-cost, " +
				"pricing-spec, or budgets capability",
		},
		Guide: "to-v0.7.9.md",
	},
	{
		To:      "v0.7.10",
		Summary: "Additive release; optional historical carbon inventory via GetCarbonEmissions",
		Manual: []string{
			"Plugins that report provider monthly carbon inventory: implement pluginsdk.HistoricalCarbonProvider " +
				"and advertise PLUGIN_CAPABILITY_HISTORICAL_CARBON explicitly, because the SDK never infers it",
		},
		Guide: "to-v0.7.10.md",
	},
	{
		To:      "v0.7.11",
		Summary: "Additive release; optional spot category and interruption risk on Recommendation",
		Manual: []string{
			"Plugins that recommend spot capacity: set Recommendation.pricing_category to DYNAMIC and, when known, " +
				"spot_interruption_risk_score above 0 and at most 1.0; a non-zero score is valid only with DYNAMIC",
		},
		Guide: "to-v0.7.11.md",
	},
	{
		To:      "v0.7.12",
		Summary: "Additive release; Supports can read the capability the host asks about",
		Manual: []string{
			"Plugins whose support differs by operation: read pluginsdk.RequestedCapability(req) in " +
				"SupportsProvider.Supports and answer for that capability; UNSPECIFIED still means any capability",
			"Plugins that declare PLUGIN_CAPABILITY_RECOMMENDATIONS: serve GetRecommendations, " +
				"because the conformance spot check now fails a declared capability that returns Unimplemented",
		},
		Guide: "to-v0.7.12.md",
	},
	{
		To:      "v0.7.13",
		Summary: "Additive release; actual-cost provenance and supported_resources",
		Manual: []string{
			"Optional, for plugins that return actual cost: set ActualCostResult.provenance to " +
				"COST_PROVENANCE_BILLED when the number comes from billing data, or COST_PROVENANCE_ESTIMATED " +
				"when the plugin computed it. Leaving it unset stays valid (COST_PROVENANCE_UNSPECIFIED)",
			"Plugins that want hosts to skip types they never price: set GetPluginInfo.supported_resources " +
				"with pluginsdk.WithSupportedResources. An empty map is no hint, and Supports stays the authority",
			"Conformance: pass pluginsdk.WithExpectedName(PluginName) when the check should reject another served name",
		},
		Guide: "to-v0.7.13.md",
	},
	{
		To:      "v0.8.0",
		Summary: "Connect clients take plain messages; handlers register on a connect.Server",
		Manual: []string{
			"Plugins that import connectrpc.com/connect: import connectrpc.com/connect/v2, " +
				"and change ClientConfig.ConnectOptions to []connecthttp.Option",
			"Plugins that call pluginsdk.Client.Inner(): methods take and return the protobuf message, " +
				"not connect.Request or connect.Response",
			"Plugins that mount a Connect handler: call pbcconnect.Register*Handler on a *connect.Server. " +
				"New*Handler is gone. gRPC Register*Server is unchanged",
		},
		Guide: "to-v0.8.0.md",
	},
	{
		To:      "v0.8.1",
		Summary: "Additive release; FOCUS 1.5 columns, recommendation impact metrics, anomaly overspend, PolicySourceService",
		Manual: []string{
			"Plugins that build FocusCostRecord or ContractCommitment: ValidateFocusRecord now checks FOCUS 1.5 " +
				"columns (allocated_service_name, principal_id, credential_id, requester_details); pricing_currency " +
				"rejects lowercase/mixed-case ISO 4217 variants (e.g. \"usd\") while allowing consumption currencies " +
				"such as \"Credits\"; ValidateContractCommitment drops Quarter(s) and requires the largest whole unit",
			"Plugins that return RecommendationImpact or RecommendationSummary: ValidateRecommendationImpact now " +
				"rejects NaN/Inf estimated_savings and validates current_impact_metrics and projected_impact_metrics " +
				"(also checked by conformance); ValidateRecommendation allows negative estimated_savings on ANOMALY " +
				"recommendations, and CalculateRecommendationSummary excludes ANOMALY from savings totals and sums " +
				"negative anomaly savings into total_anomaly_overspend",
			"Optional: PolicySourceService (PLUGIN_CAPABILITY_POLICY_SOURCE, pluginsdk.PolicySourceProvider) is " +
				"new and opt-in; do not adopt it as part of a routine SDK upgrade",
		},
		Guide: "to-v0.8.1.md",
	},
	{
		To:      "v0.8.2",
		Summary: "Additive release; impact-only actual costs, estimate cost_breakdown, region/billing-mode pre-filters, recommendation history capability, scorer policy context, plugin CLI subcommands",
		Manual: []string{
			"Plugins that declare explicit Capabilities and run Standard conformance: the suite now tests DryRun, " +
				"DismissRecommendation, BatchCost, ResolveResourceTypes, GetCarbonEmissions, and GetRecommendationHistory, " +
				"and requires Unimplemented for unlisted DRY_RUN, DISMISS_RECOMMENDATIONS, HISTORICAL_CARBON, and " +
				"RECOMMENDATION_HISTORY capabilities; plugins serving GetRecommendationHistory should implement " +
				"pluginsdk.RecommendationHistorySupport (or advertise PLUGIN_CAPABILITY_RECOMMENDATION_HISTORY " +
				"explicitly) because RecommendationHistoryProvider alone does not infer it",
			"Plugins that return ActualCostResult with impact_metrics or cost_not_reported: ValidateActualCostResponse " +
				"and conformance (RPCCorrectness_GetActualCostProvenance) now enforce ValidateActualCostImpact " +
				"(cost_not_reported=true requires zero cost and non-empty impact_metrics; every metric must be non-nil " +
				"with a valid provenance)",
			"Scorer plugins running RunScorerConformance: ValidateScoreRecommendationsRequest and conformance now " +
				"validate ResourceRecommendationInfo.policy_evaluation (wrong Any type_url or invalid PolicyEvaluation " +
				"outcomes must return InvalidArgument), and ValidateScoreRecommendationsResponse rejects negative or " +
				"invalid ScorerInfo.valid_for durations",
			"Optional: EstimateCostResponse.cost_breakdown (pluginsdk.WithEstimateCostBreakdown), supported_resources " +
				"regions/billing_modes pre-filters (WithSupportedRegions, WithSupportedBillingModes), " +
				"RECOMMENDATION_CATEGORY_SUSTAINABILITY, pluginsdk.WithManifestSpecVersion conformance check, " +
				"pluginsdk.Run subcommands (manifest, info, validate-config), unified pluginsdk.Client service accessors " +
				"and page iterators, IaC plan format helpers, and JSON-LD record serializers are opt-in; do not adopt " +
				"them as part of a routine SDK upgrade",
		},
		Guide: "to-v0.8.2.md",
	},
	{
		To:      "v0.8.3",
		Summary: "Additive release; GPU and token usage metrics, allocation cost_components, CostEventSourceService",
		Manual: []string{
			"Usage-source plugins: give every GetStats row a nonblank metric and unit, because " +
				"ValidateStatsResponse and RunUsageSourceConformance now reject a blank one",
			"Allocator plugins that set AllocationRow.cost_components: make the map sum to total_cost, and make its " +
				"cpu and mem entries, when present, equal cpu_cost and mem_cost. Rows without the map keep the old rule",
			"Optional: CostEventSourceService (PLUGIN_CAPABILITY_COST_EVENT_SOURCE, " +
				"pluginsdk.CostEventSourceProvider) is new and opt-in; do not adopt it as part of a routine SDK upgrade",
		},
		Guide: "to-v0.8.3.md",
	},
	{
		To:      "v0.8.4",
		Summary: "Additive release; conformance can test a compiled plugin binary or a running address",
		Guide:   "to-v0.8.4.md",
	},
	{
		To:      "v0.8.5",
		Summary: "Additive release; shared rate card format",
		Guide:   "to-v0.8.5.md",
	},
	{
		To:      "v0.8.6",
		Summary: "Batch fallback passes the resource descriptor to GetActualCost",
		Guide:   "to-v0.8.6.md",
	},
	{
		To:      "v0.8.7",
		Summary: "Standalone Go conformance runners and a TypeScript servePlugin helper",
		Guide:   "to-v0.8.7.md",
	},
	{
		To:      "v0.8.8",
		Summary: "Additive release; ownership, scoped cost, unit metric, and SKU price sources",
		Guide:   "to-v0.8.8.md",
	},
	{
		To:      "v0.8.9",
		Summary: "Additive release; actual costs can declare which billed days they cover",
		Guide:   "to-v0.8.9.md",
	},
}

// Hops returns a copy of the hop table, oldest first, with guide URLs set.
func Hops() []Hop {
	out := make([]Hop, len(hops))
	for i, h := range hops {
		h.Automatic = append([]string(nil), h.Automatic...)
		h.Manual = append([]string(nil), h.Manual...)
		h.GuideURL = GuideBaseURL + h.Guide
		out[i] = h
	}
	return out
}
