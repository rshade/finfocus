# Upgrade to finfocus-spec v0.8.9: billed coverage on actual costs

v0.8.9 removed and renamed nothing in the protocol. Bumping `go.mod` is the
whole upgrade. A plugin that doesn't set the new field validates as before.

## What changed

- **`GetActualCostResponse.billed_coverage`**: an optional statement of which
  UTC days the billing data covers, which of them have finished posting, and how
  long the provider keeps a day. `ActualCostData` carries the same field, and the
  SDK's batch fallback copies it from `GetActualCost`.
- **`ValidateActualCostResponse`**: also checks the coverage rules when the field
  is set.
- **`RPCCorrectness_GetActualCostBilledCoverage`**: a new Standard conformance
  check. It is skipped when the plugin sets no coverage.

## Optional

Set the field with `pluginsdk.WithBilledCoverage` only when every `BILLED`
result is one UTC day. Then:

- `start`, `end`, and `settled_before` are UTC midnights.
- Every day from `start` up to `settled_before` has a `BILLED` result, with cost
  0 for a day with no charge, and no `ESTIMATED` result.
- Every page carries the same value and comes from one snapshot of the billing
  data. Return `codes.Aborted` when the data changed between pages.

Check a paginated answer with `pluginsdk.ValidateBilledCoveragePages`.

Do not adopt this as part of an upgrade. It is a feature with its own review.
