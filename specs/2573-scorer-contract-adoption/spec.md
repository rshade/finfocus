# Feature Specification: Scorer contract adoption

**Feature Branch**: `2573-scorer-contract-adoption`
**Created**: 2026-12-28
**Status**: Implemented
**Input**: Issue #2568 and finfocus-spec scorer contract.

## User Scenarios & Testing

### User Story 1 - Score a large stack (Priority: P1)

An operator scores more recommendations than a scorer accepts in one call. FinFocus sends bounded batches and preserves duplicate groups across the run.

**Independent Test**: A scorer advertising a limit of 10 receives 25 recommendations in batches no larger than 10, all in one session.

**Acceptance Scenarios**:

1. **Given** a scorer advertises a limit of 10, **when** 25 recommendations are scored, **then** no call exceeds 10 and all calls use one session and stable pseudonyms.
2. **Given** a scorer rejects an oversized batch with the contract's batch limit error, **when** FinFocus retries, **then** it splits that batch once (a scorer without advertised limits may require more probes during discovery) and leaves other validation failures visible.
3. **Given** a scorer echoes the session, **when** equal duplicate ids arrive in separate batches, **then** they form one group in the result.

### User Story 2 - Explain withheld input (Priority: P2)

An operator limits fields sent to a scorer. The scorer can distinguish fields removed by policy from missing source data.

**Independent Test**: A dry run with an allowlist names every cleared field in `omitted_fields` and contains no values for those fields.

**Acceptance Scenarios**:

1. **Given** an allowlist excludes metadata and resource support lifecycle, **when** scoring runs, **then** each request names both omitted paths.
2. **Given** no allowlist, **when** scoring runs, **then** omitted fields is empty and existing scorer input is preserved.

### User Story 3 - Reuse valid scores (Priority: P3)

An operator repeats a run. FinFocus reuses scores only while the scorer's reported validity and local cache age permit it.

**Independent Test**: A cached score is reused within `valid_for`, refreshed after it, and never reused when the scorer reports zero validity.

**Acceptance Scenarios**:

1. **Given** positive validity, **when** the same recommendation is scored again before it ends, **then** FinFocus reuses its numeric scores.
2. **Given** zero validity or an expired period, **when** the run repeats, **then** FinFocus asks the scorer again.
3. **Given** any model in a scorer's model list changes, **when** the run repeats, **then** an old cached score is not reused.

### Edge Cases

- A legacy scorer has no advertised limit, no session echo, and no validity hint. Its successful scores remain usable.
- A mismatched nonempty session echo invalidates the affected response.
- A per-item scorer error is never cached.
- A cached numeric score never carries a prior duplicate group or backend request id into a new run.
- Policy evaluation remains unset until policy results exist.

## Requirements

### Functional Requirements

- **FR-001**: FinFocus MUST respect a valid scorer limit advertised before the first call and a lower limit returned by the scorer.
- **FR-002**: FinFocus MUST retry a rejected oversized batch only for the contract's specific batch limit error and MUST leave failed items unscored with a warning if retry cannot complete.
- **FR-003**: FinFocus MUST use one fresh session identifier and one pseudonymization key across every batch of a scoring run, and MUST scope duplicate ids to that session only when the scorer echoes it.
- **FR-004**: FinFocus MUST name the paths it clears through the operator allowlist in each request without sending the cleared values.
- **FR-005**: FinFocus MUST key cached numeric scores by the complete scoring input and scorer identity, including all reported models, and MUST cap reuse by the scorer's validity hint and local cache lifetime.
- **FR-006**: FinFocus MUST keep duplicate groups, backend request ids, raw scorer payloads, and per-item errors out of per-recommendation cache entries.
- **FR-007**: FinFocus MUST report all scorer models and backend request ids in the scoring summary for CLI JSON and the web response. Request ids MUST describe this run only.
- **FR-008**: FinFocus MUST accept the sustainability recommendation category through existing recommendation display and scoring paths.
- **FR-009**: FinFocus MUST preserve successful legacy scorer results when new contract fields are absent.
- **FR-010**: FinFocus MUST leave policy evaluation unset until actual policy results are available.

### Key Entities

- **Scoring run**: One recommendation operation, with a fresh session and batch-scoped responses.
- **Scorer identity**: Name, version, primary model, all models, and calibration that identify a score's producer.
- **Cached score**: Numeric signals and an expiration time under a key made from the effective request and scorer identity.

## Web UI Fit

- **Disposition**: Extends the existing Recommendations view.
- **Web data**: The shared recommendation result carries scores and the scoring summary. The web query uses the CLI's scoring method.
- **Layout fit**: Existing recommendations table, detail, and status line display the same scored items and warnings.
- **Additions**: No new view or controls; existing category text accepts sustainability.
- **Render evidence**: Playwright passed the populated web fixture on 2026-12-29 (keyboard_all_views).
- **Follow-up issue scope**: UX only, if a web change is needed after the shared hook and render check.

## Success Criteria

### Measurable Outcomes

- **SC-001**: All 25 recommendations in the limit-10 scenario are sent in batches of at most 10 and share one session.
- **SC-002**: Every field removed by the allowlist appears once in each request's omitted field paths.
- **SC-003**: Repeated runs within and after a scorer's validity period show a cache hit and a fresh scorer call, respectively.
- **SC-004**: A legacy scorer produces the same numeric scores and warning behavior as before this change.
