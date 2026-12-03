# Feature Specification: Scoped Budgets in Overview

**Feature Branch**: `2280-overview-scoped-budgets`
**Created**: 2026-12-02
**Status**: Implemented
**Input**: Issue #2362 (Option B of #2359): "`finfocus overview` shows provider,
tag, and type budgets from `cost.budgets.*` and honors `--budget-scope` with the
same semantics as `cost projected`." Owner decision on #2359: Option B, plus
Option C only if B needs it.

## Summary

`finfocus overview` accepts `--budget-scope`, but the flag has done nothing
since v0.3.3 (#2359). Overview also shows only the global budget: the provider,
tag, and type budgets a user configures never appear in any output, although
overview already evaluates them for `--exit-on-threshold`.

This feature shows every configured budget scope in overview's JSON, TUI, web
dashboard, and plain output, and makes `--budget-scope` choose which scopes are
shown, with the meaning it has on `cost projected`. Overview's shown health and
its exit decision come from the same evaluation.

Reproduced on `origin/main` (`6ad29fe7`) with a global budget of 500 USD,
provider budgets `aws: 300` and `azure: 150`, a tag budget `team:platform: 100`,
and a type budget `aws:ec2/instance:Instance: 80`, on
`testdata/overview/state-mixed-changes.json` with no plugins:

| Output | `--budget-scope` unset | `global` | `provider` | `type` |
| --- | --- | --- | --- | --- |
| JSON `budgets` | `config-global` only | same | same | same |
| Plain | no budget block | same | same | same |
| Web Overview "Budget health" | Global Budget only | (no flag) | (no flag) | (no flag) |

## User Scenarios & Testing *(mandatory)*

### User Story 1 - See every configured budget scope (Priority: P1)

A team sets a global budget plus per-provider, per-tag, and per-type budgets in
`config.hujson`. When they run `finfocus overview` (TUI, JSON, or plain) or open
the web dashboard, they see each of those budgets with its spend, limit,
utilization, and health, not only the global one.

**Why this priority**: The scoped budgets are evaluated today (exit codes use
them) but never shown, so a user cannot see which scope is over budget. This is
the core value and fixes the half of #2359 the owner chose.

**Independent Test**: Configure the five budgets above, run
`finfocus overview --output json` on the fixture, and check that `budgets` holds
one entry per configured scope with its `scope` field.

**Acceptance Scenarios**:

1. **Given** a global budget and provider, tag, and type budgets, and no plugin
   that returns budgets, **When** the user runs
   `finfocus overview --output json`, **Then** `budgets` holds one entry per
   configured scope, global first, then providers, tags, and types in the
   order `cost projected` shows them, and each entry carries a `scope` field
   (`global`, `provider:aws`, `tag:team:platform`,
   `type:aws:ec2/instance:Instance`).
2. **Given** the same configuration, **When** the user opens the TUI resource
   detail view, **Then** its budget section lists every scope with the same
   names, amounts, and health as the JSON.
3. **Given** the same configuration, **When** the user opens `finfocus --web`,
   **Then** the Overview "Budget health" panel lists every scope with the same
   values as the JSON.
4. **Given** a global-only budget, **When** the user runs overview in any
   mode, **Then** the output shows the single global budget, as today, with
   `scope` set to `global` in JSON.
5. **Given** a plugin that returns budgets, **When** the user runs overview,
   **Then** only the plugin budgets are shown, as today, and the config scopes
   are not added beside them.

---

### User Story 2 - Choose which scopes to show (Priority: P2)

A user who only cares about provider budgets runs
`finfocus overview --budget-scope provider` (or `provider=aws`, `tag`, `type`,
`global`, comma-separated) and sees only those scopes, with the syntax they
already use on `cost projected`.

**Why this priority**: The flag is documented and accepted today but does
nothing. It only has something to filter once User Story 1 shows the scopes.

**Independent Test**: Run overview on the fixture with each `--budget-scope`
value and compare the scopes shown with `cost projected` given the same value.

**Acceptance Scenarios**:

1. **Given** the five-budget configuration, **When** the user runs
   `finfocus overview --output json --budget-scope provider`, **Then**
   `budgets` holds only the provider entries.
2. **Given** the same, **When** the value is `provider=aws`, **Then** only the
   AWS provider entry is shown; with `global,type`, the global and type
   entries are shown.
3. **Given** any `--budget-scope` value, **When** a budget scope outside the
   selection is critical or exceeded and `--exit-on-threshold` is set,
   **Then** overview still exits with the budget exit code, and budget
   notifications are unchanged: the flag changes only what is shown.
4. **Given** a plugin that returns budgets, **When** the user passes
   `--budget-scope`, **Then** the plugin budgets are shown unchanged, since
   `cost projected` (which never shows plugin budgets) gives the flag no
   meaning for them.
5. **Given** a value `cost projected` does not recognize, **When** the user
   passes it to overview, **Then** overview behaves as `cost projected` does
   today (every scope is shown).

---

### User Story 3 - Budget block in plain output (Priority: P3)

A CI job runs `finfocus overview --plain` (or overview in a non-terminal
session) and reads the BUDGET STATUS block after the resource table, the same
block `cost projected` prints, filtered by `--budget-scope`.

**Why this priority**: Plain output printed this block in v0.3.2. It restores
parity with `cost projected` for scripts and logs that read text rather than
JSON.

**Independent Test**: Run `finfocus overview --plain` on the fixture with the
five-budget configuration and compare the budget block with
`finfocus cost projected` for the same budgets and costs.

**Acceptance Scenarios**:

1. **Given** scoped budgets, **When** the user runs `finfocus overview --plain`,
   **Then** the BUDGET STATUS block follows the table with the GLOBAL, BY
   PROVIDER, BY TAG, and BY TYPE sections that `cost projected` prints.
2. **Given** a global-only budget, **When** the user runs
   `finfocus overview --plain`, **Then** the single global budget block
   `cost projected` prints follows the table.
3. **Given** `--budget-scope global`, **When** the user runs
   `finfocus overview --plain`, **Then** only the GLOBAL section is printed.
4. **Given** no budget configured, **When** the user runs
   `finfocus overview --plain`, **Then** the output is unchanged from today.

---

### Edge Cases

- **Overlapping scopes**: one resource's cost counts toward global, its
  provider, its type, and its highest-priority tag budget at once. The footer's
  amounts must not add those together; they come from the global budget, and
  the health badge is the worst case across scopes (spec 601).
- **No global budget**: scoped budgets require a global budget in config
  (config validation already enforces it). When only a global budget exists,
  nothing changes but the new `scope` field.
- **An on-demand preview adds rows** (TUI `p`, web preview): the config budget
  is re-evaluated against the larger row set, and the scoped entries are
  re-evaluated with it.
- **A scope with no matched resources**: the entry is shown with zero spend,
  as `cost projected` shows it.
- **Currencies**: config validation already requires every scope to use the
  global budget's currency, and a scope that sets none inherits it, so every
  entry shows the global currency. When resource costs come in mixed
  currencies, plain output skips the budget block, as `cost projected` does.
- **NDJSON output**: budgets stay out of per-resource lines (spec 601).
- **Live cluster-allocation child rows**: excluded from budget spend, as today.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: When plugins return no budgets, overview MUST show every
  configured budget scope (global, each provider, each tag, each type) in the
  JSON `budgets` array, the TUI budget detail section, and the web Overview
  budget panel.
- **FR-002**: The scoped entries MUST come from the same evaluation overview
  uses for `--exit-on-threshold`, so the health shown for a scope always agrees
  with the exit decision.
- **FR-003**: Each JSON `budgets` entry for a config budget MUST carry a `scope`
  field naming its scope: `global`, `provider:<name>`, `tag:<selector>`, or
  `type:<resource type>`. Plugin budget entries omit it. No existing field
  changes name, type, or meaning; the global entry keeps `budgetID`
  `config-global`.
- **FR-004**: Entries MUST appear in a fixed order: global, then providers,
  tags, and types, each group in the order `cost projected` shows it.
- **FR-005**: When plugins return budgets, overview's JSON, interactive, and
  web output MUST show only those, as today. Plain output mirrors
  `cost projected`, which never asks plugins for budgets, so it prints the
  configured budgets (FR-009).
- **FR-006**: Overview MUST accept `--budget-scope` with the syntax and meaning
  it has on `cost projected`, and MUST use it to choose which config scopes
  are shown in JSON, the TUI, and plain output. The same selection rule MUST
  serve `cost projected` and overview, so the flag cannot drift apart between
  them.
- **FR-007**: `--budget-scope` MUST NOT change exit codes, `--exit-on-threshold`
  decisions, or budget notifications.
- **FR-008**: `--budget-scope` MUST NOT filter plugin budgets.
- **FR-009**: Plain overview output MUST print the BUDGET STATUS block after the
  resource table when a budget is configured, using the same rendering as
  `cost projected` (global-only box or the scoped block), filtered by
  `--budget-scope`. With no budget configured, plain output MUST be unchanged.
- **FR-010**: When config scopes are shown, the budget footer (TUI, web, and
  the JSON `budgetDisplay`) MUST take its spend and limit from the global
  budget; its health MUST be the worst case across every configured scope,
  whatever `--budget-scope` selects (as `cost projected`'s Overall Health and
  the exit decision). Plugin budgets keep today's footer.
- **FR-011**: The web dashboard MUST show every configured scope; it takes no
  scope selection.
- **FR-012**: When an on-demand preview grows the row set, the shown scoped
  entries MUST be re-evaluated against the new rows.
- **FR-013**: The overview help, the overview command docs (Budget Flags table
  and plain-mode budget note), the generated CLI reference, and the
  `finfocus-budget` agent skill MUST describe the restored flag and the scoped
  entries.

### Key Entities

- **Budget scope**: one configured budget and what it covers: the whole stack
  (global), one provider, one tag selector, or one resource type. It has a
  limit, a currency, alert thresholds, and an evaluated spend, utilization, and
  health.
- **Scope selection**: the `--budget-scope` value; it lists which kinds of
  scope (and optionally which provider, tag, or type) are shown.
- **Budget footer**: the one-line budget summary in the TUI list view, the web
  panel, and JSON `budgetDisplay`: a health badge and the spend and limit.

## Web UI Fit *(mandatory)*

- **Disposition**: Extends Overview (the existing "Budget health" panel below
  the table, slot 7 in `architecture/web-ui.md`).
- **Web data**: the same budget entries overview's JSON carries, one per
  configured scope, each with its name, health, spend, limit, utilization,
  forecast, and triggered thresholds, plus the footer line. The web formats
  nothing: names and amounts come from Go as display strings.
- **Layout fit**: no new slot. The panel's list gains one item per scope; the
  footer line reads from the global budget as specified in FR-010.
- **Additions**: none. The web takes no scope selection (FR-011).
- **Render evidence**: 2026-12-02, `origin/main` `6ad29fe7` binary,
  `finfocus --web` on `testdata/overview/state-mixed-changes.json` with the
  five-budget configuration: the panel showed "Budget: OK $0.00 / $500.00
  (0.0%)" and one item, "Global Budget OK $0.00 / $500.00 (0.0%)".
- **Follow-up issue scope**: UX only (layout, rendering, interaction, copy,
  accessibility). No engine, API, redaction, or data-shape work.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: With the five-budget configuration, overview JSON, the TUI budget
  detail section, and the web panel each show 5 budget entries (up from 1), and the
  values match across all three.
- **SC-002**: For every `--budget-scope` value `cost projected` accepts
  (`global`, `provider`, `provider=<name>`, `tag`, `tag=<selector>`, `type`,
  `type=<type>`, and comma-separated combinations), overview shows the same set
  of scopes `cost projected` prints for the same budgets.
- **SC-003**: With a scope outside the selection over budget and
  `--exit-on-threshold`, overview's exit code is identical with and without
  `--budget-scope` in 100% of tested cases.
- **SC-004**: With no budget configured, or with plugin budgets, overview's
  JSON, interactive, and web output is byte-identical to today's apart from
  fields this feature adds. Plain output adds the configured BUDGET STATUS
  block (FR-009).
- **SC-005**: The footer never shows a limit larger than the global budget's
  limit when config scopes are shown.

## Assumptions

- **Option C is not needed.** `cost projected` and `cost actual` never fetch
  plugin budgets, so `--budget-scope` has only ever selected config scopes.
  With config scopes shown only when plugins return none (owner decision),
  wiring the flag to plugin budget filtering (`ParseBudgetFilters`) would give
  it a second meaning, which the owner ruled out.
- Spend is the overview's projected monthly cost per resource, the input
  overview already gives budget exit evaluation (a full-month estimate).
- The order of provider, tag, and type entries follows the existing scoped
  renderer's order, so JSON and plain output list scopes alike.
- Config validation already requires a global budget whenever scoped budgets
  exist; this feature adds no new validation.

## Out of Scope

- `NewBudgetScopeFilter` showing every scope when a value is unrecognized (it
  changes `cost projected` too; the README example `provider:aws` relies on
  it). Candidate for its own issue.
- The `config validate` warning that tag allocation is "not yet fully
  implemented", which looks stale after #2319.
- `--budget-scope` on the other `cost` subcommands that inherit the persistent
  flag but render no budgets.
- The unused plugin budget filter helpers (`ParseBudgetFilters`,
  `engine.FilterBudgets`) and a `--filter` flag for plugin budgets.
- Showing config scopes beside plugin budgets (owner decision: fallback only).
