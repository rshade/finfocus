# Contract: Projected basis (later slice)

Not implemented in the identity pull request. Named here so the web hook
calls the same Go methods as the CLI.

| Surface | Method |
| --- | --- |
| `cost projected` and Forecast | `(*engine.Engine).GetProjectedCostDiff` |
| Overview projected amounts | the overview row builder that already reads that diff |
| `cost push` and the dashboard push | `OverviewPipeline.PriceDeployedRows` |

The choice is `--basis list|billed`, default `list`. Web handlers pass that
choice through. They do not compute a rate.

JSON adds a basis on each projected row (`list` or `billed`) and the billed
window when the basis is `billed`. A mixed total includes a sentence that
the bases differ. The table, terminal UI, Forecast, and Overview show those
same strings.

`GetProjectedCost` does not take a basis. Estimates, history, the policy
pack, and the projected cache keep calling it.
