# Upgrade to finfocus-spec v0.8.3: GPU and token usage, allocation components, and cost events

v0.8.3 removed and renamed nothing in the protocol. Bumping `go.mod` is the
whole upgrade for plugins that do not report usage or allocate cluster costs.

## What changed

- **Usage rows need a metric and a unit**: `ValidateStatsResponse` and
  `RunUsageSourceConformance` now reject a `GetStats` row whose `metric` or
  `unit` is blank.
- **GPU and token usage metrics**: `pluginsdk` adds `MetricGPURequest`,
  `MetricGPUUsage`, `MetricGPUAllocatable`, `MetricTokensInput`,
  `MetricTokensOutput`, and `MetricTokensCached`, with the units `UnitGPU`,
  `UnitGPUHours`, and `UnitTokens`. Other metric names stay valid.
- **`AllocationRow.cost_components`**: an optional breakdown of a row's cost,
  for example `cpu`, `mem`, `gpu`, and `tokens`. `ValidateAllocateResponse`
  checks a populated map:
  - Every amount is finite and not negative.
  - The amounts sum to `total_cost` within `max(1e-6 * total_cost, 1e-9)`, on
    `__cluster__` rows too.
  - `cpu` and `mem` entries, when present, equal `cpu_cost` and `mem_cost`.
  - A row with an empty map keeps the old rule: `total_cost` is
    `cpu_cost + mem_cost`, except on `__cluster__` rows.
- **`CostEventSourceService`**: a stateless feed of budget, anomaly, spend
  spike, and commitment expiry events. A plugin that implements
  `pluginsdk.CostEventSourceProvider` gets `PLUGIN_CAPABILITY_COST_EVENT_SOURCE`
  inferred.
- **Trace IDs over Connect**: `pluginsdk.Client` sends the trace ID from the
  context, and it overrides a trace header the caller set for that call.
- **`ObservabilityService` is deprecated**: it keeps working in v1. Use
  `grpc.health.v1.Health/Check` or HTTP `/healthz`, and Prometheus `/metrics`.
  `staticcheck` flags Go code that uses the deprecated service.

## Validation checks to verify

- Usage-source plugins: every row sets `metric` and `unit`.
- Allocator plugins that set `cost_components`: the map is complete, so it sums
  to `total_cost`. Never add `cpu_cost` and `mem_cost` to that sum.

## Optional

These are new and need opting in. None is needed to keep working:

| Feature | Interface or helpers |
| --- | --- |
| Cost event feed | `pluginsdk.CostEventSourceProvider`, `SortCostEvents`, `PaginateCostEvents` |
| GPU and token usage | `pluginsdk.MetricGPU*`, `pluginsdk.MetricTokens*` |
| Allocation breakdown | `AllocationRow.cost_components` |
| GPU and model attributes | `mapping.ExtractInferenceAttributes` |
| Support-date merging | `pluginsdk.MergeSupportLifecycle` |

Do not adopt these as part of an upgrade. Each is a feature with its own
review.
