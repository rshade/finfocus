# Feature Specification: Implement Recommendations Prompt and Skill

**Feature Branch**: `2282-implement-recommendations`
**Created**: 2026-12-13
**Status**: Draft
**Input**: GitHub issue rshade/finfocus#2373, "implement-recommendations
prompt and skill that apply cost recommendations to Pulumi code", with the
owner's decisions recorded on 2026-12-13 (see Clarifications).

## Clarifications

### Session 2026-12-13

- Q: The recommendation JSON has no action detail, so an agent cannot tell
  which value to write. Should this feature add it? → A: Yes. The
  `cost recommendations` JSON and NDJSON gain an `action_detail` object
  next to the new `urn` and `location` fields.
- Q: Does the web Recommendations view show where the resource is declared?
  → A: Yes, in this feature: the web data and the detail-panel row both
  ship here, and no follow-up web issue is filed.
- Q: The issue's end-to-end check ends with `pulumi destroy`. → A: The check
  against `../finfocus-demo` is preview-only. That stack stays deployed and
  is never updated, destroyed, or refreshed.
- Q: The issue quotes camelCase field names (`resourceId`,
  `actionDetail.rightsize.recommendedSku`). → A: The CLI JSON is
  snake_case (`resource_id`, `action_type`, `estimated_savings`). New
  fields follow it, and the playbook names only fields that the CLI
  emits.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Recommendations say where the resource is declared (Priority: P1)

A developer, or an agent acting for them, runs
`finfocus cost recommendations --output json` in a Pulumi project. Each
recommendation for a resource in the stack names the resource's URN, the
file and line that declares it, and the concrete change the plugin
recommends, such as a target instance type. The developer can open the
right constructor without searching the workspace.

**Why this priority**: Every other story depends on it. Without a location
and a target value, neither a person nor an agent can apply a
recommendation without first tracing it back by hand.

**Independent Test**: Run `cost recommendations --output json` against a
fixture project whose state records declaration positions, with a plugin
that returns a rightsizing recommendation for one resource. The JSON entry
carries `urn`, `location` (`file`, `line`, `column`), and
`action_detail.rightsize`.

**Acceptance Scenarios**:

1. **Given** a Pulumi project whose resources record source positions,
   **When** a plugin returns a recommendation whose resource ID is one
   resource's URN, **Then** the JSON and NDJSON entry carries that `urn`
   and the `location` Overview reports for the same resource.
2. **Given** a recommendation whose resource ID is the cloud ID of exactly
   one resource in the stack, **When** the recommendations are rendered,
   **Then** the entry carries that resource's `urn` and `location`.
3. **Given** a recommendation whose resource ID matches no resource, or
   matches the cloud ID of more than one, **When** the recommendations are
   rendered, **Then** the entry has neither `urn` nor `location`. Nothing is
   inferred from names or types.
4. **Given** a rightsizing recommendation with a recommended instance type,
   **When** it is rendered as JSON, **Then**
   `action_detail.rightsize.recommended_instance_type` holds that value. The
   same holds for the terminate, commitment, kubernetes, and modify kinds.
5. **Given** recommendations that were served from the local cache,
   **When** they are rendered, **Then** they carry the same `urn` and
   `location` as a fresh query, and the cache entries are not rewritten.
6. **Given** `--include-dismissed`, **When** a dismissed or snoozed entry
   names a resource in the stack, **Then** it carries `urn` and `location`
   like an active one.
7. **Given** Terraform input, **When** the recommendations are rendered,
   **Then** they have neither `urn` nor `location`.
8. **Given** a run with no project directory (for example `--pulumi-state`
   alone), **When** a recommendation's resource ID matches a resource,
   **Then** it carries `urn` but no `location`.

---

### User Story 2 - An MCP client offers the implement-recommendations workflow (Priority: P2)

A developer using Claude Code, Cursor, or another MCP client connects to
`finfocus mcp-server` (or `finfocus --mcp`). The client lists an
`implement-recommendations` prompt and a playbook resource, and the server's
connect instructions point the agent at them. The developer runs the prompt,
optionally with a plan path, a savings floor, an action type, and a limit.
The agent reads the playbook and walks the recommendations: it locates each
resource, classifies the edit with a Pulumi preview, asks before risky
changes, applies only the change the recommendation names, and verifies the
projected savings. It never deploys, dismisses, or commits.

**Why this priority**: This is the workflow the issue asks for. It depends on
Story 1's data.

**Independent Test**: Over an in-memory MCP client, list prompts and
resources, render the prompt with and without each argument, read the
resource, and read the `initialize` instructions on both entry points.

**Acceptance Scenarios**:

1. **Given** a running MCP server (`mcp-server` on stdio or HTTP, or
   `--mcp`), **When** a client calls `prompts/list`, **Then** it lists
   `implement-recommendations` with the optional arguments `plan_path`,
   `min_monthly_savings`, `action`, and `limit`, matching
   `__schema --as=mcp`.
2. **Given** the prompt, **When** a client calls `prompts/get` with no
   arguments or with any subset of them, **Then** the server returns one
   user message that tells the agent to read the playbook resource and
   carries the supplied values. An undeclared argument is an
   invalid-params error.
3. **Given** the playbook resource URI
   `finfocus://skills/implement-recommendations`, **When** a client calls
   `resources/read`, **Then** the server returns the embedded playbook
   byte for byte as `text/markdown`.
4. **Given** either entry point, **When** a client initializes, **Then**
   the result carries a short instructions string that names the prompt and
   the resource.
5. **Given** the playbook, **When** a reviewer reads it, **Then** it requires
   explicit user confirmation before any replacement, delete or terminate
   recommendation, or stateful resource edit. It also forbids
   `pulumi up`, dismissing recommendations, and committing.

---

### User Story 3 - The same playbook ships as an agent skill (Priority: P3)

A developer who installs FinFocus agent skills with `npx skills add` gets an
`implement-recommendations` skill whose playbook is the text the MCP server
serves, so an agent behaves the same with or without the server.

**Why this priority**: It reaches agents that are not connected to the MCP
server. It reuses Story 2's text.

**Independent Test**: The repository's tests fail when the skill's playbook
differs from the embedded one, when its archive is stale, or when it names a
flag or JSON field that `cost recommendations` or `cost projected` does not
have.

**Acceptance Scenarios**:

1. **Given** the embedded playbook and `agent-skills/implement-recommendations/`,
   **When** the test suite runs, **Then** it fails if the skill's playbook
   text differs from the embedded file.
2. **Given** the skill directory, **When** the test suite runs, **Then** it
   fails if the `.skill` archive does not contain the current `SKILL.md`
   and `references/`.
3. **Given** the playbook, **When** the test suite runs, **Then** every flag
   and JSON field it names exists in the live commands and output.

---

### User Story 4 - The web Recommendations detail shows where the resource is declared (Priority: P3)

A developer reviewing recommendations in `finfocus --web` opens one
recommendation's details and sees a "Declared at" row with the file and
line, or the reason it is missing, as the Overview detail does.

**Why this priority**: Web parity (constitution Principle VII). It reuses
Story 1's data.

**Independent Test**: Request `/api/recommendations/item` for a
recommendation whose resource is in the stack. The response carries the
location and its display string. Render the detail dialog and read the
"Declared at" row.

**Acceptance Scenarios**:

1. **Given** a web session on a Pulumi project, **When** a user opens a
   recommendation whose resource has a recorded location, **Then** the
   details list shows "Declared at" with `file:line`, formatted by the
   server.
2. **Given** a recommendation with no matched resource or no recorded
   position, **When** its details open, **Then** the row shows the server's
   explanation, the same sentence Overview uses when the project has no
   recorded location or no project directory.
3. **Given** the same stack and plugin, **When** the CLI and the web API
   return a recommendation, **Then** both report the same `urn` and
   `location`.

### Edge Cases

- A plugin reports a resource ID that is neither a URN nor a cloud ID in the
  stack: no `urn`, no `location`.
- Two resources share a cloud ID (for example a resource and an import of
  it): no match; nothing is chosen.
- A resource is deleted in the preview: its old declaration is never
  reported, because the code may no longer exist.
- A resource is created by the preview only: its location comes from the
  preview.
- A resource is updated by the preview: the preview's current declaration
  wins over the deployed one.
- YAML programs record only language-host frames: `location` is absent and
  the playbook asks the user.
- A user-defined component class records its constructor line, so its
  instances share one location: the playbook still edits only after the
  preview classifies the change. It does not assume the shared line is the
  resource's own declaration.
- An unknown placeholder or secret value in `action_detail` is passed through
  unchanged by the CLI JSON; the playbook does not write a value it cannot
  read.
- A `prompts/get` argument value longer than ax-go's bound: invalid-params
  error, from ax-go.
- Commitment purchases: reported to the user and skipped; they are not code
  edits.

## Requirements *(mandatory)*

### Functional Requirements

**Recommendation data**

- **FR-001**: `cost recommendations` JSON and NDJSON entries MUST carry `urn`
  (string) and `location` (`file`, `line`, `column`) when the entry's
  resource ID matches exactly one resource in the loaded stack, and MUST
  omit both otherwise.
- **FR-002**: The match MUST try the stack's URNs first, then cloud IDs, and
  MUST accept a cloud-ID match only when exactly one resource has that ID.
  No name, type, or partial-string matching is allowed.
- **FR-003**: The location MUST follow Overview's rule: a preview step's
  current declaration wins over deployed state, and a deleted resource's old
  declaration is never used. The match and location rule MUST live in one
  place that the CLI and the web call.
- **FR-004**: The annotation MUST happen after the recommendation cache read
  and after the dismissed-entry merge, so cached entries and
  `--include-dismissed` entries get it, and the recommendation cache key
  (currently `/recs-v4`) MUST NOT change.
- **FR-005**: `cost recommendations` JSON and NDJSON entries MUST carry an
  `action_detail` object when the plugin reported one, with snake_case keys
  that mirror the engine's action detail: `rightsize` (`current_sku`,
  `recommended_sku`, `current_instance_type`, `recommended_instance_type`,
  `projected_utilization`), `terminate` (`termination_reason`, `idle_days`),
  `commitment` (`commitment_type`, `term`, `payment_option`,
  `recommended_quantity`, `scope`), `kubernetes` (`cluster_id`, `namespace`,
  `controller_kind`, `controller_name`, `container_name`,
  `current_requests`, `recommended_requests`, `current_limits`,
  `recommended_limits`, `algorithm`), and `modify` (`modification_type`,
  `current_config`, `recommended_config`).
- **FR-006**: The new fields MUST be additive: no existing JSON key, table
  column, or exit code changes.
- **FR-007**: Location paths MUST be relative to the project root, as in
  Overview JSON. `location` MUST be absent for Terraform input and when the
  load has no project directory.

**MCP surface**

- **FR-008**: The MCP server MUST serve a prompt named
  `implement-recommendations`, with four optional arguments: `plan_path`,
  `min_monthly_savings`, `action` (the `--filter action=` values), and
  `limit`. Its template MUST stay under 2 KiB and MUST direct the agent to
  the playbook resource.
- **FR-009**: The MCP server MUST serve the playbook as a resource at
  `finfocus://skills/implement-recommendations` with type `text/markdown`.
  Its content MUST be the embedded playbook, byte for byte.
- **FR-010**: Both `finfocus mcp-server` (every transport) and
  `finfocus --mcp` MUST return the same instructions string from
  `initialize`. The string MUST name the prompt and the resource and stay
  within ax-go's instructions cap.
- **FR-011**: `__schema --as=mcp` MUST list the prompt and resource that
  the live server serves, pinned by a test. The tool list golden
  (`internal/cli/testdata/mcp/tools.golden`) stays unchanged because no
  tool is added.

**Playbook**

- **FR-012**: The playbook MUST describe these steps in order:
  1. Fetch recommendations with `cost recommendations --output json`,
     using `--pulumi-json` when a plan path is given and
     `--filter action=`, `--sort savings:desc`, and `--limit` from the
     arguments. Drop entries below the savings floor.
  2. Locate each resource from `location`. When `location` is absent, say
     so and ask the user rather than edit a file chosen by name.
  3. Classify the candidate edit with `pulumi preview --json`.
  4. Apply only the property change that `action_detail` names.
  5. Verify with a second preview and `cost projected --pulumi-json`,
     reporting the projected change next to `estimated_savings` and any
     unrelated resource that changed.
- **FR-013**: The playbook MUST require explicit user confirmation before
  writing any edit that the preview shows as a replacement or delete, any
  terminate or delete recommendation, and any edit to a stateful resource
  (databases, volumes, buckets, and similar).
- **FR-014**: The playbook MUST report commitment purchases and skip them,
  and MUST forbid `pulumi up`, dismissing or snoozing recommendations, and
  committing.
- **FR-015**: The playbook MUST name only flags and JSON fields that exist,
  enforced by a test like the `cost-check` and `cost-drift` skill tests.

**Agent skill**

- **FR-016**: `agent-skills/implement-recommendations/` MUST ship a
  `SKILL.md`, its `references/`, and a current `.skill` archive. It MUST be
  listed in the agent-skills README.
- **FR-017**: A test MUST fail when the skill's playbook text differs from
  the embedded playbook.

**Web**

- **FR-018**: The web recommendations data MUST carry the same `urn` and
  `location` as the CLI, from the same Go function. The detail response MUST
  carry a server-built "Declared at" display string (`file:line`) or the
  server's explanation when it is absent.
- **FR-019**: The Recommendations detail dialog MUST show a "Declared at" row
  in its resource details list. It MUST use the Overview label and help
  text and break the path after each `/`. The browser formats nothing.

**Documentation**

- **FR-020**: The MCP documentation page MUST describe the prompt, the
  resource, and the instructions. The recommendations guide MUST document
  `urn`, `location`, and `action_detail`. The CLI reference MUST be
  regenerated if help text changes.

### Key Entities

- **Recommendation**: a plugin's suggested change for one resource. It
  gains the matched resource's URN, its declaration location, and, in CLI
  output, the plugin's action detail.
- **Declaration location**: the file, line, and column where a resource is
  declared, relative to the project root, as Overview reports it.
- **Implement-recommendations playbook**: one Markdown document, embedded in
  the binary, served over MCP, and mirrored in the agent skill.
- **MCP prompt**: a user-invoked entry that renders one message from its
  arguments and points the agent at the playbook.

## Web UI Fit *(mandatory)*

- **Disposition**: Extends the Recommendations view (detail dialog).
- **Web data**: the matched resource's URN and declaration location for each
  recommendation, and the display string for the location, or the reason it
  is missing. These are the same values the CLI JSON reports. The MCP
  prompt, resource, instructions, and agent skill have no web surface.
- **Layout fit**: one "Declared at" row in the existing "Resource and
  recommendation details" list, right after "Resource". It uses the
  Overview detail's label, help text, and path wrapping. The table and the
  controls row do not change.
- **Additions**: none.
- **Render evidence**: The nearest views are the Recommendations dialog and
  the Overview detail's "Declared at" row. Render them against
  `../finfocus-demo` (stack `dev`) during Phase 3 verification and record
  the date in the PR.
- **Render result (2026-12-13)**: branch binary, isolated `FINFOCUS_HOME`
  with aws-public v0.3.3 (latest), `finfocus-demo` `dev` through
  `pulumi env run tailscale-phase-2/aws-oidc`. The demo returned six MODIFY
  recommendations, each with `urn` and `action_detail`. The demo is a YAML
  program, which records no source positions, so real data shows only the
  note: the dialog lists "Declared at: No recorded location." right after
  "Resource", and the Overview detail is unchanged (URN, Type, Declared at).
  The located branch was rendered by intercepting the item and resource
  responses in Playwright with a 7-segment path. In the dialog at a 420 px
  viewport, and in the Overview detail at 700 px, the path breaks after each
  `/` with no overflow (`overflow-wrap: anywhere`). The label and help text
  match Overview. Pass. At 420 px the dialog's existing Resource row (the
  URN, which this feature does not change) overflows horizontally; it is
  recorded here, not fixed.
- **Follow-up issue scope**: none. The owner chose to ship the UX in this
  feature and explicitly waived the Principle VII follow-up issue
  (2026-12-13).

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: In a Pulumi project that records source positions, every
  recommendation whose resource ID names exactly one stack resource carries
  that resource's declaration. In the fixture tests this is 100% of the
  matched entries, with 0 entries carrying a location for an unmatched or
  ambiguous ID.
- **SC-002**: An MCP client lists the prompt and the resource on all three
  entry points, and the resource text equals the embedded playbook byte for
  byte.
- **SC-003**: The skill's playbook and the embedded playbook cannot drift: a
  one-character change to either fails the test suite.
- **SC-004**: On `../finfocus-demo`, one rightsizing recommendation is applied
  locally by following the playbook. The preview shows an in-place update,
  `cost projected` reports the change, and the edit is reverted. Nothing is
  deployed. If no installed plugin returns a rightsizing recommendation with
  a location for that stack, the recorded verdict satisfies this criterion,
  and no fixture stands in for it.
- **SC-005**: The recommendation cache format stays the same: results cached
  before this change still read, and they read with the new fields filled
  in.
- **SC-006**: The CLI and web report identical `urn` and `location` values
  for the same recommendation.

## Assumptions

- `resource_id` is whatever the plugin reports: usually the URN core sent,
  sometimes a cloud ID. Plugins that report anything else get no location.
- The savings floor is applied by the agent from `estimated_savings`;
  `cost recommendations` has no savings filter.
- The playbook runs `cost recommendations` without `--include-dismissed`, so
  dismissed and snoozed entries never reach it.
- ax-go v0.10.0's prompt, resource, and instructions support, and its caps
  (prompt template 64 KiB, resource 1 MiB, instructions 8 KiB), are used as
  is. FinFocus does not patch ax-go.
- The MCP tool for `cost recommendations` returns the same JSON as the CLI,
  so `urn`, `location`, and `action_detail` reach MCP clients through it.
- The end-to-end check uses `../finfocus-demo` read-only, per the repository
  rules.

## Out of Scope

- Running `pulumi up` or any deployment from the prompt.
- Terraform or OpenTofu source edits.
- New recommendation logic in core or plugins.
- Automatic dismissal of applied recommendations.
- Kubernetes manifest edits outside a Pulumi program.
