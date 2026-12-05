# Research: Scoped Budgets in Overview

All findings were read on `origin/main` `6ad29fe7`. No open unknowns remain.

## R1. Where scoped budgets are evaluated today

- **Decision**: Reuse `evaluateScopedBudgets` (`internal/cli/cost_budget.go`)
  over `overviewBudgetSpend(rows)` (`internal/cli/overview.go`) for the
  display, the same pair overview's exit path uses
  (`evaluateBudgetWithScope` → `evaluateScopedBudgetIfConfigured` →
  `evaluateScopedBudgets`).
- **Rationale**: FR-002 requires the shown health to agree with the exit
  decision. One allocator makes that true by construction. Overview already
  builds `overviewBudgetSpend` with per-resource tags (#2319), so tag scopes
  get spend.
- **How**: Split the body of `evaluateScopedBudgetIfConfigured(cmd, ...)` into
  a context-taking `scopedBudgetResult(ctx, budgetsCfg, spend, overrides)`.
  The exit path keeps calling it through the `cmd` wrapper; the overview
  pipeline calls it directly, with no flag overrides (overrides only change
  the global budget's exit settings, never a health value).
- **Alternatives rejected**: Extend `engine.BuildConfigBudgetResult` with
  per-scope totals. It takes only a total, so it would need a second
  allocator, and two allocators can disagree.

## R2. How the display reaches JSON, the TUI, and the web

- **Finding**: All three read one `*engine.BudgetResult` built by
  `(*OverviewPipeline).deliverBudget` (`internal/cli/overview_pipeline.go`):
  - JSON: `renderOverviewJSON` → `engine.BuildOverviewJSONOutput` →
    `engine.CalculateBudgetHealthResults` (the `budgets` array) and
    `viewmodel.BuildBudgetDisplay` (`budgetDisplay`).
  - TUI: `tui.BudgetDataReadyMsg` → `viewmodel.BuildBudgetDisplay` (footer and
    detail section, `internal/tui/overview_budget.go`).
  - Web: `pipe.OnBudget = session.Budget` (`internal/cli/web.go`) →
    `webui.BudgetHealthPayload` (`engine.CalculateBudgetHealthResults`) and
    `viewmodel.BuildBudgetDisplay` → the `budget` SSE event → the Overview
    "Budget health" panel.
- **Decision**: Put the scoped entries into that `BudgetResult` at the
  config-fallback step (`deliverBudget` and `RefreshFallbackBudget`). No
  handler, stream, or browser change is needed; the web shows them through the
  existing panel.
- `sendBudgetResultToTUI` builds a pipeline with no params, but only tests call
  it; it keeps showing every scope.

## R3. Converting a scoped status to a budget entry

- **Decision**: A new engine function beside `ConfigBudgetToProto` converts
  each `ScopedBudgetStatus` to a `pbc.Budget`, in `AllScopes()` order (global,
  providers sorted, tags in priority order, types sorted: the scoped
  renderer's order).
  - `Status.Health` is the evaluated `ScopedBudgetStatus.Health`.
    `CalculateBudgetHealth` returns a set health as is, so the JSON, TUI, and
    web health equal the exit path's.
  - ID `config-global` (unchanged), `config-provider-<key>`,
    `config-tag-<selector>`, `config-type-<type>`. Names `Global Budget`
    (unchanged), `Provider: <key>`, `Tag: <selector>`, `Type: <type>`.
  - `Source` stays `config`; `Metadata["scope"]` holds
    `ScopedBudgetStatus.ScopeIdentifier()`.
  - Thresholds map from `Alerts` the way `ConfigBudgetToProto` does.
- **Rationale**: The existing consumers already read `pbc.Budget`; nothing
  downstream changes shape.

## R4. The JSON `scope` field

- **Decision**: `engine.BudgetHealthResult` gains
  `Scope string` (`json:"scope,omitempty"`), filled by
  `CalculateBudgetHealthResults` from `Metadata["scope"]` only when
  `Source == "config"`, so a plugin's metadata cannot inject it. The
  hand-written `MarshalJSON`/`UnmarshalJSON` pair carries it.
- The global-only path (`BuildConfigBudgetResult`) also sets
  `Metadata["scope"] = "global"`.
- `packages/vscode-finfocus/contract/overview-fields.json` lists only
  `budgetDisplay.*`, not `budgets[]`, so the extension contract is unchanged.
- The web payload goes through `RedactJSON`; `scope` is not a credential name
  and tag selectors are config values the CLI already prints.

## R5. Footer amounts and health

- **Finding**: `viewmodel.BuildBudgetDisplay` sums spend and limit over every
  budget. With overlapping scopes that would read, for example, `$X / $1,030`.
- **Finding**: `cost projected`'s scoped block prints `Overall Health` from
  `ScopedBudgetResult.OverallHealth`, which covers every configured scope
  whatever `--budget-scope` selects (`renderOverallHealthSummary`,
  `writePlainHeader`).
- **Decision**: `engine.BudgetResult` gains `Headline *pbc.Budget`: the budget
  whose spend and limit the footer shows, nil meaning "sum, as today". The
  scoped converter sets it to the global entry. `BuildBudgetDisplay` uses it
  when set. The summary (`OverallHealth`) is computed over every converted
  scope, before the selection, matching `cost projected`'s Overall Health and
  the exit decision. The selection changes only the entry list.
- Plugin results and the global-only path leave `Headline` nil, so their
  footer is unchanged (SC-004).

## R6. One selection rule for both commands

- **Finding**: The renderers test the selection inline in six places
  (`renderProviderSection`, `renderPlainProviderSection`, `renderTagSection`,
  `renderPlainTagSection`, `renderTypeSection`, `renderPlainTypeSection`),
  each `len(filter) > 0 && !containsIgnoreCase(filter, key)`, plus the
  `Show*` checks in the section wrappers. Each status's `ScopeKey` equals the
  map key the renderers test (`CalculateProviderBudgetStatus`,
  `CalculateTagBudgetStatus`, `CalculateTypeBudgetStatus`).
- **Decision**: `(*BudgetScopeFilter).Includes(*engine.ScopedBudgetStatus) bool`
  holds the rule. The six renderer loops call it, and overview passes it to the
  converter as the selection. The engine takes a predicate func, so it does not
  import `cli`.
- `NewBudgetScopeFilter` is unchanged, including its fallback to every scope on
  an unrecognized value (out of scope).

## R7. Plain output

- **Finding**: `finalizeOverviewOutput` calls
  `evaluateBudgetStatusWithoutRender`, the `render=false` branch of
  `evaluateBudgetStatusWithRender` (`internal/cli/common_execution.go`).
  `render=true` calls `renderBudgetWithScope(cmd, spend, currency,
  getBudgetScopeFilter(cmd), overrides)`, the `cost projected` renderer, and
  sends notifications and checks the exit exactly as `render=false` does.
- **Decision**: Pass `render = params.output == outputFormatTable`. JSON and
  NDJSON keep `render=false`. `getBudgetScopeFilter(cmd)` reads overview's own
  `--budget-scope` flag. Mixed currencies skip the block, as on
  `cost projected`.
- The Terraform "projected unchanged" early return renders no budget today and
  is left as is.

## R8. Option C

- **Finding**: Only overview calls `Engine.GetBudgets`
  (`internal/cli/overview.go`, `internal/cli/overview_pipeline.go`);
  `cost projected` and `cost actual` never fetch plugin budgets. The flag has
  only ever selected config scopes.
- **Decision**: Not needed. With config scopes shown only when plugins return
  none (owner decision), the flag has no plugin budget to act on, and wiring it
  to `ParseBudgetFilters` would give it a second syntax and meaning.

## R9. Spend basis and preview refresh

- Spend is each row's projected monthly cost (`SpendBasisFullPeriod`), the
  input the exit path already uses; live cluster-allocation children are
  skipped (`overviewRowsToBudgetInputs`).
- `RefreshFallbackBudget` (TUI `p`, web preview, `internal/cli/web.go`) calls
  the same function with the grown row set (FR-012).
- Currencies: `config` rejects a scope currency that differs from the global
  one (`ErrCurrencyMismatch`), and a scope that sets none inherits it
  (`config.ScopedBudget.Currency`). `ScopedBudgetStatus.Currency` keeps the
  empty value, so the converter fills the global currency (USD when the global
  sets none, as `BuildConfigBudgetResult` defaults). Mixed resource-cost
  currencies: today the display evaluates the global budget against the summed
  total while the exit path skips evaluation; the scoped display keeps that.

## R10. Surfaces to update

- `internal/cli/overview.go` flag help (unchanged text; it already lists the
  syntax), the command doc comment.
- `docs/src/content/docs/commands/overview.md`: Budget Flags row (JSON, TUI,
  plain; not web), the plain-mode "Not rendered" line, the JSON `budgets`
  field list.
- `docs/src/content/docs/reference/cli/finfocus_overview.md`: regenerated with
  `make docs-cli` (the help text does not change, so likely no diff).
- `agent-skills/finfocus-budget/` (`SKILL.md`, references, `.skill` zip) and
  `internal/cli/finfocus_budget_skill_test.go` if they describe overview's
  budgets.
- TUI golden files for a scoped budget detail section.
