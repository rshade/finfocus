# Quickstart & Validation Guide: Cost Blame (`2763-cost-blame`)

## Prerequisites

- Toolchain installed via `make tools` (`mise install`) and binary built via `make build` (`./bin/finfocus`).
- At least one actual-cost capable plugin installed (or the test `recorder` plugin via `make install-recorder` for deterministic local runs).

## 1. CLI Direct & Indirect Attribution Check

Run `cost blame` over the default 7 settled UTC days (upward inflections `>= $1.00/day`):

```bash
./bin/finfocus cost blame
./bin/finfocus cost blame --from 2026-12-20 --to 2026-12-26 --direction all --min-delta 0.50
```

Expected behavior:

- Exits `0`.
- Evaluates settled days up to `SettledCutoff` (at least 48 hours before `now`), keeping `billed`, `unknown`, and `100%`-`estimated` provenances separate.
- Prints each spend inflection headline (`+$/day (+$/mo) inflection on YYYY-MM-DD`) followed by `Direct`, `Indirect candidate`, or `Unattributed` causes, deployment update metadata (from local `pulumi stack history` or Pulumi Cloud), `SKU`/`Region` transitions or safe `changedInputs` names, connector paths, and project-relative `file:line` coordinates (see [contracts/cli-output.md](contracts/cli-output.md)).
- Scoping to one resource (`./bin/finfocus cost blame --urn <urn> --output json`) returns valid JSON matching [data-model.md](data-model.md).

## 2. Input Validation Check (Exit Code `2`)

```bash
./bin/finfocus cost blame --direction sideways
./bin/finfocus cost blame --min-delta -5
./bin/finfocus cost blame --from 2026-12-26 --to 2026-12-20
./bin/finfocus cost blame --correlation-window 0s
```

Expected behavior: Each command exits with status code `2` and prints a validation error without opening plugins or network connections.

## 3. Stateless Fresh-Machine Check (`SC-004`)

Create a temporary `FINFOCUS_HOME` that has an installed pricing/recorder plugin under `plugins/` and **zero** `cache/` or `history/` files:

```bash
TEMP_HOME="$(mktemp -d)"
FINFOCUS_HOME="$TEMP_HOME" make install-recorder
FINFOCUS_HOME="$TEMP_HOME" ./bin/finfocus cost blame --pulumi-state test/fixtures/state/valid-state.json --output json
rm -rf "$TEMP_HOME"
```

Expected behavior:

- Exits `0` with zero missing-store errors.
- `availability.dailySource` is `"unavailable"` with a note. The recorder advertises only the `test` provider, so it is not asked about this AWS state. The `"live_plugin"` path is covered by `internal/cli/cost_blame_daily_test.go` and `test/integration/mcp_blame_test.go`.

## 4. MCP Tool Schema Verification (`finfocus-cost-blame`)

Verify `finfocus-cost-blame` is exposed in the live MCP tool schema (`--as=mcp`):

```bash
./bin/finfocus __schema --as=mcp | jq '.tools[] | select(.name == "finfocus-cost-blame")'
```

Expected behavior: Outputs the `finfocus-cost-blame` tool schema with parameters `from`, `to`, `direction`, `urn`, `correlation-window`, `min-delta`, `pulumi-state`, `filter`, and `adapter`.

## 5. Web Parity & Dual-Runtime Playwright Verification (`SC-003`, `H4`, `H5`)

1. **Live YAML stack layout check (`../finfocus-demo`, stack `dev`)**:

   ```bash
   PULUMI_CONFIG_PASSPHRASE='' ./bin/finfocus --web --no-browser --port 43110
   ```

   - Open `#/anomalies` and `#/cost` in Playwright, click a stack resource row's `.detail-button` to open the modal `<dialog>`, verify **Cost blame** renders server `display` strings cleanly (omitting `location` gracefully on YAML) and restores focus to the triggering `.detail-button` on `Escape` / `Close details`.
   - Stop the server with an anchored pattern: `pkill -f '^\./bin/finfocus --web'`.

2. **Compiled-runtime `file:line` check (`testdata/sourcepos/nodejs`)**:
   - Run `finfocus --web --no-browser` against a seeded `testdata/sourcepos/nodejs` fixture (with seeded daily actuals and snapshot history) and verify in Playwright that `file:line` declaration coordinates render identically in `GET /api/cost/blame`, the Anomalies detail dialog, the Cost detail dialog, and `finfocus cost blame --output json`.

## 6. Automated Test & Lint Gates

```bash
go test -race -shuffle=on -count=3 ./internal/blame/... ./internal/history/... ./internal/pulumicloud/... ./internal/viewmodel/... ./internal/webui/... ./internal/cli/...
systemd-run --user --scope -p MemoryMax=2G -p MemorySwapMax=0 node --max-old-space-size=400 --experimental-vm-modules --test internal/webui/frontendtest/blame.test.mjs
make docs-cli
make validate
make docs-lint
make docs-vale-branch
make lint
make test
make test-race
make test-integration
```

## 7. Recorded Results (2026-12-30)

- **SC-001**: `BenchmarkCostBlame200Resources` took 15 ms per report with an in-process plugin, against the 5-second goal. `BenchmarkAnalyze200Resources` took 1.8 ms. A real run on `../finfocus-demo` (30 resources, live Cost Explorer and Pulumi Cloud) took about 12 seconds, nearly all of it waiting for the state and the plugins.
- **AWS comparison**: for the RDS instance `demo-db`, `aws ce get-cost-and-usage-with-resources` gave $0 on 2026-12-20 and $0.454417689 on 2026-12-21, for both unblended and net amortized cost. `finfocus cost blame --min-delta 0 --direction all` reported a baseline of 0 and an observed cost of 0.454417689 for 2026-12-21, caused by Pulumi Update #10, which created the instance.
