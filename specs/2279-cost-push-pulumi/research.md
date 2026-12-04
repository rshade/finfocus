# Research: Publish Stack Costs to Pulumi Cloud

**Feature**: `2279-cost-push-pulumi` | **Date**: 2026-12-01 | **Spec**: [spec.md](./spec.md)

## 1. Pulumi Cloud SDK Tag & Annotation API + Retry Body Rewind

- **Decision**: Use the existing `github.com/pulumi/pulumi-cloud-sdk/go/apiclient` methods on `*restClient` behind a new focused `pulumicloud.MetadataClient` interface (`NewMetadataClient(session esc.Session, httpClient *http.Client) MetadataClient`):
  - `GetStack(ctx, org, project, stack)` -> reads `AppStack.Version`, `AppStack.CurrentOperation != nil`, and `AppStack.Tags`.
  - `AddStackTag` (`POST /api/stacks/{org}/{project}/{stack}/tags`) / `UpdateStackTag` (`PATCH /api/stacks/{org}/{project}/{stack}/tags/{tagName}`) -> sets `finfocus:projected`, `finfocus:mtd`, and `finfocus:unpriced` individually without touching other stack tags.
  - `DeleteStackTag` (`DELETE /api/stacks/{org}/{project}/{stack}/tags/{tagName}`) -> removes a tag when its corresponding total is unavailable (`n/a`).
  - `UpsertStacksAnnotations` (`PATCH /api/stacks/{org}/{project}/{stack}/annotations/{kind}?source=finfocus&version=1`) -> replaces the `finfocus-cost` annotation document.
- **Retry Body Rewind Bug Prevention**: `apiclient.createRequestWithRawBody` creates `bytes.NewReader(body)` so `http.Request.GetBody` is populated on POST/PATCH requests, but `restClient.execute` in `internal/pulumicloud/client.go` currently retries `c.send(request)` on HTTP 429/503 without rewinding `request.Body`. Update `execute` so on retry attempts (`attempt > 0`), if `request.GetBody != nil`, `request.Body` is reset via `request.GetBody()` before sending.
- **Tag Upsert & Idempotent Delete Strategy**: Because the pre-write `GetStack` call already returns `AppStack.Tags`, the writer checks `hasTag(meta.Tags, name)` to select `UpdateStackTag` (PATCH) when present or `AddStackTag` (POST) when absent, with a single 404/409 fallback if a concurrent writer creates or deletes the tag between `GetStack` and the tag write. For unavailable totals, if the tag is absent in `meta.Tags`, report `already_absent` without issuing `DELETE`; if `DELETE` returns HTTP 404, treat it as `already_absent` (idempotent no-op per FR-015) rather than a failure under FR-016.
- **Error Mapping & Credential Hygiene**: Add `ErrConflict` (HTTP 409) and `ErrPayloadTooLarge` (HTTP 413) to `internal/pulumicloud/client.go`, preserving `pulumicloud`'s invariant of stripping raw backend response bodies and credential-bearing URLs. At the writer/CLI boundary, map `ErrForbidden` (HTTP 403) to a deterministic FinFocus error naming the required stack write permission for `<org>/<project>/<stack>` (FR-017).
- **Rationale**: Keeping `pulumicloud.Client` unchanged and introducing a separate `MetadataClient` interface avoids breaking existing `internal/cloudhistory` test doubles while reusing `restClient`'s validated-backend, redirect-refusal, rate-limit backoff, and token-redaction transport.
- **Alternatives considered**:
  - Adding write methods directly onto `pulumicloud.Client`: rejected because it forces unnecessary stub methods into `internal/cloudhistory` mocks.
  - Using `UpdateStackTags` (bulk replace): rejected because FR-010 prohibits touching or replacing non-finfocus tags and requires reporting each tag's individual write outcome.
  - Always calling `POST` then falling back on 409: rejected in favor of inspecting `meta.Tags` from the mandatory pre-write `GetStack` check, avoiding extra round-trips on steady-state pushes while still keeping the 404/409 fallback.

## 2. Package Boundaries (`internal/cloudhistory/boundary_test.go`)

- **Decision**: Split writer code into two packages:
  - `internal/writers`: pure interfaces, domain publication types (`Writer`, `Publication`, `CostValue`, `ResourceEntry`, `WriteOptions`, `WriteOutcome`, `WriteResult`), and `BuildPublication` (converting `engine.OverviewResult` into `Publication`). Imports `internal/engine` and `pkg/version` only — never `internal/pulumicloud`.
  - `internal/writers/pulumi`: Pulumi Cloud writer implementing `writers.Writer`, importing `internal/writers` and `internal/pulumicloud`.
  - `internal/webui` may import `internal/writers` for shared preview/outcome payload types and receives `PushPreview` / `PushExecute` callbacks through `webui.SessionOptions` wired in `internal/cli/web.go`.
- **Rationale**: `internal/cloudhistory/boundary_test.go` enforces two architectural rules in CI: `internal/pulumicloud` must not import `internal/engine`, and `internal/webui` must not import `internal/pulumicloud` or `internal/cloudhistory`. Separating `internal/writers` from `internal/writers/pulumi` keeps `internal/webui` strictly decoupled from `internal/pulumicloud` while sharing one writer pipeline between CLI and Web UI (Principle VII).
- **Alternatives considered**:
  - Placing both the interface and Pulumi implementation in `internal/writers`: rejected because `internal/webui` would then transitively depend on `internal/pulumicloud` if it imported `internal/writers`.
  - Duplicating DTOs in `internal/webui`: rejected because it violates Principle VII ("every capability has one implementation") and invites schema drift.

## 3. Overview Calculation Reuse & Coverage/Bookkeeping Semantics

- **Decision**: Reuse the existing `OverviewPipeline` (state-only mode: no `pulumi preview`, no budget evaluation, UTC month-to-date window `[first of UTC month, now UTC)`) followed by `engine.ComputeOverviewResult(rows, nowUTC.Day())`.
  - Fail before any write if `result.Summary.MixedCurrencies` is true (`engine.ErrMixedCurrencies`).
  - Read `finfocus:unpriced` and coverage counts directly from `result.Summary.ProjectedCoverage` and `result.Summary.ActualCoverage`. Those counts exclude unpriced `engine.IsPulumiInternalType` bookkeeping types (`pulumi:pulumi:Stack`, `pulumi:providers:*`), matching `finfocus overview`.
  - Populate `Publication.Resources` from every deployed row EXCEPT rows with `row.ExpansionSource == engine.ExpansionSourceLive` (synthetic cluster-allocation split rows that `OverviewTotals` already skips). Declared workload rows (`ExpansionSourceProjected`) and deployed Pulumi bookkeeping rows are retained so 100% of deployed resources appear in the annotation (SC-003).
  - Enforce a strict whitelist when building `writers.ResourceEntry` (FR-013): copy only `URN`, `Type`, `Status`, `Projected`, and `MTD`. Never copy `Error.Message`, `ResourceID`, `Properties`, `ProjectedProperties`, `Recommendations`, `Warnings`, `PropertyDiffs`, `Location`, or credentials.
  - Format `CostValue` as a 2-decimal rounded JSON float (`math.Round(v*100)/100`) when priced, `"no_cost_data:error"` when that basis's lookup failed (`row.ActualFailed` or `row.ProjectedFailed`, matching the `OverviewTotals` exclusion since #2346) or `row.ProjectedPricingFailed` (projected basis), and `"no_cost_data"` otherwise. Use `result.Summary.Currency` (which defaults to `"USD"` when no resource carries a currency).
- **Rationale**: Reusing `ComputeOverviewResult` and `OverviewTotals` guarantees cent-for-cent and count-for-count parity with `finfocus overview` (FR-008, SC-002), while whitelist projection guarantees no sensitive or unapproved fields leak into Pulumi Cloud (FR-013, SC-004).
- **Alternatives considered**:
  - Filtering out `IsPulumiInternalType` rows from `Publication.Resources`: rejected because SC-003 requires 100% of deployed resources in the annotation and US1 expects the annotation to match deployed state.
  - Computing totals independently from `Publication.Resources`: rejected because FR-008 forbids separate cost calculations.

## 4. `pkg/version.Version` Type

- **Decision**: Add `type Version string` to `pkg/version/version.go` with `Current() Version` (returning `Version(GetVersion())`), `String() string`, and `Validate() error` (non-empty, bounded length, printable ASCII), preserving `GetVersion()`, `GetGitCommit()`, and `GetBuildDate()` for existing callers.
- **Rationale**: Satisfies the owner decision in `spec.md` ("The finfocus version field uses a new `version.Version` type") with zero breaking changes across `cmd/` and `internal/`.
- **Alternatives considered**:
  - Replacing `GetVersion() string` with `Version`: rejected because it would cause unnecessary churn across existing CLI, analyzer, and plugin SDK callers.

## 5. CLI Command, Flags, Output Formats, and MCP Exclusion

- **Decision**: Add `NewCostPushCmd()` in `internal/cli/cost_push.go` and register it in `newCostCmd()` (`internal/cli/root.go`).
  - Inherit persistent `--stack` and `--profile` from `cost`, plus global `--dry-run` (`dryRunRequested(cmd)`), `--format`, and `--project-dir` from root/`ax-go`. Do not register a duplicate local `--dry-run` flag.
  - Register local `--output` (`text` default, `json`), validated up front via `resolveOutputFormat` so invalid values fail with exit code 2 before loading state; add a case to `internal/cli/output_validation_test.go`.
  - Explicitly omit `--pulumi-json`, `--pulumi-state`, and `--terraform-state` (FR-003).
  - Add `{path: []string{cmdNameCost, "push"}, reason: ...}` to `mcpExcludedCommands` in `internal/cli/mcp.go`, add `"cost_push"` to `internal/cli/mcp_test.go`, and regenerate `internal/cli/testdata/mcp/tools.golden`.
- **Rationale**: Aligns `cost push` with sibling `cost` subcommands (`cost history prune`, `cost forecast`), `ax-go` global `--dry-run`/`--format json` conventions, and the repo's MCP exclusion golden-file test.
- **Alternatives considered**:
  - Putting `push` at the root (`finfocus push`): rejected because the spec specifies `finfocus cost push` and all cost operations live under `cost`.

## 6. Dashboard Opt-In, Pre-Preview Snapshot, and Multi-Stack Propagation

- **Decision**:
  - Add root-local `--allow-push` boolean flag (default `false`) to `registerWebFlags` and `webCompanionFlags` in `internal/cli/web.go`, propagate `AllowPush bool` through `webui.Options` and `Server.AddStack` child servers (`internal/webui/stacks.go`), and regenerate `internal/cli/testdata/schema-root.golden.json`.
  - In `internal/cli/web_data.go`, capture an immutable deployed-state snapshot (`deployedRows`, `deployedDateRange`, `deployedStackVersion`, `deployedStackRef`, `deployedSession`, `deployedUsageProfile`, `pushEligible`, `pushIneligibleReason`) when the initial state-only pipeline finishes — before `commitPreview` overwrites `Session.rows` with pending preview changes.
  - Mark the session push-ineligible (button hidden/disabled and HTTP endpoints returning 409 `push_unavailable`) when the stack is outside Pulumi Cloud, when fed by `--pulumi-json`/`--pulumi-state`/`--terraform-state`, or when `--filter`, `--from`/`--to`, or `--adapter` was supplied. When `--allow-push` is false, hide the control and reject HTTP push calls with 403 `push_disabled`.
- **Rationale**: Prevents preview edits from leaking into published deployed-state costs (FR-003), enforces opt-in dashboard publishing (FR-020), and keeps multi-stack `/s/<name>/` tabs consistent.
- **Alternatives considered**:
  - Re-running the entire overview pipeline on dashboard push click: rejected as the primary path because it adds tens of seconds of redundant plugin queries on a stack already gathered (hurting SC-007) and requires re-prompting/re-opening plugins; retaining the pre-preview snapshot while re-checking `GetStack` version/in-flight status immediately before writing is fast and safe.

## 7. Documentation & Bundled Agent Skills

- **Decision**:
  - Regenerate CLI reference pages via `make docs-cli` (`docs/src/content/docs/reference/cli/finfocus_cost_push.md`, `finfocus_cost.md`, `finfocus.md`) and update `docs/src/content/docs/reference/cli-commands.md` plus overview/web-ui user docs covering tags, `finfocus-cost` annotation, required permissions, Pulumi Cloud console non-visibility, annotation non-deletability, and `--web --allow-push` credential/`--trusted-proxy` implications (FR-024).
  - Update bundled cost-workflow skills in `agent-skills/cost-check/` and `agent-skills/cost-drift/` (and verify `internal/cli/cost_skills_test.go` passes) so agents know annotation kind `finfocus-cost` and source `finfocus` (FR-025).
- **Rationale**: Satisfies Constitution Principle IV (Documentation Integrity) and FR-024/FR-025 without touching unrelated plugin-dev skills.
- **Alternatives considered**:
  - Hand-writing CLI reference markdown: rejected because `make docs-cli` generates canonical Cobra reference docs checked by CI.
