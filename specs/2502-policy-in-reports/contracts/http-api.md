# Contract: web API

Overview does not call `POST /api/policy/check`. That endpoint prices the stack
again, which FR-009 rules out here, and its response stays as it was. The session
checks the rows it already priced and publishes the result.

| Surface | Go methods |
| --- | --- |
| Check | `webui.(*Session).RefreshPolicies`, `cli.(*webData).overviewPolicies`, `engine.(*Engine).CheckOverviewPolicies` |
| Terminal `overview` | `cli.(*OverviewPipeline).CheckPolicies`, `engine.(*Engine).CheckOverviewPolicies` |

The check starts when the costs are ready, after a preview, and after a plugin
reload. A new check cancels the one before it and clears its results. An open
detail refreshes its policy section with each new result.

| Where | Field |
| --- | --- |
| SSE event `policy` and snapshot `policy` | `state` (empty, `checking`, `ready`), `headline`, `mandatoryFailure`, `rules`, `missing` |
| Overview row | `policy` (`engine.ResourcePolicy`), `policyDisplay` |
| Resource detail | `display.policy[]`: `source`, `rule`, `result`, `reason` |

An empty `state` means that no policy source answered for this stack, and the
page shows nothing. Every display string is built in Go.
