# Tasks: Project Unchanged Resources from the Bill

**Input**: Design documents from `specs/2282-billed-projection/`
**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/

**Tests**: Constitution Principle II. Tests for a story are written with
that story, before its production change is treated as done.

**Completeness**: Principle VI. No stubs. Later stories stay unchecked
rather than half-built.

## Phase 1: Plan cloud identity (User Story 1)

This pull request.

- [x] T001 [US1] Add `TestMapResource_CloudIdentity` and
  `TestMapResource_PreviewSameKeepsStateID` in
  `internal/ingest/mapper_test.go`.
- [x] T002 [US1] Stamp `pulumi:cloudId` and `pulumi:arn` in
  `internal/ingest/map_resource.go` using the forward and prior rules in
  `research.md`.
- [x] T003 [US1] Update the merged-output expectation in
  `internal/ingest/map_resource_test.go`.
- [x] T004 [US1] Record the rule in `CLAUDE.md`.

## Phase 2: Billed selection (User Story 2)

- [x] T005 [US2] Add `--basis list|billed` on `cost projected`,
  `cost forecast`, `overview`, `cost push`, and the root command for
  `--web`, with `cost.projected.basis` as the saved default (`list`).
- [x] T006 [US2] Select the billed monthly rate from at least two complete
  billed days for an eligible row. Keep list price for a create, a
  replacement, and a price-moving update.
- [x] T007 [US2] Use the billed rate alone when an eligible row has no list
  price. Keep the row unpriced when that lookup fails.
- [x] T008 [US2] Make Overview totals and `OverviewPipeline.PriceDeployedRows`
  (`cost push`) use the same basis and the same row amounts.

## Phase 3: Labels (User Story 3)

- [x] T009 [US3] Add basis, billed window, and the mixed-total sentence to
  the table, JSON, and the terminal UI.
- [x] T010 [US3] Return those same strings from the Forecast and Overview
  web handlers. The page does not compute them.
- [x] T011 [US3] Render Forecast and Overview against a populated stack and
  record the evidence in `spec.md`.

## Phase 4: Commitment note (User Story 4)

- [x] T012 [US4] When billed rows carry a commitment id, show the note.
  When an end date falls inside 90 days, warn. Do not invent a date.
- [ ] T013 [P] [US4] aws-ce, separate repo: set `provenance=BILLED`, return
  the commitment id and the estimated-day flag, then implement
  `GetContractCommitments`.

## Phase 5: Web parity follow-up

- [ ] T014 File one UX-only `web-ui` issue after T009 through T011. No
  engine, API, or data-shape work in that issue.
