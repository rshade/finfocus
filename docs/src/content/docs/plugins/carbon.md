---
title: "Carbon Estimation Plugin"
description: "Estimate operational AWS EC2 carbon alongside monetary costs."
layout: "docs"
---

## Overview

The carbon plugin estimates operational emissions for [Amazon EC2](https://aws.amazon.com/ec2/) t3, m5, c5, and r5
instances using a pinned [Cloud Carbon Footprint](https://www.cloudcarbonfootprint.org/) dataset. It works offline without
AWS credentials. Core adds carbon to the monetary result while retaining its
amount, currency, source, and resource count.

An instance from a Pulumi HCL program, which records the Terraform type
`aws_instance`, resolves to `aws:ec2/instance:Instance` and receives the same
estimate as a native one even when no pricing plugin is installed.

The plugin estimates carbon from the resource, not from its price, so it works
with any cost plugin. It's meant to be the carbon source for every cloud and every
cost plugin. AWS EC2 is its first coverage. Today it helps most when the plugin
that prices a resource doesn't report carbon of its own, such as aws-ce or local
pricing specifications. The aws-public plugin reports its own carbon, and that
estimate is the one shown for its rows.

## Install and Run

<!-- example: install.sh -->
```bash
finfocus plugin install carbon
finfocus plugin list
finfocus cost projected --pulumi-json plan.json
```

With a pricing plugin installed too, the cost table ends with the carbon total.
For a plan with one `m5.2xlarge` instance:

<!-- example: install.out -->
```text
SUSTAINABILITY SUMMARY
======================
carbon_footprint:  8.75 kg
  Equivalent to driving ~22 miles or charging ~1,065 smartphones
```

The plugin releases independently under `carbon-vX.Y.Z`. To build it from
source instead, run `make install-carbon` from the FinFocus repository root.
Install a monetary pricing plugin or configure local pricing specifications for
dollar estimates. A carbon-only installation still reports `NO_COST_DATA` for
missing monetary pricing.

## Configure Utilization

<!-- example: utilization.sh -->
```bash
FINFOCUS_CARBON_UTILIZATION=0.25 finfocus cost projected --pulumi-json plan.json
```

The same plan with the setting at 0.25:

<!-- example: utilization.out -->
```text
SUSTAINABILITY SUMMARY
======================
carbon_footprint:  6.64 kg
  Equivalent to driving ~17 miles or charging ~808 smartphones
```

The default is 0.5. Values must be finite fractions in [0, 1]. The plugin advertises
`utilization` in its settings metadata too. Zero utilization retains idle compute
power, and provisioned memory isn't scaled by CPU utilization.

## Interpret Results

The canonical `carbon_footprint` metric contains a monthly total in `gCO2e`, based
on 730 hours. At the default utilization, t3.medium in us-east-1 estimates
1437.00152 grams CO2e/month. Existing output converts qualifying totals into
[carbon equivalencies](../guides/greenops-equivalencies.md). A monetary source's existing carbon takes precedence.
Carbon failures don't discard successful monetary prices.

Carbon enrichment runs again on monetary cache hits, so changed assumptions take
effect on the next query. It never turns missing pricing into a free-resource
claim or duplicates resource rows.

## Coverage and Limitations

There are 34 supported sizes and 38 regions in the pinned snapshot. Unknown
sizes/regions are declined explicitly. These are operational compute and memory
estimates. They aren't measurements or total lifecycle emissions. They
exclude storage, networking, embodied emissions, actual billing data, other
clouds, and Kubernetes workload allocation.

See the [plugin README](https://github.com/rshade/finfocus/tree/main/plugins/carbon)
for exact supported sizes, installation paths, and development commands, and
[data provenance](https://github.com/rshade/finfocus/tree/main/plugins/carbon/data)
for the formula, unit conventions, coefficient revision, and source attribution.
The underlying approach is described by
[Cloud Carbon Footprint](https://www.cloudcarbonfootprint.org/docs/methodology/).
