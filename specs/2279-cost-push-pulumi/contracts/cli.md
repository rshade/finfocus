# CLI Contract: `finfocus cost push` and `--web --allow-push`

## 1. `finfocus cost push`

### Synopsis

```text
finfocus cost push [--stack <name>] [--profile <name>] [--output text|json] [--dry-run]
```

- **Target**: Exactly one Pulumi Cloud stack per invocation (selected stack or `--stack <name>`).
- **Inherited persistent flags**:
  - `--stack <name>` (from `cost`)
  - `--profile <name>` (from `cost`)
  - `--dry-run` (global root flag via `ax-go`, inspected with `dryRunRequested(cmd)`)
  - `--format json` (global root flag via `ax-go`, honored by `resolveOutputFormat`)
  - `--project-dir <path>` (global root flag)
- **Local flags**:
  - `--output text|json` (default `text`)
- **Explicitly NOT supported (FR-003)**:
  - `--pulumi-json`, `--pulumi-state`, `--terraform-state` are NOT registered on `cost push`. Passing them fails Cobra flag parsing with exit code 2.

### Exit Codes

| Code | Meaning |
| --- | --- |
| `0` | All applicable tags and annotation written (or simulated under `--dry-run`) |
| `1` | Overview pipeline failed, mixed currencies, stack version changed, deployment in progress, missing Pulumi Cloud write permission (`403`), throttling exhausted, or any write failed (after attempting all remaining writes) |
| `2` | Invalid `--output` format, invalid usage profile, non-cloud backend, missing Pulumi login/token, or unresolved stack identity |

### Text Output (`--output text`)

Prints the strings `writers.WriteResult.Display` builds, which the dashboard
also shows:

```text
Stack: myorg/myproj/dev (update version 42, profile default, currency USD, live)
Coverage: projected 19/54 priced (35 unpriced), mtd 18/54 priced, annotation 3840 bytes
  finfocus:projected   written        173.61 USD
  finfocus:mtd         written        1.65 USD as of 2026-12-01
  finfocus:unpriced    written        35
  finfocus-cost        written        3840 bytes
```

Each outcome line shows the status (`written`, `removed`, `already_absent`,
`skipped`, `failed`), then the value or size, followed by the failure reason
in parentheses when there is one.

### JSON Output (`--output json` or `--format json`)

```json
{
  "stack": "myorg/myproj/dev",
  "stackUpdateVersion": 42,
  "dryRun": false,
  "usageProfile": "default",
  "currency": "USD",
  "annotationBytes": 3840,
  "projectedCoverage": {"priced": 19, "unpriced": 35},
  "actualCoverage": {"priced": 18, "unpriced": 36},
  "tags": {
    "finfocus:projected": "173.61 USD",
    "finfocus:mtd": "1.65 USD as of 2026-12-01",
    "finfocus:unpriced": "35"
  },
  "outcomes": [
    {"target": "finfocus:projected", "kind": "tag", "status": "written", "value": "173.61 USD"},
    {"target": "finfocus:mtd", "kind": "tag", "status": "written", "value": "1.65 USD as of 2026-12-01"},
    {"target": "finfocus:unpriced", "kind": "tag", "status": "written", "value": "35"},
    {"target": "finfocus-cost", "kind": "annotation", "status": "written", "sizeBytes": 3840}
  ]
}
```

When one or more writes fail, JSON output is still emitted before returning the non-zero error so callers receive every item's outcome (FR-016).

### MCP Exclusion

`finfocus cost push` is excluded from MCP exposure via `mcpExcludedCommands` in `internal/cli/mcp.go` (`cost_push` absent from `tools/list` and `__schema --as=mcp`, while remaining in `--help` and `__schema --as=ax`).

## 2. Web Dashboard Opt-In Flag

```text
finfocus --web --allow-push
```

- `--allow-push` (boolean, default `false`) is registered as a root-local flag and added to `webCompanionFlags` (rejected if passed without `--web`).
- Changing root flags updates `internal/cli/testdata/schema-root.golden.json`.
