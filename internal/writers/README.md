---
title: "Cost publication writers"
description: "Domain model and destination interface for publishing deployed stack costs"
layout: "docs"
---

## Responsibility

`internal/writers` defines the pure destination interface (`Writer`), the
whitelisted `Publication` domain model, and `BuildPublication`, which maps an
`engine.OverviewResult` into a publishable snapshot without performing any cost
calculations of its own.

Package boundaries:

- `internal/writers` imports only standard library packages, `internal/engine`,
  and `pkg/version`.
- Transport-specific implementations (such as `internal/writers/pulumi`) live
  in child packages so callers like `internal/webui` can share `Publication`
  and `WriteResult` types without importing `internal/pulumicloud`.

## Exported Types and Functions

- `Writer`: `Write(ctx context.Context, pub Publication, opts WriteOptions) (WriteResult, error)`
- `Publication` and `PublicationInput`: stack coordinates, update version,
  UTC period/timestamps, `version.Version`, usage profile, totals, coverage,
  and sorted `ResourceEntry` items.
- `BuildPublication(input PublicationInput) (Publication, error)`: enforces the
  strict field whitelist and rejects mixed currencies, invalid periods, or
  invalid stack metadata.
- `CostValue`, `NewPricedCost`, `NoCostData`, `CostDataError`: 2-decimal
  rounded numeric cost or `"no_cost_data"` / `"no_cost_data:error"`.
- `WriteOptions`, `OutcomeStatus`, `WriteOutcome`, `WriteResult`: dry-run
  configuration and per-item write outcomes.
- Sentinel errors: `ErrStackVersionChanged`, `ErrDeploymentInProgress`,
  `ErrPermissionDenied`, `ErrPayloadTooLarge`, `ErrPushUnavailable`.

## Example

```go
pub, err := writers.BuildPublication(writers.PublicationInput{
    Org:             "myorg",
    Project:         "myproj",
    Stack:           "dev",
    StackVersion:    42,
    GeneratedAt:     time.Now().UTC(),
    FinFocusVersion: version.Current(),
    UsageProfile:    "default",
    HoursPerMonth:   engine.HoursPerMonth,
    Period:          period,
    Overview:        overviewResult,
})
if err != nil {
    return err
}
result, err := writer.Write(ctx, pub, writers.WriteOptions{DryRun: false})
```
