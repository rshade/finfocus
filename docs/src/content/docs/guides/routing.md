---
title: 'Plugin Routing Configuration Guide'
description: 'Send each resource to the plugin that should price it. FinFocus routes by cloud provider, and your config can override that with patterns and priorities.'
---

**Feature**: Multi-Plugin Routing | **Status**: Stable | **Since**: v0.3.0

## Overview

FinFocus intelligently routes cost calculation requests to the most appropriate plugins based on:

1. **Provider Matching**: Automatically route resources to plugins that support their cloud provider
2. **Feature Capabilities**: Route different operations (projected costs, recommendations) to specialized plugins
3. **Resource Patterns**: Override default routing with custom glob or regex patterns
4. **Priority Ordering**: Control which plugin is preferred when multiple match
5. **Automatic Fallback**: Retry with alternative plugins when the primary fails

## Table of Contents

- [Overview](#overview)
- [How Routing Works](#how-routing-works)
  - [Layer 1: Automatic Provider-Based Routing](#layer-1-automatic-provider-based-routing-zero-configuration)
  - [Layer 2: Declarative Configuration](#layer-2-declarative-configuration-advanced-control)
- [Configuration Reference](#configuration-reference)
  - [RoutingConfig](#routingconfig)
  - [PluginRouting Fields](#pluginrouting-fields)
- [Common Configuration Patterns](#common-configuration-patterns)
- [Validation](#validation)
- [Debugging Routing Decisions](#debugging-routing-decisions)
- [Troubleshooting](#troubleshooting)
- [Performance Considerations](#performance-considerations)
- [Migration from All-Plugin Querying](#migration-from-all-plugin-querying)
- [Advanced Topics](#advanced-topics)
- [Best Practices](#best-practices)
- [Related Documentation](#related-documentation)
- [Changelog](#changelog)

## How Routing Works

### Layer 1: Automatic Provider-Based Routing (Zero Configuration)

FinFocus automatically routes resources based on the `SupportedProviders` metadata each plugin reports:

```bash
# Install plugins - routing happens automatically
finfocus plugin install aws-public
finfocus plugin install gcp-public

# Verify what each plugin supports
finfocus plugin list
# NAME        VERSION  PROVIDERS
# aws-public  1.0.0    aws
# gcp-public  1.0.0    gcp
#
# Note: Output is tab-delimited. Column alignment may vary by terminal.

# Cost calculation automatically routes resources
finfocus cost projected --pulumi-json multi-cloud-plan.json
# aws:ec2/instance:Instance      → aws-public (provider: aws)
# gcp:compute/instance:Instance  → gcp-public (provider: gcp)
```

**Provider Extraction**: FinFocus takes the first segment of the resource type
and maps it to the cloud that bills the resource. The provider is the cloud
(`aws`, `azure`, `gcp`, `kubernetes`) rather than the Pulumi package or
Terraform provider name:

| Resource Type                                 | Provider     |
| --------------------------------------------- | ------------ |
| `aws:ec2/instance:Instance`                   | `aws`        |
| `aws-native:ec2:Instance`                     | `aws`        |
| `gcp:compute/instance:Instance`               | `gcp`        |
| `google-native:compute/v1:Instance`           | `gcp`        |
| `azure:compute/virtualMachine:VirtualMachine` | `azure`      |
| `azure-native:compute:VirtualMachine`         | `azure`      |
| `azurerm_linux_virtual_machine` (Terraform)   | `azure`      |
| `google_compute_instance` (Terraform)         | `gcp`        |
| `kubernetes:core/v1:Pod`                      | `kubernetes` |

These names map to a cloud:

- `aws-native` to `aws`
- `azure-native` and `azurerm` to `azure`
- `google-native` and `google` to `gcp`

Any other prefix is used as written, lowercased. The resource type itself is never changed, so
a plugin can still read the package from the type token, and a routing pattern
such as `aws-native:*` still matches it. `finfocus config routes test` shows
both, for example `provider: aws (package: aws-native)`.

A plugin that reports `aws` receives `aws-native` resources. Plugins that
still list a package name, such as `azure-native`, keep matching, and now
also receive resources of the same cloud under another package name. They can
decline those resources through `Supports`.

Cost reports, provider budgets, the `provider=` filter and history charts use
the same cloud name, so `aws` and `aws-native` spend appears under one `aws`
entry. Group by type to see packages separately.

**Global Plugins**: Plugins reporting `["*"]` or empty providers match ALL resources (e.g., debugging plugins).

That rule also applies when there is no routing configuration, and when a
configured router returns no plugin. Core doesn't ask a plugin whose
provider list is non-empty and doesn't name the resource's cloud. A
descriptor provider that differs from the type prefix also counts: Terraform
labels an unmapped type `custom`. Plugins with an empty list or `*` are
still asked.

Whether or not routing is configured, core also asks a plugin only for the
features its capabilities list. Projected cost needs `projected_costs`, actual
cost `actual_costs`, recommendations `recommendations`, and carbon `carbon`.
`--pricing-spec-fallback` and `--explain` ask for a pricing spec only from
plugins on the projected route that list `pricing_spec`, in the same priority
order, so a plugin that lists only `pricing_spec` can still price a resource
through the fallback. A usage source such as the `prometheus` plugin, which lists only usage stats, is
never asked to price a resource, so its decline doesn't appear in a cost note.
A plugin that lists no capabilities is still asked, except for carbon. A plugin
that lists only capabilities core doesn't act on, such as `cost_parse`, isn't
asked to price. Batch pricing needs `batch_cost` listed: a plugin with no
capability list gets per-resource calls and never a batch. An actual-cost batch
also needs `actual_costs`, and a projected batch needs `projected_costs`.

**Metadata-Aware Binary Selection**: When a plugin is installed with
`--metadata="region=us-west-2"`, the registry writes a `plugin.metadata.json`
file alongside the binary.
At load time the registry reads this metadata and prefers a region-specific
binary (e.g., `finfocus-plugin-aws-public-us-west-2`) over the generic one.
If no region binary is found, the standard binary is used as a fallback.

### Layer 2: Declarative Configuration (Advanced Control)

For advanced scenarios, add routing rules to `~/.finfocus/config.hujson`.
The example shows the keys in YAML form. The file uses JSON syntax.

```yaml
routing:
  plugins:
    - name: aws-ce
      features:
        - Recommendations
      priority: 20
      fallback: true

    - name: aws-public
      features:
        - ProjectedCosts
        - ActualCosts
      patterns:
        - type: glob
          pattern: 'aws:*'
      priority: 10
      fallback: true
```

## Configuration Reference

### RoutingConfig

```yaml
routing:
  plugins:
    - name: <plugin-name> # Required: Installed plugin name
      features: [...] # Optional: Limit to specific capabilities
      patterns: [...] # Optional: Resource type patterns
      priority: <number> # Optional: Selection priority (default: 0)
      fallback: <bool> # Optional: Enable fallback (default: true)
```

### PluginRouting Fields

#### `name` (required)

The plugin identifier. Use the plugin's install name, as `finfocus plugin list`
shows it:

```yaml
- name: aws-public
```

FinFocus also accepts two other names for the same plugin:

- The name the plugin reports, which the Adapter column of cost output shows.
  For most plugins it's the install name.
- A former name that the plugin catalog lists for the plugin. aws-public
  releases before v0.3.0 report `finfocus-plugin-aws-public`, so
  `name: finfocus-plugin-aws-public` keeps working. `finfocus config validate`
  accepts it, warns that the name is being retired (or, once the plugin
  reports `aws-public`, that it's a former name), and suggests `aws-public`.

`--adapter`, `--usage-source`, and `scoring.plugin` accept the same names.

A `name` that matches no loaded plugin applies to nothing: its `features` and
`patterns` restrictions aren't enforced. `finfocus config validate` reports it
as `plugin not found`, `finfocus config routes test` lists it under
`Warnings`, and cost commands log a warning naming it.

#### `features` (optional)

Limits which capabilities this plugin handles. Valid values:

- `ProjectedCosts` - Monthly cost estimates
- `ActualCosts` - Historical spending data
- `Recommendations` - Cost optimization suggestions
- `Carbon` - Carbon emission calculations
- `DryRun` - What-if analysis
- `Budgets` - Budget tracking

**Empty/omitted**: Plugin handles all features it reports.

```yaml
- name: aws-ce
  features:
    - Recommendations
    - ActualCosts
```

#### `patterns` (optional)

Resource type patterns that override automatic provider matching.

**Empty/omitted**: Use automatic provider-based routing.

```yaml
patterns:
  # Glob pattern (simpler syntax)
  - type: glob
    pattern: 'aws:eks:*'

  # Regex pattern (full RE2 syntax)
  - type: regex
    pattern: 'aws:(ec2|rds)/.*'
```

**Pattern Types**:

| Type    | Syntax            | Example      | Matches                                     |
| ------- | ----------------- | ------------ | ------------------------------------------- |
| `glob`  | `*`, `?`, `[...]` | `aws:ec2:*`  | `aws:ec2:Instance`, `aws:ec2:SecurityGroup` |
| `regex` | RE2 regex         | `aws:eks:.*` | `aws:eks:Cluster`, `aws:eks:NodeGroup`      |

**Pattern Precedence**: Patterns override automatic provider matching. If a
pattern matches, the resource routes to that plugin regardless of provider.
A resource that matches none of a plugin's patterns can still reach that
plugin through automatic provider matching.

#### `priority` (optional)

Controls plugin selection order when multiple plugins match the same resource.

**Default**: `0`. Matching plugins are asked, in the order they're listed.

**Behavior**:

- **Higher priority = preferred**: `priority: 30` is asked before `priority: 10`.
  For actual cost, a billed result from a lower priority still replaces an
  estimate from a higher one.
- **Equal priority**: matching plugins are asked one after another, in the
  order the router offers them (by plugin name). Projected cost stops at the
  first result. Actual cost stops at the first billed result. Until then it
  keeps the highest-ranked answer so far: billed, then unspecified, then
  estimate. On a tie it keeps the plugin asked first.
- **Priority 0**: the same rule as any other equal priority.

```yaml
- name: eks-costs
  priority: 30 # Highest - try first

- name: aws-ce
  priority: 20 # Medium

- name: aws-public
  priority: 10 # Lowest - fallback
```

#### `fallback` (optional)

Enables automatic retry with the next priority plugin if this one fails.

**Default**: `true`

**Fallback Triggers**:

- Connection timeout
- Plugin crash (EOF, connection reset)
- Empty result (no cost data)
- gRPC error (unavailable, internal)

**NOT Fallback Triggers**:

- Validation error (InvalidArgument) - plugin explicitly rejected
- $0 cost result - this is a valid result, not a failure

```yaml
- name: aws-ce
  fallback: true # Retry with next plugin on failure

- name: aws-public
  fallback: false # Last resort - don't fallback
```

## Common Configuration Patterns

### Pattern 1: Multi-Cloud Setup

Automatic routing works perfectly for multi-cloud infrastructure:

```yaml
routing:
  plugins:
    - name: aws-public
      priority: 10
    - name: gcp-public
      priority: 10
    - name: azure-public
      priority: 10
```

**Result**: Each resource automatically routes to its provider's plugin.

### Pattern 2: Feature-Specific Routing

Route different features to specialized plugins:

```yaml
routing:
  plugins:
    # AWS Cost Explorer for recommendations (uses AWS API)
    - name: aws-ce
      features:
        - Recommendations
        - ActualCosts
      priority: 20

    # AWS Public for projected costs (no credentials needed)
    - name: aws-public
      features:
        - ProjectedCosts
      priority: 10
```

**Result**:

- `finfocus cost projected` → aws-public
- `finfocus cost recommendations` → aws-ce
- `finfocus cost actual` → aws-ce

### Pattern 3: Specialized Plugin Override

Route specific resource types to specialized plugins:

```yaml
routing:
  plugins:
    # EKS-specific plugin for Kubernetes costs
    - name: eks-costs
      patterns:
        - type: glob
          pattern: 'aws:eks:*'
      priority: 30

    # RDS-specific plugin for database costs
    - name: rds-optimizer
      patterns:
        - type: regex
          pattern: 'aws:rds:.*'
      priority: 30

    # General AWS plugin for everything else
    - name: aws-public
      priority: 10
```

**Result**:

- `aws:eks:Cluster` → eks-costs first (pattern match)
- `aws:rds:Instance` → rds-optimizer first (pattern match)
- `aws:ec2:Instance` → aws-public (provider match), after any specialized
  plugin that also advertises `aws`

Patterns add matches. They don't limit a plugin to them. A plugin with
patterns still gets automatic provider matching for every other type of the
providers it advertises, at its own priority. Internal Pulumi types
(`pulumi:*`) are the exception: they reach a plugin only through a pattern. If eks-costs and rds-optimizer
advertise `aws`, `aws:ec2:Instance` goes to them first (automatic match,
priority 30) and to aws-public last. Priority decides the order across pattern
and automatic matches alike. Routing config can't yet limit a plugin to its
patterns.

### Pattern 4: Priority Chain with Fallback

Configure primary plugin with automatic fallback to backup:

```yaml
routing:
  plugins:
    # Primary: Try AWS Cost Explorer first (most accurate)
    - name: aws-ce
      priority: 20
      fallback: true

    # Secondary: Try AWS Public as backup
    - name: aws-public
      priority: 10
      fallback: true

    # Tertiary: Local specs as last resort (automatic)
```

**Execution Flow**:

1. Try `aws-ce` (priority 20)
2. If fails and `fallback: true` → try `aws-public` (priority 10)
3. If fails and `fallback: true` → try local specs (built-in)
4. If no specs → return "no cost data available"

> **Note: Routing doesn't apply in analyzer/policy-pack mode**
>
> When FinFocus runs as a Pulumi policy pack (`pulumi preview --policy-pack`),
> routing configuration **isn't consulted**. All plugins discovered in the plugin
> directory are loaded and queried for every resource. Pulumi 3.270.0 and later
> starts that pack through `pulumi-language-finfocus`. Earlier releases start
> `pulumi-analyzer-policy-finfocus`. `finfocus analyzer install` writes both.
>
> Additionally, global plugins (those with `supported_providers: ["*"]`) can't be
> excluded via routing even in standard CLI mode. They're always included for all
> resources.
>
> To exclude specific plugins when running as a policy pack, use `FINFOCUS_HOME`
> isolation. See [Isolating plugins in analyzer mode](../analyzer-integration.md#isolating-plugins-in-analyzer-mode).

## Validation

### Eager Validation (Before Deployment)

Validate your routing configuration before using it:

```bash
finfocus config validate

# Success output:
✓ Configuration valid

Discovered plugins:
  aws-ce: Recommendations, ActualCosts (priority: 20)
  aws-public: ProjectedCosts (priority: 10)

Routing rules:
  aws:eks:* → eks-costs (pattern, priority: 30)
  aws:* → aws-public (provider, priority: 10)

# Error output:
✗ Configuration invalid

Errors:
  - aws-ce: plugin not found (install with: finfocus plugin install aws-ce)
  - patterns[0].pattern: invalid regex: missing closing bracket

Warnings:
  - aws-public: feature 'Carbon' not supported by plugin
```

### Lazy Validation (At Runtime)

Validation happens automatically on first use. Invalid patterns are skipped with warnings logged.

## Debugging Routing Decisions

### Enable Debug Logging

See exactly which plugin was selected and why:

```bash
# Via flag
finfocus cost projected --debug --pulumi-json plan.json

# Via environment
export FINFOCUS_LOG_LEVEL=debug
finfocus cost projected --pulumi-json plan.json

# Example debug output:
DBG plugin routing decision resource_type=aws:ec2/instance:Instance provider=aws matched_plugins=[aws-public] selected_plugin=aws-public priority=10 reason=provider
DBG plugin routing decision resource_type=aws:eks:Cluster provider=aws matched_plugins=[eks-costs, aws-public] selected_plugin=eks-costs priority=30 reason=pattern
```

### View Plugin Capabilities

Check what each plugin supports:

```bash
finfocus plugin list --verbose

# Output:
NAME        VERSION  PROVIDERS    CAPABILITIES                     STATUS
aws-public  1.0.0    aws          ProjectedCosts, ActualCosts      healthy
aws-ce      1.0.0    aws          Recommendations, ActualCosts     healthy
gcp-public  1.0.0    gcp          ProjectedCosts, ActualCosts      healthy
```

## Troubleshooting

### Plugin Not Receiving Requests

**Symptoms**: Plugin installed but never queried.

**Solutions**:

1. Check plugin is installed:

   ```bash
   finfocus plugin list
   ```

2. Verify plugin reports correct providers:

   ```bash
   finfocus plugin list --verbose
   ```

3. Check routing configuration:

   ```bash
   finfocus config validate
   ```

4. Enable debug logging:

   ```bash
   finfocus cost projected --debug --pulumi-json plan.json
   ```

### Routing Rule Has No Effect

**Symptoms**: a plugin receives requests for a feature its rule excludes, or
a pattern rule never selects its plugin.

**Solutions**:

1. Check the entry's `name` against the installed plugins:

   ```bash
   finfocus config validate
   finfocus config routes test aws:ec2/instance:Instance
   ```

   The entry appears in a `plugin not found` error or a routes-test warning.
   When the message says `did you mean "<name>"?`, use that name.

2. Look for the run-time warning
   `routing entry matches no loaded plugin; its feature and pattern restrictions are not applied`
   in the log.

### Fallback Not Working

**Symptoms**: Primary plugin fails but fallback doesn't trigger.

**Solutions**:

1. Verify `fallback: true` in config (default):

   ```yaml
   - name: primary-plugin
     fallback: true # Must be true
   ```

2. Check plugin is actually failing (not returning $0):

   ```bash
   finfocus cost projected --debug --pulumi-json plan.json
   ```

   Look for `ERR` or `WARN` logs indicating failure.

3. Review fallback trigger reason:

   ```bash
   finfocus cost projected --debug --pulumi-json plan.json
   # Look for: "plugin failed, trying fallback"
   ```

### Pattern Not Matching

**Symptoms**: Resource pattern doesn't route to expected plugin.

**Solutions**:

1. Validate pattern syntax:

   ```bash
   finfocus config validate
   ```

2. For a regular expression, ensure RE2 syntax (no back references):

   ```yaml
   # CORRECT (RE2 syntax)
   - type: regex
     pattern: 'aws:(ec2|rds)/.*'

   # INCORRECT (backreferences not supported)
   - type: regex
     pattern: "aws:(\\w+)/\\1" # \1 backreference fails
   ```

3. For glob, use `*` not `**` (single-level matching):

   ```yaml
   # CORRECT
   - type: glob
     pattern: 'aws:eks:*'

   # INCORRECT (** not supported by filepath.Match)
   - type: glob
     pattern: 'aws:eks:**'
   ```

4. Enable debug logging to see pattern matching:

   ```bash
   finfocus cost projected --debug --pulumi-json plan.json
   # Look for: "pattern match" events at TRACE level
   ```

### All Plugins Failing

**Symptoms**: All plugins fail, falling back to specs or `no cost data available`.

**Solutions**:

1. Check plugin health:

   ```bash
   finfocus plugin list --verbose
   ```

2. Verify plugin logs for errors:

   ```bash
   # Check logs in ~/.finfocus/logs/ if logging enabled
   ```

3. Test individual plugin:

   ```bash
   finfocus plugin inspect <plugin-name> <resource-type>
   ```

4. Check network connectivity (for cloud API plugins).

## Performance Considerations

### Routing Overhead

Routing decisions are designed to be fast:

- **Provider extraction**: ~10 nanoseconds per resource (simple string split)
- **Glob pattern match**: ~100 nanoseconds per resource (`filepath.Match`)
- **Regex pattern match**: ~200 nanoseconds per resource (compiled regex cache)
- **Priority sorting**: ~O(n log n) where n = matching plugins

**Target**: < 10 milliseconds of routing overhead per request (SC-002)

**Typical**: 100-200 microseconds for 10 patterns × 100 resources

### Pattern Cache

Regex patterns are compiled once at config load and cached:

```go
// Compiled at config load
regex, err := regexp.Compile(pattern)

// Cached for subsequent matches
cached[pattern] = regex
```

**Benefit**: Avoids recompilation on each resource evaluation.

## Migration from All-Plugin Querying

### Legacy Behavior (Pre-v0.3.0)

Before multi-plugin routing, FinFocus queried ALL plugins for ALL resources:

```bash
# Old behavior: queries aws-public, gcp-public, recorder for EVERY resource
finfocus cost projected --pulumi-json plan.json
```

### New Behavior (v0.3.0+)

With routing, only matching plugins are queried:

```bash
# New behavior: queries only matching plugins
finfocus cost projected --pulumi-json plan.json
# aws:ec2:Instance → queries only aws-public
# gcp:compute:Instance → queries only gcp-public
```

### Backward Compatibility

**No configuration**: Automatic provider-based routing (backward compatible).

**Existing configs**: Routing is additive - configs without `routing:` key work unchanged.

```yaml
# Legacy config (still works)
plugins:
  aws-public:
    region: us-east-1
# No routing config = automatic routing based on providers
```

## Advanced Topics

### Global Plugins (Wildcard Providers)

Plugins reporting `["*"]` or empty providers match ALL resources:

```yaml
# Example: recorder plugin for debugging
routing:
  plugins:
    - name: recorder
      priority: 0 # Query alongside other plugins
```

**Use Cases**:

- Debugging/logging plugins
- Audit/compliance plugins
- Testing/validation plugins

### Equal Priority Behavior

When several plugins share a priority, they're asked one after another, in
the order the router offers them (by plugin name). The search can stop early:

```yaml
routing:
  plugins:
    - name: aws-public
      priority: 10
    - name: aws-ce
      priority: 10 # Same priority
```

**Result**: for projected cost, the first plugin that returns a result ends
the search. For actual cost, only a billed result ends it. An estimate or an
unspecified result is kept while later plugins are asked, so a billed amount
from `aws-ce` replaces `aws-public`'s list-price estimate once the bill
exists. When two results have the same rank, the plugin the router offers
first is kept.

### Source Attribution

Results include which plugin provided the data:

```json
{
  "resource": "aws:ec2/instance:Instance",
  "monthlyCost": 375.0,
  "source": "aws-public", // Attribution field
  "currency": "USD"
}
```

**Use Cases**:

- Debugging which plugin responded
- Comparing results from multiple plugins
- Audit trails for cost data sources

## Best Practices

1. **Start Simple**: Begin with automatic routing (zero config), add declarative rules only when needed.

2. **Validate Early**: Run `finfocus config validate` before deploying routing changes.

3. **Use Priorities**: Assign clear priority ordering to avoid ambiguity.

4. **Enable Fallback**: Keep `fallback: true` (default) for resilience.

5. **Debug Liberally**: Use `--debug` flag to understand routing decisions.

6. **Pattern Specificity**: Make patterns as specific as needed - general patterns can cause unexpected routing.

7. **Monitor Performance**: Ensure routing overhead stays under 10 milliseconds per request.

## Related Documentation

- [Plugin Development Guide](../plugins/plugin-development.md) - How to build plugins with routing support
- [CLI Commands Reference](../reference/cli-commands.md) - All CLI commands with routing options
- [Configuration Schema](../reference/config-reference.md) - Complete configuration schema
- [Architecture Overview](../architecture/system-overview.md) - How routing fits in the system

## Changelog

- **v0.3.1**: Documented analyzer/policy-pack mode limitations
  - Routing configuration isn't applied when running as a Pulumi policy pack
  - Global plugins (`supported_providers: ["*"]`) can't be excluded via routing
  - Added `FINFOCUS_HOME` isolation procedure in Analyzer Integration docs
- **v0.3.0**: Initial multi-plugin routing release
  - Automatic provider-based routing
  - Declarative pattern/feature/priority configuration
  - Validation command and debug logging
