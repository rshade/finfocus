# Contract: `cost recommendations` JSON and NDJSON

All additions are optional keys (`omitempty`). No existing key changes.

```json
{
  "summary": { "...": "unchanged" },
  "recommendations": [
    {
      "resource_id": "urn:pulumi:dev::shop::aws:ec2/instance:Instance::web",
      "action_type": "RIGHTSIZE",
      "description": "Downsize to t3.small",
      "estimated_savings": 15.2,
      "currency": "USD",
      "urn": "urn:pulumi:dev::shop::aws:ec2/instance:Instance::web",
      "location": { "file": "index.ts", "line": 12, "column": 5 },
      "action_detail": {
        "rightsize": {
          "current_instance_type": "t3.medium",
          "recommended_instance_type": "t3.small"
        }
      }
    }
  ]
}
```

NDJSON carries the same object per line.

## Rules

- `urn` and `location`: data-model.md, Locator table.
- `location` paths are relative to the project root, with `/` separators,
  as in `finfocus overview --format json`.
- `action_detail`: present when the plugin reported one. Exactly one of
  `rightsize`, `terminate`, `commitment`, `kubernetes`, or `modify` is set.
- The MCP tool `finfocus-cost-recommendations` returns this payload
  unchanged.
