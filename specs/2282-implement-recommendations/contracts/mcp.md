# Contract: MCP prompt, resource, and instructions

Served by ax-go v0.10.0 from declarations on the `cost recommendations`
command, on `finfocus mcp-server` (stdio and `--transport=http`) and on
`finfocus --mcp`.

## Prompt

```json
{
  "name": "implement-recommendations",
  "title": "Implement cost recommendations",
  "description": "Apply FinFocus cost recommendations to this Pulumi program: locate each resource, classify the change with a preview, ask before risky edits, and verify the savings.",
  "arguments": [
    { "name": "plan_path", "description": "Saved `pulumi preview --json` file; empty reads the current project." },
    { "name": "min_monthly_savings", "description": "Skip recommendations whose estimated_savings is below this monthly amount." },
    { "name": "action", "description": "Comma-separated action types for --filter action=, for example RIGHTSIZE,MODIFY." },
    { "name": "limit", "description": "Most recommendations to work through, highest savings first." }
  ]
}
```

All four arguments are optional. `prompts/get` returns one user message,
rendered from a template that:

- tells the agent to read `finfocus://skills/implement-recommendations`
  and follow it;
- lists each argument as `name: {{name}}`, which renders empty when the
  argument is absent;
- repeats the hard rules: never `pulumi up`, never dismiss, never commit.

An undeclared argument is an invalid-params error (ax-go).

## Resource

| Field | Value |
| --- | --- |
| `uri` | `finfocus://skills/implement-recommendations` |
| `name` | `implement-recommendations-playbook` |
| `title` | `Implement recommendations playbook` |
| `mimeType` | `text/markdown` |
| content | the embedded playbook, byte for byte |

## Instructions

One string, identical on every entry point, under 8 KiB. It names the
prompt, the resource URI, and the `finfocus-cost-recommendations` tool.

## Go methods

- `internal/cli.declareImplementRecommendations(*cobra.Command)` calls
  `ax.DeclarePrompt` and `ax.DeclareResource`.
- `internal/cli.mcpOptions(ver string) []mcp.Option` returns `WithVersion`
  and `WithInstructions`, used by `newMCPServerCmd` and `mcpServeFunc`.
