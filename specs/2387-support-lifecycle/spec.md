# Support lifecycle in projected costs

Status: locally implemented. Issue: #2387.
The original design review used 7d351a37. The implementation now targets
ebf37c44, after the v0.5.15 release.

## User stories and acceptance

1. A plan reviewer sees the plugin-reported support phase and next dated change,
   along with the monthly difference when adjacent windows supply both prices.
   Projected and overview footers count each resource once, by its next dated
   transition within 90 days, grouped by destination phase and currency. Missing prices remain unknown.
2. A forecast reader sees a support change on its actual date and the change
   in monthly run rate at the first monthly sample on or after that instant.
   Month zero represents the current price. Growth and user-supplied drivers
   remain separate. The forecast carries the original calendars.
3. A consumer reads the same optional lifecycle on the resource in projected
   JSON and overview JSON. Without a lifecycle, existing output is unchanged.

## Data contract and scope

Core already uses released finfocus-spec v0.8.0. Its projected and estimate
responses contain SupportLifecycle. The existing cost adapter discarded it.
Use the protobuf JSON representation under `supportLifecycle`: optional
`product`, verbatim `version`, enum `currentPhase`, timestamp `asOf`, and
chronological `phases` with `phase`, inclusive `start`, exclusive `end`,
and optional `monthlyCost`. Timestamps are RFC 3339 UTC. Phase names are
`SUPPORT_PHASE_STANDARD`, `SUPPORT_PHASE_EXTENDED`, and
`SUPPORT_PHASE_END_OF_LIFE`. An unspecified reported phase can be omitted.
A zero monthly cost is real. Each cost prices the whole resource in the
resource currency. Consecutive windows may have the same phase.

The adapter uses typed plugin fields. Calendars, product matching, and prices
belong to plugins. Preserve absent dates and prices. Reported phases take
precedence for display. The SDK supplies calendar-based readings when needed.
A future change uses two known touching windows. A gap or unknown price
produces a dated annotation without a monetary adjustment. Never sum absolute
window costs into the primary price or infer a price from notes.

## Web UI Fit

Extend the Overview resource table with a conditional Support column and
show upcoming changes in its totals strip. Forecast shows dated support
changes beside the existing timeline. Both consume server display strings.
The transport contract is in [the HTTP contract](contracts/http-api.md).
