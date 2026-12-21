# Upgrade to finfocus-spec v0.8.6

Update the Go module dependency and rebuild the plugin. No protocol changes
or source edits are required.

## Actual cost in batch fallback

The Go SDK now passes the resource descriptor to `GetActualCost` when it
handles a batch by calling individual methods. A plugin that reads the
descriptor can now use the same resource details for both paths.

If your plugin uses this fallback, compare a single actual cost request
with the same resource in a batch. A custom batch handler is unaffected.
