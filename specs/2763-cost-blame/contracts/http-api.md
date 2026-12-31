# Contract: Web Cost Blame Hook (`internal/webui`)

## Endpoint

`GET /api/cost/blame` (new stack-scoped read-only route, registered in `(*webui.Server).registerCost` alongside `POST /api/cost/actual/query` and `GET /api/cost/actual/resource`, so both `/` and `/s/<stack>/api/cost/blame` serve it under the existing authentication, `Host`/`Origin`, and `Sec-Fetch-Site` middleware).

### Query Parameters

| Parameter | Default | Validation |
| --- | --- | --- |
| `from` | `""` (`SettledCutoff - 7d`) | Date (`YYYY-MM-DD` / RFC3339); invalid answers `400 invalid_query` |
| `to` | `""` (last settled UTC day; last complete day for estimated-only series) | Date (`YYYY-MM-DD`, including that whole UTC day, or RFC3339, `to > from`, at most 366 days after it); invalid answers `400 invalid_query` |
| `direction` | `"increase"` | `increase`, `decrease`, or `all`; invalid answers `400 invalid_query` |
| `urn` | `""` | Optional exact resource URN filter; over 1024 bytes answers `400 invalid_query` |
| `filter` | `nil` (repeatable) | Optional `key=value` filters (`type`, `status`, `provider`), combined with the session's startup `--filter` (`FR-008`) |
| `correlationWindow` | `"48h"` | Positive Go duration `<= 720h` in whole seconds; invalid answers `400 invalid_query` |
| `minDelta` | `"1.00"` | Non-negative finite float; anything else answers `400 invalid_query`. A note in `availability.notes` counts the shifts it alone hid |

### Status Codes

- `200 OK`: Returns `webui.BlamePage` JSON.
- `400 Bad Request` (`invalid_query`): Malformed query parameters (mirrors CLI exit `2`).
- `401 Unauthorized` / `403 Forbidden`: Handled by outer session auth / `Sec-Fetch-Site` middleware.
- `503 Service Unavailable` (`not_ready`): Overview session has not finished loading or `SessionOptions.CostBlame` is nil.
- `502 Bad Gateway` (`blame_unavailable`): Every live actual-cost call failed and no stored day is usable, the two-minute query deadline passed (the message names `finfocus cost blame`, which has no such limit), or Pulumi Cloud unreadable while `cost.history.pulumi_cloud.enabled` is `true` (the CLI's exit `1` or `2`). Under `auto` or `false`, unavailable deployment history is **never** an HTTP error—it returns `200 OK` with `availability.deploymentHistory: "unavailable"` and `availability.notes`. When only some calls fail, the answer is `200 OK` with `availability.failedResources` and a note.

## Go Methods the Hook Calls

Per Constitution Principle VII, the HTTP handler is transport only and adds zero engine logic of its own:

| Step | Package-Qualified Go Method |
| --- | --- |
| Parse & validate query parameters | `blame.ParseQuery` (`internal/blame`, the exact validator the `RunE` of `cli.NewCostBlameCmd` calls before `toValidationError`) |
| Session lifecycle | `(*webui.Session).beginQuery` (`internal/webui`) |
| Query gate (held only to read the session and around plugin calls) | `(*webData).lock` (`internal/cli`) |
| Shared domain pipeline callback | `webui.SessionOptions.CostBlame`, wired to `(*cli.webData).costBlame` in `internal/cli/web_blame.go`, which merges the session's startup `params.filter` with `query.Filter`, uses the session's `mergedCfg.Cost.History.PulumiCloud.Enabled` (`false` default / `auto` / `true`) and stack ESC source, and calls `cli.executeCostBlame` |
| Shared CLI/Web execution helper | `cli.executeCostBlame` (`internal/cli/cost_blame.go`, reading stored daily points via `cli.readDailyPoints`, falling back to `(*engine.Engine).GetActualCostWithOptionsAndErrors` for missing days, loading local snapshots + `cost.history.pulumi_cloud.enabled` cloud updates/transient export comparison in `internal/cli/cost_blame_changes.go`, calling `blame.Analyze`, and populating display fields via `viewmodel.PopulateBlameDisplay`) |
| Core attribution & 6-hop graph analysis | `blame.Analyze` (`internal/blame`) |
| Display string population | `viewmodel.PopulateBlameDisplay` (`internal/viewmodel/blame_display.go`) |
| Redaction & serialization | `(*webui.Server).WriteJSON` -> `webui.RedactJSON` (`internal/webui`) |

## CLI / Web Parity Invariants (`H6`, `SC-003`)

- **Cloud history parity**: Both `finfocus cost blame` and `(*cli.webData).costBlame` read the resolved project-merged `cost.history.pulumi_cloud.enabled` (`false` / `auto` / `true`) and run `cli.executeCostBlame`.
- **Filter parity**: When `finfocus --web --filter provider=aws` is launched, `(*cli.webData).costBlame` prepends the session's `params.filter` ahead of any query `filter`, filtering evaluated target resources and `considered` while keeping the full `Snapshot.Graph()` available for indirect 6-hop connector paths—matching `finfocus cost blame --filter provider=aws` identically. Both use `cli.matchesOverviewFilters`, and a resource that left the stack never matches a `status` filter.
- **Payload parity**: `webui.BlamePage` embeds `blame.Report` verbatim (with `display` already populated by `viewmodel.PopulateBlameDisplay`), so `GET /api/cost/blame` returns the exact JSON document `finfocus cost blame --output json` produces for the same stack, config, and filters (`SC-003`).

## Sessions Without a Pulumi Snapshot

A Terraform or parser session answers `200` from its input resources and daily costs, with
`availability.dependencyGraph: false`, `availability.deploymentHistory: "unavailable"`, and a note saying why.

## View & Accessibility Contract (`H4`)

1. **Cost View (`internal/webui/static/views/cost.js`)**:
   - Inside `showDetail(row, button, context)` (the existing modal `<dialog class="detail-panel passphrase-dialog">`), after `appendResourceHistory`, and only when rows are ungrouped or grouped by resource (a type or provider row's `id` is not a URN), call `appendResourceBlame(detailContent, { get, id: row.id, signal: detailAbort.signal, current })`, which requests `api.get('/api/cost/blame?urn=' + encodeURIComponent(row.id) + '&direction=all', { signal })` (where `api.get` uses `withBase`) and appends an `<h4>Cost blame</h4>` section with a captioned `.detail-table` (or plain status sentence when `inflections` is empty, plus any `availability.notes`).
2. **Anomalies View (`internal/webui/static/views/anomalies.js`)**:
   - Primary-table rows (stack resources; **never** `outsideStack` rows, which have no stack URN) render their resource cell as `<button type="button" class="detail-button" data-id="<resource>">` using `identifierNodes(item.resource)` for wrap points.
   - Mount one modal `<dialog class="detail-panel passphrase-dialog" aria-labelledby="anomalies-detail-title">` with `<h3 id="anomalies-detail-title">Anomaly blame details</h3>` and a `<button type="button">Close details</button>`, matching `cost.js`:
     - Clicking a row's `.detail-button` records `launcher` and `launcherID`, aborts any prior `detailAbort`, sets `<p role="status">Loading blame details…</p>`, calls `dialog.showModal()`, and requests `api.get('/api/cost/blame?urn=' + encodeURIComponent(item.resource) + '&direction=all&from=' + from + '&to=' + to + '&minDelta=0', { signal })`, where `from` and `to` are the UTC dates of `item.period`. `minDelta=0` keeps a flagged anomaly under $1.00/day from opening an empty dialog. When `item.period` is empty (its start or end is the zero time), `from` and `to` are left out and the default window applies. A flagged day that has not settled returns `200` with a server-written note.
     - Closing via `Close details` or `Escape` fires the `close` listener: increments `detailVersion`, aborts `detailAbort`, and restores keyboard focus to `launcher` if still connected, or to the matching `.detail-button[data-id]` after a re-render, falling back to the view heading.
3. **Frontend Invariants**:
   - All network URLs route through `api.get` / `withBase(...)` (`frontendtest/base.test.mjs`).
   - Zero `innerHTML` (`el(...)` / `textContent` only).
   - Zero client-side monetary, percentage, or share math.

## Redaction

`blame.Analyze`, `history.ParseStackHistory`, and the export comparison in `internal/cli` drop credential-like keys (`config.IsCredentialName`), internal `__` keys (`engine.IsHiddenPropertyKey`), arbitrary non-SKU/non-Region input values, and Pulumi secret envelopes (`history.IsPulumiSecret`) at ingestion, and `(*webui.Server).WriteJSON` passes the response through `webui.RedactJSON` (`FR-010`, `SC-005`).
