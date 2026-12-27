// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package cli

import (
	"context"
	"slices"

	"github.com/rshade/finfocus/internal/engine"
)

// filterResources applies the launch filters to the resources of a page that
// reads the inventory. A status is what Overview shows for the resource, not a
// property of it, so ApplyFilters alone would match none. The caller holds the
// query gate.
func (d *webData) filterResources(
	ctx context.Context,
	resources []engine.ResourceDescriptor,
) ([]engine.ResourceDescriptor, error) {
	var statuses, others []string
	for _, filter := range d.params.filter {
		if parts := splitFilter(filter); len(parts) == filterKeyValueParts && parts[0] == filterKeyStatus {
			if err := engine.ValidateFilter(filter); err != nil {
				return nil, err
			}
			statuses = append(statuses, parts[1])
			continue
		}
		others = append(others, filter)
	}
	resources, err := ApplyFilters(ctx, resources, others)
	if err != nil || len(statuses) == 0 {
		return resources, err
	}
	planned := map[string]engine.ResourceStatus{}
	if !d.hasInput && d.snapshot != nil {
		planned = engine.BuildStatusByURN(d.snapshot.Steps)
	}
	matched := make([]engine.ResourceDescriptor, 0, len(resources))
	for _, resource := range resources {
		// Overview has no row, and so no status, for a resource history adds
		// after it left the stack.
		if _, left := resource.Properties[engine.PropertyPulumiLastSeen]; left {
			continue
		}
		status, ok := planned[resource.ID]
		if !ok {
			status = engine.MapOperationToStatus(resource.Operation)
		}
		if !slices.ContainsFunc(statuses, func(want string) bool { return want != status.String() }) {
			matched = append(matched, resource)
		}
	}
	return matched, nil
}
