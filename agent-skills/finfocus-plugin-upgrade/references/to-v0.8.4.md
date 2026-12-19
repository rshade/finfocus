# Upgrade to finfocus-spec v0.8.4: conformance for compiled plugins

v0.8.4 removed and renamed nothing in the protocol. Bumping `go.mod` is the
whole upgrade.

## What changed

- **Black-box conformance**: the suite can now test a compiled plugin, in any
  language, over loopback TCP.
  - `pluginsdk.RunBinaryConformance` starts a binary, reads its `PORT=<n>`
    line, runs the checks, and stops it with `SIGTERM`. A plugin that does not
    handle `SIGTERM` and exit with code 0 fails with `ErrUncleanShutdown`.
  - `pluginsdk.RunConformanceOnAddress` tests a plugin that is already running.
  - `pluginsdk.RunConformanceWithConn` uses a gRPC connection you opened. The
    optional services have `Run*ConformanceWithConn` runners in
    `sdk/go/testing`.
- **RPC annotations**: each RPC that a capability gates names it in the
  `finfocus.v1.capability` method option, and RPCs that are safe to retry set
  `idempotency_level`. Plugins need no change.

## Optional

Existing `RunConformance` tests keep working. Add a `RunBinaryConformance` test
when you want to check the binary you ship, including its startup line and its
shutdown.
