# Data Model: Publish Stack Costs to Pulumi Cloud

**Feature**: `2279-cost-push-pulumi` | **Date**: 2026-12-01 | **Spec**: [spec.md](./spec.md)

## 1. Version (`pkg/version`)

### `version.Version`

- **Type**: `type Version string`
- **Helpers**:
  - `Current() Version`: returns `Version(GetVersion())`
  - `(v Version) String() string`
  - `(v Version) Validate() error`
- **Validation**: Non-empty, printable ASCII without whitespace, length `<= 128`.

## 2. Pulumi Cloud Stack Metadata (`internal/pulumicloud`)

### `pulumicloud.StackMetadata`

| Field | Type | Notes |
| --- | --- | --- |
| `Version` | `int` | Current `AppStack.Version` from Pulumi Cloud |
| `OperationInProgress` | `bool` | True when `AppStack.CurrentOperation != nil` |
| `Tags` | `map[string]string` | Existing stack tags; read-only snapshot used to choose create vs update and skip absent deletes |

### `pulumicloud.MetadataClient`

```go
type MetadataClient interface {
    GetStack(ctx context.Context, stack StackRef) (StackMetadata, error)
    SetStackTag(ctx context.Context, stack StackRef, name, value string, exists bool) error
    DeleteStackTag(ctx context.Context, stack StackRef, name string) (removed bool, err error)
    UpsertStackAnnotation(ctx context.Context, stack StackRef, kind, source string, version int, body any) error
}
```

- Implemented by `*restClient` (constructed with `NewMetadataClient(session esc.Session, httpClient *http.Client) MetadataClient`).
- `SetStackTag` calls `UpdateStackTag` (PATCH) when `exists` is true, or `AddStackTag` (POST) when false, with a single 404/409 fallback on concurrent tag mutation.
- `DeleteStackTag` treats HTTP 404 as `(removed: false, err: nil)` so deleting an absent tag is idempotent.
- Error sentinels exposed: `ErrUnauthorized` (401), `ErrForbidden` (403), `ErrNotFound` (404), `ErrBadRequest` (400), `ErrConflict` (409), `ErrPayloadTooLarge` (413), `*RateLimitError` (429/503). All strip raw response bodies and credential-bearing URLs.

## 3. Writer Domain Model (`internal/writers`)

`internal/writers` imports only `internal/engine` and `pkg/version` (never `internal/pulumicloud`).

### `writers.CostValue`

Represents one resource cost cell for either projected monthly or month-to-date actual cost.

| State | `Kind` | `Amount` | JSON Representation |
| --- | --- | --- | --- |
| Priced | `CostValuePriced` (`"priced"`) | `*float64` (2-decimal rounded) | JSON number (e.g., `12.5` or `0`) |
| Unpriced | `CostValueNoData` (`"no_cost_data"`) | `nil` | `"no_cost_data"` |
| Lookup failed | `CostValueError` (`"no_cost_data:error"`) | `nil` | `"no_cost_data:error"` |

- **Validation**: When `Kind == CostValuePriced`, `Amount` must be non-nil, finite (`!math.IsNaN`, `!math.IsInf`), and `>= 0`.
- **Rounding**: `math.Round(v * 100) / 100` (with `-0.0` normalized to `0.0`).

### `writers.ResourceEntry`

Strict whitelist projection from `engine.OverviewRowResult` (FR-013):

| Field | Type | Source |
| --- | --- | --- |
| `URN` | `string` | `row.URN` (only resource identity; never `ResourceID`) |
| `Type` | `string` | `row.Type` |
| `Status` | `string` | `row.Status.String()` (`"active"` for deployed state) |
| `Projected` | `CostValue` | Check `row.HasError` **first**: if `row.HasError` is true, emit `"no_cost_data:error"` (even if `row.Projected != nil`); otherwise use `row.Projected`, or `"no_cost_data:error"` if `row.Source.ProjectedPricingFailed`, else `"no_cost_data"` |
| `MTD` | `CostValue` | Check `row.HasError` **first**: if `row.HasError` is true, emit `"no_cost_data:error"` (even if `row.ActualMTD != nil`); otherwise use `row.ActualMTD`, else `"no_cost_data"` |

**Explicitly excluded fields** (FR-013): `Error.Message`, `ResourceID`, `Properties`, `ProjectedProperties`, `Recommendations`, `Warnings`, `PropertyDiffs`, `Location`, credentials, and raw notes.

### `writers.Publication`

| Field | Type | Notes |
| --- | --- | --- |
| `Org` | `string` | Pulumi Cloud organization |
| `Project` | `string` | Pulumi project |
| `Stack` | `string` | Pulumi stack name |
| `StackVersion` | `int` | `AppStack.Version` captured before pricing |
| `GeneratedAt` | `time.Time` | UTC timestamp (`now.UTC()`) |
| `FinFocusVersion` | `version.Version` | From `version.Current()` |
| `UsageProfile` | `string` | Active usage profile name (from `engine.Engine` / config) |
| `HoursPerMonth` | `int` | `engine.HoursPerMonth` (`730`) |
| `Currency` | `string` | `OverviewTotals.Currency` (defaults to `"USD"`) |
| `Period` | `engine.DateRange` | UTC `[start, end)` month-to-date window |
| `ProjectedTotal` | `*float64` | `nil` when `ProjectedCoverage.Priced == 0 && ProjectedCoverage.Unpriced > 0` (`n/a`); else rounded 2-decimal total |
| `MTDTotal` | `*float64` | `nil` when `ActualCoverage.Priced == 0 && ActualCoverage.Unpriced > 0` (`n/a`); else rounded 2-decimal total |
| `ProjectedCoverage` | `engine.TotalCoverage` | `{Priced, Unpriced}` (excludes unpriced `IsPulumiInternalType`) |
| `ActualCoverage` | `engine.TotalCoverage` | `{Priced, Unpriced}` (excludes unpriced `IsPulumiInternalType`) |
| `Resources` | `[]ResourceEntry` | All deployed rows excluding `ExpansionSourceLive`; sorted deterministically by URN |

- **Builder**: `writers.BuildPublication(input PublicationInput) (Publication, error)` rejects `MixedCurrencies == true` (`engine.ErrMixedCurrencies`), a blank currency or usage profile, invalid `Period`, missing stack coordinates, or `StackVersion < 0` (`ErrInvalidPublication`). It guesses no defaults: `OverviewTotals.Currency` already defaults to `"USD"`, the caller passes `config.UsageProfileLabel`, and `HoursPerMonth` is always `engine.HoursPerMonth`, so `PublicationInput` has no hours field.

### `writers.WriteOptions`, `writers.WriteOutcome`, `writers.WriteResult`

- `WriteOptions`: `{ DryRun bool }`
- `OutcomeStatus`: `"written"` | `"removed"` | `"already_absent"` | `"skipped"` | `"failed"`
- `WriteOutcome`: `{ Target string, Kind string ("tag" | "annotation"), Status OutcomeStatus, Value string, SizeBytes int, Reason string }`
- `WriteResult`:
  - `Stack string` (`json:"stack"`)
  - `StackVersion int` (`json:"stackUpdateVersion"`)
  - `DryRun bool` (`json:"dryRun"`)
  - `UsageProfile string` (`json:"usageProfile,omitempty"`)
  - `Currency string` (`json:"currency"`)
  - `AnnotationBytes int` (`json:"annotationBytes"`)
  - `ProjectedCoverage engine.TotalCoverage` (`json:"projectedCoverage"`)
  - `ActualCoverage engine.TotalCoverage` (`json:"actualCoverage"`)
  - `Tags map[string]string` (`json:"tags,omitempty"`)
  - `Outcomes []WriteOutcome` (`json:"outcomes"`)
  - `WriteResult.HasFailures() bool` returns true if any outcome has `Status == "failed"`.
- `Writer` interface: `Write(ctx context.Context, pub Publication, opts WriteOptions) (WriteResult, error)`

## 4. Pulumi Cloud Payload Model (`internal/writers/pulumi`)

### Tags

| Tag Name | Value Format | When `Total == nil` (`n/a`) |
| --- | --- | --- |
| `finfocus:projected` | `<0.00> <CUR>` (e.g. `173.61 USD`) | Remove tag (idempotent) |
| `finfocus:mtd` | `<0.00> <CUR> as of YYYY-MM-DD` (UTC date of `Period.End`) | Remove tag (idempotent) |
| `finfocus:unpriced` | `<N>` (`ProjectedCoverage.Unpriced`) | Set `<N>` (non-negative integer) |

### `AnnotationDocument` (`kind=finfocus-cost`, `source=finfocus`, `version=1`)

- `schemaVersion`: `1`
- `generatedAt`: RFC3339 UTC timestamp
- `finfocusVersion`: `version.Version` string
- `stackUpdateVersion`: `int`
- `usageProfile`: `string`
- `hoursPerMonth`: `int`
- `currency`: `string`
- `mtdPeriod`: `{ start: RFC3339 UTC, end: RFC3339 UTC }`
- `totals`: `{ projected: *float64, mtd: *float64 }` (`null` when `n/a`)
- `coverage`: `{ projected: { priced, unpriced }, mtd: { priced, unpriced } }`
- `resources`: `[]AnnotationResource` (`urn`, `type`, `status`, `projected`, `mtd`)

## 5. State Transitions

### CLI Push (`finfocus cost push`)

1. **Validate**: Validate `--output`, reject non-cloud stack (`NonCloudBackend`, `NotLoggedIn`, `UnknownStack`, `InsecureBackend`) with exit code 2.
2. **Pre-check**: Call `GetStack` → capture `StackVersion` and verify `!OperationInProgress`.
3. **Gather**: Run `OverviewPipeline` in state-only mode over UTC MTD window → `ComputeOverviewResult`. If mixed currencies or pipeline error, abort with zero writes.
4. **Build**: `writers.BuildPublication` constructs `Publication` + exact tags + annotation JSON.
5. **Dry-Run Exit**: If `--dry-run`, return `WriteResult` with `Status: "skipped"` for every item; make zero writes.
6. **Freshness Gate**: Re-call `GetStack` immediately before the first write. If `OperationInProgress` or `current.Version != pub.StackVersion`, refuse all writes and exit non-zero.
7. **Write**: Attempt all 4 writes (`finfocus:projected`, `finfocus:mtd`, `finfocus:unpriced`, `finfocus-cost` annotation) recording each `WriteOutcome`. If any fails, continue attempting remaining writes, return full outcomes, and exit 1.

### Web Dashboard Push (`POST /api/overview/push/preview` & `POST /api/overview/push`)

- `Loading` → any push request returns 409 `not_ready`.
- `Ready (disabled)` (`--allow-push=false`) → action hidden; requests return 403 `push_disabled`.
- `Ready (ineligible)` (non-cloud stack, file/Terraform input, or `--filter`/`--from`/`--to`/`--adapter` set) → action unavailable; requests return 409 `push_unavailable`.
- `Ready (eligible)` → `POST /api/overview/push/preview` returns exact tags, annotation byte size, coverage, and `WriteResult` (`DryRun: true`) using the immutable pre-preview deployed-state snapshot.
- `Confirm → Executing` (single-flight guard prevents concurrent pushes) → `POST /api/overview/push` re-checks `GetStack` version/in-flight status, runs `Writer.Write`, and returns all per-item outcomes (`200` on full success, `502` with `outcomes` on partial/total write failure, `409` on version drift/in-flight deployment, `403` on missing write permission).
