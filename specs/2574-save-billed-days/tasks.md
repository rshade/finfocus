# Tasks: Save Billed Days When Actual Costs Are Fetched

**Input**: `specs/2574-save-billed-days/`
**Tests**: Written first, and seen to fail, in every phase.

## Phase 1: Setup

- [x] T001 Record the owner's answers in `spec.md`, remove the markers, and rerun speckit.analyze
- [x] T002 Amend `.specify/memory/constitution.md` before product code: the daily store in the table, and a narrow exception to constraint 4 (FR-014)
- [x] T003 Record baseline stdout and exit codes of `overview` and `cost actual` from a build of `issue-2687`, and show that they fetch billed days and store none

## Phase 2: Foundational

- [x] T004 Tests in `internal/history/daily_damage_test.go`: truncated file, overwritten page, text file; writing and read-only opens, and a panic after the open; no crash or hang, the file is not left locked, and it is unchanged byte for byte (FR-007)
- [x] T005 Tests in `internal/history/daily_db_test.go` for reporting an upgrade: version 1, version 2, no file, a read-only file, a save that fails afterward, and two processes at once (FR-012)
- [x] T006 Implement T004 and T005 in `internal/history/daily_db.go`, closing the file handle when the open panics
- [x] T007 Move open, `Replace`, and prune from `internal/cli/cost_history_collect_daily.go` to `internal/cli/daily_write.go`, and keep the `collect-daily` tests unmodified (FR-004, FR-007, FR-011)
- [x] T008 Tests, then one helper for the history switches in `internal/cli/history_record.go`, used by `storeProjection` too (FR-008)
- [x] T009 Table tests in `internal/engine/actual_recorder_test.go` for `SettledBilledDays`: estimated, unmarked, mixed, partial, unsettled, single total, creation day, imported, failed URN, shared URN, no identity, two fetches of one day (FR-002, FR-003, FR-004)
- [x] T010 Tests that the recorder is called once per uncached fetch, not on a cache hit or cancel, gets a copy, and leaves results and cache entries unchanged (FR-001)
- [x] T011 Implement `internal/engine/actual_recorder.go` and the call in `internal/engine/engine.go`

## Phase 3: User Stories 1 and 2 - Commands save, and never get in the way (P1)

- [x] T012 [US1] Tests in `internal/cli/billed_days_test.go` for the batch and target: same file as `collect-daily`, Pulumi, explicit input, Terraform, unknown project, contradicting `--stack`, project-tier directory outside the root (FR-008, FR-009)
- [x] T013 [US2] Tests for each store state (healthy, locked, read-only file, read-only directory, damaged, disabled, dry run, no billed days) and for `auto_prune`: message, files, and no error (FR-005, FR-006, FR-008, FR-011)
- [x] T014 [US1] Implement `internal/cli/billed_days.go`
- [x] T015 [US1] Tests, then wiring in `internal/cli/cost_actual.go`, including the budget query and a failing budget exit code (FR-001, FR-005)
- [x] T016 [US1] Tests, then wiring in `internal/cli/overview_pipeline.go` and `overview.go`: plain, JSON, NDJSON, TUI held message, early quit, cancel (FR-001, FR-005, FR-006)
- [x] T017 [US1] Tests that `cost anomalies`, `cost push`, `cost compare`, and asset export do not save (FR-015)
- [x] T018 [US2] Test with two processes writing one file at once (FR-010)
- [x] T019 [US2] Test an MCP tool call: same result, message only on the server's stderr (FR-006)
- [x] T020 [US1] Prove that `collect-daily`, and `cost actual` with earlier dates, save the days a default `overview` misses, then document the gap (FR-013)

## Phase 4: User Story 3 - Web (P2)

- [x] T021 [US3] Tests, then wiring in `internal/cli/web_stack.go` and `web_data.go`: one stack, two stacks, a stack never opened, a plugin reload, a repeated query, shutdown during a save, one message per stack (FR-001, FR-006, FR-009)

## Phase 5: User Story 4 - `collect-daily` (P2)

- [x] T022 [US4] Test that automatic saving and `collect-daily` store the same billed days for one window (SC-001)

## Phase 6: Web Parity

Web UI Fit is Not applicable: no endpoint, view, or follow-up issue.

- [x] T023 Run the `parity_*_test.go` tests and compare the Overview and Cost pages with the base build

## Phase 7: Documentation and Evidence

- [x] T024 [P] `CONTEXT.md`, `CLAUDE.md`, `docs/src/content/docs/guides/user-guide.md`, `ci-cd-cost-tracking.md`, `mcp.md`, and `reference/cli-commands.md` (FR-014)
- [x] T025 Command help if it changes, then `make docs-cli`
- [x] T026 Real binary on the demo stack, read-only: all five store states, before and after (SC-002, SC-005)
- [x] T027 Compare saved days with `collect-daily` and with AWS's own bill (SC-001, SC-006)
- [x] T028 Measure added time at 1,000 resources and 30 days, and with a locked file (SC-003)
- [x] T029 Two real processes at once, and a Web session with two stacks (SC-004)
- [x] T030 `make validate`, `lint`, `test`, `test-race`, `test-integration`, `docs-cli`, `docs-lint`, and `docs-vale-branch BASE=issue-2687`
- [x] T031 File the `BilledCoverage` follow-up issue (#2757)
- [x] T032 One local review of the whole branch against `issue-2687`; reproduce each finding on both

## Dependencies

T001 blocks everything. T002 comes before product code. T004 to T011 block
Phase 3. T007 depends on T004 to T006. Phase 4 depends on T014. Phase 7 is last.
