# Upgrade to finfocus-spec v0.8.5: shared rate card format

v0.8.5 removed and renamed nothing in the protocol. Bumping `go.mod` is the
whole upgrade.

## What changed

- **Rate cards**: `sdk/go/ratecard` reads a YAML price list that a user writes,
  for prices a plugin cannot get from a provider API. The format is documented
  in the finfocus-spec `docs/rate-card.md`.

## Optional

A plugin that already reads its own price file keeps working. Moving it to the
shared format changes what users write, so treat that as a feature with its own
review, not as part of an upgrade.
