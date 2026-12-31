# Contract: web API

Story 3 extends the existing hook. It adds no evaluation of its own.

| Endpoint | Go methods |
| --- | --- |
| `POST /api/policy/check` | `cli.(*webData).policyCheck`, `cli.buildPolicyReport`, `engine.(*Engine).CheckPolicies` |

The response keeps its fields. Story 3 adds the per-resource `engine.ResourcePolicy`
that `engine.(*PolicyReport).evaluate` already returns, and the status text from
`engine.ResourcePolicy.Display`. The second pull request settles how the overview
passes its own prices.
