---
title: Check planned resources against policy
description: See how much projected monthly spend fails each plugin rule and gate deployments in CI
layout: docs
---

Install a plugin that advertises `policy_source` with
`finfocus plugin install`. The plugin supplies the rules and marks which
failures are mandatory. FinFocus adds projected monthly costs.
The [tag-policy plugin](../plugins/tag-policy.md) is a required-tag source
you can copy.

## Check a plan

Run `finfocus policy check` from a Pulumi project or Terraform root.
To check saved inputs and return 7 on a mandatory failure or incomplete check, run

```sh
finfocus policy check --pulumi-json preview.json --pulumi-state state.json \
  --output json --exit-code 7
```

Use `--terraform-plan plan.json` for saved OpenTofu or Terraform
`show -json` output. Deleted resources drop out of the check.

## Read the results

Each rule lists the resources that failed. If $30 fails and $70 passes,
the failing share is 30%. Resources outside the rule and unknown results
don't affect the share. Unpriced passes and failures still count.
When the priced total is zero or unavailable, the percentage column shows `n/a`
and JSON returns `null` for `failingPercent`.

With `--basis billed`, an amount marked `billed` or `mixed` includes billed
rates. When a bill lookup fails, the resource keeps its list price, and the
failure appears under `BILLED RATE NOTES` in the table or in `basisErrors` in
JSON. Such a lookup leaves the unknown count and the exit status as they were.
The command stops with an error if pricing takes longer than five minutes, and
the dashboard request has a two-minute limit.

The command prints the full report before it exits. A mandatory failure
(`policy_failed`) or any entry in `errors` (`policy_incomplete`) returns 1
by default. Set `--exit-code` to choose another status or use
`--exit-code 0` to turn off both checks. Mandatory failures take precedence.
Without a policy source the command still returns 2.

Use `--allow-unknown` to accept incomplete checks. This includes any plugin
that fails to start, even a pricing plugin, because its capabilities are
unknown. The flag leaves mandatory failures in effect. Advisory failures,
empty evaluations (no applicable rules) and billed-rate lookup errors in
`basisErrors` alone return 0.

A source that can't answer
adds unknown results to `errors`, and a warning in the log gives the resource
ID and the cause. The array also lists any plugin that failed to start. When
one rule in an answer is invalid, the other rules still count, and a repeated
rule keeps its most severe failure. A rule that also has an invalid outcome
keeps a failure, but not a pass.

JSON and NDJSON each return one report with `rules` and `errors`.
The MCP tool is `finfocus-policy-check`. The dashboard can request the
same report for its active stack with `POST /api/policy/check`.

## See results in cost reports

With a policy source installed, `finfocus cost projected`,
`finfocus overview`, and the dashboard show the same results next to the costs,
without a flag. Without a source, their output doesn't change.

The tables of `cost projected` and `overview --plain` add:

- A `POLICY` block under the totals, with one row for each rule and a line for
  each source with missing results.
- A `POLICY` column with the worst result for each resource: `mandatory fail`,
  `advisory fail`, `unknown`, or `pass`. A `-` means that no rule applies or
  that the resource is being deleted.
- A `POLICY FAILURES` list with the rule and the plugin's message for each
  failure. Mandatory failures come first.

For a plan without changes, the `POLICY` block and the failures follow the
`No changes` message.

In `cost projected` JSON, `finfocus.policy` holds the rules and errors, and each resource has
`policy.status` and `policy.outcomes`. Overview JSON has the same report in
`policy`. NDJSON rows include only the resource results.

These results never change a cost, a budget check, or the exit code. To stop a
deployment, run `finfocus policy check`. The cost reports and `policy check` include
unchanged resources, but `--filter` limits a cost report to the resources it
keeps.
All sources together have 60 seconds to answer. Anything still missing counts as
`unknown`. To see why a result is missing, run `finfocus policy check`, which
logs the cause for each resource.

### In the interactive overview

Costs appear first, and the policy results follow. The `Policy` column shows the
worst result for each resource, and a line under the table counts the resources
by result. A terminal too narrow for the column still shows that line. Press
Enter on a resource to read each rule and the plugin's message. A preview clears
the results and checks the new plan.

### In the dashboard

Overview loads the results after the costs, without a button. The summary shows
the counts beside the projected cost, and the `Policy results` table under the
resources lists each rule with its failing share. Expand a rule to list the
resources that failed, and select one to open its detail. The check runs again
after a preview and after a plugin change.
