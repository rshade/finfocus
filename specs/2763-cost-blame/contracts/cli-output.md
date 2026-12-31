# Contract: CLI & MCP (`finfocus cost blame` / `finfocus-cost-blame`)

## Command Synopsis

```text
finfocus cost blame [flags]
```

Mounted under `finfocus cost` (`newCostCmd` in `internal/cli/root.go` -> `NewCostBlameCmd()`). Not listed in `mcpExcludedCommands` (`internal/cli/mcp.go`), so `ax-go` automatically exposes it as the `finfocus-cost-blame` MCP tool (`finfocus __schema --as=mcp`) over both `--mcp` (stdio) and `finfocus mcp-server --transport=http`.

## Flags

| Flag | Short | Type | Default | Description |
| --- | --- | --- | --- | --- |
| `--from` | | `string` | `""` (`SettledCutoff - 7d`) | Start date (`YYYY-MM-DD` or RFC3339) |
| `--to` | | `string` | `""` (last settled UTC day; last complete day for estimated-only series) | End date (`YYYY-MM-DD`, including that whole UTC day, or RFC3339); `billed`/`unknown` points after `SettledCutoff` are clamped with a note |
| `--direction` | | `string` | `"increase"` | Spend inflection polarity to report: `increase`, `decrease`, or `all` |
| `--urn` | | `string` | `""` | Restrict attribution to one exact resource URN |
| `--correlation-window` | | `duration` | `48h` | Deployment correlation lookback `(inflectionDayEnd - window, inflectionDayEnd]` (`> 0`, `<= 720h`, whole seconds) |
| `--min-delta` | | `float64` | `1.00` | Minimum absolute daily spend delta in stack currency required to report an inflection (`>= 0`) |
| `--pulumi-state` | | `string` | `""` | Path to Pulumi state export JSON |
| `--adapter` | `-a` | `string` | `""` | Restrict actual-cost fallback queries to a specific plugin |
| `--filter` | `-f` | `[]string` | `nil` | Target resource filters (`key=value`; keys: `type`, `status`, `provider`) |
| `--output` | | `string` | `""` | Output format (`table`, `json`, `ndjson`); honors `ax.Execute`'s `--format json\|human` and config |

- `--stack` is inherited from `finfocus cost` and selects the Pulumi stack. It is ignored with `--pulumi-state`. Do not redeclare it.
- `--format` MUST NOT be redeclared on `cost blame` (`ax.Execute` mounts it on the root command).
- Pulumi Cloud update import follows the shared `cost.history.pulumi_cloud.enabled` configuration (`false` default / `auto` / `true`), matching `finfocus cost actual` and `finfocus --web` without colliding with the standalone root `--import-cloud-history` flag.

## Exit Codes

| Code | Condition |
| --- | --- |
| `0` | Analysis completed (whether `0` or `>= 1` inflections were detected, including when some actual-cost calls failed, when no daily data exists, or when optional history sources are unavailable under `auto` or `false`) |
| `1` | Unexpected internal or plugin runtime error (`ax.ExitInternal`), every live actual-cost call failing with no usable stored day, or Pulumi Cloud unreadable while `cost.history.pulumi_cloud.enabled` is `true` |
| `2` | Validation error (`ax.ExitValidation` via `toValidationError`): malformed `--from`/`--to`, `--to` not after `--from`, a window over 366 days, unsupported `--direction` or `--output`, `--correlation-window <= 0`, `> 720h`, or with a fraction of a second, `--min-delta` negative or not finite, `--urn` over 1024 bytes, invalid `--filter`, or `cost.history.pulumi_cloud.enabled: true` with a backend that is not Pulumi Cloud |

## Human Output (`--output table` / `--format human`)

Rendered by `viewmodel.RenderBlameTable`. Monthly deltas use `dailyDelta * (730 / 24)`:

```text
+$43.10/day (+$1,310.96/mo) inflection on 2026-12-26
  ├─ Direct (68.0%): Pulumi Update #48 (commit a91f3c2, PR #312, 2026-12-25 21:14Z)
  │    aws:rds/instance:Instance::analytics-db  sku: db.t4g.large → db.r6g.2xlarge  (+$29.30/day, +$891.21/mo)
  │    └─ infra/database.ts:47
  └─ Indirect candidate (32.0%): Pulumi Update #48 (commit a91f3c2, PR #312, 2026-12-25 21:14Z)
       aws:ec2/natGateway:NatGateway::nat-main  (+$13.80/day, +$419.75/mo)
       ├─ 4 created aws:ecs/service:Service resources linked via worker-svc → priv-subnet ← priv-rta → priv-rt ← priv-route → nat-main
       └─ infra/workers.ts:112 (shared by 4 resources)
```

Changed inputs, an unattributed cause, and candidate updates print as:

```text
+$12.00/day (+$365.00/mo) inflection on 2026-12-25
  ├─ Direct (75.0%): Pulumi Update #47 (2026-12-24 18:02Z)
  │    aws:ecs/service:Service::api  changed inputs: desiredCount  (+$9.00/day, +$273.75/mo)
  │    └─ infra/api.ts:31
  └─ Unattributed (25.0%): updates in the window could not be verified
       aws:s3/bucket:Bucket::logs  (+$3.00/day, +$91.25/mo)
       └─ Candidate: Pulumi Update #46 (2026-12-24 09:15Z, failed)
```

The other unattributed reasons read `no deployment in the correlation window explains this change` and
`deployment history is unavailable`. A failed candidate reads `Pulumi Update #46 (2026-12-24 09:15Z, failed)`. When history is unavailable, a `Note:` names `finfocus cost history collect` and
`cost.history.pulumi_cloud.enabled`.

A self-managed Pulumi backend (local files, S3, GCS, Azure Blob) records version `0` for every update. Such an update reads `Pulumi update (2026-12-24 18:02Z)`, without a number, and its JSON `version` is `0`; the start time and kind tell two of them apart. It has no versioned export, so it's never compared, and a `Note:` says so when one lies near a shift.

When a cause's `provenance` is `"estimated"`, `[estimated]` follows its delta summary. When no inflections match:

```text
No spend inflections detected in 2026-12-20..2026-12-26 (14 resources considered).
```

When `--min-delta` alone kept shifts out of the report, with or without other inflections, one note counts them:

```text
Note: 2 shifts below the minimum daily change are not listed. To list every shift, run finfocus cost blame with --min-delta 0.
```

One shift reads `1 shift below the minimum daily change is not listed.`

Any `availability.notes` print once as trailing `Note:` lines on human output and stay structured under `availability.notes` in JSON.

## JSON Output (`--output json` / `--format json` / MCP `finfocus-cost-blame`)

```json
{
  "stack": "org/demo/prod",
  "window": {
    "start": "2026-12-20T00:00:00Z",
    "end": "2026-12-26T23:59:59Z"
  },
  "direction": "increase",
  "correlationWindowSeconds": 172800,
  "minDelta": 1,
  "considered": 14,
  "currency": "USD",
  "availability": {
    "dailySource": "stored",
    "deploymentHistory": "pulumi_cloud",
    "dependencyGraph": true,
    "settledThrough": "2026-12-26"
  },
  "inflections": [
    {
      "date": "2026-12-26",
      "dailyDelta": 43.1,
      "monthlyDelta": 1310.96,
      "currency": "USD",
      "display": {
        "dailyDelta": "+$43.10/day",
        "monthlyDelta": "+$1,310.96/mo",
        "headline": "+$43.10/day (+$1,310.96/mo) inflection on 2026-12-26"
      },
      "causes": [
        {
          "urn": "urn:pulumi:prod::demo::aws:rds/instance:Instance::analytics-db",
          "resourceType": "aws:rds/instance:Instance",
          "classification": "direct",
          "provenance": "billed",
          "baselineDaily": 9.8,
          "observedDaily": 39.1,
          "dailyDelta": 29.3,
          "monthlyDelta": 891.21,
          "percentChange": 298.98,
          "sharePercent": 67.98,
          "operation": "update",
          "primaryUpdate": {
            "version": 48,
            "timestamp": "2026-12-25T21:14:00Z",
            "kind": "update",
            "commit": "a91f3c2",
            "pullRequest": "312",
            "result": "succeeded",
            "source": "pulumi_cloud",
            "display": "Pulumi Update #48 (commit a91f3c2, PR #312, 2026-12-25 21:14Z)"
          },
          "transitions": [
            {
              "field": "sku",
              "before": "db.t4g.large",
              "after": "db.r6g.2xlarge",
              "display": "sku: db.t4g.large → db.r6g.2xlarge"
            }
          ],
          "location": {
            "file": "infra/database.ts",
            "line": 47,
            "column": 18,
            "display": "infra/database.ts:47"
          },
          "display": {
            "baselineDaily": "$9.80/day",
            "observedDaily": "$39.10/day",
            "dailyDelta": "+$29.30/day",
            "monthlyDelta": "+$891.21/mo",
            "percentChange": "+299.0%",
            "share": "68.0%",
            "classification": "Direct",
            "provenance": "billed",
            "update": "Pulumi Update #48 (commit a91f3c2, PR #312, 2026-12-25 21:14Z)",
            "change": "sku: db.t4g.large → db.r6g.2xlarge",
            "location": "infra/database.ts:47"
          }
        },
        {
          "urn": "urn:pulumi:prod::demo::aws:ec2/natGateway:NatGateway::nat-main",
          "resourceType": "aws:ec2/natGateway:NatGateway",
          "classification": "indirect",
          "provenance": "billed",
          "baselineDaily": 4.2,
          "observedDaily": 18,
          "dailyDelta": 13.8,
          "monthlyDelta": 419.75,
          "percentChange": 328.57,
          "sharePercent": 32.02,
          "indirectDrivers": [
            {
              "urn": "urn:pulumi:prod::demo::aws:ecs/service:Service::worker-svc",
              "resourceType": "aws:ecs/service:Service",
              "operation": "create",
              "update": {
                "version": 48,
                "timestamp": "2026-12-25T21:14:00Z",
                "kind": "update",
                "commit": "a91f3c2",
                "pullRequest": "312",
                "result": "succeeded",
                "source": "pulumi_cloud",
                "display": "Pulumi Update #48 (commit a91f3c2, PR #312, 2026-12-25 21:14Z)"
              },
              "hops": 5,
              "connectorUrns": [
                "urn:pulumi:prod::demo::aws:ec2/routeTableAssociation:RouteTableAssociation::priv-rta",
                "urn:pulumi:prod::demo::aws:ec2/route:Route::priv-route"
              ],
              "path": [
                "urn:pulumi:prod::demo::aws:ecs/service:Service::worker-svc",
                "urn:pulumi:prod::demo::aws:ec2/subnet:Subnet::priv-subnet",
                "urn:pulumi:prod::demo::aws:ec2/routeTableAssociation:RouteTableAssociation::priv-rta",
                "urn:pulumi:prod::demo::aws:ec2/routeTable:RouteTable::priv-rt",
                "urn:pulumi:prod::demo::aws:ec2/route:Route::priv-route",
                "urn:pulumi:prod::demo::aws:ec2/natGateway:NatGateway::nat-main"
              ],
              "pathDisplay": "worker-svc → priv-subnet ← priv-rta → priv-rt ← priv-route → nat-main",
              "display": { "operation": "created" }
            }
          ],
          "display": {
            "baselineDaily": "$4.20/day",
            "observedDaily": "$18.00/day",
            "dailyDelta": "+$13.80/day",
            "monthlyDelta": "+$419.75/mo",
            "percentChange": "+328.6%",
            "share": "32.0%",
            "classification": "Indirect candidate",
            "provenance": "billed",
            "drivers": [
              "4 created aws:ecs/service:Service resources linked via worker-svc → priv-subnet ← priv-rta → priv-rt ← priv-route → nat-main"
            ]
          }
        }
      ]
    }
  ],
  "display": {
    "window": "2026-12-20 – 2026-12-26",
    "summary": "1 spend inflection across 14 resources",
    "status": "1 spend inflection across 14 resources (settled through 2026-12-26)"
  }
}
```

An input that is a secret, or holds one, is never named in `changedInputs`. Pulumi encrypts secrets again on every update, so a different ciphertext alone is not a change. A different readable secret value, a value that became secret or stopped being one, a plain input with a credential name, or another value beside a secret in the same input is an undisclosed change, and its update stays an unverified candidate.

A `projectedMonthly` transition can appear without any other change: the exports show the same resource before and after, and only the collected checkpoints price it differently. The exports overrule every other change that only the checkpoints show.

The sample shows one of the four drivers and leaves out its `location`. An unattributed cause looks like this:

```json
{
  "urn": "urn:pulumi:prod::demo::aws:s3/bucket:Bucket::logs",
  "resourceType": "aws:s3/bucket:Bucket",
  "classification": "unattributed",
  "provenance": "",
  "baselineDaily": 2,
  "observedDaily": 5,
  "dailyDelta": 3,
  "monthlyDelta": 91.25,
  "percentChange": 150,
  "sharePercent": 25,
  "candidateUpdates": [
    {
      "version": 46,
      "timestamp": "2026-12-24T09:15:00Z",
      "kind": "update",
      "result": "failed",
      "source": "local_snapshots",
      "display": "Pulumi Update #46 (2026-12-24 09:15Z, failed)"
    }
  ],
  "unattributedReason": "unverified_update_in_window",
  "display": {
    "baselineDaily": "$2.00/day",
    "observedDaily": "$5.00/day",
    "dailyDelta": "+$3.00/day",
    "monthlyDelta": "+$91.25/mo",
    "percentChange": "+150.0%",
    "share": "25.0%",
    "classification": "Unattributed",
    "provenance": "unknown",
    "unattributedReason": "updates in the window could not be verified"
  }
}
```

NDJSON (`--output ndjson`) emits one JSON line per `SpendInflection` object (and zero lines when `inflections` is empty). `availability.notes` print on stderr.
