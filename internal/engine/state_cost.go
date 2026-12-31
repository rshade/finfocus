package engine

import (
	"cmp"
	"errors"
	"fmt"
	"time"
)

// Property keys for Pulumi metadata in ResourceDescriptor.Properties.
const (
	// PropertyPulumiCreated is the property key for resource creation timestamp.
	PropertyPulumiCreated = "pulumi:created"
	// PropertyPulumiModified is the property key for resource modification timestamp.
	PropertyPulumiModified = "pulumi:modified"
	// PropertyPulumiExternal indicates the resource was imported (not created by Pulumi).
	PropertyPulumiExternal = "pulumi:external"
	// PropertyPulumiCloudID is the cloud-provider resource id used for actual cost lookup.
	PropertyPulumiCloudID = "pulumi:cloudId"
	// PropertyPulumiARN is the resource's own output ARN, kept on plan rows.
	PropertyPulumiARN = "pulumi:arn"

	// propertyTerraformCloudID and propertyTerraformARN are the Terraform
	// counterparts, set by ingest's Terraform mapping.
	propertyTerraformCloudID = "terraform:cloudId"
	propertyTerraformARN     = "terraform:arn"
	// PropertyPulumiURN is the Pulumi URN preserved for correlation.
	PropertyPulumiURN = "pulumi:urn"
	// PropertyPulumiLastSeen is the RFC3339 time a resource that has left the
	// stack was last seen. It is not the deletion time: the resource can have
	// been billed after it. It stops the calculated part of an actual cost.
	PropertyPulumiLastSeen = "pulumi:lastSeen"
)

// cloudIdentity is the resource's cloud id, or its ARN when it has no cloud id.
// It is empty when neither is a usable value, as for a resource that does not
// exist yet. A plain "arn" input is not read, because it can name another
// resource.
func cloudIdentity(props map[string]any) string {
	return cmp.Or(
		usablePropertyText(props[PropertyPulumiCloudID]),
		usablePropertyText(props[propertyTerraformCloudID]),
		cloudARN(props),
	)
}

// cloudARN is the resource's own ARN, and empty for a resource that has none.
func cloudARN(props map[string]any) string {
	return cmp.Or(usablePropertyText(props[PropertyPulumiARN]), usablePropertyText(props[propertyTerraformARN]))
}

// Errors for state cost calculation.
var (
	// ErrNoTimestampedResources is returned when no resources have timestamps.
	ErrNoTimestampedResources = errors.New("no resources have created timestamps")
)

// StateCostInput contains input for state-based cost calculation.
type StateCostInput struct {
	Resource   ResourceDescriptor
	HourlyRate float64
	CreatedAt  time.Time
	IsExternal bool
}

// Validate checks that the StateCostInput has valid fields.
func (s *StateCostInput) Validate() error {
	if s.CreatedAt.IsZero() {
		return errors.New("created timestamp is required")
	}
	if s.HourlyRate < 0 {
		return errors.New("hourly rate cannot be negative")
	}
	if s.CreatedAt.After(time.Now()) {
		return errors.New("created timestamp cannot be in the future")
	}
	return nil
}

// StateCostResult contains the result of state-based cost calculation.
type StateCostResult struct {
	TotalCost    float64
	RuntimeHours float64
	Notes        string
}

// CalculateStateCost calculates the estimated cost of a resource based on its runtime.
// The cost is calculated as: hourly_rate × runtime.Hours()
// where runtime = referenceTime - CreatedAt.
//
// For imported resources (IsExternal=true), a warning note is added since the
// Created timestamp reflects import time, not actual creation.
//
// Parameters:
//   - input: StateCostInput with resource details, hourly rate, and creation time
//   - referenceTime: The time to calculate runtime against (usually [time.Now])
//
// Returns StateCostResult with TotalCost, RuntimeHours, and any warning Notes.
func CalculateStateCost(input StateCostInput, referenceTime time.Time) StateCostResult {
	runtime := referenceTime.Sub(input.CreatedAt)
	hours := runtime.Hours()

	// Ensure non-negative runtime
	if hours < 0 {
		hours = 0
	}

	totalCost := input.HourlyRate * hours

	var notes string
	if input.IsExternal {
		notes = noteImportedResource
	}

	return StateCostResult{
		TotalCost:    totalCost,
		RuntimeHours: hours,
		Notes:        notes,
	}
}

// ExtractCreatedTimestamp extracts the pulumi:created timestamp from resource properties.
// Returns zero time if the property is missing.
// Returns an error if the timestamp is present but cannot be parsed.
func ExtractCreatedTimestamp(resource ResourceDescriptor) (time.Time, error) {
	if resource.Properties == nil {
		return time.Time{}, nil
	}

	createdVal, exists := resource.Properties[PropertyPulumiCreated]
	if !exists {
		return time.Time{}, nil
	}

	// Handle different types
	switch v := createdVal.(type) {
	case string:
		if v == "" {
			return time.Time{}, nil
		}
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return time.Time{}, fmt.Errorf("parsing created timestamp: %w", err)
		}
		return t, nil
	case time.Time:
		return v, nil
	default:
		return time.Time{}, fmt.Errorf("unexpected type for created timestamp: %T", createdVal)
	}
}

// FindEarliestCreatedTimestamp finds the earliest Created timestamp from a set of resources.
// This is used to auto-detect the --from date when using --pulumi-state.
// Returns ErrNoTimestampedResources if no resources have timestamps.
func FindEarliestCreatedTimestamp(resources []ResourceDescriptor) (time.Time, error) {
	if len(resources) == 0 {
		return time.Time{}, ErrNoTimestampedResources
	}

	var earliest time.Time
	found := false

	for _, r := range resources {
		ts, err := ExtractCreatedTimestamp(r)
		if err != nil {
			// Skip resources with invalid timestamps
			continue
		}
		if ts.IsZero() {
			// Skip resources without timestamps
			continue
		}

		if !found || ts.Before(earliest) {
			earliest = ts
			found = true
		}
	}

	if !found {
		return time.Time{}, ErrNoTimestampedResources
	}

	return earliest, nil
}

// IsExternalResource checks if a resource was imported (not created by Pulumi).
// Returns true if the pulumi:external property is set to "true" or true.
func IsExternalResource(resource ResourceDescriptor) bool {
	if resource.Properties == nil {
		return false
	}

	externalVal, exists := resource.Properties[PropertyPulumiExternal]
	if !exists {
		return false
	}

	// Handle different types
	switch v := externalVal.(type) {
	case string:
		return v == "true"
	case bool:
		return v
	default:
		return false
	}
}

// resourceActualStart returns the start to send a plugin for one resource, and
// false when the resource did not exist before to and so has no spend in the
// window. Plugins trust an explicit start over pulumi:created, so a resource
// created inside (from, to) starts at its creation time; otherwise it is
// charged for hours before it existed. An imported resource keeps from,
// because its pulumi:created is the import time.
func resourceActualStart(resource ResourceDescriptor, from, to time.Time) (time.Time, bool) {
	if IsExternalResource(resource) {
		return from, true
	}
	created, err := ExtractCreatedTimestamp(resource)
	if err != nil || created.IsZero() {
		return from, true
	}
	if !created.Before(to) {
		return to, false
	}
	if created.After(from) {
		return created, true
	}
	return from, true
}

// startFor is resourceActualStart for this request.
func (r ActualCostRequest) startFor(resource ResourceDescriptor) (time.Time, bool) {
	if r.BeforeCreation {
		return r.From, true
	}
	return resourceActualStart(resource, r.From, r.To)
}

// windowDailyCosts spreads total evenly over the days of [from, to] from the
// day billing started, leaving earlier days at zero. Index 0 is the day of
// from, as distributeDailyCosts and AggregateResultsInternal expect.
func windowDailyCosts(total float64, from, billedFrom, to time.Time) []float64 {
	days := int(to.Sub(from).Hours() / hoursPerDay)
	if days <= 0 {
		return nil
	}
	first := min(int(billedFrom.Sub(from).Hours()/hoursPerDay), days-1)
	daily := make([]float64, days)
	share := total / float64(days-first)
	for i := first; i < days; i++ {
		daily[i] = share
	}
	return daily
}

// UptimeAssumptionNote is the standard note documenting the 100% uptime assumption.
// Per spec T023a, this should be included in all state-based cost estimates.
const UptimeAssumptionNote = "Note: Estimate assumes 100% uptime. Stopped/restarted resources are not tracked."

// noteCreatedAfterWindow marks a $0 row for a resource that did not exist
// before the end of the requested window.
const noteCreatedAfterWindow = "Created after the requested window; no spend in it"

// noteImportedResource marks a state estimate for an imported resource, whose
// pulumi:created is the import time.
const noteImportedResource = "Note: Imported resource - timestamp reflects import time, not actual creation"
