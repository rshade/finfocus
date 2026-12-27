---
title: E2E Testing Guide
description: How to configure, run, and troubleshoot FinFocus end-to-end tests.
parent: Testing
nav_order: 1
---

## Overview

This guide details how to set up and run end-to-end (E2E) tests for FinFocus to
ensure the system works correctly with real cloud resources. E2E tests validate
the complete cost calculation pipeline using actual AWS services.

## Table of Contents

- [Prerequisites](#prerequisites)
- [Quick Start](#quick-start)
- [Running Tests](#running-tests)
- [Test Scenarios](#test-scenarios)
- [Web UI Browser Tests](#web-ui-browser-tests)
- [Related Documentation](#related-documentation)
- [Troubleshooting](#troubleshooting)

## Prerequisites

Before running end-to-end tests, ensure your environment meets the following requirements:

- **Go 1.27.1+**: Required for building the core and plugins.
- **AWS Credentials**: A valid AWS account with read permissions (for Cost Explorer) and resource creation permissions
  (for infrastructure tests).
- **FinFocus Core**: Installed locally.

## Quick Start

1. **Plugin version** `make test-e2e` installs `aws-public` at
   `E2E_AWS_PUBLIC_VERSION` into a temporary FinFocus home. The Makefile is
   the only place that names that version. The run does not add, change, or
   remove plugins under `~/.finfocus/plugins`. A failed install stops the run
   and prints the installer error.

   ```bash
   # Optional: install a different release than the Makefile pin
   make test-e2e E2E_AWS_PUBLIC_VERSION=v0.3.0

   # Optional: one extra plugin, installed into the same temporary home
   make test-e2e TEST_ARGS="-install-plugin github.com/rshade/finfocus-plugin-aws-costexplorer"
   ```

2. **Configure Environment** Export your AWS credentials.

   ```bash
   export AWS_ACCESS_KEY_ID="testing-key"
   export AWS_SECRET_ACCESS_KEY="testing-secret"
   export AWS_REGION="us-east-1"
   ```

3. **Run Tests** Execute the E2E test suite using the Makefile target.

   ```bash
   make test-e2e
   ```

4. **View Results** Test results are summarized in JSON format.

   ```bash
   cat test-results/e2e-summary.json
   ```

## Running Tests

The `make test-e2e` command orchestrates the entire testing process. It:

1. Builds the core binary.
2. Installs the pinned `aws-public` into a temporary FinFocus home and logs that version.
3. Sets up a temporary Pulumi project.
4. Runs the test suite which interacts with AWS.
5. Cleans up resources after tests complete. The temporary FinFocus home is
   removed. The developer's plugin directory is unchanged.

### Custom Test Arguments

You can pass custom arguments to the test runner using the `TEST_ARGS` variable:

```bash
make test-e2e TEST_ARGS="-v -run TestProjectedCosts"
```

## Test Scenarios

The E2E suite covers several critical scenarios to ensure system reliability.

### 1. Projected Costs

Calculates estimated monthly costs based on the Pulumi plan before any resources are deployed. This validates the
`aws-public` plugin's pricing data lookup.

### 2. Actual Costs

After resources have been running (or using historical data), this scenario queries the AWS Cost Explorer API via the
`aws-costexplorer` plugin to verify actual spending matches expectations.

### 3. Cost Validation

Compares projected costs against actual costs (where applicable) to ensure accuracy within a defined tolerance.

### 4. Cleanup Verification

Ensures that all resources created during the test are destroyed, preventing accidental costs.

## Web UI Browser Tests

The [browser dashboard](../guides/web-ui.md) has two test targets of its own.
Neither needs cloud credentials.

```bash
make test-frontend   # Renderer regression tests, Node version pinned in mise.toml
make test-e2e-web    # Real Chromium against the real binary
```

`make test-e2e-web` builds `bin/finfocus`, installs Chromium with the
Playwright version resolved by the nested `test/e2e` module, and runs the
`e2e_web`-tagged `TestWebUI*` tests. The fixture plugin and Pulumi process are
local and deterministic. The Makefile sets `FINFOCUS_WEB_E2E_REQUIRED=1`, so a
missing binary fails the run. A direct `go test` run skips with a message
instead. CI runs both targets.

On a machine without Chromium's system libraries, let Playwright install them:

```bash
make test-e2e-web PLAYWRIGHT_INSTALL_ARGS='--with-deps chromium'
```

The root Go module and `make build` don't need Playwright or Node.

## Related Documentation

- [Plugin Ecosystem Guide](../architecture/plugin-ecosystem.md)
- [Troubleshooting Guide](../guides/troubleshooting.md)
- [Cost Calculation Guide](../guides/cost-calculation.md)
- [Plugin Compatibility Reference](../reference/plugin-compatibility.md)

## Troubleshooting

### "Plugin not found"

Ensure you ran `finfocus plugin install` before testing. You can list installed plugins with:

```bash
finfocus plugin list
```

### "Access Denied" or Credential Errors

Verify your AWS credentials have the necessary permissions. The test suite requires permissions to create/destroy EC2
instances, S3 buckets, and query Cost Explorer.

### Test Timeouts

E2E tests can be slow due to cloud resource provisioning. If tests timeout, try increasing the timeout duration:

```bash
go test -timeout 30m ./test/e2e/...
```

### Subprocess Hangs (Leaked Plugin Processes)

Plugin subprocesses can outlive a test and hold inherited `stdout`/`stderr` pipes open, causing `cmd.Wait()` to block
indefinitely. All E2E command execution uses a `newCommand` helper that sets `exec.Cmd.WaitDelay` (30 seconds) so a
leaked subprocess fails fast with real output instead of hanging the runner.

If a test still hangs, check for orphaned plugin processes. The aws-public
router starts a child per region (`finfocus-plugin-aws-public-<region>`), and
that child can outlive the router. List the processes, then stop each orphan
by its PID:

```bash
# List any lingering finfocus plugin processes with their PIDs
ps -eo pid,args | grep '[f]infocus-plugin'
# Stop only a PID that the list shows
kill <pid>
```

Don't use `pkill -f finfocus`: it matches every command line that contains
the name, including the shell you run it from.

### Windows Cross-Platform Notes

The E2E and unit test suite is designed to run on Linux, macOS, and Windows. Key platform-aware behaviors:

- Plugin binaries use the `.exe` suffix on Windows (handled automatically by `exec.LookPath`).
- Home directory detection uses `USERPROFILE` on Windows (`os.UserHomeDir` resolves correctly).
- Golden file comparisons normalize CRLF line endings on Windows checkouts.
- Permission-bit assertions (Unix `chmod` modes) are skipped on Windows where they aren't applicable.

### Integration Test Log Isolation

Trace integration tests set an isolated `FINFOCUS_HOME` directory (via `t.TempDir()`) to prevent tests from reading or
writing the real `~/.finfocus/` directory. Log assertions inspect both the captured `stderr` **and** the log file at
`$FINFOCUS_HOME/logs/finfocus.log`, because the CLI routes structured logs to the log file by default rather than
`stderr`.
