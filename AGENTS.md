---
title: "Agents"
description: "Repository guidelines for AI agents working with the FinFocus codebase"
layout: "docs"
---

## Repository Guidelines

`CLAUDE.md` holds the detailed, package-level rules. Feature behavior lives in
`specs/NNN-*/`. Tool and dependency versions are pinned in `mise.toml` and
`go.mod`; do not restate them here.

### Layout

- Go CLI in `cmd/finfocus`, logic in `internal/`, nested plugin modules in
  `plugins/`.
- Fixtures live in `examples/`, `testdata/`, and `test/e2e/fixtures/`.
- Docs are in `docs/`; scripts in `scripts/`; build artifacts in `bin/`.

### Commands

- `make tools`: install the toolchain pinned in `mise.toml`.
- `make build`: build `bin/finfocus`.
- `make test` | `make test-race`: unit tests.
- `go test -run TestName ./path/to/package`: one test.
- `make lint`: `golangci-lint`, `markdownlint`, and `actionlint`. It can run
  longer than five minutes.
- `make validate`: `go mod tidy -diff` and `go vet`.
- `make docs-lint`: lint docs after Markdown edits.

Run `make lint` and `make test` before calling work done.

### Go Conventions

- `gofmt`; imports grouped as standard library, third-party, internal.
- No `init()` and no global variables (lint rule).
- `//nolint:lintername` only with a written reason.
- CLI flags are kebab-case; environment variables are `FINFOCUS_*`.
- Wrap errors with `%w`; sentinel errors are `var ErrName = errors.New(...)`.
- Pass `context.Context` through request lifecycles.
- Log through `internal/logging` (`logging.FromContext(ctx)`) with `component`
  and `operation` fields.

### Testing

- **Testify only**: `require.*` for setup failures and nil checks, `assert.*`
  for value comparisons. Never `if got != want { t.Errorf(...) }`.
- Table-driven tests with `wantErr` / `errContains`; cover failure paths.
- Use fixtures from `testdata/` or `examples/` over large literals.
- Plugin behavior gets conformance coverage in `internal/conformance`.

### Documentation

- Docs use frontmatter with `title`, `description`, and `layout`. The `title`
  is the H1, so content starts with H2 or body text.

### Commits and PRs

- Do not commit unless asked.
- Conventional Commits (`feat:`, `fix:`, `chore:`...).
- One logical change per PR, with a summary, linked issues, and a test plan.
- Never edit `CHANGELOG.md`; release-please manages it.

### Security

- Never commit secrets; use `FINFOCUS_PLUGIN_*` variables or
  `~/.finfocus/config.hujson`.
- Scrub Pulumi plan fixtures of real identifiers.

### Out of Scope

- **Mixed currencies are not supported.** The provider bills a stack in one
  currency, so every cost, budget, and recommendation in a result shares it.
  The existing checks that return an error or withhold a total are enough.
  Do not add handling or tests for that case, do not file issues about it, do
  not list it as a limitation or open question in a pull request, and drop
  review findings that only matter there.

### User-Facing CLI Features

- Constitution Principle VII (Web Parity): the spec has a `Web UI Fit`
  section, an `internal/webui` hook that calls the CLI's Go method is part of
  the feature, and a UX-only `web-ui` follow-up issue is filed on completion.
  A feature with no web surface records `Not applicable` and a reason instead.
- Layout: `docs/src/content/docs/architecture/web-ui.md`.

### Plugins

- `finfocus plugin init` scaffolds a plugin that implements the finfocus-spec
  protocol. Installs live in `~/.finfocus/plugins/<name>/<version>/`.
- Check one with `finfocus plugin validate` and `finfocus plugin certify`.
