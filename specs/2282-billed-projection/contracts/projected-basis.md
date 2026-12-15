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

The 14 whole UTC days before today. Buckets the plugin marks estimated, and
buckets dated today or later, do not count. At least 2 distinct days in one
currency. The rate is the mean day times 730 / 24. The lookup asks the
actual-cost plugins with `SkipStateEstimate` and per-day observations, so a
state estimate never becomes a bill.

## Eligibility

| Row | Basis |
| --- | --- |
| `same` with a forward cloud id | billed |
| `update` with the same forward and prior id and equal list prices, both priced | billed on both sides; change 0 |
| `delete` | before side billed, found by the prior id |
| `create`, replacement, price-moving `update` | list |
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
that advertise `contract_commitments`. The answer is kept for the engine's
life, except after a canceled read or an `Unavailable` or `DeadlineExceeded`
failure, which the next lookup retries. An end within
90 days sets `endsSoon`. No end date is invented.

## Output

| Field | Where |
| --- | --- |
| `basis`, `billedWindow{from,to,days}`, `commitments[{id,endsAt,endsSoon}]` | each projected cost in JSON and NDJSON |
| `finfocus.basis`, `finfocus.basisNote`, `finfocus.basisErrors` | `cost projected` JSON |
| `basis`, `basisNote` | `cost forecast` JSON and web Forecast `display` |
| `display.basis`, `display.basisNote`, `basisError` | `overview` JSON rows |
| `basisDisplay`, `basisNote`, `basisTag` | `OverviewRowResult` (TUI detail, web Overview; `basisTag` marks the projected cell) |
| `projectedBasis` | push publication, annotation, and each priced resource |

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
