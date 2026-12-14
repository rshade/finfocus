# Data Model: Project Unchanged Resources from the Bill

## Cloud identity on a plan descriptor

Already on state descriptors. This feature adds the same keys to preview
descriptors.

| Field | Where | Rule |
| --- | --- | --- |
| `pulumi:cloudId` | `Properties` | Forward id. See research. Omitted when unknown or blank. |
| `pulumi:arn` | `Properties` | The resource's own output `arn`. An input `arn` is copied only when it repeats that output. Omitted when missing, blank, or unknown. |
| `pulumi:cloudId` | `OldProperties` | `OldID`, except on a create. |
| `pulumi:arn` | `OldProperties` | The before side's own output `arn`, under the same rule. |

`OldProperties` stays nil when the step has no old inputs and no prior id.

## Projected basis (later slice)

| Field | Values | Notes |
| --- | --- | --- |
| Basis | `list`, `billed` | One per projected row. Default `list`. |
| Billed window | dates | Present only when basis is `billed`. |
| Monthly amount | money | Billed rows scale complete days to 730 hours. |
| Commitment note | text | Present when billed rows carry a commitment id. |
| Expiry warning | text | Present when an end date falls inside 90 days. |

A row leaves `list` only when the basis choice is `billed`, the row is
eligible, and at least two complete billed days exist. Eligible means
unchanged, or an update whose list price is equal on both sides and both
sides priced without error. A delete's before side may be eligible. A
create, a replacement, and a price-moving update stay `list`.

## Relationships

- Forward cloud id finds the current resource's bill.
- Prior cloud id, on `OldProperties`, finds the removed resource's bill.
- They are never the same field on a replacement's forward side.
