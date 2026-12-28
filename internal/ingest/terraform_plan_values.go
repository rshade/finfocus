package ingest

import (
	"slices"
	"strings"
)

// unionSensitive merges positional marker trees before either value tree is redacted.
// A true marker hides its entire subtree, regardless of the other marker's shape.
func unionSensitive(before, after any) any {
	if before == true || after == true {
		return true
	}
	switch left := before.(type) {
	case map[string]any:
		right, _ := after.(map[string]any)
		merged := make(map[string]any, len(left)+len(right))
		for key, child := range left {
			merged[key] = unionSensitive(child, right[key])
		}
		for key, child := range right {
			if _, exists := left[key]; !exists {
				merged[key] = child
			}
		}
		return merged
	case []any:
		right, _ := after.([]any)
		merged := make([]any, max(len(left), len(right)))
		for i := range merged {
			var beforeChild, afterChild any
			if i < len(left) {
				beforeChild = left[i]
			}
			if i < len(right) {
				afterChild = right[i]
			}
			merged[i] = unionSensitive(beforeChild, afterChild)
		}
		return merged
	default:
		return after
	}
}

func stripSensitive(value, marker any) any {
	next, drop := stripSensitiveNode(value, marker)
	if drop {
		return nil
	}
	return next
}

//nolint:gocognit // the marker tree mirrors Terraform's before_sensitive and after_sensitive JSON
func stripSensitiveNode(value, marker any) (any, bool) {
	switch typed := marker.(type) {
	case bool:
		if typed {
			return nil, true
		}
		return value, false
	case map[string]any:
		object, ok := value.(map[string]any)
		if !ok {
			return value, false
		}
		out := make(map[string]any, len(object))
		for key, child := range object {
			next, drop := stripSensitiveNode(child, typed[key])
			if drop {
				continue
			}
			out[key] = next
		}
		return out, false
	case []any:
		list, ok := value.([]any)
		if !ok {
			return value, false
		}
		out := make([]any, 0, len(list))
		for i, child := range list {
			var mark any
			if i < len(typed) {
				mark = typed[i]
			}
			next, drop := stripSensitiveNode(child, mark)
			if drop {
				continue
			}
			out = append(out, next)
		}
		return out, false
	default:
		return value, false
	}
}

// Only SDK paths need this check. Stop at lists because sensitive elements
// were redacted by position and do not make the list itself sensitive.
func collectSensitivePaths(prefix []string, marker any, out map[string]struct{}) {
	switch typed := marker.(type) {
	case bool:
		if typed {
			out[pathFrom(prefix)] = struct{}{}
		}
	case map[string]any:
		for key, child := range typed {
			collectSensitivePaths(append(prefix, key), child, out)
		}
	}
}

// A wholly unknown element makes its list unknown. Nested lists without
// an intervening field share the same index-free path.
func unknownList(items []any) bool {
	for _, item := range items {
		if item == true {
			return true
		}
		if nested, ok := item.([]any); ok && unknownList(nested) {
			return true
		}
	}
	return false
}

// The SDK cannot traverse lists. Route paths below retained lists only
// to the pricing adapter, leaving the parse response valid.
type unknownPaths struct {
	response []string
	nested   []string
}

func (paths *unknownPaths) collect(prefix []string, node any, inList bool) {
	switch typed := node.(type) {
	case bool:
		if typed && len(prefix) > 0 {
			if inList {
				paths.nested = append(paths.nested, pathFrom(prefix))
			} else {
				paths.response = append(paths.response, pathFrom(prefix))
			}
		}
	case map[string]any:
		for key, child := range typed {
			paths.collect(append(prefix, key), child, inList)
		}
	case []any:
		if unknownList(typed) {
			paths.collect(prefix, true, inList)
			return
		}
		for _, child := range typed {
			paths.collect(prefix, child, true)
		}
	}
}

//nolint:gocognit // after_unknown mirrors the planned value tree, including lists
func applyUnknown(value, unknown any) (any, bool) {
	switch typed := unknown.(type) {
	case bool:
		if typed {
			return nil, true
		}
		return value, false
	case map[string]any:
		object, ok := value.(map[string]any)
		if !ok {
			return value, false
		}
		out := make(map[string]any, len(object))
		for key, child := range object {
			next, drop := applyUnknown(child, typed[key])
			if drop {
				continue
			}
			out[key] = next
		}
		return out, false
	case []any:
		list, ok := value.([]any)
		if !ok {
			return value, false
		}
		if unknownList(typed) {
			return nil, true
		}
		out := make([]any, len(list))
		for i, child := range list {
			var mark any
			if i < len(typed) {
				mark = typed[i]
			}
			next, drop := applyUnknown(child, mark)
			if drop {
				return nil, true
			}
			out[i] = next
		}
		return out, false
	default:
		return value, false
	}
}

func withoutPaths(paths []string, drop map[string]struct{}) []string {
	out := make([]string, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		if sensitivePath(path, drop) {
			continue
		}
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		out = append(out, path)
	}
	return out
}

func sensitivePath(path string, sensitive map[string]struct{}) bool {
	for prefix := range sensitive {
		if prefix == "" || path == prefix || strings.HasPrefix(path, prefix+".") {
			return true
		}
	}
	return false
}

// pathFrom names a property the way convertKeysRecursive does.
func pathFrom(prefix []string) string {
	parts := slices.Clone(prefix)
	for i, part := range prefix {
		parts[i] = SnakeToCamel(part)
		if holdsUserKeys(part) {
			break
		}
	}
	return strings.Join(parts, ".")
}
