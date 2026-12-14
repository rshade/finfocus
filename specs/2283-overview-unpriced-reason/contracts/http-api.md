# HTTP contract

- `GET /api/overview/unpriced`: `{summary, resources: [{urn, name, type, reasons}]}`
  from `engine.UnpricedResources` and `engine.UnpricedSummary`, the functions
  `overview --show-unpriced` calls. `503 not_ready` until enrichment ends.
- Overview stream totals `unpricedLink`: `engine.OverviewTotals.UnpricedLink`.

- `GET /api/overview/resource`: `display.unpriced` (string array, omitted when
  empty), from `engine.OverviewRow.Unpriced` through
  `viewmodel.BuildOverviewDetailDisplay`. The CLI JSON rows carry the same field.
- Overview stream totals `notes`: from `engine.OverviewTotals.Display`, the
  method the CLI footer calls.
