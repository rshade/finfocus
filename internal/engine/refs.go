// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"sort"
	"strings"

	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/proto"
)

type refTarget struct {
	desc     *ResourceDescriptor
	identity ownIdentity
}

// ApplyCrossResourceRefs writes ref.<property>.{urn,type,region,sku} properties
// for each Refs entry that points at exactly one resource in resources.
// It also records the target's properties, which BuildAttributes sends as
// attributes.ref.<property>, when both resources have the same provider.
// A reference outside the slice or with several URNs is left unresolved and
// logged at debug. A target with neither a region nor a SKU gets no ref.* keys.
// An empty URN list is not a reference and is not logged. Parent is not
// consulted. The target's SKU is not copied onto the child's own SKU properties.
// A resource that already carries Resolved tags takes those instead and is not
// resolved against the slice again.
func ApplyCrossResourceRefs(ctx context.Context, resources []ResourceDescriptor) {
	if len(resources) == 0 {
		return
	}
	targets := refTargets(ctx, resources)
	for i := range resources {
		if resolved := resources[i].Resolved; resolved != nil {
			if len(resolved.Plan) > 0 {
				if resources[i].Properties == nil {
					resources[i].Properties = make(map[string]any, len(resolved.Plan))
				}
				maps.Copy(resources[i].Properties, resolved.Plan)
			}
			continue
		}
		writeCrossResourceRefs(ctx, &resources[i], targets)
	}
}

// ResolvedRefs holds the ref.<property>.* tags one resource earns when its
// references are resolved over a whole inventory. Plan is the scope a preview
// prices with: state-origin targets appended to a preview never change a plan
// resource's request. Stack resolves against the full inventory and equals
// Plan when the inventory holds no deployed state. Before is Plan with the
// properties each target had before the change, for the price before it.
type ResolvedRefs struct {
	Plan   map[string]any
	Stack  map[string]any
	Before map[string]any
}

// ResolveInventoryRefs resolves cross-resource references once over the whole
// inventory and records the result on each descriptor. Call it where an
// inventory is loaded, before any filtering, so every later pricing call sends
// the tags an unfiltered run would. It replaces any earlier resolution. An
// inventory with no references is left as it is.
func ResolveInventoryRefs(ctx context.Context, resources []ResourceDescriptor) {
	hasRefs := false
	for i := range resources {
		resources[i].Resolved = nil
		hasRefs = hasRefs || len(resources[i].Refs) > 0
	}
	if !hasRefs {
		return
	}
	plan, stack := resolveCanonicalRefTags(ctx, resources)
	canonical := uniqueStateInventory(CollapseReplacements(resources))
	targets := baselineTargets(canonical)
	merged := make(map[string]ResourceDescriptor, len(canonical))
	for _, resource := range canonical {
		merged[resource.ID] = resource
	}
	for i := range resources {
		source := resources[i]
		if source.ID != "" {
			source = merged[source.ID]
		}
		resolved := &ResolvedRefs{
			Plan: plan[i], Stack: plan[i], Before: baselineRefTags(source, plan[i], targets),
		}
		if stack != nil {
			resolved.Stack = stack[i]
		}
		resources[i].Resolved = resolved
	}
}

// RefTagsByID resolves the inventory and returns the tags of every resource that
// earned any, keyed by descriptor ID. References resolve against the full
// inventory, deployed targets included, because an overview row compares its
// projection with a baseline resolved over deployed state: a target the preview
// omits as unchanged must count on both sides.
func RefTagsByID(ctx context.Context, resources []ResourceDescriptor) map[string]map[string]any {
	tagsByIndex, stack := resolveCanonicalRefTags(ctx, resources)
	if stack != nil {
		tagsByIndex = stack
	}
	out := make(map[string]map[string]any)
	for i, tags := range tagsByIndex {
		if len(tags) > 0 && resources[i].ID != "" {
			out[resources[i].ID] = tags
		}
	}
	return out
}

// resolveCanonicalRefTags resolves over the inventory the diff prices: the
// steps of a replacement collapsed into one and a deployed duplicate of a plan
// resource dropped. Resolving the raw steps would let a delete-replaced step
// shadow the replacement's new region and SKU. The tags are returned by index
// of resources, every step sharing an ID taking the canonical resource's.
func resolveCanonicalRefTags(ctx context.Context, resources []ResourceDescriptor) ([]map[string]any, []map[string]any) {
	canonical := uniqueStateInventory(CollapseReplacements(resources))
	plan, stack := resolveOriginDiffRefTags(ctx, canonical)
	if len(canonical) == len(resources) {
		return plan, stack
	}
	planByID := make(map[string]map[string]any, len(canonical))
	stackByID := make(map[string]map[string]any, len(canonical))
	for i, resource := range canonical {
		if resource.ID == "" {
			continue
		}
		planByID[resource.ID] = plan[i]
		if stack != nil {
			stackByID[resource.ID] = stack[i]
		}
	}
	outPlan := make([]map[string]any, len(resources))
	var outStack []map[string]any
	if stack != nil {
		outStack = make([]map[string]any, len(resources))
	}
	for i, resource := range resources {
		outPlan[i] = planByID[resource.ID]
		if stack != nil {
			outStack[i] = stackByID[resource.ID]
		}
	}
	return outPlan, outStack
}

func refTargets(ctx context.Context, resources []ResourceDescriptor) map[string]refTarget {
	identities := resolveOwnIdentities(ctx, resources)
	targets := make(map[string]refTarget, len(resources))
	for i := range resources {
		id := resources[i].ID
		if id == "" {
			continue
		}
		if _, exists := targets[id]; exists {
			continue
		}
		targets[id] = refTarget{desc: &resources[i], identity: identities[i]}
	}
	return targets
}

func writeCrossResourceRefs(
	ctx context.Context,
	resource *ResourceDescriptor,
	targets map[string]refTarget,
) {
	for prop, urns := range resource.Refs {
		delete(resource.Properties, refInputsPrefix+prop)
		if len(urns) == 0 {
			continue
		}
		target, ok := singleRefTarget(urns, targets)
		if !ok || target.desc == resource {
			logUnresolvedRef(ctx, resource.ID, prop, urns, "cross-resource reference unresolved")
			continue
		}
		setRefInputs(resource, prop, target.desc)
		if target.identity.sku == "" && target.identity.region == "" {
			logUnresolvedRef(ctx, resource.ID, prop, urns, "referenced resource has no region or SKU, no ref tags sent")
			continue
		}
		setRefProperties(resource, prop, urns[0], target.identity)
	}
}

func singleRefTarget(urns []string, targets map[string]refTarget) (refTarget, bool) {
	if len(urns) != 1 || urns[0] == "" {
		return refTarget{}, false
	}
	target, ok := targets[urns[0]]
	return target, ok
}

func setRefProperties(resource *ResourceDescriptor, prop, urn string, identity ownIdentity) {
	if resource.Properties == nil {
		resource.Properties = map[string]any{}
	}
	prefix := "ref." + prop + "."
	resource.Properties[prefix+"urn"] = urn
	resource.Properties[prefix+"type"] = identity.resourceType
	if identity.region != "" {
		resource.Properties[prefix+"region"] = identity.region
	}
	if identity.sku != "" {
		resource.Properties[prefix+"sku"] = identity.sku
	}
}

func logUnresolvedRef(ctx context.Context, id, prop string, urns []string, msg string) {
	event := logging.FromContext(ctx).Debug().
		Ctx(ctx).
		Str("component", "engine").
		Str("operation", "apply_cross_resource_refs").
		Str("resource_id", id).
		Str("property", prop)
	if len(urns) == 1 {
		event = event.Str("urn", urns[0])
	} else {
		event = event.Strs("urns", urns)
	}
	event.Msg(msg)
}

type ownIdentity struct {
	sku          string
	region       string
	resourceType string
}

func resolveOwnIdentities(ctx context.Context, resources []ResourceDescriptor) []ownIdentity {
	out := make([]ownIdentity, len(resources))
	for i := range resources {
		props := ConvertToProto(resources[i].Properties)
		sku, region := proto.ResolveSKUAndRegion(ctx, resources[i].Provider, resources[i].Type, props)
		if sku == "" || sku == proto.UnknownPulumiValue {
			if alt := props["skuName"]; alt != "" && alt != proto.UnknownPulumiValue {
				sku = alt
			}
		}
		if sku == proto.UnknownPulumiValue {
			sku = ""
		}
		if region == proto.UnknownPulumiValue {
			region = ""
		}
		out[i] = ownIdentity{
			sku:          sku,
			region:       region,
			resourceType: resources[i].Type,
		}
	}
	return out
}

// refCacheSuffix hashes resolved ref.* properties so projected cache keys change
// when a reference changes and stay unchanged when a resource has none.
func refCacheSuffix(properties map[string]any) string {
	if len(properties) == 0 {
		return ""
	}
	parts := make([]string, 0)
	for key, value := range properties {
		if !strings.HasPrefix(key, "ref.") {
			continue
		}
		parts = append(parts, key+"="+ConvertValueToString(value))
	}
	if len(parts) == 0 {
		return ""
	}
	sort.Strings(parts)
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:8])
}
