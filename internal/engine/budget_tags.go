// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"maps"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/proto"
)

// BudgetTags returns the resource tags that tag budget selectors match against:
// tagsAll when present, with tags laid over it, otherwise tags. A preview step
// can carry the previous tagsAll beside new tags inputs, so tags wins. Pulumi
// secret values and credential-named keys are left out.
func BudgetTags(properties map[string]any) map[string]string {
	tags := proto.ResourceTags(properties)
	maps.Copy(tags, proto.UserTags(properties))
	for key := range tags {
		if config.IsCredentialName(key) {
			delete(tags, key)
		}
	}
	return tags
}

// BudgetTagIndex maps each resource ID to its BudgetTags, so scoped budget
// evaluation can find the tags of a CostResult by its ResourceID. When a
// deleted and a kept descriptor share an ID (a replacement), the kept one's
// tags win. A deleted resource alone keeps its tags, because actual cost
// still prices it. Resources without tags are omitted.
func BudgetTagIndex(resources []ResourceDescriptor) map[string]map[string]string {
	index := make(map[string]map[string]string, len(resources))
	for _, resource := range resources {
		tags := BudgetTags(resource.Properties)
		if len(tags) == 0 {
			continue
		}
		if _, seen := index[resource.ID]; seen && normalizeDiffOperation(resource.Operation) == DiffOperationDelete {
			continue
		}
		index[resource.ID] = tags
	}
	return index
}
