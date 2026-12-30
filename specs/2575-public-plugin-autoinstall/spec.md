# Feature Specification: Opt-in install of public pricing plugins

**Feature Branch**: `2575-public-plugin-autoinstall`
**Created**: 2026-12-30
**Status**: Draft
**Input**: GitHub issue #2473. When a user opts in, FinFocus installs the
public pricing plugins a plan needs before it prices that plan.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Price a plan with no plugins installed (Priority: P1)

A user with an empty plugin home turns the option on and asks for the
projected cost of an AWS plan. FinFocus installs the one public pricing
plugin that covers AWS, prices the plan, and prints one line on the error
stream naming the plugin, its version, and the provider. A second run of
the same command installs nothing.

**Why this priority**: This is the acceptance case. Without it the option
does not remove the manual install step.

**Independent Test**: Turn the option on, point the tool at an empty plugin
home, and run projected cost against an AWS plan. The plan is priced, the
error stream has exactly one install line, and a repeat run adds no second
install line.

**Acceptance Scenarios**:

1. **Given** the option is on and no plugins are installed, **When** the
   user asks for the projected cost of an AWS plan, **Then** the public AWS
   pricing plugin is installed, the plan is priced, and the error stream
   shows `Installed aws-public vX.Y.Z for provider aws` (the `v` prefix is
   added when the installed version lacks it).
2. **Given** that plugin is already installed, **When** the user asks again,
   **Then** nothing is downloaded and no install line is printed.
3. **Given** the user asked for JSON or NDJSON, **When** a plugin is
   installed, **Then** the install line is still on the error stream and
   standard output is only the pricing result.

---

### User Story 2 - Leave the option off (Priority: P1)

A user who never turns the option on sees the same behavior as today. No
download starts. The existing hint that nothing is installed, and that
`finfocus setup` can install plugins, still appears when a pricing command
has no plugins.

**Why this priority**: The option is opt-in. A default that downloads and
runs plugins would be a separate product decision.

**Independent Test**: With the option unset, run a pricing command against
an empty plugin home. No plugin directory appears, and the existing
no-plugins hint is unchanged.

**Acceptance Scenarios**:

1. **Given** the option is unset in the flag, the environment, and config,
   **When** any command runs, **Then** no public plugin is downloaded.
2. **Given** the user passes the flag as off while config turns it on,
   **When** a pricing command runs, **Then** nothing is downloaded.
3. **Given** the environment variable is empty, **When** config turns the
   option on, **Then** the option is on.

---

### User Story 3 - Choose which public plugin a plan needs (Priority: P2)

The choice comes from the published catalog, not from a list baked into the
program. Today that catalog marks only the public AWS and Azure pricing
plugins. An Azure plan installs the public Azure plugin. A plan that uses
both installs both. A provider that already has an installed pricing plugin
installs nothing. A plugin that needs credentials is never installed. A
provider with two marked public plugins installs none of them, and the
error stream names both and tells the user to install one by hand.

**Why this priority**: Installing the wrong plugin, or a credentialed one,
would send the user a binary they did not ask for.

**Independent Test**: Run projected cost, with the option on, against an
Azure plan, a mixed AWS and Azure plan, a plan whose provider is already
covered, and a catalog fixture that marks two public plugins for one
provider.

**Acceptance Scenarios**:

1. **Given** the option is on and no plugins are installed, **When** the
   plan uses only Azure, **Then** only the public Azure pricing plugin is
   installed, with one line `Installed azure-public vX.Y.Z for provider azure`.
2. **Given** the plan uses AWS and Azure and neither is covered, **When**
   the user prices it, **Then** both public plugins are installed and each
   provider gets its own line. A plugin that covers two providers is
   downloaded once.
3. **Given** an installed plugin lists that provider by name and can price
   or retrieve cost, **When** the user prices a plan of that provider,
   **Then** nothing is installed. A carbon-only plugin does not cover the
   provider. A plugin that advertises every provider with a wildcard does
   not cover it. An installed plugin that is not in the catalog covers the
   providers named in its own manifest.
4. **Given** two catalog entries are marked for automatic install for the
   same provider, **When** the user prices that provider, **Then** neither
   is installed and the error stream shows `More than one public pricing
   plugin can price provider <provider> (<name>, <name>). Run "finfocus
   plugin install" to choose one.` Names are in alphabetical order.
5. **Given** the catalog marks no public pricing plugin for a provider,
   **When** the user prices it, **Then** nothing is installed and no extra
   line is printed. The usual unpriced result remains.
6. **Given** the user named an adapter, **When** the matching public plugin
   is the one the plan needs, **Then** only a catalog entry whose name or
   alias equals that adapter is installed. A different public plugin is not
   installed in its place.
7. **Given** a plugin requires credentials or is otherwise not marked for
   automatic install, **When** the plan needs its provider, **Then** that
   plugin is never downloaded.

---

### User Story 4 - A download that fails (Priority: P2)

A failed download, including a checksum that does not match, prints the
reason on the error stream and leaves the usual unpriced result. The
pricing command keeps its own exit status. A value of the environment
variable that is not a boolean is a user-input error and stops the command
before any download.

**Why this priority**: A silent failure, or a download that skips the
checksum, would hide a broken or substituted plugin.

**Independent Test**: Point the installer at a failing download and at a
checksum mismatch. Confirm the reason is printed, no plugin is left as
current, and the pricing result is unpriced. Set the environment variable
to `yes` and confirm the command exits as a validation error.

**Acceptance Scenarios**:

1. **Given** the download fails or the checksum does not match, **When**
   the user prices the plan, **Then** the error stream shows `Could not
   install <name> for provider <provider>: <reason>`, the results stay
   unpriced with the usual message, and the command's exit status is the
   pricing command's status.
2. **Given** the environment variable is set to anything other than `1`,
   `true`, `0`, or `false` (any letter case), **When** a command that
   consults the option runs, **Then** the command exits as a user-input
   error and names `FINFOCUS_AUTO_INSTALL`.
3. **Given** the tool cannot read the installed plugins or the published
   catalog, **When** the user prices a plan, **Then** it prints the reason,
   installs nothing, and continues with the usual unpriced result.

---

### User Story 5 - Only the commands that price (Priority: P2)

The option applies to projected cost, actual cost, estimate, the overview
(including its text interface), and the web dashboard. The policy analyzer
never installs a plugin. Commands that open plugins for another purpose do
not install one. A projected-cost run that returns before pricing, because
the plan is unchanged, does not install.

**Why this priority**: Installing from every command would download plugins
during analysis and during commands that never price.

**Independent Test**: With the option on and an empty plugin home, run the
analyzer and a command that does not price. Confirm no plugin appears.
Run overview and the dashboard with the option on and confirm the public
plugin is installed before rows are priced.

**Acceptance Scenarios**:

1. **Given** the option is on, **When** the user runs the policy analyzer,
   **Then** no plugin is downloaded.
2. **Given** the option is on, **When** the user runs projected cost, actual
   cost, estimate (a plan, a single resource, or the interactive form), or
   overview, **Then** missing public pricing plugins for that plan are
   installed before pricing.
3. **Given** the option is on and the input is a parser project, **When**
   overview or the dashboard runs, **Then** plugins that are already
   installed still start in time to parse, and a public plugin installed
   from the parsed resources is opened before pricing.
4. **Given** the option is off, **When** overview runs, **Then** plugin
   startup still overlaps loading the plan, as it does today.

---

### User Story 6 - A reader can turn it on (Priority: P3)

Getting started and the `finfocus setup` reference say how to turn the
option on. Setup itself keeps its fixed plugin list and does not read a
plan. The configuration page lists the new setting.

**Why this priority**: The acceptance criteria require the docs. Setup's
fixed list is a different job and stays as it is.

**Independent Test**: Read the getting-started pages and the setup
reference and follow them to turn the option on. Open the configuration
page and see the setting. Run setup and confirm it still installs only its
fixed list.

**Acceptance Scenarios**:

1. **Given** a reader opens getting started, **When** they look for how
   pricing plugins are installed, **Then** the page names the flag
   `--auto-install`, the config key `plugin_host.auto_install`, and the
   environment variable `FINFOCUS_AUTO_INSTALL`.
2. **Given** a reader opens the setup reference, **When** they read the
   description, **Then** it says setup installs its own fixed list and does
   not read a plan, and it points at the option for plan-based installs.
3. **Given** the user opens the dashboard configuration page, **When** the
   settings load, **Then** `plugin_host.auto_install` is listed and defaults
   to off. Changing it applies on the next dashboard start.

### Edge Cases

- Provider tokens `unknown`, `pulumi`, an empty name, and `*` are ignored.
  `aws-native` is the AWS provider. A Terraform `aws_*` type is AWS and an
  `azurerm_*` type is Azure. The resource's own provider is used when it is
  set to a real provider name.
- A deprecated catalog entry is not a candidate. If it is already installed
  and it prices an explicit provider, it still covers that provider.
- Install uses the published catalog only. A custom registry is ignored
  even when an entry there sets the same mark. The download requires the
  catalog checksum file and never skips the checksum. The newest published
  release is acceptable, matching `finfocus plugin install`.
- The same plugin is recorded the way a manual install is recorded, so the
  next run discovers it.
- Install progress is not written to standard output.
- The web dashboard does not gain a new page or a new payload. Install
  sentences stay on the server error stream for this feature. A later issue
  adds the status-line sentence only.
- `finfocus-action` and its `install-plugins` input are out of scope. An
  already installed plugin covers its provider either way.
- Turning the option on by default is out of scope.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: The option MUST default to off. It is on only when the user
  sets the root flag `--auto-install`, the environment variable
  `FINFOCUS_AUTO_INSTALL`, or the config key `plugin_host.auto_install`.
  An explicit flag wins, including `--auto-install=false`. Otherwise the
  environment variable wins over config. Accepted variable values are `1`,
  `true`, `0`, and `false`, in any letter case. Any other value is a
  user-input error on a command that consults the option.
- **FR-002**: With the option off, projected cost, actual cost, estimate,
  overview, and the dashboard MUST behave as they do today, including
  plugin startup overlapping plan load and the existing no-plugins hint.
- **FR-003**: With the option on, projected cost, actual cost, estimate
  (plan, single resource, and interactive), and overview, including the
  text interface and the web dashboard, MUST install missing public pricing
  plugins after the plan's providers are known and before pricing. A
  projected-cost run that returns before pricing MUST NOT install.
- **FR-004**: The policy analyzer MUST NOT install a plugin. Commands that
  open plugins without pricing a plan MUST NOT install one.
- **FR-005**: Candidates MUST come from the published catalog's automatic
  install mark. The program MUST NOT contain its own provider-to-plugin
  list. Plugins that are not marked, including credentialed billing
  plugins, MUST NOT be installed. Custom registries MUST NOT add
  candidates.
- **FR-006**: An installed plugin covers a provider only when that provider
  is named explicitly (not by a wildcard) and the plugin can price or
  retrieve cost. An installed plugin that is not in the catalog covers the
  providers named in its manifest. A carbon-only plugin does not cover a
  provider.
- **FR-007**: When one marked plugin covers a provider, the tool MUST
  install it through the same catalog install a person runs by hand,
  require the checksum file, and never skip the checksum. The success line
  MUST be `Installed <name> v<version> for provider <provider>`.
- **FR-008**: When two or more marked plugins cover one provider, the tool
  MUST install none of them and MUST print the ambiguous line in User
  Story 3, with the names sorted alphabetically.
- **FR-009**: A failed download or checksum mismatch MUST print `Could not
  install <name> for provider <provider>: <reason>` and MUST leave the
  usual unpriced result. That failure MUST NOT change the pricing
  command's exit status. A failure to read installed plugins or the catalog
  MUST print the reason, install nothing, and continue.
- **FR-010**: When the user named an adapter, a candidate is eligible only
  when its catalog name or alias equals that adapter.
- **FR-011**: Getting started and the setup reference MUST say how to turn
  the option on. Setup MUST keep its fixed plugin list and MUST NOT read a
  plan. The configuration page MUST show `plugin_host.auto_install`.
- **FR-012**: The dashboard MUST price through the same install step as
  overview. This feature adds no new dashboard route and no new payload.
  Install sentences for a dashboard run stay on the server error stream.

### Key Entities

- **Automatic-install mark**: A published-catalog flag on a public pricing
  plugin. It is data, not a name hardcoded in the program. Today it is set
  only on the public AWS and Azure pricing plugins.
- **Provider coverage**: The set of providers an already installed plugin
  can price or retrieve cost for, by explicit provider name.
- **Install choice**: For one provider, either the single marked plugin to
  install, or the sorted list of marked plugins when the choice is
  ambiguous.

## Web UI Fit *(mandatory)*

- **Disposition**: Extends Overview and Config.
- **Web data**: The dashboard already prices through the overview session.
  With the option on, that session installs the public pricing plugins
  before it prices, so Overview shows the same priced rows as the command
  line. The existing plugin catalog view then lists the installed plugins.
  No new values are sent to the browser. The configuration page lists the
  new setting because it lists every setting, and the setting defaults to
  off. A change there applies the next time the dashboard starts.
- **Layout fit**: No new slot. Install sentences stay on the server error
  stream. The status line that would repeat them in the page is the
  follow-up.
- **Additions**: None.
- **Render evidence**: During implementation, render Overview and Config
  for a populated stack in the browser. The render must not start a
  download. The check confirms those views still load and that Config shows
  `plugin_host.auto_install`.
- **Follow-up issue scope**: UX only. A status-line sentence that public
  pricing plugins were installed. No engine, API, redaction, or data-shape
  work.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: With the option off, a pricing command against an empty plugin
  home downloads zero plugins.
- **SC-002**: With the option on and an empty plugin home, one AWS plan is
  priced after exactly one public AWS plugin install, and a repeat of that
  command downloads zero plugins.
- **SC-003**: An Azure plan installs the public Azure plugin. A mixed plan
  installs both. A covered provider installs none. Two marked plugins for
  one provider install none.
- **SC-004**: A failed or checksum-mismatched download names the plugin,
  the provider, and the reason on the error stream, and the result stays
  unpriced.
- **SC-005**: The policy analyzer downloads zero plugins while the option
  is on.
- **SC-006**: A reader of getting started and the setup reference can turn
  the option on without reading source. The configuration page shows the
  setting.

## Assumptions

- The published catalog is the source of which plugins may be installed
  automatically. Marking a new public pricing plugin is a catalog change,
  not a code change.
- "The newest published release" matches what `finfocus plugin install`
  already does. This feature does not pin a version.
- A plugin that can price or retrieve cost is the kind that covers a
  provider. Recommendation-only, score-only, carbon-only, and usage-only
  plugins do not.
- The dashboard and the command line share one pricing session, so the
  dashboard does not need its own install control in this feature.
- Install lines are operational sentences, not warnings, so they are not
  prefixed with `Warning:`.
- An empty passphrase is valid. A rejected passphrase fails the load and
  installs nothing.

## Out of Scope

- Turning the option on by default.
- Changing the fixed plugin list that `finfocus setup` installs.
- `finfocus-action` and its `install-plugins` input.
- Installing credentialed plugins, or installing from a custom registry.
- A new dashboard page, payload, or status-line sentence. The status line
  is a follow-up issue.
- Adding a provider-to-plugin table in the program.
