# finfocus Development Guidelines

Guidance for Gemini in this repository. `CLAUDE.md` holds the detailed,
package-level rules and `AGENTS.md` the shared conventions; read them before
changing code. Feature behavior lives in `specs/NNN-*/`.

## Active Technologies

- Go 1.27.4+ (`go.mod` / `mise.toml`) + `github.com/spf13/cobra`, `github.com/rshade/ax-go`, `github.com/pulumi/pulumi-cloud-sdk/go/apiclient`, `internal/engine`, `internal/pulumicloud`, `internal/esc`, `internal/webui`, `pkg/version` (2279-cost-push-pulumi)
- N/A (stateless outbound push; reads deployed state and writes metadata only to Pulumi Cloud) (2279-cost-push-pulumi)

## Commands

```bash
make tools   # Install the toolchain pinned in mise.toml
make build   # bin/finfocus
make test
make lint    # Can run longer than five minutes
make docs-lint
```

Tool and dependency versions are pinned in `mise.toml` and `go.mod`. When a Go
version changes, update `go.mod` first, then every Markdown reference
(`grep "Go.*1\." --include="*.md"`).

## Documentation Standards

- Run `make docs-lint` before committing documentation changes.
- A file with frontmatter must not have an H1: the frontmatter `title` is the
  page H1, so content starts with H2 or text.

## Testing

- **Testify only.** Use `require.*` for setup, error, and nil checks that must
  stop the test, and `assert.*` for value comparisons. Never write
  `if x != y { t.Errorf(...) }` or raw `t.Fatal`.
- Test every error return path with table-driven tests (`wantErr`,
  `errContains`): boundary values, partial batch failures, cleanup on error.
- Fuzz tests live in `internal/ingest/fuzz_test.go` and
  `internal/spec/fuzz_test.go`:
  `go test -fuzz=FuzzJSON$ -fuzztime=30s ./internal/ingest`.
- Benchmarks live in `test/benchmarks/`:
  `go test -bench=. -benchmem ./test/benchmarks/...`.
- `pulumi preview --json` nests resource state under `newState`. Ingest must
  read `inputs` and `type` there, or SKU and region extraction fails and
  pricing returns nothing.

<!-- MANUAL ADDITIONS START -->

## Workflow Restrictions

- **NEVER COMMIT**: Do not execute `git commit`. Always stop after `git add` and ask the user to review/commit.
<!-- MANUAL ADDITIONS END -->

## Recent Changes

- 2279-cost-push-pulumi: Added Go 1.27.4+ (`go.mod` / `mise.toml`) + `github.com/spf13/cobra`, `github.com/rshade/ax-go`, `github.com/pulumi/pulumi-cloud-sdk/go/apiclient`, `internal/engine`, `internal/pulumicloud`, `internal/esc`, `internal/webui`, `pkg/version`
