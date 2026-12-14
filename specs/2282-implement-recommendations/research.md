# Research: Implement Recommendations Prompt and Skill

Feature: `specs/2282-implement-recommendations/spec.md` (issue #2373).
Base commit: `e790001c` (`origin/main`, 2026-12-13).

## Baseline (verified on `origin/main`)

- `finfocus mcp-server` `initialize` advertises `logging` and `tools` only,
  carries no `instructions`, and `prompts/list` returns `[]`.
- `__schema --as=mcp` has only a `tools` key.
- `recommendationJSON` (`internal/cli/cost_recommendations.go`) is
  snake_case and has no `urn`, `location`, or action-detail field.
  `newRecommendationJSON` drops `engine.Recommendation.ActionDetail`.
- The recommendation cache key suffix is `/recs-v4` (the issue says
  `/recs-v3`, which is stale).

## R1. One rule for a recommendation's resource and location

- **Decision**: Add `engine.LocateRecommendations(recs []Recommendation,
  rows []OverviewRow)`, a pure function. Wrap it in
  `stackload.(*Snapshot).LocateRecommendations(ctx, recs) error`, which
  builds the rows with the snapshot's own `Rows(ctx)` and calls the engine
  function. The CLI and the web both call the snapshot method.
- **Match**: an exact URN match on `OverviewRow.URN` first. Then a cloud-ID
  match on `OverviewRow.ResourceID`, accepted only when exactly one row
  has that ID. Otherwise the recommendation is left unchanged. Empty IDs
  never match.
- **Location**: the matched row's `Location` (cloned). It is omitted when
  the row's status is `deleting`: the code is gone, so an agent must not
  edit it. That is the intent `currentLocationsByURN` states.
- **Rationale**: `Snapshot.Rows` already runs Overview's merge
  (`MergeResourcesForOverview` and `AppendPlanOnlyRows`). The preview's
  current location wins over the deployed one, a plan-only create carries
  its preview location, and a run with no project directory has nil
  locations. Reusing those rows means one rule and no second index to keep
  in sync.
- **Alternatives rejected**:
  - A new URN→location index in stackload. It duplicates the merge
    precedence, which would then drift.
  - Matching in `internal/cli`. The web would need a copy.
  - Matching on `resource.name` or type. FR-002 forbids it.

## R2. Where the fields live and the cache

- **Decision**: `engine.Recommendation` gains
  `URN string json:"urn,omitempty"` and
  `Location *sourcepos.Location json:"location,omitempty"`, both additive.
  The annotation runs after `GetRecommendationsForResources` returns.
- **Rationale**: the engine marshals the result to bytes before it returns
  (`json.Marshal(result)` then `cache.Set`). Annotating afterwards cannot
  reach a stored entry, and a cached entry is read without the fields and
  annotated like a fresh one. `/recs-v4` stays as it is (FR-004). The web
  item endpoint marshals `engine.Recommendation`, so it carries the same
  fields without a second type.
- **Dismissal snapshots**: `NewRecommendationSnapshot` copies selected
  fields into `config.LastKnownRecommendation`, so `dismissed.json` never
  stores a URN or location. `--include-dismissed` entries are rebuilt from
  that record and then annotated, because the annotation runs after
  `mergeDismissedRecommendations`.

## R3. CLI JSON shape

- **Decision**: `recommendationJSON` gains `urn`, `location`
  (`sourcepos.Location`, which already has the `file`, `line`, and
  `column` tags Overview uses), and `action_detail`. The action detail is
  a new snake_case mirror of `engine.RecommendationActionDetail`
  (data-model.md). NDJSON reuses `newRecommendationJSON`, so both formats
  change together.
- **Rationale**: the existing JSON is snake_case, and new keys must match
  it. Reusing `sourcepos.Location` keeps `location` byte-identical to
  Overview's.

## R4. CLI wiring

- **Decision**: `loadRecommendationsResources` returns the snapshot from
  `loadProjectedInventory`, which is nil for Terraform input.
  `executeCostRecommendations` calls the locator after the dismissed merge
  and before `buildRecommendationsView`. A locator error is logged at warn
  and the output continues without locations, because a location is never
  required to report a recommendation.
- **Test seam**: `openRecommendationPlugins = openPlugins` (the pattern
  `openDismissPlugins` already uses). A command-level test can then run
  the real `RunE` with an in-process fake client. The recorder plugin
  declines every `Supports` call, so no in-repo plugin process returns
  recommendations.

## R5. Web hook and UX

- **Decision**: `webData.recommendations` calls
  `d.snapshot.LocateRecommendations` after the dismissed merge when
  `d.snapshot` is set and the source is not Terraform. A Terraform web root
  still has a snapshot (`UseProjectDir`) whose rows hold Terraform addresses
  in the URN field. Locating there would set `urn` to an address, while the
  CLI sets nothing for Terraform input (nil snapshot), which breaks SC-006. `handleRecommendationItem` adds `declaredAt` and
  `declaredAtNote` from a viewmodel function shared with Overview. The
  Overview detail's logic moves into
  `viewmodel.DeclaredAtDisplay(loc, resolved)`, so both views print the
  same strings. `Session.LocationsUnresolved` supplies `resolved`.
- **Frontend**: Overview's `declaredAtValue` and `declaredAtTerm` move to
  `static/declared-at.js`, which imports only `app.js`'s `el`, like
  `spot.js`. `overview.js` and `recommendations.js` both import it. The
  Recommendations dialog adds the row after "Resource". The frontend
  harness link list gains the new module.
- **Rationale**: the browser formats nothing, and one helper keeps the
  label, help text, and path wrapping identical.

## R6. Embedded playbook and skill

- **Decision**: the playbook is `internal/cli/playbooks/implement-recommendations.md`,
  embedded by `internal/cli/mcp_playbook.go`. The skill copy is
  `agent-skills/implement-recommendations/references/playbook.md`,
  byte-identical and test-enforced. `SKILL.md` holds the front matter, the
  install line, the required-CLI line, and a pointer that says to follow
  `references/playbook.md`.
- **Rationale**: `go:embed` cannot reach `../../agent-skills`. A
  byte-for-byte comparison is the same drift guard as
  `TestVendoredViewerFixturesMatch`.
- **Required CLI line**: `TestCostSkillsDeclareSupportedVersion` requires a
  version no newer than the last release (`0.5.15`), and the repo rule is
  that a declared version names a release that exists. The skill declares
  `v0.5.15`. The playbook already covers a missing `location` or
  `action_detail` (it asks, or reports and skips), which is what an older
  CLI produces. The line is bumped after the release, as for `cost-check`.
- **Archive**: built with `zip -X` from `agent-skills/` with the entries
  `implement-recommendations/SKILL.md` and
  `implement-recommendations/references/playbook.md`, and checked by the
  existing archive test, extended to the new skill.

## R7. MCP prompt, resource, and instructions

- **ax-go rules (checked in v0.10.0 `internal/schema/declarations.go`)**:
  - Prompt and argument names allow `[A-Za-z0-9_.-]`, so `plan_path` and
    `min_monthly_savings` pass.
  - A resource URI needs a scheme and no whitespace, so
    `finfocus://skills/implement-recommendations` passes.
  - Every `{{name}}` in the template must be a declared argument, or the
    declaration fails as `undeclared_placeholder`. The template therefore
    holds no other double-brace text.
  - Content is capped at 1 MiB, and the template at 64 KiB.

- **Decision**: `declareImplementRecommendations(cmd)` runs in
  `NewCostRecommendationsCmd`. It calls `ax.DeclarePrompt` and
  `ax.DeclareResource` and discards the error, as the repo already does for
  `ax.DeclareFlagEnum`. A panic would crash every invocation. A unit test
  builds the real command and asserts that both declarations are present
  and valid, so a rejected declaration fails CI instead. The
  template is a short message that names the resource URI and lists the
  four `{{arg}}` placeholders (ax-go renders an absent optional argument
  as empty text).
- **Instructions**: a package constant, applied through one
  `mcpOptions(ver)` helper in both `newMCPServerCmd` (`mcp.NewCommand`,
  which covers stdio and HTTP) and `mcpServeFunc` (`--mcp`). The text is
  a few hundred bytes, far under the 8 KiB cap.
- **Rationale**: a declaration on the command that owns the workflow keeps
  `__schema` truthful. One options helper makes it impossible for the two
  entry points to diverge.
- **Alternative rejected**: declaring on the root command. Then the prompt
  would not sit with the command it drives.

## R7a. JSON output is not truncated

`--output json` returns every recommendation. The "top 5" default is the
table summary only. `paginateRecommendations` slices only when `--limit`,
`--page`, `--page-size`, or `--offset` is set. The playbook passes `--limit`
only when the prompt's `limit` argument is set.

## R8. Tests

- Unit (`internal/engine`): `LocateRecommendations` table test with a URN
  hit, a cloud-ID hit, no hit, a duplicate cloud ID, an empty ID, a
  deleting row, a URN taking precedence over a colliding cloud ID, and an
  original row's location not being aliased.
- Unit (`internal/stackload`): the locator over the `testdata/sourcepos`
  fixtures (state and preview) matches `expected.json`. A preview-updated
  resource gets the preview location.
- Unit (`internal/cli`):
  - JSON and NDJSON rendering of `urn`, `location`, and every
    `action_detail` kind.
  - The full `cost recommendations --output json` command through the
    fake-client seam.
  - Declarations are valid and render. The instructions are within the
    cap, on both options paths.
  - The playbook drift test, the archive test, and live flags and JSON
    fields.
- Integration (`test/integration/mcp_server_test.go`, real binary):
  `initialize` instructions, `prompts/list`, `prompts/get` with no
  arguments, with all of them, and with an undeclared one, and
  `resources/read`, on `mcp-server` and `--mcp`. One HTTP-transport case
  covers instructions and `prompts/list`.
- Web: a `webData` test that a Terraform source is not located. A handler test that `/api/recommendations/item` carries `urn`,
  `location`, and `declaredAt` or `declaredAtNote`. A parity test that the
  CLI and web locations are equal. A frontend test for the dialog row.
- Goldens: `__schema` goldens and `schema-root.golden.json`, regenerated
  with `UPDATE_GOLDEN=1` and reviewed.

## R9. End-to-end check (SC-004)

- Preview-only against `../finfocus-demo` (stack `dev`): run
  `cost recommendations --output json`, edit the one rightsizing target
  locally, run `pulumi preview --json` and
  `cost projected --pulumi-json`, then revert. Never run `up`, `destroy`,
  or `refresh`, and never commit `Pulumi.dev.yaml`. If no installed plugin
  returns a rightsizing recommendation for the demo stack, record that
  verdict in the PR rather than fabricate one.
