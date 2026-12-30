# FinFocus

*Cloud cost analysis for Pulumi infrastructure*

[![CI](https://github.com/rshade/finfocus/actions/workflows/ci.yml/badge.svg)](https://github.com/rshade/finfocus/actions/workflows/ci.yml)
[![Codecov](https://codecov.io/gh/rshade/finfocus/graph/badge.svg)](https://codecov.io/gh/rshade/finfocus)
[![Go Report Card](https://goreportcard.com/badge/github.com/rshade/finfocus)](https://goreportcard.com/report/github.com/rshade/finfocus)
[![Go Version](https://img.shields.io/github/go-mod/go-version/rshade/finfocus)](https://github.com/rshade/finfocus/blob/main/go.mod)
[![Release](https://img.shields.io/github/v/release/rshade/finfocus)](https://github.com/rshade/finfocus/releases/latest)
[![License: Apache-2.0](https://img.shields.io/badge/License-Apache--2.0-blue.svg)](LICENSE)

**See what your Pulumi stack will cost before you deploy.** FinFocus is a Go CLI and GitHub Action that prices
`pulumi preview` output through a plugin-based architecture. It also enforces budgets and tracks historical costs.
Public AWS pricing needs no billing access and no changes to your Pulumi program.

We don't replace your FinOps tools. We make them better. Plugins read cost, budgets and actuals from the FinOps tools
you already use, and FinFocus shows them in your terminal and in your browser. On every pull request, the FinFocus
Action comments the projected cost against a budget you set, or one your plugins return.

## Cost on every pull request

[![FinFocus cost estimate comment on a pull request: monthly cost, budget status, potential savings, optimization opportunities and carbon footprint](docs/images/demo-pr-comment.png)](https://github.com/rshade/finfocus-demo/pull/1)

*A real comment from the [live demo pull request](https://github.com/rshade/finfocus-demo/pull/1), updated on every push.*

Add it to a workflow with [`finfocus-action`](https://github.com/rshade/finfocus-action):

```yaml
- run: pulumi preview --json > plan.json
- uses: rshade/finfocus-action@v2
  with:
    pulumi-plan-json: plan.json
    install-plugins: aws-public
    fail-on-cost-increase: '100USD'
```

## Why FinFocus?

Cloud cost surprises are the norm. Teams deploy infrastructure with Pulumi but have no visibility into what it will cost until the bill arrives. FinFocus closes that gap:

- **Shift-left on costs**: see projected costs *before* you deploy, directly from `pulumi preview` output
- **No code changes required**: works with any existing Pulumi project via JSON export
- **Budget guardrails**: enforce spending limits in CI/CD pipelines with non-zero exit codes
- **Plugin architecture**: swap pricing sources without changing your workflow
- **Single dashboard**: one interactive TUI that shows drift analysis and recommendations next to actual spend and projected costs

## Key Features

- **🔭 [Unified Overview](docs/src/content/docs/commands/overview.md)**: Interactive dashboard combining actual costs, projected costs, drift analysis, and recommendations in a single view
- **📊 [Projected Costs](docs/src/content/docs/reference/cli-commands.md#cost-projected)**: Estimate monthly costs before deploying infrastructure
- **🧩 [Editor Extension](docs/src/content/docs/guides/editor-extension.md)**: Projected cost on the line that declares each Pulumi resource, in VS Code, Cursor, Windsurf, and VSCodium
- **💰 [Budgets & Alerts](docs/src/content/docs/guides/budgets.md)**: Hierarchical budgets (global, provider, tag, type) with CI/CD thresholds
- **💡 [Recommendations](docs/src/content/docs/guides/recommendations.md)**: Actionable cost optimization insights and savings opportunities
- **♿ [Accessibility](docs/src/content/docs/guides/accessibility.md)**: High-contrast, plain text, and adaptive terminal UI modes
- **💰 [Actual Costs](docs/src/content/docs/reference/cli-commands.md#cost-actual)**: Track historical spending with detailed breakdowns
- **☸️ [Cluster Cost Allocation](docs/src/content/docs/guides/cluster-costs.md)**: Split Kubernetes cluster cost by namespace, controller, pod, node, or label with conservation guarantees
- **🔌 [Plugin-Based](docs/src/content/docs/plugin-system.md)**: Extensible architecture supporting multiple cost data sources
- **🧪 [E2E Testing](docs/src/content/docs/testing/e2e-guide.md)**: Comprehensive guide for validating infrastructure costs against real cloud resources
- **📈 Advanced Analytics**: Resource grouping, filtering, and aggregation
- **📱 Multiple Formats**: Table, JSON, and NDJSON output options
- **🔍 Smart Filtering**: Filter by resource type, tags, or custom expressions
- **🏗️ No Code Changes**: Works with existing Pulumi projects via JSON output

## Quick Start

### 1. Installation

**Install script (recommended)** -- auto-detects OS/architecture and downloads the newest release:

```bash
curl -fsSL https://finfocus.dev/install.sh | sh
```

`finfocus.dev/install.sh` serves this repository's `scripts/install.sh` unchanged. If `finfocus.dev` is unreachable,
use `https://raw.githubusercontent.com/rshade/finfocus/main/scripts/install.sh` instead.

**Build from source:**

```bash
git clone https://github.com/rshade/finfocus
cd finfocus
make build
./bin/finfocus --help
```

<details>
<summary>Manual download (pin to a specific version)</summary>

```bash
# Linux (amd64)
curl -L https://github.com/rshade/finfocus/releases/download/v0.3.3/finfocus-v0.3.3-linux-amd64.tar.gz -o finfocus.tar.gz
tar -xzf finfocus.tar.gz
chmod +x finfocus
sudo mv finfocus /usr/local/bin/

# macOS (Apple Silicon)
curl -L https://github.com/rshade/finfocus/releases/download/v0.3.3/finfocus-v0.3.3-macos-arm64.tar.gz -o finfocus.tar.gz
tar -xzf finfocus.tar.gz && chmod +x finfocus && sudo mv finfocus /usr/local/bin/

# macOS (Intel)
curl -L https://github.com/rshade/finfocus/releases/download/v0.3.3/finfocus-v0.3.3-macos-amd64.tar.gz -o finfocus.tar.gz
tar -xzf finfocus.tar.gz && chmod +x finfocus && sudo mv finfocus /usr/local/bin/
```

```powershell
# Windows - installs to a user-local directory, no admin rights required
Invoke-WebRequest -Uri "https://github.com/rshade/finfocus/releases/download/v0.3.3/finfocus-v0.3.3-windows-amd64.zip" -OutFile finfocus.zip
Expand-Archive finfocus.zip -DestinationPath .
$installDir = "$env:LocalAppData\Programs\finfocus"
New-Item -ItemType Directory -Force -Path $installDir | Out-Null
Move-Item finfocus.exe "$installDir\finfocus.exe"
# Add to PATH for the current session (add to $PROFILE for a permanent effect)
$env:PATH = "$installDir;$env:PATH"
```

</details>

### 2. Generate Pulumi Plan

Export your infrastructure plan to JSON:

```bash
cd your-pulumi-project
pulumi preview --json > plan.json
```

### 3. Unified Overview

See all costs at a glance with the interactive dashboard. From inside any Pulumi
project directory, just run `finfocus` with no arguments:

```bash
finfocus
```

Or invoke the subcommand directly:

```bash
finfocus overview
```

For CI/CD or when you manage the export step yourself:

```bash
# Pre-export state and plan
pulumi stack export > state.json
pulumi preview --json > plan.json

# Launch overview with pre-exported files
finfocus overview --pulumi-state state.json --pulumi-json plan.json --plain --yes
```

Example plain text output (`--plain`). Amounts are sample data:

```text
RESOURCE     TYPE                      STATUS       ACTUAL(MTD)  PROJECTED   DELTA       DRIFT%  RECS  WARN
--------     ----                      ------       -----------  ---------   -----       ------  ----  ----
my-instance  aws:ec2/instance:Inst...  ✓ active     $12.40       $15.00      +$6.20      +18% ⚠  2     drift
my-bucket    aws:s3/bucket:Bucket      ✓ active     $0.83        $1.00       -           -       -     -
my-db        aws:rds/instance:Inst...  ✓ active     $48.20       $50.00      -$8.40      -15% ⚠  1     drift

SUMMARY      prod                      3 resources  $61.43 USD   $66.00 USD  -$2.20 USD
```

Full documentation: [Overview command](docs/src/content/docs/commands/overview.md)

### Browser dashboard

Run from the folder containing your Pulumi program:

```bash
finfocus --web
```

FinFocus starts a local server, prints its session URL, and opens your browser.
Use `--no-browser` on SSH or CI, and `--port 8484` when you need a fixed port.
The Overview, Cost, Recommendations, Estimate, and Config views use the same
Go engine and plugins as the CLI and TUI. Config edits the project or global
`config.hujson` and doesn't change cloud resources. Keyboard navigation,
resource details, cluster expansion, and light/dark themes are available in
the browser.

Sources follow `finfocus overview`: auto-detect the current Pulumi project and
stack, or pass `--pulumi-json plan.json` / `--pulumi-state state.json`.
`--stack`, `--from`, `--to`, `--adapter`, and `--filter` are also accepted.
These source flags, `--port`, and `--no-browser` are root-local companions to
`--web`. They're rejected without it. `--web` is mutually exclusive with `--mcp`.
Terraform inputs are outside the web UI's current scope.

The Cost view's group selector and tag filter, and the Recommendations view's
**Include dismissed** toggle, add browser controls for existing CLI flags.
The TUI fixes grouping at launch and has no include-dismissed toggle.
Estimate changes are temporary what-if calculations. The dashboard can't
change infrastructure or dismiss recommendations. What-If hides known non-billable
resources by default. **Show all resources** restores them. Unknown billability
and zero-spend resources remain available. Use **Run preview** for an
on-demand Pulumi preview and restart the session to load fresh actual costs.

Keep the printed URL private: its token opens an authenticated local session.
The server binds to loopback, replaces the token in the address bar with an
HTTP-only session cookie, and checks request origins. Encrypted stacks use a
masked browser passphrase prompt with retries. Stop the server with Ctrl+C.
Closing a browser tab leaves it running.

See the [web UI guide](docs/src/content/docs/guides/web-ui.md) for launch options,
storage behavior, and browser test commands.

### Editor extension

`packages/vscode-finfocus` shows each resource's projected cost at the end of
the line that declares it, with a cost summary and a resource list. It runs
`finfocus overview --format json` on the workspace host and displays the
strings that command produced; it computes no money. A figure that no longer
matches the saved program is marked stale. Install it from the VSIX attached to
a `vscode-finfocus-vX.Y.Z` release; see the
[editor extension guide](docs/src/content/docs/guides/editor-extension.md).

### 4. Calculate Costs

**Projected Costs** - Estimate costs before deployment:

```bash
finfocus cost projected --pulumi-json plan.json
```

**Forecast** - Project that monthly cost forward. Plugins report a growth
model. `--growth-rate 0.10` is 10% per month. The chart is plain text, and
`--output json` returns the same points with timestamps.

```bash
finfocus cost forecast --pulumi-json plan.json --growth-type linear --growth-rate 0.10
```

**Check Budget** - Verify if plan fits within budget:

```bash
# Configure budget in ~/.finfocus/config.hujson (see Configuration section)
# Then check projected cost against budget
finfocus cost projected --pulumi-json plan.json

# Exit with non-zero code if budget exceeded (CI/CD integration)
finfocus cost projected --pulumi-json plan.json --exit-on-threshold

# Custom exit code (default: 1)
finfocus cost projected --pulumi-json plan.json --exit-on-threshold --exit-code 2

# Filter budget scope (global, provider:<name>, tag:<key>=<value>, type:<resource-type>)
finfocus cost projected --pulumi-json plan.json --budget-scope "provider:aws"
```

**View Recommendations** - Find savings opportunities:

```bash
finfocus cost recommendations --pulumi-json plan.json
```

## Example Output

### Projected Cost Analysis

```bash
$ finfocus cost projected --pulumi-json examples/plans/aws-simple-plan.json

Budget: $500.00 (75% used)
[=====================>......] $375.00 / $500.00

RESOURCE                          ADAPTER     MONTHLY   CURRENCY  NOTES
aws:ec2/instance:Instance         aws-spec    $375.00   USD       t3.xlarge
aws:s3/bucket:Bucket             none        $0.00     USD       No pricing info
```

### Actual Cost Analysis

```bash
$ finfocus cost actual --pulumi-json plan.json --from 2025-01-01 --group-by type --output json
{
  "summary": {
    "totalMonthly": 45.67,
    "currency": "USD",
    "byProvider": {"aws": 45.67},
    "byService": {"ec2": 23.45, "s3": 12.22, "rds": 10.00}
  },
  "resources": [...]
}
```

## Core Concepts

### Resource Analysis Flow

1. **Export** - Generate Pulumi plan JSON with `pulumi preview --json`
2. **Parse** - Extract resource definitions and properties
3. **Query** - Fetch cost data via plugins or local specifications
4. **Aggregate** - Calculate totals with grouping and filtering options
5. **Output** - Present results in table, JSON, or NDJSON format

### Plugin Architecture

FinFocus uses plugins to fetch cost data from various sources:

- **Cost Plugins**: Query cloud provider APIs (AWS Public Pricing, AWS Cost Explorer, Azure, etc.)
- **Spec Files**: Local YAML/JSON pricing specifications as fallback
- **Plugin Discovery**: Automatic detection from `~/.finfocus/plugins/`

## Configuration

FinFocus is configured via `~/.finfocus/config.hujson`. Configuration files use HuJSON format (JSON with `//` comments and trailing commas allowed). Legacy `config.yaml` files are automatically migrated to HuJSON format on first read.

### Budget Configuration

```yaml
# yaml-language-server: $schema=https://finfocus.dev/schemas/config.json
cost:
  budgets:
    global:
      amount: 500.00
      currency: USD
      alerts:
        - threshold: 80
          type: actual
        - threshold: 100
          type: forecasted
```

For `cost projected` and `overview`, both alerts compare the plan's monthly
estimate with the budget, on any day of the month. For `cost actual`, they
compare spend in the current month to date, and the `forecasted` alert
extrapolates it to the end of the month, whatever `--from` and `--to` are.
See [Budget Guide](docs/src/content/docs/guides/budgets.md) for full configuration details.

#### Budget Notifications

Send a Slack message or a JSON event to an HTTPS webhook when an alert threshold
is crossed. Add destinations to an alert in the global config:

```jsonc
{
  "cost": {
    "budgets": {
      "global": {
        "amount": 500,
        "currency": "USD",
        "alerts": [
          {
            "threshold": 80,
            "type": "actual",
            "notifications": [{"type": "slack", "url": "${FINFOCUS_NOTIFY_SLACK_URL}"}]
          }
        ]
      }
    }
  }
}
```

Notifications are opt-in per run (`--notify` or `FINFOCUS_NOTIFY=true`), never
change the exit code, and only expand `${FINFOCUS_NOTIFY_*}` variables from the
global config. See [Budget Notifications](docs/src/content/docs/guides/budgets.md#budget-notifications).

### Environment Variables for Secrets

For sensitive values like API keys and credentials, use environment variables.
Plugin processes inherit the environment FinFocus runs in.

The public pricing plugins (`aws-public`, `azure-public`) need no credentials.
`aws-ce` uses the AWS SDK default credential chain and needs a region:

```bash
# AWS credentials (for the aws-ce plugin)
export AWS_PROFILE="your-profile"
export AWS_REGION="us-east-1"
```

A plugin can advertise the settings it reads, each with its own environment
variable, and its docs pages list them. For example,
[aws-ce](docs/src/content/docs/plugins/aws-ce.md) reads `carbon_enabled` from
`FINFOCUS_AWS_CARBON_ENABLED`. See
[Historical AWS Carbon Reporting](docs/src/content/docs/plugins/historical-carbon.md).
FinFocus takes each advertised value from that variable, or else from the plugin's section of the project or
global config file. As a fallback, a config key the plugin doesn't advertise
is passed to it as `FINFOCUS_PLUGIN_<PLUGIN_NAME>_<KEY_NAME>` in uppercase,
with hyphens as underscores.

### Cost Allocation Tags

For accurate month-long cost tracking, especially when resources are replaced
or destroyed mid-month, FinFocus can query cloud billing APIs by **resource
tags**. This requires your Pulumi-managed resources to carry consistent tags.

> **Why this matters**: When a resource is replaced (e.g., EC2 instance swap),
> the old cloud ID disappears from Pulumi state. Without tags, FinFocus can
> only see costs for the *current* resource. With tags like `pulumi:project`
> on both the old and new resources, billing APIs return the full month's costs.
>
> **Important**: Pulumi **doesn't** automatically tag cloud resources with
> `pulumi:project` or `pulumi:stack`. These are stack-level metadata only.
> You must explicitly configure resource tagging using one of the methods below.

<details>
<summary><strong>AWS with Provider Default Tags</strong></summary>

**Option A: Stack configuration (static values)**

```yaml
# Pulumi.dev.yaml
config:
  aws:defaultTags:
    tags:
      pulumi:project: my-app
      pulumi:stack: dev
      Environment: development
      CostCenter: "12345"
```

**Option B: Explicit provider in code (dynamic values)**

TypeScript:

```typescript
const provider = new aws.Provider("tagged", {
  defaultTags: {
    tags: {
      "pulumi:project": pulumi.getProject(),
      "pulumi:stack": pulumi.getStack(),
      "Environment": "dev",
    },
  },
});

// Use this provider for all resources
const bucket = new aws.s3.Bucket("data", {}, { provider });
```

Go:

```go
provider, _ := aws.NewProvider(ctx, "tagged", &aws.ProviderArgs{
    DefaultTags: &aws.ProviderDefaultTagsArgs{
        Tags: pulumi.StringMap{
            "pulumi:project": pulumi.String(ctx.Project()),
            "pulumi:stack":   pulumi.String(ctx.Stack()),
            "Environment":    pulumi.String("dev"),
        },
    },
})

// Use this provider for all resources
bucket, _ := s3.NewBucket(ctx, "data", nil, pulumi.Provider(provider))
```

Python:

```python
provider = aws.Provider("tagged", default_tags={
    "tags": {
        "pulumi:project": pulumi.get_project(),
        "pulumi:stack": pulumi.get_stack(),
        "Environment": "dev",
    },
})

# Use this provider for all resources
bucket = aws.s3.Bucket("data", opts=pulumi.ResourceOptions(provider=provider))
```

**After tagging**: Activate `pulumi:project` and `pulumi:stack` as
[Cost Allocation Tags](https://docs.aws.amazon.com/awsaccountbilling/latest/aboutv2/cost-alloc-tags.html)
in the AWS Billing Console. Tags take ~24 hours to appear in Cost Explorer.

</details>

<details>
<summary><strong>GCP with Provider Default Labels</strong></summary>

> GCP labels must be lowercase with hyphens/underscores only (no colons).
> Use `pulumi_project` instead of `pulumi:project`.

**Option A: Stack configuration**

```yaml
# Pulumi.dev.yaml
config:
  gcp:defaultLabels:
    pulumi_project: my-app
    pulumi_stack: dev
    environment: development
    cost_center: "12345"
```

**Option B: Explicit provider in code**

TypeScript:

```typescript
const provider = new gcp.Provider("tagged", {
  defaultLabels: {
    pulumi_project: pulumi.getProject(),
    pulumi_stack: pulumi.getStack(),
    environment: "dev",
  },
});
```

Go:

```go
provider, _ := gcp.NewProvider(ctx, "tagged", &gcp.ProviderArgs{
    DefaultLabels: pulumi.StringMap{
        "pulumi_project": pulumi.String(ctx.Project()),
        "pulumi_stack":   pulumi.String(ctx.Stack()),
        "environment":    pulumi.String("dev"),
    },
})
```

Python:

```python
provider = gcp.Provider("tagged", default_labels={
    "pulumi_project": pulumi.get_project(),
    "pulumi_stack": pulumi.get_stack(),
    "environment": "dev",
})
```

> **Note**: GCP v8.0+ automatically adds the `goog-pulumi-provisioned` label
> to all resources. Opt out with `gcp:addPulumiAttributionLabel = false`.

</details>

<details>
<summary><strong>Azure with Stack Transformations</strong></summary>

Azure Native doesn't have a provider-level `defaultTags` option. Use a
stack transformation to inject tags into all resources that can be tagged:

TypeScript:

```typescript
pulumi.runtime.registerStackTransformation((args) => {
  if (args.props["tags"] !== undefined) {
    args.props["tags"] = {
      ...args.props["tags"],
      "pulumi:project": pulumi.getProject(),
      "pulumi:stack": pulumi.getStack(),
      "Environment": "dev",
    };
  }
  return { props: args.props, opts: args.opts };
});
```

Go:

```go
ctx.RegisterStackTransformation(func(args *pulumi.ResourceTransformationArgs) *pulumi.ResourceTransformationResult {
    if tags, ok := args.Props["tags"]; ok {
        if tagMap, ok := tags.(pulumi.StringMap); ok {
            tagMap["pulumi:project"] = pulumi.String(ctx.Project())
            tagMap["pulumi:stack"] = pulumi.String(ctx.Stack())
            tagMap["Environment"] = pulumi.String("dev")
            args.Props["tags"] = tagMap
        }
    }
    return &pulumi.ResourceTransformationResult{Props: args.Props, Opts: args.Opts}
})
```

Python:

```python
def auto_tags(args: pulumi.ResourceTransformationArgs):
    if "tags" in args.props:
        args.props["tags"] = {
            **args.props["tags"],
            "pulumi:project": pulumi.get_project(),
            "pulumi:stack": pulumi.get_stack(),
            "Environment": "dev",
        }
    return pulumi.ResourceTransformationResult(args.props, args.opts)

pulumi.runtime.register_stack_transformation(auto_tags)
```

</details>

**FinFocus configuration** for tag-based cost queries:

```yaml
# ~/.finfocus/config.hujson
cost:
  allocation:
    enabled: true
    tags:
      - "pulumi:project"
      - "pulumi:stack"
      - "Environment"
      - "CostCenter"
```

### Resource History

FinFocus maintains a resource history database (`~/.finfocus/history/history.db`)
that tracks which cloud resource IDs existed over time. This enables accurate
month-long cost queries even when resources are replaced or destroyed mid-month.

**How it works**: Every time FinFocus runs, it snapshots the current state of your
resources. Over time, this builds a timeline of all cloud IDs each logical resource
has had. When you query actual costs for a full month, FinFocus queries billing APIs
for *all* historical IDs instead of only the current one.

> **Important**: Unlike the cache (`cache.db`), the history database **isn't safe
> to delete**. Deleting it loses the resource identity timeline, reducing cost
> accuracy for past periods. Back up `~/.finfocus/history/` if you back up your
> infrastructure configuration.

```yaml
# ~/.finfocus/config.hujson
cost:
  history:
    enabled: true          # default: true
    retention_days: 90     # how long to keep entries (default: 90)
```

## Advanced Usage

### Resource Filtering

```bash
# Filter by resource type
finfocus cost projected --pulumi-json plan.json --filter "type=aws:ec2/instance"
```

### Output Formats

```bash
# Table format (default)
finfocus cost projected --pulumi-json plan.json --output table

# JSON for API integration
finfocus cost projected --pulumi-json plan.json --output json

# NDJSON for streaming/pipeline processing
finfocus cost projected --pulumi-json plan.json --output ndjson
```

## Configuration Management

FinFocus provides commands to manage configuration:

```bash
# Initialize configuration (creates ~/.finfocus/config.hujson)
finfocus config init [--force]

# Set configuration values
finfocus config set cost.budgets.global.amount 500.00
finfocus config set output.format json

# Get configuration values
finfocus config get cost.budgets.global.amount

# List all configuration
finfocus config list [--as json|yaml]

# Validate configuration
finfocus config validate [--file path] [--output text|json] [--verbose]

# Inspect effective routing configuration
finfocus config routes list [--output table|json]

# Simulate plugin routing for a resource type
finfocus config routes test aws:ec2:Instance [region] [--output table|json]
```

## Multi-Plugin Routing

FinFocus intelligently routes resources to appropriate plugins based on provider, resource patterns, and feature capabilities.

### Automatic Routing (Zero Configuration)

Resources automatically route to plugins based on their supported providers:

```bash
# Install multiple plugins
finfocus plugin install aws-public
finfocus plugin install gcp-public

# View plugin capabilities
finfocus plugin list --verbose
# NAME        VERSION  PROVIDERS  CAPABILITIES                  SPEC    PATH
# aws-public  1.0.0    aws        ProjectedCosts, ActualCosts   0.5.5   ~/.finfocus/plugins/aws-public/1.0.0/...
# gcp-public  1.0.0    gcp        ProjectedCosts, ActualCosts   0.5.5   ~/.finfocus/plugins/gcp-public/1.0.0/...

# Cost calculation automatically routes resources
finfocus cost projected --pulumi-json plan.json
# AWS resources → aws-public
# GCP resources → gcp-public
```

### Declarative Routing (Advanced Configuration)

For advanced control, configure plugin routing in `~/.finfocus/config.hujson`:

```yaml
routing:
  plugins:
    # Route recommendations to AWS Cost Explorer (higher accuracy)
    - name: aws-ce
      features:
        - Recommendations
      priority: 20
      fallback: true

    # Route projected costs to AWS Public (no credentials needed)
    - name: aws-public
      features:
        - ProjectedCosts
        - ActualCosts
      priority: 10
      fallback: true

    # Route EKS resources to specialized plugin (highest priority)
    - name: eks-costs
      patterns:
        - type: glob
          pattern: "aws:eks:*"
      priority: 30
```

**Key Features:**

- **Priority-Based Selection**: Higher priority plugins are queried first (default: 0)
- **Automatic Fallback**: If a plugin fails, automatically try the next priority
- **Pattern Matching**: Use glob or regex patterns to route specific resource types
- **Feature Routing**: Assign different plugins for different capabilities

### Validate Routing Configuration

```bash
finfocus config validate [--file path] [--output text|json]

# Output (success):
# Configuration Validation
# Syntax valid
# Budget configuration valid
# Configuration is valid
```

`--verbose` prints loaded output, plugin, and routing settings after a valid text report.

See the [Routing Configuration Guide](docs/src/content/docs/guides/routing.md) for detailed examples and troubleshooting.

## Plugin Management

### List & Install Plugins

```bash
# List the latest version of each installed plugin
finfocus plugin list

# List every installed version and mark the one core uses
finfocus plugin list --all

# List with detailed capabilities
finfocus plugin list --verbose

# Install plugins
finfocus plugin install aws-public
finfocus plugin install vantage

# Inspect plugin capabilities
finfocus plugin inspect aws-public

# Validate plugin installation
finfocus plugin validate
```

### Available Plugins

| Plugin | Status | Description |
|--------|--------|-------------|
| `aws-public` | Available | AWS public pricing data |
| `aws-ce` | Available | AWS Cost Explorer actual costs, forecasts, budgets, and recommendations |
| `azure-public` | Available | Azure public pricing data |
| `opencost` | Available | Kubernetes allocation cost from OpenCost or Kubecost |
| `cloudzero` | Available | Actual cost per resource, budgets, and recommendations from CloudZero |
| `prometheus` | Available | Historical Kubernetes CPU and memory usage from Prometheus for `cost cluster --from/--to`. See the [Prometheus plugin page](docs/src/content/docs/plugins/prometheus.md). |
| `carbon` | Available | Offline EC2 operational carbon estimates alongside monetary pricing. See the [carbon plugin guide](docs/src/content/docs/plugins/carbon.md). |
| `tag-policy` | Available | Required-tag policy source. Rules come from a HuJSON file. See the [tag policy guide](docs/src/content/docs/plugins/tag-policy.md). |
| `scorer` | Available | Opt-in recommendation ranking with Jev (default) or Clef. Uses `SCORER_API_KEY`. Hosted backends send recommendation data to TypeSafe AI or Cloudflare. See the [plugin README](https://github.com/rshade/finfocus/tree/main/plugins/scorer) and [scoring guide](docs/src/content/docs/guides/recommendation-scoring.md) |

`jev` stays in the registry so an existing install can be updated, and it's
marked deprecated. `finfocus plugin install jev` warns and still installs that
separate release. It doesn't migrate settings. Use `finfocus plugin install
scorer` for a new setup.

## Pulumi Analyzer Integration

FinFocus provides zero-click cost estimation during `pulumi preview` via the Pulumi Analyzer protocol:

```bash
# Start the analyzer server (prints port to stdout for Pulumi handshake)
finfocus analyzer serve [--debug]
```

When integrated with Pulumi, costs are automatically calculated and displayed as advisory diagnostics during preview, without modifying your Pulumi programs. The analyzer uses ADVISORY enforcement and never blocks deployments.

## Debugging

Enable debug output for troubleshooting:

```bash
# Global debug flag
finfocus --debug cost projected --pulumi-json plan.json

# Environment variable
export FINFOCUS_LOG_LEVEL=debug
export FINFOCUS_LOG_FORMAT=json    # json or console
```

## Agentic CLI Features

FinFocus supports agent and tooling integration through several features:

### Global Flags

All commands support these global flags for programmatic integration:

- **`--format json|human`**: Output format selection (JSON for machine consumption, human for terminal)
- **`--dry-run`**: Preview changes without making them (affects: `plugin install/update/remove`, `analyzer install/uninstall`, `config init/set`, `plugin upgrade`, recommendation operations)
- **`--yes`**: Skip all confirmation prompts (equivalent to approving interactive operations)
- **`--idempotency-key`**: Opaque retry-deduplication key for distributed systems

### Machine Discoverability

FinFocus can be introspected by agents and tools:

```bash
# Emit command schema in AX format (default)
finfocus __schema

# Emit command schema in MCP format
finfocus __schema --as=mcp
```

### Use FinFocus from an AI assistant (MCP)

FinFocus has a built-in Model Context Protocol (MCP) server. MCP clients such
as Claude Code and Claude Desktop can call FinFocus commands as tools, for
example `finfocus-cost-projected` and `finfocus-plugin-list`. Tool calls
return JSON.

```bash
# Serve over stdio (what MCP clients launch); the two forms are equivalent
finfocus --mcp
finfocus mcp-server

# Serve over HTTP (loopback-only by default)
finfocus mcp-server --transport=http --addr=127.0.0.1:8080

# Serve over HTTP from any address (requires explicit opt-in)
finfocus mcp-server --transport=http --addr=0.0.0.0:8080 --allow-non-loopback
```

Register it with Claude Code:

```bash
claude mcp add finfocus -- finfocus --mcp
```

Or add it to Claude Desktop's `claude_desktop_config.json`:

```json
{
  "mcpServers": {
    "finfocus": { "command": "/path/to/finfocus", "args": ["--mcp"] }
  }
}
```

The built-in server replaces the standalone `finfocus-mcp` (formerly
`pulumicost-mcp`) server. See the
[MCP guide](docs/src/content/docs/guides/mcp.md) for the tool list, output and
safety arguments, and the mapping from the old server's tools.

## Documentation

Complete documentation is available in the [docs/](docs/) directory:

- **👤 End Users**: [User Guide](docs/src/content/docs/guides/user-guide.md) - How to install and use FinFocus
- **💰 Budgets**: [Budget Guide](docs/src/content/docs/guides/budgets.md) - Configure alerts and thresholds
- **📜 Resource History**: [Resource History Guide](docs/src/content/docs/guides/resource-history.md) - Accurate month-long costs
- **💡 Recommendations**: [Recommendations Guide](docs/src/content/docs/guides/recommendations.md) - Optimization insights
- **♿ Accessibility**: [Accessibility Guide](docs/src/content/docs/guides/accessibility.md) - UI configuration
- **🛠️ Engineers**: [Developer Guide](docs/src/content/docs/guides/developer-guide.md) - How to extend and contribute
- **🏗️ Architects**: [Architect Guide](docs/src/content/docs/guides/architect-guide.md) - System design and integration
- **🧪 E2E Testers**: [E2E Testing Guide](docs/src/content/docs/testing/e2e-guide.md) - Setup and execution
- **💼 Business/CEO**: [Business Value](docs/src/content/docs/guides/business-value.md) - What changes for engineering, Finance, and leadership

**Quick Links:**

- [🚀 5-Minute Quickstart](docs/src/content/docs/getting-started/quickstart.md)
- [📖 Full Documentation Index](docs/)
- [🔌 Available Plugins](docs/src/content/docs/plugin-system.md#available-plugins) - AWS Public Pricing and more
- [🛠️ Plugin Development](docs/src/content/docs/plugins/plugin-development.md)
- [🏗️ System Architecture](docs/src/content/docs/architecture/system-overview.md)
- [💬 FAQ & Support](docs/src/content/docs/support/faq.md)

## Support

Open bugs and feature requests for FinFocus in this repository's
[issue tracker](https://github.com/rshade/finfocus/issues). That covers the
CLI, the `--web` dashboard, the Pulumi Analyzer, and the plugins kept in
[`plugins/`](plugins/): `kubernetes`, `prometheus`, `scorer`, and `carbon`.

A plugin with its own repository takes its bugs and feature requests there.
Open the issue in the plugin's repository, then open one here that links to
it, so the FinFocus side of the change is tracked as well.

| Plugin | Issues |
|--------|--------|
| `aws-public` | [`rshade/finfocus-plugin-aws-public`](https://github.com/rshade/finfocus-plugin-aws-public/issues) |
| `aws-ce` | [`rshade/finfocus-plugin-aws-ce`](https://github.com/rshade/finfocus-plugin-aws-ce/issues) |
| `azure-public` | [`rshade/finfocus-plugin-azure-public`](https://github.com/rshade/finfocus-plugin-azure-public/issues) |
| `opencost` | [`rshade/finfocus-plugin-opencost`](https://github.com/rshade/finfocus-plugin-opencost/issues) |
| `flexera` | [`rshade/finfocus-plugin-flexera`](https://github.com/rshade/finfocus-plugin-flexera/issues) |
| `vantage` | [`rshade/finfocus-plugin-vantage`](https://github.com/rshade/finfocus-plugin-vantage/issues) |
| `cloudzero` | [`rshade/finfocus-plugin-cloudzero`](https://github.com/rshade/finfocus-plugin-cloudzero/issues) |

If you aren't sure which repository a problem belongs to, open it here.

## Contributing

We welcome contributions! See our development documentation:

- [CONTRIBUTING.md](CONTRIBUTING.md) - Development setup and guidelines
- [CLAUDE.md](CLAUDE.md) - AI assistant development context
- [Architecture Documentation](internal/) - Internal package documentation

## License

Apache-2.0 - See [LICENSE](LICENSE) for details.

## Agent Skills

FinFocus ships [agent skills](agent-skills/) for AI coding assistants
(Claude Code, Gemini CLI, etc.) that automate common workflows:

| Skill | Description |
|-------|-------------|
| [`finfocus-install`](agent-skills/finfocus-install/) | Install the CLI, detect providers, and set up plugins and config |
| [`finfocus-analyzer-setup`](agent-skills/finfocus-analyzer-setup/) | Configure Pulumi Analyzer for inline cost estimation |
| [`finfocus-routing`](agent-skills/finfocus-routing/) | Configure plugin routing with priority and fallback |
| [`finfocus-budget`](agent-skills/finfocus-budget/) | Configure budget thresholds, health, and CI exit codes |
| [`finfocus-diagnose`](agent-skills/finfocus-diagnose/) | Debug connectivity, config resolution, cache, and zero cost |
| [cost-check](agent-skills/cost-check/) | Estimate monthly cost, flag thresholds, write COST_CHECK.md |
| [cost-drift](agent-skills/cost-drift/) | Compare actual and projected spend, flag drift, write COST_DRIFT.md |
| [plugin-manage](agent-skills/plugin-manage/) | Install, update, remove, validate, and troubleshoot plugins |

See [agent-skills/README.md](agent-skills/README.md) for the full list.

## Related Projects

- [`finfocus-spec`](https://github.com/rshade/finfocus-spec) - Protocol definitions and schemas
- [`finfocus-plugin-aws-public`](https://github.com/rshade/finfocus-plugin-aws-public) - AWS public pricing plugin
- [`finfocus-action`](https://github.com/rshade/finfocus-action) - GitHub Action that posts cost estimates on pull requests
- [`finfocus-demo`](https://github.com/rshade/finfocus-demo) - Live demo of `finfocus-action`. See [PR #1](https://github.com/rshade/finfocus-demo/pull/1) for the output
- [agent-skills](https://github.com/rshade/agent-skills) - Generic agent skills, with stubs that point to the cost skills here

---

**Getting Started**: Try the [examples](examples/) directory for sample Pulumi plans and pricing specifications.
