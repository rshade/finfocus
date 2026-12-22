// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package pluginhost

import (
	"context"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

// AdvertisesLifecycle reports whether the plugin should be consulted for
// support lifecycle dates of the given provider and resource type.
// It returns false when the client lacks CapabilityLifecycleSource.
func (c *Client) AdvertisesLifecycle(provider, resourceType string) bool {
	if c == nil || !c.HasCapability(CapabilityLifecycleSource) {
		return false
	}
	return pluginsdk.AdvertisesLifecycle(c.PluginInfo, provider, resourceType)
}

// AdvertisesVulnerabilities reports whether the plugin should be consulted for
// vulnerability counts of the given provider and resource type.
// It returns false when the client lacks CapabilityVulnerabilitySource.
func (c *Client) AdvertisesVulnerabilities(provider, resourceType string) bool {
	if c == nil || !c.HasCapability(CapabilityVulnerabilitySource) {
		return false
	}
	return pluginsdk.AdvertisesVulnerabilities(c.PluginInfo, provider, resourceType)
}

// GetSupportLifecycles invokes SupportLifecycleSourceService.GetSupportLifecycles
// over Client.Conn so pooled per-request credentials are attached automatically.
func (c *Client) GetSupportLifecycles(
	ctx context.Context,
	req *pbc.GetSupportLifecyclesRequest,
) (*pbc.GetSupportLifecyclesResponse, error) {
	if c == nil || !c.HasCapability(CapabilityLifecycleSource) {
		return nil, status.Error(
			codes.FailedPrecondition,
			"plugin does not advertise lifecycle_source capability",
		)
	}
	if c.Conn == nil {
		return nil, errors.New("lifecycle source plugin connection unavailable")
	}
	return pbc.NewSupportLifecycleSourceServiceClient(c.Conn).GetSupportLifecycles(ctx, req)
}

// GetVulnerabilities invokes VulnerabilitySourceService.GetVulnerabilities
// over Client.Conn so pooled per-request credentials are attached automatically.
func (c *Client) GetVulnerabilities(
	ctx context.Context,
	req *pbc.GetVulnerabilitiesRequest,
) (*pbc.GetVulnerabilitiesResponse, error) {
	if c == nil || !c.HasCapability(CapabilityVulnerabilitySource) {
		return nil, status.Error(
			codes.FailedPrecondition,
			"plugin does not advertise vulnerability_source capability",
		)
	}
	if c.Conn == nil {
		return nil, errors.New("vulnerability source plugin connection unavailable")
	}
	return pbc.NewVulnerabilitySourceServiceClient(c.Conn).GetVulnerabilities(ctx, req)
}
