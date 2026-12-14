# Contract: Plan cloud identity

No new CLI flag and no web handler. Story 1 has no web surface.

`ingest.MapResource` returns a descriptor whose properties follow
[data-model.md](../data-model.md). Callers that already read
`pulumi:cloudId` and `pulumi:arn` from state descriptors read the same keys
from preview descriptors.

Terraform mapping is unchanged. It does not gain `pulumi:cloudId`.

The unknown sentinel is never written to either key.
