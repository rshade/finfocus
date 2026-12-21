# Plugins HTTP contract

GET `/api/plugins/catalog` uses `webui.Server.handlePluginCatalog` and
the existing `webui.SessionOptions.PluginCatalog` callback. Both
`cli.pluginCatalog` and `cli.installedUpdates` call
`cli.latestPluginVersion` and `registry.MergeCatalog`. Return the
platform-compatible latest version and the update flag. When checks
are off, leave the version empty and the flag false. No new endpoint
or client-side comparison is needed.
