package engine

import (
	"cmp"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/proto"
)

const (
	// AssetFormatCSV exports the asset register as RFC 4180 CSV.
	AssetFormatCSV = "csv"
	// AssetFormatJSON exports the asset register as an indented JSON document.
	AssetFormatJSON = "json"
	// AssetFormatCycloneDX exports the asset register as a CycloneDX 1.5 JSON BOM.
	AssetFormatCycloneDX = "cyclonedx"

	assetMoneyDigits      = 2
	cyclonedxBOMFormat    = "CycloneDX"
	cyclonedxSpecVersion  = "1.5"
	cyclonedxBOMVersion   = 1
	cyclonedxAppComponent = "application"
	cyclonedxResComponent = "platform"
	assetToolName         = "finfocus"
)

// AssetRecord is a single resource row in an exported asset register.
type AssetRecord struct {
	URN                  string            `json:"urn"`
	Name                 string            `json:"name"`
	Type                 string            `json:"type"`
	Provider             string            `json:"provider"`
	Region               string            `json:"region"`
	SKU                  string            `json:"sku"`
	CloudID              string            `json:"cloudId"`
	Created              string            `json:"created,omitempty"`
	LastChanged          string            `json:"lastChanged,omitempty"`
	Destroyed            string            `json:"destroyed,omitempty"`
	Retired              bool              `json:"retired"`
	ProjectedMonthlyCost *float64          `json:"projectedMonthlyCost,omitempty"`
	ActualMtdCost        *float64          `json:"actualMtdCost,omitempty"`
	Currency             string            `json:"currency,omitempty"`
	PluginSource         string            `json:"pluginSource,omitempty"`
	Tags                 map[string]string `json:"tags,omitempty"`
}

// AssetTotals summarizes active (non-retired) resource counts and costs.
// Retired resources are excluded from all cost totals. UnpricedCount is the
// active resources that ProjectedMonthlyCost leaves out because no plugin
// priced them.
type AssetTotals struct {
	ActiveCount          int      `json:"activeCount"`
	RetiredCount         int      `json:"retiredCount"`
	UnpricedCount        int      `json:"unpricedCount"`
	ProjectedMonthlyCost *float64 `json:"projectedMonthlyCost,omitempty"`
	ActualMtdCost        *float64 `json:"actualMtdCost,omitempty"`
	Currency             string   `json:"currency,omitempty"`
}

// AssetRegister is the complete CMDB-ready asset register document for a stack.
type AssetRegister struct {
	Stack       string        `json:"stack,omitempty"`
	ToolVersion string        `json:"-"`
	GeneratedAt time.Time     `json:"generatedAt"`
	Assets      []AssetRecord `json:"assets"`
	Totals      AssetTotals   `json:"totals"`
}

// ErrRetiredNeedsState rejects a preview as the inventory for retired assets:
// pulumi preview leaves out unchanged resources, which would look destroyed.
var ErrRetiredNeedsState = errors.New(
	"destroyed resources need the deployed stack: a preview can leave out unchanged resources")

// RetiredAsset describes a resource no longer in active state, derived from cost history.
type RetiredAsset struct {
	URN         string
	Type        string
	Provider    string
	Region      string
	SKU         string
	Destroyed   time.Time
	MonthlyCost *float64
	Currency    string
}

// ValidateAssetFormat normalizes and validates an asset register export format.
// An empty string defaults to AssetFormatCSV.
func ValidateAssetFormat(format string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(format))
	switch normalized {
	case "", AssetFormatCSV:
		return AssetFormatCSV, nil
	case AssetFormatJSON:
		return AssetFormatJSON, nil
	case AssetFormatCycloneDX:
		return AssetFormatCycloneDX, nil
	default:
		return "", fmt.Errorf("unsupported export format %q (supported: csv, json, cyclonedx)", format)
	}
}

// RetiredAssetsFromSnapshots identifies resources present in historical CostSnapshots
// that are absent from activeURNs. Each retired resource carries its final recorded
// monthly cost and the timestamp when it was first observed missing (or last seen
// if no subsequent snapshot exists).
func RetiredAssetsFromSnapshots(snapshots []history.CostSnapshot, activeURNs map[string]struct{}) []RetiredAsset {
	if len(snapshots) == 0 {
		return nil
	}

	sorted := slices.Clone(snapshots)
	slices.SortFunc(sorted, func(a, b history.CostSnapshot) int {
		if a.Timestamp.Before(b.Timestamp) {
			return -1
		}
		if a.Timestamp.After(b.Timestamp) {
			return 1
		}
		return cmp.Compare(a.Version, b.Version)
	})

	// The last snapshot that lists a resource wins, so one that was destroyed
	// and created again is retired from its final appearance.
	last := make(map[string]RetiredAsset)
	for i, snap := range sorted {
		gone := sorted[min(i+1, len(sorted)-1)].Timestamp.UTC()
		for _, res := range snap.Resources {
			if _, active := activeURNs[res.URN]; active || res.URN == "" {
				continue
			}
			last[res.URN] = RetiredAsset{
				URN:         res.URN,
				Type:        res.Type,
				Provider:    res.Provider,
				Region:      res.Region,
				SKU:         res.SKU,
				Destroyed:   gone,
				MonthlyCost: &res.MonthlyCost,
				Currency:    snap.Currency,
			}
		}
	}
	retired := slices.Collect(maps.Values(last))
	slices.SortFunc(retired, func(a, b RetiredAsset) int {
		return strings.Compare(a.URN, b.URN)
	})
	return retired
}

// BuildAssetRegister constructs a deterministic AssetRegister from active resource
// descriptors, optional projected and actual cost results, and optional retired assets.
// Retired assets are left out of the cost totals.
func BuildAssetRegister(
	stack string,
	descriptors []ResourceDescriptor,
	projected []CostResult,
	actual []CostResult,
	retired []RetiredAsset,
	generatedAt time.Time,
) AssetRegister {
	projByID := indexPluginCosts(projected)
	actualByID := indexPluginCosts(actual)
	// An actual cost needs a bill. A plugin that marks nothing can be reporting
	// its own list-price figure, and a wholly estimated amount has no bill behind
	// it. A partly billed amount keeps the plugin's estimate for the other days.
	for id, result := range actualByID {
		if result.Provenance != CostProvenanceBilled || result.PluginEstimated && result.BilledCost == 0 {
			delete(actualByID, id)
		}
	}

	activeURNs := make(map[string]struct{}, len(descriptors))
	assets := make([]AssetRecord, 0, len(descriptors))

	for _, desc := range descriptors {
		rec := buildActiveAssetRecord(desc, projByID[desc.ID], actualByID[desc.ID])
		activeURNs[rec.URN] = struct{}{}
		assets = append(assets, rec)
	}

	for _, r := range retired {
		if _, active := activeURNs[r.URN]; active || r.URN == "" {
			continue
		}
		assets = append(assets, retiredAssetRecord(r))
	}

	slices.SortFunc(assets, func(a, b AssetRecord) int {
		if a.Retired != b.Retired {
			if !a.Retired {
				return -1
			}
			return 1
		}
		return strings.Compare(a.URN, b.URN)
	})

	return AssetRegister{
		Stack:       stack,
		GeneratedAt: generatedAt.UTC(),
		Assets:      assets,
		Totals:      computeAssetTotals(assets),
	}
}

func retiredAssetRecord(r RetiredAsset) AssetRecord {
	rec := AssetRecord{
		URN:                  r.URN,
		Name:                 assetNameFromURN(r.URN),
		Type:                 r.Type,
		Provider:             r.Provider,
		Region:               r.Region,
		SKU:                  r.SKU,
		Retired:              true,
		ProjectedMonthlyCost: r.MonthlyCost,
		Currency:             r.Currency,
	}
	if !r.Destroyed.IsZero() {
		rec.Destroyed = r.Destroyed.UTC().Format(time.RFC3339)
	}
	return rec
}

// indexPluginCosts keeps the results a plugin priced. A placeholder for a
// resource no plugin priced, and an actual cost computed from state, are left
// out: neither is a cost the register can report.
func indexPluginCosts(results []CostResult) map[string]*CostResult {
	index := make(map[string]*CostResult, len(results))
	for i := range results {
		r := &results[i]
		plugin := assetPluginName(r)
		if r.Error != nil || plugin == "" || plugin == adapterNone || plugin == adapterEstimate {
			continue
		}
		index[r.ResourceID] = r
	}
	return index
}

func buildActiveAssetRecord(desc ResourceDescriptor, projected, actual *CostResult) AssetRecord {
	urn := cmp.Or(stringProperty(desc.Properties, PropertyPulumiURN), desc.ID)
	properties := ConvertToProto(desc.Properties)
	rec := AssetRecord{
		URN:         urn,
		Name:        assetNameFromURN(urn),
		Type:        desc.Type,
		Provider:    desc.Provider,
		Region:      proto.DeclaredRegion(desc.Provider, properties),
		SKU:         proto.DeclaredSKU(desc.Provider, desc.Type, properties),
		CloudID:     assetCloudID(desc.Properties),
		Created:     stringProperty(desc.Properties, PropertyPulumiCreated),
		LastChanged: stringProperty(desc.Properties, PropertyPulumiModified),
		Tags:        assetTags(desc.Properties),
	}
	if projected != nil {
		rec.ProjectedMonthlyCost = &projected.Monthly
		rec.Currency = projected.Currency
		rec.PluginSource = assetPluginName(projected)
	}
	if actual != nil {
		rec.ActualMtdCost = &actual.TotalCost
		rec.Currency = cmp.Or(rec.Currency, actual.Currency)
		rec.PluginSource = cmp.Or(rec.PluginSource, assetPluginName(actual))
	}
	return rec
}

// assetTags leaves out Pulumi's own "__" keys, such as __defaults.
func assetTags(props map[string]any) map[string]string {
	tags := history.ExtractTagsFromProperties(props)
	maps.DeleteFunc(tags, func(key, _ string) bool { return strings.HasPrefix(key, "__") })
	return tags
}

// assetPluginName drops the cache marker, so a second export of an unchanged
// stack is the same as the first.
func assetPluginName(result *CostResult) string {
	return strings.TrimSuffix(result.Adapter, cachedAdapterSuffix)
}

func computeAssetTotals(assets []AssetRecord) AssetTotals {
	var (
		totals      AssetTotals
		projSum     float64
		hasProj     bool
		actualSum   float64
		hasActual   bool
		firstCurSet bool
	)
	for _, a := range assets {
		if a.Retired {
			totals.RetiredCount++
			continue
		}
		totals.ActiveCount++
		if a.ProjectedMonthlyCost != nil {
			projSum += *a.ProjectedMonthlyCost
			hasProj = true
		} else {
			totals.UnpricedCount++
		}
		if a.ActualMtdCost != nil {
			actualSum += *a.ActualMtdCost
			hasActual = true
		}
		if !firstCurSet && a.Currency != "" {
			totals.Currency = a.Currency
			firstCurSet = true
		}
	}
	if hasProj {
		totals.ProjectedMonthlyCost = &projSum
	}
	if hasActual {
		totals.ActualMtdCost = &actualSum
	}
	return totals
}

func stringProperty(props map[string]any, key string) string {
	value, _ := props[key].(string)
	return value
}

// assetNameFromURN is the logical name at the end of a Pulumi URN. A Terraform
// address has none and is its own name.
func assetNameFromURN(urn string) string {
	if !strings.HasPrefix(urn, "urn:pulumi:") {
		return urn
	}
	if idx := strings.LastIndex(urn, "::"); idx >= 0 && idx+2 < len(urn) {
		return urn[idx+2:]
	}
	return urn
}

// assetCloudID reads only the resource's own identity. A plain "arn" input can
// name another resource.
func assetCloudID(props map[string]any) string {
	return cmp.Or(
		stringProperty(props, PropertyPulumiARN),
		stringProperty(props, propertyTerraformARN),
		stringProperty(props, PropertyPulumiCloudID),
		stringProperty(props, propertyTerraformCloudID),
	)
}

// WriteAssetRegister encodes reg into w using csv, json, or cyclonedx format.
func WriteAssetRegister(w io.Writer, format string, reg AssetRegister) error {
	resolved, err := ValidateAssetFormat(format)
	if err != nil {
		return err
	}
	switch resolved {
	case AssetFormatCSV:
		return writeAssetRegisterCSV(w, reg)
	case AssetFormatJSON:
		return writeAssetRegisterJSON(w, reg)
	case AssetFormatCycloneDX:
		return writeAssetRegisterCycloneDX(w, reg)
	default:
		return fmt.Errorf("unsupported export format %q (supported: csv, json, cyclonedx)", format)
	}
}

// assetCSVHeader names the columns in the order writeAssetRegisterCSV fills
// them. They match the JSON field names.
const assetCSVHeader = "urn,name,type,provider,region,sku,cloudId,created,lastChanged,destroyed,retired," +
	"projectedMonthlyCost,actualMtdCost,currency,pluginSource,tags"

func writeAssetRegisterCSV(w io.Writer, reg AssetRegister) error {
	writer := csv.NewWriter(w)
	if err := writer.Write(strings.Split(assetCSVHeader, ",")); err != nil {
		return fmt.Errorf("writing csv header: %w", err)
	}
	for _, a := range reg.Assets {
		row := []string{
			assetCSVText(a.URN),
			assetCSVText(a.Name),
			assetCSVText(a.Type),
			assetCSVText(a.Provider),
			assetCSVText(a.Region),
			assetCSVText(a.SKU),
			assetCSVText(a.CloudID),
			assetCSVText(a.Created),
			assetCSVText(a.LastChanged),
			assetCSVText(a.Destroyed),
			strconv.FormatBool(a.Retired),
			formatOptionalMoney(a.ProjectedMonthlyCost),
			formatOptionalMoney(a.ActualMtdCost),
			assetCSVText(a.Currency),
			assetCSVText(a.PluginSource),
			assetCSVText(formatAssetTags(a.Tags)),
		}
		if err := writer.Write(row); err != nil {
			return fmt.Errorf("writing csv row for %s: %w", a.URN, err)
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return fmt.Errorf("flushing csv writer: %w", err)
	}
	return nil
}

// assetCSVText keeps a spreadsheet from running a cell as a formula: resource
// names and tags come from the stack. The quote is the marker for plain text.
func assetCSVText(cell string) string {
	if cell != "" && strings.ContainsRune("=+-@\t\r", rune(cell[0])) {
		return "'" + cell
	}
	return cell
}

func formatOptionalMoney(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', assetMoneyDigits, 64)
}

// formatAssetTags joins key=value pairs with semicolons. A backslash marks a
// separator that belongs to a tag, so the pairs can be split again.
func formatAssetTags(tags map[string]string) string {
	if len(tags) == 0 {
		return ""
	}
	keys := slices.Sorted(maps.Keys(tags))
	parts := make([]string, 0, len(keys))
	escapeKey := strings.NewReplacer(`\`, `\\`, ";", `\;`, "=", `\=`)
	escapeValue := strings.NewReplacer(`\`, `\\`, ";", `\;`)
	for _, k := range keys {
		parts = append(parts, escapeKey.Replace(k)+"="+escapeValue.Replace(tags[k]))
	}
	return strings.Join(parts, ";")
}

func writeAssetRegisterJSON(w io.Writer, reg AssetRegister) error {
	if reg.Assets == nil {
		reg.Assets = []AssetRecord{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(reg); err != nil {
		return fmt.Errorf("encoding asset register json: %w", err)
	}
	return nil
}

type cycloneDXBOM struct {
	BOMFormat   string               `json:"bomFormat"`
	SpecVersion string               `json:"specVersion"`
	Version     int                  `json:"version"`
	Metadata    cycloneDXMetadata    `json:"metadata"`
	Components  []cycloneDXComponent `json:"components"`
}

type cycloneDXMetadata struct {
	Timestamp string              `json:"timestamp"`
	Tools     cycloneDXTools      `json:"tools"`
	Component *cycloneDXComponent `json:"component,omitempty"`
}

type cycloneDXTools struct {
	Components []cycloneDXComponent `json:"components"`
}

type cycloneDXComponent struct {
	Type       string              `json:"type"`
	BOMRef     string              `json:"bom-ref,omitempty"`
	Name       string              `json:"name"`
	Version    string              `json:"version,omitempty"`
	Group      string              `json:"group,omitempty"`
	Properties []cycloneDXProperty `json:"properties,omitempty"`
}

type cycloneDXProperty struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func writeAssetRegisterCycloneDX(w io.Writer, reg AssetRegister) error {
	toolVersion := reg.ToolVersion
	if toolVersion == "" {
		toolVersion = "dev"
	}

	components := make([]cycloneDXComponent, 0, len(reg.Assets))
	for _, a := range reg.Assets {
		components = append(components, assetToCycloneDXComponent(a))
	}

	meta := cycloneDXMetadata{
		Timestamp: reg.GeneratedAt.UTC().Format(time.RFC3339),
		Tools: cycloneDXTools{
			Components: []cycloneDXComponent{
				{
					Type:    cyclonedxAppComponent,
					Name:    assetToolName,
					Version: toolVersion,
				},
			},
		},
	}
	if reg.Stack != "" {
		meta.Component = &cycloneDXComponent{
			Type: cyclonedxAppComponent,
			Name: reg.Stack,
		}
	}

	bom := cycloneDXBOM{
		BOMFormat:   cyclonedxBOMFormat,
		SpecVersion: cyclonedxSpecVersion,
		Version:     cyclonedxBOMVersion,
		Metadata:    meta,
		Components:  components,
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(bom); err != nil {
		return fmt.Errorf("encoding cyclonedx bom: %w", err)
	}
	return nil
}

func assetToCycloneDXComponent(a AssetRecord) cycloneDXComponent {
	props := make([]cycloneDXProperty, 0)
	addProp := func(name, value string) {
		if value != "" {
			props = append(props, cycloneDXProperty{Name: name, Value: value})
		}
	}
	addProp("finfocus:type", a.Type)
	addProp("finfocus:provider", a.Provider)
	addProp("finfocus:region", a.Region)
	addProp("finfocus:sku", a.SKU)
	addProp("finfocus:cloudId", a.CloudID)
	addProp("finfocus:created", a.Created)
	addProp("finfocus:lastChanged", a.LastChanged)
	addProp("finfocus:destroyed", a.Destroyed)
	props = append(props, cycloneDXProperty{
		Name:  "finfocus:retired",
		Value: strconv.FormatBool(a.Retired),
	})
	addProp("finfocus:projectedMonthlyCost", formatOptionalMoney(a.ProjectedMonthlyCost))
	addProp("finfocus:actualMtdCost", formatOptionalMoney(a.ActualMtdCost))
	addProp("finfocus:currency", a.Currency)
	addProp("finfocus:pluginSource", a.PluginSource)

	for _, k := range slices.Sorted(maps.Keys(a.Tags)) {
		props = append(props, cycloneDXProperty{
			Name:  "finfocus:tag:" + k,
			Value: a.Tags[k],
		})
	}

	return cycloneDXComponent{
		Type:       cyclonedxResComponent,
		BOMRef:     a.URN,
		Name:       a.Name,
		Group:      a.Provider,
		Properties: props,
	}
}
