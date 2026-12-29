# Research: Scorer contract adoption

- finfocus-spec v0.8.9 already defines the new fields and SDK helpers. No dependency or protocol update is needed.
- The issue's #2392 prerequisite is closed and its lifecycle/vulnerability allowlist handling is in current main.
- The host currently probes at 20, creates a pseudonym key per batch, scopes duplicate groups to response, does not send omitted paths, keys cached scores by one model, and uses only the cache's default TTL. These are the implementation gaps.
- The generic category conversion and JSON display paths already preserve enum names; sustainability needs regression coverage rather than a new formatter.
- The web recommendations callback already shares the CLI scoring path. The additional summary fields need parity and redaction checks; no new endpoint is needed.
