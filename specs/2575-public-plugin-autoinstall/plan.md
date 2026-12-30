# Implementation Plan: Opt-in install of public pricing plugins

**Branch**: `2575-public-plugin-autoinstall` | **Date**: 2026-12-30 | **Spec**: [spec.md](./spec.md)
**Input**: Feature specification from `/specs/2575-public-plugin-autoinstall/spec.md`

## Summary

Add an opt-in switch that, on projected cost, actual cost, estimate, and
overview (including `finfocus --web`), installs the public pricing plugins
the loaded plan needs. The switch is off unless the user sets
`--auto-install`, `FINFOCUS_AUTO_INSTALL`, or `plugin_host.auto_install`.
Candidates come from `auto_install` on the embedded catalog, set only on
`aws-public` and `azure-public`. Install uses `registry.Installer` with
`CatalogOnly` and a required checksum file. The analyzer and every other
plugin open stay unchanged. With the switch off, overview still starts
plugins in parallel with plan load.

## Technical Context

**Language/Version**: Go (toolchain pinned in `mise.toml`)
**Primary Dependencies**: Cobra CLI, existing `internal/registry.Installer`,
embedded `internal/registry/registry.json`, `internal/config` two-tier config
**Storage**: Existing plugin directory. No new store.
**Testing**: testify (`require` / `assert`). `go test` on `internal/registry`,
`internal/config`, and `internal/cli`. No live GitHub download in unit tests.
**Target Platform**: Linux, macOS, and Windows, through the existing installer
**Project Type**: CLI plus the web dashboard that already calls overview
**Performance Goals**: With the switch off, no added download and no change
to overview's overlapping plugin start. With it on, one catalog install per
missing public plugin before pricing.
**Constraints**: Never `SkipChecksum`. Never install a credentialed plugin.
Never guess a provider-to-plugin map in Go. A bad environment value exits 2.
A failed download does not change the pricing command's exit status.
`internal/webui` must not import `cli`, `registry`, or `pluginhost`.
**Scale/Scope**: Two catalog marks today. One install decision per provider
in the plan.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

- [x] **Plugin-First Architecture**: Selection is catalog data. Core only
  decides coverage and calls the existing installer. No pricing logic moves
  into core.
- [x] **Test-Driven Development**: Registry selection, config resolution, and
  the CLI installer are tested before the call sites. Overview behavior is
  covered with the existing `openPlugins` seam plus an install seam.
- [x] **Cross-Platform Compatibility**: No new process or path rules. The
  installer already owns layout and checksums.
- [x] **Documentation Integrity**: Getting started, setup help (then
  `make docs-cli`), the config schema, `CONTEXT.md`, and a short `CLAUDE.md`
  rule.
- [x] **Protocol Stability**: No finfocus-spec change.
- [x] **Implementation Completeness**: No TODO and no stub. A provider with
  no marked plugin is a defined no-op.
- [x] **Persistence Model**: No new store. Installed plugins use the existing
  plugin directory. `CONTEXT.md` records the opt-in download.
- [x] **Web Parity**: Spec has Web UI Fit. `contracts/http-api.md` names
  `(*OverviewPipeline).Run` and `(*webui.Server).handlePluginCatalog` →
  `PluginCatalog`. No new route and no web-only engine logic. The follow-up
  is the status-line sentence.
- [x] **Quality Gates**: `make validate`, `make test`, `make test-race`,
  `make lint`, `make docs-lint`, and `make docs-vale-branch` before the pull
  request.
- [x] **Multi-Repo Coordination**: None. `finfocus-action` stays out of scope.

**Violations Requiring Justification**: None.

Post-design re-check: the same gates hold. Delaying overview's plugin open
only while the switch is on does not add a store, a protocol field, or a
web-only path.

## Project Structure

### Documentation (this feature)

```text
specs/2575-public-plugin-autoinstall/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── cli.md
│   └── http-api.md
└── tasks.md
```

### Source Code (repository root)

```text
internal/registry/
├── autoinstall.go          # SelectPublicPlugins and coverage
├── autoinstall_test.go
├── entry.go                # AutoInstall on RegistryEntry
├── registry.json           # marks on aws-public and azure-public
└── custom_index.schema.json

internal/config/
├── config.go               # PluginHostConfig.AutoInstall, set/get
├── descriptor.go           # KnownSettings
├── view.go                 # defaultValue
├── weblogs.go              # pattern only; new resolver sits beside it
└── autoinstall.go          # ResolveAutoInstall

internal/cli/
├── autoinstall.go          # resolution, messages, installer wrapper
├── autoinstall_test.go
├── root.go                 # persistent --auto-install
├── cost_projected.go       # ensurePlugins plus parser reopen
├── parse_projected.go
├── cost_actual.go
├── cost_estimate.go
├── overview_pipeline.go    # delay open only when the switch is on
└── setup.go                # Long help

docs/src/content/docs/
├── getting-started/quickstart.md
├── getting-started/installation.md
├── schemas/config-schema.json
└── reference/cli/          # regenerated by make docs-cli

CONTEXT.md
CLAUDE.md
```

**Structure Decision**: Selection stays in `internal/registry` so it can be
tested without a command. The CLI owns when to call it, the stderr lines,
and the installer options. Config owns the three-way switch. The web
dashboard changes nothing of its own: `finfocus --web` already runs
`OverviewPipeline.Run`.

## Complexity Tracking

No constitution violation.
