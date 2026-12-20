package stackload

import (
	"encoding/json"
	"fmt"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/ingest"
	"github.com/rshade/finfocus/internal/sourcepos"

	"reflect"
	"sort"
	"strings"
	"time"
)

// convertStateResources converts ingest.StackExportResource to engine.StateResource.
// Provider regions come from deployed state alone: these are the current
// properties that actual costs and the baseline projected price read, and a
// preview's provider change applies only to projected properties.
// Declaration locations resolve through resolver; a nil resolver yields none.
func convertStateResources(
	resources []ingest.StackExportResource,
	resolver *sourcepos.Resolver,
) []engine.StateResource {
	scope := stateProviderScope(resources)
	result := make([]engine.StateResource, len(resources))
	for i, r := range resources {
		createdAt := copyTime(r.Created)
		merged := ingest.StampOwnARN(ingest.MergeProperties(r.Outputs, r.Inputs), r.Outputs, r.Inputs)
		result[i] = engine.StateResource{
			URN:        r.URN,
			Type:       r.Type,
			ID:         r.ID,
			Custom:     r.Custom,
			Properties: scope.withProviderRegion(merged, r.URN, r.Type),
			CreatedAt:  createdAt,
			ModifiedAt: copyTime(r.Modified),
			External:   r.External,
			Location:   resolver.Resolve(r.SourcePosition, ingest.FramePositions(r.StackTrace)),
		}
	}
	return result
}

// copyTime returns a copy so the result never aliases the ingest layer's pointer.
func copyTime(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	copied := *t
	return &copied
}

const (
	opReplace           = "replace"
	opCreateReplacement = "create-replacement"
	opDeleteReplaced    = "delete-replaced"
)

// convertPlanSteps converts ingest.PulumiStep to engine.PlanStep.
// For update/replace operations, it also extracts property diffs
// by comparing OldState.Inputs to NewState.Inputs.
//
// A step's location comes from its new state only, the current declaration.
// A delete step has none: its old state names code that may have moved or
// gone, and a deployed location is never substituted for a missing one.
func convertPlanSteps(steps []ingest.PulumiStep, resolver *sourcepos.Resolver) []engine.PlanStep {
	result := make([]engine.PlanStep, len(steps))
	for i, s := range steps {
		result[i] = engine.PlanStep{
			URN:  s.URN,
			Op:   s.Op,
			Type: s.ResourceType(),
		}
		switch s.Op {
		case engine.DiffOperationCreate, engine.DiffOperationUpdate, opReplace, opCreateReplacement:
			result[i].ProjectedProperties = projectedPropertiesFromStep(s)
		}
		switch s.Op {
		case engine.DiffOperationUpdate, opReplace, opCreateReplacement:
			result[i].PropertyDiffs = diffInputs(s.OldState, s.NewState)
		}
		if s.OldState != nil {
			result[i].OldCloudID = s.OldState.ID
		}
		if s.NewState != nil {
			result[i].NewCloudID = s.NewState.ID
			result[i].Location = resolver.Resolve(
				s.NewState.SourcePosition,
				ingest.FramePositions(s.NewState.StackTrace),
			)
		}
	}
	return result
}

// diffInputs compares OldState.Inputs and NewState.Inputs from a Pulumi step
// and returns a sorted slice of PropertyDiff for keys whose values differ.
func diffInputs(oldState, newState *ingest.PulumiState) []engine.PropertyDiff {
	if oldState == nil || newState == nil {
		return nil
	}
	oldInputs := oldState.Inputs
	newInputs := newState.Inputs
	if len(oldInputs) == 0 && len(newInputs) == 0 {
		return nil
	}

	// Collect all keys from both maps.
	keys := make(map[string]struct{}, len(oldInputs)+len(newInputs))
	for k := range oldInputs {
		keys[k] = struct{}{}
	}
	for k := range newInputs {
		keys[k] = struct{}{}
	}

	var diffs []engine.PropertyDiff
	for k := range keys {
		// Skip internal Pulumi metadata keys (e.g., __defaults).
		if strings.HasPrefix(k, "__") {
			continue
		}
		rawOld, oldOK := oldInputs[k]
		rawNew, newOK := newInputs[k]
		// Presence-aware comparison: a key existing in one map but not
		// the other is always a diff, even if the value is nil.
		if oldOK == newOK && reflect.DeepEqual(rawOld, rawNew) {
			continue
		}
		oldDisplay := formatDiffValue(rawOld)
		newDisplay := formatDiffValue(rawNew)
		diffs = append(diffs, engine.PropertyDiff{
			Key:      k,
			OldValue: oldDisplay,
			NewValue: newDisplay,
		})
	}

	sort.Slice(diffs, func(i, j int) bool {
		return diffs[i].Key < diffs[j].Key
	})
	return diffs
}

// projectedPropertiesFromStep builds pricing properties for projected-cost calls
// by merging new inputs over old state with [ingest.MergeProperties]:
//
//	MergeProperties(oldStateMerged, newState.inputs)
//
// This preserves unchanged state-derived fields while applying intended preview
// changes, avoiding mispricing from "new inputs only" payloads.
func projectedPropertiesFromStep(step ingest.PulumiStep) map[string]any {
	var oldMerged map[string]any
	if step.OldState != nil {
		oldMerged = ingest.MergeProperties(step.OldState.Outputs, step.OldState.Inputs)
	}

	var newInputs map[string]any
	switch {
	case step.NewState != nil && len(step.NewState.Inputs) > 0:
		newInputs = step.NewState.Inputs
	case len(step.Inputs) > 0:
		newInputs = step.Inputs
	}

	merged := ingest.MergeProperties(oldMerged, newInputs)
	if len(merged) == 0 {
		return nil
	}
	return merged
}

// formatDiffValue converts a property value to a human-readable string.
// Simple types use [fmt.Sprintf]; complex types (maps, slices) use compact JSON.
func formatDiffValue(v any) string {
	if v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return val
	case bool, float64, int, int64:
		return fmt.Sprintf("%v", val)
	default:
		data, err := json.Marshal(val)
		if err != nil {
			return fmt.Sprintf("%v", val)
		}
		return string(data)
	}
}
