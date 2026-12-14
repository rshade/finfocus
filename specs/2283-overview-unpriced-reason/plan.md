# Implementation Plan: Say why an overview resource is unpriced

**Spec**: [spec.md](spec.md)

## Approach

1. `engine.CostResult.Declines` (`json:"-"`), set by `projectedFallbackResult`
   only when no plugin failed. Placeholder results are never cached.
2. `engine.OverviewRow.Unpriced` (`json:"unpriced,omitempty"`), set in enrichment.
   It is one field for JSON, NDJSON, TUI and web.
3. `OverviewTotals` tallies them; `Display()` picks the note. Every renderer
   already prints these notes.
4. The TUI detail reads the row; `viewmodel` copies it into the web detail display.
5. `engine.UnpricedResources` applies the projected coverage rule, so the list
   and the count cannot differ. CLI flag and web endpoint both call it.

## Constitution Check

- I (plugin-first): core only repeats the plugin's reason.
- VI: no stubs.
- VII: see [contracts/http-api.md](contracts/http-api.md).
