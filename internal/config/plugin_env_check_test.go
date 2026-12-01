package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
)

// clearInheritedPluginEnv unsets every plugin setting variable the test
// process inherited, under both prefixes and the compatibility switch, so a
// developer's own FINFOCUS_PLUGIN_* values cannot add warnings. t.Setenv
// restores each one after the test.
func clearInheritedPluginEnv(t *testing.T) {
	t.Helper()
	for _, entry := range os.Environ() {
		name, value, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(name, "FINFOCUS_PLUGIN_") || strings.HasPrefix(name, "PULUMICOST_PLUGIN_") ||
			name == "FINFOCUS_COMPAT" {
			t.Setenv(name, value)
			require.NoError(t, os.Unsetenv(name))
		}
	}
}

// pluginEnvFiles writes the global and project config files (an empty body
// skips that file) and returns the global path and the project directory.
func pluginEnvFiles(t *testing.T, catalog []string, global, project string) (string, string) {
	t.Helper()
	clearInheritedPluginEnv(t)
	home := t.TempDir()
	t.Setenv("FINFOCUS_HOME", home)
	t.Setenv("PULUMI_HOME", "")
	t.Setenv("FINFOCUS_PLUGIN_DIR", "")
	t.Cleanup(config.SetCatalogPluginNamesForTest(catalog))
	globalPath := filepath.Join(home, "config.hujson")
	if global != "" {
		require.NoError(t, os.WriteFile(globalPath, []byte(global), 0o600))
	}
	projectDir := filepath.Join(t.TempDir(), ".finfocus")
	require.NoError(t, os.MkdirAll(projectDir, 0o700))
	if project != "" {
		require.NoError(t, os.WriteFile(filepath.Join(projectDir, "config.hujson"), []byte(project), 0o600))
	}
	return globalPath, projectDir
}

func warningPaths(result config.ValidationResult) []string {
	paths := make([]string, 0, len(result.Warnings))
	for _, warning := range result.Warnings {
		paths = append(paths, warning.Path)
	}
	return paths
}

//nolint:paralleltest // sets env and the process-wide catalog names
func TestValidatePluginEnv(t *testing.T) {
	tests := []struct {
		name       string
		catalog    []string
		global     string
		project    string
		environ    []string
		wantPaths  []string
		wantInText []string
	}{
		{
			name:    "one plugin spelled two ways across the files",
			global:  `{"plugins": {"custom_billing": {"zone": "g"}}}`,
			project: `{"plugins": {"custom-billing": {"region": "p"}}}`,
			environ: []string{"FINFOCUS_PLUGIN_CUSTOM_BILLING_REGION=sekret-value"},
			wantPaths: []string{
				"plugins.custom-billing",
				"plugins.custom.billing_region",
			},
			wantInText: []string{
				"plugins.custom_billing", "plugins.custom-billing", "FINFOCUS_PLUGIN_CUSTOM_BILLING_",
				"FINFOCUS_PLUGIN_CUSTOM_BILLING_REGION", "global config", "project config",
				"may not receive",
			},
		},
		{
			name:       "variable for no known plugin",
			environ:    []string{"FINFOCUS_PLUGIN_NOPE_REGION=sekret-value"},
			wantPaths:  []string{"plugins.nope.region"},
			wantInText: []string{"FINFOCUS_PLUGIN_NOPE_REGION", "matches no installed, catalog, or configured plugin"},
		},
		{
			name:       "file spelling against a catalog name",
			catalog:    []string{"aws-ce"},
			project:    `{"plugins": {"aws_ce": {"region": "p"}}}`,
			wantPaths:  []string{"plugins.aws_ce"},
			wantInText: []string{"plugins.aws_ce", "aws-ce", "installed or catalog plugin"},
		},
		{
			name:    "legacy variable under compatibility mode",
			environ: []string{"FINFOCUS_COMPAT=1", "PULUMICOST_PLUGIN_NOPE_KEY=sekret-value"},
			wantPaths: []string{
				"plugins.nope.key",
			},
			wantInText: []string{"PULUMICOST_PLUGIN_NOPE_KEY"},
		},
		{
			name:    "correctly configured hyphenated plugin",
			catalog: []string{"aws-ce", "aws-public"},
			global:  `{"plugins": {"aws-ce": {"region": "g"}}}`,
			project: `{"plugins": {"aws-ce": {"region": "p"}, "custom-billing": {"zone": "p"}}}`,
			environ: []string{
				"FINFOCUS_PLUGIN_AWS_CE_REGION=env",
				"FINFOCUS_PLUGIN_AWS_PUBLIC_REGION=env",
				"FINFOCUS_PLUGIN_CUSTOM_BILLING_REGION=env",
			},
		},
		{
			name: "variables that are not plugin settings",
			environ: []string{
				"FINFOCUS_PLUGIN_PORT=1234", "FINFOCUS_PLUGIN_DIR=/tmp/plugins", "FINFOCUS_PLUGIN_MODE=1",
				"FINFOCUS_PLUGIN_HEALTH_ENDPOINT=true", "FINFOCUS_PLUGIN_HEALTH_PORT=8081",
				"PULUMICOST_PLUGIN_NOPE_KEY=legacy-without-compat",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			globalPath, projectDir := pluginEnvFiles(t, tt.catalog, tt.global, tt.project)

			result, err := config.ValidatePluginEnv(globalPath, projectDir, tt.environ)

			require.NoError(t, err)
			assert.Empty(t, result.Errors, "plugin naming findings are warnings for now")
			assert.ElementsMatch(t, tt.wantPaths, warningPaths(result))
			var text strings.Builder
			for _, warning := range result.Warnings {
				text.WriteString(warning.File + " " + warning.Message + " " + warning.Suggestion + "\n")
				assert.NotEmpty(t, warning.Suggestion, warning.Path)
			}
			for _, want := range tt.wantInText {
				assert.Contains(t, text.String(), want)
			}
			assert.NotContains(t, text.String(), "sekret-value")
		})
	}
}

//nolint:paralleltest // sets env and the process-wide catalog names
func TestValidatePluginEnvNamesTheFiles(t *testing.T) {
	globalPath, projectDir := pluginEnvFiles(t, nil,
		`{"plugins": {"custom_billing": {"zone": "g"}}}`,
		`{"plugins": {"custom-billing": {"region": "p"}}}`)

	result, err := config.ValidatePluginEnv(globalPath, projectDir, nil)

	require.NoError(t, err)
	require.Len(t, result.Warnings, 1)
	assert.Contains(t, result.Warnings[0].Message, globalPath)
	assert.Contains(t, result.Warnings[0].Message, filepath.Join(projectDir, "config.hujson"))
}

// Not parallel: sets env and the process-wide catalog names.
func TestBuildPagePluginEnvWarnings(t *testing.T) {
	globalPath, projectDir := pluginEnvFiles(t, nil,
		`{"plugins": {"custom_billing": {"zone": "g"}}}`,
		`{"plugins": {"custom-billing": {"region": "p"}}}`)
	t.Setenv("FINFOCUS_PLUGIN_CUSTOM_BILLING_REGION", "sekret-value")

	page, err := config.BuildPage(globalPath, projectDir)

	require.NoError(t, err)
	paths := make([]string, 0, len(page.Warnings))
	for _, warning := range page.Warnings {
		paths = append(paths, warning.Path)
		assert.NotContains(t, warning.Message, globalPath, "the page names tiers, not paths")
		assert.NotContains(t, warning.Message, projectDir)
		assert.NotContains(t, warning.Message, "sekret-value")
		assert.Empty(t, warning.File)
	}
	assert.ElementsMatch(t, []string{"plugins.custom-billing", "plugins.custom.billing_region"}, paths)
}

// Not parallel: sets env and the process-wide catalog names.
func TestBuildPageNoPluginEnvWarnings(t *testing.T) {
	globalPath, projectDir := pluginEnvFiles(t, []string{"aws-ce"}, "",
		`{"plugins": {"aws-ce": {"region": "p"}}}`)
	t.Setenv("FINFOCUS_PLUGIN_AWS_CE_REGION", "env")

	page, err := config.BuildPage(globalPath, projectDir)

	require.NoError(t, err)
	assert.NotNil(t, page.Warnings)
	assert.Empty(t, page.Warnings)
}
