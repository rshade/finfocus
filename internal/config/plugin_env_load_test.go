package config_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/registry"
)

func TestEnv_HyphenatedCatalogPluginOverride(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_PLUGIN_DIR", "")
	t.Cleanup(config.SetCatalogPluginNamesForTest([]string{"aws-ce", "aws-public"}))
	t.Setenv("FINFOCUS_PLUGIN_AWS_CE_REGION", "us-west-2")
	t.Setenv("FINFOCUS_PLUGIN_AWS_PUBLIC_MAX_RETRY_COUNT", "5")

	cfg := config.New()

	assert.Equal(t, "us-west-2", cfg.Plugins["aws-ce"].Config["region"])
	assert.Equal(t, "5", cfg.Plugins["aws-public"].Config["max_retry_count"])
	assert.NotContains(t, cfg.Plugins, "aws")
	value, err := cfg.Get("plugins.aws-ce.region")
	require.NoError(t, err)
	assert.Equal(t, "us-west-2", value)
}

func TestEnv_HyphenatedPluginOverridesConfigFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("FINFOCUS_HOME", home)
	t.Setenv("FINFOCUS_PLUGIN_DIR", "")
	t.Cleanup(config.SetCatalogPluginNamesForTest(nil))
	require.NoError(t, os.WriteFile(filepath.Join(home, "config.hujson"),
		[]byte(`{"plugins": {"aws-ce": {"region": "us-east-1"}}}`), 0o600))
	t.Setenv("FINFOCUS_PLUGIN_AWS_CE_REGION", "us-west-2")

	cfg := config.New()

	value, err := cfg.Get("plugins.aws-ce.region")
	require.NoError(t, err)
	assert.Equal(t, "us-west-2", value)
	assert.NotContains(t, cfg.Plugins, "aws")
}

func TestEnv_HyphenatedInstalledPluginOverride(t *testing.T) {
	home := t.TempDir()
	t.Setenv("FINFOCUS_HOME", home)
	t.Setenv("FINFOCUS_PLUGIN_DIR", "")
	t.Cleanup(config.SetCatalogPluginNamesForTest(nil))
	require.NoError(t, os.MkdirAll(filepath.Join(home, "plugins", "my-plugin", "v1.0.0"), 0o700))
	t.Setenv("FINFOCUS_PLUGIN_MY_PLUGIN_ENDPOINT", "https://example.test")

	cfg := config.New()

	assert.Equal(t, "https://example.test", cfg.Plugins["my-plugin"].Config["endpoint"])
	assert.NotContains(t, cfg.Plugins, "my")
}

// TestEnv_SymlinkedPluginOverride covers a plugin installed as a symlinked
// directory, which discovery follows (#750).
func TestEnv_SymlinkedPluginOverride(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("os.Symlink may require elevation on Windows")
	}
	home := t.TempDir()
	t.Setenv("FINFOCUS_HOME", home)
	t.Setenv("FINFOCUS_PLUGIN_DIR", "")
	t.Cleanup(config.SetCatalogPluginNamesForTest(nil))
	target := filepath.Join(t.TempDir(), "linked-plugin")
	require.NoError(t, os.MkdirAll(filepath.Join(target, "v1.0.0"), 0o700))
	require.NoError(t, os.MkdirAll(filepath.Join(home, "plugins"), 0o700))
	require.NoError(t, os.Symlink(target, filepath.Join(home, "plugins", "linked-plugin")))
	t.Setenv("FINFOCUS_PLUGIN_LINKED_PLUGIN_REGION", "us-west-2")

	cfg := config.New()

	assert.Equal(t, "us-west-2", cfg.Plugins["linked-plugin"].Config["region"])
	assert.NotContains(t, cfg.Plugins, "linked")
}

func TestEnv_LegacyHyphenatedPluginOverride(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_PLUGIN_DIR", "")
	t.Cleanup(config.SetCatalogPluginNamesForTest([]string{"aws-ce"}))
	t.Setenv("FINFOCUS_COMPAT", "1")
	t.Setenv("PULUMICOST_PLUGIN_AWS_CE_REGION", "eu-west-1")

	cfg := config.New()

	assert.Equal(t, "eu-west-1", cfg.Plugins["aws-ce"].Config["region"])
	assert.NotContains(t, cfg.Plugins, "aws")
}

// TestEnv_GenericPluginEnvRoundTripsForCatalog pins the variable pluginhost
// delivers for a stored key against the name the loader files it under.
func TestEnv_GenericPluginEnvRoundTripsForCatalog(t *testing.T) {
	catalog, err := registry.ListPluginsFromRegistry()
	require.NoError(t, err)
	require.NotEmpty(t, catalog)
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_PLUGIN_DIR", "")
	t.Cleanup(config.SetCatalogPluginNamesForTest(catalog))
	for _, name := range catalog {
		t.Setenv(pluginhost.GenericPluginEnv(name, "max_retry_count"), name+"-value")
	}

	cfg := config.New()

	for _, name := range catalog {
		assert.Equal(t, name+"-value", cfg.Plugins[name].Config["max_retry_count"], name)
	}
	assert.NotContains(t, cfg.Plugins, "aws")
	assert.NotContains(t, cfg.Plugins, "azure")
}
