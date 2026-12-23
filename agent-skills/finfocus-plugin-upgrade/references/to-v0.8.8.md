# Upgrade to finfocus-spec v0.8.8: ownership, scoped cost, unit metric, and SKU price sources

v0.8.8 removed and renamed nothing in the protocol. Bumping `go.mod` is the
whole upgrade. The bump also raises `google.golang.org/grpc` to v1.86.0 and
`connectrpc.com/connect/v2` to v2.2.0.

## What changed

- **`AllocationRow.lineage`**: an optional ancestry chain for the row.
  `ValidateAllocateResponse` rejects a malformed chain; an empty one is valid.
- **Four opt-in sources**: each has its own capability, inferred when the plugin
  implements the interface. Existing plugins need no change.

## Optional

These are new and need opting in. None is needed to keep working:

| Feature | Interface |
| --- | --- |
| Resource owners and virtual tags | `pluginsdk.OwnershipSourceProvider` |
| Actual cost and forecast for an account, service, region, or workspace | `pluginsdk.ScopedCostSourceProvider` |
| Raw functional-unit counts, such as requests or active users | `pluginsdk.UnitMetricSourceProvider` |
| Published SKU prices | `pluginsdk.SkuPriceProvider` |

A scoped cost row can also carry unit costs and SCI scores that the source
computed (`pluginsdk.NewUnitCost`, `pluginsdk.NewSciMetric`).

A plugin that only serves ownership, scoped cost, or unit metrics should set
`PluginInfo.Capabilities` itself. The inferred list includes pricing
capabilities, and the SDK logs a warning about it.

Do not adopt these as part of an upgrade. Each is a feature with its own
review.
