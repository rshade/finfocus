# Tasks: Publish Stack Costs to Pulumi Cloud

**Input**: Design documents from `/specs/2279-cost-push-pulumi/`
**Prerequisites**: [plan.md](./plan.md), [spec.md](./spec.md), [research.md](./research.md), [data-model.md](./data-model.md), [contracts/](./contracts/), [quickstart.md](./quickstart.md)

**Tests**: Per Constitution Principle II (Test-Driven Development), tests are
MANDATORY and must be written BEFORE implementation. All code changes must
maintain minimum 80% test coverage (95% for critical paths).

**Completeness**: Per Constitution Principle VI (Implementation Completeness),
all tasks MUST be fully implemented. Stub functions, placeholders, and TODO
comments are strictly forbidden.

**Documentation**: Per Constitution Principle IV (Documentation Integrity),
documentation (README, `docs/`, `agent-skills/`) MUST be updated concurrently
with implementation and verified in CI to prevent drift.

**Organization**: Tasks are grouped by user story to enable independent
implementation and testing of each story.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: Which user story this task belongs to (`[US1]`, `[US2]`, `[US3]`)
- Include exact file paths in descriptions

## Go Test Path Conventions

Unit tests for Go projects MUST be colocated with source code (`internal/[package]/[name]_test.go` or `pkg/[package]/[name]_test.go`), not placed in `test/unit/`.

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: Package scaffolding, package documentation, and shared `version.Version` type

- [X] T001 Create `internal/writers/` and `internal/writers/pulumi/` package directories and package documentation in `internal/writers/README.md` (Constitution Principle IV: >=3 exported symbols)
- [X] T002 [P] Write TDD unit tests for `version.Version` (`Current()`, `String()`, `Validate()`) in `pkg/version/version_test.go`
- [X] T003 Implement `version.Version` type, `Current()`, `String()`, and `Validate()` in `pkg/version/version.go` (depends on T002)

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: Core Pulumi Cloud metadata transport, pure `internal/writers` domain model + boundary enforcement, and `internal/writers/pulumi` writer

**⚠️ CRITICAL**: No user story work can begin until this phase is complete

- [X] T004 [P] Write TDD `httptest` unit tests in `internal/pulumicloud/client_test.go` for `restClient.execute` retry body rewind via `request.GetBody`, `ErrConflict` (409), `ErrPayloadTooLarge` (413), `GetStack` (`StackMetadata{Version, OperationInProgress, Tags}`), `SetStackTag` (PATCH vs POST + 404/409 fallback), `DeleteStackTag` (2xx + 404 idempotent no-op), `UpsertStackAnnotation` (`kind=finfocus-cost`, `source=finfocus`, `version=1`), and response-body/token stripping
- [X] T005 [P] Write TDD unit tests in `internal/writers/publication_test.go` covering `CostValue` 2-decimal rounding and JSON marshaling (`0` vs `"no_cost_data"` vs `"no_cost_data:error"`), `BuildPublication` (UTC period/timestamps, `MixedCurrencies` rejection, `ExpansionSourceLive` exclusion vs `ExpansionSourceProjected` and Pulumi bookkeeping retention, `ProjectedCoverage`/`ActualCoverage` parity, and FR-013 strict field whitelist excluding error messages, `resourceId`, properties, recommendations, warnings, diffs, locations, and credentials)
- [X] T006 [P] Write package boundary test in `internal/writers/boundary_test.go` enforcing `internal/writers` does not import `internal/pulumicloud`, `internal/pulumicloud` does not import `internal/engine`, and `internal/webui` does not import `internal/pulumicloud` or `internal/writers/pulumi`
- [X] T007 Fix `restClient.execute` retry body rewind via `request.GetBody()`, add `ErrConflict` and `ErrPayloadTooLarge`, and implement `MetadataClient`, `StackMetadata`, `NewMetadataClient`, `GetStack`, `SetStackTag`, `DeleteStackTag`, and `UpsertStackAnnotation` in `internal/pulumicloud/client.go` (depends on T004)
- [X] T008 [P] Implement `Writer`, `Publication`, `PublicationInput`, `CostValue`, `ResourceEntry`, `WriteOptions`, `OutcomeStatus`, `WriteOutcome`, and `WriteResult` in `internal/writers/types.go` (depends on T003, T005)
- [X] T009 Implement `BuildPublication` in `internal/writers/publication.go` reading strictly from `engine.OverviewResult` with FR-013 field whitelisting (depends on T005, T008)
- [X] T010 [P] Write TDD unit tests in `internal/writers/pulumi/writer_test.go` covering tag formatting (`finfocus:projected`, `finfocus:mtd` UTC date, `finfocus:unpriced`), `finfocus-cost` annotation JSON schema, `DryRun` (zero HTTP writes, exact `AnnotationBytes`), pre-write `GetStack` freshness gate (`Version` drift and `OperationInProgress` produce zero writes), absent-tag removal (`already_absent` + 404 no-op), partial-write continuation (all 4 attempted, outcomes reported, error returned), and HTTP 403 deterministic stack-write permission error
- [X] T011 Implement Pulumi Cloud `Writer` (`NewWriter`, tag upsert/delete, `AnnotationDocument`, pre-write freshness check, all-writes-attempted outcome reporting, deterministic 403 permission error) in `internal/writers/pulumi/writer.go` (depends on T007, T009, T010)
- [X] T012 Verify foundational checkpoint with `go test -race ./pkg/version/... ./internal/pulumicloud/... ./internal/writers/... ./internal/cloudhistory/...`

**Checkpoint**: Foundation ready — user story implementation can now begin

---

## Phase 3: User Story 1 - Publish the stack's cost (Priority: P1) 🎯 MVP

**Goal**: Stack owners can run `finfocus cost push` after `pulumi up` or on a schedule to publish `finfocus:projected`, `finfocus:mtd`, `finfocus:unpriced`, and the `finfocus-cost` annotation for deployed state matching `finfocus overview`

**Independent Test**: Run `finfocus cost push` against a deployed stack backed by a fake `httptest` Pulumi Cloud server, read back the tags and `finfocus-cost` annotation, and verify they match `finfocus overview --state-only` totals, coverage counts, and deployed resources while leaving non-finfocus tags unchanged

### Tests for User Story 1 (MANDATORY - TDD Required) ⚠️

> **CONSTITUTION REQUIREMENT: Write these tests FIRST, ensure they FAIL before implementation**

- [X] T013 [P] [US1] Write TDD CLI unit/integration tests in `internal/cli/cost_push_test.go` verifying `finfocus cost push` publishes deployed-state tags and `finfocus-cost` annotation against an `httptest` backend, preserves non-finfocus tags, matches `finfocus overview` totals and coverage counts to the cent, honors `--stack` and `--profile`, supports `--output text|json` and `--format json`, and refuses `--pulumi-json`/`--pulumi-state`/`--terraform-state` without running `pulumi preview`
- [X] T014 [P] [US1] Add `cost_push` MCP exclusion assertion in `internal/cli/mcp_test.go` and unsupported `--output xml` case for `cost push` in `internal/cli/output_validation_test.go`

### Implementation for User Story 1

- [X] T015 [US1] Implement shared `buildDeployedPublication` helper, `NewCostPushCmd()`, and text/JSON renderers in `internal/cli/cost_push.go` reusing state-only `OverviewPipeline` (UTC MTD window, no preview, no budget checks), `writers.BuildPublication`, and `pulumi.NewWriter` (depends on T011, T013)
- [X] T016 [US1] Register `NewCostPushCmd()` in `newCostCmd()` in `internal/cli/root.go` (depends on T015)
- [X] T017 [US1] Add `cost push` to `mcpExcludedCommands` in `internal/cli/mcp.go` and regenerate `internal/cli/testdata/mcp/tools.golden` (depends on T014, T016)
- [X] T018 [US1] Add 60-resource scale/timing test verifying SC-007 (<60s publish) in `internal/cli/cost_push_test.go` (depends on T015). The test stubs pricing, so it times only the build and the writes; real pricing was timed on `initial-30` `dev` (65 resources) on 2026-12-02: `cost push --dry-run` finished in 3.6 s with the cache off.
- [X] T019 [US1] Verify US1 checkpoint with `go test -race -run 'TestCostPush|TestMCP|TestUnsupportedOutput' ./internal/cli/...`

**Checkpoint**: User Story 1 (`finfocus cost push`) is complete, independently tested, and usable as the MVP

---

## Phase 4: User Story 2 - Check before writing, and succeed with the overview (Priority: P2)

**Goal**: Users can preview exact tags and annotation size with `--dry-run`, rely on push succeeding whenever the deployed-state overview succeeds, and get safe aborts and clear partial-write/permission diagnostics

**Independent Test**: Run `finfocus cost push --dry-run` (text and JSON) confirming zero HTTP writes; test partial-pricing stacks (`no_cost_data` / `no_cost_data:error`), empty stacks (`0.00 USD`), overview failures, version drift, in-flight deployments, 403 permission errors, partial write failures, and non-cloud stacks (exit 2)

### Tests for User Story 2 (MANDATORY - TDD Required) ⚠️

- [X] T020 [P] [US2] Write TDD safety and error-path tests in `internal/cli/cost_push_safety_test.go` covering `--dry-run` (text + JSON, zero HTTP writes), unpriced/failed-lookup rows (`no_cost_data` / `no_cost_data:error`, push succeeds), overview failure and mixed currencies (zero writes), deployment finishing or in progress before first write (zero writes), unavailable total tag removal (including 404 absent tag no-op), partial write failure (all 4 attempted, outcomes reported, exit 1), HTTP 403 deterministic stack-write permission error (no body/token leak), non-cloud backend exit 2 before pricing, and empty destroyed stack (`0.00 USD`)
- [X] T021 [P] [US2] Add `--format json` coverage for `cost push --dry-run` in `internal/cli/output_mode_cli_test.go`

### Implementation for User Story 2

- [X] T022 [US2] Wire global `--dry-run` (`dryRunRequested(cmd)`), pre-pricing non-cloud/credential validation (`esc.DiscoverSession` + `pulumicloud.Detect` returning exit 2 via `toValidationError`), and pre-pricing `GetStack` initial version capture in `internal/cli/cost_push.go` (depends on T020)
- [X] T023 [US2] Implement CLI error mapping for `ErrStackVersionChanged`, `ErrDeploymentInProgress`, `ErrForbidden` (naming required stack write permission without leaking response bodies/tokens), `ErrPayloadTooLarge`, and partial-write outcome output before returning exit 1 in `internal/cli/cost_push.go` (depends on T020, T022)
- [X] T024 [US2] Add structured logging (`logging.FromContext(ctx)` with `component="cost_push"` and `operation`) in `internal/cli/cost_push.go` ensuring tokens, headers, and backend error bodies are never logged (depends on T022)
- [X] T025 [US2] Verify US2 checkpoint with `go test -race -run 'TestCostPush|TestFormatJSON' ./internal/cli/...`

**Checkpoint**: User Stories 1 AND 2 both work independently with full dry-run, safety gates, and error diagnostics

---

## Phase 5: User Story 3 - Push from the dashboard (Priority: P3)

**Goal**: `finfocus --web --allow-push` users can preview exact tags and annotation size, confirm, and publish deployed-state stack costs from the Overview view, while disabled/loading/filtered/non-cloud sessions refuse writes

**Independent Test**: Launch the web server with `--allow-push` off (verify button absent and HTTP endpoints return `403 push_disabled`) and with `--allow-push` on (verify preview confirmation, confirmed write of deployed-state costs even after a preview runs, status-line outcomes, loading `409 not_ready`, and `--filter`/`--from`/`--to`/`--adapter` `409 push_unavailable`)

### Tests for User Story 3 (MANDATORY - TDD Required) ⚠️

- [X] T026 [P] [US3] Write TDD tests in `internal/cli/web_push_test.go` covering `--allow-push` companion-flag validation (rejected without `--web`), pre-preview deployed-state snapshot retention after `commitPreview` mutates `Session.rows`, push ineligibility when `--filter`/`--from`/`--to`/`--adapter` or file/Terraform/non-cloud input is active, and `(*webData).pushPreview` / `(*webData).pushExecute` calling shared `buildDeployedPublication` + `pulumi.NewWriter`
- [X] T027 [P] [US3] Write TDD HTTP handler and redaction tests in `internal/webui/handlers_push_test.go` covering disabled (`403 push_disabled`), loading (`409 not_ready`), ineligible (`409 push_unavailable`), single-flight concurrency (`409 push_in_progress`), preview (`200`), confirmed push (`200`), version drift (`409 stack_changed`), in-flight deployment (`409 deployment_in_progress`), permission denied (`403 permission_denied`), partial failure (`502 push_failed` with full `outcomes`), multi-stack `/s/<name>/` isolation, and `RedactJSON` enforcement

### Implementation for User Story 3

- [X] T028 [US3] Add `--allow-push` root-local flag (default `false`) to `registerWebFlags` and `webCompanionFlags` in `internal/cli/web.go`, propagate `AllowPush` into `webui.Options`, and regenerate `internal/cli/testdata/schema-root.golden.json` (depends on T026)
- [X] T029 [US3] Capture immutable pre-preview deployed-state snapshot and initial stack version in `internal/cli/web_data.go`, implement `(*webData).pushPreview` and `(*webData).pushExecute`, and wire them into `webui.SessionOptions` in `internal/cli/web.go` (depends on T015, T026, T028)
- [X] T030 [US3] Add `Options.AllowPush` in `internal/webui/server.go`, propagate `allowPush` to child stack servers in `internal/webui/stacks.go`, and add `PushPreview` / `PushExecute` callbacks, push eligibility/running state, and SSE `OverviewSnapshot` fields (`pushEnabled`, `pushAvailable`, `pushUnavailableReason`, `pushRunning`) in `internal/webui/session.go` (depends on T027)
- [X] T031 [US3] Register and implement `POST /api/overview/push/preview` and `POST /api/overview/push` in `internal/webui/handlers_overview.go` with `decodeJSON` unknown-field rejection, single-flight locking, and `s.WriteJSON` redaction (depends on T027, T030)
- [X] T032 [US3] Add the "Push to Pulumi Cloud" toolbar button (beside "Run preview", hidden unless `pushEnabled`), confirmation dialog showing tag values/annotation size/coverage, and status-line outcome reporting in `internal/webui/static/views/overview.js` and `internal/webui/static/styles.css` (depends on T031)
- [X] T033 [US3] Verify US3 checkpoint with `go test -race ./internal/webui/... && go test -race -run 'TestWeb|TestSchema' ./internal/cli/...`

**Checkpoint**: All three user stories are complete and independently functional

---

## Phase 6: Web Parity (Constitution Principle VII)

**Purpose**: Ensure CLI-Web parity, verified contract alignment, Playwright visual/interaction verification, web reference docs, and UX-only follow-up issue tracking

- [X] T034 Add CLI-vs-Web parity test in `internal/webui/parity_overview_test.go` verifying `POST /api/overview/push/preview` and `POST /api/overview/push` invoke `cli.(*webData).pushPreview` / `cli.(*webData).pushExecute` -> `cli.buildDeployedPublication` (`writers.BuildPublication`, `engine.ComputeOverviewResult`) and `(*pulumi.Writer).Write` with zero web-only engine logic, identical tag/annotation byte output, and `RedactJSON` enforcement (depends on T029, T031)
- [X] T035 [P] Verify and finalize contract entries in `specs/2279-cost-push-pulumi/contracts/http-api.md` so every endpoint, status code, SSE snapshot field, and package-qualified Go method matches the implemented signatures verbatim (depends on T031)
- [X] T036 Add Playwright render and interaction test in `internal/webui/frontendtest/overview.test.mjs` against a populated stack (disabled vs `--allow-push` enabled, toolbar placement beside "Run preview", confirmation dialog, and status-line outcomes), compare with `Web UI Fit`, and record verified render evidence in `specs/2279-cost-push-pulumi/spec.md` (depends on T032)
- [X] T037 [P] Update `docs/src/content/docs/reference/web-ui.md` documenting `--allow-push`, `POST /api/overview/push/preview`, `POST /api/overview/push`, Overview toolbar confirmation flow, and operator credential / `--trusted-proxy` security notes (depends on T031, T032)
- [X] T038 Final task: file one `web-ui` follow-up GitHub issue scoped strictly to UX only (layout, rendering, interaction, copy, accessibility; no engine, API, redaction, or data-shape work) and record its link in `specs/2279-cost-push-pulumi/spec.md` (depends on T034, T035, T036, T037)

---

## Phase 7: Polish & Cross-Cutting Concerns

**Purpose**: CLI reference generation, user guides, bundled agent skills, coverage/godoc verification, and full quality gates

- [X] T039 [P] Regenerate CLI reference pages via `make docs-cli` (`docs/src/content/docs/reference/cli/finfocus_cost_push.md`, `finfocus_cost.md`, `finfocus.md`) and add an overview entry and link in `docs/src/content/docs/reference/cli-commands.md` (FR-024)
- [X] T040 [P] Create user guide `docs/src/content/docs/guides/pulumi-cloud-cost-push.md` and link it in `docs/src/content/docs/guides/README.md`, documenting `finfocus cost push`, the three tags, `finfocus-cost` annotation, required permissions, Pulumi Cloud console non-visibility, annotation non-deletability, and `--web --allow-push` operator credentials including `--trusted-proxy` mode (FR-024)
- [X] T041 [P] Update bundled cost-workflow skills in `agent-skills/cost-check/` and `agent-skills/cost-drift/` to document annotation kind `finfocus-cost` and source `finfocus` (FR-025), and verify `go test -race -run TestCostSkills ./internal/cli/...` passes
- [X] T042 Verify >=80% overall / >=95% critical-path test coverage and >=80% godoc coverage across `pkg/version`, `internal/pulumicloud`, `internal/writers`, `internal/writers/pulumi`, `internal/cli`, and `internal/webui`
- [X] T043 Run full repository quality gates (`make test-race`, `make lint`, `make validate`, `make docs-lint`, Playwright `overview.test.mjs`) and confirm zero errors
- [X] T044 Run `specs/2279-cost-push-pulumi/quickstart.md` validation scenarios end-to-end and update `Status` in `specs/2279-cost-push-pulumi/spec.md`. Done on `initial-30` `dev` on 2026-12-02: the dry-run steps of sections 2 and 3, then a live `cost push --stack dev` run by the owner. It wrote `finfocus:projected` 173.61 USD, `finfocus:mtd` 6.33 USD as of 2026-12-02, `finfocus:unpriced` 35, and a 12013-byte annotation. Update version 138 was unchanged, and the annotation read back with `?source=finfocus&version=1` (FR-025).

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: No dependencies — starts immediately
- **Foundational (Phase 2)**: Depends on Setup (`T001`, `T003`) — BLOCKS all user stories (`US1`, `US2`, `US3`)
- **User Story 1 (Phase 3, P1)**: Depends on Foundational (`T012`) — MVP deliverable
- **User Story 2 (Phase 4, P2)**: Depends on Foundational (`T012`) and US1 `cost_push.go` scaffold (`T015`)
- **User Story 3 (Phase 5, P3)**: Depends on Foundational (`T012`) and shared `buildDeployedPublication` (`T015`)
- **Web Parity (Phase 6)**: Depends on US3 (`T029`, `T031`, `T032`)
- **Polish (Phase 7)**: CLI docs (`T039`, `T040`) and skills (`T041`) can start once US1/US3 flags settle; final gates (`T042`–`T044`) run last

### User Story Dependencies

- **US1 (P1)**: Independent once Phase 2 completes
- **US2 (P2)**: Extends `internal/cli/cost_push.go` from US1 with full dry-run, validation, and error diagnostics; independently testable
- **US3 (P3)**: Shares `cli.buildDeployedPublication` and `pulumi.NewWriter` from Phase 2/US1; web server/UI work (`T027`, `T030`–`T032`) can proceed in parallel with CLI snapshot wiring (`T026`, `T028`, `T029`)

### Parallel Opportunities

- **Phase 1**: `T001` and `T002` in parallel
- **Phase 2**: `T004`, `T005`, `T006` in parallel; then `T007`, `T008`, `T010` in parallel
- **Phase 3 (US1)**: `T013` and `T014` in parallel before `T015`
- **Phase 4 (US2)**: `T020` and `T021` in parallel before `T022`
- **Phase 5 (US3)**: `T026` and `T027` in parallel; `T028`/`T029` (CLI) in parallel with `T030`/`T031` (`internal/webui`)
- **Phase 6**: `T035` and `T037` in parallel with `T034`/`T036`
- **Phase 7**: `T039`, `T040`, `T041` in parallel before `T042`–`T044`

---

## Parallel Example: Foundational & User Stories

```bash
# Phase 2 TDD tests in parallel:
Task: "T004 [P] Write TDD httptest unit tests in internal/pulumicloud/client_test.go"
Task: "T005 [P] Write TDD unit tests in internal/writers/publication_test.go"
Task: "T006 [P] Write package boundary test in internal/writers/boundary_test.go"

# User Story 1 TDD tests in parallel:
Task: "T013 [P] [US1] Write TDD CLI tests in internal/cli/cost_push_test.go"
Task: "T014 [P] [US1] Add MCP exclusion and output validation tests in internal/cli/mcp_test.go and internal/cli/output_validation_test.go"

# User Story 3 CLI + WebUI tests in parallel:
Task: "T026 [P] [US3] Write TDD tests in internal/cli/web_push_test.go"
Task: "T027 [P] [US3] Write TDD HTTP handler tests in internal/webui/handlers_push_test.go"
```

---

## Implementation Strategy

### MVP First (User Story 1 Only)

1. Complete Phase 1 (Setup: `T001`–`T003`)
2. Complete Phase 2 (Foundational: `T004`–`T012`)
3. Complete Phase 3 (User Story 1: `T013`–`T019`)
4. **STOP and VALIDATE**: Test `finfocus cost push` independently against `httptest` and `finfocus overview --state-only`

### Incremental Delivery

1. Setup + Foundational → core `version`, `pulumicloud.MetadataClient`, `internal/writers`, and `internal/writers/pulumi` ready
2. Add User Story 1 (`finfocus cost push` MVP) → validate independently
3. Add User Story 2 (`--dry-run`, pre-write safety gates, deterministic diagnostics) → validate independently
4. Add User Story 3 (`finfocus --web --allow-push`, Overview preview/confirm/status) → validate independently
5. Complete Phase 6 (Web Parity: parity test, contract verification, Playwright render check, `web-ui` UX issue)
6. Complete Phase 7 (CLI/user docs, bundled agent skills, coverage/lint/quickstart verification)
