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

Show the same stack-wide groups on a Licenses page in the header's Reports menu,
beside Carbon and Cluster. Show source and metric alongside available units,
then the resources and prices of each license. A resource opens its detail in
Overview. The Overview totals bar links to the page when the stack has licenses.

This replaces the first plan, a section below the Overview totals. Built that
way for #2785, it took about a third of the window and pushed the resource
table down on every visit, so the owner chose a separate page on 2026-12-30.

## Success criteria

Golden output covers both plugin configurations. The same rows produce
identical groups in CLI JSON and the web query. No license data leaves
existing output unchanged.

## Render evidence

On 2026-12-30, TestWebUIOverviewPresentation passed in Chromium with
active and updated resources. The existing overview has room for a
stack-wide section below totals. The query parity test covers the new
data. The browser fixture had no license source at the time.

For #2785, TestWebUILicenses renders the page from fixture plugins that report
licenses and entitlements. It covers light and dark schemes from 1440 to 320
pixels wide, keyboard use, and opening a resource in Overview.
TestWebUILicensesNone covers a stack with no licenses.
