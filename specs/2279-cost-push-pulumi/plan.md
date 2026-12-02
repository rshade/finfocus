# Implementation Plan: Publish Stack Costs to Pulumi Cloud

**Branch**: `2279-cost-push-pulumi` | **Date**: 2026-12-01 | **Spec**: [spec.md](./spec.md)
**Input**: Feature specification from `/specs/2279-cost-push-pulumi/spec.md`

## Summary

`finfocus cost push` and the opt-in `finfocus --web --allow-push` dashboard action publish a deployed Pulumi Cloud stack's costs as three stack tags (`finfocus:projected`, `finfocus:mtd`, `finfocus:unpriced`) and a `finfocus-cost` stack annotation (`source=finfocus`). Publishing reuses the existing state-only `OverviewPipeline` and `engine.ComputeOverviewResult` calculations verbatim, maps them through a strict whitelist into a domain `writers.Publication` (`internal/writers`), and writes to Pulumi Cloud via `internal/writers/pulumi` backed by `internal/pulumicloud`.

## Technical Context

**Language/Version**: Go 1.27.4+ (`go.mod` / `mise.toml`)
**Primary Dependencies**: `github.com/spf13/cobra`, `github.com/rshade/ax-go`, `github.com/pulumi/pulumi-cloud-sdk/go/apiclient`, `internal/engine`, `internal/pulumicloud`, `internal/esc`, `internal/webui`, `pkg/version`
**Storage**: N/A (stateless outbound push; reads deployed state and writes metadata only to Pulumi Cloud)
**Testing**: `go test -race` with `testify/require` and `testify/assert`, `net/http/httptest` fake Pulumi Cloud backend, CLI schema/MCP/output-format golden tests, Playwright (`internal/webui/frontendtest`)
**Target Platform**: Cross-platform CLI and localhost web server on Linux (`amd64`, `arm64`), macOS (`amd64`, `arm64`), and Windows (`amd64`)
**Project Type**: Go CLI + embedded Web UI SPA (`internal/webui/static`)
**Performance Goals**: Publish a ~60-resource stack within 60 seconds (SC-007)
**Constraints**: No new cost calculation (FR-008); deployed state only (FR-003); pre-write stack update version & in-flight deployment check (FR-014); strict field whitelist (FR-013); no leaked response bodies, credentials, or credential-bearing URLs (FR-017); enforced package boundaries (`internal/pulumicloud ↛ internal/engine`, `internal/webui ↛ internal/pulumicloud`)
**Scale/Scope**: Single stack per command or tab action; 3 stack tags + 1 JSON annotation per push

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-checked after Phase 1 design.*

- [x] **Plugin-First Architecture**: PASS. Cost calculation continues to flow exclusively through gRPC cost plugins via `OverviewPipeline` and `engine.ComputeOverviewResult`. `internal/writers` and `internal/writers/pulumi` are outbound metadata destinations (not cost data sources), matching the Pulumi Cloud cost metadata exception documented in `CONTEXT.md`.
- [x] **Test-Driven Development**: PASS. Unit, integration (`httptest`), boundary, golden-file, and Playwright tests are planned before/with implementation targeting ≥80% overall coverage and ≥95% on critical writer/CLI/transport paths (`-race`). No `internal/tui/` views are modified, so TUI golden snapshots are unaffected.
- [x] **Cross-Platform Compatibility**: PASS. Pure Go HTTP/SDK and standard library only; no OS-specific syscalls or paths.
- [x] **Documentation Integrity**: PASS. Plan includes `make docs-cli`, `docs/src/content/docs/reference/cli-commands.md`, user docs covering tags/annotation/permissions/console limits/`--trusted-proxy` (FR-024), `agent-skills/` updates (`cost-check`, `cost-drift`, FR-025), godoc comments ≥80%, and `internal/writers/README.md` if ≥3 exported symbols.
- [x] **Protocol Stability**: PASS (N/A). No `finfocus-spec` protobuf changes.
- [x] **Implementation Completeness**: PASS. Full implementation without stubs, simulated results, or TODO comments; all HTTP/SDK paths tested end-to-end against `httptest` servers.
- [x] **Persistence Model**: PASS (N/A). Introduces no new BoltDB buckets or local persistent state files.
- [x] **Web Parity**: PASS (pre- and post-design). `spec.md` includes a complete `Web UI Fit` section (`initial-30` render evidence, UX-only follow-up scope). `contracts/http-api.md` names every package-qualified Go method called by `internal/webui` (`cli.buildDeployedPublication`, `pulumi.NewWriter`, `(*pulumi.Writer).Write`, `cli.(*webData).pushPreview`, `cli.(*webData).pushExecute`). A UX-only `web-ui` follow-up issue will be filed on completion.
- [x] **Quality Gates**: PASS. Plan includes `make test-race`, `make lint` (`golangci-lint` + `markdownlint`), `make validate`, `make docs-lint`, Playwright render tests, MCP exclusion golden check, and root schema golden check.
- [x] **Multi-Repo Coordination**: PASS (N/A). All changes reside within `finfocus` core.

**Violations Requiring Justification**: None.

## Project Structure

### Documentation (this feature)

```text
specs/2279-cost-push-pulumi/
├── spec.md
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── checklists/
│   └── requirements.md
└── contracts/
    ├── annotation-and-tags.md
    ├── cli.md
    └── http-api.md
```

### Source Code (repository root)

```text
pkg/version/
├── version.go                              # Add Version type, Current(), String(), Validate()
└── version_test.go                         # Unit tests for Version type

internal/pulumicloud/
├── client.go                               # Add MetadataClient, StackMetadata, tag/annotation calls, body rewind on retry, 409/413 errors
└── client_test.go                          # Unit + httptest retry/tag/annotation/403/404/409/413 tests

internal/writers/
├── README.md                               # Package docs (Principle IV: >=3 exported symbols)
├── types.go                                # Writer, Publication, CostValue, ResourceEntry, WriteOptions, WriteOutcome, WriteResult
├── publication.go                          # BuildPublication (whitelist projection, UTC period, rounding, currency/coverage rules)
├── publication_test.go                     # Unit tests for BuildPublication, CostValue, whitelist, mixed currency, bookkeeping
└── boundary_test.go                        # Enforces writers ↛ pulumicloud and webui ↛ pulumicloud/writers/pulumi

internal/writers/pulumi/
├── writer.go                               # Pulumi Cloud Writer (GetStack pre/re-check, tag upsert/delete, finfocus-cost annotation)
└── writer_test.go                          # Tests with fake MetadataClient & httptest: partial writes, 404 delete, version conflict, 403

internal/cli/
├── root.go                                 # Register NewCostPushCmd() in newCostCmd()
├── cost_push.go                            # `finfocus cost push` command, flags, output text/JSON, exit-code mapping
├── cost_push_test.go                       # Unit/CLI tests (dry-run, non-cloud exit 2, --output, forbidden flags)
├── mcp.go                                  # Add `cost push` to mcpExcludedCommands
├── mcp_test.go                             # Assert `cost_push` excluded; update testdata/mcp/tools.golden
├── output_validation_test.go               # Add `cost push` unsupported `--output xml` case
├── web.go                                  # Add `--allow-push` flag + webCompanionFlags; propagate AllowPush; update schema-root.golden.json
├── web_data.go                             # Capture pre-preview deployed snapshot + push eligibility; pushPreview & pushExecute callbacks
├── web_push_test.go                        # Tests for webData pre-preview retention, filters, and push callbacks
└── testdata/
    ├── mcp/tools.golden                    # Regenerated MCP tool list excluding cost_push
    └── schema-root.golden.json             # Updated root schema including --allow-push

internal/webui/
├── server.go                               # Add Options.AllowPush and pass to Server
├── stacks.go                               # Propagate AllowPush into AddStack child servers
├── session.go                              # Add PushPreview/PushExecute SessionOptions, push availability & single-flight state in snapshot
├── handlers_overview.go                    # Register & implement POST /api/overview/push/preview and POST /api/overview/push
├── handlers_push_test.go                   # Handler auth/403/409/200/502/redaction tests
├── parity_overview_test.go                 # Web parity tests for Overview push
├── static/views/overview.js                # "Push to Pulumi Cloud" control + confirmation dialog + status line outcomes
├── static/styles.css                       # Minimal styling for confirmation/push status
└── frontendtest/overview.test.mjs          # Playwright render & interaction check for disabled, preview, confirm, and failure states

docs/ & agent-skills/
├── docs/src/content/docs/reference/cli/    # Regenerated via `make docs-cli` (includes finfocus_cost_push.md)
├── docs/src/content/docs/reference/cli-commands.md
├── docs/src/content/docs/guides/...        # User docs for cost push, tags, annotation, permissions, console limits, --allow-push
├── agent-skills/cost-check/                # Document finfocus-cost annotation kind & finfocus source
└── agent-skills/cost-drift/                # Document finfocus-cost annotation kind & finfocus source
```

**Structure Decision**: Single Go repository layout extending `pkg/version`, `internal/pulumicloud`, `internal/cli`, and `internal/webui`, and adding `internal/writers` (pure domain/interface) + `internal/writers/pulumi` (Pulumi Cloud writer) to preserve the package boundaries enforced by `internal/cloudhistory/boundary_test.go`.

## Implementation Phases

1. **Phase 1 — Foundation (`pkg/version` & `internal/pulumicloud`)**:
   - Add `version.Version` type and tests.
   - Fix `restClient.execute` retry body rewind via `request.GetBody()`, add `ErrConflict` / `ErrPayloadTooLarge`, and implement `MetadataClient` (`GetStack`, `SetStackTag`, `DeleteStackTag`, `UpsertStackAnnotation`) with full `httptest` coverage.
2. **Phase 2 — Writers Layer (`internal/writers` & `internal/writers/pulumi`)**:
   - Implement `internal/writers` domain model, `BuildPublication`, strict whitelist projection (FR-013), and boundary tests.
   - Implement `internal/writers/pulumi.Writer` with pre-write version + in-flight deployment guard, idempotent 404 tag delete, all-writes-attempted partial-failure reporting, and deterministic 403 permission mapping.
3. **Phase 3 — CLI Command (`finfocus cost push`)**:
   - Implement `NewCostPushCmd()` reusing state-only `OverviewPipeline` (UTC MTD window, no preview, no budgets, `--stack`, `--profile`, `--output text|json`, global `--dry-run`).
   - Add MCP exclusion (`internal/cli/mcp.go`), regenerate `tools.golden`, and add output-format validation coverage.
4. **Phase 4 — Web Parity (`finfocus --web --allow-push` & `internal/webui`)**:
   - Capture immutable deployed-state snapshot and initial stack version in `internal/cli/web_data.go` before any preview mutates session rows; mark sessions started with `--filter`, `--from`/`--to`, `--adapter`, or file/non-cloud inputs push-ineligible.
   - Wire `PushPreview` / `PushExecute` through `webui.SessionOptions`, implement `POST /api/overview/push/preview` and `POST /api/overview/push`, update `OverviewSnapshot` and `overview.js`, regenerate `schema-root.golden.json`, and verify with Playwright.
5. **Phase 5 — Documentation, Agent Skills & Follow-Up**:
   - Run `make docs-cli`, update CLI/user docs (FR-024) and `agent-skills/cost-check` + `agent-skills/cost-drift` (FR-025), run full `make test-race`, `make lint`, `make docs-lint`, and `make validate`, and file the UX-only `web-ui` follow-up issue (Constitution Principle VII).

## Complexity Tracking

No constitution violations — no complexity exceptions required.
