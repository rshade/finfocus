# Feature Specification: Daily Actual-Cost Series

**Feature Branch**: `issue-1862`
**Created**: 2026-10-31
**Status**: Implemented
**Input**: User description: "Store one daily actual-cost point per resource so a later anomaly method can compare a day with that resource's own history (GitHub issue #1862)."

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Record each resource's days (Priority: P1)

An operator who already runs the projected-cost collect step after deploys
runs a second command. It asks the same pricing plugins for actual cost and
stores one amount per resource, per UTC day, per currency.

**Why this priority**: Without this series, a later check cannot tell a
one-day spike from a change in the program. The projected timeline only
moves when someone deploys.

**Independent Test**: Run the command against a fixture whose plugins return
a daily series. The stored points match those days and amounts, and the
command prints how many resources were stored, how many were skipped, and
which resources failed.

**Acceptance Scenarios**:

1. **Given** a stack whose plugins return a daily amount for each day in the
   window, **When** the operator runs `finfocus cost history collect-daily`,
   **Then** each resource has one stored point per returned day and the
   summary counts those resources.
2. **Given** the flags are omitted, **When** the command runs, **Then** the
   window is the last 30 complete UTC days and does not include the current
   partial day.
3. **Given** `--from` and `--to` in `YYYY-MM-DD` or RFC3339, **When** the
   command runs, **Then** it prices that window the same way `finfocus cost
   actual` accepts dates.
4. **Given** `--output json`, **When** the command finishes, **Then** the
   summary has `storedResources`, `storedPoints`, `skippedResources`,
   `keptDays`, and `errors`. `--output table` prints the same counts. A dry
   run reports `keptDays` as 0 and omits the kept-days line.

---

### User Story 2 - Correct a day without erasing the rest (Priority: P1)

Billing data arrives late. The operator runs the command again over a short
window. A billed day in the new response replaces the stored amount. An
estimate does not replace a stored bill or an unlabeled day. Every other
stored day stays.

**Why this priority**: A collect that deleted days outside the response would
make a short correction wipe the baseline the follow-up issue needs.

**Independent Test**: Store two days, collect again with only the second day
and a new amount, and read both days back.

**Acceptance Scenarios**:

1. **Given** a stored day outside the new response, **When** the operator
   collects again, **Then** that day and its amount are unchanged.
2. **Given** a stored day that the new response includes as a bill, or as an
   unlabeled amount when the stored day is not a bill, **When** the operator
   collects again, **Then** the stored amount is the new amount.
3. **Given** a stored billed day, or a day stored with no provenance, **When**
   a later collect reports that day as an estimate, including an estimate in
   another currency, **Then** the stored amount stays and the summary counts
   the day as kept.
4. **Given** one resource fails at the plugin, **When** other resources
   succeed, **Then** the failed resource gains no points and loses none, the
   successes are stored, and the command reports the failure.

---

### User Story 3 - Absence is not zero (Priority: P2)

A plugin that omits the daily series, or a day the plugin does not send, is
not recorded as zero. A zero the plugin does send is stored as zero. Two
currencies for one resource stay two series.

**Why this priority**: The follow-up issue treats a gap as "no observation".
A filled-in zero would look like a free day.

**Independent Test**: Price four fixtures: a dense series, a missing series,
a series that contains a zero, and two results that share a resource and a
day but use different currencies.

**Acceptance Scenarios**:

1. **Given** a result with no daily series, **When** the command stores
   points, **Then** that resource gains nothing and is counted as skipped.
   Its window total is not spread across the days.
2. **Given** a plugin total with no timestamps, and an even split of that
   total, **When** the command stores points, **Then** that resource gains
   nothing. The even split is not stored.
3. **Given** a daily amount of zero, **When** the command stores points,
   **Then** that day is stored as zero.
4. **Given** two currencies for one resource on one day, **When** the command
   stores points, **Then** both amounts remain and are never added together.

---

### User Story 4 - The projected timeline stays put (Priority: P2)

The operator's existing projected-cost database is unchanged in schema and
contents. `finfocus cost history view` and `finfocus cost history diff` keep
working. The new series lives in a separate file in the same history
directory and uses the same directory jail.

**Why this priority**: Mixing the series into the checkpoint database would
couple billing collection to a command that refuses to store an understated
checkpoint.

**Independent Test**: Seed a projected timeline, run the daily command, and
open the timeline again. Its snapshots match. Opening either file as the
other store fails.

**Acceptance Scenarios**:

1. **Given** an existing projected timeline, **When** daily points are
   stored, **Then** that file's snapshots and schema are unchanged.
2. **Given** a project-tier history directory that is absolute, contains
   `..`, or is a symlink escape, **When** the command resolves the
   directory, **Then** it ignores that directory with the same warning cost
   history already uses.
3. **Given** the daily file is a symlink, **When** the command opens it,
   **Then** the open fails and the link target is not written.
4. **Given** the command is registered, **When** an MCP client lists tools,
   **Then** `cost history collect-daily` is absent, and `cost history
   collect` stays absent too.

---

### User Story 5 - A replacement never carries the old resource's days (Priority: P1)

*Added by #2687.* When Pulumi replaces an instance, the new instance keeps the
URN. Each stored day also names the cloud resource it belongs to, so the two
instances have separate records.

**Why this priority**: #2688 and #2689 show stored days as a resource's bill.
Without an owner, a new instance could show the old instance's cost.

**Independent Test**: Collect an instance and its replacement under one URN and
read both records back. Open a file written by v0.5.19 and compare its records
before and after.

**Acceptance Scenarios**:

1. **Given** two cloud resources under one URN, **When** both report the same
   UTC day, **Then** the store has one record for each.
2. **Given** a version 1 file, **When** a command opens it to write, **Then**
   every record is kept with no owner, and a second open changes no record.
3. **Given** a version 1 file, **When** a migration fails or is interrupted,
   **Then** the version 1 records are still readable.
4. **Given** a version 1 file, **When** a command opens it read-only, **Then**
   its records are returned and the file isn't written.
5. **Given** a billed row with no cloud id and no ARN, **When** it is collected,
   **Then** it isn't stored, the command reports an error for it, and other
   resources under its URN are stored.
6. **Given** the same stored data, **When** `finfocus cost anomalies` reads it
   before and after the migration, **Then** the rows are the same.
7. **Given** a migrated bill with no owner, **When** a later collect estimates
   that day for an identified resource, **Then** the bill stays and the day
   counts as kept.

### Edge Cases

- A day has a migrated record with no owner and a record for an identified
  resource. `finfocus cost anomalies` counts one of them, never both.
- Two different cloud resources under one URN bill the same day.
  `finfocus cost anomalies` adds them, because that is what the URN cost.
- Two cloud ids under one URN have the same ARN, such as a database recreated
  under the same name. They share one bill, so the series counts it once.
- One resource has an ARN in one collect and none in the next. Its cloud id is
  the same, so it has one record for each day.
- A resource outside AWS has no ARN. A replacement with a new id is stored
  apart. One that keeps its id, such as an Azure resource with the same name, is
  the same cloud resource to the store.
- A replaced resource left estimated days in the store, and a later collect
  stores the same days for the replacement. The series leaves the older
  estimates out. It still adds a bill stored for the replaced resource.
- FinFocus v0.5.19 and earlier refuse a version 2 file with `unsupported daily
  actuals schema version 2` and don't change it.

- A plugin sends a total and no timestamps: that resource is skipped and
  nothing is stored for it.
- A plugin sends a non-numeric amount: that resource is an error and nothing
  is stored for it.
- An empty stack stores nothing new, prints a zero summary, and exits 0.
- A blank currency is stored as USD, matching other cost commands. A second
  named currency is a second series.
- `--to` without `--from` is a validation error (exit 2). An unknown
  `--output` is a validation error before any stack is read.
- Only `--from` prices through the current time, so a plugin that includes
  the current partial day is stored.
- `cost.history.retention.auto_prune` with `max_age_days` greater than 0
  deletes daily points older than that many days after a collect.
  `max_snapshots` does not apply to daily points, because a snapshot count
  is the wrong unit. `cost.history.retention_days` stays the
  resource-observation cleanup and is not a second rule for this file.
- The command does not detect anomalies, print a baseline, or change
  `finfocus cost anomalies`.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: The system MUST provide a flag-only command, `finfocus cost
  history collect-daily`, separate from `finfocus cost history collect`.
- **FR-002**: The command MUST accept `--stack`, `--from`, `--to`,
  `--pulumi-json`, `--pulumi-state`, and `--terraform-state`. Resource
  discovery MUST match `finfocus cost actual` for the current project and
  those input files. It MUST send no new plugin request shape.
- **FR-003**: With `--from` and `--to` omitted, the window MUST be the last
  30 complete UTC days, ending at the start of the current UTC day.
- **FR-004**: The system MUST store one point as one resource id (the same
  id `finfocus cost actual` uses), one cloud identity (FR-015), one UTC day,
  one currency, and one amount, plus the time it was written.
- **FR-005**: Stored days MUST come from the plugin's timestamped cost
  buckets. Buckets that share a UTC day and a currency MUST be summed. A
  bucket with no timestamp MUST NOT become a day. The even split of a window
  total that `finfocus cost actual` shows MUST NOT be stored. A non-finite
  amount MUST store nothing for that resource and MUST report an error.
- **FR-006**: A missing daily series MUST store nothing for that resource and
  MUST NOT split the window total across the days. A day that is not in the
  series MUST NOT be stored as zero. A zero that is in the series MUST be
  stored.
- **FR-007**: Re-collecting MUST write a day from the new response only when
  the keep rule allows it, and MUST leave every other stored day unchanged.
  A stored billed day, and a stored day with no provenance, MUST stay when
  the new rows for that resource and UTC day are estimated, including an
  estimate in another currency. A later billed amount MUST replace a stored
  billed amount. A failed resource MUST leave its stored points unchanged.
- **FR-008**: Two currencies for one resource MUST remain two series and MUST
  NOT be summed.
- **FR-009**: The projected timeline file and its schema version MUST stay
  unchanged. Opening a daily file as a projected timeline, or a projected
  timeline as a daily file, MUST fail.
- **FR-010**: The daily file MUST use the existing history-directory
  resolution and jail, including rejection of a symlinked daily file.
- **FR-011**: When `cost.history.retention.auto_prune` is on and
  `max_age_days` is greater than 0, a successful collect MUST delete daily
  points older than that age. Those settings, and `cost.history.retention_days`
  for `history.db`, MUST come from the tier for the directory in use. A
  project's values MUST apply only when that project set
  `cost.history.directory` and the directory stays inside the project. Every
  other directory, including the default and one named by
  `FINFOCUS_HISTORY_DIR`, MUST follow the global configuration. The same rule
  MUST cover projected checkpoint pruning. `FINFOCUS_HISTORY_RETENTION_DAYS`
  MUST still override `retention_days`. When a project setting is ignored,
  FinFocus MUST log one warning that names the key and no value.
  `max_snapshots` MUST NOT delete daily points. `cost history prune` MUST keep
  using the limits passed on the command.
- **FR-012**: The command MUST be excluded from the MCP tool list, together
  with `cost history collect`, and MUST stay out of the pinned tool list.
- **FR-013**: The summary MUST report resources stored, resources skipped
  because the daily series was absent, days kept by the keep rule, and
  per-resource errors. A dry run MUST NOT read the store and MUST report no
  kept days. Resource
  errors MUST exit non-zero after successes are stored. Validation errors
  MUST exit 2.
- **FR-014**: The command MUST NOT record resource-observation history, MUST
  NOT import Pulumi Cloud history, and MUST NOT start collection from the
  web dashboard.
- **FR-015**: *(#2687)* Each point MUST record the cloud identity of the
  resource that produced it: the cloud id when there is one, otherwise the ARN,
  for Pulumi and Terraform resources. The identity MUST be part of the key. The
  ARN MUST be stored as an optional value, and an empty one is not an error. A
  row with neither MUST NOT be stored, and MUST be reported as an error when it
  was billed. *Departs from #2687, which asked for the ARN first and for a row
  with neither to be collected; research.md has the reasons.*
- **FR-016**: *(#2687)* A writing open MUST migrate a version 1 file in one
  transaction, keeping every record's amount, time, and provenance, with an
  empty identity. A failed migration MUST leave the version 1 records in
  place. A read-only open MUST accept versions 1 and 2 and MUST NOT write.
- **FR-017**: *(#2687)* The keep rule applies per URN, UTC day, and cloud
  identity. A migrated record can cover several resources under
  its URN, so it is compared with all of their incoming rows for the day
  together, and the day is written or kept as a whole. When one of those rows
  has no cloud id and no ARN, the migrated record MUST be kept, because the
  other rows are not the whole day.
- **FR-018**: *(#2687)* `finfocus cost anomalies` MUST keep reading one series
  per URN. It MUST count records with the same non-empty ARN once, and MUST leave
  out an estimate that a later collect of that day no longer has. A record with
  an empty identity MUST NOT be shown as a resource's bill, because its owner
  isn't known.

### Key Entities

- **Daily point**: One URN, one cloud identity (empty when unknown), one UTC
  day, one currency, one amount, an optional ARN, the time the point was written, and an
  optional provenance of billed, estimated, or unknown.
- **Daily series file**: The per-stack file that holds daily points. It is
  not the projected checkpoint timeline.
- **Collect summary**: Counts of stored resources, stored points, skipped
  resources, kept days, pruned points, and the resource errors.

## Web UI Fit *(mandatory)*

- **Disposition**: Not applicable. This command has no dashboard surface,
  matching `finfocus cost history collect`. No web handler starts a collect.
- **Web data**: None. The dashboard does not read or write this series in
  this feature.
- **Layout fit**: None. No existing view gains a control that starts
  collection.
- **Additions**: None.
- **Render evidence**: Not applicable. There is no page to render. The
  nearest related view is Cost History, which reads the projected timeline
  and is unchanged.
- **Follow-up issue scope**: No `web-ui` issue. A browser button that starts
  collection is out of scope, and there is no UX-only remainder.

*#2687 addendum*: still Not applicable. The Anomalies view and `finfocus cost
anomalies` read the series through the same function
(`cli.loadDailyAnomalySeries`), which returns one point per URN, UTC day, and
currency, so neither shows anything new. The identity isn't in any JSON output.

## Assumptions

- `finfocus cost actual` fills `DailyCosts` by splitting the window total
  evenly. That series is not the plugin's days. This command reads the
  timestamp on each plugin bucket instead.
- A blank currency is USD. Named currencies are stored as the plugin sent
  them, after trimming space.
- The stored resource id is the id on the actual-cost result, which for
  Pulumi is the resource URN.
- The command prices the resources loaded from the project or the input
  file. It does not add destroyed resources from Pulumi Cloud history.
- Usage profile stays unspecified, as it does for `finfocus cost actual`.

## Out of Scope

- Detecting anomalies, printing baselines, or changing `finfocus cost
  anomalies` (#1590).
- The robust-median method (#1863), which reads this store later.
- A new plugin RPC, or any change that needs a finfocus-spec bump.
- Bumping the projected timeline schema or migrating its files.
- Scoring, forecasting, and a browser button that starts collection.
- Configurable anomaly thresholds.
- Applying `max_snapshots` to daily points.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: For a fixture with a daily series, every returned day is stored
  and every omitted day is absent (100% of fixture days).
- **SC-002**: Re-running an overlapping window changes only the days in the
  new response that the keep rule writes (0 days outside that response
  change, and a stored bill stays when the new rows are estimates).
- **SC-003**: A missing series produces 0 stored points for that resource and
  does not create a zero point for any day in the window.
- **SC-004**: A projected timeline used by view and diff is byte-for-byte
  unchanged in its snapshots after a daily collect.
- **SC-005**: The command is absent from the MCP tool list, and an invalid
  `--output` exits 2 before a stack read.
- **SC-006**: An operator can read the post-deploy step in the user guide and
  the CI guide and run it beside the existing projected collect.
