package analyzer

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"

	"github.com/rshade/finfocus/internal/engine"
)

type recordingCalculator struct {
	mockCostCalculator

	costTypes []string
	recTypes  []string
}

func (c *recordingCalculator) GetProjectedCost(
	ctx context.Context, resources []engine.ResourceDescriptor,
) ([]engine.CostResult, error) {
	for _, resource := range resources {
		c.costTypes = append(c.costTypes, resource.Type)
	}
	return c.mockCostCalculator.GetProjectedCost(ctx, resources)
}

func (c *recordingCalculator) GetRecommendationsForResources(
	ctx context.Context, resources []engine.ResourceDescriptor,
) (*engine.RecommendationsResult, error) {
	for _, resource := range resources {
		c.recTypes = append(c.recTypes, resource.Type)
	}
	return c.mockCostCalculator.GetRecommendationsForResources(ctx, resources)
}

func nativeTypeResolver(calls *int) TypeResolver {
	return func(_ context.Context, resources []engine.ResourceDescriptor) []engine.ResourceDescriptor {
		*calls++
		out := make([]engine.ResourceDescriptor, len(resources))
		copy(out, resources)
		for i := range out {
			if out[i].Type == "aws:index/instance:Instance" {
				out[i].Type = "aws:ec2/instance:Instance"
			}
		}
		return out
	}
}

func TestAnalyze_ResolvesBridgedTypeBeforePricing(t *testing.T) {
	t.Parallel()

	calc := &recordingCalculator{}
	var calls int
	server := NewServer(calc, "1.0.0").WithTypeResolver(nativeTypeResolver(&calls))

	_, err := server.Analyze(context.Background(), &pulumirpc.AnalyzeRequest{
		Type: "aws:index/instance:Instance",
		Urn:  "urn:pulumi:dev::app::aws:index/instance:Instance::web",
	})

	require.NoError(t, err)
	assert.Equal(t, 1, calls)
	assert.Equal(t, []string{"aws:ec2/instance:Instance"}, calc.costTypes)
	assert.Equal(t, []string{"aws:ec2/instance:Instance"}, calc.recTypes)
}

func TestAnalyze_WithoutResolverKeepsTheRequestType(t *testing.T) {
	t.Parallel()

	calc := &recordingCalculator{}
	server := NewServer(calc, "1.0.0")

	_, err := server.Analyze(context.Background(), &pulumirpc.AnalyzeRequest{
		Type: "aws:index/instance:Instance",
		Urn:  "urn:pulumi:dev::app::aws:index/instance:Instance::web",
	})

	require.NoError(t, err)
	assert.Equal(t, []string{"aws:index/instance:Instance"}, calc.costTypes)
}

func TestAnalyze_InternalTypesNeverReachTheResolver(t *testing.T) {
	t.Parallel()

	calc := &recordingCalculator{}
	var calls int
	server := NewServer(calc, "1.0.0").WithTypeResolver(nativeTypeResolver(&calls))

	_, err := server.Analyze(context.Background(), &pulumirpc.AnalyzeRequest{
		Type: "pulumi:providers:aws",
		Urn:  "urn:pulumi:dev::app::pulumi:providers:aws::default",
	})

	require.NoError(t, err)
	assert.Zero(t, calls)
	assert.Empty(t, calc.costTypes)
}
