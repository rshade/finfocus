# Store Contract: `history.DailyDB`

`internal/history` does not import `engine` or `ingest`.

## API

- `DailyFileName` / `DailyFileNameFor` name the file.
- `PointsFromObservations(resourceID string, observed []ObservedCost, written time.Time) ([]DailyPoint, error)`
  folds timestamped buckets into one point per UTC day and currency. An empty
  result returns no points and no error. A non-finite amount returns an error
  and no points.
- `OpenDailyDB(path, project, stack string) (*DailyDB, error)` creates or
  opens the file. A symlink or other non-regular existing path fails. A
  projected timeline fails with `ErrTimelineAsDaily`.
- `(*DailyDB).Replace(points []DailyPoint) (int, error)` writes a resource's
  UTC day when the keep rule below allows it, and leaves every other day in
  place. The count is the number of resource-days left unchanged. `points`
  is not modified.
- `(*DailyDB).Points() ([]DailyPoint, error)` returns every point, sorted by
  resource, day, then currency.
- `(*DailyDB).PruneBefore(day time.Time, keep []string) (int, error)` deletes
  points whose UTC day is strictly before `day`. Resource ids in `keep` stay
  stored, including days older than `day`.
- `(*DailyDB).Close() error` closes the file once.

`OpenCostDB` / `OpenCostDBFor` on a daily file returns `ErrDailyFileAsTimeline`
and does not add timeline buckets.

## Schema

`dailySchemaVersion` is 1. A different value fails with
`unsupported daily actuals schema version`. `costSchemaVersion` is unchanged.
The key is unchanged. A blank or whitespace-only currency is stored as USD.
`provenance` is an optional JSON field on the stored
record: `billed`, `estimated`, or absent. An absent field, and any other
value, reads as unknown.

## Keep rule

Rows that share a resource and a UTC day are folded across currencies before
the write. The incoming day is `estimated` when any row is estimated, `billed`
when every row is billed, and unknown otherwise.

Stored currencies for that resource and day are classified the other way. Any
`billed` currency makes the stored day billed. Otherwise any unknown currency
makes it unknown. It is estimated only when every stored currency is estimated.

| Stored | Incoming billed | Incoming unknown | Incoming estimated |
| --- | --- | --- | --- |
| Nothing | Write | Write | Write |
| Billed | Write | Keep | Keep |
| Unknown | Write | Write | Keep |
| Estimated | Write | Write | Write |

A write upserts the incoming currencies and leaves currencies the write does
not mention. A keep writes none of that day's incoming currencies. An estimate
in a different currency from a stored bill is a keep. A stored unknown day is
kept against an estimate because a record written before provenance existed
may be a bill. A later bill still replaces a stored bill.
