# Implementation Plan: Scorer contract adoption

**Branch**: `2573-scorer-contract-adoption`
**Spec**: [spec.md](spec.md)
**Status**: Implemented

## Technical context

Go host in `internal/scoring`; scorer contract from finfocus-spec v0.8.9 already in `go.mod`. Existing recommendations command and web callback share `cli.scoreRecommendations`. Score cache is `internal/engine/cache.Cache`. No protocol change or provider-specific logic is needed.

## Design

1. Parse `GetPluginInfo` metadata in CLI and pass the scorer's advertised limit to `scoring.Options`. Keep the response limit and conservative probe as fallbacks. Split only the contract's `BATCH_TOO_LARGE` error, at most once per rejected batch.
2. Allocate a fresh session id and `identifiers` once per `Score` call. Reuse across requests. Rely on the SDK response validator for mismatched echo; use response-scoped groups when echo is empty and session-scoped groups when echoed.
3. Derive omitted proto paths from the allowlist; include only cleared fields, including supported nested resource fields. Hash the original recommendation with prescribed volatile times excluded, and include identifier mode, omitted paths, requested signals, scorer name/version, primary model, models, calibration, and settings digest.
4. Keep the last scorer identity as a cache lookup hint. Store only numeric scores. Use the underlying cache TTL as local maximum and an embedded expiration for precise `valid_for`; zero validity skips storage.
5. Add models and request ids to `engine.ScoringSummary` and the CLI's summary serializer. The existing web query returns the same summary after redaction. Document the new fields.
6. Exercise generic sustainability category round trips in existing recommendation and scorer paths. Leave policy evaluation unset until policy results exist.

## Verification

Write failing tests on the baseline for sessions, omitted paths, cache validity and model-list changes. Test advertised limits through the CLI plugin metadata boundary. Run targeted tests, `make validate`, `make test`, `make test-race`, `make lint`, docs lint, web parity, and review. Compare CLI and web output where they share scoring results.
