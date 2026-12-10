# Feature Specification: Before-side sustainability in projected diff JSON

**Feature Branch**: `2281-diff-before-sustainability`
**Created**: 2026-12-10
**Status**: Implemented
**Input**: Issue #2492, "feat(engine): include before-side sustainability in
projected diff JSON"

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Compute a carbon diff from `cost projected` JSON (Priority: P1)

A CI consumer (first: the GitHub Action's `fail-on-carbon-increase` guardrail,
rshade/finfocus-action#194) runs `finfocus cost projected --output json` on a
plan. For every updated, replaced, or deleted resource it needs the carbon
footprint before the change as well as after it, in the units the plugin
reported, so it can compute a carbon difference the same way it computes a cost
difference from `beforeMonthly` and `monthly`.

**Why this priority**: It is the whole feature. The engine already prices the
before side with sustainability; the JSON renderer discards it.

**Independent Test**: Render a diff whose before side carries sustainability
metrics and read `finfocus.resources[].beforeSustainability`.

**Acceptance Scenarios**:

1. **Given** an update whose before and after prices both carry sustainability
   metrics, **When** the diff is rendered as JSON, **Then** the resource has
   `sustainability` (after) and `beforeSustainability` (before), each with the
   plugin's values and units unchanged.
2. **Given** a delete whose baseline price carries sustainability metrics,
   **When** the diff is rendered as JSON, **Then** the resource has
   `beforeSustainability` and no `sustainability`.
3. **Given** a create, **When** the diff is rendered as JSON, **Then** the
   resource has no `beforeSustainability`.
4. **Given** an update whose before side was priced without sustainability
   metrics, **When** the diff is rendered as JSON, **Then** the resource has no
   `beforeSustainability`.
5. **Given** a `same` row whose price carries sustainability metrics,
   **When** the diff is rendered as JSON, **Then** `beforeSustainability`
   equals `sustainability`.
6. **Given** a plan with no sustainability data anywhere, **When** the diff is
   rendered as JSON, **Then** the output is byte-identical to v0.5.15.

### Edge Cases

- A before side with an empty, non-nil metrics map is treated as no data: the
  field is absent, never `{}` and never zero.
- A plan row with operation `same` is priced once and its before side is a
  copy of the after side, as `beforeMonthly` already shows. Decision: it
  carries `beforeSustainability` equal to `sustainability`, so the carbon
  delta is a truthful zero and the rule stays "before side has metrics".
- `finfocus.stack.unchanged[]` rows are priced once, so before equals after.
  Decision: nothing is added to them; a consumer treats them as no change.
- NDJSON already encodes each `DiffEntry` whole, including
  `before.sustainability`; it is unchanged.
- Mixed units across resources are passed through as the plugin sent them.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: `cost projected --output json` MUST include
  `beforeSustainability` (an object keyed by metric name, each value
  `{value, unit}`) on a `finfocus.resources[]` entry whose before-side price
  carries one or more sustainability metrics.
- **FR-002**: The field MUST be copied from the before-side price without
  conversion, renaming, or summing.
- **FR-003**: The field MUST be absent when the before side has no
  sustainability metrics (a create's zero before, or a plugin that returned
  none). Absent means "no data", never zero.
- **FR-004**: Core MUST NOT add a summed carbon total or delta to
  `finfocus.diff`; summing would force core to choose units.
- **FR-005**: NDJSON, table output, and `finfocus.stack.unchanged[]` MUST NOT
  change.
- **FR-006**: The user guide's "Cost diff" section MUST list the new field.

### Key Entities

- **projectedDiffResource**: one `finfocus.resources[]` entry; gains
  `beforeSustainability` next to `beforeMonthly`.
- **SustainabilityMetric**: the existing `{value, unit}` type already used by
  `sustainability`.

### Decisions recorded without clarification

- The `cost-check` agent skill reads no sustainability fields today, so its
  CLI contract and the skill archive are not changed.
- No finfocus-spec change: `CostResult.sustainability` already crosses the
  plugin boundary.

## Web UI Fit *(mandatory)*

Not applicable. The field is part of the machine-readable
`cost projected --output json` document that only `RenderProjectedDiff`
writes, and no web view renders that document: the Estimate and Overview views
read Go view models built from the session snapshot, and the web Carbon view is
the historical carbon report (`POST /api/carbon/actual/query`), not a plan
diff. The feature adds no data the engine did not already compute; it only
stops the JSON renderer from discarding it.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: An update and a delete with before-side metrics carry
  `beforeSustainability` with the plugin's units (unit tests).
- **SC-002**: Projected JSON golden files for fixtures without sustainability
  data are unchanged.
- **SC-003**: `make test`, `make lint`, and `make docs-vale-branch` pass.
