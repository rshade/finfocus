# Tasks: Run finfocus-spec Conformance Suite from CLI

- [x] T001 Inspect `finfocus-spec@v0.8.7` runner API and existing `internal/conformance` / `internal/cli/plugin_conformance.go`
- [x] T002 Add `CategorySpec`, `SpecLevel`, and `SuiteReport.SpecLevel` to `internal/conformance/types.go`
- [x] T003 Implement `internal/conformance/spec_suite.go` (level resolution, `RunConformanceWithConn` wrapper, deterministic result mapping)
- [x] T004 Wire spec suite execution into `internal/conformance/suite.go`
- [x] T005 Update `internal/conformance/certification.go` and `internal/conformance/reporter.go` for `SpecLevel`
- [x] T006 Add `--level` flag and `spec` category support in `internal/cli/plugin_conformance.go`
- [x] T007 Add comprehensive unit and integration tests in `internal/conformance/` and `internal/cli/`
- [x] T008 Update docs and regenerate CLI reference (`make docs-cli`)
- [x] T009 Run `make validate`, `make test`, `make test-race` on changed packages, `golangci-lint` on changed packages, and `make docs-lint`
- [x] T010 Review diff and prepare PR handoff (`PR_MESSAGE.md`, claim retained for user commit)
- [x] T011 Rebase on `finfocus-spec` v0.8.9: add the ownership, SKU price, unit metric, and scoped cost suites, and a test that classifies every capability
- [x] T012 Report `spec_level` only when every check of the level passes, run optional suites without a probe, and add `--level` to `plugin certify`
