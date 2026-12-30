# Specification Quality Checklist: Cost Blame — Deployment and Code Attribution for Cloud Spend Inflections

**Purpose**: Validate specification completeness and quality before proceeding to planning  
**Created**: 2026-12-29  
**Feature**: [spec.md](../spec.md)

## Content Quality

- [x] No implementation details (languages, frameworks, APIs)
- [x] Focused on user value and business needs
- [x] Written for non-technical stakeholders
- [x] All mandatory sections completed

## Requirement Completeness

- [x] No [NEEDS CLARIFICATION] markers remain
- [x] Requirements are testable and unambiguous
- [x] Success criteria are measurable
- [x] Success criteria are technology-agnostic (no implementation details)
- [x] All acceptance scenarios are defined
- [x] Edge cases are identified
- [x] Scope is clearly bounded
- [x] Dependencies and assumptions identified

## Feature Readiness

- [x] All functional requirements have clear acceptance criteria
- [x] User scenarios cover primary flows
- [x] Feature meets measurable outcomes defined in Success Criteria
- [x] No implementation details leak into specification

## Web Parity

- [x] The spec has a Web UI Fit section with disposition, web data, layout fit, additions, and render evidence
- [x] The HTTP contract names every Go method the hook calls, by package
- [x] Every value the dashboard shows has a server-built display string in the data model
- [x] Tasks cover the hook, its tests, and Playwright render checks on a populated stack
- [x] A task files one UX-only `web-ui` follow-up issue, with its scope in the spec

## Notes

- Re-validated on 2026-12-29 after architecture review and second clarification pass (21/21 passing):
  - Covers 3 prioritized, independently testable user stories: P1 direct deployment & declaration attribution, P2 indirect dependency-graph candidate attribution (up to 6 hops across zero-dependent, zero-cost connectors), and P2 Web Parity & MCP tool (with VS Code extension UI explicitly deferred to a post-release follow-up issue in Out of Scope).
  - Settled billing window (`SettledCutoff`), provenance isolation (`billed` vs. `estimated` vs. `unknown`), gaps-not-`$0` with positive lifecycle proof, safe `changedInputs` names + `unverified_update_in_window`, true 48-hour correlation window, `--from`/`--to` + `cost.history.pulumi_cloud.enabled` parity, Anomalies modal detail dialog mechanics, and compiled-runtime (`Node.js`) + YAML render verification are all explicitly specified.
