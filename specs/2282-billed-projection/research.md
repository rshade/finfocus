# Research: Project Unchanged Resources from the Bill

## Decision: Copy cloud id in MapResource, not in the plugin

**Decision**: `GetResources` already fills `OldID` and `NewID`. `MapResource`
copies a usable id onto `pulumi:cloudId` and a string `arn` onto
`pulumi:arn`, on the forward properties and on `OldProperties`.

**Rationale**: State rows already do this in `MapStateResource`. Actual cost
looks up `pulumi:cloudId` and `pulumi:arn`. Preview rows never reached that
lookup. The tags digest already covers these keys, so the projected cache
key changes with the request and needs no suffix bump.

**Alternatives considered**: A new `pulumi:priorCloudId` key. Rejected. The
before side already has `OldProperties`, which is where a replacement's old
id belongs.

## Decision: Which id is forward

**Decision**: `delete` and `delete-replaced` use `OldID`. `create`,
`replace`, and `create-replacement` use `NewID` only. `same` and `update`
use `NewID` when it is usable, otherwise `OldID`. A create has no prior id.

**Rationale**: The owner confirmed a replacement stays on list price because
the new id has no bill, and the old id must not be stored as the new
resource's id. An update whose preview id is still the unknown sentinel
still has a deployed id.

**Alternatives considered**: Always prefer `NewID`. That drops the deployed
id on an update whose new id is unknown, which is the gap in `#2479`.

## Decision: Reject the unknown sentinel

**Decision**: `04da6b54-80e4-46f7-96ec-b56ff0331ba9` is not a cloud id or an
ARN. Blank is not either.

**Rationale**: The same sentinel is already forbidden as a tag, SKU, or
region. Copying it would send a fake resource id to a plugin.

## Decision: Billed basis stays out of GetProjectedCost

**Decision**: Later slices select the billed rate only after list prices
exist, on the projected comparison. `GetProjectedCost` stays list price.
Default basis is list. Minimum is 2 complete billed days. A price-moving
update stays on list price. Overview totals and `cost push` follow the same
choice. A commitment end date warns inside 90 days once the plugin sends it.

**Rationale**: Owner answers on 2026-12-14. Cost Explorer shows 95% of cost
within 24 hours, and resource-level daily data covers 14 days
(AWS Cost Management user guide, resource-level data and field timing).
Two closed days is the smallest rate that is not one lagged day.

**Alternatives considered**: Default billed. Rejected because each
resource-level query is billed and needs credentials. Billed plus the
list-price delta. Rejected because the discount may not apply to the new
shape. Horizon of one calendar month. Rejected in favor of 90 days.

## Decision: Plugin work is not this pull request

**Decision**: aws-ce changes (provenance, commitment id, estimated-day flag,
`GetContractCommitments`) stay in that repo. Core uses the fields when they
arrive.

**Rationale**: `#2479` is labeled cross-repo. Shipping identity first does
not pretend the bill is readable before the plugin returns it.
