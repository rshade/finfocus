# Upgrade to finfocus-spec v0.8.2: impact-only actual costs, estimate breakdown, pre-filters, and conformance

v0.8.2 removed and renamed nothing in the protocol. Bumping `go.mod` is the
whole upgrade for plugins that do not hit the new conformance probes or the
impact-only and scorer validation rules.

## What changed

- **Impact-only actual costs and metric provenance**: `ActualCostResult` adds
  `cost_not_reported`, and `ImpactMetric` adds `provenance`.
  - When `cost_not_reported` is true, `cost` must be `0` and `impact_metrics`
    must be non-empty. Hosts exclude `cost_not_reported` rows from money totals.
  - `ValidateActualCostResponse` and `RPCCorrectness_GetActualCostProvenance`
    call `pluginsdk.ValidateActualCostImpact` (`pluginsdk.ErrInvalidImpactOnly`),
    checking `cost_not_reported` consistency, non-nil metrics, and valid
    `ImpactMetric.provenance` (`pluginsdk.ImpactMetricProvenance`).
- **Conformance gap closure and manifest spec-version check**:
  - Standard conformance adds `RPCCorrectness_DryRun`, `RPCCorrectness_BatchCost`,
    `RPCCorrectness_ResolveResourceTypes`, `RPCCorrectness_GetCarbonEmissions`,
    `RPCCorrectness_DismissRecommendation`, and
    `RPCCorrectness_GetRecommendationHistory`.
  - When a plugin declares `Capabilities` explicitly, unlisted `DRY_RUN`,
    `DISMISS_RECOMMENDATIONS`, `HISTORICAL_CARBON`, and `RECOMMENDATION_HISTORY`
    RPCs must return `Unimplemented`.
  - `pluginsdk.WithManifestSpecVersion` enables
    `RPCCorrectness_SpecVersionMatchesManifest` to compare `GetPluginInfo`
    `spec_version` with the manifest (`pluginsdk.CheckManifestSpecVersion`,
    `pluginsdk.ErrSpecVersionMismatch`, ignoring a single leading `v`).
  - `plugintesting.RunUsageSourceConformance` and Connect transport parity checks
    are available for usage-source and Connect testing.
- **Recommendation history capability (`PLUGIN_CAPABILITY_RECOMMENDATION_HISTORY`)**:
  Capability `25` identifies `GetRecommendationHistory`. Because the generated
  unimplemented server already defines `GetRecommendationHistory`, implementing
  `pluginsdk.RecommendationHistoryProvider` alone does not infer the capability;
  implement `pluginsdk.RecommendationHistorySupport` (`SupportsRecommendationHistory() bool`)
  or list the capability explicitly.
- **`EstimateCostResponse.cost_breakdown`**: Optional component breakdown map
  (`pluginsdk.WithEstimateCostBreakdown`), validated by
  `ValidateEstimateCostResponse` with the same rules as
  `GetProjectedCostResponse.cost_breakdown` (at most 32 entries, `[a-z][a-z0-9_]*`
  keys, finite non-negative values summing to `cost_monthly` within
  `max(0.01, 0.001 * cost_monthly)`).
- **Region and billing-mode pre-filters on `supported_resources`**:
  `ProviderResources.regions` (exact case-sensitive strings, 2-30 characters,
  1-1024 unique entries) and `billing_modes` (exact manifest billing modes) can
  now be advertised via `pluginsdk.WithSupportedRegions`,
  `pluginsdk.WithSupportedBillingModes`, and queried with
  `pluginsdk.AdvertisesResource`. `RPCCorrectness_SupportedResourcesMatchSupports`
  checks advertised `regions` against the sample resource and checks
  `billing_modes` when `plugintesting.WithBillingMode` is supplied.
  `supported_lifecycle` and `supported_vulnerabilities` still require `regions`
  and `billing_modes` to be empty.
- **Scorer policy context, cache hint, and sustainability category**:
  - `ResourceRecommendationInfo.policy_evaluation` carries a
    `google.protobuf.Any` packing `finfocus.v1.PolicyEvaluation`
    (`pluginsdk.PackPolicyEvaluation`, `pluginsdk.UnpackPolicyEvaluation`,
    `pluginsdk.ValidatePackedPolicyEvaluation`). `ValidateScoreRecommendationsRequest`
    and `RunScorerConformance` (`policy_context_accepted`,
    `policy_context_rejected`) require `InvalidArgument` on a wrong `type_url` or
    invalid policy outcomes.
  - `ScorerInfo.valid_for` (`google.protobuf.Duration`) hints how long a host
    may reuse a scorer response (`0` means do not reuse; negative or invalid
    durations are rejected by `ValidateScoreRecommendationsResponse`).
  - `RecommendationCategory` adds `RECOMMENDATION_CATEGORY_SUSTAINABILITY`.
- **SDK ergonomics**:
  - `pluginsdk.Run` adds `manifest`, `info`, and `validate-config` CLI
    subcommands.
  - `pluginsdk.Client` adds `GetPluginInfo`, `DryRun`, `ResolveResourceTypes`,
    `GetCarbonEmissions`, typed accessors for the other 9 services, and
    `pluginsdk.RecordIterator` (`NewRecordIterator`) for paginated RPCs.
  - Added IaC plan-format mapping helpers (`PlanFormatTerraformPlan`,
    `PlanFormatOpenTofuPlan`, `PlanFormatCloudFormationChangeSet`,
    `MapPlanChange`, `MapTerraformPlanActions`, `MapCloudFormationChange`),
    JSON-LD record serializers with NDJSON streaming, and REST gateway routes
    with call headers for the remaining services.

## Validation checks to verify

- Plugins declaring explicit `Capabilities` and running Standard conformance:
  ensure `DRY_RUN`, `DISMISS_RECOMMENDATIONS`, `HISTORICAL_CARBON`, and
  `RECOMMENDATION_HISTORY` match what the server actually implements, and use
  `pluginsdk.RecommendationHistorySupport` if you serve `GetRecommendationHistory`.
- Plugins returning `ActualCostResult` with `impact_metrics` or
  `cost_not_reported`: ensure `cost_not_reported=true` pairs with `cost == 0`
  and non-empty `impact_metrics`, and every `ImpactMetric` has a defined
  `provenance`.
- Scorer plugins calling `ValidateScoreRecommendationsRequest` or running
  `RunScorerConformance`: ensure `InvalidArgument` is returned for invalid
  `policy_evaluation` attachments and `ScorerInfo.valid_for` (if set) is
  non-negative.

## Optional

These are new and need opting in. None is needed to keep working:

| Feature | Interface or helpers |
| --- | --- |
| Impact-only actual costs | `ActualCostResult.cost_not_reported`, `ImpactMetric.provenance` |
| Estimate cost breakdown | `pluginsdk.WithEstimateCostBreakdown` |
| Region / billing-mode pre-filters | `pluginsdk.WithSupportedRegions`, `pluginsdk.WithSupportedBillingModes`, `pluginsdk.AdvertisesResource` |
| Recommendation history discovery | `pluginsdk.RecommendationHistorySupport`, `PLUGIN_CAPABILITY_RECOMMENDATION_HISTORY` |
| Scorer policy context & cache hint | `pluginsdk.PackPolicyEvaluation`, `UnpackPolicyEvaluation`, `ScorerInfo.valid_for` |
| Sustainability category | `RECOMMENDATION_CATEGORY_SUSTAINABILITY` |
| Manifest / info / validate-config CLI | `pluginsdk.Run` subcommands |
| Unified service clients & iterators | `pluginsdk.Client` service accessors, `pluginsdk.NewRecordIterator` |
| IaC plan-format mapping | `pluginsdk.MapPlanChange`, `PlanFormat*` constants |
| JSON-LD record serializers | `sdk/go/jsonld` (`CarbonEmissionRecord`, `Recommendation`, `AllocationRow`, NDJSON) |

Do not adopt these as part of an upgrade. Each is a feature with its own
review.
