package config_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
)

// loadWithProject writes the global and project config files into fresh
// directories and loads them the way a command run inside the project does.
func loadWithProject(t *testing.T, global, project string) *config.Config {
	t.Helper()
	home := t.TempDir()
	t.Setenv("FINFOCUS_HOME", home)
	t.Setenv("PULUMI_HOME", "")
	t.Setenv("FINFOCUS_PLUGIN_DIR", "")
	t.Cleanup(config.SetCatalogPluginNamesForTest(nil))
	if global != "" {
		require.NoError(t, os.WriteFile(filepath.Join(home, "config.hujson"), []byte(global), 0o600))
	}
	projectDir := filepath.Join(t.TempDir(), ".finfocus")
	require.NoError(t, os.MkdirAll(projectDir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(projectDir, "config.hujson"), []byte(project), 0o600))
	return config.NewWithProjectDir(context.Background(), projectDir)
}

// TestNewWithProjectDir_EnvBeatsProject checks every environment override
// against a project file that sets the same section: the environment wins
// over both file tiers.
func TestNewWithProjectDir_EnvBeatsProject(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		project string
		key     string
		want    any
	}{
		{"output format", map[string]string{"FINFOCUS_OUTPUT_FORMAT": "table"},
			`{"output": {"default_format": "json", "precision": 4}}`, "output.default_format", "table"},
		{"output precision", map[string]string{"FINFOCUS_OUTPUT_PRECISION": "7"},
			`{"output": {"default_format": "json", "precision": 4}}`, "output.precision", 7},
		{"log level", map[string]string{"FINFOCUS_LOG_LEVEL": "error"},
			`{"logging": {"level": "warn"}}`, "logging.level", "error"},
		{"log file", map[string]string{"FINFOCUS_LOG_FILE": "/tmp/env.log"},
			`{"logging": {"file": "/tmp/file.log"}}`, "logging.file", "/tmp/env.log"},
		{"plugin setting", map[string]string{"FINFOCUS_PLUGIN_CUSTOM_BILLING_REGION": "env"},
			`{"plugins": {"custom-billing": {"region": "file"}}}`, "plugins.custom-billing.region", "env"},
		{"legacy output format", map[string]string{"FINFOCUS_COMPAT": "1", "PULUMICOST_OUTPUT_FORMAT": "ndjson"},
			`{"output": {"default_format": "json"}}`, "output.default_format", "ndjson"},
		{"legacy plugin setting",
			map[string]string{"FINFOCUS_COMPAT": "1", "PULUMICOST_PLUGIN_CUSTOM_BILLING_REGION": "legacy"},
			`{"plugins": {"custom-billing": {"region": "file"}}}`, "plugins.custom-billing.region", "legacy"},
		{"update check", map[string]string{"FINFOCUS_UPDATE_CHECK": "true"},
			`{"updates": {"check": false}}`, "updates.check", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for name, value := range tt.env {
				t.Setenv(name, value)
			}
			cfg := loadWithProject(t, "", tt.project)

			value, err := cfg.Get(tt.key)
			require.NoError(t, err)
			assert.Equal(t, tt.want, value)
		})
	}
}

// TestNewWithProjectDir_EnvBeatsProjectSections covers the overrides that
// Config.Get cannot address: the cost and analyzer sections.
//
//nolint:paralleltest // loadWithProject sets FINFOCUS_HOME
func TestNewWithProjectDir_ProjectUpdatesCheck(t *testing.T) {
	cfg := loadWithProject(t,
		`{"updates": {"check": true}}`,
		`{"updates": {"check": false}}`,
	)

	assert.False(t, cfg.Updates.Check)
	got, err := cfg.Get("updates.check")
	require.NoError(t, err)
	assert.Equal(t, false, got)
}

func TestNewWithProjectDir_EnvBeatsProjectSections(t *testing.T) {
	const project = `{
  "logging": {"format": "json"},
  "cost": {
    "cache": {"enabled": true, "ttl_seconds": 111, "directory": "/tmp/filecache", "max_size_mb": 11,
              "lru_enabled": false, "lru_max_items": 1},
    "budgets": {"global": {"amount": 10, "currency": "USD", "exit_on_threshold": false, "exit_code": 5}}
  },
  "analyzer": {"max_monthly_cost": 100, "enforcement": "advisory"}
}`
	tests := []struct {
		name  string
		env   map[string]string
		check func(t *testing.T, cfg *config.Config)
	}{
		{"log format", map[string]string{"FINFOCUS_LOG_FORMAT": "text"}, func(t *testing.T, cfg *config.Config) {
			assert.Equal(t, "text", cfg.Logging.Format)
		}},
		{"cache enabled", map[string]string{"FINFOCUS_CACHE_ENABLED": "false"}, func(t *testing.T, cfg *config.Config) {
			assert.False(t, cfg.Cost.Cache.Enabled)
		}},
		{"cache ttl", map[string]string{config.CacheEnvTTLSeconds: "222"}, func(t *testing.T, cfg *config.Config) {
			assert.Equal(t, 222, cfg.Cost.Cache.TTLSeconds)
		}},
		{"legacy cache ttl", map[string]string{config.CacheEnvTTLSecondsLegacy: "333"},
			func(t *testing.T, cfg *config.Config) {
				assert.Equal(t, 333, cfg.Cost.Cache.TTLSeconds)
			}},
		{"cache directory", map[string]string{"FINFOCUS_CACHE_DIR": "/tmp/envcache"},
			func(t *testing.T, cfg *config.Config) {
				assert.Equal(t, "/tmp/envcache", cfg.Cost.Cache.Directory)
			}},
		{
			"cache max size",
			map[string]string{"FINFOCUS_CACHE_MAX_SIZE_MB": "22"},
			func(t *testing.T, cfg *config.Config) {
				assert.Equal(t, 22, cfg.Cost.Cache.MaxSizeMB)
			},
		},
		{"cache lru", map[string]string{config.CacheEnvLRUEnabled: "true", config.CacheEnvLRUMaxItems: "2"},
			func(t *testing.T, cfg *config.Config) {
				assert.True(t, cfg.Cost.Cache.LRUEnabled)
				assert.Equal(t, 2, cfg.Cost.Cache.LRUMaxItems)
			}},
		{
			"budget exit",
			map[string]string{"FINFOCUS_BUDGET_EXIT_ON_THRESHOLD": "true", "FINFOCUS_BUDGET_EXIT_CODE": "9"},
			func(t *testing.T, cfg *config.Config) {
				require.NotNil(t, cfg.Cost.Budgets)
				require.NotNil(t, cfg.Cost.Budgets.Global)
				require.NotNil(t, cfg.Cost.Budgets.Global.ExitOnThreshold)
				assert.True(t, *cfg.Cost.Budgets.Global.ExitOnThreshold)
				require.NotNil(t, cfg.Cost.Budgets.Global.ExitCode)
				assert.Equal(t, 9, *cfg.Cost.Budgets.Global.ExitCode)
				assert.InDelta(t, 10.0, cfg.Cost.Budgets.Global.Amount, 0)
			},
		},
		{
			"analyzer threshold",
			map[string]string{"FINFOCUS_MAX_MONTHLY_COST": "200", "FINFOCUS_ENFORCEMENT": "mandatory"},
			func(t *testing.T, cfg *config.Config) {
				assert.InDelta(t, 200.0, cfg.Analyzer.MaxMonthlyCost, 0)
				assert.Equal(t, "mandatory", cfg.Analyzer.Enforcement)
			},
		},
		{"negative analyzer threshold is normalized", map[string]string{"FINFOCUS_MAX_MONTHLY_COST": "-5"},
			func(t *testing.T, cfg *config.Config) {
				assert.Zero(t, cfg.Analyzer.MaxMonthlyCost)
			}},
		{"no environment keeps the project values", nil, func(t *testing.T, cfg *config.Config) {
			assert.Equal(t, 111, cfg.Cost.Cache.TTLSeconds)
			assert.InDelta(t, 100.0, cfg.Analyzer.MaxMonthlyCost, 0)
			assert.Equal(t, "json", cfg.Logging.Format)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for name, value := range tt.env {
				t.Setenv(name, value)
			}
			tt.check(t, loadWithProject(t, "", project))
		})
	}
}

// TestNewWithProjectDir_ProjectNamedPluginEnv files a variable under a plugin
// that only the project file names, next to the project's own keys.
func TestNewWithProjectDir_ProjectNamedPluginEnv(t *testing.T) {
	t.Setenv("FINFOCUS_PLUGIN_CUSTOM_BILLING_REGION", "env")

	cfg := loadWithProject(t, "", `{"plugins": {"custom-billing": {"zone": "file"}}}`)

	assert.Equal(t, map[string]any{"zone": "file", "region": "env"}, cfg.Plugins["custom-billing"].Config)
	assert.NotContains(t, cfg.Plugins, "custom")
}

// TestNewWithProjectDir_GlobalNamedPluginEnv resolves a plugin the global file
// names even when the project's plugins section replaces it, as the dashboard
// Config page does.
func TestNewWithProjectDir_GlobalNamedPluginEnv(t *testing.T) {
	t.Setenv("FINFOCUS_PLUGIN_CUSTOM_BILLING_REGION", "env")

	cfg := loadWithProject(t,
		`{"plugins": {"custom-billing": {"zone": "global"}}}`,
		`{"plugins": {"other": {"key": "project"}}}`)

	assert.Equal(t, map[string]any{"region": "env"}, cfg.Plugins["custom-billing"].Config)
	assert.Equal(t, map[string]any{"key": "project"}, cfg.Plugins["other"].Config)
	assert.NotContains(t, cfg.Plugins, "custom")
}

// TestNewWithProjectDir_EnvNotWrittenToProject keeps environment values out
// of the project file when a setting is written through PatchFile.
func TestNewWithProjectDir_EnvNotWrittenToProject(t *testing.T) {
	t.Setenv("FINFOCUS_OUTPUT_FORMAT", "table")
	t.Setenv("FINFOCUS_PLUGIN_CUSTOM_BILLING_REGION", "env")
	home := t.TempDir()
	t.Setenv("FINFOCUS_HOME", home)
	t.Setenv("PULUMI_HOME", "")
	t.Setenv("FINFOCUS_PLUGIN_DIR", "")
	t.Cleanup(config.SetCatalogPluginNamesForTest(nil))
	projectDir := filepath.Join(t.TempDir(), ".finfocus")
	require.NoError(t, os.MkdirAll(projectDir, 0o700))
	path := filepath.Join(projectDir, "config.hujson")
	require.NoError(t, os.WriteFile(path,
		[]byte(`{"output": {"default_format": "json"}, "plugins": {"custom-billing": {"region": "file"}}}`), 0o600))

	cfg := config.NewWithProjectDir(context.Background(), projectDir)
	require.Equal(t, "table", cfg.Output.DefaultFormat)
	precision := "3"
	_, err := config.PatchFile(path, config.TierProject, "",
		[]config.Change{{Key: "output.precision", Value: &precision}}, false)
	require.NoError(t, err)

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"json"`)
	assert.Contains(t, string(data), `"file"`)
	assert.NotContains(t, string(data), "table")
	assert.NotContains(t, string(data), `"env"`)
}

// TestNewWithProjectDir_MatchesConfigPage checks that the loader and the
// dashboard Config page report the same effective value when the environment
// and the project file disagree.
func TestNewWithProjectDir_MatchesConfigPage(t *testing.T) {
	t.Setenv("FINFOCUS_OUTPUT_FORMAT", "table")
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	t.Setenv("FINFOCUS_PLUGIN_CUSTOM_BILLING_REGION", "env")
	home := t.TempDir()
	t.Setenv("FINFOCUS_HOME", home)
	t.Setenv("PULUMI_HOME", "")
	t.Setenv("FINFOCUS_PLUGIN_DIR", "")
	t.Cleanup(config.SetCatalogPluginNamesForTest(nil))
	config.ResetPluginSecretsForTest()
	t.Cleanup(config.ResetPluginSecretsForTest)
	config.NotePluginCatalog("custom-billing", []config.PluginSettingNote{
		{Key: "region", Secret: false},
	})
	globalPath := filepath.Join(home, "config.hujson")
	require.NoError(t, os.WriteFile(globalPath, []byte(`{"output": {"precision": 3}}`), 0o600))
	projectDir := filepath.Join(t.TempDir(), ".finfocus")
	require.NoError(t, os.MkdirAll(projectDir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(projectDir, "config.hujson"), []byte(`{
  "output": {"default_format": "json", "precision": 4},
  "logging": {"level": "warn"},
  "plugins": {"custom-billing": {"region": "file"}}
}`), 0o600))

	cfg := config.NewWithProjectDir(context.Background(), projectDir)
	page, err := config.BuildPage(globalPath, projectDir)
	require.NoError(t, err)

	want := map[string]string{
		"output.default_format":         config.SourceEnv,
		"output.precision":              config.SourceProject,
		"logging.level":                 config.SourceEnv,
		"plugins.custom-billing.region": config.SourceEnv,
	}
	seen := map[string]bool{}
	for _, setting := range page.Settings {
		source, ok := want[setting.Key]
		if !ok {
			continue
		}
		seen[setting.Key] = true
		loaded, getErr := cfg.Get(setting.Key)
		require.NoError(t, getErr)
		assert.Equal(t, source, setting.Effective.Source, setting.Key)
		assert.EqualValues(t, loaded, setting.Effective.Value, setting.Key)
	}
	assert.Len(t, seen, len(want))
}

// TestNewWithProjectDir_SurvivingKeySpelling files a variable under the key
// spelling of the file that wins the plugins section when the replaced file
// spells the same key differently, and the Config page agrees.
func TestNewWithProjectDir_SurvivingKeySpelling(t *testing.T) {
	t.Setenv("FINFOCUS_PLUGIN_CUSTOM_BILLING_LOG_LEVEL", "env")
	t.Setenv("FINFOCUS_PLUGIN_CUSTOM_BILLING_ZONE_ID", "env-zone")
	home := t.TempDir()
	t.Setenv("FINFOCUS_HOME", home)
	t.Setenv("PULUMI_HOME", "")
	t.Setenv("FINFOCUS_PLUGIN_DIR", "")
	t.Cleanup(config.SetCatalogPluginNamesForTest(nil))
	globalPath := filepath.Join(home, "config.hujson")
	require.NoError(t, os.WriteFile(globalPath,
		[]byte(`{"plugins": {"custom-billing": {"log_level": "global", "zone-id": "global"}}}`), 0o600))
	projectDir := filepath.Join(t.TempDir(), ".finfocus")
	require.NoError(t, os.MkdirAll(projectDir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(projectDir, "config.hujson"),
		[]byte(`{"plugins": {"custom-billing": {"log-level": "project"}}}`), 0o600))

	cfg := config.NewWithProjectDir(context.Background(), projectDir)

	assert.Equal(t, map[string]any{"log-level": "env", "zone-id": "env-zone"},
		cfg.Plugins["custom-billing"].Config)

	page, err := config.BuildPage(globalPath, projectDir)
	require.NoError(t, err)
	sources := map[string]string{}
	for _, setting := range page.Settings {
		sources[setting.Key] = setting.Effective.Source
	}
	assert.Equal(t, config.SourceEnv, sources["plugins.custom-billing.log-level"])
	assert.Equal(t, config.SourceEnv, sources["plugins.custom-billing.zone-id"])
	assert.NotEqual(t, config.SourceEnv, sources["plugins.custom-billing.log_level"])
}

// TestNewWithProjectDir_CorruptProjectKeepsEnv keeps environment overrides
// when the project file cannot be merged and the global config is used.
func TestNewWithProjectDir_CorruptProjectKeepsEnv(t *testing.T) {
	t.Setenv("FINFOCUS_OUTPUT_FORMAT", "ndjson")
	t.Setenv("FINFOCUS_PLUGIN_CUSTOM_BILLING_REGION", "env")

	cfg := loadWithProject(t, `{"plugins": {"custom-billing": {"zone": "global"}}}`, `{"output": {`)

	assert.Equal(t, "ndjson", cfg.Output.DefaultFormat)
	assert.Equal(t, map[string]any{"zone": "global", "region": "env"}, cfg.Plugins["custom-billing"].Config)
}
