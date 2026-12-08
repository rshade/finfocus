package analyzer

import (
	"context"
	"sync"
	"testing"

	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/rshade/finfocus/internal/engine"
)

const (
	stackGroupURN    = "urn:pulumi:dev::p::aws:autoscaling/group:Group::asg"
	stackTemplateURN = "urn:pulumi:dev::p::aws:ec2/launchTemplate:LaunchTemplate::lt"
)

type refPricingCalculator struct {
	mockCostCalculator

	mu    sync.Mutex
	calls [][]engine.ResourceDescriptor
}

func (c *refPricingCalculator) GetProjectedCost(
	_ context.Context, resources []engine.ResourceDescriptor,
) ([]engine.CostResult, error) {
	c.mu.Lock()
	c.calls = append(c.calls, resources)
	c.mu.Unlock()
	out := make([]engine.CostResult, 0, len(resources))
	for _, resource := range resources {
		monthly := 10.0
		if resource.Properties["ref.launchTemplate.sku"] == "p5.48xlarge" {
			monthly = 80358
		}
		out = append(out, engine.CostResult{
			ResourceType: resource.Type, ResourceID: resource.ID, Currency: "USD", Monthly: monthly,
		})
	}
	return out, nil
}

func stackResource(
	t *testing.T, urn, typ string, props map[string]any, deps map[string][]string,
) *pulumirpc.AnalyzerResource {
	t.Helper()
	body, err := structpb.NewStruct(props)
	require.NoError(t, err)
	resource := &pulumirpc.AnalyzerResource{
		Urn: urn, Type: typ, Properties: body,
		PropertyDependencies: map[string]*pulumirpc.AnalyzerPropertyDependencies{},
	}
	for key, urns := range deps {
		resource.PropertyDependencies[key] = &pulumirpc.AnalyzerPropertyDependencies{Urns: urns}
	}
	return resource
}

func TestAnalyzeStackRepricesReferencedResources(t *testing.T) {
	t.Parallel()
	group := stackResource(t, stackGroupURN, "aws:autoscaling/group:Group",
		map[string]any{"desiredCapacity": 2, "region": "us-east-1"},
		map[string][]string{"launchTemplate": {stackTemplateURN}})
	template := stackResource(t, stackTemplateURN, "aws:ec2/launchTemplate:LaunchTemplate",
		map[string]any{"instanceType": "p5.48xlarge", "region": "us-east-1"}, nil)

	calc := &refPricingCalculator{}
	server := NewServer(calc, "0.1.0")
	for _, resource := range []*pulumirpc.AnalyzerResource{template, group} {
		_, err := server.Analyze(context.Background(), &pulumirpc.AnalyzeRequest{
			Type: resource.GetType(), Urn: resource.GetUrn(), Properties: resource.GetProperties(),
		})
		require.NoError(t, err)
	}

	resp, err := server.AnalyzeStack(context.Background(), &pulumirpc.AnalyzeStackRequest{
		Resources: []*pulumirpc.AnalyzerResource{template, group},
	})
	require.NoError(t, err)

	var corrected []string
	for _, diag := range resp.GetDiagnostics() {
		if diag.GetPolicyName() != "" && diag.GetUrn() == stackGroupURN {
			corrected = append(corrected, diag.GetMessage())
		}
	}
	require.Len(t, corrected, 1)
	assert.Contains(t, corrected[0], "80358")
	assert.Contains(t, resp.GetDiagnostics()[0].GetMessage(), "$80368.00", "the summary uses the second price")

	last := calc.calls[len(calc.calls)-1]
	require.Len(t, last, 1)
	assert.Equal(t, "asg", last[0].ID)
	assert.Equal(t, stackTemplateURN, last[0].Properties["ref.launchTemplate.urn"])
}

func TestAnalyzeStackLeavesUnreferencedResourcesAlone(t *testing.T) {
	t.Parallel()
	template := stackResource(t, stackTemplateURN, "aws:ec2/launchTemplate:LaunchTemplate",
		map[string]any{"instanceType": "p5.48xlarge", "region": "us-east-1"}, nil)
	calc := &refPricingCalculator{}
	server := NewServer(calc, "0.1.0")
	_, err := server.Analyze(context.Background(), &pulumirpc.AnalyzeRequest{
		Type: template.GetType(), Urn: template.GetUrn(), Properties: template.GetProperties(),
	})
	require.NoError(t, err)
	before := len(calc.calls)

	resp, err := server.AnalyzeStack(context.Background(), &pulumirpc.AnalyzeStackRequest{
		Resources: []*pulumirpc.AnalyzerResource{template},
	})
	require.NoError(t, err)
	assert.Len(t, resp.GetDiagnostics(), 1)
	assert.Len(t, calc.calls, before, "nothing is priced again")
}

type failingSecondPassCalculator struct {
	refPricingCalculator
}

func (c *failingSecondPassCalculator) GetProjectedCost(
	ctx context.Context, resources []engine.ResourceDescriptor,
) ([]engine.CostResult, error) {
	if _, tagged := resources[0].Properties["ref.launchTemplate.urn"]; tagged {
		return []engine.CostResult{{
			ResourceType: resources[0].Type, ResourceID: resources[0].ID,
			Currency: "USD", Notes: "ERROR: plugin unavailable",
		}}, nil
	}
	return c.refPricingCalculator.GetProjectedCost(ctx, resources)
}

func TestAnalyzeStackKeepsFirstCostWhenRepricingFails(t *testing.T) {
	t.Parallel()
	group := stackResource(t, stackGroupURN, "aws:autoscaling/group:Group",
		map[string]any{"desiredCapacity": 2, "region": "us-east-1"},
		map[string][]string{"launchTemplate": {stackTemplateURN}})
	template := stackResource(t, stackTemplateURN, "aws:ec2/launchTemplate:LaunchTemplate",
		map[string]any{"instanceType": "p5.48xlarge", "region": "us-east-1"}, nil)
	server := NewServer(&failingSecondPassCalculator{}, "0.1.0")
	for _, resource := range []*pulumirpc.AnalyzerResource{template, group} {
		_, err := server.Analyze(context.Background(), &pulumirpc.AnalyzeRequest{
			Type: resource.GetType(), Urn: resource.GetUrn(), Properties: resource.GetProperties(),
		})
		require.NoError(t, err)
	}

	resp, err := server.AnalyzeStack(context.Background(), &pulumirpc.AnalyzeStackRequest{
		Resources: []*pulumirpc.AnalyzerResource{template, group},
	})
	require.NoError(t, err)
	require.Len(t, resp.GetDiagnostics(), 1, "no corrected diagnostic for a failed second pricing")
	assert.Contains(t, resp.GetDiagnostics()[0].GetMessage(), "$20.00 USD (2 resources analyzed)")
}
