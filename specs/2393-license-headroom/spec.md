# License headroom in overview

Issue #2393, 2026-12-30

## User scenarios and testing

### US1 (P1) Compare monthly prices

A stack owner runs overview with a pricing plugin alone. For each included
license, show its resource, the reported license charge when known and how
much the owner could save by bringing a license. Omit spare capacity.

### US2 (P2) Check spare capacity

With an entitlement source, the owner sees reported available units by
source and metric next to matching resources. Eligibility remains a decision
for the owner. A source failure leaves the price comparison usable.

## Requirements

- FR1 Group counted, non-deleting, license-included projections by publisher,
  product and edition. Show only positive differences between two reported
  monthly prices. Never adjust totals or infer eligibility.
- FR2 Require publisher and product. Match all three fields case-insensitively,
  including an empty edition only against an empty edition. Read all pages each run.
  Keep unknown availability distinct from zero. Never persist entitlements.
- FR3 Omit empty sections in table, JSON and dashboard responses.

## Web UI Fit

Extend the Overview view below the stack totals with the same stack-wide
groups. Show source and metric alongside available units. Keep the existing
resource details and filters. #2785 adds the panel: one entry per license with
its availability, then a table of resources and prices.

## Success criteria

Golden output covers both plugin configurations. The same rows produce
identical groups in CLI JSON and the web query. No license data leaves
existing output unchanged.

## Render evidence

On 2026-12-30, TestWebUIOverviewPresentation passed in Chromium with
active and updated resources. The existing overview has room for a
stack-wide section below totals. The query parity test covers the new
data. The browser fixture had no license source at the time.

For #2785, TestWebUIOverviewLicenses renders the panel from fixture plugins
that report licenses and entitlements. It covers light and dark schemes from
1440 to 320 pixels wide, keyboard use, and a filtered table.
