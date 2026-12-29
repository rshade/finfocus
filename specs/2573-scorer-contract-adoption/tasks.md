# Tasks: Scorer contract adoption

## Phase 1: Contract tests

- [X] T001 Write failing tests for advertised limit, 25 items, shared session and stable pseudonyms.
- [X] T002 Write failing tests for omitted fields, echoed and legacy duplicate grouping, and response validation.
- [X] T003 Write failing tests for model lists, request IDs, and validity-limited cache reuse.

## Phase 2: Host implementation

- [X] T004 Pass advertised scorer limits from plugin metadata to the scoring service; split only specific oversized failures.
- [X] T005 Share session id and pseudonym key across batches and merge echoed duplicate groups.
- [X] T006 Send allowlist omitted paths and update the full score cache key and validity handling.
- [X] T007 Add models and request IDs to scoring summaries and CLI JSON; verify the existing web hook and sustainability category.

## Phase 3: Documentation and verification

- [ ] T008 Update scoring user docs and the HTTP API contract; check the populated web render and file UX-only follow-up.
- [X] T009 Run targeted, race, full test, validate, lint, docs lint and review gates.
