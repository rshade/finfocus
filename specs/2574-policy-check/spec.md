# Cost-weighted policy checks

Feature #2501. Approved behavior for the v0.5.20 feature cycle.

## User stories and acceptance

1. P1. As a CI operator I can run `finfocus policy check` in Pulumi and
   Terraform projects or supply a saved preview and state. A mandatory failure
   (`policy_failed`) or any report error (`policy_incomplete`, including
   plugin startup failures) returns 1 or my selected exit code after the
   full report. Mandatory failures take precedence. `--allow-unknown`
   permits incomplete checks only. `--exit-code 0` disables both gates.
   Advisory failures and billed-rate errors alone return 0. Without a
   source I get installation guidance and status 2.
2. P1. As a stack owner I see each source and rule, failing resource IDs,
   pass, fail, unknown and inapplicable counts, and unpriced counts.
   A $30 failure and $70 pass give 30% even with a $50 inapplicable resource.
   Missing prices never imply free resources. An empty or zero denominator gives
   an unavailable percentage. Failed sources appear in errors, never as passes.
3. P2. As an integrator I can read the same report in table, JSON, NDJSON,
   MCP and the dashboard API. Two plugins using the same rule ID stay distinct.

## Requirements and success criteria

Evaluate the post-plan inventory once per advertising source. Respect the
100-resource and transport limits. Preserve positional answers across batches.
Never send prices, credentials or secret values. Use existing projected prices.
All three stories must pass with a fake source without cloud credentials.
Core defines no rules, exemptions or remediation. Other cost commands stayed
unchanged here. `specs/2502-policy-in-reports/` adds the results to them.

## Web UI Fit

Use the active stack in the dashboard. Place a policy summary beside projected
cost with expandable failing IDs and explicit unknown and unpriced counts.
POST /api/policy/check calls the CLI's buildPolicyReport. Rendering is a
separate UX follow-up.

Extend Overview with a Policy heading and a check button in the controls
row. Use the status line for coverage errors, a summary strip for mandatory
failures and a captioned table for rules and failing resources.

Playwright verification used a populated preview with three resources.
The Overview controls sit above the projected summary and resource table.
Filtering to one resource reduced both the summary and the API to $10.
