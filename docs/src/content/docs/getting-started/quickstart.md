---
title: 5-Minute Quickstart
description: Install FinFocus with one command, run it in any Pulumi project directory, and see projected cloud costs for your infrastructure in about five minutes.
---

Get FinFocus running and see your first cost dashboard in just 5 minutes.

## Prerequisites

- A Pulumi project (local or existing)
- Terminal/command line access
- ~5 minutes of time

## Step 1: Install (1 minute)

### Option A: Install script (recommended)

```bash
curl -fsSL https://finfocus.dev/install.sh | sh
```

### Option B: From source

```bash
git clone https://github.com/rshade/finfocus
cd finfocus
make build
export PATH="$PWD/bin:$PATH"
```

**Verify installation:**

<!-- example: version.sh -->
```bash
finfocus --version
```

## Pricing plugins

FinFocus prices a plan through a plugin. With the switch off, install one
with `finfocus plugin install aws-public`.

The switch stays off until it's turned on. A projected, actual, estimate, or
overview command then installs the public pricing plugins that plan needs.
`finfocus setup` still installs its fixed list and doesn't read a plan. One
command turns the switch on with `finfocus cost projected --auto-install`.

The same switch is `plugin_host.auto_install` in the config file and
`FINFOCUS_AUTO_INSTALL` in the environment. `1` or `true` turns it on. `0` or
`false` turns it off. Install lines go to stderr, and a failed download leaves
those resources unpriced. The Pulumi analyzer never installs a plugin.

## Step 2: Launch the Overview (1 minute)

Navigate into any Pulumi project directory and run `finfocus` with no arguments:

<!-- example: launch.sh -->
```bash
cd your-pulumi-project
finfocus
```

FinFocus auto-detects your project and stack, exports the current state, and
runs `pulumi preview --json`, then opens an interactive cost dashboard. Each row
compares a resource's actual cost for the month to date with its projected
monthly cost. It also shows the status and the number of recommendations.

Press `Enter` on any resource to drill into its cost breakdown and recommendations.
Press `q` to quit.

> **Tip:** `finfocus overview` and `finfocus ov` are aliases for the same command.

## Step 3: Non-interactive Output (1 minute)

For scripts or CI/CD, use `--plain --yes` to skip the TUI and prompts:

<!-- example: plain.sh -->
```bash
finfocus overview --plain --yes
```

The table lists the resources the dashboard shows. This stack has two deployed
resources, and its preview adds a bucket:

<!-- vale Google.CodeLineLength = NO -->

<!-- example: plain.out -->
```text
Overview: 3 resources, 1 pending changes, 1 plugins
RESOURCE                            TYPE                      STATUS       ACTUAL(MTD)  PROJECTED           DELTA        DRIFT%  RECS  WARN
--------                            ----                      ------       -----------  ---------           -----        ------  ----  ----
urn:pulumi:dev::my-app::aws:ec2...  aws:ec2/instance:Inst...  ✓ active     $13.82       $280.32             -            -       1     -
urn:pulumi:dev::my-app::aws:rds...  aws:rds/instance:Inst...  ✓ active     $2.59        $52.56              -            -       -     -
urn:pulumi:dev::my-app::aws:s3/...  aws:s3/bucket:Bucket      + creating   -            $2.30               +$2.30       -       -     new

SUMMARY                             dev                       3 resources  $16.41 USD   $335.18 USD         +$2.30 USD
                                                                                        Potential Savings:  $140.16 USD
                                                                                        1 pending changes
```

<!-- vale Google.CodeLineLength = YES -->

Use JSON output for scripting:

<!-- example: json.sh -->
```bash
finfocus overview --output json --yes | jq .summary
```

<!-- example: json.out -->
```json
{
  "totalActualMTD": 16.41,
  "projectedMonthly": 335.18,
  "projectedDelta": 2.3,
  "potentialSavings": 140.16,
  "currency": "USD",
  "actualCoverage": {
    "priced": 2,
    "unpriced": 0
  },
  "projectedCoverage": {
    "priced": 3,
    "unpriced": 0
  },
  "display": {
    "projected": "$335.18",
    "actual": "$16.41",
    "delta": "+$2.30"
  }
}
```

To see projected costs only, run `cost projected`. It doesn't need a deployed
stack:

<!-- example: projected.sh -->
```bash
finfocus cost projected
```

<!-- example: projected.out -->
```text
Profile: default
Basis: list
COST DIFF
Before     332.88 USD
After      335.18 USD
Change     +2.30 USD
Resources  3 (1 create, 0 update, 0 delete, 2 unchanged)

OP  RESOURCE                                  BEFORE  AFTER   CHANGE  CURRENCY
=   aws:ec2/instance:Instance/urn:pulumi:...  280.32  280.32  +0.00   USD
    On-demand, 730 hours/month
=   aws:rds/instance:Instance/urn:pulumi:...  52.56  52.56  +0.00  USD
    On-demand, 730 hours/month
+   aws:s3/bucket:Bucket/urn:pulumi:dev::...  0.00  2.30  +2.30  USD
    On-demand, 730 hours/month
Stack total: $335.18/mo across 3 resources (plan total $335.18/mo)
```

## Step 4: Filter by Provider or Type (1 minute)

<!-- example: filter.sh -->
```bash
# Only AWS resources
finfocus overview --filter provider=aws --plain --yes

# Only EC2 instances
finfocus overview --filter type=aws:ec2/instance:Instance --plain --yes
```

## Step 5: Set Up Budgets (Optional)

Create `~/.finfocus/config.hujson` with hierarchical budgets.
The example shows the keys in YAML form. The file uses JSON syntax.

<!-- example: budgets.yaml -->
```yaml
cost:
  budgets:
    global:
      amount: 5000.00
      currency: USD
      period: monthly
    providers:
      aws:
        amount: 3000.00
```

Budget status appears automatically in the overview. For projected costs:

<!-- example: budget-scope.sh -->
```bash
finfocus cost projected --budget-scope=provider
finfocus cost projected --budget-scope=provider=aws
```

---

## Automated Cost Tracking

After a deploy, store only the checkpoint that just succeeded:

<!-- example: collect.sh -->
```bash
finfocus cost history collect --stack dev --versions 1
```

`--versions` defaults to `0`, which stores every successful checkpoint
that isn't already in the database. `1` keeps the newest checkpoint
only. The file is `~/.finfocus/history/<project>@<stack>.history.db` by
default. Recipes for GitHub Actions, GitLab CI, and the Automation API are in
[CI/CD cost tracking](../guides/ci-cd-cost-tracking.md).

## What's Next?

- **Full overview docs:** [Overview Command](../commands/overview.md)
- **Browser dashboard:** [Use the browser dashboard](../guides/web-ui.md): run
  `finfocus --web` to explore the same data in your browser
- **Analyzer setup:** [Pulumi Analyzer Setup](analyzer-setup.md): see costs
  inline during `pulumi preview`
- **User Guide:** [User Guide](../guides/user-guide.md)
- **CLI reference:** [CLI Commands](../reference/cli-commands.md)
- **Installation details:** [Installation Guide](installation.md)
