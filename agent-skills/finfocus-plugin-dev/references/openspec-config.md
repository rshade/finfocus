# OpenSpec config for a FinFocus plugin

A starting `openspec/config.yaml` for a plugin that plans changes with
OpenSpec. The rules come from mistakes made and caught in earlier FinFocus
plugins. Each one is something an agent got wrong at least once, or a rule
from the finfocus-spec contract that was easy to miss.

## How the file reaches the agent

Before each artifact the OpenSpec skills run
`openspec instructions <artifact> --change <name>`. The CLI adds `context:` to
every artifact's prompt, `rules.<artifact>:` to that artifact's prompt only,
and `operations.apply` and `operations.archive` guidance to those steps.
Archive also applies `rules.specs` when it syncs delta specs into the main
specs. Nothing validates a custom rule, so back each one with a test or
script that fails without it. Preview the prompt an agent gets with
`openspec instructions specs --change <name>`.

Write every rule as a quoted string. An unquoted entry that contains a colon
followed by a space, such as `Tested by: TestA`, parses as a YAML mapping, and
OpenSpec drops that artifact's whole rule list with only a warning.

Do not restate what OpenSpec's own instructions already say, such as the
500-character limit on a requirement's description and how a `MODIFIED`
requirement keeps its existing text.

## Template

Replace the `context:` lines with your plugin's facts: the provider API's
limits, where credentials come from, and which test data is ground truth that
agents must not edit. Leave version numbers out: `go.mod` has them, and a
copied version goes stale in every prompt.

```yaml
schema: spec-driven

context: |
  Plugin: finfocus-plugin-<name>, a FinFocus cost source for <provider>.
  Prices come from <source>. <Rate limits, credentials, read-only testdata.>

rules:
  proposal:
    - 'Name what is out of scope.'
    - 'If the change needs a new field, RPC or documented rule in finfocus-spec, say so and stop: the spec changes first, in its own repository.'
    - 'Removing or renaming an RPC behavior, a manifest field, a config key or an environment variable is a breaking change: mark the commit with "!" and a BREAKING CHANGE footer, and say so in the README.'
  specs:
    - 'Write a requirement only for behavior that exists in the default build and that a test exercises, never for a stub, a skipped test or a planned case.'
    - 'End every requirement, after its last scenario, with one line "Tested by: TestA, TestB" naming top-level Go tests, or "Tested by: none (reason)".'
    - 'A requirement about what a vendor API accepts (a filter, a meter, a SKU name) cites a recorded real response or a dated live check. A test that asserts the literal query text does not prove the vendor accepts it.'
    - 'A requirement promises a $0 cost only for a resource that is free. A resource the plugin cannot price gets NotSupportedError or NoDataError.'
  design:
    - 'Name the price source for every price: the provider API with the query used and the date, or a file with its source and date.'
    - 'For a rate-limited API, state the limit, what counts against it (retries included) and the backoff. Never retry a 429 in a loop.'
    - 'An RPC the plugin does not serve stays out of the GetPluginInfo capabilities and returns status.Error(codes.Unimplemented, ...); an advertised capability that returns Unimplemented fails conformance.'
    - 'When cost_breakdown is set, its values sum to cost_per_month within the spec tolerance; check the response with pluginsdk.ValidateGetProjectedCostResponse.'
    - 'Log to stderr through the SDK logger, with the trace id from pluginsdk.TraceIDFromContext. Stdout carries only the PORT= handshake line.'
  tasks:
    - 'Each task names the files it changes and ends with a "Verify:" command that fails while the task is undone.'
    - 'Pair every behavior task with the test task that proves it, and order the test first.'
    - 'Test inputs are recorded real data (pulumi preview --json output, real API responses), never a hand-written fixture with invented property names.'
    - 'Do not add or loosen lint configuration to make a task pass; report a pre-existing lint gap instead.'
    - 'A Go version bump moves every pin with it: go.mod, docker/Dockerfile, the go-version inputs in .github/workflows, the README prerequisites, and mise.toml or .tool-versions where the repo has one.'
    - 'Release Please owns CHANGELOG.md and the tags; never create either by hand. When the repo has a .goreleaser.yaml, a change to it passes goreleaser check and a snapshot build before any tag.'
    - 'End tasks.md with a group that runs make build, make test, make lint and make security.'

operations:
  apply:
    guidance:
      - 'Mark a task done only after its Verify command passes. Run it; do not infer the result.'
      - 'Break the code once for each new check and confirm that the check fails, then restore the code.'
      - 'Try a claim that something cannot be done, such as "no fix exists", before accepting it.'
      - 'Never edit ground-truth testdata (oracle outputs, recorded real inputs) to make a test pass. Stop and report instead.'
  archive:
    guidance:
      - 'Before archiving, run the check that every Tested by line names passing tests, and openspec validate --all --strict.'
```
