# HTTP API contract: Recommendations scoring

`POST /api/recommendations/query` remains the Recommendations view hook. `(*webui.Server).handleRecommendationsQuery` calls the `Recommendations` callback from `(*cli.webData).recommendations`, which follows the CLI's `cli.scoreRecommendations` path and calls `(*scoring.Service).Score`.

The response keeps its existing recommendations, scores, pagination and warnings. Its `scoring` summary gains optional `models: string[]` and `providerRequestIds: string[]`, alongside the existing `model`. CLI JSON and NDJSON use `provider_request_ids` for the same values. Request IDs describe this operation only; cache hits do not add historic IDs.

The web handler performs no scoring, caching, grouping or category conversion. It returns sanitized shared results. A sustainability recommendation keeps its existing category enum name in JSON.
