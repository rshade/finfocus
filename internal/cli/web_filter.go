// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package cli

import (
	"slices"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/stackload"
)

// filterResources applies the launch filters to the resources of a page that
// reads the inventory. The caller holds the query gate.
func (d *webData) filterResources(resources []engine.ResourceDescriptor) ([]engine.ResourceDescriptor, error) {
	var snapshot *stackload.Snapshot
	if !d.hasInput {
		snapshot = d.snapshot
	}
	return filterInventory(resources, d.params.filter, snapshot)
}

// filterInventory applies filters by Overview's own rule: the whole type, and
// the status Overview shows for the resource. A nil snapshot plans nothing.
func filterInventory(
	resources []engine.ResourceDescriptor, filters []string, snapshot *stackload.Snapshot,
) ([]engine.ResourceDescriptor, error) {
	if len(filters) == 0 {
		return resources, nil
	}
	if _, err := validateAndApplyOverviewFilters(nil, filters); err != nil {
		return nil, err
	}
	planned := map[string]engine.ResourceStatus{}
	if snapshot != nil {
		planned = engine.BuildStatusByURN(snapshot.Steps)
	}
	matched := make([]engine.ResourceDescriptor, 0, len(resources))
	for _, resource := range resources {
		if leftStack(resource) {
			if matchesFiltersWithoutStatus(resource.Type, filters) {
				matched = append(matched, resource)
			}
			continue
		}
		status, ok := planned[resource.ID]
		if !ok {
			status = engine.MapOperationToStatus(resource.Operation)
		}
		if matchesOverviewFilters(engine.OverviewRow{Type: resource.Type, Status: status}, filters) {
			matched = append(matched, resource)
		}
	}
	return matched, nil
}

// leftStack reports whether only the resource history still knows the resource.
func leftStack(resource engine.ResourceDescriptor) bool {
	_, left := resource.Properties[engine.PropertyPulumiLastSeen]
	return left
}

// matchesFiltersWithoutStatus filters a resource that left the stack. Overview
// has no row for it, and so no status: a status filter matches none.
func matchesFiltersWithoutStatus(resourceType string, filters []string) bool {
	return !slices.ContainsFunc(filters, func(filter string) bool {
		return splitFilter(filter)[0] == filterKeyStatus
	}) && matchesOverviewFilters(engine.OverviewRow{Type: resourceType}, filters)
}
