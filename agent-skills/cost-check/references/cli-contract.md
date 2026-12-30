<!-- Copyright 2025-2026 Richard Shade. Licensed under Apache-2.0. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# cost-check CLI contract

Everything here was read from the FinFocus CLI help and source, and checked
against a binary built from the `v0.5.0` line. A test in
`internal/cli/cost_skills_test.go` pins the flags and field names.

## Commands

| Command | Use |
| --- | --- |
| `finfocus --version` | Prints `finfocus version vX.Y.Z`, with `-N-gSHA` on a build past a tag. |
| `finfocus plugin list --output json` | JSON array of installed plugins: `name`, `version`, `specVersion`, `capabilities`, `active`. `[]` means none. |
| `finfocus cost projected` | Projected monthly cost of a plan or a Terraform state. |
| `finfocus cost forecast` | Optional. Projects the same cost forward by month. |

## `cost projected` flags the skill uses

| Flag | Meaning |
| --- | --- |
| `--pulumi-json <file>` | Pulumi `preview --json` output. Omit it to auto-detect the project and run `pulumi preview --json`. |
| `--terraform-state <file>` | Terraform state file. Mutually exclusive with `--pulumi-json`. |
| `--stack <name>` | Stack for detected project state and preview, including when a saved preview is supplied. |
| `--output json` | Machine output. Values: `table`, `json`, `ndjson`. |
| `--adapter <name>` | Use one plugin only. |
| `--filter <expr>` | Resource filter, for example `type=aws:ec2/instance`. |

`--output json` is explicit and wins over everything else. Without
`--output`, `--format json` or `AGENT_MODE=1` also select JSON.
`-o` is not a flag: it fails with exit `2`.

## JSON document

`cost projected --output json` prints one object with a single key,
`finfocus`:

| Path | Meaning |
| --- | --- |
| `finfocus.summary.totalMonthly` | Plan total; budgets and exit codes use this value. |
| `finfocus.summary.currency` | Currency code. |
| `finfocus.summary.byProvider`, `byService`, `byAdapter` | Totals keyed by provider, service, and plugin. |
| `finfocus.resources[]` | One row per resource. Use this array, not `summary.resources`. |
| `finfocus.emptyPlan` | True when no plan-origin resource is priceable. Use this flag for `empty-plan`, even if state supplies a stack total. |
| `finfocus.stack.totalMonthly`, `currency`, `resources` | Pulumi stack total, currency, and resource count, including unchanged deployed resources. Separate from the plan total. |
| `finfocus.stack.complete`, `incompleteReason` | Whether state was read; otherwise a safe reason: `not_requested`, `backend_unreachable`, `passphrase_required`, or `read_failed`. An incomplete stack total equals the plan total. |
| `finfocus.stack.omittedUnchanged` | Unchanged resource count omitted by the preview. Absent when zero. |
| `finfocus.stack.unchanged[]` | State-added unchanged resources and their monthly costs, possibly with `error`. Absent when empty or state is unavailable. |
| `resources[].resourceType`, `resourceId` | Pulumi type token and URN, or the Terraform address. |
| `resources[].monthly`, `hourly` | Projected cost of the resource after the change. |
| `resources[].error` | Absent when priced. Otherwise `{code, message, resourceType}`. |
| `resources[].operation`, `beforeMonthly`, `deltaMonthly` | Plan operation and its cost change. |
| `resources[].beforeError` | Why the old side of an `update` or `delete` has no price, in the same form as `error`. `beforeMonthly` is then `0` and `deltaMonthly` and `diff.totalDelta` are not the real change. For parser-plugin input that gives no previous properties, `beforeMonthly`, `deltaMonthly`, `diff.totalBefore`, and `diff.totalDelta` are `null` instead: the change is unknown. Absent when the old side was priced, including at `0`, and for a `create` or `same` row. Added in v0.5.17. |
| `finfocus.pluginStartupErrors[]` | Installed plugins that failed to start, with `name` and `message`. A nonempty list means pricing may be incomplete even when resource rows have no `error` and `finfocus.errors[]` is empty. Treat the result as `partial`. |
| `finfocus.errors[]` | Present when plugin calls failed for plan resources, including unchanged ones the preview lists: `resourceType`, `resourceId`, `pluginName`, `message`. An entry does not prove a missing price: the carbon lookup may have failed, or another plugin may have priced the resource. |
| `finfocus.stack.errors[]` | The same fields for unchanged resources added from state. Absent when empty. `stack.complete` can still be true. The stack total leaves out a resource only when its `stack.unchanged[]` row has an `error`. |
| `finfocus.diff.totalBefore`, `totalAfter`, `totalDelta` | Whole-plan change. `creates`, `updates`, `deletes`, `unchanged` count operations. |

`error.code` is one of `NO_COST_DATA`, `PLUGIN_ERROR`, `VALIDATION_ERROR`,
`TIMEOUT_ERROR`. The `finfocus-diagnose` skill explains each one. The
document has no stack name. Group by `resourceType` in the skill when a type
breakdown is needed.

A Terraform state has no pending operations, so `totalDelta` is `0` and every
resource is `unchanged`.

## Exit codes

| Code | Meaning | stderr `error_code` |
| --- | --- | --- |
| `0` | Success. Also `0` when every resource is unpriced. | none |
| `1` | Runtime failure, such as no Pulumi project, `pulumi` missing from `PATH`, or a failed preview. | `internal_error` |
| `2` | Invalid flag, value, or input file. | `validation_error` |
| `1`, or `--exit-code N` (0 to 255) | A configured budget threshold was exceeded. Stdout still holds the full JSON document. | `budget_exceeded` |

The budget exit only happens when `--exit-on-threshold` is passed or the
budget config sets `exit_on_threshold`. See the `finfocus-budget` skill. The
exit code a user picks can collide with `1` or `2`, so read `error_code` as
well as the number.

## Optional forecast

```bash
finfocus cost forecast --pulumi-json plan.json --output json --months 12
```

Prints `currency`, `months`, a `series` array (`name`, `points[]` with `time`
and `value`), and a `warnings` array that lists each resource it could not
price. Use it only when the user asks for a horizon beyond the current month.
