# Plugin update notices

**Status** Implemented and tested. The UX follow-up awaits the PR.

Feature 2388 implements #2619. The owner confirmed default-on release
checks and the narrow HTTPS exception on 2026-12-20.

## User stories and acceptance criteria

1. P1. A stack owner running overview or cost projected, actual, estimate
   or recommendations sees one stderr notice per outdated installed plugin
   with both versions and the update command. Pipes work and the TUI
   releases notices on exit. Structured pricing, MCP and analyzer stay quiet.
2. P1. An operator can disable automatic checks with updates.check or
   FINFOCUS_UPDATE_CHECK. With checks enabled, only catalog plugins with a
   newer stable platform build qualify. Respect custom registries. Never
   send stack, account or usage data or automatically install anything.
3. P2. An operator sees Latest and an update marker in plugin list,
   latestVersion and updateAvailable in JSON, and version status in setup.

## Success criteria

Overlap checks with pricing. Bound total waiting to two seconds across
plugins. Slow, unavailable and rate-limited hosts leave stdout and status
unchanged. Reuse versions for 24 hours, comparing against the newest
installed version on every run. Missing or corrupt data triggers a retry.
Unknown and newer local plugins produce no warning. Record only the
check time for failed release requests to avoid retries for 24 hours.
A lookup stopped by the caller, including the two-second budget, is not
a failed request and is not recorded.
Custom installs use the owning registry’s install command to update.

## Web UI Fit

The Plugins page already shows update status. Its PluginCatalog callback
and CLI use latestPluginVersion and registry.MergeCatalog. Explicit install
plans remain available with checks disabled. Other pages need only a
follow-up for notice placement.
