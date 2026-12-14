# Implement cost recommendations

Apply FinFocus cost recommendations to a Pulumi program: fetch them, find the
code that declares each resource, check what the change would do with a
preview, edit only what the recommendation names, and verify the savings.

Work through the steps in order, one recommendation at a time.

## Hard rules

- Never run `pulumi up`, `pulumi destroy`, or `pulumi refresh`. Previews only.
- Never dismiss or snooze a recommendation, and never run
  `finfocus cost recommendations dismiss` or `snooze`.
- Never commit, push, or open a pull request. Leave the edits in the working
  tree for the user to review.
- Never pick a file or resource by name similarity. Edit only the declaration
  that `location` points to.
- Never write a value you cannot read. If a value in `action_detail` is
  empty, a placeholder, or looks like a secret, report it and skip the
  recommendation.
- Terraform input is out of scope: report Terraform recommendations without
  editing anything.

## 1. Fetch

Run:

```bash
finfocus cost recommendations --output json --sort savings:desc
```

Add `--pulumi-json <plan_path>` when a plan path was given, otherwise the CLI
reads the current project. Add `--filter action=<action>` when action types
were given (comma-separated, for example `action=RIGHTSIZE,MODIFY`), and
`--limit <limit>` when a limit was given. Without `--limit` the JSON lists
every recommendation.

The document has a top-level `recommendations[]` array. Each entry carries:

| Field | Meaning |
| --- | --- |
| `id` | Recommendation id. Plugins can mint a new one on every call. |
| `resource_id` | The resource as the plugin named it: a URN or a cloud ID. |
| `action_type` | The full enum name, such as `RECOMMENDATION_ACTION_TYPE_RIGHTSIZE` or `RECOMMENDATION_ACTION_TYPE_MODIFY`. `--filter action=` takes the short name after the prefix (`RIGHTSIZE`). |
| `description` | The plugin's summary. |
| `estimated_savings`, `currency` | Monthly savings the plugin estimates. |
| `urn` | The one stack resource the recommendation matched. Absent when none matched. |
| `location` | `file`, `line`, `column` of the declaration, relative to the project root. |
| `action_detail` | The concrete change, under one kind: `rightsize`, `terminate`, `commitment`, `kubernetes`, or `modify`. |
| `status` | `Active` for a live recommendation. Skip `Dismissed` and `Snoozed` entries. |

Drop every entry whose `estimated_savings` is below the minimum monthly
savings, when one was given. Exit `2` means a bad flag or input file: report
the stderr `error_code` and stop.

## 2. Locate

Open the file at `location.file` and go to `location.line`. Confirm that the
declaration there creates the resource the `urn` names (its type and logical
name, the last `::` segment of the URN).

- No `location`: say that FinFocus could not place the resource and ask the
  user which declaration to change. Do not search for it by name.
- The declaration builds several resources (a loop, a helper function, or a
  component class): every instance shares the line. Say which other resources
  the edit would change, and ask before going on.
- The value comes from stack config or a variable that other resources read:
  ask before changing it.

## 3. Classify

Nothing in the user's files changes until this step clears the
recommendation.

Ask the user for explicit confirmation first, before touching any file, when:

- the recommendation is a terminate or delete
  (`RECOMMENDATION_ACTION_TYPE_TERMINATE`,
  `RECOMMENDATION_ACTION_TYPE_DELETE_UNUSED`), or `action_detail.terminate`
  is present;
- the resource holds state: a database, volume, disk, bucket, file system,
  cache cluster, queue, or similar.

Then find out whether the change replaces the resource. Copy the project to
a scratch directory, make the edit there, and run `pulumi preview --json`
in the copy. Read the step for the resource's URN. Ask for confirmation
before writing the edit to the user's files when that step is `replace`,
`create-replacement`, `delete-replaced`, or `delete`.

If the user declines, leave the file as it was and move to the next
recommendation. Delete the scratch copy when you are done with it.

## 4. Apply

Change only the property that `action_detail` names, to the value it names:

| Kind | What to change |
| --- | --- |
| `rightsize` | `recommended_instance_type` replaces `current_instance_type`, or `recommended_sku` replaces `current_sku`. |
| `modify` | Each key in `recommended_config` whose current value matches `current_config`. Ask when a key does not map to one resource property. |
| `kubernetes` | `recommended_requests` and `recommended_limits` (`cpu`, `memory`) on the container named by `container_name`. |
| `terminate` | Remove the declaration only after confirmation (step 3). |
| `commitment` | Nothing. A commitment purchase is a billing decision, not code: report `commitment_type`, `term`, `payment_option`, and `recommended_quantity`, and skip it. |

No `action_detail`: the plugin did not say what to change. Report the
`description` and skip the recommendation rather than guess a value.

Do not reformat the file, rename resources, or change anything else.

## 5. Verify

After the edits, run a second preview and price it:

```bash
pulumi preview --json > after.json
finfocus cost projected --pulumi-json after.json --output json
```

For each edited resource, find the row in `finfocus.resources[]` whose
`resourceId` is the URN and report its `deltaMonthly` next to the
recommendation's `estimated_savings`. A row with `error` was not priced: say
so rather than report `$0`. Report any resource in the preview that changed
and was not part of a recommendation.

## Report

End with a table of every recommendation: applied, skipped (and why), or
waiting on the user. List the files changed. Remind the user that nothing was
deployed, dismissed, or committed.
