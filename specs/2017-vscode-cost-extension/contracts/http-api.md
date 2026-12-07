# Contract: Web Hook for "Declared at"

No new endpoint.

- `GET /api/overview/resource?urn=...` (`Server.handleOverviewResource`)
  already returns `row` as `engine.OverviewRowResult`, built by
  `engine.ComputeOverviewResult` from `Session.Rows()`, and `display` from
  `viewmodel.BuildOverviewDetailDisplay`. `OverviewRowResult` gains `Location`
  (`json:"location,omitempty"`), copied from `OverviewRow.Location`, the same
  value the CLI's JSON overview prints. The handler itself does not change.
- `viewmodel.OverviewDetailDisplay` carries `declaredAt`: `file:line` from
  that location. When the location is absent, `declaredAtNote` is the server
  sentence. A loaded project uses `No recorded location.` A load with no
  project directory (`stackload.Snapshot.LocationsResolved` is false,
  including an explicit state file) uses `Not available for this run. There
  is no project directory, so declaration locations are not resolved.`
  `bindWebPipeline` stores that flag on the session when `OnDataReady` fires,
  and `Server.handleOverviewResource` passes it to
  `viewmodel.BuildOverviewDetailDisplay`.
- `internal/webui/static/views/overview.js` renders the row after Type. The
  path is the server string, with a break opportunity after each `/`. The
  note is the server string. The browser does not choose the words.
- `RedactJSON`: `location` is a plain struct of a project-relative path and
  integers, and `declaredAt` and `declaredAtNote` are display strings. None
  of them carries property data, so no new rule is needed.
- The copy and placement follow-up is this contract's `declaredAtNote` and
  the row position. No further web-ui issue is required for the row.
