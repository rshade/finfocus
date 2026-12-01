package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPluginEnvNamesParse(t *testing.T) {
	t.Parallel()

	names := newPluginEnvNames(
		[]string{"aws", "aws-ce", "aws-public", "foo-bar", "foo_bar"},
		map[string][]string{"aws-public": {"log-level"}, "kubecost": {"endpoint"}},
	)

	tests := []struct {
		name       string
		variable   string
		wantPlugin string
		wantKey    string
		wantOK     bool
	}{
		{"hyphenated plugin", "FINFOCUS_PLUGIN_AWS_CE_REGION", "aws-ce", "region", true},
		{"single-segment plugin", "FINFOCUS_PLUGIN_AWS_REGION", "aws", "region", true},
		{"multi-segment key on hyphenated plugin", "FINFOCUS_PLUGIN_AWS_PUBLIC_MAX_RETRY_COUNT",
			"aws-public", "max_retry_count", true},
		{"unknown plugin keeps first segment", "FINFOCUS_PLUGIN_CUSTOM_THING_KEY", "custom", "thing_key", true},
		{"longest known name wins over aws", "FINFOCUS_PLUGIN_AWS_CE_CE_REGION", "aws-ce", "ce_region", true},
		{"stored hyphenated key", "FINFOCUS_PLUGIN_AWS_PUBLIC_LOG_LEVEL", "aws-public", "log-level", true},
		{"plugin named only by stored config", "FINFOCUS_PLUGIN_KUBECOST_ENDPOINT", "kubecost", "endpoint", true},
		{"lowercase variable", "FINFOCUS_PLUGIN_aws_ce_region", "aws-ce", "region", true},
		{"colliding names fall back to first segment", "FINFOCUS_PLUGIN_FOO_BAR_KEY", "foo", "bar_key", true},
		{"known plugin without key", "FINFOCUS_PLUGIN_AWS_CE", "", "", false},
		{"known plugin with empty key", "FINFOCUS_PLUGIN_AWS_CE_", "", "", false},
		{"known plugin with empty key is not a shorter plugin's key", "FINFOCUS_PLUGIN_AWS_PUBLIC_", "", "", false},
		{"name only", "FINFOCUS_PLUGIN_AWS", "", "", false},
		{"empty plugin segment", "FINFOCUS_PLUGIN__KEY", "", "", false},
		{"other prefix", "FINFOCUS_OUTPUT_FORMAT", "", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			plugin, key, ok := names.parse(PluginEnvPrefix, tt.variable)
			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.wantPlugin, plugin)
			assert.Equal(t, tt.wantKey, key)
		})
	}
}

func TestPluginEnvNamesParseLegacyPrefix(t *testing.T) {
	t.Parallel()

	names := newPluginEnvNames([]string{"aws-ce"}, nil)
	plugin, key, ok := names.parse(legacyPluginEnvPrefix, "PULUMICOST_PLUGIN_AWS_CE_REGION")
	assert.True(t, ok)
	assert.Equal(t, "aws-ce", plugin)
	assert.Equal(t, "region", key)
}

func TestPluginEnvNameRoundTrip(t *testing.T) {
	t.Parallel()

	known := []string{"aws", "aws-ce", "aws-public", "azure-public", "kubernetes"}
	names := newPluginEnvNames(known, map[string][]string{"aws-ce": {"log-level"}})
	for _, plugin := range known {
		for _, key := range []string{"region", "max_retry_count"} {
			gotPlugin, gotKey, ok := names.parse(PluginEnvPrefix, PluginEnvName(plugin, key))
			assert.True(t, ok, "%s/%s", plugin, key)
			assert.Equal(t, plugin, gotPlugin, "%s/%s", plugin, key)
			assert.Equal(t, key, gotKey, "%s/%s", plugin, key)
		}
	}
	gotPlugin, gotKey, ok := names.parse(PluginEnvPrefix, PluginEnvName("aws-ce", "log-level"))
	assert.True(t, ok)
	assert.Equal(t, "aws-ce", gotPlugin)
	assert.Equal(t, "log-level", gotKey)
}
