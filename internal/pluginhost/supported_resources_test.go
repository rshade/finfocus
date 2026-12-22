// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package pluginhost

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/proto"
)

func TestPluginMetadata_CopiesSupportedResources(t *testing.T) {
	t.Parallel()

	info := &pbc.GetPluginInfoResponse{
		Name:        "aws-public",
		Version:     "1.0.0",
		SpecVersion: "0.8.7",
		Providers:   []string{"aws"},
		SupportedResources: map[string]*pbc.ProviderResources{
			"aws": {
				ResourceTypes: []string{"aws:ec2/*"},
				Regions:       []string{"us-east-1"},
				BillingModes:  []string{"per_hour"},
			},
			"gcp": nil,
		},
	}

	meta := pluginMetadata(info)
	require.NotNil(t, meta)
	require.Len(t, meta.SupportedResources, 2)
	assert.Equal(t, []string{"aws:ec2/*"}, meta.SupportedResources["aws"].GetResourceTypes())
	assert.Equal(t, []string{"us-east-1"}, meta.SupportedResources["aws"].GetRegions())
	assert.Equal(t, []string{"per_hour"}, meta.SupportedResources["aws"].GetBillingModes())
	val, exists := meta.SupportedResources["gcp"]
	assert.True(t, exists)
	assert.Nil(t, val)

	// Mutating the source response must not leak into client metadata.
	info.SupportedResources["aws"].ResourceTypes[0] = "aws:s3/*"
	info.SupportedResources["azure"] = &pbc.ProviderResources{ResourceTypes: []string{"azure:*"}}
	assert.Equal(t, []string{"aws:ec2/*"}, meta.SupportedResources["aws"].GetResourceTypes())
	assert.NotContains(t, meta.SupportedResources, "azure")
}

func TestCloneMetadata_ClonesSupportedResources(t *testing.T) {
	t.Parallel()

	orig := &proto.PluginMetadata{
		Name:               "aws-public",
		SupportedProviders: []string{"aws"},
		SupportedResources: map[string]*pbc.ProviderResources{
			"aws": {ResourceTypes: []string{"aws:ec2/*"}, Regions: []string{"us-east-1"}},
		},
	}

	cloned := cloneMetadata(orig)
	require.NotNil(t, cloned)
	orig.SupportedResources["aws"].ResourceTypes[0] = "aws:rds/*"
	orig.SupportedResources["aws"].Regions[0] = "eu-west-1"

	assert.Equal(t, []string{"aws:ec2/*"}, cloned.SupportedResources["aws"].GetResourceTypes())
	assert.Equal(t, []string{"us-east-1"}, cloned.SupportedResources["aws"].GetRegions())
}

func TestClientAdvertisesResource(t *testing.T) {
	t.Parallel()

	ec2Only := map[string]*pbc.ProviderResources{
		"aws": {
			ResourceTypes: []string{"aws:ec2/*"},
			Regions:       []string{"us-east-1", "us-west-2"},
			BillingModes:  []string{"per_hour", "on_demand"},
		},
	}

	tests := []struct {
		name         string
		client       *Client
		provider     string
		resourceType string
		region       string
		billingMode  string
		want         bool
	}{
		{
			name:         "nil client allows",
			client:       nil,
			provider:     "aws",
			resourceType: "aws:s3/bucket:Bucket",
			want:         true,
		},
		{
			name:         "nil metadata allows",
			client:       &Client{Name: "legacy"},
			provider:     "aws",
			resourceType: "aws:s3/bucket:Bucket",
			want:         true,
		},
		{
			name:         "empty map allows",
			client:       &Client{Name: "legacy", Metadata: &proto.PluginMetadata{}},
			provider:     "aws",
			resourceType: "aws:s3/bucket:Bucket",
			want:         true,
		},
		{
			name:         "missing cloud key allows",
			client:       &Client{Name: "aws-public", Metadata: &proto.PluginMetadata{SupportedResources: ec2Only}},
			provider:     "gcp",
			resourceType: "gcp:compute/instance:Instance",
			want:         true,
		},
		{
			name:         "matching type region and billing mode allows",
			client:       &Client{Name: "aws-public", Metadata: &proto.PluginMetadata{SupportedResources: ec2Only}},
			provider:     "aws",
			resourceType: "aws:ec2/instance:Instance",
			region:       "us-east-1",
			billingMode:  "per_hour",
			want:         true,
		},
		{
			name:         "non-matching resource type skips",
			client:       &Client{Name: "aws-public", Metadata: &proto.PluginMetadata{SupportedResources: ec2Only}},
			provider:     "aws",
			resourceType: "aws:s3/bucket:Bucket",
			region:       "us-east-1",
			billingMode:  "per_hour",
			want:         false,
		},
		{
			name:         "region mismatch skips",
			client:       &Client{Name: "aws-public", Metadata: &proto.PluginMetadata{SupportedResources: ec2Only}},
			provider:     "aws",
			resourceType: "aws:ec2/instance:Instance",
			region:       "eu-central-1",
			want:         false,
		},
		{
			name:         "omitted region allows",
			client:       &Client{Name: "aws-public", Metadata: &proto.PluginMetadata{SupportedResources: ec2Only}},
			provider:     "aws",
			resourceType: "aws:ec2/instance:Instance",
			want:         true,
		},
		{
			name:         "billing mode mismatch skips",
			client:       &Client{Name: "aws-public", Metadata: &proto.PluginMetadata{SupportedResources: ec2Only}},
			provider:     "aws",
			resourceType: "aws:ec2/instance:Instance",
			region:       "us-east-1",
			billingMode:  "spot",
			want:         false,
		},
		{
			name:         "omitted billing mode allows",
			client:       &Client{Name: "aws-public", Metadata: &proto.PluginMetadata{SupportedResources: ec2Only}},
			provider:     "aws",
			resourceType: "aws:ec2/instance:Instance",
			region:       "us-east-1",
			want:         true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := tc.client.AdvertisesResource(tc.provider, tc.resourceType, tc.region, tc.billingMode)
			assert.Equal(t, tc.want, got)
		})
	}
}
