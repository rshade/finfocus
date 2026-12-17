# Feature Specification: Project Unchanged Resources from the Bill

**Feature Branch**: `2282-billed-projection`
**Created**: 2026-12-13
**Status**: Draft
**Input**: GitHub issue #2479. An existing resource that is not changing
should project from its bill, not from list price. List price stays the
basis for a new resource and for a change that moves the price.

## Clarifications

### Session 2026-12-14

- Q: An update whose list price changes, with the billed basis on → A: Pure
  list price, because the projection cannot know whether the discount
  applies to the new shape.
- Q: Default basis and the minimum complete billed days → A: Default stays
  list, so a resource-level bill query stays opt-in. The minimum is 2
  complete billed days. Cost Explorer shows 95% of a typical customer's
  cost within 24 hours of usage, and resource-level daily data covers only
  the past 14 days, so two closed days is the smallest rate that is not a
  single lagged day.
- Q: An unchanged row that no plugin can list-price, when the billed basis
  is on and two complete days exist → A: Show the billed rate alone. If
  that lookup also fails, the row stays unpriced and the failure is shown.
- Q: A replacement's projection basis → A: List price. The new cloud
  identifier has no bill. The old identifier is kept only to find the
  removed resource.
- Q: How far ahead a commitment end date warns → A: 90 days, once the
  pricing plugin returns an end date. Until then the projection only names
  the commitment.
- Q: Do Overview totals and `cost push` use the billed rate → A: Yes. They
  follow the same basis choice as projected cost.
- Q: How do Overview, Forecast, `cost push`, and the dashboard receive the
  basis choice → A: A `cost.projected.basis` setting (`list` or `billed`,
  editable on the Config page and with `config set`) that every surface
  reads, and a `--basis` flag on `cost projected`, `cost forecast`,
  `overview`, `cost push`, and the root command for `--web` that overrides
  it for one run. An invalid saved value is reported, never guessed.
- Q: Does the first basis release build the dated commitment warning →
  A: Yes. Core asks plugins that serve contract commitments for them and
  warns when a commitment that a billed rate depends on ends inside 90 days.
  It is tested against a fake plugin until a pricing plugin returns them.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - A preview can be matched to a bill (Priority: P1)

A user runs a projected-cost comparison on a Pulumi preview. Resources that
already exist carry the same cloud identifier and ARN that the deployed
state already exposes, including resources the preview reports as unchanged
or updated. A brand-new resource has no prior cloud identifier. A
replacement keeps the old identifier apart from the new one, so the new
resource is not treated as the thing that was billed.

**Why this priority**: Nothing else in this feature can use a bill. State
already carries these identifiers. Preview rows do not, so an unchanged
resource in a preview cannot be found in billing data.

**Independent Test**: Map a preview that contains an unchanged resource, an
updated resource, a create, and a replacement. The unchanged and updated
rows expose the cloud identifier and ARN from the deployed resource. The
create exposes none. The replacement exposes the old identifier separately
from any new one.

**Acceptance Scenarios**:

1. **Given** a preview of an unchanged resource whose state has a cloud
   identifier and an ARN, **When** projected cost loads that preview,
   **Then** the row carries both, matching the deployed-state row.
2. **Given** a preview create, **When** the row is mapped, **Then** it has
   no prior cloud identifier and no ARN copied from another resource.
3. **Given** a replacement, **When** the row is mapped, **Then** the
   identifier of the resource being replaced is available as the prior
   identity and is not stored as the new resource's cloud identifier.
4. **Given** a Terraform plan, **When** it is mapped, **Then** its existing
   cloud identifier and ARN behavior is unchanged.

---

### User Story 2 - Unchanged work projects from the bill (Priority: P1)

A user who opts in sees a monthly projection taken from the bill for every
resource that already exists and whose list price is not moving. An
unchanged EC2 instance covered by a Savings Plan or Reserved Instance
projects at the billed rate, not the on-demand list price. A new resource,
a replacement, and an update that changes the list price stay on list price.

**Why this priority**: This is the decision the issue exists to make. List
price ignores discounts and real usage once a bill exists.

**Independent Test**: With the billed basis turned on, price a plan that
mixes an unchanged discounted instance, a create, a replacement, and an
update that changes instance size. Only the unchanged instance uses the
billed monthly rate. The others use list price. Overview totals and
`cost push` use that same choice. With the basis left at list, every row
uses list price, as today.

**Acceptance Scenarios**:

1. **Given** the billed basis is on, and an unchanged resource has enough
   complete billed days, **When** the user runs projected cost, **Then**
   both sides of that row use the billed monthly rate and the change is
   zero.
2. **Given** an update whose list price before and after are equal and both
   priced without error, **When** the billed basis is on, **Then** that row
   uses the billed monthly rate on both sides.
3. **Given** a create, a replacement, or an update whose list price
   changes, **When** projected cost runs, **Then** those rows stay on list
   price.
4. **Given** the basis is list, **When** projected cost runs, **Then**
   every row stays on list price and no resource-level bill is queried.
5. **Given** a delete, **When** the billed basis is on and the removed
   resource has at least two complete billed days, **Then** its before side
   may use the billed rate.
6. **Given** the billed basis is on, **When** Overview totals or
   `cost push` are produced from that same projection, **Then** they use
   the same billed and list amounts as projected cost, not a second rule.

---

### User Story 3 - The user can see which basis a number used (Priority: P2)

Each projected row says whether its amount is list price or billed, and a
billed row names the billed window. A total that adds the two bases says
that it mixes them. The same labels appear in the table, JSON, the
terminal UI, and the web Forecast view.

**Why this priority**: A mixed total is easy to misread. The label is what
makes the opt-in result trustworthy.

**Independent Test**: Run one projection that contains both bases and read
the table, JSON, terminal UI, and Forecast view. Each row names its basis.
The total says the bases are mixed.

**Acceptance Scenarios**:

1. **Given** a billed row, **When** any of those four surfaces renders it,
   **Then** the basis reads billed and the window is shown.
2. **Given** a list-price row, **When** it is rendered, **Then** the basis
   reads list.
3. **Given** a total of both bases, **When** it is rendered, **Then** the
   total says the bases are mixed.
4. **Given** every row is list price, **When** the total is rendered,
   **Then** it does not claim a mix.

---

### User Story 4 - A commitment is named, not treated as permanent (Priority: P3)

When a billed rate comes from a Reserved Instance or Savings Plan, the
projection says so, and says the rate can change when that commitment ends.
A later phase, once the pricing plugin can return commitment end dates,
warns when that end falls inside the next 90 days.

**Why this priority**: The billed rate is only as durable as the commitment.
The note is required. The dated warning waits on the plugin.

**Independent Test**: A billed result that carries a commitment identifier
renders the note. A billed result with no commitment identifier does not.
No end date is invented.

**Acceptance Scenarios**:

1. **Given** billed rows that carry a commitment identifier, **When** the
   projection is shown, **Then** it says the rate is billed under that
   commitment and may change when the commitment ends.
2. **Given** billed rows with no commitment identifier, **When** the
   projection is shown, **Then** no commitment note appears.
3. **Given** the plugin has not returned an end date, **When** the
   projection is shown, **Then** no expiry date is displayed.

### Edge Cases

- Today, and any day the provider still marks estimated, is dropped before
  the billed rate is computed. Only complete billed days count.
- The billed amount is scaled to a 730-hour month so a billed row and a
  list-price row can be added.
- Fewer than two complete billed days leaves the row on list price.
- A billed lookup that fails leaves that row on list price when a list
  price exists, and records the failure. It does not zero the row. When no
  list price exists either, the row stays unpriced and the failure is shown.
- A resource created inside the billed window does not invent days before
  it existed.
- List-price results used by estimates, cost history, the policy pack, and
  the projected cache stay list price. Adopting a billed rate there would
  change results that are not a plan comparison.
- The policy pack is unchanged. It has no operation and no cloud identifier.
- Plugin work that marks a bill as billed, returns a commitment identifier,
  or returns commitment end dates belongs to the pricing plugin. Core uses
  those fields when they are present and does not require them for list
  price.
- Overview drift compares the month-to-date trend with the projected amount
  the row shows, so under the billed basis it measures change against the
  recent bill and is usually small. `cost anomalies` declares no basis and
  stays on list price. The web Anomalies view reads the dashboard's rows,
  so `--web --basis billed` measures its drift against the billed rate.
- Only commands that offer `--basis` read `cost.projected.basis`. A saved
  value other than `list` or `billed` is a configuration error for every
  `cost` command, as an invalid `cost.profile` is.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: A Pulumi preview row for an existing resource MUST carry the
  same cloud identifier and ARN the deployed state already carries for that
  resource.
- **FR-002**: A create MUST NOT receive another resource's cloud identifier
  or ARN. A replacement MUST keep the replaced resource's identifier as
  prior identity, not as the new resource's cloud identifier.
- **FR-003**: Users MUST be able to choose a projected basis of list or
  billed. The default MUST be list. A row MUST leave list price only when
  at least two complete billed days exist.
- **FR-004**: With the billed basis on, a row that is unchanged, or an
  update whose list price is the same before and after and both sides
  priced without error, MUST use the billed monthly rate on both sides when
  at least two complete billed days exist. The shown change is zero.
- **FR-005**: A create, a replacement, and an update whose list price
  changes MUST stay on list price. The update stays on list price because
  the projection cannot know whether the discount applies to the new shape.
- **FR-006**: A delete's before side MAY use the billed rate when the billed
  basis is on and at least two complete billed days exist.
- **FR-007**: The billed monthly rate MUST be computed from complete billed
  days only, excluding today and days the provider still marks estimated,
  and scaled to a 730-hour month.
- **FR-008**: An unchanged or price-stable row that no plugin can list-price
  MUST show the billed rate alone when the billed basis is on and at least
  two complete billed days exist. If that lookup fails, the row MUST stay
  unpriced and the failure MUST be shown.
- **FR-009**: Every projected row MUST name its basis, list or billed. A
  billed row MUST name the billed window. A total that adds both bases MUST
  say so. Table, JSON, the terminal UI, Forecast, and Overview MUST show
  the same labels and the same amounts.
- **FR-010**: When billed rows carry a commitment identifier, the projection
  MUST say the rate is billed under that commitment and may change when it
  ends. When the plugin also returns an end date inside the next 90 days,
  the projection MUST warn. It MUST NOT invent an end date.
- **FR-011**: Choosing list MUST NOT query a resource-level bill. Estimates,
  cost history, the policy pack, and the projected cache MUST keep today's
  list price.
- **FR-012**: A failed billed lookup MUST keep the list price for that row
  when a list price exists, and MUST surface the failure. It MUST NOT
  replace the row with zero.
- **FR-013**: Overview totals and `cost push` MUST use the same basis choice
  and the same row amounts as projected cost. They MUST NOT keep a separate
  list-price total while projected cost is billed.

### Key Entities

- **Projected basis**: list or billed, plus the billed window when the basis
  is billed. One basis per projected row.
- **Billed monthly rate**: the resource's complete billed days, scaled to a
  730-hour month. Not a partial day and not an estimated day.
- **Prior cloud identity**: the cloud identifier and ARN of a resource that
  already exists, used only to find its bill. Distinct from the identifier
  of a resource a replacement will create.
- **Commitment note**: a statement that a billed rate depends on a named
  commitment, without an end date until the plugin supplies one.

## Web UI Fit *(mandatory)*

- **Disposition**: Extends Forecast and Overview. Story 1 has no web surface
  of its own: identifiers are inputs to pricing, not a new page. `cost push`
  publishes the same amounts and is not a separate page.
- **Web data**: Each Forecast row, and each Overview projected amount, needs
  the same basis label, billed window, amount, and commitment note the CLI
  shows. A mixed total needs the same mix sentence. The page computes none
  of these.
- **Layout fit**: Basis and window sit with the existing amount columns in
  the Forecast table and the Overview projected column. The mix sentence
  sits with the existing total. The commitment note sits in the row detail,
  with other pricing notes.
- **Additions**: The basis label, the window, the mix sentence, and the
  commitment note. No new view.
- **Render evidence**: Rendered with Playwright on 2026-12-14 from
  `finfocus --web --basis billed` against a three-instance state and a
  throwaway fixture plugin (list price, billed day buckets, a commitment
  ending in 45 days, one failing bill lookup). Overview: the projected column
  tags the two billed rows `billed` and leaves the list row untagged, the
  totals show "Total mixes bases: 2 billed, 1 list price." and "Billed rate
  unavailable for 1 resource; list price applies.", and the row detail shows
  the Basis line (window and day count) and the commitment note with its
  90-day warning. Forecast: the totals show "Basis: mixed" and the mix
  sentence, and the Warnings panel carries the commitment warning. Every
  string matched `cost projected`, `overview`, and `cost forecast` output for
  the same input. The Forecast table rows are months, not resources, so the
  per-resource basis lives in the Overview detail and the forecast warnings.
- **Follow-up issue scope**: UX only (layout, rendering, interaction, copy,
  accessibility). No engine, API, redaction, or data-shape work.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: On an opted-in projection, every unchanged resource with at
  least two complete billed days shows the billed monthly rate, and a
  reviewer can match that rate to the bill divided into a 730-hour month.
- **SC-002**: With the basis left at list, a projection of the same stack
  matches today's list-price projection for every row, including Overview
  totals and `cost push`.
- **SC-003**: In a fixture with one billed row and one list-price row, all
  four surfaces name both bases and the total says the bases are mixed.
- **SC-004**: A preview of an existing resource exposes the same cloud
  identifier and ARN as its deployed-state row in a single run, with no
  extra user step.
- **SC-005**: A billed row that carries a commitment identifier shows the
  commitment note in the same run. A row without one does not.

## Assumptions

- The default basis stays list. The timing answer fixed the minimum, not
  the default. Resource-level bill queries cost money and need credentials,
  so they run only when the user selects billed.
- Two complete billed days is the minimum because Cost Explorer shows 95%
  of a typical customer's cost within 24 hours of usage
  (AWS Cost Management, "Understanding field timing with Prioritize
  timeliness"), and resource-level daily data covers the past 14 days and
  becomes available within 48 hours of being enabled
  (AWS Cost Management, "Resource-level data at daily granularity").
- A replacement stays on list price. The prior identifier is kept only so
  the old resource can still be found.
- The dated commitment warning waits until the pricing plugin returns an
  end date. The horizon is 90 days.
- Overview totals and `cost push` follow the same basis choice as projected
  cost. Forecast does too.
- The word for this rate is "billed". "Run-rate" remains the name for list
  price times current usage.

## Out of Scope

- Implementing billed provenance, commitment identifiers, estimated-day
  flags, or commitment end dates in a pricing plugin.
- Switching the policy pack, estimates, cost history, or the projected
  cache onto a billed rate.
- Choosing a billed rate for a replacement, or adding a list-price delta
  on top of a billed rate when the list price changes.
