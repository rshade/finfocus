# Quickstart: Plan cloud identity

## Preconditions

A Pulumi preview JSON step with `op` of `same`, and `id` plus `outputs.arn`
on both `oldState` and `newState`.

## Check

```bash
go test -count=1 -run 'TestMapResource_CloudIdentity|TestMapResource_PreviewSameKeepsStateID' ./internal/ingest/
```

The same-step descriptor's `pulumi:cloudId` equals the state id. Its
`pulumi:arn` equals the state ARN. A create with the unknown sentinel has
neither key. A replacement's forward properties do not contain the old id.
The old id is on `OldProperties`.

## Billed basis

```bash
go test -count=1 -run 'BilledBasis|BilledRate|BilledSide|Commitment|NamesBasis|BasisDisplay|BasisMixNote' ./internal/engine/
go test -count=1 -run 'ProjectedBasis' ./internal/cli/ ./internal/config/
```

The engine tests use a fake plugin that returns billed day buckets keyed by
cloud id. They check the rate, every eligibility row in
`contracts/projected-basis.md`, the commitment join, and the labels.

Against a stack, `finfocus cost projected --basis billed` needs an
actual-cost plugin that returns per-day buckets with billed provenance and a
cloud id match. Without one, every row stays list price and is labeled
`list`.
