package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/rshade/ax-go/axtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// This goes through plugin discovery, gRPC, the adapter and the real command
// renderers. The clock for the forecast is fixed so tier changes never age out.
func TestPluginSupportLifecycleGoldens(t *testing.T) {
	isolateClusterTestConfig(t)
	t.Setenv("FINFOCUS_CACHE_DIR", t.TempDir())
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	dir := filepath.Join(os.Getenv("FINFOCUS_HOME"), "plugins", "lifecycle", "0.1.0")
	require.NoError(t, os.MkdirAll(dir, 0o750))
	binary := filepath.Join(dir, "finfocus-plugin-lifecycle")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.CommandContext(t.Context(), "go", "build", "-o", binary, "./testdata/lifecycle")
	output, err := build.CombinedOutput()
	require.NoError(t, err, string(output))
	preview, err := filepath.Abs("testdata/pulumi/preview-create-only.json")
	require.NoError(t, err)
	//nolint:paralleltest // The commands share isolated process configuration and the same installed plugin.
	for _, command := range []string{"projected", "overview", "forecast"} {
		t.Run(command, func(t *testing.T) {
			var raw []byte
			switch command {
			case "projected":
				result := axtest.Run(
					t.Context(),
					t,
					NewRootCmd("test"),
					[]string{"cost", command, "--pulumi-json", preview, "--output", "json"},
				)
				require.Zero(t, result.ExitCode, string(result.Stderr))
				var doc struct {
					Finfocus struct {
						Resources []json.RawMessage `json:"resources"`
					} `json:"finfocus"`
				}
				require.NoError(t, json.Unmarshal(result.Stdout, &doc))
				require.Len(t, doc.Finfocus.Resources, 1)
				raw = doc.Finfocus.Resources[0]
			case "overview":
				result := axtest.Run(
					t.Context(),
					t,
					NewRootCmd("test"),
					[]string{command, "--pulumi-json", preview, "--plain", "--yes", "--output", "json"},
				)
				require.Zero(t, result.ExitCode, string(result.Stderr))
				var doc struct {
					Resources []struct {
						ProjectedCost json.RawMessage `json:"projectedCost"`
					} `json:"resources"`
				}
				require.NoError(t, json.Unmarshal(result.Stdout, &doc))
				for _, r := range doc.Resources {
					if bytes.Contains(r.ProjectedCost, []byte("supportLifecycle")) {
						raw = r.ProjectedCost
						break
					}
				}
				require.NotEmpty(t, raw, string(result.Stdout))
			case "forecast":
				cmd := newCostForecastCmd(
					forecastDeps{now: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), skipHistory: true},
				)
				var buf bytes.Buffer
				cmd.SetOut(&buf)
				cmd.SetArgs(
					[]string{
						"--pulumi-json",
						preview,
						"--output",
						"json",
						"--months",
						"3",
						"--no-history",
						"--no-budget",
					},
				)
				require.NoError(t, cmd.ExecuteContext(t.Context()))
				raw = buf.Bytes()
			}
			var result map[string]any
			require.NoError(t, json.Unmarshal(raw, &result))
			expected, readErr := os.ReadFile(filepath.Join("testdata", "lifecycle", command+".golden.json"))
			if os.Getenv("UPDATE_GOLDEN") != "" {
				data, marshalErr := json.MarshalIndent(result, "", "  ")
				require.NoError(t, marshalErr)
				require.NoError(
					t,
					os.WriteFile(
						filepath.Join("testdata", "lifecycle", command+".golden.json"),
						append(data, '\n'),
						0o600,
					),
				)
				return
			}
			require.NoError(t, readErr)
			assert.JSONEq(t, string(expected), string(raw))
		})
	}
}
