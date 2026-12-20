# Contract: Projected basis

The choice is `--basis list|billed`, then `cost.projected.basis`, then
`list` (`resolveProjectedBasis` in `internal/cli/projected_basis.go`). Only
commands that declare `--basis` read it: `cost projected`, `cost forecast`,
`overview`, `cost push`, and the root command for `--web`. Every other
command, including `cost anomalies`, projects list price whatever the
config says. A value other than `list` or `billed` exits 2 before state
loads, and `config validate` reports a saved one.

| Surface | Go method |
| --- | --- |
| `cost projected`, `cost forecast`, web Forecast | `(*engine.Engine).GetProjectedCostDiff` |
| `overview`, web Overview, Overview totals | `engine.EnrichOverviewRows` (each row through `applyOverviewBasis`) |
| `cost push`, dashboard push | `OverviewPipeline.PriceDeployedRows` |
| Basis on an engine | `(*engine.Engine).WithProjectedBasis` |

Web handlers read the rows and strings those methods return. They compute
no rate and no label.

## Rate

From 13 days before today to the settled cutoff (the last UTC midnight at least
48 hours before now), 11 whole UTC days. A UTC day is complete only when the
plugin marks all of its buckets billed: one estimated or unmarked bucket drops
every bucket of that day, and the day a resource was created on is dropped unless
it was created at UTC midnight (`billedEligibleFrom`). An imported resource
keeps the whole window, because its `pulumi:created` is the import time. The
creation time is read from `pulumi:created`, which deployed-state and Overview
rows carry and a preview step does not, so a price-stable update or delete
taken from a plan counts its partial first day. Buckets dated at or
after the cutoff do not count. At least 2 distinct complete days in one currency. The
rate is the mean day times 730 / 24.

Day completeness is the plugin's per-day provenance: a plugin returns one
result per UTC day for a resource lookup and marks each `BILLED` or
`ESTIMATED`. Core cannot see a bucket's span, so
a plugin that returns sub-day buckets must mark a day `ESTIMATED` until every
hour of it is billed. The lookup has the default query timeout; a timeout
keeps list price and is a basis error, but a canceled caller context is the
caller's error. The lookup asks the
actual-cost plugins with `SkipStateEstimate` and per-day observations, so a
state estimate never becomes a bill.

## Eligibility

| Row | Basis |
| --- | --- |
| `same` with a forward cloud id | billed |
| `update` with the same forward and prior id and equal list prices, both priced | billed on both sides; change 0 |
| `delete` | before side billed, found by the prior id |
| `create`, replacement (collapsed or a single `replace` step, even with an equal cloud id), price-moving `update` | list |
| list lookup failed: an error other than `NO_COST_DATA`, or a `NO_COST_DATA` row left by a failed plugin call | list; no bill is read |
| `same` with no list price (`NO_COST_DATA`, no plugin call failed) | billed alone when the bill exists |

One rule (`listPriceFailed`) decides a failed list lookup for both the
projected comparison and Overview. It reads the row's own result and pricing
errors: a priced row never failed, even when a fallback plugin errored before
another priced it, and an empty plugin answer is not a failure.

Overview applies the same rule to Active rows and to price-stable Updating
rows. A failed bill lookup keeps list price, or leaves an unpriced row
unpriced, and is reported apart from pricing errors: `DiffResult.BasisErrors`
(JSON `basisErrors`, table `BILLED RATE NOTES`) and `OverviewRow.BasisError`.
The list-price copy it kept carries `CostResult.BilledRateFailed`
(`json:"-"`), so `cost forecast`, which reads only the costs, lists it under
its warnings (`BilledRateWarning`).
It never marks the row failed or changes the exit code.
A bill from one actual-cost plugin stands when another fails, as in
`cost actual`; the failure is reported only when no bill was found.

## Commitments

A bucket names its commitments through `commitment_discount_id` and the
`ContractCommitmentId` entries of `contract_applied`. End dates come from
`SupplementalDatasetService.GetContractCommitments`, asked only of plugins
that advertise `contract_commitments`, for commitments that overlap the span
from the start of the billed window to 90 days ahead, so one that expired
while the bill was read still has its end date. The answer is kept for the
engine's life, except after a canceled read or an `Unavailable` or
`DeadlineExceeded` failure, which the next lookup retries once
`commitmentRetryDelay` has passed since the scan ended. An end within
90 days sets `endsSoon`. No end date is invented.

## Output

| Field | Where |
| --- | --- |
| `basis`, `billedWindow{from,to,days}`, `commitments[{id,endsAt,endsSoon}]` | each projected cost in JSON and NDJSON |
| `beforeBasis`, `beforeBilledWindow`, `beforeCommitments` | a `cost projected` JSON resource whose before side differs from its after side (a delete's synthetic zero after has no basis); absent when both sides agree |
| `finfocus.basis`, `finfocus.basisNote`, `finfocus.beforeBasisNote`, `finfocus.basisErrors` | `cost projected` JSON; `beforeBasisNote` names a mixed before total |
| `basis`, `basisNote` | `cost forecast` JSON and web Forecast `display`, growth model |
| `baselineBasis`, `baselineBasisNote` | `cost forecast --model arima`: the basis of the baseline series only, since the forecast comes from the spend file |
| `display.basis`, `display.basisNote`, `basisError` | `overview` JSON rows |
| `basisDisplay`, `basisNote`, `basisTag` | `OverviewRowResult` (TUI detail, web Overview; `basisTag` marks the projected cell) |
| `projectedBasis` | push publication and annotation (the requested mode), and each priced resource (its own basis) |
| `effectiveBasis`, `basisNote` | push publication and annotation (`effectiveBasis`): `list`, `billed`, or `mixed`, from the priced rows |
| `finfocus:basis` | stack tag, the effective basis of `finfocus:projected`; removed with it when the total is unavailable |

Overview prints a row's `basisNote` under the row in the table. A preview
that lands after enrichment and changes a billed row's status reprices the row
at list price when the bill no longer applies (`restoreListProjection`).

The strings come from one builder each in `internal/engine/basis_display.go`:
`BasisDisplay`, `CommitmentNote`, `BasisMixNote` (also in
`OverviewTotals.Display().Notes`, with the count of failed bill lookups),
`BasisChoiceDisplay`, `ShownBasis`, and `BilledTag`.
A table or chart line marks a billed amount; an unmarked amount is list
price, so a list-basis table is unchanged.

Overview drift compares month-to-date spend with the projected amount the
row shows, so `Delta = Extrapolated - Projected` holds under either basis.

`GetProjectedCost` does not take a basis. Estimates, history, the policy
pack, and the projected cache keep calling it and stay list price. A billed
row keeps its list result behind the billed one: Terraform projection
history records `DiffResult.ListAfterCosts()` from `cost projected` and
`engine.OverviewListCosts(rows)` (`OverviewRow.ListProjectedCost`) from
`overview`, while budgets follow the amount the row shows.
