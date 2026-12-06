package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildPageSourcesAndUnresolvedProject(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	ResetPluginSecretsForTest()
	t.Cleanup(ResetPluginSecretsForTest)

	global := filepath.Join(t.TempDir(), "config.hujson")
	require.NoError(t, os.WriteFile(global, []byte(`{
	  "output": {"precision": 2, "default_format": "table"},
	  "plugins": {"aws": {
	    "region": "us-east-1",
	    "secret_key": "stored-secret",
	    "auth": {"profile": "default", "token": "nested-secret"}
	  }},
	  "cost": {"budgets": {"global": {
	    "amount": 10, "currency": "USD",
	    "alerts": [{"threshold": 80, "type": "actual", "notifications": [
	      {"type": "webhook", "url": "https://hooks.example/stored-url", "headers": {"Authorization": "Bearer stored-header"}}
	    ]}]
	  }}}
	}`), 0o600))
	projectDir := filepath.Join(t.TempDir(), ".finfocus")
	require.NoError(t, os.MkdirAll(projectDir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(projectDir, "config.hujson"), []byte(`{
	  // project comment
	  "output": {"precision": 4}
	}`), 0o600))

	page, err := buildPage(global, projectDir, []string{
		"FINFOCUS_LOG_LEVEL=debug",
		"FINFOCUS_OUTPUT_PRECISION=nope",
		"FINFOCUS_PLUGIN_AWS_ACCESS_KEY=env-secret",
		"FINFOCUS_PLUGIN_DIR=/plugins",
		"FINFOCUS_STRICT_COMPATIBILITY=true",
	})
	require.NoError(t, err)
	assert.True(t, page.ProjectAvailable)
	assert.Empty(t, page.ProjectUnavailableReason)
	assert.NotEqual(t, AbsentVersion, page.Versions[TierGlobal])
	assert.NotEqual(t, AbsentVersion, page.Versions[TierProject])

	precision := findSetting(t, page, "output.precision")
	assert.Equal(t, SourceProject, precision.Effective.Source)
	assert.Equal(t, 4, precision.Effective.Value)
	assert.Equal(t, 2, precision.Tiers[SourceGlobal].Value)
	assert.False(t, precision.Tiers[SourceEnv].Set)

	level := findSetting(t, page, "logging.level")
	assert.Equal(t, SourceEnv, level.Effective.Source)
	assert.Equal(t, "debug", level.Effective.Value)

	strict := findSetting(t, page, "plugin_host.strict_compatibility")
	assert.Equal(t, SourceEnv, strict.Effective.Source)
	assert.Equal(t, true, strict.Effective.Value)

	secret := findSetting(t, page, "plugins.aws.secret_key")
	assert.True(t, secret.Secret)
	assert.True(t, secret.Tiers[SourceGlobal].Set)
	assert.False(t, secret.Tiers[SourceGlobal].show)
	access := findSetting(t, page, "plugins.aws.access_key")
	assert.True(t, access.Secret)
	assert.Equal(t, SourceEnv, access.Effective.Source)
	assert.False(t, access.Effective.show)

	encoded, err := json.Marshal(page)
	require.NoError(t, err)
	body := string(encoded)
	assert.NotContains(t, body, "stored-secret")
	assert.NotContains(t, body, "nested-secret")
	assert.NotContains(t, body, "env-secret")
	assert.NotContains(t, body, "stored-url")
	assert.NotContains(t, body, "stored-header")
	assert.NotContains(t, body, RedactedValue)
	assert.Contains(t, body, "plugins.aws.region")
	assert.NotContains(t, body, "us-east-1")
	region := findSetting(t, page, "plugins.aws.region")
	assert.True(t, region.Secret)
	assert.False(t, region.Effective.show)
	assert.False(t, region.Tiers[SourceGlobal].show)
	auth := findSetting(t, page, "plugins.aws.auth")
	assert.True(t, auth.Secret)
	assert.False(t, auth.Tiers[SourceGlobal].show)
	shown, ok := auth.Tiers[SourceGlobal].Value.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "default", shown["profile"])
	assert.NotContains(t, shown, "token")

	var secretRow bool
	for _, row := range page.ReadOnly {
		if row.Key == "cost.budgets.global.alerts[0].notifications[0].url" {
			secretRow = true
			assert.True(t, row.Secret)
			assert.True(t, row.Set)
			assert.Equal(t, SourceGlobal, row.Source)
			assert.False(t, row.show)
		}
	}
	assert.True(t, secretRow, "notification url is listed without its value")

	missing, err := buildPage(global, "", nil)
	require.NoError(t, err)
	assert.False(t, missing.ProjectAvailable)
	assert.Equal(t, projectUnavailableReason, missing.ProjectUnavailableReason)
	assert.Equal(t, AbsentVersion, missing.Versions[TierProject])
	assert.Equal(t, SourceGlobal, findSetting(t, missing, "output.precision").Effective.Source)
}

func TestBuildPageProjectSectionShadowsGlobal(t *testing.T) {
	t.Parallel()
	global := filepath.Join(t.TempDir(), "config.hujson")
	require.NoError(t, os.WriteFile(global, []byte(`{"output":{"precision":9,"default_format":"json"}}`), 0o600))
	projectDir := filepath.Join(t.TempDir(), ".finfocus")
	require.NoError(t, os.MkdirAll(projectDir, 0o700))
	projectFile := []byte(`{"output":{"default_format":"ndjson"}}`)
	require.NoError(t, os.WriteFile(filepath.Join(projectDir, "config.hujson"), projectFile, 0o600))

	page, err := buildPage(global, projectDir, nil)
	require.NoError(t, err)
	precision := findSetting(t, page, "output.precision")
	assert.Equal(t, SourceDefault, precision.Effective.Source)
	assert.Equal(t, defaultPrecision, precision.Effective.Value)
	assert.Equal(t, 9, precision.Tiers[SourceGlobal].Value)
	assert.False(t, precision.Tiers[SourceProject].Set)
	format := findSetting(t, page, "output.default_format")
	assert.Equal(t, SourceProject, format.Effective.Source)
	assert.Equal(t, "ndjson", format.Effective.Value)
}

func TestMaskedForDisplayHidesPluginCredentials(t *testing.T) {
	t.Parallel()
	cfg := &Config{Plugins: map[string]PluginConfig{
		"unlisted": {Config: map[string]any{
			"region":     "us-east-1",
			"secret_key": "stored-secret",
			"token":      "",
			"auth":       map[string]any{"profile": "default", "token": "nested-secret"},
		}},
	}}
	masked := cfg.MaskedForDisplay()
	assert.Equal(t, RedactedValue, masked.Plugins["unlisted"].Config["region"])
	assert.Equal(t, RedactedValue, masked.Plugins["unlisted"].Config["secret_key"])
	assert.Empty(t, masked.Plugins["unlisted"].Config["token"])
	assert.Equal(t, RedactedValue, masked.Plugins["unlisted"].Config["auth"])
	assert.Equal(t, "stored-secret", cfg.Plugins["unlisted"].Config["secret_key"])
	original, ok := cfg.Plugins["unlisted"].Config["auth"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "nested-secret", original["token"])
}

func TestMaskedForDisplayHidesHyphenatedPluginCredential(t *testing.T) {
	t.Parallel()
	cfg := &Config{Plugins: map[string]PluginConfig{
		"hyphenated": {Config: map[string]any{
			"api-key": "stored-secret",
			"region":  "us-east-1",
		}},
	}}
	masked := cfg.MaskedForDisplay()
	assert.Equal(t, RedactedValue, masked.Plugins["hyphenated"].Config["api-key"])
	assert.Equal(t, RedactedValue, masked.Plugins["hyphenated"].Config["region"])
	assert.Equal(t, "stored-secret", cfg.Plugins["hyphenated"].Config["api-key"],
		"MaskedForDisplay must not mutate the original config")
}

func findSetting(t *testing.T, page Page, key string) SettingView {
	t.Helper()
	var found SettingView
	var ok bool
	for _, setting := range page.Settings {
		if setting.Key == key {
			found = setting
			ok = true
		}
	}
	require.Truef(t, ok, "setting %s not found", key)
	return found
}

func TestBuildPageEmptyUnrecordedPluginValueStaysPresent(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	ResetPluginSecretsForTest()
	t.Cleanup(ResetPluginSecretsForTest)

	global := filepath.Join(t.TempDir(), "config.hujson")
	require.NoError(t, os.WriteFile(global, []byte(`{"plugins":{"aws":{"region":"","secret_key":""}}}`), 0o600))
	page, err := buildPage(global, "", nil)
	require.NoError(t, err)

	region := findSetting(t, page, "plugins.aws.region")
	assert.True(t, region.Secret)
	assert.True(t, region.Tiers[SourceGlobal].Set)
	assert.False(t, region.Tiers[SourceGlobal].show)
	assert.Equal(t, SourceGlobal, region.Effective.Source)
	assert.False(t, region.Effective.show)
	looked, ok := LookupSetting("plugins.aws.region")
	require.True(t, ok)
	assert.False(t, looked.Secret)
	encoded, err := json.Marshal(region.Tiers[SourceGlobal])
	require.NoError(t, err)
	assert.JSONEq(t, `{"set":true}`, string(encoded))

	secret := findSetting(t, page, "plugins.aws.secret_key")
	assert.True(t, secret.Secret)
	assert.False(t, secret.Tiers[SourceGlobal].Set)
}

func TestBuildPageMasksNotedPluginSecret(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	ResetPluginSecretsForTest()
	t.Cleanup(ResetPluginSecretsForTest)
	NotePluginCatalog("recorder", []PluginSettingNote{
		{Key: "license", Secret: true},
		{Key: "region", Secret: false},
	})

	global := filepath.Join(t.TempDir(), "config.hujson")
	require.NoError(t, os.WriteFile(global, []byte(`{
	  "plugins": {"recorder": {"license": "sekrit", "region": "us-east-1", "dsn": "dsn-value"}}
	}`), 0o600))
	page, err := buildPage(global, "", nil)
	require.NoError(t, err)

	license := findSetting(t, page, "plugins.recorder.license")
	assert.True(t, license.Secret)
	assert.False(t, license.Effective.show)
	region := findSetting(t, page, "plugins.recorder.region")
	assert.False(t, region.Secret)
	assert.True(t, region.Effective.show)
	dsn := findSetting(t, page, "plugins.recorder.dsn")
	assert.True(t, dsn.Secret)
	assert.False(t, dsn.Effective.show)
	looked, ok := LookupSetting("plugins.recorder.dsn")
	require.True(t, ok)
	assert.False(t, looked.Secret)
	encoded, err := json.Marshal(page)
	require.NoError(t, err)
	body := string(encoded)
	assert.NotContains(t, body, "sekrit")
	assert.NotContains(t, body, "dsn-value")
	assert.Contains(t, body, "us-east-1")
}

func TestBuildPageResolvesZeroScoringTimeout(t *testing.T) {
	t.Parallel()
	global := filepath.Join(t.TempDir(), "config.hujson")
	require.NoError(t, os.WriteFile(global, []byte(`{"scoring":{"timeout_seconds":0}}`), 0o600))

	page, err := buildPage(global, "", nil)
	require.NoError(t, err)
	timeout := findSetting(t, page, "scoring.timeout_seconds")
	assert.Equal(t, DefaultScoringTimeoutSeconds, timeout.Effective.Value)
	assert.Equal(t, SourceGlobal, timeout.Effective.Source)
	assert.Equal(t, 0, timeout.Tiers[SourceGlobal].Value)
	assert.True(t, timeout.Tiers[SourceGlobal].Set)
}

func TestProjectShadowsKey(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	require.NoError(t, os.WriteFile(ProjectConfigPath(project), []byte(`{
	  "cost": {"history": {"pulumi_cloud": {"enabled": "auto"}}},
	  "plugins": {"aws": {"region": "us-west-2"}}
	}`), 0o600))
	empty := t.TempDir()

	tests := []struct {
		name    string
		dir     string
		key     string
		wantHit bool
	}{
		{"key in a section the project defines", project, "cost.budgets.global.amount", true},
		{"flat budget key resolves to the cost section", project, "cost.budgets.amount", true},
		{"plugin key", project, "plugins.aws.profile", true},
		{"section the project does not define", project, "output.precision", false},
		{"project with no config file", empty, "cost.budgets.global.amount", false},
		{"no project", "", "cost.budgets.global.amount", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path, got := ProjectShadowsKey(filepath.Join(t.TempDir(), "config.hujson"), tt.dir, tt.key)
			assert.Equal(t, tt.wantHit, got)
			if tt.wantHit {
				assert.Equal(t, ProjectConfigPath(tt.dir), path)
			}
		})
	}
}

func TestProjectShadowsKeyReadsAFlowStyleYAMLOverlay(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	path := filepath.Join(project, "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte("{cost: {budgets: {global: {amount: 5}}}}\n"), 0o600))
	got, shadowed := ProjectShadowsKey(
		filepath.Join(t.TempDir(), "config.hujson"),
		project,
		"cost.budgets.global.amount",
	)
	assert.True(t, shadowed, "the loader applies this overlay through its YAML fallback")
	assert.Equal(t, path, got)
}

func TestProjectShadowsKeyIgnoresOverlaysThatDoNotApply(t *testing.T) {
	t.Parallel()

	t.Run("overlay with an incorrectly typed section is not merged", func(t *testing.T) {
		t.Parallel()
		project := t.TempDir()
		require.NoError(t, os.WriteFile(ProjectConfigPath(project),
			[]byte(`{"cost": {}, "output": {"precision": "oops"}}`), 0o600))
		_, shadowed := ProjectShadowsKey(
			filepath.Join(t.TempDir(), "config.hujson"),
			project,
			"cost.budgets.global.amount",
		)
		assert.False(t, shadowed, "NewWithProjectDir rejects the whole overlay and uses the global config")
	})

	t.Run("global and project are the same file", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := ProjectConfigPath(dir)
		require.NoError(t, os.WriteFile(path, []byte(`{"cost": {"budgets": {"global": {"amount": 200}}}}`), 0o600))
		_, shadowed := ProjectShadowsKey(path, dir, "cost.budgets.global.amount")
		assert.False(t, shadowed, "the project reads the file config set just wrote")
	})

	t.Run("global and project are the same legacy file", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		legacy := filepath.Join(dir, "config.yaml")
		require.NoError(t, os.WriteFile(legacy, []byte("cost:\n  budgets:\n    global:\n      amount: 200\n"), 0o600))
		_, shadowed := ProjectShadowsKey(filepath.Join(dir, "config.hujson"), dir, "cost.budgets.global.amount")
		assert.False(t, shadowed,
			"config set writes config.hujson only when the value changes; until then the legacy file is both tiers")
	})

	t.Run("a symlink to the project file is the same file", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := ProjectConfigPath(dir)
		require.NoError(t, os.WriteFile(path, []byte(`{"cost": {"budgets": {"global": {"amount": 200}}}}`), 0o600))
		link := filepath.Join(t.TempDir(), "link.hujson")
		if err := os.Symlink(path, link); err != nil {
			t.Skipf("symlinks are unavailable: %v", err)
		}
		_, shadowed := ProjectShadowsKey(link, dir, "cost.budgets.global.amount")
		assert.False(t, shadowed)
	})
}

func TestBuildPageHyphenatedPluginEnv(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_PLUGIN_DIR", "")
	t.Cleanup(SetCatalogPluginNamesForTest([]string{"aws-ce"}))
	ResetPluginSecretsForTest()
	t.Cleanup(ResetPluginSecretsForTest)
	NotePluginCatalog("aws-ce", []PluginSettingNote{{Key: "region", Secret: false}})
	global := filepath.Join(t.TempDir(), "config.hujson")
	require.NoError(t, os.WriteFile(global, []byte(`{"plugins": {"aws-ce": {"region": "us-east-1"}}}`), 0o600))

	page, err := buildPage(global, "", []string{"FINFOCUS_PLUGIN_AWS_CE_REGION=us-west-2"})
	require.NoError(t, err)

	region := findSetting(t, page, "plugins.aws-ce.region")
	assert.Equal(t, SourceEnv, region.Effective.Source)
	assert.Equal(t, "us-west-2", region.Effective.Value)
	assert.True(t, region.Tiers[SourceEnv].Set)
	assert.Equal(t, "us-east-1", region.Tiers[SourceGlobal].Value)
	for _, setting := range page.Settings {
		assert.NotEqual(t, "plugins.aws.ce_region", setting.Key)
	}
}

func TestBuildPageInstalledPluginEnv(t *testing.T) {
	home := t.TempDir()
	t.Setenv("FINFOCUS_HOME", home)
	t.Setenv("FINFOCUS_PLUGIN_DIR", "")
	t.Cleanup(SetCatalogPluginNamesForTest(nil))
	require.NoError(t, os.MkdirAll(filepath.Join(home, "plugins", "aws-public", "v1.0.0"), 0o700))

	page, err := buildPage("", "", []string{"FINFOCUS_PLUGIN_AWS_PUBLIC_REGION=eu-west-1"})
	require.NoError(t, err)

	region := findSetting(t, page, "plugins.aws-public.region")
	assert.Equal(t, SourceEnv, region.Effective.Source)
	for _, setting := range page.Settings {
		assert.NotEqual(t, "plugins.aws.public_region", setting.Key)
	}
}
