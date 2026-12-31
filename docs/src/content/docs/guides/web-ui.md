---
title: "Use the browser dashboard"
description: "Launch FinFocus locally and explore overview, actual costs, recommendations, and what-if estimates in your browser."
layout: "docs"
---

`finfocus --web` serves the overview, actual-cost, recommendations, and what-if
estimate experiences as a local web page. It uses the same engine, plugin
routing, calculations, filtering, sorting, formatting, and recommendation
scoring as the CLI and terminal UI, so the browser shows the same numbers.

This guide covers the common tasks. For every flag, view, and status code, see
the [Web UI reference](../reference/web-ui.md). For the reasons behind the server's
design, see [Web UI design](../architecture/web-ui.md).

## Before you begin

- Install the plugins your resources need (`finfocus plugin list` shows what's
  installed). The browser adds no pricing of its own.
- Have a Pulumi project, or exported Pulumi preview or state files. Terraform
  state isn't supported by the browser dashboard.
- Use a browser on the same machine that runs `finfocus`. The server listens
  only on `127.0.0.1` and has no option to listen on another interface.

## Open the dashboard for a Pulumi project

Run FinFocus from the directory that contains your Pulumi program:

```bash
cd <your-pulumi-project>
finfocus --web
```

FinFocus detects the project, the current stack, and its state the same way
`finfocus overview` does. It prints the session URL on stdout and opens your
default browser on it. The page fills in progressively while plugins answer.
The URL contains a session token, so keep it private.

To use a stack other than the current one, add `--stack`:

```bash
finfocus --web --stack dev
```

`--project-dir` still controls only configuration resolution. Source detection
always starts from the working directory.

## Open several stacks

With one stack, the header shows it as one tab, so you can always see
which stack's costs are on screen. That's the stack `--stack` names, or the
workspace's selected stack (`pulumi stack select`) when you leave `--stack`
out. A plan or state file and Terraform don't show a tab.

To open several stacks in one page, give `--stack` a list:

```bash
finfocus --web --stack dev,prod
```

You can also repeat the flag: `--stack dev --stack prod`. The page shows a tab
for each stack, in the order you gave, and the selected tab is the one you
are looking at. Select a tab with the mouse, or focus the tab bar and use `Left`,
`Right`, `Home`, and `End`. Each tab has its own Overview, Cost,
Recommendations, and every other view, and nothing is added up across stacks.

A stack loads when you first open its tab, so a list of five stacks doesn't
start five sets of plugins at once. Its tab says `loading` until the stack is
priced, even after you move to another tab, and the word clears when it's
done. Returning to a tab shows what it already loaded.

If a stack fails to load, its tab says `failed` and its view shows the same
message a single stack would. The other tabs keep working. Restart the
dashboard to retry a failed stack.

Every name must be a stack of the project in the working directory. An unknown
name stops the command with exit code 2 and lists the stacks the project has. A
list needs the project's own stacks, so it can't be combined with
`--pulumi-json` or `--pulumi-state`.

### Compare two stacks

With two or more stacks, the header has a **Compare** link. It shows why two
stacks cost different amounts:

1. Choose **Compare**, and then pick the two stacks. The first is the stack
   whose tab is selected.
2. If a stack isn't loaded, choose **Load**. The comparison appears when both
   stacks are ready. A locked or failed stack links to its Overview instead.
3. Read the two totals, the gap, and the ratio, and then the resources both
   stacks have, with the largest difference first.

Resources that only one stack has are in their own lists. So are resources
without a price, which the totals leave out. Comparing doesn't change the
selected tab.

The view compares projected monthly list prices, like
[`finfocus cost compare`](../reference/cli-commands.md#cost-compare). The command
prices deployed state, so the two differ while a stack's tab shows a preview.
To compare actual cost, use the command.

## Explore saved cost history

Open **Cost** and scroll to **Cost history**. Apply a date range or currency
to choose which saved checkpoints to load. Use the chart's zoom, pan, and
reset buttons to explore those checkpoints.

Select **Provider series** to show provider lines and **Budget thresholds**
to toggle the configured thresholds. The legend names the visible lines.
Select a chart marker or its deployment button to read the annotation and
compare the deployment with the preceding checkpoint. The **Compare from**
and **Compare to** fields also let you choose the two checkpoints directly.

## Run without opening a browser

On a machine with no graphical browser, or when you want to choose the browser
yourself, suppress the automatic open:

```bash
finfocus --web --no-browser
```

Open the printed `http://127.0.0.1:<port>/?token=<token>` URL yourself. If
FinFocus can't start a browser, it logs a warning and keeps serving, so the
printed URL still works.

## Pin the port

The operating system picks a free port unless you set one:

```bash
finfocus --web --port 8484
```

A port that's already in use stops the launch with an error naming the port.
Pick another port, or omit `--port`.

## Use exported Pulumi files

When you generate sources yourself, for example in a script, pass them
explicitly:

```bash
pulumi stack export > state.json
pulumi preview --json > plan.json
finfocus --web --pulumi-state state.json --pulumi-json plan.json
```

An explicit source takes precedence over auto-detection. A preview file also
loads by itself outside a Pulumi project:

```bash
finfocus --web --pulumi-json plan.json
```

Inside a detected project, a preview-only launch still exports the project's
current state for the overview. Pass `--pulumi-state` to supply that state
yourself.

## Narrow the data

The companion flags work as they do on `finfocus overview`:

```bash
# Actual costs for September (YYYY-MM-DD or RFC3339)
finfocus --web --from 2026-09-01 --to 2026-09-30

# Query one installed plugin only
finfocus --web --adapter aws-public

# Only AWS resources
finfocus --web --filter provider=aws
```

Outside a Pulumi or Terraform project, the dashboard opens a CloudFormation,
Bicep, Helm, or Kustomize project when an installed plugin can read its format.
FinFocus recognizes a CloudFormation template by its `AWSTemplateFormatVersion`
line or its `AWS::Serverless-2016-10-31` transform. If a template has neither,
add `AWSTemplateFormatVersion: "2010-09-09"` to it.

Some templates need a value that the files don't hold. Pass it with
`--parse-option key=value`, as on `finfocus cost projected`:

```bash
# A CloudFormation template whose resources need a region
finfocus --web --parse-option parameters.AWS::Region=us-east-1
```

If the project can't be read, the page says so and the terminal shows the
reason.

What-If, Recommendations, and Forecast use the resources in the template.
**Actual Costs** is usually empty, because a template doesn't say what's
deployed.

These flags are valid only together with `--web`, and only on the root
`finfocus` command. Sources and dates are fixed for the session and can't be
changed from the page. Restart the session to change them. The only file the
page reads is the optional spend CSV on the Forecast view.

## Unlock an encrypted stack

If the stack uses a passphrase secrets provider, the overview opens an
**Encrypted stack** dialog. Enter the passphrase and choose **Unlock**. A wrong
passphrase shows an inline error and lets you try again.

With several stacks, each encrypted stack asks for its own passphrase in its
own tab, marked `locked`. Unlocking one stack doesn't unlock another. If you
switch to a locked stack from another view, such as Cost, a notice above the
view links to that stack's Overview, where the prompt appears. A stack that
failed to load shows the same kind of notice.

FinFocus hands the passphrase only to the `pulumi` subprocess environment. It
never puts it in a response, an event, or a log line, and never saves it.

## Preview pending changes

When the session starts from state only, choose **Run preview** in the overview
to run `pulumi preview` on demand, like the `p` key in the terminal UI. The
overview shows the elapsed time and updates pending changes when the preview
finishes. Only one preview runs at a time. A resource's detail panel lists its
dependents under **Blast radius**. After the preview it includes the
dependents the plan creates, changes, or deletes. The terminal
[overview](../commands/overview.md#blast-radius) shows the same section.

The **Blast radius** table keeps its summary and column headings in view while
a long list scrolls, and it fits a narrow window without scrolling sideways.
The Status column spells out `new`, `deleting`, `replacing`, `updating` and
`component`, so no state depends on color. Each dependent is a link: press
`Enter` on it (reach it with `Tab`) to open that resource's detail, then choose
**Back to** the earlier resource, or **Close detail** to return to the row you
started from.

There is no general refresh. To fetch fresh actual costs, stop the session and
launch it again.

## Choose a What-If resource

The What-If picker hides Pulumi provider and stack bookkeeping by default.
It also hides resources confirmed non-billable by available, agreeing plugin
pricing metadata. **Show all resources** restores the complete safe source list,
within your launch filters. An eligible selected resource and its unsaved edits
stay selected when you toggle it, provided the source properties are unchanged.
If a preview changes those properties during the toggle, What-If reloads the
editor and baseline from the updated source. A failed resource-list refresh
shows a separate error and preserves the current estimate.

Zero baseline, zero rate, or zero actual spend doesn't establish non-billability.
Unsupported resources, missing region or SKU, pricing errors, and unknown
billability remain available for estimation. Metadata is used only when already
available for the effective pricing providers. Listing resources never triggers
new pricing probes. A positive projected baseline helps choose the initial
resource without affecting which resources are visible.

If only known non-billable resources remain, the picker explains the empty list
and offers **Show all resources**. Planned resources and existing launch filters
still apply. Interactive plan estimation uses the same default eligibility
policy. An explicit `cost estimate --provider ... --resource-type ...` remains
available for inspecting a specific type.

## Edit the inputs that change the price

For the resource types FinFocus has reviewed, What-If lists the pricing inputs
first and hides the rest. An EC2 instance shows `instanceType`, `region` and
`availabilityZone` when the resource sets them, and `tenancy`. Reviewed types are
EC2 instances, EBS volumes, RDS instances, Lambda functions, DynamoDB tables,
load balancers (`lb` and `alb`), ElastiCache clusters, S3 buckets, and NAT
gateways. A reviewed plugin input the resource does not carry, such as an S3
bucket's `storageClass` or a Lambda function's `requestsPerMonth`, is an empty
row you can fill in. Those rows, and the plugin inputs the resource does carry,
appear only while the aws-public plugin serves the estimate. `instanceType` and
other SKU or region inputs stay for every plugin. A value you typed stays
visible if you switch to a plugin that drops the row.

- **Show all properties** reveals every other safe property. It filters the rows
  already loaded, so it doesn't send a request and keeps your edits, deltas, and the
  focused field. A property you changed stays visible when you turn it off.
- **Read-only details** lists identity metadata under the table: `id`, `arn`,
  `urn`, and Pulumi or Terraform bookkeeping keys. It has no inputs.
  The server rejects an override of one of these keys with `400` and
  `identity_override` and prices nothing. A tag named `arn`, or an input such as
  `subnetId`, stays editable.
- **Fallback note.** A type that isn't reviewed, or a reviewed type with none of
  its pricing inputs, shows every safe property, and the status line says
  "Pricing inputs are not curated for this resource type; all safe properties
  are shown."

When the plugin reports what a price is made of, such as compute and storage,
the page lists those parts under the comparison. **Baseline cost breakdown** covers
the original price, and **Modified cost breakdown** covers the edited one. The
lists update with each recalculation. A side without reported parts has no list.

A usage metric that the plugin's pricing spec names also counts as a pricing
input when a property has exactly that name. Credential-like properties and
Pulumi secrets never appear.

## Forecast from past spend

Open **Forecast** to project monthly cost. The default is the plugins' growth
models, the same as `finfocus cost forecast`. To fit past spend instead,
choose **Statistical (ARIMA)** and pick a CSV of `date,value` rows, one per
consecutive day or month, exported from your billing console. The file stays
on your machine. The page reads it and sends the text to the local server.

Add a **Growth cap** such as `1.25` to keep every month within 25% of the
current one, or **Steps** such as `2027-06-01=500` for a known change. For a
spike that won't repeat, add an **Exclude range** such as
`2025-12-01:2025-12-31`. The model order and confidence appear in the summary,
and any warning the CLI would print appears under the table.

## Allocate Kubernetes cost

Open **Reports** in the header, then **Cluster**, to split a cluster's node cost across its workloads, the same
as `finfocus cost cluster`. It needs a plugin that provides usage, such as
the `kubernetes` plugin. Without one, the page shows the missing capability
and links to **Plugins**. Leave the fields empty and press **Run allocation** for the
current kubeconfig context's monthly run rate by namespace. Fill **From** and
**To** for a past window, or pick **Group by** Label and enter a key such as
`app_kubernetes_io_name`.

To try an allocation policy before committing it, pick the file under
**Policy file**. The page reads it and sends the text to the local server.
Open **Allocation policy** to see the effective policy and its digest. If more than
one installed plugin can serve the query, the page says so and shows a
**Usage source** or **Allocator** field to choose one.

## Open another tab or reconnect

Open the printed URL again to start another tab or browser profile. The URL
stays valid until the server stops. Reloading a page recovers the current load
state instead of restarting the load.

If the page reports that a valid session cookie is required, the browser has no
session for this server. Open the URL printed in the terminal.

## Edit configuration

Open **Settings** in the header, then **Config**. The page lists each known
setting, the value that's in effect, and whether that value came from the
built-in default, the global file, the project file, or the environment.

Choose **Project** or **Global**, edit the values, and choose **Review
changes**. The preview names each change and writes nothing. **Confirm**
updates only that tier's `config.hujson`. **Cancel** leaves the file as it was.
Comments and keys the page doesn't edit stay in the file.

A secret is shown as set or not set. The field starts empty. Leave it blank to
keep the stored value, or type a replacement. The page doesn't show the stored
secret and doesn't write the masked placeholder back to the file.

The running dashboard keeps the configuration it loaded at startup. The new
values apply to the next launch and to command-line runs. Alert destinations,
routing, and analyzer settings are visible and aren't editable on this page.

## Install and configure plugins

Open **Settings** in the header, then **Plugins**. The page lists every
built-in catalog plugin, the plugins of each
[custom registry](#add-a-custom-plugin-registry), and any installed plugin
that came from outside the catalog.

Choose **Install**, **Update**, or **Remove**. The confirmation names the
plugin, the version, the source repository, and the security level. Nothing
is downloaded until you confirm. Progress then shows each phase, including
bytes received when the download reports a size. A second operation on the
same plugin is refused until the first one finishes. Try it again afterward.

A plugin installed by hand, from outside the catalog and any registry, can be
validated, configured, and removed, but not installed or updated here. The
page doesn't accept a download URL.

**Validate** checks the installed files and that the plugin starts. It doesn't
certify the plugin.

Plugin settings use the same **Project** or **Global** choice as Config.
Review the changes, then save. A secret field starts empty. Leave it blank to
keep the stored secret. The page never shows the stored secret. Saved
settings apply the next time that plugin is launched. The dashboard opens
plugins again after a successful install, update, remove, or settings save.
A plugin process that was already running keeps the environment it started
with until that reopen.

An environment variable that's already set for the dashboard process takes
precedence over the project file, the global file, and the plugin's default.
Set a secret that way when you don't want it written to a file.

When Pulumi ESC supplies a plugin setting, the Status cell reads
`from ESC (<reference>)`. The help text names that environment and says it
overrides the shell and both configuration files. The value stays hidden.

### Add a custom plugin registry

Under **Registries**, enter a registry name, its HTTPS index URL, a trust level
(**Community** or **Experimental**), and optionally the index's SHA-256, then
choose **Add registry**. Remove a registry from its row. This edits the same
global setting as
[`finfocus plugin registry add`](../reference/cli/finfocus_plugin_registry_add.md).

A registry's plugins appear on the page with the registry named, and install
and update like catalog plugins, with these differences:

- A plugin is listed only when its name is unique: not a catalog name or
  alias, and not listed by a second registry.
- A registry whose index can't be loaded is left out until
  **Refresh registries** succeeds.
- A release without a `checksums.txt` is refused, and the page shows the error
  instead of a confirmation.
- The first install from a registry asks you to type the registry's name, and
  **Confirm** stays unavailable until it matches.

## Watch the logs

The dashboard can show the log lines that FinFocus and its plugins write while
the session runs. The view is off by default. Turn it on for one run with an
environment variable:

```bash
FINFOCUS_WEB_LOGS=1 finfocus --web
```

Or turn it on for every run:

```bash
finfocus config set web.logs.enabled true
```

The environment variable wins over the setting, so `FINFOCUS_WEB_LOGS=0`
turns the view off for one run even when the setting is `true`. A value other
than `1`, `true`, `0`, or `false` stops the launch with a validation error.

Open **Settings** in the header, then **Logs**. Earlier lines from the
initial load are already there, oldest first, and new lines follow. For debug
lines, add `--debug` or set `FINFOCUS_LOG_LEVEL=debug` before you launch.

To narrow what you see:

- Select source chips to show only `core` or specific plugins, or use the
  **All sources** / **Core** / **Plugins** select.
- Choose a minimum level, such as `warn+`.
- Type text in the filter box. It matches the message and field values, not
  field names. Turn on **Regex** to use a regular expression.
- Press **Pause** to stop following the newest line while you read. The status
  line counts the lines that arrive meanwhile. Press **Resume** to follow
  again.
- Press **Clear** to empty the view. This doesn't touch the log file.
- Press **Download NDJSON** to save the rows shown, after filters,
  as a file with one JSON object per line.

For the same data in a terminal, run [`finfocus logs`](../commands/logs.md). It
reads the log file once and applies the same filters and redaction.

### What the log view shows

- Credential-like field names and Pulumi secret values in fields are replaced
  with `[redacted]`, in the page and in the downloaded file. The free-text
  message is shown as written, because it can't be inspected reliably.
  Plugins should never log credentials in a message.
- Log lines can contain resource names and file paths. The view is served only
  on `127.0.0.1` behind the session token, like the rest of the dashboard.
- The server holds the newest 5000 entries in memory, and the page shows the
  newest 2000 rows. Older entries are dropped. The viewer writes nothing to
  disk, and the entries disappear when the session ends. The log file keeps
  receiving the same lines it does with the view off.

## Serve behind a proxy

`finfocus --web` always listens on `127.0.0.1`. To open it from another
device on your tailnet, run a reverse proxy on the same machine, such as
`tailscale serve`, and tell FinFocus the public name the proxy uses:

```bash
finfocus --web --no-browser --port 8765 --allowed-host dash.example.ts.net
tailscale serve --bg --https=443 http://127.0.0.1:8765
```

Open `https://dash.example.ts.net/?token=<token>` with the token from the
printed URL. The session cookie is marked `Secure` because the proxy sends
`X-Forwarded-Proto: https`.

- `--allowed-host` is repeatable and matches the exact name. Wildcards, IP
  addresses, and values with a scheme or path are refused at startup. A port is
  optional. Without one, the HTTPS default (443) is assumed. Any other `Host` is
  still refused with 403.
- Each request must still carry the token cookie, so the proxy needs no
  special setup.

### Sign in with your tailnet identity

To skip the token, name the tailnet users who may open the dashboard:

```bash
finfocus --web --no-browser --port 8765 \
  --allowed-host dash.example.ts.net \
  --trusted-proxy --allowed-user alice@example.com
```

A request is admitted without the token only when it comes from the same
machine, for an allowed host, with exactly one `Tailscale-User-Login` header
that names an allowed user (case-insensitive). `--trusted-proxy` needs at
least one `--allowed-host` and one `--allowed-user`, and `--allowed-user`
needs `--trusted-proxy`. FinFocus prints a warning to stderr, then the token
URL and the proxy URL on stdout.

> **Warning:** Identity mode removes the token as a barrier against other
> users and processes on the same machine. Any local process can reach the
> loopback port and send the header itself. Use it only on a machine whose
> local users you trust.
>
> With `tailscaled --tun=userspace-networking`, common in containers, local
> includes your tailnet: a connection to the machine's own Tailscale address is
> passed to the loopback port without going through Serve. Claim the port first
> with `tailscale serve --bg --tcp=8765 tcp://127.0.0.1:1`, and grant people the
> Service, not the machine.

- A link to `https://dash.example.ts.net/` opens the dashboard from chat, an
  issue, or another site. A page opened this way always opens on Overview,
  whatever view the link names, and with several stacks it doesn't start a
  stack until you pick one of the stack tabs. A link to one stack's address
  (`/s/<stack>/`) is refused with 403 when followed from another site, because
  opening it starts that stack. Open the root page and pick the stack's tab
  instead.
- Tailscale Serve sets `Tailscale-User-Login` for tailnet traffic only and
  strips client-supplied copies. Tailscale Funnel traffic and tagged devices
  carry no login, so use the token URL there.
- Serve forwards the tailnet `Host` unchanged, so list the name people open. It
  also passes the live event stream through without buffering. Both were checked
  with a Tailscale Service on Tailscale 1.106.

### Run it in a container

To run this setup on Docker or Kubernetes, start from the
[example container](https://github.com/rshade/finfocus/tree/main/examples/tailnet-dashboard).
It joins the tailnet and serves every stack in one Pulumi project as a Tailscale
Service. Costs reload once a day and after each deployment.

## Stop the session

Closing the browser tab doesn't stop FinFocus. Press `Ctrl+C` in the terminal
that launched it to shut down the server and its plugins.

Shutdown waits for work that's still running, such as a Pulumi preview that's
stopping, which can take a few seconds. To end FinFocus at once, press
`Ctrl+C` a second time. That skips plugin cleanup, so plugin processes or a
Pulumi preview can keep running after FinFocus exits. To find and stop them,
see [Plugin communication errors](../troubleshooting.md#plugin-communication-errors).

## Troubleshooting

| Message | Cause and fix |
| --- | --- |
| `--port is only valid with --web` (any companion flag) | A companion flag was given without `--web`. Add `--web`. Exit code 2. |
| `--web and --mcp are mutually exclusive` | Run the web dashboard and the MCP server as separate processes. Exit code 2. |
| `unknown flag: --web` | `--web` was put on a subcommand, such as `finfocus overview --web`. Use `finfocus --web`. |
| `no Pulumi project found in current or parent directories` | Run from the Pulumi project directory, or pass `--pulumi-json`. |
| `port <n> on 127.0.0.1 is unavailable` | Another process holds the pinned port. Choose another `--port` or omit it. |
| `valid session cookie required; open the URL printed in the terminal` | Open the printed URL, not the bare address. |
| `invalid session token; open the URL printed in the terminal` | The token belongs to an earlier session. Use the URL from the current run. |
| No Logs link under **Settings** | Logs are off by default. Set `FINFOCUS_WEB_LOGS=1` or `web.logs.enabled` to `true` and relaunch. |
| No cost data | Check that the needed plugins are installed: `finfocus plugin list`. |

## Limitations

- Pulumi only. `--terraform-state` isn't a `--web` flag.
- A stack list needs a Pulumi project. There are no totals across stacks.
  [Compare](#compare-two-stacks) covers two stacks at a time, projected cost only.
- Loopback listener only. There is no option to listen on a non-loopback
  address and no built-in TLS. To reach the dashboard from other devices, put
  an HTTPS proxy on the same machine in front of it
  ([Serve behind a proxy](#serve-behind-a-proxy)).
- The browser can't dismiss, snooze, or undismiss recommendations. Use
  `finfocus cost recommendations dismiss` and its siblings.
- **Run preview** is offered even when the session already has preview data,
  and state-only sessions don't show the terminal UI's `Projected*` marker
  ([#1751](https://github.com/rshade/finfocus/issues/1751)).

## Related

- [Web UI reference](../reference/web-ui.md): flags, views, controls, and
  HTTP behavior
- [Web UI design](../architecture/web-ui.md): the security model and how the
  dashboard shares the CLI engine
- [logs command](../commands/logs.md): the same log data from the terminal
- [overview command](../commands/overview.md): the terminal equivalent
- [CLI Commands Reference](../reference/cli-commands.md#root-command-entry-points)
