---
title: Recommendation Scoring Guide
description: Rate cost recommendations with an optional scorer plugin to rank review work, without automating any decision.
---

## Overview

Cost recommendations come from cost-source plugins. Scoring is an optional extra step that hands those recommendations
to a **scorer plugin**, which rates each one: how risky acting is, whether the resource is probably in that state on
purpose, whether the recommendation is worth an engineer's time, how thin the evidence is, and which recommendations
duplicate each other. Core then sorts, filters and flags the list with those ratings.

Scoring is **off by default**. With it off, behavior and network activity are unchanged. Core never calls a model or
external API itself: the scorer is a plugin that implements `RecommendationScorerService` from
[`finfocus-spec`](https://github.com/rshade/finfocus-spec), and the plugin owns any model, key, or network access.

**Scores route work to review. They never approve, dismiss, or apply a recommendation.** Nothing in FinFocus dismisses,
snoozes, hides, or applies a recommendation because of a score.

**Prerequisites**:

- A scorer plugin installed under `~/.finfocus/plugins/<name>/<version>/` that advertises the
  `recommendation_scoring` capability. Install the backend-neutral `scorer` with
  `finfocus plugin install scorer`. It uses `SCORER_API_KEY` and supports Jev or Clef. Hosted Jev sends data
  to [TypeSafe AI](https://typesafe.ai/). Hosted Clef sends it to
  [Cloudflare](https://blog.cloudflare.com/clef-decision-models/) (identifiers are
  replaced with a pseudonym by default). See the
  [plugin README](https://github.com/rshade/finfocus/tree/main/plugins/scorer).
- At least one cost-source plugin that returns recommendations

## Enable Scoring

Opt in per scorer in `config.hujson`:

```json
{
  "scoring": {
    "enabled": true,
    "plugin": "my-scorer",
    "identifier_mode": "pseudonymized",
    "field_allowlist": ["category", "action_type", "resource", "impact", "description"],
    "timeout_seconds": 30,
    "needs_review": {
      "risk": 0.3,
      "false_positive": 0.3,
      "insufficient_evidence": 0.5,
      "dead_band": 0.1
    }
  }
}
```

| Key                                          | Meaning                                                       | Default         |
| -------------------------------------------- | ------------------------------------------------------------- | --------------- |
| `scoring.enabled`                            | Turn the scoring step on                                      | `false`         |
| `scoring.plugin`                             | Scorer plugin name (required when enabled)                    | none            |
| `scoring.identifier_mode`                    | `pseudonymized`, `omitted` or `raw`                           | `pseudonymized` |
| `scoring.field_allowlist`                    | Recommendation fields sent to the scorer. Empty sends all     | all fields      |
| `scoring.timeout_seconds`                    | Timeout for each scorer call                                  | `30`            |
| `scoring.needs_review.risk`                  | Flag for review at or above this risk                         | `0.3`           |
| `scoring.needs_review.false_positive`        | Flag for review at or above this false-positive score         | `0.3`           |
| `scoring.needs_review.insufficient_evidence` | Flag for review at or above this thin-evidence score          | `0.5`           |
| `scoring.needs_review.dead_band`             | Width of the band around each threshold that's still flagged | `0.1`           |

Valid `field_allowlist` names are `category`, `action_type`, `resource`, `impact`, `priority`, `confidence_score`,
`description`, `reasoning`, `source`, `created_at`, `metadata`, `action_detail`, `primary_reason`,
`secondary_reasons`, `pricing_category`, `spot_interruption_risk_score`, `support_lifecycle` and `vulnerabilities`. The
`resource` field has tags and usage. The last two are part of `resource`, so list `resource` too: they add the
resource's product, version, and support phases with their dates and prices, and its known vulnerability counts by
severity. The `action_detail` field has the provider-specific action detail (right-size targets, termination detail,
commitment terms, Kubernetes adjustments or config changes).
The recommendation id is always sent, as an opaque value (see [Data handling](#data-handling)).

You can also set values with `finfocus config set`. Set `scoring.plugin` before `scoring.enabled`, because the
configuration is validated on every change.

`scoring.timeout_seconds` bounds the whole scorer call, including any retries the plugin makes against a hosted model.
If a hosted scorer reports rate limits often, raise it.

### Quick start with scorer

The `scorer` plugin defaults to TypeSafe AI's Jev model. Read the
[data-handling notes](https://github.com/rshade/finfocus/tree/main/plugins/scorer#opt-in-and-data-handling) first.
The catalog plugin named `jev` is deprecated. `SCORER_BACKEND=jev` selects the
Jev model inside `scorer`. It doesn't install the old plugin.

```bash
finfocus plugin install scorer
export SCORER_BACKEND=jev
export SCORER_API_KEY=...
finfocus config set scoring.plugin scorer
finfocus config set scoring.enabled true

# See exactly what would be sent, and send nothing
finfocus cost recommendations --pulumi-json plan.json --scoring-dry-run

# Score for real, lowest risk first
finfocus cost recommendations --pulumi-json plan.json --sort risk:asc
```

Without `SCORER_API_KEY` the plugin starts but every scoring call returns `UNAUTHENTICATED`, which appears as a scoring
warning while the recommendations are listed without scores.

For Clef set `SCORER_BACKEND=clef`, supply a Cloudflare token in `SCORER_API_KEY`, and set `SCORER_CLEF_ACCOUNT_ID`
to a 32-character hexadecimal account id. The model defaults to `clef`, which is the only accepted Clef model id.
Jev's model defaults to `jev-1.13.0`. Optional `SCORER_BASE_URL` defaults to `https://api.typesafe.ai` for Jev or
`https://api.cloudflare.com` for Clef. For Clef it must be an origin without path, query, user info or fragment,
and the adapter adds the account path. `SCORER_TIMEOUT`, `SCORER_BATCH_SIZE` and `SCORER_DUPLICATE_THRESHOLD` default to
`60s`, `25` and `0.5`.

Both hosted backends send recommendation data to third parties. A compatible local endpoint may avoid hosted calls,
but Clef self-hosting and vLLM compatibility are untested and outside this change's scope. Both backends provide
ranking signals, never approval, and Jev evaluations don't establish Clef quality or calibration.

The retained `finfocus plugin install jev` command installs the last legacy
release separately and doesn't migrate configuration. Historical Jev tags remain available.

The scorer doesn't read legacy settings. Rename them explicitly:

| Removed setting | Replacement |
| --- | --- |
| `TYPESAFE_API_KEY` | `SCORER_API_KEY` |
| `JEV_MODEL` | `SCORER_MODEL` |
| `JEV_BASE_URL` | `SCORER_BASE_URL` |
| `JEV_TIMEOUT` | `SCORER_TIMEOUT` |
| `JEV_BATCH_SIZE` | `SCORER_BATCH_SIZE` |
| `JEV_DUPLICATE_THRESHOLD` | `SCORER_DUPLICATE_THRESHOLD` |
| `scoring.plugin: jev` | `scoring.plugin: scorer` |

For a step-by-step example, see the [Recommendation Scorer Plugin walkthrough](../plugins/scorer.md).

## Use Scores

| Signal                  | Scale  | Higher means                            |
| ----------------------- | ------ | --------------------------------------- |
| `risk`                  | 0 to 1 | Acting is riskier                       |
| `false_positive`        | 0 to 1 | More likely in this state on purpose    |
| `worth_acting`          | 0 to 1 | More worth an engineer's time           |
| `priority`              | 0 to 3 | 0 ignore, 1 low, 2 medium, 3 high       |
| `insufficient_evidence` | 0 to 1 | The record is thinner or contradictory  |

```bash
# Lowest-risk recommendations first
finfocus cost recommendations --pulumi-json plan.json --sort risk:asc

# Highest priority first, only recommendations at or below 0.3 risk
finfocus cost recommendations --pulumi-json plan.json --sort priority --filter "risk<=0.3"

# Medium or high priority only (priority is on a 0 to 3 scale)
finfocus cost recommendations --pulumi-json plan.json --filter "priority>=2"

# JSON with scores and a scoring summary
finfocus cost recommendations --pulumi-json plan.json --output json

# Skip scoring for one run
finfocus cost recommendations --pulumi-json plan.json --no-scoring
```

- `--sort` accepts `risk`, `false_positive`, `worth_acting`, `priority` and `insufficient_evidence`, with an optional
  `:asc` or `:desc` (default `desc`). Recommendations without that score always sort last. Ties break by savings.
- `--filter` accepts `signal<op>value` expressions with `<`, `<=`, `>`, `>=` and `=`, for example `risk<=0.3` or
  `worth_acting>=0.6`. Several filters combine with AND, and they combine with `action=` filters. Recommendations
  without the filtered score are dropped. A value outside the signal's scale, such as `risk<=30` or `priority>=4`, is an
  error.
- Sorting or filtering by a score without scoring enabled is an error, not a silent no-op.

The table gains `RISK`, `FALSE POS`, `WORTH`, `PRIORITY`, `REVIEW`, and `GROUP` columns when scores exist. JSON and
NDJSON gain a `scores` object per recommendation and a `scoring` summary. The interactive view shows the risk score, a
`REVIEW` marker, and the duplicate group.

The JSON scoring summary includes `models` and `provider_request_ids` when the scorer reports them. The web
Recommendations query includes the same data as `models` and `providerRequestIds`. Request ids describe only scorer
calls made in the current run. Cache hits omit earlier request IDs.

### The needs-review marker

`REVIEW` (JSON `needs_review`) marks a recommendation whose risk, false-positive or thin-evidence score reaches its
threshold. Each threshold is widened downward by half the dead band, so with a risk threshold of 0.3 and a dead band of
0.1, a risk of 0.25 is still flagged. Scores from a model move slightly between identical calls (about 0.03 on average and
0.07 at most in the reference probe), so a recommendation that lands near a threshold should go to a person rather than
be decided by a decimal.

Scorers say in `calibration` whether their numbers are probabilities. Most are `ranking_only`: the values order
recommendations, but a 0.3 isn't a 30 percent chance. Tune the thresholds on your own data, and again when the scorer's
model version changes. The reference probe was 80 synthetic recommendations, so treat it as a starting point only.

### Duplicate groups

Recommendations that describe the same change to the same resource share a `duplicate_group_id` (`dup-1`, `dup-2`, and so
on). The group ID labels related recommendations. You still see each recommendation.
Scorers that echo the session can
group across batches. Other scorers group within each response. With `identifier_mode:
omitted`, scorers usually can't group.

## Data Handling

Scoring is the one place where core sends recommendation content to a plugin that might forward it off the host, for
example to a hosted model. Treat the scorer as you would any service that receives your infrastructure metadata.

**What's sent.** A `ScoreRecommendations` request contains the recommendations as plugins returned them. When a plugin
didn't send support or vulnerability data, FinFocus adds what it finds on the priced resource. `field_allowlist` limits
the fields: category, action type, impact and cost detail, resource information (provider, type, region, SKU, tags, usage,
product and version, support phases with their dates and prices, vulnerability counts, and when that data was checked),
description, reasoning, source, metadata, priority, confidence, creation time, the provider-specific `action_detail`,
the `primary_reason` and `secondary_reasons` codes, and, for a move to spot, the target `pricing_category` and
`spot_interruption_risk_score`.

**Identifiers.** Core applies `identifier_mode` before the request leaves the host, so a scorer never has to be trusted
to do it:

| Mode                      | What the scorer receives                                                                                                                                 |
| ------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `pseudonymized` (default) | `resource.id` and `resource.name` replaced by opaque tokens. The same resource gets the same token across batches in a run, so duplicate detection still works. |
| `omitted`                 | `resource.id` and `resource.name` removed. Duplicate grouping becomes unreliable.                                                                        |
| `raw`                     | Cloud identifiers exactly as plugins returned them. Use only as an explicit opt-in.                                                                      |

In `pseudonymized` and `omitted` modes core also:

- Replaces the plugin's recommendation id with a per-request index (`rec-0`, `rec-1`), because plugin ids can embed
  resource ids.
- Replaces occurrences of the raw resource id and name inside the description, reasoning, tags and metadata values, and
  inside free text in `action_detail` (such as a termination reason or modify config values).
- Leaves out the support data's product or version when it contains the raw resource id or name.
- Applies the same mode to identifiers inside `action_detail`: a Kubernetes `cluster_id`, `namespace`,
  `controller_name` and `container_name` are replaced with a pseudonym or removed exactly like `resource.id` and `resource.name`.
- Derives tokens with HMAC-SHA256 over the normalized (trimmed, lower-case) resource id, using a random key generated for
  each run and never stored. Tokens change between runs.

**What isn't protected.** Tags, metadata, and free text can still contain sensitive values that aren't the resource id
or name, such as team names, account names, or hostnames. Identifier handling alone doesn't make a request safe to send.
Use `field_allowlist` to drop fields you don't want a scorer to see, and read the scorer plugin's own data-handling
documentation, which must say what leaves the host.

When an allowlist removes fields, `omitted_fields` lists those paths.

**Dry run:** `--scoring-dry-run` sends the scorer nothing, and prints exactly the requests that would be sent after
identifier handling and the allowlist. FinFocus still asks your installed pricing, support, vulnerability, and carbon
plugins, because it prices the resources to find the support data it prints:

```bash
finfocus cost recommendations --pulumi-json plan.json --scoring-dry-run
```

Recommendations already in the score cache aren't part of the output, because they would not be sent.

**Score cache.** Scores are cached in the `scores` bucket of the existing BoltDB cache (`~/.finfocus/cache/cache.db`),
keyed on a hash of the original recommendation content and effective scoring input, plus the scorer name, plugin version,
all reported models, and calibration. Only the extracted numeric scores and a validity deadline are stored. Raw scorer
requests, responses, provider request ids, and duplicate groups are never persisted. Deleting the cache is always safe.
The cache follows the normal `cost.cache` settings, so turning off the cache prevents storage. A scorer's `valid_for`
hint can shorten reuse. A zero value prevents reuse.

## When Scoring Is Unavailable

Scoring never fails the command. If the scorer isn't installed, doesn't advertise the capability, times out, returns an
error or returns an invalid response, FinFocus prints a warning to stderr, lists it under `scoring.warnings` in JSON
output, and shows the recommendations without scores. Errors for individual recommendations leave only those without scores.

## How It Runs

1. Plugins return recommendations, and dismissed recommendations are excluded as usual.
2. The scorer plugin is looked up by `scoring.plugin` and must advertise `recommendation_scoring`. Scorer-only plugins aren't
   queried for recommendations.
3. Scores found in the cache are applied. The rest are sent in batches. An advertised scorer limit bounds the first call.
   Without one, it contains up to 20 recommendations to learn the scorer's `max_batch_size`. The remaining batches run up
   to 8 at a time, each with the configured timeout. One session spans the batches so an echoing scorer can group
   duplicates across them.
4. Every response is validated against the scorer contract before any score is used.

Dismissed and snoozed recommendations shown with `--include-dismissed` aren't scored.

## See Also

- [Recommendations Guide](./recommendations.md)
- [Cache Configuration Guide](./cache.md)
- [Configuration Reference](../reference/config-reference.md)
- [CLI Commands](../reference/cli-commands.md#cost-recommendations)
