package cli

import (
	"bytes"
	"context"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

const (
	hclInstanceType    = "aws:index/instance:Instance"
	nativeInstanceType = "aws:ec2/instance:Instance"
)

// nativeOnlyPricer resolves aws_instance and prices only the native type.
type nativeOnlyPricer struct{ includeDismissedClient }

func (*nativeOnlyPricer) ResolveResourceTypes(
	_ context.Context, in *pbc.ResolveResourceTypesRequest, _ ...grpc.CallOption,
) (*pbc.ResolveResourceTypesResponse, error) {
	out := &pbc.ResolveResourceTypesResponse{Mappings: map[string]*pbc.ResourceTypeMapping{}}
	for _, name := range in.GetSourceTypes() {
		if name == "aws_instance" {
			out.Mappings[name] = &pbc.ResourceTypeMapping{PulumiToken: nativeInstanceType, Supported: true}
		}
	}
	return out, nil
}

func (*nativeOnlyPricer) EstimateCost(
	_ context.Context, _ *pbc.EstimateCostRequest, _ ...grpc.CallOption,
) (*pbc.EstimateCostResponse, error) {
	return nil, status.Error(codes.Unimplemented, "fallback to GetProjectedCost")
}

func (*nativeOnlyPricer) GetProjectedCost(
	_ context.Context, in *proto.GetProjectedCostRequest, _ ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	out := &proto.GetProjectedCostResponse{}
	for _, resource := range in.Resources {
		if resource.Type == nativeInstanceType {
			out.Results = append(out.Results, &proto.CostResult{Currency: "USD", MonthlyCost: 7.5})
		}
	}
	return out, nil
}

func nativeOnlyClient(api proto.CostSourceClient) *pluginhost.Client {
	return &pluginhost.Client{Name: "aws", API: api, Metadata: &proto.PluginMetadata{
		SupportedProviders: []string{"aws"},
		Capabilities: []string{
			capabilityResolveResourceTypes, "projected_costs", "recommendations",
		},
	}}
}

func TestHistoryPricer_PricesHCLResources(t *testing.T) {
	t.Parallel()

	clients := []*pluginhost.Client{nativeOnlyClient(&nativeOnlyPricer{})}
	price := historyPricer(engine.New(clients, nil), clients, nil)

	quotes, err := price(t.Context(), []history.PriceResource{{
		ID: "urn:web", Type: hclInstanceType, Provider: "aws",
		Properties: map[string]any{"instanceType": "t3.micro", "region": "us-east-1"},
	}})

	require.NoError(t, err)
	require.Len(t, quotes, 1)
	assert.InDelta(t, 7.5, quotes[0].Monthly, 1e-9)
	assert.Equal(t, "urn:web", quotes[0].ResourceID)
}

func TestSingleResourceEstimate_ResolvesHCLType(t *testing.T) {
	t.Parallel()

	clients := []*pluginhost.Client{nativeOnlyClient(&nativeOnlyPricer{})}
	cmd := &cobra.Command{}
	cmd.SetContext(t.Context())
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)

	err := executeSingleResourceEstimate(cmd, CostEstimateParams{
		Provider:     "aws",
		ResourceType: hclInstanceType,
		Region:       "us-east-1",
		Properties:   []string{"instanceType=t3.micro"},
		Output:       "json",
		openPlugins: func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
			return clients, func() {}, nil
		},
	}, &config.Config{SpecDir: t.TempDir()})

	require.NoError(t, err, out.String())
	assert.Contains(t, out.String(), nativeInstanceType)
}

func TestInteractiveSingleResourceEstimate_ResolvesHCLType(t *testing.T) {
	t.Parallel()

	clients := []*pluginhost.Client{nativeOnlyClient(&nativeOnlyPricer{})}
	eng := engine.New(clients, nil)
	raw := buildResourceFromParams("aws", hclInstanceType, "us-east-1")

	target := prepareInteractiveEstimateTarget(t.Context(), &cobra.Command{}, eng, clients, raw, nil)
	require.NotNil(t, target)
	assert.Equal(t, nativeInstanceType, target.Type)

	model := newInteractiveEstimateModel(t.Context(), eng, target)
	require.NotNil(t, model)
	require.NotNil(t, model.GetResult())
	require.NotNil(t, model.GetResult().Baseline)
	assert.InDelta(t, 7.5, model.GetResult().Baseline.Monthly, 1e-9)
}
