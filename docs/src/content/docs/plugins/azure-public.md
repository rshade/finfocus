---
title: Azure Public Plugin
description: Estimate Azure costs from the public Azure Retail Prices API without credentials.
parent: Plugins
nav_order: 11
---

## Overview

The `azure-public` plugin estimates the monthly cost of the Azure resources in a
Pulumi or Terraform plan from the public
[Azure Retail Prices API](https://learn.microsoft.com/en-us/rest/api/cost-management/retail-prices/azure-retail-prices).
It needs no Azure credentials, so it's safe to run in CI/CD pipelines.

**About Azure pricing:** [Azure pricing](https://azure.microsoft.com/en-us/pricing/)
and [Microsoft Cost Management](https://learn.microsoft.com/en-us/azure/cost-management-billing/costs/overview-cost-management)
for billed spend. For billed Azure cost, see the [Flexera](flexera.md) and
[Vantage](vantage.md) plugins.

## Features

- **Projected Costs**: monthly retail quotes for resources in a Pulumi or
  Terraform plan or state.
- **Actual Costs**: the projected monthly quote scaled by `hours / 730`. This
  is a list-price projection, not billed spend.
- **Pricing Specs**: returns the unit rate, billing mode, and assumptions for a
  resource, used by `cost estimate` and `--pricing-spec-fallback`.
- **Recommendations**: newer VM series that cost less, and warnings for VM
  series that Azure is retiring.
- **Estimate Cost**: quick what-if quotes through `finfocus cost estimate`.
- **No Credentials**: reads only public pricing data.
- **Caching**: price pages are cached in memory (24 hours by default).

## Installation

```bash
finfocus plugin install azure-public

# Or from the repository path
finfocus plugin install github.com/rshade/finfocus-plugin-azure-public
```

`finfocus setup` doesn't install this plugin by default.

## Supported Providers

The registry lists provider `azure`. The plugin prices resource types from both
Pulumi packages: classic `azure:`, such as
`azure:compute/linuxVirtualMachine:LinuxVirtualMachine`, and `azure-native:`,
such as `azure-native:compute:VirtualMachine`.

The plugin also prices the Terraform `azurerm_*` types that match them. See
[Terraform](#terraform).

## Supported Resource Types

This table shows what a plan needs before the plugin can price each service.

<!-- vale Google.WordListCase = NO -->

| Service | Priced from a plan | Notes |
| --- | --- | --- |
| Virtual Machines and scale sets | Yes | On-demand and Spot, Linux and Windows, Azure Hybrid Benefit |
| Managed Disks | Yes | |
| App Service plans | Yes | Without a worker count, priced as one worker |
| Azure Kubernetes Service (AKS) | Yes | Control plane, inline node pools, and the default node pool. See [AKS](#aks) |
| Load Balancer (Standard) | Yes | Data processed isn't included |
| NAT Gateway, public IP, Application Gateway v2, Firewall, Bastion, VPN Gateway | Yes | Data processed isn't included |
| PostgreSQL and MySQL Flexible Server | Yes | High availability is included when set |
| Azure Cache for Redis, Azure Managed Redis, Container Registry | Yes | |
| Provisioned Azure AI deployments | Partly | Regional and data zone deployments also need `region` |
| Storage accounts | Needs `size_gb` | See [Usage inputs](#usage-inputs) |
| SQL Database (General Purpose Gen5, provisioned) | Needs `size_gb` | From Terraform it also needs `region` |
| Cosmos DB accounts | Needs `ru_per_second` | `azure-native:cosmosdb` types are reported as unsupported |
| Resource groups, networks, subnets, network interfaces, and similar | Zero cost | Azure doesn't charge for them directly |

<!-- vale Google.WordListCase = YES -->

### AKS

- An autoscaling node pool is priced at its minimum node count when the program
  doesn't set a count.
- A cluster with no tier is priced as Free, which is Azure's default. The
  nodes are still priced.

## Inputs

The plugin reads the region and SKU from the properties the program sets for
each type, such as `location` and `vmSize`, `storageAccountType`, or native
`sku.name`. When a required input is missing, the resource's row in
`cost projected` names it, as in `missing required field(s): size_gb`.

### Usage inputs

Storage accounts, SQL Database, and Cosmos DB are priced from `size_gb` or
`ru_per_second`. A plan doesn't include these inputs, and adding them as resource
tags has no effect. To price one of these services, pass the inputs to
`cost estimate`:

```bash
finfocus cost estimate --provider azure --region westeurope \
  --resource-type azure:storage/account:Account \
  --property sku="Hot LRS" --property size_gb=500

finfocus cost estimate --provider azure --region westeurope \
  --resource-type azure:cosmosdb/account:Account \
  --property ru_per_second=400
```

## Usage

```bash
finfocus cost projected --pulumi-json plan.json
finfocus cost actual --pulumi-state state.json
finfocus cost recommendations --pulumi-json plan.json
```

### Terraform

Save the plan as JSON, then pass it to FinFocus:

```bash
terraform plan -out=tfplan
terraform show -json tfplan > plan.json

finfocus plugin install azure-public
finfocus cost projected --terraform-plan plan.json
```

To price an existing state file, use `--terraform-state` instead. The plugin's
README has the
[list of `azurerm_*` types](https://github.com/rshade/finfocus-plugin-azure-public/tree/v0.3.1#supported-terraform-resource-types-azurerm_)
it reads.

**A new AKS cluster in a Terraform plan needs FinFocus v0.5.19 or later.** With
v0.5.18, `azure-public` v0.3.1 returns an error for the cluster, because that
version of FinFocus drops the node pool
([#2693](https://github.com/rshade/finfocus/issues/2693)). A new MySQL Flexible
Server can fail the same way, with an error that names `size_gb`.

## Limitations

- **List Prices Only**: reservations, savings plans, and negotiated discounts
  aren't applied to the monthly cost.
- **Actual Cost Is an Estimate**: `cost actual` multiplies the list price
  by the runtime. It doesn't read your Azure bill.
- **Unpriced Resources Count as 0.00**: the command still exits 0, so read the
  note under each row before you trust a total in CI.
- **Standalone AKS Node Pools**: node pools declared as their own resource
  aren't priced yet
  ([`finfocus-plugin-azure-public#168`](https://github.com/rshade/finfocus-plugin-azure-public/issues/168)).
- **Function Apps and Web Apps**: the apps aren't priced from a plan. Their App
  Service plan is.
- **SQL Database**: only General Purpose Gen5 provisioned compute is supported.
- **Network Access**: the plugin calls `prices.azure.com`, so it needs outbound
  HTTPS.

See the
[plugin README](https://github.com/rshade/finfocus-plugin-azure-public#readme)
for per-type details.
