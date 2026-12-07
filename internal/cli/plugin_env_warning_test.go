package cli_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/rshade/ax-go/axtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/cli"
	"github.com/rshade/finfocus/internal/config"
)

const (
	crossTierGlobal  = `{"plugins":{"custom_billing":{"zone":"global"}}}`
	crossTierProject = `{"plugins":{"custom-billing":{"region":"project"}}}`
	pluginEnvSecret  = "sekret-value"
)

// pluginEnvHome is notifyHome with no inherited plugin setting variables.
func pluginEnvHome(t *testing.T, cfg string) {
	t.Helper()
	clearInheritedPluginEnv(t)
	notifyHome(t, cfg)
}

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

// pluginEnvWarningLines returns the stderr lines that report plugin naming
// problems.
func pluginEnvWarningLines(stderr []byte) []string {
	var lines []string
	for line := range strings.SplitSeq(string(stderr), "\n") {
		if strings.HasPrefix(line, "Warning: ") && strings.Contains(line, "plugins.") {
			lines = append(lines, line)
		}
	}
	return lines
}

// Not parallel: sets env and the global config singleton.
func TestPluginEnvWarningCrossTierSpelling(t *testing.T) {
	pluginEnvHome(t, crossTierGlobal)
	project := writeProject(t, "config.hujson", crossTierProject)
	t.Setenv("FINFOCUS_PLUGIN_CUSTOM_BILLING_REGION", pluginEnvSecret)

	result := runCLI(t, "config", "get", "output.default_format", "--project-dir", project)

	require.Equal(t, 0, result.ExitCode, string(result.Stderr))
	assert.Equal(t, "table\n", string(result.Stdout))
	lines := pluginEnvWarningLines(result.Stderr)
	require.Len(t, lines, 2, string(result.Stderr))
	joined := strings.Join(lines, "\n")
	assert.Contains(t, joined, "plugins.custom_billing")
	assert.Contains(t, joined, "plugins.custom-billing")
	assert.Contains(t, joined, "FINFOCUS_PLUGIN_CUSTOM_BILLING_REGION")
	assert.NotContains(t, string(result.Stderr), pluginEnvSecret)
}

// Not parallel: sets env and the global config singleton.
func TestPluginEnvWarningUnknownVariable(t *testing.T) {
	pluginEnvHome(t, `{}`)
	t.Setenv("FINFOCUS_PLUGIN_NOPE_REGION", pluginEnvSecret)

	result := runCLI(t, "config", "get", "output.default_format")

	require.Equal(t, 0, result.ExitCode, string(result.Stderr))
	lines := pluginEnvWarningLines(result.Stderr)
	require.Len(t, lines, 1, string(result.Stderr))
	assert.Contains(t, lines[0], "FINFOCUS_PLUGIN_NOPE_REGION")
	assert.Contains(t, lines[0], "plugins.nope.region")
	assert.NotContains(t, string(result.Stderr), pluginEnvSecret)
}

// Not parallel: sets env and the global config singleton.
func TestPluginEnvWarningLeavesJSONStdout(t *testing.T) {
	pluginEnvHome(t, `{}`)
	args := projectedArgs("--output", "json")

	clean := runCLI(t, args...)
	require.Equal(t, 0, clean.ExitCode, string(clean.Stderr))
	require.Empty(t, pluginEnvWarningLines(clean.Stderr), string(clean.Stderr))
	t.Setenv("FINFOCUS_PLUGIN_NOPE_REGION", pluginEnvSecret)
	warned := runCLI(t, args...)

	require.Equal(t, 0, warned.ExitCode, string(warned.Stderr))
	assert.NotEmpty(t, pluginEnvWarningLines(warned.Stderr))
	assert.True(t, json.Valid(warned.Stdout), string(warned.Stdout))
	assert.JSONEq(t, string(clean.Stdout), string(warned.Stdout))
}

// Not parallel: sets env and the global config singleton.
func TestPluginEnvWarningPrintsOncePerRoot(t *testing.T) {
	pluginEnvHome(t, `{}`)
	t.Setenv("FINFOCUS_PLUGIN_NOPE_REGION", pluginEnvSecret)
	config.ResetGlobalConfigForTest()
	root := cli.NewRootCmd("test")

	first := axtest.Run(context.Background(), t, root, []string{"config", "get", "output.default_format"})
	config.ResetGlobalConfigForTest()
	second := axtest.Run(context.Background(), t, root, []string{"config", "get", "output.default_format"})

	assert.Len(t, pluginEnvWarningLines(first.Stderr), 1, string(first.Stderr))
	assert.Empty(t, pluginEnvWarningLines(second.Stderr), string(second.Stderr))
}

// Not parallel: sets env and the global config singleton.
func TestConfigValidateReportsPluginEnvIssuesAsErrors(t *testing.T) {
	pluginEnvHome(t, crossTierGlobal)
	project := writeProject(t, "config.hujson", crossTierProject)
	t.Setenv("FINFOCUS_PLUGIN_CUSTOM_BILLING_REGION", pluginEnvSecret)

	result := runCLI(t, "config", "validate", "--project-dir", project, "--output", "json")

	// Other commands only warn, but config validate treats a setting that
	// can't reach its plugin as a misconfiguration: invalid, exit 2.
	assert.Equal(t, 2, result.ExitCode, string(result.Stderr))
	var report config.ValidationResult
	require.NoError(t, json.Unmarshal(result.Stdout, &report), string(result.Stdout))
	assert.False(t, report.Valid, "the report must say invalid when the command fails")
	paths := make([]string, 0, len(report.Errors))
	for _, item := range report.Errors {
		paths = append(paths, item.Path)
	}
	assert.Contains(t, paths, "plugins.custom-billing")
	assert.Contains(t, paths, "plugins.custom.billing_region")
	assert.Empty(t, pluginEnvWarningLines(result.Stderr), "config validate reports them once, in its report")
	assert.NotContains(t, string(result.Stdout)+string(result.Stderr), pluginEnvSecret)
}

//nolint:paralleltest // notifyHome sets FINFOCUS_HOME and the global config singleton.
func TestConfigValidatePluginEnvErrorsKeepRoutingProblems(t *testing.T) {
	// The routing check runs only on an otherwise valid config, so the plugin
	// naming errors must be added after it or they would hide routing problems.
	pluginEnvHome(t, `{"plugins":{"custom_billing":{"zone":"global"}},`+
		`"routing":{"plugins":[{"name":"no-such-plugin"}]}}`)
	project := writeProject(t, "config.hujson", crossTierProject)

	result := runCLI(t, "config", "validate", "--project-dir", project, "--output", "json")

	assert.Equal(t, 2, result.ExitCode, string(result.Stderr))
	var report config.ValidationResult
	require.NoError(t, json.Unmarshal(result.Stdout, &report), string(result.Stdout))
	paths := make([]string, 0, len(report.Errors))
	for _, item := range report.Errors {
		paths = append(paths, item.Path)
	}
	assert.Contains(t, paths, "routing", "a routing problem is still reported")
	assert.Contains(t, paths, "plugins.custom-billing")
}

// Not parallel: sets env and the global config singleton.
func TestPluginEnvWarningNoneForHyphenatedPlugin(t *testing.T) {
	pluginEnvHome(t, `{"plugins":{"aws-ce":{"region":"us-east-1"}}}`)
	noteKnownPluginSettings(t, map[string][]string{"aws-ce": {"region"}})
	project := writeProject(t, "config.hujson", `{"plugins":{"aws-ce":{"region":"us-west-2"}}}`)
	t.Setenv("FINFOCUS_PLUGIN_AWS_CE_REGION", "eu-west-1")
	t.Setenv("FINFOCUS_PLUGIN_AWS_PUBLIC_REGION", "eu-west-1")
	t.Setenv("FINFOCUS_PLUGIN_HEALTH_ENDPOINT", "true")
	t.Setenv("FINFOCUS_PLUGIN_HEALTH_PORT", "8081")

	result := runCLI(t, "config", "get", "plugins.aws-ce.region", "--project-dir", project)
	require.Equal(t, 0, result.ExitCode, string(result.Stderr))
	assert.Equal(t, "eu-west-1\n", string(result.Stdout))
	assert.Empty(t, pluginEnvWarningLines(result.Stderr), string(result.Stderr))

	validate := runCLI(t, "config", "validate", "--project-dir", project)
	assert.Equal(t, 0, validate.ExitCode, string(validate.Stdout)+string(validate.Stderr))
}
