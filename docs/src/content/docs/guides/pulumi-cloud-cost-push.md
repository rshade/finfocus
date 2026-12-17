---
title: "Publish Stack Costs to Pulumi Cloud"
description: "Publish deployed stack costs as Pulumi Cloud tags and a cost annotation from the FinFocus CLI or the web dashboard"
layout: "docs"
---

`finfocus cost push` publishes the deployed stack's projected monthly cost and
month-to-date cost to Pulumi Cloud so teams and agents can read cost metadata
directly from the stack without re-running FinFocus. It reuses the exact
calculations from `finfocus overview --state-only` over the UTC month-to-date
window and doesn't calculate any cost of its own.

## Publishing from the CLI

Run `finfocus cost push` after `pulumi up` or on a schedule from CI:

```bash
# Preview exact tags and annotation byte size without writing
finfocus cost push --dry-run

# Publish deployed costs for the current stack
finfocus cost push

# Publish a specific stack and usage profile as JSON
finfocus cost push --stack prod --profile prod --output json
```

### Command rules

- `finfocus cost push` reads deployed state only. It never runs
  `pulumi preview` and rejects `--pulumi-json`, `--pulumi-state`, and
  `--terraform-state`.
- It publishes to Pulumi Cloud only. A local, file, or object-storage backend
  exits with code `2` before pricing begins.
- FinFocus reads the stack update version before pricing and re-checks it
  immediately before the first write. When a deployment is in progress, or the
  stack update version changed while costs were gathered, the command stops
  before writing anything.
- Cost push doesn't evaluate budgets, so an exceeded budget doesn't block
  publishing.
- Resources without prices, or with failed lookups, appear as
  `"no_cost_data"` or `"no_cost_data:error"` in the annotation and don't fail
  the push.

## What Gets Written

### Stack Tags

FinFocus writes each tag individually (`POST`/`PATCH` per tag) and never touches
tags outside these four names:

| Tag Name | Value Format | Example | When Total Is `n/a` |
| --- | --- | --- | --- |
| `finfocus:projected` | `<amount:.2f> <CUR>` | `173.61 USD` | Removed (404 treated as no-op) |
| `finfocus:mtd` | `<amount:.2f> <CUR> as of <YYYY-MM-DD>` (UTC) | `1.65 USD as of 2026-12-01` | Removed (404 treated as no-op) |
| `finfocus:unpriced` | `<int>` (`ProjectedCoverage.Unpriced`) | `35` | Always set (`0` on empty/all-priced stacks) |
| `finfocus:basis` | `list`, `billed`, or `mixed` | `mixed` | Removed with `finfocus:projected` (404 treated as no-op) |

`finfocus:basis` says what `finfocus:projected` holds. A billed or mixed total
uses the same amount format as a list total, so a reader that has only tags,
such as the Pulumi Cloud console, relies on this tag to tell them apart.
`mixed` means the total adds billed and list-price resources, and `list` after
`--basis billed` means every resource fell back to list price. Tags are
written before the annotation, so if the annotation write fails, the tags
still describe the new total.
If a stack's `Pulumi.<stack>.yaml` defines `pulumi:tags` with the same key
names, the next `pulumi up` overwrites those tag values.

### `finfocus-cost` Stack Annotation

FinFocus replaces the stack annotation identified by:

- **Kind**: `finfocus-cost`
- **Source**: `finfocus`
- **Version**: `1`

Read it back via the Pulumi Cloud API:

```bash
pulumi api -X GET "/api/stacks/<org>/<project>/<stack>/annotations/finfocus-cost?source=finfocus&version=1" | jq .
```

The annotation lists every deployed resource (excluding synthetic
`ExpansionSourceLive` split rows) by Pulumi URN, type, status, projected cost,
and month-to-date cost, along with UTC timestamps, `finfocusVersion`,
`stackUpdateVersion`, `usageProfile`, `projectedBasis`, `effectiveBasis`,
`hoursPerMonth`, `currency`, `mtdPeriod`, `totals`, and `coverage`.
`projectedBasis` is the mode you asked for with `--basis` or
`cost.projected.basis`, and `effectiveBasis` (`list`, `billed`, or `mixed`)
is what the projected total contains. They differ when resources fall back to
list price. Each priced resource also includes its own `projectedBasis`,
`list` or `billed`. With `--basis billed`, the top-level value can be
`billed` while a resource that has fewer than two complete billed days keeps
`list`, so read each resource's `projectedBasis` rather than assuming the
top-level one applies to every row. Error message text, cloud provider `resourceId`
values, resource properties, property diffs, recommendations, warnings, source
locations, and credentials are never published.

## Pulumi Cloud Limits and Permissions

- Your Pulumi login or `PULUMI_ACCESS_TOKEN` needs **stack write** (or
  administrator) access on `<org>/<project>/<stack>`. An HTTP `403` response
  fails the push with a message that states the required stack write
  permission. The message never includes raw backend bodies or credentials.
- The Pulumi Cloud web console shows stack tags but doesn't show stack
  annotations. Programs and agents read annotations through the Pulumi Cloud
  REST API (`pulumi api`).
- Pulumi Cloud has no API to delete an annotation or list its history. Each
  push replaces the `finfocus-cost` (`source=finfocus`) annotation in place,
  so the most recent push is the one stored.

## Publishing from the Web Dashboard

Dashboard publishing is **off by default**. To turn it on, start the dashboard
with `--allow-push`:

```bash
finfocus --web --allow-push
```

When it's on:

- A **Push to Pulumi Cloud** control appears in the Overview toolbar beside
  **Run preview**.
- Clicking it calls `POST /api/overview/push/preview` and opens a confirmation
  dialog. The dialog lists the exact tags, the annotation byte size, and the
  coverage counts before anything is written. The stack line shows the basis
  you requested, plus the effective basis when the total differs, such as
  `basis billed (effective mixed)`. A mixed total adds a Basis line with the
  count of billed and list-price resources.
- After you confirm, a table under the toolbar lists each tag and the
  annotation with its result: `written`, `removed`, `already_absent`, or
  `failed`, with the reason. **Dismiss** clears it. If a write fails, the
  dialog shows the same table, and you can retry or cancel.
- Even after running an on-demand preview in the dashboard, pushing always
  publishes the stack's immutable **deployed-state** snapshot (never preview
  rows).
- When the Overview finishes loading, the dashboard prices that deployed
  state again over the UTC month-to-date window, as `finfocus cost push`
  does, so both publish the same figures. The Overview's own month-to-date
  column uses your local month and can differ near a month boundary. Without
  `--allow-push`, the dashboard doesn't call Pulumi Cloud or price the stack
  a second time.
- Publishing is unavailable while costs are loading, on non-cloud stacks, on
  saved plan/state/Terraform inputs, or when `--filter`, `--from`/`--to`, or
  `--adapter` is active.

### Operator Credentials and `--trusted-proxy` Mode

Dashboard pushes always authenticate to Pulumi Cloud using the **server
operator's** Pulumi login or `PULUMI_ACCESS_TOKEN`, not the browser user's
personal Pulumi account.

When `--trusted-proxy` is combined with `--allow-push`, any local process with
access to the loopback port can present an allowed `Tailscale-User-Login`
header without the session token. Only run `finfocus --web --allow-push`
(especially with `--trusted-proxy`) on a machine whose local users and
admitted identities you trust to write metadata to your Pulumi Cloud stacks.
