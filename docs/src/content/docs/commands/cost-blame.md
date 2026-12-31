---
title: cost blame
description: Attribute a daily spend increase to the Pulumi update and the resource change that likely caused it
---

`finfocus cost blame` answers one question: which resource changed the bill on a
day, and did a deployment cause it? It finds days when a resource's daily
actual spend jumped. It then looks for a stack update in the correlation window
before the end of that day. Each jump is printed as a tree that shows the
resource, its cause, and the declaration in the program that creates it.

The command runs the actual-cost pipeline on settled days only. A person or an
agent can go from a daily cost line to a `file:line` in the program without
reading each update by hand. The web dashboard shows the same result in the
Cost view and the Anomalies view. See the [web UI reference](../reference/web-ui.md).
An MCP client calls it as `finfocus-cost-blame`. See the [MCP guide](../guides/mcp.md).

## Usage

```bash
finfocus cost blame
finfocus cost blame --stack prod --output json
finfocus cost blame --from 2026-12-20 --to 2026-12-26 --direction all
finfocus cost blame \
  --urn "urn:pulumi:prod::myapp::aws:rds/instance:Instance::analytics-db"
finfocus cost blame --pulumi-state state.json \
  --filter provider=aws --output ndjson
```

The command takes no positional arguments.

## Reading the output

This is the table output for one inflection with two causes:

```text
+$43.10/day (+$1,310.96/mo) inflection on 2026-12-26
  ├─ Direct (68.0%): Pulumi Update #48 (commit a91f3c2, PR #312, 2026-12-25 21:14Z)
  │    aws:rds/instance:Instance::analytics-db  sku: db.t4g.large → db.r6g.2xlarge  (+$29.30/day, +$891.21/mo)
  │    └─ infra/database.ts:47
  └─ Indirect candidate (32.0%): Pulumi Update #48 (commit a91f3c2, PR #312, 2026-12-25 21:14Z)
       aws:ec2/natGateway:NatGateway::nat-main  (+$13.80/day, +$419.75/mo)
       ├─ 4 created aws:ecs/service:Service resources linked via worker-svc → priv-subnet ← priv-rta → priv-rt ← priv-route → nat-main
       └─ infra/workers.ts:112 (shared by 4 resources)
```

The percentage after each class is the share of that day's increase. Daily deltas
are in the stack currency. Monthly deltas use the daily delta times 730 / 24.
A cause whose `provenance` is `estimated` has an `[estimated]` marker.

Each cause has one of three classes.

- **Direct**: the resource's own configuration changed in the correlation window.
  The line shows the change, such as `sku: db.t4g.large → db.r6g.2xlarge`, and the
  update that made it. When a Pulumi Cloud export is compared, a direct cause can
  also name changed top-level inputs, such as `changed inputs: desiredCount`.
  Only the input names are shown.
- **Indirect candidate**: the resource's own settings didn't change, but a
  resource wired to it did. The command walks the dependency graph up to six hops
  and prints the shortest path. The path can change direction only at a `$0`
  resource that connects others, such as a route table association or a
  route. A candidate is a wiring
  link in the dependency graph. The graph records how resources are connected,
  not which traffic flows. A candidate isn't proof of traffic.
- **Unattributed**: no cause could be verified. The line gives one of three reasons:
  - `no deployment in the correlation window explains this change`: deployment
    history was read, and no update in the window explains the increase. The
    increase may come from outside the stack. The JSON reason is
    `no_correlated_deployment`.
  - `updates in the window could not be verified`: an update ran in the window,
    but the stored data can't show whether it changed this resource. An input
    that became a secret, or stopped being one, also reads this way, because
    secret inputs are never named. The updates are listed as candidates. A failed
    update is marked `failed`. The JSON reason is `unverified_update_in_window`.
  - `deployment history is unavailable`: no deployment history could be read.
    The output adds a `Note:` that names `finfocus cost history collect` and
    `cost.history.pulumi_cloud.enabled`. The JSON reason is
    `deployment_history_unavailable`.

A rotated secret isn't flagged. Pulumi encrypts every secret again on each
update, even when the secret is the same. The command ignores a difference in
the encrypted text alone. If an update changed only the value of a secret, it
isn't listed as a cause or a candidate.

When a declaration is shared, the line says how many stack resources share it,
such as `(shared by 4 resources)`. Editing that line changes all of them. A
YAML program or a resource that has left the program has no `location`. Its URN,
update, and configuration change are still reported.

When no jump matches, the output reads:

```text
No spend inflections detected in 2026-12-20..2026-12-26 (14 resources considered).
```

### Shifts below the minimum

`--min-delta` hides daily changes under `1.00` by default. On a small stack,
that can be all of them. When the minimum is the only reason that shifts are
missing, a note counts them:

```text
Note: 2 shifts below the minimum daily change are not listed. To list every shift, run finfocus cost blame with --min-delta 0.
```

The note counts only shifts in the window that match `--direction`. To leave out
noise, it skips changes under `0.10` a day, unless the resource is shown to have
been created or deleted. `--min-delta 0` lists those small changes too, so it can
list more shifts than the note counts.

## Window and settled days

Provider bills take up to 48 hours to post. A day still posting can show
a false drop or hide a spike. The command scores only settled days.
The last settled day ends at `SettledCutoff`, the last UTC midnight at least
48 hours before now.

The defaults are:

- `--from` is seven days before `SettledCutoff`.
- `--to` is the last settled UTC day. A series with only estimated days runs to
  the last complete UTC day instead. If the report also covers billed days, a note
  says where they stop.

A date-only `--to` includes that whole UTC day. An RFC3339 value is used as
given. Only whole UTC days inside the window are compared. A window with no
whole day, such as 06:00 to 18:00 on one day, compares nothing.

If `--to` is later than the last settled day, the comparison of billed days
stops at the last settled day and a note says so. The header and `window.end` in
JSON still show the date you asked for. `availability.settledThrough` in JSON
shows the last day whose bill has settled.

Each resource is scored against earlier days of the same provenance. A baseline
needs at least five prior days, and by default up to seven are loaded. So the
first five days of stored data only build the baseline. No inflection is
reported for them.

Other rules that affect the result:

- A missing day is a gap. It's never read as `$0`. A resource whose earlier
  days weren't collected doesn't show a false jump from `$0`. The exception is a
  create recorded in the window, or a `pulumi:created` time in it.
- A replaced resource isn't new spend. Providers bill by cloud ID, so the days
  before the replacement are missing when FinFocus never recorded the earlier ID.
  The change in cost isn't listed then, and a `Note:` names the resource. Run
  `finfocus cost history collect-daily` regularly to keep the earlier days. When
  Pulumi Cloud isn't read and one update both created and replaced resources, a
  replaced one can still look new.
- Between two days with a cost, a missing day counts as `$0` only when an update
  is shown to have deleted the resource. If the resource was created again, the
  drop and the rise are both reported. One deletion explains only one drop.
- An imported resource isn't new spend when a plugin returns its earlier bills.
  Pulumi records the import time as the creation time. The bill request
  includes the days before it. Without earlier bills, the resource looks
  new.
- Days with different provenance (`billed`, `estimated`, or `unknown`) are never
  compared. A resource with any billed day uses only its billed days. A resource
  whose days are all estimated is scored on those days and marked `estimated`.
  When a resource has both, the plugins are asked for the missing bills. A
  `Note:` says so when days without a bill were left out.
- A sustained shift is reported once, on the day it starts. Later days at the
  new rate aren't reported again.
- A change made partway through a day bills part of that day at each rate. It's
  reported once, on the day of the change, with the cost of the next, full day as
  the new rate, as long as both days pass the thresholds. If another update that
  may have changed the resource ran on the next day, both days are reported.
- A new resource is judged by its first full day, so a small or `$0` first
  day doesn't hide it. A resource deleted partway through a day is reported as
  one drop to `$0`.
- A resource that appears from `$0` is reported when a create is recorded in the
  window. A drop to `$0` (a deletion) is reported only with `--direction decrease`
  or `all`. A failed update that created or deleted the resource also proves it,
  but it's listed as a candidate, not as the cause.

## Flags

| Flag | Effect |
| --- | --- |
| `--from`, `--to` | The window, as `YYYY-MM-DD` or RFC3339. See [Window and settled days](#window-and-settled-days). |
| `--direction` | `increase` (default) reports rising spend, `decrease` falling spend, and `all` both. |
| `--urn` | Limits the attribution to one exact resource URN. At most 1024 bytes. |
| `--correlation-window` | How far back from 23:59:59 UTC on the inflection day to look for updates. Default `48h`. A whole number of seconds, greater than zero and at most `720h`. |
| `--min-delta` | Smallest daily change to report, in the stack currency. Default `1.00`. Zero or more. |
| `--pulumi-state` | Reads a Pulumi state export in JSON. `--stack` is ignored with it. |
| `--adapter` (`-a`) | Limits the actual-cost fallback queries to one plugin. |
| `--filter` (`-f`) | Filters target resources by `type`, `status`, or `provider`, as `key=value`. A resource that has left the stack never matches `status`. |
| `--output` | `table`, `json`, or `ndjson`. |

The generated [`finfocus cost blame`](../reference/cli/finfocus_cost_blame.md)
reference lists every flag with its default and type.

## Deployment history

The command looks for updates in the correlation window. The window is the 48
hours that end at 23:59:59 UTC on the inflection day, by default. It reads four
sources:

- Local cost history checkpoints, written by `finfocus cost history collect`
- Local `pulumi stack history --json`, with the git commit, branch, and pull
  request when the update recorded them
- Local resource identity history
- Pulumi Cloud stack updates

Only completed updates of kind `update` or `destroy` count.

A self-managed backend (Amazon S3, Google Cloud Storage, Azure Blob Storage, or
local files) doesn't number its updates. They're listed without a number, as
`Pulumi update`. The stack before and after them can't be compared, so what they
changed isn't verified, and a note says so. The exception is a resource whose
recorded creation time matches the update.

A Terraform project has no deployment history here. Its shifts are listed
without a cause, and a note says so. Resources that the plan would create aren't
counted, because they have no bill yet.

The command adds nothing to the cost history or the resource history. When it
reads Pulumi Cloud, it refreshes the stored copy of the stack's update list.

The setting `cost.history.pulumi_cloud.enabled` decides how Pulumi Cloud is read. It takes one of three values.

- `false` (default): the command doesn't read Pulumi Cloud. Updates still come from
  `pulumi stack history`, but a change is confirmed only where collected
  checkpoints surround the update.
- `auto`: reads Pulumi Cloud when it can be reached, and compares the stack
  before and after each update near a shift. When it can't be reached, a note
  says so, and the command still runs.
- `true`: an unreadable Pulumi Cloud is an error, and the command exits `1`.
  The backend must be Pulumi Cloud. Any other backend exits `2`.

Missing local files never make the command fail. With no local history files,
the command still reports from live plugin data and marks the deployment history
as unavailable.

## Plugin failures and routing resources

A failed pricing call is never read as a day without data.

- If some actual-cost calls fail and no other plugin answers, the command still
  exits `0`. `availability.failedResources` counts those resources, and a note
  says so. The plugin's error text isn't included in the note.
- If every call fails and no stored day can be used, the command exits `1`.
- Having no cost for a resource, or not pricing its type, isn't a plugin
  failure. A note counts those resources, such as a VPC or a subnet.
- When no source has daily costs, `availability.dailySource` is `unavailable`.

Connector nodes only count as zero cost when their price is `$0` or no plugin
prices their type. A failed pricing call isn't evidence of zero cost. So a
plugin that fails to price a routing resource, such as a route table, a route,
or an association, can hide the path to a NAT gateway. The gateway may then be
reported as unattributed instead of as an indirect candidate.

## Exit codes

| Code | Meaning |
| --- | --- |
| `0` | The analysis finished. This includes runs that find nothing, some failed calls, no daily data, or unavailable optional history. |
| `1` | An internal or plugin error, every live call failed with no usable stored day, or Pulumi Cloud couldn't be read while `cost.history.pulumi_cloud.enabled` is `true`. |
| `2` | Invalid input. This covers a malformed date, `--to` not after `--from`, a window over 366 days, an unknown `--direction` or `--output`, a `--correlation-window` outside `0` to `720h`, a negative or non-finite `--min-delta`, a `--urn` over 1024 bytes, a bad `--filter`, and `pulumi_cloud.enabled: true` with a backend that isn't Pulumi Cloud. |

## Output formats

### JSON

`--output json` prints one object. Its top-level fields are `stack`, `window`,
`direction`, `correlationWindowSeconds`, `minDelta`, `considered`, `currency`,
`availability`, `inflections`, and `display`. `considered` is the number of
resources in scope after `--filter` and `--urn`. It includes resources without
cost data, which can't be compared. An empty `inflections` array is still a
complete answer.

Each inflection has the date, the daily and monthly deltas, and a `causes` array.
Each cause has these fields:

- `urn`, `resourceType`, and `classification` (`direct`, `indirect`, or
  `unattributed`)
- `provenance`, `baselineDaily`, `observedDaily`, `dailyDelta`, `monthlyDelta`,
  `percentChange`, and `sharePercent`
- `primaryUpdate` for a direct cause, with `version`, `timestamp`, `commit`,
  `pullRequest`, `result`, and `source`
- `transitions` (field, before, and after) and `indirectDrivers` for an indirect
  candidate, with the `path` and `pathDisplay`
- `unattributedReason` for an unattributed cause
- `candidateUpdates`, the other updates in the window that could matter
- `location` (`file`, `line`, `column`, and `display`), when the declaration is known
- `display`, with the same values as pre-formatted strings

A trimmed direct cause:

```json
{
  "urn": "urn:pulumi:prod::demo::aws:rds/instance:Instance::analytics-db",
  "classification": "direct",
  "provenance": "billed",
  "dailyDelta": 29.3,
  "monthlyDelta": 891.21,
  "sharePercent": 67.98,
  "primaryUpdate": {
    "version": 48,
    "commit": "a91f3c2",
    "pullRequest": "312",
    "result": "succeeded",
    "source": "pulumi_cloud"
  },
  "transitions": [
    { "field": "sku", "before": "db.t4g.large", "after": "db.r6g.2xlarge" }
  ],
  "location": { "file": "infra/database.ts", "line": 47, "column": 18 }
}
```

Every amount, percentage, and label in `display` is produced by the CLI. Scripts
should read the `display` strings for text and the numeric fields for math.

### NDJSON

`--output ndjson` prints one JSON line for each inflection. It prints nothing when
there are no inflections. Availability notes go to stderr.

### Table

`--output table` prints the tree from [Reading the output](#reading-the-output). Availability notes print once as
`Note:` lines after the tree. Output for a run that finds nothing is one
line, shown in [Reading the output](#reading-the-output).

## MCP

The command is exposed as the MCP tool `finfocus-cost-blame`. Its arguments are
the flags in [Flags](#flags). See the [MCP guide](../guides/mcp.md).
