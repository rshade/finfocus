package cli

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/ingest"
	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/internal/stackload"
)

// errUnreadableExport carries no parser text, which can quote the export.
var errUnreadableExport = errors.New("a stack export could not be read")

// deployedResource is what one export says about one resource. The inputs stay
// in memory for the comparison and never leave it.
type deployedResource struct {
	resourceType string
	provider     string
	cloudID      string
	sku          string
	region       string
	created      time.Time
	inputs       map[string]any
}

// compareExports reports what changed between two consecutive stack exports, by
// URN. A nil before is the empty stack that the first update started from.
func compareExports(ctx context.Context, before, after []byte) (map[string]blame.ResourceChangeSummary, error) {
	older, err := exportedResources(ctx, before)
	if err != nil {
		return nil, err
	}
	newer, err := exportedResources(ctx, after)
	if err != nil {
		return nil, err
	}
	return diffResources(older, newer), nil
}

func diffResources(older, newer map[string]deployedResource) map[string]blame.ResourceChangeSummary {
	changes := make(map[string]blame.ResourceChangeSummary)
	for urn, now := range newer {
		was, existed := older[urn]
		if !existed {
			changes[urn] = summarizeChange(urn, blame.OperationCreate, nil, &now)
			continue
		}
		change := summarizeChange(urn, blame.OperationUpdate, &was, &now)
		change.ChangedInputs, change.Undisclosed = changedInputNames(was.inputs, now.inputs)
		if recreated(was, now) {
			change.Operation = blame.OperationReplace
		} else if was.sku == now.sku && was.region == now.region && len(change.ChangedInputs) == 0 && !change.Undisclosed {
			continue
		}
		changes[urn] = change
	}
	for urn, was := range older {
		if _, exists := newer[urn]; !exists {
			changes[urn] = summarizeChange(urn, blame.OperationDelete, &was, nil)
		}
	}
	return changes
}

// recreated reports whether two copies of one URN are different cloud resources. A
// named resource keeps its cloud ID when it is replaced, but Pulumi sets a new
// creation time only when it makes the resource again.
func recreated(was, now deployedResource) bool {
	return was.cloudID != "" && now.cloudID != "" && was.cloudID != now.cloudID || now.created.After(was.created)
}

func summarizeChange(urn, operation string, before, after *deployedResource) blame.ResourceChangeSummary {
	change := blame.ResourceChangeSummary{URN: urn, Operation: operation}
	if before != nil {
		change.Type, change.Provider, change.BeforeType = before.resourceType, before.provider, before.resourceType
		change.BeforeCloudID, change.BeforeSKU, change.BeforeRegion = before.cloudID, before.sku, before.region
	}
	if after != nil {
		change.Type, change.Provider = after.resourceType, after.provider
		change.AfterCloudID, change.AfterSKU, change.AfterRegion = after.cloudID, after.sku, after.region
	}
	return change
}

func exportedResources(ctx context.Context, export []byte) (map[string]deployedResource, error) {
	if export == nil {
		return map[string]deployedResource{}, nil
	}
	snapshot, err := stackload.LoadState(ctx, stackload.Source{StateData: export, SkipPreview: true})
	if err != nil {
		return nil, errUnreadableExport
	}
	inputs := liveInputs(snapshot.RawState)
	resources := make(map[string]deployedResource, len(snapshot.RawState))
	for _, desc := range snapshot.UniqueDeployedDescriptors() {
		if engine.IsPulumiInternalType(desc.Type) {
			continue
		}
		properties := engine.ConvertToProto(desc.Properties)
		resources[desc.ID] = deployedResource{
			resourceType: desc.Type,
			provider:     desc.Provider,
			cloudID:      exportedCloudID(properties),
			sku:          proto.DeclaredSKU(desc.Provider, desc.Type, properties),
			region:       proto.DeclaredRegion(desc.Provider, properties),
			created:      createdTime(desc),
			inputs:       inputs[desc.ID],
		}
	}
	return resources, nil
}

// exportedCloudID is the resource's cloud id, and empty when Pulumi did not know
// it yet.
func exportedCloudID(properties map[string]string) string {
	id := properties[engine.PropertyPulumiCloudID]
	if id == proto.UnknownPulumiValue {
		return ""
	}
	return id
}

// liveInputs maps each URN to its inputs, from the copy that is not waiting for
// deletion when there are two.
func liveInputs(state []ingest.StackExportResource) map[string]map[string]any {
	inputs := make(map[string]map[string]any, len(state))
	for _, resource := range state {
		if _, seen := inputs[resource.URN]; !seen || !resource.Delete {
			inputs[resource.URN] = resource.Inputs
		}
	}
	return inputs
}

// secretCiphertext is the encrypted value in a Pulumi secret.
const secretCiphertext = "ciphertext"

// changedInputNames lists the top-level inputs that differ. It names no
// credential, Pulumi internal, or input that holds a secret. The result is true
// when a credential or a secret is among them.
func changedInputNames(before, after map[string]any) ([]string, bool) {
	var names []string
	undisclosed := false
	add := func(name string) {
		switch {
		case config.IsCredentialName(name) || holdsSecret(before[name]) || holdsSecret(after[name]):
			undisclosed = true
		case !engine.IsHiddenPropertyKey(name):
			names = append(names, name)
		}
	}
	for name, value := range after {
		if old, had := before[name]; !had || !sameInput(old, value) {
			add(name)
		}
	}
	for name := range before {
		if _, has := after[name]; !has {
			add(name)
		}
	}
	slices.SortFunc(names, strings.Compare)
	return names, undisclosed
}

// sameInput compares two input values. Pulumi encrypts a secret again on every
// update, so two secrets that differ only in their ciphertext are the same.
func sameInput(before, after any) bool {
	switch old := before.(type) {
	case map[string]any:
		now, ok := after.(map[string]any)
		return ok && maps.EqualFunc(withoutCiphertext(old), withoutCiphertext(now), sameInput)
	case []any:
		now, ok := after.([]any)
		return ok && slices.EqualFunc(old, now, sameInput)
	default:
		return reflect.DeepEqual(before, after)
	}
}

// withoutCiphertext keeps the other fields of a secret, because Pulumi marks an
// asset with the same key and its hash does show a change.
func withoutCiphertext(value map[string]any) map[string]any {
	if !history.IsPulumiSecret(value) {
		return value
	}
	fields := maps.Clone(value)
	delete(fields, secretCiphertext)
	return fields
}

// holdsSecret reports whether value is, or contains at any depth, a Pulumi
// secret.
func holdsSecret(value any) bool {
	if history.IsPulumiSecret(value) {
		return true
	}
	switch typed := value.(type) {
	case map[string]any:
		for _, item := range typed {
			if holdsSecret(item) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(typed, holdsSecret)
	}
	return false
}
