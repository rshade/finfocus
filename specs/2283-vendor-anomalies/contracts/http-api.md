# Contract: Web Anomalies hook

## Endpoint

`GET /api/overview/anomalies` (existing). 503 `not_ready` until the session
is ready (unchanged). 500 `daily_actuals` when the daily series fails
(unchanged). A recommendations failure is not an HTTP error: the body
carries `vendor.unavailable`. Each request asks the plugins for
recommendations through the recommendation cache; it prices nothing.

## Go methods the hook calls

| Step | Go method |
| --- | --- |
| Fetch recommendations, no scorer | `webui.SessionOptions.AnomalyRecommendations` (per stack, next to `DailyPoints`), set to `(*cli.webData).anomalyRecommendations`, which calls `cli.fetchAnomalyRecommendations` (the helper `cost anomalies` calls) with the live inventory and the rows the handler selects from |
| Build the vendor input | `engine.VendorRecommendationsFrom` |
| Select | `engine.SelectAnomalies` (the function `cost anomalies` calls) |
| Method column rule | `engine.AnomalyReport.ShowsMethod` (the CLI table's rule) |
| Display text | `viewmodel.BuildAnomalyDisplay`, `viewmodel.AnomalySummary`, `viewmodel.AnomalyNotes` |

## Body

`AnomalyPage` keeps `considered`, `summary`, and `anomalies`, and adds:

- `outsideStack` (`omitempty`): `AnomalyRow` items for the outside group.
- `vendor` (`omitempty`): the report's status object.
- `notes` (`omitempty`): status-line sentences from `viewmodel.AnomalyNotes`.
- `status` (`omitempty`): with notes, the whole status line from
  `viewmodel.AnomalyStatusLine` (count, then notes). Absent without notes,
  where the view keeps its existing line.
- `showMethod` (`omitempty`): true when the table needs the method column.

Each `AnomalyRow.display` gains `method` (`omitempty`, set on every row only
when `showMethod` is true: for example `vendor (flexera)`,
`robust-median +vendor`), `scope` (outside rows only: resource id or
dimensions), and `period` reads `Dec 1, 2026 – ongoing` for an ongoing window.
`drift` is `n/a` for a vendor row whose baseline is not above 0.

Removing `summary`, `status`, `notes`, `showMethod`, and every `display` object
leaves exactly the CLI JSON for the same input (SC-005).

## Redaction

`vendor.dimensions` is a plain map whose credential-like and `__` keys the
engine already dropped (R11); `RedactJSON` applies the same key rule and
keeps the rest, so the body equals the CLI JSON.
