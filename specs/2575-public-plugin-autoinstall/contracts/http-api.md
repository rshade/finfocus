# HTTP contract

This feature adds no route and no response field.

## What the dashboard already calls

`finfocus --web` runs `(*cli.OverviewPipeline).Run`. That method calls the
same installer as `executeCostProjected`, `executeCostActual`, and
`executeCostEstimate`:

- `registry.SelectPublicPlugins` chooses the marked plugins.
- The CLI installer (`installPublicPricingPlugins`) calls
  `registry.Installer.Install` with the options in `contracts/cli.md`.

`(*webui.Server).handlePluginCatalog` (`GET /api/plugins/catalog`) calls
`s.session.opts.PluginCatalog`. The callback lives in `internal/cli` because
`internal/webui` must not import `registry`. After `OverviewPipeline.Run`
installs, that handler lists the new plugins. Overview rows are priced by
the same pipeline. No engine logic is added in `internal/webui`.

## Config page

`plugin_host.auto_install` is a `config.KnownSettings` boolean. The Config
page renders it through the existing settings list. The page does not call
the installer. A value saved there applies the next time the dashboard
starts, because plugin clients are built at session start.

## Follow-up

One UX-only issue, label `web-ui`: a status-line sentence that public
pricing plugins were installed. It must not add an API field, a redaction
rule, or install logic.
