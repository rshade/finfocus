# Tasks: Vendor Anomalies in Cost Anomalies

**Input**: Design documents from `specs/2283-vendor-anomalies/`
**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/

**Tests**: Mandatory (Constitution Principle II): each test task is written
and seen failing before its implementation task. Use testify only.
**Completeness**: No stubs, placeholders, or TODO comments (Principle VI).
**Documentation**: Docs change with the code (Principle IV).

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependency on an
  incomplete task)
- **[Story]**: The user story the task serves (US1-US4)

---

## Phase 1: Setup

**Purpose**: Pin today's output before anything changes, so FR-009 is tested
against real baseline bytes.

- [X] T001 Add golden tests for `RenderAnomaliesAsTable`, `RenderAnomaliesAsJSON`, and `RenderAnomaliesAsNDJSON` over a report with one drift row, one robust-median row (with `baselineWindow`), one robust-median row with a zero median, and an empty report, in internal/engine/anomalies_render_golden_test.go with files under internal/engine/testdata/anomalies/ (`UPDATE_GOLDEN=1` regenerates); generate them on the unchanged code and commit them as the baseline

---

## Phase 2: Foundational (anomaly detail survives every hop)

**Purpose**: The typed anomaly detail reaches the engine, the cache, the CLI
recommendation JSON, and the scorer. Every user story needs this.

- [X] T002 [P] Write failing tests in internal/proto/adapter_recommendation_anomaly_test.go: `convertRecommendationActionDetail` maps `pbc.Recommendation_Anomaly` with every field (timestamps to `*time.Time`, optional doubles keep presence including 0, a negative deviation, dimensions) and leaves the time pointers nil when the plugin sent none
- [X] T003 Add `AnomalyActionDetail` and `RecommendationActionDetail.Anomaly` in internal/proto/adapter.go and the `*pbc.Recommendation_Anomaly` case in `convertRecommendationActionDetail`
- [X] T004 [P] Write failing tests in internal/engine/recommendation_anomaly_detail_test.go: `convertProtoRecommendation` carries the anomaly arm to `engine.AnomalyActionDetail` and its JSON uses the camelCase names in data-model.md, with `dimensions` kept by `RedactJSON` (DataKeyed)
- [X] T005 Add `engine.AnomalyActionDetail` (dimensions as `DataKeyed[string]`) and `RecommendationActionDetail.Anomaly` in internal/engine/types.go, and the arm in `convertProtoActionDetail` in internal/engine/engine.go
- [X] T006 Write a failing test that a `/recs-v4` cache entry is not read and the key ends in `/recs-v5`, next to the existing cache-key tests in internal/engine/, then bump `recommendationsCacheFormat` to `/recs-v5` in internal/engine/engine.go and extend its history comment with why (anomaly detail now cached)
- [X] T007 [P] Write failing tests in internal/cli/cost_recommendations_json_test.go that `cost recommendations` JSON and NDJSON show `action_detail.anomaly` with the snake_case members from data-model.md, then add `anomalyActionJSON` and its mapping in internal/cli/cost_recommendations_json.go
- [X] T008 [P] Write failing tests in internal/scoring/convert_test.go: `toProto` sends the anomaly arm with dimension values scrubbed by `scrub.mapValues` under pseudonymized mode; and a test that `applyAllowlist` without `category` clears only the outbound message while the engine recommendation keeps `Category`. Then add the anomaly case to `setActionDetail` in internal/scoring/convert.go (no `applyAllowlist` change)

**Checkpoint**: `go test ./internal/proto/ ./internal/engine/ ./internal/scoring/ ./internal/cli/ -run 'Anomaly|Recommendations|Allowlist'` passes.

---

## Phase 3: User Story 1 - See a vendor anomaly on a stack resource (P1) MVP

**Goal**: A resource-scoped plugin anomaly appears in `cost anomalies`
(table, JSON, NDJSON) with method `vendor` and its source.

**Independent Test**: A fake recommendation client returns one anomaly for a
stack URN; the command lists it as a vendor row with the vendor's amounts,
window, and detail.

- [X] T009 [P] [US1] Write failing engine tests in internal/engine/anomalies_vendor_test.go for vendor rows: amounts and deviation, `percentDrift` omitted at a zero expected cost, blank currency becomes USD, ongoing window ends at `AsOf` with `vendor.ongoing`, non-ANOMALY categories ignored, `skippedNoDetail` and `skippedMissingCost` counts, a nil `vendor` input changes nothing, matching by URN and by a unique cloud id, and a vendor row on a deleting or pricing-failed row still listed
- [X] T010 [US1] Implement `AnomalyMethodVendor`, `VendorAnomalyDetail`, `VendorAnomalyStatus`, `VendorRecommendations`, `VendorRecommendationsFrom`, and the vendor-row mapping in a new internal/engine/anomalies_vendor.go, and add `Source`, `Scope`, `Vendor`, `AlsoFlagged` to `Anomaly` and `OutsideStack`, `Vendor` to `AnomalyReport` in internal/engine/anomalies.go (all `omitempty`)
- [X] T011 [US1] Change `SelectAnomalies(rows, series, vendor *VendorRecommendations)` in internal/engine/anomalies.go: keep the existing drift and robust-median behavior, add the vendor candidates per URN (locating URN-less ones with `LocateRecommendations` on a copy), and set `report.Vendor` only when a member is set; update the doc comment and every caller and test (internal/cli/cost_anomalies.go, internal/webui/handlers_anomalies.go, engine tests) to pass nil until wired
- [X] T012 [P] [US1] Write failing renderer tests in internal/engine/anomalies_render_test.go: the `METHOD` column appears only when a vendor row or `alsoFlagged` is listed, `vendor (<source>)` label, `n/a` drift for a zero expected cost, `ongoing` period wording, and the note lines; the T001 goldens stay byte-identical
- [X] T013 [US1] Implement the conditional method column and the vendor notes in internal/engine/anomalies_render.go
- [X] T014 [P] [US1] Write failing tests in internal/cli/anomaly_recommendations_test.go for `fetchAnomalyRecommendations`: it applies `--filter` to the descriptors, never calls the scorer, does not merge dismissed records, marks entries `Active`, and locates through the snapshot (nil snapshot locates nothing)
- [X] T015 [US1] Implement `fetchAnomalyRecommendations(ctx, eng, clients, store, resources, rows, snapshot)` in a new internal/cli/anomaly_recommendations.go using `collapseLiveReplacements`, the filtered rows' URNs (research R3 implementation note), `prepareRecommendationResources`, `Engine.GetRecommendationsForResources`, `annotateActiveStatus`, and `completeRecommendations` with `include=false`
- [X] T016 [P] [US1] Write failing command tests in internal/cli/cost_anomalies_vendor_test.go with an in-process fake recommendation client (anomaliesDeps seam): the vendor row in table, JSON, and NDJSON; a recommendations failure keeps core rows, prints one stderr warning, sets `vendor.unavailable`, and exits 0
- [X] T017 [US1] Wire `cost anomalies` in internal/cli/cost_anomalies.go: in `anomalyReport`, build descriptors from `result.Snapshot` (or `result.TerraformResources`), call `fetchAnomalyRecommendations` through a new `anomaliesDeps.recommendations` seam, build `engine.VendorRecommendationsFrom(result, err, time.Now())`, pass it to `SelectAnomalies`, and warn on stderr when unavailable; update the command's Long help for the `vendor` method, its units, and the precedence

**Checkpoint**: US1 works end to end from the CLI.

---

## Phase 4: User Story 2 - One row per resource, documented winner (P1)

**Goal**: robust-median, then vendor, then drift per URN; losing vendor
anomalies are kept in `alsoFlagged`.

**Independent Test**: The seven combinations of robust-median, vendor, and
drift on one URN each list the method the precedence names.

- [X] T018 [P] [US2] Write failing table tests in internal/engine/anomalies_vendor_precedence_test.go for all seven method combinations on one URN, two vendor anomalies on one URN (largest absolute deviation wins, ties by currency then recommendation id, the loser in `alsoFlagged`), and a robust-median winner carrying the vendor anomaly in `alsoFlagged`
- [X] T019 [US2] Implement the precedence and `alsoFlagged` ordering in internal/engine/anomalies.go and internal/engine/anomalies_vendor.go
- [X] T020 [US2] Add the `+vendor` marker for a row with `alsoFlagged` to the method column in internal/engine/anomalies_render.go, with a test in internal/engine/anomalies_render_test.go

**Checkpoint**: US1 and US2 pass; the T001 goldens are unchanged.

---

## Phase 5: User Story 3 - Vendor anomalies outside this stack (P2)

**Goal**: Dimension-scoped and unmatched resource-scoped anomalies are listed
apart and never change `considered`.

**Independent Test**: A dimension-scoped anomaly lands only in
`outsideStack`; `considered` is the same with and without it.

- [X] T021 [P] [US3] Write failing engine tests in internal/engine/anomalies_vendor_test.go: a dimension-only anomaly and an unmatched resource id go to `outsideStack` with `scope: outside-stack`, sorted by absolute deviation; `considered` unchanged; an anomaly whose URN the snapshot set but `--filter` removed from the rows is dropped
- [X] T022 [US3] Implement the outside group and the filtered-out drop in internal/engine/anomalies.go
- [X] T023 [P] [US3] Write failing renderer tests in internal/engine/anomalies_render_test.go: the "Vendor anomalies outside this stack" section (scope from resource id or sorted `key=value` dimensions, source, period, amounts), NDJSON emits outside items after the per-resource items, and an empty main list still prints its count line before the section
- [X] T024 [US3] Implement the outside section and the NDJSON order in internal/engine/anomalies_render.go
- [X] T025 [US3] Extend internal/cli/cost_anomalies_vendor_test.go with the quickstart's four-recommendation fake (resource-scoped, dimension-scoped, no detail, unmatched) and assert the JSON against contracts/cli-output.md

**Checkpoint**: The CLI meets every spec scenario.

---

## Phase 6: User Story 4 - Web Anomalies view shows the same rows (P2, Web Parity)

**Goal**: `GET /api/overview/anomalies` and `#/anomalies` show the CLI's rows,
group, and notes, without the scorer.

**Independent Test**: The handler body minus display fields equals the CLI
JSON for the same input; the view renders both tables from server text.

- [X] T026 [P] [US4] Write failing tests in internal/viewmodel/anomalies_display_test.go: `display.method` labels, `display.scope` for outside rows (sorted dimensions), `Dec 1 – ongoing` periods, `n/a` drift for a zero expected cost, and `AnomalyNotes` sentences for unavailable and the two skip counts
- [X] T027 [US4] Implement those display fields and `AnomalyNotes` in internal/viewmodel/anomalies_display.go
- [X] T028 [P] [US4] Write failing handler tests in internal/webui/handlers_anomalies_test.go: with a fake `SessionOptions.AnomalyRecommendations` the body has the vendor row, `outsideStack`, `vendor`, `notes`, and `showMethod`; removing `summary`, `notes`, `showMethod`, and `display` equals `engine.RenderAnomaliesAsJSON` for the same input; a callback error gives 200 with `vendor.unavailable`; with no vendor anomaly (nil callback, or a callback returning none) the body is byte-identical to today's
- [X] T029 [US4] Add `SessionOptions.AnomalyRecommendations` in internal/webui/session.go and use it in `handleAnomalies` in internal/webui/handlers_anomalies.go (calls `engine.VendorRecommendationsFrom` and `engine.SelectAnomalies`; transport only)
- [X] T030 [US4] Add `(*webData).anomalyRecommendations` in internal/cli/web_data.go calling `fetchAnomalyRecommendations` with `liveResources`, the handler's rows, and the snapshot (nil for Terraform input), and register it in internal/cli/web.go; test in internal/cli/web_data_test.go that the scorer seam is never called
- [X] T031 [P] [US4] Write failing frontend tests in internal/webui/frontendtest/anomalies.test.mjs: a method column only with `showMethod`, a second captioned table for `outsideStack` (absent when empty), notes on the status line, and every cell from server text
- [X] T032 [US4] Implement the method column, the outside table, and the notes in internal/webui/static/views/anomalies.js (run the frontend tests under `ulimit -v` and `timeout`)
- [X] T033 [US4] Update `GET /api/overview/anomalies` and the Anomalies view description in docs/src/content/docs/reference/web-ui.md (`vendor` method, `outsideStack`, `vendor`, `notes`, `showMethod`, new display fields; the endpoint now asks plugins for recommendations through the cache and still prices nothing)
- [X] T034 [US4] Render `#/anomalies` with Playwright from `../finfocus-demo` (unchanged empty state) and with a `page.route` stub of `/api/overview/anomalies` holding vendor, also-flagged, and outside rows; compare with the spec's Web UI Fit and stop the server and browser afterward
- [X] T035 [US4] After the PR opens, file one UX-only `web-ui` follow-up issue (layout, rendering, interaction, copy, accessibility of the vendor rows, the outside table, and the notes; no engine, API, redaction, or data-shape work): #2538

---

## Phase 7: Polish & Cross-Cutting Concerns

- [X] T036 [P] Document the `vendor` method, units, precedence, `alsoFlagged`, the outside group, the notes, and the failure behavior in docs/src/content/docs/commands/cost-anomalies.md and docs/src/content/docs/guides/mcp.md; run `make docs-cli` for the regenerated help page
- [X] T037 [P] Add a short rule to CLAUDE.md (Engine, Recommendations): vendor anomalies come only from `ANOMALY` recommendations with the typed detail, precedence robust-median then vendor then drift, the anomalies fetch never runs the scorer, and `/recs-v5` holds the anomaly detail
- [ ] T038 Run `make validate`, `make test`, `make lint` (golangci-lint by hand if the pnpm shim stops it), `go test -race ./internal/engine/ ./internal/cli/ ./internal/webui/`, and `make docs-lint`
- [X] T039 Compare real-binary `cost anomalies --pulumi-state` output on `../finfocus-demo` (read-only `stack export`) from `origin/main` and from the branch with `FINFOCUS_CACHE_ENABLED=false`, one at a time, and record the result for the PR body
- [X] T040 Mark the spec Status `Implemented` and reconcile the spec's claims table with the final behavior in specs/2283-vendor-anomalies/spec.md

---

## Dependencies & Execution Order

- Phase 1 (T001) first: it records the baseline the later phases must keep.
- Phase 2 blocks every story. T003 before T005 (engine reads the adapter
  type); T006, T007, and T008 need T005.
- US1 (Phase 3) needs Phase 2. T010 before T011; T015 before T017.
- US2 and US3 need T011 and can run in either order; both edit
  internal/engine/anomalies.go, so not in parallel with each other.
- US4 needs US1-US3 (the page shows everything the report holds).
- Polish last; T035 after the PR exists.

## Parallel Examples

- Phase 2: T002, T004, T007, and T008 tests in parallel (separate files).
- US1: T009, T012, T014, and T016 tests in parallel; then T010→T011,
  T013, T015→T017.
- US4: T026, T028, and T031 tests in parallel.

## Implementation Strategy

1. MVP: Phases 1-3 (vendor rows in the CLI).
2. Add US2 (precedence), then US3 (outside group); the T001 goldens must
   stay unchanged after each.
3. Add US4 (web parity), then polish and the real-stack comparison.
