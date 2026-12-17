# Feature Specification: Vendor Anomalies in Cost Anomalies

**Feature Branch**: `2283-vendor-anomalies`
**Created**: 2026-12-14
**Status**: Implemented
**Issue**: #2379
**Input**: Show the cost anomalies a plugin's vendor detected next to the
anomalies FinFocus detects itself, in `finfocus cost anomalies` and the web
Anomalies view.

## Background

`cost anomalies` (#1590, `specs/1923-cost-anomalies/`) lists two kinds of
anomaly that FinFocus computes itself: `drift` (the month-to-date run-rate
against the projection) and `robust-median` (#1863,
`specs/1925-robust-median-anomalies/`, the latest complete day against the
median of the resource's own earlier days). Cost platforms such as Flexera
detect anomalies of their own and can now send them to FinFocus as
recommendations in the `ANOMALY` category with a typed anomaly detail
(finfocus-spec #690, released in v0.8.0, which this repository already
pins). No such anomaly reaches the anomaly list today.

### Claims in the issue, checked on `origin/main` (158e6707)

| Claim | Verdict |
| --- | --- |
| The anomaly detail a plugin sends is lost when FinFocus reads the recommendation | **Reproduced.** A probe test gave the adapter an `ANOMALY` recommendation with the typed anomaly detail; the converted recommendation had no action detail. |
| `cost anomalies` and the web view read nothing from recommendations | **Reproduced** by reading both callers of the shared selection: they pass only the overview rows and the stored daily series. |
| The category is copied as a string and `ANOMALY` appears in no code | **True, not a defect.** The category name is kept on the recommendation; nothing yet acts on it. |
| The scoring allowlist drops the `ANOMALY` category | **Not reproduced as a defect.** The allowlist only clears fields of the copy sent to the opt-in scorer, and only when the user's own `scoring.field_allowlist` leaves `category` out. The recommendation FinFocus shows keeps its category. This feature adds a test that pins that, and changes no allowlist behavior. |

## User Scenarios & Testing *(mandatory)*

### User Story 1 - See a vendor anomaly on a stack resource (Priority: P1)

A FinOps engineer runs `finfocus cost anomalies` on a stack whose cost
platform flagged a spend spike on one of the stack's databases. The spike
appears in the same list as FinFocus's own anomalies, marked as found by the
vendor and naming the vendor, so the engineer does not have to open the
vendor's console to learn about it.

**Why this priority**: This is the whole point of the feature: one list
instead of two places to look.

**Independent Test**: A fake plugin returns one anomaly recommendation for a
resource in the stack. The table and JSON output list it with method
`vendor`, its source, the vendor's observed and expected cost, the
deviation, and the anomalous window.

**Acceptance Scenarios**:

1. **Given** a plugin returns an `ANOMALY` recommendation with an anomaly
   detail for a stack resource, **When** the user runs `cost anomalies`,
   **Then** the resource appears once with method `vendor`, the plugin's
   source, observed equal to the vendor's observed cost, baseline equal to
   the vendor's expected cost, deviation equal to observed minus baseline,
   and the vendor's window as its period.
2. **Given** the same recommendation, **When** the user asks for JSON or
   NDJSON, **Then** the row also carries the vendor's own detail: the
   recommendation id, detection time, detection method, anomaly type,
   metric, and the vendor's deviation with its unit, unchanged.
3. **Given** the vendor's expected cost is zero, **When** the row is shown,
   **Then** the percent drift is left out of JSON and the table and web page
   show that no percent exists, as for a robust-median row with a zero
   median.
4. **Given** the anomaly is still ongoing (the vendor sent no window end),
   **When** the row is shown, **Then** it says the window is ongoing rather
   than inventing an end date. The CLI table and the web view print
   `ongoing` as the end; JSON keeps `period.end` at the time of the run and
   sets `vendor.ongoing`, so the shape of `period` does not change.

---

### User Story 2 - One row per resource, with a documented winner (Priority: P1)

When FinFocus and the vendor both flag the same resource, the engineer
still sees the resource once, and knows which evidence won.

**Why this priority**: The anomaly list already promises one row per
resource. Adding a third method must keep that promise and say which
method is preferred.

**Independent Test**: Unit tests give one resource a robust-median
candidate, a vendor anomaly, and drift, in every combination, and check the
method of the row that is listed.

**Acceptance Scenarios**:

1. **Given** a resource qualifies for robust-median and has a vendor
   anomaly, **When** the list is built, **Then** the robust-median row is
   listed.
2. **Given** a resource has a vendor anomaly and drift but no
   robust-median row, **When** the list is built, **Then** the vendor row is
   listed.
3. **Given** the vendor reports two anomalies for one resource, **When** the
   list is built, **Then** one vendor row is chosen by the same
   largest-absolute-deviation rule the other methods use.
4. **Given** a vendor anomaly loses to a robust-median row, **When** the
   user reads JSON, **Then** the winning row carries the losing vendor
   anomaly in an "also flagged" list (its source, recommendation id,
   amounts, and window), and the table and web view mark the row as also
   flagged by the vendor. A second vendor anomaly for a resource whose vendor
   row won is attached the same way, so nothing the vendor reported for a
   stack resource is hidden.

---

### User Story 3 - See vendor anomalies that no stack resource owns (Priority: P2)

Vendors often scope an anomaly by billing dimensions (an account, a region,
a service) rather than by one resource. The engineer sees those in their own
group, labelled with the dimensions, so they are not mistaken for stack
resources and do not change how many stack resources were checked.

**Why this priority**: These anomalies are useful context, but they are not
about the stack's resources, so they rank after the per-resource list.

**Independent Test**: A fake plugin returns one dimension-scoped anomaly.
It appears in the separate group with its dimensions; `considered` and the
per-resource list are unchanged.

**Acceptance Scenarios**:

1. **Given** a plugin returns an anomaly with dimensions and no resource,
   **When** the user runs `cost anomalies`, **Then** it is listed in a
   separate group of vendor anomalies outside this stack, with its source,
   dimensions, amounts, and window, and `considered` is unchanged.
2. **Given** a plugin returns an anomaly for a resource that matches no
   stack resource, **When** the list is built, **Then** it joins the
   outside-this-stack group, showing the resource id the vendor reported,
   and `considered` is unchanged.
3. **Given** no plugin returns an anomaly, **When** the user runs `cost
   anomalies` in any format, **Then** the output is byte-for-byte what it
   was before this feature.

---

### User Story 4 - The web Anomalies view shows the same rows (Priority: P2)

The engineer opens `finfocus --web` and the Anomalies view lists the same
vendor rows and the same outside-this-stack group as the CLI.

**Why this priority**: Constitution Principle VII; the web reaches every
user-facing CLI feature.

**Independent Test**: A web handler test with a fake recommendation source
compares `GET /api/overview/anomalies` with the CLI JSON for the same
input.

**Acceptance Scenarios**:

1. **Given** the session's plugins return vendor anomalies, **When** the
   Anomalies view loads, **Then** it shows the vendor rows with their source
   and the outside-this-stack group, with every amount, percent, and period
   formatted on the server.
2. **Given** the scorer is configured, **When** the Anomalies view loads,
   **Then** nothing is sent to the scorer.

---

### Edge Cases

- **No anomaly detail**: an `ANOMALY` recommendation without the typed
  anomaly detail is not guessed from free-form metadata. It is left out and
  counted, and JSON reports the count. A detail without its required window
  start is counted the same way, because the row would have no period; the
  start is never invented.
- **Missing cost**: the vendor may omit the expected cost, the observed
  cost, or both. Such an anomaly is not listed, because its deviation
  cannot be computed or ranked; it is counted with the other skipped
  anomalies, and JSON reports the count by reason.
- **No currency**: the vendor amounts use the recommendation's impact
  currency. With none, the amounts are treated as USD, as forecast already
  treats a blank currency.
- **Units**: vendor amounts are totals over the vendor's window. Drift rows
  are monthly and robust-median rows are one day; the command help and
  docs say so for each method.
- **Vendor deviation**: the vendor's own deviation value may be in standard
  deviations, percent, or a score. It is shown as the vendor sent it, with
  its unit, and is never used as the currency deviation or for sorting.
- **Resource being deleted or unpriced**: a vendor anomaly comes from the
  vendor's billing data, not FinFocus's pricing, so a matched resource that
  is being deleted or whose pricing failed still gets its vendor row. Drift
  and robust-median keep their existing skips.
- **Dismissed anomalies**: dismissal works as for any recommendation
  (`cost recommendations dismiss <id>`); a dismissed anomaly is not listed.
- **Filters**: `--filter` keeps its meaning for stack resources. A vendor
  anomaly whose resource the filter removes is not listed. FinFocus applies
  no filter of its own to the outside-this-stack group, which has no stack
  resource to match; plugins are asked about the filtered resources only, so
  which anomalies they return can still depend on the filter. The plugins are
  asked about exactly the resources the filtered rows list, so `--filter`
  uses the overview's keys (`type`, `status`, `provider`) for both. `--adapter`
  limits which plugins are asked.
- **Recommendation failure**: if asking plugins for recommendations fails,
  `cost anomalies` still lists FinFocus's own anomalies, warns on stderr,
  and records in JSON that vendor anomalies are unavailable. It never fails
  the whole command for it.
- **Cached recommendations**: recommendations cached before this release
  hold anomalies without their detail; they must not be read, or vendor
  anomalies would vanish until the cache expired.
- **Pseudonymized scoring**: when scoring is on, the anomaly detail sent to
  the scorer has its dimension values scrubbed like the other free-text maps
  (a pseudonymized run replaces the resource's raw id and name in them).
  Other dimension values, such as an account id, are sent as the vendor gave
  them, like the commitment scope and the metadata values today.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: FinFocus MUST keep the typed anomaly detail of a plugin
  recommendation (window start and end, detection time, expected and
  observed cost, deviation and its unit, detection method, anomaly type,
  metric, and dimensions) exactly as the plugin sent it, except that a
  dimension whose key is credential-like or starts with `__` is dropped
  where the detail enters FinFocus, by the repository's one key rule.
- **FR-002**: `cost recommendations` JSON MUST show that detail on an
  anomaly recommendation's action detail, as it shows every other action
  detail.
- **FR-003**: `cost anomalies` MUST add method `vendor` for anomalies built
  from plugin recommendations in the `ANOMALY` category that carry the
  anomaly detail. Baseline is the vendor's expected cost, observed is the
  vendor's observed cost, deviation is observed minus baseline, percent
  drift is deviation over baseline when baseline is above zero (left out
  otherwise), the period is the vendor's window, the currency is the
  recommendation's impact currency, and the severity is `warning`.
- **FR-004**: A vendor row MUST name its source (the plugin's reported
  source) and carry the vendor detail listed in FR-001 plus the
  recommendation id.
- **FR-005**: A resource-scoped vendor anomaly MUST be matched to a stack
  resource by the same rule recommendations use to find their resource
  (exact URN, then a cloud ID exactly one resource carries), applied once
  against the whole stack, never against the rows `--filter` left. No
  second matching rule is added.
- **FR-006**: Per stack resource, the listed row MUST be chosen in this
  order: robust-median, then vendor, then drift. Among several vendor
  anomalies for one resource, the largest absolute deviation wins, with the
  existing tie-breaks.
- **FR-007**: Dimension-scoped vendor anomalies, and resource-scoped ones
  that match no stack resource, MUST be listed in a separate
  outside-this-stack group, ordered by absolute deviation, and MUST NOT
  change `considered` or the per-resource list.
- **FR-008**: `ANOMALY` recommendations without the anomaly detail, or
  without both the expected and the observed cost, MUST NOT be listed; JSON
  MUST report how many were skipped for each of those two reasons.
- **FR-015**: Every vendor anomaly for a stack resource that is not the
  listed row MUST be attached to that resource's listed row as an "also
  flagged" entry in JSON and NDJSON, and the table and web view MUST mark
  such a row.
- **FR-009**: With no vendor anomaly, `cost anomalies` output in table,
  JSON, and NDJSON MUST be unchanged, which golden tests pin.
- **FR-010**: The CLI and the web view MUST build the list with one shared
  function, and the web view MUST NOT send anything to the scorer.
- **FR-011**: A failure to fetch recommendations MUST leave FinFocus's own
  anomalies listed and MUST be reported, on stderr for the CLI and in the
  JSON for both surfaces.
- **FR-012**: Recommendation cache entries written before this feature MUST
  NOT be read.
- **FR-013**: When scoring is on, the anomaly detail MUST be sent to the
  scorer with dimension values scrubbed by the existing identifier rule, and
  the scoring allowlist MUST keep its current behavior.
- **FR-014**: The command help, the `cost anomalies` docs, the web API
  reference, and the MCP guide MUST describe the `vendor` method, its
  units, the precedence, and the outside-this-stack group.

### Clarifications

#### Session 2026-12-14

- Q: When a robust-median row wins over a vendor anomaly, what happens to
  the vendor anomaly? → A: It is attached to the winning row as an "also
  flagged" note (JSON and NDJSON), with a marker in the table and web view.
- Q: Where does a resource-scoped vendor anomaly that matches no stack
  resource go? → A: The outside-this-stack group.
- Q: How is a vendor anomaly missing the expected or observed cost
  handled? → A: Not listed; counted among the skipped anomalies.

### Key Entities

- **Vendor anomaly**: one plugin recommendation in the `ANOMALY` category
  with its typed detail: who reported it (source and recommendation id),
  what was evaluated (metric, dimensions or resource), when (window,
  detection time), and how far off it was (expected and observed cost, the
  vendor's deviation and unit).
- **Anomaly row**: the existing per-resource entry, now with a third
  method and, for vendor rows, the vendor detail.
- **Outside-this-stack group**: vendor anomalies that name no stack
  resource, listed apart from the per-resource rows.

## Web UI Fit *(mandatory)*

- **Disposition**: Extends the existing Anomalies view
  (`#/anomalies`, `GET /api/overview/anomalies`).
- **Web data**: The same rows and group the CLI prints: vendor rows in the
  main table with their method and source, the outside-this-stack group
  with its dimensions, and the skipped and unavailable notes. Every amount,
  percent, period (including "ongoing"), and dimension label arrives as
  display text from the server.
- **Layout fit**: Vendor rows sit in the existing captioned table, with the
  method cell naming the source. The outside-this-stack group is a second
  captioned table below it, with the same amount columns plus a dimensions
  column; it is not rendered when empty. The skipped and unavailable notes
  join the status line.
- **Additions**: none beyond the second table.
- **Render evidence**: The current Anomalies view, rendered with Playwright
  against `../finfocus-demo` (stack `dev`) on 2026-12-14 from a build of
  `origin/main` (158e6707): heading, description line, and the status line
  "No anomalies found (0 of 8 resources)." The status line is where the
  skipped and unavailable notes go; the table renders only with rows.
- **Follow-up issue scope**: UX only (layout, rendering, interaction, copy,
  accessibility). No engine, API, redaction, or data-shape work.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: A plugin anomaly for a stack resource appears in `cost
  anomalies` table, JSON, and NDJSON, and in the web view, with method
  `vendor` and its source, in tests with a fake plugin.
- **SC-002**: A dimension-scoped anomaly appears only in the
  outside-this-stack group, and `considered` is the same with and without
  it.
- **SC-003**: Tests cover all seven combinations of robust-median, vendor,
  and drift on one resource, and each lists the row the precedence names.
- **SC-004**: Golden tests show the output without plugin anomalies is
  unchanged in every format.
- **SC-005**: `GET /api/overview/anomalies` minus its display text equals
  the CLI JSON for the same input.
- **SC-006**: Recommendations cached by an earlier release are not read
  after the upgrade.

## Assumptions

- finfocus-spec v0.8.0, already pinned, carries the anomaly detail; no
  dependency bump is needed.
- The vendor row's source is the plugin-reported `source` of the
  recommendation. FinFocus does not record which installed plugin answered
  a recommendation, and this feature does not add that.
- `cost anomalies` asks plugins for recommendations once per run, through
  the same cached path `cost recommendations` uses, for the stack's
  resources. This adds that call's time to the command.
- Dismissed and snoozed anomalies are excluded, as `cost recommendations`
  excludes them by default.

## Out of Scope

- Detecting anomalies in plugins, or a new anomaly RPC (finfocus-spec #315
  keeps anomalies on `GetRecommendations`).
- Sending anomalies to notification destinations.
- Changing the scoring allowlist.
- Recording the installed plugin name on recommendations.
