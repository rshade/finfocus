---
title: "Business value: cost next to your Pulumi stack"
description: See the cloud cost of a Pulumi stack before you deploy it, and keep the FinOps tools you already have.
sidebar:
  label: Business Value
---

Finance has the numbers, and Ops has the context. They usually meet in an engineer's afternoon, spent tracing a resource
ID from a billing portal back to the stack that owns it.

FinFocus is an open source tool that shows what a Pulumi stack costs before and after you deploy it. You start from your
stack, and the cost is already next to the resource that causes it. When Finance asks about a number, you can answer from
the same place you work.

## What changes for each team

| Team | Without FinFocus | With FinFocus |
| --- | --- | --- |
| Engineering and Ops | Cost arrives after the deploy, in a tool you have to log in to | [Projected cost](../reference/cli-commands.md#cost-projected) comes from the Pulumi preview, before you deploy |
| Finance and FinOps | Someone has to trace a resource ID back to an owner | [Actual cost](../reference/cli-commands.md#cost-actual) filtered by tag shows what a team or environment spent |
| Leadership | A budget is checked when the bill arrives | A [budget](budgets.md) can stop a pipeline before the deploy |

## Cost next to the stack

Cost is most useful while you can still change the plan. FinFocus shows it in the places you already work:

- **Terminal:** run `finfocus` in a Pulumi project to open the [overview](../commands/overview.md).
- **Browser:** run `finfocus --web` to open the [dashboard](web-ui.md) on your own machine.
- **Pull request:** the [FinFocus Action](https://github.com/rshade/finfocus-action) comments with the projected cost,
  so reviewers see it next to the code.

## Keep the FinOps tools you have

FinFocus doesn't replace your FinOps product. Plugins read from it and bring its data to the stack:

- [AWS Cost Explorer](../plugins/aws-ce.md) supplies billed cost, AWS Budgets, and the recommendations AWS already holds.
- [CloudZero](../plugins/cloudzero.md) supplies actual cost per resource, budgets, and recommendations.
- [OpenCost](../plugins/opencost.md) supplies Kubernetes allocation cost. It can read Kubecost too.

Finance keeps its tools and its budgets. Engineers see that data without logging in to another portal.

## People and agents get the same numbers

The terminal, the browser, the Action, and the [MCP server](mcp.md) for AI agents all price resources through
[one engine and the same plugins](../architecture/shared-core.md). An agent that prices a plan gets the price you would
get for the same input.

## An unknown price is reported as unknown

A total that hides what it couldn't price is worse than no total. When a plugin can't price a resource, FinFocus says so.
This is from `finfocus overview --show-unpriced` on a plan with two databases and a Kinesis stream:

```text
Projected: 2 of 3 resources priced

1 resource has no projected price.
```

Below that, it [lists the stream with the plugin that declined it and the reason](../commands/overview.md#table-default):
aws-public doesn't support `aws:kinesis/stream:Stream`.

## Limits of the numbers

- **Billed cost needs a billing plugin.** With only a public pricing plugin, such as
  [aws-public](../plugins/aws-public.md), every figure is an estimate from list prices. It doesn't include your Savings
  Plans or negotiated discounts.
- **Usage-based cost needs usage.** An S3 bucket with no known size shows $0, because its cost depends on what you store.
  FinFocus counts that $0 as a price, so the bucket isn't listed as unpriced.
  Once the bucket is deployed, the [aws-ce](../plugins/aws-ce.md#limits) plugin can report its billed cost.
- **FinFocus covers what's in your stacks.** Resources created by hand don't appear in the overview.

## Try it on one stack

How much you save depends on your stacks, so measure it on one of yours:

1. [Install FinFocus](../getting-started/installation.md) and price a stack you know with the
   [quickstart](../getting-started/quickstart.md).
2. Run `finfocus cost recommendations` to list the [savings its plugins find](recommendations.md).
3. Add a billing plugin, and compare the estimate with what you were charged.
4. Set a [budget](budgets.md), and add the [Action](https://github.com/rshade/finfocus-action) to one repository.

FinFocus is open source under the
[Apache 2.0 license](https://github.com/rshade/finfocus/blob/main/LICENSE), and it runs on your own machine or in your
own pipeline.
