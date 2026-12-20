# Data Model: Project Unchanged Resources from the Bill

## Cloud identity on a plan descriptor

Already on state descriptors. This feature adds the same keys to preview
descriptors.

| Field | Where | Rule |
| --- | --- | --- |
| `pulumi:cloudId` | `Properties` | Forward id. See research. Omitted when unknown or blank. |
| `pulumi:arn` | `Properties` | The resource's output `arn`, and only when inputs do not name `arn`. Omitted when missing, blank, or unknown. |
| `pulumi:cloudId` | `OldProperties` | `OldID`, except on a create. |
| `pulumi:arn` | `OldProperties` | The before side's own output `arn`, under the same rule. |

`OldProperties` stays nil when the step has no old inputs and no prior id.

## Projected basis

| Field | Go | Notes |
| --- | --- | --- |
| Basis | `CostResult.ProjectedBasis`, `ProjectedCostData.Basis` | `list` or `billed`. One per projected row. Default `list`. |
| Billed window | `BilledWindow{From, To, Days}` | First and last complete billed day, and the day count. Billed rows only. |
| Monthly amount | `Monthly`, `MonthlyCost` | Billed rows scale the mean complete day to 730 hours. |
| Commitments | `[]BilledCommitment{ID, EndsAt, EndsSoon}` | Billed rows whose buckets name a commitment. `EndsAt` only when a plugin returned it. |
| Basis error | `DiffResult.BasisErrors`, `OverviewRow.BasisError` | A failed bill lookup. Not a pricing error. |
| Day provenance | `DailyObservation.Billed`, `Estimated`, `CommitmentIDs` | Per bucket, from `ActualCostResult.provenance` and the FOCUS record. |

The basis fields are set on copies of the list result. The projected cache
keeps list price. The `daily_observations` cache filter moved to v2 because
cached observations now carry provenance and commitment ids.

A row leaves `list` only when the basis choice is `billed`, the row is
eligible, and at least two complete billed days exist. Eligible means
unchanged, or an update whose list price is equal on both sides and both
sides priced without error. A delete's before side may be eligible. A
create, a replacement, and a price-moving update stay `list`.

## Relationships

- Forward cloud id finds the current resource's bill.
- Prior cloud id, on `OldProperties`, finds the removed resource's bill.
- They are never the same field on a replacement's forward side.
