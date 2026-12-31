# Research: Policy results in cost reports

## Where to evaluate

- **Decision**: inside `GetProjectedCostDiff`, before `splitDiffOrigins`.
- **Rationale**: one index still names a resource, its price and its operation.
- **Alternatives**: matching by ID in the CLI afterwards. Anonymous descriptors
  are valid and IDs can repeat, so a match could be wrong.

## Time limit

- **Decision**: 60 seconds for all sources together in a report, the engine's
  existing query limit. Unanswered resources become unknown. `policy check`
  keeps its limit of 60 seconds per batch.
- **Rationale**: nobody asked for this check, so it must not hold up a report. On a
  large inventory, a limit per batch adds up to many minutes.
- **Alternatives**: no overall limit, or a new setting.

## Logging

- **Decision**: a report logs each unanswered resource at debug level.
  `policy check` keeps its warnings.
- **Rationale**: the report already prints the unknown count. A warning per
  resource would bury the costs when a plugin is down.

## Resources that are checked

- **Decision**: every resource that remains after the plan, including unchanged
  ones. Deletes are left out. A replacement counts once. This is the inventory
  `policy check` uses.
- An internal Pulumi type without a row still counts in the summary, and a failure
  on it is still listed.

## Prices

- **Decision**: the after price of each row, including its billed basis.
- **Known difference**: a preview resource whose references resolve differently
  over the full stack can have another price in `policy check`. FR-009 accepts it.

## Reason text

- **Decision**: a `POLICY FAILURES` section below the table, mandatory first.
- **Rationale**: a line under a row ends a tabwriter column block and shifts the
  columns of the rows after it.
