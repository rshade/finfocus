# Feature Specification: Publish Stack Costs to Pulumi Cloud

**Feature Branch**: `2279-cost-push-pulumi`
**Created**: 2026-11-30
**Status**: Implemented
**Input**: User description: "`finfocus cost push`: publish the deployed stack's
costs to Pulumi Cloud as stack tags (finfocus:projected, finfocus:mtd,
finfocus:unpriced) and a finfocus-cost stack annotation. Writers are compiled in
behind an interface (internal/writers, internal/writers/pulumi). Opt-in only."
Revised 2026-12-01: "Finfocus already produces all the cost data. You are just
pushing that data into a struct and then pushing that struct to pulumi cloud."

## Summary

FinFocus already produces every cost figure this feature publishes. The feature
takes what `finfocus overview` computes for the deployed stack, puts it in an
annotation structure, and writes that structure and three tags to Pulumi Cloud.
It adds no cost calculation.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Publish the stack's cost (Priority: P1)

A stack owner runs `finfocus cost push` after `pulumi up`, or on a schedule. The
stack in Pulumi Cloud then shows the projected monthly cost and the
month-to-date cost as tags, and holds a per-resource breakdown as an annotation
that programs and agents can read.

**Why this priority**: This is the core value. Cost becomes visible where the
team already looks at stacks, without opening finfocus.

**Independent Test**: Push a deployed Pulumi Cloud stack, read its tags and
annotation back, and compare them with `finfocus overview` for the same stack.

**Acceptance Scenarios**:

1. **Given** a deployed stack with priced resources, **When** the user runs
   `finfocus cost push`, **Then** the stack has `finfocus:projected` with the
   total and currency (for example `173.61 USD`), and `finfocus:mtd` with the
   total, currency, and date (for example `1.65 USD as of 2026-12-01`).
2. **Given** resources without a price, **When** the push completes, **Then**
   `finfocus:unpriced` holds the overview's unpriced projected resource count
   (`ProjectedCoverage.Unpriced`), excluding unpriced Pulumi bookkeeping types
   (`pulumi:pulumi:Stack`, `pulumi:providers:*`).
3. **Given** the same run, **When** the user reads the `finfocus-cost`
   annotation, **Then** it lists every deployed resource (excluding synthetic
   live cluster-allocation split rows) with its projected and month-to-date
   amounts, marked `no_cost_data` where no price exists or `no_cost_data:error`
   where the lookup failed, and its totals and coverage counts match the
   overview and tags.
4. **Given** a stack that already has other tags, **When** the push completes,
   **Then** every tag that finfocus does not own is unchanged.
5. **Given** a stack with a code change that is not deployed, **When** the user
   pushes, **Then** only deployed resources are published.

---

### User Story 2 - Check before writing, and succeed with the overview (Priority: P2)

A user previews exactly what would be published, and can rely on a push to
succeed whenever the overview of the same stack succeeds.

**Why this priority**: The data is shared with a whole team and the annotation
cannot be deleted.

**Independent Test**: Run with `--dry-run` and confirm the stack is unchanged.
Push a stack on which some resources have no price and confirm that it succeeds.

**Acceptance Scenarios**:

1. **Given** any stack, **When** the user runs `finfocus cost push --dry-run`,
   **Then** the command shows the tag values and annotation size and writes
   nothing.
2. **Given** an overview that succeeds with some resources unpriced or failed,
   **When** the user pushes, **Then** the push publishes them as such and
   succeeds.
3. **Given** an overview that fails, **When** the user pushes, **Then** nothing
   is written and the command reports the same failure.
4. **Given** a deployment that is in progress or finishes while costs are being
   gathered, **When** the command is about to write, **Then** it writes nothing
   and says so.
5. **Given** one write succeeds and another fails, **When** the command ends,
   **Then** it reports each write's outcome and exits with an error.
6. **Given** a token without permission to write, **When** the user pushes,
   **Then** the command exits with a deterministic error that names the
   required Pulumi Cloud stack write permission, without exposing raw backend
   response bodies or credentials.
7. **Given** a stack that is not backed by Pulumi Cloud, **When** the user
   pushes, **Then** the command exits with an input error before pricing.

---

### User Story 3 - Push from the dashboard (Priority: P3)

A `finfocus --web` user publishes the open stack's costs from the Overview view
after seeing what will be written.

**Why this priority**: Required for web parity, and only useful once the command
works.

**Independent Test**: Start the dashboard with publishing enabled, push from a
Pulumi Cloud stack, and read the stack's tags.

**Acceptance Scenarios**:

1. **Given** a dashboard started with publishing enabled and a loaded Pulumi
   Cloud stack, **When** the user starts a push, **Then** the dashboard shows
   the deployed-state values to be written (never preview rows, even after a
   preview has been applied) and writes only after confirmation.
2. **Given** a confirmed push, **When** it ends, **Then** the status line shows
   the outcome of each write.
3. **Given** costs that are still being gathered, **When** a user asks to push,
   **Then** no push starts and nothing is written.
4. **Given** a dashboard started without publishing enabled, or started with
   `--filter`, `--from`/`--to`, or `--adapter` so it does not hold the full
   deployed-state month-to-date overview, **When** any user opens it or sends a
   publish request, **Then** no push action is offered and the request is
   refused.

### Edge Cases

- A stack with no cloud resources (for example after `pulumi destroy`, even if
  only the root `pulumi:pulumi:Stack` bookkeeping entry remains) publishes a
  total of zero (`0.00 USD`). This differs from a stack whose cloud resources
  have no price.
- Pulumi bookkeeping resources (`pulumi:pulumi:Stack`, `pulumi:providers:*`)
  appear in the annotation resource list so 100% of deployed resources are
  listed, but when unpriced they are excluded from `finfocus:unpriced` and the
  coverage counts, matching `finfocus overview`.
- A priced resource that costs zero is priced.
- A resource without a price, or with a failed lookup, does not stop the push.
  It is listed as `no_cost_data` or `no_cost_data:error`, and one without a
  projected price is counted in `finfocus:unpriced` (unless it is an unpriced
  Pulumi bookkeeping type).
- A total is unavailable (the overview shows `n/a`): the rest is published and
  that total's earlier tag is removed. Removing an earlier tag that does not
  exist on the stack (HTTP 404) is a no-op and succeeds rather than failing the
  push.
- Results in more than one currency: nothing is written, because the overview
  fails on them.
- A publish request reaches the dashboard before costs have been gathered (for
  example, a click while the stack loads): it is refused and writes nothing.
- Synthetic live cluster-allocation split rows (`ExpansionSourceLive`) are not
  listed, because the overview totals already leave them out; declared workload
  rows that contribute to totals are kept.
- If a deployment is currently in progress when checked immediately before the
  first write, the command refuses to write. A deployment that starts *after*
  that check cannot be detected; the annotation names the stack update version
  it describes.
- Pulumi Cloud rejects the annotation, including for size: the command reports
  it and exits with an error.
- Pulumi Cloud throttles requests: the command retries within existing limits,
  then fails.
- Two pushes run at once: the later write wins. Tags and the annotation are
  separate writes, so they can come from different runs until the next push.
- On the first day of a month, month-to-date can be zero or very small.
- A `pulumi:tags` setting with the same name as a finfocus tag overrides it on
  the next `pulumi up`.

## Requirements *(mandatory)*

### Functional Requirements

**Command**

- **FR-001**: Users MUST be able to run `finfocus cost push` for the selected
  stack, or a stack named with `--stack`. One run publishes one stack.
- **FR-002**: Nothing MUST be published unless the user runs the command or
  confirms the dashboard action.
- **FR-003**: Costs MUST come from the stack's live deployed state. The command
  MUST NOT run a preview and MUST NOT accept plan or state files as input.
- **FR-004**: The command MUST apply the configured usage profile and accept
  `--profile`, matching `finfocus overview`.
- **FR-005**: The command MUST support `--dry-run`, which reads and prices but
  writes nothing.
- **FR-006**: The command MUST report results as readable text (default) and as
  JSON (`--output json`), following existing CLI output-format conventions.
- **FR-007**: The command MUST NOT be exposed as an MCP tool.

**Published data**

- **FR-008**: Every published amount, total, and count MUST come from the
  calculations that produce `finfocus overview`. Publishing MUST NOT calculate
  costs of its own.
- **FR-009**: The command MUST set `finfocus:projected` (the projected monthly
  total), `finfocus:mtd` (the month-to-date total and its `YYYY-MM-DD` date in
  UTC), and `finfocus:unpriced` (the overview's unpriced projected count,
  excluding unpriced Pulumi bookkeeping types). Money values are rounded to two
  decimals and include the currency.
- **FR-010**: The command MUST write each tag individually and MUST NOT change
  or remove any tag outside those three names.
- **FR-011**: The command MUST replace the stack annotation of kind
  `finfocus-cost`, source `finfocus`, with a document that states when it was
  made (in UTC), the finfocus version, the stack update version, the usage
  profile, the hours per month, the overview summary currency (defaulting to
  `USD` when no resource carries a currency), the month-to-date period (in
  UTC), both totals, how many resources each total covers, and one entry per
  deployed resource.
- **FR-012**: Each resource entry MUST give its identity as its Pulumi URN
  (not its cloud provider resource ID), its type, its overview resource status
  (`active` for deployed resources), projected amount, and month-to-date amount.
  In place of a missing amount it MUST give `no_cost_data:error` when finfocus
  records that the lookup failed, and `no_cost_data` otherwise. A resource MUST
  NOT be left out for lacking a price.
- **FR-013**: The annotation MUST contain only fields chosen for publication.
  Error messages, notes, recommendations, resource properties, property changes,
  source code locations, and credentials MUST NOT be published. A field added to
  cost data later MUST NOT be published without a deliberate change.

**Safety**

- **FR-014**: A push MUST succeed in writing whenever the overview of the
  deployed state succeeds. Unpriced resources and failed lookups MUST NOT stop
  it. The command MUST read the stack update version from Pulumi Cloud before
  pricing begins and re-check it immediately before the first write; it MUST
  write nothing when the overview fails, when a deployment is currently in
  progress, or when the stack update version differs from the one priced. The
  overview succeeds when its deployed-state costs load and its report can be
  built. Push does not check budgets, so an exceeded budget does not stop it.
- **FR-015**: When a total is unavailable, the command MUST publish the rest and
  remove that total's earlier tag. Removing a tag that is already absent on the
  stack is a no-op and MUST NOT count as a write error under FR-016.
- **FR-016**: The command MUST exit with an error when any write fails, after
  attempting each write, and MUST report every outcome.
- **FR-017**: The command MUST authenticate with the user's existing Pulumi
  login or access token, send credentials only to that backend, and map
  backend error responses to deterministic FinFocus errors (naming the required
  stack write permission on HTTP 403) without showing raw response bodies,
  credentials, or credential-bearing URLs in output or logs.
- **FR-018**: The command MUST NOT change infrastructure, deployment state, or
  stack configuration.
- **FR-019**: A stack outside Pulumi Cloud MUST be rejected as an input error.
- **FR-026**: A push MUST NOT start until all costs have been gathered. A
  publish request made before then MUST be refused and write nothing.

**Dashboard**

- **FR-020**: Publishing from the dashboard MUST be off unless the server is
  started with an explicit option that enables it. When it is off, the action
  MUST NOT be offered and a publish request MUST be refused.
- **FR-021**: When it is on, any user the dashboard admits MAY publish, as for
  its other actions.

**Extension and documentation**

- **FR-022**: Publishing MUST be separate from the command, so that the
  dashboard, and a later setting that pushes on every run, use the same
  operation.
- **FR-023**: A new destination MUST be addable without changing how costs are
  gathered.
- **FR-024**: User documentation MUST describe the command, the tags, the
  annotation, required permissions, that the Pulumi Cloud console does not show
  annotations, that an annotation cannot be deleted, and that dashboard
  publishing uses the server operator's Pulumi credentials, including in proxy
  identity mode, where any local process can present an identity.
- **FR-025**: The bundled cost-workflow agent skills in `agent-skills/` (such
  as `cost-check` and `cost-drift`, with the full list of touched skills
  settled in `plan.md`) MUST tell agents the annotation kind (`finfocus-cost`)
  and source (`finfocus`), because annotations cannot be listed.

### Key Entities

- **Cost publication**: One run's costs for one stack, taken from the overview:
  stack identity and update version, when it was gathered, finfocus version,
  usage profile, currency, period, totals, coverage, and resource entries.
- **Resource entry**: One deployed resource's identity, type, status, and for
  each of projected and month-to-date either an amount, `no_cost_data`, or
  `no_cost_data:error`.
- **Writer**: A destination that receives a cost publication. Pulumi Cloud is
  the only one in this feature.
- **Write outcome**: What happened to one published item: written, removed,
  skipped by dry run, or failed with a reason.

## Web UI Fit *(mandatory)*

- **Disposition**: Extends Overview.
- **Web data**: The tag values and annotation size that would be written, the
  coverage counts, and the outcome of each write. The page computes nothing.
- **Layout fit**: When publishing is enabled, a "Push to Pulumi Cloud" button
  sits in the controls row beside "Run preview". The status line reports
  progress and outcomes. The summary strip and captioned table are unchanged.
  With several stack tabs, the action applies to the open tab's stack. Even
  after a preview runs in the dashboard, pushing uses the deployed-state
  snapshot and re-checks the stack update version before writing. The action is
  unavailable while the stack loads, for stacks outside Pulumi Cloud, for
  sessions fed by plan, state, or Terraform files, and for sessions started
  with `--filter`, `--from`/`--to`, or `--adapter`.
- **Additions**: A confirmation step that shows the values before writing.
- **Render evidence**: `initial-30` stack `dev`, 2026-12-02 02:26 UTC, with
  `--allow-push`. "Push to Pulumi Cloud" sat beside "Run preview" in the
  controls row and was enabled once loading finished. Its confirmation dialog
  showed `richard-shade-gmail-com/initial-30/dev (update version 138, profile
  default, currency USD, dry-run)`, coverage `projected 19/54 priced (35
  unpriced), mtd 19/54 priced, annotation 12010 bytes`, and the items
  `finfocus:projected` 173.61 USD, `finfocus:mtd` 6.28 USD as of 2026-12-02,
  `finfocus:unpriced` 35, and `finfocus-cost` 12010 bytes, identical to
  `finfocus cost push --dry-run` run beside it. The summary strip showed the
  local-month actual $4.86; the published month-to-date is the UTC month.
  Without `--allow-push` the preview request answered `403 push_disabled`
  and the session ran one pricing pass instead of two (not rendered).
  A later live `cost push` (T044) wrote the same tags and read back the
  annotation with `version=1`. Earlier render: 2026-11-30, actual month-to-date
  $74.03 and projected $173.61 in the summary strip, with the filter, sort,
  and "Run preview" controls in one row. Verified
  2026-12-01 via `make test-frontend` (`internal/webui/frontendtest/overview.test.mjs`,
  294 passing tests): `pushEnabled=false` hides `.push-button`; `pushEnabled=true`
  places `.push-button` immediately beside `.preview-button` in `.toolbar`, disables
  with `.push-reason` while loading/unavailable, opens `.push-dialog` from
  `POST /api/overview/push/preview` with stack/coverage/item details, and reports
  confirmed and partial-failure (`502 push_failed`) `outcomes` on `.push-status`.
- **Follow-up issue scope**: UX only (layout, rendering, interaction, copy,
  accessibility). No engine, API, redaction, or data-shape work. Filed as
  [#2349](https://github.com/rshade/finfocus/issues/2349). Rendered
  2026-12-02 on `initial-30` stack `dev` at 1280 px and 360 px, light and
  dark: the dialog lists the items as an Item and Value table without the
  dry-run status, results appear in an Item, Result, and Detail table that
  **Dismiss** clears, and focus returns to the push button on every exit.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: After a deployment, one command with no input beyond the stack
  makes its cost visible on the stack's page in Pulumi Cloud.
- **SC-002**: Published amounts, totals, and counts equal those the overview
  computes in the same run, to the cent.
- **SC-003**: 100% of deployed resources appear in the annotation.
- **SC-004**: Published data contains no error message text, resource property,
  or credential in any tested run.
- **SC-005**: A push leaves the stack's update version, state, configuration,
  and other tags unchanged.
- **SC-006**: A dry run, and every run refused before its first write, make zero
  writes.
- **SC-007**: A stack of about 60 resources publishes within 60 seconds.

## Assumptions

Decisions made with the owner:

- Publishing reuses finfocus's existing cost calculations. The annotation has
  its own shape, filled from them, and uses existing finfocus types where one
  fits.
- Writers are compiled into finfocus behind a common interface, in
  `internal/writers` and `internal/writers/pulumi`. They are not gRPC plugins.
- The finfocus version field uses a new `version.Version` type.
- Both projected and month-to-date costs are published.
- Dashboard publishing is off by default. The owner's reasoning for admitting
  any dashboard user once it is on: someone who can already change plugins and
  run previews has enough authority to publish a tag.
- A resource is never dropped for lacking a price.
- A push succeeds whenever the overview succeeds.
- A push never starts before costs are gathered. The one exception to the rule
  above is a deployment that changes the stack before the first write: nothing
  is written.
- `finfocus:unpriced` uses the overview's `ProjectedCoverage.Unpriced` count
  (every non-bookkeeping resource without a projected price). That matches
  `finfocus overview` — for example, the 2026-12-01 run had 61 rows (19 priced,
  35 unpriced, and 7 Pulumi bookkeeping entries). This is accepted for now, to
  be revisited after comparing real runs.
- The `finfocus:mtd` value carries its date, and an unavailable total removes
  its tag, so readers can tell what is stale.
- Resource entries do not name the pricing source or confidence for now. Agents
  are the only readers of the annotation, and their use of either is unknown.
- The earlier prerequisite spec for shared cost fields is withdrawn. Its defects
  are tracked as issues #2345, #2346, and #2347. Mixed-currency handling beyond
  today's refusal is not pursued.

Planning constraints:

- The overview's deployed-state mode already gathers both bases. A run on a
  deployed stack on 2026-12-01 gave 61 rows, $173.61 projected, 19 resources
  priced and 35 without a price, and no errors.
- A failed projected lookup is recorded on the row, either as its error or as
  an internal "projected pricing failed" flag that the overview output does not
  include. A failed month-to-date lookup is recorded as the row error.
- On that run, 14 unpriced rows carried that flag. The installed AWS pricing
  plugin (0.2.5) rejects route tables, internet gateways, routes, route table
  associations, and elastic IP addresses. Its unreleased 0.3.0 prices them.
- A resource entry shows an amount only when the overview counts it in that
  total, so entries add up to the published totals. Until #2346 is fixed, an
  error on either side leaves a resource out of both totals, and both sides
  read `no_cost_data:error`. The fix then reaches push with no change here.
- After the dashboard applies a preview, its rows describe pending changes.
  Publishing needs the deployed-state figures, so `Session` / `webData` must
  retain the pre-preview deployed-state rows and initial stack update version
  (or re-gather deployed state on push).
- Two enforced package boundaries (`internal/cloudhistory/boundary_test.go`)
  apply: `internal/pulumicloud` may not depend on `internal/engine`, and
  `internal/webui` may not import `internal/pulumicloud` (or
  `internal/cloudhistory`). The Pulumi writer converts engine types and the
  client carries the finished document, while `internal/webui` receives push
  callbacks through `SessionOptions` (wired in `internal/cli`) rather than
  importing `internal/writers/pulumi`.
- The new command needs an MCP exclusion entry with its golden tool list, an
  output-format test case, regenerated CLI reference pages with an overview
  link, and a check of the root schema golden file, which the new server option
  also affects.

Known limits:

- A pricing source that is unavailable for some resources leaves the push with
  a lower total. Those resources read `no_cost_data:error`, and the coverage
  counts and `finfocus:unpriced` show the gap.
- Without a billing plugin, month-to-date is an estimate from list prices and
  run time, not a cloud bill.
- Until #2345 is fixed, a state-estimated resource that is not priced per hour
  has a wrong month-to-date amount, and publishing carries it.
- The annotation size limit is unknown. About 11 KB was accepted in a test.
- Pulumi Cloud keeps no readable annotation history and offers no annotation
  delete. Writes are last-writer-wins.
- Pulumi agents' ability to read the annotation is unconfirmed. The Pulumi
  Context API does not expose it.

## Out of Scope

- Pushing automatically on other finfocus runs (follow-up).
- An organization-wide cost report from the annotations (follow-up, hard, not
  committed).
- Publishing preview or proposed costs.
- Other destinations, deleting annotations, and conflict detection.
- Fixing #2345, #2346, or #2347, and new cost calculations of any kind.
