# Bugbot review rules

Flag bugs in rendered output and in the live demo contract. Leave Markdown
formatting, naming, and comment style alone. markdownlint owns the formatting.

Mixed currencies are out of scope. The provider bills a stack in one currency.
Do not report a finding whose only failure needs two currencies in one result.

## Untested output

A user-visible change needs a test that reads the rendered output. A test of
the helper that builds the value is not enough. Name the missing assertion.

- Flag a change to CLI table text, JSON, NDJSON, stderr messages, TUI views,
  web display strings, or exit codes when no test in the diff reads that
  output.
- Flag a TUI view change that only uses `assert.Contains`. The golden under
  `internal/tui` has to change with the view, or an existing golden assertion
  has to cover the new text.
- Flag a new command whose `--output` selects a format when
  `outputFormatCases` in `internal/cli/output_validation_test.go` does not
  list it. A flag that is a file path belongs in `outputIsNotAFormat`.
- Flag a hand edit under `docs/src/content/docs/reference/cli/`. `make docs-cli`
  generates those pages from help text. A new command also needs a link in
  `reference/cli-commands.md`.
- Flag a new required overview JSON field that is missing from
  `packages/vscode-finfocus/contract/overview-fields.json`.
- Flag a new root flag that leaves `internal/cli/testdata/schema-root.golden.json`
  unchanged.
- Flag a new command that is neither added to
  `internal/cli/testdata/mcp/tools.golden` nor excluded on purpose.
- Flag a golden rewrite with no behavior change in the same diff, and a
  rendered-output change whose golden stays stale.
- Flag JSON or NDJSON stdout that gains a log line, a progress line, or a
  timing line. Those go to stderr. `analyzer serve` prints only the port on
  stdout.
- Flag `fmt.Printf` used for command output. Commands print with `cmd.Printf`.
- Flag the browser, `internal/webui` static scripts, or the VS Code extension
  formatting money, a period, or a status. They show display strings from Go
  (`internal/viewmodel`). The extension writes resource text with
  `textContent` or `MarkdownString.appendText`.
- Flag a web view change with no frontend test that reads the rendered text.
- Flag a budget-notification change that writes stdout or changes the exit
  code. Notifications are stderr only.
- Flag a skill-visible flag or JSON field change that does not update
  `internal/cli/cost_skills_test.go`.

## Output contracts

These are the shapes consumers already parse. Flag a rename, a removal, or a
change of meaning unless the diff has both:

- A test that renders the document, and
- Compatibility for existing consumers: the old field keeps its name and
  meaning, or every affected consumer is updated. The diff updates consumers in
  this repository. The pull request links the change for one in another
  repository, such as finfocus-action.

A test of the producer alone does not show that consumers still work.

- `cost projected --output json` is one object whose only top-level key is
  `finfocus`.
- `finfocus.summary.totalMonthly` and `finfocus.diff.totalAfter` stay the plan
  total. Budgets and exit codes read the plan total.
  `finfocus.stack.totalMonthly` is the separate stack total.
  `finfocus.emptyPlan` depends only on priceable plan resources.
- `finfocus.stack.complete` means state loaded, not that pricing succeeded.
  `finfocus.errors[]` lists failed plugin calls for plan resources, including
  unchanged ones the preview lists. `finfocus.stack.errors[]` lists those for
  unchanged resources added from state. finfocus-action reads both lists.
- `NO_COST_DATA` on a row does not say why it has no price. A type no plugin
  prices and a failed plugin call both carry it, and the row repeats the
  failure only as message text. When only the old side of an update or
  delete has no price, the row has no `error`, `beforeMonthly` is `0`, and
  `beforeError` gives the reason, so `deltaMonthly` and `diff.totalDelta` are
  not the real change. An entry in a list does not prove a missing price
  either: a carbon failure, or a failed plugin that another plugin replaced, is
  listed while the row keeps its price. Flag code that decides from the row or from the list alone.
- Keep `resources[].monthly`, `beforeMonthly`, `deltaMonthly`, `operation`,
  `sustainability`, `beforeSustainability`, `error`, and `beforeError` unless
  the change meets both of those conditions. finfocus-action reads `monthly`, `operation`, and
  `sustainability`. The cost-check hook reads `monthly`, `deltaMonthly`,
  `operation`, `error`, and `beforeError`. The implement-recommendations
  playbook names `deltaMonthly` and `error`.
- `MTDCost` is spend so far. `MonthlyCost` is a full 730-hour month. Do not
  subtract them. The Delta column comes from `CalculateRowDelta`. Totals text
  comes from `OverviewTotals.Display`.
- A `$0` plugin price is a price. `NO_COST_DATA` is not an error code that
  fails the command by itself.

## Demo and the Action

The live demo is `rshade/finfocus-demo`, stack `dev`, deployed in Pulumi
Cloud. [Pull request 1](https://github.com/rshade/finfocus-demo/pull/1) shows
the comment finfocus-action builds from this CLI's JSON. The README image is
`docs/images/demo-pr-comment.png`.

- Flag a test, script, workflow, or doc that runs `pulumi up`, `destroy`, or
  `refresh` against that stack, or that commits its `Pulumi.dev.yaml`.
  Checks are read-only: `stack export` and `preview`.
- Flag a change to projected-cost JSON, recommendation JSON, budget fields,
  or carbon fields the comment shows (monthly cost, budget status, potential
  savings, optimization opportunities, carbon) when no test renders that
  output.
- Flag docs or README copy that says pull requests show every vendor budget.
  Vendor budgets appear in the TUI and the web UI. The Action comment shows
  the `budget-amount` the workflow sets or, when that is unset, the first
  plugin budget and its source.
- Flag copy that says a pull request shows actual cost without saying
  `include-actual-costs` must be `true`. The default is `false`.
- Web Cost reads deployed state plus history. Estimate and Recommendations
  include preview-only creates. Flag a change that makes one of those views
  read the other inventory without a test of the rendered page.
- Do not mention `FINFOCUS_CATALOG_FILE` or `FINFOCUS_GITHUB_API` in user
  docs. They are test seams.

## Leave these alone

- `specs/**` planning docs, `CHANGELOG.md`, and `ROADMAP.md`. release-please
  owns the changelog.
- Generated workflow lock files (`*.lock.yml`).
- A finding that asks for a second currency in one result.
