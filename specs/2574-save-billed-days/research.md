# Research: Save Billed Days When Actual Costs Are Fetched

## R1. Where the engine hands over the days

**Decision**: A recorder carried by the context. `GetActualCostWithOptionsAndErrors`
calls it after `stampCloudResource` and before `dropDailyObservations`.

**Rationale**: That function serves overview enrichment, `cost actual`, its
budget query, and Web. It is the last point where the day amounts and the cloud
identity both exist. A command opts in, so `cost anomalies`, `cost push`,
`cost compare`, and asset export do not save. The Web plugin reload builds a new
engine, and a context value keeps working there.

**Alternatives considered**: An engine setter (every engine, including the one
the Web reload builds, must be wired, and one shared by several callers saves
for all of them). A request field (overview builds its requests inside
`engine`, so it needs plumbing through `EnrichOverviewRows`).

## R2. Cached answers

**Decision**: They are not saved.

**Rationale**: Cached entries hold no day amounts, by design. The fetch that
filled the cache already offered its days.

**Alternatives considered**: Caching the amounts, which needs a new cache key
and larger entries.

## R3. When the write happens

**Decision**: Fetches are collected in memory. One write runs after the output
is rendered: after `OnReady` in the overview pipeline, at the end of
`cost actual` including its budget query, and after each Web cost query.

**Rationale**: Overview makes one request for each resource. A write for each
would open the file hundreds of times. Rendering first means a slow or locked
file cannot delay the result.

## R4. Which days are complete

**Decision**: A day counts when the window covers all of it, or when the window
starts at the resource's creation. The second rule does not apply to an imported
resource, whose creation time is not when it began to cost money.

## R5. A replacement under one URN

**Decision**: FR-003. The series that `cost anomalies` reads leaves out an
estimate that is older than the newest write for its URN and day. Saving only
one of two resources would therefore hide the other's estimate.

## R6. A damaged file

**Finding**: A throwaway test made 118 damaged copies of a store of 3,000
points, then opened each one, wrote to it, closed it, and opened it again.

| Damage | Copies | Result |
| --- | --- | --- |
| Text file | 1 | The open returns an error |
| Empty file | 1 | Opens as a new store |
| Cut in half, or only three pages left | 2 | The open panics, and the file stays locked in that process |
| One overwritten page | 60 | The write panics. `Close` then works |
| One overwritten page | 54 | The write succeeds. The damage is not noticed |

`recover` with `debug.SetPanicOnFault(true)` caught every panic, and no call hung.

A second test overwrote or changed one page at a time in a store of 600 days,
then saved something unrelated:

| Damage | Result |
| --- | --- |
| Any page in use overwritten | Refused, file unchanged |
| A free page overwritten | Nothing is lost. These were the 54 "successes" above |
| One changed bit that leaves a record readable | Not noticed. The format has no checksum |
| The newer of bbolt's two meta pages lost | Not noticed. bbolt falls back to the save before it |
| A branch page whose page number points back to itself | The check loops inside bbolt until memory runs out. It needs one exact 8-byte value, and bbolt can't stop the walk |

**Decision**: Before a file is opened for writing, open it for reading and read
every page and record, because a write that meets a damaged page halfway has
already changed the file. Turn a panic at any later step into the same error.
For 1,000 resources and 30 days the check takes about 35 ms.

When bbolt panics while it opens a file, it returns no handle, and on Linux its
leftover memory mapping keeps the lock even after the file is closed. In a Web
session that would block every later save, and the Anomalies view, until the
server stops. The store keeps the handle it created for bbolt and unlocks it
explicitly. bbolt's own `tx.Check` is not used: it runs in another goroutine,
where a fault cannot be recovered.

A current file is not rewritten when it is only opened. bbolt rewrites its meta
page even for a transaction that changes nothing.

Damage that is not noticed is outside this feature, and the user guide says so.

## R7. The damaged file and the constitution

Constraint 4 of the Persistence Model said a corrupted store is deleted and
recreated. That suits a cache. This store holds bills that may no longer be
available, and `collect-daily` does not delete it today.

**Decision** (owner): leave the file alone, save nothing, and warn. The
constitution gets an exception for stores whose data can't be fetched again.

## R8. The month-end gap

A test of `SettledCutoff` for a machine at UTC-6: a run on December 31 saves
through December 28. A run on January 1 or later asks from January 1 06:00 UTC.
December 29 to 31 and January 1 are not saved by a default `overview`.
`--basis billed` looks back 30 days, and `cost actual --from` or
`collect-daily` with an earlier start also covers them.
An extra query costs time on every run, and AWS charges for each Cost Explorer
request, so the owner chose to document the gap.

## R9. History switches

**Decision**: Both `cost.history.enabled: false` and
`FINFOCUS_HISTORY_ENABLED=false` stop automatic saving. `collect-daily` is an
explicit request and keeps its behavior. `storeProjection` already reads both
for its automatic write, so one shared helper replaces the copies.

## R10. Constitution table

The daily store is not in the constitution's table of permitted stores. The
feature adds it, because constraint 3 asks for that before implementation.
