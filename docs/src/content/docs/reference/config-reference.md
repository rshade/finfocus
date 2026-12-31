---
title: Configuration Reference
description: Configuration options for FinFocus Core
layout: docs
---

FinFocus is configured via a configuration file (default:
`~/.finfocus/config.hujson`) and environment variables.

## File Format

The configuration file is HuJSON: JSON with comments and trailing commas.
`config set` and the dashboard Config page write `config.hujson`. A legacy
`config.yaml` is still read. The next save of that tier writes the HuJSON
sibling and leaves the YAML file in place. Examples below show the keys. The
on-disk file uses JSON syntax.

```yaml
output:
  default_format: table # table, json, ndjson
  precision: 2

logging:
  level: info # debug, info, warn, error

plugin_dir: ~/.finfocus/plugins
```

## Configuration Resolution

FinFocus uses a two-tier configuration system where project-local settings
override user-global defaults.

### Two-Tier Configuration

| Tier | Location | Purpose |
| --- | --- | --- |
| **Project-local** | `$PULUMI_PROJECT/.finfocus/config.hujson` | Project-specific budgets, output preferences, plugin config |
| **User-global** | `~/.finfocus/config.hujson` | Shared defaults across all projects |

### Project-Local Directory Structure

When a Pulumi project is detected, FinFocus creates a `.finfocus/` directory
alongside `Pulumi.yaml`:

```text
my-pulumi-project/
├── Pulumi.yaml
├── .finfocus/
│   ├── .gitignore       # Auto-generated, protects user-specific data
│   ├── config.hujson    # Project budgets, output prefs
│   └── dismissed.json   # Per-project recommendation dismissals
```

### Resolution Precedence

**Project-specific settings** (config, dismissals) are resolved in this order:

1. `--project-dir` flag (explicit override)
2. `FINFOCUS_PROJECT_DIR` environment variable
3. Walk up from CWD to find `Pulumi.yaml`, then use `$PROJECT/.finfocus/`
4. Fall back to `~/.finfocus/` (backward compatible)

**Global resources** (plugins, cache, logs) are resolved separately:

1. `FINFOCUS_HOME` environment variable
2. `PULUMI_HOME/finfocus`
3. `~/.finfocus/`

### Config Merge Behavior

Project `config.hujson` overrides global `config.hujson` at the **top-level key**
level (shallow merge). Keys absent in the project config inherit from global
defaults.

For example, if the global config defines `output` and `logging` sections, and
the project config only defines `output`, the project `output` section replaces
the global one entirely while `logging` is inherited from the global config.

```yaml
# ~/.finfocus/config.hujson (global)
output:
  default_format: table
  precision: 2
logging:
  level: info

# my-project/.finfocus/config.hujson (project)
output:
  default_format: json
  precision: 4

# Effective config: output from project, logging from global
```

Environment variables such as `FINFOCUS_OUTPUT_FORMAT`, `FINFOCUS_LOG_LEVEL`,
`FINFOCUS_CACHE_TTL`, and `FINFOCUS_PLUGIN_<NAME>_<KEY>` apply after the merge,
so they override both the project and the global file. A section the project
file replaces doesn't hide them.

A `FINFOCUS_PLUGIN_<NAME>_<KEY>` variable belongs to the plugin whose name it
starts with, in upper case with each `-` written as `_`. Spell each plugin the
same way in both files, using its install name. `custom_billing` in one file
and `custom-billing` in the other share one prefix, and the variable then
matches neither. Each command prints a warning on stderr that lists the
variable or key and the files. `finfocus config validate` reports them as
errors and exits 2. A variable that doesn't match any installed, catalog, or
configured plugin gets the same warning. FinFocus reports these and doesn't
guess which plugin you meant.

## Sections

### Output

- `default_format`: The default output format for commands.
- `precision`: Number of decimal places for cost values.

### Logging

- `level`: The verbosity of logs.

### Plugin Directory

- `plugin_dir`: Top-level key that overrides the computed plugin installation directory.
  Equivalent to setting the `FINFOCUS_PLUGIN_DIR` environment variable (the environment variable takes precedence).
  Example: `plugin_dir: /opt/finfocus/plugins`
- It's read from the global `config.hujson` only. A project `config.hujson`
  ignores it. `config set` and `config get` don't accept it, so edit the file.
- It isn't part of the `plugins` object. `plugins.<name>` holds settings for
  the plugin called `<name>`, so a `plugins.dir` key names a plugin `dir`. A
  path string there fails `config validate`, and a load can leave the settings
  that were read before the error in place.

### ESC

Pulumi ESC can supply plugin process environment variables. The section is
top-level. It doesn't live under `plugins.<name>`, because that object is
injected into the plugin process.

```json
{
  "esc": {
    "environments": ["billing/aws-readonly@stable"],
    "plugins": {
      "vantage": {
        "environments": ["billing/vantage"],
        "variables": ["VANTAGE_TOKEN"]
      }
    }
  }
}
```

| Key | Kind | Meaning |
| --- | --- | --- |
| `esc.environments` | String list | References used for every plugin. Replaces the stack's ESC imports. |
| `esc.plugins.<name>.environments` | String list | References for that plugin. Replaces `esc.environments` and the stack imports. |
| `esc.plugins.<name>.variables` | String list | Extra variable names that plugin may receive from ESC. |
| `esc.plugins.<name>.credentials` | Map | Credential names the plugin reads from a call, each with the ESC variable for it. Lets stacks with different credentials [share one process](../guides/esc-credentials.md#share-one-plugin-process-between-stacks). Edit it in the file: `config set` doesn't accept it. |

A missing `environments` key means "no preference": FinFocus uses the stack
imports. An empty list (`[]`) turns ESC off for what that key covers. A
per-plugin empty list disables ESC for that plugin only. An empty global list
disables ESC for every plugin that doesn't set its own list.

A project `esc` section replaces the global `esc` section as a whole, the
same way every other top-level section merges. Keys under `esc` aren't
secrets. `config get` and the Config page show the references and the
variable names. Messages about `credentials` never repeat an entry.

`config set` takes a comma-separated list:

```bash
finfocus config set esc.environments 'billing/aws-readonly@stable,shared/tags'
finfocus config set esc.plugins.vantage.variables 'VANTAGE_TOKEN'
finfocus config set esc.environments ''
```

The empty string writes `[]`, which disables ESC. There is no unset command.
Delete the key from the file, or remove it on the Config page, to return to
`not set`.

Every command except the `config` commands rejects a bad value with exit
code 2 before a plugin starts. `config validate` reports it. Validation doesn't
contact Pulumi Cloud.

| Problem | Message |
| --- | --- |
| Malformed reference | `esc.environments[0]: invalid ESC environment reference "a//b": empty segment` |
| Bad variable name | `esc.plugins.vantage.variables[1]: invalid environment variable name "1BAD"` |
| Reserved variable | `esc.plugins.vantage.variables[0]: FINFOCUS_PLUGIN_PORT is reserved for plugin startup` |
| Bad credential name | `esc.plugins.aws-ce.credentials: a credential name must start with a letter, ...` |
| Bad credential variable | `esc.plugins.aws-ce.credentials: every value must be an environment variable name` |
| Reserved credential variable | `esc.plugins.aws-ce.credentials: a value names a variable reserved for plugin startup` |
| Unknown plugin | `esc.plugins.foo: no plugin named "foo" is installed` (warning) |
| Wrong JSON type | The usual type-mismatch error for `esc.environments` |

`config set` still accepts a replacement while the file contains a bad
reference, so the value can be repaired. `config validate` keeps reporting
that error until the file is valid. See
[Pulumi ESC credentials](../guides/esc-credentials.md).

### Cache

Configure the BoltDB-backed cost calculation cache.

- `enabled`: Master switch for caching. Set to `true` to enable. Default: `false`.
- `ttl_seconds`: Seconds until a cached entry expires. `0` disables expiration.
  Default: `3600` (1 hour).
- `directory`: Explicit path for the cache database file. When empty, auto-resolves
  to the project `.finfocus/` directory or `~/.finfocus/cache/`.
- `lru_enabled`: Put an in-memory LRU in front of BoltDB. Default: `false`.
  `FINFOCUS_CACHE_LRU_ENABLED` overrides this value.
- `lru_max_items`: How many entries the memory tier keeps. `0` uses 256.
  `FINFOCUS_CACHE_LRU_MAX_ITEMS` overrides this value. A negative value is ignored.

### Scoring

Configure the optional recommendation scoring step. It's off by default and adds no network activity of its own. The
scorer is a plugin. See the [Recommendation Scoring Guide](../guides/recommendation-scoring.md) for behavior and data
handling.

- `scoring.enabled`: Turn scoring on. Default: `false`.
- `scoring.plugin`: Name of the scorer plugin. Required when enabled.
- `scoring.identifier_mode`: How resource ids and names reach the scorer: `pseudonymized` (default), `omitted` or `raw`.
- `scoring.field_allowlist`: Recommendation fields sent to the scorer. Empty sends all. Valid names: `category`,
  `action_type`, `resource`, `impact`, `priority`, `confidence_score`, `description`, `reasoning`, `source`,
  `created_at`, `metadata`, `action_detail`, `primary_reason`, `secondary_reasons`, `pricing_category`,
  `spot_interruption_risk_score`, `support_lifecycle`, `vulnerabilities` (the last two also need `resource`).
- `scoring.timeout_seconds`: Timeout for each scorer call. Default: `30`.
- `scoring.needs_review.risk`, `scoring.needs_review.false_positive`, `scoring.needs_review.insufficient_evidence`:
  Thresholds (0 to 1) for the needs-review marker. Defaults: `0.3`, `0.3`, `0.5`.
- `scoring.needs_review.dead_band`: Band around each threshold that's still flagged. Default: `0.1`.

### Resource History

Configure the BoltDB-backed resource history store that tracks cloud resource
identity across replacements and deletions. The history store enables accurate
full-month cost reporting by remembering all cloud IDs a resource has ever had.

> **Important**: Unlike the cache, the history database contains persistent data
> that can't be regenerated. Deleting `history.db` causes accuracy degradation
> for past billing periods.

| Option | Type | Default | Variable | Description |
| --- | --- | --- | --- | --- |
| `cost.history.enabled` | `bool` | `true` | `FINFOCUS_HISTORY_ENABLED` | Master switch for resource history tracking and for the [billed days commands save on their own](../guides/user-guide.md#billed-days-saved-automatically). When off, all history operations are no-ops and commands fall back to current-state-only behavior. |
| `cost.history.retention_days` | int | `90` | `FINFOCUS_HISTORY_RETENTION_DAYS` | Days before stale entries are removed. Entries with `LastSeen` older than this window are cleaned up on startup. |
| `cost.history.directory` | string | `<FinFocus home>/history` | `FINFOCUS_HISTORY_DIR` | History database directory. |
| `cost.history.pulumi_cloud.enabled` | `bool` or string enum | `false` | None | Import Pulumi Cloud resource identities: `false` disables requests, `auto` falls back to local history, `true` requires a complete import. Requires `cost.history.enabled`. |

The history directory resolves in this order: `FINFOCUS_HISTORY_DIR`, then
`cost.history.directory`, then `<FinFocus home>/history`. FinFocus home is
`FINFOCUS_HOME`, then `$PULUMI_HOME/finfocus`, then `~/.finfocus` (or
`./.finfocus` when no home directory can be found). When `FINFOCUS_HOME` and
`PULUMI_HOME` are unset, the directory is `~/.finfocus/history`.

FinFocus ignores a project-level `cost.history.directory` and logs a warning
when it's absolute, contains `..`, or resolves outside the project (for
example through a symlink), or when it holds a history database file that's a symlink, because a cloned repository
controls that file. The global config value and `FINFOCUS_HISTORY_DIR` are
trusted.

Retention follows that directory. `cost.history.retention_days` and the
`cost.history.retention` limits in a project file apply only when that file
sets `cost.history.directory` and the directory stays inside the project.
The default directory and `FINFOCUS_HISTORY_DIR` follow the global file.
`FINFOCUS_HISTORY_RETENTION_DAYS` still overrides `retention_days`. When
FinFocus ignores a project retention setting, it logs the key and no value.
This covers cleanup of `history.db`, pruning after `cost history collect`,
and age pruning of daily actuals, including `collect-daily`. `cost history
prune` uses the limits on the command. A project that sets retention while
history stays in the global directory, which is common in CI, no longer
prunes that directory. Move the setting to the global file, or set
`cost.history.directory` inside the project. A project directory starts empty:
FinFocus doesn't move existing history into it. An unset `retention_days` is
then 90, not the global value.

`cost.history.pulumi_cloud.enabled` accepts YAML/JSON booleans `false` and
`true`, or strings `"false"`, `"auto"`, and `"true"`. Other values are rejected.
Both global and project configuration may set it. `config get` and the Config
page display string values, and `config set` and the Config page save strings.

```bash
finfocus config set cost.history.pulumi_cloud.enabled auto
finfocus config get cost.history.pulumi_cloud.enabled
```

The dashboard Config page provides an editable enum row for
`cost.history.pulumi_cloud.enabled` with the three choices and default `false`.
Overview and web cost views use stored history. They never import from Cloud.
See the [Resource History Guide](../guides/resource-history.md#pulumi-cloud-update-history-opt-in)
for import behavior and observation limits.

Pulumi Cloud credentials come from the Pulumi CLI login or
`PULUMI_ACCESS_TOKEN`. FinFocus has no token config key. An environment token override
for a project's `backend.url` requires `PULUMI_BACKEND_URL` to explicitly select
that backend. Without it, only the token saved for that URL is used.

#### Example: History Configuration

```yaml
cost:
  history:
    enabled: true
    retention_days: 90
    directory: ""  # FINFOCUS_HISTORY_DIR, else <FinFocus home>/history
    pulumi_cloud:
      enabled: auto  # false (default), auto, or true
```

### Cost Allocation

Configure tag-based cost attribution for resources that lack direct billing
identity. This is a Layer 2 feature: the configuration is validated and stored,
but the tag-based query logic is deferred to a future milestone.

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `cost.allocation.enabled` | `bool` | `false` | Reserved for tag-based cost attribution. The configuration is validated and stored now. Tag-based queries aren't applied yet. |
| `cost.allocation.tags` | string list | `[]` | Tag keys that will be used for billing API queries (e.g., `pulumi:project`, `aws:createdBy`). Each key must be non-empty and at most 128 characters. Validated on load but not yet applied for attribution. |

#### Example: Allocation Configuration

```yaml
cost:
  allocation:
    enabled: true
    tags:
      - "pulumi:project"
      - "aws:createdBy"
      - "team"
```

### Cost & Budgets

Configure budget limits, alerts, and cost calculation preferences.

#### `cost.terraform.include_workspace`

Boolean, default `false`. When true, Terraform history identity includes the
workspace name from `terraform workspace show` (or `tofu`). When false,
FinFocus doesn't ask for the workspace and uses the stack name `unscoped`.
The setting doesn't change a Pulumi history key.

#### `cost.profile`

Default workload hint for projected cost and recommendations. Accepted values
are `dev`, `development`, `prod`, `production`, `burst`, and `default`.
An omitted field means no preference. An empty value is a configuration
error. `default` is the same as no preference. `--profile` and `FINFOCUS_PROFILE` override this field for one
run and don't rewrite the file. `cost actual` and `cost history collect`
accept the flag so a bad value fails early, and they don't send the hint.

#### `cost.projected.basis`

Sets the source of a projected monthly amount: `list` (the default) or
`billed`. With `billed`, an existing resource that the plan leaves unchanged
takes its rate from its own bill instead of list price. See
[Projected basis](../cost-calculations.md#projected-basis) for which
resources qualify. `cost projected`, `cost forecast`, `overview`,
`cost push`, and `finfocus --web` read it, and their `--basis` flag
overrides it for one run. Other commands always use list price. Any other
value is a configuration error: `config validate` reports it, and every
`cost` command exits 2 until you fix it.

```json
{
  "cost": {
    "projected": { "basis": "billed" }
  }
}
```

#### Hierarchical Budget Configuration

The `cost.budgets` section supports hierarchical scoping with `global`, `providers`, `tags`, and `types` sections.

#### `cost.budgets.global`

Global budget applied to all resources.

| Option              | Type    | Default   | Description                                                                        |
| ------------------- | ------- | --------- | ---------------------------------------------------------------------------------- |
| `amount`            | number  | -         | **Required**. The budget limit amount.                                             |
| `currency`          | string  | `USD`     | ISO 4217 currency code.                                                            |
| `period`            | string  | `monthly` | Budget period (daily, weekly, monthly, yearly).                                    |
| `alerts`            | list    | `[]`      | List of alert definitions.                                                         |
| `exit_on_threshold` | boolean | `false`   | Whether to exit CI/CD when the budget threshold is reached (global and per-scope). |
| `exit_code`         | number  | 1         | Exit code when budget exceeded (CI/CD integration). Use 0 to only warn.            |

#### `cost.budgets.providers`

Per-provider budgets for multi-cloud cost control.

| Option                | Type   | Default         | Description                                           |
| --------------------- | ------ | --------------- | ----------------------------------------------------- |
| `<provider>`          | object | -               | Provider name (`aws`, `gcp`, azure) with budget settings. |
| `<provider>.amount`   | number | -               | **Required**. Provider budget limit.                  |
| `<provider>.currency` | string | Global currency | Must match global budget currency.                    |

#### `cost.budgets.tags`

Tag-based budgets for team/project cost allocation.

| Option     | Type   | Default         | Description                                         |
| ---------- | ------ | --------------- | --------------------------------------------------- |
| `selector` | string | -               | **Required**. Tag pattern (`key:value` or `key:*`). |
| `priority` | number | 0               | Priority for overlapping tags (higher wins).        |
| `amount`   | number | -               | **Required**. Budget limit for the tag.             |
| `currency` | string | Global currency | Must match global budget currency.                  |

#### `cost.budgets.types`

Per-resource-type budgets for category control.

| Option            | Type   | Default         | Description                                                    |
| ----------------- | ------ | --------------- | -------------------------------------------------------------- |
| `<type>`          | object | -               | Resource type, in full or short form (`aws:ec2/instance`).     |
| `<type>.amount`   | number | -               | **Required**. Type budget limit.                               |
| `<type>.currency` | string | Global currency | Must match global budget currency.                             |

#### `cost.budgets.alerts` (within any scope)

| Option      | Type   | Default  | Description                                                        |
| ----------- | ------ | -------- | ------------------------------------------------------------------ |
| `threshold`     | number | -        | **Required**. Percentage of budget (1-100) to trigger alert.       |
| `type`          | string | `actual` | Trigger on `actual` (historical) or `forecasted` (projected) cost. |
| `notifications` | list   | `[]`     | Destinations notified when the threshold is exceeded (see below).  |

#### `cost.budgets.<scope>.alerts[].notifications`

Each destination is sent only in runs with `--notify` or `FINFOCUS_NOTIFY=true`.

| Option    | Type   | Default | Description                                                                        |
| --------- | ------ | ------- | ---------------------------------------------------------------------------------- |
| `type`    | string | -       | **Required**. `slack` (incoming webhook) or `webhook` (generic HTTPS endpoint).    |
| `url`     | string | -       | **Required**. `https://` URL with a host, or `${FINFOCUS_NOTIFY_*}` references.    |
| `channel` | string | -       | Slack only. Channel override sent with the message.                                |
| `method`  | string | `POST`  | Webhook only. `POST` or `PUT`.                                                     |
| `headers` | object | -       | Webhook only. Extra request headers. Values may use `${FINFOCUS_NOTIFY_*}`.        |

Only variables named `FINFOCUS_NOTIFY_*` expand, and only in the global config.
A project config destination must use literal values. Validation rejects any
`${...}` there. `config get` and `config list` show `url` and header values as
`[REDACTED]` unless the value is a single `${NAME}` reference. See
[Budget Notifications](../guides/budgets.md#budget-notifications).

#### Example: Scoped Budget Configuration

```yaml
cost:
  budgets:
    global:
      amount: 10000.00
      currency: USD
      period: monthly
      exit_code: 2
      alerts:
        - threshold: 80
          type: actual
    providers:
      aws:
        amount: 5000.00
      gcp:
        amount: 3000.00
    tags:
      - selector: 'team:platform'
        priority: 100
        amount: 3000.00
      - selector: 'env:prod'
        priority: 50
        amount: 5000.00
    types:
      'aws:ec2/instance:Instance':
        amount: 2000.00
      'aws:rds/instance:Instance':
        amount: 3000.00
```

See [Budget Configuration Guide](../guides/budgets.md) for detailed usage.

## JSON Schema Validation

For IDE autocompletion (VS Code, JetBrains), add this comment to the top of
`config.hujson`:

```jsonc
// yaml-language-server: $schema=https://finfocus.dev/schemas/config.json
```

A legacy `config.yaml` can keep the same schema comment with a leading `#`.
