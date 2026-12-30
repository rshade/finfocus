# Implementation Plan: Cost Blame — Deployment and Code Attribution for Cloud Spend Inflections

**Branch**: `2763-cost-blame` | **Date**: 2026-12-29 | **Spec**: [spec.md](spec.md)  
**Input**: Feature specification from `specs/2763-cost-blame/spec.md` (issue [#2763](https://github.com/rshade/finfocus/issues/2763))

## Summary

`finfocus cost blame` attributes settled daily actual cloud spend inflections to the stack deployment updates, configuration changes, structural dependency-graph paths, and project-relative `file:line:column` declarations that caused them. This plan introduces a pure domain package `internal/blame` (with a strict one-way dependency `internal/blame ← internal/viewmodel ← internal/cli & internal/webui`) that scores daily actual series bounded at `engine.SettledCutoff(now)` with strict provenance isolation (`billed` vs. `unknown` vs. `100%`-`estimated`), treats missing days as gaps (requiring positive lifecycle proof for `$0` transitions), deduplicates post-onset plateaus with a 1-to-4 day warm-up rule, correlates inflections over `(inflectionDayEnd - correlationWindow, inflectionDayEnd]` against local history (extended to keep git/PR metadata from `pulumi stack history --json`) and `cost.history.pulumi_cloud.enabled` cloud updates (extracting `SKU`, `Region`, and safe `ChangedInputs` property names transiently in memory), traverses `engine.DependencyGraph` up to 6 hops (reversing direction only through zero-dependent, zero-cost wiring connectors), and attaches `sourcepos.Location` coordinates. One shared helper (`cli.executeCostBlame`) and display formatter (`viewmodel.PopulateBlameDisplay` / `viewmodel.RenderBlameTable`) power `finfocus cost blame`, `finfocus-cost-blame` over MCP, and `GET /api/cost/blame` in the Cost and Anomalies modal detail dialogs.

## Technical Context

**Language/Version**: Go 1.27.4+ (`go.mod` / `mise.toml`), plain browser ES modules (`go:embed`) for Web UI views  
**Primary Dependencies**: `github.com/spf13/cobra`, `github.com/rshade/ax-go` (CLI + MCP), `github.com/pulumi/pulumi-cloud-sdk/go/apiclient`, `internal/engine`, `internal/history`, `internal/pulumicloud`, `internal/cloudhistory`, `internal/stackload`, `internal/sourcepos`, `internal/viewmodel`, `internal/webui`  
**Storage**: N/A — adds no persistent database or bucket; reads optional `<stack>.daily.db` and `<stack>.history.db` read-only; reads `history.db` and refreshes only the cached update list in `pulumi_cloud_updates` (update metadata, now with git fields and change counts, as the constitution permits); falls back to cached live actual-cost plugin queries when daily points are missing, and computes `SKU`, `Region`, and safe `ChangedInputs` names transiently in memory without persisting resource properties  
**Testing**: `go test -race` with `stretchr/testify` (`require` / `assert`), table-driven tests over real exported state fixtures (`multi-region`, `finfocus-demo`, `testdata/sourcepos/nodejs`), CLI golden snapshots, and memory-capped `node --test` frontend DOM tests  
**Target Platform**: Linux (`amd64`, `arm64`), macOS (`amd64`, `arm64`), Windows (`amd64`)  
**Project Type**: Single Go module (CLI, MCP server, and embedded Web UI)  
**Performance Goals**: `< 5s` total execution for stacks up to 200 resources over the default `7d` settled reporting window (up to 7 more baseline days loaded, starting 16 days before today, excluding external cloud API latency); `O(V + E)` bounded 6-hop BFS per inflecting resource; lazy on-open dialog fetch in Web UI (`0 ms` added to Overview startup)  
**Constraints**: Stateless execution when all local stores are deleted (`FR-011`, `SC-004`); provider-agnostic graph rules in core (Principle I); zero raw export or property persistence (Constitution Persistence Model); zero client-side monetary math in browser JS; `--format` owned exclusively by `ax.Execute`; no subcommand `--import-cloud-history` flag collision  
**Scale/Scope**: 1 new internal package (`internal/blame`, ~5 files + README), targeted extensions in `internal/history`, `internal/pulumicloud`, `internal/viewmodel`, `internal/cli`, and `internal/webui` (~11 Go files + 2 JS views + shared JS helper), regenerated CLI reference docs (`make docs-cli`), and user/web/MCP docs

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

- [x] **Plugin-First Architecture**: Daily actual observations come strictly from gRPC plugins (or stored daily points collected from plugins). Graph connector checks use generic graph topology (`dependents == 0 && len(DependsOn) >= 2`) plus `$0` actual/projected cost / `NonBillable` metadata—zero cloud-provider type lists in core.
- [x] **Test-Driven Development**: Unit, real-export topology, provenance/cutoff, redaction, HTTP parity, and memory-capped `node --test` dialog/focus tests planned before implementation (`>= 80%` overall, `>= 95%` on `internal/blame` and `cli.executeCostBlame`). No `internal/tui` changes.
- [x] **Cross-Platform Compatibility**: Pure Go and forward-slash `sourcepos` normalization across Linux, macOS, and Windows.
- [x] **Documentation Integrity**: Includes `internal/blame/README.md`, `>= 80%` Godoc coverage, `make docs-cli` + link in `reference/cli-commands.md`, Web UI reference update, MCP guide update, `make docs-lint`, and `make docs-vale-branch`.
- [x] **Protocol Stability**: Requires no `finfocus-spec` protobuf changes.
- [x] **Implementation Completeness**: Complete implementation across `internal/blame`, `internal/history`, `internal/pulumicloud`, `internal/viewmodel`, `internal/cli`, and `internal/webui` with zero stubs or `TODO` comments.
- [x] **Persistence Model**: Adds no new store and persists no properties or `ChangedInputs` to `history.db`. Works cleanly when all local stores are deleted (`SC-004`).
- [x] **Web Parity**: `spec.md` carries a complete `Web UI Fit` section; [contracts/http-api.md](contracts/http-api.md) names every package-qualified Go method (`blame.ParseQuery`, `(*webui.Session).beginQuery`, `(*cli.webData).costBlame`, `cli.executeCostBlame`, `blame.Analyze`, `viewmodel.PopulateBlameDisplay`, `webui.RedactJSON`); Playwright render checks cover both live `../finfocus-demo` (YAML) and `testdata/sourcepos/nodejs` (compiled `file:line`), and one UX-only `web-ui` follow-up issue is filed on completion.
- [x] **Quality Gates**: `make validate`, `make test`, `make test-race`, `make lint`, `make docs-lint`, and `make docs-vale-branch` gated before PR.
- [x] **Multi-Repo Coordination**: Single-repo (`finfocus`) feature targeting issue `#2763`; no upstream `finfocus-spec` or plugin release blocker.

**Violations Requiring Justification**: None.

**Post-design re-check**: Passed. Acyclic package imports (`blame ← viewmodel ← cli/webui`), settled-cutoff provenance isolation, zero-cost connector graph rule, and Web/CLI filter & cloud-history parity are verified across all artifacts.

## Project Structure

### Documentation (this feature)

```text
specs/2763-cost-blame/
├── plan.md              # This file (/speckit-plan output)
├── research.md          # Phase 0 architectural decisions (R1–R8)
├── data-model.md        # Phase 1 domain types and validation rules
├── quickstart.md        # Phase 1 runnable end-to-end verification guide
├── contracts/
│   ├── cli-output.md    # CLI flags, exit codes, human/JSON/NDJSON, MCP contract
│   └── http-api.md      # GET /api/cost/blame Web Parity & dialog accessibility contract
├── checklists/
│   └── requirements.md  # Spec quality checklist (21/21 passing)
└── tasks.md             # Phase 2 task breakdown (/speckit-tasks output)
```

### Source Code (repository root)

```text
internal/blame/
├── README.md                    # Package overview & usage examples (Principle IV)
├── doc.go                       # Package godoc
├── types.go                     # Query, ParseQuery, Report, SpendInflection, AttributionCause, Display structs
├── inflection.go                # SettledCutoff clamping, provenance isolation, lifecycle proof, plateau warm-up
├── analyze.go                   # Analyze: grouping, shares, ordering, declaration sites
├── correlate.go                 # True 48h window matching, primary + candidate updates, unverified_update_in_window
├── graph.go                     # 6-hop traversal with zero-dependent, zero-cost connector bridges
└── *_test.go                    # Unit, provenance, plateau, redaction, and real-export graph tests

internal/queryinput/             # Shared date and filter-syntax parsing, moved out of internal/cli

internal/history/
├── cost_types.go                # Add optional End, Commit, Branch, PullRequest fields on StackUpdate
├── cost_plan.go                 # Extract endTime and sanitized git.head / git.headName / ci.pr.number
├── cloud_cache.go               # Metadata version and git/change fields on cached update lists
└── cost_plan_test.go

internal/pulumicloud/
├── client.go                    # Decode optional git.head / git.headName / ci.pr.number + resourceChanges on UpdateRecord
└── client_test.go               # ExportVersion: bounded versioned export, no engine import

internal/cloudhistory/
└── import.go                    # Update-list reader that works without a history store; one-time metadata refetch

internal/viewmodel/
├── blame_display.go             # PopulateBlameDisplay (money, percent, share, provenance, update, path breadcrumbs)
├── blame_render.go              # RenderBlameTable (human tree output + empty/note lines)
└── blame_display_test.go

internal/cli/
├── root.go                      # Mount NewCostBlameCmd() in newCostCmd
├── cloud_history.go             # Cloud request with an explicit stack and config
├── cost_blame.go                # Flags (--from/--to, etc.), validation (exit 2), costBlameDeps, executeCostBlame
├── cost_blame_daily.go          # Settled stored points plus live fallback
├── cost_blame_history.go        # Local and Cloud deployment sourcing
├── cost_blame_changes.go        # Transient export comparison (SKU, Region, safe ChangedInputs names)
├── cost_blame_evidence.go       # Zero-cost evidence for connector nodes
├── web_blame.go                 # (*webData).costBlame merging session --filter + pulumi_cloud.enabled
├── web.go                       # Wire SessionOptions.CostBlame
└── cost_blame_test.go, web_blame_test.go

internal/webui/
├── session.go                   # SessionOptions.CostBlame field
├── handlers_cost.go             # Register GET /api/cost/blame in registerCost
├── handlers_blame.go            # Transport-only handleCostBlame + BlamePage
├── handlers_blame_test.go       # CLI/Web JSON parity test (SC-003) + status codes
├── static/blame.js              # Shared DOM builder for Cost blame detail table (textContent only)
├── static/views/anomalies.js    # Stack-row .detail-button + accessible modal <dialog> with focus restoration
├── static/views/cost.js         # Append Cost blame section inside existing resource detail <dialog>
└── frontendtest/blame.test.mjs  # Dialog open/Escape/focus-restore, withBase, and textContent safety tests

docs/src/content/docs/
├── reference/cli/               # Regenerated via `make docs-cli` + link in `reference/cli-commands.md`
├── reference/web-ui.md          # Document GET /api/cost/blame and Anomalies/Cost detail dialogs
└── guides/mcp.md                # Document finfocus-cost-blame agent workflow
```

**Structure Decision**: `internal/blame` holds pure attribution calculation without presentation imports; `internal/viewmodel` imports `internal/blame` to own both display-string formatting (`PopulateBlameDisplay`) and human tree rendering (`RenderBlameTable`), eliminating import cycles while guaranteeing single-source money/percent formatting across CLI, MCP, and Web UI.

## Complexity Tracking

No Constitution violations require justification.
