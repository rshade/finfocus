---
name: cost-check
description: >
  Estimate the monthly cost of a Pulumi or Terraform project with the FinFocus
  CLI, flag expensive resources, cost increases, and total cost against
  thresholds in .cost-check.yml, and write a COST_CHECK.md report. Reads
  machine-readable JSON, checks the CLI version, and names what to do when the
  CLI, a plugin, credentials, or a plan is missing. Use when checking
  infrastructure costs, reviewing the cost impact of a change, or gating CI on
  cost. Triggers on: "cost check", "estimate infrastructure cost", "how much
  will this cost", "flag expensive resources", "cost threshold", "COST_CHECK.md".
---
<!-- Copyright 2025-2026 Richard Shade. Licensed under Apache-2.0. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# Cost Check

Run `finfocus cost projected` on the current project, apply thresholds, and
write `COST_CHECK.md`.

Install: `npx skills add rshade/finfocus -s cost-check`.

**Required CLI: finfocus v0.5.0 or newer.** Update this line with the
release the skill was last run against.

**Core principle:** read the numbers the CLI returns. Never estimate a price
by hand, never parse the table output, and never report an unpriced resource
as `$0`.

## 1. Detect the input

| Found in the project | Input | Status |
| --- | --- | --- |
| `Pulumi.yaml` or `Pulumi.yml` (this directory or a parent) | `--pulumi-json plan.json`, or auto-detect | supported |
| `terraform.tfstate` | `--terraform-state terraform.tfstate` | supported, state only |
| `*.tf` with no state file | none | not supported: Terraform plan input is not available as of v0.5.0 |

Terraform: the CLI prices what is in the state file, so a state that does not
exist yet or is stale gives no estimate for the pending change. Say so in the
report. Do not run `terraform plan` and do not convert its output. When
Terraform plan input ships, edit this table and `references/cli-contract.md`.

If a Pulumi project and a Terraform state are both present, run each
separately. If nothing is found, stop: "No Pulumi project or Terraform state
found in this directory."

## 2. Preflight

```bash
command -v finfocus
finfocus --version
finfocus plugin list --output json
```

- No binary: stop, name the failure, point to the `finfocus-install` skill.
- Version older than the required one: stop and print both versions. A build
  such as `v0.5.0-6-g3cb7ded` counts as v0.5.0. An unparseable version, or
  `0.1.0` with no leading `v` (an unstamped source build), continues, and the
  report says "version unverified".
- `plugin list` returns `[]`: no plugin is installed. Continue. `cost
  projected` can still price resources from local YAML specs, so an empty
  list does not mean nothing is priced. Step 5 decides whether an estimate
  exists. Point to `finfocus-install` for the missing prices.

Failure handling for every step is in
[references/failure-modes.md](references/failure-modes.md).

## 3. Load thresholds

Read `.cost-check.yml` in the project root. Absent keys use the defaults.
Format, defaults, and CI exit codes:
[references/thresholds.md](references/thresholds.md).

## 4. Run the CLI

Prefer a plan file the user already has. Otherwise the CLI runs
`pulumi preview --json` itself, so tell the user before it starts.

```bash
finfocus cost projected --pulumi-json plan.json --output json
finfocus cost projected --output json --stack <stack>
finfocus cost projected --terraform-state terraform.tfstate --output json
```

Keep stdout and stderr apart and record the exit code. Stdout is one JSON
document. Stderr carries a JSON error with `error_code` and `message`. Field
names, exit codes, and the optional `cost forecast` call are in
[references/cli-contract.md](references/cli-contract.md).

## 5. Validate before trusting the numbers

1. Exit code `0`, or a budget exit with a JSON document on stdout. Any other
   exit: stop with the `error_code` and `message`.
2. Check `finfocus.emptyPlan`. When true, stop with `empty-plan`: the plan
   holds nothing to price. Do not treat its `$0` plan total as an estimate or
   write a plan-cost report. `finfocus.stack` can still hold a deployed stack
   total; mention that separately with its `complete` status,
   and make the `finfocus.stack.errors[]` check in step 3. For a plan that
   includes unchanged resources, ask for `pulumi preview --json --show-sames`,
   or point to `finfocus overview`. Do not infer `empty-plan` from the length
   of `finfocus.resources` alone.
3. A resource with an `error` object is **unpriced**. List it. Never add it
   as `0`. Also read `finfocus.errors[]`, the failed plugin calls, and list
   each entry. An entry does not prove a missing price. The diff counts an old
   side with no price as `0`, so decide whether each `update` or `delete` row
   with no `error` has a real delta:
   - An `update` with a `beforeError`: the delta of that resource, and the plan
     increase flags, are **unavailable**. Never report them as a lower bound.
   - An `update` or `delete` whose `beforeMonthly` is `0`, with an entry whose
     `message` does not start with `carbon enrichment failed`: its old side
     failed, so they are **unavailable** too. This is the only sign in finfocus
     before v0.5.17, which has no `beforeError`.
   - A `delete` with a `beforeError` and no such entry: no plugin prices the
     old resource. Keep the flags, and say that its saving is missing and the
     change may be overstated.
   - Any other entry: the row kept its price. Only the carbon lookup failed, or
     another plugin priced the resource. Its delta and the flags stand.

   Then read
   `finfocus.stack.errors[]`, the failed plugin calls for unchanged deployed
   resources. An entry whose `finfocus.stack.unchanged[]` row also has an
   `error` is missing from the stack total: list it and call the stack total
   a lower bound, even when `finfocus.stack.complete` is true. An entry whose
   row has no `error` kept its price, for example when only the carbon lookup
   failed. Neither changes the plan total or the plan flags.

4. Check `finfocus.pluginStartupErrors[]` before deciding whether to stop.
   If the list has entries, classify the result as `partial`. Report each
   plugin's `name` and `message` and say the estimate may be incomplete,
   even when every row has a price. If every row is unpriced, keep the
   `partial` classification and say no estimate is available. Do not
   report `$0` or evaluate thresholds in that case.

   If the list is absent or empty and every resource is unpriced, stop
   with `zero-cost` and point to the `finfocus-diagnose` skill ("Zero cost").
5. A resource with no `error` and `monthly` of `0` is a real result. Report it.

## 6. Flag

1. Expensive resource: `monthly` above `thresholds.resource`.
2. Increase: `finfocus.diff.totalDelta` above `thresholds.increase`. A plan
   with `totalBefore` of `0`, such as one that only creates resources, is
   valid, so always make this check. Also flag the percentage above
   `thresholds.increase_pct` (`totalDelta / totalBefore * 100`), but only when
   `totalBefore` is above 0; otherwise skip the percentage check and say so.
   Skip both when step 5 marked the baseline unavailable.
3. Total: `finfocus.summary.totalMonthly` above `thresholds.total`.
4. Unpriced resources are not a threshold flag. They make the totals that
   include them a lower bound, and the report says which: an unchanged
   resource from `finfocus.stack.errors[]` affects only the stack total.

If `currency` is not the thresholds file's currency (default `USD`), skip the
dollar flags and say why.

## 7. Report

Print a terminal summary, then write `COST_CHECK.md` from
[references/report-template.md](references/report-template.md). Run
`markdownlint COST_CHECK.md` when the tool is installed.

End with one line CI can match:

```text
COST_CHECK_RESULT: PASS | FLAGGED | ERROR (<kind>)
```

Show the total, the flag counts, the top flagged items, the delta, and the
unpriced list. Then ask whether to adjust thresholds or look at an item.

## Run it automatically

`hooks/cost-check-hook.sh` runs the same check without being asked: at the
end of a Claude Code turn, before a commit, or before a push. It exits at once
when no infrastructure file changed, uses the thresholds above, and prints at
most five lines. It never runs `pulumi up`. Setup, triggers, and what each
one shows the agent are in [references/hook.md](references/hook.md). The
`hook:` keys of `.cost-check.yml` are in
[references/thresholds.md](references/thresholds.md).

## Reading published stack costs from Pulumi Cloud

When `finfocus cost push` has been run on a Pulumi Cloud stack, deployed-state
cost metadata is stored directly on the stack:

- **Stack tags**: `finfocus:projected`, `finfocus:mtd`, `finfocus:unpriced`, and
  `finfocus:basis`.
- **Stack annotation**: kind `finfocus-cost` with source `finfocus`. Because
  Pulumi Cloud annotations cannot be listed, read it directly by kind and source:

```bash
pulumi api -X GET "/api/stacks/<org>/<project>/<stack>/annotations/finfocus-cost?source=finfocus&version=1"
```
