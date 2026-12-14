# Data Model: Implement Recommendations Prompt and Skill

## engine.Recommendation (additive)

| Field | JSON | Type | Set by |
| --- | --- | --- | --- |
| `URN` | `urn,omitempty` | string | `engine.LocateRecommendations` |
| `Location` | `location,omitempty` | `*sourcepos.Location` | `engine.LocateRecommendations` |

Rules:

- Both are empty when `ResourceID` matches no row, or matches more than one
  row's cloud ID.
- `Location` is also nil when the matched row is `deleting`, when the load
  had no project directory, or when Pulumi recorded no position inside the
  project.
- Neither is stored in the recommendation cache or in `dismissed.json`.

## Locator input: engine.OverviewRow (existing)

The locator reads `URN`, `ResourceID` (cloud ID), `Status`, and `Location`
from rows built by `stackload.(*Snapshot).Rows`.

| Step | Condition | Result |
| --- | --- | --- |
| 1 | `ResourceID` is empty | unchanged |
| 2 | a row's `URN` equals `ResourceID` | that row |
| 3 | exactly one row's `ResourceID` equals it | that row |
| 4 | otherwise | unchanged |

For the matched row, `URN` is set from the row. `Location` is a clone of
the row's location, or nil when the row is `deleting`.

## CLI JSON: recommendationJSON (additive)

```text
urn            string                  omitempty
location       {file, line, column}    omitempty
action_detail  recommendationActionDetailJSON  omitempty
```

`action_detail` has exactly one member set, matching the plugin's report:

```text
rightsize:   current_sku, recommended_sku, current_instance_type,
             recommended_instance_type,
             projected_utilization {cpu_percent, memory_percent,
             storage_percent, network_in_mbps, network_out_mbps,
             custom_metrics}
terminate:   termination_reason, idle_days
commitment:  commitment_type, term, payment_option, recommended_quantity,
             scope
kubernetes:  cluster_id, namespace, controller_kind, controller_name,
             container_name, current_requests {cpu, memory},
             recommended_requests {cpu, memory}, current_limits {cpu, memory},
             recommended_limits {cpu, memory}, algorithm
modify:      modification_type, current_config, recommended_config
```

`projected_utilization` reuses the existing `recommendationUtilizationJSON`.

## Web item response (additive)

`GET /api/recommendations/item` keeps `item`, `savingsDisplay`,
`actionDisplay`, `scoreDisplay`, and `spotDisplay`, and adds:

| Key | Value |
| --- | --- |
| `declaredAt` | `file:line`, omitted when there is no location |
| `declaredAtNote` | Overview's sentence when `declaredAt` is absent |

`item.urn` and `item.location` come from `engine.Recommendation`.

## Playbook document

| Copy | Path | Role |
| --- | --- | --- |
| Embedded | `internal/cli/playbooks/implement-recommendations.md` | MCP resource content |
| Skill | `agent-skills/implement-recommendations/references/playbook.md` | Byte-identical copy |

## MCP declarations (on `cost recommendations`)

| Kind | Key | Fields |
| --- | --- | --- |
| Prompt | `implement-recommendations` | title, description, four optional arguments, template |
| Resource | `finfocus://skills/implement-recommendations` | name `implement-recommendations-playbook`, title, description, `text/markdown`, content |
| Instructions | both entry points | one constant string |
