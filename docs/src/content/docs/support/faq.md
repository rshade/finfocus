---
title: Frequently Asked Questions
description: 'Answers about installing and using FinFocus, its plugins, the Pulumi analyzer, troubleshooting, data privacy and performance.'
---

This FAQ addresses common questions about FinFocus installation, usage, plugins,
and troubleshooting. For detailed guidance, see the linked documentation in each
section. Jump to: [Installation](#installation--setup) |
[Usage](#usage) | [Plugins](#plugins) | [Analyzer](#pulumi-analyzer) |
[Troubleshooting](#troubleshooting) | [Data & Privacy](#data--privacy) |
[Performance](#performance) | [Support](#support)

## Installation & Setup

<a id="q-how-do-i-install-finfocus"></a>

### Q: How do you install FinFocus?

A: The fastest way is the install script:

```bash
curl -fsSL https://finfocus.dev/install.sh | sh
```

For full options see the [Installation Guide](../getting-started/installation.md).

### Q: Does FinFocus require a specific version of Pulumi?

A: FinFocus works with Pulumi 3.0+. We recommend the newest Pulumi release.

<a id="q-can-i-use-finfocus-with-my-cloud-provider"></a>

### Q: Can you use FinFocus with your cloud provider?

A: For projected costs, yes, when a pricing plugin or a local pricing spec covers
the resource. The `aws-public` and `azure-public` plugins price AWS and Azure resources
from public pricing data. A local pricing spec can price a resource from any provider.
For actual costs, a plugin with billing API access is required (e.g., Vantage,
AWS Cost Explorer).

## Usage

<a id="q-what-is-the-simplest-way-to-see-my-costs"></a>
<a id="q-what-is-the-simplest-way-to-see-your-costs"></a>

### Q: What's the simplest way to see your costs?

A: Navigate into any Pulumi project directory and run:

```bash
finfocus
```

FinFocus auto-detects your project and stack, exports the current state, runs
`pulumi preview --json`, and opens an interactive cost dashboard. No flags needed.
`finfocus overview` and `finfocus ov` are aliases for the same command.

<a id="q-do-i-need-to-export-the-pulumi-state-and-plan-manually"></a>

### Q: Do you need to export the Pulumi state and plan manually?

A: No. Auto-detection handles this when you run `finfocus` from inside a Pulumi
project directory. Use `--pulumi-state` and `--pulumi-json` only when you want
to provide pre-exported files (e.g., in CI/CD where you control the export step).

<a id="q-how-do-i-select-a-specific-pulumi-stack"></a>

### Q: How do you select a specific Pulumi stack?

A: Pass `--stack`:

```bash
finfocus overview --stack production
```

### Q: Why are some resources showing $0 cost?

A: Some resources don't have pricing data available. Common cases:

- S3 buckets (storage costs depend on actual data stored)
- VPCs, subnets, IAM roles (no direct compute/storage cost)
- Resources not yet covered by an installed plugin or local spec

### Q: How accurate are the projected costs?

A: Accuracy depends on the plugin or spec used. The `aws-public` plugin uses
AWS public pricing and is accurate for on-demand instance types. Actual costs
may vary based on reserved instances, savings plans, and data transfer.

<a id="q-can-i-filter-by-custom-tags"></a>

### Q: Can you filter by custom tags?

A: Yes. Use `--filter "tag:key=value"` with any cost command:

```bash
finfocus overview --filter tag:env=production --plain --yes
finfocus cost projected --filter tag:team=platform
```

<a id="q-how-do-i-reset-configuration"></a>

### Q: How do you reset configuration?

A: FinFocus uses two config locations:

- **Global:** `rm -rf ~/.finfocus`
- **Project-local:** `rm -rf $YOUR_PULUMI_PROJECT/.finfocus`

Project-local config takes precedence over global when running inside a Pulumi project.

## Plugins

### Q: What plugins are available?

A: The main plugins today:

| Plugin | Projected Costs | Actual Costs | Notes |
|--------|----------------|--------------|-------|
| `aws-public` | ✓ | ✓ | AWS public pricing API |
| `aws-ce` | Account and service forecasts | ✓ | Billed AWS cost, AWS Budgets, and recommendations from Cost Explorer (needs AWS credentials) |
| `azure-public` | ✓ | ✓ | Azure Retail Prices API, no credentials |
| `vantage` | — | ✓ | Imported billing from a Vantage Cost Report (needs a Vantage account) |
| `flexera` | ✓ | ✓ | Flexera One Bill Analysis for AWS, Azure, and GCP (needs a Flexera org and billing center) |
| `cloudzero` | — | ✓ | CloudZero billing costs per resource, budgets, and recommendations (needs a CloudZero API key, plus a resource dimension for actual cost) |
| `opencost` | ✓ | ✓ | Kubernetes allocation from an OpenCost or Kubecost endpoint (set the `kubecost` profile for Kubecost) |

<a id="q-do-i-need-a-plugin"></a>

### Q: Do you need a plugin?

A: For projected costs, no. Local pricing specs work without plugins.
For actual costs, yes. A plugin with billing API access is required.

<a id="q-how-do-i-install-a-plugin"></a>

### Q: How do you install a plugin?

A: Use the plugin install command:

```bash
finfocus plugin install aws-public
finfocus plugin list
```

See [Plugin Documentation](../plugin-system.md#available-plugins) for per-plugin setup.

## Pulumi Analyzer

<a id="q-what-is-the-pulumi-analyzer"></a>

### Q: What's the Pulumi Analyzer?

A: The analyzer is a FinFocus mode that shows cost estimates directly inside
`pulumi preview` output, with no separate command needed. It runs as a Pulumi
Policy Pack.

<a id="q-how-do-i-set-up-the-analyzer"></a>

### Q: How do you set up the analyzer?

A: Install the analyzer plugin, then add it to your PATH:

```bash
finfocus analyzer install
export PATH="${HOME}/.finfocus/analyzer:${PATH}"
pulumi preview --policy-pack ~/.finfocus/analyzer
```

See the [Analyzer Setup Guide](../getting-started/analyzer-setup.md) for the
full walkthrough.

### Q: Preview says no language plugin '`pulumi-language-finfocus`'

A: Pulumi 3.270.0 and later starts a policy pack through
`pulumi-language-finfocus` and doesn't fall back to
`pulumi-analyzer-policy-finfocus`. The preview error is:

```text
no language plugin 'pulumi-language-finfocus' found in the workspace or on your $PATH
```

Pulumi may also print a 404 while looking up a download named
`pulumi-finfocus` (`could not find latest version`). Re-run the install and
keep the pack directory on `PATH`:

```bash
finfocus analyzer install
export PATH="${HOME}/.finfocus/analyzer:${PATH}"
pulumi preview --policy-pack ~/.finfocus/analyzer
```

### Q: Does the analyzer block deployments?

A: No. All cost diagnostics are `ADVISORY` severity. They appear as
informational output and never prevent `pulumi up` from running.

## Troubleshooting

### Q: "Plugin not found" error

A: Install the plugin first:

```bash
finfocus plugin install aws-public
finfocus plugin list   # confirm it appears
finfocus plugin validate
```

### Q: "No cost data available"

A: Check in order:

1. Is a plugin installed? (`finfocus plugin list`)
2. Does the plugin support this resource type? (`finfocus plugin validate`)
3. Does the plugin have credentials configured?
4. Is the resource type covered by a local spec in `~/.finfocus/specs/`?

### Q: Cost data is slow to load

A: FinFocus caches results in a local BoltDB database
(`~/.finfocus/cache/cache.db`). On subsequent runs, cached resources load
instantly. To force a fresh fetch, set `--cache-ttl 0`:

```bash
finfocus overview --cache-ttl 0
finfocus cost projected --cache-ttl 0
```

### Q: The overview TUI doesn't launch (terminal compatibility)

A: Use `--plain` to force non-interactive output:

```bash
finfocus overview --plain --yes
```

## Data & Privacy

<a id="q-does-finfocus-send-my-data-anywhere"></a>

### Q: Does FinFocus send your data anywhere?

A: Only to the plugins you configure (e.g., a Vantage or OpenCost endpoint).
Local specs and the cache are entirely on your machine. No telemetry is sent.

<a id="q-is-my-infrastructure-data-secure"></a>

### Q: Is your infrastructure data secure?

A: Pulumi state JSON contains resource details, so treat it as sensitive. FinFocus
is a local CLI tool. All data stays on your machine unless explicitly sent to a
plugin's external API.

## Performance

### Q: How long does cost calculation take?

A: First run: 1–10 seconds depending on stack size and plugin API latency.
Subsequent runs: sub-second for cached results.

<a id="q-can-i-use-finfocus-with-large-infrastructure-1000-resources"></a>

### Q: Can you use FinFocus with large infrastructure (1000+ resources)?

A: Yes. The overview enriches resources concurrently and paginates the TUI
automatically. For very large stacks, use `--output ndjson` for streaming output
or `--filter` to narrow scope.

## Support

<a id="q-where-can-i-get-help"></a>

### Q: Where can you get help?

A: See these resources:

- [Troubleshooting Guide](troubleshooting.md)
- [GitHub Issues](https://github.com/rshade/finfocus/issues)
- [GitHub Discussions](https://github.com/rshade/finfocus/discussions)

<a id="q-how-do-i-report-a-bug"></a>

### Q: How do you report a bug?

A: [Open a GitHub Issue](https://github.com/rshade/finfocus/issues/new)

<a id="q-can-i-contribute"></a>

### Q: Can you contribute?

A: Yes! See [Contributing Guide](contributing.md).
