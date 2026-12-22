package cli

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rshade/ax-go"
	"github.com/rshade/ax-go/axtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/stackload"
)

func writeSampleStateFixture(t *testing.T) string {
	t.Helper()
	state := map[string]any{
		"version": 3,
		"deployment": map[string]any{
			"manifest": map[string]any{
				"time":    "2025-01-20T00:00:00Z",
				"version": "3.130.0",
			},
			"resources": []map[string]any{
				{
					"urn":      "urn:pulumi:dev::demo::aws:ec2/instance:Instance::api",
					"type":     "aws:ec2/instance:Instance",
					"id":       "i-0abc123",
					"custom":   true,
					"created":  "2025-01-05T10:00:00Z",
					"modified": "2025-01-12T15:30:00Z",
					"inputs": map[string]any{
						"region":       "us-east-1",
						"instanceType": "t3.small",
						"tags": map[string]any{
							"env": "dev",
						},
					},
					"outputs": map[string]any{
						"arn": "arn:aws:ec2:us-east-1:123456789012:instance/i-0abc123",
					},
				},
			},
		},
	}
	data, err := json.Marshal(state)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "state.json")
	require.NoError(t, os.WriteFile(path, data, 0o600))
	return path
}

const (
	assetAPIURN = "urn:pulumi:dev::demo::aws:ec2/instance:Instance::api"
	assetDBURN  = "urn:pulumi:dev::demo::aws:rds/instance:Instance::old-db"
)

// runAsset runs the command the way the binary does, with no plugins installed
// and an empty history directory. It returns that directory.
func runAsset(t *testing.T, args ...string) (axtest.Result, string) {
	t.Helper()
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	dir := t.TempDir()
	t.Setenv("FINFOCUS_HISTORY_DIR", dir)
	return axtest.Run(context.Background(), t, NewRootCmd("test"), append([]string{"asset", "export"}, args...)), dir
}

//nolint:paralleltest // runAsset sets the environment and builds a root command
func TestAssetExportFormats(t *testing.T) {
	state := writeSampleStateFixture(t)

	for _, args := range [][]string{nil, {"--format", "csv"}} {
		result, _ := runAsset(t, append([]string{"--pulumi-state", state}, args...)...)
		require.Equal(t, ax.ExitSuccess, result.ExitCode, "%s", result.Stderr)
		rows, err := csv.NewReader(bytes.NewReader(result.Stdout)).ReadAll()
		require.NoError(t, err)
		require.Len(t, rows, 2)
		assert.Equal(t, assetAPIURN, rows[1][0])
		assert.Empty(t, rows[1][11], "no plugin priced it")
		assert.Equal(t, "env=dev", rows[1][15])
	}

	result, _ := runAsset(t, "--pulumi-state", state, "--format", "json")
	require.Equal(t, ax.ExitSuccess, result.ExitCode, "%s", result.Stderr)
	var reg engine.AssetRegister
	require.NoError(t, json.Unmarshal(result.Stdout, &reg))
	assert.Equal(t, "dev", reg.Stack, "the stack comes from the state file")
	assert.Equal(t, 1, reg.Totals.ActiveCount)

	result, _ = runAsset(t, "--pulumi-state", state, "--format", "cyclonedx")
	require.Equal(t, ax.ExitSuccess, result.ExitCode, "%s", result.Stderr)
	var bom map[string]any
	require.NoError(t, json.Unmarshal(result.Stdout, &bom))
	assert.Equal(t, "CycloneDX", bom["bomFormat"])
}

//nolint:paralleltest // runAsset sets the environment and builds a root command
func TestAssetExportRejectsBadInput(t *testing.T) {
	state := writeSampleStateFixture(t)
	garbage := filepath.Join(t.TempDir(), "bad.json")
	require.NoError(t, os.WriteFile(garbage, []byte("{"), 0o600))

	for _, args := range [][]string{
		{"--pulumi-state", state, "--format", "yaml"},
		{"--pulumi-state", state, "--stack", "prod"},
		{"--pulumi-state", garbage},
		{"--pulumi-json", garbage},
		{"--terraform-state", garbage},
		{"--pulumi-json", state, "--include-retired"},
	} {
		result, _ := runAsset(t, args...)
		assert.Equal(t, ax.ExitValidation, result.ExitCode, "%v: %s", args, result.Stderr)
	}
}

//nolint:paralleltest // runAsset sets the environment and builds a root command
func TestAssetExportPreviewListsWhatRemains(t *testing.T) {
	step := func(op, name string) string {
		urn := "urn:pulumi:dev::demo::aws:ec2/instance:Instance::" + name
		return `{"op":"` + op + `","urn":"` + urn + `","newState":{"urn":"` + urn +
			`","type":"aws:ec2/instance:Instance","custom":true,"inputs":{"instanceType":"t3.small"}},` +
			`"oldState":{"urn":"` + urn + `","type":"aws:ec2/instance:Instance","custom":true,"id":"i-1","inputs":{}}}`
	}
	plan := filepath.Join(t.TempDir(), "plan.json")
	require.NoError(t, os.WriteFile(plan, []byte(`{"steps":[`+strings.Join([]string{
		step("create", "new"), step("delete", "gone"),
		step("create-replacement", "swap"), step("replace", "swap"), step("delete-replaced", "swap"),
	}, ",")+`]}`), 0o600))

	result, _ := runAsset(t, "--pulumi-json", plan, "--format", "json")
	require.Equal(t, ax.ExitSuccess, result.ExitCode, "%s", result.Stderr)
	var reg engine.AssetRegister
	require.NoError(t, json.Unmarshal(result.Stdout, &reg))
	var names []string
	for _, asset := range reg.Assets {
		names = append(names, asset.Name)
	}
	assert.Equal(t, []string{"new", "swap"}, names)
}

func TestAssetExportRetired(t *testing.T) {
	state := writeSampleStateFixture(t)
	result, dir := runAsset(t, "--pulumi-state", state, "--include-retired")
	require.Equal(t, ax.ExitSuccess, result.ExitCode, "%s", result.Stderr)
	assert.Contains(t, string(result.Stderr), "retired resources are not included")

	snapshot := viewSnap(1, time.January, 18.25, map[string]float64{"aws": 18.25})
	snapshot.Resources = []history.CostResource{
		{URN: assetAPIURN, Type: "aws:ec2/instance:Instance"},
		{URN: assetDBURN, Type: "aws:rds/instance:Instance", MonthlyCost: 18.25},
	}
	seedHistory(t, dir, "dev", snapshot)
	t.Setenv("FINFOCUS_HISTORY_DIR", dir)

	out := filepath.Join(t.TempDir(), "sub", "assets.json")
	args := []string{
		"asset", "export", "--pulumi-state", state, "--format", "json", "--include-retired", "--output-file", out,
	}
	dry := axtest.Run(context.Background(), t, NewRootCmd("test"), append(args, "--dry-run"))
	require.Equal(t, ax.ExitSuccess, dry.ExitCode, "%s", dry.Stderr)
	assert.NoFileExists(t, out)
	assert.Contains(t, string(dry.Stderr), "Would write 2 assets to "+out)

	result = axtest.Run(context.Background(), t, NewRootCmd("test"), args)
	require.Equal(t, ax.ExitSuccess, result.ExitCode, "%s", result.Stderr)
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	var reg engine.AssetRegister
	require.NoError(t, json.Unmarshal(data, &reg))
	require.Len(t, reg.Assets, 2)
	assert.True(t, reg.Assets[1].Retired)
	assert.Equal(t, assetDBURN, reg.Assets[1].URN)
	require.NotNil(t, reg.Assets[1].ProjectedMonthlyCost)
	assert.InDelta(t, 18.25, *reg.Assets[1].ProjectedMonthlyCost, 1e-9)
	assert.Nil(t, reg.Totals.ProjectedMonthlyCost, "a retired cost stays out of the totals")
}

func TestWebAssetRegisterRetiredNeedsState(t *testing.T) {
	t.Parallel()

	preview := &webData{snapshot: &stackload.Snapshot{}}
	_, err := preview.assetRegister(t.Context(), true)
	require.ErrorIs(t, err, engine.ErrRetiredNeedsState)
}
