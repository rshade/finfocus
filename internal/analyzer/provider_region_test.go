package analyzer

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/proto"
)

type propertyRecordingCalculator struct {
	mockCostCalculator

	costProps []map[string]any
	recProps  []map[string]any
}

func (c *propertyRecordingCalculator) GetProjectedCost(
	ctx context.Context, resources []engine.ResourceDescriptor,
) ([]engine.CostResult, error) {
	for _, resource := range resources {
		c.costProps = append(c.costProps, resource.Properties)
	}
	return c.mockCostCalculator.GetProjectedCost(ctx, resources)
}

func (c *propertyRecordingCalculator) GetRecommendationsForResources(
	ctx context.Context, resources []engine.ResourceDescriptor,
) (*engine.RecommendationsResult, error) {
	for _, resource := range resources {
		c.recProps = append(c.recProps, resource.Properties)
	}
	return c.mockCostCalculator.GetRecommendationsForResources(ctx, resources)
}

func analyzerProvider(t *testing.T, providerType string, props map[string]any) *pulumirpc.AnalyzerProviderResource {
	t.Helper()
	properties, err := structpb.NewStruct(props)
	require.NoError(t, err)
	return &pulumirpc.AnalyzerProviderResource{
		Type:       providerType,
		Urn:        "urn:pulumi:dev::app::" + providerType + "::default_6_75_0",
		Name:       "default_6_75_0",
		Properties: properties,
	}
}

// providerRegionCases cover what the Pulumi engine sends as a provider's
// properties: it marshals them with KeepSecrets and KeepUnknowns, so a secret
// arrives as a signature envelope and an unknown as the sentinel string.
func providerRegionCases() []struct {
	name         string
	resourceType string
	providerType string
	providerProp map[string]any
	want         string
} {
	return []struct {
		name         string
		resourceType string
		providerType string
		providerProp map[string]any
		want         string
	}{
		{
			name:         "bridged default provider region",
			resourceType: "aws:index/instance:Instance",
			providerType: "pulumi:providers:aws",
			providerProp: map[string]any{"region": "us-east-1", "version": "6.75.0"},
			want:         "us-east-1",
		},
		{
			name:         "aws-native provider region",
			resourceType: "aws-native:ec2:Instance",
			providerType: "pulumi:providers:aws-native",
			providerProp: map[string]any{"region": "eu-west-1"},
			want:         "eu-west-1",
		},
		{
			name:         "secret provider region",
			resourceType: "aws:index/instance:Instance",
			providerType: "pulumi:providers:aws",
			providerProp: map[string]any{"region": map[string]any{
				"4dabf18193072939515e22adb298388d": "1b47061264138c4ac30d75fd1eb44270",
				"value":                            "us-east-1",
			}},
		},
		{
			name:         "unknown provider region",
			resourceType: "aws:index/instance:Instance",
			providerType: "pulumi:providers:aws",
			providerProp: map[string]any{"region": proto.UnknownPulumiValue},
		},
		{
			name:         "provider without region",
			resourceType: "aws:index/instance:Instance",
			providerType: "pulumi:providers:aws",
			providerProp: map[string]any{"version": "6.75.0"},
		},
		{
			name:         "non-AWS provider",
			resourceType: "gcp:compute/instance:Instance",
			providerType: "pulumi:providers:gcp",
			providerProp: map[string]any{"region": "us-central1"},
		},
	}
}

func TestAnalyze_AddsTheProviderRegion(t *testing.T) {
	t.Parallel()

	for _, tc := range providerRegionCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			calc := &propertyRecordingCalculator{}
			var calls int
			server := NewServer(calc, "1.0.0").WithTypeResolver(nativeTypeResolver(&calls))

			_, err := server.Analyze(context.Background(), &pulumirpc.AnalyzeRequest{
				Type:     tc.resourceType,
				Urn:      "urn:pulumi:dev::app::" + tc.resourceType + "::web",
				Provider: analyzerProvider(t, tc.providerType, tc.providerProp),
			})

			require.NoError(t, err)
			require.Len(t, calc.costProps, 1)
			require.Len(t, calc.recProps, 1)
			for _, props := range [][]map[string]any{calc.costProps, calc.recProps} {
				if tc.want == "" {
					assert.NotContains(t, props[0], proto.ProviderRegionProperty)
					continue
				}
				assert.Equal(t, tc.want, props[0][proto.ProviderRegionProperty])
			}
		})
	}
}

func TestAnalyze_WithoutProviderAddsNoRegion(t *testing.T) {
	t.Parallel()

	calc := &propertyRecordingCalculator{}
	server := NewServer(calc, "1.0.0")

	_, err := server.Analyze(context.Background(), &pulumirpc.AnalyzeRequest{
		Type: "aws:index/instance:Instance",
		Urn:  "urn:pulumi:dev::app::aws:index/instance:Instance::web",
	})

	require.NoError(t, err)
	require.Len(t, calc.costProps, 1)
	assert.NotContains(t, calc.costProps[0], proto.ProviderRegionProperty)
}

func TestMapResource_AddsTheProviderRegion(t *testing.T) {
	t.Parallel()

	for _, tc := range providerRegionCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			properties, err := structpb.NewStruct(map[string]any{"instanceType": "t3.micro"})
			require.NoError(t, err)
			desc := MapResource(&pulumirpc.AnalyzerResource{
				Type:       tc.resourceType,
				Urn:        "urn:pulumi:dev::app::" + tc.resourceType + "::web",
				Properties: properties,
				Provider:   analyzerProvider(t, tc.providerType, tc.providerProp),
			})

			assert.Equal(t, "t3.micro", desc.Properties["instanceType"])
			if tc.want == "" {
				assert.NotContains(t, desc.Properties, proto.ProviderRegionProperty)
				return
			}
			assert.Equal(t, tc.want, desc.Properties[proto.ProviderRegionProperty])
		})
	}
}
