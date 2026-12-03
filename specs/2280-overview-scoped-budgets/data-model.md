# Data Model: Scoped Budgets in Overview

No persisted state changes. Two in-memory types gain one field each, and the
overview JSON `budgets` entry gains one optional field.

## Budget entry (`pbc.Budget`, built in `internal/engine`)

One per configured scope when plugins return no budgets.

| Field | Global | Provider | Tag | Type |
| --- | --- | --- | --- | --- |
| `Id` | `config-global` | `config-provider-<key>` | `config-tag-<selector>` | `config-type-<type>` |
| `Name` | `Global Budget` | `Provider: <key>` | `Tag: <selector>` | `Type: <type>` |
| `Source` | `config` | `config` | `config` | `config` |
| `Metadata["scope"]` | `global` | `provider:<key>` | `tag:<selector>` | `type:<type>` |
| `Amount` | limit, currency | same | same | same |
| `Status` | spend, percentage, forecast, health as evaluated | same | same | same |
| `Thresholds` | from the scope's alerts, defaults when none | same | same | same |

- `<key>`, `<selector>`, and `<type>` are the config keys as written
  (`ScopedBudgetStatus.ScopeKey`).
- `Status.Health` is `ScopedBudgetStatus.Health`, never recomputed.
- Order: `ScopedBudgetResult.AllScopes()`.

## `engine.BudgetResult`

| Field | Change | Meaning |
| --- | --- | --- |
| `Budgets` | unchanged type | Entries to show, after the scope selection |
| `Summary` | unchanged type | Computed over every configured scope, before the selection; `OverallHealth` is the worst case |
| `Headline` | **new** `*pbc.Budget` | The entry whose spend and limit the footer shows. Set to the global entry for scoped config results, even when the selection hides it. Nil: the footer sums `Budgets`, as today |
| `Errors` | unchanged | |

## `engine.BudgetHealthResult` (JSON `budgets[]` entry)

| JSON field | Change | Value |
| --- | --- | --- |
| `budgetID`, `budgetName`, `provider`, `health`, `utilization`, `forecasted`, `currency`, `limit`, `currentSpend` | unchanged | as today |
| `scope` | **new**, omitted when empty | `Metadata["scope"]` of a `config` budget; never set for a plugin budget |

## `cli.BudgetScopeFilter`

| Member | Change | Meaning |
| --- | --- | --- |
| `Includes(*engine.ScopedBudgetStatus) bool` | **new** method | `global`: `ShowGlobal`. `provider`: `ShowProvider` and (no `ProviderFilter`, or the key is in it, case-insensitive). `tag` and `type`: the same with `ShowTag`/`TagFilter` and `ShowType`/`TypeFilter` |

Fields and `NewBudgetScopeFilter` parsing are unchanged.

## Validation and state

- No new validation: `config.BudgetsConfig` already requires a global budget
  when scoped budgets exist (`ErrGlobalBudgetRequired`).
- Re-evaluation: the pipeline rebuilds the result whenever the row set grows
  (`RefreshFallbackBudget`); a result is never mutated after it is published.
