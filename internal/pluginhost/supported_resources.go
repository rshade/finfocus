// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package pluginhost

import (
	pb "google.golang.org/protobuf/proto"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

// SupportedResourcesSkipReason is the decline reason recorded when a plugin's
// supported_resources hint excludes a resource's type, region, or billing mode.
const SupportedResourcesSkipReason = "plugin does not advertise this resource type/region/billing mode"

// AdvertisesResource reports whether the plugin's supported_resources hint
// allows asking Supports about this resource. It delegates to
// pluginsdk.AdvertisesResource.
//
// A nil client, no metadata, an empty supported_resources map, or a missing key
// for provider returns true. An empty region or billingMode is no hint for that
// dimension. Supports stays the final authority.
func (c *Client) AdvertisesResource(provider, resourceType, region, billingMode string) bool {
	if c == nil || c.Metadata == nil || len(c.Metadata.SupportedResources) == 0 {
		return true
	}
	return pluginsdk.AdvertisesResource(
		&pbc.GetPluginInfoResponse{SupportedResources: c.Metadata.SupportedResources},
		provider, resourceType, region, billingMode,
	)
}

func cloneSupportedResources(in map[string]*pbc.ProviderResources) map[string]*pbc.ProviderResources {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]*pbc.ProviderResources, len(in))
	for provider, resources := range in {
		if resources == nil {
			out[provider] = nil
			continue
		}
		out[provider] = pb.CloneOf(resources)
	}
	return out
}
