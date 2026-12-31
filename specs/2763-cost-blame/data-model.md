# Data Model: Cost Blame (`2763-cost-blame`)

## Core Domain Types (`internal/blame`)

`internal/blame` defines pure domain structs and display value holders (`*Display`), populated by `viewmodel.PopulateBlameDisplay(report *blame.Report)` so `internal/blame` never imports `internal/viewmodel`.

### `Direction`

Selects which spend inflection polarity to report (`FR-001`, `FR-002`):

- `"increase"` (default): positive daily spend deltas (`dailyDelta > 0`).
- `"decrease"`: negative daily spend deltas (`dailyDelta < 0`).
- `"all"`: both positive and negative daily spend deltas (`dailyDelta != 0`).

### `Classification`

Categorizes how a resource's spend inflection correlates with deployment history (`FR-004`–`FR-006`):

- `"direct"`: the inflecting resource itself was created, updated, replaced, or deleted in a correlated `DeploymentEvent`.
- `"indirect"`: the inflecting resource did not change directly, and `>= 1` resource along a valid structural path (`<= 6` hops, excluding `pulumi:*` nodes, reversing direction only across zero-dependent, zero-cost connector nodes) changed in a correlated `DeploymentEvent` (presented as a structural candidate link).
- `"unattributed"`: no verified correlated `DeploymentEvent` altered the resource or any structurally connected neighbor within the correlation window (`unattributedReason` distinguishes `"no_correlated_deployment"`, `"unverified_update_in_window"`, and `"deployment_history_unavailable"`).

### `Query`

Validated inputs produced by `blame.ParseQuery`:

| Field | Type | Validation / Default |
| --- | --- | --- |
| `From` | `time.Time` | Inclusive UTC day start (`00:00:00Z`); defaults to `SettledCutoff(now) - 7d` |
| `To` | `time.Time` | Inclusive UTC window end (`From < To`, at most 366 days); a date-only value means `23:59:59Z` of that UTC day; defaults to one second before `SettledCutoff(now)`, so `23:59:59Z` of the last settled day. A day is scored only when `00:00:00Z` through `23:59:59Z` fits in `[From, To]` (`billed`/`unknown` points past `SettledCutoff(now)` are clamped with a note) |
| `ToExplicit` | `bool` | `true` when the caller gave `to`. When `false`, 100%-`estimated` series run past `To` through the last complete UTC day. Not serialized |
| `Direction` | `Direction` | Must be `increase`, `decrease`, or `all`; default `increase` |
| `URN` | `string` | Optional exact URN filter (`<= 1024` bytes); empty analyzes all filtered stack resources |
| `Filter` | `[]string` | Optional `key=value` filters (`type`, `status`, `provider`) applied to target resources and `Considered` (`FR-008`) |
| `CorrelationWindow` | `time.Duration` | Must be `> 0`, `<= 720h` (30 days), and a whole number of seconds; default `48h`, evaluated over `(inflectionDayEnd - CorrelationWindow, inflectionDayEnd]` |
| `MinDelta` | `float64` | Must be finite and `>= 0`; default `1.00` (currency units/day, `~$30.42/mo`) |

### `Report`

Top-level attribution document returned by `blame.Analyze`, enriched by `viewmodel.PopulateBlameDisplay`, and serialized to CLI JSON, MCP, and Web UI:

| Field | JSON Key | Type | Notes |
| --- | --- | --- | --- |
| `Stack` | `stack,omitempty` | `string` | Resolved stack identifier |
| `Window` | `window` | `engine.DateRange` | `[From, To]` as requested. When `ToExplicit` is `false` and an estimated-only resource was scored, `end` is `23:59:59Z` of the last complete UTC day; `availability.settledThrough` still gives the billed bound, and a note names it when billed days were compared too |
| `Direction` | `direction` | `Direction` | Applied polarity filter |
| `CorrelationWindowSeconds` | `correlationWindowSeconds` | `int64` | Correlation window width in seconds (`172800` for `48h`) |
| `MinDelta` | `minDelta` | `float64` | Applied minimum daily currency delta threshold |
| `Considered` | `considered` | `int` | Count of stack resources evaluated after `--filter`/`--urn` |
| `Currency` | `currency,omitempty` | `string` | Stack billing currency (set when non-empty inflections exist) |
| `Availability` | `availability` | `AvailabilityStatus` | Reports which data sources contributed or were unavailable |
| `Inflections` | `inflections` | `[]SpendInflection` | Ordered by `date` desc, then absolute `dailyDelta` desc; non-nil (`[]` when empty) |
| `Display` | `display,omitempty` | `*ReportDisplay` | Pre-formatted `window`, `summary`, and `status` strings |

### `AvailabilityStatus`

Tracks stateless data-source coverage without failing execution (`FR-006`, `FR-011`):

| Field | JSON Key | Type | Notes |
| --- | --- | --- | --- |
| `DailySource` | `dailySource` | `string` | `"stored"`, `"live_plugin"`, `"merged"`, or `"unavailable"` |
| `DeploymentHistory` | `deploymentHistory` | `string` | `"local_snapshots"`, `"pulumi_cloud"`, `"merged"`, or `"unavailable"` |
| `DependencyGraph` | `dependencyGraph` | `bool` | `true` when `DependencyGraph.Available` is true |
| `SettledThrough` | `settledThrough,omitempty` | `string` | Last settled UTC date (`YYYY-MM-DD`) before `SettledCutoff(now)` |
| `FailedResources` | `failedResources,omitempty` | `int` | Resources with a live actual-cost error and no usable daily result. A resource that another plugin priced is not counted, although the engine still returns the first plugin's error. `Notes` says so without plugin error text. When every call fails and no stored day is usable, `executeCostBlame` returns an error instead of a report |
| `Notes` | `notes,omitempty` | `[]string` | Safe user-facing notices (clamped unsettled days, unavailable history hints, shifts under the minimum delta) |

### `SpendInflection`

Groups all resource spend shifts occurring on one UTC day (`FR-002`):

| Field | JSON Key | Type | Notes |
| --- | --- | --- | --- |
| `Date` | `date` | `string` | Complete UTC day (`YYYY-MM-DD`) |
| `DailyDelta` | `dailyDelta` | `float64` | Sum of `Causes[i].DailyDelta` on `Date` |
| `MonthlyDelta` | `monthlyDelta` | `float64` | `DailyDelta * (engine.HoursPerMonth / 24.0)` (`730 / 24`) |
| `Currency` | `currency` | `string` | Provider billing currency |
| `Causes` | `causes` | `[]AttributionCause` | Ordered by absolute `DailyDelta` desc, then `URN` asc |
| `Display` | `display` | `InflectionDisplay` | Pre-formatted `dailyDelta`, `monthlyDelta`, `headline` strings |

### `AttributionCause`

One resource contributor inside a `SpendInflection` (`FR-004`–`FR-010`):

| Field | JSON Key | Type | Notes |
| --- | --- | --- | --- |
| `URN` | `urn` | `string` | Affected resource URN (or historical resource ID) |
| `ResourceType` | `resourceType` | `string` | Pulumi/resource type token |
| `Classification` | `classification` | `Classification` | `"direct"`, `"indirect"`, or `"unattributed"` |
| `Provenance` | `provenance` | `history.DailyProvenance` | `"billed"`, `"estimated"`, or `""` for unknown, as `history.DailyProvenanceUnknown` defines it; `display.provenance` prints `unknown` (`FR-002`) |
| `BaselineDaily` | `baselineDaily` | `float64` | Rolling prior same-provenance median (a missing day counts as `0` only with positive creation proof) |
| `ObservedDaily` | `observedDaily` | `float64` | Inflection day observed cost (a missing day counts as `0` only with positive deletion proof). When the change happened partway through that day, the cost of the next, full day (`FR-002`) |
| `DailyDelta` | `dailyDelta` | `float64` | `ObservedDaily - BaselineDaily` |
| `MonthlyDelta` | `monthlyDelta` | `float64` | `DailyDelta * (engine.HoursPerMonth / 24.0)` |
| `PercentChange` | `percentChange,omitempty` | `*float64` | `(DailyDelta / abs(BaselineDaily)) * 100`; `nil` when `BaselineDaily == 0` |
| `SharePercent` | `sharePercent,omitempty` | `*float64` | Share (`0..100`) of same-polarity delta on `Date` (`nil` if mixed signs net to 0) |
| `BaselineWindow` | `baselineWindow,omitempty` | `*engine.DateRange` | First and last day in prior median (`nil` for verified `$0 → +X` onset) |
| `PrimaryUpdate` | `primaryUpdate,omitempty` | `*DeploymentEvent` | Most recent matching update in `(dayEnd - CorrelationWindow, dayEnd]` (`FR-007`) |
| `CandidateUpdates` | `candidateUpdates,omitempty` | `[]DeploymentEvent` | Earlier updates touching the resource, failed updates in the window (any classification), and unverified updates in the window; for a `direct` cause, only unverified updates newer than `PrimaryUpdate`; for an `indirect` cause, only failed updates (`FR-006`, `FR-007`) |
| `Operation` | `operation,omitempty` | `string` | `"create"`, `"update"`, `"replace"`, or `"delete"` (`direct` causes) |
| `Transitions` | `transitions,omitempty` | `[]PricingTransition` | Redacted `SKU`, `Region`, `Type`, `CloudID`, or `MonthlyCost` shifts (`FR-004`) |
| `ChangedInputs` | `changedInputs,omitempty` | `[]string` | Safe changed top-level input property names (names only, no values, never persisted; `FR-004`) |
| `IndirectDrivers` | `indirectDrivers,omitempty` | `[]IndirectDriver` | Changed structural candidate drivers + shortest paths (`indirect` causes, `FR-005`) |
| `Location` | `location,omitempty` | `*DeclarationSite` | Project-relative source coordinate for `direct` causes (`FR-009`) |
| `UnattributedReason` | `unattributedReason,omitempty` | `string` | `"no_correlated_deployment"`, `"unverified_update_in_window"`, or `"deployment_history_unavailable"` (`FR-006`) |
| `Display` | `display` | `CauseDisplay` | Pre-formatted amounts, percentages, provenance badge, change summary, and location label |

### `DeploymentEvent`

Normalized deployment checkpoint within `(inflectionDayEnd - CorrelationWindow, inflectionDayEnd]`:

| Field | JSON Key | Type | Notes |
| --- | --- | --- | --- |
| `Version` | `version` | `int` | Stack update version; `0` when a self-managed backend records none |
| `Timestamp` | `timestamp` | `time.Time` | Completion (or start) UTC timestamp (RFC3339) |
| `Kind` | `kind,omitempty` | `string` | `"update"` or `"destroy"` |
| `Result` | `result` | `string` | `"succeeded"` or `"failed"`; a failed update appears only in `CandidateUpdates` (`FR-006`) |
| `Commit` | `commit,omitempty` | `string` | Sanitized `git.head` from local `pulumi stack history` or Pulumi Cloud |
| `Branch` | `branch,omitempty` | `string` | Sanitized `git.headName` |
| `PullRequest` | `pullRequest,omitempty` | `string` | Sanitized `ci.pr.number` |
| `Source` | `source` | `string` | `"local_snapshots"` or `"pulumi_cloud"` |
| `Display` | `display` | `string` | e.g., `"Pulumi Update #48 (commit a91f3c2, PR #312, 2026-12-25 21:14Z)"`; a failed update ends with `, failed)`; one without a version starts with `Pulumi update` |

### `PricingTransition`

Extracted before-and-after pricing summary field (`FR-004`; never raw property maps):

| Field | JSON Key | Type | Notes |
| --- | --- | --- | --- |
| `Field` | `field` | `string` | One of `"sku"`, `"region"`, `"type"`, `"cloudId"`, `"projectedMonthly"` |
| `Before` | `before,omitempty` | `string` | Redacted prior value |
| `After` | `after,omitempty` | `string` | Redacted new value |
| `Display` | `display` | `string` | e.g., `"sku: db.t4g.large → db.r6g.2xlarge"` |

### `IndirectDriver`

Links an unchanged inflecting resource to a deployment-changed structural candidate driver (`FR-005`):

| Field | JSON Key | Type | Notes |
| --- | --- | --- | --- |
| `URN` | `urn` | `string` | Changed neighbor resource URN |
| `ResourceType` | `resourceType` | `string` | Changed neighbor resource type |
| `Operation` | `operation` | `string` | `"create"`, `"update"`, `"replace"`, or `"delete"` |
| `Update` | `update` | `DeploymentEvent` | Deployment that altered this driver |
| `Transitions` | `transitions,omitempty` | `[]PricingTransition` | Pricing summary transitions on the driver |
| `ChangedInputs` | `changedInputs,omitempty` | `[]string` | Safe changed top-level input names on the driver |
| `Hops` | `hops` | `int` | `1..6` |
| `ConnectorURNs` | `connectorUrns,omitempty` | `[]string` | Any zero-dependent, zero-cost wiring connectors `J` crossed (`← J →`) |
| `Path` | `path` | `[]string` | Ordered URNs along the shortest valid path (`len == Hops + 1`) |
| `PathDisplay` | `pathDisplay` | `string` | Logical-name breadcrumb, e.g. `"worker-svc → priv-subnet ← priv-rta → priv-rt ← priv-route → nat-main"` |
| `Location` | `location,omitempty` | `*DeclarationSite` | Project-relative source coordinate of `driver` |
| `Display` | `display` | `DriverDisplay` | Pre-formatted operation and change text |

### `DeclarationSite`

Embeds `sourcepos.Location` plus shared-declaration metadata (`FR-009`):

| Field | JSON Key | Type | Notes |
| --- | --- | --- | --- |
| `File` | `file` | `string` | Project-relative forward-slash path (validated inside project root) |
| `Line` | `line` | `int` | 1-based line number |
| `Column` | `column,omitempty` | `int` | 1-based column (omitted when 0) |
| `SharedCount` | `sharedCount,omitempty` | `int` | Set when `>= 2` stack resources share `(File, Line)` |
| `SharedURNs` | `sharedUrns,omitempty` | `[]string` | Sorted URNs sharing `(File, Line)` when `SharedCount >= 2` |
| `Display` | `display` | `string` | `"infra/workers.ts:112 (shared by 4 resources)"`; the column stays in `column` only |

### Display Structs

Filled only by `viewmodel.PopulateBlameDisplay` (`FR-012`). Every field is a string unless noted, and an optional field
is omitted when its source value is absent.

| Struct | JSON Key | Example / Rule |
| --- | --- | --- |
| `ReportDisplay` | `window` | `2026-12-20 – 2026-12-26` |
| `ReportDisplay` | `summary` | `1 spend inflection across 14 resources` |
| `ReportDisplay` | `status` | `summary` plus `(settled through 2026-12-26)`, or the no-inflection sentence |
| `InflectionDisplay` | `dailyDelta`, `monthlyDelta` | `+$43.10/day`, `+$1,310.96/mo` |
| `InflectionDisplay` | `headline` | `+$43.10/day (+$1,310.96/mo) inflection on 2026-12-26` |
| `CauseDisplay` | `baselineDaily`, `observedDaily` | `$9.80/day`, `$39.10/day` |
| `CauseDisplay` | `dailyDelta`, `monthlyDelta` | `+$29.30/day`, `+$891.21/mo` |
| `CauseDisplay` | `percentChange,omitempty` | `+299.0%` |
| `CauseDisplay` | `share,omitempty` | `68.0%` |
| `CauseDisplay` | `baselineWindow,omitempty` | `2026-12-19 – 2026-12-25` |
| `CauseDisplay` | `classification` | `Direct`, `Indirect candidate`, or `Unattributed` |
| `CauseDisplay` | `provenance` | `billed`, `estimated`, or `unknown` |
| `CauseDisplay` | `update,omitempty` | Same text as `primaryUpdate.display` |
| `CauseDisplay` | `change,omitempty` | Joined transitions and `changed inputs: desiredCount` |
| `CauseDisplay` | `drivers,omitempty` (`[]string`) | One line per driver type and operation: `4 created aws:ecs/service:Service resources linked via …` |
| `CauseDisplay` | `unattributedReason,omitempty` | The reason sentences in [contracts/cli-output.md](contracts/cli-output.md) |
| `CauseDisplay` | `location,omitempty` | Same text as `location.display` |
| `DriverDisplay` | `operation` | `created`, `updated`, `replaced`, or `deleted` |
| `DriverDisplay` | `change,omitempty` | As `CauseDisplay.change` |

## Transient In-Memory Cloud Export Diff (`internal/cli/cost_blame_changes.go`)

`ResourceChangeSummary` exists **in memory only** while two exports from `pulumicloud.Client.ExportVersion` are compared for a correlated update pair and is never written to `history.db`:

| Field | Type | Source |
| --- | --- | --- |
| `URN` | `string` | Deployment resource URN (`custom == true`, non-`pulumi:*`) |
| `Type` | `string` | Resource type token |
| `Provider` | `string` | Normalized provider |
| `Operation` | `string` | `"create"`, `"update"`, `"replace"` (`CloudID` changed, or the resource was made again under the same one), or `"delete"` |
| `BeforeCloudID` / `AfterCloudID` | `string` | Filtered cloud IDs (unknown sentinel and secrets dropped) |
| `BeforeSKU` / `AfterSKU` | `string` | `proto.DeclaredSKU` after secret filtering |
| `BeforeRegion` / `AfterRegion` | `string` | `proto.DeclaredRegion` after secret filtering |
| `ChangedInputs` | `[]string` | Sorted top-level `inputs` keys whose value differs, ignoring secret ciphertext, and `!config.IsCredentialName(k) && !engine.IsHiddenPropertyKey(k)`; an input whose before or after value holds a Pulumi secret envelope at any depth is dropped (`history.IsPulumiSecret`) |
| `Undisclosed` | `bool` | `true` when a changed input is a credential, or is or holds a secret. A secret whose ciphertext alone differs did not change, at any depth, because Pulumi encrypts it again on every update. When nothing else the update changed can be shown, it is an unverified candidate, and nothing says which input changed (`FR-006`) |
