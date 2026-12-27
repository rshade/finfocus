---
title: Cost Calculations Guide
description: 'How FinFocus calculates projected costs from resource specifications and pricing data, and actual costs from cloud billing APIs, with their limits.'
---
Deep dive into how FinFocus Core calculates projected and actual infrastructure costs.

## Table of Contents

- [Overview](#overview)
- [Projected Cost Calculations](#projected-cost-calculations)
- [Actual Cost Calculations](#actual-cost-calculations)
- [Cost Methodologies](#cost-methodologies)
- [Data Sources](#data-sources)
- [Aggregation and Grouping](#aggregation-and-grouping)
- [Accuracy and Limitations](#accuracy-and-limitations)
- [Best Practices](#best-practices)

## Overview

FinFocus Core provides two types of cost analysis:

- **Projected Costs**: Estimates based on resource specifications and pricing data
- **Actual Costs**: Historical spending retrieved from cloud provider APIs

Understanding how these calculations work helps you interpret results and optimize your infrastructure costs.

## Projected Cost Calculations

Projected costs estimate monthly spending based on resource configurations and pricing specifications.

### Calculation Flow

```mermaid
graph TD
    A[Pulumi Plan JSON] --> B[Resource Extraction]
    B --> C[Resource Classification]
    C --> D{Plugin Available?}
    D -->|Yes| E[Plugin GetProjectedCost]
    D -->|No| F[Local Spec Lookup]
    E -->|price| G[Cost Calculation]
    E -->|miss and fallback enabled| P[Plugin GetPricingSpec]
    P -->|price| G
    P -->|miss| F
    F --> G
    G --> H[Monthly Projection]
    H --> I[Result Aggregation]
```

### Usage profile

`cost projected`, `cost recommendations`, `cost forecast`, `cost estimate`,
and a cluster run-rate can pass a workload hint to plugins. Set it with
`--profile` (`dev`, `prod`, `burst`, or `default`), with `FINFOCUS_PROFILE`,
or with `cost.profile` in config. The flag wins, then the environment
variable, then the config field. FinFocus sends the hint and shows the price
the plugin returns. It doesn't invent a development discount. Measured
commands (`cost actual`, `cost history collect`, and a historical cluster
window) don't send the hint. Projected JSON names it as `finfocus.profile`.

### Projected basis

A projected amount comes from list price unless you choose the billed basis
with `--basis billed` or `cost.projected.basis`. `cost projected`,
`cost forecast`, `overview`, `cost push`, and `finfocus --web` accept it.
The billed basis reads one bill per qualifying resource, so it stays off by
default.

With the billed basis, a resource takes its billed rate when all of these
hold:

- It already exists and the plan leaves it unchanged, or the update keeps
  the same cloud identifier and the same list price on both sides. A
  deleted resource's before side also qualifies.
- A plugin marks at least 2 complete days as billed. The window starts 13 days
  before today and ends at the last UTC midnight at least 48 hours before now,
  which is 11 whole days. A bucket that isn't marked as billed makes its whole
  day incomplete. The day a resource was created in doesn't count unless it was
  created at midnight UTC, because that day is partial.
- Those days share one currency.

The rate is the mean of those days, scaled to a 730-hour month. A new
resource, a replacement, and an update whose list price changes keep list
price, because the bill can't say whether a discount applies to the new
configuration. A replacement keeps list price even when the new resource has
the same cloud identifier. A resource that no plugin can list-price still takes its billed
rate.

In JSON, each projected row includes `basis` (`list` or `billed`), and a
billed row adds `billedWindow` and any `commitments` the bill reported. A
row whose before side took a different basis than its after side, such as a
deleted resource, adds `beforeBasis`, `beforeBilledWindow`, and
`beforeCommitments` for the before side. `cost projected` names a mixed
before total in `beforeBasisNote`, apart from the after total's `basisNote`.
Table and terminal output tag a billed amount `billed`, print its commitment
note under the row, and the detail view shows its window. When a total adds both bases, its note says so.
When a billed rate depends on a commitment, the row says the rate may
change when the commitment ends, and it warns when the plugin reports an
end date within 90 days.

A failed bill lookup keeps list price, lists the failure under billed rate
notes (`basisErrors` in JSON), and doesn't change the exit code. The
Overview totals count those resources, and `cost forecast` lists each one
under its warnings. A statistical forecast (`--model arima`) comes from
your spend file. Its basis applies to the baseline series only, so it appears
as `baselineBasis` and `baselineBasisNote`, not as `basis`. Overview
drift compares month-to-date spend with the projected amount the row shows,
so under the billed basis it measures change against the recent bill.
`cost anomalies` always uses list price, and so do estimates and cost
history. Budgets compare against the amounts the table shows.

### Lifetime cost

`cost projected --lifetime` adds up what each resource costs from now to the end
of its support, or for `--horizon` months if that comes first. The default
horizon is 36 months and the maximum is 120. The table and JSON show the horizon.

- Each month belongs to the support phase in effect on its first day, counted
  from today.
- A month costs today's projected price plus the difference between that phase's
  price and the current phase's price, both from the plugin's support calendar.
  When that difference isn't known, the month keeps the price of the month
  before and is marked `est`.
- A month after end of life doesn't add any cost.

For a database priced at $100 a month with 12 months of standard support left,
then extended support at $150 for the 12 months before end of life:

```text
Standard: 12 x 100 = 1200
Extended: 12 x 150 = 1800
Lifetime: 3000.00 (12m std + 12m ext)
```

A resource with no support dates costs its monthly price times the horizon and
is marked `est`, even when its plugin reports a current phase. The exception is
a resource already past end of life, which doesn't add any cost. A resource with no
price has no lifetime cost.

The lifetime total covers the plan's resources. Unchanged stack resources show
their own lifetime cost but, as in the plan total, are left out of the sum.

The dashboard's Overview shows the same figure over 36 months in the detail of
each resource whose plugin reports a support phase or support dates.

### Resource Classification

Resources are classified by type and provider:

```json
{
  "type": "aws:ec2/instance:Instance",
  "provider": "aws",
  "service": "ec2",
  "resourceType": "instance"
}
```

### Pricing Sources (Priority Order)

1. **Plugin GetProjectedCost**: Live pricing from cloud provider APIs
2. **Plugin GetPricingSpec**: A local estimate from the plugin's rate, unit, and
   billing mode. This step runs only when `cost projected --pricing-spec-fallback`
   is set, or when `cost.pricing_spec_fallback` is true. It's off by default,
   and a disabled run doesn't call the RPC. Notes start with
   `Calculated from plugin pricing spec`.
   `cost projected --explain` also calls `GetPricingSpec`, after the price
   is chosen, and only to display billing mode, unit, rate, source,
   assumptions, and tiers. It doesn't change this order or the cost.
3. **Local Specs**: YAML/JSON pricing specifications
4. **Fallback Estimates**: Default values by resource category

### Monthly Calculation Formula

```text
Monthly Cost = Hourly Rate × Hours Per Month (730)
```

**Constants used:**

- Hours per month: 730 (average accounting for varying month lengths)
- Hours per day: 24
- Days per month: 30.42 (average)

### Example Calculation

**AWS EC2 t3.micro instance:**

```yaml
# Pricing spec
pricing:
  onDemandHourly: 0.0104

# Calculation
Monthly Cost = 0.0104 × 730 = $7.59
```

### Resource-Specific Calculations

#### Compute Resources

- **EC2 Instances**: Based on instance type, region, and pricing model
- **ECS Tasks**: vCPU and memory allocation with Fargate pricing
- **Lambda Functions**: Execution time and memory allocation

#### Storage Resources

- **S3 Buckets**: Storage class, region, and estimated data volume
- **EBS Volumes**: Volume type, size, and IOPS provisioning
- **EFS File Systems**: Storage class and throughput mode

#### Database Resources

- **RDS Instances**: Engine type, instance class, and storage
- **DynamoDB Tables**: Provisioned vs on-demand, read/write capacity
- **DocumentDB Clusters**: Instance type and storage requirements

#### Network Resources

- **Load Balancers**: Type (ALB/NLB/CLB) and estimated data transfer
- **NAT Gateways**: Data processing charges
- **VPC Endpoints**: Interface vs Gateway endpoints

### Fallback Pricing

When specific pricing is unavailable, default estimates are used:

```go
const (
    defaultDatabaseMonthlyCost = 50.0   // Database resources
    defaultStorageMonthlyCost = 5.0     // Storage resources
    defaultComputeMonthlyCost = 20.0    // Compute resources
)
```

## Actual Cost Calculations

Actual costs retrieve historical spending data from cloud provider billing APIs through plugins.

### Data Retrieval Flow

```mermaid
graph TD
    A[Date Range Request] --> B[Plugin Selection]
    B --> C[API Authentication]
    C --> D[Cost Data Query]
    D --> E[Resource Matching]
    E --> F[Data Aggregation]
    F --> G[Time Series Processing]
    G --> H[Result Formatting]
```

### Time Range Processing

#### Date boundaries

| You pass | FinFocus uses |
| --- | --- |
| `--from 2026-12-07` | 2026-12-07 00:00 UTC |
| `--to 2026-12-17` | 2026-12-17 00:00 UTC. The end is exclusive, so December 16 is the last day included |
| An RFC3339 time | That exact instant |
| No `--to` | The current time |
| No `--from` in `cost actual` | The creation time of the oldest resource in the Pulumi state. With `--pulumi-json` or `--terraform-state`, `--from` is required |
| No `--from` in `overview` | 00:00 UTC on the first of your local month |

`overview` shows the month you are in by your local clock. It asks for whole UTC
days because providers bill by UTC day.

Plain dates always give whole UTC days. To include all of January, pass
`--to 2026-02-01`.

#### Billed days and calculated hours

A posted bill is a fact: FinFocus never replaces it with an estimate. A bill can
take up to 48 hours to post. When a plugin marks its daily costs as billed, a
window that runs to now has two parts:

1. **Billed.** The plugin's own days before the cutoff, which is the last UTC
   midnight at least 48 hours before now.
2. **Calculated.** FinFocus extends the billed hourly rate from the cutoff to the
   end of the window and labels that part `calculatedCost`.

Any other cost is the plugin's own total for the whole window, with nothing
calculated after it.

On December 20, a window from December 7 to now is billed through December 17.
December 18, 19, and 20 are calculated. A window that ends on or before the
cutoff has no calculated part.

#### Known limits

- **Cost Explorer keeps 14 days per resource.** If a window starts earlier,
  `aws-ce` v0.1.7 and later return the days AWS has as billed. They estimate each
  earlier day from the average billed day, which can be too high if the resource
  was stopped then. `overview` marks the cost `estimate`. Unless another plugin
  has the bill, `cost actual --basis billed` leaves the resource out, or shows $0
  with `--fallback-estimate`. Pass a later `--from` to see only the bill.
- **Some windows have no billed days to use.** `aws-ce` refuses a window that
  ends before the 14 days, or one with no complete billed day. Versions up to
  v0.1.6 refuse any window that starts too early, which includes the `overview`
  default from mid-month. If no other plugin returns an actual cost, FinFocus
  estimates one from the list price, and `overview` marks it `estimate`. That
  needs the resource's creation time and a projected price. Without them,
  `cost actual` leaves the resource out, or shows $0 with `--fallback-estimate`.
- **An EC2 instance's root disk needs its own setting.** AWS bills the disk under
  its own volume id, and `aws-ce` v0.1.7 and later add it to the instance's actual
  cost. Resource-level data must cover `EC2 - Other` or all services. Without it,
  the disk's cost is missing or the lookup fails. Versions up to v0.1.6 always
  leave the disk out.

### Resource Matching

Resources from Pulumi plans are matched to cost data using:

1. **Resource ARN/ID**: Direct matching where available
2. **Resource Tags**: Tag-based identification
3. **Resource Type**: Service and type matching
4. **Fuzzy Matching**: Heuristic matching based on properties

### Aggregation Methods

#### By Time Period

A plugin that returns one cost per UTC day fills `dailyCosts` with those
amounts. `dailyCostEstimated` is false for a billed day, and true for a day after
`billedThrough` (the last billed UTC day) or a day the plugin estimated.
A plugin that returns one total for the whole window doesn't produce
`dailyCosts`. The row has `dayRate` instead, the posted hourly rate over 24
hours. `--group-by daily` and `--group-by monthly` use that same series. With
no daily series they show one period labeled with the whole range.

`billedCost`, `calculatedCost`, and `billedThrough` are present only when the
plugin marks its daily costs as billed. Any other total is the plugin's own
figure, with nothing calculated after it. When the plugin marks part or all of
the cost as estimated, `estimatedCost` holds the estimated sum (with
`billedCost` set for any billed days in a mixed result).

The figures below are a t3.micro whose bill through 2026-12-14 is $2.7456.
The hours after that day are calculated at the posted rate. `hourly`
and `monthly` come from the posted part, not from the calculated total.

```json
{
  "totalCost": 3.2622,
  "billedCost": 2.7456,
  "calculatedCost": 0.5166,
  "billedThrough": "2026-12-14",
  "hourly": 0.0104,
  "monthly": 7.592,
  "dayRate": 0.2496,
  "costPeriod": "13 days 1 hour"
}
```

#### By Resource

```json
{
  "resourceType": "aws:ec2/instance:Instance",
  "resourceId": "web-server",
  "totalCost": 89.45
}
```

#### By Service/Provider

```json
{
  "summary": {
    "byProvider": { "aws": 156.78 },
    "byService": { "ec2": 89.45, "s3": 23.12, "rds": 44.21 }
  }
}
```

## Cost Methodologies

### Projected vs Actual Cost Differences

| Aspect          | Projected Costs         | Actual Costs             |
| --------------- | ----------------------- | ------------------------ |
| **Data Source** | Pricing specifications  | Billing APIs             |
| **Timing**      | Pre-deployment          | Post-deployment          |
| **Accuracy**    | Estimates               | Actual spending          |
| **Variability** | Static pricing          | Usage-based fluctuations |
| **Scope**       | Resource configurations | Realized consumption     |

### Common Discrepancies

#### Usage Patterns

- **Projected**: Assumes 100% uptime (730 hours/month)
- **Actual**: Reflects real usage patterns, scaling, downtime

#### Pricing Models

- **Projected**: Often uses on-demand pricing
- **Actual**: Includes reserved instances, spot instances, savings plans

#### Additional Services

- **Projected**: Only explicitly defined resources
- **Actual**: Includes data transfer, API calls, storage I/O

### Accuracy Factors

#### High Accuracy Scenarios

- Well-defined resource specifications
- Stable usage patterns
- On-demand pricing models
- Simple resource configurations

#### Lower Accuracy Scenarios

- Auto-scaling configurations
- Complex data transfer patterns
- Reserved instance utilization
- Multi-service dependencies

## Data Sources

### Plugin-Based Data Sources

#### OpenCost Plugin

- **Source**: OpenCost or Kubecost allocation API (the `opencost` plugin, with
  the `kubecost` profile for Kubecost)
- **Coverage**: Kubernetes workloads, container costs
- **Granularity**: Namespace, controller, pod, and node level
- **Update Frequency**: Each query reads the allocation API. Projected cost is
  a 30-day trailing average

#### AWS Cost Explorer Plugin

- **Source**: AWS Cost Explorer API
- **Coverage**: All AWS services
- **Granularity**: Resource, service, account level
- **Update Frequency**: Daily (24-hour delay)

#### Cloud Provider Plugins

- **Azure Cost Management**: Azure spending data
- **GCP Cloud Billing**: Google Cloud costs
- **Multi-cloud**: Aggregated cross-cloud costs

### Local Pricing Specifications

#### Format Example

```yaml
provider: aws
service: ec2
sku: t3.micro
currency: USD
pricing:
  instanceType: t3.micro
  onDemandHourly: 0.0104
  reservedHourly: 0.0074
  spotHourly: 0.0031
  monthlyEstimate: 7.59
metadata:
  region: us-west-2
  operatingSystem: linux
  tenancy: shared
  vcpu: 2
  memory: 1
```

#### Spec Discovery

1. Check `~/.finfocus/specs/` directory
2. Match by provider, service, and SKU
3. Fallback to generic service pricing
4. Use default estimates if no match found

## Aggregation and Grouping

### Grouping Options

#### By Resource (`group-by resource`)

```json
{
  "resourceType": "aws:ec2/instance:Instance",
  "resourceId": "web-server-1",
  "totalCost": 45.67
}
```

#### By Type (`group-by type`)

```json
{
  "groupKey": "aws:ec2/instance:Instance",
  "totalCost": 134.56,
  "resourceCount": 3
}
```

#### By Provider (`group-by provider`)

```json
{
  "groupKey": "aws",
  "totalCost": 456.78,
  "services": ["ec2", "s3", "rds"]
}
```

#### By Date (`group-by date`)

```json
{
  "date": "2025-01-15",
  "totalCost": 15.67,
  "resources": [...]
}
```

#### By Tags (`group-by tag:key=value`)

```json
{
  "tagKey": "Environment",
  "tagValue": "production",
  "totalCost": 234.56,
  "matchedResources": 12
}
```

### Summary Calculations

#### Cost Summary Structure

```json
{
  "summary": {
    "totalMonthly": 456.78,
    "totalHourly": 0.626,
    "currency": "USD",
    "byProvider": { "aws": 456.78 },
    "byService": { "ec2": 234.56, "s3": 78.9, "rds": 143.32 },
    "byAdapter": { "aws-public": 234.56, "aws-spec": 222.22 }
  }
}
```

#### Aggregation Rules

- **Sum**: Total costs across resources
- **Average**: For rate-based metrics
- **Count**: Number of resources in group
- **Currency**: Unified to single currency (USD default)

## Accuracy and Limitations

### Projected Cost Limitations

#### Pricing Data Freshness

- Local specs may be outdated
- Regional pricing variations
- Promotional pricing not reflected

#### Usage Assumptions

- Assumes consistent 24/7 operation
- No auto-scaling considerations
- Static resource configurations

#### Missing Costs

- Data transfer charges
- API request costs
- Third-party service integrations

### Actual Cost Limitations

#### Data Lag

- Billing APIs have 12-48 hour delays
- Real-time costs not available
- Processing time for complex queries

#### Attribution Challenges

- Resource tagging inconsistencies
- Shared resource costs
- Multi-account cost allocation

#### Plugin Dependencies

- Requires plugin installation and configuration
- API rate limits and authentication
- Network connectivity requirements

### Improving Accuracy

#### For Projected Costs

1. **Keep specs updated**: Regularly update pricing specifications
2. **Use plugins**: Leverage live pricing APIs when available
3. **Include usage patterns**: Account for auto-scaling and variable usage
4. **Regional awareness**: Use region-specific pricing

#### For Actual Costs

1. **Consistent tagging**: Implement comprehensive resource tagging
2. **Regular reconciliation**: Compare projected vs actual regularly
3. **Multiple data sources**: Use multiple plugins for validation
4. **Time range considerations**: Allow for billing data processing delays

## Best Practices

### Cost Estimation Workflow

1. **Generate Projections**: Start with projected cost estimates
2. **Deploy and Monitor**: Track actual costs post-deployment
3. **Compare and Analyze**: Identify discrepancies and patterns
4. **Optimize and Iterate**: Adjust resources based on findings

### Tagging Strategy

Implement consistent tagging for accurate cost attribution:

```typescript
// Example Pulumi resource with comprehensive tags
const webServer = new aws.ec2.Instance('web-server', {
  instanceType: 't3.micro',
  tags: {
    Environment: 'production',
    Team: 'backend',
    Project: 'web-app',
    CostCenter: 'engineering',
    Application: 'api-server',
    Owner: 'team@company.com',
  },
});
```

### Regular Validation

```bash
# Monthly cost validation workflow
finfocus cost projected --pulumi-json plan.json --output json > projected.json
finfocus cost actual --pulumi-json plan.json --from $(date -d '1 month ago' +%Y-%m-01) --output json > actual.json

# Compare results
jq -r '.summary.totalMonthly' projected.json
jq -r '.summary.totalMonthly' actual.json
```

### Cost Optimization

#### Identify High-Cost Resources

```bash
# Find most expensive resources
finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --output json | \
  jq '.resources | sort_by(.totalCost) | reverse | .[0:5]'
```

#### Track Cost Trends

```bash
# Generate daily cost trend
for day in {01..31}; do
  finfocus cost actual --pulumi-json plan.json --from 2025-01-$day --to 2025-01-$day --output json | \
    jq -r "[\"2025-01-$day\", .summary.totalMonthly] | @csv"
done > cost-trend.csv
```

## Related Documentation

- [User Guide](user-guide.md) - Complete usage instructions
- [Plugin System](plugin-system.md) - Plugin development and configuration
- [Troubleshooting](troubleshooting.md) - Common issues and solutions
- [Examples](https://github.com/rshade/finfocus/tree/main/examples) - Sample pricing specs and configurations
