# Research: Cost Blame (`2763-cost-blame`)

## R1 — Acyclic Package Layout (`internal/blame` ← `internal/viewmodel` ← `internal/cli` / `internal/webui`)

- **Decision**:
  - Create `internal/blame` for pure attribution types, query parsing (`blame.ParseQuery`), inflection detection, deployment correlation, and 6-hop connector-aware dependency traversal (`blame.Analyze`). `internal/blame` imports only `internal/engine` (for `DateRange`, `DependencyGraph`, `SettledCutoff`, `HoursPerMonth`, `IsPulumiInternalType`, `IsHiddenPropertyKey`), `internal/history`, `internal/sourcepos`, `internal/resourcetype`, and `internal/config`. It **never** imports `internal/viewmodel`, `internal/cli`, or `internal/webui`.
  - Place display-string population (`viewmodel.PopulateBlameDisplay(report *blame.Report)`) and human text/tree rendering (`viewmodel.RenderBlameTable(w io.Writer, report blame.Report)`) in `internal/viewmodel/blame_display.go` and `internal/viewmodel/blame_render.go`, which import `internal/blame` and reuse `viewmodel`'s canonical money/percent formatters.
  - Place shared orchestration (`cli.executeCostBlame`) in `internal/cli/cost_blame.go`, session binding (`(*cli.webData).costBlame`) in `internal/cli/web_blame.go`, and transport handling (`(*webui.Server).handleCostBlame`) in `internal/webui/handlers_blame.go`.
- **Rationale**: Prevents an `internal/blame` ↔ `internal/viewmodel` import cycle while keeping `internal/engine` free of ~1,000 lines of multi-timeline correlation code and sharing one calculation + formatting pipeline across CLI, MCP, and Web UI (Constitution Principle VII).
- **Alternatives considered**:
  - Rendering text inside `internal/blame` while importing `internal/viewmodel`: rejected because `viewmodel` needs `blame.Report`, which would create a circular import.
  - Placing blame logic inside `internal/engine`: rejected to avoid expanding `internal/engine`'s 27k-line compile surface.

## R2 — Settled Cutoff, Provenance Isolation, Creation Proof, `7d` Window, and Plateau Warm-Up

- **Decision**:
  1. **Window & `SettledCutoff`**: Default `--from` / `--to` covers the last `7` settled UTC days `[cutoff - 7d, cutoff)` where `cutoff = engine.SettledCutoff(now)` (the last UTC midnight at least `48h` before `now`), and loads up to `7` prior baseline days `[cutoff - 14d, cutoff)`. The span starts 16 days before today's UTC midnight, so AWS Cost Explorer's 14-day resource-level retention leaves exactly 5 baseline days for the first reported day, the minimum; one missing day leaves that day unscored. A date-only `--to` includes that whole UTC day. `Query.To` is inclusive (`23:59:59Z`), and `Query.ToExplicit` records whether the caller gave it, since only an omitted `--to` lets estimated-only series run past it. An explicit `--to` after `cutoff` clamps `billed` and `unknown` evaluation to `cutoff` and appends a notice to `availability.notes`; `100%`-`estimated` series evaluate through the latest complete UTC day (`< todayUTC` or `--to`).
  2. **Provenance isolation**: Never mix `history.DailyProvenance` values in one baseline/observation comparison:
     - If a resource has `>= 1` `billed` point in the loaded span, discard all `estimated` and `unknown` points for that resource (preventing `aws-ce` v0.1.7+ synthetic `> 14d` backfills from acting as baselines) and set `cause.Provenance = "billed"`.
     - Otherwise, if a resource has `unknown` points (legacy `.daily.db`), score `unknown` points only (`<= cutoff`) and set `cause.Provenance = ""` (`history.DailyProvenanceUnknown`, displayed as `unknown`).
     - Otherwise, if all points for that resource are `estimated`, score `estimated` points against themselves (`< todayUTC`) and set `cause.Provenance = "estimated"`.
  3. **Missing days vs. `$0` lifecycle transitions**: Missing days remain gaps and are never zero-filled. A `$0 → +X` onset on a resource's first observed day (or `+X → $0` drop after its last observed day under `decrease`/`all`) fires **only** when `|delta| >= minDelta` (default `$1.00/day`) **and** positive lifecycle proof exists inside `(dayEnd - correlationWindow, dayEnd]`: either a `create` (or `delete` for drops) for that URN in deployment history, or a `pulumi:created` timestamp falling inside that correlation window that no `replace` explains. A `replace` shows that the resource existed before, so the missing days before it are a gap, and `availability.notes` names the resource. Without positive proof, day 1 of an uncollected or truncated series is treated as the start of baseline accumulation, never as a new-resource spike. A gap between two days with cost follows the same rule: a proven deletion ends the baseline at `$0`, and only after one does a proven creation start again from `$0`. An event that a later creation or deletion in the window undid proves nothing.
  4. **Existing-resource rolling scoring (`>= 5` prior same-provenance points)**: For up to `14` qualifying prior points `[day - 14d, day - 1d]` (`n >= 5`):
     - Compute median `M` and `MAD = median(|x_i - M|)`.
     - When `MAD > 0`, trigger when `0.6745 * |amount - M| / MAD >= 3.5` and `|amount - M| >= minDelta`.
     - When `MAD == 0` (steady fixed-rate instances), trigger when `|amount - M| >= minDelta` and `|amount - M| / max(|M|, 0.01) >= 0.05`.
     - Every threshold includes its own value, within `1e-9` for the error of binary fractions.
  5. **Plateau deduplication & 1-to-4 day post-onset warm-up**: When an inflection fires on `onsetDay` with observed spend `R_0`, reset the resource's active baseline buffer to `post = [R_0]`. On each subsequent qualifying day while `1 <= len(post) < 5`:
     - Let `M_post = median(post)`.
     - If `|amount - M_post| >= minDelta` **and** `|amount - M_post| / max(|M_post|, 0.01) >= 0.10`, emit a **new secondary inflection** (`baseline = M_post`, `observed = amount`) and reset `post = [amount]`. `--direction` and the window filter the finished list, so a shift that is not reported still resets the baseline. Days in `post` older than 14 days are dropped, as in the rolling baseline.
     - Exception: when that day directly follows `onsetDay`, moves further the same way, and has no update that changed the resource or could have, `onsetDay` was only partly billed at the new rate. Replace the first inflection's `observed` with `amount` instead of emitting a second one.
     - Otherwise, treat the day as plateau continuation (suppress duplicate alert and append `amount` to `post`). Once `len(post) >= 5`, resume the standard `5..14`-point rolling rule above using `post` only.
- **Rationale**: Eliminates false new-resource alerts on fresh/14-day AWS Cost Explorer runs, prevents unsettled 0-to-48h partial bills and `estimated` backfills from corrupting baselines, suppresses penny noise with a `$1.00/day` default, and gives deterministic behavior on days `1..4` after a resize.
- **Alternatives considered**:
  - `14d` reporting + `14d` baseline (`28d` total): rejected because AWS Cost Explorer retains only 14 days of per-resource daily data.
  - Treating missing prior days as `$0` without creation proof: rejected because every pre-existing resource would fire on its earliest available day.
  - Treating `replace` as creation proof (the first version): rejected because bills are read by cloud ID. When the earlier ID is not known, a $10/day resource replaced by a $12/day one read as `$0 → +$12/day`.
  - Keeping that shift with a caution: rejected because its amount, share, and day total would still be wrong in JSON.
  - Fetching the bill of the earlier cloud ID once the export comparison reveals it, then scoring again: deferred, not rejected. It would show the real change, but the comparison runs after the daily costs are loaded, and stored and live days are merged after they are folded by URN, so a day billed to both cloud resources would lose one of the two bills. It needs a merge by cloud identity first. The gap rule is still needed when that bill is past retention or its lookup fails.

## R3 — Daily Actuals Sourcing (Stored `collect-daily` First + Cached Live Plugin Fallback)

- **Decision**: Read `<sanitized>.daily.db` via `cli.readDailyPoints` (the raw reader split from `readDailySeries`) for `[loadStart, loadEnd]`. `loadStart` is 7 days before the first reported day. `loadEnd` is the end of `--to`, or of the last complete UTC day when `--to` is omitted, so estimated-only series reach it; the scorer clamps billed and unknown points. A stored billed or unknown point is trusted only when its day is before `SettledCutoff(WrittenAt)`, because `collect-daily` can store a partly posted day. If the daily database is absent or has missing or untrusted days in `[loadStart, loadEnd]`, query installed actual-cost plugins via `(*engine.Engine).GetActualCostWithOptionsAndErrors` (`RetainDailyObservations` and `ExactWindow`, as `collect-daily` does) over the missing date span (once a resource has a bill or a gap, every day without a bill counts as missing, and `BeforeCreation` keeps the days before `pulumi:created`) for deployed + historical stack resource descriptors, convert `DailyObservation` points into `history.DailyPoint` (applying `history.StampDailyProvenance`), and merge in memory (a trusted stored bill wins on overlapping resource-days, and a live bill replaces any other stored point; an untrusted day with no live value stays a gap). Failed calls are counted in `availability.failedResources` with a note; when all fail and no stored day is usable, blame returns an error. Neither `finfocus cost blame` nor `GET /api/cost/blame` writes fallback observations to `<sanitized>.daily.db`.
- **Rationale**: Guarantees 100% stateless completion when local stores are deleted (`SC-004`) while keeping warm runs fast and read-only.
- **Alternatives considered**:
  - Stored `collect-daily` only: rejected because fresh machines and ephemeral CI/agent sessions have no pre-collected `.daily.db`.

## R4 — True `48h` Correlation Window, Local & Cloud Git Metadata, and Transient `ChangedInputs`

- **Decision**:
  1. **True `48h` correlation window**: For an inflection on UTC date `D`, define `dayEnd = time.Date(D.Year(), D.Month(), D.Day(), 23, 59, 59, int(time.Second-time.Nanosecond), time.UTC)` and match updates whose completion (or start) timestamp `T` satisfies `dayEnd.Add(-correlationWindow) < T <= dayEnd`. With `--correlation-window 48h`, this covers the full UTC day `D - 1` and the full UTC day `D` (48 hours total).
  2. **Unified git/PR metadata across local and cloud history**:
     - Extend `history.StackUpdate` and `history.ParseStackHistory` (`internal/history/cost_plan.go`) to parse `endTime` and optional `environment` keys (`git.head`, `git.headName`, `ci.pr.number`) from `pulumi stack history --json`.
     - Extend `pulumicloud.UpdateRecord` (`internal/pulumicloud/client.go`) to decode the same three keys from `info.environment` (plus `info.resourceChanges`). Sanitize values (trim, cap length, strip control characters, validate no secret envelope).
  3. **Shared `cost.history.pulumi_cloud.enabled` policy**: Both `finfocus cost blame` and `finfocus --web` (`GET /api/cost/blame`) follow `cfg.Cost.History.PulumiCloud.Enabled` (`false` default / `auto` / `true`) using the existing `importActualCloudHistory` detection rules. `auto` continues with a note when Pulumi Cloud cannot be read, and `true` fails with `cloudhistory.RequiredError`. A missing local history store is not a failure, because the update list can be read without it. Updates of kind `update` and `destroy` are used; as a cause, a failed one is only ever a candidate, listed for any classification. No colliding `--import-cloud-history` subcommand flag is added.
  4. **Transient in-memory export comparison & `ChangedInputs`**:
     - Add `ExportVersion(ctx, stack, version)` to `pulumicloud.Client` (download only, because `internal/pulumicloud` must not depend on `internal/engine`). The comparison lives in `internal/cli/cost_blame_changes.go` and runs **only** for `(v - 1, v)` update pairs, failed updates included and `v > 0`, inside the correlation window of an inflection, of the first scored day of a resource with no recorded creation time, of the day after the first scored day of any resource shown or possibly created then, of the day after a departed resource's last scored day, or of the days on each side of a gap (and the day after each) in which the resource could have been deleted and created again. An arrival counts for every `--direction` and also before the window, because a proven one resets the baseline. The shifts that a proven creation reveals are compared in a second round. Gaps come after both, because most are only days without a bill, and one report compares at most 50 updates. A gap is skipped when `pulumi:created` shows that the resource is older than it, or when the resource never costs `minDelta` on a day.
     - Load both exports in memory with `stackload.LoadState`, which also supplies the provider-level region, map custom non-`pulumi:*` resources, extract redacted `SKU` and `Region` (`proto.DeclaredSKU`, `proto.DeclaredRegion`), treat a later `created` time as a replacement even when the cloud ID is the same (Pulumi keeps that time on every update and sets it only when it makes or imports the resource), and compare top-level `inputs` values, ignoring the ciphertext of a secret at any depth, dropping inputs that hold a secret envelope and keeping **only** sorted safe key names (`!config.IsCredentialName(k) && !engine.IsHiddenPropertyKey(k)`) in `ChangedInputs []string` (never arbitrary property values, never written to `history.db`).
  5. **`unverified_update_in_window` fallback**: When export-level input diffs are unavailable (for example, local history only without Pulumi Cloud exports) and one or more updates in the correlation window report `ResourceChanges["update"] > 0` while the inflecting resource's `SKU`, `Region`, `CloudID`, and checkpoint `MonthlyCost` did not change, set `Classification = "unattributed"`, `UnattributedReason = "unverified_update_in_window"`, and populate `CandidateUpdates` with those updates rather than claiming `"no_correlated_deployment"`.
- **Rationale**: Fixes the 48h-vs-72h mismatch (`H2`), detects `desiredCount`/`allocatedStorage`/`iops` scaling changes without persisting properties (`H1`), surfaces commit/PR metadata for local backend users too, and keeps CLI and Web UI cloud-import behavior identical (`H6`).
- **Alternatives considered**:
  - Adding `--import-cloud-history` on `cost blame`: rejected because root `--import-cloud-history` already exists with incompatible "import without calculating costs" semantics (`import_cloud_history.go:64`).

## R5 — 6-Hop Connector-Aware Graph Traversal (Validated on Real Pulumi Fixtures)

- **Decision**: Build `engine.DependencyGraph` from the full unfiltered stack snapshot (`stackload.Snapshot.Graph()`), excluding nodes where `engine.IsPulumiInternalType(node.Type)` is true. Mark a node `J` as a **zero-cost leaf connector** iff:
  1. `len(dependents[J]) == 0` (no resource in the stack depends on `J`),
  2. `len(J.DependsOn) >= 2` (it wires at least two non-`pulumi:*` targets), and
  3. `J` has zero cost (`observedActual == 0 && projectedMonthly == 0`, `ResourceBillability == NonBillable`, or a type every plugin declined). A failed pricing call is no evidence of zero cost, so that node is not a connector.
  For an inflecting resource `U` with no direct change in the correlation window, search up to **`maxHops = 6`** along two valid path shapes (never reversing direction at shared parent containers like `Vpc`/`Subnet`/`SecurityGroup`/`ResourceGroup` or at billable leaf workloads):
  - **Forward-with-connector-bridges** (from each changed resource `C` toward `U`): step along `x → y` (`y in x.DependsOn`), or cross a zero-cost leaf connector `J` (`x ← J → y`, counting 2 hops where `J != C` and `J != U`).
  - **Reverse-only** (from `U` along `U → … → C` where `U` transitively depends on `C`, up to 6 hops).
  Present matches as **structural candidate links** (`Classification = "indirect"`).
- **Rationale**: Empirically verified against `test/e2e/fixtures/multi-region/us-east-1/Pulumi.yaml` (16 resources), `../finfocus-demo/Pulumi.yaml` (28 resources), and 5-hop private-subnet NAT + 4-hop ALB topologies:
  - Connects `worker-svc → priv-subnet ← priv-rta → priv-rt ← priv-route → nat-gw` (5 hops) and `worker-svc ← tga → tg ← listener → alb` (4 hops) and `demo-file → demo-bucket` (1 hop).
  - Produces **0 false-positive bridges** across `demo-db`, `demo-alb`, `demo-instance`, `legacy-instance`, and `azure-vm` in `finfocus-demo` because billable leaf workloads are disqualified from acting as connector `J`.
- **Alternatives considered**:
  - Monotonic 4-hop directed paths only: rejected because real AWS NAT (`RouteTableAssociation` + `Route`) and ALB (`TargetGroupAttachment` + `Listener`) topologies reverse edge direction at leaf wiring resources (`C1`).
  - Reversing at any `dependents == []` node without the zero-cost check: rejected because spike testing on `finfocus-demo` proved billable leaf workloads (`demo-db`, `demo-alb`, `azure-vm`) bridge unrelated siblings across `demo-sg` and `azure-group`.

## R6 — Source Declaration Locations, Shared-Site Grouping, and Render Fixtures (`H5`)

- **Decision**: Resolve `sourcepos.Location` (`File`, `Line`, `Column`) from the loaded `stackload.Snapshot` (`OverviewRow.Location`) and attach `SharedCount` + sorted `SharedURNs` whenever `>= 2` stack resources resolve to the same `(File, Line)`. Because `../finfocus-demo` uses `runtime: yaml` (which records only language-host frames and intentionally omits `location`), verify Web and CLI `file:line` rendering against a compiled-runtime fixture derived from `testdata/sourcepos/nodejs` (seeded with daily actuals and snapshot updates) alongside the live `../finfocus-demo` layout check.
- **Rationale**: Ensures both live YAML stack behavior (clean omission of `location`) and real compiled-language `file:line` rendering are verified before completion (`H5`).
- **Alternatives considered**:
  - Relying on `../finfocus-demo` alone for render evidence: rejected because YAML never produces `file:line` coordinates.

## R7 — Web Parity Endpoint, Filter Alignment, and Accessible Detail Dialogs (`H4`, `H6`)

- **Decision**:
  - Expose `GET /api/cost/blame` (`from`, `to`, `direction`, `urn`, `filter`, `correlationWindow`, `minDelta`) via `(*webui.Server).handleCostBlame` -> `webui.SessionOptions.CostBlame` -> `(*cli.webData).costBlame` -> `cli.executeCostBlame`.
  - Apply the web session's startup `params.filter` combined with any query `filter` / `urn` to target resources (`considered` and reported inflecting URNs) while passing the full unfiltered `Snapshot.Graph()` to `blame.Analyze`—identical to `finfocus cost blame --filter ...` (`FR-008`, `SC-003`).
  - In `internal/webui/static/views/cost.js`, append a **Cost blame** section below `appendResourceHistory` inside the existing resource detail `<dialog>`.
  - In `internal/webui/static/views/anomalies.js`, add an accessible modal `<dialog class="detail-panel passphrase-dialog" aria-labelledby="anomalies-detail-title">` matching `cost.js` (`Close details` button, `Escape` handling, `AbortController` cancellation on close/re-open, and focus restoration to the triggering `.detail-button` or fallback control). Turn the resource cell on primary-table stack rows into a `.detail-button` opening that dialog; keep `outsideStack` vendor rows as plain text (no stack URN to blame).
- **Rationale**: Addresses `H4` (explicit accessible dialog design for `anomalies.js`) and `H6` (exact CLI/Web parity on `cost.history.pulumi_cloud.enabled` and `--filter`).
- **Alternatives considered**:
  - Inline expanding `<tr>` rows inside `anomalies.js`: rejected because `cost.js` already establishes `<dialog class="detail-panel">` as FinFocus's accessible detail surface with tested focus-restoration semantics.

## R8 — MCP Exposure (`finfocus-cost-blame`)

- **Decision**: Mount `NewCostBlameCmd()` under `finfocus cost` and keep it out of `mcpExcludedCommands` (`internal/cli/mcp.go`) so `ax-go` exposes `finfocus-cost-blame` automatically (`finfocus __schema --as=mcp`). Do not redeclare `--format` on `cost blame`.
- **Rationale**: Zero duplicate MCP code; guaranteed CLI/MCP output identity (`SC-003`).
- **Alternatives considered**:
  - Standalone MCP tool handler: rejected by `shared-core.md` single-implementation rule.
