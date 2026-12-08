package cli

import (
	"context"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/ingest"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/internal/stackload"
)

func TestResolveOverviewRows_BridgedHCLRowsPriceAsNative(t *testing.T) {
	t.Parallel()

	api := &capturingResolverClient{mappings: nativeAWSMappings()}
	client := newResolverTestClient(true, api)
	rows := []engine.OverviewRow{
		{
			URN: "urn:pulumi:dev::p::aws:index/ebsVolume:EbsVolume::vol", Type: "aws:index/ebsVolume:EbsVolume",
			Provider: "aws", Properties: map[string]any{"size": 8},
			ProjectedProperties: map[string]any{"size": 16},
		},
		{URN: "urn:pulumi:dev::p::pulumi:providers:aws::default", Type: "pulumi:providers:aws"},
	}

	got := resolveOverviewRows(context.Background(), []*pluginhost.Client{client}, rows, false)

	require.Len(t, got, 2)
	assert.Equal(t, "aws:ebs/volume:Volume", got[0].Type)
	assert.Equal(t, map[string]any{"size": 8}, got[0].Properties)
	assert.Equal(t, map[string]any{"size": 16}, got[0].ProjectedProperties)
	assert.Equal(t, "pulumi:providers:aws", got[1].Type)
	assert.Equal(t, "aws:index/ebsVolume:EbsVolume", rows[0].Type, "the input rows are not mutated")
}

func TestResolveOverviewRows_NativeRowsCostNoRequest(t *testing.T) {
	t.Parallel()

	api := &capturingResolverClient{mappings: nativeAWSMappings()}
	client := newResolverTestClient(true, api)
	rows := []engine.OverviewRow{
		{
			URN: "urn:a", Type: "aws:ec2/instance:Instance", Provider: "aws",
			Properties: map[string]any{"instanceType": "t3.micro"},
		},
		{URN: "urn:b", Type: "pulumi:pulumi:Stack"},
	}

	got := resolveOverviewRows(context.Background(), []*pluginhost.Client{client}, rows, false)

	assert.Equal(t, rows, got)
	assert.Empty(t, api.requests)
}

func TestResolveOverviewRows_TerraformInputStillResolves(t *testing.T) {
	t.Parallel()

	api := &capturingResolverClient{mappings: nativeAWSMappings()}
	client := newResolverTestClient(true, api)
	rows := []engine.OverviewRow{{URN: "aws_instance.web", Type: "aws_instance", Provider: "aws"}}

	got := resolveOverviewRows(context.Background(), []*pluginhost.Client{client}, rows, true)

	assert.Equal(t, "aws:ec2/instance:Instance", got[0].Type)
}

type nativeOnlyResolvingClient struct{ previewPricingClient }

func (c *nativeOnlyResolvingClient) Supports(
	_ context.Context, req *pbc.SupportsRequest, _ ...grpc.CallOption,
) (*pbc.SupportsResponse, error) {
	return &pbc.SupportsResponse{Supported: req.GetResource().GetResourceType() == "aws:ec2/instance:Instance"}, nil
}

func (c *nativeOnlyResolvingClient) ResolveResourceTypes(
	_ context.Context, _ *pbc.ResolveResourceTypesRequest, _ ...grpc.CallOption,
) (*pbc.ResolveResourceTypesResponse, error) {
	return &pbc.ResolveResourceTypesResponse{Mappings: nativeAWSMappings()}, nil
}

func TestAppendPreviewRowsPricesBridgedCreatesAsNative(t *testing.T) {
	t.Parallel()

	const urn = "urn:pulumi:dev::proj::aws:index/instance:Instance::web"
	plan := &ingest.PulumiPlan{Steps: []ingest.PulumiStep{{
		Op:  "create",
		URN: urn,
		NewState: &ingest.PulumiState{
			URN: urn, Type: "aws:index/instance:Instance", Inputs: map[string]any{"instanceType": "t3.micro"},
		},
	}}}
	client := &pluginhost.Client{
		Name: "aws-public",
		Metadata: &proto.PluginMetadata{
			Name: "aws-public", SupportedProviders: []string{"aws"},
			Capabilities: []string{"projected_costs", capabilityResolveResourceTypes},
		},
		API: &nativeOnlyResolvingClient{},
	}

	data := newWebData(&cobra.Command{}, overviewParams{cfg: &config.Config{}}, engine.DateRange{}, nil)
	data.clients = []*pluginhost.Client{client}
	data.eng = engine.New(data.clients, nil).WithDismissalStore(isolatedDismissalStore(t))
	data.loadDismissals = nil
	publishWebTestState(t, data, nil)
	publishWebTestPlan(context.Background(), t, data, plan)

	rows, err := data.appendPreviewRows(context.Background(), nil)

	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "aws:ec2/instance:Instance", rows[0].Type)
	require.NotNil(t, rows[0].ProjectedCost)
	assert.InDelta(t, 42, rows[0].ProjectedCost.MonthlyCost, 0.001)
}

func bridgedStateSnapshot() *stackload.Snapshot {
	return &stackload.Snapshot{
		StackName: "dev",
		State: []engine.StateResource{{
			URN: "urn:pulumi:dev::proj::aws:index/ebsVolume:EbsVolume::vol", Type: "aws:index/ebsVolume:EbsVolume",
			Custom: true,
		}},
		StateStatus: stackload.Status{Loaded: true},
	}
}

func rowTypeSpy(seen *[]string) func(
	context.Context, []engine.OverviewRow, *engine.Engine, engine.DateRange, chan<- engine.OverviewRowUpdate,
) []engine.OverviewRow {
	return func(
		_ context.Context, rows []engine.OverviewRow, _ *engine.Engine, _ engine.DateRange,
		ch chan<- engine.OverviewRowUpdate,
	) []engine.OverviewRow {
		for _, row := range rows {
			*seen = append(*seen, row.Type)
		}
		if ch != nil {
			close(ch)
		}
		return rows
	}
}

func bridgedResolverClients() []*pluginhost.Client {
	return []*pluginhost.Client{newResolverTestClient(true, &capturingResolverClient{mappings: nativeAWSMappings()})}
}

func TestOverviewPipelineResolvesBridgedStateRowsBeforePricing(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())

	snapshot := bridgedStateSnapshot()
	var seen []string
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params:    overviewParams{stateOnly: true, cfg: &config.Config{}},
		dateRange: engine.DateRange{},
		loader: func(ctx context.Context, _ *OverviewPipeline) (*OverviewPipelineData, error) {
			rows, err := snapshot.Rows(ctx)
			return &OverviewPipelineData{Rows: rows, Snapshot: snapshot, IsStateOnly: true}, err
		},
		openPlugins: func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
			return bridgedResolverClients(), func() {}, nil
		},
		newEngine:  fakeNewEngine,
		enrichRows: rowTypeSpy(&seen),
	})

	require.NoError(t, pipe.Run(context.Background()))

	assert.Contains(t, seen, "aws:ebs/volume:Volume")
	assert.NotContains(t, seen, "aws:index/ebsVolume:EbsVolume")
}

func TestPriceDeployedRowsResolvesBridgedRowsBeforePricing(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())

	var seen []string
	pipe := newOverviewPipeline(overviewPipelineConfig{
		params:     overviewParams{stateOnly: true, cfg: &config.Config{}},
		enrichRows: rowTypeSpy(&seen),
	})

	_, err := pipe.PriceDeployedRows(
		context.Background(), bridgedStateSnapshot(), bridgedResolverClients(),
		engine.New(nil, nil), engine.DateRange{},
	)

	require.NoError(t, err)
	assert.Equal(t, []string{"aws:ebs/volume:Volume"}, seen)
}
