# Feature Specification: Say why an overview resource is unpriced

**Feature Branch**: `2283-overview-unpriced-reason`
**Created**: 2026-12-14
**Status**: Implemented
**Input**: GitHub issue #2453

## User Scenarios & Testing *(mandatory)*

### User Story 1 - The totals note does not suggest installing a plugin that is already installed (P1)

A user whose plugin declines a resource type runs `finfocus overview` and reads
which plugin declined which type, and why.

**Independent Test**: overview a state whose only resource a loaded plugin declines.

**Acceptance Scenarios**:

1. **Given** every unpriced resource was declined, **When** nothing has a price,
   **Then** the note names the first type, plugin and reason, and counts distinct reasons.
2. **Given** no plugin is loaded, **Then** the install advice is unchanged.
3. **Given** some unpriced resource has no decline, **Then** the install advice is unchanged.

### User Story 2 - The resource detail lists the declines (P2)

The terminal UI detail and the web Overview detail list each declining plugin.

**Independent Test**: open a declined resource in each.

**Acceptance Scenarios**:

1. **Given** a declined resource, **Then** the detail shows `Declined by <plugin>: <reason>`.
2. **Given** a failed lookup, **Then** the existing error is shown and no decline.
3. **Given** a declined resource, **When** run with `--output json` or `ndjson`,
   **Then** its row has `unpriced` and `errors[]` has no entry for it.

### User Story 3 - List every unpriced resource on request (P2)

A user troubleshooting partial coverage asks for the list, on the CLI or the web.

**Independent Test**: a stack with priced and declined resources.

**Acceptance Scenarios**:

1. **Given** partial coverage, **When** run with `--show-unpriced`, **Then** the list
   has as many resources as the coverage count leaves out.
2. **Given** partial coverage on the web, **Then** the link under the Overview table
   opens the same list, and it is absent when nothing is left out.

### Edge Cases

- A plugin failure alongside a decline is a failure, not a decline.
- Deleting rows and `pulumi:` bookkeeping rows do not affect the note.
- A reason with line breaks is shown on one line in the note.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Declines MUST come from the engine's existing decline notes, in the same "plugin: reason" form.
- **FR-002**: The note MUST name plugin and type when every unpriced projected row was declined.
- **FR-003**: Otherwise the existing note MUST be unchanged.
- **FR-004**: A declined resource MUST NOT become an error row or change the Warn column.
- **FR-005**: The terminal UI and web detail MUST list the declines from Go-built strings.
- **FR-006**: JSON and NDJSON rows MUST carry the declines in an optional `unpriced`
  string array, and MUST NOT add them to `errors[]`. This replaces the issue's
  `errors[]` wording (owner decision, 2026-12-14).
- **FR-006a**: `unpriced` MUST be set only on rows the projected coverage counts, so
  deleting, `pulumi:` bookkeeping and live allocation rows never carry it and a JSON
  consumer counts the same resources as the coverage note.
- **FR-006b**: A failed pricing call MUST name the plugin in the list and detail,
  with any earlier declines. Error text appears in terminal output only; the web
  shows the plugin and gRPC status code.
- **FR-007**: Partial coverage MUST NOT add per-decline lines by default.
  `overview --show-unpriced` MUST list, after the plain table, each resource the
  projected coverage counts as unpriced, with its declines or failure.
- **FR-008**: The web Overview MUST link to an unpriced page under its table when
  the projected total leaves a resource out. All strings come from Go.

## Web UI Fit *(mandatory)*

- **Disposition**: Extends Overview; new view `#/unpriced`, reached only from the Overview link, with Overview current in the nav (owner decision, 2026-12-14)
- **Web data**: the totals note, the decline lines, and the unpriced list with its link text
- **Layout fit**: totals bar note; "Not priced" list in the detail; a link under the Overview table; a captioned table that stacks on narrow windows
- **Additions**: none
- **Render evidence**: Playwright Chromium against a two-stack fixture (light, dark, wide, narrow) on 2026-12-14
- **Follow-up issue scope**: UX only (layout, copy, accessibility)

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: With a plugin that declines the type, no overview surface advises installing a plugin.
- **SC-002**: With no plugin, default CLI output is byte-identical to before.
