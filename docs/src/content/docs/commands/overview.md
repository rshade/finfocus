---
title: overview Command
description: Unified cost dashboard combining state, plan, actual costs, projected costs, drift, and recommendations
---

Display a unified cost dashboard combining Pulumi state and plan data with actual
costs, projected costs, drift analysis, and recommendations.

For Pulumi projects, overview, `cost projected`, `cost estimate`, and
`cost recommendations` share one loading step that combines deployed state
with the preview. Unchanged deployed resources and preview-only creates appear
in the live inventory, and the preview takes precedence for resources present
in both. `cost projected` keeps its plan total and reports the full inventory
separately as the stack total. The terminal and web views use the same snapshot.

When a saved preview is supplied with `--pulumi-json` and the project's state
can't be read, overview continues with preview resources only. A warning
identifies the state-availability reason and the number of unchanged resources
omitted by the preview. Plain output writes the warning to stderr. The terminal
dashboard and web overview keep it visible alongside the results. Totals in this
fallback cover only the preview resources. Supply a readable `--pulumi-state`
export with the preview to include deployed resources.

## Usage

```bash
finfocus overview [options]
```

All flags are optional. When `--pulumi-state` and `--pulumi-json` are omitted,
the command auto-detects your Pulumi project and stack from the current directory.

> **Tip:** Running `finfocus` with no arguments inside a Pulumi project directory
> automatically launches the overview without a subcommand.

## Options

The flags, their defaults, and examples are in the generated reference for
[`finfocus overview`](../reference/cli/finfocus_overview.md). `--notify`
sends [budget notifications](../guides/budgets.md#budget-notifications).

## Auto-Detection

When no `--pulumi-state` or `--pulumi-json` flags are provided, `finfocus overview`
locates your Pulumi project automatically. A Terraform directory is projected
with `finfocus cost projected`, which plans that directory or reads
`--terraform-plan`. Overview itself still loads a Pulumi project:

1. Walks up from the current directory to find `Pulumi.yaml`.
2. Runs
   [`pulumi stack export`](https://www.pulumi.com/docs/iac/cli/commands/pulumi_stack_export/)
   to fetch the current state JSON.
3. Runs
   [`pulumi preview --json`](https://www.pulumi.com/docs/iac/cli/commands/pulumi_preview/)
   to fetch the pending-change plan.
4. Uses `--stack` to select a non-default stack (e.g., `--stack production`).

Use `--pulumi-state` / `--pulumi-json` to skip these Pulumi CLI calls and provide
pre-exported files directly. This is useful in CI/CD when you manage the export step yourself.

## Examples

### Auto-detect from current directory (recommended)

```bash
finfocus overview
```

Walks up from the current directory to find `Pulumi.yaml`, exports the current
stack state, and runs `pulumi preview` automatically. Opens an interactive TUI
with progressive data loading.

### Cost-only overview (skip preview)

```bash
finfocus overview --state-only
```

Skips `pulumi preview` entirely, reducing overview time from ~18 s to ~3 s. Shows
cost data from the current stack state without detecting pending infrastructure
changes. In the TUI, the `p` key is still available to run preview on demand.

### Specific stack with auto-detection

```bash
finfocus overview --stack production
```

Same as above but selects the `production` stack instead of the current default.

### Pre-exported files (CI/CD or offline)

```bash
finfocus overview --pulumi-state state.json --pulumi-json plan.json
```

Opens an interactive TUI with progressive data loading. Resources appear as
they're enriched with cost data. Use this when you manage the `pulumi stack export`
and `pulumi preview --json` steps yourself.

### With pending changes from plan

```bash
finfocus overview --pulumi-state state.json --pulumi-json plan.json
```

Shows resources with pending changes and their cost impact.

### Plain text table output

```bash
finfocus overview --pulumi-state state.json --plain --yes
```

Renders an ASCII table suitable for piping or CI/CD environments.

### JSON output for scripting

```bash
finfocus overview --pulumi-state state.json --output json --yes
```

Produces structured JSON with metadata, resources, summary, and errors.

Each resource can carry these additions; existing fields keep their names and
values:

- `location`: where the resource is declared, as a project-relative `file`
  with forward slashes, a 1-based `line`, and a 1-based `column` (omitted when
  the language records none). It is omitted when Pulumi records no position
  inside the project. A position in a dependency or outside the project is
  never shown, and a location is never guessed.
- `modifiedAt`: when the deployed resource last changed (RFC3339). Omitted for
  a preview-only create and for state that records no time.
- `display`: the strings the table prints for that row (`projected`,
  `actual`, `delta`, `status`), so a consumer formats nothing.

`summary.display` holds the table footer strings (`projected`, `actual`,
`delta`), plus `notes` when a total leaves resources out. `budgetDisplay` is
the budget display the dashboard serves (`healthDisplay`, `amountsDisplay`,
`footerDisplay`, `footerNote`, `details`). It's present, with empty
`details`, when there is no budget.

When no plugin returns a budget, JSON output applies the budgets in
`cost.budgets` in the config, the same fallback the interactive dashboard and
`--web` use. `budgets` then lists one entry per enabled scope, in the order
global, providers, tags, types, and each entry's `scope` names it (`global`,
`provider:aws`, `tag:team:platform`, `type:aws:ec2/instance:Instance`). A
scope with `amount: 0` is off and isn't listed. Each entry's health is the
health `--exit-on-threshold` evaluates, except when the rows mix
currencies. Mixed currencies aren't supported: the display counts every
amount in the global budget's currency, while `--exit-on-threshold` and
budget notifications skip evaluation. Because one
resource counts toward several scopes, `budgetDisplay` takes its spend and
limit from the global budget, and its health is the worst across every
configured scope. `footerNote` says so in a short note when more than one
scope is configured, and it's empty otherwise. When the listed entries span
more than one kind of scope, each `details` entry's `groupDisplay` names its
kind (`Global`, `Providers`, `Tags`, `Types`), and the dashboard lists the
entries under those headings. Plugin budgets have no `scope` and no
`groupDisplay`.

In non-interactive runs (plain, JSON, NDJSON), SIGINT and SIGTERM cancel the
load: the Pulumi child stops and every plugin closes before FinFocus exits.

### NDJSON streaming output

```bash
finfocus overview --pulumi-state state.json --output ndjson --yes
```

One JSON object per line, suitable for streaming processors.

### Custom date range

```bash
finfocus overview --pulumi-state state.json --from 2025-01-01 --to 2025-01-31
```

### With caching enabled

```bash
finfocus overview --cache-ttl 300 --pulumi-state state.json
```

Enables a 5-minute cache. The first run enriches all resources via plugin calls and
stores results locally. Subsequent runs within the TTL window show `(cached)` in the
adapter field and complete faster.

### Filter by provider

```bash
finfocus overview --pulumi-state state.json --filter provider=aws --yes
```

### Filter by resource type

```bash
finfocus overview --pulumi-state state.json --filter type=aws:ec2/instance:Instance --yes
```

## Interactive TUI

When running in a terminal (TTY) without `--plain`, the overview launches an
interactive dashboard built with Bubble Tea.

To explore the same data in a browser instead, run `finfocus --web` from the
project directory. It takes the overview's source, date, adapter, and filter
flags. See [Use the browser dashboard](../guides/web-ui.md).

### Keyboard shortcuts

The list view shows a one-line hint under the status bar:

```text
[w] web dashboard · finfocus --web
```

On a narrow terminal the hint shortens to `[w] web`, then disappears. It stays
on one line. The hint isn't shown in plain text, JSON, or the detail view.

| Key | Action |
|-----|--------|
| `Up` / `k` | Move cursor up |
| `Down` / `j` | Move cursor down |
| `Enter` | Open resource detail view |
| `Escape` | Return to list / clear filter |
| `s` | Cycle sort field (Cost, Name, Type, Delta) |
| `/` | Enter filter mode |
| `w` | Close the overview and start the browser dashboard (`finfocus --web`) |
| `p` | In state-only mode, run `pulumi preview`, then apply pending changes and add new resources to the open table |
| `PgUp` / `PgDn` | Navigate pages (when >250 resources) |
| `e` | Toggle expansion of a cluster row (Kubernetes workloads) |
| `Right` | Expand a cluster row |
| `Left` | Collapse a cluster row |
| `r` | In the detail view, retry a cost-history load that failed |
| `q` / `Ctrl+C` | Quit |

### Progressive loading

The dashboard opens immediately and shows a progress banner while fetching cost
data from plugins. Resources update in-place as data arrives.

### Resource detail view

Press Enter on a resource to see a detailed breakdown including:

- Actual cost (MTD) with breakdown by category
- Projected cost (monthly) with breakdown, and a `Pricing` line such as
  `SPOT · risk 0.12 · -62% vs on-demand` when the plugin priced the resource
  as spot and supplied its on-demand price (`spot savings unavailable`
  replaces the saving when it didn't). The interactive list shows `SPOT`
  beside the projected amount, the table and the dashboard list show the full
  label, and JSON rows carry `projectedCost.pricingCategory`,
  `projectedCost.spotInterruptionRisk`,
  `projectedCost.onDemandEquivalentMonthlyCost`, and
  `projectedCost.spotSavingsPercent`.
- Cost drift analysis with extrapolation
- Where the resource is declared (`file:line`), when Pulumi recorded a position
  inside the project
- Optimization recommendations with estimated savings
- Stored cost history for this resource, loaded when the detail view opens.
  The series comes from `cost history collect` for the stack named by the
  resource, not the state-file name. A missing history database leaves this
  section out. A read failure stays in the detail view. Press `r` to try
  again. On a short terminal, Up and Down scroll the detail view so the
  history section and the retry hint stay reachable.
- Blast radius: the resources that depend on this one directly or through
  other resources, shown as an indented tree with a count and a monthly total
  at the top. See [Blast radius](#blast-radius).

### Blast radius

The BLAST RADIUS section answers "what else is affected if this resource
changes?" It reads the dependencies Pulumi records for each resource in the
stack state and, after a preview, in the plan. It makes no plugin calls and
needs no network.

- **What counts as a dependent**: any resource that depends on this one
  directly or through a chain of other resources. Each is listed once, under
  the shortest path. A resource also depends on the provider it was created
  with and on the resources named in its `deletedWith` and `replaceWith`
  options, so a Kubernetes cluster lists the workloads deployed through the
  provider built from it, and a default provider lists every resource it
  manages. Pulumi records a dependency on a component as a dependency on its
  children, so a resource that depends on a component appears under each
  child.
- **The total**: the summed projected monthly cost of the priced dependents
  that will exist. It leaves out dependents a preview deletes, dependents with
  no price, and components, which are listed so the tree stays connected but
  aren't counted. A note under the total says how many were left out. When
  dependents use different currencies, the total is withheld.
- **Markers**: `[new]`, `[updating]`, `[replacing]`, `[deleting]` and
  `[component]` follow the cost. `no price` means the plugin returned none,
  while `$0.00` is a price.
- **Empty and unavailable**: `nothing depends on this resource` means the
  resource is a leaf. `dependency information is not available` appears for
  Terraform and OpenTofu sources and for an empty state, which carry no
  dependency data.
- **State-only runs**: press `p` to run a preview. Dependents that the plan
  creates, changes or deletes appear in the tree after it finishes.

`finfocus --web` shows the same section in the resource detail panel from the
same computation.

## Kubernetes cluster expansion

Rows for Kubernetes cluster resources (EKS, GKE, AKS) expand into workload
rows. The cluster row shows a `▸` marker when collapsed and `▾` when
expanded. Children render indented beneath it.

Two data sources feed the expansion:

- **Projected**: workloads declared in the same Pulumi stack
  (`kubernetes:apps/v1:Deployment`, `StatefulSet`, `DaemonSet`,
  `kubernetes:batch/v1:Job`, `CronJob`) nest under the cluster row and keep
  their individually priced projected cost.
- **Live**: when a usage-source plugin and an allocator plugin are installed
  (e.g. `finfocus plugin install kubernetes`), the cluster is expanded from
  live allocation data grouped by namespace, including idle capacity. Live
  rows re-allocate node cost already shown by other rows, so they're
  excluded from the summary totals.

Overview asks for the run rate. When several usage-source plugins are
installed, it uses the one that accepts a run-rate request, as
`cost cluster` does (see
[Several usage sources](../guides/cluster-costs.md#several-usage-sources)),
so the `kubernetes` and `prometheus` plugins can both be installed. Overview has
no `--usage-source` flag: when two sources both serve the run rate, or two
allocator plugins are installed, the cluster keeps its projected view and a
`†` footnote names the plugins and how to resolve it.

When both are available, live data wins: the projected workload rows are
hidden and a `†` footnote reports how many were suppressed. The summary
resource count still includes the hidden rows and doesn't count the live
namespace rows.

The usage-source plugin is asked for these kubeconfig contexts in order, and
the first one it answers is used:

1. The `overview.cluster_contexts` config mapping (cluster name or full URN
   to context). When a mapping exists, it's the only context tried.
2. The cluster's `name` property, its full ARN (the context name that
   `aws eks update-kubeconfig` writes), and the name segment of its ARN.
3. The current context, for single-cluster stacks only (footnoted as
   assumed).

Set a mapping with `finfocus config set overview.cluster_contexts.<cluster>
<context>`. A cluster with no answering context keeps its projected view.
Clusters that are being deleted, or whose cost lookup failed, aren't
expanded.

Projected grouping needs exactly one cluster in the stack. A stack with more
than one cluster keeps its declared workload rows flat, because core can't
tell which cluster a workload is deployed to. Live expansion still runs for
each cluster that has a name, ARN, or mapping.

In JSON and NDJSON output the rows stay flat: children carry `parentUrn` and
`expansionSource` (`live` or `projected`), and the cluster row carries
`childUrns` in display order. Live namespace rows use the type
`finfocus:k8s/namespace:Allocation` and URNs of the form
`<clusterURN>#ns/<namespace>`.

## Budget Status

The overview command displays budget health information differently depending on
the output mode.

### Visibility by Output Mode

| Mode | Budget Shown | Details |
|------|-------------|---------|
| Interactive TUI | Footer bar + detail view | Color-coded health badge, spend/limit, utilization %. Press Enter for per-budget breakdown with forecasts and triggered alerts |
| Plain (`--plain`) | BUDGET STATUS block after the table | The block `cost projected` prints, filtered by `--budget-scope`. Scoped budgets show overall health and a section per scope kind. A global-only budget shows its budget box |
| JSON (`--output json`) | `budgets` array in output | Full budget health objects with the percent used, forecast spend, and triggered thresholds |
| NDJSON (`--output ndjson`) | Not included | NDJSON is resource-scoped, but budgets are stack-scoped |

### Budget Flags

| Flag | Description | Applies To |
|------|-------------|-----------|
| `--exit-on-threshold` | Exit non-zero when budget threshold exceeded | Plain, JSON |
| `--exit-code` | Exit code when threshold exceeded (0-255) | Plain, JSON |
| `--notify` | Send budget notifications for exceeded thresholds | Plain, JSON, NDJSON |
| `--budget-scope` | Choose which configured budget scopes are listed: `global`, `provider`, `provider=aws`, `tag`, `tag=team:platform`, `type`, `type=aws:ec2/instance:Instance`, comma-separated, as on `cost projected`. Display only: exit codes and notifications still cover every scope, and plugin budgets are never filtered | Interactive TUI, plain, JSON |

### Why is budget status missing in NDJSON mode?

NDJSON emits one object per resource and budgets are stack-scoped, so they
don't fit the per-line streaming model. Use `--output json`, plain output, or
the interactive TUI to see budget details, and `--exit-on-threshold` for
budget enforcement in CI/CD.

The web dashboard has no scope selection: it shows every configured scope
under Budget health.

## Support lifecycle

When a pricing plugin supplies a support calendar, the Support column in
the terminal and web dashboard shows the current phase and the next dated
change. A phase with one window keeps its name, such as `extended`.
Consecutive windows of the same phase are named from their dates and order:
`extended years 1-2`, `extended year 3`, or `extended period 1` when the
dates aren't whole years. A named window is separated from its date by a
comma, as in `extended year 3, 2028-03-01 (+146.00 USD/month)`.

The footer groups resources with transitions in the next 90 days by that
destination label and currency. A move that stays in the same phase says
`moves to`. A move into a different phase says `enters`. When every price
in a group is unknown, the line omits the currency and ends with
`(price change unknown)`. A group that mixes known and unknown prices keeps
the amount and counts the unknown ones.
The projected-cost table also shows this information on the planned resources.

The projected JSON resource includes `supportLifecycle`. In overview JSON
it appears under `resources[].projectedCost.supportLifecycle`. Each window's
`monthlyCost` is the whole-resource monthly price in that resource's currency.

## Output formats

### Table (default)

ASCII table with the following columns:

| Column | Description |
|--------|-------------|
| `Resource` | Resource URN, truncated to the column width. The detail view shows the full URN |
| `Type` | Pulumi resource type (for example `aws:ec2/instance:Instance`). The plain table shortens a value longer than 24 characters |
| `Status` | Lifecycle state with an icon prefix (see below) |
| `Actual(MTD)` | Month-to-date spend from the actual-cost plugin. Plain header is `ACTUAL(MTD)`. The TUI header is `Actual`. `-` when the resource has no billing history |
| `Projected` | Full-month estimate (730 hours) from the projected-cost plugin. Plain header is `PROJECTED`, or `PROJECTED*` in state-only mode. The TUI uses `Projected` and `Projected*`. `-` when there is no projection |
| `Delta` | How this row changes the monthly bill. The plain table prints a positive amount as `+$` and a negative amount as `-$`. Updating or replacing: new projected monthly cost minus the current projected cost. Without a current projected cost, the extrapolated actual is subtracted instead. A row that also lacks an actual cost shows `-`. Creating: the new projected cost. Deleting: minus the extrapolated actual being removed. Active: the drift delta when drift is shown, otherwise `-`. When the preview changes the price of an active resource through one it references, such as a resized task definition: the new projected cost minus the current one |
| `Drift%` | Calendar-month extrapolation of month-to-date spend compared with the projected monthly cost, scaled to the month's length. It's the drift `Delta` divided by that scaled projection, so it isn't the `Delta` column divided by the `Projected` column. `-` when drift isn't shown (fewer than two days have elapsed, at or under 10%, or nothing to compare). A shown value is above 10% and ends with a warning mark |
| `Recs` | Open recommendation count. `N(-M)` when M of them are dismissed. `-` when there are none |
| `Warn` | Conditions for this resource, comma-separated in derivation order: `drift`, `error`, `new`, `calc`, `estimate`. `-` when none apply. A shown drift stays in `Drift%` and is also listed here. `calc` means the actual cost is the bill plus its own rate for the days that haven't posted yet. `estimate` means the actual cost is a state estimate or the plugin marked part or all of it as estimated. The TUI column keeps that list when it fits, and otherwise shows the first name plus `+N` for the rest. `stale` is reserved and isn't shown |
| `Policy` | Worst policy result for this resource: `mandatory fail`, `advisory fail`, `unknown`, or `pass`. `-` when no rule applies or the resource is being deleted. The column appears only when an installed plugin supplies policy rules. See [Check planned resources against policy](../guides/policy-check.md#see-results-in-cost-reports) |

Plain output (`--plain`) from the table renderer. Amounts are sample data, and
the drift percentages assume a 30-day month.
A type longer than the column is shortened, and the last row is the summary:

```text
RESOURCE     TYPE                      STATUS       ACTUAL(MTD)  PROJECTED   DELTA       DRIFT%  RECS  WARN
--------     ----                      ------       -----------  ---------   -----       ------  ----  ----
my-instance  aws:ec2/instance:Inst...  ✓ active     $12.40       $15.00      +$6.20      +42% ⚠  2     drift
my-bucket    aws:s3/bucket:Bucket      ✓ active     $0.83        $1.00       -           -       -     -
my-db        aws:rds/instance:Inst...  ✓ active     $48.20       $50.00      -$8.40      -17% ⚠  1     drift

SUMMARY      prod                      3 resources  $61.43 USD   $66.00 USD  -$2.20 USD
```

A total covers only the resources that have a price on its basis. When none
does, the footer prints `n/a` instead of `$0.00`. When neither total has a
priced resource, a note says that no plugin returned a price and how to install
one. If installed plugins declined every unpriced resource, the note gives the
first resource type, the plugin, and its reason, and counts the distinct
reasons. The resource detail in the terminal UI and the web overview lists each
plugin that declined it. JSON and NDJSON rows have the same lines in an
`unpriced` array, which is omitted when no plugin declined the resource. A
decline isn't an error, so `errors` doesn't list it. When some resources have no
price, the total stays and a note says how many it covers, for example
`Projected: 40 of 52 resources priced`. A resource that a plugin prices at $0
counts as priced, so a stack of free resources still totals `$0.00`. Unpriced
`pulumi:` bookkeeping resources, such as providers, aren't counted, and neither
are unpriced creating resources for the actual total or unpriced deleting
resources for the projected one. Live cluster allocation rows are left out of
the totals and the counts. The web overview shows the same values and notes in
its totals bar.

To see which resources the projected total leaves out, run
`finfocus overview --show-unpriced`. After the plain table it lists each one
with the plugins that declined it, or the lookup failure. The flag selects
plain output and doesn't change JSON or NDJSON. For a failed pricing call the
terminal shows the plugin's error, and the web page shows only the plugin and
status code. In the web overview, the link in the totals bar
(`40 of 52 resources priced, see unpriced`) opens the same list.

The actual and projected lookups fail separately. When one fails, its column
shows `ERR` and the resource counts as unpriced on that basis only. The other
column still shows its amount, and that amount counts in its total and
coverage. Budgets count the same projected costs as the projected total.

A live terminal capture needs a Pulumi stack and a cost plugin. Use the
sample above, or run `finfocus overview --plain --yes` in a project.

**Status icons:**

| Icon | Status | Meaning |
|------|--------|---------|
| ✓ | `active` | Resource exists and is running |
| `+` | `creating` | Resource will be created by the pending plan |
| `~` | `updating` | Resource will be updated by the pending plan |
| `-` | `deleting` | Resource will be deleted by the pending plan |
| `↻` | `replacing` | Resource will be deleted and re-created |

When any projected row is spot, a `Spot exposure:` line follows the summary
with the spot cost, its share of the projected total, and the cost-weighted
interruption risk (for example `2000.00 USD (35.2% of 5678.90 USD), weighted
risk 0.18`). Rows with an unknown risk count as spot but are excluded from the
weighted risk, and the line names how many. It uses the projected (monthly)
amounts only, never the month-to-date column. The web overview shows the same
text in its totals bar.

### JSON

Structured JSON object:

```json
{
  "metadata": {
    "stackName": "prod",
    "region": "us-east-1",
    "timeWindow": { "start": "...", "end": "..." },
    "hasChanges": true,
    "totalResources": 50,
    "pendingChanges": 10,
    "generatedAt": "..."
  },
  "resources": [ ... ],
  "summary": {
    "totalActualMTD": 1234.56,
    "projectedMonthly": 5678.90,
    "projectedDelta": 4444.34,
    "potentialSavings": 500.00,
    "currency": "USD",
    "actualCoverage": { "priced": 48, "unpriced": 0 },
    "projectedCoverage": { "priced": 47, "unpriced": 2 },
    "spot": {
      "spotCost": 2000.00,
      "totalCost": 5678.90,
      "spotShare": 0.3522,
      "weightedRisk": 0.18,
      "spotResources": 2,
      "riskUnknownResources": 0,
      "currency": "USD",
      "display": "2000.00 USD (35.2% of 5678.90 USD), weighted risk 0.18"
    }
  },
  "budgets": [
    {
      "budgetID": "config-global",
      "budgetName": "Global Budget",
      "provider": "config",
      "health": "WARNING",
      "utilization": 85.2,
      "forecasted": 85.2,
      "currency": "USD",
      "limit": 5000.00,
      "currentSpend": 4260.00,
      "scope": "global"
    }
  ],
  "errors": [ ... ]
}
```

`summary.actualCoverage` and `summary.projectedCoverage` count the resources
`totalActualMTD` and `projectedMonthly` cover (`priced`) and leave out
(`unpriced`), with the same exclusions as the table footer. A `priced` count of
0 with an `unpriced` count above 0 means that total is unavailable, not that the
stack is free, and its `summary.display` string reads `n/a`. When both counts
are 0 there was nothing to price, and the total is a real `$0.00`.

`summary.spot` is present only when a projected row is spot. `weightedRisk` is
absent when no spot row has a risk score, or when every spot row that has one
costs $0. `spotShare` is absent when the total is zero.

Each resource object includes `warnings` when a condition applies. The values
are `drift`, `error`, `new`, `calc`, and `estimate`, in that order. An empty list is
omitted. For `calc`, `actualCost` has `billedCost`,
`calculatedCost`, and `billedThrough`, the last billed UTC day. For a
plugin-estimated result, `actualCost` has `estimatedCost` (and `billedCost`
when days are mixed between billed and estimated).
`estimateReason`, when present, is the plugin's status message for a state
estimate, or `"Estimated by the plugin, not a bill"` for a plugin estimate.
The row isn't failed. NDJSON uses the same resource object.

`error` marks a failed cost fetch: the engine returned an error, or a plugin
reported one for that resource, such as a timeout, a failed call, or a
validation failure. The resource's `error` object carries the message and type.
When both lookups fail, it describes the actual cost failure. The top-level
`errors` list has one entry for each failed lookup. A resource whose lookups
both failed appears there twice. A resource that no plugin has a price for,
such as an IAM role, isn't an error.

### NDJSON

One JSON object per line, no metadata wrapper:

```text
{"urn":"urn:pulumi:...","type":"aws:ec2:Instance","status":"active",...}
{"urn":"urn:pulumi:...","type":"aws:s3:Bucket","status":"creating",...}
```

## Exit codes

| Code | Meaning |
|------|---------|
| 0 | Success |
| 1 | Error (invalid input, plugin failure) |
| 130 | Interrupted (Ctrl+C) |

Answering `n` at the pre-flight prompt prints `Cancelled.` and exits 0. Nothing
is priced.

## Filter syntax

Filters use `key=value` format and support:

- `provider=aws` - Filter by cloud provider
- `type=aws:ec2/instance:Instance` - Filter by resource type
- `status=active` - Filter by resource status

A resource must match every filter.

## Troubleshooting

### No cost data shown

Ensure plugins are installed and accessible. Run `finfocus plugin list` to verify.
The overview enrichment requires at least one plugin to fetch cost data.

### Slow loading

The overview fetches cost data concurrently (up to 10 resources at a time).
Large stacks with many resources may take longer. Use `--filter` to narrow scope.

### Drift warnings

A warning icon appears when the extrapolated monthly spend differs from projected
cost by more than 10%. This helps identify resources with unexpected cost changes.
Drift needs at least two elapsed days of data, counted from the start of the
window or from the resource's creation time if that's later. For a resource
that existed all month, that's from the start of the third day.

## License headroom

When a pricing plugin reports an included license, FinFocus groups
resources by publisher, product, and edition. The license charge comes from
the monthly cost breakdown. If the plugin prices both models, **could save
up to** shows the positive difference between the included price and the
bring-your-own-license price. Check eligibility with your license provider.
The comparison leaves stack totals unchanged.
On billed projections, the comparison uses the plugin’s list prices. In the
interactive view, open a resource to see its license details. In the browser,
open **Reports**, then [Licenses](../reference/web-ui.md#licenses-view).

With a matching entitlement source, overview also shows available units by
source and metric. FinFocus reads these values on each run. A missing value
means the source didn't report availability. Zero means no units are spare.

In JSON, the optional `licenses` array contains each group's `resources`
and any reported `available` units. A resource can have a `monthlyCharge`
and `monthlySavings` in its stated currency.
