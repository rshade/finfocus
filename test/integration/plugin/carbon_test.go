package plugin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/greenops"
	"github.com/rshade/finfocus/internal/registry"
	"github.com/rshade/finfocus/internal/spec"
	"github.com/rshade/finfocus/test/integration/helpers"
)

// TestCarbonPlugin installs and executes a binary and changes process env.
func TestCarbonPlugin(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and installs the real carbon plugin")
	}
	root, err := filepath.Abs("../../..")
	require.NoError(t, err)
	home := t.TempDir()
	releaseManifest, err := os.ReadFile(filepath.Join(root, ".release-please-manifest.json"))
	require.NoError(t, err)
	var versions map[string]string
	require.NoError(t, json.Unmarshal(releaseManifest, &versions))
	version := versions["plugins/carbon"]
	require.NotEmpty(t, version)
	install := filepath.Join(home, "plugins", "carbon", "v"+version)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "make", "install-carbon", "CARBON_INSTALL_DIR="+install)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	t.Setenv("FINFOCUS_HOME", home)
	t.Setenv("FINFOCUS_CARBON_UTILIZATION", "0.5")
	reg := registry.New(filepath.Join(home, "plugins"))
	installed, err := reg.ListPlugins()
	require.NoError(t, err)
	require.Len(t, installed, 1)
	assert.Equal(t, "carbon", installed[0].Name)
	clients, cleanup, err := reg.Open(ctx, "carbon")
	require.NoError(t, err)
	defer cleanup()
	require.Len(t, clients, 1)
	assert.True(t, clients[0].HasCapability("carbon"))
	assert.True(t, clients[0].HasCapability("resolve_resource_types"))
	assert.False(t, clients[0].HasCapability("projected_costs"))
	resources := []engine.ResourceDescriptor{
		{
			ID:         "vm",
			Provider:   "aws",
			Type:       "aws:ec2/instance:Instance",
			Properties: map[string]any{"instanceType": "t3.medium", "region": "us-east-1"},
		},
	}
	eng := engine.New(clients, nil)
	missing, err := eng.GetProjectedCost(ctx, resources)
	require.NoError(t, err)
	require.Len(t, missing, 1)
	require.NotNil(t, missing[0].Error)
	assert.Equal(t, engine.ErrCodeNoCostData, missing[0].Error.Code)
	assert.InDelta(t, 1437.00152000285625, missing[0].Sustainability[greenops.CarbonMetricKey].Value, 1e-8)
	loader := spec.NewLoader(filepath.Join(root, "test", "fixtures", "specs"))
	priced, err := engine.New(clients, loader).GetProjectedCost(ctx, resources)
	require.NoError(t, err)
	require.Len(t, priced, 1)
	require.Nil(t, priced[0].Error)
	assert.Equal(t, "local-spec", priced[0].Adapter)
	assert.Positive(t, priced[0].Monthly)
	var rendered bytes.Buffer
	require.NoError(t, engine.RenderResults(&rendered, engine.OutputTable, priced))
	assert.Contains(t, rendered.String(), "carbon_footprint")
	diff, err := engine.New(clients, loader).GetProjectedCostDiff(ctx, resources)
	require.NoError(t, err)
	var projectedTable bytes.Buffer
	require.NoError(t, engine.RenderProjectedDiff(&projectedTable, engine.OutputTable, diff, false))
	assert.Contains(t, projectedTable.String(), "SUSTAINABILITY SUMMARY")
	assert.Contains(t, projectedTable.String(), "carbon_footprint")
	assert.Contains(t, projectedTable.String(), "Equivalent")
	for _, format := range []engine.OutputFormat{engine.OutputJSON, engine.OutputNDJSON} {
		var machineOutput bytes.Buffer
		require.NoError(t, engine.RenderProjectedDiff(&machineOutput, format, diff, false))
		assert.NotContains(t, machineOutput.String(), "SUSTAINABILITY SUMMARY")
		assert.NotContains(t, machineOutput.String(), "Equivalent")
	}
	manifest, err := os.ReadFile(filepath.Join(install, "plugin.manifest.json"))
	require.NoError(t, err)
	assert.Contains(t, string(manifest), "v"+version)

	t.Setenv("AWS_REGION", "us-east-1")
	hclPlan := filepath.Join(root, "internal", "ingest", "testdata", "hcl-bridged", "default-instance-bucket.json")
	hclBytes, err := os.ReadFile(hclPlan)
	require.NoError(t, err)
	nativeText := strings.ReplaceAll(string(hclBytes), "aws:index/instance:Instance", "aws:ec2/instance:Instance")
	nativeText = strings.ReplaceAll(nativeText, "aws:index/s3Bucket:S3Bucket", "aws:s3/bucket:Bucket")
	nativePlan := filepath.Join(t.TempDir(), "native-instance-bucket.json")
	require.NoError(t, os.WriteFile(nativePlan, []byte(nativeText), 0o600))

	carbonFromPlan := func(planPath string) float64 {
		cliOut, execErr := helpers.NewCLIHelper(t).Execute(
			"cost", "projected", "--pulumi-json", planPath, "--output", "json",
		)
		require.NoError(t, execErr)
		var parsed struct {
			Finfocus struct {
				Summary struct {
					Resources []struct {
						ResourceID     string `json:"resourceId"`
						Sustainability map[string]struct {
							Value float64 `json:"value"`
						} `json:"sustainability"`
					} `json:"resources"`
				} `json:"summary"`
			} `json:"finfocus"`
		}
		require.NoErrorf(t, json.Unmarshal([]byte(cliOut), &parsed), "output: %s", cliOut)
		for _, r := range parsed.Finfocus.Summary.Resources {
			if strings.HasSuffix(r.ResourceID, "::web") {
				return r.Sustainability[greenops.CarbonMetricKey].Value
			}
		}
		require.Failf(t, "missing web instance", "output: %s", cliOut)
		return 0
	}

	hclCarbon := carbonFromPlan(hclPlan)
	nativeCarbon := carbonFromPlan(nativePlan)
	assert.Positive(t, hclCarbon)
	assert.InDelta(t, nativeCarbon, hclCarbon, 1e-8)
}
