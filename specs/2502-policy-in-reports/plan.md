# Implementation Plan: Policy results in cost reports

**Branch**: `issue-2502` | **Date**: 2026-12-30 | **Spec**: [spec.md](./spec.md)

## Summary

`CheckPolicies` splits into pricing and evaluation. The evaluation half also keeps
each resource's outcomes. `cost projected` calls that half with the prices its
diff already holds. Overview (stories 2 and 3) calls the same half with its rows'
prices in a second pull request.

## Technical Context

**Language/Version**: Go, as pinned in `go.mod`
**Primary Dependencies**: finfocus-spec `PolicySourceService` v0.8.9 (no change)
**Storage**: none. Policy results are never cached or stored
**Testing**: testify, in-process plugin fakes, and the real tag-policy plugin
**Target Platform**: Linux, macOS, Windows
**Project Type**: CLI and local web dashboard
**Performance Goals**: no extra pricing calls, and one evaluation per source
**Constraints**: byte-identical output without a policy source, and at most 60
seconds of waiting for all sources together
**Scale/Scope**: inventories of thousands of resources, in batches of 100

## Constitution Check

| Principle | Result |
| --- | --- |
| I. Plugin-first | Pass. Rules stay in the plugin |
| II. Tests first | Pass. Each story's tests come before its code |
| III. Cross-platform | Pass. No platform-specific code |
| IV. Documentation | Pass. The guide and the specs change with the code |
| V. Protocol stability | Pass. No protocol change |
| VI. Completeness | Pass. Story 1 is complete by itself |
| VII. Web parity | Pass when story 3 merges. #2502 stays open until then |
| Persistence | Pass. Nothing is stored |

## Design

- `internal/engine/policy.go`: `(*PolicyReport).evaluate` builds the redacted
  descriptors, asks every source, and adds the answers. `CheckPolicies` prices
  and then calls it. Sources are asked at the same time, so one that hangs does
  not use up the time of another.
- `internal/engine/policy_outcome.go` (new): `PolicyOutcome`, `ResourcePolicy`,
  the status rule of FR-005, and the text for each status.
- `internal/engine/policy_diff.go` (new): `Engine.WithPolicySources` and
  `attachPolicies`. `GetProjectedCostDiff` calls it next to
  `attachPricingExplanations`, while resource, price and entry indexes still
  match. Without sources it returns at once.
- `internal/engine/policy_render.go` (new): the rule table, which `policy check`
  also uses, and the failure list.
- `internal/engine/diff_types.go`, `diff_render.go`: the Policy column, the
  summary, and the JSON fields.
- `internal/cli/cost_projected.go`: passes `policySources(clients)` to the engine.

## Project Structure

```text
internal/engine/   evaluation, outcomes, diff attachment, rendering
internal/cli/      source selection for cost projected
docs/src/content/docs/guides/policy-check.md
specs/2502-policy-in-reports/
```

## Delivery

1. Pull request 1: story 1 (`cost projected`).
2. Pull request 2: stories 2 and 3 (`overview` in the terminal and on the web).
   It closes #2502 and #2754.
