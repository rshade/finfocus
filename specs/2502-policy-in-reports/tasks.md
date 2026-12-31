# Tasks: Policy results in cost reports

**Input**: [plan.md](./plan.md), [data-model.md](./data-model.md),
[contracts](./contracts/)

## Phase 1: Shared evaluation

- [x] T001 Test per-resource outcomes and the status order (`data-model.md`, `PolicyOutcome.outcome`, `PolicyOutcome.severity`, `ResourcePolicy.status`) in `internal/engine/policy_outcome_test.go`
- [x] T002 Test that a hung source does not hide another source's answers in `internal/engine/policy_outcome_test.go`
- [x] T003 Add `PolicyOutcome` and `ResourcePolicy` in `internal/engine/policy_outcome.go`
- [x] T004 Split `evaluate` out of `CheckPolicies` in `internal/engine/policy.go`, with every existing policy test unchanged

## Phase 2: User Story 1, `cost projected` (P1)

**Independent test**: a saved plan with one failing resource. The rule rows match
`policy check`.

- [x] T005 [US1] Test attachment to plan and unchanged rows, deletes, replacements, internal types, prices, one call per source, and the time limit in `internal/engine/policy_diff_test.go`
- [x] T006 [US1] Test the table, JSON and NDJSON, the short no-changes text, hostile messages, and unchanged output without a source in `internal/engine/policy_render_test.go`
- [x] T007 [US1] Add `WithPolicySources` and `attachPolicies` in `internal/engine/policy_diff.go` and call it from `internal/engine/diff.go`
- [x] T008 [US1] Add the column, the summary, the failure list and the JSON fields in `internal/engine/policy_render.go`, `internal/engine/diff_render.go` and `internal/engine/diff_types.go`
- [x] T009 [US1] Use the shared rule table in `internal/cli/policy.go`, with its output unchanged
- [x] T010 [US1] Test the command with and without a source, and its exit status, in `internal/cli/cost_projected_policy_test.go`
- [x] T011 [US1] Pass the sources to the engine in `internal/cli/cost_projected.go`
- [x] T012 [US1] Update `docs/src/content/docs/guides/policy-check.md`, `CLAUDE.md`, `ROADMAP.md` and the note in `specs/2574-policy-check/spec.md`
- [x] T013 [US1] Compare the real binary from `origin/main` and from the branch, with and without the tag-policy plugin

## Phase 3: User Story 2, terminal `overview` (P2)

- [ ] T014 [US2] Test that rows appear before policy results, and that a preview refreshes them, in `internal/cli/overview_pipeline_test.go`
- [ ] T015 [US2] Evaluate the priced rows after enrichment in `internal/cli/overview_pipeline.go`
- [ ] T016 [US2] Add the column, JSON and NDJSON in `internal/engine/overview_render.go`
- [ ] T017 [US2] Show outcomes in the detail pane in `internal/tui/`, with goldens

## Phase 4: User Story 3, web Overview (P2)

- [ ] T018 [US3] Test and extend the hook in `internal/webui/handlers_policy.go` (web parity)
- [ ] T019 [US3] Add the summary, rule table and detail in `internal/webui/static/`, with frontend tests
- [ ] T020 [US3] Render the page against a populated stack and run `make test-e2e-web`
- [ ] T021 [US3] Close #2754, the UX issue for this feature. No other follow-up is needed

## Dependencies

Phase 1 blocks every story. Story 1 ships first. Stories 2 and 3 share pull
request 2, and story 3 needs T015.
