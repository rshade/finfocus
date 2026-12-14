# Tasks: Implement Recommendations Prompt and Skill

**Input**: Design documents from `specs/2282-implement-recommendations/`
**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/

**Tests**: MANDATORY (constitution Principle II). Write each test first,
watch it fail, then implement.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: User story from spec.md (US1–US4)

Build and test with `TMPDIR` and `GOTMPDIR` set to
`$HOME/.cache/agent-tmp/2373`. Tests that build a root command or set
environment variables are not parallel (CLAUDE.md, Parallel Tests).

---

## Phase 1: Setup

- [X] T001 Record the base commit `e790001c` and the baseline verdicts (no `urn`, `location`, or `action_detail` in `cost recommendations` JSON; no MCP prompts, resources, or instructions) in specs/2282-implement-recommendations/research.md (done in research Baseline; confirm unchanged)

---

## Phase 2: Foundational (blocks US1 and US4)

- [X] T002 Add `URN string json:"urn,omitempty"` and `Location *sourcepos.Location json:"location,omitempty"` with godoc to `engine.Recommendation` in internal/engine/types.go
- [X] T003 Write table tests for `engine.LocateRecommendations` in internal/engine/recommendation_locate_test.go:
  - URN hit
  - unique cloud-ID hit
  - no hit
  - duplicate cloud ID
  - empty resource ID
  - a deleting row (URN set, no location)
  - a URN that wins over a colliding cloud ID
  - a returned location is a clone, not the row's pointer
  - nil and empty inputs
- [X] T004 Implement `engine.LocateRecommendations(recs []Recommendation, rows []OverviewRow)` in internal/engine/recommendation_locate.go per data-model.md, Locator table (make T003 pass)
- [X] T005 Write tests for `(*Snapshot).LocateRecommendations` in internal/stackload/recommendations_test.go:
  - The `testdata/sourcepos` fixtures for nodejs, go, and python: state only and state plus preview, matching `expected.json`.
  - yaml: URN set, location absent.
  - A state-only load without a project directory: URN set, location absent.
  - A nil snapshot is a no-op.
- [X] T006 Implement `(*Snapshot).LocateRecommendations(ctx, recs []engine.Recommendation) error` in internal/stackload/recommendations.go by calling `s.Rows(ctx)` and `engine.LocateRecommendations` (make T005 pass)

**Checkpoint**: one rule, tested at both layers.

---

## Phase 3: User Story 1 - Recommendations say where the resource is declared (P1) 🎯 MVP

**Goal**: `cost recommendations` JSON and NDJSON carry `urn`, `location`, and `action_detail`.

**Independent Test**: `go test ./internal/cli/ -run 'RecommendationJSON|RecommendationsLocate'`

### Tests for User Story 1

- [X] T007 [P] [US1] Write JSON and NDJSON rendering tests in internal/cli/cost_recommendations_json_internal_test.go:
  - `urn` and `location` (`file`, `line`, `column`) appear.
  - All five `action_detail` kinds render, using the snake_case keys from contracts/cli-json.md.
  - `projected_utilization` and the kubernetes requests and limits render.
  - Absent fields are omitted.
  - The table output (`renderRecommendationsTableWithVerbose`) is unchanged for a located recommendation (spec FR-006).
- [X] T008 [P] [US1] Write a command-level test in internal/cli/cost_recommendations_locate_test.go. It runs `cost recommendations --output json` through `RunE` with `openRecommendationPlugins` swapped for an in-process fake client (the `setupMembershipProject` / scripted Pulumi pattern) and asserts:
  - A URN-ID recommendation gets `urn` and `location`.
  - A cloud-ID recommendation gets the resource's `urn`.
  - An unknown ID gets neither.
  - A second run served from the cache has the same output.
  - `--include-dismissed` entries are located.
  - The cache key suffix is still `/recs-v4`.
- [X] T009 [P] [US1] Write a Terraform-input test in internal/cli/cost_recommendations_terraform_test.go: no `urn` and no `location`.

### Implementation for User Story 1

- [X] T010 [US1] Add the snake_case action-detail JSON mirror types and a mapper from `engine.RecommendationActionDetail` in internal/cli/cost_recommendations_json.go, reusing `recommendationUtilizationJSON`
- [X] T011 [US1] Add `URN`, `Location`, and `ActionDetail` to `recommendationJSON`, and map them in `newRecommendationJSON`, in internal/cli/cost_recommendations.go (makes T007 pass)
- [X] T012 [US1] In internal/cli/cost_recommendations.go:
  - Make `loadRecommendationsResources` return the snapshot from `loadProjectedInventory`, and update callers (including the web and the tests).
  - Add the `openRecommendationPlugins` seam.
  - In `executeCostRecommendations`, call `snapshot.LocateRecommendations` after `mergeDismissedRecommendations` and before `buildRecommendationsView`. Log a locator error at warn and continue.
  - This makes T008 and T009 pass.

**Checkpoint**: US1 is shippable on its own; the MCP tool already returns the new JSON.

---

## Phase 4: User Story 2 - An MCP client offers the implement-recommendations workflow (P2)

**Goal**: A prompt, a resource, and instructions on `mcp-server` (stdio and HTTP) and `--mcp`.

**Independent Test**: `go test ./internal/cli/ -run 'MCPPlaybook|MCPOptions'` and `go test -run 'TestMCPServer_(Prompt|Resource|Instructions)' ./test/integration/`

### Tests for User Story 2

- [X] T013 [P] [US2] Write unit tests in internal/cli/mcp_playbook_test.go:
  - `NewCostRecommendationsCmd()` carries the prompt (name, title, four optional arguments) and the resource (URI, name, `text/markdown`, content byte-equal to the embedded playbook). Check through `__schema --as=mcp` output from the real root.
  - The template passes `ax.DeclarePrompt` validation and holds only declared placeholders.
  - The template is under 2 KiB (spec FR-008).
  - `mcpOptions` carries the instructions, and their length is under 8 KiB.
  - The instructions name the prompt, the resource URI, and the `finfocus-cost-recommendations` tool.
- [X] T014 [P] [US2] Extend test/integration/mcp_server_test.go with tests against the real binary, on `mcp-server` and on `--mcp`:
  - `initialize` returns the instructions and the `prompts` and `resources` capabilities.
  - `prompts/list` matches `__schema --as=mcp`.
  - `prompts/get` with no arguments and with all four renders one user message.
  - `prompts/get` with an undeclared argument is an invalid-params error.
  - `resources/list` and `resources/read` return the embedded playbook byte for byte.
- [X] T015 [P] [US2] Add one HTTP-transport integration test in test/integration/mcp_server_test.go: `mcp-server --transport=http --addr=127.0.0.1:<free port>`, then `initialize` returns the instructions and `prompts/list` lists the prompt

### Implementation for User Story 2

- [X] T016 [US2] Write the playbook in internal/cli/playbooks/implement-recommendations.md. It follows spec FR-012 to FR-015 and names only live flags (`--output`, `--pulumi-json`, `--filter`, `--sort`, `--limit`) and live JSON keys (`resource_id`, `action_type`, `estimated_savings`, `currency`, `urn`, `location`, `action_detail`, and its kinds). It covers:
  - the confirmation rules
  - commitments, which are reported and skipped
  - a missing `location` or `action_detail`
  - a value in `action_detail` the agent cannot read (empty, a placeholder, or a secret), which it does not write and instead reports
  - the bans on `pulumi up`, dismissing or snoozing, and committing
- [X] T017 [US2] Implement internal/cli/mcp_playbook.go:
  - `//go:embed playbooks/implement-recommendations.md`
  - the instructions constant
  - `declareImplementRecommendations(cmd)`, which calls `ax.DeclarePrompt` and `ax.DeclareResource` per contracts/mcp.md and discards errors as `ax.DeclareFlagEnum` callers do
  - a call to it from `NewCostRecommendationsCmd` in internal/cli/cost_recommendations.go
- [X] T018 [US2] Add `mcpOptions(ver)` (`mcp.WithVersion`, `mcp.WithInstructions`) and use it in both `newMCPServerCmd` and `mcpServeFunc` in internal/cli/mcp.go (makes T013–T015 pass)
- [X] T019 [US2] Regenerate and review internal/cli/testdata/schema-root.golden.json with `UPDATE_GOLDEN=1`, if the declarations change it. Confirm internal/cli/testdata/mcp/tools.golden is unchanged (spec FR-011).

**Checkpoint**: MCP clients see and render the workflow.

---

## Phase 5: User Story 3 - The same playbook ships as an agent skill (P3)

**Goal**: `agent-skills/implement-recommendations/` mirrors the embedded playbook, held by tests.

**Independent Test**: `go test ./internal/cli/ -run 'CostSkills|PlaybookDrift'`

### Tests for User Story 3

- [X] T020 [US3] Extend internal/cli/cost_skills_test.go:
  - `TestCostSkillsMentionOnlyLiveFlags` adds `cost recommendations` to its known-flag commands and `implement-recommendations` to its skill loop. Any Pulumi flag named in the playbook other than `--json` goes into `known` explicitly.
  - `TestCostSkillsDeclareSupportedVersion` adds `implement-recommendations`.
  - `TestCostSkillsArchives` adds `implement-recommendations` with `SKILL.md` and `references/playbook.md`.
  - A new test pins the playbook's JSON keys through `jsonKeys` of `recommendationJSON` and the action-detail JSON structs, plus `sourcepos.Location`, so a renamed key fails.
  - A new drift test fails when agent-skills/implement-recommendations/references/playbook.md differs from the embedded playbook.

### Implementation for User Story 3

- [X] T021 [US3] Create agent-skills/implement-recommendations/SKILL.md (front matter, install line, `**Required CLI: finfocus v0.5.15 or newer.**` with the note from research R6, pointer to `references/playbook.md`) and agent-skills/implement-recommendations/references/playbook.md as a byte copy of the embedded playbook
- [X] T022 [US3] Build agent-skills/implement-recommendations/implement-recommendations.skill with `zip -X` from agent-skills/ (entries `implement-recommendations/SKILL.md`, `implement-recommendations/references/playbook.md`) and add the skill row to agent-skills/README.md (makes T020 pass)

**Checkpoint**: skill and server serve identical text.

---

## Phase 6: User Story 4 - Web Recommendations detail shows where the resource is declared (P3)

**Goal**: The web data carries the same `urn` and `location`, and the dialog shows "Declared at".

**Independent Test**: `go test ./internal/webui/ ./internal/viewmodel/ ./internal/cli/ -run 'DeclaredAt|RecommendationItem|WebRecommendationsLocate'` and the frontend harness

### Tests for User Story 4

- [X] T023 [P] [US4] Write `viewmodel.DeclaredAtDisplay` tests (location, nil with resolved, nil with unresolved) in internal/viewmodel/overview_detail_test.go
- [X] T024 [P] [US4] Write handler tests in internal/webui/handlers_recommendations_test.go: `/api/recommendations/item` returns `item.urn`, `item.location`, and `declaredAt`, or `declaredAtNote` with `DeclaredAtUnrecorded`, or `DeclaredAtUnavailable` when the session has locations unresolved
- [X] T025 [P] [US4] Write `webData.recommendations` tests in internal/cli/web_data_test.go (or the existing web recommendations test file): a Pulumi snapshot locates entries; a Terraform source (`terraformSource`) sets no `urn` or `location`
- [X] T026 [P] [US4] Write a CLI and web parity test in internal/cli/web_data_test.go. `internal/webui` must not import `cli`, so the test lives here. With the same snapshot and fake plugin, the `urn` and `location` from `webData.recommendations` equal those in `executeCostRecommendations` JSON.
- [X] T027 [P] [US4] Add a frontend test in internal/webui/frontendtest/us2.test.mjs: the recommendation detail dialog shows a "Declared at" `dt` (label and help text) with the path broken by `wbr` after each `/`, or the note text. Update `linkView` in internal/webui/frontendtest/view_linker.mjs to resolve `declared-at.js` (importing only `app.js`). Every view harness goes through `linkView`, so Overview's harness picks up the change too.

### Implementation for User Story 4

- [X] T028 [US4] Extract `DeclaredAtDisplay(loc *sourcepos.Location, resolved bool) (declaredAt, note string)` in internal/viewmodel/overview_detail.go and use it in the Overview detail display (makes T023 pass; Overview output unchanged)
- [X] T029 [US4] Add `declaredAt` and `declaredAtNote` to `handleRecommendationItem` in internal/webui/handlers_recommendations.go via `viewmodel.DeclaredAtDisplay(rec.Location, !s.session.LocationsUnresolved())` (makes T024 pass)
- [X] T030 [US4] Call `d.snapshot.LocateRecommendations` after the dismissed merge in `webData.recommendations` in internal/cli/web_data.go, only when `!d.terraformSource && d.snapshot != nil` (makes T025 and T026 pass)
- [X] T031 [US4] Move `declaredAtValue` and `declaredAtTerm` from internal/webui/static/views/overview.js into the new internal/webui/static/declared-at.js, which imports only `el` from `app.js`. Import it from overview.js, and add the "Declared at" row after "Resource" in internal/webui/static/views/recommendations.js (makes T027 pass). Run overview.test.mjs as well: its assertions are unchanged and it must pass through the new import.

---

## Phase 7: Web Parity (Constitution Principle VII)

- [X] T032 [P] Confirm that specs/2282-implement-recommendations/contracts/http-api.md names `stackload.(*Snapshot).LocateRecommendations`, `engine.LocateRecommendations`, `viewmodel.DeclaredAtDisplay`, and the handlers, and matches the implementation
- [X] T033 Render the Recommendations dialog and the Overview detail with Playwright against `../finfocus-demo` (`PULUMI_CONFIG_PASSPHRASE='' finfocus --web --no-browser --port <port>`, screenshots under `.playwright-mcp/`). Compare with the spec's Web UI Fit, record the date and result in specs/2282-implement-recommendations/spec.md, and stop the server.
- [X] T034 Run `make test-e2e-web` and record the result (2026-12-13: all 30 `TestWebUI*` pass in real Chromium, 109.6 s)
- [X] T035 [P] Update docs/src/content/docs/reference/web-ui.md for the item response's `declaredAt` and `declaredAtNote` and the dialog row
- [X] T036 Record the owner's explicit 2026-12-13 waiver in the PR body. It was confirmed again during `/speckit.analyze`. No UX-only `web-ui` follow-up issue is filed, because the UX ships here (plan.md, Complexity Tracking).

---

## Phase 8: Polish & Cross-Cutting Concerns

- [X] T037 [P] Document the prompt, resource, and instructions (with the `/mcp__finfocus__implement-recommendations` example) in docs/src/content/docs/guides/mcp.md
- [X] T038 [P] Document `urn`, `location`, and `action_detail` in docs/src/content/docs/guides/recommendations.md
- [X] T039 [P] Add the locator rule and the playbook drift rule to CLAUDE.md (Engine Recommendations and Agent skills sections); run `make docs-cli` if help text changed
- [X] T040 Run the SC-004 check against ../finfocus-demo, preview-only:
  - Install the latest aws-public into an isolated `FINFOCUS_HOME`.
  - Run `cost recommendations --output json`.
  - If a RIGHTSIZE entry with a `location` exists, apply it locally, run `pulumi preview --json` and `cost projected --pulumi-json`, then revert the edit and any `Pulumi.dev.yaml` change.
  - Never run `up`, `destroy`, or `refresh`.
  - Record the verdict, including "no rightsizing recommendation" if that is the result, for the PR.
- [X] T041 Compare the real binary from `origin/main` and from this branch on ../finfocus-demo (`FINFOCUS_CACHE_ENABLED=false`, one at a time, normalized). Expect only the added keys in `cost recommendations --output json`, and no change in `cost projected` or `overview`.
- [X] T042 Run `make validate`, `make test`, `make test-race`, `make lint`, `make docs-lint`, the frontend harness (under `ulimit -v` and `timeout`), and the MCP integration tests; then, after commit, `make docs-vale-branch` (2026-12-13: all pass except the `make lint` notes in PR_MESSAGE.md; `make docs-vale-branch BASE=origin/main` is clean after the commit)
- [X] T043 Review the diff against `e790001c` with the code-review skill and `local-cli-review`, verify each finding on the branch and on `origin/main`, and fix only confirmed ones

---

## Dependencies & Execution Order

- Phase 2 (T002–T006) blocks US1 and US4.
- US1 (T007–T012) blocks the US2 playbook content (T016 names the new keys) and US4's parity test (T026).
- US2 (T013–T019) blocks US3 (the skill copies the embedded playbook).
- US4 depends on Phase 2 and T012.
- Phases 7–8 follow all stories.

### Parallel Opportunities

- T007, T008, and T009 are independent test files.
- T013, T014, and T015 are independent of each other.
- T023 to T027 touch different files.
- T035, T037, T038, and T039 are docs tasks.

## Implementation Strategy

1. MVP: Phase 2 plus US1. The CLI and MCP tool JSON carry the new fields.
2. Add US2 (the MCP workflow), then US3 (the skill), then US4 (the web).
3. Verify (Phases 7–8). There is one PR, `Closes #2373`.
