---
title: Web UI Design
description: Why the FinFocus web dashboard shares the CLI engine, how a session works, and how its localhost security model protects cost data.
---

`finfocus --web` is a third presentation layer next to the CLI output and the
terminal UI. This page explains the choices behind it: why the browser computes
nothing, how one session serves several tabs, and why the local server needs
more protection than "it only listens on localhost." For tasks, see
[Use the browser dashboard](../guides/web-ui.md), and for exact behavior, see the
[Web UI reference](../reference/web-ui.md).

## One engine, three renderers

The feature's central rule is that every cost behavior has exactly one
implementation. Filtering, sorting, grouping, pagination, money formatting,
budget health, and estimate arithmetic live in Go, in `internal/engine` and
`internal/viewmodel`, and the terminal UI uses the same functions. The overview
load runs through the same seven-phase pipeline as `finfocus overview`.

The web layer (`internal/webui`) is transport only. Its handlers call the
shared code and return JSON that already contains display strings, and the
JavaScript renders those strings without doing arithmetic. Two consequences
follow:

- The browser, the terminal UI, and CLI JSON agree on every number, because no
  second implementation exists that could drift.
- A capability missing from the browser is added to the shared Go path, not to
  the page.

The page itself is hand-written ES modules embedded in the binary with
`go:embed`. There is no Node build step, so `make build` stays pure Go, and the
page loads nothing from a CDN.

## Sessions, streaming, and tabs

One `finfocus --web` process is one session. It loads the sources once, at
launch, with the flags you gave. Progress (load phases, rows as plugins answer,
budget health) is pushed to the browser over Server-Sent Events. SSE fits
because data flows one way, from server to page, and it needs nothing beyond
Go's standard library.

Every new event stream starts with a snapshot of everything loaded so far, so a
reload or a second tab picks up the current state instead of starting the
load again. Per-view choices, such as expanded clusters, stay in the page
that made them, so two tabs don't interfere with each other.

Browsers allow six HTTP/1.1 connections per host, the loopback server speaks
HTTP/1.1, and every open event stream uses one connection. A tab hidden for
30 seconds (`HIDDEN_RELEASE_MS` in `static/app.js`) closes its overview and
Logs streams and reconnects when shown again. The snapshot sent on every
connection means it loses nothing. A tab opened in the background connects
when first shown. Several visible windows on one session still share the
limit: six or more of them stall until one closes.

The dashboard refreshes only where the terminal UI does: an on-demand
`pulumi preview` and estimate recalculation. There is no timed refresh. You
relaunch for fresh actual costs.

## Stack routes and path prefixes

The server can serve more than one stack from one port. `Server.AddStack`
registers a named stack with its own session, handler tree, and plugin
operations, and `/s/<stack>/...` reaches that tree with the prefix stripped.
The root (`/`) keeps its own session, so a single-stack run uses no stack
routing. A `--stack` list of two or more names registers one stack per name through
this routing (see [Several stacks and the tab bar](#several-stacks-and-the-tab-bar)).

Authentication, the `Host` and `Origin` checks, the fetch-metadata checks, and
request logging run once, in the outer layer, before dispatch. Three
consequences follow:

- An unregistered stack is a `404` only for an authenticated client. An
  unauthenticated one gets `401` either way, so stack names can't be probed.
- One session cookie, `finfocus_session_<port>` with `Path=/`, signs a browser
  into every stack. The `?token=` bootstrap works at `/` and at a registered
  stack's root, and redirects back to the URL it was opened at.
- `/s/<stack>` redirects to `/s/<stack>/`, because the page loads its assets by
  relative URL.

A stack name is one path segment of letters, digits, `_`, `.`, and `-` (at most
100 characters, Pulumi's simple stack name), so it can never change the route
or reach the page.

The page is prefix-safe. The server writes the prefix into
`<meta name="finfocus-base">` (the CSP forbids an inline script), empty at the
root. `app.js` reads it once through `base()` and builds every network URL with
`withBase(path)`: `fetch`, both `EventSource` sites, the session-expiry check,
and the log viewer's dynamic `import()`. `<base href>` isn't enough, because it
doesn't rewrite root-relative `/api` or `/static` URLs or `import()` calls. New
frontend code must not pass an absolute `/api` or `/static` literal to a network
call. The `frontendtest/base.test.mjs` test fails if it does.

## One runtime per stack

`runWebSession` builds its stack through `newWebStack`, which owns that stack's
query data, overview pipeline, session, passphrase channel, and ESC source. A
`--stack` list builds one `webStack` per name the same way (`runWebStacks`).
One name, or none, builds exactly one.

- **Shared stores.** The cost cache and the resource history are opened once per
  process by `openSharedStores` and injected into every stack's engine and
  pipeline. Bolt takes a file lock per open handle, so a second open in the same
  process would time out and that stack would silently run with no cache and no
  history. The stores are closed once, after the last stack stops. A stack's
  cleanup never closes them.
- **ESC per stack.** Each stack's source takes the global and per-plugin ESC
  configuration from the command's source and the stack environments from that
  stack's own `Pulumi.<stack>.yaml` (`stackESCSource`), keyed by the stack the
  pipeline was given. The command-level source is still built from the raw
  `--stack` flag, which names no settings file for a list value such as
  `dev,tailscale`, so a per-stack source replaces it. A run with no named stack
  keeps the command's source.
- **Passphrase per stack.** A stack's pipeline reads its own channel, and its
  session's `/api/passphrase` handler writes to that channel only. A prompt and
  its answer can't cross stacks.
- **Still shared.** The log hub, audit context, and dismissals are process-wide.
  The config editor and plugin catalog callbacks are stateless, but a plugin
  install or removal reloads only the plugin set of the stack whose session made
  the request. Plugin sets stay per stack because ESC-derived environment differs
  per stack.
- **Plugin processes shared by environment.** A `--stack` list of two or more
  names opens every stack's plugins through one `pluginhost.Pool`, created by
  `newWebStacks` and carried on each stack's context, so the pipeline open, a
  reload, and the scorer all reach it. Stacks share a plugin's process when the
  binary and the exact environment the process receives match. The pool learns
  each binary's advertised settings from its first launch, so a later request
  can resolve that environment before launching. ESC values the plugin never
  receives don't prevent sharing. Until the settings are known the key also
  covers everything the stack's ESC environments offer, because a value for an
  advertised setting is allowed only after `GetPluginInfo`, and a request with
  another offer waits for that first launch rather than starting its own.
  Stacks that differ only in credentials declared under
  `esc.plugins.<name>.credentials` also share, when the plugin advertises
  `supports_per_request_credentials` and writes `PORT=<port>` to its output
  before the host connects. That process starts without the declared ESC values,
  and the client for each stack attaches its own to every call. A plugin that
  doesn't announce its port keeps its credentials in a separate process.
  Each stack holds its own
  `Client` copy. Closing it releases one hold, and the last release stops the
  process. The pool, not a stack, owns each process's launch context, so
  stopping or cancelling one stack can't kill a process another holds. A
  running process is checked with a `Name` call before it's handed out, and
  one that doesn't answer is replaced. Stopping the stacks closes the pool,
  which stops anything still running. Plugin probes run under an HTTP request
  context and launch their own process, and a single stack uses no pool
  (`specs/2016-shared-plugin-pool/`).

`validateStackList` calls `pulumi.ListStacks` and `pulumi.ValidateStacks` to
report a misspelled stack name, with the available names, before any server
starts. It also rejects a list combined with `--pulumi-json`, `--pulumi-state`,
or a Terraform project, since a list names stacks of a Pulumi project.

## Several stacks and the tab bar

`runWebStacks` builds every stack's runtime up front, which starts nothing, and
registers each under `/s/<name>/`. It then serves with an empty root session.
The browser, not the server, decides which stack runs: a stack's pipeline starts
the first time the page activates it, once, however often that's asked. Opening
a stack's own page (`GET /s/<name>/`) activates it through the same once-only
path, so that page never streams from a stack that doesn't run. Requests under
`/s/<name>/api/` never activate.
Building a runtime can't fail and starts no plugin, so every failure, at start
or later, reaches that stack's own session as a pipeline error and never aborts
the server or another stack. A stack nobody opened stops without error, and the
audit row total counts only the stacks that started.

The root server adds three routes that a stack's own tree doesn't have:

- `GET /api/stacks` lists the stacks in order with a state: `idle` (not
  started), `loading`, `locked` (a passphrase prompt is pending), `ready`, or
  `failed`. The state comes from the stack's session. `locked` is checked first
  because a rejected passphrase records a failure and then asks again. A stack
  that finished loading stays `ready`, even if a later on-demand preview fails.
  `failed` needs the pipeline to have ended (`Session.SetPipelineEnded`, called
  when `webStack.start`'s goroutine sees `Run` return), so a retry that's still
  loading reads `loading`. Ending with a recorded failure also sends a snapshot,
  because the `error` event arrives while the pipeline still runs and a refresh
  at that moment would read `loading`.
- `POST /api/stacks/{name}/activate` runs the stack's `Activate` callback
  (`webStack.start`) through a `sync.Once` and answers `202` with the state.
- `GET /api/stacks/compare?a=<name>&b=<name>` returns the projected comparison
  `finfocus cost compare --output json` prints, from the rows both sessions
  already hold (`engine.CompareStacks`). A session's rows include its preview,
  while the command compares deployed state. The route never starts a stack: one
  that isn't `ready` answers `503 not_ready`. The Compare view calls it.

When there are two or more stacks, the root page names them in
`<meta name="finfocus-stacks">`, written like the base prefix. The shell reads
it at boot, so it never waits on a request to decide whether to show tabs. A
server whose page lacks the tag, and any page under `/s/<name>/`, keeps
`#/<view>` addresses, activation-free loading, and no stack list. The tab bar
sits in the header between the title and the view links.

A single-stack root page instead names its Pulumi stack in
`<meta name="finfocus-stack">` (`Options.StackName`). `runWebSession` passes the
stack `checkWebProjectSource` resolved, which is `--stack` or the workspace's
selected stack, so the name is known before the server listens. It also pins
the pipeline's stack to that name, so a `pulumi stack select` during a
passphrase wait can't load another stack under the same label. Plan files, state
files, and Terraform pass none. The tag shows one selected tab, the only place
the header shows the stack's name, and changes nothing else: it's display text,
may be org-qualified, and never becomes a request prefix. That tab follows its own session from the
overview stream, with no stack list request, in the same order as `stackState`:
a pending prompt (`passphraseRequired`), then `ready`, then `failed`. The
snapshot's `failed` is `Session.Failed`, true only once the pipeline ended with
a failure, so a rejected passphrase that's asking again reads `locked`.
Only Overview shows the passphrase prompt and a load failure, so while the active
stack is `locked` or `failed` on any other view, `#stack-notice` (above `#view`,
`role="status"`) says so and links to that stack's Overview. It's rewritten only
when the stack or state changes, so a refresh doesn't announce it again.
`app.js` keeps one stack state: `base()` returns `/s/<active>` while the page
lists stacks, and the root-only routes pass `{ root: true }`.

Compare is the one view that covers more than the active stack. Its link and
address work only on a page that lists stacks (`MULTI_STACK_ROUTES`). It reads
the shell's stack list through `ctx.stacks` (`entries`, `refresh`, `activate`,
`onChange`), so it has no poll of its own, and loading a stack from it neither
selects that stack nor opens a second stream. It reports the state of the two
stacks it compares, so the shell doesn't show `#stack-notice` there.

Only one overview stream is open, for the active stack. On a switch the shell
unmounts the view, resets the stream (closing it and dropping its snapshot),
activates the new stack, starts the stream, and then mounts the view. The server
sends a snapshot first on every connection, so a stack you return to shows what
it already loaded. Tab states refresh on the `error`, `passphrase_required`,
`snapshot`, and `ready` events. The `error` event arrives before
`passphrase_required`, so only the newest answer is applied. The tab bar follows
the ARIA `tablist` pattern, with `Left`, `Right`, `Home`, and `End` moving focus
and selection, and `#view` is the tab panel.

## Security model

A server on `127.0.0.1` is unreachable from other machines, but it's still
reachable from other local processes and, through the browser, from any web
page you have open. A page on the internet can send requests to
`http://127.0.0.1:<port>`, and a page served from another localhost port counts
as the same site for cookies. The dashboard returns cost data and can trigger
plugin calls and `pulumi preview`, so it defends against each of those paths.

| Threat | Control | Why this control |
| --- | --- | --- |
| Access from another machine | Binds `127.0.0.1` only, with no flag to change it | The dashboard shows billing data, so FinFocus doesn't listen on the network. A team can share it through a same-machine proxy that signs in named people, as [Behind a proxy](#behind-a-proxy) describes. Software that forwards network traffic to loopback gets around this. [The guide covers one case](../guides/web-ui.md#sign-in-with-your-tailnet-identity). Unlike `finfocus mcp-server --transport=http`, there is no opt-in to a wider bind. |
| Another local process or user guessing the port | 128-bit random token in the printed URL | The port is easy to find. A 128-bit token can't be guessed. Treat the printed URL as a secret. |
| Token leaking through history, logs, or referrers | The token is exchanged once for an `HttpOnly` cookie, followed by a redirect to `/`. Request logs omit query strings. `Referrer-Policy: no-referrer` is set. | A token in every URL would end up in browser history and logs on each reconnect. `EventSource` can't send custom headers, so the cookie carries authentication for the event stream. |
| DNS rebinding (a hostile domain resolving to `127.0.0.1`) | The `Host` header must be `127.0.0.1:<port>` or `localhost:<port>`, or an exact `--allowed-host` | A rebinding page sends its own domain as `Host`, so the check rejects it. An allowed host is an exact, normalized name: no wildcards, no IP literals, no suffix matching. |
| A web page submitting forms or `fetch` calls | `POST` requires the server's own `Origin` and `Content-Type: application/json` | Browsers don't let a cross-origin page send JSON without a preflight, and they always attach `Origin` to such requests. |
| A page on another localhost port | `SameSite=Strict`, plus refusal of any request whose `Sec-Fetch-Site` isn't `same-origin` or `none`. The one exception is a followed link to the root page: `GET /` with `Sec-Fetch-Mode: navigate` and `Sec-Fetch-Dest: document`. | `SameSite` treats all localhost ports as one site, so it doesn't help here. Some read requests call plugins and record history, and an `<img>` tag on another port could send one with the cookie and no `Origin`. `Sec-Fetch-Site` records where the request really came from. The browser sets the `Sec-Fetch-*` headers itself, so only a top-level page load can claim to be a navigation, and the root page starts nothing on the server. `/s/<stack>/` stays refused because loading it starts that stack. A page opened this way ignores the route in the link's fragment and opens Overview, which only reads data the server already loaded, because another view, such as Recommendations, calls plugins when it opens. On a dashboard with several stacks it also doesn't start a stack until the user picks a tab. `Cross-Origin-Opener-Policy: same-origin` cuts the handle that `window.open` gives the other site, so it can't change the fragment after the user picks a tab. |
| Two `finfocus --web` sessions overwriting each other | The cookie name includes the port: `finfocus_session_<port>` | Cookies aren't isolated by port. |
| Injected or third-party script | `Content-Security-Policy: default-src 'self'` and no CDN assets | The page runs only the scripts the binary ships. |
| Framing, an injected `<base>` or `<object>`, a form post to another origin | `frame-ancestors 'none'`, `base-uri 'none'`, `object-src 'none'`, `form-action 'self'` | A browser that doesn't send fetch metadata gives the `Sec-Fetch-Site` check nothing to refuse. The policy covers framing for it. |
| A script or style sheet served with a wrong type | `X-Content-Type-Options: nosniff`, and a static file server that doesn't list directories | The browser runs a file only as the type the server names. |

The cookie has no `Secure` attribute on loopback. The server speaks plain HTTP
there, and a `Secure` cookie would never be sent back. TLS was rejected as
disproportionate for a tool that never leaves the machine. Behind an HTTPS
proxy the cookie is `Secure` when `X-Forwarded-Proto` is `https`, read only
when an `--allowed-host` is set. A client can forge that header, but it only
tightens the cookie.

### Behind a proxy

`--allowed-host` widens the `Host` and `Origin` checks to exact public names
(`https://<name>` for the origin). The listener stays on loopback.
`--trusted-proxy` adds an identity path in `authenticate`: a request needs no
token cookie when the TCP peer is loopback, the `Host` is allowed, and the
`Tailscale-User-Login` header appears once and names an `--allowed-user`. It
issues no cookie, and the Origin, `Sec-Fetch-Site`, and Content-Type checks
still run. Those checks admit a top-level link to the root page from another
site, so a shared proxy URL opens the dashboard. Because the port is loopback,
any local process can send that header, so identity mode trades the token
barrier against local processes for convenience. Both are opt-in. Without them
the middleware is unchanged.

### What the browser can see

The rule is that the dashboard never shows more than the equivalent CLI JSON or
terminal view already does:

- Pulumi secret values, credential-like property names, and `__`-prefixed
  Pulumi internals such as `__defaults` are removed with the engine's shared
  rules, the same ones that filter plugin attributes and nested tags
  (`engine.IsHiddenPropertyKey` and `history.IsPulumiSecret`). The web layer keeps
  no rule list of its own, so the rules can't drift apart. Redaction covers
  resource details, property diffs, and the estimate view's editable
  properties.
- Budget health uses the CLI's JSON shape, which has no notification
  destinations, so webhook URLs, Slack channels, and headers never reach the
  page.
- A stack passphrase is passed only in the `pulumi` subprocess environment. It
  never appears in a response, an event, or a log line.
- Error messages from the Pulumi subprocess, which can contain its stderr, are
  replaced with fixed, safe labels before they reach the page.

Maps keyed by domain data (a resource URN, a breakdown line, or a service,
provider, or adapter label) keep their keys. Pulumi secret values inside
those maps are still removed. Property maps, property diffs, and estimate
overrides still drop credential-like names.

The Config page doesn't use that payload redactor. Its JSON is already masked:
the values of secret settings and notification destinations are omitted, while
each setting and its set or source status stay in the response, and the handler
writes that document directly. A redactor that drops credential-looking keys
would delete settings the page is supposed to list.

## Log capture

The optional Logs view (`web.logs.enabled`, `FINFOCUS_WEB_LOGS`) shows the log
lines of the core process and its plugins. Four choices shape it.

**Lines are parsed and redacted in Go.** The redaction rules live in Go
(`config.IsCredentialName` for names, `history.IsPulumiSecret` for values), and
the project keeps one copy of each. Redacting in JavaScript would need a second
list that could drift. So the `internal/weblog` package turns each raw line
into an entry, redacts its fields, and sets its display strings before the line
is stored. The browser receives entries and never a raw line. The free-text
`message` isn't redacted, because it can't be inspected reliably. Plugins are
told never to log credentials. `finfocus logs` uses the same package, so the
terminal and the page show one pipeline's output.

**Plugins stop receiving `FINFOCUS_LOG_FILE` while logs are on.** When core
logs to a file, it normally passes that path to each plugin, and the plugin SDK
then opens the file and writes straight to it. Core would see nothing on the
plugin's standard error. With the view on, core omits the variable, so the SDK
writes JSON to standard error. Core copies each plugin's standard error to its
existing log destination and to the log hub, so the file receives the same
lines as before. With the view off, the plugin environment is unchanged.
Core's own lines reach the hub through a tee writer on the logger, next to the
normal output.

**The viewer is a separate package.** `packages/zerolog-viewer` is plain ES
modules with no dependencies and no build step. It imports nothing outside its
own `src` folder, calls no network API, and never writes HTML from log text. A
test enforces that. The dashboard's `views/logs.js` is the only glue: it opens
the stream and feeds entries to the viewer. That keeps the viewer usable on its
own and keeps the dashboard's page free of log-parsing code.

**The stream is dedicated.** Log entries use their own server-sent event
stream, `/api/logs/stream`, not the overview event bus. That bus redacts
payloads with the engine's data-keyed rules and drops slow subscribers, which
doesn't suit raw log entries or a buffer that can be replayed. The log stream sends a snapshot of
the buffer first, then each new entry with its sequence number as the event id,
so a reconnect resumes without duplicates. The hub keeps a bounded in-memory
ring (5000 entries) and drops the oldest entry when it's full. A `gap` event
counts entries already dropped from that ring. The page says they were dropped
from the buffer.

When the setting is off, the server still registers `GET /api/logs/status`
and answers `200` with `enabled` false, so the dashboard's startup probe isn't
a failed request. It doesn't register `/api/logs/stream`, so that path
answers 404 like any unknown path. The Settings list doesn't show a Logs
link, and no log hub exists to capture anything. Requests under
`/api/logs/` are left out of the request log, so watching the logs doesn't add
lines to them.

`internal/webui` reaches the hub only through a small `LogSource` interface, so
it doesn't import `cli`, `registry`, or `pluginhost`.

## Layout and adding a feature

Every view is built from the same slots, in the same order, so a new feature
reads as part of the page rather than an add-on:

1. The header: the product name, the stack tabs when there are several, the
   view links, the **Reports** and **Settings** disclosures, and the
   connection status. The view links are the stack-scoped views most stacks
   use. A stack-scoped page that only some stacks need (Carbon, Cluster,
   Licenses) goes in the Reports disclosure, not in Overview, where it would
   push the resource table down. Process-wide and configuration
   pages (Plugins, Config, Logs) go in the Settings disclosure, a button that
   shows and hides a list of plain links. A new view link has to fit the
   one-row header in a window 1280 pixels wide. Compare is hidden with one
   stack, and with several, the tabs can move the view links to their own row.
2. The view heading.
3. A toolbar (`.toolbar`): filter, sort, and an apply or run button.
4. A status line (`role="status"`) for loading, progress, and errors.
5. A totals bar (`.totals-bar`) that summarizes the table below it.
6. A captioned table (`.table-wrap`, `.overview-table` or `.detail-table`)
   with numeric columns aligned, a pager, and a detail panel opened from a row.
7. Panels below the table, such as budget health, which lists one entry per
   configured budget scope under a line that reads the global budget. The
   entries sit under headings by scope kind (`groupDisplay`), one list per
   kind, and past eight entries they collapse behind a disclosure. The
   Cost view's slot 7 panel shows cost history as a series chart over a
   captioned table. Range controls and a snapshot diff follow it.
   Overview and Cost detail panels add a Cost history section after their
   last block. Both render `display` strings only.

The Estimate view fills these slots with a property editor. Its table lists
pricing inputs, the toolbar holds **Show all properties** beside **Show all
resources**, the status line carries the fallback note, and a read-only
definition list of identity metadata (`.estimate-details`), under its own
heading, sits in slot 7. The rows, their class, and their default visibility come from
`viewmodel.BuildEstimatePropertyPlan`; the page only renders and filters them.

The page itself never scrolls sideways. A table that can be wider than the
window scrolls inside its `.table-wrap`, which is a named region
(`role="region"`, `tabindex="0"`, and an `aria-label`) so it takes keyboard
focus and scrolls with the arrow keys. Long names wrap rather than push amounts out of view: `text-breaks.js` adds
break points to a URN, an ARN, a type, or a property name without changing its
text.

The Overview is the reference. A feature that adds columns, badges, deltas, or
a detail section extends it. A feature with its own data and controls becomes
a new view built from the same slots. Neither adds arithmetic to the
JavaScript, since display strings come from the Go side.

A CLI feature that produces user-visible output ships its web hook together
with the CLI feature. The handler in `internal/webui` calls the same Go method
as the CLI command, and the spec's HTTP contract names that method. The later
web ticket is then UX only: layout, rendering, interaction, copy, and
accessibility. If it needs engine, API, redaction, or data-shape work, that
work was part of the CLI feature.

To check a fit, render the nearest existing view in a browser against a
project with real resources, and compare it with the spec's `Web UI Fit`
section before the CLI feature is called complete.

## Boundaries

- **Read-only toward cloud infrastructure.** The dashboard can't run
  `pulumi up` or `pulumi destroy`, and it can't dismiss recommendations. Its
  cloud side effects are those the terminal UI already has: plugin queries,
  `pulumi preview`, and the optional cost cache and history.
- **Configuration files are user settings.** The Config page and the Plugins
  page can write the resolved project or global `config.hujson`. That file isn't
  cloud infrastructure. Alert, routing, and analyzer settings stay
  read-only on the Config page.
- **Plugin files are local user state.** The Plugins page can install, update,
  and remove catalog plugins in the directory `plugin list` already reads.
  Those files aren't cloud infrastructure. Install, update, and remove aren't
  agent tools.
- **No other new store.** Deleting the local stores doesn't stop `--web`
  from launching.
- **Not an MCP surface.** `--web` and `--mcp` are mutually exclusive, and the
  dashboard adds no MCP tools.
- **Pulumi only.** The overview, recommendations, and estimate experiences
  have no Terraform input path in the CLI yet, so the browser has none either.
