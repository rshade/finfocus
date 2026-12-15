# Implementation Plan: Project Unchanged Resources from the Bill

**Branch**: `2282-billed-projection` | **Date**: 2026-12-14 | **Spec**: [spec.md](./spec.md)
**Input**: Feature specification from `specs/2282-billed-projection/spec.md`

## Summary

Preview rows for an existing Pulumi resource do not carry the cloud id and
ARN that deployed state already carries, so a later bill lookup cannot find
them. This plan's first slice copies those identifiers in `MapResource`.
Later slices add an opt-in billed basis on the projected comparison, the
same basis on Overview totals and `cost push`, and labels on the table,
JSON, terminal UI, and web Forecast and Overview. List price stays the
default. Estimates, history, the policy pack, and the projected cache stay
on list price.

## Technical Context

**Language/Version**: Go 1.25 (toolchain in `mise.toml`)
**Primary Dependencies**: finfocus-spec pluginsdk, Pulumi preview JSON, existing engine diff
**Storage**: N/A. No new store. Billed rates are not cached as list price.
**Testing**: `go test` with testify. Race check on `internal/ingest`.
**Target Platform**: Linux, macOS, Windows
**Project Type**: CLI and localhost web dashboard
**Performance Goals**: List basis makes no extra plugin call. Billed basis
adds one resource-level actual lookup per eligible row.
**Constraints**: The unknown sentinel is never a cloud id, ARN, tag, SKU, or
region. A billed rate must not enter `GetProjectedCost`.
**Scale/Scope**: One stack's resources. Resource-level Cost Explorer data
covers 14 days. Minimum sample is 2 complete billed days.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

- [x] **Plugin-First Architecture**: Core only routes and labels. Commitment
  end dates and billed provenance stay in the pricing plugin.
- [x] **Test-Driven Development**: Identity tests land with the mapper
  change. Later slices test the basis rule before renderers.
- [x] **Cross-Platform Compatibility**: Pure Go. No OS-specific paths.
- [x] **Documentation Integrity**: User docs for `--basis` land with the
  basis slice, not with the identity slice. `CLAUDE.md` records the mapper
  rule.
- [x] **Protocol Stability**: No proto change. `pulumi:cloudId` and
  `pulumi:arn` already exist on state descriptors.
- [x] **Implementation Completeness**: This pull request finishes identity.
  Later tasks stay open in `tasks.md`. No stubs.
- [x] **Persistence Model**: No new store.
- [x] **Web Parity**: The spec has a Web UI Fit section. Story 1 has no web
  surface. The basis slice's contract names `GetProjectedCostDiff`,
  `OverviewPipeline.PriceDeployedRows`, and the Forecast and Overview
  handlers. No web-only arithmetic.
- [x] **Quality Gates**: `make test` and `make lint` on the identity slice.
- [x] **Multi-Repo Coordination**: aws-ce must set `provenance=BILLED` and,
  later, a commitment id and end date. Core does not block list price on
  that work. Tracked as later tasks, not this pull request.

**Post-design**: Gates still pass. Identity does not add a handler.

## Project Structure

### Documentation (this feature)

```text
specs/2282-billed-projection/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── identity.md
│   └── projected-basis.md
├── tasks.md
└── spec.md
```

### Source Code (repository root)

```text
internal/ingest/map_resource.go          # identity slice
internal/engine/diff.go                  # later: basis selection
internal/engine/                          # later: rate, labels, totals
internal/cli/                             # later: --basis, cost push
internal/webui/                           # later: Forecast and Overview labels
docs/src/content/docs/                    # later: user docs for --basis
```

## Slice boundary

User Story 1 shipped in #2528. This branch implements Stories 2 through 4
in core: the basis choice, selection, Overview and push, labels, and the
commitment join. T013 (aws-ce billed provenance, commitment ids, and
`GetContractCommitments`) is a plugin repository change and stays open, so
`#2479` stays open until it lands.

Source for this slice:

```text
internal/config/projected_basis.go        # setting and parser
internal/proto/actual_commitments.go      # bucket commitment ids
internal/engine/billed_basis.go           # rate, eligibility, diff selection
internal/engine/commitments.go            # GetContractCommitments join
internal/engine/overview_basis.go         # Overview rule
internal/engine/basis_display.go          # every label
internal/cli/projected_basis.go           # --basis and resolution
internal/writers/                          # projectedBasis in push
internal/webui/handlers_forecast.go       # Forecast display strings
```

## Complexity Tracking

No constitution violation.
