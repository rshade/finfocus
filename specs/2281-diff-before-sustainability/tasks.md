# Tasks: Before-side sustainability in projected diff JSON

**Input**: [spec.md](spec.md), [plan.md](plan.md)

## Phase 1: User Story 1 - Compute a carbon diff from JSON (Priority: P1)

### Tests (TDD)

- [x] T001 [US1] Add table-driven tests in
  `internal/engine/diff_render_sustainability_test.go`: update with metrics on
  both sides, delete with a before-side metric, a `same` row, create, before
  priced without metrics, and before with an empty map (FR-001 to FR-003).
- [x] T002 [US1] Assert NDJSON is unchanged and `finfocus.diff` gains no
  carbon key (FR-004, FR-005).

### Implementation

- [x] T003 [US1] Add `BeforeSustainability` to `projectedDiffResource` and set
  it in `renderDiffJSON` in `internal/engine/diff_render.go`.
- [x] T004 [US1] Run `UPDATE_GOLDEN=1` for the projected JSON golden tests in
  `internal/cli` and confirm no golden file changes (SC-002).

## Phase 2: Polish

- [x] T005 Update the "Cost diff" section of
  `docs/src/content/docs/user-guide.md` and the JSON output note in
  `docs/src/content/docs/guides/user-guide.md` (FR-006).
- [x] T006 Run `make validate`, `make test`, `make lint`, `make docs-lint`,
  and `make docs-vale-branch`.

Web Parity phase omitted: the spec records Web UI Fit as Not applicable.

## Dependencies

T001 and T002 before T003; T004 after T003; T005 and T006 last.
