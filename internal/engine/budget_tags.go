// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/proto"
)

// BudgetTags returns the resource tags that tag budget selectors match against:
// tagsAll when present, otherwise tags. Pulumi secret values and
// credential-named keys are left out.
func BudgetTags(properties map[string]any) map[string]string {
	tags := proto.ResourceTags(properties)
	for key := range tags {
		if config.IsCredentialName(key) {
			delete(tags, key)
		}
	}
	return tags
}

// BudgetTagIndex maps each resource ID to its BudgetTags, so scoped budget
// evaluation can find the tags of a CostResult by its ResourceID. A resource
// the plan deletes has no cost after the change and is left out, which also
// keeps a replacement's old tags from hiding its new ones. Resources without
// tags are omitted.
func BudgetTagIndex(resources []ResourceDescriptor) map[string]map[string]string {
	index := make(map[string]map[string]string, len(resources))
	for _, resource := range resources {
		if normalizeDiffOperation(resource.Operation) == DiffOperationDelete {
			continue
		}
		if tags := BudgetTags(resource.Properties); len(tags) > 0 {
			index[resource.ID] = tags
		}
	}
	return index
}
