---
title: User Guide
description: Complete guide for end users - install, configure, and use FinFocus
---

This guide is for anyone who wants to **use FinFocus** to see costs for their Pulumi
infrastructure.

## Table of Contents

1. [What's FinFocus?](#whats-finfocus)
2. [Installation](#installation)
3. [Quick Start](#quick-start)
4. [Cost Types](#cost-types)
5. [Cost History](#cost-history)
6. [Common Workflows](#common-workflows)
7. [Configuration](#configuration)
8. [Budget Management](#budget-management)
9. [Output Formats](#output-formats)
10. [Filtering and Grouping](#filtering-and-grouping)
11. [Debugging and Logging](#debugging-and-logging)
12. [Logging Configuration](#logging-configuration)
13. [Troubleshooting](#troubleshooting)

---

<a id="what-is-finfocus"></a>

## What's FinFocus?

FinFocus is a command-line tool that calculates cloud infrastructure costs from your Pulumi infrastructure definitions.

**Key Features:**

- 📊 **Projected Costs** - Estimate costs before deploying
- 💰 **Actual Costs** - See what you're actually paying
- 🔌 **Multiple Cost Sources** - Works with Vantage, local specs, and more
- 🎯 **Flexible Filtering** - Filter by resource type, tags, or custom criteria
- 📈 **Cost Aggregation** - Group costs by provider, type, date, or tags
- 📱 **Multiple Formats** - Table, JSON, or NDJSON output

---

## Installation

### Prerequisites

- **Pulumi CLI** installed and working
- **Go 1.27.1+** (if building from source)
- **Cloud credentials** configured (AWS, Azure, GCP, etc.)

### Option 1: Download Binary (Recommended)

Download a prebuilt binary for Linux, macOS, or Windows from
[GitHub Releases](https://github.com/rshade/finfocus/releases).

### Option 2: Build from Source

```bash
git clone https://github.com/rshade/finfocus
cd finfocus
make build
./bin/finfocus --help
```

### Verify Installation

```bash
finfocus --version
finfocus --help
```

---

## Quick Start

### 1. Generate Pulumi Plan

```bash
cd your-pulumi-project
pulumi preview --json > plan.json
```

### 2. View Projected Costs

```bash
finfocus cost projected --pulumi-json plan.json
```

**Output:**

```text
RESOURCE                          TYPE                MONTHLY   CURRENCY
aws:ec2/instance:Instance         aws:ec2:Instance    $7.50     USD
aws:s3/bucket:Bucket              aws:s3:Bucket       $0.00     USD
aws:rds/instance:Instance         aws:rds:Instance    $0.00     USD

Total: $7.50 USD
```

#### Spot pricing

When a plugin prices a resource as spot (it can be interrupted), `cost projected`,
`cost estimate`, and the overview mark it with a `SPOT` tag and the plugin's
interruption risk, for example `SPOT · risk 0.12`. The Pulumi analyzer's
per-resource cost diagnostic shows the same label after ` | `, following the
cost line. A risk below 0.005 reads
`SPOT · risk <0.01`. A risk of 0.0 reads `SPOT · risk unknown`, because
protobuf can't tell a zero score from an unset one. The tag is plain text,
so it appears with `NO_COLOR` and `--plain`. JSON and NDJSON carry
`pricingCategory` (`DYNAMIC` for spot) on cost results where the plugin set a
category. They carry `spotInterruptionRisk` only for spot results with a known
risk, so an absent value on a `DYNAMIC` result means unknown. Resources
priced on demand show no tag.

The tag also states the saving against on demand when the plugin supplies its
own on-demand price for the resource, for example
`SPOT · risk 0.12 · -62% vs on-demand` (the spot price is 62% below the
on-demand price). A spot price above on demand reads `+15% vs on-demand`.
FinFocus never estimates the on-demand price itself. When the plugin sends
none, sends an on-demand price of 0, or sends one so small that the saving
exceeds 999%, the tag reads
`SPOT · risk 0.12 · spot savings unavailable`, never `0%`, because 0% would
claim that spot costs the same as on demand. JSON and NDJSON carry
`onDemandEquivalentMonthlyCost` (the plugin's figure, kept even when it's 0)
and `spotSavingsPercent` (positive when spot is cheaper, absent when it can't
be computed) on spot results. Neither appears on a result that isn't spot,
and an invalid plugin value (negative or not a number) is dropped.

When any resource is spot, the cost diff also reports the exposure: the spot
cost, its share of the total, and the cost-weighted interruption risk. For
example, `Spot exposure  400.00 USD (40.0% of 1000.00 USD), weighted risk 0.18`.
A resource with an unknown risk counts as spot but is left out of the weighted
risk, and the line says how many were left out. When no resource has a risk
score, the weighted risk reads `unknown`, never `0.00`. A cost diff adds a
`Spot change` line with the spot cost before, after, and the difference, counting a
replaced resource once. JSON carries these as `summary.spot` (and
`spotChange` for a diff). The figures are informational: they don't feed
budgets, exit codes, or CI gates. A total with no spot resource, or with mixed
currencies, shows no exposure.

A plugin can also recommend moving a resource to spot. `cost recommendations`,
the recommendations TUI, the overview detail, and the web Recommendations page
show such a recommendation with its savings and the same label without the
on-demand part, for example `SPOT · risk 0.12` or `SPOT · risk unknown`. The
table adds a `PRICING` column only when a listed recommendation is spot. JSON
and NDJSON carry `pricing_category` (`DYNAMIC`) and `spot_interruption_risk`
(absent when unknown). The risk only annotates: core never reorders or hides a
recommendation by risk. Dismissing one works like any other recommendation,
and `--include-dismissed` still shows it as spot. Which resources qualify, and
the savings, come from the plugin (aws-ce for AWS).

On the web Recommendations page the label sits under the action in the Action
column, and each resource is named by the last segment of its URN. The full
URN is in the button's tooltip and the detail. The detail explains that the
spot risk is the chance the spot capacity is interrupted, which is separate
from the scorer's `Risk` signal.

### 3. (Optional) View Actual Costs

Requires plugin configuration. See [Configuration](#configuration).

```bash
finfocus cost actual --pulumi-json plan.json --from 2024-01-01
```

---

## Cost Types

### Projected Costs

**Definition:** Estimated costs based on your infrastructure definitions

**When to use:**

- Before deploying infrastructure
- During planning and design phases
- Comparing different infrastructure options

**Command:**

```bash
finfocus cost projected --pulumi-json plan.json
```

### Actual Costs

**Definition:** Real costs from your cloud provider's billing system

**When to use:**

- After infrastructure is deployed and running
- Cost optimization and analysis
- Budget tracking and reporting

**Command:**

```bash
finfocus cost actual --pulumi-json plan.json --from 2024-01-01 --to 2024-01-31
```

**Note:** Requires plugin setup (Vantage, OpenCost, etc.)

---

## What-If Estimate Editor

`finfocus cost estimate` opens an interactive editor on a terminal. It uses the
same property policy as the web What-If view. For a reviewed AWS type, the
editor lists the pricing inputs first and hides the other properties. A plugin
input the resource does not carry is an empty row. Those rows appear only while
aws-public serves the estimate. Press `a` to show all properties and `a` again
to hide them. A property you edited stays visible, including after a pricing-mode
change that drops its row.

Identity metadata (`id`, `arn`, `urn`, and `pulumi:` or `terraform:` keys) sits
in a **Read-only** block under the table. The cursor can't enter it, and an
override of those keys is refused. A type that isn't reviewed shows every safe
property and a note saying so. Credential-like properties and Pulumi secrets are
never shown.

## Cost Forecast

`cost forecast` prices the current plan, then projects that monthly cost
forward. A plugin can mark a resource `none`, `linear`, or `exponential`.
`--growth-rate 0.10` is 10% per month. Linear growth is
`base * (1 + rate * month)`. Exponential growth compounds. The current
monthly price doesn't change.

The default view is an ASCII chart for 12 months ahead. `--output json`
returns the points with timestamps. When `--stack` has cost history in the
same currency, that series is included. A missing history file doesn't fail
the command. The interactive history chart is a separate view.

```bash
finfocus cost forecast --pulumi-json plan.json --growth-type linear --growth-rate 0.10
finfocus cost forecast --stack prod --months 6 --growth-rate 0.05 --output json
```

Full page: [cost forecast](../commands/forecast.md)

## Cost Anomalies

`cost anomalies` lists resources whose costs broke from their reference by
more than a documented cutoff. A resource with 15 or more stored daily actuals
in one currency (14 earlier days plus the day under test) is scored: its most recent complete UTC day is compared with the
median of the days before it. The resource gets `method: robust-median` only
when the median absolute deviation of those days isn't zero and the day's
robust z-score reaches 3.5. That row replaces the resource's drift row. A
resource without that much daily history, or whose most recent day doesn't
qualify, keeps `method: drift`, the overview's own calculation:
its month-to-date run-rate has diverged from the projected month by more than
10%. Each row has a baseline and an observed figure, the deviation, and the
percent drift (omitted when a robust-median median is 0). JSON output also
reports how many rows were considered, so an empty list isn't mistaken for a
failed run. The daily series belongs to one stack: `--stack` names it, and the
stack named in the loaded resources does otherwise. It's also available to MCP clients
as `finfocus-cost-anomalies`.

```bash
finfocus cost anomalies --stack prod
finfocus cost anomalies --pulumi-state state.json --output json
```

Full page: [cost anomalies](../commands/cost-anomalies.md)

## Cost History

`cost history` stores a projected-cost snapshot for each successful Pulumi
update and charts that timeline later without calling plugins.

`collect` needs the Pulumi CLI and a cost plugin. It keeps successful
`update` and `destroy` checkpoints. A destroy is stored as $0 with the
annotation `Stack destroyed`. `view`, `list`, `diff`, `prune`, and `export`
read the per-stack database only. `--versions` defaults to `0` (every
checkpoint not already stored).
`--versions 1` keeps the newest checkpoint, which is the post-deploy
pattern. CI recipes are in [CI/CD cost tracking](ci-cd-cost-tracking.md).

`collect` prices cloud resources only. Pulumi's own resources, such as the
default provider (`pulumi:providers:aws`), are skipped. If a plugin has no
price for another resource, `collect` stops with `no plugin available for
resource type` and stores nothing for that update, so a checkpoint never holds
an understated total. This includes a resource whose type an installed plugin
declines to price.

`collect` prices each checkpoint the way `cost projected --pulumi-state` prices
deployed state. Both read properties the same way, and both pass the same
references between resources. An AWS resource uses its own region first. When
it has none, it uses the region its provider sets. A checkpoint that's already
stored keeps the price it was stored with, because `collect` skips stored
versions. To reprice history that an earlier release collected, move
`<project>@<stack>.history.db` aside, and the legacy `<stack>.history.db` if
present. Then run `collect` again. Keep the old files until the new one is
complete. A version that Pulumi can no longer export is skipped. Its price
remains only in the old files, and only if one of them stored it.

`import` and `refresh` updates are skipped by design. A checkpoint is a
deployment of the program, so cost that an import adds first appears at the next
update. `collect` reads the whole Pulumi history, page by page, not only the
newest updates.

`collect` can run for minutes, so it isn't offered as an MCP tool, where it
would stall the server's other calls. Run it from the CLI. `list` skips a
database it can't open, such as one a running `collect` holds locked, and says
which on stderr. `view --provider` stops with an error when no snapshot has that
provider, rather than drawing a $0 line, and its caption and amounts use the
snapshots' currency.

`view` warns when the selected range mixes currencies and charts the
currency with the most snapshots. `--currency USD` keeps one currency.
`--strict` stops instead of dropping the others.

`diff` compares two stored snapshots by resource URN and prints the
monthly cost impact. `--from` and `--to` take a version such as `v35` or
a date such as `2025-03-15`. `--to` defaults to the most recent snapshot.
`--threshold` hides smaller changes. `--output json` prints the delta.

`prune` deletes old snapshots for one stack. `--keep` retains the newest
snapshots. `--older-than` takes a duration such as `365d`, `6m`, or `2y`.
`--dry-run` prints the plan. `--force` skips the confirmation. After a
delete, the database is compacted. Set `cost.history.retention.auto_prune`
to apply `max_snapshots` and `max_age_days` after `collect`. The same
`auto_prune` and `max_age_days` settings delete daily actual points older
than that many days after `collect-daily`, and after `overview`, `cost actual`,
or the dashboard saves billed days. `max_snapshots` applies only to projected
checkpoints. Which file supplies the limits is under
[Billed days saved automatically](#billed-days-saved-automatically).

`export` writes the same database as JSON, CSV, or NDJSON. `--from` and
`--to` limit the dates. `--provider` keeps one provider's monthly cost.
When a stack has history, `cost projected` and `cost actual` add a Trend
column of Unicode block sparklines. A stack with no history file omits
that column.

```bash
finfocus cost history collect --stack dev
finfocus cost history collect-daily --stack dev
finfocus cost history view --stack dev
finfocus cost history view --stack dev --currency USD
finfocus cost history list
finfocus cost history diff --stack dev --from v35 --to v42
finfocus cost history export --stack dev --format json
finfocus cost history prune --stack dev --older-than 365d --dry-run
```

On an interactive terminal, `cost history view` opens a chart of projected
monthly costs. Use the arrow keys to pan, plus and minus to zoom, and Home or
End to jump to the first or last checkpoint. Press `s` to split by provider,
Tab to highlight a provider, and `b` to toggle applicable monthly budget
thresholds. Triangles mark deployments. Press `d` for the nearest deployment's
details, `1` through `9` to jump to a deployment, and `q` to quit. Use `--plain`
to print the chart. Redirected output also prints the chart by default.

`collect-daily` stores one actual-cost amount per resource, per UTC day, and
per currency in `<project>@<stack>.daily.db`. It doesn't change the projected
timeline. With no dates, the window is the last 30 complete UTC days. A plugin
that omits daily amounts is skipped, and a day it doesn't send is left as it
was. A later run keeps a stored billed amount when the new rows for that
resource and UTC day are an estimate, including an estimate in another
currency. A day written before provenance was recorded is kept the same way.
A later bill still replaces a stored bill, and the store records a day as
billed only when every row for that day is billed. The table and
`--output json` report how many days were kept (`keptDays`), along with the
stored, skipped, and failed counts. A dry run doesn't read the store, and it
doesn't report kept days.

Each stored day also records the resource's cloud ID, or its ARN when it has no
cloud ID. When Pulumi replaces a resource, the replacement keeps the URN, but
the two have separate days in the store. `cost anomalies` still reads one series
per URN and adds the two on a day both have a cost. A cost never counts twice:

- An AWS replacement can keep the old ARN, as a database recreated under the
  same name does. Both then have the same bill, so it counts once.
- An estimate from an earlier run is left out when a later run stored that day
  for the replacement. The day then has only the later run's cost, plus any
  bills stored for the old resource.

FinFocus v0.5.20 changed the file format to hold that ID. The first command
that saves a day upgrades the file in one step and keeps every stored day. When
that command is `overview`, `cost actual`, or the dashboard, it prints one notice
on stderr. Days stored before the upgrade have no cloud ID. FinFocus
v0.5.19 and earlier refuse an upgraded file with `unsupported daily actuals schema version 2` and
don't change it. They refuse a file that a later version created in the same
way, so upgrade every machine and CI job that shares the file. To
go back to an earlier version, restore a copy of the file from before the
upgrade.

Run `collect-daily` beside `collect` after a deploy when you want a baseline that isn't
tied to checkpoints.

Each stack of each project has one database, `<project>@<stack>.history.db`,
so projects that share a stack name such as `dev` get separate histories. The
directory is `FINFOCUS_HISTORY_DIR`, then `cost.history.directory`, then
`history/` under the FinFocus config directory. FinFocus takes the project from
a fully qualified `--stack org/project/dev`, otherwise from the `Pulumi.yaml`
in the current directory or its closest parent that has one. A database never accepts snapshots from another
project, and `list` shows each one as `project/stack`.

Databases written by earlier versions are named `<stack>.history.db`. They keep
working: the project is read from the resource URNs they hold, and a project
that doesn't own one gets a new file instead of sharing it. Outside a project
directory, `--stack dev` uses a single matching database, and asks for a project
when several match. `view --output json` prints the snapshots and annotations.
`--plain` forces the text chart.

### Billed days saved automatically

Cloud providers return daily bills for each resource only for a short time. AWS
keeps them for 14 days. From v0.5.20, `overview`, `cost actual`, and each stack
open in the web dashboard save the billed days they fetch to the same file.
You don't need a flag, and the provider doesn't get an extra request. The
command's output and exit code stay the same.

A day is saved only when the plugin marks it as billed, sends a separate amount
for each day, and the day is complete and at least 48 hours old. Estimated days
are never saved this way. Use `collect-daily` to store those. Some days aren't
saved:

- A default `overview` or dashboard covers the current month to date. The last
  two or three days of a month settle after the next month starts, so it never
  saves them. West of UTC it also skips the first day of the month, because the
  month starts partway through that UTC day.
- An answer from the cost cache saves nothing. The run that filled the cache
  usually saved its days. A `--dry-run` or a command that doesn't save can fill
  it too, and then the days are saved by the first run after the entry expires.
- A resource with only one billed day in a longer window isn't saved, because one
  amount can also be the total for the whole window. The first
  day of a new resource waits until a second day has an amount. If that never
  happens, because you deleted the resource the day you created it, its bill
  isn't saved.
- When two cloud resources share a URN and one of them has no bill for a day,
  that day isn't saved for either one. After a replacement, this ends two days
  after the new resource is created. If the old resource still exists then,
  because its deletion failed or your program retains it, the total for the URN
  can read low.
- When the provider also sends a charge that covers several days, such as a
  monthly fee, the resource's daily bills leave that charge out, so they aren't
  saved.
- `cost anomalies`, `cost compare`, `cost push`, and `asset export` don't save
  billed days. Neither does a run with `--dry-run`.

To save the end of last month, run either command while the provider still
returns those days:

```bash
finfocus cost actual --stack dev --from 2026-12-28 --to 2027-01-01
finfocus cost history collect-daily --stack dev \
  --from 2026-12-28 --to 2027-01-01
```

Each machine has its own file, so a bill is kept only where FinFocus ran while
the provider still returned it. For a complete record, schedule `collect-daily`
on one machine.

When the days can't be saved, the command prints one warning on stderr and
finishes as usual. This happens when another process is using the file, the
file is read-only, or the file is damaged. FinFocus never deletes or
changes a file it finds damaged, because the bills in it can be older than
what the provider still returns. Move the file away to start a new one. The
format has no checksum, so FinFocus can't notice every kind of damage. Back up
the file if you depend on it.

Automatic saving follows `auto_prune` and `max_age_days` under
`cost.history.retention`. Those settings, and `cost.history.retention_days`
for `history.db`, come from the global configuration unless the project set
`cost.history.directory` to a directory inside the project. FinFocus then uses
the project's retention for that directory only. Every other directory,
including the default and one named by `FINFOCUS_HISTORY_DIR`, follows the
global configuration. `FINFOCUS_HISTORY_RETENTION_DAYS` still overrides
`retention_days`. An ignored project setting is logged once, with the key and
no value, so a repository you clone can't delete history outside itself.
`collect`, `collect-daily`, and cleanup of `history.db` all follow this rule.
`cost history prune` still uses the limits you pass on the command.

A project that sets retention and keeps history in the global directory, which
is common in CI, no longer gets that cleanup. Move the setting to the global
configuration, or set `cost.history.directory` to a directory inside the
project. With a project directory, also set `cost.history.retention_days` in
the project file if you need more than 90 days, because the global value no
longer applies there. Existing history stays in the old directory. See
[Resource History](resource-history.md) before you copy it.

To turn automatic saving off, set `cost.history.enabled` to `false` or
`FINFOCUS_HISTORY_ENABLED=false`. FinFocus then doesn't create a file.
`collect-daily` still works.

`cost anomalies` and the Anomalies page read the same file. After about 15 saved
days they can score a resource by its own daily costs, even if you never ran
`collect-daily`.

---

## Automatic Pulumi Integration

FinFocus detects the Pulumi project and runs the appropriate Pulumi CLI command
when you run `finfocus cost projected` or `finfocus cost actual` inside a Pulumi
project directory. No flags required.

### Simplified Workflow

```bash
# Just cd into your Pulumi project and run
cd my-pulumi-project/
finfocus cost projected

# For actual costs
finfocus cost actual
```

This replaces the manual two-step workflow:

```bash
# Old workflow (still supported)
pulumi preview --json > plan.json
finfocus cost projected --pulumi-json plan.json
```

### How Auto-Detection Works

1. FinFocus looks for `Pulumi.yaml` or `Pulumi.yml` in the current directory and
   parent directories
2. It verifies the `pulumi` CLI is available in your PATH
3. It determines the active stack (or uses `--stack` if provided)
4. For projected costs: runs `pulumi preview --json`
5. For actual costs: runs `pulumi stack export` and auto-detects the date range from
   resource timestamps

### Stack Selection

Use `--stack` to target a specific stack without changing your active stack:

```bash
finfocus cost projected --stack production
finfocus cost actual --stack staging
```

### Precedence Rules

- Explicit file flags always take priority: `--pulumi-json` or `--pulumi-state`
- When no file flag is provided, auto-detection is attempted
- `--stack` only applies during auto-detection (ignored with file flags)

### Requirements

- The `pulumi` CLI must be installed and available in PATH
- You must be inside a Pulumi project directory (or a subdirectory)
- Environment variables for your cloud provider and Pulumi backend must be configured

### Auto-Detection Errors

If auto-detection fails, you'll see actionable error messages:

- **"`pulumi` CLI not found"**: install from <https://www.pulumi.com/docs/install/>
- **"no Pulumi project found"**: Run from a directory containing `Pulumi.yaml`
- **"no active Pulumi stack"**: Use `--stack` to specify one, or run `pulumi stack select`

---

## Zero-Click Cost Estimation (Analyzer)

FinFocus can integrate directly with the Pulumi CLI as an Analyzer, providing instant
cost estimates during `pulumi preview`. This eliminates the need for a separate
`finfocus` command to see projected costs.

For detailed setup instructions, refer to the
[Analyzer Setup Guide](../getting-started/analyzer-setup.md).

---

### Cross-Provider Aggregation

FinFocus supports aggregating costs across multiple cloud providers and services, allowing
you to get a holistic view of your infrastructure spending. This feature is particularly
powerful when combining actual cost data from various plugins.

### Daily Cost Trends

View daily cost trends across all configured providers for a specific period:

```bash
finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --to 2025-01-31 --group-by daily
```

### Monthly Comparison

Generate a monthly cost comparison. You can output this as JSON for further processing:

```bash
finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --group-by monthly --output json
```

## Sustainability Metrics

FinFocus now supports sustainability metrics, allowing you to estimate the carbon footprint of your infrastructure.

### Carbon Footprint

The table output includes a "CO₂" column showing the estimated carbon emissions for supported resources.

**Example Output:**

```text
RESOURCE                      TYPE              MONTHLY   CURRENCY  CO₂
aws:ec2/instance:Instance     aws:ec2:Instance  $7.50     USD       12.5 kg
```

### Utilization Rate

You can adjust the assumed utilization rate for sustainability calculations using the
`--utilization` flag. The default is 1.0 (100%).

```bash
finfocus cost projected --pulumi-json plan.json --utilization 0.8
```

---

## Common Workflows

### 1. Check Cost Before Deploying

```bash
# Generate plan
pulumi preview --json > plan.json

# Check projected costs
finfocus cost projected --pulumi-json plan.json

# Review output and make decisions
```

### 2. Compare Costs of Different Configurations

```bash
# Try one configuration
pulumi preview --json > config1.json
finfocus cost projected --pulumi-json config1.json

# Switch configuration
# ... modify Pulumi code ...

# Try another configuration
pulumi preview --json > config2.json
finfocus cost projected --pulumi-json config2.json

# Compare outputs
```

### 3. Track Historical Spending

```bash
# View last 7 days
finfocus cost actual --from 2024-01-24

# View last month
finfocus cost actual --from 2024-01-01 --to 2024-01-31

# View by day
finfocus cost actual --from 2024-01-01 --to 2024-01-31 --group-by daily
```

### 4. Find Expensive Resources

```bash
# Sort by cost (output shows highest first)
finfocus cost projected --pulumi-json plan.json --output json | jq '.resources | sort_by(.estimatedCost) | reverse'

# Or filter to specific resource type
finfocus cost projected --pulumi-json plan.json --filter "type=aws:rds*"
```

### 5. Cost by Environment

```bash
# Assuming resources are tagged with 'env' tag
finfocus cost actual --filter "tag:env=prod" --from 2024-01-01

finfocus cost actual --filter "tag:env=dev" --from 2024-01-01
```

---

## Configuration

### Using Vantage Plugin

[Vantage](https://www.vantage.sh/) provides unified cost data from multiple cloud providers. See the [Vantage plugin page](../plugins/vantage.md).

**Setup:**

1. Get Vantage API key from [Vantage](https://vantage.sh)
2. Configure plugin (see [Vantage Plugin Setup](../plugins/vantage/setup.md))
3. Run commands with Vantage data

**Commands:**

```bash
finfocus cost actual --from 2024-01-01 --to 2024-01-31
```

### Using Local Pricing Specs

Use local YAML files for cost estimates without external services.

**Setup:**

1. Create YAML spec file: `~/.finfocus/specs/my-specs.yaml`
2. Add resource pricing definitions
3. FinFocus automatically uses them

**Example spec file:**

```yaml
---
resources:
  aws:ec2/instance:Instance:
    t3.micro:
      monthly: 7.50
      currency: USD
      notes: Linux on-demand
    t3.small:
      monthly: 15.00
      currency: USD
```

### Plugin settings from Pulumi ESC

A stack that already imports an ESC environment can supply plugin credentials
from that environment. ESC wins over the shell, which is a change from
earlier releases: a variable exported in the shell doesn't hide the ESC
value. Only names the plugin advertises, plus names you list for that plugin,
are delivered.

```bash
finfocus config set esc.environments 'billing/aws-readonly'
finfocus config set esc.plugins.vantage.variables 'VANTAGE_TOKEN'
```

An empty list turns ESC off. When ESC can't be opened, the command continues
with shell and config values and prints one warning. The dashboard settings
page names the environment that supplied a row and doesn't show the value.

See [Pulumi ESC credentials](esc-credentials.md).

---

## Budget Management

FinFocus allows you to set spending limits and receive alerts when your cloud costs
approach or exceed configured thresholds. This helps you stay in control of your
infrastructure spending.

### Configuring a Budget

Add a budget configuration to your `~/.finfocus/config.hujson`.
The example shows the keys in YAML form. The file uses JSON syntax.

```yaml
cost:
  budgets:
    global:
      amount: 1000.00
      currency: USD
      period: monthly
      alerts:
        - threshold: 50
          type: actual
        - threshold: 80
          type: actual
        - threshold: 100
          type: forecasted
```

**Configuration Fields** (under `cost.budgets.global`):

| Field      | Description                      | Example      |
| ---------- | -------------------------------- | ------------ |
| `amount`   | Total spend limit for the period | `1000.00`    |
| `currency` | ISO 4217 currency code           | `USD`, `EUR` |
| `period`   | Budget period (default: monthly) | `monthly`    |
| `alerts`   | List of threshold alerts         | See below    |

**Alert Configuration:**

| Field       | Description                              | Values                 |
| ----------- | ---------------------------------------- | ---------------------- |
| `threshold` | Percentage of budget that triggers alert | `0` - `1000`           |
| `type`      | What spend to check against threshold    | `actual`, `forecasted` |

### Alert Types

**Actual Alerts** (`type: actual`)

Triggers when your current spending exceeds the threshold percentage of your budget.

```yaml
alerts:
  - threshold: 80
    type: actual # Alert when actual spend reaches 80% of budget
```

**Forecast alerts** (`type: forecasted`)

Triggers when your projected end-of-period spend exceeds the threshold. Uses linear
extrapolation based on your current daily spending rate.

```yaml
alerts:
  - threshold: 100
    type: forecasted # Alert when forecasted spend will exceed budget
```

### Viewing Budget Status

When a budget is configured, FinFocus automatically displays budget status after
cost calculations:

**Terminal Output (TTY):**

```text
╭──────────────────────────────────────────╮
│ BUDGET STATUS                            │
│ ────────────────────────────────────     │
│                                          │
│ Budget: $1,000.00/monthly                │
│ Current Spend: $850.00 (85.0%)           │
│ [WARNING] Exceeds 80% threshold          │
│                                          │
│ ██████████████████████████░░░░ 85%       │
│                                          │
│ ⚠ WARNING - spend exceeds 80% threshold  │
│                                          │
│ Forecasted: $1,240.00 (124.0%)           │
╰──────────────────────────────────────────╯
```

**CI/CD Output (Non-TTY):**

```text
BUDGET STATUS
=============
Budget: $1000.00/monthly
Current Spend: $850.00 (85.0%)
Status: [WARNING] Exceeds 80% threshold
Forecasted: $1240.00 (124.0%)
```

### Progress Bar Colors

The progress bar color indicates budget health:

| Color  | Meaning                        |
| ------ | ------------------------------ |
| Green  | Under 80% of budget            |
| Yellow | Between 80% and 100% of budget |
| Red    | Over 100% of budget            |

### Alert Status Levels

| Status      | Indicator | Description                           |
| ----------- | --------- | ------------------------------------- |
| OK          | (none)    | Spend is below threshold              |
| APPROACHING | ◉         | Within 5% of threshold (e.g., 75-80%) |
| EXCEEDED    | ⚠         | At or above threshold                 |

### Forecasting Logic

Forecast spend uses linear extrapolation:

```text
Forecasted Spend = (Current Spend / Current Day) × Total Days in Month
```

**Example:**

- Current day: 15th of a 31-day month
- Current spend: $600
- Daily rate: $600 / 15 = $40/day
- Forecast spend: $40 × 31 = $1,240

This applies to `cost actual`, whose budget amount is spend in the current
calendar month to date, whatever `--from` and `--to` are. `cost projected` and
`overview` compare the plan's monthly estimate instead. That estimate is its own
forecast. The box shows `Projected: $850.00 (85.0%)` and omits the forecast
line, and the result doesn't depend on the day of the month. See
[Budget Amount by Command](./budgets.md#budget-amount-by-command).

### Common Budget Configurations

**Basic Budget with Single Alert:**

```yaml
cost:
  budgets:
    global:
      amount: 500.00
      currency: USD
      alerts:
        - threshold: 80
          type: actual
```

**Comprehensive Budget with Multiple Alerts:**

```yaml
cost:
  budgets:
    global:
      amount: 2000.00
      currency: USD
      period: monthly
      alerts:
        - threshold: 50
          type: actual # Heads-up at 50%
        - threshold: 80
          type: actual # Warning at 80%
        - threshold: 100
          type: actual # Critical at 100%
        - threshold: 100
          type: forecasted # Proactive: warn if forecast exceeds budget
```

**Proactive Forecasting Only:**

```yaml
cost:
  budgets:
    global:
      amount: 1000.00
      currency: USD
      alerts:
        - threshold: 90
          type: forecasted # Warn if forecast will hit 90%
        - threshold: 100
          type: forecasted # Critical if forecast will exceed budget
```

### Disabling Budgets

Set the amount to 0 to disable budget tracking:

```yaml
cost:
  budgets:
    global:
      amount: 0 # Budget disabled
```

Remove any provider, tag, and type budgets first: they need an enabled global
budget, and configuration validation fails without one.

### Budget Currency

Set a budget in the currency your provider bills the stack in. FinFocus shows
these symbols:

| Currency | Symbol |
| -------- | ------ |
| USD      | $      |
| EUR      | €      |
| GBP      | £      |
| JPY      | ¥      |
| CAD      | C$     |
| AUD      | A$     |
| CHF      | CHF    |

---

## Output Formats

`cost projected` prices the plan as a before and after comparison, so every
format reports each resource's change. The samples below use one plan: a new
instance, a resized database, and an unchanged bucket.

> **Changed in v0.4.1.** The table used to be a `COST SUMMARY` and now is the
> `COST DIFF` table below, including on a terminal. NDJSON lines used to be one
> cost result per resource and are now one diff entry with nested `before` and
> `after` cost results. `summary.totalMonthly` is the projected bill after the plan,
> so a deleted resource no longer counts toward it. Scripts that read the old
> NDJSON line shape or `COST SUMMARY` need updating.

### Table (Default)

```bash
finfocus cost projected --pulumi-json plan.json
```

**Output:**

```text
COST DIFF
Before     14.30 USD
After      25.50 USD
Change     +11.20 USD
Resources  3 (1 create, 1 update, 0 delete, 1 unchanged)

OP  RESOURCE                       BEFORE  AFTER  CHANGE  CURRENCY
+   aws:ec2/instance:Instance/web  0.00    7.50   +7.50   USD
~   aws:rds/instance:Instance/db   12.00   15.70  +3.70   USD
=   aws:s3/bucket:Bucket/assets    2.30    2.30   +0.00   USD
```

`OP` is `+` for a create, `~` for an update or replace, `-` for a delete, and
`=` for a resource the plan doesn't change.

### JSON

```bash
finfocus cost projected --pulumi-json plan.json --output json
```

**Output**, trimmed. Each resource also carries `adapter`, `hourly`, `notes`, and
the other cost result fields. When a plugin reported sustainability metrics
for a resource's before side, the resource also includes
`beforeSustainability`, in the plugin's units:

```text
{
  "finfocus": {
    "summary": { "totalMonthly": 25.5, "currency": "USD", ... },
    "diff": {
      "totalBefore": 14.3, "totalAfter": 25.5, "totalDelta": 11.2,
      "currency": "USD",
      "creates": 1, "updates": 1, "deletes": 0, "unchanged": 1
    },
    "resources": [
      { "operation": "create", "resourceId": "web", "beforeMonthly": 0,
        "monthly": 7.5, "deltaMonthly": 7.5, "currency": "USD", ... },
      { "operation": "update", "resourceId": "db", "beforeMonthly": 12,
        "monthly": 15.7, "deltaMonthly": 3.7, "currency": "USD", ... },
      { "operation": "same", "resourceId": "assets", "beforeMonthly": 2.3,
        "monthly": 2.3, "deltaMonthly": 0, "currency": "USD", ... }
    ]
  }
}
```

### NDJSON (Newline-Delimited JSON)

Useful for streaming and pipeline processing. Each line is one diff entry with
the resource's `before` and `after` cost results.

```bash
finfocus cost projected --pulumi-json plan.json --output ndjson
```

**Output**, each line trimmed. The `before` and `after` values are full cost results:

```text
{"operation":"create","resourceType":"aws:ec2/instance:Instance","resourceId":"web","before":{...},"after":{...},"deltaMonthly":7.5,"currency":"USD"}
{"operation":"update","resourceType":"aws:rds/instance:Instance","resourceId":"db","before":{...},"after":{...},"deltaMonthly":3.7,"currency":"USD"}
```

---

## Filtering and Grouping

### Filtering by Resource Type

```bash
# EC2 instances only
finfocus cost projected --pulumi-json plan.json --filter "type=aws:ec2*"

# RDS databases
finfocus cost projected --pulumi-json plan.json --filter "type=aws:rds*"
```

### Filtering by Tags

```bash
# Production resources
finfocus cost actual --filter "tag:env=prod" --from 2024-01-01

# Team resources
finfocus cost actual --filter "tag:team=platform" --from 2024-01-01

# Multiple conditions
finfocus cost actual --filter "tag:env=prod AND tag:team=platform" --from 2024-01-01
```

### Grouping by Dimension

```bash
# By provider (AWS, Azure, GCP)
finfocus cost actual --group-by provider --from 2024-01-01

# By resource type
finfocus cost actual --group-by type --from 2024-01-01

# By date (daily breakdown)
finfocus cost actual --group-by daily --from 2024-01-01 --to 2024-01-31

# Only resources tagged env=prod (a filter; there is no grouping by tag)
finfocus cost actual --filter "tag:env=prod" --from 2024-01-01 --to 2024-01-31
```

---

## Debugging and Logging

### Using Debug Mode

FinFocus includes a `--debug` flag that enables verbose logging to help troubleshoot issues:

```bash
# Enable debug output for any command
finfocus cost projected --debug --pulumi-json plan.json

# Debug output shows:
# - Command start/stop with duration
# - Resource ingestion details
# - Plugin lookup attempts
# - Cost calculation decisions
# - Fallback behavior when plugins don't return data
```

**Example Debug Output:**

```text
2025-01-15T10:30:45Z INF command started command=projected trace_id=01HQ7X2J3K4M5N6P7Q8R9S0T1U component=cli
2025-01-15T10:30:45Z DBG loading Pulumi plan plan_path=plan.json component=ingest
2025-01-15T10:30:45Z DBG extracted 3 resources from plan component=ingest
2025-01-15T10:30:45Z DBG querying plugin for projected cost resource_type=aws:ec2:Instance plugin=vantage component=engine
2025-01-15T10:30:46Z DBG plugin returned cost data monthly_cost=7.50 component=engine
2025-01-15T10:30:46Z INF projected cost calculation complete result_count=3 duration_ms=245 component=engine
```

### Environment Variables for Logging

Configure logging behavior via environment variables:

```bash
# Set log level (trace, debug, info, warn, error)
export FINFOCUS_LOG_LEVEL=debug

# Set log format (json, text, console)
export FINFOCUS_LOG_FORMAT=json

# Inject external trace ID for correlation with other systems
export FINFOCUS_TRACE_ID=my-pipeline-trace-12345

# Example: Debug with JSON format for log aggregation
FINFOCUS_LOG_LEVEL=debug FINFOCUS_LOG_FORMAT=json \
  finfocus cost projected --pulumi-json plan.json 2> debug.log
```

### Configuration Precedence

Log settings are applied in this order (highest priority first):

1. **CLI flags** (`--debug`)
2. **Environment variables** (`FINFOCUS_LOG_LEVEL`)
3. **Config file** (`~/.finfocus/config.hujson`)
4. **Defaults** (info level, text format)

### Trace ID for Debugging

Every command generates a unique trace ID that appears in all log entries.
This helps correlate log entries for a single operation:

```bash
# Use external trace ID for pipeline correlation
FINFOCUS_TRACE_ID=jenkins-build-123 finfocus cost projected --debug --pulumi-json plan.json

# All logs will include: trace_id=jenkins-build-123
```

---

## Logging Configuration

FinFocus provides comprehensive logging capabilities for debugging, monitoring, and auditing.

### Configuration File

Create or edit `~/.finfocus/config.hujson` to configure logging.
The example shows the keys in YAML form. The file uses JSON syntax.

```yaml
logging:
  # Log level: trace, debug, info, warn, error (default: info)
  level: info

  # Log format: json, text, console (default: console)
  format: json

  # Log to file (optional - defaults to stderr)
  file: /var/log/finfocus/finfocus.log

  # Audit logging for compliance (optional)
  audit:
    enabled: true
    file: /var/log/finfocus/audit.log
```

### Log Output Locations

**Default Behavior:**

- Without configuration: logs go to stderr in console format
- With `--debug` flag: forces debug level, console format, and stderr output

**File Logging:**

When file logging is configured, FinFocus displays the log location at startup:

```bash
$ finfocus cost projected --pulumi-json plan.json
Logging to: /var/log/finfocus/finfocus.log
COST DIFF
...
```

**Fallback Behavior:**

If the configured log file can't be written (permissions, disk full), FinFocus:

1. Falls back to stderr
2. Displays a warning with the reason

```bash
$ finfocus cost projected --pulumi-json plan.json
Warning: Could not write to log file, falling back to stderr (permission denied)
COST DIFF
...
```

### Audit Logging

Audit logging tracks all cost queries for compliance and analysis.

**Enable Audit Logging:**

```yaml
logging:
  audit:
    enabled: true
    file: /var/log/finfocus/audit.log
```

**Audit Log Entry Example:**

```json
{
  "time": "2025-01-15T10:30:45Z",
  "level": "info",
  "audit": true,
  "command": "cost projected",
  "trace_id": "01HQ7X2J3K4M5N6P7Q8R9S0T1U",
  "duration_ms": 245,
  "success": true,
  "result_count": 3,
  "total_cost": 7.5,
  "parameters": {
    "pulumi_json": "plan.json",
    "output": "table"
  }
}
```

**Audit Entry Fields:**

| Field          | Description                                                  |
| -------------- | ------------------------------------------------------------ |
| `command`      | CLI command, such as `cost projected` or `cost actual`       |
| `trace_id`     | Unique request identifier for correlation                    |
| `duration_ms`  | Command execution time in milliseconds                       |
| `success`      | Whether the command completed successfully                   |
| `result_count` | Number of resources processed                                |
| `total_cost`   | Sum of all calculated costs                                  |
| `parameters`   | Command parameters (sensitive values redacted)               |

**Security:** Sensitive parameter values (API keys, passwords, tokens) are automatically redacted in audit logs.

### Log Rotation

FinFocus doesn't perform log rotation internally. Use external tools:

**Linux (logrotate):**

```text
# /etc/logrotate.d/finfocus
/var/log/finfocus/*.log {
    daily
    rotate 7
    compress
    delaycompress
    missingok
    notifempty
}
```

**systemd journald:**

If running as a service, logs go to journald automatically:

```bash
journalctl -u finfocus --since today
```

---

## Troubleshooting

### "No cost data available"

**Problem:** No pricing information found for resources

**Solutions:**

- Check if plugin is configured correctly
- Verify API credentials are valid
- Some resources may not have pricing data - this is normal
- Check troubleshooting guide: [Troubleshooting](../support/troubleshooting.md)

### "Invalid date format"

**Problem:** Date format not recognized

**Solutions:**

- Use format: `YYYY-MM-DD` (e.g., `2024-01-01`)
- Or RFC3339: `2024-01-01T00:00:00Z`
- Example: `--from 2024-01-01 --to 2024-01-31`

### "Plugin not found"

**Problem:** Cost source plugin not installed

**Solutions:**

```bash
# List installed plugins
finfocus plugin list

# Validate installations
finfocus plugin validate

# See plugin setup guide for your cost source
# - Vantage: docs/plugins/vantage/setup.md
```

### Getting Help

- **FAQ:** [Frequently Asked Questions](../support/faq.md)
- **Troubleshooting:** [Detailed Troubleshooting Guide](../support/troubleshooting.md)
- **Report Issue:** [GitHub Issues](https://github.com/rshade/finfocus/issues)

---

## Next Steps

- **Quick Start:** [5-Minute Quickstart](../getting-started/quickstart.md)
- **Installation:** [Detailed Installation Guide](../getting-started/installation.md)
- **Vantage Setup:** [Setting up Vantage Plugin](../plugins/vantage/setup.md)
- **CLI Reference:** [Complete CLI Commands](../reference/cli-commands.md)
- **Examples:** [Practical Examples](https://github.com/rshade/finfocus/tree/main/examples)

---

**Last Updated:** 2025-10-29
