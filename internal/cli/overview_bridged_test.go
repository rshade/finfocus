package cli

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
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
