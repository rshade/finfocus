package config

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPluginSettingCatalogFailClosed(t *testing.T) {
	home := t.TempDir()
	t.Setenv("FINFOCUS_HOME", home)
	ResetPluginSecretsForTest()
	t.Cleanup(ResetPluginSecretsForTest)

	cfg := &Config{Plugins: map[string]PluginConfig{
		"shown": {Config: map[string]any{
			"region":  "us-east-1",
			"dsn":     "dsn-value",
			"api-key": "stored-secret",
			"auth":    map[string]any{"profile": "default", "token": "nested-secret"},
			"empty":   "",
		}},
	}}
	masked := cfg.MaskedForDisplay()
	assert.Equal(t, RedactedValue, masked.Plugins["shown"].Config["region"])
	assert.Equal(t, "us-east-1", cfg.Plugins["shown"].Config["region"])

	unknown, ok := LookupSetting("plugins.shown.dsn")
	require.True(t, ok)
	assert.False(t, unknown.Secret)

	changed := NotePluginCatalog("shown", []PluginSettingNote{
		{Key: "region", Secret: false},
		{Key: "dsn", Secret: true},
		{Key: "api-key", Secret: false},
		{Key: "auth", Secret: false},
		{Key: "empty", Secret: false},
	})
	assert.True(t, changed)
	assert.False(t, NotePluginCatalog("shown", []PluginSettingNote{
		{Key: "region", Secret: false},
		{Key: "dsn", Secret: true},
		{Key: "api-key", Secret: false},
		{Key: "auth", Secret: false},
		{Key: "empty", Secret: false},
	}))

	masked = cfg.MaskedForDisplay()
	assert.Equal(t, "us-east-1", masked.Plugins["shown"].Config["region"])
	assert.Equal(t, RedactedValue, masked.Plugins["shown"].Config["dsn"])
	assert.Equal(t, RedactedValue, masked.Plugins["shown"].Config["api-key"])
	assert.Empty(t, masked.Plugins["shown"].Config["empty"])
	auth, ok := masked.Plugins["shown"].Config["auth"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "default", auth["profile"])
	assert.Equal(t, RedactedValue, auth["token"])
	original, ok := cfg.Plugins["shown"].Config["auth"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "nested-secret", original["token"])

	noted, ok := LookupSetting("plugins.shown.dsn")
	require.True(t, ok)
	assert.True(t, noted.Secret)
	region, ok := LookupSetting("plugins.shown.region")
	require.True(t, ok)
	assert.False(t, region.Secret)

	require.NoError(t, PersistPluginSecretKeys())
	ResetPluginSecretsForTest()
	masked = cfg.MaskedForDisplay()
	assert.Equal(t, "us-east-1", masked.Plugins["shown"].Config["region"])
	assert.Equal(t, RedactedValue, masked.Plugins["shown"].Config["dsn"])

	legacy := []byte("[\"plugins.shown.region\"]\n")
	require.NoError(t, os.WriteFile(filepath.Join(home, pluginSecretFileName), legacy, 0o600))
	ResetPluginSecretsForTest()
	masked = cfg.MaskedForDisplay()
	assert.Equal(t, RedactedValue, masked.Plugins["shown"].Config["region"])

	assert.True(t, NotePluginCatalog("shown", nil))
	masked = cfg.MaskedForDisplay()
	assert.Equal(t, RedactedValue, masked.Plugins["shown"].Config["region"])
	require.NoError(t, PersistPluginSecretKeys())
	_, err := os.Stat(filepath.Join(home, pluginSecretFileName))
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestPatchPreviewHidesUnrecordedPluginValue(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	ResetPluginSecretsForTest()
	t.Cleanup(ResetPluginSecretsForTest)

	path := filepath.Join(t.TempDir(), "config.hujson")
	require.NoError(t, os.WriteFile(path, []byte(`{"plugins":{"shown":{"dsn":"dsn-value"}}}`), 0o600))
	result, err := PatchFile(path, TierGlobal, "", []Change{{
		Key: "plugins.shown.dsn", Value: strPtr("next-value"),
	}}, true)
	require.NoError(t, err)
	require.Len(t, result.Diff, 1)
	assert.Equal(t, "set", result.Diff[0].Before)
	assert.Equal(t, "replaced", result.Diff[0].After)
	assert.NotContains(t, result.Diff[0].Before, "dsn-value")
	assert.NotContains(t, result.Diff[0].After, "next-value")
}

func TestPatchUnrecordedPluginWriteStaysOnCredentialRule(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	ResetPluginSecretsForTest()
	t.Cleanup(ResetPluginSecretsForTest)

	path := filepath.Join(t.TempDir(), "config.hujson")
	require.NoError(t, os.WriteFile(path, []byte(`{"plugins":{"shown":{"region":"us-east-1"}}}`), 0o600))
	version, err := FileVersion(path)
	require.NoError(t, err)

	empty := ""
	result, err := PatchFile(path, TierGlobal, version, []Change{{
		Key: "plugins.shown.region", Value: &empty,
	}}, false)
	require.NoError(t, err)
	require.Len(t, result.Diff, 1)
	assert.Equal(t, "set", result.Diff[0].Before)
	assert.NotContains(t, result.Diff[0].Before, "us-east-1")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "us-east-1")

	version, err = FileVersion(path)
	require.NoError(t, err)
	placeholder := RedactedValue
	result, err = PatchFile(path, TierGlobal, version, []Change{{
		Key: "plugins.shown.region", Value: &placeholder,
	}}, false)
	require.NoError(t, err)
	require.Len(t, result.Diff, 1)
	assert.Equal(t, "replaced", result.Diff[0].After)
	assert.NotContains(t, result.Diff[0].After, placeholder)
	data, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), placeholder)
}

func TestPatchUnrecordedBoolErrorOmitsSubmittedValue(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	ResetPluginSecretsForTest()
	t.Cleanup(ResetPluginSecretsForTest)

	path := filepath.Join(t.TempDir(), "config.hujson")
	require.NoError(t, os.WriteFile(path, []byte(`{"plugins":{"shown":{"enabled":true}}}`), 0o600))
	version, err := FileVersion(path)
	require.NoError(t, err)

	submitted := "super-secret-token"
	_, err = PatchFile(path, TierGlobal, version, []Change{{
		Key: "plugins.shown.enabled", Value: &submitted,
	}}, false)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), submitted)
	assert.Contains(t, err.Error(), "invalid value")
}

func TestPatchRecordedBoolErrorKeepsSubmittedValue(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	ResetPluginSecretsForTest()
	t.Cleanup(ResetPluginSecretsForTest)
	NotePluginCatalog("shown", []PluginSettingNote{{Key: "enabled", Secret: false}})

	path := filepath.Join(t.TempDir(), "config.hujson")
	require.NoError(t, os.WriteFile(path, []byte(`{"plugins":{"shown":{"enabled":true}}}`), 0o600))
	version, err := FileVersion(path)
	require.NoError(t, err)

	submitted := "not-a-bool"
	_, err = PatchFile(path, TierGlobal, version, []Change{{
		Key: "plugins.shown.enabled", Value: &submitted,
	}}, false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), submitted)
}

func TestPersistKeepsConcurrentPluginCatalogs(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	ResetPluginSecretsForTest()
	t.Cleanup(ResetPluginSecretsForTest)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if NotePluginCatalog("one", []PluginSettingNote{{Key: "region", Secret: false}}) {
			assert.NoError(t, PersistPluginSecretKeys())
		}
	}()
	go func() {
		defer wg.Done()
		if NotePluginCatalog("two", []PluginSettingNote{{Key: "dsn", Secret: true}}) {
			assert.NoError(t, PersistPluginSecretKeys())
		}
	}()
	wg.Wait()

	ResetPluginSecretsForTest()
	cfg := &Config{Plugins: map[string]PluginConfig{
		"one": {Config: map[string]any{"region": "us-east-1"}},
		"two": {Config: map[string]any{"dsn": "dsn-value"}},
	}}
	masked := cfg.MaskedForDisplay()
	assert.Equal(t, "us-east-1", masked.Plugins["one"].Config["region"])
	assert.Equal(t, RedactedValue, masked.Plugins["two"].Config["dsn"])
}
