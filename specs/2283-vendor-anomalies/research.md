# Research: Vendor Anomalies in Cost Anomalies

All findings were checked against `origin/main` 158e6707 on 2026-12-14.

## R1. Does the pinned finfocus-spec carry the anomaly detail?

- **Decision**: Use finfocus-spec v0.8.0, already in `go.mod`; no bump.
- **Rationale**: `pbc.Recommendation_Anomaly` (oneof field 23) and
  `pbc.AnomalyAction` are in v0.8.0 (spec PR #701 merged before the v0.8.0
  release PR #696). The proto comment says every number is the vendor's,
  `window_end` is exclusive and unset while the anomaly is ongoing,
  `expected_cost` and `observed_cost` are optional and non-negative,
  `deviation` is in `deviation_unit` and may be negative, and a
  dimension-scoped anomaly may omit `resource`.
- **Alternatives considered**: Bumping to v0.8.1 (being prepared in another
  checkout). Not needed, and CLAUDE.md asks for spec bumps to land alone.

## R2. Where is the detail lost today?

- **Decision**: Add the arm at both conversion steps:
  `proto.convertRecommendationActionDetail` (pbc to `internal/proto`) and
  `engine.convertProtoActionDetail` (`internal/proto` to engine).
- **Rationale**: A probe test on `origin/main` sent an `ANOMALY` recommendation
  with the anomaly arm through `convertRecommendationActionDetail` and got
  `nil`. The engine conversion has the same closed `switch`.
- **Alternatives considered**: Reading anomaly fields from `metadata`.
  Rejected by the spec (FR-008): no guessing from free-form text.

## R3. How does `cost anomalies` get recommendations?

- **Decision**: In `OnReady`, after the overview rows are final, the command
  asks the pipeline's engine for recommendations with the same inputs
  `cost recommendations` uses: live descriptors
  (`collapseLiveReplacements(snapshot.Descriptors())`, or the Terraform
  descriptors) restricted to the URNs of the filtered overview rows,
  `prepareRecommendationResources`, `Engine.GetRecommendationsForResources`,
  `annotateActiveStatus`, and `completeRecommendations` with `include=false`
  (which locates through the snapshot). It runs no scorer and no
  dismissed-record merge.
- **Rationale**: `OverviewPipelineResult` carries `Engine`, `Clients`, and
  `Snapshot`, and the pipeline's cleanup runs only after `Run` returns
  (`runOverviewPipeline`'s deferred `pipe.Cleanup`), so the plugins are
  still open in `OnReady`. `prepareRecommendationResources` accepts a nil
  cache store. One CLI helper serves the command and the dashboard, so the
  two cannot drift.
- **Implementation note**: an earlier draft ran `ApplyFilters` with
  `--filter`. `cost anomalies` takes the overview's filter keys (`type`,
  `status`, `provider`), and `engine.FilterResources` reads an unknown key
  such as `status` as a property match, so `--filter status=active` would have
  asked the plugins about nothing. Restricting the descriptors to the rows'
  URNs keeps one filter rule: the plugins are asked about exactly the
  resources the list can show.
- **Alternatives considered**:
  - Reusing `webData.recommendations` for the dashboard. Rejected: it runs
    the scorer, so every Anomalies load would send data to it (spec User
    Story 4, scenario 2).
  - A new engine method that also filters to `ANOMALY`. Rejected: plugins
    return a whole page of recommendations either way, and the selection
    belongs in `SelectAnomalies`, which both surfaces already share.

## R4. Matching vendor anomalies to stack resources

- **Decision**: `completeRecommendations` first locates through the
  snapshot's full row set (`stackload.(*Snapshot).LocateRecommendations`).
  `SelectAnomalies` then runs `engine.LocateRecommendations` on its own copy
  of the anomaly recommendations that still have no URN, against the rows it
  was given. A recommendation whose URN is set but names no given row was
  removed by `--filter` and is dropped. A recommendation with no URN after
  both steps goes to the outside-this-stack group.
- **Rationale**: One matching rule (exact URN, then a unique cloud id) is
  used everywhere (FR-005). The snapshot sees the unfiltered stack, so a
  filtered-out resource is told apart from a resource the stack does not
  have. The second pass covers Terraform input, where the snapshot is nil.
- **Alternatives considered**: Matching only against the filtered rows.
  Rejected: a filtered-out resource would land in the outside group, which
  contradicts the spec's filter rule.

## R5. Precedence and the "also flagged" list

- **Decision**: Per URN, the robust-median pick wins, then the vendor pick,
  then drift. The vendor pick is the anomaly with the largest absolute
  deviation (ties: currency, then recommendation id). Every vendor anomaly
  for that URN that is not the listed row goes in the row's `alsoFlagged`,
  in the same order. Vendor rows ignore the row skips for drift and
  robust-median (`Error`, `ProjectedPricingFailed`, `StatusDeleting`).
- **Rationale**: The issue and the owner's answers (spec Clarifications).
  The skips exist because FinFocus's own figures are missing or have no
  forward projection; the vendor's numbers come from its billing data.
- **Alternatives considered**: Vendor first. Rejected by the issue: core's
  statistical row has the evidence FinFocus can explain.

## R6. Ongoing windows and units

- **Decision**: `period.start` is `window_start`. `period.end` is
  `window_end` when set; when unset it is the time the list was built, and
  `vendor.ongoing` is true. The page and table show "ongoing" instead of
  that end date. Vendor amounts are window totals.
- **Rationale**: `DateRange.End` is a plain `time.Time` with no `omitzero`,
  and changing that tag would change every other JSON document that uses
  `DateRange`. A zero end would print `0001-01-01T00:00:00Z`. The build time
  is a real bound (the vendor's data cannot extend past it), and `ongoing`
  says it is not the vendor's end.
- **Alternatives considered**: `detected_at` as the end. Rejected: the proto
  sets no order between detection and the window.

## R7. Keeping output unchanged without vendor anomalies

- **Decision**: Every new JSON field is `omitempty`. The report gains
  `outsideStack` and a `vendor` status object only when one of its values is
  set. The table prints a `METHOD` column only when a listed row is a vendor
  row or carries `alsoFlagged`; notes and the outside group print only when
  present.
- **Rationale**: FR-009. The current table has no method column; adding
  one unconditionally would change every table.
- **Alternatives considered**: Always printing a `METHOD` column. Rejected
  for FR-009, though it would read more uniformly.

## R8. Failure reporting

- **Decision**: `vendor.unavailable` is true when the recommendation fetch
  returns an error or any plugin call recorded an error in
  `RecommendationsResult.Errors`. The CLI also prints one warning on stderr.
  The command still succeeds.
- **Rationale**: A failed plugin may have held anomalies, so the list may be
  incomplete. On `finfocus-demo` (state export, 2026-12-14) the
  recommendations call returned 4 `COST` recommendations and no errors, so
  this flag does not show on a healthy stack.
- **Alternatives considered**: Failing the command. Rejected by the spec
  (FR-011): FinFocus's own anomalies are still correct.

## R9. Cache

- **Decision**: `recommendationsCacheFormat` becomes `/recs-v5`.
- **Rationale**: Cached `RecommendationsResult` JSON holds the engine
  `Recommendation`. Entries written before this change hold `ANOMALY`
  recommendations with a nil action detail; reading them would show the
  anomalies as skipped until the entry expired (FR-012, CLAUDE.md cache
  rule).

## R10. Scoring

- **Decision**: `scoring.setActionDetail` gains the anomaly arm, with
  `dimensions` values passed through `scrub.mapValues` and the remaining
  strings sent as they are. `applyAllowlist` is unchanged; a test pins that
  the engine recommendation keeps its category after scoring.
- **Rationale**: The issue's claim was checked: `applyAllowlist` clears
  fields only on the outbound `pbc.Recommendation` that `toProto` builds,
  never on the engine recommendation. Dimension values can hold account ids,
  which the scrubber already handles for metadata.
- **Alternatives considered**: Not sending the anomaly arm to the scorer.
  Rejected: every other arm is sent, and the scorer may use it.

## R11. Redaction

- **Decision**: `AnomalyActionDetail.Dimensions` and
  `VendorAnomalyDetail.Dimensions` are plain `map[string]string`, and
  `engine.convertProtoActionDetail` drops credential-like and `__` keys
  (`shownDimensions`, through `engine.IsHiddenPropertyKey`).
- **Rationale**: `TestDataKeyedFieldsHoldOnlyNumericValues` allows
  `DataKeyed` only for numeric maps, since a data-keyed map skips the
  credential-name rule. Dropping those keys where the detail enters the
  engine keeps the CLI JSON, the scope label, and the web body identical
  (SC-005); the web redaction applies the same key rule and keeps the rest.

## R12. Web view

- **Decision**: `webui.Options` gains `AnomalyRecommendations
  func(context.Context) (*engine.RecommendationsResult, error)`, served by
  `webData.anomalyRecommendations`, which calls the shared CLI helper. The
  handler builds `engine.VendorRecommendationsFrom` and calls
  `engine.SelectAnomalies`. `viewmodel` formats the method label, the
  "ongoing" period, the dimensions, the "also flagged" marker, and the
  status-line notes. `anomalies.js` adds a method column only when the
  payload says to (`showMethod`), and a second captioned table for
  `outsideStack`.
- **Rationale**: Principle VII: the handler is transport only, and the
  browser formats nothing. The current view was rendered against
  `finfocus-demo` (status line "No anomalies found (0 of 8 resources).").
