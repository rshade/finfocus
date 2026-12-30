# Research: Opt-in install of public pricing plugins

## Decision: The switch stays off unless the user opts in

- **Decision**: Default off. `--auto-install` when the flag was passed,
  else `FINFOCUS_AUTO_INSTALL`, else `plugin_host.auto_install`, else false.
- **Rationale**: `CONTEXT.md` allows outbound HTTPS for release metadata and
  for an explicit Pulumi Cloud call. Downloading and executing a plugin is a
  new exception and stays opt-in. Default-on would be a constitution change.
- **Alternatives considered**: Default on. Rejected until an owner records
  that decision in the constitution and `CONTEXT.md`.

## Decision: Config key is `plugin_host.auto_install`

- **Decision**: Add `AutoInstall bool` on the existing `PluginHostConfig`.
  Do not use `plugins.auto_install`.
- **Rationale**: `plugins` unmarshals as `map[string]PluginConfig`. A key
  `plugins.auto_install` is either a plugin named `auto_install` or an
  unmarshal failure. `plugin_host` is already a struct
  (`strict_compatibility`) and is already a known top-level key.
- **Alternatives considered**: `updates.auto_install` (that section is the
  release check). `plugins.auto_install` (unsafe).

## Decision: Coverage ignores wildcards and non-pricing plugins

- **Decision**: An installed plugin covers a provider only when the catalog
  lists that provider by name and the capabilities include `cost_projection`
  or `cost_retrieval`. An uncatalogued install covers the providers named on
  its `plugin.manifest.json`. `supported_providers: ["*"]` does not cover a
  named provider. `carbon` does not cover AWS.
- **Rationale**: The scorer and Jev plugins advertise `*`. Treating that as
  coverage would suppress `aws-public` on every machine that has the scorer.
  Carbon estimates emissions and does not price.
- **Alternatives considered**: Any installed plugin blocks install. Any
  `supported_providers` match, including `*`.

## Decision: Two marked plugins install none

- **Decision**: Print `More than one public pricing plugin can price provider
  <provider> (<names>). Run "finfocus plugin install" to choose one.` Names
  are sorted. Install nothing for that provider.
- **Rationale**: Guessing would download a plugin the user did not choose.
  Map iteration order must not decide the name order.
- **Alternatives considered**: First sorted name wins.

## Decision: Hook only the commands that price

- **Decision**: Call the installer from `executeCostProjected`,
  `executeCostActual`, `executeCostEstimate` (plan, single resource, and
  interactive), and `(*OverviewPipeline).Run`. Do not call it from
  `openPluginsReporting`.
- **Rationale**: The analyzer, history, cluster, forecast, policy, and
  recommendations open plugins and must not download. Projected cost that
  returns unchanged (`renderUnchangedProjected`) does not price, so it does
  not install.
- **Alternatives considered**: Install inside every `openPlugins`. That would
  make the analyzer install.

## Decision: Overview waits for the plan only when the switch is on

- **Decision**: When the switch is off, `Run` still calls `startPluginOpen`
  immediately. When it is on and the input is not a parser project, open
  plugins only after load (including the passphrase) succeeds, then install,
  then open. A load failure emits the error and does not wait on a plugin
  open. A parser project keeps the parallel open, parses, installs from
  `ParsedResources`, and reopens when something was installed.
- **Rationale**: Providers are not known until the plan is loaded. Opening
  first would install nothing useful. Parser projects need an installed
  plugin to parse, so that open stays early.
- **Alternatives considered**: Always delay the open. That would slow the
  default path, which this feature must not change.

## Decision: Catalog install, required checksum, embedded catalog only

- **Decision**: `InstallOptions` are `CatalogOnly: true`,
  `RequireChecksumFile: true`, `AcceptMissingChecksum: false`,
  `SkipChecksum: false`, `FallbackToLatest: true`. Progress callback is nil.
  `NoSave` stays false. Candidates are `GetEmbeddedRegistry` entries with
  `auto_install: true`, not `GetPlugin` (the overlay and custom indexes are
  checked first there).
- **Rationale**: Matches `finfocus plugin install` and setup, and matches
  the issue's "never SkipChecksum" and "public plugins only" rules.
  `CatalogOnly` rejects a URL or owner/repo specifier.
- **Alternatives considered**: Honor `auto_install` on a custom registry.
  Pin a version in code.

## Decision: Adapter filter uses catalog name and aliases

- **Decision**: Before a process exists, compare the `--adapter` string to
  `RegistryEntry.Name` and `Aliases`. There is no package-level
  `pluginhost.MatchesName`; that method is on `*pluginhost.Client`.
- **Rationale**: `MatchesName` needs a running client. The install name and
  aliases are already on the catalog entry.
- **Alternatives considered**: Compare to `client.Name` after install. That
  installs first and then discards.

## Decision: Messages go through `escWarnSink.writeLine`

- **Decision**: When the sink is present, call `writeLine`. Otherwise
  `cmd.PrintErrln`. Do not call `Warn` (it prefixes `Warning:`).
- **Rationale**: Overview's text interface holds stderr. The sentences are
  not warnings. JSON mode still receives them on stderr.
- **Alternatives considered**: `fmt.Fprintf(os.Stderr)`, which overwrites the
  text interface.

## Decision: Web parity is the existing overview session

- **Decision**: No new route and no new payload. `handlePluginCatalog`
  already calls `session.opts.PluginCatalog`. After `OverviewPipeline.Run`
  installs, that catalog lists the new plugins and overview rows are priced.
  The Config page shows the key because `KnownSettings` drives it. The
  follow-up issue is the status-line sentence only.
- **Rationale**: Putting install lines on the overview snapshot would be a
  data-shape change and would belong in this pull request. The issue asks
  for stderr.
- **Alternatives considered**: A new `/api/plugins/auto-install` route. A
  snapshot field for the sentences.

## Decision: Setup keeps `DefaultPlugins`

- **Decision**: `setup.DefaultPlugins` stays `aws-public` only. The setup
  Long help says setup does not read a plan and points at the switch.
- **Rationale**: The issue's open question is resolved by keeping the
  current setup behavior and documenting the new switch.
- **Alternatives considered**: Setup installs every marked plugin with no
  plan.
