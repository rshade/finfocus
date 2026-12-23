package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rshade/ax-go/axtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// installLifecyclePlugin builds the fixture plugin into an isolated home, so a
// command finds and launches it as it would an installed one.
func installLifecyclePlugin(t *testing.T) {
	t.Helper()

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
}

// This goes through plugin discovery, gRPC, the adapter and the real command
// renderers. The clock for the forecast is fixed so tier changes never age out.
//
//nolint:paralleltest // The commands share isolated process configuration and the same installed plugin.
func TestPluginSupportLifecycleGoldens(t *testing.T) {
	installLifecyclePlugin(t)
	// Distinct instance types keep the three resources on different projected
	// cache keys. That key does not include the resource id.
	preview, err := filepath.Abs("testdata/lifecycle/preview.json")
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
				raw = lifecycleProjected(t, doc.Finfocus.Resources)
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
						URN           string          `json:"urn"`
						ProjectedCost json.RawMessage `json:"projectedCost"`
					} `json:"resources"`
				}
				require.NoError(t, json.Unmarshal(result.Stdout, &doc))
				raw = lifecycleOverview(t, doc.Resources)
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
				assertForecastPhaseLabels(t, raw)
			}
			var result any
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

// A version change on a plugin with a support calendar prints the support line.
// The fixture's dates are far apart, so today is always between them.
//
//nolint:paralleltest // The commands share isolated process configuration and the same installed plugin.
func TestCostEstimateSupportTransitionGoldens(t *testing.T) {
	installLifecyclePlugin(t)
	preview, err := filepath.Abs("testdata/lifecycle/estimate-preview.json")
	require.NoError(t, err)

	for _, tc := range []struct {
		name, modify string
		wantSupport  bool
	}{
		{name: "estimate-version", modify: "versioned:engineVersion=16", wantSupport: true},
		{name: "estimate-no-lifecycle", modify: "unversioned:engineVersion=10"},
	} {
		for output, extension := range map[string]string{"table": "txt", "json": "json"} {
			t.Run(tc.name+" "+output, func(t *testing.T) {
				result := axtest.Run(t.Context(), t, NewRootCmd("test"), []string{
					"cost", "estimate", "--pulumi-json", preview, "--modify", tc.modify, "--output", output,
				})
				require.Zero(t, result.ExitCode, string(result.Stderr))
				hasSupport := strings.Contains(string(result.Stdout), "Support:") ||
					strings.Contains(string(result.Stdout), "supportTransition")
				assert.Equal(t, tc.wantSupport, hasSupport, string(result.Stdout))
				assertEstimateGolden(t, tc.name+".golden."+extension, result.Stdout)
			})
		}
	}
}

func assertEstimateGolden(t *testing.T, name string, got []byte) {
	t.Helper()

	path := filepath.Join("testdata", "lifecycle", name)
	if os.Getenv("UPDATE_GOLDEN") != "" {
		require.NoError(t, os.WriteFile(path, got, 0o600))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	// A Windows checkout can hold the golden with CRLF line endings.
	assert.Equal(t, strings.ReplaceAll(string(want), "\r\n", "\n"), string(got))
}

func lifecycleProjected(t *testing.T, resources []json.RawMessage) []byte {
	t.Helper()
	require.Len(t, resources, 3)
	items := make([]any, 0, len(resources))
	for _, raw := range resources {
		var item any
		require.NoError(t, json.Unmarshal(raw, &item))
		items = append(items, item)
	}
	slices.SortFunc(items, func(a, b any) int {
		return strings.Compare(jsonStringField(a, "resourceId"), jsonStringField(b, "resourceId"))
	})
	data, err := json.Marshal(items)
	require.NoError(t, err)
	return data
}

func lifecycleOverview(t *testing.T, resources []struct {
	URN           string          `json:"urn"`
	ProjectedCost json.RawMessage `json:"projectedCost"`
}) []byte {
	t.Helper()
	items := make([]any, 0, len(resources))
	for _, r := range resources {
		if !bytes.Contains(r.ProjectedCost, []byte("supportLifecycle")) {
			continue
		}
		var cost any
		require.NoError(t, json.Unmarshal(r.ProjectedCost, &cost))
		items = append(items, map[string]any{"urn": r.URN, "projectedCost": cost})
	}
	require.Len(t, items, 3)
	slices.SortFunc(items, func(a, b any) int {
		return strings.Compare(jsonStringField(a, "urn"), jsonStringField(b, "urn"))
	})
	data, err := json.Marshal(items)
	require.NoError(t, err)
	return data
}

func assertForecastPhaseLabels(t *testing.T, raw []byte) {
	t.Helper()
	var doc struct {
		SupportChanges []struct {
			PhaseLabel string   `json:"phaseLabel"`
			Delta      *float64 `json:"deltaMonthly"`
		} `json:"supportChanges"`
	}
	require.NoError(t, json.Unmarshal(raw, &doc))
	byLabel := make(map[string]*float64, len(doc.SupportChanges))
	for _, change := range doc.SupportChanges {
		_, dup := byLabel[change.PhaseLabel]
		require.False(t, dup, "phase label %q in %s", change.PhaseLabel, string(raw))
		byLabel[change.PhaseLabel] = change.Delta
	}
	period1 := byLabel["extended period 1"]
	period2 := byLabel["extended period 2"]
	year3 := byLabel["extended year 3"]
	require.NotNil(t, period1)
	require.NotNil(t, period2)
	require.NotNil(t, year3)
	assert.InDelta(t, 30, *period1, 0.001)
	assert.InDelta(t, 30, *period2, 0.001)
	assert.InDelta(t, 146, *year3, 0.001)
	years, ok := byLabel["extended years 1-2"]
	require.True(t, ok)
	assert.Nil(t, years)
	eol, ok := byLabel[""]
	require.True(t, ok)
	assert.Nil(t, eol)
	assert.Len(t, byLabel, 5)
}

func jsonStringField(v any, key string) string {
	item, _ := v.(map[string]any)
	s, _ := item[key].(string)
	return s
}
