package engine

import (
	"encoding/json"
	"maps"

	"github.com/rshade/finfocus/internal/proto"
)

// MarshalJSON omits the provider region and the referenced resources'
// properties core adds to Properties and OldProperties. They are pricing
// inputs, not properties the resource declares, so user-facing JSON does not
// show them.
func (r ResourceDescriptor) MarshalJSON() ([]byte, error) {
	type plain ResourceDescriptor
	out := plain(r)
	out.Properties = withoutRefInputs(withoutProviderRegion(r.Properties))
	out.OldProperties = withoutRefInputs(withoutProviderRegion(r.OldProperties))
	return json.Marshal(out)
}

// withoutProviderRegion returns props without proto.ProviderRegionProperty.
// It returns props itself when the key is absent and never modifies props.
func withoutProviderRegion(props map[string]any) map[string]any {
	if _, ok := props[proto.ProviderRegionProperty]; !ok {
		return props
	}
	out := maps.Clone(props)
	delete(out, proto.ProviderRegionProperty)
	return out
}

// withoutPulumiARN returns props without the stamped resource ARN. That key is
// an identity for the plugin, not a property the resource declares. The caller's
// map stays as it was.
func withoutPulumiARN(props map[string]any) map[string]any {
	if _, ok := props[PropertyPulumiARN]; !ok {
		return props
	}
	out := maps.Clone(props)
	delete(out, PropertyPulumiARN)
	return out
}

// overviewRowForJSON is the row a page or document prints. The caller's maps
// stay as they were, including pulumi:arn for a later actual-cost call.
func overviewRowForJSON(row OverviewRow) OverviewRow {
	row.Properties = withoutPulumiARN(row.Properties)
	row.ProjectedProperties = withoutPulumiARN(row.ProjectedProperties)
	return row
}

// withoutProviderRegionRow returns row with the provider region and the stamped
// ARN removed from both property maps, for JSON and NDJSON output. The row's
// maps stay as they were.
func withoutProviderRegionRow(row OverviewRow) OverviewRow {
	row.Properties = withoutPulumiARN(withoutProviderRegion(row.Properties))
	row.ProjectedProperties = withoutPulumiARN(withoutProviderRegion(row.ProjectedProperties))
	return row
}
