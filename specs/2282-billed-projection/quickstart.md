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

## Later

Billed basis is not runnable yet. Default behavior of `cost projected`
stays list price.
