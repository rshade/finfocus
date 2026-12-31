# blame

Attributes daily spend shifts to stack updates, configuration changes, and
dependency paths. `finfocus cost blame`, `GET /api/cost/blame`, and the
`finfocus-cost-blame` MCP tool all return its `Report`.

## Import rule

`blame` ← `viewmodel` ← `cli` and `webui`. This package never imports
`internal/viewmodel`, `internal/cli`, `internal/webui`, `internal/pulumicloud`,
or `internal/cloudhistory`. `boundary_test.go` checks it.

## Files

| File | Holds |
| --- | --- |
| `types.go` | `Report` and its parts, `Query`, `ParseQuery` |
| `input.go` | `Input`, the evidence `Analyze` reads |
| `inflection.go` | Scoring one resource's daily costs |
| `hidden.go` | Counting the shifts under the minimum delta, and their note |
| `correlate.go` | Matching a shift to the deployments in its window, and `InWindow` |
| `graph.go` | The bounded dependency search, and `ConnectorCandidates` |
| `tolerance.go` | The one comparison of an amount with a threshold |
| `analyze.go` | `Analyze`, which joins them |

## Usage

```go
query, err := blame.ParseQuery(blame.RawQuery{Direction: "all"}, time.Now())
if err != nil {
    return err
}
report := blame.Analyze(blame.Input{
    Query:       query,
    Now:         time.Now(),
    Daily:       points,
    Targets:     []blame.Target{{URN: urn, Type: resourceType}},
    Deployments: deployments,
    Graph:       snapshot.Graph(),
})
viewmodel.PopulateBlameDisplay(&report)
```

`Report` display fields are empty until `viewmodel.PopulateBlameDisplay` runs.
