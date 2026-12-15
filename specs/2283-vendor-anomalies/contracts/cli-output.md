# Contract: `finfocus cost anomalies` output

The command, flags, and MCP tool name (`finfocus-cost-anomalies`) are
unchanged. Without vendor anomalies, every format is byte-for-byte what it
was on `origin/main` (FR-009).

## JSON

```json
{
  "considered": 8,
  "anomalies": [
    {
      "resource": "urn:pulumi:dev::demo::aws:rds/instance:Instance::db",
      "type": "aws:rds/instance:Instance",
      "period": {"start": "2026-12-01T00:00:00Z", "end": "2026-12-14T12:00:00Z"},
      "baseline": 40,
      "observed": 120,
      "deviation": 80,
      "percentDrift": 200,
      "severity": "warning",
      "method": "vendor",
      "currency": "USD",
      "source": "flexera",
      "vendor": {
        "recommendationId": "anom-1",
        "resourceId": "db-instance-1",
        "detectedAt": "2026-12-10T08:00:00Z",
        "detectionMethod": "ai_model",
        "anomalyType": "cost spike",
        "metric": "BilledCost",
        "deviation": 4.2,
        "deviationUnit": "stddev",
        "ongoing": true
      }
    }
  ],
  "outsideStack": [
    {
      "resource": "",
      "type": "",
      "period": {"start": "2026-12-05T00:00:00Z", "end": "2026-12-07T00:00:00Z"},
      "baseline": 900,
      "observed": 1500,
      "deviation": 600,
      "percentDrift": 66.66666666666667,
      "severity": "warning",
      "method": "vendor",
      "currency": "USD",
      "source": "flexera",
      "scope": "outside-stack",
      "vendor": {
        "recommendationId": "anom-2",
        "dimensions": {"account": "123456789012", "service": "Amazon EC2"}
      }
    }
  ],
  "vendor": {"skippedNoDetail": 1}
}
```

- A `robust-median` or `drift` row that won over vendor anomalies carries
  them in `alsoFlagged`, each a full vendor row.
- `vendor.unavailable` is true when the recommendation fetch failed or a
  plugin's recommendation call failed; `vendor.skippedNoDetail` and
  `vendor.skippedMissingCost` count `ANOMALY` recommendations that were not
  listed.

## NDJSON

One object per line, as today: every `anomalies` item, then every
`outsideStack` item (each carries `"scope": "outside-stack"`). Report-level
counts are not in NDJSON; `unavailable` is also on stderr.

## Table

Unchanged columns unless a listed row is a vendor row or has `alsoFlagged`.
Then `METHOD` and `PERIOD` columns follow `TYPE`. `METHOD` is `drift`,
`robust-median`, or `vendor (<source>)`, with the suffix `+vendor` (after a
space) for a row that has `alsoFlagged`. `PERIOD` is `start..end` dates and
ends in `ongoing` for an ongoing vendor window. A vendor row whose expected
cost is 0 shows `n/a` for drift.

After the count line, when present:

```text
Vendor anomalies outside this stack:
SCOPE                               SOURCE   PERIOD                  BASELINE  OBSERVED  DEVIATION  DRIFT %  CURRENCY
account=123456789012 service=...    flexera  2026-12-05..2026-12-07  900.00    1500.00   +600.00    +66.7%   USD
```

`SCOPE` is the plugin's resource id, or the sorted `key=value` dimensions.
`PERIOD` ends in `ongoing` for an ongoing window. Then one line each, when
set:

- `Vendor anomalies unavailable: a plugin's recommendations call failed.`
- `Skipped N vendor anomalies without anomaly detail.`
- `Skipped N vendor anomalies without both expected and observed cost.`

## stderr

One warning when vendor anomalies are unavailable. The exit code is
unchanged.

## `cost recommendations`

`action_detail.anomaly` (snake_case members, see data-model.md) on an
anomaly recommendation, in JSON and NDJSON. The table is unchanged.
