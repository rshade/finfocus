# Data Model: Save Billed Days When Actual Costs Are Fetched

No stored format changes. `specs/1924-daily-actuals/data-model.md` defines the
file.

## In memory

**ActualCostFetch** (engine to recorder), one for each uncached fetch:

| Field | Meaning |
| --- | --- |
| Request window | Start and end the caller asked for |
| Rows | One for each requested resource: the resource, with creation time, imported flag, cloud identity, and ARN, and its result with day amounts and provenance. No result means that it was not priced |
| Cutoff | The settled cutoff of the engine's clock |

**BilledDays** (engine result), one for each cloud resource: resource id, cloud identity, ARN, and the day
amounts that pass FR-002 and FR-003.

**Save batch** (CLI): the fetches of one operation. Adding is safe from several
goroutines. It is saved at most once.

## Selection rules

1. Drop a row without separate daily amounts, with a cost that belongs to no single
   UTC day, or without a cloud identity. A single dated
   amount is a daily amount only when the window lies inside that day. In a longer
   window it is ambiguous: aws-ce v0.1.7 answers for one resource with one amount
   for each day, but for a service or an account with one amount for the whole
   window, dated on its first day. Both are marked billed. Neither states its
   period, except when a commitment paid for it or the request names a billing
   account, which FinFocus doesn't send.
   A second dated amount, settled or not, removes the doubt. A bill
   without an identity can't be stored, so rule 3 treats its days as unbilled.
2. Keep a day that is billed in every amount, complete, and before the cutoff.
3. Drop a kept day when another cloud resource under the URN existed on it and has
   no bill for it in any fetch. A failed row has no bill for its whole life in
   the window. A day the plugin did not send says nothing and drops nothing. A
   resource that left the stack stops counting after the day that follows both its
   last sighting and its successor's creation. FinFocus does not record when a
   resource was deleted, so one whose deletion failed for days can be missed. Each
   stored amount is still right for its own cloud resource.
4. The same cloud resource and day in two fetches: the later fetch wins. The
   amounts are never added.

## Outcomes of a save

| Outcome | File | stderr |
| --- | --- | --- |
| No days, disabled, dry run, or no target | Not opened | Nothing |
| Saved | Written, then pruned as FR-011 allows | Nothing |
| Locked, read-only, or refused | Unchanged | One warning |
| Damaged, and noticed | Unchanged, byte for byte | One warning |
| Version 1, upgraded | Version 2, then as above | One notice, plus a warning if the save then failed |
