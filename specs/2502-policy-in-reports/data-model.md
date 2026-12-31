# Data model: Policy results in cost reports

## PolicyOutcome

| Field | Rule |
| --- | --- |
| `source` | Plugin name. Always set |
| `ruleId` | Omitted when the source gave no usable answer |
| `outcome` | `pass`, `fail`, `not_applicable` or `unknown` |
| `severity` | `advisory` or `mandatory`. Set only on `fail` |
| `message` | The plugin's text. Omitted when empty |

## ResourcePolicy

| Field | Rule |
| --- | --- |
| `status` | The worst outcome: `mandatory_failure`, `advisory_failure`, `unknown`, `pass`, `not_applicable` |
| `outcomes` | Never null. Empty when no rule answered |

An answer that lost some outcomes also gets an `unknown` outcome, so it never
reads as a pass. A resource being deleted has no `ResourcePolicy`.

## PolicyReport

Unchanged JSON. It gains unexported per-resource outcomes and failures.
