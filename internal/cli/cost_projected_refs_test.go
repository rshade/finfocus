package cli

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
)

func TestApplyProjectedFiltersKeepsReferenceTags(t *testing.T) {
	t.Parallel()
	const templateURN = "urn:pulumi:dev::p::aws:ec2/launchTemplate:LaunchTemplate::lt"
	resources := []engine.ResourceDescriptor{
		{
			Type: "aws:autoscaling/group:Group", ID: "urn:pulumi:dev::p::aws:autoscaling/group:Group::asg",
			Provider: "aws", Properties: map[string]any{"region": "us-east-1"},
			Refs: map[string][]string{"launchTemplate": {templateURN}},
		},
		{
			Type: "aws:ec2/launchTemplate:LaunchTemplate", ID: templateURN, Provider: "aws",
			Properties: map[string]any{"instanceType": "p5.48xlarge", "region": "us-east-1"},
		},
	}

	filtered, err := applyProjectedFilters(
		context.Background(), costProjectedParams{filter: []string{"type=aws:autoscaling/group:Group"}}, nil, resources,
	)
	require.NoError(t, err)
	require.Len(t, filtered, 1)
	carryInventoryRefs(context.Background(), nil, nil, resources, filtered)
	require.NotNil(t, filtered[0].Resolved)
	assert.Equal(t, "p5.48xlarge", filtered[0].Resolved.Plan["ref.launchTemplate.sku"])
}

func bridgedRefInventory() []engine.ResourceDescriptor {
	const templateURN = "urn:pulumi:dev::p::aws:index/launchTemplate:LaunchTemplate::lt"
	return []engine.ResourceDescriptor{
		{
			Type: "aws:index/autoscalingGroup:AutoscalingGroup", ID: "urn:pulumi:dev::p::group::asg",
			Provider: "aws", Properties: map[string]any{"region": "us-east-1"},
			Refs: map[string][]string{"launchTemplate": {templateURN}},
		},
		{
			Type: "aws:index/launchTemplate:LaunchTemplate", ID: templateURN, Provider: "aws",
			Properties: map[string]any{"instance_type": "p5.48xlarge", "region": "us-east-1"},
		},
	}
}

func bridgedRefClients() []*pluginhost.Client {
	stub := &stubResolverClient{resp: &pbc.ResolveResourceTypesResponse{
		Mappings: map[string]*pbc.ResourceTypeMapping{
			"aws_launch_template": {
				PulumiToken:      "aws:ec2/launchTemplate:LaunchTemplate",
				Supported:        true,
				PropertyMappings: map[string]string{"instance_type": "instanceType"},
			},
		},
	}}
	return []*pluginhost.Client{newResolverTestClient(true, stub)}
}

func TestProjectedRefsResolveAfterTypeResolution(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	all := bridgedRefInventory()

	filtered, err := applyProjectedFilters(
		ctx, costProjectedParams{filter: []string{"type=aws:index/autoscalingGroup:AutoscalingGroup"}}, nil, all,
	)
	require.NoError(t, err)
	require.Len(t, filtered, 1)
	carryInventoryRefs(ctx, bridgedRefClients(), nil, all, filtered)

	require.NotNil(t, filtered[0].Resolved)
	tags := filtered[0].Resolved.Plan
	assert.Equal(t, "p5.48xlarge", tags["ref.launchTemplate.sku"])
	assert.Equal(t, "aws:ec2/launchTemplate:LaunchTemplate", tags["ref.launchTemplate.type"])
}
