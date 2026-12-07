# Upgrade to finfocus-spec v0.7.13: actual-cost provenance

v0.7.13 removed and renamed nothing in the protocol. Bumping `go.mod`, which
`finfocus plugin upgrade` does, is the whole upgrade for a plugin that leaves
the new fields unset.

## What changed

- `ActualCostResult.provenance` says whether that result's cost was read from
  billing data or computed by the plugin. Unset means
  `COST_PROVENANCE_UNSPECIFIED`.
  - `COST_PROVENANCE_BILLED` is a number read from the provider's billing
    data, including a billing period that is still open.
  - `COST_PROVENANCE_ESTIMATED` is a number the plugin computed, such as list
    price times usage or runtime.
- `pluginsdk.WithActualCostResultProvenance` sets the field.
  `pluginsdk.ActualCostProvenance` reads it and maps a value this SDK does not
  define to `COST_PROVENANCE_UNSPECIFIED`.
- Hosts that rank several plugins for one resource should prefer `BILLED`,
  then `UNSPECIFIED`, then `ESTIMATED`, and use plugin priority to break ties
  inside one rank. An `ESTIMATED` result is a reason to keep asking later
  plugins. `source` is free text and is not a provenance signal.
- `GetPluginInfoResponse.supported_resources` lists, per cloud, the resource
  types the plugin prices. It is a pre-filter hint. `Supports` stays the
  authority. `pluginsdk.WithSupportedResources` and
  `pluginsdk.WithSupportedResourceTypes` set it. An empty map, or a missing
  key for a cloud, means no hint for that cloud.
- `pluginsdk.WithExpectedName(name)` is a conformance option. It checks that
  the plugin serves that name.

## Plugins that return actual cost

Setting provenance on each `ActualCostResult` is optional. A billing plugin
that sets it uses `BILLED`. A list-price plugin uses `ESTIMATED`:

```go
pluginsdk.ApplyActualCostResultOptions(result,
    pluginsdk.WithActualCostResultProvenance(pbc.CostProvenance_COST_PROVENANCE_ESTIMATED),
)
```

Leaving the field unset keeps today's ranking: the host cannot tell the result
from one an older plugin returned.

## Plugins that list the types they price

Pass `pluginsdk.WithSupportedResources` when building plugin info. Keys are
clouds (`aws`, `azure`, `gcp`, `kubernetes`, `custom`). When `providers` is
non-empty and has no `*`, every key must also be in `providers`. List every
form of `resource_type` that `Supports` accepts. A host may skip the plugin
only when the map has a key for the resource's provider and no entry matches.

## Conformance

Pass `pluginsdk.WithExpectedName(PluginName)` to `RunConformance` when the
check should reject a plugin that serves a different name.
