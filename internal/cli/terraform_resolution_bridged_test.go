package cli

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

type capturingResolverClient struct {
	proto.CostSourceClient

	requests []*pbc.ResolveResourceTypesRequest
	mappings map[string]*pbc.ResourceTypeMapping
}

func (c *capturingResolverClient) ResolveResourceTypes(
	_ context.Context, req *pbc.ResolveResourceTypesRequest, _ ...grpc.CallOption,
) (*pbc.ResolveResourceTypesResponse, error) {
	c.requests = append(c.requests, req)
	return &pbc.ResolveResourceTypesResponse{Mappings: c.mappings}, nil
}

func nativeAWSMappings() map[string]*pbc.ResourceTypeMapping {
	return map[string]*pbc.ResourceTypeMapping{
		"aws_ebs_volume":     {PulumiToken: "aws:ebs/volume:Volume", Supported: true},
		"aws_dynamodb_table": {PulumiToken: "aws:dynamodb/table:Table", Supported: true},
		"aws_instance":       {PulumiToken: "aws:ec2/instance:Instance", Supported: true},
	}
}

func bridgedDescriptors() []engine.ResourceDescriptor {
	return []engine.ResourceDescriptor{
		{Type: "aws:index/ebsVolume:EbsVolume", ID: "vol", Provider: "aws",
			Properties: map[string]interface{}{"size": 8, "type": "gp3"}},
		{Type: "aws:index/dynamodbTable:DynamodbTable", ID: "tbl", Provider: "aws",
			Properties: map[string]interface{}{"billingMode": "PAY_PER_REQUEST"}},
	}
}

func TestResolveResourceTypes_BridgedHCLTokensResolveToNative(t *testing.T) {
	t.Parallel()

	api := &capturingResolverClient{mappings: nativeAWSMappings()}
	client := newResolverTestClient(true, api)
	in := bridgedDescriptors()

	got := resolveResourceTypes(context.Background(), []*pluginhost.Client{client}, nil, in)

	require.Len(t, got, 2)
	assert.Equal(t, "aws:ebs/volume:Volume", got[0].Type)
	assert.Equal(t, "aws:dynamodb/table:Table", got[1].Type)
	assert.Equal(t, "vol", got[0].ID)
	assert.Equal(t, in[0].Properties, got[0].Properties)

	require.Len(t, api.requests, 1)
	assert.Equal(t, pbc.SourceFormat_SOURCE_FORMAT_TERRAFORM, api.requests[0].GetSourceFormat())
	assert.ElementsMatch(t, []string{"aws_ebs_volume", "aws_dynamodb_table"}, api.requests[0].GetSourceTypes())

	assert.Equal(t, "aws:index/ebsVolume:EbsVolume", in[0].Type, "the input slice is not mutated")
}

func TestResolveResourceTypes_UnresolvedBridgedTokenIsKept(t *testing.T) {
	t.Parallel()

	api := &capturingResolverClient{mappings: map[string]*pbc.ResourceTypeMapping{}}
	client := newResolverTestClient(true, api)

	got := resolveResourceTypes(context.Background(), []*pluginhost.Client{client}, nil, bridgedDescriptors())

	assert.Equal(t, "aws:index/ebsVolume:EbsVolume", got[0].Type)
	assert.Equal(t, "aws:index/dynamodbTable:DynamodbTable", got[1].Type)
}

func TestResolveResourceTypes_NativeTokensNeverReachThePlugin(t *testing.T) {
	t.Parallel()

	api := &capturingResolverClient{mappings: nativeAWSMappings()}
	client := newResolverTestClient(true, api)
	native := []engine.ResourceDescriptor{
		{Type: "aws:ec2/instance:Instance", ID: "web", Provider: "aws"},
		{Type: "aws:index:Provider", ID: "default", Provider: "aws"},
	}

	got := resolveResourceTypes(context.Background(), []*pluginhost.Client{client}, nil, native)

	assert.Equal(t, native, got)
	assert.Empty(t, api.requests, "native tokens must not cost an RPC")
}

func TestResolveResourceTypes_BridgedAndTerraformShareOneRequest(t *testing.T) {
	t.Parallel()

	api := &capturingResolverClient{mappings: nativeAWSMappings()}
	client := newResolverTestClient(true, api)
	mixed := []engine.ResourceDescriptor{
		{Type: "aws_instance", ID: "aws_instance.web", Provider: "aws"},
		{Type: "aws:index/instance:Instance", ID: "web", Provider: "aws"},
		{Type: "aws:ebs/volume:Volume", ID: "native", Provider: "aws"},
	}

	got := resolveResourceTypes(context.Background(), []*pluginhost.Client{client}, nil, mixed)

	assert.Equal(t, "aws:ec2/instance:Instance", got[0].Type)
	assert.Equal(t, "aws:ec2/instance:Instance", got[1].Type)
	assert.Equal(t, "aws:ebs/volume:Volume", got[2].Type)
	require.Len(t, api.requests, 1)
	assert.Equal(t, []string{"aws_instance"}, api.requests[0].GetSourceTypes(),
		"the same Terraform name from both spellings is asked once")
}

func TestResolveResourceTypes_BridgedTokenWithoutCapabilityIsKept(t *testing.T) {
	t.Parallel()

	api := &capturingResolverClient{mappings: nativeAWSMappings()}
	client := newResolverTestClient(false, api)

	got := resolveResourceTypes(context.Background(), []*pluginhost.Client{client}, nil, bridgedDescriptors())

	assert.Equal(t, "aws:index/ebsVolume:EbsVolume", got[0].Type)
	assert.Empty(t, api.requests)
}

func TestAnalyzerTypeResolver_ResolvesBridgedDescriptors(t *testing.T) {
	t.Parallel()

	api := &capturingResolverClient{mappings: nativeAWSMappings()}
	resolve := analyzerTypeResolver([]*pluginhost.Client{newResolverTestClient(true, api)})
	in := []engine.ResourceDescriptor{
		{Type: "aws:index/instance:Instance", ID: "web", Provider: "aws"},
	}

	got := resolve(context.Background(), in)

	require.Len(t, got, 1)
	assert.Equal(t, "aws:ec2/instance:Instance", got[0].Type)
	assert.Equal(t, "aws:index/instance:Instance", in[0].Type, "the input is not mutated")
	assert.Equal(t, []string{"aws_instance"}, api.requests[0].GetSourceTypes())
}

type deadlineRecordingClient struct {
	proto.CostSourceClient

	deadline time.Time
	bounded  bool
}

func (c *deadlineRecordingClient) ResolveResourceTypes(
	ctx context.Context, _ *pbc.ResolveResourceTypesRequest, _ ...grpc.CallOption,
) (*pbc.ResolveResourceTypesResponse, error) {
	c.deadline, c.bounded = ctx.Deadline()
	return nil, context.DeadlineExceeded
}

func TestResolveResourceTypes_BoundsTheRPCAndKeepsRawTypeOnFailure(t *testing.T) {
	t.Parallel()

	api := &deadlineRecordingClient{}
	client := newResolverTestClient(true, api)
	in := bridgedDescriptors()

	start := time.Now()
	got := resolveResourceTypes(context.Background(), []*pluginhost.Client{client}, nil, in)

	require.True(t, api.bounded, "the RPC must run under a deadline")
	assert.WithinDuration(t, start.Add(resolveResourceTypesTimeout), api.deadline, time.Second)
	require.Len(t, got, 2)
	assert.Equal(t, "aws:index/ebsVolume:EbsVolume", got[0].Type)
	assert.Equal(t, "aws:index/dynamodbTable:DynamodbTable", got[1].Type)
}
