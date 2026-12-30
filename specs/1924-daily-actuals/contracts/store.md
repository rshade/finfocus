# Store Contract: `history.DailyDB`

`internal/history` does not import `engine` or `ingest`.

## API

- `DailyFileName` / `DailyFileNameFor` name the file.
- `PointsFromObservations(owner DailyOwner, observed []ObservedCost, written time.Time) ([]DailyPoint, error)`
  folds timestamped buckets into one point per UTC day and currency. An empty
  result returns no points and no error. A non-finite amount returns an error
  and no points.
- `OpenDailyDB(path, project, stack string) (*DailyDB, error)` creates or
  opens the file, and migrates a version 1 file. A symlink or other non-regular existing path fails. A
  projected timeline fails with `ErrTimelineAsDaily`.
- `(*DailyDB).Replace(points []DailyPoint) (int, error)` writes a resource's
  UTC day when the keep rule below allows it, and leaves every other day in
  place. The count is the number of resource-days (one URN and UTC day) left unchanged, in whole
  or in part. A point with no cloud identity is refused. `points`
  is not modified.
- `OpenDailyDBRead(path, project, stack string) (*DailyDB, error)` opens an
  existing version 1 or 2 file and never writes to it.
- `(*DailyDB).Points() ([]DailyPoint, error)` returns every point, sorted by
  resource, cloud identity, day, then currency.
- `SeriesByResource(points []DailyPoint) []DailyPoint` folds points into one
  per resource, UTC day, and currency, with no cloud identity. It's for a
  series, not for a resource's bill.
- `UniqueDailyPoints(points []DailyPoint) []DailyPoint` keeps one point per key,
  for a state that lists one cloud resource twice.
- `(*DailyDB).PruneBefore(day time.Time, keep []string) (int, error)` deletes
  points whose UTC day is strictly before `day`. Resource ids in `keep` stay
  stored, including days older than `day`.
- `(*DailyDB).Close() error` closes the file once.

`OpenCostDB` / `OpenCostDBFor` on a daily file returns `ErrDailyFileAsTimeline`
and does not add timeline buckets.

## Schema

`dailySchemaVersion` is 2. Any value above it fails with
`unsupported daily actuals schema version`. `costSchemaVersion` is unchanged.

| Version | Written by | Key, parts joined with NUL |
| --- | --- | --- |
| 1 | v0.5.19 and earlier | resource, day, currency |
| 2 | #2687 | resource, cloud identity, day, currency |

A blank or whitespace-only currency is stored as USD.
`provenance` is an optional JSON field on the stored
record: `billed`, `estimated`, or absent. An absent field, and any other
value, reads as unknown.

## Migration

A writing open of a version 1 file rewrites each key with an empty cloud
identity and copies each value byte for byte. The rewrite, the version, and
the owner check share one Bolt transaction, so a file has all of the version 1
records or all of the version 2 records. A file that belongs to another
project or stack is refused before the rewrite. A key that isn't a version 1
key fails the migration instead of being dropped. There is no way back: an
older FinFocus refuses the file and doesn't change it.

## Cloud identity

The identity is `pulumi:cloudId`, `terraform:cloudId`, `pulumi:arn`, then
`terraform:arn`: the first one with a usable value, the order the billed basis
uses. Pulumi's unknown and secret placeholders aren't usable. An empty identity
means one thing: the record was migrated from version 1 and its owner isn't
known. It must never be shown as a resource's bill.

The value also holds the resource's ARN in `arn`. Only AWS has ARNs, so the
field is optional, and an empty one is normal. The store compares it as text and
never parses it. Two empty values aren't a match. A write with no ARN keeps the
one already stored for that cloud id and day.

A row with no cloud id and no ARN isn't stored. Collect reports an error when it
was billed, and the other resources under its URN are stored as usual.

## Series

`SeriesByResource` answers what the URN cost each day:

1. An identified estimate is left out when another identified record for the
   day was written later. It covers a resource that the later collect no longer
   had. Bills and unknown amounts are never left out for their age.
2. Records with the same non-empty ARN and currency count once. A bill is used
   before an unknown amount, and an unknown amount before an estimate, so an
   estimate beside a bill with the same ARN doesn't count. Then the later write
   is used, and within one write the larger amount.
3. The remaining identified records are added. Different ARNs, or an ARN beside
   none, are different resources.
4. A migrated record is an alternative to that sum, not an addition. The sum is
   used unless the keep rule protects the migrated record from it.

## Keep rule

The rule applies to one resource, UTC day, and cloud identity. It compares the
incoming rows with what was stored before the write, never with each other.

A migrated record can hold the sum of several resources under its URN. It is
compared with all of the URN's incoming rows for that day together. When it is
kept, none of them is written and one resource-day is counted as kept: storing
only a billed row beside it would drop the others from the series. For the same
reason it is always kept when one of those rows has no cloud id and no ARN: that
row isn't stored, so the rest are not the whole day.

Rows that share a resource, an identity, and a UTC day are folded across
currencies before the write. The incoming day is `estimated` when any row is estimated, `billed`
when every row is billed, and unknown otherwise.

Stored records the row is compared with are classified the other way. Any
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
