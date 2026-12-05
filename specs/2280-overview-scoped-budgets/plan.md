# Implementation Plan: Scoped Budgets in Overview

**Branch**: `2280-overview-scoped-budgets` | **Date**: 2026-12-02 | **Spec**: [spec.md](spec.md)
**Input**: Feature specification from `specs/2280-overview-scoped-budgets/spec.md`

## Summary

Overview evaluates provider, tag, and type budgets for `--exit-on-threshold`
but shows only the global one, and its `--budget-scope` flag is unread (#2359).
The plan feeds the scoped evaluation overview already runs into the budget
result that JSON, the TUI, and the web read, through one new engine converter;
adds a `scope` field to JSON entries; takes footer amounts from the global
budget; moves the scope selection test into one `BudgetScopeFilter.Includes`
predicate shared by `cost projected`'s renderers and overview; and switches
plain overview to the `cost projected` budget renderer. See
[research.md](research.md).

## Technical Context

**Language/Version**: Go (version pinned in `go.mod`/`mise.toml`); browser code
unchanged
**Primary Dependencies**: Cobra (via ax-go), Bubble Tea v2 / Lip Gloss v2,
`finfocus-spec` `pbc.Budget` (no proto change)
**Storage**: N/A (no persisted state)
**Testing**: testify unit tests in `internal/engine`, `internal/cli`,
`internal/viewmodel`, `internal/tui` (golden files), `internal/webui`; web e2e
(`make test-e2e-web`) for the Overview budget panel
**Target Platform**: Linux, macOS, Windows CLI; browser dashboard
**Project Type**: Single Go module (CLI + embedded web UI)
**Performance Goals**: No measurable change: one scoped evaluation per budget
delivery, over rows already in memory
**Constraints**: Shown health equals the exit decision (FR-002); the selection
never changes exit codes or notifications (FR-007); no output change without a
budget or with plugin budgets (SC-004)
**Scale/Scope**: About 10 Go files changed, 4 test files added or extended, 1
docs page, the regenerated CLI reference, and one agent skill

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

- [x] **Plugin-First Architecture**: Orchestration and display of config
  budgets only; no provider logic, no plugin call added.
- [x] **Test-Driven Development**: Tests first for the converter, the
  predicate, the footer headline, the JSON field, the pipeline fallback, plain
  output, exit-code independence, and a TUI golden for the scoped budget detail section.
- [x] **Cross-Platform Compatibility**: Pure Go and existing renderers; no
  platform code.
- [x] **Documentation Integrity**: `commands/overview.md`, the regenerated CLI
  reference, the `finfocus-budget` skill (and `.skill` zip), and godoc for new
  exported symbols are in the same PR.
- [x] **Protocol Stability**: No proto change; `pbc.Budget.Metadata` carries
  the scope.
- [x] **Implementation Completeness**: No stubs or TODOs; Option C recorded as
  not needed with evidence (R8).
- [x] **Persistence Model**: No persistent state.
- [x] **Web Parity**: The spec has a Web UI Fit section; the web hook is the
  existing Overview stream, and [contracts/http-api.md](contracts/http-api.md)
  names every Go method it calls. Render check and a UX-only `web-ui`
  follow-up are planned.
- [x] **Quality Gates**: `make validate`, `make test`, `make test-race`,
  `make lint`, `make docs-lint`, `make docs-vale-branch`, `make test-e2e-web`.
- [x] **Multi-Repo Coordination**: None; core only.

**Violations Requiring Justification**: None.

## Design

1. **Engine converter** (new `internal/engine/budget_scope_display.go`):
   `BuildScopedBudgetResult(ctx, result *ScopedBudgetResult, include func(*ScopedBudgetStatus) bool) *BudgetResult`.
   Converts `AllScopes()` to `pbc.Budget` entries (R3), keeps the included
   ones in `Budgets`, computes `Summary` over all of them, and sets
   `Headline` to the global entry. `BuildConfigBudgetResult` sets
   `Metadata["scope"] = "global"`.
2. **`BudgetResult.Headline`** and **`BudgetHealthResult.Scope`** (R4, R5);
   `CalculateBudgetHealthResults` fills `Scope` for `config` budgets only.
3. **Footer**: `viewmodel.BuildBudgetDisplay` takes amounts from `Headline`
   when set.
4. **Predicate**: `(*BudgetScopeFilter).Includes`; the six renderer loops use
   it (R6). `cost projected` output must not change.
5. **One evaluation**: split `scopedBudgetResult(ctx, cfg, spend, overrides)`
   out of `evaluateScopedBudgetIfConfigured`; add
   `overviewConfigBudget(ctx, rows, scope)` in `internal/cli`, called by
   `deliverBudget` and `RefreshFallbackBudget` with
   `p.cfg.params.budgetScope` (R1, R2, R9).
6. **Plain**: `finalizeOverviewOutput` calls `evaluateBudgetStatusWithRender`
   with `render = params.output == outputFormatTable` (R7).
7. **Docs and skill** (R10).

## Project Structure

### Documentation (this feature)

```text
specs/2280-overview-scoped-budgets/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── cli.md
│   └── http-api.md
├── checklists/requirements.md
└── tasks.md             # /speckit.tasks
```

### Source Code (repository root)

```text
internal/engine/
├── budget.go                   # BudgetResult.Headline, BuildConfigBudgetResult scope metadata
├── budget_health.go            # CalculateBudgetHealthResults fills Scope
├── budget_scope_display.go     # new: BuildScopedBudgetResult
└── *_test.go
internal/viewmodel/budget.go    # footer amounts from Headline
internal/cli/
├── cost_budget.go              # scopedBudgetResult split
├── cost_budget_render.go       # BudgetScopeFilter.Includes; renderers use it
├── overview.go                 # plain render switch, doc comment
├── overview_pipeline.go        # overviewConfigBudget in deliverBudget/RefreshFallbackBudget
└── *_test.go
internal/tui/                   # golden for scoped detail section
internal/webui/                 # tests only (payload carries scope entries)
test/e2e/                       # web Overview budget panel check
docs/src/content/docs/commands/overview.md
docs/src/content/docs/reference/cli/finfocus_overview.md   # make docs-cli
agent-skills/finfocus-budget/   # SKILL.md, references, .skill zip
```

**Structure Decision**: Single Go module; changes stay in the packages that
already own budget evaluation (`cli`), conversion (`engine`), and display
(`viewmodel`), so no new package or dependency direction appears.

## Complexity Tracking

No constitution violations.
