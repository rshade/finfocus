# Data Model: Daily Actual-Cost Series

## DailyPoint

| Field | Meaning |
| --- | --- |
| `ResourceID` | The actual-cost result id. For Pulumi this is the URN. |
| `CloudIdentity` | The cloud id, or the ARN when there is no cloud id. Empty only on a record migrated from version 1, whose owner isn't known. |
| `ARN` | The ARN of the resource. Optional, and empty outside AWS. |
| `Day` | UTC midnight of the calendar day. |
| `Currency` | Plugin currency, or `USD` when the plugin sent a blank. |
| `Amount` | The day's amount. Zero is a real observation. |
| `WrittenAt` | When this collect wrote the point. |
| `Provenance` | `billed`, `estimated`, or empty. Empty is unknown, including a record written before the field existed. |

The key is `(ResourceID, CloudIdentity, Day, Currency)`. A later bill replaces `Amount`,
`WrittenAt`, and `Provenance`. An estimate does not replace a stored bill or
a stored unknown day, including when the estimate uses another currency. A
different currency is a different point, and the keep rule applies to the
whole day of that cloud resource, or of the URN when a migrated record is
stored for it.

## File

`<project>@<stack>.daily.db` in the history directory. With no project, the
legacy name is `<stack>.daily.db`, using the same sanitizing as
`CostFileName`.

Bolt layout:

| Bucket / key | Value |
| --- | --- |
| `meta` / `daily_schema` | uint64 `2`. A version 1 file is migrated on a writing open. |
| `meta` / `project`, `meta` / `stack` | owner, same rules as the timeline |
| `daily_points` / `resource \x00 cloud identity \x00 YYYY-MM-DD \x00 currency` | JSON `{amount, written_at, provenance?, arn?}`. `provenance` is omitted when unknown, and `arn` when there is none. |

The timeline keys `version`, `snapshots`, and `annotations` are absent.
`costSchemaVersion` stays `1`.

## Collect report

| Field | Meaning |
| --- | --- |
| `storedResources` | Resources with at least one point in this response |
| `storedPoints` | Points in this response. A day the keep rule leaves unchanged is still counted. |
| `skippedResources` | Resources with no daily series |
| `prunedPoints` | Points deleted by the age policy |
| `keptDays` | Resource-days (one URN and UTC day) left unchanged because a stored bill or an unlabeled day was not replaced by an estimate. A dry run reports 0. |
| `errors` | `{resource, message}` for plugin failures and bad series |
| `from`, `to` | Window that was priced |

## Relationships

- One stack has one daily file and one projected timeline. They do not share
  rows.
- #1863 reads points. It treats a missing day as no observation.
- Prune deletes a point when its day is strictly before the UTC date
  `today - max_age_days`, and only when `auto_prune` is true and
  `max_age_days > 0`.

## Validation

- Empty resource id, a NUL in the id or currency, or a non-finite amount
  rejects that resource.
- Series length must equal `int(end.Sub(start).Hours() / 24)` and be at
  least 1. Otherwise the resource is an error and none of its points in this
  response are written.
- A symlink at the daily path is rejected before Bolt opens it.
