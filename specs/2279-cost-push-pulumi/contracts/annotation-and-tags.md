# Contract: Pulumi Cloud Stack Tags & `finfocus-cost` Annotation

## 1. Stack Tags

Each tag is written individually (`POST /tags` or `PATCH /tags/{tagName}`), never via bulk `UpdateStackTags`, so non-finfocus tags are untouched (FR-010).

| Tag Name | Value Format | Example | When Total Is `n/a` |
| --- | --- | --- | --- |
| `finfocus:projected` | `<amount:.2f> <CUR>` | `173.61 USD` | `DELETE /tags/finfocus:projected` (404 treated as `already_absent`) |
| `finfocus:mtd` | `<amount:.2f> <CUR> as of <YYYY-MM-DD>` (UTC) | `1.65 USD as of 2026-12-01` | `DELETE /tags/finfocus:mtd` (404 treated as `already_absent`) |
| `finfocus:unpriced` | `<int>` (`ProjectedCoverage.Unpriced`) | `35` | Always written (`0` if all expected resources priced or stack has no cloud resources) |
| `finfocus:basis` | `list`, `billed`, or `mixed`: what `finfocus:projected` holds (spec 2282) | `mixed` | `DELETE /tags/finfocus:basis` with `finfocus:projected` (404 treated as `already_absent`) |

Notes:

- Money values round half-away-from-zero / standard 2-decimal precision (`fmt.Sprintf("%.2f %s", roundCents(v), currency)`).
- Date in `finfocus:mtd` comes from `Period.End.UTC().Format("2006-01-02")`.
- On a destroyed stack with no cloud resources (`ProjectedCoverage == {0, 0}` and `ActualCoverage == {0, 0}`), totals are `0.00 USD` (not `n/a`) and `finfocus:unpriced` is `0`.

## 2. Stack Annotation

- **Endpoint**: `PATCH /api/stacks/{org}/{project}/{stack}/annotations/finfocus-cost?source=finfocus&version=1`
- **Kind**: `finfocus-cost`
- **Source**: `finfocus`
- **Version parameter**: `1`

### Document Schema

When a total is unavailable (`n/a`), its `totals.projected` or `totals.mtd`
value serializes as JSON `null`.

```json
{
  "schemaVersion": 1,
  "generatedAt": "2026-12-01T18:30:00Z",
  "finfocusVersion": "0.5.11",
  "stackUpdateVersion": 42,
  "usageProfile": "default",
  "projectedBasis": "billed",
  "effectiveBasis": "mixed",
  "hoursPerMonth": 730,
  "currency": "USD",
  "mtdPeriod": {
    "start": "2026-12-01T00:00:00Z",
    "end": "2026-12-01T18:30:00Z"
  },
  "totals": {
    "projected": 173.61,
    "mtd": 1.65
  },
  "coverage": {
    "projected": {"priced": 19, "unpriced": 35},
    "mtd": {"priced": 18, "unpriced": 36}
  },
  "resources": [
    {
      "urn": "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
      "type": "aws:ec2/instance:Instance",
      "status": "active",
      "projected": 73.0,
      "mtd": 1.65
    },
    {
      "urn": "urn:pulumi:dev::app::aws:ec2/eip:Eip::nat-ip",
      "type": "aws:ec2/eip:Eip",
      "status": "active",
      "projected": "no_cost_data:error",
      "mtd": "no_cost_data:error"
    },
    {
      "urn": "urn:pulumi:dev::app::pulumi:pulumi:Stack::app-dev",
      "type": "pulumi:pulumi:Stack",
      "status": "active",
      "projected": "no_cost_data",
      "mtd": "no_cost_data"
    }
  ]
}
```

### FR-013 Prohibited Fields Checklist

The annotation document MUST NOT include:

- Error messages (`OverviewRowError.Message`) or error types
- Cloud provider resource IDs (`ResourceID`)
- Resource properties (`Properties`, `ProjectedProperties`) or property diffs (`PropertyDiffs`)
- Recommendations, warnings, or notes
- Source code file/line locations (`Location`)
- Pulumi tokens, backend URLs, or environment credentials
