# Tasks: Opt-in install of public pricing plugins

**Input**: Design documents from `/specs/2575-public-plugin-autoinstall/`
**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/

**Tests**: Constitution Principle II. Tests are written before implementation
and live next to the code they cover.

**Organization**: Tasks are grouped by user story.

## Format: `[ID] [P?] [Story] Description`

## Phase 1: Setup

- [x] T001 Add `AutoInstall` to `RegistryEntry` in `internal/registry/entry.go` and `auto_install: true` only on `aws-public` and `azure-public` in `internal/registry/registry.json`
- [x] T002 [P] Accept optional `auto_install` in `internal/registry/custom_index.schema.json`

## Phase 2: Foundational

- [x] T003 Write `SelectPublicPlugins` and `PricingCoverage` tests in `internal/registry/autoinstall_test.go`, then implement them in `internal/registry/autoinstall.go`
- [x] T004 [P] Write `ResolveAutoInstall` tests in `internal/config/autoinstall_test.go`, then implement `internal/config/autoinstall.go` and the `plugin_host.auto_install` set/get path in `internal/config/config.go`
- [x] T005 [P] Register `plugin_host.auto_install` in `internal/config/descriptor.go`, `internal/config/view.go`, and `docs/src/content/docs/schemas/config-schema.json`

## Phase 3: User Story 1 - Price a plan with no plugins installed (Priority: P1)

**Goal**: An opted-in AWS plan installs `aws-public` once and prints one line.

**Independent Test**: `go test ./internal/cli/ -run TestApplyPublicInstall -count=1`

- [x] T006 [US1] Write installer tests in `internal/cli/autoinstall_test.go` for the success line, checksum options, and a second run that installs nothing
- [x] T007 [US1] Implement `applyPublicInstall` and `installPublicPricingPlugins` in `internal/cli/autoinstall.go`
- [x] T008 [US1] Call the installer from `executeCostProjected` in `internal/cli/cost_projected.go` and `internal/cli/parse_projected.go`, including the parser reopen

## Phase 4: User Story 2 - Leave the option off (Priority: P1)

**Goal**: Unset switch downloads nothing and overview still overlaps plugin startup.

**Independent Test**: `go test ./internal/cli/ -run 'TestOverviewPipeline_AutoInstall|TestApplyPublicInstall_Off' -count=1`

- [x] T009 [US2] Add root flag `--auto-install` in `internal/cli/root.go` and update `internal/cli/testdata/schema-root.golden.json`
- [x] T010 [US2] Resolve flag, then `FINFOCUS_AUTO_INSTALL`, then config, and return before any install when the switch is off

## Phase 5: User Story 3 - Choose which public plugin a plan needs (Priority: P2)

**Goal**: Azure, mixed, covered, ambiguous, and adapter cases follow the catalog.

**Independent Test**: `go test ./internal/registry/ -run 'SelectPublic|EmbeddedRegistryAutoInstall' -count=1`

- [x] T011 [US3] Cover Azure, mixed providers, covered providers, wildcards, carbon, ambiguous names, and `--adapter` in `internal/registry/autoinstall_test.go` and `internal/cli/autoinstall_test.go`

## Phase 6: User Story 4 - A download that fails (Priority: P2)

**Goal**: A failed download prints the reason and a bad environment value exits 2.

**Independent Test**: `go test ./internal/cli/ -run 'TestApplyPublicInstall_Failure|TestAutoInstallRejectsBadEnv' -count=1`

- [x] T012 [US4] Assert the failure line, the coverage-read line, and exit 2 for a bad `FINFOCUS_AUTO_INSTALL` in `internal/cli/autoinstall_test.go` and `internal/config/autoinstall_test.go`

## Phase 7: User Story 5 - Only the commands that price (Priority: P2)

**Goal**: Actual, estimate, and overview install. The analyzer does not. Overview waits only when the switch is on.

**Independent Test**: `go test ./internal/cli/ -run TestOverviewPipeline_AutoInstall -count=1`

- [x] T013 [US5] Call the installer from `executeCostActual` in `internal/cli/cost_actual.go` and from the three estimate paths in `internal/cli/cost_estimate.go`
- [x] T014 [US5] Delay plugin open in `(*OverviewPipeline).Run` only when the switch is on, and reopen after a parser install, in `internal/cli/overview_pipeline.go`
- [x] T015 [US5] Test the delayed open and the load-failure path in `internal/cli/overview_pipeline_test.go`

## Phase 8: User Story 6 - A reader can turn it on (Priority: P3)

**Goal**: Getting started, setup help, and the config schema name the switch.

**Independent Test**: `make docs-lint` and `go test ./internal/config/ -run TestKnownSettingsMatchSchema -count=1`

- [x] T016 [P] [US6] Document the switch in `docs/src/content/docs/getting-started/quickstart.md` and `docs/src/content/docs/getting-started/installation.md`
- [x] T017 [US6] Extend setup Long help in `internal/cli/setup.go` and regenerate `docs/src/content/docs/reference/cli/` with `make docs-cli`

## Phase 9: Web Parity

- [x] T018 Name `(*OverviewPipeline).Run`, `installPublicPricingPlugins`, and `(*webui.Server).handlePluginCatalog` in `specs/2575-public-plugin-autoinstall/contracts/http-api.md` (no new route; `internal/webui` does not import `registry`)
- [x] T019 Render Overview and Config against a populated stack without starting a download, and confirm Config lists `plugin_host.auto_install`
- [x] T020 Record the opt-in download in `CONTEXT.md` and the coverage rule in `CLAUDE.md`
- [ ] T021 File one UX-only `web-ui` follow-up for the dashboard status-line sentence

## Phase 10: Polish

- [ ] T022 Run `make validate`, `make test`, `make test-race`, `make lint`, `make docs-lint`, and `make docs-vale-branch`

## Dependencies

- T003, T004, and T005 block the command hooks.
- T007 blocks T008, T013, and T014.
- T016 and T017 can follow the flag text in T009.
- T021 follows the pull request, or the same session after the branch exists. The issue body must stay UX-only.

## Parallel examples

- T003, T004, and T005 touch different packages.
- T016 can proceed beside the Go tests.

## Implementation strategy

MVP is User Story 1 plus the off switch (User Story 2). Stories 3 and 4 are the same installer. Story 5 is the remaining call sites. Story 6 is docs.
