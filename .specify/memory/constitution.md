<!--
Sync Impact Report - Constitution v1.10.0 (Damaged Stores That Can't Be Rebuilt)
===============================================================================

Version Change: 1.9.1 → 1.10.0
Change Type: Expanded guidance (MINOR), for #2688

Changes Made:
- Persistence Model, permitted stores: added the daily actuals store, which
  #1862 introduced and this table did not list
- Persistence Model, constraint 4: added a narrow exception. A store whose data
  can't be fetched again is left alone when it is damaged. The rule for every
  other store is unchanged
- No principles renamed, added, or removed; no new sections

Rationale:
- A stored bill can be older than the period a provider still returns, so
  deleting the file can lose it for good

Templates Requiring Updates:
- ✅ .specify/templates/plan-template.md (stock Spec Kit file since v1.9.1; it reads
  its gates from this constitution, so no change required)
- ✅ .specify/templates/spec-template.md (reviewed; no change required)
- ✅ .specify/templates/tasks-template.md (reviewed; no change required)
- ✅ CONTEXT.md (daily actuals entry states the rule)

Follow-up TODOs:
- None

Date: 2026-12-29
-->

<!--
Sync Impact Report - Constitution v1.9.1
Clarified Principles II and VII. The spec, plan, and tasks templates and the
analyze, checklist, and tasks skills are stock Spec Kit files again, so the
rules their local edits carried are stated here: test tasks are mandatory,
unit tests are colocated, the Web UI Fit section has named fields, and every
checklist has a Web Parity category. The amendment process now says that
generated files are not edited.
No principle was added or removed.
-->

<!--
Sync Impact Report - Constitution v1.9.0
Expanded permitted stores for #2619. Caching release versions limits
outbound requests without making commands depend on prior state.
Existing persistence checks in the plan template still apply.
CONTEXT.md documents the cache and opt-out.
-->

<!--
Sync Impact Report - Constitution v1.8.1 (Pulumi Cloud Import Cache)
==================================================================

Version Change: 1.8.0 → 1.8.1
Change Type: Document permitted cache buckets in the existing store (PATCH)

Changes Made:
- Persistence Model: document pulumi_cloud_updates and pulumi_cloud_snapshots
  inside history.db; cache extracted identity and update metadata only
- No principles renamed, added, or removed; no new sections

Templates Requiring Updates:
- ✅ .specify/templates/plan-template.md (existing Persistence Model check applies)
- ✅ .specify/templates/spec-template.md (reviewed; no change required)
- ✅ .specify/templates/tasks-template.md (reviewed; no change required)
- ✅ .agents/skills/speckit-constitution/SKILL.md (reviewed; no change required)
- ✅ CONTEXT.md (documents buckets before implementation)
- Command templates directory is absent; runtime guidance remains consistent

Follow-up TODOs:
- None

Date: 2026-10-27
-->

<!--
Sync Impact Report - Constitution v1.8.0 (Web Parity)
=====================================================

Version Change: 1.7.0 → 1.8.0
Change Type: New principle added (MINOR)

Changes Made:
- Added Core Principle VII "Web Parity": a user-facing CLI feature is not
  complete until its API hook exists, its spec carries a Web UI Fit section,
  and one UX-only follow-up issue is filed
- Added "Web Parity" to Quality Gates

Rationale:
- `finfocus --web` shipped with six views. CLI features that merge without a
  hook force engine or API work into the web follow-up, which then is not a
  UX task and slips
- The web handlers are transport only and call the same Go methods as the CLI
  (docs/src/content/docs/architecture/web-ui.md), so the hook belongs to the
  CLI feature

Templates Requiring Updates:
- ✅ .specify/templates/spec-template.md (Web UI Fit section)
- ✅ .specify/templates/plan-template.md (Web Parity check)
- ✅ .specify/templates/tasks-template.md (Web Parity phase)
- ✅ speckit.tasks, speckit.checklist, speckit.analyze commands in
  .claude/commands, .agents/skills, .kimi-code/skills, .gemini/commands
- ✅ .claude/commands/pick-issue.md (.agents/skills/pick-issue links to it)
- ✅ .github/copilot-instructions.md, .claude/agents/finfocus-product-manager.md
- ✅ CLAUDE.md, AGENTS.md, CONTRIBUTING.md, docs architecture/web-ui.md

Follow-up TODOs:
- None

Date: 2026-10-19

---

Sync Impact Report - Constitution v1.7.0 (Optional Persistence Model)
=====================================================================

Version Change: 1.6.0 → 1.7.0
Change Type: New architectural guidance section (MINOR)

Changes Made:
- Added "Persistence Model" section documenting optional BoltDB stores
- Aligned with CONTEXT.md update that replaced the "stateless" hard no
  with nuanced "optional local persistence" model
- Clarifies: core execution is stateless, persistence is a performance
  and accuracy aid, no command requires prior state to succeed
- Documents three stores: cost cache, resource history, dismissals

Rationale:
- CONTEXT.md was updated to acknowledge existing BoltDB cache and
  planned Resource History Store (#934)
- Constitution must reflect that persistence is permitted as an
  optional aid while core statelessness is preserved
- Prevents confusion about whether cache/history features violate
  architectural boundaries

Templates Requiring Updates:
- ✅ .specify/templates/plan-template.md (Added Persistence Model check)
- ✅ .specify/templates/tasks-template.md (No changes needed)

Follow-up TODOs:
- None

Date: 2026-03-30

---

Sync Impact Report - Constitution v1.6.0 (TUI Visual Verification)
===================================================================

Version Change: 1.5.0 → 1.6.0
Change Type: Expanded guidance (MINOR)

Changes Made:
- Expanded Principle II (TDD) with TUI Visual Verification requirements
- Added golden file snapshot testing requirement for TUI views
- Added TUI Verification quality gate
- Clarified that string-contains assertions alone are insufficient for TUI

Rationale:
- TUI bugs (offset columns, missing data, broken layouts) repeatedly
  escaped string-only test assertions
- Golden file snapshots catch layout regressions that keyword checks miss
- Render-and-inspect workflow catches visual issues before merge

Templates Requiring Updates:
- .specify/templates/plan-template.md (Updated Constitution Check)
- .specify/templates/tasks-template.md (Updated Principle II reference)

Follow-up TODOs:
- None

Date: 2026-03-02

---

Sync Impact Report - Constitution v1.5.0 (Documentation Integrity)
================================================================

Version Change: 1.4.0 → 1.5.0
Change Type: Materially expanded guidance (MINOR)

Changes Made:
- Renamed Principle IV to "Documentation Integrity (Anti-Drift)"
- Added strict requirements for Godoc coverage (80%+)
- Mandated compilable code examples in READMEs
- Required strict function signature matching between docs and code
- Added requirement for SDK package READMEs
- Added requirement for Spec Status Tracking
- Explicitly required documentation validation in CI

Rationale:
- To prevent documentation drift where code evolves but docs lag behind
- Automated validation prevents drift without requiring constant manual vigilance
- Ensures developer trust through verifiable documentation accuracy

Templates Requiring Updates:
- ✅ .specify/templates/plan-template.md (Updated Constitution Check)
- ✅ .specify/templates/tasks-template.md (Updated Principle IV reference)

Follow-up TODOs:
- None

Date: 2026-01-27

---

Sync Impact Report - Constitution v1.4.0 (Documentation Synchronization)
======================================================================

Version Change: 1.3.0 → 1.4.0
Change Type: Expanded guidance (MINOR)

Changes Made:
- Renamed Principle IV to "Documentation Synchronization & Quality"
- Explicitly mandates `README.md` and `docs/` updates concurrently with implementation
- Added rationale regarding documentation drift and single source of truth

Rationale:
- To prevent documentation drift where code evolves but docs lag behind
- Ensures `README.md` and `docs/` are always accurate reflections of the codebase

Templates Requiring Updates:
- ✅ .specify/templates/plan-template.md (Updated Constitution Check)
- ✅ .specify/templates/tasks-template.md (Added Principle IV reference)

Follow-up TODOs:
- None

Date: 2026-01-07

---

Sync Impact Report - Constitution v1.3.0 (Implementation Completeness)
====================================================================

Version Change: 1.2.0 → 1.3.0
Change Type: New principle added (MINOR)

Changes Made:
- Promoted "Implementation Completeness" to Core Principle VI
- Mandates full implementation of code, prohibiting stubs and placeholders
- Forbids TODO comments in committed code
- Requires task list items to be fully implemented before completion
- Enforces that tests MUST exercise real behavior

Rationale:
- Prevents technical debt from stubbed functions and deferred logic
- Ensures AI agents and developers deliver production-ready code
- Maintains high quality standards across the ecosystem

Templates Requiring Updates:
- ✅ .specify/templates/plan-template.md (Added Principle VI to Constitution Check)
- ✅ .specify/templates/tasks-template.md (Added note on Principle VI requirements)

Follow-up TODOs:
- None

Date: 2025-12-23

---

Previous Version - Constitution v1.2.0 (Implementation Completeness & Protocol Updates)
======================================================================================

Version Change: 1.1.0 → 1.2.0
Change Type: Expanded guidance (MINOR)

Changes Made:
- Added "Implementation Completeness" section to Governance
- Forbids stubs, placeholders, and TODO comments in committed code
- Mandates full implementation before marking tasks complete
- Added "Dependency Version Policy" for Pulumi SDK
- Formalized import paths for protobuf types

Rationale:
- Ensures code quality and prevents technical debt
- Resolves compatibility issues with Pulumi SDK v3.210.0+
- Provides clear guidance for Analyzer plugin development

Date: 2025-12-06

---

Previous Version - Constitution v1.1.0 (Quality Gate Enhancements)
====================================================================

Version Change: 1.0.0 → 1.1.0
Change Type: Expanded guidance (MINOR)

Changes Made:
- Added Docstring Coverage quality gate (minimum 80%)
- Enforces Go package and exported symbol documentation
- Added "Linting Protocol" subsection under Quality Gates
- Mandates `make lint` and `make test` before claiming task complete
- Prohibits `.golangci.yml` modifications without approval

Rationale:
- Ensures comprehensive Go documentation for maintainability
- Repeated lint failures in CI/CD from incomplete local verification
- Enforces quality gate compliance at development time
- Prevents wasted CI cycles from preventable lint errors

Date: 2025-11-24
-->

# FinFocus Core Constitution

**Note**: This project was formerly known as "PulumiCost". References to "PulumiCost" in this document are legacy naming and should be read as "FinFocus" throughout.

## Core Principles

### I. Plugin-First Architecture

All cost data sources MUST be implemented as gRPC plugins. The core system
MUST remain provider-agnostic and serve only as an orchestration layer.
Plugins MUST communicate via the protocol buffer definitions in
`pulumicost-spec` repository. Direct provider integrations within core are
forbidden.

**Rationale**: Enables extensibility without modifying core, supports
third-party plugin development, and maintains clear separation of concerns
between orchestration and data sourcing.

### II. Test-Driven Development (NON-NEGOTIABLE)

Tests MUST be written before implementation. All code changes MUST maintain
minimum 80% test coverage. Critical paths (CLI entry points, cost calculation
engine, plugin communication) MUST achieve 95% coverage. Tests MUST pass in
CI before any pull request merges.

`/speckit.tasks` MUST generate test tasks for every user story, ahead of its
implementation tasks. This overrides any generated template or skill that calls
tests optional. Go unit tests are colocated with the source as
`internal/<package>/<name>_test.go`; cross-component tests go in
`test/integration/` and `test/e2e/`. `test/unit/` is retired.

**TUI Visual Verification**: Changes to terminal UI code (`internal/tui/`)
MUST include rendered output verification beyond string-contains assertions:

1. **Render and Inspect**: TUI changes MUST be verified by rendering the
   affected view and inspecting the full output for layout correctness
   (column alignment, section ordering, data population).
2. **Golden File Snapshots**: Key TUI views MUST maintain golden file
   snapshots (`*.golden`) that capture the complete rendered output.
   Layout regressions are caught by diff comparison against these files.
3. **String Assertions Insufficient**: `assert.Contains(output, "keyword")`
   alone does NOT satisfy TUI test requirements. It verifies content
   existence but not layout, ordering, or visual correctness.

**Rationale**: Ensures reliability in cost calculations where accuracy is
paramount. TDD prevents regressions and serves as living documentation of
system behavior.

### III. Cross-Platform Compatibility

All code MUST compile and run correctly on Linux (amd64, arm64), macOS
(amd64, arm64), and Windows (amd64). CI MUST verify cross-platform builds on
every commit. Platform-specific code MUST be isolated and documented.

**Rationale**: Infrastructure teams use diverse operating systems.
Cross-platform support is essential for adoption and prevents vendor lock-in.

### IV. Documentation Integrity (Anti-Drift)

Documentation MUST remain synchronized with implementation and MUST be
verifiable:

- **Godoc Coverage**: All exported functions, types, and methods in Go SDK
  packages MUST have godoc comments. CI MUST verify 80%+ documentation
  coverage.
- **README ↔ Code Sync**: Code examples in README files MUST compile. Function
  signatures, type names, and method names in documentation MUST match exported
  symbols exactly.
- **Semantic Versioning for Docs**: When a documented API changes, the
  corresponding documentation MUST be updated in the same PR.
- **Package Completeness**: Every SDK package with 3+ exported symbols MUST
  have a `README.md`.
- **Doc Validation in CI**: A documentation linter MUST run in CI checking
  markdown link validity, code block syntax, and function signature accuracy.
- **Spec Status Tracking**: Specifications in `specs/` MUST have status
  indicators. Specs missing `plan.md` and `tasks.md` for >30 days SHOULD be
  alerted.

**Rationale**: Documentation drift erodes developer trust. Automated validation
prevents drift without requiring constant manual vigilance. Synchronous updates
ensure the codebase and documentation remain a single source of truth.

### V. Protocol Stability

Breaking changes to protocol buffer definitions MUST follow semantic
versioning. Protocol changes MUST be coordinated across all three
repositories (core, spec, plugin). Backward compatibility MUST be maintained
for at least two minor versions.

**Rationale**: Plugins are developed by third parties. Protocol stability
prevents breaking existing integrations and ensures ecosystem reliability.

### VI. Implementation Completeness

Code changes MUST be complete implementations, not stubs or placeholders.
"Stubbing out" functionality for future implementation is strictly prohibited
in the main codebase.

1. **No TODOs**: TODO comments are FORBIDDEN in committed code. Implement
   the feature fully or track it via a GitHub issue.
2. **No Stubs**: Stub implementations that bypass actual functionality or
   return hardcoded/simulated results where real logic is required are
   FORBIDDEN.
3. **Task Finality**: All task list items in `tasks.md` MUST be fully
   implemented, tested, and verified before being marked as complete `[x]`.
4. **Real Tests**: Tests MUST exercise real behavior and logic. Mocking is
   permitted only for external systems (e.g., cloud APIs, gRPC services)
   as defined in the testing framework.

**Rationale**: Maintains a high standard of code readiness, prevents
technical debt accumulation, and ensures that every merged feature is
genuinely functional.

### VII. Web Parity

A CLI feature that produces user-visible cost data, recommendations,
settings, or plugin state MUST be reachable from the web dashboard
(`finfocus --web`) before it is called complete. Three requirements make that
true, and all three belong to the CLI feature:

1. **API hook**: A handler in `internal/webui` serves the feature. It calls
   the same Go method the CLI command calls and adds no engine logic of its
   own. The spec's contract (`contracts/http-api.md`) names each Go method by
   package-qualified name and the endpoint that calls it. Payloads pass the
   shared redaction rules.
2. **Web UI Fit**: The spec carries a `Web UI Fit` section that places the
   feature in the existing layout (see
   `docs/src/content/docs/architecture/web-ui.md`): an extension of a current
   view or a new view, built from the same slots (heading, controls row,
   status line, summary strip, captioned table). It states the disposition
   (extends a view, new view, or `Not applicable`), the web data in user terms,
   the layout fit, any additions, and the render evidence. The fit is checked
   against a Playwright render of a populated stack. A feature with no web surface
   (for example `analyzer serve`, `mcp-server`) records `Not applicable` and a
   reason in the spec, which review MUST accept before implementation. An
   accepted `Not applicable` exempts the feature from requirement 1, the
   render check, and requirement 3.
3. **UX-only follow-up**: When the CLI feature is complete, file one
   follow-up issue labeled `web-ui`. It covers layout, rendering,
   interaction, copy, and accessibility only. Engine, API, redaction, or
   data-shape work found later is part of the CLI feature, which is then not
   complete.

`/speckit.tasks` MUST generate tasks for the hook, the render check, and the
follow-up issue unless the feature is exempt. `/speckit.checklist` and
`/speckit.analyze` MUST flag their absence. A missing Web UI Fit section is
always CRITICAL; for a feature that is not exempt, so is a contract that does
not name the hook's Go methods. Every checklist for a feature with user-facing
output MUST include a `Web Parity` category, whatever the checklist type, unless
the feature is exempt.

**Rationale**: The web handlers are transport only, so every capability has
one implementation. Shipping the CLI feature without its hook pushes engine
work into a later "UI" ticket, which stops being a UX task and slips.

## Quality Gates

All pull requests MUST pass the following automated checks before merging:

- **Go Tests**: All unit, integration, and contract tests pass with `-race`
  flag
- **Code Coverage**: Minimum 80% overall, 95% for critical paths (enforced
  via CI)
- **Linting**: `golangci-lint` passes with project configuration
  (`.golangci.yml`)
- **Security**: `govulncheck` reports no high/critical vulnerabilities
- **Formatting**: All Go code formatted with `gofmt` and `goimports`
- **Documentation**: Markdown linting passes (`markdownlint-cli2`)
- **Docstring Coverage**: Minimum 80% Go package and exported symbol documentation
- **TUI Verification**: Changes to `internal/tui/` must include golden file
  snapshot tests. Regenerate with `UPDATE_GOLDEN=1 go test ./internal/tui/...`
- **Cross-Platform Build**: Successful compilation on Linux, macOS, Windows
- **Web Parity**: User-facing CLI features have an `internal/webui` hook that
  names its Go methods, a Web UI Fit section in the spec, and a filed
  UX-only `web-ui` follow-up issue (Principle VII)

### Linting Protocol

**Before claiming any task complete**: ALWAYS run `make lint` and `make test`.
Never push code or claim success if either fails.

**DO NOT** modify `.golangci.yml` without explicit approval. The project uses
maratori's golden config v2.5.0 intentionally for strict quality enforcement.

## Multi-Repo Governance

FinFocus (formerly PulumiCost) operates as a three-repository ecosystem:

- **finfocus-core** (formerly pulumicost-core): CLI tool, plugin host, orchestration engine (this repository)
- **finfocus-spec** (formerly pulumicost-spec): Protocol buffer definitions, SDK generation
- **finfocus-plugin** (formerly pulumicost-plugin): Plugin implementations (Kubecost, Vantage, etc.)

**Cross-Repo Change Protocol**:

1. Protocol changes MUST originate in `pulumicost-spec` with version bump
2. Core MUST update dependencies and adapt to new protocol
3. Plugins MUST update to new SDK version with compatibility testing
4. Changes MUST be coordinated via GitHub Project board (project #3)
5. Documentation MUST be updated across all affected repositories

**Dependency Rules**:

- Core depends on spec (protocol definitions)
- Plugins depend on spec (SDK)
- Core MUST NOT depend on specific plugin implementations
- Spec MUST remain independent (no external dependencies)

## Persistence Model

The core execution model is **stateless** — every command MUST produce
correct results without any prior local state. However, finfocus uses
**optional local persistence** (BoltDB) as a performance and accuracy aid.

### Permitted Stores

| Store | Path | Purpose | Delete-Safe? |
|-------|------|---------|-------------|
| Plugin release cache | `~/.finfocus/cache/updates/` | Release versions and check times only | Yes — checked again on demand |
| Cost cache | `~/.finfocus/cache/cache.db` | Avoids redundant plugin queries | Yes — rebuilds on next run |
| Resource history | `~/.finfocus/history/history.db` | Tracks resource identity across billing periods | Yes — accuracy degrades for past periods |
| Pulumi Cloud import cache | `history.db`: `pulumi_cloud_updates`, `pulumi_cloud_snapshots` | Update metadata and extracted identity only; never raw exports or resource properties | Yes — enabled import rebuilds it |
| Daily actuals | `~/.finfocus/history/<project>@<stack>.daily.db` | Keeps one actual cost per resource and UTC day, after the provider stops returning it | No — bills older than the provider's window can't be fetched again. Commands still work without it |
| Recommendation dismissals | `~/.finfocus/dismissed.json` | Persists user dismissal decisions | Yes — dismissals reset |

### Constraints

1. **No command MUST require prior state to succeed.** Deleting all BoltDB
   stores and JSON files MUST NOT cause any finfocus command to error.
   Results may be slower (no cache) or less accurate (no history for
   replaced/destroyed resources), but the command MUST complete.
2. **Persistence is opt-out, not opt-in.** Stores are enabled by default
   for the best user experience. Users MAY disable them via configuration
   (`cost.history.enabled: false`, `cost.cache.ttl_seconds: 0`).
3. **New persistent stores MUST be documented** in both CONTEXT.md and
   this constitution before implementation.
4. **Stores MUST handle corruption gracefully.** A corrupted BoltDB file
   MUST be auto-detected, deleted, and recreated — never causing a
   command failure. **Exception**: a store whose data can't be fetched
   again MUST be left unchanged when it is found to be damaged. A command
   that saves to it as a side effect MUST save nothing, warn, and
   otherwise succeed. The daily actuals store is the only such store; adding
   another requires an amendment.

**Rationale**: Infrastructure CLI tools run in diverse environments
(developer laptops, CI containers, ephemeral runners). Stateless core
execution ensures finfocus works everywhere. Optional persistence rewards
long-running environments with better performance and accuracy without
penalizing ephemeral ones.

## Governance

This constitution supersedes all other development practices and conventions.
All code reviews, pull requests, and architectural decisions MUST verify
compliance with these principles.

**Amendment Process**:

- Amendments require documentation of rationale and impact analysis
- Breaking changes to principles require MAJOR version bump
- New principles or expanded guidance require MINOR version bump
- Clarifications and non-semantic changes require PATCH version bump
- All amendments MUST update this document. Project rules are stated here and
  never edited into the templates, scripts, or skills Spec Kit generates, which
  read this document

**Complexity Justification**:

Any violation of principles MUST be explicitly justified with:

1. Clear explanation of why the principle cannot be followed
2. Description of simpler alternatives considered and rejected
3. Documented plan to remediate in future versions

**Implementation Completeness**:

Code changes MUST be complete implementations, not stubs or placeholders:

1. TODO comments are FORBIDDEN in committed code - implement the feature or
   create a tracked issue
2. Stub implementations that bypass actual functionality are FORBIDDEN
3. All task list items MUST be fully implemented before marking complete
4. Tests MUST exercise real behavior, not simulated/mocked results where
   real implementation is required

**Runtime Development Guidance**:

For day-to-day development conventions, tooling preferences, and
project-specific patterns, refer to `CLAUDE.md` in the repository root. That
file provides operational context while this constitution defines
non-negotiable architectural principles.

## Dependency Version Policy

### Pulumi SDK

When using the Pulumi SDK (`github.com/pulumi/pulumi/sdk/v3`):

- **ALWAYS use v3.210.0 or later** for Analyzer plugin development
- The correct import path for protobuf types is:
  `pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"`
  (NOT `github.com/pulumi/pulumi/sdk/v3/proto/go/pulumirpc`)
- Earlier versions may have different package structures or missing types
- This ensures compatibility with the current Pulumi Analyzer protocol

**Version**: 1.10.0 | **Ratified**: 2025-11-06 | **Last Amended**: 2026-12-29
