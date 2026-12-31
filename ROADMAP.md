# FinFocus Strategic Roadmap

This roadmap maps 1:1 with tracked work in GitHub Issues. It outlines the
evolution of `finfocus` while strictly adhering to the technical
guardrails in `CONTEXT.md`.

## Table of Contents

- [Immediate Focus (v0.5.21 Bug-Fix Release)](#immediate-focus-v0521-bug-fix-release)
- [Near-Term Vision (Forecasting & Profiles)](#near-term-vision-forecasting--profiles)
- [Future Vision (Later)](#future-vision-later---notifications-integrations--backlog)
- [Completed Milestones](#completed-milestones)
- [Cross-Repository Feature Matrix](#cross-repository-feature-matrix)
- [Boundary Safeguards](#boundary-safeguards)

## Immediate Focus (v0.5.21 Bug-Fix Release)

*v0.5.20 is the latest release (2026-12-31, features). v0.5.21 (bug fixes) is
next and is listed first under Near-Term Vision, then v0.5.23 and v0.5.25 (bug
fixes) and v0.5.22, v0.5.24, v0.5.26, v0.5.28, v0.5.30, and v0.5.32
(features). Milestones after v0.5.20 hold at most five issues. Every open
issue below names its milestone. The Future Enhancements milestone holds
nice-to-have work and items that wait on demand or a decision.*

## Near-Term Vision (Forecasting & Profiles)

- [ ] **v0.5.21 Bug-Fix Run**
  - [ ] Print no percentage for a budget that has no alerts
        ([#2730](https://github.com/rshade/finfocus/issues/2730)) [S]
        *v0.5.21 milestone*
  - [ ] Keep the stored total when a collect is incomplete for a shared URN
        ([#2749](https://github.com/rshade/finfocus/issues/2749)) [M]
        *v0.5.21 milestone*
  - [ ] Count a shared bill once when one record has no ARN
        ([#2750](https://github.com/rshade/finfocus/issues/2750)) [S]
        *v0.5.21 milestone*
  - [ ] Stop a project's config from deleting history outside the project
        ([#2765](https://github.com/rshade/finfocus/issues/2765)) [M]
        *v0.5.21 milestone*
- [ ] **Cost Time Machine: Keep the Bills** *(Cost Explorer drops per-resource
      daily data after 14 days. Collected bills are no longer replaced by estimates since
      #2686 in v0.5.19. Moving them between machines, #2691 and #2692, is
      under Future Vision)*
  - [ ] Use stored bills for days a plugin can only estimate
        ([#2689](https://github.com/rshade/finfocus/issues/2689)) [L]
        *v0.5.32 milestone. Unblocked: #2688 closed. Works best with
        [aws-ce issue 155](https://github.com/rshade/finfocus-plugin-aws-ce/issues/155)*
- [ ] **Overview Accuracy**
  - [ ] Mark actual cost that a plugin estimated
        ([#2608](https://github.com/rshade/finfocus/issues/2608)) [M]
        *v0.5.22 milestone. The mark shipped in v0.5.18; the check on the
        deployed demo stack while the billing plugin refuses is left*
- [ ] **Shift-Left Quick Wins** *(filed from the 2026-11-16 brainstorm, ideas
      3 and 7 in Future Vision; #2175 shipped 2026-11-16)*
  - [ ] Compare the cost of two stacks of one project
        ([#2174](https://github.com/rshade/finfocus/issues/2174)) [L]
        *v0.5.32 milestone. `cost compare` and its web endpoint shipped in
        v0.5.18 and the dashboard page (#2647) in v0.5.19; the Spec Kit folder
        is left*
- [ ] **Editor & Web Follow-ups**
  - [ ] VS Code extension: owner checks, release confirmation, and
        Windows/.NET locations
        ([#2267](https://github.com/rshade/finfocus/issues/2267)) [L]
        *Future Enhancements milestone. Only owner checks are left: assistive technology,
        other editors, and remote setups*
- [ ] **ITAM & Lifecycle Cost** *(from the 2026-12-03 ITAM and lifecycle
      brainstorm. Support-lifecycle price jumps (#2387) shipped in v0.5.16 and
      the asset register (#2385) in v0.5.18, and license headroom (#2393) in
      v0.5.20)*
  - [ ] Epic: ITAM and lifecycle cost
        ([#2384](https://github.com/rshade/finfocus/issues/2384)) [L]
        *v0.5.28 milestone. Every core, spec, and finfocus-action piece is
        closed. Three Flexera pieces are left:
        [flexera issue 44](https://github.com/rshade/finfocus-plugin-flexera/issues/44),
        [flexera issue 46](https://github.com/rshade/finfocus-plugin-flexera/issues/46),
        and
        [flexera issue 45](https://github.com/rshade/finfocus-plugin-flexera/issues/45),
        which is blocked*
  - *Cross-Repo Phase 1, shipped:* extended support from an explicit tag in
    [aws-public issue 510](https://github.com/rshade/finfocus-plugin-aws-public/issues/510), declared license
    model in [aws-public issue 511](https://github.com/rshade/finfocus-plugin-aws-public/issues/511), SQL Azure
    Hybrid Benefit in [azure-public issue 119](https://github.com/rshade/finfocus-plugin-azure-public/issues/119),
    and 3-year commitment terms in
    [aws-ce issue 120](https://github.com/rshade/finfocus-plugin-aws-ce/issues/120).
    Billing and asset-management plugins research lifecycle dates and
    license positions in their own roadmaps.
  - *Phase 2 (spec), shipped in finfocus-spec v0.8.0:*
    [finfocus-spec issue 691](https://github.com/rshade/finfocus-spec/issues/691) decided where
    support dates live, then [finfocus-spec issue 692](https://github.com/rshade/finfocus-spec/issues/692)
    (support lifecycle), [finfocus-spec issue 693](https://github.com/rshade/finfocus-spec/issues/693) (license
    model and entitlements), and [finfocus-spec issue 694](https://github.com/rshade/finfocus-spec/issues/694)
    (scoring context).
- [ ] **Kubernetes Cost Allocation — Usage & Pricing**
  - *Cross-Repo:* spot pricing for EC2 nodes was tracked in
    [finfocus-plugin-aws-ce issue 56](https://github.com/rshade/finfocus-plugin-aws-ce/issues/56)
    (moved from finfocus-plugin-aws-public). Core spot savings (#1838)
    shipped 2026-11-03 and reads the on-demand equivalent from whichever
    plugin supplies it. The Prometheus usage source (#1529) shipped
    2026-10-06.
- [x] **Azure Resource Resolution — Sparse-SKU Pre-Flight** *(decided in
      #1610)*
  - *Decision:* a projected resource with `ref.*` tags and an empty SKU uses
    `pluginsdk.ValidateProjectedCostRequestLenient` instead of failing closed
    on SKU, so plugins see the dotted tags from #1608.
  - *Transferred:* the per-type Azure SKU table (was #1609) moved to
    [finfocus-plugin-azure-public issue 69](https://github.com/rshade/finfocus-plugin-azure-public/issues/69).
    It conflicted with the "Baked-in Provider Logic" boundary in
    `CONTEXT.md` and duplicated vocabulary the plugin already owns.

## Future Vision (Later - Notifications, Integrations & Backlog)

- [ ] Per-policy enforcement config, so `cost-threshold` can block a deploy
      ([#2191](https://github.com/rshade/finfocus/issues/2191)) [M]
      *Future Enhancements milestone*
- [ ] Opt-in performance telemetry for plugin calls: document the existing
      OTLP path, add a local summary
      ([#2448](https://github.com/rshade/finfocus/issues/2448)) [L]
      *Future Enhancements milestone. Gated on whether the constitution allows
      opt-in telemetry. The docs and verification step can go first*
- [ ] **Docs Prose Lint — Remaining Vale Rules** *(the smaller rules are
      back on; these are the large ones left)*
  - [ ] Satisfy Google.Acronyms and re-enable it
        ([#2226](https://github.com/rshade/finfocus/issues/2226)) [L]
        *Future Enhancements milestone*
  - [ ] Satisfy Google.Parens and re-enable it
        ([#2227](https://github.com/rshade/finfocus/issues/2227)) [L]
        *Future Enhancements milestone*
  - [ ] Satisfy Google.Colons and re-enable it
        ([#2228](https://github.com/rshade/finfocus/issues/2228)) [L]
        *Future Enhancements milestone*
  - [ ] Satisfy Google.Headings and re-enable it
        ([#2229](https://github.com/rshade/finfocus/issues/2229)) [L]
        *Future Enhancements milestone*
  - [ ] Restore the Microsoft Vale style and per-directory sections
        ([#2232](https://github.com/rshade/finfocus/issues/2232)) [L]
        *Future Enhancements milestone*
- [ ] **Docs & CI Tooling**
  - [ ] `finfocus docs search` and `get`, exposed through `finfocus mcp`
        ([#2184](https://github.com/rshade/finfocus/issues/2184)) [M]
        *v0.5.28 milestone*
- [ ] **External Notifications** *(Slack and webhook shipped in #220; email
      #1702 and PagerDuty #1703 shipped 2026-11-19 and 2026-11-20)*
  - [ ] Attach cost estimates to ServiceNow change requests
        ([#2380](https://github.com/rshade/finfocus/issues/2380)) [L]
        *Future Enhancements milestone. ITIL change enablement. Needs a
        change-estimate event beside budget alerts, and a `CONTEXT.md` exception
        for opt-in output delivery*
- [ ] Optional: what-if estimate mode priced as spot
      ([#1841](https://github.com/rshade/finfocus/issues/1841)) [M]
      *Future Enhancements milestone. Left the Spot Market Advisor epic (#367)
      when it closed 2026-11-11. Decide whether spot recommendations (#1839)
      already cover it.*
- [ ] **Markdown "Cost-Change" Report & CI/CD Bridge**
  - *Objective*: Enable automated PR feedback by providing a Git-native
    visualization of cost deltas.
  - *Technical Approach*: Implement a new `OutputFormatter` that translates
    `CostResult` maps into GFM (GitHub Flavored Markdown) using collapsible
    `<details>` tags for per-resource breakdowns.
  - *Anti-Guess Boundary*: The engine MUST NOT calculate the delta itself if
    it isn't already provided by the input source; it strictly formats data
    returned by the orchestration layer.
  - *Success Criteria*: A valid GFM document is generated that renders
    correctly in a GitHub comment using only data from the `CostResult` array.
- [x] **Agent Skills** *(co-located, tool-dependent; `plugin-manage`,
      the last planned skill, shipped 2026-10-19 in #911)*
  - *Format:* Agent Skills spec (SKILL.md + references/), installable via
    `npx skills add rshade/finfocus -s <name>`
  - *Generic cost workflow skills (cost-check, cost-drift, cost-optimize,
    budget-setup) live in
    [rshade/agent-skills](https://github.com/rshade/agent-skills)
    as multi-tool skills — see
    [Split-Tier Placement consensus](https://github.com/rshade/agent-skills/blob/main/PUNCHLIST.md)*
- [x] **Policy Results Next to Cost** *(shipped in v0.5.20: `policy check`
      #2501, `cost projected` and `overview` #2502, and the dashboard #2754)*
  - *Objective*: Show what user-written policy sources report about planned
    resources, weighted by each resource's projected monthly cost.
  - *Boundary*: FinFocus carries policy results; it is not a policy engine.
    The core and the spec ship no rules, policy language, exemptions, or
    remediation advice. Users write policy source plugins, and cost limits
    stay with budgets.
  - [x] `PolicySourceService` for policy source plugins
        ([finfocus-spec issue 707](https://github.com/rshade/finfocus-spec/issues/707)) [M]
        *Shipped in finfocus-spec v0.8.1*
  - *Cross-Repo, shipped:* opt-in support lifecycle rules as policy sources in
    [aws-public issue 538](https://github.com/rshade/finfocus-plugin-aws-public/issues/538) and
    [azure-public issue 126](https://github.com/rshade/finfocus-plugin-azure-public/issues/126)
- [ ] **finfocus-spec v0.7.1 to v0.8.8 Adoption** *(filed 2026-12-18 from the
      contract additions core does not use yet; the #2574 guard keeps a later
      bump from leaving one unclaimed. The SKU Price spike (#2577) sits under
      Cost Coverage Decisions)*
  - [ ] Send the cluster allocation window and selector, and show allocation
        provenance, cost components, and GPU usage
        ([#2569](https://github.com/rshade/finfocus/issues/2569)) [L]
        *Future Enhancements milestone*
  - [ ] Show commitment and regional prices in What-If
        ([#2570](https://github.com/rshade/finfocus/issues/2570)) [M]
        *Future Enhancements milestone*
  - [ ] Scope actual cost to billing accounts and reconcile with FOCUS
        invoices ([#2571](https://github.com/rshade/finfocus/issues/2571)) [L]
        *Future Enhancements milestone*
  - [ ] Show and notify on plugin cost events (`CostEventSourceService`)
        ([#2573](https://github.com/rshade/finfocus/issues/2573)) [L]
        *Future Enhancements milestone*
  - [ ] Show and group cost by owners and virtual tags from ownership-source
        plugins ([#2575](https://github.com/rshade/finfocus/issues/2575)) [L]
        *v0.5.22 milestone. Unblocked: finfocus-spec v0.8.8 shipped
        [finfocus-spec issue 765](https://github.com/rshade/finfocus-spec/issues/765)*
  - [ ] Show cost and carbon per functional unit from unit-cost fields and
        unit-metric sources
        ([#2576](https://github.com/rshade/finfocus/issues/2576)) [L]
        *v0.5.22 milestone. finfocus-spec v0.8.8 shipped
        [finfocus-spec issue 766](https://github.com/rshade/finfocus-spec/issues/766)
        and
        [finfocus-spec issue 767](https://github.com/rshade/finfocus-spec/issues/767).
        Also depends on #2497*
- [ ] **Kubernetes Cost Allocation — Additional Usage Sources**
  - [ ] Datadog usage source plugin
        ([#1530](https://github.com/rshade/finfocus/issues/1530)) [L]
        *Future Enhancements milestone*
  - *Transferred:* the OpenCost plugin returning pre-allocated rows (was
    #1531) now lives in
    [finfocus-plugin-opencost issue 48](https://github.com/rshade/finfocus-plugin-opencost/issues/48)
- [ ] **Encrypted Support Bundles**
  - [ ] `finfocus support` command for encrypted support bundles
        ([#1981](https://github.com/rshade/finfocus/issues/1981)) [L]
        *v0.5.28 milestone*
  - [ ] Encrypt support bundles to an embedded maintainer public key
        ([#1983](https://github.com/rshade/finfocus/issues/1983)) [M]
        *v0.5.28 milestone*
  - [ ] Opt-in upload of encrypted support bundles
        ([#1984](https://github.com/rshade/finfocus/issues/1984)) [L]
        *Future Enhancements milestone*
- [ ] **Cost Time Machine: Share the Bills**
  - [ ] Export daily actuals with `cost history export-daily`
        ([#2691](https://github.com/rshade/finfocus/issues/2691)) [M]
        *v0.5.24 milestone. Unblocked: #2687 closed*
  - [ ] Merge an export into the local store with `cost history import-daily`
        ([#2692](https://github.com/rshade/finfocus/issues/2692)) [M]
        *v0.5.24 milestone. Waits on #2691*
  - [ ] Choose the billed days to save from the plugin's `BilledCoverage`
        ([#2757](https://github.com/rshade/finfocus/issues/2757)) [M]
        *v0.5.24 milestone. Unblocked: #2688 closed*
  - [ ] Keep resource history in one file per stack
        ([#2766](https://github.com/rshade/finfocus/issues/2766)) [L]
        *v0.5.24 milestone. After #2765*
- [ ] **Cost Anomaly Detection**
  - [ ] Robust-median method on `cost anomalies`
        ([#1863](https://github.com/rshade/finfocus/issues/1863)) [M]
        *v0.5.22 milestone. Unblocked: `cost anomalies` (#1590) and the daily
        series (#1862) shipped 2026-10-31 and 2026-11-02. Plugin-reported
        anomalies (#2379) shipped in v0.5.16*
- [ ] **Carbon — One Source for Every Cloud** *(`plugins/carbon` owns carbon
      for every cloud and every cost plugin; see `specs/631-carbon-plugin/`)*
  - [ ] Epic: one carbon source for every cloud and every cost plugin
        ([#2509](https://github.com/rshade/finfocus/issues/2509)) [L]
        *v0.5.26 milestone*
  - [ ] Decide which estimate wins when a pricing plugin also reports carbon
        ([#2510](https://github.com/rshade/finfocus/issues/2510)) [S]
        *v0.5.26 milestone*
  - [ ] Cover every EC2 instance type in the CCF dataset
        ([#2511](https://github.com/rshade/finfocus/issues/2511)) [M]
        *v0.5.26 milestone. Replaces #2386, closed as not planned*
  - [ ] Estimate Azure and GCP virtual machines from the CCF dataset
        ([#2512](https://github.com/rshade/finfocus/issues/2512)) [M]
        *v0.5.26 milestone*
  - [ ] Estimate carbon for actual-cost rows
        ([#2513](https://github.com/rshade/finfocus/issues/2513)) [L]
        *v0.5.26 milestone*
- [ ] **Cost Coverage Decisions** *(spikes: the deliverable is a decision)*
  - [ ] Decide where the aws-ce account and service forecast appears in the
        CLI, TUI, and web UI
        ([#2497](https://github.com/rshade/finfocus/issues/2497)) [M]
        *v0.5.22 milestone. Cross-Repo: the plugin already answers it; no
        command can ask*
  - [ ] Attribute AI spend to existing Pulumi resources when billing can be
        matched. Otherwise show explicitly mapped spend under the stack,
        outside resource totals. Count each charge once.
        ([#2650](https://github.com/rshade/finfocus/issues/2650)) [L]
        *v0.5.24 milestone. Implements the
        [decision in #2381](https://github.com/rshade/finfocus/issues/2381)
        (options 2 and 4). Unblocked: finfocus-spec v0.8.8 shipped
        [scoped costs](https://github.com/rshade/finfocus-spec/issues/724)*
  - [ ] Decide whether Kubernetes and spot-automation platforms need their
        own plugin, or billing data already covers them
        ([#2382](https://github.com/rshade/finfocus/issues/2382))
        *Future Enhancements milestone*
  - [ ] Decide what core shows from the FOCUS SKU Price dataset
        (`GetSkuPrices`)
        ([#2577](https://github.com/rshade/finfocus/issues/2577))
        *Future Enhancements milestone. finfocus-spec v0.8.8 shipped the
        contract
        ([finfocus-spec issue 768](https://github.com/rshade/finfocus-spec/issues/768)),
        so the decision can be made*
- [x] **ITAM & Lifecycle Cost — Phase 3** *(the epic is under Near-Term
      Vision; the spec fields shipped in finfocus-spec v0.8.0, and the core
      items in v0.5.18 and v0.5.20)*
  - *Moved:* the lifecycle rule (was #2391) is now an opt-in policy source in
    [aws-public issue 538](https://github.com/rshade/finfocus-plugin-aws-public/issues/538); the AKS
    counterpart is
    [azure-public issue 126](https://github.com/rshade/finfocus-plugin-azure-public/issues/126)
  - *Waiting for data:* license headroom (#2393) shipped, but no plugin
    supplies entitlements yet. The spike in
    [flexera issue 43](https://github.com/rshade/finfocus-plugin-flexera/issues/43)
    was parked: the typed license APIs have no product field.
  - *Cross-Repo Phase 3, shipped:* support lifecycle and upgrade recommendations in
    [aws-public issue 512](https://github.com/rshade/finfocus-plugin-aws-public/issues/512) and
    [aws-public issue 513](https://github.com/rshade/finfocus-plugin-aws-public/issues/513), AKS lifecycle in
    [azure-public issue 120](https://github.com/rshade/finfocus-plugin-azure-public/issues/120), VM series
    upgrades in [azure-public issue 121](https://github.com/rshade/finfocus-plugin-azure-public/issues/121), the PR comment in
    [finfocus-action issue 179](https://github.com/rshade/finfocus-action/issues/179). Billing and
    asset-management plugins supply lifecycle, entitlement, and
    vulnerability data through the same spec fields.
  - *Not filed:* finfocus-plugin-gcp-public is not on GitHub yet; GKE and
    Cloud SQL lifecycle wait for it.
- [ ] **Recommendation Scoring — Jev Plugin Ideas** *(brainstorm 2026-10-01;
      ideas only, no issues or specs yet)*
  - *Placement rule:* Jev stays in `plugins/scorer`. Core and
    [finfocus-spec](https://github.com/rshade/finfocus-spec) get no
    Jev-specific code, names or logic. When an idea needs core or spec work,
    that work is a generic scorer capability any scorer plugin could use.
  - *Cross-cutting question:* each non-recommendation surface (ideas 6 to 9)
    needs either its own spec RPC or one generic "ask yes/no or rating
    questions about these records" RPC. The generic RPC is more powerful but a
    far more open-ended contract. The closed `ScoreSignal` enum and single RPC
    in the spec are the real ceiling on what a scorer can do.
  - [ ] **1. Scores that learn from dismissals** [M] — Send past dismissals
        and their reasons as context, so `false_positive` reflects the team's
        own history (few-shot context, no training).
    - *Placement:* spec gets a generic prior-decisions field on
      `ScoreRecommendationsRequest`; core fills it from the dismissal store
      with the same identifier handling and scrubbing as recommendations; the
      plugin decides how Jev uses it.
    - *Spec status:* finfocus-spec v0.7.7 `GetRecommendationHistory` does not
      cover this. It returns a plugin's own lifecycle events to core (action,
      reason, actor, timestamps); this idea needs core to send prior
      decisions to a scorer, so the request field is still missing.
    - *Open question:* does sending past dismissal reasons to a hosted model
      feel worse, privacy-wise, than sending the recommendations themselves?
  - [ ] **2. Explain scores by breaking the question into parts** [S-M] — Back
        each headline score with three or four narrow yes/no sub-questions
        (prod-tagged, stateful, utilization present, hard to reverse) and show
        the ones that drove it.
    - *Placement:* sub-questions live in the plugin; the spec may get a
      generic optional "contributing factors" field that core renders.
    - *Open question:* do factors travel over the spec as a new field, or
      does the plugin fold them into an existing free-text field?
  - [ ] **3. Triage inbox in the TUI** [M] — A `cost recommendations
        --triage` mode: one recommendation at a time, sorted by `worth_acting`,
        `needs_review` pinned, single keys to dismiss (with reason, feeding
        idea 1), snooze or open.
    - *Placement:* core TUI over generic scores; works with any scorer.
    - *Open question:* is the user a person clearing a weekly backlog or an
      agent over MCP? The UX differs.
  - [ ] **4. Cost preview before enabling** [S] — Extend `--scoring-dry-run`
        from what would be sent to what it would cost ("47 recommendations,
        about 21k tokens, about $0.001").
    - *Placement:* the plugin knows its price; spec gets a generic optional
      cost estimate the scorer can report; core only displays it.
    - *Open question:* does this need a spec call, or is a plugin-side log
      line enough?
  - [ ] **5. Custom signals from config** [L] — Let operators define their own
        yes/no questions (`"pci": "Does this touch a resource handling card
        data?"`) that become sortable and filterable columns.
    - *Placement:* spec gets a generic custom-signal mechanism alongside the
      closed enum; core passes config through to any scorer; the plugin turns
      them into Jev questions.
    - *Open question:* operator-written question text breaks the plugin rule
      that question text never contains supplied content. Is operator text
      trusted enough to cross that line?
  - [ ] **6. Rank plan changes for PR review** [M] — In `cost projected` and
        the Pulumi Analyzer, rank plan-diff rows by "would a reviewer want to
        look at this?" and surface the top few as advisory warnings, never
        blocking.
    - *Placement:* generic spec RPC for scoring plan changes (or the generic
      record RPC); core calls whichever scorer is configured; Jev questions
      live in the plugin. Analyzer output goes through diagnostics, never
      stdout.
    - *Open question:* does the analyzer's per-preview time budget allow a
      network round trip?
  - [ ] **7. Drift triage: expected or anomaly?** [M] — Ask "probably on
        purpose?" about overview `CostDrift` rows, so a batch job's month-end
        spike ranks below a runaway.
    - *Placement:* same as idea 6, over drift rows.
    - *Open question:* a drift row carries far less context than a
      recommendation. Is there enough for a scorer to judge?
    - *Related:* `cost anomalies` (#1590) prints the drift rows. #1863
      adds a robust-median row from the daily series (#1862). Either
      row is something a scorer could rank the same way.
  - [ ] **8. Kubernetes idle capacity: headroom or waste?** [M-L] — Ask whether
        idle capacity from the `kubernetes` plugin is intentional headroom (HPA
        burst, PDBs, reserved pools). Combines both differentiators.
    - *Placement:* core composes allocator output into a generic scorer call;
      no plugin-to-plugin calls.
    - *Open question:* core composes plugins only for recommendations today.
      Is this worth a general composition mechanism?
  - [ ] **9. Which resources drove the budget breach?** [M] — When a budget is
        EXCEEDED, rank contributing resources by likely cause so the banner
        reads "EXCEEDED, mostly these 3".
    - *Placement:* same as idea 6, over budget contributors.
    - *Open question:* sorting by cost delta may already do most of this. Does
      a model beat arithmetic here?
  - [ ] **10. Rules baseline scorer and benchmark** [S-M] — A free, offline,
        rules-based scorer plugin implementing the same service, plus a
        shared evaluation dataset, so scoring works without sending data
        anywhere and Jev's quality is measured against a baseline rather than
        asserted.
    - *Placement:* a separate plugin, not core. The labelled dataset moves out
      of `plugins/scorer/testdata` to somewhere both plugins can use.
    - *Open question:* what if the rules baseline gets close to Jev? Is that
      worth finding out?
  - [ ] **11. Privacy as the demo** [S] — Lead demos with `--scoring-dry-run`:
        exactly what leaves the machine, pseudonymized, before anything is
        sent. Auditable AI as positioning.
    - *Placement:* docs and positioning only; the dry run is already generic.
      Depends on the TypeSafe data-terms research (PM backlog item 16).
    - *Open question:* do buyers respond to auditable AI, or only engineers?

- [ ] **Shift-Left & Coverage Ideas** *(brainstorm 2026-11-16; ideas only,
      no issues or specs yet. Checked against v0.5.8, the CHANGELOG, the
      plugin catalog and finfocus-spec; each names what already exists)*
  - *Context:* coverage of the State of FinOps 2026 report puts
    pre-deployment architecture costing as the most requested tool feature
    and AI spend as the top priority. FOCUS 1.3 (ratified 2025-12) adds
    contract commitments. Figures are from vendor write-ups, not the report.
  - [ ] **1. Read FOCUS exports, not just write them** [L] — A `focus` plugin
        that reads FOCUS 1.2-1.4 exports from a bucket or path and serves
        actual cost, so any vendor that exports FOCUS (Vantage does, 1.3)
        works without its own plugin.
    - *Exists:* the SDK emits FOCUS 1.3/1.4 records (`focus_builder.go`) and
      tests FOCUS conformance. Nothing ingests an export file.
    - *Placement:* a new plugin; core unchanged.
    - *Open question:* one generic plugin, or a FOCUS fallback inside the
      Vantage and Flexera plugins?
  - [ ] **2. Estimates that know what you already paid for** [L] — Show list
        and effective price ("$33/mo list, $19/mo under your savings plan")
        from the FOCUS 1.3 contract commitments the spec already defines.
    - *Exists:* the spec's supplemental contract-commitments service and
      `PLUGIN_CAPABILITY_CONTRACT_COMMITMENTS`; core drops that capability.
    - *Placement:* core consumes the existing spec service generically;
      commitment data comes from billing plugins (aws-ce, Vantage, Flexera).
    - *Open question:* does an effective rate help developers, or hide the
      real cost and the commitment's expiry risk?
  - **3. Cost checks that run themselves**: filed as #2175, shipped
    2026-11-16.
  - [ ] **4. Avoided cost as a CI output** [M] — Price the PR's first commit
        and its merge commit and report `cost-avoided`, credited to the
        author, so teams can measure shift-left without a store in core.
    - *Exists:* `cost projected` as a diff, and finfocus-action's PR comment
      and `cost-diff` output.
    - *Placement:* `finfocus-action`; a long-term ledger would need a new
      store and a constitution amendment (Persistence Model).
    - *Open question:* is "first commit vs merged" credible, or must the
      reduction trace to review?
  - [ ] **5. AI spend through usage sources** [L] — Allocate LLM token and GPU
        inference spend to stacks and services by tag, reusing the
        `UsageSource` and `Allocator` pattern from Kubernetes allocation.
    - *Exists:* the pattern (kubernetes, prometheus, opencost). Nothing for
      LLM gateways or inference in the catalog or the PM portfolio.
    - *Placement:* a gateway plugin (LiteLLM, OpenRouter, or Bedrock metrics);
      core stays generic.
    - *Open question:* is "which stack caused this token spend" a question
      users have, or does AI spend belong to applications?
  - [ ] **6. A certified plugin list** [M] — Publish which plugins pass
        `plugin certify`, with a badge and a reusable CI step vendors run in
        their own repos.
    - *Exists:* `plugin certify` and its Markdown report. Blocked on #2166,
      since conformance probes with an AWS resource only.
    - *Placement:* catalog, docs site, and a GitHub Action step.
    - *Open question:* does "certified" matter to a vendor before users ask
      for its plugin?
  - **7. Compare two stacks**: filed as #2174, now in Near-Term Vision.
  - [ ] **8. Sweep a what-if** [M] — `estimate --sweep instanceType=...` or
        `region=...` runs several what-ifs in one call and ranks them, with
        carbon beside cost.
    - *Exists:* `estimate --modify` (one value per call) and the carbon
      plugin.
    - *Placement:* core orchestration; pricing stays in plugins.
    - *Open question:* is region movable for users, or is instance family the
      real sweep?
  - [ ] **9. Publish the unreleased plugins** [L] — Four plugins exist only
        as local, unversioned folders (no git history, no GitHub repo):
        `civo-public` (25 Go files, 11 tests; prices the civo cluster in the
        initial-30 stack), `cloudzero` (10 files), `gcp-public` (6 files),
        and `azure-costmgmt` (a `spec.md` only). None is in
        `internal/registry/registry.json`.
    - *Placement:* each plugin's own repo, then a registry entry once it has
      a release with assets. Public repos are an owner decision (PM process).
    - *Open question:* is civo-public, already priced in a real stack, the
      one to publish first, and do the other three belong to the
      Terraform-of-FinOps thesis or were they experiments?
- [ ] **v0.5.23 Bug-Fix Run**
  - [ ] Keep a damaged `history.db` instead of deleting it, and stop crashing on
        a truncated one
        ([#2800](https://github.com/rshade/finfocus/issues/2800)) [S]
        *v0.5.23 milestone*
  - [ ] Scaffold new plugins on the Go version core builds with
        ([#2737](https://github.com/rshade/finfocus/issues/2737)) [S]
        *v0.5.23 milestone*
  - [ ] Stop reporting a pending resize as cost drift and as an anomaly
        ([#2762](https://github.com/rshade/finfocus/issues/2762)) [S]
        *v0.5.23 milestone*
  - [ ] Put the plugin template's must-hold rules where they are required
        ([#2739](https://github.com/rshade/finfocus/issues/2739)) [S]
        *v0.5.23 milestone*
  - [ ] Extract a leaf resource model package to break import cycles
        ([#2758](https://github.com/rshade/finfocus/issues/2758)) [M]
        *v0.5.23 milestone*
- [ ] **v0.5.25 Bug-Fix Run**
  - [ ] Ignore a project's history folder in the generated `.gitignore`
        ([#2802](https://github.com/rshade/finfocus/issues/2802)) [S]
        *v0.5.25 milestone*
  - [ ] Document backing up the daily bill files, not only `history.db`
        ([#2801](https://github.com/rshade/finfocus/issues/2801)) [S]
        *v0.5.25 milestone*
  - [ ] Document `PULUMI_OPTION_POLICY_PACK` for selecting a local policy pack
        ([#2804](https://github.com/rshade/finfocus/issues/2804)) [S]
        *v0.5.25 milestone*
- [ ] **Follow-ups & Attribution**
  - [ ] Show scorer models and request IDs in Recommendations
        ([#2742](https://github.com/rshade/finfocus/issues/2742)) [S]
        *v0.5.30 milestone. Web follow-up to #2568*
  - [ ] Say when public pricing plugins were installed
        ([#2771](https://github.com/rshade/finfocus/issues/2771)) [S]
        *v0.5.30 milestone. Web follow-up to #2473*
  - [ ] Run plugin init on first start and add `plugin refresh`
        ([#2748](https://github.com/rshade/finfocus/issues/2748)) [M]
        *v0.5.30 milestone. Unblocked: finfocus-spec v0.8.10 shipped
        [finfocus-spec issue 840](https://github.com/rshade/finfocus-spec/issues/840).
        Core pins v0.8.9, so it needs the bump first*
  - [ ] Polish cost blame in the Cost and Anomalies dialogs
        ([#2775](https://github.com/rshade/finfocus/issues/2775)) [S]
        *v0.5.32 milestone. Unblocked: #2763 closed*
  - [ ] Show the cause of a cost increase beside the declaration in VS Code
        ([#2776](https://github.com/rshade/finfocus/issues/2776)) [M]
        *v0.5.32 milestone. Unblocked: #2763 closed*

## Completed Milestones

### 2026-Q4

- [x] #2754 `webui`: show cost-weighted policy results in Overview.
      Closed 2026-12-31. [M]
- [x] #2502 `policy`: show policy results in `cost projected` and `overview`.
      Closed 2026-12-31. [M]
- [x] #2763 `blame`: attribute spend inflections with `finfocus cost blame`.
      Closed 2026-12-31. [L]
- [x] #2785 `webui`: show license headroom on a Licenses page.
      Closed 2026-12-31.
- [x] #2393 `licensing`: show license headroom for bring-your-own-license resources.
      Closed 2026-12-31. [M]
- [x] #2761 `policy`: fail `policy check` when policy results are missing.
      Closed 2026-12-30. [S]
- [x] #2688 `history`: save billed days when actual costs are fetched.
      Closed 2026-12-30. [M]
- [x] #2503 `tag-policy`: add the required-tags reference policy plugin.
      Closed 2026-12-30. [M]
- [x] #2745 `cli`: report a plugin that fails to start in `cost projected`.
      Closed 2026-12-30. [M]
- [x] #2687 `history`: key daily actuals by cloud resource.
      Closed 2026-12-30. [M]
- [x] #2473 `plugins`: opt in to auto-install of public pricing plugins.
      Closed 2026-12-30. [M]
- [x] #2501 `policy`: weight `policy check` results by cost.
      Closed 2026-12-30. [M]
- [x] #2738 `engine`: send a referenced resource's inputs to the plugin.
      Closed 2026-12-29. [M]
- [x] #2732 `docs`: bring the azure-public page up to v0.3.1.
      Closed 2026-12-29. [S]
- [x] #2568 `scoring`: adopt the finfocus-spec scorer contract additions.
      Closed 2026-12-29. [L]
- [x] #2578 `conformance`: run the finfocus-spec suite from `plugin conformance`.
      Closed 2026-12-29. [M]
- [x] #2722 `vscode`: cover Windows locations and move the typing-pause limit to nightly.
      Closed 2026-12-28.
- [x] #2648 `webui`: show the cost breakdown on the What-If page.
      Closed 2026-12-28. [S]
- [x] #2231 `docs`: restore Vale.Spelling and Vale.Terms to error.
      Closed 2026-12-28. [M]
- [x] #2693 `ingest`: keep a Terraform nested block when one value is unknown.
      Closed 2026-12-28. [M]
- [x] #2679 `cli`: exit 2 instead of 1 on bad arguments in more commands.
      Closed 2026-12-28. [M]
- [x] #2678 `engine`: stop reusing a cached price after the plugins change.
      Closed 2026-12-28. [S]
- [x] #2680 `webui`: stop the dashboard at once when a connection is unused.
      Closed 2026-12-28. [S]
- [x] #2230 `docs`: restore Google.Spacing and Google.LyHyphens to error.
      Closed 2026-12-28. [S]
- [x] #2646 `webui`: download the asset register from the dashboard.
      Closed 2026-12-28. [S]
- [x] #2681 `history`: keep one history for a template in a symlinked directory.
      Closed 2026-12-28. [S]
- [x] #2620 `e2e`: run the end-to-end tests against a pinned plugin version.
      Closed 2026-12-27. [M]
- [x] #2647 `webui`: compare two stacks on a dashboard page.
      Closed 2026-12-27. [M]
- [x] #2686 `history`: stop `collect-daily` replacing billed days with estimates.
      Closed 2026-12-27. [M]
- [x] #2198 `docs`: run documented CLI examples with testscript.
      Closed 2026-12-27. [L]
- [x] #2690 `docs`: keep daily bills across CI runs; warn about public repositories.
      Closed 2026-12-27. [S]
- [x] #1905 `webui`: refine resource labels and table layout for shared inventory.
      Closed 2026-12-27. [M]
- [x] #2213 `docs`: fix diagram node text contrast.
      Closed 2026-12-27. [S]
- [x] #2624 `docs`: say that aws-ce S3 bucket cost matches AWS.
      Closed 2026-12-27. [S]
- [x] #2617 `docs`: update the actual-cost known limits for aws-ce v0.1.7.
      Closed 2026-12-27. [S]
- [x] #2385 `cli`: export a stack's resources as an asset register with costs.
      Closed 2026-12-25. [L]
- [x] #2659 `plugins`: resolve Pulumi HCL types in the kubernetes and carbon plugins.
      Closed 2026-12-25. [M]
- [x] #2389 `lifecycle`: show lifetime cost to end of support.
      Closed 2026-12-25. [M]
- [x] #2390 `recommendations`: warn when a commitment outlasts the resource's support.
      Closed 2026-12-23. [M]
- [x] #2392 `scoring`: send lifecycle and vulnerability context to scorer plugins.
      Closed 2026-12-23. [M]
- [x] #2388 `estimate`: show the saving from a version upgrade in What-If.
      Closed 2026-12-23. [M]
- [x] #2565 `recommendations`: show the carbon, energy, and water change of each.
      Closed 2026-12-22. [M]
- [x] #2566 `lifecycle`: fill support dates and vulnerability counts from source plugins.
      Closed 2026-12-22. [M]
- [x] #2381 `research`: decide how to report AI spend no resource owns; see #2650.
      Closed 2026-12-22.
- [x] #2563 `engine`: show the plugin's `cost_breakdown` on projected and estimate results.
      Closed 2026-12-22. [M]
- [x] #2564 `engine`: skip plugins whose `supported_resources` exclude a resource.
      Closed 2026-12-22. [M]
- [x] #2567 `conformance`: check that a manifest's `spec_version` matches the binary.
      Closed 2026-12-22. [S]
- [x] #2626 `webui`: clarify parser project pricing in the overview.
      Closed 2026-12-22. [M]
- [x] #2572 `ingest`: price non-Pulumi, non-Terraform inputs through parser plugins.
      Closed 2026-12-22. [L]
- [x] #2627 `deps`: bump finfocus-spec to v0.8.7.
      Closed 2026-12-21. [S]
- [x] #2619 `cli`: warn when an installed plugin has a newer release.
      Closed 2026-12-21. [M]
- [x] #2602 `engine`: count whole billed days in the overview rate.
      Closed 2026-12-21. [M]
- [x] #2195 `ci`: catch misspellings in code and docs with typos.
      Closed 2026-12-21. [S]
- [x] #2605 `overview`: no full-price delta for an update with no old price.
      Closed 2026-12-21. [S]
- [x] #2183 `docs`: list FinFocus on Context7 with a `context7.json`.
      Closed 2026-12-21. [S]
- [x] #2604 `engine`: no false increase when an update's old side has no price.
      Closed 2026-12-20. [M]
- [x] #2603 `skills`: stop the cost-check hook hiding a real cost increase.
      Closed 2026-12-20. [S]
- [x] #2560 `engine`: stop `cost actual` reading billing lag as a lower rate.
      Closed 2026-12-20. [M]
- [x] #2590 `overview`: show the bill in Actual MTD and mark estimates.
      Closed 2026-12-20. [M]
- [x] #2559 `lifecycle`: name same-phase support windows, drop the bare currency.
      Closed 2026-12-20. [S]
- [x] #2482 `analyzer`: no repeated cost line for an unchanged resource.
      Closed 2026-12-20. [S]
- [x] #2548 `test`: make four wall-clock-budget unit tests robust on loaded CI.
      Closed 2026-12-19. [S]
- [x] #2561 `deps`: bump finfocus-spec to v0.8.5.
      Closed 2026-12-19. [S]
- [x] #2547 `overview`: price updated and replaced rows after an on-demand preview.
      Closed 2026-12-19. [M]
- [x] #2536 `engine`: read a resource's tags in `cost actual --group-by tag:key=value`.
      Closed 2026-12-19. [S]
- [x] #2562 `recommendations`: keep anomaly overspend out of savings by action type.
      Closed 2026-12-19. [S]
- [x] #2574 `ci`: fail a finfocus-spec bump until each new name is classified.
      Closed 2026-12-19. [M]
- [x] #2479 `engine`: project an unchanged resource from its bill, not list price.
      Closed 2026-12-17. [L]
- [x] #2387 `lifecycle`: show support-lifecycle price jumps in projected, overview, forecast.
      Closed 2026-12-17. [L]
- [x] #2379 `anomalies`: show plugin-reported anomalies in `cost anomalies`.
      Closed 2026-12-17. [M]
- [x] #2533 `webui`: make the unpriced link easier to find and return to.
      Closed 2026-12-17. [S]
- [x] #2538 `webui`: polish the vendor anomalies layout in the Anomalies view.
      Closed 2026-12-17. [S]
- [x] #2373 `mcp`: implement-recommendations prompt and skill for Pulumi code.
      Closed 2026-12-14. [L]
- [x] #2378 `webui`: group and polish the Overview budget health panel.
      Closed 2026-12-14. [M]
- [x] #2453 `overview`: say why a resource is unpriced.
      Closed 2026-12-14. [M]
- [x] #2475 `ci`: test, lint, and tidy-check the prometheus plugin in CI.
      Closed 2026-12-13. [S]
- [x] #2414 `tui`/`webui`: bring the colours in line with the FinFocus brand.
      Closed 2026-12-10. [M]
- [x] #2386 `carbon`: add current EC2 generations; closed as not planned, see #2511.
      Closed 2026-12-10. [M]
- [x] #2492 `engine`: include before-side sustainability in projected diff JSON.
      Closed 2026-12-10. [S]
- [x] #2496 `recommendations`: stop targets carrying Pulumi's unknown placeholder.
      Closed 2026-12-10. [S]
- [x] #2498 `budgets`: ask plugins for budget status in the overview.
      Closed 2026-12-10. [M]
- [x] #2508 `webui`: name the active stack once in the header.
      Closed 2026-12-10. [S]
- [x] #2465 `analyzer`: price default-provider Pulumi HCL resources in the policy pack.
      Closed 2026-12-09. [M]
- [x] #2469 `cli`: a plugin without resolve_resource_types no longer hides one that has it.
      Closed 2026-12-09. [S]
- [x] #2192 `engine`: resolve cross-resource references against the whole plan.
      Closed 2026-12-08. [M]
- [x] #2274 `cli`: explain a $0.00 `cost estimate` when the region is missing.
      Closed 2026-12-08. [M]
- [x] #2021 `webui`: confirm the web Logs e2e test runs; it passes unchanged and CI runs it.
      Closed 2026-12-08. [S]
- [x] #2296 `webui`: add framing and nosniff headers and stop listing static directories.
      Closed 2026-12-08. [S]
- [x] #2294 `webui`: join a running plugin install on shutdown.
      Closed 2026-12-08. [M]
- [x] #2362 `overview`: show scoped config budgets and honor `--budget-scope`.
      Closed 2026-12-08. [L]
- [x] #2452 `ingest`: price Pulumi HCL stacks that emit Terraform-bridged type tokens.
      Closed 2026-12-08. [S]
- [x] #2454 `analyzer`: price bridged HCL tokens during `pulumi preview`.
      Closed 2026-12-08. [M]
- [x] #2341 `engine`: stop a list-price estimate hiding a billing plugin's real cost.
      Closed 2026-12-07. [L]
- [x] #2416 `deps`: bump finfocus-spec to v0.8.0 (connect-go v2).
      Closed 2026-12-07. [S]
- [x] #2199 `webui`: polish the Declared at row in the overview resource detail.
      Closed 2026-12-08. [S]
- [x] #2338 `config`: mask plugin settings until a descriptor is recorded.
      Closed 2026-12-07. [M]
- [x] #2405 `stackload`: keep a config region from mixing an update's regions.
      Closed 2026-12-07. [M]
- [x] #2190 `stackload`: fall back to the stack's `aws:region` for AWS resources.
      Closed 2026-12-06. [M]
- [x] #2293 `webui`: stop six open event streams blocking dashboard requests.
      Closed 2026-12-06. [M]
- [x] #2347 `cli`: fix `cost actual --group-by` dates and estimated spend.
      Closed 2026-12-06. [M]
- [x] #2366 `cli`: make `cost push` honor `--project-dir`.
      Closed 2026-12-06. [S]
- [x] #2345 `engine`: price state-based actual estimates from projected monthly cost.
      Closed 2026-12-05. [M]
- [x] #2359 `overview`: make `--budget-scope` take effect again.
      Closed 2026-12-05. [S]
- [x] #2396 `engine`: project actual monthly costs from exact elapsed hours.
      Closed 2026-12-05. [S]
- [x] #2346 `overview`: count a resource's priced side when its other lookup fails.
      Closed 2026-12-04. [M]
- [x] #2339 `history`: price checkpoints through the shared stack loader.
      Closed 2026-12-04. [M]
- [x] #2337 `config`: mask hyphenated credential names such as `api-key`.
      Closed 2026-12-03. [S]
- [x] #2348 `pluginhost`: keep foreign listeners out of never-bind tests.
      Closed 2026-12-03. [S]
- [x] #2297 `webui`: end the dashboard on a second interrupt.
      Closed 2026-12-03. [M]
- [x] #2295 `webui`: no sideways scroll on narrow screens for unpriced rows.
      Closed 2026-12-03. [S]
- [x] #2383 `cli`: keep `cost actual` tests passing as their state fixture ages.
      Closed 2026-12-03. [S]
- [x] #1971 `webui`: Forecast keeps unchanged resources after Run preview.
      Closed 2026-12-02. [S]
- [x] #1539 `pluginhost`: pool opted-in plugins with per-request credentials.
      Closed 2026-11-26. [L]
- [x] #1732 `estimate`: show cost-affecting properties by default in What-If.
      Closed 2026-11-21. [M]
- [x] #1703 `notification`: PagerDuty Events API v2 budget alert destination.
      Closed 2026-11-20. [M]
- [x] #164 `registry`: plugin integrity verification strategy decided.
      Closed 2026-11-20. [M]
- [x] #1766 `registry`: custom plugin registry sources for web and CLI.
      Closed 2026-11-20. [L]
- [x] #1861 `webui`: cost cluster allocation through a web API hook.
      Closed 2026-11-20. [L]
- [x] #1702 `notification`: email (SMTP) budget alert destination.
      Closed 2026-11-19. [M]
- [x] #550 `tui`: interactive cost history view with ntcharts.
      Closed 2026-11-19. [L]
- [x] #2166 `conformance`: probe with the plugin's own provider.
      Closed 2026-11-19. [M]
- [x] #2175 `skills`: run the cost check when infrastructure code changes.
      Closed 2026-11-16. [M]
- [x] #2086 `webui`: share plugin processes across stacks with one environment.
      Closed 2026-11-16. [L]
- [x] #2098 `webui`: text marker on stack tabs while a stack loads.
      Closed 2026-11-16. [S]
- [x] #2093 `weblog`: keep Pulumi preview stderr out of web logs.
      Closed 2026-11-16. [S]
- [x] #2167 `engine`: cost actual note no longer ends before it starts.
      Closed 2026-11-16. [S]
- [x] #2057 `recommendations`: record the last-known snapshot on dismiss.
      Closed 2026-11-11. [M]
- [x] #2087 `webui`: show a rejected passphrase after preview fallback.
      Closed 2026-11-10. [M]
- [x] #2088 `webui`: show the stack tab bar for a single stack.
      Closed 2026-11-10. [M]
- [x] #2090 `webui`: accept an empty passphrase and reopen the prompt.
      Closed 2026-11-10. [S]
- [x] #2072 `engine`: send the requested capability in Supports calls.
      Closed 2026-11-09. [S]
- [x] #2060 `cli`: show plugin failures in recommendations output.
      Closed 2026-11-09. [S]
- [x] #2054 `webui`: polish spot recommendation badges across views.
      Closed 2026-11-09. [M]
- [x] #367 `spot`: Spot Market Advisor epic; #1841 left as standalone.
      Closed 2026-11-11. [L]
- [x] #1918 `ci`: run a real policy pack preview on Windows.
      Closed 2026-11-10. [S]
- [x] #1939 `webui`: draw cost history in the detail panels and Cost view.
      Closed 2026-11-09. [L]
- [x] #1839 `recommendations`: spot recommendations from plugins.
      Closed 2026-11-09. [L]
- [x] #1836 `engine`: spot badge with pricing and interruption risk.
      Closed 2026-11-03. [M]
- [x] #1837 `engine`: spot exposure totals and weighted interruption risk.
      Closed 2026-11-03. [M]
- [x] #1838 `engine`: spot savings vs a plugin-supplied on-demand equivalent.
      Closed 2026-11-03. [L]
- [x] #1840 `cluster`: split cluster spend by spot vs on-demand capacity.
      Closed 2026-11-03. [M]
- [x] #1862 `history`: store a daily actual-cost series per stack.
      Closed 2026-11-02. [L]
- [x] #1903 `forecast`: include unchanged stack resources in the forecast.
      Closed 2026-11-02. [M]
- [x] #1910 `stackload`: count a Pulumi replacement once in the inventory.
      Closed 2026-11-02. [S]
- [x] #1904 `terraform`: fix no-change output in JSON and NDJSON modes.
      Closed 2026-10-31. [S]
- [x] #1590 `cli`: `cost anomalies` over overview drift, as an MCP tool.
      Closed 2026-10-31. [M]
- [x] #1860 `webui`: expose cost history view, diff, and series hooks.
      Closed 2026-10-30. [L]
- [x] #1934 `webui`: show recommendation lifecycle in the detail panel.
      Closed 2026-10-30. [M]
- [x] #714 `tui`: show overview phases in order, with a preview phase.
      Closed 2026-10-30. [M]
- [x] #539 `forecast`: ARIMA spend forecast with drivers.
      Closed 2026-10-29. [L]
- [x] #1859 `webui`: expose cost forecast through a web API hook.
      Closed 2026-10-29. [M]
- [x] #1858 `webui`: expose recommendation lifecycle history through an API hook.
      Closed 2026-10-29. [M]
- [x] #658 `testing`: Pulumi TypeScript scalability fixture for E2E.
      Closed 2026-10-29. [M]
- [x] #366 `overview`: dependency blast radius in the detail views.
      Closed 2026-10-29. [L]
- [x] #1921 `webui`: historical carbon report form.
      Closed 2026-10-29. [M]
- [x] #1920 `carbon`: report provider-published historical carbon emissions.
      Closed 2026-10-29. [L]
- [x] #365 `governance`: add the `--yolo` governance bypass flag.
      Closed 2026-10-28. [M]
- [x] #517 `ci`: install plugins from the registry in cross-repo integration tests.
      Closed 2026-10-28. [M]
- [x] #935 `history`: import Pulumi Cloud update history for state snapshots.
      Closed 2026-10-28. [L]
- [x] #1816 `recommendations`: merge plugin lifecycle events into `history`.
      Closed 2026-10-19. [M]
- [x] #1728 `scorer`: backend-neutral scorer plugin with Jev and Clef backends.
      Closed 2026-10-19. [M]
- [x] #483 `tui`: lazy-load detail cost history with inline error recovery.
      Closed 2026-10-19. [L]
- [x] #688 `carbon`: add offline EC2 carbon estimates.
      Closed 2026-10-19. [L]
- [x] #1727 `cli`: `plugin list` shows the latest version; `--all` lists every one.
      Closed 2026-10-19. [M]
- [x] #911 `skills`: add the plugin-manage agent skill.
      Closed 2026-10-19. [M]
- [x] #1731 `estimate`: hide known non-billable resources from the What-If picker.
      Closed 2026-10-18. [M]
- [x] #1758 `e2e`: stabilize intermittently failing web browser tests.
      Closed 2026-10-18. [M]
- [x] #368 `cli`: add `--profile` usage profiles (dev, prod, burst).
      Closed 2026-10-18. [L]
- [x] #692 `overview`: start plugin loading concurrently with stack loading.
      Closed 2026-10-18. [M]
- [x] #1733 `web`: serve recommendation details from the cached query.
      Closed 2026-10-18. [M]
- [x] #1734 `web`: stop overview stream retries after authentication fails.
      Closed 2026-10-18. [M]
- [x] #1757 `web`: keep estimate properties and pricing modes on baseline failure.
      Closed 2026-10-18. [M]
- [x] #1752 `web`: keep data-keyed trend and breakdown entries through redaction.
      Closed 2026-10-18. [M]
- [x] #1751 `web`: tell overview when a run is state-only.
      Closed 2026-10-18. [M]
- [x] #1735 `engine`: treat `Supports` InvalidArgument as a decline.
      Closed 2026-10-18. [M]
- [x] #1726 `cli`: sort `plugin list` versions deterministically.
      Closed 2026-10-18. [S]
- [x] #1765 `web`: plugin catalog, install, and settings page.
      Closed 2026-10-17. [L]
- [x] #1763 `web`: view and edit FinFocus config from the dashboard.
      Closed 2026-10-17. [L]
- [x] #1764 `registry`: honor `FINFOCUS_PLUGIN_DIR` and `plugin_dir` on install.
      Closed 2026-10-16. [S]
- [x] `web`: add a local dashboard for overview, actual costs, recommendations,
      and interactive estimates using shared TUI presentation.
      Closed 2026-10-07. [L]
- [x] #691 `cli`: parallelize stack export and `pulumi preview`.
      Closed 2026-10-06. [M]
- [x] #1529 `prometheus`: Prometheus usage source for historical actuals.
      Closed 2026-10-06. [L]
- [x] #693 `registry`: parallelize plugin opening in `Registry.Open()`.
      Closed 2026-10-06. [M]
- [x] #364 `forecast`: add `cost forecast` growth projections and chart.
      Closed 2026-10-06. [L]
- [x] #220 `notification`: send Slack and webhook budget alerts.
      Closed 2026-10-05. [L]
- [x] #853 `overview`: refactor to compute-once-render-many.
      Closed 2026-10-05. [L]
- [x] #1526 `overview`: expand Kubernetes clusters into workload rows.
      Closed 2026-10-05. [L]
- [x] #1670 `engine`: report the missing region, not "no cost data".
      Closed 2026-10-05. [M]
- [x] #1669 `speckit`: fix `create-new-feature.sh` with multiple remotes.
      Closed 2026-10-04. [S]
- [x] #545 `spec`: add `include_dismissed` to GetRecommendationsRequest.
      Closed 2026-10-04. [S]
- [x] #1525 `kubernetes`: projected cost for workloads declared in Pulumi.
      Closed 2026-10-04. [L]
- [x] #1610 `engine`: resolve cross-resource refs from `propertyDependencies`.
      Closed 2026-10-03. [M]
- [x] #1608 `engine`: emit nested resource inputs as dotted tag keys.
      Closed 2026-10-03. [M]
- [x] #1588 `kubernetes`: key allocator nodes by cluster and node name.
      Closed 2026-10-03. [S]
- [x] #808 `cli`: thread budget flag overrides without global mutation.
      Closed 2026-10-03. [M]
- [x] #579 `overview`: add `--output json` support.
      Closed 2026-10-03. [M]
- [x] #638 `engine`: price from plugin GetPricingSpec before local YAML.
      Closed 2026-10-03. [L]
- [x] #549 `history`: add `cost history collect` and `view --plain`.
      Closed 2026-10-03. [L]
- [x] #223 `config`: validate configuration with helpful error messages.
      Closed 2026-10-03. [M]
- [x] #643 `overview`: add the Warn column and `OverviewWarning` type.
      Closed 2026-10-03. [M]
- [x] #637 `tui`: enrich cost estimate with GetPricingSpec discovery.
      Closed 2026-10-03. [M]
- [x] #551 `history`: add history export and inline sparklines.
      Closed 2026-10-03. [M]
- [x] #224 `cli`: add `--no-color`, `--plain` and high-contrast options.
      Closed 2026-10-03. [M]
- [x] #495 `cache`: add an optional LRU tier over BoltDB.
      Closed 2026-10-03. [M]
- [x] #636 `cli`: add `--explain` to `cost projected`.
      Closed 2026-10-03. [M]
- [x] #555 `history`: add history prune and retention policy.
      Closed 2026-10-03. [M]
- [x] #576 `engine`: add the cost diff view to `cost projected`.
      Closed 2026-10-03. [M]
- [x] #645 `tests`: raise overview enrichment and CLI coverage to 80%+.
      Closed 2026-10-03. [L]
- [x] #685 `cli`: add `--show-breakdown` and `--show-confidence` flags.
      Closed 2026-10-03. [M]
- [x] #556 `history`: handle mixed-currency history snapshots.
      Closed 2026-10-03. [M]
- [x] #554 `history`: add `cost history diff` change attribution.
      Closed 2026-10-03. [L]
- [x] #646 `docs`: document the overview command with examples.
      Closed 2026-10-03. [M]
- [x] #553 `docs`: add CI/CD recipes for cost history collection.
      Closed 2026-10-03. [S]
- [x] #248 `plugin-init`: scaffold plugins on core's finfocus-spec version.
      Closed 2026-10-03. [M]
- [x] #270 `plugin`: add `plugin upgrade` for SDK migrations.
      Closed 2026-10-03. [L]
- [x] #913 `skills`: add the finfocus-diagnose agent skill.
      Closed 2026-10-03. [M]
- [x] #1208 `lint`: apply Go modernization lint rules incrementally.
      Closed 2026-10-03. [L]
- [x] #1527 `kubernetes`: link allocated workloads back to Pulumi URNs.
      Closed 2026-10-03. [M]
- [x] #1532 `kubernetes`: price pods running on EKS Fargate.
      Closed 2026-10-03. [M]
- [x] #1528 `cli`: implement `finfocus cost cluster`.
      Closed 2026-10-02. [L]
- [x] #1533 `kubernetes`: share idle and shared-workload cost.
      Closed 2026-10-02. [M]
- [x] #1589 `engine`: truncate decline reasons on a rune boundary.
      Closed 2026-10-02. [S]
- [x] #493 `plugin-init`: generate golangci-lint configuration.
      Closed 2026-10-02. [S]
- [x] #641 `overview`: add `--force-color` and `--no-color` flags.
      Closed 2026-10-02. [S]
- [x] #642 `overview`: add interactive pre-flight confirmation prompt.
      Closed 2026-10-02. [S]
- [x] #914 `skills`: add the finfocus-budget agent skill.
      Closed 2026-10-02. [M]
- [x] #1197 `tests`: migrate internal package tests to external test packages.
      Closed 2026-10-01. [L]
- [x] #1198 `tests`: adopt paralleltest safely across isolated tests.
      Closed 2026-10-01. [M]
- [x] #1506 `terraform-state`: fix v0.3.7 smoke-test findings.
      Closed 2026-10-01. [M]

### 2026-Q3

- [x] #1515 `engine`: surface plugin Supports decline reasons.
      Closed 2026-09-30. [M]
- [x] #1523 `docs`: convert Kubernetes cost-allocation docs to Spec Kit.
      Closed 2026-09-30. [M]
- [x] #1534 `registry`: add kubernetes plugin registry entry.
      Closed 2026-09-30. [S]
- [x] #1512 `engine`: fail open on SDK default Supports response.
      Closed 2026-09-29. [S]
- [x] #1517 `kubernetes`: map API errors to precise gRPC codes.
      Closed 2026-09-29. [S]
- [x] #1518 `kubernetes`: count pod-level spec.resources requests.
      Closed 2026-09-29. [S]
- [x] #1519 `kubernetes`: emit valid GCP and Azure node type tokens.
      Closed 2026-09-29. [S]
- [x] #1199 `tests`: refactor high-complexity tests flagged by gocognit.
      Closed 2026-09-29. [M]
- [x] #1200 `examples`: make mock plugin examples testable.
      Closed 2026-09-29. [M]
- [x] #1203 `cli`: normalize CLI, config and logging constants.
      Closed 2026-09-29. [M]
- [x] #1204 `engine`: normalize engine, router, proto and analyzer constants.
      Closed 2026-09-29. [M]
- [x] #1206 `tests`: adopt stricter testifylint assertions.
      Closed 2026-09-29. [M]
- [x] #1207 `tests`: adopt usetesting helpers for env, tempdir, cwd.
      Closed 2026-09-29. [M]
- [x] #1209 `lint`: audit govet shadow analyzer findings.
      Closed 2026-09-29. [M]
- [x] #1212 `tests`: audit govet unusedwrite findings.
      Closed 2026-09-29. [M]
- [x] #1213 `tests`: migrate mock plugin gRPC helpers off DialContext.
      Closed 2026-09-29. [M]
- [x] #1205 `tests`: clean fixture and benchmark goconst/mnd constants.
      Closed 2026-09-29. [S]
- [x] #1210 `tests`: clean revive unused-parameter findings.
      Closed 2026-09-29. [S]
- [x] #1211 `docs`: add stdlib doc links for godoclint.
      Closed 2026-09-29. [S]
- [x] #1520 `kubernetes`: match China-partition EKS API server hosts.
      Closed 2026-09-28. [S]
- [x] #1516 `kubernetes`: validate label selector keys and values.
      Closed 2026-09-28. [S]
- [x] #1231 `pluginhost`: stop plugins holding inherited stdout/stderr pipes.
      Closed 2026-09-22. [M]
- [x] #979 `engine`: add per-chunk timeout for BatchCost RPC calls.
      Closed 2026-09-22. [S]
- [x] #978 `engine`: executeBatchForPlugin skipped the re-chunked tail.
      Closed 2026-09-22. [M]
- [x] #977 `docs`: document ActualCostData and ResourceError messages.
      Closed 2026-09-22. [S]
- [x] #976 `engine`: budget_tag_filter_test mock BatchCost returns error.
      Closed 2026-09-22. [S]
- [x] #975 `engine`: budget_health_test mock BatchCost returns error.
      Closed 2026-09-22. [S]
- [x] #974 `engine`: batch actual cost mapper kept rate fields.
      Closed 2026-09-22. [M]
- [x] #973 `engine`: test BuildEstimateCostRequest structpb error path.
      Closed 2026-09-22. [S]
- [x] #972 `engine`: add Ctx and component fields to tryEstimateCostRPC logs.
      Closed 2026-09-22. [S]
- [x] #970 `engine`: test modified-response validation fallback path.
      Closed 2026-09-22. [S]
- [x] #968 `history`: extract correct URN hash in filterFullyExpiredURNs.
      Closed 2026-09-22. [S]
- [x] #967 `history`: escape delimiters in BuildTagKey.
      Closed 2026-09-22. [S]
- [x] #965 `history`: newTestEntryWithTime keeps FirstSeen <= LastSeen.
      Closed 2026-09-22. [S]
- [x] #964 `history`: merge tag timestamps in upsertTags.
      Closed 2026-09-22. [S]
- [x] #963 `history`: set enabled=false on BoltStore.Close.
      Closed 2026-09-22. [S]
- [x] #962 `history`: track newest entry per URN hash in GetDeletedResources.
      Closed 2026-09-22. [S]
- [x] #961 `pulumi`: only ignore missing-file errors in GetProjectName.
      Closed 2026-09-22. [S]
- [x] #960 `config`: use pointer type for HistoryConfig.RetentionDays.
      Closed 2026-09-22. [S]
- [x] #959 `cli`: reuse loaded config in overview initHistoryFromConfig.
      Closed 2026-09-22. [S]
- [x] #958 `cli`: return success indicator from detectHistoryStackContext.
      Closed 2026-09-22. [S]
- [x] #957 `cli`: copy tags in convertEngineStateToHistoryState.
      Closed 2026-09-22. [S]
- [x] #956 `cli`: populate tags in convertDescriptorsToHistoryState.
      Closed 2026-09-22. [S]
- [x] #573 `registry`: reimplement plugin installer lock for Windows.
      Closed 2026-09-22. [M]
- [x] #462 `plugin-init`: generate standardized GitHub workflow files.
      Closed 2026-09-22. [S]
- [x] #461 `plugin-init`: add CLI flags for generation control.
      Closed 2026-09-22. [S]
- [x] #460 `plugin-init`: enhanced Makefile template targets.
      Closed 2026-09-22. [S]
- [x] #459 `plugin-init`: add health endpoint to generated main.go.
      Closed 2026-09-22. [S]
- [x] #458 `plugin-init`: add GetPluginInfo and Supports to calculator template.
      Closed 2026-09-22. [S]
- [x] #457 `plugin-init`: generate documentation templates.
      Closed 2026-09-22. [S]
- [x] #456 `plugin-init`: generate Docker support files.
      Closed 2026-09-22. [S]

### 2026-Q2

- [x] #846 `engine`: implement the BatchCost RPC consumer.
      Closed 2026-04-04. [L]
- [x] #847 `engine`: implement the EstimateCost RPC consumer.
      Closed 2026-04-04. [M]
- [x] #934 `history`: add the resource history store.
      Closed 2026-04-04. [L]
- [x] #955 `analyzer`: capture resource properties and tags into history.
      Closed 2026-04-05. [S]
- [x] #980 `engine`: validate resources before BatchCost batching.
      Closed 2026-04-06. [M]
- [x] #971 `engine`: fix type loss in `mergePropertiesWithOverrides`.
      Closed 2026-04-06. [M]
- [x] #966 `engine`: fix double-prefixing in `StackContext.Hash`.
      Closed 2026-04-06. [S]

### 2026-Q1

- [x] #690 add --state-only flag to skip pulumi preview
- [x] #855 clarify budget status visibility in overview output modes
- [x] #909 create finfocus-install agent skill for automated CLI and…
- [x] #910 create finfocus-analyzer-setup agent skill for Pulumi Analyzer integration
- [x] #912 create finfocus-routing agent skill for intelligent plugin routing…
- [x] #895 update aws-public plugin to install router by default
- [x] #845 consume expires_at caching hints from plugin cost responses
- [x] #848 recognize PLUGIN_CAPABILITY_BATCH_COST in capability routing and plugin list
- [x] #844 upgrade finfocus-spec from v0.5.6 to v0.5.7
- [x] #687 Add config routes list and config routes test…
- [x] #552 upgrade to Bubble Tea v2, Lip Gloss v2,…
- [x] #827 upgrade charmbracelet dependencies to v2 (bubbles, bubbletea, lipgloss)
- [x] #760 false-positive drift for resources created mid-month
- [x] #734 implement GetPricingSpec and EstimateCost methods
- [x] #644 add short flags (-s, -f, -a) to overview…
- [x] #717 state guards missing for init-only TUI messages in…
- [x] #720 audit enriched count inaccurate on early TUI exit
- [x] #721 extract progress constant and add goroutine comment in…
- [x] #718 make table separator line extend to terminal width…
- [x] #726 classifyError should handle context.Canceled and context.DeadlineExceeded
- [x] #674 Transition persistent cache from JSON to BoltDB (bbolt)
- [x] #682 BoltStore.Set returns nil when disabled, inconsistent with other…
- [x] #822 eliminate duplicate ResolvePolicyPackDir call in RunChecks
- [x] #746 Bug: AnalyzeStack stack summary always shows $0.00 (0…
- [x] #754 Bug: --force reinstall does not sync policy pack…
- [x] #755 Enhancement: analyzer install should setup policy pack directory…
- [x] #756 Enhancement: analyzer install should print PATH setup instructions…
- [x] #757 Enhancement: Add finfocus analyzer check command for setup…
- [x] #681 compact() leaves store unusable if reopen fails after…
- [x] #809 CLI tests leak real ~/.finfocus config causing JSON…
- [x] #735 add TUI interactive mode integration tests
- [x] #736 add cache system integration tests
- [x] #738 add concurrency and performance regression tests
- [x] #739 add project-local config and config precedence tests
- [x] #740 add analyzer concurrency and partial failure tests
- [x] #741 resolve nightly build tag fragmentation
- [x] #742 add plugin resilience and crash recovery tests
- [x] #716 race between enrichment goroutine and plugin cleanup in…
- [x] #744 display budget status and health in overview command
- [x] #745 add cost caching to speed up enrichment
- [x] #762 detectErr unconditionally overrides --yes flag for isStateOnly in…
- [x] #722 verify defensive copy independence in DataReadyMsg handler
- [x] #783 FINFOCUS_HIDE_ALIAS_HINT should use presence-based check, not value-based
- [x] #787 recognize .tsx, .jsx, and go.work as Pulumi source…
- [x] #698 SBOM action fails to attach to releases —…
- [x] #683 test data quality issues across cache test files
- [x] #684 clean up duplicate doc comments and extract placeholder…
- [x] #758 Docs: Fix analyzer-setup.md — PATH requirement and Pulumi.yaml…
- [x] #737 fix always-skipped integration tests
- [x] #743 cli_helper global log suppression masks plugin errors
- [x] #788 make TestGetProjectedCost_PartialData order-independent
- [x] #786 fix vacuous exit code 0 test in budget_scoped_test.go
- [x] #785 close plugin clients in TestNewClient_Success and TestClient_APIUsage
- [x] #784 stubHome should clear FINFOCUS_HOME for hermetic config tests
- [x] #782 deduplicate env setup and fix fragile assertion in…
- [x] #776 consolidate 5 TestGetPluginInfo_* tests into table-driven
- [x] #775 remove duplicate flat tests in pulumi_plan_test.go, merge into…
- [x] #774 consolidate 4 near-identical cost projected tests into table-driven
- [x] #723 investigate intermittent $0.00 projected costs in TUI overview
- [x] #747 Bug: Recorder plugin returns nil summary on GetRecommendations,…
- [x] #748 Bug: Analyzer JSON logs appear in pulumi preview…
- [x] #749 Bug: analyzer install creates double-v version directory (analyzer-finfocus-vv...)
- [x] #750 Bug: Registry ListPlugins silently skips directory-level symlinks
- [x] #751 Bug: AnalyzerPlugin.Enabled config field is dead code —…
- [x] #752 Bug: FINFOCUS_PLUGIN_DIR env var documented but not implemented
- [x] #753 Bug: plugins.dir config key documented but excluded from…
- [x] #791 consolidate duplicate flat LoadPulumiPlan tests into table-driven suites
- [x] #790 add require.NotNil guard in TestLoadPulumiPlan_ComplexInputs
- [x] #789 remove duplicate TestApplyChangesToRows_NilMap in overview_merge_test.go
- [x] #728 splash screen — figlet banner, phase checklist, passphrase…
- [x] #694 parallelize per-row enrichment sub-calls
- [x] #719 use lipgloss styles in renderInitializingView for consistency
- [x] #761 applyPassphraseEnv uses process-wide os.Setenv (not concurrency-safe)
- [x] #763 replace hardcoded "730h/mo" footnote with engine.HoursPerMonth constant
- [x] #764 TestDetectChanges_StatErrorSkipsFile fails on Windows (no symlink privilege guard)
- [x] #765 missing .Ctx(ctx) on log calls in changedetect.go loses…
- [x] #766 "Recs" table column width too narrow for N(-M)…
- [x] #759 Docs: Document that routing config does not apply…
- [x] #695 add timing instrumentation to overview command
- [x] #689 launch TUI immediately with phase progress feedback
- [x] #680 resolveCacheDir global fallback places cache.db in wrong directory
- [x] #686 add provider/resource_type assertions to tag enrichment tests
- [x] #702 update all version references to v0.3.0
- [x] #710 expand testing guide and fix docker.md phantom Dockerfile
- [x] #599 Install script (curl | sh)
- [x] #601 Checksum verification for plugin installation
- [x] #602 --jobs flag and timing output for cost commands
- [x] #600 Projected cost caching
- [x] #657 add benchmark PR reporting with benchstat regression detection
- [x] #541 extract Cache interface and refactor FileStore
- [x] #542 add caching to GetActualCost with 1-hour TTL
- [x] #543 add caching to GetProjectedCost with SHA-based keys
- [x] #604 Policy-compatible cost output
- [x] #610 consolidate recommendation count and format helpers (DRY)
- [x] #605 isolate auto-detection tests with temp directories
- [x] #590 wire router into cost commands for region-aware plugin…
- [x] #582 Filter pulumi:providers:* synthetic resources from cost plugin routing
- [x] #583 Filter Pulumi component resources from cost plugin routing
- [x] #616 reorder router provider-based region check after feature matching
- [x] #548 split project-local and user-global .finfocus directories
- [x] #611 Neo-friendly CLI fixes
- [x] #612 add Stack field to CostFlags struct and remove…
- [x] #613 add .Ctx(ctx) and structured log fields across multiple…
- [x] #607 Scale benchmarks for cost commands
- [x] #608 add negative test for waitForPluginBindWithFallback when both ports…
- [x] #578 add finfocus overview command — unified cost dashboard…
- [x] #597 finfocus analyzer install/uninstall
- [x] #606 fix state_test.go wantVersion skip and delegation equivalence fragility
- [x] #465 Evaluate GetPricingSpec RPC usage in finfocus core
- [x] #615 support GCP zone normalization in normalizeToRegion
- [x] #609 wrap errors from MapResources, MapStateResources, and resolveOverviewData
- [x] #603 use comma-ok idiom for altMap assertions in common_execution_test.go
- [x] #589 CodeRabbit follow-up: cleanup from #509 Pulumi auto-detect PR
- [x] #614 deep copy CostBreakdown in appendActualCostResults to prevent source…
- [x] #595 clientAdapter.GetActualCost creates phantom $0 results from empty plugin…
- [x] #596 Recorder plugin should not declare ACTUAL_COSTS capability
- [x] #592 Plugin remove fails for manually installed plugins not…
- [x] #591 Log directory not auto-created, causing fallback to stderr…
- [x] #617 move EnsureLogDir() after debug/env overrides in logging_setup.go
- [x] #581 automatic Pulumi project detection for cost commands
- [x] #575 display recommendations in resource detail view for cost…
- [x] #577 document aws-public projected cost gaps for diff support
- [x] #463 Add 'cost estimate' command for what-if scenario modeling
- [x] #533 PR #507 follow-up - docs formatting and validation.go…
- [x] #464 Add recommendation dismissal and lifecycle management
- [x] #410 Multi-Plugin Routing: Intelligent Feature-Based Plugin Selection
- [x] #221 Add flexible budget scoping (per-provider, per-resource-type)
- [x] #302 Feature: Integrate Sustainability Metrics into Engine & TUI
- [x] #303 Feature: GreenOps Impact Equivalencies
- [x] #532 Add tag-based filtering to BudgetFilterOptions
- [x] #185 Add multi-region E2E testing support
- [x] #225 Add performance optimizations and pagination for large datasets
- [x] #219 Add exit codes for budget threshold violations
- [x] #267 Add budget health calculation, threshold alerting, and cross-provider…
- [x] #263 Add provider filtering, currency handling, and summary aggregation…
- [x] #275 Enhance 'plugin init' with Remote Plan Sourcing and…
- [x] #325 Harden Nightly Analysis Workflow security and reliability
- [x] #226 Update documentation for TUI features, budgets, and recommendations
- [x] #217 Add budget status display with threshold alerts
- [x] #333 Add --estimate-confidence flag for actual cost transparency
- [x] #376 Implement GetPluginInfo consumer-side requirements from pulumicost-spec
- [x] #408 Parallel plugin metadata fetching in plugin list command
- [x] #236 Create Cross-Repository Integration Test Workflow
- [x] #218 Upgrade cost commands to Bubble Tea/Lip Gloss for…
- [x] #435 respect strict mode for spec version parse errors
- [x] #434 add Set/Get handlers for plugin_host section
- [x] #432 show installed plugins even when metadata fetch fails…
- [x] #431 add lock acquisition to RemoveOtherVersions for concurrent operation…
- [x] #430 Feature Request: Fallback to latest stable version when…
- [x] #429 replace manual t.* assertions with testify require/assert
- [x] #237 Plugin installer should remove old versions when installing…
- [x] #334 Implement TestE2E_ActualCost end-to-end test
- [x] #181 Set up AWS test account and infrastructure for…
- [x] #326 Improve fuzzing seeds, benchmarks, and validation
- [x] #182 Update documentation for E2E testing and plugin ecosystem
- [x] #349 Docs: Expand Deployment Overview
- [x] #353 Docs: Expand Support Channels
- [x] #380 Implement state-based actual cost estimation for cost actual
- [x] #245 Implement Pulumi Analyzer Plugin Integration
- [x] #177 Implement E2E test with Pulumi Automation API and…
- [x] #228 Add E2E tests for Pulumi Analyzer plugin integration
- [x] #321 Add recommendations to analyzer diagnostics
- [x] #222 Create shared TUI package with Bubble Tea/Lip Gloss…
- [x] #323 Address critical E2E and Conformance test reliability issues
- [x] #324 Fix AWS fallback scope and non-deterministic output

### 2025-Q4

- [x] #163 Implement plugin install/update/remove commands with registry and URL…
- [x] #188 Add UnaryInterceptors support to ServeConfig
- [x] #170 Standardize on zerolog v1.34.0+ with distributed tracing
- [x] #202 Epic: Engine Test Coverage Completion
- [x] #201 Epic: Plugin Ecosystem Maturity
- [x] #160 Implement Supports() gRPC handler in pluginsdk
- [x] #203 Epic: Observability & Operations
- [x] #200 Epic: Test Infrastructure Hardening

## Cross-Repository Feature Matrix

| Feature | spec | core | aws-public | aws-ce |
| ------- | ---- | ---- | ---------- | ------ |
| Cost Time Machine | GrowthType | history collect/view | GrowthHint | Historical |
| YOLO Mode | BypassReason (missing) | --yolo flag | N/A | N/A |
| Blast Radius | Lineage | Impact Tree | Parent/child | N/A |
| GreenOps Receipt | CarbonFootprint | Converter | CCF Math | N/A |
| Spot Market Advisor | FocusPricingCategory.DYNAMIC, on-demand equivalent (v0.7.7) | Spot badge, savings (#1836 to #1841) | On-demand equivalent (#1838) | SpotHistory (#56) |
| ITAM & Lifecycle Cost (#2384) | Support lifecycle, license model, scoring context (finfocus-spec 691 to 694) | Asset register, lifecycle display, What-If, policy, license headroom (#2385 to #2393) | Extended-support and license pricing, upgrade recommendations (510 to 513); azure-public 119 to 121; lifecycle and license data from billing plugins | 3-year terms (120) |
| Dev Mode | UsageProfile (v0.5.5) | --profile | Burstable | IOPS warn |
| What-If Analysis | EstimateCost | cost estimate | PropertyDelta | N/A |
| Rec Lifecycle | DismissRecommendation, GetRecommendationHistory (v0.7.7) | dismiss/snooze, plugin history (#1816) | Dismiss | N/A |
| Auto-Detect | N/A | pulumi detect | N/A | N/A |
| Resource Filter | N/A | provider/component filter | N/A | N/A |
| Pricing Transparency | GetPricingSpec | --explain + fallback | PricingSpec | N/A |
| K8s Cost Allocation | UsageSource/Allocator (v0.6.2) | kubernetes plugin, cost cluster | Spot pricing (#406) | N/A |

## Boundary Safeguards

*Sourced from [CONTEXT.md](CONTEXT.md) — these are architectural hard no's.*

- **No Direct Cloud API Calls**: The core engine MUST NOT call cloud provider
  pricing or usage APIs directly. All provider-specific logic belongs in
  plugins.
- **Minimal Persistent State**: The tool is primarily stateless. Local
  persistence (config, dismissed.json, history DBs) is user-initiated and
  optional — never required for core command execution.
- **Read-Only Infrastructure**: FinFocus MUST NOT perform `pulumi up`,
  `pulumi destroy`, or any operation that modifies cloud state. It reads
  infrastructure definitions only.
- **No Baked-in Provider Logic**: The core engine MUST NOT contain hardcoded
  logic for specific cloud services. This logic is strictly delegated to
  plugins or YAML specs.
- **No Financial Accounting**: The tool handles cost *estimation* and
  *projection*. It is NOT a ledger, invoice matching system, or tax
  calculation engine.
