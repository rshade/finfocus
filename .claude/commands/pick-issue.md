---
title: "Pick a Roadmap Issue"
description: Choose and claim one FinFocus roadmap issue, implement and verify it, prepare a pull request, and release the claim.
layout: "docs"
---

Choose exactly one issue in `rshade/finfocus`, take it through implementation
and verification, and prepare a pull request. Stop after that issue. Adapted
from ax-go's `pick-issue` workflow for FinFocus's commands and repository rules.

An invocation to work an issue includes the claim and release comments below.
A request only to recommend an issue, or to edit this workflow, does not.
Respect the user's requested scope and existing authorization throughout.

## Phase 0 — Preflight

Read [AGENTS.md](../../AGENTS.md), [CLAUDE.md](../../CLAUDE.md),
[CONTEXT.md](../../CONTEXT.md), and the
[constitution](../../.specify/memory/constitution.md). Check for additional
instructions in the directories you will touch.

```bash
ROOT="$(git rev-parse --show-toplevel)"
cd "$ROOT"
REPO=rshade/finfocus
gh auth status
git remote -v
git status --short
git worktree list
git fetch origin
```

Confirm `origin` points to FinFocus before using `origin/main`. Work in an
isolated worktree; preserve existing tracked and untracked changes in the
original checkout. Never stash someone else's work or stage files with
`git add .` or `git add -A`.

## Phase 1 — Choose and claim

### Inspect current work and candidates

```bash
gh label list --repo "$REPO" --limit 200 --json name,description
gh issue list --repo "$REPO" --state open --label roadmap/current --limit 100 \
  --json number,title,body,labels,assignees
gh pr list --repo "$REPO" --state open --limit 100 \
  --json number,title,headRefName,body
```

If a result reaches its limit, retrieve the remaining pages before concluding
that work is unclaimed. Check issues carrying `processing:roadmap` if that
label exists, and inspect their claim comments as described below.

FinFocus uses `roadmap/current`, `roadmap/next`, `roadmap/future`, and
`effort/small`, `effort/medium`, `effort/large`. Discover other labels at runtime.
There is no required `area:*` lane taxonomy: inspect issue bodies and relevant
files to identify overlap with active claims and open PRs. Pay particular
attention to shared engine types, CLI wiring, plugin protocols, `go.mod`,
`go.sum`, and shared fixtures. An absent lane label does not prove independence.

Exclude claimed issues, work already covered by an open PR, blocked issues,
and umbrella issues whose children should be implemented separately. Use
[ROADMAP.md](../../ROADMAP.md) for context, but confirm issue state on GitHub.
Cross-repository items may depend on finfocus-spec or a plugin release; do not
implement provider pricing logic or new protocol definitions in core to bypass
those dependencies.

If the user provided an issue number, inspect that issue directly, including
its state, labels, comments, dependencies, and linked PRs. An explicit number
can select an issue outside `roadmap/current`, but cannot override another
worker's claim. Report any overlap before implementation.

Otherwise present a table of eligible issues: number, type, affected packages,
priority (if supplied), effort, and title. Keep only issues that match the
release cycle (below). List the cycle's own type first, then work that fits
either cycle; within each group, order by explicit priority, `spec-first`, and
maintenance work. Mark missing metadata as unknown. Ask the user to choose
unless they already asked you to choose autonomously.

If no eligible `roadmap/current` issues remain, report whether the queue is
empty, blocked, or claimed. Ask before widening to `roadmap/next` unless the
user already authorized it. Do not change roadmap labels to promote work.

### Match the release cycle

Core releases alternate between features and bug fixes. A release with an even
patch number (v0.5.12, v0.5.14) ships features; one with an odd patch number
(v0.5.13, v0.5.15) ships fixes. Pick only work that belongs in the next core
release:

```bash
LAST="$(git show origin/main:.release-please-manifest.json | jq -r '."."')"
if ! [[ "$LAST" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "cannot read the core version from the manifest: stop and report"
elif ! git rev-parse -q --verify "refs/tags/v$LAST" >/dev/null; then
  echo "tag v$LAST is missing, so the waiting commits are unknown: stop and report"
else
  NEXT_PATCH=$(( ${LAST##*.} + 1 ))
  if (( NEXT_PATCH % 2 == 0 )); then CYCLE=feature; else CYCLE=fix; fi
  echo "next core release: v${LAST%.*}.$NEXT_PATCH ($CYCLE cycle)"
  mapfile -t EXCLUDE < <(git show origin/main:release-please-config.json |
    jq -r '.packages["."]["exclude-paths"][] | ":(exclude)" + .')
  CORE=(-- . "${EXCLUDE[@]}")
  git log --format=%s "v$LAST..origin/main" "${CORE[@]}"
  git log --format=%B "v$LAST..origin/main" "${CORE[@]}" |
    grep -E '^BREAKING[ -]CHANGE' || true
fi
```

The first `git log` lists the core commits already waiting for the next release;
the second prints any breaking-change footer among them. The pathspecs leave
out the separately released packages, read from the root package's
`exclude-paths` in `release-please-config.json`, as release-please does. If a
subject has `!:` or a footer is printed, the next release is a minor and this
check is wrong; if a subject is `feat:`, `perf:`, or `fix:` of the other
cycle's type, the release is already mixed. Report either case and ask before
picking.

Types match with any scope or `!`: `feat(cli):` and `fix(engine)!:` count as
`feat:` and `fix:`.

- **Feature cycle:** issues whose pull request will be titled `feat:` or
  `perf:`, usually labeled `enhancement`.
- **Fix cycle:** issues whose pull request will be titled `fix:`, usually
  labeled `bug`.
- **Either cycle:** issues whose pull request will be titled `test:`, `ci:`,
  `build:`, `chore:`, `docs:`, `refactor:`, or `deps:`. The first four never
  reach the release notes. `docs:`, `refactor:`, and `deps:` do, and can open a
  core release on their own, which would take the cycle's number. If the
  waiting commits are only of these types, say so: they should ship with the
  cycle's work, not alone.
- **Separately released paths:** work confined to a path in the root package's
  `exclude-paths` fits either cycle, whatever its type. Other paths, including
  `plugins/recorder`, release with core.
- Classify an issue with neither `bug` nor `enhancement` by reading it, and mark
  the type as inferred in the table. Ask when it could go either way.
- Title the pull request by what the change is. Never retitle a fix as `chore:`
  or a feature as `fix:` to fit the cycle.
- A security fix, or a fix for a broken install, release, or `plugin install`,
  may be picked in a feature cycle only when the user says so. Call it an
  out-of-cycle fix in the pull request body.
- An issue number the user named is their choice, but report a cycle mismatch
  before implementation.
- If no issue matches the cycle, report that and ask. Do not switch to the other
  type to stay busy.

### Claim and verify ownership

`processing:roadmap` is an advisory coordination label. GitHub label mutations
are not atomic locks. If the label is absent from the repository, create it
when actually claiming an issue:

```bash
gh label create processing:roadmap --repo "$REPO" --color D93F0B \
  --description "Issue claimed by a pick-issue worker"
```

If creation reports that the label already exists, re-read it and proceed;
other failures must be resolved before claiming.

Use a unique token for this invocation and keep it available across shell
calls. Set `N` to the chosen issue number. Before posting, read all issue
comments and labels. An unreleased claim is active regardless of age; a label
without a claim is ambiguous. Report either case rather than stealing it.

```bash
CLAIM="claim: $(hostname)/$$-$(date -u +%s)-$(openssl rand -hex 8)"
gh issue comment "$N" --repo "$REPO" --body "$CLAIM"
gh issue edit "$N" --repo "$REPO" --add-label processing:roadmap
gh api --paginate "repos/$REPO/issues/$N/comments" \
  --jq '.[] | {id, created_at, body}'
```

A claim comment is a body starting with `claim:`. A release comment has the
exact body `release: <full claim body>`. Among claims without matching releases,
the earliest comment wins; use the numeric comment ID to break timestamp ties.
Re-read comments and labels before implementation. Also recheck overlapping
claims on other issues; this protocol does not atomically reserve packages.

If another worker wins, post a release for your own token and return to the
chooser. **Never remove the winner's label.** If any claim operation fails,
inspect the resulting state before retrying; do not assume ownership or post
another claim token. Do not expire an old claim automatically. A stale claim
requires an explicit handoff or user resolution.

### Reconcile the issue with the repository

Read the full issue and comments, locate the cited code with `rg`, and check
relevant commits and tests before routing it. Verify referenced dependency
issues and PRs. Old file paths and line numbers are evidence to investigate,
not implementation instructions.

If the work is already complete, report the implementing commits and tests.
Close the issue only when authorized, then release your claim and stop.

### Verify the report

An issue describes a problem from one reader's view, and agents write many of
the issues here. Its diagnosis and its "expected" behavior are claims to check,
not requirements. Before implementation:

1. **Reproduce on `origin/main`.** For a bug, show the failure with the real
   binary when the behavior is visible (`make build`, `./bin/finfocus` in a
   temporary `FINFOCUS_HOME`), or with a test that fails on `origin/main`.
   Build only in a clean tree at `origin/main`. That is the new Phase 2
   worktree before you change anything. When you resume an existing branch,
   use a temporary `git worktree add --detach <path> origin/main` instead, and
   remove it afterward. Never build in the original checkout, which may hold
   another branch or uncommitted work. A claim you cannot reproduce is not
   fixed; record it and leave it alone.
2. **Check expected behavior against the sources of truth:** the specs under
   `specs/`, [CLAUDE.md](../../CLAUDE.md), the constitution, and the user
   docs. Stop and ask the user when the issue requests behavior those
   sources contradict. Also ask when it requests a user-visible behavior that
   none of them settles: new output, a changed default, or a new JSON field.
   Do not adopt the issue's proposal because it is written down.
3. **Record a verdict for each claim:** reproduced, not reproduced, or out of
   scope. One issue often bundles several claims, and they can differ.

A fix must not make behavior worse for real installs. For example, aws-public
ships a region-free router binary that advertises `aws`. When a change could
alter which plugin answers a resource, compare real-binary output before and
after.

## Phase 2 — Create a worktree and choose the route

```bash
WORKTREE="$(dirname "$ROOT")/finfocus-$N"
git worktree add "$WORKTREE" -b "issue-$N" origin/main
cd "$WORKTREE"
```

If the branch or path exists, inspect it and resume only when it belongs to
this issue; otherwise choose a unique path and branch. Never overwrite it.
Record the starting commit for review.

| Issue scope | Route |
| --- | --- |
| `spec-first`, or a feature requiring design and acceptance criteria | Spec Kit, then implementation |
| Focused `bug`, `maintenance`, `refactor`, `testing`, `ci`, or documentation work | Direct implementation with appropriate tests |
| Umbrella issue or unresolved cross-repository prerequisite | Report the blocker; offer a bounded child issue |

Read the body rather than routing solely by label. If a purported small fix
requires a new interface or broader behavior, reassess its scope and whether
an existing specification covers it. FinFocus does not inherit ax-go's rule
that every runtime change requires a new spec.

### Keep a decision list

From here until the pull request is ready, keep a running list of the taste
and design decisions you run into that the user's prompt and the issue did not
settle, such as naming, wording, layout, defaults, structure, and scope. Add
each one when you make it, with the choice, the reason, and the other options
you considered. Keep the list in a file outside the worktree so it survives a
long session, and include decisions made by subagents and in the spec.

The list does not replace asking. A decision that Verify the report sends to
the user still goes to the user first.

### Web parity (Constitution Principle VII)

A user-facing CLI feature is not complete until it is reachable from
`finfocus --web`. Decide this at routing time, from the issue body:

- **Hook**: the feature needs an `internal/webui` handler that calls the same
  Go method as the CLI command. Name those methods in the spec's contract.
  The hook is part of this issue, never deferred to a web ticket.
- **Fit**: place the feature in the existing layout (see
  [Web UI design](../../docs/src/content/docs/architecture/web-ui.md)) and
  record it in the spec's `Web UI Fit` section.
- **Follow-up**: when the work is complete, file one UX-only `web-ui` issue
  (Phase 5). If a candidate follow-up needs engine, API, redaction, or
  data-shape work, that work belongs to this issue; widen it or report the
  blocker.
- **Exempt**: a feature with no web surface records `Not applicable` and a
  reason in the spec. Bug fixes, maintenance, refactors, CI, and
  documentation need only a check that an existing web endpoint still returns
  the CLI's values; run `parity_*_test.go` when the shared Go path changed.

### Spec Kit route

Look for an existing feature under `specs/` and resume its branch and artifacts
where appropriate. For a new feature, run specification creation **inside the
worktree**. Spec Kit creates the spec folder but no branch, so stay on
`issue-$N`. Give it the folder, named after the issue:
`SPECIFY_FEATURE_DIRECTORY=specs/$N-<short-name>`.
When you resume a feature in a new worktree, set the variable to its existing
folder on the first Spec Kit script call. The scripts no longer find it from
the branch name; that call records it in the ignored `.specify/feature.json`.

1. [speckit-specify](../skills/speckit-specify/SKILL.md): create `spec.md`, including the
   `Web UI Fit` section.
2. [speckit-clarify](../skills/speckit-clarify/SKILL.md): resolve material ambiguity if needed.
3. [speckit-plan](../skills/speckit-plan/SKILL.md): create `plan.md` and supporting design.
4. [speckit-tasks](../skills/speckit-tasks/SKILL.md): create `tasks.md`.
5. [speckit-analyze](../skills/speckit-analyze/SKILL.md): reconcile requirements, design, and
   tasks; address valid findings before implementation and rerun after changes.
   A Principle VII finding (missing `Web UI Fit`, an API hook that names no Go
   method, or missing Web Parity tasks) is CRITICAL and blocks implementation.
6. [speckit-implement](../skills/speckit-implement/SKILL.md): implement and update task status.

Do not let Spec Kit choose the number: it reads only this worktree's `specs/`,
so two active branches can get the same one. The issue number is unique.

Keep core provider-agnostic, preserve operation without prior local state,
and coordinate protocol changes through finfocus-spec. Update docs and spec
status alongside the implementation.

## Phase 3 — Verify and review

Run the repository's gates from the implementation worktree:

```bash
make validate
make test
make lint
```

For Go changes, run race detection (`make test-race`) and tests covering the
changed behavior. `make test` covers `internal/` and `pkg/`; it does not run
the integration suite or every module. Add relevant integration, conformance,
or recorder-plugin checks when those boundaries change. Follow the setup and
authorization requirements for E2E tests involving real infrastructure.

For Markdown changes, run `make docs-lint` and lint changed Markdown outside
`docs/` explicitly, since the docs target excludes it. After committing,
run `make docs-vale-branch` (base `origin/main`, or `BASE=<parent>` for a
stacked branch). Fix every finding it prints before the pull request opens,
and run it again before each later push. It reports the lines the branch adds
under `docs/src/content/docs` at every alert level, the way CI's reviewdog
comments do, and it refuses to run while docs changes there are uncommitted
or untracked. It doesn't check `CLAUDE.md`, `.claude/`, or other Markdown. A clean run exits 0 without output. Running Vale at error level only isn't enough. In a fresh worktree,
run `make docs-vale-setup` first. Use testify assertions in Go tests and
render and inspect affected TUI views when presentation changes.

Review the implementation against the recorded base commit and issue
acceptance criteria. Use the available `code-review` skill (or the local
[code-review command](code-review.md)); fix substantiated findings. If `scout`
is available, report its improvement opportunities without expanding this
issue's scope. Spec analysis does not replace review of the implemented diff.

As part of that review, look for decisions missing from the Phase 2 list. Have
the reviewer name the taste and design choices it sees in the diff before it
reads the list, then compare the two. Add each missing one, marked "found in
review". For those, say that no alternatives were considered at the time and
give the ones the reviewer suggests.

Then review the same change with the `local-cli-review` skill, which runs the
codex and grok CLI tools read-only and swaps to the other tool when one is out
of tokens. Use `--uncommitted` while the work is not committed, and
`--base origin/main` once it is. Check each of its findings against the code
(the `verify-fix` skill where available) and fix only the ones that hold up. If
the skill is not installed or both tools are unavailable, say so in the report
rather than substituting a paid review.

Review findings are claims too, whether they come from codex, grok,
CodeRabbit, or another agent. Before acting on one, reproduce it on the
branch; reading the code path is not enough, and another agent's "confirmed"
is not a reproduction. Then run the same reproduction on `origin/main`:

- Fails on the branch only: the branch introduced it. Fix it.
- Fails on both: it predates this change. Fix it here only when this issue's
  scope covers it and a real setup reaches it. Otherwise record it in the PR
  body or file an issue.
- Fails on neither: drop it, and say so.

Fix the smallest thing that resolves a finding, and do not let one widen the
issue's scope.

For a user-facing feature whose Web UI Fit is not an accepted
`Not applicable`, render the nearest existing web view against a
populated stack, such as `initial-30` or `../finfocus-demo`, with Playwright.
Start `finfocus --web --no-browser --port <port>` from that project, then
compare the page with the spec's `Web UI Fit` section. Run `make test-e2e-web`
when the hook, view, or shared layout changed. Stop the server afterward.

When the change can alter what a command prints or prices (`engine`,
`router`, `ingest`, `stackload`, config resolution, budgets, the web views),
compare the
real binary on a populated live stack, such as `initial-30` or
`../finfocus-demo`, built from `origin/main` and from the branch. Build each
in a throwaway detached worktree. Run them one at a time, because they share
the history store, with `FINFOCUS_CACHE_ENABLED=false`. Normalize ids, trace
ids, timestamps, and month-to-date windows, then diff. Explain each
remaining difference in the pull request body. A one-resource fixture
proves a claim but doesn't show what else changed.

Gates and reviews you start in the background write their results to files.
When one should have finished, read its output (`status.tsv`, logs, test
output) rather than waiting for a completion notice, which can fail to arrive.

Report actual failures and unavailable tools. Do not import ax-go's build-tag
matrix, surface/size gates, or assumptions about environmental lint failures.

## Phase 4 — Prepare the commit and pull request

[CLAUDE.md](../../CLAUDE.md) reserves commits for the user. Unless the user has
explicitly superseded that rule, complete the implementation, verification,
and review, then provide the exact file list and the `PR_MESSAGE.md` produced
below for the handoff. Explain this repository rule when it prevents
committing. Do not stop before the change is ready to review.

Before the commit and before `gh pr create`, follow
[pr-message](pr-message.md) in full. Do not write the commit message or the
pull request body by hand. A keyword that exists only in a commit message
does not close the issue when the repository squash-merges: GitHub reads the
pull request body.

- The claimed issue is `N`. Confirm that number with the issue detection in
  [pr-message](pr-message.md). Never take it from the branch prefix or from a
  `specs/` directory name.
- `PR_MESSAGE.md` is the commit message. Its first line is the pull request
  title. The pull request body is the file from the first blank line onward,
  so the subject is not repeated, and that body still contains `Closes #N`.
- The body must contain its own line `Closes #N` for the issue this pull
  request finishes. `Part of #N` does not close an issue. Keep the sections
  [pr-message](pr-message.md) requires. Also include the verdict for each
  claim from Verify the report, with the reproduction for each one fixed,
  the spec directory when there is one, and, for a user-facing feature, the
  web parity status: the hook's Go methods, the render check, and the
  follow-up issue number or the `Not applicable` reason.
- If this change does not finish `N`, stop. Finish the issue, or open the
  pull request against the child issue it does finish and close that child.
  Do not publish a body that only says `Part of`.
- Run the validation commands in [pr-message](pr-message.md) before
  committing. `PR_MESSAGE.md` stays gitignored and out of the commit. Use a
  breaking-change marker when warranted.

If the user authorizes committing, stage only the named files and commit with
`git commit -F PR_MESSAGE.md`. Preserve the current session's authorization
for pushing and opening a PR rather than asking again.

Write the pull request body to a temporary file outside the worktree and
pass it with `--body-file`. Check for an existing PR before creating one.
Leave the issue open for `Closes #N` to resolve on merge. Stop at the PR;
merging requires the user's instruction.

```bash
BRANCH="$(git branch --show-current)"
git push -u origin "$BRANCH"
gh pr create --repo "$REPO" --base main --head "$BRANCH" \
  --title "<first line of PR_MESSAGE.md>" --body-file "$PR_BODY_FILE"
```

Set `PR_BODY_FILE` to the body extracted from `PR_MESSAGE.md` and set the
title to that file's first line before execution.

Do not request a GitHub Copilot review (`gh pr edit --add-reviewer @copilot`
or the web button): each one is billed, and asking again after every fix commit
multiplies the cost. Before pushing commits that address review comments, run
`local-cli-review` with `--base origin/main` on the new HEAD instead.

## Phase 5 — Release or retain the claim

When the PR is open for a user-facing feature whose Web UI Fit is not an
accepted `Not applicable`, file the UX-only follow-up before releasing the
claim. Do not file one for an abandoned attempt or an exempt feature; those
go straight to the claim cleanup below. Check first that none exists for
this issue. Create the `web-ui` label
if it is absent, the same way as `processing:roadmap`:

```bash
gh label create web-ui --repo "$REPO" --color 1D76DB \
  --description "Web dashboard UX follow-up"
gh issue create --repo "$REPO" --label web-ui --label enhancement \
  --title "<conventional commit subject>" --body-file "$FOLLOWUP_BODY_FILE"
```

The body names the CLI issue and PR, the view it extends or adds, the Web UI
Fit notes, and UX-only acceptance criteria (layout, rendering, interaction,
copy, accessibility). It lists no engine, API, redaction, or data-shape work.
Do not assign a roadmap label. Filing the issue is outward-facing: follow the
session's authorization, as with the PR.

After opening the PR, or explicitly abandoning the attempt, record the PR or
remaining work in an issue comment. Re-read ownership before cleanup. Remove
the label only if you still own the winning claim and no other unreleased
claim needs it, then post the exact release marker:

```bash
gh issue edit "$N" --repo "$REPO" --remove-label processing:roadmap
gh issue comment "$N" --repo "$REPO" --body "release: $CLAIM"
```

If another unreleased claim exists, leave the label and release only your own
token. A losing worker must never remove the label. Verify the final comments
and label state; report cleanup failures instead of claiming release succeeded.

While waiting for a user decision or manual commit, retain the claim and say
why. Keep any worktree with uncommitted or unpushed work. Remove a completed
worktree only after confirming its work is preserved remotely and it is clean;
run removal from the original checkout and never force it.

## Phase 6 — Report and stop

Report the issue and selection reason, route and spec directory if any,
validation and review results (including which local CLI reviewers ran),
branch and worktree, PR URL or prepared handoff,
and the web parity result (follow-up issue number, or `Not applicable` and why),
and whether the claim is released or retained. Mention selection outside
`roadmap/current` explicitly.

End the report with the decision list from Phase 2, written out in the reply.
For each decision, give what you chose and why, then the other options you
considered. Put the ones the user is most likely to want changed first. Show at
most seven; if there are more, say how many and give the list file's full path.
If there were none, say so.

When the user overrules a decision, make the change, then propose a one-line
rule that would have settled it, and name where it belongs: `CLAUDE.md`, or the
relevant spec when it concerns one feature. Add it only when the user agrees.
If a rule already covers it, propose a clearer wording instead of a second
rule. If you know the user has overruled the same choice before, say so and
recommend the rule. A correction that applies only to this change needs no
rule; say that instead.

Do not pick another issue.
