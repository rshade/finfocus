---
title: CI/CD Cost Tracking
description: Record a projected snapshot after each deploy, and daily costs on a schedule.
---

Run `finfocus cost history collect` as a post-deploy step so each successful
`pulumi up` adds one projected-cost snapshot. Later `view`, `diff`, and
`list` commands read that database and don't call plugins.

`collect` needs a stack in Pulumi Cloud. A self-managed backend, such as Amazon
S3 or local files, can't export earlier checkpoints, so `collect` stops with
exit code `2`. Leave that step out of the job. `collect-daily` still works,
because it doesn't read earlier checkpoints.

`collect` still needs the Pulumi CLI, stack credentials, and a cost plugin.
`--versions` doesn't remove those requirements.

## `--versions 1`

`--versions` defaults to `0`, which means no limit. A collect with the
default stores every successful `update` and `destroy` that isn't already
in the database.

`--versions 1` keeps only the newest successful checkpoint, then skips it
when that version is already stored. Use it after a deploy so the job
records the update that just finished. A retry that finds the same version
prints `No new versions to collect.` and doesn't call the pricing plugin again.

```bash
TO=$(date -u +%F)
FROM=$(date -u -d "$TO -14 days" +%F)
finfocus cost history collect --stack dev --versions 1
finfocus cost history collect-daily --stack dev --from "$FROM" --to "$TO"
```

`collect-daily` is a separate step. It prices actual cost and stores one
point per resource per UTC day. It doesn't read checkpoints and it doesn't
modify the projected database. The default window is the last 30 complete
UTC days. Days outside the response are left in the database.
In a job that keeps the history directory, `overview` and `cost actual` also save
the [billed days they fetch](./user-guide.md#billed-days-saved-automatically).
FinFocus v0.5.20 and later upgrade the daily file the first time they save to it,
and earlier versions can't open it afterward. Pin the same FinFocus version in every job
that shares the file. `--output json` prints how
many resources were stored, how many had no daily series, and which ones
failed.

`date` in these examples is GNU `date`. `$TO` is the start of the current
UTC day, and `$FROM` is 14 days earlier, so the request is 14 complete UTC
days. Resource-level AWS Cost Explorer data covers that long. A request
that starts earlier asks `aws-ce` v0.1.7 and later for estimated amounts on
the older days. The
[cost calculations](../cost-calculations.md) page describes that limit. A
plugin that bills a longer history can use a longer `--from`.

The parent `cost --stack` flag is required. History subcommands don't
declare a second copy.

## Where the database lives

Each stack of each project has one file, `<project>@<stack>.history.db`.
FinFocus takes the project from a fully qualified `--stack org/project/dev`,
otherwise from the `Pulumi.yaml` in the working directory or its closest
parent that has one.
Without a project, or for a database written by an earlier version, the
file is `<stack>.history.db`, with slashes in the stack name turned into
dashes. The [user guide](./user-guide.md) covers those older files.

The directory is `FINFOCUS_HISTORY_DIR`, then `cost.history.directory`,
then `history/` under the FinFocus home. The home is `$FINFOCUS_HOME`,
then `$PULUMI_HOME/finfocus`, then `~/.finfocus/`.

`FINFOCUS_HOME` overrides that home. Plugins and config use the same
directory, so a CI job that sets `FINFOCUS_HOME` must install plugins into
that home. A plugin installed only under the runner's real `~/.finfocus`
is invisible to the collect step.

## Between runs

Hosted runners delete the home directory when the job ends. The next run
continues the same timeline only when it restores the history directory. A
job that starts from an empty directory still records that run, and it has
no older snapshots or days to chart.

The history files hold costs and resource IDs, including ARNs, which contain
the AWS account ID. Don't cache that directory,
and don't upload it as a job artifact, in a public repository.

A cache isn't a backup. The next section states how long GitHub and GitLab
keep a cache and an artifact, and who can read each one. Copy the directory
somewhere you control when you need to keep it.

## GitHub Actions

`pulumi/actions@v7` installs the Pulumi CLI when `command` is omitted.
FinFocus releases are versioned archives such as
`finfocus-v0.4.0-linux-amd64.tar.gz`. The install script picks the archive
for the runner and checks its checksum. There is no raw
`finfocus-linux-amd64` asset on the release.

`actions/cache` restores the newest `history/` directory from earlier runs
on this branch, then from the default branch. Each key includes the run
id and the run attempt. An older cache misses that key, and a rerun does
too. `restore-keys` does the restore. GitHub doesn't
update a cache in place. A successful job saves a new cache under its own
key. The deploy workflow and the daily workflow share the `cost-history`
concurrency group, so only one of them writes that directory at a time.
`queue: max` keeps each waiting run, up to GitHub's limit of 100. A later
scheduled or manual collection waits behind a push that hasn't started.
`cancel-in-progress: false` leaves a deploy that's already running in
place. The next run restores the newest cache and collects the billed
window again.

Who can read it:

- A cache. Anyone who can open a pull request against the repository can
  read caches on the base branch. A fork can open that pull request.
  GitHub's [cache guidance][gh-cache] says not to store sensitive data there.
  GitHub deletes a cache that hasn't been accessed in 7 days. It also
  deletes older caches when the repository is over its cache size, 10 GB
  unless an administrator raises it
  ([eviction][gh-cache-limits]).
- An artifact. A signed-in user with read access to the repository can
  download it. In a public repository, that's any signed-in user. GitHub
  keeps artifacts for 90 days unless the repository sets another retention,
  and deleting the workflow run deletes the artifact
  ([downloading artifacts][gh-artifacts]).

A push to `main` isn't enough to keep the 14-day billed window. Add the
scheduled workflow below, on the default branch. GitHub runs
[`schedule`][gh-schedule] only from that branch, and it can start late. In
a public repository, GitHub turns scheduled workflows off after 60 days
without repository activity. A fork of a public repository starts with
those workflows off
([disabling a workflow][gh-disable]).

The cache and upload steps are skipped when the repository is public.
`collect-daily` exports the stack. The job needs the Pulumi CLI on `PATH`.

```yaml
name: deploy infrastructure

on:
  push:
    branches: [main]

concurrency:
  group: cost-history-${{ github.ref_name }}
  cancel-in-progress: false
  queue: max

permissions:
  actions: write
  contents: read

jobs:
  deploy:
    runs-on: ubuntu-latest
    env:
      FINFOCUS_HOME: ${{ github.workspace }}/.finfocus
    steps:
      - uses: actions/checkout@v4

      - name: restore cost history
        if: github.event.repository.visibility != 'public'
        uses: actions/cache@v4
        with:
          path: .finfocus/history
          key: "cost-history-${{ github.ref_name }}-\
            ${{ github.run_id }}-${{ github.run_attempt }}"
          restore-keys: |
            cost-history-${{ github.ref_name }}-

      - name: set up Pulumi
        uses: pulumi/actions@v7

      - name: deploy the stack
        run: pulumi up -y --stack dev
        env:
          PULUMI_ACCESS_TOKEN: ${{ secrets.PULUMI_ACCESS_TOKEN }}

      - name: install finfocus
        run: |
          curl -fsSL https://finfocus.dev/install.sh | sh

      - name: record the cost snapshot
        run: |
          TO=$(date -u +%F)
          FROM=$(date -u -d "$TO -14 days" +%F)
          finfocus cost history collect --stack dev --versions 1
          finfocus cost history collect-daily --stack dev \
            --from "$FROM" --to "$TO"
        env:
          PULUMI_ACCESS_TOKEN: ${{ secrets.PULUMI_ACCESS_TOKEN }}

      - name: upload cost history
        if: github.event.repository.visibility != 'public'
        uses: actions/upload-artifact@v4
        with:
          name: cost-history
          path: .finfocus/history
```

`workflow_dispatch` runs the same job without waiting for the cron. The
schedule itself still has to live on the default branch.

```yaml
name: collect daily costs

on:
  schedule:
    - cron: "17 6 * * *"
  workflow_dispatch:

concurrency:
  group: cost-history-${{ github.ref_name }}
  cancel-in-progress: false
  queue: max

permissions:
  actions: write
  contents: read

jobs:
  collect:
    runs-on: ubuntu-latest
    env:
      FINFOCUS_HOME: ${{ github.workspace }}/.finfocus
    steps:
      - uses: actions/checkout@v4

      - name: restore cost history
        if: github.event.repository.visibility != 'public'
        uses: actions/cache@v4
        with:
          path: .finfocus/history
          key: "cost-history-${{ github.ref_name }}-\
            ${{ github.run_id }}-${{ github.run_attempt }}"
          restore-keys: |
            cost-history-${{ github.ref_name }}-

      - name: set up Pulumi
        uses: pulumi/actions@v7

      - name: install finfocus
        run: |
          curl -fsSL https://finfocus.dev/install.sh | sh

      - name: record daily costs
        run: |
          TO=$(date -u +%F)
          FROM=$(date -u -d "$TO -14 days" +%F)
          finfocus cost history collect-daily --stack dev \
            --from "$FROM" --to "$TO"
        env:
          PULUMI_ACCESS_TOKEN: ${{ secrets.PULUMI_ACCESS_TOKEN }}

      - name: upload cost history
        if: github.event.repository.visibility != 'public'
        uses: actions/upload-artifact@v4
        with:
          name: cost-history
          path: .finfocus/history
```

Install a cost plugin into `$FINFOCUS_HOME` before the collect step, and
give the job the cloud credentials that plugin expects. Those steps depend
on the plugin, so they aren't pinned here.

[gh-cache]: https://docs.github.com/en/actions/reference/workflows-and-actions/dependency-caching
[gh-cache-limits]: https://docs.github.com/en/actions/reference/workflows-and-actions/dependency-caching
[gh-artifacts]: https://docs.github.com/en/actions/how-tos/manage-workflow-runs/download-workflow-artifacts
[gh-schedule]: https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#schedule
[gh-disable]: https://docs.github.com/en/actions/how-tos/manage-workflow-runs/disable-and-enable-workflows

## GitLab CI

GitLab cache paths are relative to the project directory. Set
`FINFOCUS_HOME` inside the workspace, then cache `.finfocus/history/`.
`STACK` is the Pulumi stack name. The job image needs `pulumi`,
`finfocus`, and a cost plugin on `PATH`. Use the cache and the artifact
only in a private project.

GitLab doesn't update a cache by a new key. The same `key` is the copy the
next pipeline restores, when the runner can read it. Cache files live on
the runner, or in object storage when a distributed cache is configured.
Treat a missing cache as normal. A
[`resource_group`][gl-resource-group] lets one of these jobs run at a time,
so two pipelines don't start from the same copy.

Who can read it:

- A cache. GitLab appends `-protected` when the pipeline is for a protected
  branch or tag the user can merge, or when the user is a Maintainer or
  Owner. Other pipelines get `-non_protected`
  ([cache key names][gl-cache-keys]). The key below includes the stack and
  the branch, so another branch doesn't read this history.
- An artifact. The default [`artifacts:access`][gl-access] is `all`. In a
  public project, that lets anyone download the artifact, including
  anonymous users. `developer` limits download to the Developer, Maintainer,
  and Owner roles. Job artifacts expire after 30 days unless `expire_in`
  sets another lifetime. A cache is the reusable copy, and GitLab describes
  it as safe to lose ([cache and artifacts][gl-cache]).

Create the daily run as a [pipeline schedule][gl-schedule] on the default
branch. The schedule runs as its owner, and that user must be allowed to
merge to the branch. If the owner is blocked or removed, the schedule
becomes inactive until someone takes ownership. GitLab doesn't turn a
public project's schedule off after 60 days of inactivity. The `rules`
below select that schedule. A push still uses the deploy job.

```yaml
deploy:
  stage: deploy
  resource_group: cost-history
  rules:
    - if: $CI_PIPELINE_SOURCE == "push" &&
        $CI_COMMIT_BRANCH == $CI_DEFAULT_BRANCH
  variables:
    FINFOCUS_HOME: $CI_PROJECT_DIR/.finfocus
    STACK: dev
  script:
    - pulumi up -y --stack "$STACK"
    - finfocus cost history collect --stack "$STACK" --versions 1
    - TO=$(date -u +%F)
    - FROM=$(date -u -d "$TO -14 days" +%F)
    - finfocus cost history collect-daily --stack "$STACK"
      --from "$FROM" --to "$TO"
  cache:
    key: cost-history-$STACK-$CI_COMMIT_REF_SLUG
    paths:
      - .finfocus/history/
  artifacts:
    access: developer
    expire_in: 30 days
    paths:
      - .finfocus/history/

collect-daily:
  stage: deploy
  resource_group: cost-history
  rules:
    - if: $CI_PIPELINE_SOURCE == "schedule"
  variables:
    FINFOCUS_HOME: $CI_PROJECT_DIR/.finfocus
    STACK: dev
  script:
    - TO=$(date -u +%F)
    - FROM=$(date -u -d "$TO -14 days" +%F)
    - finfocus cost history collect-daily --stack "$STACK"
      --from "$FROM" --to "$TO"
  cache:
    key: cost-history-$STACK-$CI_COMMIT_REF_SLUG
    paths:
      - .finfocus/history/
  artifacts:
    access: developer
    expire_in: 30 days
    paths:
      - .finfocus/history/
```

The cache is what the next pipeline restores. The artifact is the copy you
can download from this pipeline.

[gl-resource-group]: https://docs.gitlab.com/ci/yaml/#resource_group
[gl-cache-keys]: https://docs.gitlab.com/ci/caching/#cache-key-names
[gl-access]: https://docs.gitlab.com/ci/yaml/#artifactsaccess
[gl-cache]: https://docs.gitlab.com/ci/caching/#how-cache-is-different-from-artifacts
[gl-schedule]: https://docs.gitlab.com/ci/pipelines/schedules/

## Shell wrapper

```bash
#!/bin/bash
# Deploy one stack, record that checkpoint, and store daily actuals.
set -euo pipefail

STACK="${1:?Usage: deploy-and-track.sh <stack-name>}"

echo "Deploying stack: $STACK"
pulumi up -y --stack "$STACK"

echo "Recording cost snapshot..."
TO=$(date -u +%F)
FROM=$(date -u -d "$TO -14 days" +%F)
finfocus cost history collect --stack "$STACK" --versions 1
finfocus cost history collect-daily --stack "$STACK" --from "$FROM" --to "$TO"

echo "Done. View cost history with:"
echo "  finfocus cost history view --stack $STACK"
```

## Pulumi Automation API

Call collect only after `Up` reports `succeeded`. `SelectStackLocalSource`
selects a stack from a local program directory. `SelectStack` takes a
`Workspace`, not a directory string.

```go
stack, err := auto.SelectStackLocalSource(ctx, "dev", workDir)
if err != nil {
    return err
}
result, err := stack.Up(ctx)
if err != nil {
    return err
}
if result.Summary.Result != "succeeded" {
    return fmt.Errorf("pulumi up result %q", result.Summary.Result)
}
cmd := exec.Command("finfocus", "cost", "history", "collect",
    "--stack", "dev", "--versions", "1")
cmd.Stdout = os.Stdout
cmd.Stderr = os.Stderr
if err := cmd.Run(); err != nil {
    return fmt.Errorf("record cost snapshot: %w", err)
}
```

The program still needs `context`, `fmt`, `os`, `os/exec`, and
`github.com/pulumi/pulumi/sdk/v3/go/auto` imported. `finfocus` must be on
`PATH` for the process that runs the hook.
