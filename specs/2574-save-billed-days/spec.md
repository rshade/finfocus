# Feature Specification: Save Billed Days When Actual Costs Are Fetched

**Feature Branch**: `issue-2688`
**Created**: 2026-12-29
**Status**: Approved, in progress
**Input**: User description: "Save billed days whenever actual costs are fetched (GitHub issue #2688)."

Builds on `specs/1924-daily-actuals/` (the daily store, its keep rule, and the
schema version 2 from #2687). This feature adds a second writer to that store.
It does not change the store's key or its keep rule.

## Clarifications

### Session 2026-12-29

The owner answered these.

- Q: What does an ordinary command do with a version 1 file? A: Upgrade it, and
  print one notice on stderr that says FinFocus v0.5.19 and earlier can't read
  the file any more. The user guide says that a newly created file has the same
  limit.

  | Surface | Run that upgrades | Later runs |
  | --- | --- | --- |
  | table, JSON, NDJSON | Notice on stderr after the output | Nothing |
  | TUI | Notice after the TUI closes | Nothing |
  | MCP tool call | Notice in the server's stderr, not in the result | Nothing |
  | Web | Notice in the terminal that runs the server | Nothing |

- Q: What happens to days that a default `overview` never sees settled? A: No
  extra billing query. The user guide documents the gap (the last 2 or 3 days of
  each month, and the first when run west of UTC) and how to save those days
  while the provider still returns them.
- Q: What happens to a damaged file? A: Leave it alone, save nothing, and warn.
  The constitution gets an exception for stores whose data can't be fetched
  again.
- Q: Must this feature use the plugin coverage field (`BilledCoverage`)? A: No.
  #2757 covers it.
- Q: Is it acceptable that anomalies based on stored days start to appear for
  people who never ran `collect-daily`? A: Yes. The user guide mentions it.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Ordinary commands keep the bill (Priority: P1)

A person runs `finfocus overview` or `finfocus cost actual` as usual. Each day
that the plugin reports as a final bill is also stored, so it is still
available after the cloud provider stops returning it.

**Why this priority**: The provider keeps resource-level daily bills for a
short time (14 days for AWS). Today they are lost unless the person knows to
run `cost history collect-daily`.

**Independent Test**: Run each command against a plugin with a known daily
bill, then compare the store with what `collect-daily` writes for that window.

**Acceptance Scenarios**:

1. **Given** a plugin that returns billed days, **When** a person runs
   `finfocus overview` with no extra flag, **Then** each complete, settled,
   billed day in the window is stored once for its cloud resource.
2. **Given** the same plugin, **When** a person runs `finfocus cost actual`,
   **Then** the same rule applies to its window.
3. **Given** a day that is estimated, unmarked, partial, or not settled,
   **When** either command runs, **Then** that day is not stored.
4. **Given** a stored bill, **When** a command fetches a newer bill for that
   day, **Then** the newer bill replaces it. An estimate never does.
5. **Given** a resource with neither a cloud id nor an ARN, **When** it is
   billed, **Then** nothing is stored for it and the command does not fail.

---

### User Story 2 - Saving never gets in the way (Priority: P1)

A person's command prints the same result and returns the same exit code
whatever state the store is in.

**Why this priority**: Saving is a side effect that the person did not ask
for. It must not break or slow the command they did ask for.

**Independent Test**: Run each command with a healthy, locked, read-only,
damaged, and disabled store, and compare stdout and exit codes.

**Acceptance Scenarios**:

1. **Given** a store locked by another process, **When** a command finishes,
   **Then** its stdout and exit code are unchanged and stderr has one warning.
2. **Given** a store or directory that cannot be written, **Then** the same.
3. **Given** a damaged store, **Then** the same, and the process does not
   crash.
4. **Given** history is disabled, **When** a command runs, **Then** no file or
   directory is created.
5. **Given** the project or stack is unknown, or the input belongs to another
   stack, **Then** nothing is stored.
6. **Given** two processes that save to one file at the same time, **When**
   both finish, **Then** every day stored before is still there, and each
   process either saved its days or printed a warning.
7. **Given** a command that is canceled, or a TUI closed before its costs
   loaded, **Then** nothing is stored.

---

### User Story 3 - Each Web stack keeps its own bill (Priority: P2)

A person opens `finfocus --web`, with one stack or several. The dashboard's
cost queries store billed days in the file of the stack they belong to.

**Why this priority**: Web runs the same queries as the commands, so leaving it
out would lose the same bills.

**Independent Test**: Open two stacks in one Web session and check that each
file holds only its own stack's resources.

**Acceptance Scenarios**:

1. **Given** two open stacks, **When** both load, **Then** each stack's days
   are in its own file.
2. **Given** a stack that was never opened, **Then** nothing is stored for it.
3. **Given** a store that cannot be written, **When** the page loads, **Then**
   the page shows the same costs, and the server's stderr has one warning for
   that stack.

---

### User Story 4 - `collect-daily` is unchanged (Priority: P2)

A person or CI job that runs `collect-daily` gets the same output, exit codes,
and stored points as before.

**Why this priority**: It is the only way to store estimates and older windows.

**Independent Test**: The existing `collect-daily` tests pass unmodified.

**Acceptance Scenarios**:

1. **Given** a window stored by an ordinary command, **When** `collect-daily`
   runs over it, **Then** the billed days are the same.

### Edge Cases

- An answer comes from the cost cache. It has no daily amounts. The fetch that
  filled the cache usually saved them. If that save failed, or the fetch came
  from a command that doesn't save, a dry run, or a run with history disabled,
  those days wait until the entry expires.
- A plugin returns one amount for the whole window, dated on its first day.
  That is not a daily bill, so nothing is stored. A resource billed on only one
  day of a longer window looks the same and is left out too, so a resource
  created two or three days ago can wait until a second day has an amount. That
  run saves the first day too. A resource that only ever has one billed day is
  never saved.
- Two cloud resources share one URN during a replacement and one has no bill
  for a day. The day is not stored for that URN, because a stored half would
  hide the other resource's cost.
- A plugin leaves a day out for one of two cloud resources under a URN. That is
  not a gap, so the other resource's bill for the day is stored, and it can
  replace a total from a version 1 file. Treating it as a gap would lose the new
  resource's bill for the day after every ordinary replacement, because providers
  leave out days with no charge. #2749 owns these cases.
- One cloud resource under a URN has an amount that can't be stored. No day is
  stored for that URN in that run. Other URNs are.
- One resource fails and others succeed. The others are stored. The failed
  resource's older days are not pruned in that run.
- A Web query ends while another save is running or waits for the file. The
  waiting queries are saved together, so stopping the server waits for at most
  one more try.
- The old resource of a replacement still exists, because its deletion failed or
  the program retains it. FinFocus stops waiting for its bill, so the total for
  the URN can read low on later days. Each stored bill is still right for its own
  cloud resource. Accepted, because the state does not record the deletion.
- A resource was created during the window. Its first day is complete, because
  the request reaches back to its creation.
- `cost actual` asks a second question for budgets. Both answers are saved in
  one write.
- A command runs with `--dry-run`. Nothing is stored.
- No billed day was returned. The file is not opened, created, or pruned.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: `overview`, `cost actual`, and each open Web stack MUST store
  billed days from the actual costs they fetch, with no flag and no additional
  plugin request.
- **FR-002**: A day MUST be stored only when every amount for it is marked
  billed, it is a complete UTC day inside the requested window, it is before the
  settled cutoff, and the plugin reported separate daily amounts.
- **FR-003**: A day MUST NOT be stored for a URN when a cloud resource under that
  URN existed on that day and no fetch of the operation has a bill for it. A
  failed resource, or one with a single amount for the whole window, lacks a
  bill for its whole life in the window.
- **FR-004**: The cloud identity, the keep rule, and the write MUST be the ones
  `collect-daily` uses. A row with no identity MUST be left out, and MUST NOT be
  an error or a warning.
- **FR-005**: Saving MUST NOT change stdout or the exit code. It MUST happen
  after the result is rendered.
- **FR-006**: A failed save MUST print one warning on stderr that names the
  file and the reason. It MUST NOT be printed inside the TUI or in an MCP
  result.
- **FR-007**: A file that is found to be damaged MUST NOT crash or hang the
  process or stay locked in it, and MUST be left byte for byte as it was. This
  applies to every open of the store, for reading and for writing. The one known
  exception is a branch page that points back to itself (research R6).
- **FR-008**: Nothing MUST be written, and no file or directory created, when
  history is disabled by configuration or environment, when the run is a dry
  run, or when the project or stack is unknown or contradicts the input. Pulumi
  resources name their project and stack, so `--stack` is not required, but it
  MUST agree when given. Terraform resources belong to the root in the working
  directory, and MUST NOT be stored when an explicit input file is outside it.
  These skips print nothing.
- **FR-009**: The file MUST be the one `collect-daily` would use for that
  project, stack, and directory. Each Web stack MUST use its own.
- **FR-010**: The file MUST be open only for the write. Two writers MUST NOT
  lose days that were already stored.
- **FR-011**: `auto_prune` and `max_age_days` from the global configuration MUST
  apply after a save. A project's own values MUST apply only to a history
  directory that the project's configuration chose and that is inside the project,
  never to one that `FINFOCUS_HISTORY_DIR` chose.
  For any other file they MUST be ignored with a logged warning that names the
  keys, because a cloned repository controls them and a pruned bill can't be
  fetched again. A save that prunes MUST log the count and the file at info
  level. `collect-daily`, which the user runs on purpose, is unchanged.
- **FR-012**: A version 1 file MUST be upgraded by the first save. The notice
  MUST be printed exactly once, by the process that upgraded the file, and only
  when the upgrade happened, even if the save then fails.
- **FR-013**: Saving MUST NOT widen a command's window. The user guide MUST
  document the month-end gap and a tested way to fill it.
- **FR-014**: `CONTEXT.md`, the constitution's table of stores, and the user
  guide MUST say which commands write the store, how to turn it off, and that a
  bill is kept only when FinFocus runs with a suitable window while the
  provider still returns it, on each machine separately.
- **FR-015**: `cost anomalies`, `cost push`, `cost compare`, and asset export
  MUST NOT save.

### Key Entities

- **Billed day**: One cloud resource's final bill for one UTC day and currency.
- **Save batch**: The billed days of one command, or one Web query, written in
  one step.

## Web UI Fit *(mandatory)*

- **Disposition**: Not applicable. The feature shows nothing. Web still saves
  (User Story 3), through the same Go function as the commands.
- **Web data**: None. No endpoint, payload, or view changes.
- **Layout fit**: None.
- **Additions**: None.
- **Render evidence**: No page changes. The Web check for this feature is that
  the Overview and Cost pages show the same values and each file is right.
- **Follow-up issue scope**: None. Showing stored bills is #2689.

## Assumptions

- The Anomalies view and `cost anomalies` already read this store. After about
  14 stored days they begin to show rows based on it for people who never ran
  `collect-daily`. The owner accepted this effect.
- The plugin coverage field (`BilledCoverage`) is not used (#2757). No plugin release
  that was checked sets it.
- Only aws-ce was found to mark days as billed, so other plugins save nothing
  until they do.

## Out of Scope

- Showing stored bills in any result (#2689).
- Storing estimates, or sharing files between machines.
- Any change to the store's key, keep rule, or schema.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: For one window, the billed, settled days saved by `overview` and
  by `cost actual` equal the ones `collect-daily` stores (0 differences), apart
  from a resource with one billed day in a longer window, which only
  `collect-daily` stores.
- **SC-002**: stdout and exit code are identical in all five store states
  (healthy, locked, read-only, damaged, disabled).
- **SC-003**: With 1,000 resources and 30 days each, a save adds under 1 second.
  A locked file adds at most 1.5 seconds.
- **SC-004**: Two processes that save at once lose 0 days stored before.
- **SC-005**: With history disabled, 0 files are created.
- **SC-006**: Saved days match the provider's own bill for the demo stack.
