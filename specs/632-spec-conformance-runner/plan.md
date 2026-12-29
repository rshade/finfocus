# Implementation Plan: Run finfocus-spec Conformance Suite from CLI

**Branch**: `issue-2578` | **Date**: 2026-12-20 | **Spec**: [spec.md](spec.md)

## Architecture

Extend `internal/conformance` with spec-suite orchestration and result mapping while keeping all existing core checks untouched:

1. `internal/conformance/types.go`:
   - Add `CategorySpec Category = "spec"` to `AllCategories()` and `IsValidCategory()`.
   - Add `SpecLevel` type (`none`, `basic`, `standard`, `advanced`) with `IsValidSpecLevel()`.
   - Add `SpecLevel SpecLevel` field to `SuiteConfig`.
   - Add `SpecLevel string` (`json:"spec_level,omitempty"`) to `SuiteReport`.
2. `internal/conformance/spec_suite.go`:
   - `shouldRunSpecSuite(cfg SuiteConfig) (plugintesting.ConformanceLevel, bool)` resolves effective level (including defaulting to `basic` when `--category spec` is requested without `--level`).
   - `runSpecSuite(ctx, conn, level, probe, filter, logger)` calls `plugintesting.RunConformanceWithConn` with `WithSampleResource` when probe is available, omits `WithExpectedName`, maps results deterministically, and filters by regex.
   - `mapSpecResults(res *plugintesting.ConformanceResult, filter *regexp.Regexp) []TestResult` maps each `plugintesting.TestResult` into `conformance.TestResult` with unique `spec/<category>/<Method>` names.
3. `internal/conformance/suite.go`:
   - In `Suite.Run`, when `shouldRunSpecSuite` returns true, reuse the selected TCP or stdio launcher to run the spec suite, append mapped results, set `report.SpecLevel`, and include them in `calculateSummary(results)`.
   - Guard against `probeUnavailable` by emitting one `StatusSkip` result `spec/Suite` with `probe.reason`.
4. `internal/conformance/certification.go`:
   - Add `SpecLevel string` (`json:"spec_level,omitempty"`) to `CertificationReport`, copied from `suiteReport.SpecLevel` and displayed in `GenerateMarkdown()` when non-empty.
5. `internal/conformance/reporter.go`:
   - Display `Spec Level: <level>` in `WriteTable` header when `r.SpecLevel != ""`.
6. `internal/cli/plugin_conformance.go`:
   - Add `--level` flag (`none|basic|standard|advanced`, default `"none"`), here and in `internal/cli/plugin_certify.go`.
   - Validate `--level` with `toValidationError` (exit 2).
   - Update `--category` help text and `parseCategories` error message to include `spec`.
   - Update `Long` description and `Example`.

## Testing Strategy

- Unit tests in `internal/conformance/spec_suite_test.go`:
  - `SpecLevel` parsing and validation.
  - `shouldRunSpecSuite` matrix (default none, explicit levels, `--category spec` default basic, category exclusion).
  - `mapSpecResults` (pass, fail, error, duplicate method disambiguation, deterministic ordering, regex filter, nil result).
  - Real `RunConformanceWithConn` execution against an in-process gRPC server (TCP) using `plugintesting.NewMockPlugin` at Basic and Standard levels.
- Update `internal/conformance/types_test.go` for `CategorySpec`.
- Update `internal/conformance/certification_test.go` for `SpecLevel`.
- Update `internal/conformance/reporter_test.go` for table/JSON/JUnit output with spec results and `SpecLevel`.
- Update `internal/cli/plugin_conformance_test.go` for `--level` flag default, validation, and `--category spec`.
- Regenerate CLI reference docs with `make docs-cli`.
