# Tasks: Scoped Budgets in Overview

**Input**: Design documents from `specs/2280-overview-scoped-budgets/`
**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/,
quickstart.md

**Tests**: TDD (constitution Principle II). Each test task is written first and
must fail before its implementation task. Testify only (`require` to stop,
`assert` to continue).

**Organization**: By user story (spec.md): US1 shows every scope (P1), US2 the
`--budget-scope` selection (P2), US3 the plain budget block (P3).

All paths are relative to the worktree root
(`/github/go/src/github.com/rshade/finfocus-2362`).

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependency on an
  incomplete task)
- **[Story]**: US1, US2, US3

---

## Phase 1: Setup

- [X] T001 Record the `origin/main` baseline for later comparison: build `bin/finfocus` at `6ad29fe7` in a throwaway detached worktree and save `overview --output json` and `--plain` output for the quickstart fixture with the five-budget config (`specs/2280-overview-scoped-budgets/quickstart.md`) under the session scratchpad

---

## Phase 2: Foundational (blocking all stories)

**Purpose**: The scoped evaluation path and the converter every surface reads.

### Tests (write first, must fail) (Phase 2)

- [X] T002 [P] Test `BuildScopedBudgetResult` in `internal/engine/budget_scope_display_test.go`: five scopes convert to five `pbc.Budget` entries in `AllScopes()` order with IDs `config-global`, `config-provider-<key>`, `config-tag-<selector>`, `config-type-<type>`, names `Global Budget`, `Provider: <key>`, `Tag: <selector>`, `Type: <type>`, `Source` `config`, `Metadata["scope"]` equal to `ScopeIdentifier()`, `Status.Health` copied from the evaluated status (including a case where the percentage would give a different health), thresholds from alerts; a nil result gives nil; the include predicate removes entries from `Budgets` but `Summary.OverallHealth` still covers every scope and `Headline` is the global entry even when excluded
- [X] T003 [P] Test `BudgetHealthResult.Scope` in `internal/engine/budget_health_test.go`: `CalculateBudgetHealthResults` fills `Scope` from `Metadata["scope"]` for `Source == "config"` and leaves it empty for a plugin budget that sets the same metadata key; `MarshalJSON` emits `scope` only when set and `UnmarshalJSON` round-trips it
- [X] T004 [P] Test `BuildConfigBudgetResult` in `internal/engine/budget_test.go`: the global entry carries `Metadata["scope"] = "global"` and `Headline` stays nil
- [X] T005 [P] Test `scopedBudgetResult` in `internal/cli/cost_budget_test.go`: with the five-budget config and an `overviewBudgetSpend` of tagged rows it returns the same `ScopedBudgetResult` (spend, health, critical scopes) as `evaluateScopedBudgetIfConfigured`, and nil when no scoped budget is configured or budgets are disabled

### Implementation (Phase 2)

- [X] T006 Add `Headline *pbc.Budget` to `engine.BudgetResult` with godoc (nil means the footer sums `Budgets`) in `internal/engine/budget.go`
- [X] T007 Add `Scope string` to `engine.BudgetHealthResult` and `budgetHealthJSON` (`json:"scope,omitempty"`), carry it through `MarshalJSON`/`UnmarshalJSON`, and fill it in `CalculateBudgetHealthResults` from `Metadata["scope"]` only for `config` budgets, in `internal/engine/budget.go` and `internal/engine/budget_health.go` (T003)
- [X] T008 Set `Metadata["scope"] = "global"` on the entry built by `BuildConfigBudgetResult` in `internal/engine/budget.go` (T004)
- [X] T009 Implement `BuildScopedBudgetResult(ctx, result *ScopedBudgetResult, include func(*ScopedBudgetStatus) bool) *BudgetResult` and the per-status converter in new `internal/engine/budget_scope_display.go`, sharing the alert-to-threshold mapping with `ConfigBudgetToProto` rather than copying it, with godoc on every new exported symbol (T002)
- [X] T010 Split the body of `evaluateScopedBudgetIfConfigured` into `scopedBudgetResult(ctx, budgetsCfg *config.BudgetsConfig, spend budgetSpend, overrides BudgetFlagOverrides) *engine.ScopedBudgetResult` in `internal/cli/cost_budget.go`; the `cmd` wrapper calls it, so exit paths are unchanged (T005)

**Checkpoint**: `go test ./internal/engine/ ./internal/cli/ -run 'Scoped|BudgetHealth|ConfigBudget'` passes.

---

## Phase 3: User Story 1 - See every configured budget scope (P1) MVP

**Goal**: JSON, the TUI, and the web show one entry per configured scope when
plugins return no budgets; the footer reads the global budget.

**Independent Test**: quickstart "JSON: every scope": 5 entries with `scope`,
footer `$0.00 / $500.00`.

### Tests (write first, must fail) (Phase 3)

- [X] T011 [P] [US1] Test the footer in `internal/viewmodel/budget_test.go`: with `Headline` set, `AmountsDisplay`/`FooterDisplay` use the headline's spend and limit (not the sum of five entries) and the health is `Summary.OverallHealth`; with `Headline` nil the output is unchanged (existing cases still pass)
- [X] T012 [P] [US1] Test the pipeline fallback in `internal/cli/overview_budget_scope_test.go`: `deliverBudget` with no plugin budgets and the five-budget config (set through `config.SetGlobalConfig`, not parallel) emits five entries with scopes in order and `Headline` global; with a plugin result it emits the plugin result unchanged; with a global-only config it emits the single `config-global` entry; `RefreshFallbackBudget` with a grown row set re-emits scoped entries with the new spend; a scope that sets no currency carries the global budget's currency (USD when the global sets none), as `config.ScopedBudget.Currency` documents; config validation already rejects a scope currency that differs from the global one (`ErrCurrencyMismatch`)
- [X] T013 [P] [US1] Test the overview JSON in `internal/cli/overview_budget_scope_test.go`: `renderOverviewJSON` with a scoped `BudgetResult` writes `budgets[].scope` and a `budgetDisplay` footer from the global budget
- [X] T014 [P] [US1] Test the TUI in `internal/tui/overview_budget_test.go`: a scoped `BudgetResult` renders five entries in the detail budget section and a footer with the global amounts; add a golden snapshot (`UPDATE_GOLDEN=1 go test -run TestGolden ./internal/tui/...`) and read the rendered view
- [X] T015 [P] [US1] Test the web payload in `internal/webui/handlers_overview_test.go`: `(*Session).Budget` with a scoped result, read back through `GET /api/overview/budget`, publishes `budgets[]` with `scope` and a `display` footer from the global budget, through `RedactJSON`, with no notification fields

### Implementation (Phase 3)

- [X] T016 [US1] Use `Headline` for footer amounts in `viewmodel.BuildBudgetDisplay` in `internal/viewmodel/budget.go` (T011)
- [X] T017 [US1] Add `overviewConfigBudget(ctx, rows []engine.OverviewRow, scope string) *engine.BudgetResult` in `internal/cli/overview_pipeline.go`: scoped config → `scopedBudgetResult` over `overviewBudgetSpend(rows)` with no flag overrides, then `engine.BuildScopedBudgetResult` with `NewBudgetScopeFilter(scope).Includes`; otherwise `engine.BuildConfigBudgetResult` with `sumOverviewProjectedCost(rows)`; call it from `deliverBudget` and `RefreshFallbackBudget` with `p.cfg.params.budgetScope` (T012; until T024 the include predicate keeps every scope, which is the correct US1 behavior with no flag)
- [X] T018 [US1] Add a cross-surface test in `internal/cli/overview_budget_parity_test.go` (SC-001): build one scoped `BudgetResult` from the five-budget config through `overviewConfigBudget`, then assert that the overview JSON `budgets`/`budgetDisplay` (`renderOverviewJSON`), the web payload (`webui.BudgetHealthPayload` and `viewmodel.BuildBudgetDisplay`), and the TUI footer (`viewmodel.BuildBudgetDisplay`) carry the same five budget IDs, scopes, health values, amounts, and footer text

**Checkpoint**: quickstart JSON section matches; `go test ./internal/... -run 'Budget|Overview'` passes.

---

## Phase 4: User Story 2 - Choose which scopes to show (P2)

**Goal**: `--budget-scope` selects config scopes in JSON and the TUI with
`cost projected`'s meaning; exit codes and notifications ignore it.

**Independent Test**: quickstart `--budget-scope provider=aws` shows one entry;
exit code unchanged with a hidden scope over budget.

### Tests (write first, must fail) (Phase 4)

- [X] T019 [P] [US2] Test `(*BudgetScopeFilter).Includes` in `internal/cli/cost_budget_render_test.go`, table-driven over `""`, `global`, `provider`, `provider=aws`, `provider=AWS`, `tag`, `tag=team:platform`, `type`, `type=aws:ec2/instance:Instance`, `global,type`, and an unrecognized value, against one status of each scope type
- [X] T020 [P] [US2] Add a `cost projected` render-parity test in `internal/cli/cost_budget_scoped_render_test.go`: plain and styled scoped output for each filter value is byte-identical before and after the renderers switch to `Includes` (capture expected output from the current renderers first)
- [X] T021 [P] [US2] Test selection in `internal/cli/overview_budget_scope_test.go`: params with `budgetScope` `provider` emit only provider entries, `Summary.OverallHealth` still reflects a hidden exceeded type budget, and `Headline` is the global entry; a plugin `BudgetResult` with `budgetScope` `provider` comes out unchanged, with no entry removed and no `Headline` (FR-008)
- [X] T022 [P] [US2] Test exit independence in `internal/cli/overview_budget_scope_test.go`: `finalizeOverviewOutput` with a type budget exceeded, `--exit-on-threshold`, and `--budget-scope global` returns the budget exit error, the same as without the flag; notifications are sent the same (`SetNotificationClientForTest`)

### Implementation (Phase 4)

- [X] T023 [US2] Implement `(*BudgetScopeFilter).Includes` with godoc in `internal/cli/cost_budget_render.go` and replace the six inline checks in `renderProviderSection`, `renderPlainProviderSection`, `renderTagSection`, `renderPlainTagSection`, `renderTypeSection`, `renderPlainTypeSection` (and the `Show*` section guards where they test the same rule) (T019, T020)
- [X] T024 [US2] Pass `NewBudgetScopeFilter(scope).Includes` in `overviewConfigBudget` in `internal/cli/overview_pipeline.go` (T021)
- [X] T025 [US2] Update `NewOverviewCmd`'s doc comment and keep the flag help in `internal/cli/overview.go`; the `budgetScope` field is now read (T022 passes)

**Checkpoint**: `cost projected` scoped tests unchanged; quickstart selection examples match.

---

## Phase 5: User Story 3 - Budget block in plain output (P3)

**Goal**: Plain overview prints `cost projected`'s BUDGET STATUS block after the
table, filtered by `--budget-scope`.

**Independent Test**: quickstart "Plain": table then GLOBAL and BY TYPE only.

### Tests (write first, must fail) (Phase 5)

- [X] T026 [P] [US3] Test plain output in `internal/cli/overview_budget_scope_test.go`: `finalizeOverviewOutput` with `output=table` and the five-budget config writes the table then the scoped block; with `--budget-scope global,type` only GLOBAL and BY TYPE; with a global-only config the global box; with no budget the output equals today's; with `output=json` or `ndjson` no block is written
- [X] T027 [P] [US3] Update the existing overview plain golden or expectation tests that run with a configured budget (search `internal/cli` and `test/integration` for overview plain runs with budgets) so they expect the block, and confirm none without a budget changed

### Implementation (Phase 5)

- [X] T028 [US3] In `finalizeOverviewOutput` (`internal/cli/overview.go`) call `evaluateBudgetStatusWithRender(cmd, spend, params.output == outputFormatTable, overrides)` instead of `evaluateBudgetStatusWithoutRender` (T026, T027)

**Checkpoint**: quickstart plain section matches; exit-code tests still pass.

---

## Phase 6: Web Parity (Constitution Principle VII)

- [X] T029 [US1] Confirm the hook in code: `runWebSession` (`internal/cli/web.go`) sets `pipe.OnBudget = session.Budget` and builds `overviewParams` without a budget scope, so `deliverBudget` → `overviewConfigBudget` → `engine.BuildScopedBudgetResult` serves the web; keep `specs/2280-overview-scoped-budgets/contracts/http-api.md` naming every Go method (no handler change)
- [X] T030 [US1] Extend the web e2e fixture in `test/e2e/web_browser_test.go` with a scoped budget entry (for example `WEB_SCOPED_BUDGET=true` writing provider and type budgets beside `WEB_BUDGET`) and add a check that the Overview "Budget health" panel lists every scope, its first line reads the global amounts, and `/api/overview/budget` returns entries with `scope`
- [X] T031 [US1] Run `make test-e2e-web` and record the pass count
- [X] T032 [US1] Playwright render check: run the branch binary with `--web` on `../finfocus-demo` (stack `dev`, `PULUMI_CONFIG_PASSPHRASE=''`) with a scoped config in a temporary `FINFOCUS_HOME`, compare the Overview budget panel with the spec's Web UI Fit section, capture light and dark screenshots under `.playwright-mcp/`, and stop the server by exact PID
- [X] T033 [US1] Update the budget panel description in `docs/src/content/docs/reference/web-ui.md` and slot 7 in `docs/src/content/docs/architecture/web-ui.md`: one entry per configured scope, footer from the global budget

---

## Phase 7: Polish & Cross-Cutting

- [X] T034 [P] Update `docs/src/content/docs/commands/overview.md`: the Budget Flags row for `--budget-scope` (JSON, TUI, plain; not web), the plain-mode row ("BUDGET STATUS block after the table, as `cost projected`"), the JSON `budgets` example and field list with `scope`, and the config-fallback paragraph (scoped entries, footer from global); then grep `docs/src/content/docs/guides/budget-health.md` and `docs/src/content/docs/guides/user-guide.md` for overview budget text and correct any statement this feature makes wrong (only global shown, plain shows no budget, `--budget-scope` ignored)
- [X] T035 Run `make docs-cli` and commit any change to `docs/src/content/docs/reference/cli/finfocus_overview.md` (help text is unchanged, so expect none)
- [X] T036 [P] Update `agent-skills/finfocus-budget/SKILL.md` and `references/budget-cli.md` (overview shows scoped budgets and honors `--budget-scope` like `cost projected`; the flag never changes exit codes), extend `internal/cli/finfocus_budget_skill_test.go` to pin the overview flag, and rebuild `agent-skills/finfocus-budget/finfocus-budget.skill`
- [X] T037 Real-binary comparison: build `origin/main` and the branch in throwaway detached worktrees, run each one at a time on `../finfocus-demo` (stack `dev`) with the five-budget config in a temporary `FINFOCUS_HOME` and `FINFOCUS_CACHE_ENABLED=false` (`overview --output json`, `--plain`, and with `--budget-scope provider`), normalize ids, trace ids, timestamps, and month-to-date windows, diff, and explain each difference in the PR body; also confirm no change with a global-only config and with no budget; check `ps` for orphaned plugin processes afterwards
- [ ] T038 Run gates: `make validate`, `make test`, `make test-race`, `make lint` (extended timeout), `make docs-lint`; after committing, `make docs-vale-branch` clean; measure coverage with `go test -coverprofile` on `./internal/engine/` and `./internal/cli/` and confirm the new and changed budget functions (`BuildScopedBudgetResult`, `CalculateBudgetHealthResults`, `BuildBudgetDisplay`, `overviewConfigBudget`, `scopedBudgetResult`, `Includes`) reach 95% (`go tool cover -func`)
- [ ] T039 Review: `code-review` skill against `6ad29fe7` and `local-cli-review --base origin/main`; reproduce each finding on the branch and `origin/main` before acting
- [ ] T040 After the PR opens, file one UX-only `web-ui` follow-up issue (label `web-ui`, `enhancement`): the Overview "Budget health" panel with many scopes (grouping by scope type, ordering, long tag and type names, a scope selection control if wanted, accessibility of the list); no engine, API, redaction, or data-shape work
- [ ] T041 Mark spec status Implemented in `specs/2280-overview-scoped-budgets/spec.md` and tick every task here only once it is verified

---

## Dependencies & Execution Order

- Phase 1 → Phase 2 → US1 (Phase 3) → US2 (Phase 4) → US3 (Phase 5) → Web
  Parity (Phase 6) → Polish (Phase 7).
- US2 depends on US1 (the selection needs scoped entries to select).
- US3 depends only on Phase 2 (it uses the existing `cost projected` renderer)
  and can run beside US1; its T026 shares `internal/cli/overview_budget_scope_test.go` with
  T013 and T022, so write those tests in sequence.
- T023 must land with T020 green: `cost projected` output may not change.
- T040 needs the PR number.

## Parallel Opportunities

- Phase 2 tests T002-T005 (four files).
- US1 tests T011-T015 (five packages); T018 follows T016-T017.
- US2 tests T019-T021 (T022 shares a file with T013/T026).
- Docs T034 and skill T036.

## Implementation Strategy

1. Phase 2 plus US1 is the MVP: every surface shows every scope.
2. US2 restores the flag with the shared predicate.
3. US3 restores the plain block.
4. Web parity, docs, real-binary comparison, gates, review, PR, follow-up.
