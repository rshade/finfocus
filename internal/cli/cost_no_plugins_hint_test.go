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

	pluginDir := filepath.Join(os.Getenv("FINFOCUS_HOME"), "plugins", "broken", "0.1.0")
	require.NoError(t, os.MkdirAll(pluginDir, 0o755))
	stub := filepath.Join(pluginDir, "finfocus-plugin-broken")
	require.NoError(t, os.WriteFile(stub, []byte("#!/bin/sh\nexit 1\n"), 0o755))

	result := axtest.Run(context.Background(), t, cli.NewRootCmd("test"),
		[]string{"cost", "projected", "--pulumi-json", planPath})

	require.Equal(t, 0, result.ExitCode, "stderr: %s", result.Stderr)
	assert.NotContains(t, string(result.Stderr), noPluginsHintFragment)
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
