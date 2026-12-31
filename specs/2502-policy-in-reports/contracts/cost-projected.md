# Contract: `cost projected`

Go methods: `engine.(*Engine).WithPolicySources` and
`engine.(*Engine).GetProjectedCostDiff`, which share
`engine.(*PolicyReport).evaluate` with `engine.(*Engine).CheckPolicies`.

Nothing below appears without a running policy source or without a resource
to check. Exit codes don't change.

## JSON

```json
{
  "finfocus": {
    "policy": {"rules": [], "errors": [], "mandatoryFailure": true},
    "resources": [
      {
        "policy": {
          "status": "mandatory_failure",
          "outcomes": [
            {
              "source": "tag-policy",
              "ruleId": "owner",
              "outcome": "fail",
              "severity": "mandatory",
              "message": "missing tag owner"
            }
          ]
        }
      }
    ]
  }
}
```

- `finfocus.policy` has the shape of the `policy check` report. Billed-rate notes
  stay in `finfocus.basisErrors`.
- `finfocus.stack.unchanged[]` carries `policy` too.
- NDJSON rows carry `policy`. NDJSON has no summary.

## Table

- A `POLICY` block follows the totals: the `policy check` columns without the
  failed resources, then one line per source with missing results.
- The last column, `POLICY`, shows `mandatory fail`, `advisory fail`, `unknown`,
  `pass`, or `-` when no rule applies or the resource is being deleted.
- `POLICY FAILURES` follows the table: whole resource ID, source, rule, severity,
  message.
  Plugin text is quoted, and the message is cut at 200 characters.
- When an unchanged stack prints only its total, the `POLICY` block and the
  failures follow that text.
