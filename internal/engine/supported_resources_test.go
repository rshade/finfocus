// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

// Not parallel: AWS_REGION is set to a region outside the hint, so the case
// with no region fails if the hint is judged by the shell's region.
func TestSupportedResources_SkipsSupportsAndSurfacesNote(t *testing.T) {
	t.Setenv("AWS_REGION", "ap-southeast-2")

	ec2OnlyMeta := &proto.PluginMetadata{
		SupportedProviders: []string{"aws"},
		SupportedResources: map[string]*pbc.ProviderResources{
			"aws": {
				ResourceTypes: []string{"aws:ec2/*"},
				Regions:       []string{"us-east-1"},
				BillingModes:  []string{"per_hour"},
			},
		},
	}

	tests := []struct {
		name         string
		meta         *proto.PluginMetadata
		resource     ResourceDescriptor
		wantSupports bool
		wantNote     string
	}{
		{
			name: "s3 bucket skipped without calling Supports",
			meta: ec2OnlyMeta,
			resource: ResourceDescriptor{
				Type:       "aws:s3/bucket:Bucket",
				ID:         "bucket-1",
				Provider:   "aws",
				Properties: map[string]any{"region": "us-east-1"},
			},
			wantSupports: false,
			wantNote:     noteNoPricingInfo + " (declined by aws-ec2: " + pluginhost.SupportedResourcesSkipReason + ")",
		},
		{
			name: "ec2 instance matching region and billing mode calls Supports",
			meta: ec2OnlyMeta,
			resource: ResourceDescriptor{
				Type:       "aws:ec2/instance:Instance",
				ID:         "i-1",
				Provider:   "aws",
				Properties: map[string]any{"region": "us-east-1", "billing_mode": "per_hour"},
			},
			wantSupports: true,
		},
		{
			name: "region mismatch skips Supports and records reason",
			meta: ec2OnlyMeta,
			resource: ResourceDescriptor{
				Type:       "aws:ec2/instance:Instance",
				ID:         "i-2",
				Provider:   "aws",
				Properties: map[string]any{"region": "eu-west-1"},
			},
			wantSupports: false,
			wantNote:     noteNoPricingInfo + " (declined by aws-ec2: " + pluginhost.SupportedResourcesSkipReason + ")",
		},
		{
			name: "omitted region and billing mode calls Supports",
			meta: ec2OnlyMeta,
			resource: ResourceDescriptor{
				Type:     "aws:ec2/instance:Instance",
				ID:       "i-3",
				Provider: "aws",
			},
			wantSupports: true,
		},
		{
			name: "region unknown until apply calls Supports",
			meta: ec2OnlyMeta,
			resource: ResourceDescriptor{
				Type:       "aws:ec2/instance:Instance",
				ID:         "i-6",
				Provider:   "aws",
				Properties: map[string]any{"region": proto.UnknownPulumiValue},
			},
			wantSupports: true,
		},
		{
			name: "billing mode mismatch skips Supports and records reason",
			meta: ec2OnlyMeta,
			resource: ResourceDescriptor{
				Type:       "aws:ec2/instance:Instance",
				ID:         "i-4",
				Provider:   "aws",
				Properties: map[string]any{"region": "us-east-1", "billingMode": "spot"},
			},
			wantSupports: false,
			wantNote:     noteNoPricingInfo + " (declined by aws-ec2: " + pluginhost.SupportedResourcesSkipReason + ")",
		},
		{
			name: "non-manifest billing mode does not skip Supports",
			meta: ec2OnlyMeta,
			resource: ResourceDescriptor{
				Type:       "aws:ec2/instance:Instance",
				ID:         "i-5",
				Provider:   "aws",
				Properties: map[string]any{"region": "us-east-1", "billingMode": "PAY_PER_REQUEST"},
			},
			wantSupports: true,
		},
		{
			name: "no supported_resources map calls Supports",
			meta: &proto.PluginMetadata{
				SupportedProviders: []string{"aws"},
			},
			resource: ResourceDescriptor{
				Type:     "aws:s3/bucket:Bucket",
				ID:       "bucket-2",
				Provider: "aws",
			},
			wantSupports: true,
		},
		{
			name: "no key for cloud calls Supports",
			meta: &proto.PluginMetadata{
				SupportedProviders: []string{"aws", "gcp"},
				SupportedResources: map[string]*pbc.ProviderResources{
					"gcp": {ResourceTypes: []string{"gcp:compute/*"}},
				},
			},
			resource: ResourceDescriptor{
				Type:     "aws:s3/bucket:Bucket",
				ID:       "bucket-3",
				Provider: "aws",
			},
			wantSupports: true,
		},
	}

	//nolint:paralleltest // The parent sets AWS_REGION, so its cases stay sequential.
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			api := newCallClient(false, "not priced")
			client := clientWithMeta("aws-ec2", tc.meta, api)
			e := New([]*pluginhost.Client{client}, nil)

			results, err := e.GetProjectedCost(context.Background(), []ResourceDescriptor{tc.resource})
			require.NoError(t, err)
			require.Len(t, results, 1)

			supports, _, _, _ := api.counts()
			if tc.wantSupports {
				assert.Positive(t, supports, "expected Supports to be called")
			} else {
				assert.Zero(t, supports, "expected Supports not to be called")
				assert.Equal(t, tc.wantNote, results[0].Notes)
				for _, format := range []OutputFormat{OutputTable, OutputJSON} {
					var out bytes.Buffer
					require.NoError(t, RenderResults(&out, format, results))
					assert.Contains(t, out.String(), "declined by aws-ec2", format)
				}
			}
		})
	}
}

// excludedRouter routes to one plugin only, as a routing config does.
type excludedRouter struct{ client *pluginhost.Client }

func (r excludedRouter) SelectPlugins(context.Context, ResourceDescriptor, string) []PluginMatch {
	return []PluginMatch{{Client: r.client}}
}

func (excludedRouter) ShouldFallback(string) bool { return true }

func TestSupportedResources_HintDoesNotOpenTheRoute(t *testing.T) {
	t.Parallel()

	hinted := newCallClient(false, "not priced")
	routed := clientWithMeta("aws-ec2", &proto.PluginMetadata{
		SupportedProviders: []string{"aws"},
		SupportedResources: map[string]*pbc.ProviderResources{"aws": {ResourceTypes: []string{"aws:ec2/*"}}},
	}, hinted)
	other := newCallClient(true, "")
	excluded := clientWithMeta("excluded", &proto.PluginMetadata{SupportedProviders: []string{"aws"}}, other)
	e := New([]*pluginhost.Client{routed, excluded}, nil).WithRouter(excludedRouter{client: routed})

	_, err := e.GetProjectedCost(context.Background(), []ResourceDescriptor{
		{Type: "aws:s3/bucket:Bucket", ID: "b", Provider: "aws"},
	})
	require.NoError(t, err)

	supports, _, _, _ := other.counts()
	assert.Zero(t, supports, "a hint miss must not offer the resource to a plugin the router excluded")
}

func TestSupportedResources_DecideOnlyPriceLookups(t *testing.T) {
	t.Parallel()

	client := clientWithMeta("s3-only", &proto.PluginMetadata{
		SupportedProviders: []string{"aws"},
		Capabilities:       []string{capabilityCarbon, capabilityRecommendations, "projected_costs"},
		SupportedResources: map[string]*pbc.ProviderResources{"aws": {ResourceTypes: []string{"aws:s3/*"}}},
	}, newCallClient(true, ""))
	for feature, wantAsked := range map[string]bool{
		carbonFeature: true, recommendationsFeature: true, "ProjectedCosts": false,
	} {
		matches, declines := New([]*pluginhost.Client{client}, nil).filterUnsupportedPlugins(
			context.Background(), []PluginMatch{{Client: client}},
			ResourceDescriptor{Type: "aws:ec2/instance:Instance", ID: "i", Provider: "aws"}, feature)
		assert.Equal(t, wantAsked, len(matches) == 1, feature)
		assert.Equal(t, wantAsked, len(declines) == 0, feature)
	}
}

func TestExtractManifestBillingMode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		props map[string]any
		want  string
	}{
		{name: "nil props", props: nil, want: ""},
		{name: "snake_case valid", props: map[string]any{"billing_mode": "spot"}, want: "spot"},
		{name: "camelCase valid", props: map[string]any{"billingMode": "per_hour"}, want: "per_hour"},
		{
			name:  "snake_case takes precedence",
			props: map[string]any{"billing_mode": "reserved", "billingMode": "spot"},
			want:  "reserved",
		},
		{name: "non-manifest DynamoDB mode ignored", props: map[string]any{"billingMode": "PAY_PER_REQUEST"}, want: ""},
		{name: "non-string ignored", props: map[string]any{"billing_mode": 42}, want: ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, extractManifestBillingMode(tc.props))
		})
	}
}
