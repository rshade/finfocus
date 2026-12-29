// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"google.golang.org/protobuf/types/known/structpb"

	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/proto"
)

// refInputsPrefix starts the internal property that carries a referenced
// resource's properties to BuildAttributes, one key per referencing property.
// It travels with the ref.* tags, so every surface that keeps those tags keeps
// the inputs too, but it is never a tag itself and never appears in JSON.
const refInputsPrefix = "__ref."

// refInputs holds a referenced resource's properties. Only setRefInputs makes
// one, so a plan that declares a property under refInputsPrefix, which decodes
// to an ordinary map, is never taken for a resolved reference.
type refInputs map[string]any

// entryValueKey is the property that holds the value of a name/value entry.
const entryValueKey = "value"

// setRefInputs records the properties of target on resource under prop. It does
// nothing when the two have different providers, so one cloud's properties
// never reach another cloud's plugin, or when prop itself is never sent: what a
// password points at is as private as the password.
func setRefInputs(resource *ResourceDescriptor, prop string, target *ResourceDescriptor) {
	if resource.Provider == "" || resource.Provider != target.Provider || skipDottedSegment(prop) {
		return
	}
	inputs := make(refInputs, len(target.Properties))
	credential := isCredentialEntry(target.Properties)
	for key, value := range target.Properties {
		if credential && strings.EqualFold(key, entryValueKey) {
			continue
		}
		if strings.HasPrefix(key, "__") || strings.HasPrefix(key, "pulumi:") ||
			key == refTagNamespace || strings.HasPrefix(key, refTagNamespace+".") {
			continue
		}
		if copied, ok := refInputValue(value); ok {
			inputs[key] = copied
		}
	}
	if len(inputs) == 0 {
		return
	}
	if resource.Properties == nil {
		resource.Properties = map[string]any{}
	}
	resource.Properties[refInputsPrefix+prop] = inputs
}

// refInputValue copies value without what a reference must not carry: Pulumi
// secrets, unknown values, strings that hold a JSON document, and the value of a
// name/value entry named like a credential. A document (an ECS containerDefinitions, an
// IAM policy) or an environment variable list can hold plain secrets that
// redaction by key name cannot see. The copy also keeps two resources that
// reference each other from forming a cyclic map.
func refInputValue(value any) (any, bool) {
	if history.IsPulumiSecret(value) {
		return nil, false
	}
	switch typed := value.(type) {
	case string:
		return typed, !strings.Contains(typed, proto.UnknownPulumiValue) && !isJSONDocument(typed)
	case map[string]any:
		out := make(map[string]any, len(typed))
		credential := isCredentialEntry(typed)
		for key, item := range typed {
			if credential && strings.EqualFold(key, entryValueKey) {
				continue
			}
			if copied, ok := refInputValue(item); ok {
				out[key] = copied
			}
		}
		return out, true
	case []any:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			if copied, ok := refInputValue(item); ok {
				out = append(out, copied)
			}
		}
		return out, true
	default:
		return value, true
	}
}

// isCredentialEntry reports whether entry is a name/value pair such as
// {name: DB_PASSWORD, value: ...}, whose credential name is itself a value.
func isCredentialEntry(entry map[string]any) bool {
	for field, value := range entry {
		name, ok := value.(string)
		if ok && (strings.EqualFold(field, "name") || strings.EqualFold(field, "key")) && isCredentialKey(name) {
			return true
		}
	}
	return false
}

// isJSONDocument reports whether text is a JSON object or array, or a JSON
// string that encodes one.
func isJSONDocument(text string) bool {
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return json.Valid([]byte(trimmed))
	}
	var inner string
	if !strings.HasPrefix(trimmed, `"`) || json.Unmarshal([]byte(trimmed), &inner) != nil {
		return false
	}
	return isJSONDocument(inner)
}

// withReferencedInputs returns resources with the properties of the resources
// they reference, for actual cost: a plugin that estimates it from the
// descriptor must price the same resource the projection prices. The ref.* tags
// are not added. A Resolved result, worked out before filtering, wins over what
// this slice resolves to. The caller's resources stay as they were.
func withReferencedInputs(ctx context.Context, resources []ResourceDescriptor) []ResourceDescriptor {
	resolved := resolveDiffRefTags(ctx, resources)
	var out []ResourceDescriptor
	for i, resource := range resources {
		carried := resolved[i]
		if resource.Resolved != nil {
			carried = resource.Resolved.Stack
		}
		var properties map[string]any
		for key, value := range carried {
			if !isRefInputsKey(key) {
				continue
			}
			if properties == nil {
				properties = make(map[string]any, len(resource.Properties)+1)
				maps.Copy(properties, resource.Properties)
			}
			properties[key] = value
		}
		if properties == nil {
			continue
		}
		if out == nil {
			out = slices.Clone(resources)
		}
		out[i].Properties = properties
	}
	if out == nil {
		return resources
	}
	return out
}

// baselineTargets returns the resources in a canonical inventory that existed
// before the change, by ID, holding the properties they had then. A resource
// that is created, or whose old properties are unknown, is left out. So is
// deployed state appended to a preview, which plan prices never use.
func baselineTargets(resources []ResourceDescriptor) map[string]*ResourceDescriptor {
	targets := make(map[string]*ResourceDescriptor, len(resources))
	for _, resource := range resources {
		if _, exists := targets[resource.ID]; resource.ID == "" || resource.Origin == OriginState || exists {
			continue
		}
		switch normalizeDiffOperation(resource.Operation) {
		case DiffOperationCreate:
			continue
		case DiffOperationUpdate:
			if resource.BaselineUnavailable || resource.OldProperties == nil {
				continue
			}
			resource.Properties = resource.OldProperties
		case DiffOperationDelete:
			resource.Properties = deleteBaseline(resource)
		}
		targets[resource.ID] = &resource
	}
	return targets
}

// baselineRefTags returns tags for pricing resource as it was before the
// change: the referenced properties in them come from the target it referenced
// then, as that target was then. The ref.* tags stay, and so do the planned
// properties when that target has no known baseline. A reference only one side
// has does not count either. Both keep the two prices on the same basis.
func baselineRefTags(
	resource ResourceDescriptor, tags map[string]any, targets map[string]*ResourceDescriptor,
) map[string]any {
	var out map[string]any
	for prop, urns := range resource.Refs {
		if resource.OldRefs != nil {
			urns = resource.OldRefs[prop]
		}
		if len(urns) != 1 || urns[0] == resource.ID {
			continue
		}
		target, ok := targets[urns[0]]
		if !ok {
			continue
		}
		if out == nil {
			out = make(map[string]any, len(tags)+1)
			maps.Copy(out, tags)
		}
		delete(out, refInputsPrefix+prop)
		before := ResourceDescriptor{Provider: resource.Provider}
		setRefInputs(&before, prop, target)
		maps.Copy(out, before.Properties)
	}
	if out == nil {
		return tags
	}
	return out
}

// refInputAttributes returns the referenced properties in props as the value of
// the reserved top-level "ref" attribute, keyed by referencing property, with
// the attribute redaction rules applied. It is nil when there are none.
func refInputAttributes(ctx context.Context, props map[string]any) *structpb.Value {
	fields := make(map[string]*structpb.Value)
	for key, value := range props {
		prop, isRef := strings.CutPrefix(key, refInputsPrefix)
		inputs, resolved := value.(refInputs)
		if !isRef || !resolved {
			continue
		}
		if attrs := attributeStruct(ctx, inputs, false); len(attrs.GetFields()) > 0 {
			fields[prop] = structpb.NewStructValue(attrs)
		}
	}
	if len(fields) == 0 {
		return nil
	}
	return structpb.NewStructValue(&structpb.Struct{Fields: fields})
}

func isRefInputsKey(key string) bool {
	return strings.HasPrefix(key, refInputsPrefix)
}

// withoutRefInputs returns props without the referenced properties. It returns
// props itself when there are none and never modifies props.
func withoutRefInputs(props map[string]any) map[string]any {
	for key := range props {
		if isRefInputsKey(key) {
			out := maps.Clone(props)
			maps.DeleteFunc(out, func(k string, _ any) bool { return isRefInputsKey(k) })
			return out
		}
	}
	return props
}
