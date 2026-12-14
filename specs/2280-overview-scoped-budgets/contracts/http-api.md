# HTTP API: Scoped Budgets in the Web Overview

No endpoint is added or changed. The web dashboard receives the scoped entries
through the existing Overview stream, from the same Go methods the CLI uses.

## `GET /api/overview/stream` (existing)

The `budget` event and the `budget` field of the `snapshot` event carry
`webui.BudgetPayload`:

| Field | Type | Change |
| --- | --- | --- |
| `display` | `viewmodel.BudgetDisplay` | Footer amounts come from `BudgetResult.Headline` when set (the global budget for scoped config results); health is the worst case across every configured scope. `footerNote` and `details[].groupDisplay` (#2378) carry the footer explanation and each entry's group heading |
| `budgets` | `[]engine.BudgetHealthResult` | One entry per configured scope when plugins return none; each config entry carries `scope` |

`GET /api/overview/budget` (`(*Server).handleBudget`) returns the same
`BudgetPayload`, and `GET /api/overview/resource` (`handleOverviewResource`)
lists the same `display.details` under "Budget status" in a resource's detail.
Both read the session's stored payload; neither changes.

The payload passes `Server.WriteJSON`/`RedactJSON` as today. It carries no
notification destinations: `BudgetHealthResult` and `BudgetDisplay` have no
field for them.

## Go methods the hook calls

The web session runs the overview pipeline; it adds no budget logic of its own.

| Step | Go method | Shared with |
| --- | --- | --- |
| Fetch plugin budgets | `engine.(*Engine).GetBudgets` | CLI overview (JSON, TUI) |
| Config fallback when plugins return none | `cli.(*OverviewPipeline).deliverBudget` → `cli.overviewConfigBudget` (new) | CLI overview (JSON, TUI) |
| Evaluate scopes | `cli.scopedBudgetResult` (new, split from `evaluateScopedBudgetIfConfigured`) → `cli.evaluateScopedBudgets` | CLI overview exit path, `cost projected`, `cost actual` |
| Convert scopes to entries | `engine.BuildScopedBudgetResult` (new) | CLI overview (JSON, TUI) |
| Global-only config | `engine.BuildConfigBudgetResult` | CLI overview (JSON, TUI) |
| Re-evaluate after a preview | `cli.(*OverviewPipeline).RefreshFallbackBudget` | CLI overview TUI |
| Publish | `webui.(*Session).Budget` → `webui.BudgetHealthPayload` (`engine.CalculateBudgetHealthResults`) and `viewmodel.BuildBudgetDisplay` | CLI overview JSON (`budgets`, `budgetDisplay`), TUI footer and detail |

`runWebSession` builds `overviewParams` without a budget scope, so the web
always receives every configured scope (FR-011).
