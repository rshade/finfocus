package cli_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/rshade/ax-go/axtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/cli"
)

const noPluginsHintFragment = `Run "finfocus setup"`

func runProjectedWithoutPlugins(t *testing.T, extra ...string) axtest.Result {
	t.Helper()
	planPath, err := filepath.Abs("../../test/fixtures/plans/aws-simple-plan.json")
	require.NoError(t, err)
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	t.Setenv("FINFOCUS_CACHE_DIR", t.TempDir())
	isolateConfig(t)
	isolateFromPulumiProject(t)

	args := append([]string{"cost", "projected", "--pulumi-json", planPath}, extra...)
	return axtest.Run(context.Background(), t, cli.NewRootCmd("test"), args)
}

//nolint:paralleltest // sets environment variables and changes the working directory
func TestCostProjected_NoPluginsHintsSetupOnStderrOnly(t *testing.T) {
	result := runProjectedWithoutPlugins(t)

	require.Equal(t, 0, result.ExitCode, "stderr: %s", result.Stderr)
	assert.Contains(t, string(result.Stderr), noPluginsHintFragment)
	assert.Contains(t, string(result.Stderr), "No plugins are installed")
	assert.NotContains(t, string(result.Stdout), "finfocus setup")
}

//nolint:paralleltest // sets environment variables and changes the working directory
func TestCostProjected_NoPluginsJSONOutputHasNoHint(t *testing.T) {
	result := runProjectedWithoutPlugins(t, "--output", "json")

	require.Equal(t, 0, result.ExitCode, "stderr: %s", result.Stderr)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(result.Stdout, &doc), "stdout must stay valid JSON")
	assert.NotContains(t, string(result.Stderr), noPluginsHintFragment)
	assert.NotContains(t, string(result.Stdout), "pluginStartupErrors")
}

//nolint:paralleltest // sets environment variables and changes the working directory
func TestCostProjected_NoPluginsHintSkippedForExplicitMissingAdapter(t *testing.T) {
	result := runProjectedWithoutPlugins(t, "--adapter", "does-not-exist")

	assert.NotContains(t, string(result.Stderr), noPluginsHintFragment)
}

// Sets environment variables, so it cannot run in parallel.
func TestCostProjected_InstalledButFailingPluginSkipsHint(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("plugin stub is a shell script")
	}
	planPath, err := filepath.Abs("../../test/fixtures/plans/aws-simple-plan.json")
	require.NoError(t, err)
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	t.Setenv("FINFOCUS_CACHE_DIR", t.TempDir())
	isolateConfig(t)
	isolateFromPulumiProject(t)

	names := []string{"broken", "missing"}
	for _, name := range names {
		stub := installMockPlugin(t, os.Getenv("FINFOCUS_HOME"), name, "0.1.0")
		script := "#!/bin/sh\necho '{\"message\":\"no price list for " + name + "\"}' >&2\nexit 1\n"
		require.NoError(t, os.WriteFile(stub, []byte(script), 0o755))
	}

	for _, format := range []string{"table", "json"} {
		result := axtest.Run(t.Context(), t, cli.NewRootCmd("test"),
			[]string{"cost", "projected", "--pulumi-json", planPath, "--output", format})
		require.Equal(t, 0, result.ExitCode, "stderr: %s", result.Stderr)
		assert.NotContains(t, string(result.Stderr), noPluginsHintFragment)
		if format == "table" {
			assert.Contains(t, string(result.Stdout), "PLUGIN STARTUP ERRORS")
			for _, name := range names {
				assert.Contains(t, string(result.Stdout), name+": plugin exited before binding to port")
				assert.Contains(t, string(result.Stdout), "no price list for "+name)
			}
			continue
		}
		var doc struct {
			Finfocus struct {
				PluginStartupErrors []struct {
					Name    string `json:"name"`
					Message string `json:"message"`
				} `json:"pluginStartupErrors"`
			} `json:"finfocus"`
		}
		require.NoError(t, json.Unmarshal(result.Stdout, &doc))
		require.Len(t, doc.Finfocus.PluginStartupErrors, 2)
		for i, name := range names {
			failure := doc.Finfocus.PluginStartupErrors[i]
			assert.Equal(t, name, failure.Name)
			assert.Contains(t, failure.Message, "exit status 1")
			assert.Contains(t, failure.Message, "no price list for "+name)
		}
	}
}

func TestRecommendationsHistory_NoPluginsHasNoHint(t *testing.T) {
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	t.Setenv("FINFOCUS_CACHE_DIR", t.TempDir())
	isolateConfig(t)
	isolateFromPulumiProject(t)

	result := axtest.Run(context.Background(), t, cli.NewRootCmd("test"),
		[]string{"cost", "recommendations", "history", "rec-123"})

	assert.NotContains(t, string(result.Stderr), noPluginsHintFragment)
}
