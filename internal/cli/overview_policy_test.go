package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

func policyClient(conn *mandatoryFailConn) *pluginhost.Client {
	return &pluginhost.Client{
		Name: "policy", API: &noPriceAPI{}, Conn: conn,
		Metadata: &proto.PluginMetadata{Capabilities: []string{"policy_source"}},
	}
}

func policyRow() engine.OverviewRow {
	return engine.OverviewRow{
		URN: "urn:pulumi:dev::app::aws:ec2/instance:Instance::web", Type: "aws:ec2/instance:Instance",
		Status: engine.StatusActive, Properties: map[string]any{"instanceType": "t3.micro"},
		ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 10, Currency: "USD"},
	}
}

func TestPlainOverviewShowsPolicyWithoutGating(t *testing.T) {
	t.Parallel()
	conn := &mandatoryFailConn{}
	run := func(output string, params overviewParams, clients ...*pluginhost.Client) string {
		t.Helper()
		cmd, out := overviewCmd(strings.NewReader(""))
		params.output = output
		require.NoError(t, finalizeOverviewOutput(t.Context(), cmd, params, OverviewPipelineResult{
			Rows: []engine.OverviewRow{policyRow()}, StackName: "dev",
			Engine: engine.New(clients, nil), Clients: clients,
		}, engine.DateRange{}, newAuditContext(t.Context(), "overview", nil)))
		return out.String()
	}

	table := run("table", overviewParams{}, policyClient(conn))
	assert.Equal(t, 1, conn.calls)
	assert.Contains(t, table, "mandatory fail")
	assert.Contains(t, table, `"policy" "owner" mandatory: "missing tag owner"`)
	assert.NotContains(t, run("table", overviewParams{}), "POLICY")

	// A Terraform plan that changes nothing lists no rows, but its resources
	// are still checked.
	unchanged := overviewParams{terraformPlan: "plan.json"}
	assert.Contains(t, run("table", unchanged, policyClient(conn)), `"policy" "owner" mandatory: "missing tag owner"`)
	assert.NotContains(t, run("table", unchanged), "POLICY")
	var doc map[string]any
	require.NoError(t, json.Unmarshal([]byte(run("json", unchanged, policyClient(conn))), &doc))
	assert.Equal(t, true, doc["policy"].(map[string]any)["mandatoryFailure"])
}

// The pipeline reports ready before any source is asked, and the other commands
// that share it never ask one.
func TestOverviewPipelineLeavesPoliciesToTheCaller(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "false")
	conn := &mandatoryFailConn{}
	clients := []*pluginhost.Client{{Name: "pricing", API: &skuPreviewClient{}}, policyClient(conn)}
	ctx := t.Context()
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params: overviewParams{pulumiJSON: overviewFixture(t, "plan-no-changes.json"), cfg: &config.Config{}},
		audit:  newAuditContext(ctx, "overview", nil),
		loader: func(context.Context, *OverviewPipeline) (*OverviewPipelineData, error) {
			return &OverviewPipelineData{
				Rows: []engine.OverviewRow{policyRow()}, StackName: "dev", ProjectDir: t.TempDir(), IsStateOnly: true,
			}, nil
		},
		openPlugins: func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
			return clients, func() {}, nil
		},
		newEngine: func(context.Context, *cobra.Command, []*pluginhost.Client) (*engine.Engine, func()) {
			return engine.New(clients, nil), func() {}
		},
		enrichRows: passThroughEnrichment,
	})
	events := &pipelineEvents{}
	events.attach(pipe)
	require.NoError(t, pipe.Run(ctx))
	assert.Zero(t, conn.calls, "no source is asked before the costs are out")

	first := overviewPoliciesMsg(ctx, pipe, pipe.Result().Rows, false)
	assert.Equal(t, 1, conn.calls)
	require.NotNil(t, first.Policies)
	assert.Equal(t, "1 mandatory fail", first.Policies.Headline())

	_, rows := pipe.RunPricedPreview(ctx, closedChannel())
	require.Len(t, rows, 1, "a preview hands over the rows the model shows")
	assert.True(t, overviewPoliciesMsg(ctx, pipe, rows, true).AfterPreview)
	assert.Equal(t, 2, conn.calls)

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	assert.Nil(t, overviewPoliciesMsg(canceled, pipe, rows, true).Policies)
}

func TestWebOverviewPoliciesUseTheCurrentPlugins(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	conn := &mandatoryFailConn{}
	data := newWebData(&cobra.Command{}, overviewParams{cfg: &config.Config{}}, engine.DateRange{}, nil)
	data.eng = engine.New(nil, nil)
	check := func() (*engine.OverviewPolicies, bool) {
		t.Helper()
		started := false
		policies, err := data.overviewPolicies(
			t.Context(), []engine.OverviewRow{policyRow()}, func() { started = true },
		)
		require.NoError(t, err)
		return policies, started
	}
	policies, started := check()
	assert.Nil(t, policies)
	assert.False(t, started, "without a source the page never says it is checking")

	data.clients = []*pluginhost.Client{policyClient(conn)}
	policies, started = check()
	require.NotNil(t, policies)
	assert.True(t, started)
	assert.Equal(t, 1, conn.calls)
	unlock, err := data.lock(t.Context())
	require.NoError(t, err, "the query gate is free again")
	unlock()
}

//nolint:paralleltest // isolatePolicyHome sets the environment and global config
func TestWebStackChecksPoliciesAgainAfterAPluginChange(t *testing.T) {
	isolatePolicyHome(t)
	stack := newWebStack(t.Context(), &cobra.Command{}, overviewParams{}, engine.DateRange{}, nil, nil, false)
	t.Cleanup(stack.stop)
	stack.data.eng = engine.New(nil, nil)
	stack.data.clients = []*pluginhost.Client{policyClient(&mandatoryFailConn{})}
	rows := []engine.OverviewRow{policyRow()}
	stack.session.SetData(nil, rows, engine.DateRange{}, "dev")
	stack.session.Ready(rows)
	checked := func() bool { return stack.session.Rows()[0].Policy != nil }
	require.Eventually(t, checked, 5*time.Second, time.Millisecond)

	require.NoError(t, stack.data.reloadPlugins(t.Context()))
	assert.False(t, checked(), "the new plugin set has no policy source")
}
