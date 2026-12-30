# Tasks: Cost Blame — Deployment and Code Attribution for Cloud Spend Inflections

**Input**: Design documents from `specs/2763-cost-blame/`
**Prerequisites**: [plan.md](plan.md), [spec.md](spec.md), [research.md](research.md), [data-model.md](data-model.md), [contracts/](contracts/), [quickstart.md](quickstart.md)
**Issue**: [#2763](https://github.com/rshade/finfocus/issues/2763)

**Tests**: Mandatory and written before implementation (Constitution Principle II). Each test task must fail for the
expected reason before the matching implementation task starts. T054 and T065 are the exceptions: they verify finished
surfaces end to end, and the rules they check were written test-first in earlier tasks. Coverage is at least 80% overall, and at least 95% on
`internal/blame` and `cli.executeCostBlame`. Use testify only.

**Completeness**: No stubs, placeholders, or TODO comments (Constitution Principle VI).

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependency on an incomplete task)
- **[Story]**: US1, US2, or US3 from [spec.md](spec.md); setup, foundational, web parity, and polish tasks carry none

## Code facts the tasks rely on

These were checked against the code. Where an older design note differs, follow this list.

- Cost subcommands are mounted by `newCostCmd` in `internal/cli/root.go`.
- `internal/pulumicloud` must not depend on `internal/engine`, directly or through another package
  (`internal/cloudhistory/boundary_test.go`). It downloads exports; `internal/cli` compares them.
- `proto.DeclaredRegion` reads a provider-level AWS region from `__providerRegion`, which only `internal/stackload`
  sets. A raw export does not carry it.
- Cached Pulumi Cloud update lists (`history.CloudUpdate`) hold no git metadata or resource changes, and
  `loadUpdateList` reuses the cached list on a 304, so entries from before this feature need one refetch.
- `cloudhistory.Import` returns early when the history store is missing or disabled, and `importActualCloudHistory`
  reads the global config and the command's stack flag. A web session needs its own stack and `mergedCfg`.
- `collect-daily` stores days through yesterday, so a stored bill can be partial. `WrittenAt` tells.
- `cost anomalies` can flag yesterday, which blame does not score for billed data.
- Resource rows and group rows in the Cost view both have `canDetail: true`.
- `internal/cli/testdata/mcp/tools.golden` and the tool table in `docs/src/content/docs/guides/mcp.md` are compared by
  `TestMCPGuideListsEveryTool`, so they change together.
- The default load span starts 16 days before today's UTC midnight. A provider that keeps 14 days leaves exactly 5
  baseline days for the first reported day, the minimum. One missing day leaves that day unscored.

## Settled decisions

- A date-only `--to` includes that whole UTC day, so `--from X --to X` is one day. An RFC3339 bound is an instant.
  Only whole UTC days inside the window are scored.
- `cost.history.pulumi_cloud.enabled: true` fails when Pulumi Cloud cannot be read, as `cost actual` does (exit 2 for a
  configuration cause, else 1; `502` on the web). `auto` continues with an availability note. A missing or disabled
  local history store is not a failure in either mode, because blame can list updates without it.
- One rule selects updates from both sources: kinds `update` and `destroy`. Only succeeded updates can be a cause. A
  failed one in the window can have changed resources in part, so it is listed in `candidateUpdates` for any
  classification. The reason is `unverified_update_in_window` only when no succeeded update explains the change. An update that is still running is not used.
- `Query.To` is inclusive and ends at `23:59:59Z` for a date-only value and for the default. `Query.ToExplicit` keeps
  whether the user gave it, because estimated-only series run past the default.
- A failed actual-cost call is never a silent gap. Some resources failing is exit 0 with a count and a note. Every live
  call failing with no usable stored day is exit 1, or `502` on the web. A plugin that returns no daily data is exit 0
  with `dailySource: "unavailable"`.
- Both surfaces filter through `matchesOverviewFilters`. A resource that left the stack has no status, so a `status`
  filter never matches it (`matchesFiltersWithoutStatus`).

---

## Phase 1: Setup

**Purpose**: Branch, checked design documents, and package skeleton

- [X] T001 Create branch `2763-cost-blame` from `main` (the spec folder is untracked, so a separate worktree needs it copied in first) and confirm `.specify/scripts/bash/check-prerequisites.sh --json` resolves `specs/2763-cost-blame/` without the `SPECIFY_FEATURE` override
- [X] T002 [P] Confirm the design documents in `specs/2763-cost-blame/` still match the code facts and settled decisions above before coding, and correct any later drift in the same change that causes it
- [X] T003 [P] Create `internal/blame/doc.go` (package godoc) and `internal/blame/README.md` (purpose, one-way import rule `blame ← viewmodel ← cli/webui`, usage example)

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: Shared input parsing, domain types, and deployment metadata used by every story

**⚠️ CRITICAL**: No user story work can begin until this phase is complete

### Tests for the foundation (write first)

- [X] T004 [P] Write `internal/queryinput/queryinput_test.go`: `YYYY-MM-DD` and RFC3339 dates, future and too-old dates, date-only end expansion to the end of that UTC day, and the filter key and value errors `cost anomalies` reports today
- [X] T005 [P] Write table tests for `blame.ParseQuery` in `internal/blame/types_test.go`: defaults (`SettledCutoff(now) - 7d` through one second before `SettledCutoff(now)`, `increase`, `48h`, `1.00`), `YYYY-MM-DD` and RFC3339 dates, `--from X --to X` as one whole day, `ToExplicit` set only when `to` is given, and rejection of a malformed date, `to` not after `from`, an unknown direction, a window `<= 0` or `> 720h`, a negative or non-finite `minDelta`, a URN over 1024 bytes, and an invalid filter
- [X] T006 [P] Write an import-boundary test in `internal/blame/boundary_test.go` that fails if `internal/blame` imports `internal/viewmodel`, `internal/cli`, `internal/webui`, `internal/pulumicloud`, or `internal/cloudhistory`
- [X] T007 [P] Extend `internal/history/cost_plan_test.go`: `ParseStackHistory` reads `git.head`, `git.headName`, and `ci.pr.number` from `environment` and the completion time from `endTime`, leaves the fields empty when absent, trims and caps values, strips control characters, and drops Pulumi secret envelopes
- [X] T008 [P] Extend `internal/pulumicloud/client_test.go`: `ListUpdates` decodes the same three keys and `resourceChanges` from both the flat and the `info` update shapes, applies the same sanitizing, and accepts records without them
- [X] T009 [P] Extend `internal/cloudhistory/cache_test.go`: the new metadata survives a cache round trip; a cached list from before this feature is refetched once without its ETag and inside its freshness hour; a current list still honors the hour and the 304

### Implementation for the foundation

- [X] T010 Create leaf package `internal/queryinput` (`queryinput.go`, `README.md`) by moving the date rule out of `ParseTime` in `internal/cli/cost_actual.go` and the filter-syntax rule out of `validateAndApplyOverviewFilters` in `internal/cli/overview.go`; both callers delegate to it with unchanged messages and behavior, and the existing `internal/cli` tests pass (T004 passes)
- [X] T011 Implement in `internal/blame/types.go` every type in [data-model.md](data-model.md) with its exact JSON keys (`Direction`, `Classification`, `Query`, `Report`, `AvailabilityStatus`, `SpendInflection`, `AttributionCause`, `DeploymentEvent`, `PricingTransition`, `IndirectDriver`, `DeclarationSite`, and the `*Display` structs), `ParseQuery` (using `internal/queryinput`, never a second parser), and the `Input` struct for `Analyze` (query, now, stack, daily points, target resources, deployment events with per-resource changes, `engine.DependencyGraph`, per-URN cost evidence, locations, availability) (T005 and T006 pass; depends on T010). Fields validated by `ParseQuery` per data-model.md: `Query.From`, `Query.To`, `Query.ToExplicit`, `Query.Direction`, `Query.URN`, `Query.Filter`, `Query.CorrelationWindow`, `Query.MinDelta`
- [X] T012 [P] Add optional `End`, `Commit`, `Branch`, and `PullRequest` to `StackUpdate` in `internal/history/cost_types.go`, and one exported sanitizer plus the `endTime` and `environment` extraction to `ParseStackHistory` in `internal/history/cost_plan.go`. Fields per data-model.md: `DeploymentEvent.Commit`, `DeploymentEvent.Branch`, `DeploymentEvent.PullRequest`, `DeploymentEvent.Timestamp`
- [X] T013 Add `Commit`, `Branch`, `PullRequest`, and `ResourceChanges` to `UpdateRecord` and `wireUpdateInfo` in `internal/pulumicloud/client.go`, reusing the sanitizer from T012 instead of adding a second rule (depends on T012)
- [X] T014 Add the same fields as `omitempty` to `CloudUpdate` and a metadata version to `UpdateListRecord` in `internal/history/cloud_cache.go`; in `internal/cloudhistory/import.go` copy the fields in `loadUpdateList` and refetch without an ETag when the cached metadata version is older (depends on T013). Name the git fields and change counts in the Pulumi Cloud import cache entry of `CONTEXT.md` in the same change

**Checkpoint**: Tests pass for `internal/queryinput`, `internal/blame`, `internal/history`, `internal/pulumicloud`,
`internal/cloudhistory`, and `internal/cli`

---

## Phase 3: User Story 1 — Direct Deployment and Source Attribution (Priority: P1) 🎯 MVP

**Goal**: `finfocus cost blame` reports each settled spend inflection with the deployment that directly changed the
resource, its pricing transition or changed input names, and its `file:line:column`.

**Independent Test**: Run `finfocus cost blame` in table and JSON form on a fixture with a multi-day `billed` series
that steps up after a recorded resize. The output names the inflection date, daily and monthly deltas, update number,
commit and pull request, `sku` transition or changed input name, and declaration location.

A Go package's tests compile together, so each increment below writes its tests and then the code that makes that
package pass. Do not write a later increment's tests in the same package early.

### Increment A: scoring and correlation (`internal/blame`)

- [X] T015 [P] [US1] Write inflection tests in `internal/blame/inflection_test.go`: median/MAD scoring at the 3.5 threshold, flat series (`MAD == 0`, 5% rule), `minDelta` edges, direction filtering, gaps never read as `$0`, exactly 5 prior points scored and 4 not scored, and a baseline capped at 14 points
- [X] T016 [P] [US1] Write provenance, cutoff, and lifecycle tests in `internal/blame/provenance_test.go`: billed resources drop estimated and unknown points, unknown and all-estimated series are scored alone, billed and unknown clamp at `SettledCutoff` with a note while estimated runs through the last complete UTC day even when `--to` is omitted, a window wholly past the cutoff gives an empty report with a note, and `$0 → +X` or `+X → $0` fires only with create, replace, or delete proof or `pulumi:created` inside the window
- [X] T017 [P] [US1] Write plateau tests in `internal/blame/plateau_test.go`: one inflection at onset, silent plateau days, a second jump of at least 10% and `minDelta` during the 1-to-4 day warm-up firing again, and the rolling rule resuming on post-onset points at 5
- [X] T018 [US1] Implement provenance isolation, cutoff clamping, rolling scoring, lifecycle proof, and plateau handling in `internal/blame/inflection.go` per research R2 (T015–T017 pass). Fields per data-model.md: `AttributionCause.Provenance`, `AttributionCause.BaselineDaily`, `AttributionCause.ObservedDaily`, `AttributionCause.BaselineWindow`
- [X] T019 [US1] Write correlation tests in `internal/blame/correlate_test.go`: the open lower and closed upper bound of `(dayEnd - window, dayEnd]`, completion time preferred over start time, most recent update as `primaryUpdate` with earlier ones in `candidateUpdates`, each direct trigger (SKU, region, type, cloud ID replacement, monthly cost, changed inputs, create, delete), a deleted resource matched by historical identity, a failed update only ever a candidate and carrying `result: "failed"`, listed beside a succeeded `primaryUpdate` as well as on an unattributed cause, and all three `unattributedReason` values
- [X] T020 [US1] Implement window matching, direct classification, transitions, candidate updates, and unattributed reasons in `internal/blame/correlate.go` per research R4 (T019 passes). Fields per data-model.md: `AttributionCause.Classification`, `AttributionCause.Operation`, `AttributionCause.UnattributedReason`, `DeploymentEvent.Result`, `PricingTransition.Field`, `AttributionCause.PrimaryUpdate`, `AttributionCause.CandidateUpdates`, `AttributionCause.Transitions`, `AttributionCause.ChangedInputs`
- [X] T021 [US1] Write report tests in `internal/blame/analyze_test.go`: ordering of inflections and causes, `sharePercent` on same-polarity deltas and `nil` when mixed signs net to 0, `percentChange` `nil` on a zero baseline, `considered` after `--urn` and `--filter`, non-nil empty `inflections`, `window` extended past the settled end only when `to` was omitted and an estimated-only resource was scored, and `sharedCount` with sorted `sharedUrns` for a shared `(file, line)`
- [X] T022 [US1] Implement `blame.Analyze` in `internal/blame/analyze.go`: call T018 and T020, group causes by UTC day, compute shares and monthly deltas with `engine.HoursPerMonth / 24`, attach declaration sites, and order the report (T021 passes; depends on T018, T020). Fields per data-model.md: `Report.Window`, `Report.Inflections`, `SpendInflection.Date`, `AttributionCause.PercentChange`, `AttributionCause.SharePercent`, `DeclarationSite.File`, `DeclarationSite.Line`, `DeclarationSite.Column`, `DeclarationSite.SharedCount`, `DeclarationSite.SharedURNs`, `Report.Currency`, `SpendInflection.DailyDelta`, `SpendInflection.MonthlyDelta`, `SpendInflection.Causes`, `AttributionCause.DailyDelta`, `AttributionCause.MonthlyDelta`, `AttributionCause.Location`

### Increment B: versioned export (`internal/pulumicloud`)

- [X] T023 [P] [US1] Extend `internal/pulumicloud/client_test.go` for a versioned export reader: the deployment is returned undecoded, the size limit holds, errors map to the existing sentinels, and no response body text appears in an error
- [X] T024 [US1] Add `ExportVersion(ctx, stack, version)` to `Client` in `internal/pulumicloud/client.go`, sharing the bounded download with `ExportIdentities`, and add the method to `fakeClient` in `internal/cloudhistory/import_test.go` (T023 and the package boundary test pass)

### Increment C: display (`internal/viewmodel`)

- [X] T025 [P] [US1] Write `internal/viewmodel/blame_display_test.go`: every `display` string in [contracts/cli-output.md](contracts/cli-output.md) (`+$43.10/day`, `+$1,310.96/mo`, `+299.0%`, `68.0%`, update label with commit and pull request present or absent), every field of the display structs in [data-model.md](data-model.md), a failed candidate, `unknown` for an empty provenance, the `estimated` marker, the empty-result line, `Note:` lines, the unattributed, changed-input, and candidate-update samples, and a golden file for the human tree in `internal/viewmodel/testdata/blame_table.golden`
- [X] T026 [US1] Implement `PopulateBlameDisplay` in `internal/viewmodel/blame_display.go` with the existing `FormatMoney` helpers, and `RenderBlameTable` in `internal/viewmodel/blame_render.go` (T025 passes)

### Increment D: data sourcing and command (`internal/cli`, in order)

- [X] T027 [US1] Write tests in `internal/cli/cloud_history_test.go` for listing Cloud updates with an explicit stack and config: `false` makes no request, `auto` turns a failure into an availability note, `true` returns `cloudhistory.RequiredError`, and a missing or disabled history store still lists updates in both modes; `cost actual` keeps its current behavior
- [X] T028 [US1] Add an update-list reader to `internal/cloudhistory/import.go` that shares `loadUpdateList` when a cache exists and calls the client directly when it does not, and split `cloudHistoryRequest` and `importActualCloudHistory` in `internal/cli/cloud_history.go` so a caller can pass the context, config, stack, and ESC source; keep `cost actual` behavior unchanged (T027 passes)
- [X] T029 [US1] Write `internal/cli/cost_blame_changes_test.go`: created, updated, replaced, and deleted resources; version 1 with no predecessor; components and `pulumi:*` skipped; a provider-level AWS region change; changed top-level input names sorted; an output-only change ignored; credential names, `__` keys, and inputs holding a secret envelope dropped; and no input value other than SKU and region in the result
- [X] T030 [US1] Implement the export comparison in `internal/cli/cost_blame_changes.go`: load both versions with `stackload.LoadState(Source{StateData})`, read SKU and region from `DeployedDescriptors()` through `proto.DeclaredSKU` and `proto.DeclaredRegion`, diff `Inputs` from `RawState`, apply the shared redaction rules, and keep nothing on disk (T029 passes). Fields per data-model.md: `ResourceChangeSummary.Operation`, `ResourceChangeSummary.ChangedInputs`, `ResourceChangeSummary.URN`, `ResourceChangeSummary.BeforeCloudID`, `ResourceChangeSummary.AfterCloudID`, `ResourceChangeSummary.BeforeSKU`, `ResourceChangeSummary.AfterSKU`, `ResourceChangeSummary.BeforeRegion`, `ResourceChangeSummary.AfterRegion`
- [X] T031 [US1] Write `internal/cli/cost_blame_daily_test.go`: load span for default, explicit `--from`, and explicit `--to`; stored points preferred; a stored billed or unknown day written before it settled fetched again, and left as a gap with a note when no live value exists; estimated-only series loaded through the last complete day; an aggregate-only plugin reported as `unavailable`; some failed calls counted in `failedResources` with a note that holds no plugin error text; a resource one plugin failed and another priced not counted; every call failing with no usable stored day returned as an error; and no write to the daily database
- [X] T032 [US1] Implement daily sourcing in `internal/cli/cost_blame_daily.go`. Load from 7 days before the first reported day through the end of `--to`, or through the last complete UTC day when `Query.ToExplicit` is false; the scorer applies the settled cutoff by provenance. Trust a stored billed or unknown point only when its day is before `engine.SettledCutoff(WrittenAt)`, checked before `SeriesByResource` folds points, which needs a raw reader, `readDailyPoints`, split from `readDailySeries`. Query the remaining days through `GetActualCostWithOptionsAndErrors` with the options `collect-daily` uses (`RetainDailyObservations`, `ExactWindow`), stamp provenance, merge in memory, and set `dailySource` (T031 passes). Fields per data-model.md: `AvailabilityStatus.DailySource`, `AvailabilityStatus.SettledThrough`, `AvailabilityStatus.FailedResources`
- [X] T033 [US1] Write `internal/cli/cost_blame_history_test.go`: the update-selection rule for both sources; the most recent page only, stopping once a page is older than the window; checkpoints compared only when no selected update is missing between them; duplicate versions from two sources merged; an input that names another stack skipping local and Cloud history with a note; the hint to collect or enable history when none is available; and subprocess error text at debug only
- [X] T034 [US1] Implement local deployment sourcing in `internal/cli/cost_blame_history.go`: cost checkpoints, resource identity history, and `pulumi stack history --json` with paging that stops at the window start, guarded by `inputStackMismatch` (the local cases of T033 pass). Fields per data-model.md: `DeploymentEvent.Version`, `DeploymentEvent.Kind`, `DeploymentEvent.Result`, `DeploymentEvent.Source`
- [X] T035 [US1] Add Cloud sourcing to `internal/cli/cost_blame_history.go`: list updates through the reader from T028, merge them with local updates by version, and compare exports (T030) only for `(v-1, v)` pairs inside an active correlation window, with bounded concurrency (T033 passes; depends on T030, T028, T034). Fields per data-model.md: `AvailabilityStatus.DeploymentHistory`, `DeploymentEvent.Timestamp`
- [X] T036 [US1] Write command tests in `internal/cli/cost_blame_test.go`: table, JSON, and NDJSON (zero lines when empty), exit 2 for every row of the validation table before any plugin or network call, `--urn` and `--filter` scoping, `--format json` through `ax.Execute`, exit 0 with unavailable deployment history, exit 0 when some actual-cost calls fail and exit 1 when all do with nothing stored, exit 2 or 1 when `enabled: true` cannot read Pulumi Cloud, and NDJSON notes on stderr; add `cost blame` to `outputFormatCases` in `internal/cli/output_validation_test.go`
- [X] T037 [US1] Implement `NewCostBlameCmd` and `executeCostBlame` in `internal/cli/cost_blame.go`. `executeCostBlame(ctx, query, deps)` takes a `costBlameDeps` struct (engine, clients, shared cache and history stores, snapshot or input resources, rows with projected prices, merged config, stack, ESC source, project directory, clock, and the daily and history readers) and opens nothing itself. The command fills it from the overview pipeline, as `cost anomalies` does; the web fills it from its session. Add the flags in [contracts/cli-output.md](contracts/cli-output.md) without redeclaring `--format`, validate through `toValidationError` before the pipeline starts, filter targets with `matchesOverviewFilters` (split the body of `filterResources` in `internal/cli/web_filter.go` so both surfaces pass their own filters and statuses, never `ApplyFilters`) while keeping the full graph, take locations from the snapshot, and call `ax.DeclareCapability` with `ax.CapabilityReadOnly` (depends on T022, T026, T032, T035)
- [X] T038 [US1] Mount `NewCostBlameCmd()` in `newCostCmd` in `internal/cli/root.go`; run `make docs-cli` and link the page in `docs/src/content/docs/reference/cli-commands.md`; regenerate `internal/cli/testdata/mcp/tools.golden` with `UPDATE_GOLDEN=1` and add the tool row to `docs/src/content/docs/guides/mcp.md` in the same change (T036, `TestOverviewLinksEveryPage`, and `TestMCPGuideListsEveryTool` pass)

**Checkpoint**: `finfocus cost blame` works from the CLI with direct and unattributed causes, and `make test` is green.
This is the MVP.

---

## Phase 4: User Story 2 — Indirect Attribution Through the Dependency Graph (Priority: P2)

**Goal**: A resource that spiked without its own change is linked to changed resources within 6 hops and labeled a
structural candidate, with the shortest valid path.

**Independent Test**: On a private-subnet NAT gateway fixture where four services were added before the spike, the
gateway is `indirect`, the 5-hop path prints, the services' declaration is shown, and no public-subnet workload in the
same VPC is linked.

### Tests for User Story 2 (write first) ⚠️

- [X] T039 [P] [US2] Add sanitized state fixtures in `internal/blame/testdata/`: `nat_private_subnet.json` (four services, `routeTableAssociation`, `routeTable`, `route`, NAT gateway, and unrelated public-subnet workloads in one VPC), `alb_target_group.json` (`targetGroupAttachment` and `listener` path), `bucket_object.json` (an object that depends on its bucket, 1 hop), and `shared_group.json` (billable leaf workloads sharing one security group); take dependency fields from real `pulumi preview --json` or read-only `stack export` output, never from a new deployment, and record the origin in `internal/blame/testdata/README.md`
- [X] T040 [US2] Write traversal tests in `internal/blame/graph_test.go` over those fixtures: the 5-hop NAT, 4-hop load balancer, and 1-hop bucket paths; 6 hops accepted and 7 rejected; shortest path with a stable tie-break; `pulumi:*` nodes excluded; no reversal at a shared parent, a billable leaf, or a node with fewer than two dependencies; a cyclic graph terminating; and zero links to negative controls (depends on T039)
- [X] T041 [P] [US2] Add connector evidence tests in `internal/blame/connector_test.go`: `$0` actual and projected, `NonBillable`, and plugin-declined types qualify, while a resource whose pricing call failed does not, because a failure is no evidence of zero cost
- [X] T042 [P] [US2] Add indirect cases to `internal/viewmodel/blame_indirect_test.go`: the `Indirect candidate` label, driver count, breadcrumb arrows (`→`, `←`) from logical names, and shared-location text
- [X] T043 [P] [US2] Add `internal/cli/cost_blame_indirect_test.go`: direct and indirect causes under one inflection with shares, and `--filter` or `--urn` on the gateway still finding drivers outside the filter (FR-008)

### Implementation for User Story 2

- [X] T044 [US2] Implement the bounded search in `internal/blame/graph.go` per research R5: forward paths with connector bridges counting 2 hops, reverse-only paths, dependents index, and connector eligibility (T040 and T041 pass). Fields per data-model.md: `IndirectDriver.Hops`, `IndirectDriver.ConnectorURNs`, `IndirectDriver.Path`
- [X] T045 [US2] Add indirect cases to `internal/blame/analyze_test.go`: an unchanged resource with a changed neighbor is `indirect`, a direct change wins over a neighbor, a neighbor changed only by a failed update is not a driver, the `unattributed` fallback applies when no path exists, and `indirectDrivers` carries update, transitions, changed input names, connectors, path, and location (depends on T044)
- [X] T046 [US2] Classify unchanged resources as `indirect` in `internal/blame/analyze.go` before the unattributed fallback, filling `indirectDrivers` with update, transitions, changed input names, connectors, path, and location (T045 passes). Fields per data-model.md: `AttributionCause.Classification`, `AttributionCause.UnattributedReason`, `IndirectDriver.Operation`, `IndirectDriver.Path`, `AttributionCause.IndirectDrivers`, `IndirectDriver.ChangedInputs`
- [X] T047 [US2] Supply per-URN cost evidence from actual and projected pricing in `internal/cli/cost_blame_evidence.go` and pass it with `Snapshot.Graph()` from `executeCostBlame` in `internal/cli/cost_blame.go`, separating declined types from failed pricing calls (T043 passes; depends on T046). Field per data-model.md: `AvailabilityStatus.DependencyGraph`
- [X] T048 [US2] Render indirect drivers and breadcrumbs in `internal/viewmodel/blame_display.go` and `internal/viewmodel/blame_render.go`, and update `internal/viewmodel/testdata/blame_table.golden` (T042 passes)

**Checkpoint**: Direct, indirect, and unattributed causes all appear in the CLI

---

## Phase 5: User Story 3 — Browser Dashboard and AI Agents (Priority: P2)

**Goal**: The dashboard and MCP return the same attribution as the CLI.

**Independent Test**: `GET /api/cost/blame` equals `finfocus cost blame --output json` under the same filter and
`cost.history.pulumi_cloud.enabled` value. Both dialogs restore focus on close. The MCP tool succeeds with every local
store deleted.

### Tests for User Story 3 (write first) ⚠️

- [X] T049 [P] [US3] Write `internal/webui/handlers_blame_test.go`: `200`, `400 invalid_query` for each bad parameter, `503 not_ready`, `502 blame_unavailable` (including `enabled: true` with Pulumi Cloud unreadable, every actual-cost call failing, and the query deadline) without internal error text, repeated `filter`, unavailable deployment history as `200` with notes, and redaction of credential names and secret envelopes
- [X] T050 [P] [US3] Write `internal/cli/web_blame_test.go`: payload equality with CLI JSON for the same inputs (SC-003), equal `considered` for exact-type, provider, and `status` filters with a resource that left the stack, startup `--filter` combined with the query filter, `mergedCfg` controlling Cloud history, a Terraform and a parser session returning `200` with notes and no graph, and two sessions of a `--stack` list each reading their own stack
- [X] T051 [P] [US3] Write `internal/webui/frontendtest/blame.test.mjs`: request URL through `withBase`, server `display` strings shown unchanged, hostile text rendered as text, empty and notes states, `from` and `to` taken from the anomaly row with `minDelta=0`, both left out when the row's `period` is the zero time, a note for an unsettled day, no blame request for a Cost row grouped by type or provider, a stale response ignored after close or reopen, focus restored after `Escape` and `Close details` and after a re-render, no trigger on `outsideStack` rows, and `Escape` closing an open anomaly tooltip without breaking the dialog; compare DOM nodes with `assert.ok(a === b)` only

### Implementation for User Story 3

- [X] T052 [US3] Add `CostBlame` to `SessionOptions` in `internal/webui/session.go`, implement `BlamePage` and `handleCostBlame` in `internal/webui/handlers_blame.go` (`blame.ParseQuery`, `beginQuery`, the callback, `WriteJSON`; no engine logic), and register `GET /api/cost/blame` in `registerCost` in `internal/webui/handlers_cost.go` (T049 passes)
- [X] T053 [US3] Implement `(*webData).costBlame` in `internal/cli/web_blame.go` with the session's gate, snapshot, engine, shared stores, `mergedCfg`, stack, ESC source, and startup filter, calling `executeCostBlame`; when `hasInput` is set, use the input resources with no graph or Pulumi history and say so in `availability.notes`; never open the shared cache or `history.db` a second time; wire it in `internal/cli/web.go` (T050 passes; depends on T052)
- [X] T054 [US3] Verification test for the tool mounted in T038: write `internal/cli/mcp_blame_test.go`: `finfocus-cost-blame` is listed with the parameters in [quickstart.md](quickstart.md) section 4, carries `readOnlyHint`, returns the CLI JSON, and succeeds on an empty `FINFOCUS_HOME` that holds only a throwaway plugin returning daily buckets, with `dailySource: "live_plugin"` (SC-004). The call needs a built binary and plugin, so it is in `test/integration/mcp_blame_test.go`
- [X] T055 [P] [US3] Implement `appendResourceBlame` in `internal/webui/static/blame.js` (captioned `.detail-table`, status text, notes, `textContent` only, wrapping through `text-breaks.js`, no arithmetic) and add its link target to `internal/webui/frontendtest/view_linker.mjs`
- [X] T056 [US3] Append the Cost blame section after `appendResourceHistory` for ungrouped and resource-grouped rows only (`context.groupBy`), in `showDetail` in `internal/webui/static/views/cost.js` (depends on T055)
- [X] T057 [US3] Add the `.detail-button` resource cell and modal detail dialog to `internal/webui/static/views/anomalies.js` with `from` and `to` as the UTC dates of the row's `period` (left out when it is the zero time) and `minDelta=0`, per [contracts/http-api.md](contracts/http-api.md), abort the request in `unmount`, and leave `outsideStack` rows as plain text; move the harness in `internal/webui/frontendtest/anomalies.test.mjs` from its `el`-only stub to `linkView` and update its resource-cell assertions (T051 and the existing anomalies, history, and `us2` suites pass; depends on T055, T056)

**Checkpoint**: CLI, web, and MCP return the same report

---

## Phase 6: Web Parity (Constitution Principle VII)

**Purpose**: The handler is T052 and T053. This phase proves the fit and closes the parity duties.

- [X] T058 Reconcile `specs/2763-cost-blame/contracts/http-api.md` with the final code: every Go method named there exists, and every status code and parameter matches `internal/webui/handlers_blame.go`
- [X] T059 Render `#/cost` and `#/anomalies` with Playwright on `../finfocus-demo` stack `dev` (read-only, one server at a time), check the dialogs, wrapping at a narrow width, focus return, and clean omission of `location`, then record the result in the Web UI Fit section of `specs/2763-cost-blame/spec.md`
- [X] T060 Render the compiled-runtime case on `testdata/sourcepos/nodejs` with the program deployed to a local file backend in a temporary home, because `--pulumi-state` alone resolves no locations. Seed at least 14 varied earlier days (non-zero median absolute deviation) with the spike on the last stored day, that day before `SettledCutoff`, and `WrittenAt` after it settled; seed update history; and use a throwaway actual-cost plugin so its `pulumi-nodejs:dynamic` resources appear in the Cost view. Check that `file:line` matches in the API, both dialogs, and CLI JSON, and record the result in `specs/2763-cost-blame/spec.md`
- [X] T061 [P] Document `GET /api/cost/blame` and both detail dialogs in `docs/src/content/docs/reference/web-ui.md`
- [X] T062 File one UX-only `web-ui` follow-up issue with the scope in the Web UI Fit section of `specs/2763-cost-blame/spec.md` (chart click trigger, visual polish, copy, accessibility) and link it there; no engine, API, redaction, or data-shape work

---

## Phase 7: Polish & Cross-Cutting Concerns

- [X] T063 [P] Add a command page at `docs/src/content/docs/commands/cost-blame.md` beside `cost-anomalies.md` (what it answers, reading direct, indirect candidate, and unattributed causes, settled days, Cloud history setting, and that a plugin that fails to price routing resources can hide a NAT path) and add it to the site navigation if `docs/astro.config.mjs` lists pages by hand
- [X] T064 [P] Describe the `finfocus-cost-blame` agent workflow (the tool row exists from US1) in `docs/src/content/docs/guides/mcp.md`
- [X] T065 [P] Verification test for the redaction rules tested first in T007, T008, T029, and T049: add a security test in `internal/cli/cost_blame_security_test.go` that seeds secrets, credential-named inputs, a passphrase in subprocess stderr, and an escaping symlink, then finds none of them in table, JSON, NDJSON, web, or MCP output, in logs above debug, or in any store on disk (SC-005)
- [X] T066 [P] Add `BenchmarkAnalyze200Resources` in `internal/blame/analyze_bench_test.go`, and `BenchmarkCostBlame200Resources` with in-process plugins in `internal/cli/cost_blame_bench_test.go`; record one run against the 5-second goal (SC-001) in `specs/2763-cost-blame/quickstart.md` instead of asserting wall-clock time in the unit suite
- [X] T067 [P] Record the non-obvious rules in `CLAUDE.md`: provenance isolation, lifecycle proof, connector eligibility, transient export diffs compared in `internal/cli`, stored days trusted only once settled, the Cloud metadata cache version, and the one shared `executeCostBlame`
- [X] T068 Compare one inflection on `../finfocus-demo` with AWS Cost Explorer's own daily figures for the same resource (read-only) and record the result in `specs/2763-cost-blame/quickstart.md`; if the stack has no inflection, rerun with `--min-delta 0 --direction all` and compare the daily amounts
- [X] T069 Run every step of `specs/2763-cost-blame/quickstart.md` and correct any command or expected result that differs
- [X] T070 Run `go test -race -shuffle=on -count=3` on the changed packages, check coverage (at least 80% overall, 95% on `internal/blame` and `executeCostBlame`), and run `internal/webui/frontendtest/blame.test.mjs` under the memory cap in `specs/2763-cost-blame/quickstart.md`
- [X] T071 Run `make docs-cli`, `make validate`, `make test`, `make test-race`, `make test-integration`, `make lint`, `make docs-lint`, and `make docs-vale-branch` from the repository `Makefile`, and fix every failure
- [X] T072 File the VS Code follow-up issue for `packages/vscode-finfocus` (hover and gutter UI, blocked on the first published core release with `cost blame`) and link it from `specs/2763-cost-blame/spec.md`

---

## Dependencies & Execution Order

### Phase dependencies

```text
Setup (T001–T003)
  └─ Foundational (T004–T014)
       └─ US1 (T015–T038)  MVP
            ├─ US2 (T039–T048)
            └─ US3 (T049–T057)
                 └─ Web Parity (T058–T062)
                      └─ Polish (T063–T072)
```

- **US1** depends only on the foundation. Increments A, B, and C can run side by side. D needs all three.
- **US2** extends `Analyze`, the renderer, and `executeCostBlame` from US1, so it starts after the MVP.
- **US3** needs `executeCostBlame` from US1. It can ship before US2, since it passes the report through unchanged.
- **Web Parity** render checks should run after US2 so the indirect path is on screen.

### Shared files

These files are edited by more than one task, so those tasks run in order:

| File | Tasks |
| --- | --- |
| `internal/pulumicloud/client.go`, `client_test.go` | T008, T013, T023, T024 |
| `internal/cloudhistory/import.go` | T014, T028 |
| `internal/blame/analyze.go`, `analyze_test.go` | T021, T022, T045, T046 |
| `internal/cli/cost_blame_history.go` | T034, T035 |
| `internal/cli/cost_blame.go` | T037, T047 |
| `internal/viewmodel/blame_display.go`, `blame_render.go` | T026, T048 |
| `docs/src/content/docs/guides/mcp.md` | T038, T064 |

---

## Parallel Examples

```text
Foundation   T004, T005, T006, T007, T008, T009     separate test files
US1          Increments A, B, and C                separate packages
US2          T039, T041, T042, T043                fixtures and three test files
US3          T049, T050, T051                      handler, parity, and frontend tests
Polish       T063, T064, T065, T066, T067          docs, security, and benchmarks
```

---

## Implementation Strategy

### MVP first

1. Finish Setup and Foundational.
2. Finish US1, then stop and validate it with quickstart sections 1 to 4.
3. The CLI is useful alone here, but the feature is not complete until Web Parity is done (Constitution Principle VII).

### Incremental delivery

1. **Foundation**: shared parsing, git metadata, and cache change, with no visible behavior change.
2. **US1**: direct attribution in the CLI and MCP.
3. **US2**: indirect candidates.
4. **US3 and Web Parity**: dashboard.
5. **Polish**: docs, security, benchmarks, and gates.

These map to a stack of pull requests, each based on the previous one. Use `Part of #2763` until the last, which
carries `Closes #2763`.

## Notes

- Do not commit unless the user asks or a commit workflow is running.
- Tests that set `FINFOCUS_HOME`, build a root command, or touch global config are not parallel.
- `CHANGELOG.md` is managed by release-please; do not edit it.
