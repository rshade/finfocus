package ingest

import "github.com/rshade/finfocus/internal/history"

// MergeProperties merges a resource's inputs over its outputs into a new map.
// Nested maps merge key by key, so fields that only the provider computed (such
// as rootBlockDevice.volumeId) survive an input that sets part of the same
// block. On a conflict at any depth the input wins. Lists, scalars, and Pulumi
// secret envelopes from inputs replace the output value whole; a secret is never
// merged with another map, so it stays recognizable as a secret. The result
// shares no map or slice with either argument. If both arguments are nil,
// MergeProperties returns nil.
func MergeProperties(outputs, inputs map[string]any) map[string]any {
	if outputs == nil && inputs == nil {
		return nil
	}
	result := CopyProperties(outputs)
	if result == nil {
		result = make(map[string]any, len(inputs))
	}
	for key, value := range inputs {
		existing, exists := result[key]
		result[key] = mergeValue(exists, existing, value)
	}
	return result
}

func mergeValue(exists bool, base, override any) any {
	if !exists {
		return copyValue(override)
	}
	baseMap, baseIsMap := base.(map[string]any)
	overrideMap, overrideIsMap := override.(map[string]any)
	if baseIsMap && overrideIsMap && !history.IsPulumiSecret(base) && !history.IsPulumiSecret(override) {
		return MergeProperties(baseMap, overrideMap)
	}
	return copyValue(override)
}

// CopyProperties returns a deep copy of a property map: nested maps and slices
// are copied, other values are shared. A nil map returns nil.
func CopyProperties(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = copyValue(value)
	}
	return out
}

func copyValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		return CopyProperties(t)
	case []any:
		out := make([]any, len(t))
		for i := range t {
			out[i] = copyValue(t[i])
		}
		return out
	default:
		return t
	}
}
