# Feature Specification: Run finfocus-spec Conformance Suite from CLI

**Feature Branch**: `issue-2578`
**Created**: 2026-12-20
**Status**: Implemented
**Input**: Issue #2578 — `feat(conformance): run the finfocus-spec conformance suite from finfocus plugin conformance`

## User Story

As a plugin author,
I want `finfocus plugin conformance` to run the `finfocus-spec` conformance suite as well as core's checks,
So that one command tells me whether my binary meets the contract, whatever language it is written in.

## Functional Requirements

- **FR-001**: `finfocus plugin conformance` MUST accept `--level none|basic|standard|advanced` (default: `none`).
- **FR-002**: Invalid `--level` values MUST fail with a validation error (exit code 2).
- **FR-003**: `conformance.CategorySpec` (`"spec"`) MUST be added to `AllCategories()` and `IsValidCategory()`, so `--category spec` selects only spec checks.
- **FR-004**: When `--category spec` is passed and `--level` is unset or `none`, the spec suite MUST run at `basic` level.
- **FR-005**: The spec suite MUST reuse a connection opened by the selected core launcher via `plugintesting.RunConformanceWithConn(conn, level, opts...)`, supporting both `tcp` and `stdio` modes. `RunBinaryConformance` MUST NOT be used.
- **FR-006**: When the probe resource is resolved (`--provider`/`--resource-type` or default AWS for plugins advertising AWS or no provider list), pass it via `plugintesting.WithSampleResource`. When the probe is unavailable (plugin lists only non-AWS providers and no probe flags were given), skip the CostSource checks with a single `spec/Suite` `StatusSkip` result explaining why. Optional-service suites need no probe resource and still run.
- **FR-007**: Do NOT pass `plugintesting.WithExpectedName`; core's warning-only name checks remain the single set of name checks (no double reporting).
- **FR-008**: Map each `plugintesting.TestResult` into core's `conformance.TestResult` with `Category: CategorySpec`, canonical `TestName` (`spec/<Name>` for core spec checks, `spec/<service>/<Name>` for optional suites, falling back to `spec/<category>/<Method>` with `#2`/`#3` disambiguation if `Name` is empty), `Status` (`pass`/`fail`), `Error`, `Details`, `Duration`, and `Timestamp`.
- **FR-008a**: Run the fifteen optional-service suites from `finfocus-spec` v0.8.9 (`Run*ConformanceWithConnContext`, including fixture-free `RunCostParseBlackBoxConformanceWithConnContext`) only for capabilities advertised in `GetPluginInfo`. Report unadvertised optional suites as `StatusSkip` under `spec/optional/<service>` with the reason, and exclude `spec/optional/` skips from blocking `Certify()`.
- **FR-009**: Apply `--filter` regex matching to mapped spec `TestResult` names identically to core tests.
- **FR-009a**: `--filter` MUST NOT hide an error that kept spec checks from running, because the selected checks are then missing from the report.
- **FR-009b**: Once the plugin has started, a failed `GetPluginInfo` or a run that reaches `--timeout` MUST still produce the report, with a `spec/Suite` error that gives the reason. Core's checks still run after a failed `GetPluginInfo`. `Unimplemented` is not a failure. A plugin that never starts still ends the command with the start error.
- **FR-010**: Include spec results in table, JSON, and JUnit output, and count spec failures in summary and exit codes.
- **FR-011**: Record `spec_level` on `SuiteReport` and `CertificationReport` only when every CostSource check of the requested level passed. The runner's own `LevelAchieved` never drops below Basic, even when a Basic check fails, so it is not reported after a failure.
- **FR-011a**: `finfocus plugin certify` MUST accept the same `--level` flag (default `none`), so a certification report can record the level.
- **FR-012**: Update CLI help text and plugin development docs. Regenerate CLI reference docs via `make docs-cli`.

## Dependencies

- `github.com/rshade/finfocus-spec` v0.8.9 (provides `TestResult.Name`, all fifteen non-`*testing.T` `Run*ConformanceWithConnContext` runners, and fixture-free `RunCostParseBlackBoxConformanceWithConnContext`).

## Web UI Fit

**Not applicable.** `finfocus plugin conformance` is a plugin-author CLI validation tool that executes an arbitrary plugin binary from disk and runs protocol probes against it. It does not produce stack cost data, recommendations, settings, or dashboard plugin state, so it has no web dashboard surface.

## Acceptance Criteria

- `finfocus plugin conformance --level standard <plugin>` runs core's checks and the spec's Standard checks in both `tcp` and `stdio` modes.
- `--category spec` and `--filter` select spec checks.
- Default run (no `--level`) keeps existing behavior (`none`), preserving exit codes for existing CI users.
- Table, JSON, and JUnit output include spec results, and exit codes count their failures.
- Only one set of name checks (core's warnings) appears in the report.
- `SuiteReport` and `CertificationReport` record `spec_level` when every check of the level passes.
- A test fails when a finfocus-spec bump adds a capability with neither an optional suite nor a CostSource classification.
