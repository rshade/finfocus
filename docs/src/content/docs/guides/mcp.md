---
title: Use FinFocus from an AI assistant (MCP)
description: Run FinFocus as a Model Context Protocol server so Claude Code, Claude Desktop, and other MCP clients can query projected and actual cloud costs.
---

## Overview

FinFocus has a built-in [Model Context Protocol](https://modelcontextprotocol.io)
(MCP) server. An MCP client, such as Claude Code or Claude Desktop, starts
FinFocus as a subprocess. It can then call the FinFocus commands as tools.
For example, it can calculate the projected cost of a Pulumi plan, fetch actual
spend, or list installed plugins. You don't need to install a separate server.

**Target Audience**: Developers and platform engineers using AI assistants

**Prerequisites**:

- [FinFocus CLI installed](../getting-started/installation.md) and on your `PATH`
- An MCP client, such as Claude Code, Claude Desktop, VS Code, Cursor, Codex,
  Gemini CLI, Devin Desktop, or Zed
- At least one cost plugin installed for non-zero results (`finfocus plugin list`)

**Estimated Time**: 5 minutes

---

## Entry points

The server has two entry points. They serve the same tools.

| Command                  | Use it when                                                   |
| ------------------------ | ------------------------------------------------------------- |
| `finfocus --mcp`         | The short form for MCP client configs. Serves over stdio      |
| `finfocus mcp-server`    | You need transport options (`--transport`, `--addr`)          |

```bash
# stdio (what MCP clients launch)
finfocus --mcp
finfocus mcp-server

# Streamable HTTP, loopback only by default
finfocus mcp-server --transport=http --addr=127.0.0.1:8080

# Non-loopback HTTP requires an explicit opt-in
finfocus mcp-server --transport=http --addr=0.0.0.0:8080 --allow-non-loopback
```

The server writes only MCP protocol messages to stdout. Logs go to the
FinFocus log file (`~/.finfocus/logs/finfocus.log` by default). Other
diagnostics go to stderr.

> **Note**: `finfocus --web` is a separate root-local flag that serves the
> browser-based cost dashboard on localhost. It's mutually exclusive with
> `--mcp`. The web UI adds no MCP tools and
> isn't reachable through the MCP server. See
> [CLI Commands Reference](../reference/cli-commands.md#root-command-entry-points).

## Claude Code

Register FinFocus as an MCP server:

```bash
claude mcp add finfocus -- finfocus --mcp
```

The equivalent command with the subcommand entry point:

```bash
claude mcp add finfocus -- finfocus mcp-server
```

Run `claude mcp list` to confirm that the server connects. Then ask something
like "What's the projected monthly cost of `plan.json`?"

## Claude Desktop

Add FinFocus to `claude_desktop_config.json`. On macOS the file is in
`~/Library/Application Support/Claude/`. On Windows it's in
`%APPDATA%\Claude\`. Claude Desktop doesn't use your shell `PATH`, so set
`command` to the absolute path of the `finfocus` binary (`which finfocus`).

```json
{
  "mcpServers": {
    "finfocus": {
      "command": "/path/to/finfocus",
      "args": ["--mcp"]
    }
  }
}
```

With the subcommand entry point:

```json
{
  "mcpServers": {
    "finfocus": {
      "command": "/path/to/finfocus",
      "args": ["mcp-server"]
    }
  }
}
```

Add an `"env"` object to point the server at a different FinFocus home.
One value is `"env": { "FINFOCUS_HOME": "/path/to/.finfocus" }`. Restart Claude
Desktop after you edit the file.

## Other MCP clients

Most MCP clients start a local server from a `command` and `args` entry in a
JSON or TOML file. The entries below were checked against each client's own
documentation in December 2026. Client settings change, so follow the linked
page if yours differs. If a client can't start `finfocus`, set `command` to the
absolute path that `which finfocus` prints. To use a different FinFocus home in
a JSON config, add an `env` entry such as
`"env": { "FINFOCUS_HOME": "/path/to/.finfocus" }` with an absolute path. Clients don't expand `~` inside these files.

### VS Code (GitHub Copilot)

Add FinFocus to `~/.copilot/mcp-config.json` for every workspace, or to
`.mcp.json` at the workspace root for one project. When `COPILOT_HOME` is set,
the file for every workspace is `$COPILOT_HOME/mcp-config.json` instead
([VS Code MCP configuration](https://code.visualstudio.com/docs/agents/reference/mcp-configuration)):

```json
{
  "mcpServers": {
    "finfocus": {
      "type": "stdio",
      "command": "finfocus",
      "args": ["--mcp"],
      "tools": ["*"]
    }
  }
}
```

<!-- vale ai-tells.ColonUsage = NO -->
Run `MCP: List Servers` to see the server, then ask for something that
uses a FinFocus tool and expand the tool call in the chat to confirm it ran.
<!-- vale ai-tells.ColonUsage = YES -->

### Cursor

Add FinFocus to `~/.cursor/mcp.json` for every project, or to
`.cursor/mcp.json` in one project
([Cursor MCP documentation](https://cursor.com/docs/context/mcp)):

```json
{
  "mcpServers": {
    "finfocus": {
      "type": "stdio",
      "command": "finfocus",
      "args": ["--mcp"]
    }
  }
}
```

Open **Customize** in the sidebar and check that the FinFocus server is
switched on. Its tools appear under **Available Tools**.

### Codex

Register FinFocus from the command line
([Codex MCP documentation](https://developers.openai.com/codex/mcp)):

```bash
codex mcp add finfocus -- finfocus --mcp
```

Or add it to `~/.codex/config.toml` (`.codex/config.toml` for a trusted
project):

```toml
[mcp_servers.finfocus]
command = "finfocus"
args = ["--mcp"]
env_vars = ["FINFOCUS_HOME", "PULUMI_HOME", "AWS_PROFILE", "AWS_REGION"]
```

Codex passes only a short list of variables, such as `HOME` and `PATH`, to the
server. Other variables from your shell, such as `FINFOCUS_HOME`,
`PULUMI_HOME`, or the cloud credentials your plugins read, reach FinFocus only
when `env_vars` lists them. Adjust the list in the example to the variables
you use, or set values directly with
`env = { FINFOCUS_HOME = "/path/to/.finfocus" }`. Run
`codex mcp list`, or `/mcp` inside Codex, to confirm the server.

### Gemini CLI

Register FinFocus for your user
([Gemini CLI MCP documentation](https://geminicli.com/docs/tools/mcp-server/)):

```bash
gemini mcp add -s user finfocus finfocus -- --mcp
```

Or add it to `~/.gemini/settings.json` (`.gemini/settings.json` for one
project):

```json
{
  "mcpServers": {
    "finfocus": {
      "command": "finfocus",
      "args": ["--mcp"]
    }
  }
}
```

Run `gemini mcp list`, or `/mcp` in a session, to see the connection status.
Gemini CLI connects local servers only in a trusted folder: run `gemini trust`
in the project first.

### Devin Desktop (formerly Windsurf)

Add FinFocus to `~/.config/devin/mcp_config.json` for your user, or to
`.devin/mcp_config.json` in one project
([Devin Desktop customizations](https://docs.devin.ai/desktop/devin-local/customizations)):

```json
{
  "mcpServers": {
    "finfocus": {
      "command": "finfocus",
      "args": ["--mcp"]
    }
  }
}
```

Open **Customize**, then **MCPs**, then **This computer** to see the server and
its status.

### Zed

Add FinFocus to `context_servers` in your Zed settings file, or use
**Settings**, **AI**, **MCP Servers**, **Add Server**. The settings file is
`~/.config/zed/settings.json` on macOS. On Linux it's
`$XDG_CONFIG_HOME/zed/settings.json` when `XDG_CONFIG_HOME` is set, and
`~/.config/zed/settings.json` otherwise. The `zed: open settings file` command
opens the right file on any system
([Zed MCP documentation](https://zed.dev/docs/ai/mcp)):

```json
{
  "context_servers": {
    "finfocus": {
      "command": "finfocus",
      "args": ["--mcp"]
    }
  }
}
```

A green dot next to the server in **MCP Servers** means it's running.

## The `implement-recommendations` prompt, resource, and instructions

Besides tools, the server offers one workflow for applying cost
recommendations to a Pulumi program. `finfocus --mcp`, `finfocus mcp-server`,
and the HTTP transport all serve it.

| MCP feature | Name | Content |
| --- | --- | --- |
| Prompt | `implement-recommendations` | A short message that points the agent at the playbook resource |
| Resource | `finfocus://skills/implement-recommendations` | The playbook, as `text/markdown` |
| Instructions | Sent with `initialize` | Names the prompt, the resource, and the `finfocus-cost-recommendations` tool |

The prompt takes four optional arguments:

| Argument | Meaning |
| --- | --- |
| `plan_path` | A saved `pulumi preview --json` file. When empty, the agent reads the current project |
| `min_monthly_savings` | Skip recommendations that save less than this per month |
| `action` | Comma-separated action types, such as `RIGHTSIZE,MODIFY` |
| `limit` | The most recommendations to work through, highest savings first |

In Claude Code, run the prompt as a slash command:

```text
/mcp__finfocus__implement-recommendations
```

The playbook has the agent fetch recommendations as JSON and open the
declaration that each recommendation's `location` gives. The agent checks the
change with `pulumi preview` on a scratch copy of the project, and edits only
the property that
`action_detail` gives. It then prices a second preview with
`finfocus cost projected` and reports each resource's `deltaMonthly` next to
the recommendation's `estimated_savings`. It asks before a replacement, a
delete, or an edit to a stateful resource. It doesn't run `pulumi up`,
dismiss or snooze a recommendation, or commit. When a recommendation has no
`location`, as in a YAML program, the agent asks you which declaration to
change instead of searching by name. Terraform recommendations are reported
without edits.

Assistants that don't use MCP can install the same playbook as the
`implement-recommendations` agent skill:

```bash
npx skills add rshade/finfocus -s implement-recommendations
```

The prompt and the resource don't add tools, and the tool list stays the same.

## Tracing a cost increase

To find the change behind a higher bill, an agent calls `finfocus-cost-blame`
with the `urn` of the resource, or with `from` and `to` for a window. The
result's `inflections` list each daily increase. Each cause has a
`classification`. For a `direct` cause, read `transitions` and
`primaryUpdate` to see what changed and which update made the change. Then
open the file at `location.file` and `location.line`, which are relative to
the project, to reach the declaration. A cause has a `location` only when
FinFocus could resolve one. Treat an `indirect` cause as a wiring link to
check, not as a proven cause. An `unattributed` cause gives an
`unattributedReason`. See the [`cost blame` command](../commands/cost-blame.md).

## How tools map to commands

Each tool is a FinFocus command. The tool name is the command path joined with
`-`, and the tool arguments are the command flags.

| Tool                            | CLI equivalent                  |
| ------------------------------- | ------------------------------- |
| `finfocus-cost-projected`       | `finfocus cost projected`       |
| `finfocus-policy-check`         | `finfocus policy check`         |
| `finfocus-cost-estimate`        | `finfocus cost estimate`        |
| `finfocus-cost-actual`          | `finfocus cost actual`          |
| `finfocus-cost-recommendations` | `finfocus cost recommendations` |
| `finfocus-cost-anomalies`       | `finfocus cost anomalies`       |
| `finfocus-cost-blame`           | `finfocus cost blame`           |
| `finfocus-cost-forecast`        | `finfocus cost forecast`        |
| `finfocus-cost-cluster`         | `finfocus cost cluster`         |
| `finfocus-cost-history-list`    | `finfocus cost history list`    |
| `finfocus-cost-history-view`    | `finfocus cost history view`    |
| `finfocus-cost-history-diff`    | `finfocus cost history diff`    |
| `finfocus-cost-history-export`  | `finfocus cost history export`  |
| `finfocus-cost-history-prune`   | `finfocus cost history prune`   |
| `finfocus-asset-export`         | `finfocus asset export`         |
| `finfocus-carbon-actual`        | `finfocus carbon actual`        |
| `finfocus-overview`             | `finfocus overview`             |
| `finfocus-plugin-list`          | `finfocus plugin list`          |
| `finfocus-plugin-validate`      | `finfocus plugin validate`      |
| `finfocus-plugin-registry-list` | `finfocus plugin registry list` |
| `finfocus-config-list`          | `finfocus config list`          |
| `finfocus-config-validate`      | `finfocus config validate`      |
| `finfocus-config-routes-list`   | `finfocus config routes list`   |
| `finfocus-config-init`          | `finfocus config init`          |
| `finfocus-analyzer-check`       | `finfocus analyzer check`       |
| `finfocus-analyzer-install`     | `finfocus analyzer install`     |
| `finfocus-analyzer-uninstall`   | `finfocus analyzer uninstall`   |
| `finfocus-logs`                 | `finfocus logs`                 |

The server lists the same tools to the client. To see the list without a client, run
`finfocus __schema --as=mcp`.

For example, this tool call runs
`finfocus cost projected --pulumi-json plan.json`:

```json
{
  "name": "finfocus-cost-projected",
  "arguments": { "pulumi-json": "/absolute/path/to/plan.json" }
}
```

The server runs in the directory where the client started it. Pass absolute
paths for file arguments such as `pulumi-json`.

### Output format

Tool calls return JSON by default. The server passes `--format json` on every
call, and each command then emits its JSON output. An explicit `output`
argument takes precedence. Pass `"output": "table"` to get the human table
instead. The same rule applies on the command line: `finfocus cost projected
--format json`, or setting `AGENT_MODE=1`, prints JSON unless you also pass
`--output`. Piping output alone doesn't switch it to JSON.

### Safety arguments

Every tool also accepts the agent-safety arguments:

- `dry-run`: report what a mutating command would do without changing
  anything. `finfocus-config-init` with `"dry-run": true` returns
  `{"action": "would_create", ...}` and writes no file.
- `yes`: approve a confirmation-gated operation. The server never approves on
  the client's behalf. `finfocus-cost-history-prune` asks before it deletes
  snapshots. A call that would delete any fails with `prune cancelled` unless
  it passes `yes` or `force`. Run it with `"dry-run": true` first to see what
  it would delete. `finfocus-overview` treats `yes` as permission to run
  `pulumi preview` when you pass no plan file, which can take minutes and holds
  up other calls until it finishes. The other confirmation-gated commands are
  CLI-only: they take positional arguments, such as
  `cost recommendations dismiss <id>`, or are excluded, such as
  `cost history collect`.
- `idempotency-key`: a retry-deduplication key. The server generates one when
  you omit it.

A failed call returns the FinFocus error envelope as JSON, with `isError`
set. For example: `{"error_code": "validation_error", "message": "..."}`.

<a id="commands-that-are-not-tools"></a>

## Commands that aren't tools

These commands are never exposed as tools:

| Command            | Reason                                                              |
| ------------------ | ------------------------------------------------------------------- |
| `finfocus` (root)  | Opens the interactive overview dashboard. Use `finfocus-overview`   |
| `analyzer serve`   | Long-running Pulumi handshake that would block the server           |
| `cost history collect` | Runs for minutes (one stack export and pricing pass per version) and would stall the server |
| `cost history collect-daily` | Runs for minutes (one actual-cost pricing pass over the stack) and would stall the server |
| `cost push`        | Writes tags and annotations to Pulumi Cloud. Run it yourself or from a workflow |
| `setup`            | Interactive first-run wizard                                        |
| `plugin init`      | Scaffolds a plugin project: a developer action, not a query         |
| `plugin upgrade`   | Rewrites a plugin project's source: a developer action, not a query |
| `help` and command groups | `help`, `cost`, `plugin`, `config`, and other groups only print usage |
| Positional-arg commands | For example `plugin install <name>`, `config set <key> <value>`, and `cost recommendations dismiss <id>`. MCP tool calls can pass flags only |

The `finfocus-overview` and `finfocus-cost-actual` tools save the
[billed days they fetch](./user-guide.md#billed-days-saved-automatically), as the
commands do. Messages about saving go to the server's stderr, never to the tool
result.

Calling an excluded command's tool name fails the same way as any unknown
tool. The excluded commands still appear in `finfocus --help`.

## Migrating from `finfocus-mcp`

The standalone `finfocus-mcp` server (formerly `pulumicost-mcp`) has been
retired and is superseded by the built-in server. It had hand-written tools
that called the CLI. The built-in server exposes the CLI
directly, and its tools match each FinFocus release. Replace the old
server entry in your MCP client configuration with `finfocus --mcp`. The old
tools map to built-in tools as follows:

| Old `finfocus-mcp` tool                | Built-in tool                                                                     |
| ------------------------------------ | --------------------------------------------------------------------------------- |
| `analyze_projected_cost`             | `finfocus-cost-projected`                                                         |
| `get_actual_cost`                    | `finfocus-cost-actual`                                                            |
| `analyze_resource_cost`              | `finfocus-cost-projected` with `filter`                                           |
| `query_cost_by_tags`                 | `finfocus-cost-actual` with `filter` (`tag:k=v`) or `group-by` (`tag:k=v`)        |
| `analyze_stack`                      | `finfocus-overview`                                                               |
| `compare_costs`                      | Partial: `finfocus-overview` (projected versus actual delta)                      |
| `list_plugins`                       | `finfocus-plugin-list`                                                            |
| `get_plugin_info`                    | `finfocus plugin inspect` (CLI only: it takes positional arguments)               |
| `validate_plugin` / `health_check`   | `finfocus-plugin-validate`                                                        |
| `get_recommendations`                | `finfocus-cost-recommendations`                                                   |
| `track_budget`                       | `budgets` in `finfocus-overview` JSON, or `finfocus-cost-projected` with `exit-on-threshold` |
| `detect_anomalies`                   | `finfocus-cost-anomalies` (`method: drift` rows, `method: robust-median` day-spike rows when a stored daily series qualifies, or `method: vendor` rows a plugin reports) |
| `forecast_costs`                     | `finfocus-cost-forecast`                                                          |

`finfocus-cost-anomalies` returns the same rows as the command. A `method`
value is `drift` (the overview's monthly run-rate comparison),
`robust-median` (the resource's most recent complete UTC day against the median of
its own earlier days), or `vendor` (an anomaly a plugin reports).

The statistical method needs at least 14 earlier daily points in one
currency. The median leaves out the observation day. A row is emitted when
the absolute modified z-score, `0.6745 * (observed - median) / MAD`, reaches
3.5. Severity stays `warning`, and neither the 14-day minimum nor
the 3.5 cutoff is a config key. A flat series (MAD of 0) emits no statistical
row, so the drift row remains: that hole is documented rather than covered by a
second threshold. Missing days are gaps, never zeros, and currencies are never
pooled into one median.

A `vendor` row is an anomaly a plugin's vendor detected, read from an
`ANOMALY` recommendation with its typed detail. Its `baseline` and `observed`
are the vendor's expected and observed totals over the vendor's window, and the
vendor's own deviation is under `vendor` in its own unit, never money. Each
resource gets one row, in this order of preference: `robust-median`, the
strongest vendor anomaly, `drift`. Vendor anomalies that weren't listed stay in
`alsoFlagged`, and those without a resource in the stack are in
`outsideStack`. When a plugin's recommendations call fails, the tool still
returns FinFocus's own rows with `vendor.unavailable` set.

## Documentation from Context7

The FinFocus MCP server runs commands. It doesn't serve the FinFocus
documentation. The FinFocus repository has a `context7.json` file at its root
that sets how [Context7](https://context7.com) indexes these docs.
The Context7 library ID is `/rshade/finfocus`. An assistant that has the
Context7 MCP server configured can fetch current FinFocus docs by that ID
instead of answering from its training data.

The file covers the pages on this site except the testing guides, the
navigation pages, and the contributor pages.

## Troubleshooting

**To stop the server**, close its stdin or send `SIGINT` or `SIGTERM`. A
signal drains the server and exits with status 0.

**The server exits immediately with a version error.** The MCP handshake
requires a real build version. Use a released binary or `make build`. A plain
`go build` without the version `ldflags` reports a placeholder version.

**Cost tools return `$0.00`.** No installed plugin prices the resources. Run
`finfocus plugin list` and install a plugin (`finfocus plugin install <name>`).

**A tool reports `no Pulumi project found`.** The tool auto-detects the Pulumi
project from the server's working directory. Pass an explicit input such as
`pulumi-json` or `pulumi-state` with an absolute path.

**To inspect the server interactively**, run `make inspect` from a FinFocus
checkout. It opens the MCP Inspector against `bin/finfocus --mcp`.
