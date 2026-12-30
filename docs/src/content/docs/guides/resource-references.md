---
title: Resource References
description: How FinFocus resolves Pulumi property dependencies and sends them to cost plugins.
---

## Overview

Some cost-bearing resources don't carry their own region or SKU. They point at
another resource in the same stack. Pulumi preview JSON records that pointer on
`propertyDependencies`, and often writes the unknown-value sentinel
`04da6b54-80e4-46f7-96ec-b56ff0331ba9` into the input. Only core sees the whole
plan, so core resolves the pointer before it calls a plugin.

The Pulumi `parent` field is the stack component, not the referenced resource.
Core doesn't use it for pricing.

## Tag contract

For each input property that `propertyDependencies` maps to exactly one resource
in the plan, and that resource has a region or a SKU, the child request gains
these tags:

| Tag | Value |
| --- | --- |
| `ref.<property>.urn` | URN of the referenced resource |
| `ref.<property>.type` | Pulumi type token of the referenced resource |
| `ref.<property>.region` | Referenced resource's own region, when it has one |
| `ref.<property>.sku` | Referenced resource's own SKU, when it has one |

`<property>` is the input name (`servicePlanId`, `serverId`, `serverFarmId`,
`accountName`, and so on). Core doesn't decide which property is the pricing
parent. A plugin reads the key it knows.

The tags are absent when the property maps to an empty list, to more than one
URN, to a URN that isn't in the plan, or to a resource that has neither a
region nor a SKU. Nothing is guessed. The sentinel is never sent as a tag,
region, or SKU.

## Referenced inputs

Some price inputs have no region or SKU form. An Amazon ECS service on Fargate
is billed by CPU and memory, and both are set on its task definition. For each
property that maps to exactly one resource in the plan, core also sends that
resource's properties in the request `attributes`, under `ref.<property>`:

```json
{
  "desiredCount": 2,
  "ref": {
    "taskDefinition": {
      "cpu": "512",
      "memory": "1024",
      "runtimePlatform": { "cpuArchitecture": "ARM64" }
    }
  }
}
```

A plugin reads the path it knows, such as `ref.taskDefinition.cpu`. The inputs
are sent even when the referenced resource has neither a region nor a SKU.

Core leaves out:

- All inputs of a resource from another provider
- Credential-like names, `__` names, and Pulumi secrets, as in every request
- Values that aren't known yet
- Text that holds a JSON document, such as `containerDefinitions` or a policy,
  because it can hold a secret under a name core can't see
- The value of a name and value pair whose name looks like a credential

If the referenced inputs take the attributes over the 64 KiB limit, core drops
all of them, logs a warning, and still sends the resource's own attributes.

`cost actual` and the overview's actual cost send the referenced inputs too, but
not the `ref.*` tags. `cost recommendations` and `cost estimate` don't send
either.

A preview made without `--show-sames` omits unchanged resources. The overview
and the stack total then read a missing target from deployed state. The
per-resource plan prices in `cost projected` don't, so a service whose task
definition is omitted keeps the plugin's default size there.

When a preview updates a resource, `cost projected` prices it before the change
with the inputs the referenced resource had then, and after it with the planned
ones. An unchanged resource can show a cost change when only the resource it
references changes. If the referenced resource is new, or the
preview doesn't show its old inputs, both prices use the planned inputs. The
`ref.*` tags are always the planned ones.

The overview shows the same change. An `active` resource gets its new projected
cost and a `Delta` when only the resource it references changes its price. It
keeps the list price in that case, even when projections use billed rates.

## Where references resolve

References resolve against the whole plan, plus the deployed stack when one is
loaded. That happens before any command filters or prices anything. Each of
these sends the same tags an unfiltered `cost projected` run sends:

- `cost projected --filter` prices and shows only the matching rows. A
  filtered-out launch template or App Service plan isn't priced or listed,
  but the resource that references it keeps its `ref.*` tags.
- The overview, in the terminal and in `--web`, prices each row on its own and
  sends that row's tags with its projected and baseline requests. A
  referenced resource is still priced on its own row, so nothing is counted
  twice.
- The analyzer prices one resource per `Analyze` call, before it can see the
  rest of the stack. When the stack analysis arrives, a resource whose
  references resolve is priced again with its tags. `pulumi preview` prints a
  second cost line for that resource when the new line differs from the one
  `Analyze` already printed, such as a different price, currency, notes, spot
  label, or carbon figure. The stack summary and the `maxMonthlyCost`
  threshold use the repriced cost whether or not that second line is printed.

## Region and SKU on the child

The child's own `Sku` is never replaced with the referenced resource's SKU. A
web app must not be priced as its App Service plan.

When the child's own region is empty and exactly one referenced resource has a
region, that region is copied onto the request `Region` field only. If several
referenced resources have regions, `Region` stays empty.

A child with no SKU of its own that already carries `ref.*` tags passes lenient
pre-flight validation and is sent to the plugin. The plugin should return an
explicit note and no monthly cost when the cost lives on the referenced
resource. Strict validation still applies when the child has no `ref.*` tags.

Classic Azure plans store size in `skuName`. That value is placed on
`ref.<property>.sku` only. It isn't treated as the plan resource's own SKU.

<a id="what-does-not-change"></a>

## What doesn't change

A plan with no `propertyDependencies` produces the same tags, SKU, region, and
cache key as before. When `ref.*` tags are present, the projected cache key
gains a `/refs-<hash>` suffix so a changed reference doesn't reuse a stale
price.

Terraform state dependencies aren't resolved by this path.
