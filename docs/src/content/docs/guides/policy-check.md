---
title: Check planned resources against policy
description: See how much projected monthly spend fails each plugin rule and gate deployments in CI
layout: docs
---

Install a plugin that advertises `policy_source` with
`finfocus plugin install`. The plugin supplies the rules and marks which
failures are mandatory. FinFocus adds projected monthly costs.

## Check a plan

Run `finfocus policy check` from a Pulumi project or Terraform root.
To check saved inputs and return 7 on a mandatory failure, run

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

A mandatory failure returns 1 by default. Advisory failures return 0.
Without a policy source the command returns 2. A source that can't answer
adds unknown results to `errors`. Check this array in CI if your deployment
requires complete coverage. An unavailable source alone leaves the exit
status at 0.

JSON and NDJSON each return one report with `rules` and `errors`.
The MCP tool is `finfocus-policy-check`. The dashboard can request the
same report for its active stack with `POST /api/policy/check`.
