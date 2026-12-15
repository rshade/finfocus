# Implementation Plan: Vendor Anomalies in Cost Anomalies

**Branch**: `2283-vendor-anomalies` | **Date**: 2026-12-14 | **Spec**: [spec.md](spec.md)
**Input**: Feature specification from `specs/2283-vendor-anomalies/spec.md`
(issue #2379)

## Summary

Plugins can send cost anomalies their vendor detected as `ANOMALY`
recommendations with a typed `AnomalyAction` (finfocus-spec v0.8.0, already
pinned). FinFocus drops that detail in the proto adapter, and `cost
anomalies` never asks for recommendations. This plan keeps the detail
through the adapter, engine, cache, CLI recommendation JSON, and scorer; adds
a `vendor` method to `engine.SelectAnomalies` with the precedence
robust-median, vendor, drift; lists anomalies with no stack resource in a
separate `outsideStack` group; and feeds both `cost anomalies` and the web
Anomalies hook from one CLI helper that fetches recommendations without the
scorer (research R3, R12).

## Technical Context

**Language/Version**: Go 1.27 (`go.mod`), browser ES modules for the web view
**Primary Dependencies**: finfocus-spec v0.8.0 (`pbc.AnomalyAction`), Cobra, ax-go
**Storage**: Recommendation cache (`/recs-v4` to `/recs-v5`); no new store
**Testing**: `go test` with testify; `node --test` frontend harness; CLI golden tests
**Target Platform**: Linux, macOS, Windows (no OS-specific code)
**Project Type**: Single Go module (CLI plus embedded web dashboard)
**Performance Goals**: `cost anomalies` adds one cached recommendations call
per run; the web view adds the same call per Anomalies load
**Constraints**: Output unchanged without vendor anomalies (FR-009); the web
hook never runs the scorer; no second matching rule
**Scale/Scope**: About 12 Go files, 1 JS view, docs pages; no protocol change

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

- [x] **Plugin-First Architecture**: Plugins detect anomalies; core only
  maps, matches, and orders what they send. No provider knowledge in core.
- [x] **Test-Driven Development**: Tests first for the adapter arm, the
  selection rules (seven precedence combinations), renderers, the web
  handler, and the view; golden tests pin unchanged output.
- [x] **Cross-Platform Compatibility**: Pure Go and browser code.
- [x] **Documentation Integrity**: `cost anomalies` help and docs, the web
  API reference, the MCP guide, and the recommendations JSON reference.
- [x] **Protocol Stability**: Consumes a released field; no proto change.
- [x] **Implementation Completeness**: No stubs or TODOs; every arm mapped
  at every conversion step.
- [x] **Persistence Model**: Only the cache key bumps; commands still work
  with the cache off.
- [x] **Web Parity**: Web UI Fit present; `contracts/http-api.md` names the
  Go methods (`cli.fetchAnomalyRecommendations`,
  `engine.VendorRecommendationsFrom`, `engine.SelectAnomalies`); a UX-only
  follow-up is filed at completion.
- [x] **Quality Gates**: `make validate`, `make test`, `make lint`,
  `make docs-lint`, `make docs-vale-branch` before the PR.
- [x] **Multi-Repo Coordination**: Depends on finfocus-spec #690 (released
  in v0.8.0). The first sender is finfocus-plugin-flexera #38; core needs
  nothing from it to ship.

**Post-design re-check**: Passed. The design adds no engine logic to the web
handler and no new store.

## Project Structure

### Documentation (this feature)

```text
specs/2283-vendor-anomalies/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── cli-output.md
│   └── http-api.md
├── checklists/requirements.md
└── tasks.md            # /speckit.tasks
```

### Source Code (repository root)

```text
internal/proto/adapter.go                 # AnomalyActionDetail + oneof arm
internal/engine/types.go                  # engine AnomalyActionDetail
internal/engine/engine.go                 # convertProtoActionDetail arm, /recs-v5
internal/engine/anomalies.go              # vendor method, precedence, outside group
internal/engine/anomalies_vendor.go       # VendorRecommendations, mapping (new)
internal/engine/anomalies_render.go       # METHOD column, outside section, notes
internal/scoring/convert.go               # setActionDetail anomaly arm
internal/cli/cost_recommendations_json.go # action_detail.anomaly
internal/cli/anomaly_recommendations.go   # fetchAnomalyRecommendations (new)
internal/cli/cost_anomalies.go            # fetch in OnReady, stderr warning
internal/cli/web_data.go, web.go          # anomalyRecommendations callback
internal/webui/session.go                 # SessionOptions.AnomalyRecommendations
internal/webui/handlers_anomalies.go      # vendor input, page fields
internal/viewmodel/anomalies_display.go   # method, scope, ongoing, notes
internal/webui/static/views/anomalies.js  # method column, outside table
docs/src/content/docs/...                 # cost anomalies, web-ui reference, MCP guide
```

**Structure Decision**: Existing packages only. The selection stays in
`engine` (shared by both surfaces); the fetch helper is in `internal/cli`
because it needs the plugin clients and the snapshot, as
`completeRecommendations` does.

## Complexity Tracking

No violations.
