# Contract: Recorder and Save

## Engine

```go
// ActualCostRecorder receives every actual-cost fetch that was not cached.
type ActualCostRecorder interface {
    RecordActualCosts(fetch ActualCostFetch)
}

func WithActualCostRecorder(ctx context.Context, r ActualCostRecorder) context.Context
func SettledBilledDays(fetches []ActualCostFetch) []BilledDays
```

- The recorder is called at most once for each call to
  `GetActualCostWithOptionsAndErrors`, before the day amounts are dropped, and
  not for a cached answer or a canceled call.
- It gets a copy. It cannot change the results.
- It returns nothing, so it cannot fail a fetch.
- `engine` does not import `history`.

## CLI

- One function writes daily points for `collect-daily` and for automatic
  saving: open, `Replace`, prune, close. Resources that no plugin priced are not
  pruned. The store turns a bbolt panic into an
  error and does not leave the file locked.
- A save returns a message or nothing. The caller chooses when to print it.

## Callers

| Caller | Saves | Message |
| --- | --- | --- |
| `overview`, plain, JSON, NDJSON | After the output | stderr |
| `overview`, TUI | After costs load | stderr, after the TUI closes |
| `cost actual` | After the output and the budget check | stderr |
| MCP tool call | As the command | The server's stderr |
| Web, overview load | After the page's data is ready | Terminal, once per stack and message |
| Web, cost query | In the background, after the answer; stopping the stack waits for it | Terminal, once per stack and message |

The Web callers are `OverviewPipeline.Run` and `(*webData).actualCosts`, the
functions the pages already use. No HTTP endpoint is added or changed.
