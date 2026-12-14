# Implementation Plan: Implement Recommendations Prompt and Skill

**Branch**: `2282-implement-recommendations` | **Date**: 2026-12-13 | **Spec**: [spec.md](spec.md)
**Input**: Feature specification from `specs/2282-implement-recommendations/spec.md` (issue #2373)

## Summary

Recommendations gain the matched resource's URN and declaration location,
and the CLI JSON gains the plugin's action detail. One engine matcher,
wrapped by a `stackload.Snapshot` method, serves both the CLI and the web.
A playbook embedded in the binary is served over MCP as a resource, with a
prompt that points at it and server instructions on both entry points. The
same text ships as the `implement-recommendations` agent skill, held equal
by a test. The web Recommendations detail gains a "Declared at" row that
shares Overview's display function and frontend helper.

## Technical Context

**Language/Version**: Go 1.27 (module `go.mod`), browser ES modules for the web view
**Primary Dependencies**: `github.com/rshade/ax-go` v0.10.0 (`DeclarePrompt`, `DeclareResource`, `mcp.WithInstructions`), cobra, testify
**Storage**: none new. The recommendation cache (`/recs-v4`) and `dismissed.json` are unchanged.
**Testing**: `go test` with testify, the integration suite (`test/integration`, real binary over stdio and HTTP), frontend `node --test` harness, and `UPDATE_GOLDEN=1` goldens
**Target Platform**: Linux, macOS, Windows CLI
**Project Type**: single Go module with an embedded web UI
**Performance Goals**: location matching is linear in rows plus recommendations; no extra plugin calls or Pulumi invocations
**Constraints**: ax-go caps (template 64 KiB, resource 1 MiB, instructions 8 KiB); `go:embed` cannot reach `agent-skills/`
**Scale/Scope**: about 10 Go files and 4 docs or skill files, plus goldens

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

- [x] **Plugin-First Architecture**: Orchestration and presentation only.
  No provider logic: matching is by URN and cloud ID, which are generic.
- [x] **Test-Driven Development**: research.md R8 lists the tests, which
  are written before the code in tasks.md. No TUI change.
- [x] **Cross-Platform Compatibility**: The paths in `location` are the
  existing `/`-separated relative paths. The skill archive is built with
  `zip -X`. Nothing is OS-specific.
- [x] **Documentation Integrity**: The MCP guide, the recommendations
  guide, the agent-skills README, and CLAUDE.md change in the same PR, and
  `make docs-cli` runs if help text changes.
- [x] **Protocol Stability**: No proto change. JSON additions are optional
  keys.
- [x] **Implementation Completeness**: No stubs. The prompt, resource,
  instructions, and web row are all real.
- [x] **Persistence Model**: No new persistent state.
- [x] **Web Parity**: The spec has a Web UI Fit section.
  `contracts/http-api.md` names `stackload.(*Snapshot).LocateRecommendations`,
  `engine.LocateRecommendations`, and `viewmodel.DeclaredAtDisplay`. See
  Complexity Tracking for the follow-up issue.
- [x] **Quality Gates**: The plan runs `make validate`, `make test`,
  `make test-race`, `make lint`, `make docs-lint`, `make docs-vale-branch`,
  and the integration MCP tests.
- [x] **Multi-Repo Coordination**: none. ax-go v0.10.0 is already in
  `go.mod`. finfocus-spec and plugins do not change.

Post-design re-check: unchanged, all pass.

## Project Structure

### Documentation (this feature)

```text
specs/2282-implement-recommendations/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── cli-json.md
│   ├── http-api.md
│   └── mcp.md
├── checklists/requirements.md
└── tasks.md            # /speckit.tasks
```

### Source Code (repository root)

```text
internal/engine/
├── types.go                          # Recommendation.URN, .Location
├── recommendation_locate.go          # LocateRecommendations (new)
└── recommendation_locate_test.go     # (new)
internal/stackload/
├── recommendations.go                # (*Snapshot).LocateRecommendations (new)
└── recommendations_test.go           # sourcepos fixtures (new)
internal/viewmodel/
├── overview_detail.go                # DeclaredAtDisplay extracted
└── overview_detail_test.go
internal/cli/
├── cost_recommendations.go           # snapshot plumb, annotate, JSON fields, seam
├── cost_recommendations_json.go      # action_detail JSON mirror (new)
├── cost_recommendations_locate_test.go  # command-level test (new)
├── mcp.go                            # mcpOptions, instructions
├── mcp_playbook.go                   # go:embed, declarations (new)
├── mcp_playbook_test.go              # declarations, instructions, drift (new)
├── playbooks/implement-recommendations.md   # embedded playbook (new)
├── cost_skills_test.go               # new skill pins and archive
├── web_data.go                       # web hook call
└── testdata/schema-root.golden.json  # regenerated
internal/webui/
├── handlers_recommendations.go       # declaredAt fields
├── handlers_recommendations_test.go
├── static/declared-at.js             # shared helper (new)
├── static/views/overview.js          # use helper
├── static/views/recommendations.js   # Declared at row
└── frontendtest/                     # harness link and dialog test
agent-skills/
├── README.md
└── implement-recommendations/
    ├── SKILL.md
    ├── references/playbook.md        # == embedded playbook
    └── implement-recommendations.skill
test/integration/mcp_server_test.go   # prompts, resources, instructions
docs/src/content/docs/guides/mcp.md
docs/src/content/docs/guides/recommendations.md
CLAUDE.md
```

**Structure Decision**: single Go module, following the existing package
split. The matcher lives in `engine`, which owns `OverviewRow` and
`Recommendation`. Its snapshot wrapper lives in `stackload`, which owns
the rows. The display string lives in `viewmodel`, and the MCP surface in
`internal/cli` next to the command it describes.

## Complexity Tracking

| Deviation | Why Needed | Simpler Alternative Rejected Because |
| --- | --- | --- |
| Principle VII requirement 3: no UX-only `web-ui` follow-up issue | The owner chose on 2026-12-13 to ship the web UX (the "Declared at" row) in this feature. They explicitly waived the follow-up when `/speckit.analyze` raised it, so a follow-up would have no scope | Filing an empty follow-up issue records work that does not exist |
| The skill declares `Required CLI: finfocus v0.5.15`, although `location` and `action_detail` ship after it | The version test and the repo rule allow only a released version; the playbook already handles a missing `location` or `action_detail` | Declaring an unreleased version fails `TestCostSkillsDeclareSupportedVersion` |
