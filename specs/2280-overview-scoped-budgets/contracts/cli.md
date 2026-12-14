# CLI Contract: `finfocus overview` Budgets

## Flag

`--budget-scope string` (existing; help text unchanged):
"Filter budget scopes to display: global, provider, provider=aws, tag, type
(comma-separated)". Parsed by `NewBudgetScopeFilter`, the parser
`cost projected` uses. It selects which config scopes are shown in JSON, the
TUI, and plain output. It never changes the exit code, `--exit-on-threshold`,
`--exit-code`, or budget notifications, and never filters plugin budgets.

## JSON (`--output json`)

`budgets[]` when plugins return no budgets and scoped budgets are configured,
for the five-budget example and no selection:

```json
[
  {"budgetID": "config-global", "budgetName": "Global Budget", "scope": "global", "provider": "config", "health": "OK", "limit": 500, "currency": "USD"},
  {"budgetID": "config-provider-aws", "budgetName": "Provider: aws", "scope": "provider:aws", "provider": "config", "health": "OK", "limit": 300, "currency": "USD"},
  {"budgetID": "config-provider-azure", "budgetName": "Provider: azure", "scope": "provider:azure", "provider": "config", "health": "OK", "limit": 150, "currency": "USD"},
  {"budgetID": "config-tag-team:platform", "budgetName": "Tag: team:platform", "scope": "tag:team:platform", "provider": "config", "health": "OK", "limit": 100, "currency": "USD"},
  {"budgetID": "config-type-aws:ec2/instance:Instance", "budgetName": "Type: aws:ec2/instance:Instance", "scope": "type:aws:ec2/instance:Instance", "provider": "config", "health": "OK", "limit": 80, "currency": "USD"}
]
```

(`utilization`, `forecasted`, and `currentSpend` omitted above for width.)

- `--budget-scope provider`: the two provider entries only.
- Global-only config: one `config-global` entry with `scope: "global"`.
- Plugin budgets: unchanged entries, no `scope`.
- `budgetDisplay.footerDisplay` / `amountsDisplay`: the global budget's spend
  and limit; `healthDisplay`: the worst case across every configured scope.
- `budgetDisplay.footerNote` (#2378): a short note saying the footer amounts
  are the global budget's and its health covers every scope; empty for a
  single scope and for plugin budgets.
- `budgetDisplay.details[].groupDisplay` (#2378): `Global`, `Providers`,
  `Tags`, or `Types`, when the listed entries span more than one kind; empty
  otherwise and for plugin budgets. The web panel groups entries by it.

## Plain (`--plain`, or a non-terminal session without `--output`)

After the resource table, when a budget is configured and currencies are not
mixed, the BUDGET STATUS block `cost projected` prints: the global box for a
global-only config, or the scoped block (Overall Health, GLOBAL, BY PROVIDER,
BY TAG, BY TYPE, CRITICAL SCOPES, WARNINGS) filtered by `--budget-scope`.
Nothing changes when no budget is configured.

## NDJSON

Unchanged: no budget data.

## Exit codes

Unchanged. `--exit-on-threshold` evaluates every configured scope whatever
`--budget-scope` selects.
