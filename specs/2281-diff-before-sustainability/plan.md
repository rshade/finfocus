# Implementation Plan: Before-side sustainability in projected diff JSON

**Branch**: `2281-diff-before-sustainability` | **Date**: 2026-12-10 |
**Spec**: [spec.md](spec.md)

## Summary

Add `BeforeSustainability map[string]SustainabilityMetric`
(`json:"beforeSustainability,omitempty"`) to `projectedDiffResource` in
`internal/engine/diff_render.go` and set it in `renderDiffJSON` from
`entry.Before.Sustainability` when the before side is present. `omitempty`
drops a nil or empty map, so output without sustainability data is unchanged.

## Technical Context

**Language/Version**: Go (version from `go.mod`)
**Primary Dependencies**: standard library `encoding/json`
**Storage**: N/A
**Testing**: testify unit tests in `internal/engine`; CLI golden files in
`internal/cli/testdata`
**Target Platform**: Linux, macOS, Windows
**Project Type**: CLI
**Constraints**: additive JSON field only; NDJSON and table output unchanged

## Constitution Check

- [x] **Plugin-First Architecture**: core copies plugin-reported metrics
  without interpreting them.
- [x] **Test-Driven Development**: renderer tests for update, delete, create,
  and before-without-metrics written first.
- [x] **Cross-Platform Compatibility**: pure JSON rendering.
- [x] **Documentation Integrity**: user guide "Cost diff" section updated.
- [x] **Protocol Stability**: no proto change.
- [x] **Implementation Completeness**: no stubs or TODOs.
- [x] **Persistence Model**: no persistent state; the projected cache stores
  `CostResult`, which already holds sustainability.
- [x] **Web Parity**: Web UI Fit records Not applicable with a reason.
- [x] **Quality Gates**: `make validate`, `make test`, `make lint`,
  `make docs-vale-branch`.
- [x] **Multi-Repo Coordination**: consumer is rshade/finfocus-action#194;
  no spec or plugin change.

## Design

- Field placement follows `beforeMonthly` in the struct, so it serializes after
  the embedded `CostResult` fields and `operation`, `beforeMonthly`.
- A create's before is `zeroProjectedCost`, which has no metrics, so the field
  is absent with no special case.
- The map is copied by reference from the `DiffEntry`; rendering does not
  mutate it.
- `finfocus.stack.unchanged[]` is left alone (spec edge case).

## Project Structure

```text
specs/2281-diff-before-sustainability/
├── spec.md
├── plan.md
└── tasks.md

internal/engine/diff_render.go        # field + copy
internal/engine/diff_render_sustainability_test.go  # new tests
docs/src/content/docs/user-guide.md   # Cost diff section
docs/src/content/docs/guides/user-guide.md  # JSON output example note
```

## Complexity Tracking

None.
