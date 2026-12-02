# HTTP API: Overview Cost Push

All endpoints require standard dashboard authentication: session cookie (or
`TrustedProxy` header on an allowed host), matching `Origin`,
`Content-Type: application/json`, and same-origin `Sec-Fetch-Site`. All JSON
responses pass `Server.WriteJSON` (`RedactJSON`).

## SSE Snapshot Fields (`OverviewSnapshot`)

`OverviewSnapshot` carries push availability state on `snapshot` events so the
Overview toolbar updates reactively without polling:

| Field | Type | Description |
| --- | --- | --- |
| `pushEnabled` | `bool` | True only when the server started with `--allow-push`. |
| `pushAvailable` | `bool` | True when `pushEnabled`, session is ready, and the stack holds an eligible full Pulumi Cloud deployed-state snapshot. That snapshot is priced over the UTC month-to-date window when the overview becomes ready, and only when `--allow-push` is set. |
| `pushUnavailableReason` | `string` | Empty when available; safe user-facing reason when `pushEnabled` and unavailable (e.g., loading, non-cloud stack, file/Terraform input, `--filter`/`--from`/`--to`/`--adapter` active, or the deployed snapshot could not be priced). |
| `pushRunning` | `bool` | True while a confirmed push is executing on this stack. |

## `POST /api/overview/push/preview`

Computes the exact tags and `finfocus-cost` annotation byte size that would be
written for the stack's deployed state, without performing any writes.

### Request

```json
{}
```

Unknown fields are rejected with `400 invalid_request`; request body is capped
at 1 MiB.

### Response 200, preview

```json
{
  "stack": "myorg/myproj/dev",
  "stackUpdateVersion": 42,
  "currency": "USD",
  "annotationBytes": 3840,
  "projectedCoverage": {"priced": 19, "unpriced": 35},
  "actualCoverage": {"priced": 18, "unpriced": 36},
  "tags": {
    "finfocus:projected": "173.61 USD",
    "finfocus:mtd": "1.65 USD as of 2026-12-01",
    "finfocus:unpriced": "35"
  },
  "outcomes": [
    {"target": "finfocus:projected", "kind": "tag", "status": "skipped", "value": "173.61 USD"},
    {"target": "finfocus:mtd", "kind": "tag", "status": "skipped", "value": "1.65 USD as of 2026-12-01"},
    {"target": "finfocus:unpriced", "kind": "tag", "status": "skipped", "value": "35"},
    {"target": "finfocus-cost", "kind": "annotation", "status": "skipped", "sizeBytes": 3840}
  ],
  "display": {
    "stack": "myorg/myproj/dev (update version 42, profile default, currency USD, dry-run)",
    "coverage": "projected 19/54 priced (35 unpriced), mtd 18/54 priced, annotation 3840 bytes",
    "outcomes": [
      {"target": "finfocus:projected", "status": "skipped", "detail": "173.61 USD"},
      {"target": "finfocus:mtd", "status": "skipped", "detail": "1.65 USD as of 2026-12-01"},
      {"target": "finfocus:unpriced", "status": "skipped", "detail": "35"},
      {"target": "finfocus-cost", "status": "skipped", "detail": "3840 bytes"}
    ]
  }
}
```

`display` is the report text from `writers.WriteResult.Display`, the same
strings `finfocus cost push` prints as text. The page prints these strings and
formats nothing itself.

When a total is unavailable (`n/a`), its entry in `tags` is omitted and its
preview outcome explains that the earlier tag would be removed (or left
`already_absent` if not present).

### Errors (`preview`)

| Status | `code` | When |
| --- | --- | --- |
| 400 | `invalid_request` | Malformed JSON or unknown field |
| 403 | `push_disabled` | Server started without `--allow-push` |
| 409 | `not_ready` | Overview pipeline is still loading or failed before deployed state loaded |
| 403 | `permission_denied` | Pulumi Cloud token lacks stack write permission, found when the stack was looked up (deterministic message; no raw body or token) |
| 409 | `push_unavailable` | Non-cloud stack, file/Terraform input, `--filter`/`--from`/`--to`/`--adapter` active, or the deployed snapshot could not be priced |
| 502 | `push_preview_failed` | Mixed currencies or failure building publication |

## `POST /api/overview/push`

Executes the confirmed push to Pulumi Cloud for the stack's deployed state
snapshot (never preview rows), guarded by a single-flight lock per stack
session.

### Request (`push`)

```json
{}
```

Unknown fields are rejected with `400 invalid_request`.

### Response 200, pushed

```json
{
  "stack": "myorg/myproj/dev",
  "stackUpdateVersion": 42,
  "dryRun": false,
  "usageProfile": "default",
  "currency": "USD",
  "annotationBytes": 3840,
  "projectedCoverage": {"priced": 19, "unpriced": 35},
  "actualCoverage": {"priced": 18, "unpriced": 36},
  "tags": {
    "finfocus:projected": "173.61 USD",
    "finfocus:mtd": "1.65 USD as of 2026-12-01",
    "finfocus:unpriced": "35"
  },
  "outcomes": [
    {"target": "finfocus:projected", "kind": "tag", "status": "written", "value": "173.61 USD"},
    {"target": "finfocus:mtd", "kind": "tag", "status": "written", "value": "1.65 USD as of 2026-12-01"},
    {"target": "finfocus:unpriced", "kind": "tag", "status": "written", "value": "35"},
    {"target": "finfocus-cost", "kind": "annotation", "status": "written", "sizeBytes": 3840}
  ],
  "display": {
    "stack": "myorg/myproj/dev (update version 42, profile default, currency USD, live)",
    "coverage": "projected 19/54 priced (35 unpriced), mtd 18/54 priced, annotation 3840 bytes",
    "outcomes": [
      {"target": "finfocus:projected", "status": "written", "detail": "173.61 USD"},
      {"target": "finfocus:mtd", "status": "written", "detail": "1.65 USD as of 2026-12-01"},
      {"target": "finfocus:unpriced", "status": "written", "detail": "35"},
      {"target": "finfocus-cost", "status": "written", "detail": "3840 bytes"}
    ]
  }
}
```

### Errors (`push`)

| Status | `code` | When |
| --- | --- | --- |
| 400 | `invalid_request` | Malformed JSON or unknown field |
| 403 | `push_disabled` | Server started without `--allow-push` |
| 403 | `permission_denied` | Pulumi Cloud token lacks stack write permission (deterministic message; no raw body or token) |
| 409 | `not_ready` | Overview pipeline is still loading |
| 409 | `push_unavailable` | Non-cloud stack, file/Terraform input, or `--filter`/`--from`/`--to`/`--adapter` active |
| 409 | `push_in_progress` | Another push is already running on this stack |
| 409 | `stack_changed` | Pre-write `GetStack` shows `Version` changed since costs were gathered |
| 409 | `deployment_in_progress` | Pre-write `GetStack` shows an active deployment (`CurrentOperation != nil`) |
| 502 | `push_failed` | One or more writes failed; payload still includes the full `outcomes` array and `display` so the status line reports partial writes |

## Go methods the hook calls

`internal/webui` is transport only and adds zero engine or Pulumi Cloud logic.
Because `internal/cloudhistory/boundary_test.go` forbids `internal/webui` from
importing `internal/pulumicloud`, `internal/webui` imports only `internal/writers`
for shared payload types and invokes callbacks wired by `internal/cli`:

| Step | Method | Shared with the CLI |
| --- | --- | --- |
| Price deployed state | `cli.(*OverviewPipeline).PriceDeployedRows` -> `priceRows` (enrichment over `utcMTDWindow`, dismissal pass, cluster expansion) on `stackload.(*Snapshot).DeployedRows` | yes, the same `priceRows` step `OverviewPipeline.Run` uses for `finfocus cost push` |
| Build deployed publication | `cli.buildDeployedPublication` -> `writers.BuildPublication`, `engine.ComputeOverviewResult` | yes, `runCostPush` |
| Construct Pulumi Cloud writer | `pulumi.NewWriter` (`pulumicloud.NewMetadataClient`) | yes, `runCostPush` |
| Preview / dry-run | `(*pulumi.Writer).Write(ctx, pub, writers.WriteOptions{DryRun: true})` | yes, `finfocus cost push --dry-run` |
| Freshness check & write | `(*pulumi.Writer).Write(ctx, pub, writers.WriteOptions{DryRun: false})` -> `(*pulumicloud.restClient).GetStack`, `SetStackTag`, `DeleteStackTag`, `UpsertStackAnnotation` | yes, `finfocus cost push` |
| Report text | `writers.WriteResult.Display` | yes, `finfocus cost push` text output |
| Web session preview hook | `cli.(*webData).pushPreview` wired as `webui.SessionOptions.PushPreview` | transport adapter calling shared builder/writer |
| Web session execute hook | `cli.(*webData).pushExecute` wired as `webui.SessionOptions.PushExecute` | transport adapter calling shared builder/writer |
