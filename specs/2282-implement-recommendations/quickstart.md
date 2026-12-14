# Quickstart: Implement Recommendations

## See the new fields

```bash
cd my-pulumi-project
finfocus cost recommendations --output json --sort savings:desc \
  | jq '.recommendations[] | {resource_id, urn, location, action_detail}'
```

An entry whose `resource_id` names exactly one resource in the stack
carries `urn`, plus `location` when Pulumi recorded where it is declared.

## Use the MCP prompt

1. Register the server with your client, for example Claude Code:
   `claude mcp add finfocus -- finfocus mcp-server`.
2. Run the prompt `/mcp__finfocus__implement-recommendations`, optionally
   with `plan_path`, `min_monthly_savings`, `action`, and `limit`.
3. The agent reads `finfocus://skills/implement-recommendations` and
   works through the recommendations. It asks before any replacement,
   delete, or stateful edit. It never runs `pulumi up`, dismisses
   recommendations, or commits.

## Use the skill without MCP

```bash
npx skills add rshade/finfocus -s implement-recommendations
```

## Verify the feature locally (developers)

```bash
go test ./internal/engine/ -run LocateRecommendations
go test ./internal/stackload/ -run LocateRecommendations
go test ./internal/cli/ -run 'Recommendation|MCP|Skill'
go test -run 'TestMCPServer' ./test/integration/
```

The end-to-end check against `../finfocus-demo` is preview-only: edit,
`pulumi preview --json`, `finfocus cost projected --pulumi-json`, then
revert. Never run `pulumi up`, `destroy`, or `refresh` there.
