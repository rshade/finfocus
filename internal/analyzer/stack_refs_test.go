package analyzer

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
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

// unchangedRefPricingCalculator returns the same monthly price with or without
// ref.* tags. The tagged pass uses the engine's cache-hit adapter, and
// recommendations are attached only by Analyze, not by this second price.
type unchangedRefPricingCalculator struct {
	mu    sync.Mutex
	calls [][]engine.ResourceDescriptor
}

func (c *unchangedRefPricingCalculator) GetProjectedCost(
	_ context.Context, resources []engine.ResourceDescriptor,
) ([]engine.CostResult, error) {
	c.mu.Lock()
	c.calls = append(c.calls, resources)
	c.mu.Unlock()
	out := make([]engine.CostResult, 0, len(resources))
	for _, resource := range resources {
		adapter := "aws-public"
		if _, ok := resource.Properties["ref.launchTemplate.urn"]; ok {
			adapter += " (cached)"
		}
		out = append(out, engine.CostResult{
			ResourceType: resource.Type,
			ResourceID:   resource.ID,
			Currency:     "USD",
			Monthly:      10,
			Adapter:      adapter,
		})
	}
	return out, nil
}

func (c *unchangedRefPricingCalculator) GetRecommendationsForResources(
	_ context.Context, _ []engine.ResourceDescriptor,
) (*engine.RecommendationsResult, error) {
	return &engine.RecommendationsResult{
		Recommendations: []engine.Recommendation{{
			ResourceID:       "asg",
			Type:             "Right-sizing",
			Description:      "Switch to a smaller instance",
			EstimatedSavings: 4,
			Currency:         "USD",
		}},
	}, nil
}

func TestAnalyzeStackSkipsUnchangedCostLine(t *testing.T) {
	t.Parallel()
	group := stackResource(t, stackGroupURN, "aws:autoscaling/group:Group",
		map[string]any{"desiredCapacity": 2, "region": "us-east-1"},
		map[string][]string{"launchTemplate": {stackTemplateURN}})
	template := stackResource(t, stackTemplateURN, "aws:ec2/launchTemplate:LaunchTemplate",
		map[string]any{"instanceType": "p5.48xlarge", "region": "us-east-1"}, nil)

	calc := &unchangedRefPricingCalculator{}
	dir := t.TempDir()
	server := NewServer(calc, "0.1.0").WithSummaryDir(dir)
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

	assert.Empty(t, costLines(resp.GetDiagnostics(), stackGroupURN),
		"an equal repriced cost does not print a second line")
	summary := resp.GetDiagnostics()[0].GetMessage()
	assert.Contains(t, summary, "$20.00")
	assert.Contains(t, summary, "2 resources analyzed")
	assert.Contains(t, summary, "1 recommendations")

	last := calc.calls[len(calc.calls)-1]
	require.Len(t, last, 1)
	assert.Equal(t, stackTemplateURN, last[0].Properties["ref.launchTemplate.urn"])

	data, readErr := os.ReadFile(filepath.Join(dir, costSummaryFilename))
	require.NoError(t, readErr)
	var written CostSummary
	require.NoError(t, json.Unmarshal(data, &written))
	assert.Equal(t, 2, written.ResourceCount)
	assert.InDelta(t, 20, written.TotalMonthlyCost, 1e-9)
	var groupCost ResourceCost
	var found bool
	for _, resource := range written.Resources {
		if resource.Name == "asg" {
			groupCost = resource
			found = true
		}
	}
	require.True(t, found)
	assert.Equal(t, "aws-public (cached)", groupCost.Adapter, "the summary keeps the repriced cost")
}

// notesRefPricingCalculator keeps the group's monthly cost at zero. The tagged
// pass changes only the notes, which are the line a reader sees for a $0 cost.
type notesRefPricingCalculator struct {
	mu    sync.Mutex
	calls [][]engine.ResourceDescriptor
}

func (c *notesRefPricingCalculator) GetProjectedCost(
	_ context.Context, resources []engine.ResourceDescriptor,
) ([]engine.CostResult, error) {
	c.mu.Lock()
	c.calls = append(c.calls, resources)
	c.mu.Unlock()
	out := make([]engine.CostResult, 0, len(resources))
	for _, resource := range resources {
		cost := engine.CostResult{
			ResourceType: resource.Type,
			ResourceID:   resource.ID,
			Currency:     "USD",
			Monthly:      10,
			Adapter:      "aws-public",
		}
		if resource.ID == "asg" {
			cost.Monthly = 0
			cost.Notes = "no direct charge"
			if _, ok := resource.Properties["ref.launchTemplate.urn"]; ok {
				cost.Notes = "instance type comes from the launch template"
			}
		}
		out = append(out, cost)
	}
	return out, nil
}

func (c *notesRefPricingCalculator) GetRecommendationsForResources(
	_ context.Context, _ []engine.ResourceDescriptor,
) (*engine.RecommendationsResult, error) {
	return &engine.RecommendationsResult{}, nil
}

func TestAnalyzeStackPrintsCostLineWhenNotesChange(t *testing.T) {
	t.Parallel()
	group := stackResource(t, stackGroupURN, "aws:autoscaling/group:Group",
		map[string]any{"desiredCapacity": 2, "region": "us-east-1"},
		map[string][]string{"launchTemplate": {stackTemplateURN}})
	template := stackResource(t, stackTemplateURN, "aws:ec2/launchTemplate:LaunchTemplate",
		map[string]any{"instanceType": "p5.48xlarge", "region": "us-east-1"}, nil)

	calc := &notesRefPricingCalculator{}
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

	corrected := costLines(resp.GetDiagnostics(), stackGroupURN)
	require.Len(t, corrected, 1)
	assert.Equal(t, "instance type comes from the launch template", corrected[0])
	assert.Contains(t, resp.GetDiagnostics()[0].GetMessage(), "$10.00")
	assert.Contains(t, resp.GetDiagnostics()[0].GetMessage(), "2 resources analyzed")

	last := calc.calls[len(calc.calls)-1]
	require.Len(t, last, 1)
	assert.Equal(t, stackTemplateURN, last[0].Properties["ref.launchTemplate.urn"])
}

func TestAnalyzeStackPrintsCostLineWithoutCachedCost(t *testing.T) {
	t.Parallel()
	group := stackResource(t, stackGroupURN, "aws:autoscaling/group:Group",
		map[string]any{"desiredCapacity": 2, "region": "us-east-1"},
		map[string][]string{"launchTemplate": {stackTemplateURN}})
	template := stackResource(t, stackTemplateURN, "aws:ec2/launchTemplate:LaunchTemplate",
		map[string]any{"instanceType": "p5.48xlarge", "region": "us-east-1"}, nil)

	calc := &refPricingCalculator{}
	server := NewServer(calc, "0.1.0")
	resp, err := server.AnalyzeStack(context.Background(), &pulumirpc.AnalyzeStackRequest{
		Resources: []*pulumirpc.AnalyzerResource{template, group},
	})
	require.NoError(t, err)

	corrected := costLines(resp.GetDiagnostics(), stackGroupURN)
	require.Len(t, corrected, 1, "a repriced resource with no earlier cost line is still printed")
	assert.Contains(t, corrected[0], "80358")
	assert.Contains(t, resp.GetDiagnostics()[0].GetMessage(), "$80358.00")
	assert.Contains(t, resp.GetDiagnostics()[0].GetMessage(), "1 resources analyzed")
}

func TestReplaceCachedCostPrintsAnEmptyFirstCost(t *testing.T) {
	t.Parallel()
	server := NewServer(&mockCostCalculator{}, "0.1.0")

	assert.NotNil(t, server.replaceCachedCost(stackGroupURN, engine.CostResult{}),
		"no earlier line was printed, so the same text as an empty cost is not a repeat")
	assert.Nil(t, server.replaceCachedCost(stackGroupURN, engine.CostResult{}))
}

// sharedNameCalculator prices the template at 20, and the group at 10 until its
// ref.* tags raise it to the template's price.
type sharedNameCalculator struct {
	mockCostCalculator
}

func (c *sharedNameCalculator) GetProjectedCost(
	_ context.Context, resources []engine.ResourceDescriptor,
) ([]engine.CostResult, error) {
	out := make([]engine.CostResult, 0, len(resources))
	for _, resource := range resources {
		monthly := 20.0
		_, tagged := resource.Properties["ref.launchTemplate.urn"]
		if resource.Type == "aws:autoscaling/group:Group" && !tagged {
			monthly = 10
		}
		out = append(out, engine.CostResult{
			ResourceType: resource.Type, ResourceID: resource.ID, Currency: "USD", Monthly: monthly,
		})
	}
	return out, nil
}

func TestAnalyzeStackKeepsResourcesThatShareAName(t *testing.T) {
	t.Parallel()
	const (
		groupURN    = "urn:pulumi:dev::p::aws:autoscaling/group:Group::web"
		templateURN = "urn:pulumi:dev::p::aws:ec2/launchTemplate:LaunchTemplate::web"
	)
	group := stackResource(t, groupURN, "aws:autoscaling/group:Group",
		map[string]any{"region": "us-east-1"}, map[string][]string{"launchTemplate": {templateURN}})
	template := stackResource(t, templateURN, "aws:ec2/launchTemplate:LaunchTemplate",
		map[string]any{"region": "us-east-1"}, nil)

	server := NewServer(&sharedNameCalculator{}, "0.1.0")
	for _, resource := range []*pulumirpc.AnalyzerResource{group, template} {
		_, err := server.Analyze(context.Background(), &pulumirpc.AnalyzeRequest{
			Type: resource.GetType(), Urn: resource.GetUrn(), Properties: resource.GetProperties(),
		})
		require.NoError(t, err)
	}

	resp, err := server.AnalyzeStack(context.Background(), &pulumirpc.AnalyzeStackRequest{
		Resources: []*pulumirpc.AnalyzerResource{group, template},
	})
	require.NoError(t, err)

	corrected := costLines(resp.GetDiagnostics(), groupURN)
	require.Len(t, corrected, 1, "the group is compared with its own first cost, not the template's")
	assert.Contains(t, corrected[0], "$20.00")
	assert.Contains(t, resp.GetDiagnostics()[0].GetMessage(), "$40.00 USD (2 resources analyzed)")
}

func costLines(diags []*pulumirpc.AnalyzeDiagnostic, urn string) []string {
	var lines []string
	for _, diag := range diags {
		if diag.GetUrn() == urn {
			lines = append(lines, diag.GetMessage())
		}
	}
	return lines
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
