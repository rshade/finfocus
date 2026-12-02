# Quickstart & Validation Guide: Publish Stack Costs to Pulumi Cloud

**Feature**: `2279-cost-push-pulumi` | **Date**: 2026-12-01 | **Spec**: [spec.md](./spec.md)

Use this guide to validate `finfocus cost push` and `finfocus --web --allow-push` end-to-end against unit/contract/Playwright suites and an optional live Pulumi Cloud stack.

## Prerequisites

- Go toolchain (`make build`) and Node/Playwright test runner for `internal/webui/frontendtest`
- For live validation:
  - Logged into Pulumi Cloud (`pulumi whoami`) or `PULUMI_ACCESS_TOKEN` set
  - A deployed Pulumi Cloud stack (`<org>/<project>/<stack>`) in the working directory or passed via `--stack`
  - At least one pricing plugin installed (e.g., `aws-public`)

## 1. Automated Verification (No Live Cloud Required)

Run unit, boundary, contract, schema, MCP, and lint checks:

```bash
go test -race ./pkg/version/... ./internal/pulumicloud/... ./internal/writers/... ./internal/cloudhistory/...
go test -race ./internal/cli/... ./internal/webui/...
make lint
```

Run the Playwright Overview push test against a populated stack:

```bash
npm --prefix internal/webui/frontendtest test -- overview.test.mjs
```

## 2. CLI Dry-Run & Live Push Validation

1. **Reject non-cloud or preview inputs (FR-003, FR-019)**:

   ```bash
   finfocus cost push --pulumi-json plan.json   # Expect exit 2 (unknown flag)
   finfocus cost push --output xml              # Expect exit 2 (unsupported output format)
   ```

   With a local/file backend selected (`PULUMI_BACKEND_URL=file:///tmp/state`), `finfocus cost push` must fail with exit code `2` before pricing.

2. **Preview with `--dry-run` (FR-005, SC-006)**:

   ```bash
   finfocus cost push --stack dev --dry-run
   finfocus cost push --stack dev --dry-run --output json
   ```

   Verify:
   - Shows `finfocus:projected`, `finfocus:mtd`, `finfocus:unpriced`, and `finfocus-cost` annotation byte size (`status: "skipped"`).
   - Zero changes appear on the stack in Pulumi Cloud.

3. **Compare with `finfocus overview --state-only` (FR-008, SC-002)**:

   ```bash
   finfocus overview --stack dev --state-only --output json
   finfocus cost push --stack dev --output json
   ```

   Verify that totals, currency, and coverage counts match `overview` to the cent.

4. **Read back tags and annotation from Pulumi Cloud (SC-001, SC-003, SC-004, SC-005)**:

   ```bash
   pulumi api -X GET /api/stacks/<org>/<project>/<stack> | jq '.tags'
   pulumi api -X GET "/api/stacks/<org>/<project>/<stack>/annotations/finfocus-cost?source=finfocus&version=1" | jq .
   ```

   Verify:
   - Existing non-finfocus stack tags, stack update version, state, and configuration are unchanged.
   - `resources[]` contains every deployed resource (no `ExpansionSourceLive` rows), using `urn` only, with no error message text, resource properties, `resourceId`, or credentials (see [contracts/annotation-and-tags.md](./contracts/annotation-and-tags.md)).

## 3. Web Dashboard Opt-In Validation (US3)

1. **Default disabled (`finfocus --web --no-browser`)**:
   - Confirm no "Push to Pulumi Cloud" button is shown in the Overview toolbar.
   - Confirm `POST /api/overview/push/preview` and `POST /api/overview/push` return HTTP `403` (`push_disabled`).
2. **Enabled (`finfocus --web --allow-push --no-browser`)**:
   - Wait for Overview loading to reach ready state (before ready, `POST /api/overview/push` returns `409 not_ready`).
   - Click **Push to Pulumi Cloud**, verify the confirmation step shows the exact tag values and annotation size, then confirm and verify the status line displays each write outcome (see [contracts/http-api.md](./contracts/http-api.md)).
   - Trigger an on-demand preview (`Run preview`), then push again and confirm only deployed-state costs are published.
   - Restart with `--filter` or `--from`/`--to`/`--adapter` and verify the push action is unavailable (`409 push_unavailable`).
