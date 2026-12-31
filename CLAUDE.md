# CLAUDE.md

Guidance for Claude Code in this repository. It lists commands and the
non-obvious rules that have caused real bugs. Feature behavior lives in
`specs/NNN-*/` and the code; this file points there instead of restating it.

## Critical Instructions

- **Do not run `git commit`** unless the user asks for a commit, directly or by
  invoking a workflow whose purpose is a commit (for example `/pick-issue`).
- A `/pick-issue` commit and pull request come from
  [pr-message](.claude/commands/pr-message.md). The pull request body has its
  own `Closes #<issue>` line. A keyword only in the commit does not close the
  issue on a squash merge. `Part of #N` is not a closing reference.
- **Always run `make lint` and `make test`** before claiming success.
- **Do not modify `.golangci.yml`** without explicit approval.
- **Mixed currencies are out of scope.** The provider bills a stack in one
  currency. Never raise two currencies in one result as a finding, test case,
  issue, limitation, or open question in a pull request body (#2580's body
  listed it, and CodeRabbit then raised it). See "Out of Scope" in
  `AGENTS.md`.
- The constitution (`.specify/memory/constitution.md`) wins over any runtime
  mode instruction (learning, explanatory). Principle VI forbids TODOs and
  stubs. Record a conflict with `/speckit.revisit`.

## Project Overview

FinFocus Core is a CLI and plugin host that calculates cloud costs from Pulumi
(and Terraform state) definitions: projected estimates, actual history, and
Kubernetes allocation, all through gRPC plugins. Sibling repos:
`finfocus-spec` (protos, `pluginsdk`) and the `finfocus-plugin-*` plugins
(aws-public, azure-public, ...). Cross-repo changes follow the constitution's
protocol. Plugin domain knowledge stays in the plugin; core and spec get
generic channels only.

## Reviews

Cursor Bugbot reviews pull requests. `.cursor/config/bugbot.yaml` sets when
it runs and turns Autofix off. Bugbot reads that file from the pull request's
base branch, so the settings apply after it is on `main`. `.cursor/BUGBOT.md`
holds the review rules. They concentrate on rendered output (CLI, JSON, TUI,
and web) and on the live `finfocus-demo` contract, including the pull request
comment from finfocus-action. The summary is a comment, so Bugbot leaves the
pull request body alone. Enabling it still needs the Grok dashboard GitHub
integration for this repository. Comment `bugbot run` on a pull request to
run a review by hand.

## Specs

Specs, plans, and tasks live in `specs/NNN-*/`, produced by **Spec Kit**
(`.specify/` and the `/speckit-*` skills). It is the only pipeline: output
from other planning tools must become a Spec Kit feature folder before
implementation.

Never edit a file Spec Kit generates (the `speckit-*` skills and commands,
`.specify/scripts/`, `.specify/templates/`). Project rules go in the
constitution, which every skill loads; an edited file stops the next upgrade.
`speckit.revisit` and `.specify/extensions/status/` are ours. An upgrade
regenerates the Kimi status skills from that extension's `commands/status.md`,
so edit the source, and write a command name there as a token such as
`__SPECKIT_COMMAND_PLAN__`. Renovate bumps only the `specify-cli` pin, then
`speckit-upgrade.yml` runs `scripts/upgrade-speckit.sh` and opens a pull request
with the new files. `internal/speckitupgrade` tests that script and two of the
workflow's steps, which it finds by name. Do not install
`specify-cli` with `uv tool`: that copy shadows the pin on `PATH`.

### Web parity (constitution Principle VII)

A user-facing CLI feature is not complete until `finfocus --web` reaches it.
Every spec carries a `Web UI Fit` section. A feature with no web surface
records `Not applicable` and a reason there and is exempt from the rest.
Otherwise the `internal/webui` hook calls the same Go method as the CLI and
the contract names it, and completion files one UX-only `web-ui` issue.
Engine, API, or data-shape work never goes in that issue. Layout:
`docs/src/content/docs/architecture/web-ui.md`.

- To check a fit, run the server from a populated project such as
  `../finfocus-demo` and render it with playwright-mcp. It uses an empty
  passphrase:
  `PULUMI_CONFIG_PASSPHRASE='' finfocus --web --no-browser --port <port>`.
  The MCP can write screenshots only under the repo (`.playwright-mcp/`),
  not the scratchpad.
  Stop the server with an anchored `pkill -f '^<path>/finfocus --web'`.

## Commands

```bash
make tools             # Install the toolchain pinned in mise.toml
make build             # bin/finfocus
make test              # Unit tests: internal/, pkg/, and the plugin modules
make test-race
make test-integration  # Slower; see Integration Tests below
make test-e2e          # Needs AWS credentials and Pulumi
make test-e2e-kind     # kind cluster: run-rate, then historical (Prometheus)
make lint              # golangci-lint, markdownlint, actionlint
make validate          # go mod tidy -diff, go vet
make docs-cli          # Regenerate the CLI reference (docs/.../reference/cli/)
make docs-examples     # Rerun documented commands (testdata/docs) and update their output in the pages
make docs-lint
make docs-vale         # Vale prose lint; VALE_FILES=<paths> (full tree has a backlog)
make docs-vale-branch  # Vale on lines this branch adds, every level (BASE=origin/main); clean before a PR
make docs-serve        # Astro site at http://localhost:4321/finfocus/
make check-plugin-boundaries
make test-kubernetes   # Also test-scorer, test-prometheus (nested plugin modules)
make install-kubernetes  # Also install-scorer, install-prometheus, install-recorder
```

```bash
go test -run TestName ./internal/cli/
go test -race -shuffle=on -count=3 ./internal/<pkg>/...   # Parallel-safety check
./bin/finfocus plugin list --output json
```

- VS Code extension (`packages/vscode-finfocus`): `make test-vscode-extension`
  runs only the unit tests. The editor tests need a display and download VS Code
  1.90.0 and stable: `cd packages/vscode-finfocus && xvfb-run -a node_modules/.bin/vscode-test`
  (`.vscode-test/` is ignored). Set `FINFOCUS_BINARY` and `FINFOCUS_FIXTURE_PROJECT`
  (a deployed `testdata/sourcepos/nodejs/program` stack, with `NODE_PATH` at its
  `node_modules` and `PULUMI_BACKEND_URL`/`PULUMI_CONFIG_PASSPHRASE`) to run the
  real-CLI case; it skips otherwise. `minFinfocusVersion` is `0.5.10`, the
  first published core release whose overview JSON includes `location`, and it
  can name only a release that already exists. If the `pnpm` shim fails with a missing
  corepack `pnpm.cjs`, run `mise install`: `mise.toml` pins `pnpm`, to the same
  version as `packageManager` in `package.json`. Lift `minimatch` below 11 only together with `glob` below 14
  (`packages/vscode-finfocus/pnpm-workspace.yaml`). glob 10 and 13 treat pattern
  parts as regular expressions, and minimatch 11 does not produce those, so the
  editor runner would match nothing (#2342).
  `@types/vscode` must not be newer than `engines.vscode` (`vsce package`
  fails with "greater than engines.vscode", #2431 broke the VSIX build on
  main), so Renovate is off for it: raise both together by hand.
  `@vscode/test-cli` stays below 0.0.16 for the same VS Code minimum: 0.0.16
  needs mocha 12, which VS Code 1.90 cannot load (`ERR_REQUIRE_ESM`, #2557).
- VS Code extension process ownership (`packages/vscode-finfocus/src/shutdown.js`,
  `processTree.js`): `node --test "test/integration/*.test.js"` runs real process trees
  (needs `bash` for job control, Linux or macOS); `real_cli_shutdown.test.js`
  also needs `FINFOCUS_BINARY` and `FINFOCUS_FIXTURE_PROJECT` with a plugin
  under `FINFOCUS_HOME/plugins`. `Runner` handles reap the session after every
  exit, and tests that fake `spawn` must pass a fake `shutdown`, or the reap
  reads `/proc` for the fake pid. A sweep confirms only after two empty
  listings in a row: on macOS a descendant appeared right after a single empty
  `ps -E` listing (#2321). The Windows test walks parent pids and keeps a child only
  when it is no older than its parent: Windows reuses pids and keeps a dead
  parent's pid, so boot processes (`csrss.exe`, `wininit.exe`) looked like
  finfocus's children.
  The first Windows listing blocks for seconds, longer than a whole
  preview can take, so the real-CLI test holds the Pulumi program open with
  `test/fixtures/real/hold-preview.mjs` (through `NODE_OPTIONS`). Keep that hold.
- VS Code extension content rules (`packages/vscode-finfocus`): resource text
  from `finfocus overview --format json` is untrusted. The hover takes it only
  through `MarkdownString.appendText` (never trusted, no HTML), the tree uses
  plain-string tooltips, and the webview writes it with `textContent`.
  `test/unit/hover_safety.test.js` pins the hover. Deployed-state results are
  cached (`src/cache.js`, files under `globalStorageUri`; workspace storage is locked per live extension host): the key is the stack's
  `lastUpdate` and `resourceCount` from `pulumi stack ls --json`, the settings and
  project-config hashes, the finfocus version, and a TTL; a preview, an untrusted
  workspace, and an `incomplete` result never touch it. An unpriced row is one
  whose `display.projected` is the `-` pinned under `placeholders` in
  `contract/overview-fields.json` (an explained failure prints `ERR` and has an
  `errors[]` entry); the JSON cannot say why, so `src/completeness.js` decides by
  stability across two runs. `test/editor/performance-real.test.js` (opt-in with `FINFOCUS_BINARY` and `FINFOCUS_FIXTURE_PROJECT`; it runs a real preview) hands `PULUMI_CONFIG_PASSPHRASE=''` to the `Runner` itself: the editor host drops the empty variable and the preview then exits 1. `performance.test.js` checks the typing pause only with `FINFOCUS_PERF_PAUSE=1`,
  which only the nightly sets: the limit failed twice on macOS runners with no
  extension change (#2267). The extension never formats
  money: it shows the `display` strings. Parser tests mutate every path in
  `contract/overview-fields.json`; adding a required JSON field means adding
  it there.
- `make lint` checks golangci-lint's version against `mise.toml` and runs
  `mise which golangci-lint`. Install it with `mise install` (`make tools`).
  Do not point `GOLANGCI_LINT` at `$(HOME)/go/bin/golangci-lint`: that copy
  can lag the pin and reject the current config.
  `go-licenses` rejects a standard library that lives under the module cache
  (`pkg/mod/golang.org/toolchain`). Put the Go from `mise which go` on `PATH`
  with `GOTOOLCHAIN=local` so `GOROOT` is that install.
- The CLI reference pages in `docs/src/content/docs/reference/cli/` are
  generated by `tools/gendocs` (`internal/clidocs`) from the production command
  tree, including what `ax.Execute` mounts. Never edit them: change the help
  text and run `make docs-cli`. `TestCommittedReferenceIsCurrent` and the CI
  validate job fail on a stale tree. A new command also needs a link in
  `reference/cli-commands.md` (`TestOverviewLinksEveryPage`).
- Commands and sample output on the quickstart, budgets, carbon, and
  `cost projected` pages come from `testdata/docs/*.txtar` (testscript, run by
  `internal/docexamples` with the real binary, #2198). Never edit a block under an
  `<!-- example: ... -->` comment: edit the archive and run `make docs-examples`.
  The generated page has no comments, so copy a changed `Example` into
  `cost-projected.txtar`. Fixture prices are fixed, and the stand-in `pulumi`
  dates the stack 36 hours ago so drift never shows. Keep new output free of
  dates and month-to-date math.
- The docs site renders Mermaid with its dark theme in light mode too
  (`docs/astro.config.mjs`), so node text defaults to `#ccc`. A `classDef` that
  sets `fill` must also set `color` at 4.5:1 or better (#2213).
- CI cost tracking (`docs/src/content/docs/guides/ci-cd-cost-tracking.md`):
  the deploy and daily examples share `cost-history-${{ github.ref_name }}`
  and set `queue: max`. The default single pending slot lets a scheduled
  collect cancel a queued push before `pulumi up`.
- `pkill golangci-lint || true` clears a parallel-runner conflict. Lint can run
  longer than five minutes.
- `docs/.vale.ini` lists every ai-tells rule at `suggestion`, because the
  package ships them at error and Vale cannot lower a whole style. After
  bumping the ai-tells URL, list every new rule and remove every dropped one,
  or `scripts/check-vale-ai-tells.sh` fails. Each rule turned off or lowered
  there carries its reason inline; keep that when changing one.
  `Google.Spacing` and `Google.LyHyphens` stay at the style default, error.
  A Go selector in prose (`filepath.Match`, `config.Port`) needs backticks,
  or Spacing reads `x.Y` as a missing space. LyHyphens matches any `ly-`
  token, including `early-month`; rephrase that instead of lowering the rule.
  `Vale.Spelling` and `Vale.Terms` stay at the Vale style default, error.
  `docs/.vale/styles/config/vocabularies/FinFocus/accept.txt` lists exact
  product terms (`FinFocus`, `HuJSON`), and each entry also enforces that
  casing. A lowercase command, plugin id, or field name goes in backticks,
  which Vale skips. Every page's front matter title is skipped
  (`IgnoredScopes`, a global-only key), because a generated page under
  `reference/cli/` is titled with its command path (`finfocus __schema`).
  The rest of those pages is checked: fix a hit in the command's help text.
  `docs/.vale/styles/` is git-ignored except the vocabulary.
- After a rebase, run `go vet ./...` before trusting `make test`. A widened
  interface (for example `engine.ResourcePricer`) breaks test doubles that
  another merged PR added, with no git conflict.

## Architecture

| Package | Role |
| --- | --- |
| `internal/cli/` | Cobra commands, routed through `ax.Execute` (ax-go) |
| `internal/engine/` | Cost orchestration, cluster allocation, rendering |
| `internal/pluginhost/` | gRPC plugin launch, connect, cleanup |
| `internal/registry/` | Discovery in `<home>/plugins/<name>/<version>/`, install |
| `internal/ingest/` | Pulumi plan and state parsing |
| `internal/stackload/` | Shared Pulumi state and preview snapshots, inventory, and safe input status |
| `internal/proto/` | Adapter: descriptors, pre-flight validation |
| `internal/router/` | Plugin routing with priority and fallback |
| `internal/analyzer/` | Pulumi Analyzer gRPC server |
| `internal/tui/` | Bubble Tea v2 / Lipgloss v2 (`charm.land` imports) |
| `internal/config/` | Two-tier config |
| `plugins/{kubernetes,scorer,prometheus}/` | Nested modules; never import core |

Entry point `cmd/finfocus/main.go`. Exit codes: 0, 1 (ax `ExitInternal`), and
the budget code from `cost --exit-code` (default 1), preserved through
`ax.Execute` by `cli.toAxExitError`. User-input errors (flag combinations,
malformed input files, bad dates) exit 2 through `toValidationError`
(`ax.ExitValidation`). Codes 3 and 4 (`ExitNetwork`, `ExitAuth`) are not used yet.

### Configuration Resolution

- Project settings (config, dismissals): `--project-dir`, then
  `FINFOCUS_PROJECT_DIR`, then the nearest `Pulumi.yaml` (`$PROJECT/.finfocus/`),
  then `~/.finfocus/`.
- Global resources (plugins, cache, logs): `FINFOCUS_HOME`, then
  `PULUMI_HOME/finfocus`, then `~/.finfocus/`. With none of those, it is
  `./.finfocus` (`config.UsesWorkingDirFallback`).
- Project `config.hujson` overrides global at the top-level key (shallow
  merge). The global loader migrates a legacy `config.yaml` to Hujson on first
  read; a legacy project `config.yaml` is read as an overlay and left as it is.
- Environment overrides apply once, after that merge (`NewWithProjectDir`,
  `resolveEnv`), so they beat both files. `FINFOCUS_PLUGIN_*` names resolve
  against the plugins either file names, as the Config page does; a key
  spelling the winning file sets beats the replaced file's spelling of the same
  segment (`layeredPluginKeys`). Never apply them to the global tier before the
  merge: a project section would replace them (#2318).
- A broken plugin name is reported, never resolved (#2332): one plugin spelled
  two ways (`custom_billing` and `custom-billing`, or a filename against a
  catalog or install name) and a `FINFOCUS_PLUGIN_*` variable that matches no
  known plugin come from `config.ValidatePluginEnv` (the scaffold's health
  variables are exempt, `isPluginRuntimeEnv`). The root pre-run prints
  them to stderr once per root command (`reportPluginEnvIssues`), the Config page
  lists them (`Page.Warnings`, tiers instead of paths), and `config validate`
  reports them as errors (`valid: false`, exit 2) because the config is
  misconfigured. `config validate --file` checks only that file and skips them. `pluginEnvSeverity` is the one switch that makes every other
  command fail on them too. Never add code that picks a spelling.

## Key Patterns

- A broken or ambiguous user config is reported, never resolved by guessing.
  The message states the key or variable, the files, what it breaks, and how
  to fix it, never a value. Print it on stderr where it happens, and make `config validate`
  report it as an error. Keep the severity in one place so a warning can become
  an error later. #2332 and #2333 are the pattern.
- `RunE`, not `Run`. `cmd.Printf`, not `fmt.Printf`. Defer cleanup right after
  acquiring a resource. Dates accept `2006-01-02` and RFC3339.
- Pre-flight validation (`internal/proto/`, `pluginsdk` validators) returns a
  `$0` placeholder with a `VALIDATION:` note (plugin errors use `ERROR:`) and
  still calls the plugin for valid resources. A resource with `ref.*` tags and
  no SKU uses `ValidateProjectedCostRequestLenient`.
- Logging: `--debug` > `FINFOCUS_LOG_LEVEL`/`FINFOCUS_LOG_FORMAT` > config >
  info/console. `FINFOCUS_TRACE_ID` injects a trace id.
- Web logs viewer (`specs/1925-web-logs-viewer/`): off by default. Enabled by
  `FINFOCUS_WEB_LOGS`, then `web.logs.enabled`, then false, through
  `config.ResolveWebLogs`; a bad env value is exit 2 when a dashboard will run.
  `internal/weblog` is a leaf: it imports only `config` and `history` (for the
  shared redaction rules) and never `cli`, `webui`, `registry`, or `pluginhost`.
  `internal/webui` imports it only for the types behind its `LogSource`
  interface. `packages/zerolog-viewer` must stay self-contained (nothing outside
  its `src/`, no network, no `innerHTML`); `packages/zerolog-viewer/test/boundary.test.mjs` enforces it.
  Viewer tests read only files inside that package. Shared fixtures live in
  `packages/zerolog-viewer/test/fixtures/`, and `TestVendoredViewerFixturesMatch`
  fails when they differ from `internal/weblog/testdata` (#2018). The boundary
  test also fails when a path in `test/` leaves the package.
  Redaction covers fields only; `message` is shown as written. A failed
  preview's log lines below debug carry no Pulumi CLI output: both call sites
  log `stackload.Redacted(err)` at warn and the raw error at debug (#2093). `buildEntry`
  reads JSON, then `zerolog.ConsoleWriter` text (the default log file format),
  then raw. A line that starts with `{` and does not parse is withheld, never
  shown raw, since a cut event hides its credential fields from redaction.
  `GET /api/logs/status` stays registered when logs are off and answers `200`
  with `enabled` false (#2013). The nav probe shows the entry only when
  `enabled` is true. `/api/logs/stream` stays unregistered when logs are off,
  and the Logs view must not open an `EventSource` against it.
  A `gap` event counts entries already evicted from the ring
  (`Snapshot.Missed`). The page says they were dropped from the buffer. The
  count is the eviction hole, including one noticed after a reconnect.
- Multi-stack web (`specs/2015-multi-stack-web-tabs/`): `--stack` is a
  `StringArray` that `normalizeStackList` splits on commas (a lone empty value is
  no stack; a name is checked as a URL segment only when two or more remain, so
  `org/proj/stack` still works alone). Two or more names go through
  `validateStackList` (exit 2) and `runWebStacks`, which builds every `webStack`
  but starts none: the browser starts one with `POST /api/stacks/{name}/activate`
  (a `sync.Once`), and opening `GET /s/<name>/` starts that stack through the same
  `activateSelf` (API requests under the prefix never do). Both routes exist on
  the root only. Only Overview renders the passphrase prompt and load failure, so
  `#stack-notice` links a `locked` or `failed` active stack to its Overview from
  any other view. The root shell names the
  stacks in `<meta name="finfocus-stacks">`, only for two or more, so `app.js`
  decides about tabs at boot with no request: a top-level `await` on a fetch
  hangs every frontend harness, whose `fetch` never settles, and would block a
  real page behind a hung server. One Pulumi stack is named instead in
  `<meta name="finfocus-stack">` (`Options.StackName`, from
  `checkWebProjectSource`; none for plan, state, or Terraform input): a lone tab
  with no routing, activation, or `/api/stacks` request (#2088).
  `runWebSession` copies that name into `params.stack`: the pipeline otherwise
  re-reads the workspace selection at load time, after any passphrase wait, and
  could price another stack under the label. It also sets
  `params.workspaceStack`, so `bindStackESC` keeps the root ESC source: the
  `pulumi stack ls` name can drop the organization that the workspace selection
  carries, and `orgFromStack` picks the ESC organization from the stack name.
  It is display text (may be `org/proj/stack`), so keep it out of `base()` and
  `stackState.multi`. The lone tab reads `snapshotStackState` from the stream:
  `passphraseRequired`, then `ready`, then the snapshot's `failed`
  (`Session.failedLocked`, the same rule as `stackState`). Tab states are `idle`, `loading`, `locked`,
  `ready`, `failed`; `locked` is tested first because a rejected passphrase
  records a failure and prompts again, `ready` before `failed` because a failed
  on-demand preview records a failure on a stack that works, and `Session.Failed`
  needs `SetPipelineEnded` (called when `webStack.start`'s `Run` returns, and it
  publishes a snapshot when a failure exists, since the `error` event arrives
  while the pipeline still runs), so a retry that is still loading reads
  `loading`. Tab markers (`STACK_STATE_MARKERS`, #2098): `loading` is a
  `progress` marker with no ⚠, `locked` and `failed` are `warn`, and `idle` and
  `ready` have none. The lone tab has no state, and no marker, until the
  stream's first event, so reloading a ready stack never announces `loading`.
  `markTab` writes text and `aria-label` only when they change. Only the selected stack's stream refreshes `/api/stacks`, so a stack
  still `loading` behind another tab is polled (`STACK_POLL_MS`) until it
  clears. One overview stream is open, and a
  switch runs unmount, `stream.reset()`, activate, start, mount. The root
  `--stack` is a list while subcommand `--stack` flags are strings: never read it
  with `GetString` or `Value.String()` (a list renders as `[dev]`); use
  `stackFlagName`. `--import-cloud-history` rejects a list. A view that covers
  more than the active stack (Compare, #2647) reads `ctx.stacks` and never polls
  `/api/stacks` itself. Its states are unknown until the first `onChange(true)`. The
  e2e fixture `pulumi.sh` supports `WEB_STACKS`, `WEB_STATE_DIR`, and
  `WEB_FAIL_STACK`. A table that is loading already has a `No resources.` row, so
  wait for a real resource name, not `tbody tr`.
- `ax.Execute` mounts `--format json|human`, `--dry-run`, `--yes`, and
  `--idempotency-key` on every command, plus `__schema` and `mcp-server`
  (`--mcp` is the stdio alias). A command must not redeclare `--format`;
  Cobra rejects it.

## Testing

- **Testify only** (`require` to stop, `assert` to continue); see `AGENTS.md`.
  Never write `if got != want { t.Errorf(...) }` or raw `t.Fatalf`.
- **TUI changes**: render the view and read it, then run
  `go test -run TestGolden ./internal/tui/...` (`UPDATE_GOLDEN=1` to
  regenerate). `assert.Contains` alone is not enough.
- **Refused connections**: assert the `dial tcp` prefix, never
  `connection refused`. Windows words it differently, and only the nightly
  runs the full unit suite there. Use a privileged port (2, 3), not a closed listener.
- **Expected plugin failures**: log expected errors with `t.Logf`; fail only
  when the required error is absent. `connection refused`, `context deadline
  exceeded`, or `EOF` in logs of a passing test are normal.
- **No recovered nil dereference in a test**: a fake that embeds a nil interface
  must define every method the code calls. `recover()` hides the fault on Linux,
  but on Windows Go 1.27 can crash the whole test binary with "exception
  dispatched below goroutine stack bottom" (golang/go#81238, #2506).
- Coverage targets (80%, 95% on critical paths) are in the constitution.
- **Frontend tests** (`internal/webui/frontendtest`): never pass a DOM double
  to `assert.equal` or `deepEqual`. Write `assert.ok(a === b, 'why')`. On a
  failure Node prints both nodes, and each links to the whole document: one
  failed focus check used 12.5 GB and took down WSL (#2646). Agents cap every
  run, above all a mutation check:
  `systemd-run --user --scope -p MemoryMax=2G -p MemorySwapMax=0 node --max-old-space-size=400 --experimental-vm-modules --test <file>`.

### Parallel Tests

Call `t.Parallel()` at the top level and in each `t.Run`, except:

- Tests that touch process-wide state: `t.Setenv`, `t.Chdir`, `os.Setenv`,
  package-level variables, `config.ResetGlobalConfigForTest`/`SetGlobalConfig`,
  or anything that builds a root command (`NewRootCmd*` sets the resolved
  project dir), including helpers such as `stubHome` and `WithEnv`.
- A test that writes a binary or script and then executes it. A concurrent
  fork inherits the write fd and the exec fails with `text file busy`
  (golang/go#22315).
- Mark them `//nolint:paralleltest // <reason>` above `func` (or on the
  `t.Run`/`for` line for some subtests) only when the state is reached
  through a helper. `paralleltest` already skips a test that calls
  `t.Setenv` or `t.Chdir` itself, and `nolintlint` then fails the marker as
  unused; give that test a plain comment instead.
- Do not share a mutable fixture across subtests; production code mutates
  protos in place. In a parent with parallel subtests use `t.Cleanup`, never
  `defer`.

### E2E

- `test/e2e/` is its own module and must run the real `finfocus` binary;
  never stub cost values. It cannot import `internal`. A helper that must
  (`internal/history/seedhistory`) is `go run` from the repo root (`cmd.Dir`),
  not a file outside the module. AWS E2E needs `PULUMI_CONFIG_PASSPHRASE` and
  `~/.pulumi/bin` on `PATH`.
- `make test-e2e` gives the run a temporary `FINFOCUS_HOME` and installs
  `aws-public` at `E2E_AWS_PUBLIC_VERSION` there once. That Makefile variable
  is the only pin (Renovate bumps it); `make test-e2e E2E_AWS_PUBLIC_VERSION=vX.Y.Z`
  selects another release. A failed install stops the run and prints the
  installer error. The run does not add, change, or remove anything under the
  developer's `~/.finfocus/plugins`. `TestProjectedCost_EC2_WithoutPlugin`
  points its own finfocus and Pulumi processes at an empty home.
  The runner exports that home before `go test`, so `test/e2e/aws` (its own
  test process) uses it too. `-cleanup-plugins` does not uninstall the pin
  during the run; the temporary home is deleted when the runner exits.
  `-install-plugin` installs one extra plugin into that home.
- The run-rate half of `make test-e2e-kind` uses its own temporary home. It
  installs the kubernetes plugin built for that home and the same aws-public
  pin (with `--metadata region=us-east-1`). `TestCostCluster_KindHistorical`
  keeps a separate temp home: run `test/e2e/kind/setup.sh`, apply
  `test/e2e/kind/prometheus.yaml`, then
  `go test -tags e2e_kind -run '^TestCostCluster_KindHistorical$' ./...` from
  `test/e2e` (its own module; a bare run from the repo root skips it) with
  `FINFOCUS_BINARY` set.
- Real-stack checks use `../finfocus-demo` (stack `dev` in Pulumi Cloud, AWS
  creds from an ESC environment attached with `pulumi config env add`; it
  rewrites the tracked `Pulumi.dev.yaml`; never commit that change, since the
  demo's CI has its own credentials). The stack stays deployed so it has real
  billing data; checks against it are read-only (`stack export`, `preview`),
  never `up`, `destroy`, or `refresh`. Web Cost reads deployed state plus
  history, while Estimate and Recommendations include preview-only creates
  through the shared inventory. Never
  `pkill -f <name>` or `pgrep -f <name>` from a shell whose own command line
  contains the name: it matches and kills the shell. Anchor the pattern.
- The aws-public router starts a per-region child
  (`finfocus-plugin-aws-public-<region>`) that can outlive the router when
  finfocus is SIGKILLed or the child leaves the plugin's process group. Check
  `ps` for orphans after local runs.
- Remote-write fixtures need `storage.tsdb.out_of_order_time_window` in the
  Prometheus config and a window relative to now. A fixed date is rejected as
  out of bounds once a newer sample exists, and later falls out of the 15-day
  retention.
- `E2E_AWS_PUBLIC_VERSION` is the aws-public pin for `make test-e2e`, the
  run-rate half of `make test-e2e-kind`, and the nightly E2E jobs (they read
  the Makefile line; Renovate bumps it).
- Web plugin e2e uses the production seams `FINFOCUS_CATALOG_FILE` and
  `FINFOCUS_GITHUB_API` (a stand-in catalog and GitHub API). They are not the
  user-configured registries in `specs/2022-custom-plugin-registries/`.
  `webEnvironment` strips every `FINFOCUS_*` value before
  `fixtureEnv` is appended, so pass those two through `fixtureEnv`.
  `GITHUB_TOKEN` is not stripped. Do not mention the seams in user docs.

### Integration Tests (`test/integration/`)

- `helpers.CLIHelper.Execute` must go through `ax.Execute`; a bare
  `cli.NewRootCmd().Execute()` lacks `--format`, `--dry-run`, `--yes`, and
  `--idempotency-key`.
- Tests built with `helpers.NewCLIHelper(t)` and no `WithEnv` read the real
  `~/.finfocus/config.hujson`. Compare the failure *set* with a pre-change
  baseline, not the count.
- Setting `HOME` for a `go`/`make` child moves Go's caches when `GOPATH` is not
  exported (CI); cleanup then fails on read-only module files. Pass the real
  `GOMODCACHE`/`GOCACHE` (see `scaffold_build_test.go`). Reproduce with
  `env -u GOPATH go test ...`.
- `config.yaml` fixtures are intentional legacy input for auto-migration.
- A plugin that advertises a provider list is not asked about another
  cloud. `cost projected` therefore has no `declined by kubernetes` note
  for an AWS resource when only the kubernetes plugin is installed. A
  kubernetes type that plugin does not price, such as a ConfigMap, still
  carries the decline. The recorder advertises only `test`, so an engine
  path that must reach it uses a `test:` type.

## Releases

- Patch releases alternate: odd patch versions (v0.5.11, v0.5.13) are bug-fix
  runs, and even ones (v0.5.12, v0.5.14) are feature releases. File a new bug
  against the next odd milestone and a feature against the next even one.
- A milestone after v0.5.20 holds at most 5 issues, open and closed together.
  When the next one is full, use the following milestone of the same parity,
  creating it if needed. "Future Enhancements" is a backlog and is not capped.
- release-please manages `CHANGELOG.md` and versions; never edit them by hand.
  A `feat` below 1.0 bumps the patch.
- A new nested plugin goes into `release-please-config.json` with
  `initial-version` and its path in the root package's `exclude-paths`. Do
  not add it to `.release-please-manifest.json`: a hand-written `0.1.0` makes
  the first release `0.1.1`. The release PR adds the entry.
- `release-monorepo-plugin.yml` builds any `<name>-vX.Y.Z` tag from
  `plugins/<name>/cmd`; a new plugin needs no release workflow change. Plugin
  tag prefixes must not start with `v`.
- Plugin tests, lint, and `go mod tidy` run in the reusable `plugin-ci.yml`,
  called by a `plugin-<name>.yml` per plugin that runs only when the plugin's
  files change. A new plugin needs its own caller (copy `plugin-scorer.yml`)
  and `test-<name>`/`lint-<name>` Make targets, or CI never tests it.
- Nested modules must pin the same `finfocus-spec` as the root `go.mod`; the
  sync step in `ci.yml` compares them. Add a new plugin's `go.mod` to its
  module list.
- `k8s.io/kube-openapi` in a nested module must be the version
  `k8s.io/apimachinery` requires; never bump it alone (#2290). `go mod tidy`
  accepts a mismatch, and only a build fails. Renovate is turned off for it.
- release-please gives a commit to every package whose files it touches, and
  `BEGIN_COMMIT_OVERRIDE` rewrites it for all of them. Land a `finfocus-spec`
  bump on its own as `deps: bump finfocus-spec to vX.Y.Z` before the feature
  that needs it. A `feat` that also edits `plugins/*/go.mod` becomes a feature
  of every plugin (0.5.4: #1922 listed historical carbon in four plugins that
  only changed `go.mod`). `deps` renders under Dependencies; the plugins take
  the top-level `changelog-sections`, which hide `docs` and `refactor`.
- The VS Code extension releases as `vscode-finfocus-vX.Y.Z`
  (`release-vscode-extension.yml`). That tag starts with `v`, so any workflow
  that selects core releases with `startsWith(tag, 'v')` must also exclude
  `vscode-finfocus-` (goreleaser, nightly); docker's tag pattern is
  `v[0-9]*`. `release-monorepo-plugin.yml` already skips `v` tags.
- `make install-<plugin>` stamps the version from
  `.release-please-manifest.json`. A test that installs a plugin reads that
  file too; a hardcoded version fails only on the release PR, once the bump lands
  (`TestCarbonPlugin`, release 0.5.4).

## Pulumi Integration

- Always pass `-X` to `pulumi api`, and check a write with `--dry-run` first:
  a raw path can resolve to a write
  (`.../update/{updateID}/events -F ...` chose `RecordEngineEvent_update`).
- Pulumi Cloud stack metadata (spike on 2026-11-30): annotations
  (`.../annotations/{kind}?source=`) are per stack, accept a custom kind and
  JSON object, PATCH replaces the body, and the API has no DELETE for them
  (writing `{}` is accepted and blanks one).
  `source` is a separate namespace. Two writes with `version=1` both got 204
  and no earlier body was readable, so treat writes as last-writer-wins.
  `version` appears to select `<kind>/vN` (inferred from 404 text; a write with
  `version=2` was not tried), although the OpenAPI text calls it optimistic
  concurrency that returns 409. Tag writes accept no precondition, and neither
  write can be conditioned on the stack update version. `pulumi up` merges its tags over existing ones
  (`GetMergedStackTags`), so custom tags are kept unless `pulumi:tags` sets the
  same name. The console shows custom tags but not stack annotations: its
  2026-11-30 JavaScript defines the stack annotation calls and never uses them.
  The API cannot list annotations, so a reader must know the kind and source.
  The Context API graph schema (preview) has `resource` and `stack` nodes and
  no annotations or stack tags; a query returns 402 without an Enterprise or
  similar plan.
- `cost projected` JSON: `finfocus.stack.complete` only means state loaded.
  Failed pricing calls are listed by origin (`splitStackErrors`):
  `finfocus.errors[]` for plan resources, including unchanged ones the preview
  lists, and `finfocus.stack.errors[]` for unchanged resources appended from
  state (`OriginState`). finfocus-action reads both. Their rows carry
  `NO_COST_DATA`, the same code as a type no plugin prices, and repeat the
  failure only as message text. When only the old side of an update or
  delete has no price (declined or failed), the row has no `error`,
  `beforeMonthly` is 0, and `beforeError` gives the reason
  (`DiffEntry.beforeError`, #2604). aws-public prices an unknown SKU at `$0`
  with a note instead of declining it, so that row has no `beforeError`. An
  entry does not prove a missing price: a carbon failure, or a failed plugin
  whose fallback priced the resource, is listed too. For a state resource, join the list with the
  row's `error`, as `cost-check-hook.sh` does. For a plan resource, the hook
  reads `beforeError` on an `update`, and for finfocus before v0.5.17 and a
  failed `delete`, a row with no `error`, a `beforeMonthly` of 0, and an entry
  that is not `carbon enrichment failed` (#2603). A `delete` that has only
  `beforeError` keeps the increase checks on: no plugin prices types such as
  `random:index/randomId:RandomId`, and deleting one must not hide an increase.
  A failed billed-rate lookup goes to `finfocus.basisErrors[]` and is not a
  pricing failure.
- A rename or removal in that JSON needs its consumers updated, not only a
  producer test: finfocus-action (`src/totals.ts`, `src/types.ts`), the
  cost-check skill and its hook, and the implement-recommendations playbook.
  finfocus-action does not read `deltaMonthly`; the hook and playbook do.
- `pulumi preview --json` nests resources under `newState`; ingestion must read
  `inputs` and `type` there or plugins get `InvalidArgument`. A step has no
  top-level `type`: call `PulumiStep.ResourceType()`, never read `step.Type`
  (the overview showed no costs for preview-only resources until it did).
  Test fixtures must carry the type only under `newState`, as Pulumi emits it.
- A default `pulumi preview --json` omits unchanged resources but still
  reports their count in `changeSummary.same`; `--show-sames` lists them.
  `internal/stackload` merges state and preview for `overview`, `cost projected`,
  `estimate`, `recommendations`, and web callbacks. Estimate and recommendations
  cover the live inventory, including unchanged state and preview-only creates.
  Projected budgets and `summary.totalMonthly` retain the plan total;
  `finfocus.stack` reports the separate stack total and safe completeness status.
  `finfocus.emptyPlan` depends only on priceable plan resources, even with state.
  Forecast covers the whole live inventory (plan entries plus unchanged state,
  `DiffResult.StackAfterCosts`, #1903), so a preview never drops unchanged
  resources, though its creates, deletes, and price changes still apply; actual
  costs use deployed inventory plus existing history enrichment
  (`specs/1733-shared-stack-loader/`).
  A saved preview whose URNs name another stack or project than the
  surrounding project's state is not merged (`not_requested`). Plan resources
  keep plan-scoped `ref.*` tags (and cache keys); only the stack total reprices
  one whose refs resolve differently against the full inventory. Test fixtures
  must pair a preview and state from the same stack and project, or the loader
  now drops the state.
- `parent` is the stack, not a pricing reference. Cross-resource refs follow
  `propertyDependencies` only and become `ref.<property>.{urn,type,region,sku}`
  tags (`specs/618-cross-resource-refs/`). The unknown sentinel
  `04da6b54-80e4-46f7-96ec-b56ff0331ba9` is never sent as a tag, SKU, or
  region. A referenced SKU is never copied into the child's `Sku`.
  The target's properties go with them as `attributes.ref.<property>`
  (`internal/engine/ref_inputs.go`, #2738), same provider only. They travel in
  `Properties` under the internal key `__ref.<property>`, which
  `ConvertToProto`, `Validate`, and descriptor JSON skip. JSON-document strings
  are left out, because key redaction cannot see inside them. A diff prices
  "before" with the target's old properties (`baselineRefTags`); `ref.*` tags
  stay planned on both sides. "Unchanged" does not mean "price unchanged": an
  active overview row keeps a `BaselineProjectedCost` only when a referenced
  resource moves its price (`internal/engine/overview_referenced.go`), and
  repricing, delta, billed basis, drift, and the detail panes all test that.
- **AWS region from the provider resource** (`internal/stackload/provider_region.go`):
  an AWS resource gets the `region` input of the `pulumi:providers:aws`
  resource its provider reference (`<urn>::<id>`) names, or its output only when
  the input key is absent, stored as `proto.ProviderRegionProperty`
  (`__providerRegion`). The adapter reads it after the resource's own region,
  availabilityZone, and ARN and before `AWS_REGION`/`AWS_DEFAULT_REGION`.
  The priced region also reads the merged `arn` property, ahead of
  `pulumi:arn`, and skips an ARN that names no region. An input `arn` is not
  this resource's identity (`ingest.StampOwnARN`), so the region lookup must
  not depend on that stamp. A
  secret (envelope or `"[secret]"`), unknown-sentinel, non-string, or blank
  region input gives nothing, and a preview that leaves a provider's region
  unknown clears the deployed one.
  The forward scope (`inventoryProviderScope`, preview over state) annotates
  `Descriptors().Properties`, including unchanged state rows, and overview
  `Steps` projected properties; a delete step's old reference never replaces a
  replacement's new one. `priorProviderScope` (state, then step `OldState`)
  annotates `OldProperties` and delete descriptors. `DeployedDescriptors` and
  overview `State` (`convertStateResources`) use state alone, because actual
  costs and the baseline price read them; an overview row the preview omits
  therefore keeps its deployed region.
  It rides in tags, so projected, recommendation, and actual cache keys cover it.
  The `__` prefix keeps it out of `BuildAttributes`, web redaction, and the
  estimate property list; descriptor and overview JSON and NDJSON strip it.
  With no provider region, the forward scope falls back to the preview's
  `config` (`PulumiPlan.Config`, never logged), ahead of the environment:
  `aws:region` for an `aws` type, `aws-native:region` for an `aws-native`
  type, which falls back to `aws:region` only when its own key is absent
  (`stackConfigRegions`). The prior scope does not read that config, so a
  delete and an update's before side keep only the region the deployed
  provider records (#2405). Overview Delta for that update is unavailable
  when the before side still has no region, availability zone, or ARN region
  and the forward config region differs from `AWS_REGION`, then
  `AWS_DEFAULT_REGION`. A recorded before region, a change to one of those
  inputs, and a config region that matches the environment keep the delta.
  State-only rows never read the preview config. Those are the only two
  config keys; never add a generic `<pkg>:region` rule. Pulumi never emits a
  default provider step. `DeployedDescriptors` and the state paths do not
  read it.
  The analyzer applies the same rule in `Analyze` and `MapResource`
  (`withProviderRegion`), reading the provider resource the engine sends
  with each resource (`provider.properties`), so it needs no URN scope.
  A default provider's properties already hold `aws:region` (#2465).
- **Declaration locations** (`internal/sourcepos`, `specs/2017-vscode-cost-extension/`
  R1): a standard-library leaf. `NewResolver(root, runtime).Resolve(position,
  frames)` takes the innermost `stackTrace` frame that names a regular file
  under the project root (symlinks that leave it are rejected), then falls back
  to `sourcePosition`. Frames under `node_modules` or `site-packages` are
  dependencies and skipped (Pulumi records the SDK as in-root paths). Only
  `go` maps `../`-prefixed module paths through the `go.mod` module path (Go is
  built with `-trimpath`); YAML records only language-host frames, so it never
  resolves. A user-defined resource class records its own constructor line, so
  its instances share one location. Recordings and `expected.json` per runtime
  live in `testdata/sourcepos/`; a Go fixture needs a hand-built `-trimpath`
  binary (`runtime.options.binary`) when the language host picks another
  toolchain.
- **No credential or Pulumi secret reaches a plugin.** One rule each:
  `config.IsCredentialName` (which `engine.isCredentialKey` calls) /
  `skipDottedSegment` for names and `history.IsPulumiSecret`
  for values. They apply to collapsed tags, dotted keys
  (`specs/619-dotted-tag-keys/`), `ResourceDescriptor.attributes`
  (`specs/621-k8s-workload-projected-cost/`), actual-cost tags, and
  `EstimateCost` attributes. Do not add a second rule. `IsCredentialName`
  reads `-` as `_`; never normalize `.` (dotted keys are matched by segment).
- Anything new sent to a plugin must be in the projected cache key; that is
  why keys end in `/tags-`, `/refs-`, `/attrs-` digests and feature suffixes
  (in key order `/growth-v1`, `/pricing-v4`, `/penv-`, `/pricing-spec`,
  `/profile-dev|prod|burst`). `/growth-v1` and `/pricing-v4` version the
  stored response format, not anything sent to a plugin. `/penv-` is the digest of the
  cost clients the engine retained at construction: each client's reported name,
  plus its install name when that differs, and the settings delivered to it. A
  client that reports no settings still counts, so two pricing plugins cannot
  share an entry (#2678). A plugin that cannot price, recommend, or return
  actual cost (a scorer, carbon-only plugin, or usage source) does not.
  Projected cost, actual cost, and recommendations all append it. A settings
  or validate probe must not update another engine's key. An empty digest
  omits the suffix, so a run that retains no cost client still reads a
  pre-upgrade entry on that bare key until the entry expires. A pricing
  plugin writes its own keyed entry and leaves the bare key unchanged.
  Tests of the process-wide helper must not run in parallel and must call
  `ResetPluginEnvDigestsForTest`.
- `ingest.MergeProperties` (inputs over outputs) is the one merge rule for
  state, preview, projected step properties, and collected cost-history
  checkpoints (through stackload): nested maps merge key by key
  (inputs win at any depth), while lists, scalars, and secret envelopes replace
  whole. A shallow merge dropped output-only fields such as
  `rootBlockDevice.volumeId` (#2258). A preview step's `OldProperties` merges
  `OldState` inputs over `OldState` outputs only (old inputs alone without
  them); the step's resolved outputs can be the new state's.
  `MapResource` then copies a usable cloud id to `pulumi:cloudId` and the
  resource's own output `arn` to `pulumi:arn` (`specs/2282-billed-projection/`).
  An input named `arn` is not copied, including when outputs repeat it,
  because that value often names another resource. `ingest.StampOwnARN` is that
  rule for state: `MapStateResource` and `convertStateResources` both call it,
  the latter while outputs and inputs are still separate, because an overview
  row already holds the merge. `actualResourceForRow` sends the stamped
  `pulumi:arn` and must not copy the merged `arn` key. Overview JSON and the
  web payload drop `pulumi:arn` from printed properties (`withoutPulumiARN`);
  the descriptor sent to the plugin keeps it. A same, update, or delete whose forward
  ARN is missing or unknown keeps the deployed output ARN.
  `same` and `update` keep `OldID` when `NewID` is blank or the unknown
  sentinel. `create`, `replace`, and `create-replacement` use `NewID` only,
  so a replacement's old id stays on `OldProperties`. `delete` and
  `delete-replaced` use `OldID`. The sentinel is never copied. Terraform
  mapping does not gain `pulumi:cloudId`. The tags digest already covers
  the keys, so this needs no cache-suffix bump.
- `__`-prefixed inputs (`__defaults`, `__provider`) are Pulumi internals; filter
  them from anything shown to users.
- Analyzer import: `pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"`
  (not `.../proto/go/pulumirpc`).
- `analyzer serve` does not open stack ESC imports. Pulumi already put those
  variables in the process environment, and the stack is unknown until
  `ConfigureStack`. Explicit `esc` configuration is still opened. The ESC
  client is the hand-built one in `internal/esc` (see Plugin Host).

## Plugins

- **Public plugin auto-install** (`specs/2575-public-plugin-autoinstall/`):
  off by default. The key is `plugin_host.auto_install`, not
  `plugins.auto_install` (`plugins` is a map of plugin settings).
  `FINFOCUS_AUTO_INSTALL` and the root flag `--auto-install` override it; an
  explicit flag wins, including false. Bare `finfocus` copies that flag onto
  the overview command it delegates to, because that command is not in the
  parsed tree. A bad environment value exits 2 before the text interface
  starts and before `finfocus --web` listens.
  Candidates come only from embedded catalog entries marked `auto_install`
  (`aws-public` and `azure-public`). An installed plugin covers a provider
  only when the catalog lists that provider by name (not `*`) and the plugin
  advertises `cost_projection` or `cost_retrieval`. An uncataloged
  `plugin.manifest.json` `Providers` list counts. `*` and carbon do not cover
  a provider. Credentialed plugins are never installed. The hook runs for
  projected, actual, estimate, and overview, including `--web`. Projected
  cost installs for the resources `--filter` keeps, and also for a provider
  a kept resource references now or before the change, when the filter
  dropped that target.
  `carryInventoryRefs` type-resolves that target with the opened plugins.
  Anomalies,
  compare, and push reuse the overview pipeline and do not opt in, so they
  neither install nor reject a bad environment value. The analyzer never
  installs. When the switch is on, overview waits for the plan before
  opening plugins; a parser project still opens first, then reopens after an
  install. The off path still opens plugins in parallel with the load. Two
  marked plugins for one provider install nothing and name both. Install
  lines go to stderr through `escWarnFrom.writeLine`.
- **Recorder** (reference/contract plugin): `FINFOCUS_RECORDER_OUTPUT_DIR`
  (default `./recorded_data`), `FINFOCUS_RECORDER_MOCK_RESPONSE`. It
  advertises only the `test` provider, so the engine fallback does not
  send it a resource of another cloud. Its `Supports` declines every resource, so the
  engine never sends it `GetRecommendations`; a CLI test that needs a
  recommendation uses an in-process fake client.
- **Recommendation scorer** (`plugins/scorer/`): opt-in; `SCORER_BACKEND=jev|clef`
  defaults to Jev. Live tests require `SCORER_LIVE_TEST=1`; agents must not run them.
- **Carbon** (`plugins/carbon/`): the carbon source for every cloud and every cost
  plugin, estimated from the resource, never the price; AWS EC2 is only its first
  coverage. Extend this module rather than adding carbon to one pricing plugin.
  Gaps (other clouds, actual costs, which estimate wins over a pricing plugin's
  own carbon) are in the `specs/631-carbon-plugin/` addendum.
- **Tag policy** (`plugins/tag-policy/`): required-tag policy source. It
  advertises only `PLUGIN_CAPABILITY_POLICY_SOURCE`. Rules come from the
  `policy_file` setting (`FINFOCUS_PLUGIN_TAG_POLICY_POLICY_FILE`); unset means
  no rules. A rule matches Pulumi type globs, where `*` crosses `/`. AWS reads
  `tags` laid over `tagsAll`, as an object or a `{key, value}` list. Azure
  reads `tags`, GCP reads `labels`, and Kubernetes reads `metadata.labels`.
  Nil attributes on a matching rule are an error result. A map key the host
  treats as a credential, such as one containing `secret`, is removed before
  the plugin sees it and cannot pass. The same name inside a tag list is a
  string, and the host does not remove it.
- **Policy in cost reports** (#2502, `specs/2502-policy-in-reports/`):
  `(*PolicyReport).evaluate` is the one evaluation, for `policy check` and every
  report. `cost projected` runs it inside `GetProjectedCostDiff`
  (`attachPolicies`) with the prices the diff holds, before `splitDiffOrigins`,
  while indexes still line up. It runs whenever a source is installed, never
  changes a cost or an exit code, and has 60 seconds in total. A missing result
  is `unknown`, never a pass. Causes are logged at debug level there, because
  one warning per resource would bury the costs. A Terraform plan with only
  `no-op` actions returns early, so `addUnchangedPolicy` opens the plugins and
  runs the same diff for its policy report alone.
  Overview checks the rows it already priced (`Engine.CheckOverviewPolicies`),
  never through `POST /api/policy/check`, which prices again. The interactive
  terminal and the web session show costs first; plain, JSON, and NDJSON wait.
  A preview or a plugin reload clears old results before the new check. The
  Policy column and block exist only when a source answered, and Support stays
  the last column, because its text is long.
- `make install-<plugin>` always writes to the real `~/.finfocus/plugins` and
  ignores `FINFOCUS_HOME`. For a scratch home, run `make build-<plugin>` and copy
  the binary and manifest.
- **Terraform names** (#2659): Pulumi HCL's default provider path records
  `<pkg>:index/...` tokens. Each plugin owns its Terraform-to-Pulumi names and
  serves them from `ResolveResourceTypes`; a plugin with an explicit
  `WithCapabilities` list must add `RESOLVE_RESOURCE_TYPES`, or core never
  asks. Every core path that sends resources to a plugin calls
  `resolveResourceTypes` or `prepareRecommendationResources` first. Core caches
  an answer by Terraform type alone, so two plugins must agree on a token. A
  kind in the kubernetes `kindTable` lists its Terraform names in the same row.
  `warnNoTypeResolvingPlugin` counts only a pricing plugin for the state's own
  providers, so a resolver such as carbon does not silence it.
- **Agent skills**: all finfocus skills live in `agent-skills/` here,
  including `cost-check` and `cost-drift`. `internal/cli/cost_skills_test.go` pins both to the
  live flags and JSON fields. After editing a skill, rebuild its `.skill` zip
  (`SKILL.md` + `references/`) or the archive test fails.
- **Implement-recommendations playbook**: the MCP resource serves
  `internal/cli/playbooks/implement-recommendations.md` (`go:embed` cannot
  reach `agent-skills/`). `agent-skills/implement-recommendations/references/playbook.md`
  must be a byte copy: edit the embedded file, copy it over, and rebuild the
  `.skill` zip, or the drift test fails. The playbook may name only live
  flags, JSON keys, and the values the JSON emits (`status` is `Active` on
  every live entry; `action_type` is the full `RECOMMENDATION_ACTION_TYPE_*`
  name), all pinned in `cost_skills_test.go`. The prompt and resource are
  declared on `cost recommendations` and add no tool, so
  `testdata/mcp/tools.golden` stays unchanged.

## Package-Specific Gotchas

Rules only. Behavior and rationale live in the named spec folder and the code.

### Config singleton (`internal/config/integration.go`)

- Never call `GetGlobalConfig()`, `GetDefaultOutputFormat`, or
  `GetOutputFormat` while building a command or its flags. The first call
  initializes the singleton without the project overlay, and
  `InitGlobalConfigWithProject` then does nothing. `--output` defaults to `""`
  and `resolveOutputFormatWithConfig` fills it in at run time
  (`TestNewRootCmdDoesNotInitializeConfig`).
- The budget field is `cost.budgets.global.amount`. `config get` accepts flat
  `cost.budgets.amount` for the same scope; in a file the flat key is warned
  and ignored.

### Plugin Host (`internal/pluginhost/`)

Processes and ports:

- The readiness probe is a bare TCP dial. A skipped pending port's listener is
  closed at once, or it would answer for another plugin. Tests that need a
  dead port use a privileged one (2, 3), never a closed ephemeral listener.
- Always `cmd.Wait()` after `cmd.Process.Kill()`. In `ProcessLauncher`,
  `watchProcess` owns the one `cmd.Wait`; cleanup goes through
  `pluginProcess.stop`.
- Core never sets `PORT`; plugins use `--port` or `FINFOCUS_PLUGIN_PORT`.
- A plugin that exits before it binds fails at once (`pluginExitError`). Its
  stderr excerpt is built only from the `message`/`error` fields of JSON log
  lines, masked; free-form stderr is never shown. The only retry cause is raw
  stderr saying `address already in use`. A bind timeout is never retried.
- `StartWithRetry` stops once the caller's context ends and returns the last
  attempt's error. `plugin list` probes use `pluginProbeTimeout` (20s).
- Descendants (`specs/2017-vscode-cost-extension/` R4): Unix plugins get their
  own process group, Linux adds `Pdeathsig`, and nothing calls `setsid`, so
  the VS Code extension sweeps finfocus's session. Core adds no watchdog. On
  Windows `internal/procjob` is a kill-on-close Job Object that plugins and the
  Pulumi child join. The Pulumi child is interrupted through `cmd.Cancel` with
  a 5s `WaitDelay`.
- gRPC interceptors log `InvalidArgument` and `Unimplemented` at debug (handled
  declines); other failures stay at warn.

Settings, ESC, and secrets:

- Secrets never appear in logs, errors, or another plugin's environment.
  Credential names stay on `config.IsCredentialName`.
  `config get`, `config list`, and the Config page mask a `plugins.<name>.*`
  value when the name is credential-like, when the plugin advertised it
  secret, or when no descriptor for that key has been recorded (#2338).
  Recording happens when plugin settings load from the plugin or the plugin
  answers `GetPluginInfo`, including the process that replaces one during
  startup, not when `config get` runs. An empty value stays empty.
  `config get` does not start a plugin. The page's copy of an unrecorded
  key is secret so the editor says the value is set; `LookupSetting` and
  `config set` stay on the credential-name rule. A stored empty value of an
  unrecorded non-credential stays present, so the page can remove it, and
  the value stays concealed. A preview diff hides the stored text of an
  unrecorded key. That concealment does not reject an empty write or treat
  the redaction placeholder as unchanged. A validation error for a concealed
  key names the key and omits the submitted text. The catalog follows the
  process that is running, including the last process in a replacement chain
  and one that replaced a process which did not announce its port. An
  identical advertisement retries a catalog write that failed. A plugin
  number is left unchanged when the submitted text is the same exact value,
  such as `1e3` and `1000`. That comparison uses rationals, so a large
  integer is not rounded. Catalog writes merge one plugin at a time under
  the config file lock (#2338).
- `NewClient` injects settings before `Launcher.Start`: `descriptor.env`, or
  `pluginhost.GenericPluginEnv` (`FINFOCUS_PLUGIN_<NAME>_<KEY>`) with no
  descriptor. A parent value already set, including empty, is left alone. The
  names are read back by one resolver (`internal/config/plugin_env.go`,
  longest plugin name wins). Do not inject from redacted `pluginValue` or
  `config.effective()`.
- After `GetPluginInfo`, `NewClient` restarts the process at most once when
  advertised settings change the injected pairs, before the version check.
- ESC is the highest-precedence source, only for names the plugin advertises
  or that `esc.plugins.<name>.variables`/`.credentials` list. The cache key
  hashes the name, ESC reference, and revision, never the value. The `esc`
  section is top-level. Stack selection uses the same active backend as ESC
  auth and never another backend's stack. The ESC client is hand-built
  (`internal/esc`): open calls use `recover()`, and never read
  `GenericOpenAPIError.Body()`.
- While web logs are on, `startPlugin` drops `FINFOCUS_LOG_FILE` from the
  plugin environment and tees stderr into the log hub. Keep the variable when
  logs are off.
- Secure plugin mode (`FINFOCUS_SECURE_PLUGINS`, env only, off by default,
  bad value exits 2): enforced by `registry.applySecurePlugins` at the top of
  `Installer.Install` and `Update`. The dashboard answers 409
  `checksum_required` and never offers accept-missing. `internal/registry`
  tests unset it in `TestMain`.

Web and shared processes:

- The cache and resource history are opened once per process
  (`openSharedStores`) and injected. Nothing in the web path opens either file
  itself: a second Bolt open in one process times out. Stack cleanup never
  closes them (`specs/2013-per-stack-web-data/`).
- ESC is per stack. Multi-stack callers go through `bindStackESC`, never the
  raw `--stack` flag. `LoadStackContext("")` reads the workspace stack, so the
  empty case must not rebuild a source.
- Plugin pool (`specs/2016-shared-plugin-pool/`): only a `--stack` list of two
  or more uses it. Before a binary answers `GetPluginInfo` the key is the
  launch environment plus the stack's whole ESC offer, never the launch
  environment alone. One `settingSources` read per request feeds everything;
  never re-read files or ESC. The launch context is `WithoutCancel(requester)`
  cancelled by the pool. Holders get a `Client` copy with cloned `Metadata`.
- Per-request credentials (`specs/2023-per-request-credentials/`): core never
  derives a credential name and keeps no table. Build a service from
  `Client.Conn` or `API`, never a raw connection. `channel` and the declared
  map belong in the pool keys and `DeliveredDigest`. Launchers dial through
  `dialPlugin`, never `ax.GRPCDial`. A process gets credentials only after it
  wrote `PORT=<port>` (`waitForAnnouncedPort`). Keep a credential set out of
  struct fields.
- Dashboard settings apply on the next `NewClient`. The first reload must not
  close the overview pipeline's original clients; later reloads close only
  what the previous reload opened, and `closeReloaded` runs before
  `pipe.Cleanup`.
- A request-scoped context must not own long-lived clients:
  `exec.CommandContext` kills the plugin when it is canceled. Short probes use
  a child of the session context; a reload that keeps clients uses the session
  context.

### CLI (`internal/cli/`)

General:

- **Tests leak into the real `~/.finfocus`** unless they set
  `t.Setenv("FINFOCUS_HOME", t.TempDir())`. A test that fails alone
  (`HOME=$(mktemp -d) go test -run Name`) is order-dependent, not flaky.
- Reject an unknown `--output` before loading state, through
  `unsupportedOutputError` (exit 2). A new command with `--output` goes in
  `outputFormatCases` (`output_validation_test.go`), or `outputIsNotAFormat`
  when the flag is a path.
- Plugin update warnings follow the resolved output format. Cost commands
  with an empty `--output` use `output.default_format` and stay quiet for
  `json` and `ndjson`. Overview's flag default is `table`, so that configured
  default does not silence overview. `updates` is a normal project-overlay
  key (`knownTopLevelKeys`). A release host that answers with an error, an
  unusable version, or a failed custom index is cached for 24 hours. A
  resolved custom entry is cached by that entry, not by the index source. A
  lookup stopped by the caller, including the local two-second budget and an
  aborted web request, is not cached. Reject an unknown `--output` before
  `pricingUpdates` starts that lookup.
- `config validate` and every `cost` pre-run share `ValidateConfigSource`.
- A command that leaves `Args` unset rejects every positional argument:
  `wrapArgumentErrors` gives it `validateCommandName` (exit 2 with a spelling
  suggestion), because Cobra would accept and ignore them. A command that takes
  arguments must declare `Args`.
- Do not put `--plain` on the `cost` parent (`cost history view` has its own).
  Resolve modes with `tui.DetectResolvedOutputMode`, never
  `DetectOutputModeFor`.
- Budget flags (`--exit-on-threshold`, `--exit-code`) are
  `BudgetFlagOverrides` on the command context, never written to the global
  config.
- Budget notifications (`specs/625-budget-alert-notifications/`): stderr only;
  never change stdout or the exit code. Only `${FINFOCUS_NOTIFY_*}` expands.
  `ThresholdStatus.Notifications` is `json:"-"`. Tests swap the client with
  `cli.SetNotificationClientForTest`.
- `analyzer serve` prints only the port on stdout; all logs go to stderr.
- `plugin list` shows the highest semver per plugin; `--all` lists every
  version and starts older binaries only with `--verbose`. Table and JSON share
  one order. Invalid-semver warnings go to stderr.
- `cost estimate --modify` splits on the last colon before `=`.
  `selectorKeys` is the one definition of a match; a selector that matches
  nothing exits 2. `--resource-type` must be a full token whose package
  matches `--provider`.
- `finfocus logs` is a one-shot snapshot through `internal/weblog` and opens no
  logging session. A positive `--tail` uses `weblog.TailDecode` so a 500 MB
  file stays within 5 seconds (#2020).
- `cost anomalies` (`specs/1923-cost-anomalies/`) adds no drift rule: it lists
  rows with `CostDrift` through `engine.SelectAnomalies`. Vendor anomalies
  (`specs/2283-vendor-anomalies/`) come from the plugins through
  `fetchAnomalyRecommendations`, shared with the web Anomalies view.
  `validateInfrastructureInputs` exempts `overview` and `anomalies` by name; a
  new command on that pipeline needs the same exemption.
- `cost blame` (`specs/2763-cost-blame/`): the command, the MCP tool, and
  `GET /api/cost/blame` all run `executeCostBlame`, which opens nothing itself.
  `internal/blame` holds the scoring and never imports `viewmodel`, `cli`, or
  `webui`. Never compare days of different provenance; a missing day is a gap,
  not $0, unless a create or delete is proven. A replacement proves neither, and
  Pulumi gives it a new `pulumi:created`, so that time is no proof either. The
  days whose updates are downloaded must come from `blame.ScoredSpans`, never
  from a second rule.
  Shifts under `--min-delta` are counted for the note in a second scoring pass
  (`hiddenShifts`), never in `baselineTracker`: a shift resets the baseline.
  A stored day counts only when it was written after it settled. A path may
  turn only at a resource that wires others and is known to cost nothing, and
  a failed price is not evidence of that. A plugin's `NotFound`, `InvalidArgument`, or `Unimplemented` means "no
  data", not a failed lookup. Exports are compared in memory in `internal/cli`
  and never stored; only names of changed inputs leave the comparison. Bump
  `history.UpdateListMetadataVersion` when a cached Cloud update gains a field.
  `cost.history.pulumi_cloud.enabled` stays `false` by default. It writes no
  history, so its pipeline leaves `billedDays` unset and sets
  `skipIdentityRecording`. Terraform input carries a stand-in `Snapshot`: test
  `inputResources()`, never `Snapshot != nil`. A self-managed backend numbers
  every update 0, so key updates by `blameUpdate.id()`. Pulumi re-encrypts
  unchanged secrets, so a different ciphertext is not a change.
  `pulumi:created` is the import time of an imported resource, and a real import
  leaves `external` unset: ask for the days before it
  (`ActualCostRequest.BeforeCreation`) before calling a resource new. A change
  partway through a day is one shift (`baselineTracker.completes`). In the
  dashboard, use plugins only inside `costBlameDeps.plugins`, which holds the
  query gate; history downloads run without it.
- `cost cluster` exit codes: gRPC `InvalidArgument` is the user's input (exit
  2) only when the request held nothing else (GetStats, the usage-free
  Allocate). The main Allocate stays exit 1. Keep new failures typed in
  `cost_cluster_build.go` (`*engine.ClusterInputError`,
  `*engine.ClusterPluginMissingError`), not in the CLI.

Overview pipeline and TUI:

- TUI quit waits `overviewShutdownGrace` (2s) for enrichment, then
  `overviewCleanupHandoff` (100ms) for plugin cleanup; a plugin call that
  ignores cancel is abandoned. Cleanup is published when the engine is built
  (`newCleanupPublisher`).
- The overview hands off to `runWebSession` only after plugin cleanup.
- Plugin startup overlaps stack loading (`OverviewPipeline.Run`, #692). Do not
  use `errgroup.WithContext` there: it cancels on `Wait` and would kill the
  plugins. Phase events stay 1..7 and phase 3 (preview) is always emitted, so
  TUI `phaseNames`, web `PHASE_COUNT`, and `webui` `previewPhase` /
  `enrichmentPhase` move with the `OverviewPhase*` numbers.
- An on-demand preview (web Run preview, TUI `p`) goes through one step,
  `applyPreviewToRows`: it applies statuses, diffs, projected properties, and
  ref tags, then `engine.RepricePreviewChanges` prices updates and
  replacements from their after state (#2547). Never apply the `Apply*`
  helpers alone; the rows would keep the deployed price. `plannedCreates`
  then adds and prices the resources only the plan holds, for both. The TUI waits for
  the pipeline to finish (`RunPricedPreview`) and keeps its own
  `Recommendations`, which carry the dismissal delta.
- A startup preview that fails falls back to current state. That is not a load
  failure and must never call `OnError` (#2087). `pulumi stack export` accepts
  a wrong passphrase, so the preview is where a rejection shows up;
  `rejectedPassphrase` reads only the message for an `OperationPlan` error, or
  the unlimited retry asks forever. An empty passphrase is valid.

Web session:

- `--web` on a parser project takes the same `--parse-option` as `cost
  projected` (`webParseTarget`); a regional CloudFormation template fails
  without its region. The page never shows parser text, which can hold source
  lines, so `bindWebPipeline` prints it to stderr. Core never fills in an
  option such as `AWS::Region` itself.
- Overview's projected total keeps a resource pending deletion on purpose (it
  is billed until it is deleted), so it is higher than `cost projected`'s
  After. Not a bug.
- `internal/webui` must not import `cli`, `registry`, or `pluginhost`. Plugin
  page callbacks live in `internal/cli/web_plugins.go` and
  `plugin_settings_web.go`.
- Header nav (#2284, #2785): the view strip holds stack-scoped views only.
  Stack pages that only some stacks need (Carbon, Cluster, Licenses) sit in the
  Reports disclosure, never as a section above the Overview table; Plugins,
  Config, and Logs sit in the Settings one. Both come from `createHeaderMenu`
  (`static/header-nav.js`, a button plus plain links, never `role="menu"`).
  Route links are `.app-header a[data-route]`, so a bare `.app-nav` selector
  misses the pages in either menu, and e2e `webRoute` opens the menu first. `app.js` statically
  imports `header-nav.js`, which imports nothing: every harness that
  evaluates `app.js` links it through `linkApp` (`frontendtest/view_linker.mjs`).
- Long URNs, ARNs, types, and property names wrap through
  `static/text-breaks.js` (`<wbr>` hints, so `textContent` stays exact); never
  shorten one in JavaScript. Never pass an amount through it: `<wbr>` breaks a
  line even under `white-space: nowrap`. A new `static/*.js` import also needs a target in
  `frontendtest/view_linker.mjs`. Auto table layout keeps nowrap amounts in view
  only while the text columns can wrap (`.cost-table`, #1905).
- Licenses (#2785) is a page in the Reports menu (`static/views/licenses.js`).
  Overview shows only a link in the totals bar. The `licenses` of every query
  answer is stack-wide, and a missing key means the stack has none.
  `ctx.navigate('overview', { resource: urn })` opens a resource's detail from
  another view without putting the URN in the address.
- The browser formats nothing and classifies nothing. Amounts, periods, and
  policy come from Go (`internal/viewmodel`) as display strings.
- Overview detail **Declared at** sits after Type. `display.declaredAt` is
  `file:line`. `display.declaredAtNote` is the server sentence when it is
  absent: no recorded location, or no project directory
  (`Snapshot.LocationsResolved` is false, including `--pulumi-state`).
  A Terraform root still has a directory (`Snapshot.UseProjectDir`), so its
  rows say no recorded location.
  `bindWebPipeline` sets that on the session at `OnDataReady`. The page
  inserts a break after each `/` and does not write the sentence.
- `finfocus --web` shuts down on SIGINT and SIGTERM through
  `webui.Server.ServeUntilInterrupt`, which stops catching both signals once
  shutdown starts, so a second signal ends the process (#2297). `Shutdown`
  cancels the root session and every stack session before joining any of
  them, and the multi-stack stop cancels every pipeline before waiting on
  one. The joins have no deadline (`TestReadOnlyQueriesJoinSessionShutdown`).
  Connections still in `http.StateNew` that have not read a request byte are
  closed at the start of that drain. net/http leaves a connection in StateNew
  until the request head has been fully read, so a partial head stays StateNew
  and shutdown may still close it. An unused browser connection would otherwise
  hold Ctrl+C for five seconds (#2680). Do not shorten `shutdownTimeout` to hide
  that wait: it is the budget for a request already in flight.
  Plugins are killed later: in `webStack.stop` → `pipe.Cleanup` for one stack,
  and in the pool's `Close` for a `--stack` list.
  `server_sigterm_test.go` is `//go:build unix`. Under WSL the browser open
  waits `wslBrowserOpenDelay` (1.5s).
- Dashboard engines have no spec loader, as `overview` has none. The policy
  check builds its own (`buildQueryEngine`, with the project-merged config and
  a spec loader) so it prices as `policy check` does. That engine stays off the
  shared cache, whose key records neither the routing nor the loader. Open web
  plugins through `webData.openPlugins`, which records the startup failures.
- The session holds one `*stackload.Snapshot`. Estimate and Recommendations
  read `Descriptors()`; Cost reads `ActualDescriptors()`. Overview appends
  plan-only creates with `engine.AppendPlanOnlyRows` and prices only those.
- A page that reads the inventory applies `--filter` through
  `webData.filterResources`, which calls Overview's `matchesOverviewFilters`,
  never `ApplyFilters`. That one is for the `cost` commands: it matches part of
  a type (`aws_s3_bucket` also keeps `aws_s3_bucket_policy`) and reads `status`
  as a property, so the pages would list other resources than Overview. The
  type is compared before plugins resolve Terraform names. The asset register looks up destroyed resources against the
  unfiltered inventory, or a live resource the filter hides is listed as retired.
- Dashboard push (`internal/cli/web_push.go`, `specs/2279-cost-push-pulumi/`)
  exists only with `--allow-push`. It prices deployed state through
  `OverviewPipeline.PriceDeployedRows` (the `priceRows` step `cost push` runs)
  over `utcMTDWindow`, never the session's local-month `d.dates`. A failed
  capture is reported through `SetPushAvailability`, and report text comes from
  `writers.WriteResult.Display`.
- A session with no Pulumi snapshot (Terraform or a parser project) keeps its
  resources in `webData.inputPlanned`/`inputDeployed` behind `hasInput`. A page
  that prices resources tests `hasInput`. `terraformSource` is only for what
  Terraform alone has (history, workspace, the push message). Check every page
  when adding a source: Overview works from rows and hides a missing inventory.
- Drift and actual cost are set during enrichment. A handler that reads them
  from `Session.Rows()` must answer `503 not_ready` until `Session.IsReady()`.
- `RedactJSON` is one pass with no restore step. A map whose keys are data
  needs `engine.DataKeyed` or `datakey:"true"`, or its records vanish. Do not
  add a second credential-name list or a payload-specific redactor.
- Install progress is a per-operation SSE stream, never the overview bus.
  Settings GET uses `writePlainJSON` with secret values absent.
- Recommendation detail and history endpoints read the session's last
  successful query and never call the plugin again, because ids can change on
  every call (`specs/1921-recommendation-history-web/`).
- `GET /api/estimate/baseline` returns a provider failure as HTTP 200 with
  `status: "unavailable"`, never a 5xx that carries data.
- Run status is one `webui.RunStatus` on the session; do not keep a second
  store. A failed preview sends the browser only "Preview failed". A preview
  whose added rows fail to price is an error (`errPreviewPricing`);
  `NO_COST_DATA` alone is not.
- `renderRoute` moves focus to the new `h2` only if no `focusin` fired since
  the route started. Errors announce through `#view-announcer`, and the error
  section carries no live-region role (`frontendtest/route_focus.test.mjs`).
- A button that disables itself while focused drops keyboard focus to the
  page, and a dialog closing then has nothing to return it to. Refocus after
  the control re-enables (Overview push, #2349). The `overview.test.mjs` DOM
  double blurs a disabled element so such a restore is tested. A live region
  stays mounted while empty. Escape inside an open modal never acts on the
  page behind it. Preventing `cancel` alone does not keep a dialog open:
  Chrome closes it on a repeated Escape without firing `cancel`, so also
  cancel the Escape `keydown` on the document.
- What-If property policy (`specs/2021-estimate-pricing-inputs/`): identity
  keys are exact matches, never suffixes. A new mapping in
  `estimate_inputs_mappings.go` needs its row in the provenance test.
- Proxy access (`specs/2011-web-allowed-host-trusted-proxy/`):
  `webui.ValidateAccess` is the one rule and the bind stays `127.0.0.1`. New
  root flags also change `internal/cli/testdata/schema-root.golden.json`.
- Cluster web hook (`specs/2021-cluster-web-hook/`): uses
  `Session.beginQueryWithin(ctx, 0)`, not the 2-minute `queryTimeout`. A
  discovered policy file is named by tier, never by path. A 503
  `not_ready` stays loading and the view retries when the overview stream
  is ready. A 502 stays a failure.
- The Config page and `config set` write through `config.PatchFile`, never
  `Config.Save` (it folds in environment variables and drops comments). A
  caller mistake is `config.InvalidChangeError` (400); other write errors are
  a generic 500. A new settable key needs a `config.KnownSettings` entry and a
  `defaultValue` case, which makes it a web surface for Principle VII.

### Registry (`internal/registry/`)

- `Open` launches up to 8 plugins concurrently; clients keep
  `ListLatestPlugins` order, sorted by name (router priority ties rely on it).
- With `region` in `plugin.metadata.json`, discovery looks for
  `finfocus-plugin-<name>-<region>` first.
- `DefaultPluginDir()` is `config.New().PluginDir`; install and discovery
  share it.
- Installs are atomic (`stage.go`, #2294): staged in
  `.finfocus-staging-*`, then renamed; `--force` moves the old version to
  `.finfocus-replaced-<version>`. `keepInstalledFiles` carries over old files
  the archive does not ship (no filename table). Discovery and removal skip
  both work-dir names (`isInstallWorkDir`), and recovery runs first under the
  plugin lock.
- Only a confirmed checksum mismatch is fatal, unless secure plugin mode is
  on. The dashboard never offers `--skip-checksum`. The installer never swaps
  an explicit version on its own.
- A latest release with no assets yet is replaced by the newest earlier
  release with assets; an explicit version returns `*NoAssetsError`.
- Monorepo plugins (`tag_prefix`): "latest" is the highest prefixed stable
  semver, never `/releases/latest`; the entry needs
  `asset_hints.asset_prefix`.
- `FINFOCUS_CATALOG_FILE` and `FINFOCUS_GITHUB_API` are test seams, not custom
  registries.
- Custom registries (`specs/2022-custom-plugin-registries/`): global config
  only; a project overlay naming `plugin_registries` fails the merge. Entries
  are never `official` and cannot shadow a built-in name. Installs require
  `checksums.txt`. `plugin update` refuses a plugin installed from one. MCP
  exposes only `plugin registry list`.
- Plugin names (`specs/2278-plugin-name-conformance/`): every name a user
  types goes through `pluginhost.MatchesName` or `ResolveName`; never compare
  it to `client.Name`. Never group or key engine work by `Client.Name`: key on
  the `*Client` (#2300). An old name belongs in the catalog's `aliases`, never
  in Go code. `Name_*` conformance checks only pass or warn.

### Router (`internal/router/`)

- A `$0.00` result is valid and does not fall back; only nil/empty does.
- Higher priority number wins. No routing config means no router; the engine
  then asks every client whose advertised providers include the resource, or
  that advertise none. An empty router result uses the same fallback.
- Provider means the billing cloud. `resourcetype.NormalizeProvider` holds the
  only alias table; never add a provider-name table or split a type token for
  a provider elsewhere.
- `pluginhost.Client.AdvertisesCapability` is the one capability rule. It
  fails open only for a plugin that listed no capability at all
  (`CapabilitiesDeclared`). Usage-only and scorer-only plugins never get a
  pricing `Supports`.
- Routing entries resolve to clients once in `NewRouter`;
  `UnmatchedEntries` lists the rest.

### Engine (`internal/engine/`)

Pricing and plugin calls:

- `hoursPerMonth = 730`; pricing-spec `per_day` uses 30 days (720 h). Do not
  "fix" one against the other.
- Error codes are `PLUGIN_ERROR`, `VALIDATION_ERROR`, `TIMEOUT_ERROR`, and
  `NO_COST_DATA` (`types.go`); `NO_COST_DATA` is not an error.
- A failed plugin call keeps the gRPC status as `<Code>: <message>`
  (`pluginRPCError`). An empty SKU is rejected before pricing; fixed-cost
  types get one from `skus.ResolveSKU`.
- `checkPluginSupports` caches per client, provider, type, region, SKU,
  feature, and attributes digest; SKU must stay in the key. `InvalidArgument`
  is a cached decline. `Unimplemented`, `Unavailable`, `DeadlineExceeded`, and
  `Canceled` fail open, and the last three are not cached. An actual batch
  checks Supports as `ActualCosts` (`batchSupportsFeature`).
- `ResourceExhausted` is a rate limit, not a reason to switch plugins: retry
  the same plugin (`retryRateLimited`, three attempts), and retry a batch as a
  batch.
- `GetProjectedCostWithErrors` (so also `GetProjectedCostDiff`) puts no
  deadline on a plugin's projected call; `GetProjectedCost` does. A new caller
  that must not hang bounds its context, as `CheckPolicies` does.
- Pricing spec: only plugins listing `pricing_spec` are asked, through
  `pricingSpecMatches`; never reuse the projected matches. A `$0` rate is a
  price. Each call has a 5s deadline.
- `GetBudgets` skips a client that does not advertise `budgets`.

Cache:

- Anything stored in cached `[]CostResult` JSON or that changes what a key
  holds needs a key suffix bump (`/pricing-v4`, `/recs-v8`, `/actual-v8`).
- Plugin `expires_at` sets a per-entry TTL (capped at 7 days). A plugin whose
  price depends on its own environment must send `expires_at` = now.
- Cache hits append " (cached)" to the adapter. A corrupt cache is deleted and
  recreated.
- A set usage profile (`specs/630-usage-profile/`) skips projected `BatchCost`
  and appends `/profile-*`. Read the profile from the merged config
  (`InitializedGlobalConfig`), never `config.New`, and do not set it inside
  `newEngineWithCache`. `cost actual` and `cost history collect` stay
  unspecified.

Actual cost:

- Overview enrichment sends `pulumi:cloudId`, `pulumi:urn`, and
  `pulumi:created` without rewriting the row's own properties. The row's
  `pulumi:arn` was stamped earlier (`ingest.StampOwnARN`). A state estimate
  (`Adapter` `estimate`) sets `actualFromEstimate` and `estimateReason` (the
  plugin status message only). `deriveWarnings` adds `WarnEstimate` from that
  flag, so a later preview keeps it. A refusal with no cost result is not a
  row error.
- A calculated actual (#2560, `applyActualSettlement`) is a posted bill plus
  that rate past the settled cutoff: the last UTC midnight at least 48 hours
  before now (`billingSettledDelay`). It is not a state estimate. Only a cost
  the plugin marked `BILLED` per day is settled (`settlementFor`); an unmarked
  or `ESTIMATED` cost is the plugin's own whole-window total. Every plugin is
  asked once, through the requested end, and the bill is cut at the cutoff
  from its own days (`settledPart`).
  `WarnCalculated` is `calc` (fits the 8-wide Warn column, including `calc+1`),
  stored from `ActualCost.CalculatedCost > 0`, and `deriveWarnings` lists it
  after `new` and before `estimate`. `hourly` and `monthly` come from the
  billed span (`HoursPerMonth` 730, a day is 24 h). A window that ends
  by the cutoff is unchanged; past it the cache adds `settled_cutoff` and
  `actual_basis` (`settlementChangesResult`). `/actual-v8` keeps v7 entries,
  which lack `estimatedCost` and `pluginEstimated`, from being read. A
  billed resource whose time in the window is all after the cutoff takes a
  state estimate above $0 instead of the bill. `BilledOnly` skips state
  estimates and returns only `BILLED` cost (`BilledBasisWarnings` counts the
  rest). `ExactWindow` (history, billed rates, clusters) ignores the
  cutoff. `billedThrough` is the last billed UTC day, the day before the
  cutoff. `pulumi:lastSeen` is when a resource that left the stack was last
  observed, not when it was deleted: it stops the calculated tail and never
  shortens the plugin query. The Web Cost basis treats `""`, `calculated`, and `list` as
  calculated and `billed` as billed-only; anything else is 400.
  `internal/webui` does not import `cli`.
- The request start is clamped to the resource's creation time inside the
  window (`actualRequestStart`, `resourceActualStart`); the result keeps the
  requested window. Imported rows (`External`) are not clamped. A resource
  created at or after `to` gets a local $0 result and no plugin call.
- A posted bill is a fact, never replaced by an estimate. `SettledCutoff` is the
  one rule for which days are still posting; the billed basis window ends there
  too (`billedWindowFor`). A plugin must not use Cost Explorer's `Estimated`
  flag for this: AWS sets it on every day of an open month.
- Check an actual-cost change against Cost Explorer on finfocus-demo, not only
  against an older build: both can be wrong the same way (#2560, #2590).
- `batchActualCosts` (`actual_batch.go`, `specs/2017-actual-cost-batch/`) is
  the one batch step. Batches are sent per start hour; that is safe only
  because every `batch_cost` plugin prices from recorded billing. A batch
  descriptor carries `arn`.
- `GetActualCost*` returns per-resource rows. `--group-by` is display-only
  (`DisplayActualResults` for resource, type, provider, and date;
  `CreateCrossProviderAggregation` for daily and monthly). `group_by` is not
  part of the actual cache key. The suffix is `/actual-v8`; v5 (#2347) stopped reading
  grouped v4 entries. The web listing groups the unsorted rows, then
  sorts the groups, so a group's currency and period stay those of the first
  fetched row. The web Cost detail request sends the listing's text filter.
  `handleActualResource` applies `FilterCostResults` before
  `DisplayActualResults`, so a filtered group id matches the listed row.
- Actual cost asks every matching plugin in priority order and keeps one
  result (#2341, spec 126 FR-014). Rank is billed, then unspecified, then
  estimated. The earlier plugin wins a tie. A billed result ends the search.
  An estimated result does not, including a `$0` estimate. A billed `$0` is
  the bill and skips the state estimate. A plugin that returns no rows is
  not an error once any plugin has a result, including when the empty plugin
  was asked first. A real plugin failure stays. `source` is not parsed. Provenance
  is `json:"-"` and is not part of the cached row. The ranking changes which
  plugin's row a key holds, so it bumped the key to `actual-v6`: a v5 entry
  can hold an estimate where a bill now wins. A cache hit is not ranked again. Projected cost still stops
  at the first non-nil result. `GetActualCostWithOptions` ranks the same
  way. A billed batch result ends that resource. Any other batch result is
  only that plugin's answer. A later actual-cost plugin is asked with
  `GetActualCost`; the batch step still covers only the first match.
- The state estimate prices `projected.Monthly / HoursPerMonth`, never
  `CostResult.Hourly` (that's `unit_price`, in the plugin's unit). A resource
  not created before the window end gets $0 over the requested window, checked
  against `ref` (the earlier of `To` and now), and only when a plugin returns
  a projected price. Otherwise it's skipped or gets the `--fallback-estimate`
  placeholder. That row keeps `Monthly` 0: `formatCostDisplay` and
  `calculateCostForPeriod` show `Monthly` in place of a $0 `TotalCost`.

Budgets:

- Health: OK < 80%, WARNING 80-89%, CRITICAL 90-100%, EXCEEDED > 100%;
  aggregation takes the worst.
- Every evaluation names an `engine.SpendBasis` and counts
  `SpendBasis.CostOf`, never a field chosen inline. `SpendBasisFullPeriod` is
  never extrapolated by day of month.
- A command that evaluates scoped budgets must fill `budgetSpend.Tags`
  (`engine.BudgetTagIndex`), or tag budgets read $0 (#2319). `cost actual`
  evaluates the per-resource rows, including when the listing is grouped. A
  grouped month-to-date window reuses those rows.
- `BudgetsConfig.GlobalBudget()` is the one resolver of the global budget's exit
  settings. An unset exit code is 1; a resolved 0 means the user asked for a
  warning only. Never copy `ExitCode` out of a nil pointer as 0.
- A type budget key is the full token or its short form (`aws:ec2/instance`,
  `resourcetype.ShortTypeToken`). `TypeBudgetKeys` returns every configured key
  that covers a resource, and the cost counts toward each.
- Overview config budgets (`specs/2280-overview-scoped-budgets/`) go through
  `overviewConfigBudget` → `scopedBudgetResult`, the evaluation the exit code
  uses; never evaluate a scope a second way for display. `--budget-scope` is
  display only, and `BudgetScopeFilter.Includes` is the one selection rule.
  The footer reads `BudgetResult.Headline`, never a sum of overlapping scopes.

Recommendations:

- `Recommendation.ID` is the dismissal id. Plugins may mint new ids on every
  call.
- Recommendation order (#2340) is `engine.CompareRecommendations`: savings
  descending, then logical name, resource ID, action type, description; never
  the id. The engine sorts fresh and cached results, and the
  `--include-dismissed` merge re-sorts after appending. A user-chosen `--sort`
  (`viewmodel.SortRecommendations`) must be stable and break ties with it;
  never add a second savings sort. The table re-sorts only when
  `RecommendationsResult.SortedBy` (`json:"-"`) and `Scoring.OrderedBy` are
  empty, so a `--sort` order survives.
- Every plugin call pages (`fetchRecommendationPages`, cap 100 pages). A
  result with plugin errors is not cached.
- `dismiss`/`snooze` look the id up inside the `ax.Perform` commit, so
  `--dry-run` sends nothing; any miss still dismisses (#2057). Tests swap
  plugins with `SetDismissPluginOpenerForTest`.
- History (`specs/1729-recommendation-history/`) merges plugin events with the
  local record, never writes `dismissed.json`, and returns warnings with no
  plugin error text. Only the caller's context aborts the query.
- Scoring (`internal/scoring`, off by default) pseudonymizes identifiers, only
  warns on failure, and never dismisses or hides anything.
- Vendor anomalies (`specs/2283-vendor-anomalies/`) come only from `ANOMALY`
  recommendations carrying the typed `AnomalyActionDetail` with a window start
  and both costs; the rest are counted, never guessed. Precedence per URN is
  robust-median, then vendor, then drift, and losers ride in `alsoFlagged`.
  `fetchAnomalyRecommendations` asks only about the URNs of the filtered rows
  (one filter rule) and never runs the scorer or the dismissed merge. It
  locates once against the whole inventory (the snapshot, or every Terraform
  descriptor); `SelectAnomalies` never locates, since filtered rows can make
  a shared cloud id look unique. Credential-like dimension keys are dropped
  where the detail enters the engine (`shownDimensions`), so CLI JSON equals
  the web body. A v4 cache entry
  lacks the anomaly detail; a v5 one lacks the impact metrics (`/recs-v6`).
- Recommendation locations (`specs/2282-implement-recommendations/`):
  `engine.LocateRecommendations` is the one rule (a URN match, then a cloud ID
  that exactly one row has; a deleting row gets the URN and no location).
  The CLI and `webData.recommendations` both finish a result with
  `completeRecommendations` (the dismissed merge, then
  `stackload.(*Snapshot).LocateRecommendations`), with a nil snapshot for
  Terraform input. `urn` and `location` are not cached and not in
  `dismissed.json`, so locating needed no key bump. A locator error is a warning.
  The web "Declared at" text comes from `viewmodel.DeclaredAtDisplay` (shared
  with Overview) and `static/declared-at.js`.

Spot (`specs/1836-spot-badge/`, `1838`, `2010`, `2014`):

- `engine.SpotDisplay` / `SpotRiskDisplay` are the only label builders; every
  renderer reads the built string. Core knows only DYNAMIC.
- The on-demand price is the plugin's field, read by presence. An on-demand
  price of 0 is "unavailable", never `0%`. Risk never reorders.

Diff, forecast, and history:

- Projected diff collapses replacement steps sharing a URN into one `update`
  (`collapseReplacements`).
- Billed basis (`specs/2282-billed-projection/`, `contracts/projected-basis.md`):
  opt-in through `--basis billed` or `cost.projected.basis`, read only by a
  command that calls `resolveProjectedBasis`. `cost actual` declares
  `--basis` and does not call it: an absent flag or `list` keeps the
  calculated actual total, and `cost.projected.basis` does not apply. Any
  other command, including `cost anomalies`, is list whatever the config says.
  Selection runs in `GetProjectedCostDiff` (`applyDiffBasis`) and in Overview
  enrichment (`applyOverviewBasis`), never in `GetProjectedCost`: basis
  fields go on copies, so the projected cache, estimates, history, and the
  policy pack stay list price. A replacement is detected by a missing or
  different forward cloud id, because `collapseReplacements` turns it into
  an `update`. A failed bill lookup goes to `BasisErrors` /
  `OverviewRow.BasisError`, never `Errors`, so it marks nothing failed and
  keeps the exit code. Labels come only from `internal/engine/basis_display.go`.
  Bucket provenance and commitment ids ride on `DailyObservation`; the
  `daily_observations` cache filter is v2 for that, and v3 for `CloudIdentity` and `CloudARN`.
- `cost forecast` does not change `cost projected` totals. A blank currency is
  USD.
- Support wording lives only in `internal/support` (`Lifecycle.Display`,
  `Change.Display`, `Summary.Notes`). Callers print those strings. Consecutive
  windows of one phase are labeled from their dates and order (`extended years
  1-2`, `extended year 3`, or `extended period N`). One window per phase keeps
  the plain name. A 90-day group whose prices are all unknown ends with
  `(price change unknown)` and prints no currency. A same-phase move says
  `moves to` and is grouped by that destination label and currency.
  `Change.phaseLabel` is `omitempty` and empty when the plain name is enough
  (#2559).
- Cost history (`internal/history`): files are
  `<project>@<stack>.history.db` and `.daily.db`, separate from the
  resource-observation `history.db`. `internal/history` must not import
  `engine` or `ingest`. A project-tier `cost.history.directory` that leaves
  the project root is ignored with a warning. Project retention
  (`cost.history.retention` and `retention_days`) applies only to a directory
  the project overlay set that stays inside the project, for `history.db`,
  `*.history.db`, and `*.daily.db` (`costHistoryRetention` and
  `resolvedHistoryRetention` in `internal/cli/history_record.go`). Every other
  directory, including the default and `FINFOCUS_HISTORY_DIR`, follows the
  global file from `config.New()`. A project directory that does not exist yet
  follows the project tier only when its parent can accept a child. A dangling
  symlink does not, because creation cannot replace it. Opening the store
  falls back in both cases, and the import window uses that same tier. The
  check does not create the directory. The path is cleaned before `Lstat`,
  so a trailing slash cannot make a dangling symlink look missing. A symlink
  to a real directory stays on the project tier. `FINFOCUS_HISTORY_RETENTION_DAYS` still
  wins. An ignored project setting logs one warning that names the keys and
  no values. An omitted retention key is not a setting; an explicit false or
  zero is, and it is named when it differs from the global file. Do not change the shallow merge to recover them. `cost history
  prune` keeps the limits from its flags. Startup cleanup that deletes
  entries logs at info (`startup history cleanup completed`). `collect` refuses a self-managed
  backend (exit 2, `ErrUnversionedHistory`): Pulumi numbers all its updates 0
  and can't export an earlier one. `collect` fails a checkpoint
  rather than store an inaccurate total (#549). `collect` converts each
  checkpoint in `internal/cli` through `stackload.LoadState`
  (`Source.StateData`) and `DeployedDescriptors()`; history receives
  `PriceResource`s through `CollectOptions.Decode` and owns no merge rule
  (#2339). Stored checkpoints are never repriced. `collect-daily` stores only
  timestamped plugin buckets (`specs/1924-daily-actuals/`). Its request sets
  `ExactWindow`, so a calculated tail is never stored as billed.
  `DailyDB.Replace` keeps a stored billed day, and a day with no provenance,
  when the new rows for that resource and UTC day are estimated, including an
  estimate in another currency. A later bill still replaces a stored bill.
  `keptDays` counts resource-days (a URN and a UTC day), not cloud resources. A blank or whitespace
  currency is stored as USD on the daily key.
  `FINFOCUS_HISTORY_ENABLED=false` disables the resource-observation store and
  what commands store on their own (`automaticHistoryEnabled`: projections and
  billed days), not an explicit `collect` or `collect-daily`. `pulumi stack history` is read in pages of 100 until a page adds
  nothing new.
- Billed days saved by ordinary commands (#2688,
  `specs/2574-save-billed-days/`): `engine.WithActualCostRecorder` puts a
  recorder on the context, and `GetActualCostWithOptionsAndErrors` hands it each
  uncached fetch before `dropDailyObservations`. `engine.SettledBilledDays` is
  the one rule for which days are kept. `billedDaySaver`
  (`internal/cli/billed_days.go`) writes them after the output through
  `writeDailyActuals`, which `collect-daily` shares. A new command on
  `OverviewPipeline` saves nothing unless its config sets `billedDays`: decide
  that on purpose. The saver never fails a command: a problem is one stderr line
  for each message, held while the TUI runs. Resources name their own stack (the
  URN), and a mismatch with `--stack` saves nothing. In Web, a query's context
  ends with its answer, so a background save must check it before it starts,
  not after; `webStack.stop` waits for the save.
- A damaged daily store is never deleted or changed (constitution v1.10.0):
  its bills can be older than the provider returns. `OpenDailyDB` reads every
  page and record first and returns `ErrDailyDamaged`. bbolt panics on many
  damaged files, so every use goes through `guardDamage`, and the file is
  unlocked by hand, because on Linux bbolt's leftover mapping keeps the `flock`.
  Never use `tx.Check` there: it starts its own goroutine, where a fault can't be
  recovered. A changed bit that leaves a record readable isn't noticed.
- Daily store identity (#2687, `specs/1924-daily-actuals/contracts/store.md`):
  schema version 2 keys a point by URN, `CloudIdentity` (cloud id, else ARN,
  `engine.cloudIdentity`, the one rule billed basis uses too), day, and
  currency. The ARN is also stored beside the amount. It is optional, empty
  outside AWS, and opaque text to `internal/history`: `SeriesByResource` counts
  records of one day with the same non-empty ARN once, because a database
  replaced under its name has a new id and shares the ARN's bill. Nothing else
  may depend on it. An empty identity means only "migrated from version 1":
  never show it as a resource's bill, and never add it to an identified record,
  which can be the same bill collected again. `Replace` refuses such a point, and
  collect reports an error for a billed row with no id. The series also drops an
  estimate older than the day's latest write. A reader that wants one series per URN goes through
  `history.SeriesByResource`; one that wants a resource's bill matches
  `CloudIdentity` and skips empty ones. The keep rule compares an unowned
  record with all of its URN's incoming rows for the day together, and writes
  or keeps that day as a whole. `CostResult.CloudIdentity` and `CloudARN` live
  and are dropped with `DailyObservations`. A writing open migrates in the
  same Bolt transaction that sets the version; a read-only open reads both.
- A projection timeline is keyed by its source. `internal/sourceid` hashes a
  namespace (`tf-id`, `parse-id-cfn`, ...), the git origin, and the path, so a
  template and a Terraform root in one directory never share a history. The
  `tf-id` input must not change: stored histories are found by it. Readers of
  projections use `resolveHistoryReadTarget` (`--input`, Terraform, `--stack`,
  then a detected parser project); `collect-daily` stays on
  `resolveHistoryCommandTarget`.
  `parserHistoryTarget` makes the path absolute before `filepath.EvalSymlinks`.
  EvalSymlinks of a relative directory stays relative, and `os.Getwd` keeps
  `$PWD`, which a shell `cd` and `t.Chdir` set to the symlink spelling. A
  directory path is resolved itself, because the link may be its last
  component; a file keeps its own name and only its directory is resolved.
  An absolute path was already resolved, so the two spellings were different
  history keys (#2681). Do not move that resolution into `sourceid.Resolve`:
  stored Terraform histories are found by the `tf-id` input. A history
  v0.5.18 stored under the linked spelling is not moved.
- Blast radius (`specs/1736-dependency-blast-radius/`): the graph lives on
  `stackload.Snapshot`; edges are Pulumi's dependency links without `parent`.
  `ComputeBlastRadius` fills all copy; the TUI and `overview.js` never format
  a number. The web publishes a preview's graph only after its rows price.

Known state (2026-12-06):

- `OverviewRow.ProjectedPricingFailed` is set when a projected result reads
  `NO_COST_DATA` but a plugin call failed. It does not by itself prove an
  outage: aws-public 0.2.5 sets it for route tables and Elastic IPs
  (rshade/finfocus-plugin-aws-public#476, #478).

### Overview Field Semantics (`internal/engine/overview_*.go`)

| Field | Basis | Source |
| --- | --- | --- |
| `MTDCost` | Day 1 to today (spent so far) | Actual plugin |
| `MonthlyCost` | Full 730 h month | Projected plugin |
| `ExtrapolatedMonthly` | Calendar month from the MTD trend | `CalculateCostDrift` |
| `Delta` (drift) | `ExtrapolatedMonthly - MonthlyCost` | `CalculateCostDrift` |

- `MTDCost` and `MonthlyCost` are different units; never subtract them without
  extrapolating first.
- Population by status:

  | Status | Actual | Projected | Drift | PropertyDiffs |
  | --- | --- | --- | --- | --- |
  | Active | yes | yes | maybe | no |
  | Updating / Replacing | yes | yes | maybe | yes |
  | Creating | no | yes | no | no |
  | Deleting | yes | no | no | no |

- The Delta column always comes from `CalculateRowDelta()`; never compute it
  inline. Update/replace is projected(after) minus the baseline
  projected(current). Creating is `+projected`, deleting is
  `-extrapolatedActual`, active is the drift delta. An AWS update whose
  before-side region cannot be established, and whose after side uses a stack
  config region different from `AWS_REGION` or `AWS_DEFAULT_REGION`, has no
  delta (#2405).
- `GetExtrapolatedActual()` and `ForceExtrapolateActual()` use 30 days;
  `CalculateCostDrift()` uses calendar days. Do not unify them.
- `CostDrift == nil` is normal: day 1-2, drift under 10%, new or deleted, or
  created under 3 days ago.
- Totals text comes only from `OverviewTotals.Display()` (#2298). A total is
  `n/a` when coverage counts unpriced rows and no priced one; a `$0` plugin
  price counts as priced.
- A row keeps one error per basis (`ActualError`, `ProjectedError`, #2346).
  Cost totals, coverage, display columns, spot share, delta, budgets, and push
  read `ActualLookupFailed`, `ProjectedLookupFailed`, or `CountsProjected`,
  never `row.Error`. An `Error` with neither basis set fails both. `Error` stays
  the actual-first summary for Warn, the JSON `error` object, the TUI detail,
  and the savings and Recs skip.
- State-only mode marks projected costs with `*`; `p` runs a preview.

### Cluster Allocation (`internal/engine/cluster*.go`, `plugins/`)

Specs 613-623 hold the details. Invariants:

- Core never interprets Kubernetes. Nodes arrive from `GetStats` as ordinary
  descriptors; grouping is string-map aggregation.
- Run-rate prices with `GetProjectedCostWithErrors` and `Monthly`. A window
  prices with `GetWindowCost` and `TotalCost` only, and labels the period with
  `FormatWindow`.
- A `$0` or missing price is unpriced. All nodes unpriced is fatal. A stats
  warning starting `incomplete:` sets `Incomplete`.
- Conservation is enforced in core (`VerifyConservation`), on the full
  allocator response before any scope filter.
- The idle row stays at `$0`. Fargate pods are their own priceables.
- `--namespace` and `--selector` both scope a report: only workload rows are
  kept and idle is omitted.
- `plugins/kubernetes` and `plugins/prometheus` must not import core or each
  other.
- Prometheus: take `max by (node)` of kube-state-metrics capacity before
  integrating; accept an empty cAdvisor `node` label; the bearer token goes
  only to the configured scheme and host. Pod label keys are sanitized
  (`app_kubernetes_io_name`).
- Never pick a usage source by plugin name. With several and no
  `--usage-source`, `engine.UsageSourceSet` probes each: `InvalidArgument`
  means it cannot serve, exactly one acceptor wins, two exit 2. A probe
  timeout is its own error, not an acceptance.
- Wrap every cluster client in `BoundUsageSource` / `BoundAllocator`
  (`cluster_deadline.go`); a passed deadline is
  `*engine.PluginCallTimeoutError` (exit 1).

### MCP Server (`internal/cli/mcp.go`, `output_mode.go`)

- `mcp-server` and `--mcp` cancel on SIGINT and SIGTERM
  (`cancelOnShutdownSignal`). Do not move the handler into `main`, and do not
  patch ax-go from this repo.
- ax-go re-executes the shared root per `tools/call`, so persistent pre/post
  run per call. Dispatched calls reuse the server's `loggingSession` and never
  close it.
- One mutex serializes every call, so blocking commands are excluded
  (`mcpExcludedCommands`). Never use `Hidden` to exclude a group: ax-go prunes
  the whole subtree.
- `resolveOutputFormat` (explicit `--output`, then `--format`, then
  `AGENT_MODE`) ignores TTY detection on purpose. New commands with an output
  flag must use it.
- `internal/cli/testdata/mcp/tools.golden` pins the tool list
  (`UPDATE_GOLDEN=1`). A new command is exposed or excluded on purpose.
- The MCP handshake rejects `dev`/`unknown`; build test binaries with
  `-ldflags -X .../pkg/version.version=...`.

### Plugin Upgrade (`internal/pluginupgrade/`, `agent-skills/finfocus-plugin-upgrade/`)

- Bumping finfocus-spec needs a hop: `hops.go` must reach
  `pluginsdk.SpecVersion` and have a `references/to-vX.Y.Z.md` guide. Add the
  guide's row to `SKILL.md` and rebuild the `.skill` zip.
- **Core adoption (#2574).** Every `deps: bump finfocus-spec to vX.Y.Z` pull
  request body has a "Core adoption" table: one row per Features and Bug Fixes
  entry in the spec CHANGELOG between the old and new version, each with a core
  issue (`#NNNN`) or `n/a: <reason>`. "No user-visible behavior changes"
  describes the bump, not the work it opens (#2541). `TestSpecAdoption`
  (`internal/specadoption`) fails until every new service, RPC, message field,
  enum value, and extension (a custom option) is in `testdata/spec-adoption.yaml` with the same kind of
  value (quoted; a `Message.*` wildcard, always `n/a`, only for one wholly new
  message or enum core never reads). `testdata/spec-baseline.txt` was seeded once at v0.8.2
  with `FINFOCUS_SEED_SPEC_BASELINE=1`, which refuses to run at another spec
  version; never regenerate it, and delete a stale line by hand. A new
  `PluginCapability` also needs a `capabilityUses` entry in
  `internal/pluginhost/host.go` (a name, or `skipped` with an issue or `n/a`;
  `TestCapabilityUses` and `exhaustive` check it) and a row in
  `TestConvertCapabilities_EveryValue`. SDK-only additions and new
  meanings of existing string fields (v0.8.3's GPU and token usage metrics)
  add no descriptor, so only the table catches them.
- finfocus-spec v0.8.0 moves Connect to `connectrpc.com/connect/v2`.
  `pbcconnect` clients take and return the protobuf message, and handlers
  register with `Register*Handler` on a `connect.Server`.
  `ClientConfig.ConnectOptions` is `[]connecthttp.Option`. Core dials plugins
  with the gRPC clients, so those call sites stay as they are (n/a).
  Overview reads license availability from capable plugins once per product
  per run and never caches inventory (#2393). Lifecycle and vulnerability sources run in
  `enrichProjectedSources` after pricing: their answers are never cached with a
  price, never change one, and a failed source is only a log line (#2566).
  v0.7.13 adds `ActualCostResult.provenance` (`BILLED`, then `UNSPECIFIED`,
  then `ESTIMATED`), which actual-cost ranking reads (#2341).
- finfocus-spec v0.8.1 is additive: `PolicySourceService`
  (`PLUGIN_CAPABILITY_POLICY_SOURCE`, called by `policy check` for explicitly
  advertising plugins), `RecommendationImpact` sustainability impact
  metrics (`current_impact_metrics`, `projected_impact_metrics`; #2565),
  negative `estimated_savings` on `ANOMALY` recommendations with
  `RecommendationSummary.total_anomaly_overspend` (#2562), and FOCUS 1.5 Cost
  and Usage columns (`allocated_service_name`, `principal_id`, `credential_id`,
  `requester_details` — PII, never print or log by default; consumption
  `pricing_currency`; largest-whole-unit commitment durations; no core issue
  yet).
- finfocus-spec v0.8.2 is additive: impact-only `ActualCostResult.cost_not_reported`
  (no core issue yet) and `ImpactMetric.provenance` (#2565),
  `EstimateCostResponse.cost_breakdown` (#2563),
  `supported_resources` `regions`/`billing_modes` pre-filters (#2564),
  `PLUGIN_CAPABILITY_RECOMMENDATION_HISTORY` (n/a: core calls
  `GetRecommendationHistory` on every plugin and treats `Unimplemented` as no
  history; plugins use `RecommendationHistorySupport`),
  `ResourceRecommendationInfo.policy_evaluation` (`Any` packing
  `PolicyEvaluation`), `ScorerInfo.valid_for`, and
  `RECOMMENDATION_CATEGORY_SUSTAINABILITY` (#2568), IaC plan-format helpers
  (#2572), expanded conformance checks (`RPCCorrectness_DryRun`, `BatchCost`,
  `ResolveResourceTypes`, `GetCarbonEmissions`, `DismissRecommendation`,
  `GetRecommendationHistory`, `WithManifestSpecVersion`; #2578), unified
  `pluginsdk.Client` service accessors and `RecordIterator` (n/a: core dials
  plugins with its own gRPC clients), and `pluginsdk.Run` subcommands
  (`manifest`, `info`, `validate-config`) and JSON-LD record serializers (no
  core issue yet).
- finfocus-spec v0.8.3 to v0.8.5 are additive. v0.8.3: `CostEventSourceService`
  (`PLUGIN_CAPABILITY_COST_EVENT_SOURCE`, skipped in `capabilityUses`; #2573),
  `AllocationRow.cost_components` and GPU and token usage metrics (#2569), and
  `pluginsdk.MergeSupportLifecycle` (#2566). `ValidateAllocateResponse` accepts
  a row whose components include more than CPU and memory, so until #2569 such a
  row's CPU and memory costs do not add up to its total. v0.8.4: the conformance
  runner (#2578) and the `finfocus.v1.capability` method option (n/a: core keeps
  its own table). v0.8.5: the rate card format (`sdk/go/ratecard`; n/a: plugins
  read price lists, core does not).
- finfocus-spec v0.8.6 forwards the resource descriptor to GetActualCost
  during batch fallback (SDK fix, no core changes required). v0.8.7 adds
  Go conformance runners usable outside tests (#2578) and TypeScript
  `servePlugin` (for plugin authors only). Neither release adds descriptors.
- finfocus-spec v0.8.8 is additive, and core calls none of it yet:
  `OwnershipSourceService` and `AllocationRow.lineage` (#2575),
  `ScopedCostSourceService` (#2497; its amounts stay outside resource totals),
  `UnitMetricSourceService` and the `UnitCost` and `SciMetric` fields on scoped
  rows (#2576), and `SupplementalDatasetService.GetSkuPrices` (#2577). Their
  four capabilities are skipped in `capabilityUses`.
- finfocus-spec v0.8.9 is additive: `BilledCoverage` on `GetActualCostResponse`
  and `ActualCostData` says which UTC days a bill covers and which have finished
  posting (#2757, core does not read it yet).
- `plugin conformance --level` and `plugin certify --level` run the spec's own
  suite (`internal/conformance/spec_suite.go`, `specs/632-spec-conformance-runner/`).
  A new `PluginCapability` needs an `optionalServiceSuites` entry or a place in
  the CostSource list of `TestOptionalServiceSuites_ClassifyEveryCapability`.
  Never report the runner's `LevelAchieved` after a failure: it is never below
  Basic. The Go `pluginsdk` has no `--stdio` server, so `--mode stdio` fails for
  plugins built with it (#2578).
- `SpecVersion` must be `v`-prefixed, or `GetPluginInfo` returns `Internal`.
- `plugin.manifest.json` is the flat `registry.Manifest`; `plugin validate`
  needs name and version to match the install dir.
- Skill install runs `npx skills@1.7.0 add` in an empty temp dir, never the
  plugin dir. Every failure is a warning. Tests never run npx.

### Analyzer language host (`internal/analyzer/languagehost.go`, `cmd/finfocus/main.go`)

- `filepath.Base(os.Args[0])` selects the mode; `pulumi-language-finfocus` is
  checked before the analyzer names. `RunPlugin` sets `Args[0]` to
  `pulumi-analyzer-policy-finfocus`, or the process starts the CLI.
- The analyzer runs in `RunPluginRequest.pwd` when that is an absolute
  directory, else `info.programDirectory`. `projectDirEnv` exports `pwd` as
  `FINFOCUS_PROJECT_DIR`; an explicit value wins. Do not resolve the project
  inside `analyzer serve`.
- `RunAnalyzerServe` stops plugins before `grpcServer.Stop()` and closes
  history after it; the server uses `grpc.WaitForHandlers(true)`.
- Unix cancel sends SIGINT; Windows uses `Process.Kill`. `WaitDelay` is 3s and
  the host's shutdown cap is 4s.
- `SetupPolicyPack` writes both entries, named through `policyPackEntryName` /
  `PolicyPackEntryPath`.
- The opt-in integration test needs `FINFOCUS_TEST_PULUMI` set to an absolute
  pulumi binary, not a mise shim.
