package ingest

import (
	"fmt"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/resourcetype"
)

// MapResource converts a PulumiResource into an engine.ResourceDescriptor.
// The returned descriptor contains the resource Type, URN as ID, the provider
// derived from the resource type, and Properties produced by merging the
// resource's outputs with its inputs (inputs take precedence). OldProperties is
// built the same way from the old state's outputs and inputs, so a diff prices
// both sides from the same kinds of property and the before side carries no
// value from the new state. Without old outputs it is the old inputs alone.
// It stays nil when the step has no old inputs. The forward map is created
// when a usable cloud id would otherwise have nowhere to go.
// A real cloud id and a string ARN are copied to pulumi:cloudId and
// pulumi:arn. The unknown sentinel is not copied. A same, update, or delete
// whose forward ARN is missing or unknown keeps the deployed ARN. A
// replacement's new side does not receive the replaced resource's id or ARN.
// The function does not currently produce an error; the returned error is nil.
func MapResource(pulumiResource PulumiResource) (engine.ResourceDescriptor, error) {
	provider := resourcetype.ExtractProvider(pulumiResource.Type)

	var oldProperties map[string]any
	if pulumiResource.OldInputs != nil {
		oldProperties = MergeProperties(pulumiResource.OldOutputs, pulumiResource.OldInputs)
	}

	properties := withForwardCloudIdentity(
		MergeProperties(pulumiResource.Outputs, pulumiResource.Inputs),
		forwardCloudID(pulumiResource),
	)
	properties = stampARN(properties, ownARN(pulumiResource.Outputs, pulumiResource.Inputs))
	oldProperties = withCloudIdentity(oldProperties, priorCloudID(pulumiResource))
	oldProperties = stampARN(oldProperties, ownARN(pulumiResource.OldOutputs, pulumiResource.OldInputs))
	if forwardARNFallsBack(pulumiResource.Operation) && !inputsNameARN(pulumiResource.Inputs) {
		properties = stampARN(properties, ownARN(pulumiResource.OldOutputs, pulumiResource.OldInputs))
	}

	oldRefs := refsFromPropertyDependencies(pulumiResource.OldPropertyDependencies)
	if oldRefs == nil && pulumiResource.OldPropertyDependencies != nil {
		oldRefs = map[string][]string{}
	}

	return engine.ResourceDescriptor{
		Type:          pulumiResource.Type,
		ID:            pulumiResource.URN,
		Provider:      provider,
		Properties:    properties,
		Refs:          refsFromPropertyDependencies(pulumiResource.PropertyDependencies),
		OldRefs:       oldRefs,
		Operation:     pulumiResource.Operation,
		OldProperties: oldProperties,
	}, nil
}

// pulumiUnknownValue is Pulumi's unknown sentinel. It is never a cloud id or ARN.
const pulumiUnknownValue = "04da6b54-80e4-46f7-96ec-b56ff0331ba9"

// forwardCloudID is the cloud id of the resource this step describes now.
// A replacement does not inherit the id of the resource it replaces. An
// update or unchanged resource keeps the deployed id when the preview has
// not assigned a new one.
func forwardCloudID(resource PulumiResource) string {
	switch resource.Operation {
	case stepDelete, stepDeleteReplaced:
		return resource.OldID
	case stepReplace, stepCreateReplacement, stepCreate:
		return resource.NewID
	default:
		if usableCloudID(resource.NewID) != "" {
			return resource.NewID
		}
		return resource.OldID
	}
}

// priorCloudID is the deployed id, recorded on the before side. A create has
// no deployed resource.
func priorCloudID(resource PulumiResource) string {
	if resource.Operation == stepCreate {
		return ""
	}
	return resource.OldID
}

func usableCloudID(id string) string {
	if id == "" || id == pulumiUnknownValue {
		return ""
	}
	return id
}

// withForwardCloudIdentity copies a real cloud id onto the forward properties.
// A usable id creates the map when inputs and outputs were both absent, so
// the actual-cost adapter can still read it.
func withForwardCloudIdentity(properties map[string]any, cloudID string) map[string]any {
	id := usableCloudID(cloudID)
	if id == "" {
		return properties
	}
	if properties == nil {
		properties = map[string]any{}
	}
	properties[PropertyPulumiCloudID] = id
	return properties
}

// withCloudIdentity copies a real cloud id onto an existing map. A nil map
// stays nil so the before side does not replace a pricing-property fallback.
func withCloudIdentity(properties map[string]any, cloudID string) map[string]any {
	id := usableCloudID(cloudID)
	if id == "" || properties == nil {
		return properties
	}
	properties[PropertyPulumiCloudID] = id
	return properties
}

// ownARN is the resource's output ARN when inputs do not name arn. An input
// named arn points at another resource, and providers often copy that input
// into outputs, so a repeated value is still not this resource's identity.
func inputsNameARN(inputs map[string]any) bool {
	if inputs == nil {
		return false
	}
	_, exists := inputs["arn"]
	return exists
}

func ownARN(outputs, inputs map[string]any) string {
	if inputsNameARN(inputs) {
		return ""
	}
	return outputARN(outputs)
}

func outputARN(outputs map[string]any) string {
	raw, _ := outputs["arn"].(string)
	return usableCloudID(raw)
}

// StampOwnARN records the resource's own output ARN on properties.
// An input named arn names another resource and is left out, including when
// outputs repeat it. A nil map is created only when there is an ARN to record.
func StampOwnARN(properties, outputs, inputs map[string]any) map[string]any {
	arn := ownARN(outputs, inputs)
	if arn == "" {
		return properties
	}
	if properties == nil {
		properties = map[string]any{}
	}
	return stampARN(properties, arn)
}

// stampARN sets pulumi:arn when arn is usable and the map already exists.
// A nil map stays nil so a delete can still fall back to its pricing properties.
func stampARN(properties map[string]any, arn string) map[string]any {
	if arn == "" || properties == nil {
		return properties
	}
	if _, ok := properties[PropertyPulumiARN]; ok {
		return properties
	}
	properties[PropertyPulumiARN] = arn
	return properties
}

// forwardARNFallsBack reports whether a missing or unknown forward ARN should
// use the deployed ARN. A create or replacement has no deployed ARN of its own.
func forwardARNFallsBack(operation string) bool {
	switch operation {
	case stepCreate, stepReplace, stepCreateReplacement:
		return false
	default:
		return true
	}
}

// refsFromPropertyDependencies copies property-to-URN entries that name at
// least one resource. Empty lists mean the property is not a reference and are
// dropped. A nil or all-empty map returns nil.
func refsFromPropertyDependencies(in map[string][]string) map[string][]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string][]string)
	for key, urns := range in {
		if len(urns) == 0 {
			continue
		}
		out[key] = append([]string(nil), urns...)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// MapResources converts multiple Pulumi resources to ResourceDescriptors.
func MapResources(resources []PulumiResource) ([]engine.ResourceDescriptor, error) {
	var descriptors []engine.ResourceDescriptor
	for _, r := range resources {
		desc, err := MapResource(r)
		if err != nil {
			return nil, fmt.Errorf("mapping resource %s: %w", r.URN, err)
		}
		descriptors = append(descriptors, desc)
	}
	return descriptors, nil
}
