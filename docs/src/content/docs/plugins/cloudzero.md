---
title: CloudZero Plugin
description: Read actual AWS, Azure, and GCP cost per resource, budgets, and recommendations from CloudZero.
parent: Plugins
nav_order: 16
---

## Overview

The `cloudzero` plugin reads actual cost per resource from the CloudZero
billing costs API (`GET /v2/billing/costs`) and serves it to FinFocus. From
v0.1.2 it also reads CloudZero budgets and optimization recommendations.
Projected cost, pricing specs, and estimates return `Unimplemented`, so pair it
with a pricing plugin such as [`aws-public`](aws-public.md) for estimates. See
also the [Vantage plugin](vantage.md) and the [Flexera plugin](flexera.md) for
other billing-data sources.

It needs a CloudZero API key with the `billing:read_costs` and
`billing:read_dimensions` scopes. Actual cost also needs the ID of a CloudZero
dimension that has one row per resource. Budgets and recommendations need only
the key.

**About CloudZero:** [CloudZero](https://www.cloudzero.com/) and the
[CloudZero documentation](https://docs.cloudzero.com/docs/).

## Features

- **Actual Costs**: One result per day for each resource, read from a
  month-aligned daily query and sliced to the requested window.
- **Batch**: `BatchCost` answers many resources with one query per account and
  region, so a stack costs a few CloudZero requests rather than one per
  resource.
- **Resource Matching**: An AWS ARN is converted to a CloudZero resource name
  (CZRN). Resources with no ARN in Pulumi state, such as NAT gateways, are
  matched by their AWS id. An Azure or GCP id isn't converted. Those resources
  match only when their id is already a `czrn:` value (see the
  [plugin README](https://github.com/rshade/finfocus-plugin-cloudzero#configuration)).
- **Budgets**: CloudZero's monthly budgets, each with this month's planned
  amount and spend. See [Budgets](#budgets).
- **Recommendations**: CloudZero's optimization recommendations, attached to
  the resources in your stack. See [Recommendations](#recommendations).
- **Request Budget**: The plugin stops before `CLOUDZERO_DAILY_BUDGET` requests
  (default 50) and caches each query.

## Installation

```bash
finfocus plugin install cloudzero

# Or pin the published release
finfocus plugin install cloudzero@v0.1.3
```

`finfocus setup` doesn't install this plugin by default.

## Configuration

```bash
export CLOUDZERO_API_KEY="api-key"
export CLOUDZERO_RESOURCE_DIMENSION="Resource"
```

| Variable                       | Purpose                                                         |
| ------------------------------ | --------------------------------------------------------------- |
| `CLOUDZERO_API_KEY`            | API key, sent without a `Bearer` prefix. Required for every call. |
| `CLOUDZERO_RESOURCE_DIMENSION` | Dimension ID with one row per resource. `Resource` works. Actual cost only. |
| `CLOUDZERO_TAG_DIMENSIONS`     | Optional `tagKey=dimensionID` pairs that narrow the query.      |
| `CLOUDZERO_COST_TYPE`          | Default `real_cost`, CloudZero's default.                       |
| `CLOUDZERO_CURRENCY`           | Label for results. The API returns no currency. Default `USD`.  |
| `CLOUDZERO_DAILY_BUDGET`       | Requests this process makes, retries included. Default `50`.    |
| `CLOUDZERO_CACHE_TTL`          | Cache lifetime for older days. Default `6h`.                    |
| `CLOUDZERO_RECENT_TTL`         | Cache lifetime for the newest two days, budgets, and recommendations. Default `1h`. |

Without a key, `Supports` declines every resource with a reason, and calls
return `FailedPrecondition`. Without a resource dimension, it declines actual
cost but still answers budgets and recommendations.

## Budgets

FinFocus core asks for budgets in the interactive `finfocus overview`,
`finfocus overview --output json`, and the web dashboard. The plain overview
table doesn't show budgets.
The plugin lists the budgets kept in CloudZero. Each one's limit is its planned
amount for the current UTC month, in `CLOUDZERO_CURRENCY`, and its spend is
the month's actual spend that CloudZero reports. FinFocus works out the
percentage used, the forecast, and the health. CloudZero alert percentages
that are switched on become actual-spend thresholds.

- When a plugin returns budgets, they're shown in place of the budgets in your
  FinFocus config.
- Budgets that aren't monthly, or that plan nothing for the current month, are
  left out.
- Every budget the plugin returns is shown. A CloudZero budget can cover
  several providers, and `--filter provider=aws` filters resource rows only.
- The list comes from one request, cached for `CLOUDZERO_RECENT_TTL`.
- The budgets response hasn't been checked against live budget data yet.

## Recommendations

`finfocus cost recommendations` shows CloudZero's optimization recommendations
for the deployed resources in your stack. CloudZero identifies each
recommendation's resource by a CloudZero resource name (CZRN), and the plugin
matches it to your resources the same way it matches cost rows.

- A recommendation on an EC2 instance's root volume is shown on the instance,
  the same way actual cost adds that volume to the instance. This needs FinFocus
  v0.5.10 or later. Data volumes aren't attached.
- The plugin requests every recommendation that saves at least $0.01 over 30
  days. CloudZero's own default floor, $1.00, hid every recommendation on the
  account this was checked against.
- CloudZero's `ignored` recommendations count as dismissed, and `addressed`
  ones are never returned. Dismissing a recommendation in FinFocus doesn't
  change anything in CloudZero.
- The list comes from one request, cached for `CLOUDZERO_RECENT_TTL`.
- Only CloudZero's "Upgradable EBS Volumes" type has been seen live.

## Limitations

- **Rate Limit**: CloudZero allows 60 cost requests in a rolling 24 hours, and
  other callers on the same key count toward it. A 429 becomes
  `ResourceExhausted` that names the wait CloudZero gives. The plugin doesn't
  retry it. For that wait, and for at least 5 minutes, new queries fail at once
  without spending the daily budget. Budgets and recommendations each spend
  one request from `CLOUDZERO_DAILY_BUDGET`.
- **Costs Outside the Stack**: CloudZero records root EBS volumes and the
  public IPv4 charge of an Elastic IP as their own resources (`volume` and
  `network-interface`). From v0.1.1, when an instance's attributes name its
  root volume (`rootBlockDevice.volumeId`, as Pulumi state does), the volume's
  cost is added to the instance as a separate root volume line. Data volumes
  aren't added, and the public IPv4 charge isn't part of the EIP result.
- **Verification**: v0.1.0 was checked against a live CloudZero account for
  AWS EC2 instances, NAT gateways, and Elastic IPs. Azure and GCP behaviour isn't
  verified.

See the
[plugin README](https://github.com/rshade/finfocus-plugin-cloudzero#readme)
for the call shape and the full list of settings.
