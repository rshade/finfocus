---
title: Budget Configuration Guide
description: Configure cost budgets, alerts, and thresholds to prevent cloud cost overruns in FinFocus.
---

## Overview

Budgets allow you to set spending limits for your infrastructure and receive alerts when costs exceed defined thresholds.
By configuring budgets in FinFocus, you can proactively manage cloud spending and prevent unexpected overruns before
they happen.

This guide covers how to define monthly budgets, set up alerts for actual and projected costs, and integrate budget
checks into your CI/CD pipelines.

**Target Audience**: End Users, DevOps Engineers, FinOps Practitioners

**Prerequisites**:

- [FinFocus CLI installed](../getting-started/installation.md)
- [Pulumi project configured](../getting-started/quickstart.md) with cost data

**Learning Objectives**:

- Configure monthly budget amounts and currencies
- Set up alerts for actual vs. forecasted costs
- Integrate budget enforcement into CI/CD workflows
- Troubleshoot common budget configuration issues

**Estimated Time**: 10 minutes

---

## Table of Contents

- [Quick Start](#quick-start)
- [Configuration Reference](#configuration-reference)
  - [Budget Amount by Command](#budget-amount-by-command)
- [Examples](#examples)
  - [Single Budget Threshold](#example-1-single-budget-threshold)
  - [Multiple Alert Thresholds](#example-2-multiple-alert-thresholds)
  - [CI/CD Integration](#example-3-cicd-integration)
- [Scoped Budgets](#scoped-budgets)
  - [Provider Budgets](#provider-budgets)
  - [Budgets by Tag](#budgets-by-tag)
  - [Resource Type Budgets](#resource-type-budgets)
- [Budget Notifications](#budget-notifications)
  - [Security: Project Config and Pull Requests](#security-project-config-and-pull-requests)
- [Troubleshooting](#troubleshooting)
- [See Also](#see-also)

---

## Quick Start

Get started with budgets in under 5 minutes.

### Step 1: Configure Budget

Create or edit your `~/.finfocus/config.hujson` to define a budget.
The example shows the keys in YAML form. The file uses JSON syntax.

<!-- example: quickstart.yaml -->
```yaml
# yaml-language-server: $schema=https://finfocus.dev/schemas/config.json
cost:
  budgets:
    global:
      amount: 500.00
      currency: USD
      period: monthly
      alerts:
        - threshold: 80
          type: actual
        - threshold: 100
          type: forecasted
```

### Step 2: Run Cost Analysis

Run a cost projection to see how your infrastructure compares to the budget:

<!-- example: projected.sh -->
```bash
finfocus cost projected --pulumi-json plan.json
```

### Step 3: Review Output

**Expected Output:**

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

BUDGET STATUS
=============
Budget: $500.00/monthly
Projected: $335.18 (67.0%)
Status: [OK] Within budget
```

![Budget status box with a usage bar and forecasted threshold warnings](./screenshots/budget-tty-mode.png)

**Figure 1**: Budget display showing usage against defined threshold.

**What's Next?**

- [Configure advanced alerts](#examples)
- [Set up CI/CD gates](#example-3-cicd-integration)
- [Review configuration options](#configuration-reference)

---

## Configuration Reference

Complete reference for all budget configuration options.

### File Location

Configuration is stored in `~/.finfocus/config.hujson`. Examples on this page
show the keys in YAML form. The file uses JSON syntax.

### Schema Reference

For IDE autocomplete and validation, treat `config.hujson` as JSONC and
associate the schema with it in your editor. In VS Code, add this to
`settings.json`:

```jsonc
{
  "files.associations": { "*.hujson": "jsonc" },
  "json.schemas": [
    {
      "fileMatch": ["config.hujson"],
      "url": "https://finfocus.dev/schemas/config.json"
    }
  ]
}
```

### Configuration Options

Each budget scope (`cost.budgets.global`, `providers.<name>`, `tags[]`, and
`types.<pattern>`) takes these options.

| Option     | Type   | Default     | Required | Description                                    |
| ---------- | ------ | ----------- | -------- | ---------------------------------------------- |
| `amount`   | number | -           | Yes      | Budget amount in specified currency            |
| `currency` | string | `"USD"`     | No       | ISO 4217 currency code (USD, EUR, GBP)         |
| `period`   | string | `"monthly"` | No       | Budget period (daily, weekly, monthly, yearly) |
| `alerts`   | list   | `[]`        | No       | Alert thresholds (see Alerts Options below)    |

### Alerts Options

| Option          | Type   | Default    | Required | Description                                                  |
| --------------- | ------ | ---------- | -------- | ------------------------------------------------------------ |
| `threshold`     | number | -          | Yes      | Percentage of budget (1-100)                                 |
| `type`          | string | `"actual"` | No       | Alert type (actual, forecasted)                              |
| `notifications` | list   | `[]`       | No       | Destinations to notify (see [Notifications](#budget-notifications)) |

### Budget Amount by Command

Budgets are monthly. `cost actual` compares month-to-date spend with the
budget, and the other commands compare a monthly estimate:

| Command                                                  | Amount compared with the budget             | `forecasted` alerts compare                         |
| -------------------------------------------------------- | ------------------------------------------- | --------------------------------------------------- |
| `cost projected`, `overview`, the TUI, and the dashboard | The plan's monthly estimate                 | The same monthly estimate                           |
| `cost actual`                                            | Spend in the current calendar month to date | Month-to-date spend extrapolated to the month's end |

- **Projected cost** is already a full-month figure, so an `actual` and a
  `forecasted` alert at the same threshold give the same result on every day
  of the month. A `forecasted` alert at 100% fails when the plan's monthly
  estimate is at or over the budget. The budget box labels the amount
  `Projected:` and doesn't repeat it on a forecast line.
- **Actual cost** always covers the current month, from local midnight on the
  first day to now, whatever `--from` and `--to` are. The cost table still
  shows the window you asked for. When that window isn't the month to date,
  FinFocus prices the month to date in one extra query. A line before the
  budget box names that window:
  `Budget period: 2026-11-01 to 2026-11-19 (month to date)`. The forecast is
  that spend divided by the day of the month, times the days in the month.
  Scoped budgets use the same month-to-date spend. `--from` set to the first of
  the month as a date, with no `--to`, already counts as the month to date and
  is reused. Date-only flags start at UTC midnight, so that window differs
  from local midnight by your UTC offset.

When only a global budget is configured and its `exit_on_threshold` is on,
every configured global alert is a gate. An exceeded alert fails the run with
the configured `exit_code` (default 1), so an 80% `actual` alert fails it at
80%. An `exit_code` of 0 only warns: the run prints `WARNING:` and exits 0.

Once any provider, tag, or type budget is configured, the run checks each
scope's health instead, the global one included. A scope fails the run only
when its amount reaches `CRITICAL` (90%) or `EXCEEDED` (100%) of its budget
and its own `exit_on_threshold`, or `cost.budgets.exit_on_threshold` when
that's unset, is on. It exits with that scope's `exit_code`, or
`cost.budgets.exit_code`, default 1. An `exit_code` of 0 only warns here too:
the run prints `WARNING:` and exits 0. Configured alerts,
including `forecasted` ones, don't each fail the run.

### Environment Variables

Override configuration with environment variables:

| Variable                            | Description                                 | Example  |
| ----------------------------------- | ------------------------------------------- | -------- |
| `FINFOCUS_BUDGET_EXIT_ON_THRESHOLD` | Exit process when budget threshold exceeded | `true`   |
| `FINFOCUS_BUDGET_EXIT_CODE`         | Exit code to use when enforcement triggers  | `2`      |
| `FINFOCUS_NOTIFY`                   | Send budget notifications when `--notify` isn't set | `true` |

No environment variable sets the budget amount or currency. Set
`cost.budgets.global.amount` and `currency` in the configuration file.

See [Configuration Reference](../reference/config-reference.md#cost--budgets) for complete details.

---

## Examples

Practical examples for common budget scenarios.

### Example 1: Single Budget Threshold

**Use Case**: Simple enforcement to ensure costs don't exceed a hard limit.

**Configuration:**

<!-- example: single.yaml -->
```yaml
cost:
  budgets:
    global:
      amount: 1000.00
      currency: USD
      period: monthly
      alerts:
        - threshold: 100
          type: actual
```

**Usage:**

<!-- example: projected.sh -->
```bash
finfocus cost projected --pulumi-json plan.json
```

**Explanation:**

This configuration sets a hard limit of $1000/month. If actual costs exceed this amount, the CLI will display a
warning and exit with a non-zero status code (if configured).

See [complete example](https://github.com/rshade/finfocus/blob/main/docs/src/content/docs/examples/config-budgets/single-threshold.yaml).

---

### Example 2: Multiple Alert Thresholds

**Use Case**: Progressive warnings to catch cost creep early.

**Configuration:**

<!-- example: multiple.yaml -->
```yaml
cost:
  budgets:
    global:
      amount: 2000.00
      currency: USD
      alerts:
        - threshold: 50
          type: actual
          # Early warning at 50%
        - threshold: 80
          type: forecasted
          # Warning if projected to reach 80%
        - threshold: 100
          type: actual
          # Critical alert at 100%
```

**Explanation:**

This setup provides early visibility. You'll get notified when you hit 50% of budget, if you're _projected_ to hit
80%, and finally when you breach 100%. With `cost actual`, the `forecasted` alert extrapolates this month's spend to
the end of the month. With `cost projected`, it compares the plan's monthly estimate, as the `actual` alerts do
(see [Budget Amount by Command](#budget-amount-by-command)).

See [complete example](https://github.com/rshade/finfocus/blob/main/docs/src/content/docs/examples/config-budgets/multiple-thresholds.yaml).

---

### Example 3: CI/CD Integration

**Use Case**: Fail build pipelines when infrastructure changes exceed budget.

**Configuration:**

<!-- example: cicd.yaml -->
```yaml
cost:
  budgets:
    global:
      amount: 500.00
      currency: USD
      exit_on_threshold: true
      alerts:
        - threshold: 100
          type: forecasted
```

**Usage:**

<!-- example: cicd.sh -->
```bash
# In your CI pipeline script
finfocus cost projected --pulumi-json plan.json || {
  echo "Budget exceeded!"
  exit 1
}
```

**Explanation:**

By using `type: forecasted` at 100% threshold, FinFocus checks if the _new_ infrastructure plan will push total costs
over budget: it compares the plan's monthly estimate with the budget, and the result doesn't depend on the day of the
month. With `exit_on_threshold: true`, it exits with code 1 when the estimate is at or over the budget, stopping the
deployment. Set `exit_code` to use another code.

See [complete example](https://github.com/rshade/finfocus/blob/main/docs/src/content/docs/examples/config-budgets/cicd-integration.yaml).

---

## Scoped Budgets

> **Note:** Every budget lives under a scope. The [Quick Start](#quick-start) examples
> above set only `cost.budgets.global`. The sections below add `providers`, `tags`, and
> `types` beside it. FinFocus doesn't apply `amount`, `currency`, `period`, or `alerts`
> placed directly under `cost.budgets`, and `finfocus config validate` warns about them.

Define budgets at multiple levels for granular cost control: global, per-provider, per-tag, and per-resource-type.

### Provider Budgets

Track and limit spending per cloud provider (AWS, GCP, Azure).

**Configuration:**

<!-- example: provider.yaml -->
```yaml
cost:
  budgets:
    # Global budget applies to all resources (required when scopes defined)
    global:
      amount: 5000.00
      currency: USD
      period: monthly
      alerts:
        - threshold: 80
          type: actual

    # Per-provider budgets
    providers:
      aws:
        amount: 3000.00
      gcp:
        amount: 2000.00
      azure:
        amount: 1000.00
```

**Usage:**

<!-- example: provider.sh -->
```bash
# View all budgets including provider breakdown
finfocus cost projected --pulumi-json plan.json

# Filter to show only provider budgets
finfocus cost projected --pulumi-json plan.json --budget-scope=provider

# Filter to a specific provider
finfocus cost projected --pulumi-json plan.json --budget-scope=provider=aws

# The stack overview takes the same filter
finfocus overview --plain --yes --budget-scope=provider
```

**Example Output:**

<!-- example: provider.out -->
```text
BUDGET STATUS
=============
Overall Health: CRITICAL

GLOBAL
------
  Budget: $5,000.00 | Projected: $3,370.41 (67.4%) | Status: OK

BY PROVIDER
-----------
AWS:
  Budget:  3,000.00 | Projected:  2,803.20 (93.4%) | Status: CRITICAL
AZURE:
  Budget:  1,000.00 | Projected:  0.00 (0.0%) | Status: OK
GCP:
  Budget:  2,000.00 | Projected:  567.21 (28.4%) | Status: OK

CRITICAL SCOPES:
  - provider:aws
```

**Key Points:**

- Provider names are case-insensitive (`aws`, `AWS`, `Aws` all match)
- Provider is extracted from resource type (e.g., `aws:ec2/instance` → `aws`)
- All provider budgets must use the same currency as the global budget
- Each resource's cost counts toward both its provider budget AND the global budget

### Budgets by Tag

Track costs by resource tags (e.g., `team:platform`, `env:prod`) with priority-based allocation.

**Configuration:**

<!-- example: tag.yaml -->
```yaml
cost:
  budgets:
    # Global budget applies to all resources (required when scopes defined)
    global:
      amount: 10000.00
      currency: USD
      period: monthly

    # Per-tag budgets with priority ordering
    tags:
      - selector: 'team:platform'
        priority: 100
        amount: 3000.00
      - selector: 'team:backend'
        priority: 100
        amount: 2500.00
      - selector: 'env:prod'
        priority: 50
        amount: 5000.00
      - selector: 'cost-center:*'
        priority: 10
        amount: 1000.00
```

**Usage:**

<!-- example: tag.sh -->
```bash
# View all budgets including tag breakdown
finfocus cost projected --pulumi-json plan.json

# Filter to show only budgets by tag
finfocus cost projected --pulumi-json plan.json --budget-scope=tag
```

**Example Output:**

<!-- example: tag.out -->
```text
BUDGET STATUS
=============
Overall Health: OK

GLOBAL
------
  Budget: $10,000.00 | Projected: $3,370.41 (33.7%) | Status: OK

BY TAG
------
team:platform:
  Budget:  3,000.00 | Projected:  1,121.28 (37.4%) | Status: OK
team:backend:
  Budget:  2,500.00 | Projected:  1,681.92 (67.3%) | Status: OK
env:prod:
  Budget:  5,000.00 | Projected:  567.21 (11.3%) | Status: OK
cost-center:*:
  Budget:  1,000.00 | Projected:  0.00 (0.0%) | Status: OK
```

**Tag Selector Patterns:**

| Pattern     | Description                             | Example Match                                          |
| ----------- | --------------------------------------- | ------------------------------------------------------ |
| `key:value` | Exact match on tag key and value        | `team:platform` matches resources with `team=platform` |
| `key:*`     | Wildcard match on any value for the key | `env:*` matches `env=prod`, `env=dev`, `env=staging`   |

**Priority-Based Allocation:**

Each budget by tag is charged the cost of the resources its selector matches,
counted the same way as provider and type budgets: the monthly estimate for
`cost projected` and `overview`, and month-to-date spend for `cost actual`.
FinFocus reads a resource's tags from its `tagsAll` property, with the
values in its own `tags` taking precedence. Secret tag values and tags with
credential-like names, such as `api_token`, never match a selector.

When a resource matches several budgets by tag, cost is allocated to the highest priority budget only:

- Higher priority values take precedence (100 > 50 > 10)
- If multiple budgets share the same priority, the first alphabetically wins
- A warning is emitted when priority ties occur
- A budget by tag with `amount: 0` is turned off and never takes a resource's cost

**Configuration Tips:**

- Use specific selectors (`team:platform`) for known teams
- Use wildcards (`cost-center:*`) as catch-all budgets with lower priority
- Ensure higher-priority budgets are more specific to avoid allocation conflicts

### Resource Type Budgets

Track and limit spending per resource type, such as `aws:ec2/instance:Instance`.

**Configuration:**

<!-- example: type.yaml -->
```yaml
cost:
  budgets:
    # Global budget applies to all resources (required when scopes defined)
    global:
      amount: 10000.00
      currency: USD
      period: monthly

    # Per-resource-type budgets
    types:
      'aws:ec2/instance:Instance':
        amount: 2000.00
      # The short form works too
      'aws:rds/instance':
        amount: 3000.00
      'gcp:compute/instance:Instance':
        amount: 1500.00
```

**Usage:**

<!-- example: type.sh -->
```bash
# View all budgets including type breakdown
finfocus cost projected --pulumi-json plan.json

# Filter to show only resource type budgets
finfocus cost projected --pulumi-json plan.json --budget-scope=type
```

**Example Output:**

<!-- example: type.out -->
```text
BUDGET STATUS
=============
Overall Health: OK

GLOBAL
------
  Budget: $10,000.00 | Projected: $3,370.41 (33.7%) | Status: OK

BY TYPE
-------
aws:ec2/instance:Instance:
  Budget:  2,000.00 | Projected:  1,401.60 (70.1%) | Status: OK
aws:rds/instance:
  Budget:  3,000.00 | Projected:  1,401.60 (46.7%) | Status: OK
gcp:compute/instance:Instance:
  Budget:  1,500.00 | Projected:  567.21 (37.8%) | Status: OK
```

**Key Points:**

- Resource types are case-sensitive, and patterns aren't supported
- Use the full Pulumi resource type, such as `aws:ec2/instance:Instance`, or its
  short form, `aws:ec2/instance`. A resource counts toward both when you set both
- Types without a short form, such as `aws-native:ec2:Instance` and
  `kubernetes:apps/v1:Deployment`, need the full type
- All type budgets must use the same currency as the global budget
- Each resource's cost counts toward its type budget AND the global budget
- Resource types without a budget don't appear in the BY TYPE section

---

## Budget Notifications

Cost commands can send notifications when a budget crosses a threshold.
Enable notifications on the individual local or CI runs that need them.

### Configure Destinations

Add `notifications` to any alert, in any scope (`global`, `providers.<name>`,
`tags[]`, `types.<pattern>`). Put destinations that use secrets in the global
`~/.finfocus/config.hujson`:

```jsonc
{
  "cost": {
    "budgets": {
      "global": {
        "amount": 100,
        "currency": "USD",
        "alerts": [
          {
            "threshold": 80,
            "type": "actual",
            "notifications": [
              {"type": "slack", "url": "${FINFOCUS_NOTIFY_SLACK_URL}", "channel": "#finops-alerts"},
              {
                "type": "webhook",
                "url": "https://api.example.com/budget-alert",
                "method": "POST",
                "headers": {"Authorization": "Bearer ${FINFOCUS_NOTIFY_API_TOKEN}"}
              }
            ]
          }
        ]
      }
    }
  }
}
```

| Field     | Applies to | Required | Description                                                       |
| --------- | ---------- | -------- | ----------------------------------------------------------------- |
| `type`    | all        | Yes      | `slack`, `webhook`, `email`, or `pagerduty`                                   |
| `url`     | `slack`, `webhook` | Yes      | `https://` URL with a host, or a `${FINFOCUS_NOTIFY_*}` reference |
| `channel` | `slack`    | No       | Channel override sent with the message                            |
| `method`  | `webhook`  | No       | `POST` (default) or `PUT`                                         |
| `headers` | `webhook`  | No       | Extra request headers. Values may use `${FINFOCUS_NOTIFY_*}`      |

Check the file with `finfocus config validate`. Validation rejects unknown
types, `http://` URLs, `channel` on a webhook, `method` or `headers` on a Slack
destination, and any variable that doesn't start with `FINFOCUS_NOTIFY_`.

Slack apps bind each incoming webhook to one channel, so Slack may ignore
`channel`. Create one webhook per channel when you need several.

### Configure Email (SMTP)

Place an email destination in the alert's `notifications` array in the global
config. This example uses STARTTLS on the default port, 587:

```jsonc
{
  "type": "email",
  "smtp": {
    "host": "smtp.example.com",
    "tls": "starttls",
    "username": "${FINFOCUS_NOTIFY_SMTP_USERNAME}",
    "password": "${FINFOCUS_NOTIFY_SMTP_PASSWORD}"
  },
  "from": "FinOps <alerts@example.com>",
  "to": ["budget-owner@example.com"],
  "cc": ["finance@example.com"]
}
```

For a relay that expects TLS from the start, choose `tls`. The default port
is 465, so this example sets it explicitly for clarity:

```jsonc
{
  "type": "email",
  "smtp": {
    "host": "smtp.example.com",
    "port": 465,
    "tls": "tls",
    "username": "${FINFOCUS_NOTIFY_SMTP_USERNAME}",
    "password": "${FINFOCUS_NOTIFY_SMTP_PASSWORD}"
  },
  "from": "alerts@example.com",
  "to": ["budget-owner@example.com"],
  "subject": "[FinFocus] Budget alert at {{threshold}}%"
}
```

Set the referenced variables in your environment or CI secrets. Omit
`username` and `password` for a relay that allows unauthenticated delivery.
Both TLS modes verify the server certificate. STARTTLS requires the relay
to advertise the extension. Use `"tls": "none"` for a loopback relay only.
Its default port is 25.

Configure at least one `to` address. Optional `cc` addresses join the
same SMTP transaction. The default subject is
`[FinFocus] Budget Alert: <N>% threshold exceeded`. A custom subject can
include `{{threshold}}` to insert the threshold percentage as a number.
The plain-text body includes the budget, scope, spend or forecast, alert
type, and FinFocus version.

### Configure PagerDuty

Add an [Events API v2 integration](https://docs.pagerduty.com/developer/send-alert-event)
to the PagerDuty service that should receive budget incidents. Store its
integration key as `FINFOCUS_NOTIFY_PAGERDUTY_KEY` in your environment or CI
secrets, then add this destination to the alert in your global config:

```jsonc
{
  "type": "pagerduty",
  "routing_key": "${FINFOCUS_NOTIFY_PAGERDUTY_KEY}",
  "severity": "critical",
  "dedup_key": "per-threshold"
}
```

Choose `critical`, `error`, `warning` (the default), or `info` on each
threshold. For alerts at 80% and 100%, you can set the first to `warning`
and the second to `critical`.
The default endpoint is `https://events.pagerduty.com/v2/enqueue`. Set
`url` to `https://events.eu.pagerduty.com/v2/enqueue` for an EU service.
The native destination sends the Events API payload directly.

In `per-threshold` mode, repeated runs in the same month send the same
deduplication key for the same project, scope, threshold, and alert type.
PagerDuty can use that key to update an open incident. Choose `per-run`
to let PagerDuty generate a new key for each delivery. FinFocus sends
trigger events only. Resolve incidents in PagerDuty or configure its
auto-resolution policy.

The dry-run preview shows the action and severity with a masked routing
key. `config get` and `config list` also mask literal routing keys.

### Send Notifications

A run sends only when you pass `--notify` (on `cost projected`, `cost actual`,
and `overview`) or set `FINFOCUS_NOTIFY=true`. An explicit `--notify=false`
wins over the variable. An invalid `FINFOCUS_NOTIFY` value prints a warning
and counts as false.

When a run doesn't opt in and a crossed threshold has destinations, nothing
is sent and stderr shows one hint:

<!-- example: hint.out -->
```text
budget notifications for 1 exceeded threshold(s) were not sent; pass --notify or set FINFOCUS_NOTIFY=true
```

Every opted-in run that crosses a threshold sends again. FinFocus keeps no
notification history between runs, and sends one message per crossed
threshold and destination.

### CI Recipe

```yaml
env:
  FINFOCUS_NOTIFY: "true"
  FINFOCUS_NOTIFY_SLACK_URL: ${{ secrets.SLACK_WEBHOOK_URL }}
steps:
  - run: finfocus cost projected --pulumi-json plan.json
```

Write the destinations into the global config from the workflow, for example
with a step that creates `$FINFOCUS_HOME/config.hujson`. A pull request
can't change that step for runs that receive secrets.

### Preview With Dry Run

<!-- example: dry-run.sh -->
```bash
finfocus cost projected --pulumi-json plan.json --notify --dry-run
```

<!-- example: dry-run.out -->
```text
dry-run: would notify slack for global budget, 80% actual threshold
```

Dry runs send no messages. Each line names the destination type and threshold.
Email lines also show To and Cc addresses with any SMTP credentials masked.

### What the Receivers Get

Slack receives a message with the budget, current (or forecasted) spend and
percentage, the threshold, and the status. For `cost projected` and `overview`,
Slack and email label the amount `Projected monthly cost`, because it's an
estimate rather than money spent. A `webhook` destination receives a
JSON event:

```json
{
  "event": "budget.threshold.exceeded",
  "timestamp": "2026-10-04T15:04:05Z",
  "budget": {"name": "provider:aws", "scope": "provider", "scope_key": "aws",
             "amount": 50, "currency": "USD", "period": "monthly"},
  "threshold": {"percentage": 100, "type": "forecasted", "value": 50},
  "current": {"spend": 60, "percentage": 120},
  "metadata": {"source": "finfocus", "version": "0.5.0"}
}
```

`budget.name` is `global` or `<scope>:<scope_key>`. For a forecasted alert,
`current` holds the forecasted spend and percentage. `Content-Type` is
`application/json` unless a configured header sets it.

### Delivery and Failures

- Destinations are sent concurrently, each with a 10-second time limit.
- Slack and webhook URLs must use HTTPS. A URL built from a variable is checked after
  expansion. Redirects are never followed. A 3xx response is a failure.
- A failure (error status, timeout, unset variable) prints a warning on
  stderr and never changes the command's output or exit code:

  ```text
  warning: slack notification for global budget (80% actual) failed: unexpected response status: status 500
  ```

- Warnings and logs never contain a URL, a variable's value, a secret header
  value, or a routing key. A literal header value is treated as secret when
  it's at least 8 characters long or the header is `Authorization`,
  `Proxy-Authorization`, `Cookie`, or a name containing `token`, `key`, or
  `secret`. PagerDuty warnings may include sanitized error details from
  the Events API.
  `config get` and `config list` show those values as `[REDACTED]`, except a
  value that's only a `${NAME}` reference. The same masking applies to
  SMTP usernames, SMTP passwords, and PagerDuty routing keys.
- Nothing about notifications is written to stdout, so `--output json` and
  `--output ndjson` stay parseable.
- Results with mixed currencies skip budget evaluation, so no notification
  is sent.

### Security: Project Config and Pull Requests

A project config (`$PROJECT/.finfocus/config.hujson`) is committed, so a pull
request can edit it. Three rules keep CI secrets out of a destination that a
pull request controls:

1. Only `${FINFOCUS_NOTIFY_*}` variables expand, in any config. A reference
   such as `${AWS_SECRET_ACCESS_KEY}` or `${GITHUB_TOKEN}` fails validation and
   is never read.
2. Destinations in a project config never expand variables.
   `finfocus config validate` (which also checks the resolved project file
   when run without `--file`), the cost commands, and `overview --notify`
   reject a `${...}` reference there with a hint to move the destination to
   the global config. This covers a legacy `.finfocus/config.yaml` too. If one
   reaches a run, that destination is skipped with a warning.
3. When FinFocus can't find a home directory and falls back to
   `./.finfocus` for its global config, that file is treated as a project
   config, because it may be committed.

A project-config destination with only literal values still sends. A pull
request can therefore point the budget event at a host it chooses. The event
holds budget figures only, but don't set `FINFOCUS_NOTIFY` on runs for
untrusted pull requests.

---

## Budget Visibility in Overview

The `finfocus overview` command shows budget status differently per output mode:

- **Interactive TUI**: Budget footer with health badge loads asynchronously below
  the resource table. Press Enter on a resource for per-budget detail with forecasts
  and triggered alerts.
- **JSON** (`--output json`): Full budget data in the top-level `budgets` array.
- **NDJSON** (`--output ndjson`): Budgets are excluded, because NDJSON is resource-scoped
  and budgets are stack-scoped.
- **Plain** (`--plain`): Budget status isn't rendered in the table. Use
  `--exit-on-threshold` for CI/CD enforcement.

See [Budget Status](../commands/overview.md#budget-status) in the overview command reference for
the complete visibility matrix and flag reference.

---

## Troubleshooting

Common issues and solutions for budget configuration.

### Issue: Alerts not triggering

**Symptoms:**

- Costs clearly exceed budget but no alert is shown
- Exit code is 0 despite overage

**Cause:**

- `amount`, `currency`, or `alerts` placed directly under `cost.budgets` instead
  of `cost.budgets.global` (run `finfocus config validate` to find them)
- Mismatch between `currency` in config and cost data
- Expecting `cost actual` to compare the window you queried: budget status for
  `cost actual` always covers the current month to date (see
  [Budget Amount by Command](#budget-amount-by-command))

**Solution:**

Check your currency matches your cloud provider data:

```yaml
currency: USD # Ensure this matches plugin output
```

For `cost projected`, `actual` and `forecasted` alerts both compare the plan's
monthly estimate, so either type works.

### Issue: Schema validation errors

**Symptoms:**

- IDE highlights config properties in red
- `unknown property` errors

**Solution:**

Ensure you have the correct schema directive and your indentation is correct:

```yaml
# yaml-language-server: $schema=https://finfocus.dev/schemas/config.json
```

---

## See Also

**Related Guides:**

- [Recommendations Guide](./recommendations.md) - Cost optimization suggestions
- [Accessibility Guide](./accessibility.md) - Terminal display options

**CLI Reference:**

- [overview](../commands/overview.md) - Unified cost dashboard with budget status
- [cost projected](../reference/cli-commands.md#cost-projected) - Estimate projected costs
- [cost recommendations](../reference/cli-commands.md#cost-recommendations) - Display recommendations

**Configuration Reference:**

- [Budget Configuration](../reference/config-reference.md#cost--budgets) - Complete option reference

**Examples:**

- [Budget Examples][budget-examples] - Runnable configuration files

[budget-examples]: https://github.com/rshade/finfocus/tree/main/docs/src/content/docs/examples/config-budgets

---

**Last Updated**: 2026-10-04
**FinFocus Version**: v0.3.4
**Feedback**: [Open an issue](https://github.com/rshade/finfocus/issues/new) to improve this guide
