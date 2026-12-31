# Feature Specification: Policy results in cost reports

**Feature Branch**: `issue-2502`

**Created**: 2026-12-30

**Status**: Implemented. Story 1 shipped in #2786, and stories 2 and 3 in a second pull request

**Input**: Issues #2502 and #2754. Show the results that `finfocus policy check`
computes in `cost projected` and `overview` (terminal and web). Display only.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - See policy failures in `cost projected` (Priority: P1)

As an engineer reading the cost of my change, I see which resources fail a
policy next to their cost, so I can fix them before CI blocks me.

**Why this priority**: Most users read this report before they merge. It can
ship alone.

**Independent Test**: Run `cost projected` on a saved plan with a policy
source that fails one resource, and compare the rule totals with `policy check`.

**Acceptance Scenarios**:

1. **Given** a source that fails a $30 resource and passes a $70 one, **When** I
   run `cost projected`, **Then** the rule shows 30% failing, and the $30 row is
   marked as failing with the rule and the plugin's message available.
2. **Given** no policy source, **When** I run `cost projected` in any format,
   **Then** the output is byte-identical to the output before this feature.
3. **Given** a mandatory failure, **When** the command finishes, **Then** its exit
   status is the same as without a policy source.
4. **Given** a source that leaves a resource without an answer, **When** I read
   the report, **Then** that resource reads as unknown, never as passing.

---

### User Story 2 - See policy status in terminal `overview` (Priority: P2)

As a stack owner, I see each resource's policy status in the overview and read
the failing rules in its detail.

**Why this priority**: It reuses story 1's results in the second report people
read daily.

**Independent Test**: Open `overview` with a source that fails one resource,
and read the table, the detail pane, JSON and NDJSON.

**Acceptance Scenarios**:

1. **Given** a failing resource, **When** I open its detail, **Then** I see each
   rule's source, name, result, severity and message after the cost fields.
2. **Given** no policy source, **When** I run `overview`, **Then** every format is
   byte-identical to before.
3. **Given** a slow policy source, **When** the overview opens, **Then** costs
   appear without waiting for it.
4. **Given** I run a preview that changes the plan, **When** it completes,
   **Then** policy results are for the new plan.

---

### User Story 3 - See policy status in the web Overview (Priority: P2)

As a dashboard user, I see the policy summary beside projected cost and the
failing rules on each resource. This closes #2754.

**Why this priority**: The dashboard has the policy API, but no page uses it.

**Independent Test**: Open the dashboard on a populated plan with a policy
source, and compare the rule table with `policy check` for the same resources.

**Acceptance Scenarios**:

1. **Given** a mandatory failure, **When** Overview loads its policy results,
   **Then** the summary strip shows it beside projected cost.
2. **Given** results, **When** I read the captioned rule table, **Then** it shows
   source, rule, counts, failing share, monthly amounts and mandatory status,
   and I can expand the failing resources by keyboard.
3. **Given** no policy source, **When** Overview loads, **Then** no policy section
   appears.

### Edge Cases

- A source fails or times out: the cost report still succeeds, and the policy
  summary says how many results are missing.
- One answer is partly invalid: its usable failures still show, as in
  `policy check`.
- Two plugins use the same rule name: they stay separate.
- A resource has no price: its result still shows, and it adds nothing to the
  percentage.
- A resource is being deleted: it has no policy status.
- A plugin message holds control characters, markup or a long line: it is shown
  as plain text and cannot change the layout.
- A policy plugin fails to start: the existing startup notice covers it. Its
  capabilities are unknown, so no policy section appears on its account alone.
- A child row from cluster expansion is not a planned resource: it has no status.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: The check MUST run automatically in these reports whenever a running
  plugin advertises that it is a policy source, and never otherwise. No flag
  turns it on.
- **FR-002**: Without a policy source, every output format MUST be byte-identical
  to the output before this feature.
- **FR-003**: `cost projected` MUST show a summary per source and rule under the
  totals: pass, fail, unknown and unpriced counts, failing amount and share.
- **FR-004**: Each planned resource row MUST carry its policy status in a Policy
  column. The column MUST appear only with a policy source, as the Support column
  appears only with support data. The Warn column MUST NOT change.
- **FR-005**: The status MUST be the worst result for the resource, in this order:
  mandatory failure, advisory failure, unknown, pass, no rule applies.
- **FR-006**: JSON MUST gain one policy block with the fields `policy check`
  already returns, and per-resource outcomes with source, rule, result, severity
  and message. NDJSON rows MUST carry the per-resource outcomes.
- **FR-007**: The web Overview MUST show the summary, the rule table and each
  resource's outcomes, using text built by the server. Results MUST load
  automatically after the costs appear. This replaces the check button in #2754.
- **FR-008**: Policy results MUST NOT change any cost, budget result, stored
  history or exit status of these commands.
- **FR-009**: Reports MUST use the prices they already show. They MUST NOT price
  the resources a second time.
- **FR-010**: Evaluation, redaction, batching and handling of invalid answers MUST
  be the ones `policy check` uses. There MUST be no second set of rules.
- **FR-011**: A missing result MUST never read as a pass.
- **FR-012**: Terminal overview MUST show costs before policy results arrive.
- **FR-013**: The check MUST cover the resources the report covers, after its
  filters, including unchanged ones.
- **FR-014**: The output of `policy check` MUST NOT change.

### Key Entities

- **Policy outcome**: one rule's answer for one resource: source, rule, result,
  severity, message.
- **Policy status**: the worst outcome of one resource.
- **Policy report**: the per-rule summary that `policy check` already returns.

## Web UI Fit *(mandatory)*

- **Placement**: Overview. The summary strip sits beside projected cost, the rule
  table below it, and outcomes in the resource detail after the cost fields.
- **Hook**: the session runs `cli.(*webData).overviewPolicies`, which calls
  `engine.(*Engine).CheckOverviewPolicies`, the method terminal `overview` calls.
  Results reach the page in the overview stream and the overview query. See
  [the contract](./contracts/http-api.md).
- **Follow-up**: none. #2754 is the UX issue and is part of this feature.

## Clarifications

### Session 2026-12-30

- Q: Run automatically or behind a flag? A: Automatically, "or it's not a policy".
- Q: A Policy column or a mark in Warn? A: A Policy column, only with a source.
- Q: Load web results automatically or on a button? A: Automatically.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: For the same resources and prices, the rule totals in
  `cost projected`, terminal `overview`, the web Overview and `policy check` agree.
- **SC-002**: A user finds a failing resource and the reason without running a
  second command.
- **SC-003**: Without a policy source, no output changes in any format.
- **SC-004**: With one, each source is asked once per planned inventory, and no
  extra pricing calls are made.
- **SC-005**: Every new web control works by keyboard and is announced to screen
  readers.

## Assumptions

- `overview` does not read local pricing specs, and `policy check` does. A resource
  priced only from a local spec can therefore count as priced in one and unpriced
  in the other. FR-009 keeps each report consistent with its own numbers.
- `policy check` and `cost projected` count the stack's root resource, and
  `overview` has no row for it. The "not applicable" count can differ by one.
- Missing results are shown but never fail these commands. A user who wants a gate
  runs `policy check`.
- The work ships as two pull requests: story 1, then stories 2 and 3.
- Out of scope: gating in these reports, new rules, and policy results in other
  commands.
