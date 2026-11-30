// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

// Twin installs are two plugins that report one name under different install
// names (a copy, or a fork). The engine must treat them as two plugins (#2300).

func twinInstall(installName string, meta *proto.PluginMetadata, api proto.CostSourceClient) *pluginhost.Client {
	return &pluginhost.Client{Name: "twin", InstallName: installName, Metadata: meta, API: api}
}

func gcpInstance() ResourceDescriptor {
	return ResourceDescriptor{
		Type:     "gcp:compute/instance:Instance",
		ID:       "gce-001",
		Provider: "gcp",
		Properties: map[string]interface{}{
			"machineType": "e2-small",
			"zone":        "us-central1-a",
		},
	}
}

func TestProjectedBatchGroupsTwinInstallsByClient(t *testing.T) {
	t.Parallel()

	caps := []string{"projected_costs", batchCostCapability}
	twinA := twinInstall("twin-a",
		&proto.PluginMetadata{Capabilities: caps, SupportedProviders: []string{"aws"}},
		&mockBatchCostSourceClient{})
	twinB := twinInstall("twin-b",
		&proto.PluginMetadata{Capabilities: caps, SupportedProviders: []string{"gcp"}},
		&mockBatchCostSourceClient{})
	e := New([]*pluginhost.Client{twinA, twinB}, nil)

	groups := e.groupResourcesByPlugin(context.Background(),
		[]ResourceDescriptor{pricedResource(), gcpInstance()}, pbc.CostQueryType_COST_QUERY_TYPE_PROJECTED)

	byInstall := map[string][]string{}
	for _, group := range groups {
		for _, ir := range group.resources {
			byInstall[group.plugin.InstallName] = append(byInstall[group.plugin.InstallName], ir.resource.ID)
		}
	}
	assert.Equal(t, map[string][]string{"twin-a": {"i-001"}, "twin-b": {"gce-001"}}, byInstall,
		"each resource is batched to the install it matched, not the first install reporting its name")
}

func TestProjectedBatchRateLimitSkipsOnlyThatInstall(t *testing.T) {
	t.Parallel()

	var batchCalls, primaryUnary, siblingCalls atomic.Int32
	zero := int32(0)
	primaryAPI := &mockBatchCostSourceClient{
		batchCostFunc: func(
			_ context.Context, _ *pbc.BatchCostRequest, _ ...grpc.CallOption,
		) (*pbc.BatchCostResponse, error) {
			batchCalls.Add(1)
			return nil, rateLimitError(&zero)
		},
		getProjectedCostFunc: countProjected(&primaryUnary, 1),
	}
	siblingAPI := &mockBatchCostSourceClient{getProjectedCostFunc: countProjected(&siblingCalls, 4)}
	primary := makeBatchCapableClient("twin", primaryAPI)
	primary.InstallName = "twin-a"
	sibling := makeNonBatchClient("twin", siblingAPI)
	sibling.InstallName = "twin-b"
	e := New([]*pluginhost.Client{primary, sibling}, nil).WithRouter(priorityRouter(primary, sibling))

	results, err := e.GetProjectedCost(context.Background(), makeTestResources(2))
	require.NoError(t, err)
	require.Positive(t, batchCalls.Load(), "the primary install's batch call is what rate-limits the resources")

	assert.Equal(t, int32(0), primaryUnary.Load(), "the rate-limited install is not asked again")
	assert.Equal(t, int32(2), siblingCalls.Load(),
		"a rate limit from one install does not skip another install reporting its name")
	require.Len(t, results, 2)
	assert.InDelta(t, 4.0, results[0].Monthly, 1e-9)
}

func TestRecommendationTargetsGroupTwinInstallsByClient(t *testing.T) {
	t.Parallel()

	caps := []string{capabilityRecommendations}
	twinA := twinInstall("twin-a",
		&proto.PluginMetadata{Capabilities: caps, SupportedProviders: []string{"aws"}}, newCallClient(true, ""))
	twinB := twinInstall("twin-b",
		&proto.PluginMetadata{Capabilities: caps, SupportedProviders: []string{"gcp"}}, newCallClient(true, ""))
	e := New([]*pluginhost.Client{twinA, twinB}, nil)

	targets := e.routeRecommendationTargets(context.Background(),
		[]ResourceDescriptor{pricedResource(), gcpInstance()})

	require.Len(t, targets, 2)
	assert.Same(t, twinA, targets[0].client)
	assert.Equal(t, []string{"i-001"}, descriptorIDs(targets[0].resources))
	assert.Same(t, twinB, targets[1].client)
	assert.Equal(t, []string{"gce-001"}, descriptorIDs(targets[1].resources))
}

func TestRecommendationTargetsSendAResourceToOneInstallPerReportedName(t *testing.T) {
	t.Parallel()

	meta := func() *proto.PluginMetadata {
		return &proto.PluginMetadata{Capabilities: []string{capabilityRecommendations}}
	}
	targetsOf := func(targets []recommendationTarget) map[*pluginhost.Client][]string {
		got := map[*pluginhost.Client][]string{}
		for _, target := range targets {
			got[target.client] = descriptorIDs(target.resources)
		}
		return got
	}

	t.Run("without a router the first install answers", func(t *testing.T) {
		t.Parallel()
		twinA := twinInstall("twin-a", meta(), newCallClient(true, ""))
		twinB := twinInstall("twin-b", meta(), newCallClient(true, ""))
		other := clientWithMeta("other", meta(), newCallClient(true, ""))
		e := New([]*pluginhost.Client{twinA, twinB, other}, nil)

		targets := e.routeRecommendationTargets(context.Background(), []ResourceDescriptor{pricedResource()})

		assert.Equal(t, map[*pluginhost.Client][]string{twinA: {"i-001"}, other: {"i-001"}}, targetsOf(targets),
			"installs reporting one name would return the same recommendations twice; other plugins still get it")
	})

	t.Run("with a router the higher-priority install answers", func(t *testing.T) {
		t.Parallel()
		twinA := twinInstall("twin-a", meta(), newCallClient(true, ""))
		twinB := twinInstall("twin-b", meta(), newCallClient(true, ""))
		router := &mockRouter{
			selectPluginsFunc: func(_ context.Context, resource ResourceDescriptor, _ string) []PluginMatch {
				if resource.ID == "only-b" {
					return []PluginMatch{{Client: twinB, Priority: 1, Fallback: true}}
				}
				return []PluginMatch{
					{Client: twinB, Priority: 10, Fallback: true},
					{Client: twinA, Priority: 5, Fallback: true},
				}
			},
		}
		e := New([]*pluginhost.Client{twinA, twinB}, nil).WithRouter(router)
		onlyB := pricedResource()
		onlyB.ID = "only-b"

		targets := e.routeRecommendationTargets(context.Background(), []ResourceDescriptor{pricedResource(), onlyB})

		assert.Equal(t, map[*pluginhost.Client][]string{twinB: {"i-001", "only-b"}}, targetsOf(targets))
	})
}

func TestSupportsAnswerBelongsToOneInstall(t *testing.T) {
	t.Parallel()

	caps := &proto.PluginMetadata{Capabilities: []string{"projected_costs"}}
	decliningAPI := newCallClient(false, "this copy prices nothing")
	supportingAPI := newCallClient(true, "")
	declining := twinInstall("twin-a", caps, decliningAPI)
	supporting := twinInstall("twin-b", caps, supportingAPI)
	e := New([]*pluginhost.Client{declining, supporting}, nil)

	matches, _ := e.selectPluginMatchesForResource(context.Background(), pricedResource(), "ProjectedCosts")

	require.Len(t, matches, 1)
	assert.Same(t, supporting, matches[0].Client,
		"one install's decline is not cached as the answer of another install reporting its name")
	assert.Equal(t, 1, supportingAPI.supports)
}

func descriptorIDs(resources []ResourceDescriptor) []string {
	ids := make([]string, 0, len(resources))
	for _, r := range resources {
		ids = append(ids, r.ID)
	}
	return ids
}
