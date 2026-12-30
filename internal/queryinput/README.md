# queryinput

Date and filter-syntax rules shared by the cost commands and the web handlers.

- `ParseDate`: `YYYY-MM-DD` or RFC3339, not in the future, at most five years ago.
- `ParseEndDate`: the same rules for an inclusive end. A date-only value covers
  that whole UTC day.
- `ValidateFilters`: `key=value` with the keys `type`, `status`, and `provider`.

This package checks syntax only. `internal/cli` decides what a filter matches.

```go
from, err := queryinput.ParseDate("2026-12-20", time.Now())
to, err := queryinput.ParseEndDate("2026-12-26", time.Now())
err = queryinput.ValidateFilters([]string{"provider=aws"})
```
