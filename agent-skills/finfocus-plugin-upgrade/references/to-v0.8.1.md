# Upgrade to finfocus-spec v0.8.1: FOCUS 1.5, recommendation metrics, and policy source

v0.8.1 removed and renamed nothing in the protocol. Bumping `go.mod` is the
whole upgrade for plugins that do not trigger the stricter FOCUS 1.5 or
recommendation validation rules.

## What changed

- **FOCUS 1.5 Cost and Usage columns**: `FocusCostRecord` adds
  `allocated_service_name`, `principal_id`, `credential_id`, and
  `requester_details`, with builder methods `WithAllocatedServiceName`,
  `WithPrincipalID`, `WithCredentialID`, and `WithRequesterDetails`.
  - `allocated_service_name` requires `allocated_method_id` (`WithAllocation`).
  - `principal_id` or `credential_id` requires `requester_details`, validated
    against the FOCUS 1.5 `RequesterDetailsObject` JSON array schema.
  - Personal data: `requester_details` can identify a person (names, email
    addresses). Never print or log it by default.
  - `pluginsdk.FocusFieldNames()` now returns 72 fields (up from 68).
- **FOCUS 1.5 `pricing_currency` and commitment durations**:
  - `pricing_currency` accepts active ISO 4217 codes or consumption currencies
    such as `"Credits"` via `pluginsdk.IsValidPricingCurrency`, rejecting
    case variants of ISO codes (such as `"usd"`).
  - `ContractCommitmentDurationType` in `ValidateContractCommitment` and
    `BuildFocus14` drops `Quarter(s)` and requires the largest whole unit
    (for example, `"1 Year"` rather than `"12 Months"`).
- **Recommendation impact metrics**: `RecommendationImpact` adds
  `current_impact_metrics` and `projected_impact_metrics`
  (`pluginsdk.CanonicalImpactMetricUnit`, `pluginsdk.NewImpactMetric`; canonical
  units `"gCO2e"`, `"kWh"`, `"L"`). `ValidateRecommendationImpact` and
  conformance (`testGetRecommendationsSpot`) validate these lists when present.
- **Anomaly negative savings and overspend summary**:
  - `ValidateRecommendationImpact` rejects `NaN` and infinite
    `estimated_savings`.
  - `ValidateRecommendation` allows negative `estimated_savings` on `ANOMALY`
    recommendations to represent cost overspend above baseline.
  - `RecommendationSummary` adds `total_anomaly_overspend`, and
    `CalculateRecommendationSummary` excludes `ANOMALY` recommendations from
    `total_estimated_savings`, `savings_by_category`, and
    `savings_by_action_type`.
- **`PolicySourceService`**: New price-free policy evaluation service
  (`PLUGIN_CAPABILITY_POLICY_SOURCE`, `pluginsdk.PolicySourceProvider`,
  `ValidateEvaluatePoliciesRequest`, `ValidateEvaluatePoliciesResponse`).

## Validation checks to verify

- Plugins that build `ContractCommitment` records: ensure
  `contract_commitment_duration_type` uses the largest whole unit and does not
  use `Quarter` or `Quarters`.
- Plugins that build `FocusCostRecord` records: ensure `pricing_currency`
  uses uppercase ISO 4217 codes or a non-ISO consumption currency, and check
  that any FOCUS 1.5 fields obey the cross-field rules above.
- Plugins that return `Recommendation` or `RecommendationSummary`: ensure
  `estimated_savings` is finite, any `current_impact_metrics` or
  `projected_impact_metrics` use canonical units without duplicate kinds, and
  tests covering `CalculateRecommendationSummary` account for `ANOMALY`
  recommendations moving to `total_anomaly_overspend`.

## Optional

These are new and need opting in. None is needed to keep working:

| Feature | Interface or fields |
| --- | --- |
| Policy source | `PolicySourceService` (`pluginsdk.PolicySourceProvider`) |
| Recommendation sustainability metrics | `RecommendationImpact.current_impact_metrics`, `projected_impact_metrics` |
| FOCUS 1.5 requester attribution / split allocation | `FocusCostRecord` fields 69-72 |

Do not adopt these as part of an upgrade. Each is a feature with its own
review.
