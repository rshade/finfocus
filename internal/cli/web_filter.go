// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package cli

import (
	"slices"

	"github.com/rshade/finfocus/internal/engine"
)

// filterResources applies the launch filters to the resources of a page that
// reads the inventory, by Overview's own rule: the whole type, and the status
// Overview shows for the resource. The caller holds the query gate.
func (d *webData) filterResources(resources []engine.ResourceDescriptor) ([]engine.ResourceDescriptor, error) {
	filters := d.params.filter
	if len(filters) == 0 {
		return resources, nil
	}
	if _, err := validateAndApplyOverviewFilters(nil, filters); err != nil {
		return nil, err
	}
	planned := map[string]engine.ResourceStatus{}
	if !d.hasInput && d.snapshot != nil {
		planned = engine.BuildStatusByURN(d.snapshot.Steps)
	}
	matched := make([]engine.ResourceDescriptor, 0, len(resources))
	for _, resource := range resources {
		_, left := resource.Properties[engine.PropertyPulumiLastSeen]
		if left {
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

// matchesFiltersWithoutStatus filters a resource that left the stack. Overview
// has no row for it, and so no status: a status filter matches none.
func matchesFiltersWithoutStatus(resourceType string, filters []string) bool {
	return !slices.ContainsFunc(filters, func(filter string) bool {
		return splitFilter(filter)[0] == filterKeyStatus
	}) && matchesOverviewFilters(engine.OverviewRow{Type: resourceType}, filters)
}
