package pluginhost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
)

func TestRememberAdvertisedSettingsRecordsCatalog(t *testing.T) {
	home := t.TempDir()
	t.Setenv("FINFOCUS_HOME", home)
	config.ResetPluginSecretsForTest()
	t.Cleanup(config.ResetPluginSecretsForTest)

	rememberAdvertisedSettings("cataloged", []*pbc.PluginSetting{
		{Key: "region", Secret: false},
		{Key: "dsn", Secret: true},
		{Key: ""},
		nil,
	})
	cfg := &config.Config{Plugins: map[string]config.PluginConfig{
		"cataloged": {Config: map[string]any{
			"region": "us-east-1",
			"dsn":    "dsn-value",
			"extra":  "hidden-extra",
		}},
	}}
	masked := cfg.MaskedForDisplay()
	assert.Equal(t, "us-east-1", masked.Plugins["cataloged"].Config["region"])
	assert.Equal(t, config.RedactedValue, masked.Plugins["cataloged"].Config["dsn"])
	assert.Equal(t, config.RedactedValue, masked.Plugins["cataloged"].Config["extra"])
	assert.NotEqual(t, "dsn-value", masked.Plugins["cataloged"].Config["dsn"])

	data, err := os.ReadFile(filepath.Join(home, "plugin-secret-keys.json"))
	require.NoError(t, err)
	assert.Contains(t, string(data), "plugins.cataloged.region")
	assert.Contains(t, string(data), "plugins.cataloged.dsn")
	assert.NotContains(t, string(data), "dsn-value")
	assert.NotContains(t, string(data), "us-east-1")

	rememberAdvertisedSettings("cataloged", nil)
	masked = cfg.MaskedForDisplay()
	assert.Equal(t, config.RedactedValue, masked.Plugins["cataloged"].Config["region"])
	_, err = os.Stat(filepath.Join(home, "plugin-secret-keys.json"))
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestRememberAdvertisedSettingsRetriesDirtyCatalog(t *testing.T) {
	home := t.TempDir()
	t.Setenv("FINFOCUS_HOME", home)
	config.ResetPluginSecretsForTest()
	t.Cleanup(config.ResetPluginSecretsForTest)

	path := filepath.Join(home, "plugin-secret-keys.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"known":"bad"}`), 0o600))
	rememberAdvertisedSettings("cataloged", []*pbc.PluginSetting{{Key: "region", Secret: false}})
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "plugins.cataloged.region")

	require.NoError(t, os.WriteFile(path, []byte(`{"known":[],"secret":[]}`), 0o600))
	rememberAdvertisedSettings("cataloged", []*pbc.PluginSetting{{Key: "region", Secret: false}})
	data, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "plugins.cataloged.region")
	assert.NotContains(t, string(data), "us-east-1")
}
