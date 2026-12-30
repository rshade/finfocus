package pluginhost_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/specadoption"
)

func definedCapabilities() []pbc.PluginCapability {
	values := make([]pbc.PluginCapability, 0, len(pbc.PluginCapability_name))
	for number := range maps.Keys(pbc.PluginCapability_name) {
		values = append(values, pbc.PluginCapability(number))
	}
	slices.Sort(values)
	return values
}

// TestCapabilityUses fails when the pinned finfocus-spec defines a capability
// that core neither names nor classifies, so a spec bump has to decide.
func TestCapabilityUses(t *testing.T) {
	t.Parallel()

	for _, capability := range definedCapabilities() {
		name, skipped, ok := pluginhost.CapabilityUseForTest(capability)
		require.True(t, ok,
			"%s has no capabilityUses entry in internal/pluginhost/host.go: give it the name core uses, "+
				`or skipped: "#NNNN" (the core issue that adopts it) or "n/a: <reason>"`, capability)
		require.NotEqual(t, name == "", skipped == "",
			"%s needs exactly one of name and skipped (name %q, skipped %q)", capability, name, skipped)

		got := pluginhost.ConvertCapabilities([]pbc.PluginCapability{capability})
		if name != "" {
			assert.Equal(t, []string{name}, got, capability.String())
			continue
		}
		require.NoError(t, specadoption.ValidClassification(skipped), capability.String())
		assert.Empty(t, got, capability.String())
	}
}

// TestConvertCapabilities_EveryValue pins the name ConvertCapabilities gave
// each capability before capabilityUses replaced its switch.
func TestConvertCapabilities_EveryValue(t *testing.T) {
	t.Parallel()

	want := map[pbc.PluginCapability][]string{
		pbc.PluginCapability_PLUGIN_CAPABILITY_UNSPECIFIED:             {},
		pbc.PluginCapability_PLUGIN_CAPABILITY_PROJECTED_COSTS:         {"projected_costs"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_ACTUAL_COSTS:            {"actual_costs"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_CARBON:                  {"carbon"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_RECOMMENDATIONS:         {"recommendations"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_DRY_RUN:                 {"dry_run"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_BUDGETS:                 {"budgets"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_ENERGY:                  {"energy"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_WATER:                   {"water"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_PRICING_SPEC:            {"pricing_spec"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_ESTIMATE_COST:           {"estimate_cost"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_DISMISS_RECOMMENDATIONS: {"dismiss_recommendations"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_BATCH_COST:              {"batch_cost"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_RESOLVE_RESOURCE_TYPES:  {"resolve_resource_types"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_USAGE_STATS:             {"usage_stats"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_ALLOCATION:              {"allocation"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_CONTRACT_COMMITMENTS:    {"contract_commitments"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_INVOICE_DATA:            {},
		pbc.PluginCapability_PLUGIN_CAPABILITY_RECOMMENDATION_SCORING:  {"recommendation_scoring"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_COST_PARSE:              {"cost_parse"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_HISTORICAL_CARBON:       {"historical_carbon"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_LIFECYCLE_SOURCE:        {"lifecycle_source"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_LICENSE_ENTITLEMENTS:    {"license_entitlements"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_VULNERABILITY_SOURCE:    {"vulnerability_source"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_POLICY_SOURCE:           {"policy_source"},
		pbc.PluginCapability_PLUGIN_CAPABILITY_RECOMMENDATION_HISTORY:  {},
		pbc.PluginCapability_PLUGIN_CAPABILITY_COST_EVENT_SOURCE:       {},
		pbc.PluginCapability_PLUGIN_CAPABILITY_OWNERSHIP_SOURCE:        {},
		pbc.PluginCapability_PLUGIN_CAPABILITY_SKU_PRICES:              {},
		pbc.PluginCapability_PLUGIN_CAPABILITY_UNIT_METRIC_SOURCE:      {},
		pbc.PluginCapability_PLUGIN_CAPABILITY_SCOPED_COST_SOURCE:      {},
	}
	assert.ElementsMatch(t, definedCapabilities(), slices.Collect(maps.Keys(want)),
		"every defined capability needs a row here")

	for capability, names := range want {
		assert.Equal(t, names, pluginhost.ConvertCapabilities([]pbc.PluginCapability{capability}),
			capability.String())
	}
	assert.Equal(t, []string{}, pluginhost.ConvertCapabilities([]pbc.PluginCapability{999}),
		"a value from a newer spec than core pins is left out")
	assert.Equal(t, []string{"budgets", "projected_costs"}, pluginhost.ConvertCapabilities([]pbc.PluginCapability{
		pbc.PluginCapability_PLUGIN_CAPABILITY_INVOICE_DATA,
		pbc.PluginCapability_PLUGIN_CAPABILITY_BUDGETS,
		999,
		pbc.PluginCapability_PLUGIN_CAPABILITY_PROJECTED_COSTS,
	}), "input order is kept and skipped values drop out")
}
