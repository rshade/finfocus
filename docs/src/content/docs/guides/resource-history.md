---
title: Resource History Guide
description: How FinFocus tracks resource identity over time for accurate month-long cost queries.
layout: docs
---

## Overview

FinFocus maintains a **Resource History Store** that tracks which cloud resource
IDs existed over time. This enables accurate actual cost queries across full
billing periods, even when resources are replaced or destroyed mid-month.

**Why this exists**: Cloud provider billing APIs report costs by resource ID
(e.g., EC2 instance `i-abc123`). When Pulumi replaces a resource, the old cloud
ID disappears from state and a new one takes its place. Without history, FinFocus
can only query costs for the *current* resource, so it misses the old one entirely.

**Target Audience**: End Users, DevOps Engineers, Platform Engineers

**Prerequisites**:

- [FinFocus CLI installed](../getting-started/installation.md)
- [Pulumi project configured](../getting-started/quickstart.md) with at least
  one plugin

**Estimated Time**: 10 minutes

---

## Table of Contents

- [How It Works](#how-it-works)
- [Configuration](#configuration)
- [Data Sources](#data-sources)
- [Cost Allocation Tags](#cost-allocation-tags)
  - [AWS Setup](#aws-setup)
  - [GCP Setup](#gcp-setup)
  - [Azure Setup](#azure-setup)
  - [FinFocus Tag Configuration](#finfocus-tag-configuration)
- [Storage and Retention](#storage-and-retention)
- [Backup and Recovery](#backup-and-recovery)
- [Troubleshooting](#troubleshooting)

---

## How It Works

Every time FinFocus runs (`finfocus overview`, `finfocus cost actual`, or during
`pulumi up` with the analyzer), it records a snapshot of your current resources:

```text
March 1 run:   web-server → i-old123 (recorded)
March 15:      Resource replaced (Pulumi up)
March 16 run:  web-server → i-new456 (recorded)
March 30:      finfocus cost actual --from 03-01 --to 03-31
               → Queries costs for BOTH i-old123 AND i-new456
               → Returns full month: $100 (not just $50)
```

The history store tracks three pieces of information per observation:

| Field | Description |
|-------|-------------|
| **URN** | Pulumi logical resource name (stable across replacements) |
| **Cloud ID** | Physical cloud resource ID (changes on replacement) |
| **Timestamps** | First seen / last seen dates for this (URN, Cloud ID) pair |

When the same URN gets a new cloud ID (replacement), both entries are preserved.
When you query actual costs, FinFocus looks up **all** cloud IDs that existed
during the requested period.

### Query Strategy: ID-First, Tag-Fallback

FinFocus uses a layered query strategy:

1. **Primary**: Query billing APIs by all known cloud IDs from the history store
2. **Fallback**: For resources with no history (a cold start, or a resource
   created and destroyed between runs), query billing APIs by configured cost
   allocation tags
3. **Deduplication**: Costs from tag-based queries are deduplicated against
   ID-based results to prevent double-counting

---

## Terraform Projected Cost History

Terraform projections record cost snapshots in the existing cost history database.
This timeline is separate from the Pulumi resource identity observations described
above. `cost history view`, `list`, `diff`, `export`, and `prune` open the Terraform
timeline without running a plan.

By default, the identity combines the normalized Git `origin` with the Terraform
root's path relative to the Git root, and uses the stack name `unscoped`. Without
Git or `origin`, it uses the cleaned absolute path. The database filename contains
a hash. The stored display label contains the path, without the raw remote URL.

To keep separate histories for Terraform workspaces:

```bash
finfocus cost projected --include-workspace
finfocus cost history list --include-workspace
```

Use the same setting when recording and reading snapshots. The flag overrides
`cost.terraform.include_workspace` for one run, and `--include-workspace=false`
overrides a configured `true`. The workspace command runs only when enabled.
The workspace name `unscoped` is reserved. Pulumi history identities ignore this
flag.

`cost history collect` reads Pulumi checkpoints. In a Terraform directory it exits
2 without running a plan because Terraform plans contain no checkpoint list.
For actual costs, pass `--terraform-state`. FinFocus doesn't plan for actual costs.

## Template projected cost history

`cost projected` also records CloudFormation, Bicep, Helm, and Kustomize
projections. Each template or project directory has its own timeline. Its
identity is the format plus the path, found the same way as for Terraform, so a
template beside Terraform files never adds to the Terraform timeline.

In a directory with only a template, the history commands find its timeline. If
the directory also holds Terraform files, name the template with `--input`:

```bash
finfocus cost projected --input template.yaml
finfocus cost history view --input template.yaml
```

`--input` works with `view`, `list`, `diff`, `export`, and `prune`, and can't be
combined with `--stack`.

A timeline covers what one projection prices. A directory with one template uses
that template's timeline. With several, `cost projected` prices them together and
records that total in the directory's own timeline. To read the earlier timeline
of the first template, pass `--input template.yaml`.

## Configuration

```yaml
# ~/.finfocus/config.hujson (keys shown in YAML form)
cost:
  history:
    enabled: true          # default: true
    retention_days: 90     # how long to keep entries (default: 90)
  allocation:
    enabled: false         # default: false (opt-in)
    tags:                  # tags for billing API fallback queries
      - "pulumi:project"
      - "pulumi:stack"
```

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `cost.history.enabled` | `bool` | `true` | Enable resource history tracking |
| `cost.history.retention_days` | int | `90` | Days to keep history entries |
| `cost.allocation.enabled` | `bool` | `false` | Enable tag-based billing queries |
| `cost.allocation.tags` | list | `[]` | Tag keys to query billing APIs by |

A `retention_days` value in a project's `.finfocus/config.hujson` applies only
when that file also sets `cost.history.directory` to a directory inside the
project. The directory under the FinFocus home, and one named by
`FINFOCUS_HISTORY_DIR`, follow the global file. That includes a project file
that sets a budget and replaces the rest of `cost`. The same day count limits
the Pulumi Cloud import later on this page. `FINFOCUS_HISTORY_RETENTION_DAYS`
overrides both files. FinFocus logs an ignored project setting once and names
the key without the value. When history stays in the global directory, a
project retention setting no longer deletes older entries there. Move the
setting to the global file, or set the directory inside the project.

Before you set a project directory, note two things:

- FinFocus doesn't move existing history. It opens a new `history.db` in the
  project directory, and the old file stays where it was. To keep earlier
  resource identities, copy that file into the new directory. Don't move it,
  because the global file also holds records for your other projects.
- The project's `cost` section replaces the global one, so an unset
  `retention_days` becomes 90 there, whatever the global file says. To keep
  more, set `cost.history.retention_days` in the project file before the first
  run. Opening the store deletes older entries, including ones you copied in.

---

## Data Sources

The history store is fed by multiple sources automatically:

### State Snapshots (Automatic)

Every `finfocus overview` or `finfocus cost actual` run reads the current Pulumi
state and records all resources. This is the primary data source and requires no
configuration.

**What it captures**: URN, cloud ID, resource type, provider, resource tags.

### Pulumi Cloud Update History (Opt-In)

Pulumi Cloud history fills observation gaps by reading state snapshots from past
`update`, `refresh`, `destroy`, and `import` operations. Imported observations
have source `pulumi_cloud`. FinFocus extracts only URN, cloud ID, resource type,
and provider. It caches those identities in `history.db`. It never stores
snapshot properties or secrets.

`config set` writes the global `config.hujson` (`~/.finfocus/` by default), so
the setting applies to every project. To enable it for one project only, add
it to that project's `.finfocus/config.hujson` instead. Run the import and
cost commands from the project directory:

```bash
finfocus config set cost.history.pulumi_cloud.enabled auto
finfocus --import-cloud-history --from 2026-10-01 --to 2026-10-27
finfocus cost actual --from 2026-10-01 --to 2026-10-27 --verbose
```

The dashboard Config page exposes the same setting as an enum with `false`,
`auto`, and `true` choices. The default is `false`, which makes no requests.
`auto` uses local history when Cloud history is unavailable and warns when an
import is incomplete. `true` fails before reporting totals when Cloud history
can't be read completely. Both modes require `cost.history.enabled: true`.

`cost actual` imports before it reads local resource history. `--verbose` sends
import counters to stderr. A separate `--import-cloud-history` run prepares
history without calculating costs or starting a plugin. Overview and the web
Cost page read stored history and never fetch Cloud snapshots themselves.
Cached Cloud snapshots expire with the rest of the history under
`cost.history.retention_days`. If Pulumi Cloud asks for a wait longer than 30
seconds (`Retry-After`), FinFocus stops retrying and treats the import as
unavailable instead of waiting.

FinFocus reuses the Pulumi CLI login. There is no config token key. To override
the saved token, use `PULUMI_ACCESS_TOKEN`. For a backend selected in a project's
`backend.url`, an override also requires explicitly setting `PULUMI_BACKEND_URL`.
Otherwise, FinFocus uses only credentials saved for that project backend URL.

The import range is clamped to the retention cutoff. The day count matches
history cleanup: `FINFOCUS_HISTORY_RETENTION_DAYS`, then the retention for the
history directory, then 90 days. A project `cost.history.retention_days`
counts only when the project set that directory inside the project. Otherwise
the global value counts. Without `--from`, the import command starts at
that cutoff, and `--to` defaults to now. Repeated runs reuse cached identities.

**Known limit:** Only snapshots observed within the requested period add
identities. A resource created before the period and destroyed inside it may
have no in-period snapshot containing its ID, so Cloud history doesn't add it.
Previously stored observations and billing tags can still provide coverage.

### Plan Lineage (From Preview)

When `finfocus overview` runs `pulumi preview`, it extracts old and new cloud IDs
from replacement and deletion operations. This captures the **outgoing** resource
ID that would otherwise be lost.

**What it captures**: Old cloud ID from `OldState` on replace/delete steps.

### Analyzer Events (From Pulumi Up)

When FinFocus is configured as a Pulumi analyzer, it records resource observations
during every `pulumi up` operation in real-time.

**What it captures**: URN, type, provider, properties per analyzed resource.

---

## Cost Allocation Tags

For the most complete cost coverage, especially for resources that are created
and destroyed between FinFocus runs, configure cost allocation tags on your
cloud resources.

> **Key requirement**: Tags must be present on the resource **while it incurs
> costs**. Cloud billing systems snapshot the tag state per cost record. You
> can't retroactively tag resources and have historical costs updated.

### AWS Setup

AWS supports provider-level default tags that are applied to all resources:

```yaml
# Pulumi.dev.yaml
config:
  aws:defaultTags:
    tags:
      pulumi:project: my-app
      pulumi:stack: dev
```

Or in code for dynamic values:

```go
provider, _ := aws.NewProvider(ctx, "tagged", &aws.ProviderArgs{
    DefaultTags: &aws.ProviderDefaultTagsArgs{
        Tags: pulumi.StringMap{
            "pulumi:project": pulumi.String(ctx.Project()),
            "pulumi:stack":   pulumi.String(ctx.Stack()),
        },
    },
})
```

**After tagging**: Activate `pulumi:project` and `pulumi:stack` as
[Cost Allocation Tags](https://docs.aws.amazon.com/awsaccountbilling/latest/aboutv2/cost-alloc-tags.html)
in the AWS Billing Console. Tags take approximately 24 hours to appear in
Cost Explorer after activation. Historical costs from before activation
**aren't** retroactively tagged.

### GCP Setup

GCP labels must be lowercase with no colons. Use underscores instead:

```yaml
# Pulumi.dev.yaml
config:
  gcp:defaultLabels:
    pulumi_project: my-app
    pulumi_stack: dev
```

FinFocus automatically normalizes `pulumi:project` to `pulumi_project` when
querying GCP billing exports.

> GCP v8.0+ automatically adds the `goog-pulumi-provisioned` label. To opt out,
> set `gcp:addPulumiAttributionLabel = false`.

### Azure Setup

Azure Native doesn't have a provider-level default tags option. Use a stack
transformation:

```go
ctx.RegisterStackTransformation(func(args *pulumi.ResourceTransformationArgs) *pulumi.ResourceTransformationResult {
    if tags, ok := args.Props["tags"]; ok {
        if tagMap, ok := tags.(pulumi.StringMap); ok {
            tagMap["pulumi:project"] = pulumi.String(ctx.Project())
            tagMap["pulumi:stack"] = pulumi.String(ctx.Stack())
            args.Props["tags"] = tagMap
        }
    }
    return &pulumi.ResourceTransformationResult{Props: args.Props, Opts: args.Opts}
})
```

### FinFocus Tag Configuration

After setting up tags on your cloud resources, configure FinFocus to use them:

```yaml
# ~/.finfocus/config.hujson (keys shown in YAML form)
cost:
  allocation:
    enabled: true
    tags:
      - "pulumi:project"
      - "pulumi:stack"
      - "Environment"     # well-known billing tag
      - "CostCenter"      # well-known billing tag
```

### Well-Known Cost Allocation Tags

These tags are commonly used for cost attribution across cloud providers:

| Tag Key | Description | AWS | GCP | Azure |
|---------|-------------|-----|-----|-------|
| `pulumi:project` | Pulumi project name | `pulumi:project` | `pulumi_project` | `pulumi:project` |
| `pulumi:stack` | Pulumi stack name | `pulumi:stack` | `pulumi_stack` | `pulumi:stack` |
| `Environment` | dev/staging/prod | `Environment` | `environment` | `Environment` |
| `CostCenter` | Finance cost center | `CostCenter` | `cost_center` | `CostCenter` |
| `Team` | Owning team | `Team` | `team` | `Team` |
| `Application` | Application name | `Application` | `application` | `Application` |

---

## Storage and Retention

### File Location

```text
~/.finfocus/history/history.db    # Resource history (BoltDB)
~/.finfocus/cache/cache.db        # Cost result cache (BoltDB, separate)
```

### History vs Cache

| Property | History (`history.db`) | Cache (`cache.db`) |
|----------|----------------------|-------------------|
| **Purpose** | Resource identity timeline | Cost query results |
| **Lifecycle** | Persistent, accumulates | Ephemeral, can be rebuilt |
| **Safe to delete?** | **No**, it loses identity data | Yes, it rebuilds on the next query |
| **Retention** | Configurable (default: 90 days) | TTL-based (default: 1 hour) |
| **Grows over time?** | Yes, bounded by retention | No, bounded by TTL + compaction |

### Retention Cleanup

On startup, FinFocus removes history entries with `last_seen` older than the
retention window. Default retention is 90 days.

For long-running environments, consider increasing retention to cover full
billing cycles:

```yaml
cost:
  history:
    retention_days: 365    # keep 1 year of history
```

---

## Backup and Recovery

### Why Back Up History

The history database contains the resource identity timeline that enables
accurate month-long cost queries. If lost:

- Cost queries for past periods may be too low (missing replaced or destroyed
  resources)
- The timeline rebuilds gradually as FinFocus runs, but past observations
  are lost

### Backup

```bash
# Simple file copy (stop finfocus first for consistency)
cp ~/.finfocus/history/history.db ~/.finfocus/history/history.db.bak

# Or include in your infrastructure backup
tar -czf finfocus-history.tar.gz ~/.finfocus/history/
```

### Recovery

```bash
# Restore from backup
cp ~/.finfocus/history/history.db.bak ~/.finfocus/history/history.db
```

If the history database is corrupted, FinFocus will automatically detect the
corruption and recreate the database (following the same pattern as the cache
store). Corrupted data is lost, but FinFocus continues to function with
reduced historical accuracy.

---

## Troubleshooting

### History not recording

1. Check that history is enabled: `finfocus config get cost.history.enabled`
2. Verify the history directory is writable: `ls -la ~/.finfocus/history/`
3. Enable debug logging: `finfocus --debug cost actual ...` and look for
   history-related log entries

### Costs seem incomplete for past months

This usually means FinFocus didn't run while a resource existed:

1. Check history coverage: resources must have been observed by at least one
   FinFocus run during their lifetime
2. Consider enabling tag-based fallback (`cost.allocation.enabled: true`)
   for gap coverage
3. For CI/CD environments, schedule regular FinFocus runs (daily or on every
   `pulumi up`) to minimize observation gaps

### History database growing large

The database is bounded by `retention_days`. If it's larger than expected:

1. Reduce retention: `cost.history.retention_days: 30`
2. Restart FinFocus to trigger cleanup
3. For stacks with many resources, a larger history file is normal

### Tag-based queries returning unexpected results

1. Verify tags are on your cloud resources: check the AWS/GCP/Azure console
2. For AWS: confirm tags are activated as Cost Allocation Tags in Billing Console
3. Check tag key format: GCP uses underscores (`pulumi_project`), not colons
4. Tags must have been present **while costs were incurred**. Retroactive
   tagging doesn't apply to historical billing data
