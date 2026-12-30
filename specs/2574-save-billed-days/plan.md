# Implementation Plan: Save Billed Days When Actual Costs Are Fetched

**Branch**: `issue-2688` (stacked on `issue-2687`) | **Date**: 2026-12-29 | **Spec**: [spec.md](spec.md)
**Input**: Feature specification from `specs/2574-save-billed-days/spec.md`

## Summary

The engine hands each uncached actual-cost fetch to a recorder that the command
put on the context. The CLI collects the fetches, picks the billed days with one
engine function, and writes them once, after the output, with the code
`collect-daily` uses.

## Technical Context

**Language/Version**: Go, as pinned in `go.mod`
**Primary Dependencies**: bbolt, Cobra, ax-go. None added
**Storage**: `<project>@<stack>.daily.db`, schema version 2, unchanged
**Testing**: testify, the race detector, a real binary against the demo stack
**Target Platform**: Linux, macOS, Windows
**Project Type**: single
**Performance Goals**: SC-003
**Constraints**: stdout and exit code never change; `internal/history` does not import `engine`
**Scale/Scope**: 1,000 resources and 30 days for each save

## Constitution Check

- [x] **Plugin-First**: Orchestration only. No provider rule. Days are chosen by provenance, not by plugin name.
- [x] **Test-Driven Development**: Tests come first in every phase of tasks.md.
- [x] **Cross-Platform**: The lock and read-only tests must run on Windows, or state why they cannot.
- [x] **Documentation Integrity**: Listed in tasks.md.
- [x] **Protocol Stability**: No protocol change.
- [x] **Implementation Completeness**: No stubs.
- [x] **Persistence Model**: Optional, and documented before implementation. The owner approved an exception to constraint 4 for stores whose data can't be fetched again.
- [x] **Web Parity**: Web UI Fit is Not applicable, with a reason. Web saves through the same functions.
- [ ] **Quality Gates**: Run in the last phase. A stacked pull request has no `ci.yml` run.
- [x] **Multi-Repo Coordination**: None needed.

## Project Structure

```text
internal/engine/
├── actual_recorder.go        # new: recorder, context value, SettledBilledDays
└── engine.go                 # one call before dropDailyObservations
internal/history/
├── daily_db.go               # report an upgrade; leave a current file unchanged on open
├── daily_damage.go           # new: read every page before writing; contain panics
└── unlock_unix.go, unlock_windows.go  # new: unlock by hand after a panic
internal/cli/
├── daily_write.go            # new: shared write, moved from collect-daily
├── billed_days.go            # new: batch, target checks, save, messages
├── cost_history_collect_daily.go
├── history_record.go         # one helper for the history switches
├── overview_pipeline.go, overview.go
├── cost_actual.go
└── web_data.go, web_stack.go
test/integration/
├── billed_days_test.go       # new: the real binary, store states, two processes
└── testdata/billingplugin/   # new: a plugin that returns marked daily bills
```

**Structure Decision**: The choice of days is a pure engine function, because it
needs the settled cutoff and `realDailySeries`. The CLI owns files and messages.
`history` stays a store.

## Phases

1. Damage tests and the shared write function. `collect-daily` moves to it with
   its tests unchanged.
2. The recorder and the choice of days, with no caller.
3. `cost actual`, then `overview`, then Web.
4. Documentation, gates, and real-binary evidence.

## Risks

| Risk | Answer |
| --- | --- |
| A wrong amount becomes a permanent bill | Strict FR-002; compared with AWS's own bill |
| A panic while bbolt opens a file leaves it locked in the process | The store unlocks the handle itself; tested in Phase 1 |
| Waiting saves slow a Web shutdown when the file is locked | Waiting saves are merged into one; measured with a locked file |
| Web saves one stack's days to another's file | Target comes from the stack's own URNs, checked against its name |
| Stored days change `cost anomalies` | Named in the spec and the user guide; the owner accepted it |

## Complexity Tracking

No violations. The constitution is amended first (T002).
