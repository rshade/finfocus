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

	// A Terraform plan without changes opens the plugins on its own path.
	unchanged := filepath.Join(t.TempDir(), "plan.json")
	require.NoError(t, os.WriteFile(unchanged, []byte(`{"format_version":"1.2","resource_changes":[{
		"address":"aws_instance.web","mode":"managed","type":"aws_instance","name":"web",
		"provider_name":"registry.terraform.io/hashicorp/aws",
		"change":{"actions":["no-op"],"before":{},"after":{},"after_unknown":{}}}]}`), 0o600))

	for _, run := range []struct{ input, path, format string }{
		{"--pulumi-json", planPath, "table"},
		{"--pulumi-json", planPath, "json"},
		{"--terraform-plan", unchanged, "table"},
		{"--terraform-plan", unchanged, "json"},
	} {
		result := axtest.Run(t.Context(), t, cli.NewRootCmd("test"),
			[]string{"cost", "projected", run.input, run.path, "--output", run.format})
		require.Equal(t, 0, result.ExitCode, "stderr: %s", result.Stderr)
		assert.NotContains(t, string(result.Stderr), noPluginsHintFragment)
		if run.format == "table" {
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
