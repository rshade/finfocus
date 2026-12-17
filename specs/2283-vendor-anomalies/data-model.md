# Data Model: Vendor Anomalies

## Recommendation action detail (adapter and engine)

`internal/proto.AnomalyActionDetail` and `engine.AnomalyActionDetail` mirror
`pbc.AnomalyAction`. The engine form is the `anomaly` member of
`engine.RecommendationActionDetail`.

| Field | Go type | Engine JSON | Rule |
| --- | --- | --- | --- |
| WindowStart | `*time.Time` | `windowStart` | nil when the plugin sent none |
| WindowEnd | `*time.Time` | `windowEnd` | nil while the anomaly is ongoing |
| DetectedAt | `*time.Time` | `detectedAt` | |
| ExpectedCost | `*float64` | `expectedCost` | presence kept; 0 is a value |
| ObservedCost | `*float64` | `observedCost` | presence kept |
| Deviation | `*float64` | `deviation` | vendor unit, may be negative |
| DeviationUnit | `string` | `deviationUnit` | |
| DetectionMethod | `string` | `detectionMethod` | |
| AnomalyType | `string` | `anomalyType` | |
| Metric | `string` | `metric` | |
| Dimensions | `map[string]string` | `dimensions` | credential-like and `__` keys dropped (R11) |

`cost recommendations` JSON and NDJSON map it as `action_detail.anomaly` in
snake_case (`window_start`, `window_end`, `detected_at`, `expected_cost`,
`observed_cost`, `deviation`, `deviation_unit`, `detection_method`,
`anomaly_type`, `metric`, `dimensions`), like the other arms.

## Anomaly (existing, extended)

New fields, all `omitempty`:

| Field | JSON | Set on |
| --- | --- | --- |
| Source | `source` | vendor rows: the recommendation's `source` |
| Scope | `scope` | outside-group rows only: `"outside-stack"` |
| Vendor | `vendor` | vendor rows (`VendorAnomalyDetail`) |
| AlsoFlagged | `alsoFlagged` | a listed per-resource row with vendor anomalies that were not listed |

`AnomalyMethodVendor = "vendor"`. A vendor row is built as:

| Field | Value |
| --- | --- |
| Resource | matched URN; for an outside row, the plugin's resource id (empty for a dimension-only anomaly) |
| Type | matched row's type; for an outside row, the plugin's reported resource type |
| Period | `{start: windowStart, end: windowEnd or AsOf}` |
| Baseline | `expectedCost` |
| Observed | `observedCost` |
| Deviation | `observedCost - expectedCost` |
| PercentDrift | `deviation / expectedCost * 100` when `expectedCost > 0`, else omitted |
| Severity | `warning` |
| Method | `vendor` |
| Currency | impact currency, `USD` when blank |

## VendorAnomalyDetail (new)

| Field | JSON |
| --- | --- |
| RecommendationID | `recommendationId` |
| ResourceID | `resourceId` (as the plugin reported it) |
| DetectedAt | `detectedAt` |
| DetectionMethod | `detectionMethod` |
| AnomalyType | `anomalyType` |
| Metric | `metric` |
| Deviation | `deviation` (vendor's value) |
| DeviationUnit | `deviationUnit` |
| Dimensions | `dimensions` (`map[string]string`, R11) |
| Ongoing | `ongoing` |

## AnomalyReport (existing, extended)

| Field | JSON | Rule |
| --- | --- | --- |
| Considered | `considered` | unchanged: overview rows only |
| Anomalies | `anomalies` | unchanged shape; vendor rows join it |
| OutsideStack | `outsideStack,omitempty` | vendor rows with no stack resource |
| Vendor | `vendor,omitempty` | `*VendorAnomalyStatus`, nil when every member is zero |

`VendorAnomalyStatus`: `unavailable` (bool), `skippedNoDetail` (int),
`skippedMissingCost` (int), all `omitempty`.

## VendorRecommendations (new selection input)

```go
type VendorRecommendations struct {
    Recommendations []Recommendation // located where possible (URN set)
    Unavailable     bool             // fetch error or any plugin error
    AsOf            time.Time        // end of an ongoing window
}
```

`engine.VendorRecommendationsFrom(result *RecommendationsResult, err error,
asOf time.Time) *VendorRecommendations` builds it. `SelectAnomalies(rows,
series, vendor)` treats a nil `vendor` as "no vendor input", which keeps every
existing caller's output unchanged.

## Selection rules

1. Keep recommendations whose category is
   `RECOMMENDATION_CATEGORY_ANOMALY`. No anomaly detail: `skippedNoDetail`.
   Expected or observed cost missing: `skippedMissingCost`.
2. URN still empty: `LocateRecommendations` on a copy against the rows.
3. URN names a given row: a candidate for that URN. URN set but not a given
   row: dropped (filtered out). URN empty: `outsideStack`.
4. Per URN: robust-median, else the strongest vendor candidate, else drift.
   Vendor candidates for that URN that are not listed go in `alsoFlagged`;
   a losing drift row is not kept.
5. `anomalies` and `outsideStack` are each sorted by absolute deviation,
   then resource, then recommendation id.
