---
name: implement-recommendations
description: >
  Apply FinFocus cost recommendations to a Pulumi program. Fetches
  recommendations as JSON, finds the declaration of each resource from the
  reported location, checks the change with a preview, edits only what the
  recommendation names, and verifies the savings with a projected cost. Never
  deploys, dismisses, snoozes, or commits. Use when acting on cost
  recommendations, rightsizing resources from FinFocus output, or turning
  savings suggestions into code changes. Triggers on: "implement
  recommendations", "apply cost recommendations", "rightsize from finfocus",
  "act on savings recommendations".
---
<!-- Copyright 2025-2026 Richard Shade. Licensed under Apache-2.0. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# Implement Recommendations

Turn `finfocus cost recommendations` output into reviewed edits to a Pulumi
program, one recommendation at a time.

Install: `npx skills add rshade/finfocus -s implement-recommendations`.

**Required CLI: finfocus v0.5.15 or newer.** Update this line with the
release the skill was last run against. Releases before the one that adds
`location` and `action_detail` to the JSON omit those keys; the playbook
then asks the user or reports and skips each recommendation.

Follow [references/playbook.md](references/playbook.md) step by step. The
FinFocus MCP server serves the same text as the
`finfocus://skills/implement-recommendations` resource.
