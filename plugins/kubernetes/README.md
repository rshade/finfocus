# Kubernetes Cost Allocation Plugin

Splits Kubernetes cluster cost across namespaces, workloads, and nodes by
combining live cluster state with FinFocus's routed pricing plugins. It
reports both a run-rate estimate today (no historical billing data) and a
per-node accounting of unused (idle) capacity. It also estimates the cost of
workloads declared in a Pulumi plan, before they are deployed, from their
resource requests and rates you configure (see
[Projected Cost from a Pulumi Plan](#projected-cost-from-a-pulumi-plan)).

## What It Does

The plugin has two halves that together implement FinFocus's
`GetStats`/`Allocate` plugin contract (`finfocus-spec` v0.6.2 `pluginsdk`):

1. **Usage collection** (`usage.Collect`) lists nodes, pods, ReplicaSets, and
   Jobs from a live cluster and reports **run-rate** usage
   (`StatsMode_STATS_MODE_RUN_RATE`, a snapshot of the cluster as it is right
   now, not a historical time series): each node's allocatable CPU/memory,
   and each running pod's *effective requests* (the Kubernetes scheduling
   rule for containers, sidecars, and init containers, plus pod overhead).
   Nodes that can be priced (see [Node Pricing
   Requirements](#node-pricing-requirements)) and, on EKS, the cluster's
   control plane are reported as priceable resources for FinFocus's normal
   pricing plugins to price.
2. **Allocation** (`allocate.Allocate`) takes those priced resources plus the
   collected usage and splits each node's cost across the workloads
   scheduled on it, in proportion to each workload's share of the node's
   CPU/memory. Unused node capacity is reported as a separate idle row.

The repository contains the `policy`, `allocate`, and `usage` Go packages,
their tests, and the plugin's gRPC entry point itself: `cmd/main.go` serves
the plugin through `pluginsdk`, declaring explicit
`PLUGIN_CAPABILITY_USAGE_STATS`, `PLUGIN_CAPABILITY_ALLOCATION`, and
`PLUGIN_CAPABILITY_PROJECTED_COSTS` capabilities (see `Info()` in
`plugin.go`). Its `Supports` answer declines every resource except the five
workload kinds it can price, so hosts never route other pricing queries
here. The `finfocus cost cluster` command drives the plugin end to
end — usage collection, node pricing, and allocation (see
[How It's Used](#how-its-used)). The sections below describe
the plugin's behavior and interfaces.

## Install

From the plugin registry:

```bash
finfocus plugin install kubernetes
```

Or build and install from the `finfocus` repository root:

```bash
make install-kubernetes
```

This builds the plugin and installs it to `~/.finfocus/plugins/kubernetes/<version>/`,
the same pattern as `make install-recorder`.

## Kubeconfig and Cluster Context

The plugin connects using standard `client-go` kubeconfig loading
(`KubeconfigClusters` in `kubeconfig.go`): the `KUBECONFIG` environment
variable if it's set, otherwise `~/.kube/config`, otherwise in-cluster
config when running as a pod. The plugin's own binary (`cmd/main.go`) takes
no `--context`/`--namespace` flags at all — every request-scoped choice
comes from the `GetStatsRequest` the host sends (`plugin.go`):

- **Kube context**: `GetStatsRequest.scope`. An empty scope uses the
  kubeconfig's current context; a non-empty scope selects that context by
  name. A scope naming a context that doesn't exist in the kubeconfig
  returns an `InvalidArgument` error naming the context and the kubeconfig
  paths that were searched. A cluster with no usable kubeconfig at all (not
  running in-cluster, and no config found via `KUBECONFIG` or
  `~/.kube/config`) similarly returns an `InvalidArgument` error that names
  `KUBECONFIG` and the searched paths.
- **Namespace**: the `"namespace"` key of `GetStatsRequest.selector`.
  Missing or empty collects cluster-wide.
- **Label filters**: every other key in `GetStatsRequest.selector` is
  treated as an exact-match pod label filter (`key=value`, ANDed together
  in sorted order) and passed straight through to the pods `List` call.
  Keys and values are validated client-side before the call; an invalid
  key or value (for example, one containing `,` or `=`) returns an
  `InvalidArgument` error naming the offending key instead of silently
  producing a corrupted selector.

The host is what fills in `scope` and `selector`, not the plugin itself.

When the plugin runs in-cluster (no kubeconfig, using the pod's service
account) with no explicit `scope`, `Context` resolves to `""`, so every usage
row and priceable resource carries an empty `cluster` subject value; and
because the in-cluster API server host is the internal service address, not
the public EKS endpoint, [EKS control-plane detection](#node-pricing-requirements)
never matches and no control-plane row is produced.

## How It's Used

Once installed, the plugin itself is ready to serve — it's a normal
`pluginsdk` gRPC plugin (`cmd/main.go`) declaring the `USAGE_STATS` and
`ALLOCATION` capabilities. `finfocus cost cluster` drives it automatically:
FinFocus calls the plugin's `GetStats` RPC to collect run-rate node and pod
usage, routes the priceable nodes and control plane through FinFocus's normal
cost-pricing plugins, then calls the plugin's `Allocate` RPC with the priced
resources and usage rows to get back per-workload allocation rows.

## Projected Cost from a Pulumi Plan

`finfocus cost projected` can price five workload kinds from a
`pulumi preview --json` plan without a live cluster:

| Type | Pod count |
| --- | --- |
| `kubernetes:apps/v1:Deployment` | `spec.replicas`, default 1 |
| `kubernetes:apps/v1:StatefulSet` | `spec.replicas`, default 1 |
| `kubernetes:apps/v1:DaemonSet` | `FINFOCUS_KUBERNETES_DAEMONSET_NODE_COUNT` |
| `kubernetes:batch/v1:Job` | `spec.parallelism`, default 1 |
| `kubernetes:batch/v1:CronJob` | `spec.jobTemplate.spec.parallelism`, default 1 |

A Pulumi HCL program that uses the default provider path records Terraform
types, such as `kubernetes:index/deploymentV1:DeploymentV1`. The plugin
resolves the Terraform names of these five kinds, with and without the version
suffix, so they get the same price. It also reads a `replicas` value written as
a string, which is how the Terraform provider declares it.

Workloads read with `--terraform-state` or from a Terraform plan aren't priced
yet: Terraform stores each nested block as a list, and the plugin declines that
layout by name.

A resource from another provider is declined with `kubernetes plugin prices
only kubernetes:* resources`; any other `kubernetes:*` type, such as
`ConfigMap`, is declined with
`kubernetes plugin prices Deployment, StatefulSet, DaemonSet, Job, and CronJob only`.

The plugin reads the workload's pod template from the resource attributes
FinFocus sends (finfocus-spec v0.7.3 `ResourceDescriptor.attributes`). It
never connects to a cluster for this.

### Configuration

The plugin inherits FinFocus's environment. Set the variables before running
`finfocus`:

| Variable | Unit | Needed for |
| --- | --- | --- |
| `FINFOCUS_KUBERNETES_CPU_HOURLY_RATE` | USD per vCPU-hour | all five kinds |
| `FINFOCUS_KUBERNETES_MEMORY_GIB_HOURLY_RATE` | USD per GiB-hour | all five kinds |
| `FINFOCUS_KUBERNETES_DAEMONSET_NODE_COUNT` | pods (whole number, at least 1) | DaemonSet |
| `FINFOCUS_KUBERNETES_JOB_HOURS_PER_MONTH` | hours (above 0, at most 744) | Job, CronJob |

Rates must be finite and not negative. A rate of `0` is an explicit free
price. An invalid value does not stop the plugin; the workloads that need it
are reported as unpriced with a note naming every invalid variable they use.

### Formula

```text
podHourly = cpuCores × CPU rate + memGiB × memory rate
monthly   = pods × podHourly × hours
```

`hours` is 730, or `FINFOCUS_KUBERNETES_JOB_HOURS_PER_MONTH` for Jobs and
CronJobs. The per-pod request follows the scheduler's rule, the same one
`cost cluster` applies to live pods: app containers and sidecars are summed,
a larger init container wins, and pod-level `resources.requests` replace the
container total. A container's limit stands in for an absent request, as
Kubernetes defaulting does. If only one of CPU or memory is declared, the
other counts as 0 and the note says so.

Worked example: a Deployment with `replicas: 3` and one container requesting
`cpu: 500m` and `memory: 1Gi`, at rates 0.04 and 0.005:

```text
podHourly = 0.5 × 0.04 + 1 × 0.005 = 0.025
monthly   = 3 × 0.025 × 730       = 54.75 USD
```

The result's notes name the method, the pod count and where it came from,
and say the rates are plugin configuration, not a real node price. The
plugin marks each price as already expired (`expires_at`), so FinFocus does
not cache it and a rate change takes effect on the next run.

### When a workload is not priced

A workload the plugin cannot price shows `NO_COST_DATA` with the plugin's
reason, never a `$0` price. The first reason that applies is reported:

| Reason | Fix |
| --- | --- |
| core sent no inputs | upgrade FinFocus to a version that sends attributes |
| a count or request is not known until deployment | the value is computed by Pulumi at deploy time |
| a quantity is not valid (names the field path) | fix the quantity in the pod spec |
| no resource requests declared | set `resources.requests` |
| no rate set (names the variable) | set the rate variables |
| DaemonSet node count or Job hours not set | set the hint variable |
| a rate or the kind's hint is invalid (names every one) | fix each named variable |

Once every variable the kind needs is set, one reason lists every invalid one
the kind uses, in table order, so a single run shows them all. A DaemonSet
reason never names the Job hours, and a Deployment reason names neither hint:

```text
FINFOCUS_KUBERNETES_CPU_HOURLY_RATE="-1" must not be negative; ..._MEMORY_GIB_HOURLY_RATE="abc" is not a number; ..._DAEMONSET_NODE_COUNT="0" must be at least 1
```

A reason is at most 160 characters. When the values do not fit, they are
left out (`FINFOCUS_KUBERNETES_CPU_HOURLY_RATE must not be negative; ...`),
and when the problems do not fit either, the reason only names the variables
(`fix the invalid FINFOCUS_KUBERNETES_CPU_HOURLY_RATE, ...`).

`replicas: 0` is a real `$0` price with a "scaled to zero" note.

For the cost of a running cluster from real node prices, use
`finfocus cost cluster`; it is the authoritative live number.

### When the OpenCost plugin is also installed

The OpenCost plugin prices the same workload types from observed cost.
Without routing configuration, FinFocus asks plugins in name order, so this
plugin's estimate replaces OpenCost's observed cost whenever this plugin can
price the workload. To prefer OpenCost, give it a `routing`
priority; see
[When another plugin prices the same workload](../../docs/src/content/docs/guides/cluster-costs.md#when-another-plugin-prices-the-same-workload).

## Required RBAC

The plugin only **lists** four resource kinds — it never watches, gets,
patches, or otherwise mutates cluster state:

| Resource                | Why                                                        |
| ------------------------ | ----------------------------------------------------------- |
| `nodes`                  | Node capacity and pricing labels.                          |
| `pods`                   | Workload requests and node placement.                      |
| `apps/replicasets`       | Resolves a pod to its owning Deployment (or similar).      |
| `batch/jobs`             | Resolves a pod to its owning CronJob (or similar).          |

Apply the minimal ClusterRole in [`deploy/clusterrole.yaml`](deploy/clusterrole.yaml)
and bind it to the plugin's service account:

```bash
kubectl apply -f plugins/kubernetes/deploy/clusterrole.yaml
kubectl create clusterrolebinding finfocus-reader \
  --clusterrole=finfocus-reader \
  --serviceaccount=<namespace>:<service-account>
```

If the bound identity is missing a permission, collection fails with a
`PermissionDenied` error naming the exact resource and scope, for example:

```text
kubernetes RBAC: cannot list pods cluster-wide (grant list on pods; see docs for the minimal ClusterRole): ...
```

That message is exactly what this ClusterRole grants — add the `list`
permissions above for the named resource and the error goes away. A
`namespace`-scoped collection reports "in namespace `<ns>`" instead of
"cluster-wide" in the same message.

## Node Pricing Requirements

A node is only added to the priceable set — and therefore only gets a real
cost, instead of an idle-only allocation — if the plugin can determine its
provider, instance type (SKU), and region from labels:

- **Instance type**: `node.kubernetes.io/instance-type`, falling back to the
  deprecated `beta.kubernetes.io/instance-type`.
- **Region**: `topology.kubernetes.io/region`, falling back to the
  deprecated `failure-domain.beta.kubernetes.io/region`.
- **Provider**: the `finfocus.dev/provider` label, if set, always wins.
  Otherwise the provider is derived from the node's `spec.providerID`
  scheme: `aws://` → `aws`, `gce://` → `gcp`, `azure://` → `azure`.

If any of the three can't be determined, the node still contributes its
capacity rows (`cpu_allocatable`/`mem_allocatable`) and a warning is
emitted — `node <name>: cannot determine provider, instance type, or
region; not priced` — but the node itself is never added to the priceable
set. With no priced entry for it, the node gets **no** `__idle__` row and
**no** cost, and every pod scheduled on it is reported as a $0 `workload`
row with the note `node <name> not found in priced resources` — the same
orphan path used when a node has simply gone missing by the time pricing
runs (see [Allocation Rows](#allocation-rows)).

AWS nodes are priced under resource type `aws:ec2/instance:Instance`; every
other provider uses `<provider>:compute/instance`.

**Spot detection**: a node is tagged `spot` (driving the "spot node priced
on-demand" allocation note below) when either
`eks.amazonaws.com/capacityType` or `karpenter.sh/capacity-type` is set to
`spot`/`SPOT` (case-insensitive).

**Fargate detection**: a node with `eks.amazonaws.com/compute-type=fargate`
is an EKS Fargate virtual node. It has no instance type and no spare
capacity, so it contributes no capacity rows and no node descriptor. Each
running pod on that node is its own priceable resource: type
`aws:eks/fargate:Pod`, sku `fargate`, id `<cluster>/<namespace>/<pod>`, tags
`kind=fargate`, `cpu` (cores requested), and `memory_gib`. The region is the
virtual node's `topology.kubernetes.io/region` (or the legacy failure-domain
label). A pod whose node has no region is skipped with the warning
`fargate pod <namespace>/<pod> on <node>: region unknown; not priced`.
aws-public supplies the per-vCPU-hour and per-GiB-hour price
([finfocus-plugin-aws-public#409](https://github.com/rshade/finfocus-plugin-aws-public/issues/409));
this plugin does not embed those rates. See [Limitations](#limitations).

**EKS control plane**: when `usage.Options.APIServerHost` is set and matches
the EKS API server hostname pattern (`*.<region>.eks.amazonaws.com`, or
`*.<region>.eks.amazonaws.com.cn` in the China partition), the cluster's
control plane is added as a priceable `aws:eks/cluster:Cluster` resource,
priced separately from the nodes.

## Allocation Policy

The allocator's behavior is controlled by a JSON (or Hujson) policy document
resolved the same way as other FinFocus configuration: a project-level
`.finfocus/allocation.hujson` overrides the global
`~/.finfocus/allocation.hujson`, and `finfocus cost cluster --policy <path>`
overrides both.

The document is decoded strictly onto the built-in defaults
(`policy.Defaults()`): unknown fields are rejected and reported with their
JSON path (for example `unknown field "node_split.cpu"`), and unsupported
values are rejected too. Nested objects merge field by field — overriding
`node_split.cpu_core_hour` alone leaves `node_split.method` and
`node_split.mem_gib_hour` at their defaults. **Lists replace, not append**:
none of the fields below are lists today, but any list-valued field added in
a future policy version follows this rule — supplying a list in an override
document replaces the default list wholesale, it never merges into it.

| Field                    | Type   | Default              | Supported values          |
| ------------------------- | ------ | --------------------- | --------------------------- |
| `version`                 | int    | `1`                    | `1` (the only schema version this plugin understands) |
| `idle`                    | string | `"separate"`           | `"separate"`, `"share"`     |
| `system_workloads`        | string | `"separate"`           | `"separate"`, `"share"`     |
| `node_split.method`       | string | `"unit-price-ratio"`   | `"unit-price-ratio"`        |
| `node_split.cpu_core_hour`| float  | `0.031611` ($/vCPU-hour) | any value `>= 0`          |
| `node_split.mem_gib_hour` | float  | `0.004237` ($/GiB-hour)  | any value `>= 0`          |
| `charge`                  | string | `"max-request-usage"`  | `"max-request-usage"`       |
| `control_plane`           | string | `"separate"`           | `"separate"`                |
| `spot_nodes`              | string | `"on-demand-with-note"`| `"on-demand-with-note"`     |

`idle` and `system_workloads` each accept `"separate"` (the default) or
`"share"`. Every other field except the two `node_split` unit prices
supports exactly one value; supplying anything else is rejected. The share
formula is locked in `specs/614-allocator-policy-v2/spec.md`.

`node_split` controls how much of a node's price is attributed to CPU versus
memory: each node's `cpu_core_hour`/`mem_gib_hour` weights are multiplied by
its allocatable CPU/memory to get a CPU weight and a memory weight, and the
node's cost is split between them in that ratio (if both weights are zero,
the full cost is treated as CPU cost). `charge` then splits each side of
that cost across the node's workloads in proportion to
`max(cpu_request, cpu_usage)` / `max(mem_request, mem_usage)` against the
node's allocatable capacity, scaled down if the node is oversubscribed so no
workload's share exceeds 100%. A non-finite (`NaN`/`±Inf`) or negative usage
amount from an upstream usage row is always treated as `0`, so a malformed
row can't corrupt shares or break conservation (the guarantee that every
allocation response's rows sum to the priced total).

`idle: "share"` then adds each dimension's leftover (the part no workload
claimed) onto that node's workload rows in proportion to the CPU cost or
memory cost those rows already hold. A dimension whose workload costs are
all zero stays on the idle row. The idle row is still emitted: the
allocation contract requires exactly one per priced node. Its total is `$0`
only when every dimension that has node cost also has a workload with cost
in that dimension. A node with CPU cost and no workload CPU cost keeps that
CPU cost on the idle row.

`system_workloads: "share"` treats a workload as system when its namespace
is `kube-system` or its controller kind is `DaemonSet`. That cost is moved
onto the other workloads on the same node, in proportion to their existing
CPU cost and memory cost, and the system rows are dropped. If the other
workloads have no cost in a dimension, that dimension is split evenly across
them. That even split is the one way a non-system pod with no request and no
usage is charged: it gets an equal part of the system cost in each dimension
where no other non-system workload on its node has cost (with `idle: "share"`
too, that part includes the idle the system workloads absorbed first). Beside
a workload that has cost in that dimension, it still gets nothing. A node
with no non-system workload keeps its system rows. When both
fields are `"share"`, idle is folded into every workload first (including
system workloads), and system rows are folded after that. Sharing never
crosses nodes. `finfocus cost cluster --show-policy` prints the effective
JSON, so `"idle": "share"` shows up there with a digest that changes with it.

## Allocation Rows

`Allocate` returns one `AllocationRow` per subject. The `kind` subject key
identifies the row type:

- **`workload`** — one row per pod. On an EC2 node this is the pod's share
  of that node. On EKS Fargate it is the pod's own price, split into
  `cpu_cost` and `mem_cost` by the policy unit prices (memory takes the
  remainder). Fargate pods are not folded into `__idle__`.
- **`__idle__`** — one row per priced node, holding the portion of that
  node's cost not claimed by any workload (`node`/`cluster` subject keys
  identify which node). With `idle: "share"` that portion is usually `$0`,
  and the row is still present. No idle row is emitted for a node that never made
  it into the priced set at all (see [Node Pricing
  Requirements](#node-pricing-requirements)), nor for the one edge case
  where a node does have a priced entry but it's marked unpriced with an
  empty resource id: an idle row requires a non-empty `node` subject key,
  and only an unpriced entry's id can ever be empty (a *priced* entry is
  always validated to have a non-empty id), so there is nothing meaningful
  to attach the row to. Either way the node's cost is $0, so nothing is
  lost.
- **`__cluster__`** — one row per priced resource that is neither a node nor
  a Fargate pod (today, the EKS control plane), holding that resource's own
  cost.

### Notes

Individual rows carry a `note` explaining anything non-standard about their
cost:

| Note                                             | When                                                                 |
| -------------------------------------------------- | ----------------------------------------------------------------------- |
| `node <name> has no price`                       | The pricing plugin returned an entry for the node but marked it unpriced. Applies to that node's workload rows and its idle row. |
| `spot node priced on-demand`                     | The node's `capacity_type` tag is `spot` (see spot detection above) and it does have a price. The plugin has no spot-price data source, so it prices spot nodes at the on-demand rate for the same instance type/region. |
| `Fargate pricing not supported yet`              | A pod's node name has the `fargate-` prefix and no priced entry tagged `kind=fargate` was supplied. The row is a $0 orphan. |
| `Fargate pod has no price`                       | A `kind=fargate` entry is present, marked unpriced, and has an empty note. The row is $0. A note from the pricer is kept instead. |
| `node <name> not found in priced resources`      | A pod's node has no matching entry among the priced resources at all — most commonly because the node was missing pricing labels (see [Node Pricing Requirements](#node-pricing-requirements)) and was never made priceable; less commonly because the node was deleted between collection and pricing. The row is a $0 orphan. |
| `unallocated priced resource kind "<kind>"`      | A priced resource is neither a node, a Fargate pod, nor tagged `cluster` (a defensive fallback; the shipped collector never produces this today). |

## Pulumi stack attribution

The Pulumi Kubernetes provider does not write a resource URN onto the objects
it manages. It may set annotations `app.kubernetes.io/managed-by` and
`pulumi.com/autonamed` (the managed-by annotation is skipped under
server-side apply). Neither value is a URN.

Set annotation `finfocus.dev/pulumi-urn` to the resource URN. This is an
annotation rather than a label because a URN contains `:` and is often longer
than Kubernetes' 63-character label-value limit. The collector copies a
non-empty value to subject key `label.finfocus.dev/pulumi-urn`. Pods without
the annotation are unchanged.

`finfocus cost cluster --group-by pulumi-stack` aggregates by
`<stack>/<project>`. A missing or malformed value groups under `<none>` and
is not dropped. JSON and NDJSON groups include `pulumi_urns`.

```typescript
import * as pulumi from "@pulumi/pulumi";
import * as k8s from "@pulumi/kubernetes";

const urn = `urn:pulumi:${pulumi.getStack()}::${pulumi.getProject()}::kubernetes:apps/v1:Deployment::api`;
const app = new k8s.apps.v1.Deployment("api", {
    metadata: { annotations: { "finfocus.dev/pulumi-urn": urn } },
    spec: {
        // ...
    },
});
```

A parented resource's URN inserts the parent type before `$`. Copy that full
URN into the annotation. Name-based matching is not used.

## Limitations

- **No historical data**: `GetStats` reports `STATS_MODE_RUN_RATE`, a
  snapshot of current allocatable capacity and current pod requests. There
  is no time-series or billing-history integration.
- **Requests-based charging**: `charge: max-request-usage` charges each
  workload the larger of its request and its actual usage when both are
  available, but the usage collector only collects
  `cpu_request`/`mem_request` (no metrics-server integration yet), so
  allocation from this source is effectively requests-based today. A pod
  that sets no CPU or memory request (Kubernetes copies a limit into a
  missing request) claims no share of its node. With the default policy it is
  charged `$0`, and its part of the node stays on the idle row;
  `idle: "share"` does not change that. `system_workloads: "share"` can
  charge it part of the system cost (see [Allocation Policy](#allocation-policy)).
  The prometheus usage source is the reverse: it reports `cpu_usage`/`mem_usage`
  over a window and no requests, so the same rule charges consumption in a
  historical report.
- **Spot nodes priced on-demand**: spot/preemptible nodes are priced at the
  on-demand rate for the same instance type and region — every row on that
  node carries a `spot node priced on-demand` note so this is visible.
- **Fargate depends on aws-public**: each pod on an EKS Fargate node is
  emitted as `aws:eks/fargate:Pod` and priced only when the pricing plugin
  returns a positive monthly cost
  ([finfocus-plugin-aws-public#409](https://github.com/rshade/finfocus-plugin-aws-public/issues/409)).
  Otherwise the pod is a $0 row (`Fargate pod has no price`, or the pricing
  note). There is no idle row for a Fargate node, and `idle` /
  `system_workloads` share does not move that pod's cost. ECS Fargate and
  Fargate Spot are out of scope. kind cannot simulate Fargate, so
  `make test-e2e-kind` does not cover this path.
- **Idle stays per node**: the default `idle: "separate"` reports each
  node's unused capacity as that node's own `__idle__` row. `idle: "share"`
  folds a dimension into the workloads on that same node when one of them
  already has cost in that dimension, and leaves the rest on the idle row.
  Idle is never netted against another node's idle.
- **EKS-only control plane pricing**: the control plane is detected purely
  from an EKS API server hostname pattern; GKE and AKS control planes are
  not detected or priced by this version.
- **Projected cost uses configured rates**: plan-time workload prices come
  from the rate variables above, not from node prices, so they are an
  estimate to compare changes, not a bill. Pod overhead is set at admission
  and is not in a plan, so it is not included.
- **Single policy schema version**: only `version: 1` is understood.
  `idle` and `system_workloads` accept `"separate"` or `"share"`. Every
  other field except the two `node_split` unit prices supports exactly one
  value.
