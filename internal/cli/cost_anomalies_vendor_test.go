package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

// vendorAnomaliesDeps runs the production recommendation fetch against an
// in-process plugin: the loader supplies the stack's descriptors next to its
// rows, and the engine asks client for recommendations.
func vendorAnomaliesDeps(client *anomalyRecommendationClient, rows []engine.OverviewRow) anomaliesDeps {
	deps := anomaliesTestDeps(func(ctx context.Context, p *OverviewPipeline) (*OverviewPipelineData, error) {
		filtered, err := validateAndApplyOverviewFilters(rows, p.cfg.params.filter)
		if err != nil {
			return nil, err
		}
		data, err := fakePipelineLoader(filtered)(ctx, p)
		if err != nil {
			return nil, err
		}
		data.TerraformResources = anomalyRecsDescriptors()
		return data, nil
	})
	deps.newEngine = func(context.Context, *cobra.Command, []*pluginhost.Client) (*engine.Engine, func()) {
		return engine.New([]*pluginhost.Client{{Name: "fake", API: client}}, nil), func() {}
	}
	return deps
}

// vendorAnomalyRows are the drift row of the existing tests plus the two
// resources the descriptors name, neither with drift of its own.
func vendorAnomalyRows() []engine.OverviewRow {
	rows := anomalyTestRows()[1:2]
	return append(rows,
		engine.OverviewRow{URN: anomalyRecsDBURN, Type: "aws:rds/instance:Instance", Status: engine.StatusActive},
		engine.OverviewRow{URN: anomalyRecsWebURN, Type: "aws:ec2/instance:Instance", Status: engine.StatusActive},
	)
}

func runVendorAnomaliesTest(t *testing.T, deps anomaliesDeps, args ...string) (string, string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd := newCostAnomaliesCmd(deps)
	cmd.PersistentFlags().String("stack", "", "")
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetContext(context.Background())
	require.NoError(t, cmd.ParseFlags(args))
	err := cmd.RunE(cmd, cmd.Flags().Args())
	return stdout.String(), stderr.String(), err
}

func TestCostAnomalies_VendorRow(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())

	client := &anomalyRecommendationClient{recommendations: []*proto.Recommendation{
		anomalyProtoRecommendation("anom-1", anomalyRecsDBURN, 40, 120),
	}}
	deps := vendorAnomaliesDeps(client, vendorAnomalyRows())

	t.Run("json", func(t *testing.T) { //nolint:paralleltest // the parent sets FINFOCUS_HOME
		out, stderr, err := runVendorAnomaliesTest(t, deps, "--output", "json")
		require.NoError(t, err)
		assert.Empty(t, stderr)

		var report engine.AnomalyReport
		require.NoError(t, json.Unmarshal([]byte(out), &report))
		assert.Equal(t, 3, report.Considered)
		require.Len(t, report.Anomalies, 2)
		byMethod := map[string]engine.Anomaly{}
		for _, a := range report.Anomalies {
			byMethod[a.Method] = a
		}
		vendor := byMethod[engine.AnomalyMethodVendor]
		assert.Equal(t, anomalyRecsDBURN, vendor.Resource)
		assert.Equal(t, "flexera", vendor.Source)
		assert.InDelta(t, 80.0, vendor.Deviation, 1e-9)
		require.NotNil(t, vendor.Vendor)
		assert.Equal(t, "anom-1", vendor.Vendor.RecommendationID)
		assert.Equal(t, "urn:drifting", byMethod[engine.AnomalyMethodDrift].Resource, "the drift row stays")
		assert.Nil(t, report.Vendor)
	})

	t.Run("table", func(t *testing.T) { //nolint:paralleltest // the parent sets FINFOCUS_HOME
		out, _, err := runVendorAnomaliesTest(t, deps)
		require.NoError(t, err)
		assert.Regexp(t, `RESOURCE\s+TYPE\s+METHOD\s+PERIOD\s+BASELINE`, out)
		assert.Contains(t, out, "vendor (flexera)")
		assert.Contains(t, out, "2 of 3 resources")
	})

	t.Run("ndjson", func(t *testing.T) { //nolint:paralleltest // the parent sets FINFOCUS_HOME
		out, _, err := runVendorAnomaliesTest(t, deps, "--output", "ndjson")
		require.NoError(t, err)
		assert.Contains(t, out, `"method":"vendor"`)
		assert.Len(t, strings.Split(strings.TrimSpace(out), "\n"), 2)
	})

	t.Run("filter narrows the question", func(t *testing.T) { //nolint:paralleltest // the parent sets FINFOCUS_HOME
		filtered := &anomalyRecommendationClient{}
		_, _, err := runVendorAnomaliesTest(t, vendorAnomaliesDeps(filtered, vendorAnomalyRows()),
			"--output", "json", "--filter", "type=aws:ec2/instance:Instance")
		require.NoError(t, err)
		assert.Equal(t, []string{anomalyRecsWebURN}, filtered.asked)
	})
}

func TestCostAnomalies_VendorUnavailableKeepsCoreRows(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())

	client := &anomalyRecommendationClient{err: errors.New("vendor API down")}
	deps := vendorAnomaliesDeps(client, vendorAnomalyRows())

	out, stderr, err := runVendorAnomaliesTest(t, deps, "--output", "json")

	require.NoError(t, err, "a recommendations failure never fails the command")
	var report engine.AnomalyReport
	require.NoError(t, json.Unmarshal([]byte(out), &report))
	require.Len(t, report.Anomalies, 1)
	assert.Equal(t, engine.AnomalyMethodDrift, report.Anomalies[0].Method)
	require.NotNil(t, report.Vendor)
	assert.True(t, report.Vendor.Unavailable)
	assert.Equal(t, 1, strings.Count(stderr, "\n"), "one warning line")
	assert.Contains(t, stderr, "vendor anomalies unavailable")
	assert.NotContains(t, stderr, "vendor API down", "plugin error text stays in the logs")
}

func TestCostAnomalies_QuickstartRecommendations(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())

	dimensions := anomalyProtoRecommendation("anom-2", "", 900, 1500)
	dimensions.ActionDetail.Anomaly.Dimensions = map[string]string{
		"account": "123456789012", "service": "Amazon EC2",
	}
	noDetail := anomalyProtoRecommendation("anom-3", anomalyRecsWebURN, 1, 2)
	noDetail.ActionDetail = nil
	unmatched := anomalyProtoRecommendation("anom-4", "i-not-in-stack", 10, 25)
	client := &anomalyRecommendationClient{recommendations: []*proto.Recommendation{
		anomalyProtoRecommendation("anom-1", anomalyRecsDBURN, 40, 120),
		dimensions,
		noDetail,
		unmatched,
	}}

	out, _, err := runVendorAnomaliesTest(t, vendorAnomaliesDeps(client, vendorAnomalyRows()), "--output", "json")
	require.NoError(t, err)

	var decoded struct {
		Considered int `json:"considered"`
		Anomalies  []struct {
			Resource string `json:"resource"`
			Method   string `json:"method"`
			Source   string `json:"source"`
		} `json:"anomalies"`
		OutsideStack []struct {
			Resource     string            `json:"resource"`
			Type         *string           `json:"type"`
			Baseline     float64           `json:"baseline"`
			Observed     float64           `json:"observed"`
			Deviation    float64           `json:"deviation"`
			PercentDrift float64           `json:"percentDrift"`
			Method       string            `json:"method"`
			Scope        string            `json:"scope"`
			Vendor       map[string]any    `json:"vendor"`
			Period       map[string]string `json:"period"`
		} `json:"outsideStack"`
		Vendor map[string]any `json:"vendor"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &decoded))

	assert.Equal(t, 3, decoded.Considered, "outside anomalies never change considered")
	require.Len(t, decoded.Anomalies, 2)
	require.Len(t, decoded.OutsideStack, 2)
	dims := decoded.OutsideStack[0]
	assert.Empty(t, dims.Resource)
	require.NotNil(t, dims.Type, "the contract keeps type present")
	assert.InDelta(t, 600.0, dims.Deviation, 1e-9)
	assert.InDelta(t, 66.66666666666667, dims.PercentDrift, 1e-9)
	assert.Equal(t, engine.AnomalyMethodVendor, dims.Method)
	assert.Equal(t, engine.AnomalyScopeOutsideStack, dims.Scope)
	assert.Equal(t, map[string]any{"account": "123456789012", "service": "Amazon EC2"}, dims.Vendor["dimensions"])
	assert.Equal(t, "i-not-in-stack", decoded.OutsideStack[1].Resource)
	assert.Equal(t, map[string]any{"skippedNoDetail": 1.0}, decoded.Vendor)
}
