package ingest

// visibleStateAttributes returns the instance's attributes without the values
// that sensitive_attributes marks, as a plan's after_sensitive hides them.
func visibleStateAttributes(instance TerraformStateInstance) map[string]any {
	var marker any
	for _, path := range instance.SensitiveAttributes {
		steps, ok := path.([]any)
		if !ok {
			return nil
		}
		marker = unionSensitive(marker, sensitivePathMarker(instance.Attributes, steps))
	}
	visible, _ := stripSensitive(instance.Attributes, marker).(map[string]any)
	return visible
}

// sensitivePathMarker turns one state path into the marker tree a plan uses. A
// path that does not fit the value hides everything from that point down.
func sensitivePathMarker(value any, steps []any) any {
	if len(steps) == 0 {
		return true
	}
	step, _ := steps[0].(map[string]any)
	key := step["value"]
	if index, isIndex := key.(map[string]any); isIndex {
		key = index["value"]
	}
	switch typed := value.(type) {
	case nil:
		return nil
	case map[string]any:
		if name, ok := key.(string); ok {
			return map[string]any{name: sensitivePathMarker(typed[name], steps[1:])}
		}
	case []any:
		at, isNumber := key.(float64)
		for i := range typed {
			if isNumber && float64(i) == at {
				marker := make([]any, len(typed))
				marker[i] = sensitivePathMarker(typed[i], steps[1:])
				return marker
			}
		}
	}
	return true
}
