package registry_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/registry"
)

func TestExplicitProvider(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ raw, want string }{
		{" AWS ", "aws"},
		{"aws-native", "aws"},
		{"azurerm", "azure"},
		{"google", "gcp"},
	} {
		provider, ok := registry.ExplicitProvider(tc.raw)
		assert.True(t, ok, tc.raw)
		assert.Equal(t, tc.want, provider, tc.raw)
	}
	for _, raw := range []string{"", "unknown", "pulumi", "*"} {
		_, ok := registry.ExplicitProvider(raw)
		assert.False(t, ok, raw)
	}
}

func TestSelectPublicPlugins(t *testing.T) {
	t.Parallel()
	aws := publicEntry("aws-public", []string{"aws"}, true)
	azure := publicEntry("azure-public", []string{"azure"}, true)
	second := publicEntry("other-public", []string{"aws"}, true)
	carbon := registry.RegistryEntry{
		Name: "carbon", SupportedProviders: []string{"aws"}, Capabilities: []string{"carbon"}, AutoInstall: true,
	}
	wildcard := publicEntry("everything", []string{"*"}, true)
	deprecated := publicEntry("old-public", []string{"gcp"}, true)
	deprecated.Deprecated = true
	credentialed := publicEntry("aws-ce", []string{"aws"}, false)

	entries := []registry.RegistryEntry{azure, aws, second, carbon, wildcard, deprecated, credentialed}

	t.Run("aws and azure", func(t *testing.T) {
		t.Parallel()
		got := registry.SelectPublicPlugins(entries, nil, []string{"azure", "aws", "aws", "pulumi"}, "")
		require.Len(t, got, 2)
		assert.Equal(t, "aws", got[0].Provider)
		assert.Equal(t, registry.PublicInstallAmbiguous, got[0].Action)
		assert.Equal(t, []string{"aws-public", "other-public"}, got[0].Plugins)
		assert.Equal(t, "azure", got[1].Provider)
		assert.Equal(t, registry.PublicInstallInstall, got[1].Action)
		assert.Equal(t, "azure-public", got[1].Plugin)
	})

	t.Run("covered and no candidate", func(t *testing.T) {
		t.Parallel()
		got := registry.SelectPublicPlugins(entries, map[string]struct{}{"aws": {}}, []string{"aws", "gcp"}, "")
		assert.Empty(t, got)
	})

	t.Run("adapter", func(t *testing.T) {
		t.Parallel()
		aliased := aws
		aliased.Aliases = []string{"finfocus-plugin-aws-public"}
		withAlias := []registry.RegistryEntry{aliased, second, azure}
		got := registry.SelectPublicPlugins(withAlias, nil, []string{"aws"}, "finfocus-plugin-aws-public")
		require.Len(t, got, 1)
		assert.Equal(t, "aws-public", got[0].Plugin)
		assert.Empty(t, registry.SelectPublicPlugins(withAlias, nil, []string{"aws"}, "azure-public"))
	})
}

func TestPricingCoverage(t *testing.T) {
	t.Parallel()
	entries := []registry.RegistryEntry{
		{
			Name: "aws-public", Aliases: []string{"finfocus-plugin-aws-public"},
			SupportedProviders: []string{"aws"}, Capabilities: []string{"cost_projection"}, AutoInstall: true,
		},
		publicEntry("aws-ce", []string{"aws", "*"}, false),
		{Name: "carbon", SupportedProviders: []string{"aws"}, Capabilities: []string{"carbon"}},
		{Name: "scorer", SupportedProviders: []string{"*"}, Capabilities: []string{"recommendation_scoring"}},
	}

	covered := registry.PricingCoverage(entries, []registry.CoverageInstall{
		{Name: "carbon"},
		{Name: "scorer", ManifestProviders: []string{"aws"}},
		{Name: "local-prices", ManifestProviders: []string{"gcp", "*"}},
		{Name: "finfocus-plugin-aws-public"},
	})
	_, aws := covered["aws"]
	_, gcp := covered["gcp"]
	_, star := covered["*"]
	assert.True(t, aws, "alias of a pricing plugin covers aws")
	assert.True(t, gcp, "uncatalogued manifest provider counts")
	assert.False(t, star)
	assert.NotContains(t, covered, "azure")

	ce := registry.PricingCoverage(entries, []registry.CoverageInstall{{Name: "aws-ce"}})
	_, aws = ce["aws"]
	assert.True(t, aws, "an installed credentialed pricer still covers aws")
}

func TestEmbeddedRegistryAutoInstallMarks(t *testing.T) {
	t.Parallel()
	reg, err := registry.GetEmbeddedRegistry()
	require.NoError(t, err)
	marked := []string{}
	for name, entry := range reg.Plugins {
		if entry.AutoInstall {
			marked = append(marked, name)
		}
	}
	assert.ElementsMatch(t, []string{"aws-public", "azure-public"}, marked)
	for _, name := range []string{"aws-ce", "carbon", "scorer", "flexera", "vantage", "cloudzero"} {
		entry, ok := reg.Plugins[name]
		require.True(t, ok, name)
		assert.False(t, entry.AutoInstall, name)
	}
}

func publicEntry(name string, providers []string, auto bool) registry.RegistryEntry {
	return registry.RegistryEntry{
		Name:               name,
		SupportedProviders: providers,
		Capabilities:       []string{"cost_projection"},
		AutoInstall:        auto,
	}
}
