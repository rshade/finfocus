# HTTP contract

`POST /api/overview/query` and `GET /api/overview/stream` expose
`engine.ComputeOverviewResult` and `engine.ComputeOverviewRowResult`.
Rows carry optional `projectedCost.supportLifecycle` and `supportDisplay`.
The totals payload includes upcoming changes among its display notes.
Existing redaction applies before writing responses.

`POST /api/forecast/query` uses `cli.buildForecast`, also used by
`cost forecast`. Its document adds optional `supportChanges` with
resource ID, start instant, phase and optional monthly delta. The web
response adds `display.supportChanges` with formatted annotations.
`supportLifecycles` retains the priced resources' original calendars.
Projected CLI JSON uses `finfocus.resources[].supportLifecycle`.
