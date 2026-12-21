# Upgrade to finfocus-spec v0.8.7

Update the Go module dependency and rebuild the plugin. Existing plugin
implementations and conformance tests require no source edits.

## Optional SDK helpers

- Go tools can run conformance checks without a `testing.T`. Use the new
  runners when embedding checks in a CLI or another standalone program.
- TypeScript plugin authors can use `servePlugin` to start a plugin.
  Existing entry points continue to work.
