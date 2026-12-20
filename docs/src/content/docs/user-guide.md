---
title: FinFocus User Guide
---
Complete guide to using FinFocus Core for cloud infrastructure cost analysis.

## Table of Contents

- [Overview](#overview)
- [Basic Workflow](#basic-workflow)
- [Projected Cost Analysis](#projected-cost-analysis)
- [Actual Cost Analysis](#actual-cost-analysis)
- [Advanced Features](#advanced-features)
- [Output Formats](#output-formats)
- [Configuration](#configuration)
- [Running as Pulumi Plugin](#running-as-pulumi-plugin)
- [Best Practices](#best-practices)
- [Examples](#examples)

## Overview

FinFocus Core analyzes your Pulumi infrastructure definitions to provide:

- **Projected Costs**: Estimates based on resource specifications
- **Actual Costs**: Historical spending data from cloud providers
- **Cost Analytics**: Detailed breakdowns and trend analysis

The tool works by parsing Pulumi plan JSON output and querying cost data through plugins or local pricing specifications.

## Basic Workflow

### 1. Generate Pulumi Plan

First, export your infrastructure plan to JSON format:

```bash
cd your-pulumi-project

# For new resources (preview)
pulumi preview --json > plan.json

# For existing resources (current state)
pulumi stack export > current-state.json
```

### 2. Analyze Costs

Use the generated JSON file with FinFocus commands:

```bash
# Quick projected cost estimate
finfocus cost projected --pulumi-json plan.json

# Historical cost analysis
finfocus cost actual --pulumi-json plan.json --from 2025-01-01
```

## Projected Cost Analysis

Projected costs estimate monthly spending based on resource specifications and pricing data.

### Basic Usage

```bash
# Default table output
finfocus cost projected --pulumi-json plan.json

# Specify output format
finfocus cost projected --pulumi-json plan.json --output json
```

### Resource Filtering

Filter resources to focus on specific components:

```bash
# Filter by resource type
finfocus cost projected --pulumi-json plan.json --filter "type=aws:ec2/instance"

# Filter by multiple criteria (comma-separated)
finfocus cost projected --pulumi-json plan.json --filter "type=aws:ec2/instance,aws:rds/instance"
```

### Using Custom Specs

Override default pricing with custom specifications:

```bash
# Use custom spec directory
finfocus cost projected --pulumi-json plan.json --spec-dir ./custom-pricing

# Use specific plugin only
finfocus cost projected --pulumi-json plan.json --adapter aws-pricing-plugin

# Price from plugin GetPricingSpec before local YAML (off unless set)
finfocus cost projected --pulumi-json plan.json --pricing-spec-fallback
```

`cost.pricing_spec_fallback` in the config file is the same switch. The CLI
flag wins when it's present. A hit says `Calculated from plugin pricing spec`
in Notes. Local YAML still runs when the plugin spec is missing.

Show how a price was derived without changing it:

```bash
finfocus cost projected --pulumi-json plan.json --explain
```

`--explain` calls `GetPricingSpec` after the cost is calculated. The table
lists billing mode, unit, rate, source, assumptions, and tiers. A plugin
that doesn't implement the RPC leaves the cost row as it was. JSON and
NDJSON include `pricing_spec` only when the flag is set.

### Cost diff

`cost projected` prices the plan as a before/after diff. A create, and any
resource with no operation, has a `$0` before. A delete has a `$0` after.
An unchanged resource is priced once. `replace` follows the update rule.
The after total is the projected bill, and `summary.totalMonthly` in JSON
is that after total. JSON also includes `finfocus.diff` (`totalBefore`,
`totalAfter`, `totalDelta`) and per-resource `operation`, `beforeMonthly`,
and `deltaMonthly`. When no plugin prices the old side of an update or delete,
FinFocus counts it as `$0`. The table then marks the `Change` total as not exact,
and the JSON resource includes `beforeError` with the reason. When a plugin
reports sustainability metrics for a resource's before side, the resource also includes `beforeSustainability`,
keyed and unit-tagged like `sustainability`. On an unchanged (`same`) row it
equals `sustainability`. The field is absent when there is no before-side
data, such as for a create, and absent means no data, not zero. FinFocus
doesn't sum or convert these metrics. NDJSON writes one diff entry per line.

### Sample Output

```text
COST DIFF
Before     14.30 USD
After      25.50 USD
Change     +11.20 USD
Resources  3 (1 create, 1 update, 0 delete, 1 unchanged)

OP  RESOURCE                       BEFORE  AFTER  CHANGE  CURRENCY
+   aws:ec2/instance:Instance/web  0.00    7.50   +7.50   USD
~   aws:rds/instance:Instance/db   12.00   15.70  +3.70   USD
=   aws:s3/bucket:Bucket/assets    2.30    2.30   +0.00   USD
```

## Actual Cost Analysis

Actual costs retrieve historical spending data from cloud provider APIs through plugins.

### Basic Usage

```bash
# Last 7 days (to defaults to now)
finfocus cost actual --pulumi-json plan.json --from 2025-01-07

# All of January (--to is exclusive)
finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --to 2025-02-01

# Use specific plugin
finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --adapter opencost

# Posted bill only. The default, and --basis list, keep the calculated total.
finfocus cost actual --pulumi-state state.json --from 2026-12-04 --basis billed
```

See [date boundaries](cost-calculations.md#date-boundaries) for how FinFocus
reads `--from` and `--to`.

`--to` still defaults to now. A bill takes up to 48 hours to post, so for a
plugin that marks daily costs as billed, FinFocus keeps the days before the last
UTC midnight at least 48 hours before now. It adds the same hourly rate for the
hours after it. `hourly` and `monthly` come from the posted part. Each affected
row's `notes` names the billed-through date. Table output prints one warning
after the table. JSON, NDJSON, and MCP print that warning on stderr.

Any other cost is the plugin's own total for the whole window. Its `notes` say
whether the plugin estimated it, or didn't mark it as a bill or an estimate.
Only a cost the plugin marks as billed is called billed.

A billed resource with no settled time, such as one created in the last two
days, keeps its list-price estimate.

`--basis billed` returns only the cost a plugin marks as billed, and no
estimates. A warning counts the resources it leaves out. Leaving the
flag off, or passing `list`, keeps the calculated total.
`cost.projected.basis` doesn't change this command. The Cost page in FinFocus Web offers the same choice.

`dailyCosts` is present only when the plugin sent one cost per day. Days after
`billedThrough` are marked in `dailyCostEstimated`. When the plugin sent one
total for the whole window, `dailyCosts` is omitted and `dayRate` is the posted
hourly rate over 24 hours. `--group-by daily` and `--group-by monthly` use that
same series, or one period labeled with its whole range when the plugin sent
none.

### Date Format Support

FinFocus supports multiple date formats:

```bash
# Simple date format (YYYY-MM-DD)
--from 2025-01-01 --to 2025-01-31

# RFC3339 timestamps
--from 2025-01-01T00:00:00Z --to 2025-01-31T23:59:59Z

# Partial timestamps (time defaults to start/end of day)
--from 2025-01-01T14:30:00Z
```

### Cost Aggregation and Grouping

Group costs by different dimensions:

```bash
# Group by resource
finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --group-by resource

# Group by resource type
finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --group-by type

# Group by cloud provider
finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --group-by provider

# Group by date (time series)
finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --group-by date
```

### Tag-Based Filtering

Filter costs by resource tags. The selector reads the resource's `tags` or
`labels`, in the map form or the aws-native key and value list form, and the
key and the value must match exactly. A tag whose value is a Pulumi secret
never matches.

```bash
# Filter by specific tag value
finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --group-by "tag:Environment=prod"

# Filter by team
finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --group-by "tag:Team=backend"
```

### Sample Output

```json
{
  "summary": {
    "totalMonthly": 156.78,
    "currency": "USD",
    "byProvider": {
      "aws": 156.78
    },
    "byService": {
      "ec2": 89.45,
      "s3": 23.12,
      "rds": 44.21
    },
    "byAdapter": {
      "aws-ce": 156.78
    }
  },
  "resources": [
    {
      "resourceType": "aws:ec2/instance:Instance",
      "resourceId": "web-server",
      "adapter": "aws-ce",
      "currency": "USD",
      "totalCost": 3.2622,
      "billedCost": 2.7456,
      "calculatedCost": 0.5166,
      "billedThrough": "2026-12-14",
      "hourly": 0.0104,
      "monthly": 7.592,
      "dayRate": 0.2496,
      "costPeriod": "13 days 1 hour",
      "startDate": "2026-12-04T00:00:00Z",
      "endDate": "2026-12-17T01:40:00Z"
    }
  ]
}
```

## Advanced Features

### Multiple Time Ranges

Compare costs across different periods:

```bash
# Q4 2024 vs Q1 2025
finfocus cost actual --pulumi-json plan.json --from 2024-10-01 --to 2024-12-31 > q4-2024.json
finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --to 2025-03-31 > q1-2025.json
```

### Complex Filtering

Combine multiple filter types:

```bash
# EC2 instances in production environment
finfocus cost projected --pulumi-json plan.json --filter "type=aws:ec2/instance" | \
  jq '.resources[] | select(.notes | contains("prod"))'

# Resources with specific tags and types
finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --group-by "tag:Environment=prod" | \
  jq '.resources[] | select(.resourceType | contains("ec2"))'
```

### Batch Processing

Process multiple Pulumi projects:

```bash
#!/bin/bash
for project in project-a project-b project-c; do
  echo "Analyzing $project..."
  pulumi -C $project preview --json > $project-plan.json
  finfocus cost projected --pulumi-json $project-plan.json --output json > $project-costs.json
done
```

## Output Formats

### Table Format (Default)

Human-readable output with aligned columns:

```bash
finfocus cost projected --pulumi-json plan.json --output table
```

Best for: Interactive use, quick overviews

### JSON Format

Structured data for programmatic use:

```bash
finfocus cost projected --pulumi-json plan.json --output json
```

Best for: API integration, detailed analysis, reporting

### NDJSON Format

Newline-delimited JSON for streaming:

```bash
finfocus cost projected --pulumi-json plan.json --output ndjson
```

Best for: Pipeline processing, log analysis, time series data

## Configuration

### Directory Structure

FinFocus uses the following directory structure:

```text
~/.finfocus/
├── plugins/                     # Plugin binaries
│   ├── opencost/
│   │   └── v0.1.2/
│   │       └── finfocus-plugin-opencost
│   └── aws-plugin/
│       └── 0.1.0/
│           └── finfocus-aws
└── specs/                       # Local pricing specs
    ├── aws-ec2-t3-micro.yaml
    ├── aws-s3-standard.yaml
    └── azure-vm-b2s.yaml
```

### Local Pricing Specs

Create YAML files for custom pricing:

```yaml
# ~/.finfocus/specs/aws-ec2-t3-micro.yaml
provider: aws
service: ec2
sku: t3.micro
currency: USD
pricing:
  instanceType: t3.micro
  onDemandHourly: 0.0104
  monthlyEstimate: 7.59
  vcpu: 2
  memory: 1
metadata:
  region: us-west-2
  operatingSystem: linux
  tenancy: shared
```

### Plugin Configuration

Plugins may require additional configuration. For example, the `opencost`
plugin reads Kubernetes allocation cost from an OpenCost endpoint:

```bash
finfocus plugin install opencost

# Set plugin-specific environment variables
export KUBECOST_BASE_URL="https://opencost.example.com"
export OPENCOST_CURRENCY="USD"

# Run with plugin configuration
finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --adapter opencost
```

For a Kubecost endpoint, also set `OPENCOST_PROFILE=kubecost` and
`KUBECOST_API_TOKEN`. See [OpenCost Plugin](plugins/opencost.md) for the other
settings.

## Running as Pulumi Plugin

FinFocus can be installed as a Pulumi Tool Plugin, integrating directly into the Pulumi CLI workflow.

### Overview

When running as a Pulumi tool plugin, FinFocus:

- Automatically detects plugin mode via binary name or environment variable
- Adjusts help text and usage examples to show `pulumi plugin run tool cost` syntax
- Respects `$PULUMI_HOME` for configuration storage

### Installation as Plugin

Install FinFocus as a Pulumi tool plugin:

```bash
# Build the plugin binary with the correct name
go build -o pulumi-tool-cost ./cmd/finfocus

# Install into Pulumi plugins directory
mkdir -p ~/.pulumi/plugins/tool-cost-v0.1.0/
cp pulumi-tool-cost ~/.pulumi/plugins/tool-cost-v0.1.0/

# Verify installation
pulumi plugin ls
```

### Plugin Mode Detection

FinFocus detects plugin mode via two mechanisms:

1. **Binary Name**: If the executable name matches `pulumi-tool-cost` (case-insensitive)
2. **Environment Variable**: If `FINFOCUS_PLUGIN_MODE=true` or `FINFOCUS_PLUGIN_MODE=1`

### Using the Plugin

Run FinFocus commands through the Pulumi CLI:

```bash
# Show help
pulumi plugin run tool cost -- --help

# Calculate projected costs
pulumi plugin run tool cost -- cost projected --pulumi-json plan.json

# Get actual costs
pulumi plugin run tool cost -- cost actual --pulumi-json plan.json --from 2025-01-01

# List installed plugins
pulumi plugin run tool cost -- plugin list

# Configure settings
pulumi plugin run tool cost -- config set output.default_format json
```

### Configuration Location

When running as a Pulumi plugin, configuration is stored under `$PULUMI_HOME`:

```text
$PULUMI_HOME/finfocus/
├── config.hujson         # Main configuration
├── plugins/              # Cost plugins
└── logs/                 # Log files
```

If `PULUMI_HOME` isn't set, FinFocus falls back to `~/.finfocus/`.

### Environment Variables

| Variable               | Description                                           |
| ---------------------- | ----------------------------------------------------- |
| `FINFOCUS_PLUGIN_MODE` | Force plugin mode (`true` or `1`)                     |
| `PULUMI_HOME`          | Pulumi configuration directory (plugin respects this) |
| `FINFOCUS_LOG_LEVEL`   | Logging verbosity (debug, info, warn, error)          |

### Exit Codes

FinFocus follows standard exit code conventions:

- `0`: Success
- `1`: General error (configuration, API, logic errors)

## Best Practices

### Cost Analysis Workflow

1. **Start with Projected Costs**: Estimate costs before deployment
2. **Monitor Actual Costs**: Track spending after deployment
3. **Compare and Optimize**: Identify discrepancies and optimization opportunities
4. **Regular Reviews**: Set up periodic cost analysis

### Resource Tagging Strategy

Implement consistent tagging for better cost attribution:

```typescript
// Pulumi TypeScript example
const webServer = new aws.ec2.Instance('web-server', {
  // ... other properties
  tags: {
    Environment: 'production',
    Team: 'backend',
    Project: 'web-app',
    CostCenter: 'engineering',
  },
});
```

### Automation

Integrate FinFocus into your CI/CD pipeline:

```yaml
# GitHub Actions example
- name: Cost Analysis
  run: |
    pulumi preview --json > plan.json
    finfocus cost projected --pulumi-json plan.json --output json > projected-costs.json

    # Set cost threshold
    if [ $(jq '.summary.totalMonthly' projected-costs.json) -gt 1000 ]; then
      echo "Cost threshold exceeded!"
      exit 1
    fi
```

### Performance Tips

- Use `--adapter` to restrict to specific plugins for faster queries
- Filter resources early with `--filter` to reduce processing time
- Use NDJSON output for large datasets
- Cache plugin responses when possible

## Examples

### Cost Optimization Analysis

Compare different instance types:

```bash
# Current plan with t3.micro
finfocus cost projected --pulumi-json current-plan.json > current-costs.txt

# Modified plan with t3.small
sed 's/t3.micro/t3.small/g' current-plan.json > optimized-plan.json
finfocus cost projected --pulumi-json optimized-plan.json > optimized-costs.txt

# Compare results
diff current-costs.txt optimized-costs.txt
```

### Multi-Environment Cost Tracking

Track costs across environments:

```bash
#!/bin/bash
for env in dev staging prod; do
  echo "=== $env Environment ==="
  finfocus cost actual \
    --pulumi-json plans/$env-plan.json \
    --from 2025-01-01 \
    --group-by "tag:Environment=$env" \
    --output json > costs/$env-costs.json
done
```

### Cost Attribution Report

Generate detailed cost attribution:

```bash
# By team
finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --group-by "tag:Team=backend" --output json | \
  jq '.summary.byService'

# By project
finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --group-by "tag:Project=web-app" --output json | \
  jq '.resources[] | {type: .resourceType, cost: .totalCost}'
```

### Time Series Analysis

Track cost trends over time:

```bash
# Generate daily cost data
finfocus cost actual \
  --pulumi-json plan.json \
  --from 2025-01-01 \
  --to 2025-01-31 \
  --group-by date \
  --output ndjson | \
  jq -r '[.startDate, .totalCost] | @csv' > daily-costs.csv
```

## Next Steps

- [Installation Guide](installation.md) - Detailed setup instructions
- [Cost Calculations](cost-calculations.md) - Deep dive into cost methodologies
- [Plugin System](plugin-system.md) - Plugin development and management
- [Troubleshooting](troubleshooting.md) - Common issues and solutions

For more examples, see the [examples](https://github.com/rshade/finfocus/tree/main/examples) directory in the repository.
