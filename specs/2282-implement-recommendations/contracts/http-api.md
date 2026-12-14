# Contract: Web API (Principle VII hook)

## Recommendations listing

`POST /api/recommendations/query` (unchanged route).

- Go path: `internal/webui.(*Server).handleRecommendationsQuery` →
  `Session.opts.Recommendations` → `internal/cli.(*webData).recommendations`.
  That callback runs `fetchRecommendationsWithProgress`,
  `annotateActiveStatus`, `runScoringStep`, and
  `mergeDismissedRecommendations`, the same as the CLI. For a Pulumi source
  (not Terraform, matching the CLI's nil snapshot), it then calls
  `stackload.(*Snapshot).LocateRecommendations`, which wraps
  `engine.LocateRecommendations`. The CLI's `executeCostRecommendations`
  calls the same method.
- Effect: every `engine.Recommendation` in the session carries `urn` and
  `location` as the CLI computes them. The handler adds no logic.

## Recommendation detail

`GET /api/recommendations/item?id=<id>&key=<key>` (unchanged route).

- Go path: `internal/webui.(*Server).handleRecommendationItem`, reading the
  session's presented recommendations, plus
  `internal/viewmodel.DeclaredAtDisplay(rec.Location, !session.LocationsUnresolved())`.
  The Overview detail uses the same function.
- Response additions:

```json
{
  "item": { "urn": "urn:pulumi:...", "location": { "file": "index.ts", "line": 12, "column": 5 } },
  "declaredAt": "index.ts:12",
  "declaredAtNote": ""
}
```

- `declaredAt` is omitted when there is no location. `declaredAtNote` is
  then Overview's sentence: `viewmodel.DeclaredAtUnrecorded`, or
  `viewmodel.DeclaredAtUnavailable` when the load had no project directory.
- Redaction: the payload goes through the existing `WriteJSON` and
  `RedactJSON` path. `urn`, `file`, `line`, and `column` are not
  credential-like names.

## Browser

`static/views/recommendations.js` renders a "Declared at" `dt`/`dd` pair
after "Resource" from `declaredAt` or `declaredAtNote`. It uses
`declaredAtRow` from `static/declared-at.js`, which Overview's detail also
uses. The browser formats nothing.
