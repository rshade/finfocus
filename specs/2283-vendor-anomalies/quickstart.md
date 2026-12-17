# Quickstart: Vendor Anomalies

## Unit and command tests

```bash
go test ./internal/proto/ -run 'Anomaly'
go test ./internal/engine/ -run 'Anomal|VendorRecommendations|RecommendationsCache'
go test ./internal/scoring/ -run 'Anomaly|Allowlist'
go test ./internal/cli/ -run 'CostAnomalies|AnomalyRecommendations|RecommendationsJSON'
go test ./internal/viewmodel/ -run 'Anomal'
go test ./internal/webui/ -run 'Anomalies'
node --test internal/webui/frontendtest/anomalies.test.mjs
```

The command tests use an in-process fake recommendation client (the recorder
plugin declines every resource, so it never receives `GetRecommendations`).
The fake returns:

1. A resource-scoped anomaly for a stack URN, with both costs.
2. A dimension-scoped anomaly with `account` and `service` dimensions.
3. An `ANOMALY` recommendation with no anomaly detail.
4. A resource-scoped anomaly for a resource the stack does not have.

Expected: (1) is listed with `method: vendor`; (2) and (4) are in
`outsideStack`; (3) is counted in `vendor.skippedNoDetail`; `considered` is
the overview row count.

## Unchanged output on a real stack

From `../finfocus-demo`, read-only (`stack export`, never `up`, `destroy`, or
`refresh`), with a build of `origin/main` and of the branch, one at a time:

```bash
PULUMI_CONFIG_PASSPHRASE='' pulumi stack export --stack dev > "$D/state.json"
FINFOCUS_CACHE_ENABLED=false "$BIN" cost anomalies --pulumi-state "$D/state.json" --output json
```

The two outputs match after normalizing timestamps, because the demo's
plugins return no `ANOMALY` recommendations.

## Web

```bash
PULUMI_CONFIG_PASSPHRASE='' "$BIN" --web --no-browser --port <port>
```

Open `#/anomalies`. The demo shows the unchanged empty state. A vendor-row
render uses a stubbed `/api/overview/anomalies` response in Playwright
(`page.route`), as other renders of data the demo lacks do.
