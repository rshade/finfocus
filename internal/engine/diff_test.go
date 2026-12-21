// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"

	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

func TestGetProjectedCostDiff(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	t.Run("all creates match projected total", func(t *testing.T) {
		t.Parallel()
		plugin := newSKUPricePlugin(map[string]float64{"t3.micro": 10, "m5.large": 40}, nil)
		eng := diffEngine(plugin)
		resources := []ResourceDescriptor{
			diffResource("web", "", "t3.micro", ""),
			diffResource("api", DiffOperationCreate, "m5.large", ""),
		}

		plain, err := eng.GetProjectedCost(ctx, cloneDescriptors(resources))
		require.NoError(t, err)
		diff, err := eng.GetProjectedCostDiff(ctx, resources)
		require.NoError(t, err)

		require.Len(t, diff.Entries, 2)
		assert.Equal(t, 2, diff.Summary.Creates)
		assert.InDelta(t, 50.0, sumMonthly(plain), 1e-9)
		assert.InDelta(t, 50.0, diff.Summary.TotalAfter, 1e-9)
		assert.InDelta(t, 0.0, diff.Summary.TotalBefore, 1e-9)
		assert.InDelta(t, 50.0, diff.Summary.TotalDelta, 1e-9)
		assert.Equal(t, DiffOperationCreate, diff.Entries[0].Operation)
		assert.InDelta(t, 10.0, diff.Entries[0].DeltaMonthly, 1e-9)
		assert.InDelta(t, 0.0, monthlyOf(diff.Entries[0].Before), 1e-9)
	})

	t.Run("mixed create update delete and same", func(t *testing.T) {
		t.Parallel()
		plugin := newSKUPricePlugin(map[string]float64{"t3.micro": 10, "m5.large": 40}, nil)
		eng := diffEngine(plugin)
		resources := []ResourceDescriptor{
			diffResource("new", DiffOperationCreate, "t3.micro", ""),
			diffResource("resized", DiffOperationUpdate, "m5.large", "t3.micro"),
			diffResource("gone", DiffOperationDelete, "m5.large", "m5.large"),
			diffResource("kept", DiffOperationSame, "t3.micro", ""),
		}

		diff, err := eng.GetProjectedCostDiff(ctx, resources)
		require.NoError(t, err)

		require.Len(t, diff.Entries, 4)
		assert.InDelta(t, 10.0, diff.Entries[0].DeltaMonthly, 1e-9)
		assert.InDelta(t, 30.0, diff.Entries[1].DeltaMonthly, 1e-9)
		assert.InDelta(t, 10.0, monthlyOf(diff.Entries[1].Before), 1e-9)
		assert.InDelta(t, 40.0, monthlyOf(diff.Entries[1].After), 1e-9)
		assert.InDelta(t, -40.0, diff.Entries[2].DeltaMonthly, 1e-9)
		assert.InDelta(t, 0.0, monthlyOf(diff.Entries[2].After), 1e-9)
		assert.InDelta(t, 0.0, diff.Entries[3].DeltaMonthly, 1e-9)
		assert.InDelta(t, monthlyOf(diff.Entries[3].After), monthlyOf(diff.Entries[3].Before), 1e-9)
		assert.Equal(t, 1, diff.Summary.Creates)
		assert.Equal(t, 1, diff.Summary.Updates)
		assert.Equal(t, 1, diff.Summary.Deletes)
		assert.Equal(t, 1, diff.Summary.Unchanged)
		// before 0+10+40+10 = 60; after 10+40+0+10 = 60; delta 0
		assert.InDelta(t, 60.0, diff.Summary.TotalBefore, 1e-9)
		assert.InDelta(t, 60.0, diff.Summary.TotalAfter, 1e-9)
		assert.InDelta(t, 0.0, diff.Summary.TotalDelta, 1e-9)
		assert.Equal(t, 1, plugin.callsFor("kept"))
		assert.Equal(t, 2, plugin.callsFor("resized"))
	})

	t.Run("replace is priced as an update", func(t *testing.T) {
		t.Parallel()
		plugin := newSKUPricePlugin(map[string]float64{"t3.micro": 10, "m5.large": 40}, nil)
		eng := diffEngine(plugin)
		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
			diffResource("box", "replace", "m5.large", "t3.micro"),
		})
		require.NoError(t, err)
		require.Len(t, diff.Entries, 1)
		assert.Equal(t, DiffOperationUpdate, diff.Entries[0].Operation)
		assert.InDelta(t, 30.0, diff.Entries[0].DeltaMonthly, 1e-9)
		assert.Equal(t, 2, plugin.callsFor("box"))
	})

	t.Run("all same is zero delta", func(t *testing.T) {
		t.Parallel()
		plugin := newSKUPricePlugin(map[string]float64{"t3.micro": 10}, nil)
		eng := diffEngine(plugin)
		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
			diffResource("a", DiffOperationSame, "t3.micro", ""),
			diffResource("b", DiffOperationSame, "t3.micro", ""),
		})
		require.NoError(t, err)
		assert.InDelta(t, 0.0, diff.Summary.TotalDelta, 1e-9)
		assert.InDelta(t, 20.0, diff.Summary.TotalAfter, 1e-9)
		assert.InDelta(t, diff.Summary.TotalAfter, diff.Summary.TotalBefore, 1e-9)
		assert.Equal(t, 2, diff.Summary.Unchanged)
		assert.Equal(t, 1, plugin.callsFor("a"))
		assert.Equal(t, 1, plugin.callsFor("b"))
	})

	t.Run("all deletes are a negative total", func(t *testing.T) {
		t.Parallel()
		plugin := newSKUPricePlugin(map[string]float64{"t3.micro": 10, "m5.large": 40}, nil)
		eng := diffEngine(plugin)
		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
			diffResource("a", DiffOperationDelete, "", "t3.micro"),
			diffResource("b", "delete-replaced", "", "m5.large"),
		})
		require.NoError(t, err)
		assert.Equal(t, DiffOperationDelete, diff.Entries[0].Operation)
		assert.Equal(t, DiffOperationDelete, diff.Entries[1].Operation)
		assert.InDelta(t, 50.0, diff.Summary.TotalBefore, 1e-9)
		assert.InDelta(t, 0.0, diff.Summary.TotalAfter, 1e-9)
		assert.InDelta(t, -50.0, diff.Summary.TotalDelta, 1e-9)
		assert.Equal(t, 2, diff.Summary.Deletes)
	})

	t.Run("empty plan", func(t *testing.T) {
		t.Parallel()
		plugin := newSKUPricePlugin(map[string]float64{"t3.micro": 10}, nil)
		eng := diffEngine(plugin)
		diff, err := eng.GetProjectedCostDiff(ctx, nil)
		require.NoError(t, err)
		require.NotNil(t, diff)
		assert.Empty(t, diff.Entries)
		assert.InDelta(t, 0.0, diff.Summary.TotalDelta, 1e-9)
		assert.Equal(t, 0, plugin.calls)
	})

	t.Run("property change changes cost", func(t *testing.T) {
		t.Parallel()
		plugin := newSKUPricePlugin(map[string]float64{"t3.micro": 10, "m5.large": 40}, nil)
		eng := diffEngine(plugin)
		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
			diffResource("web", DiffOperationUpdate, "m5.large", "t3.micro"),
		})
		require.NoError(t, err)
		require.Len(t, diff.Entries, 1)
		assert.InDelta(t, 30.0, diff.Summary.TotalDelta, 1e-9)
		assert.InDelta(t, 40.0, diff.Summary.TotalAfter, 1e-9)
	})

	t.Run("one plugin failure keeps the other resource", func(t *testing.T) {
		t.Parallel()
		plugin := newSKUPricePlugin(map[string]float64{"t3.micro": 10}, map[string]bool{"bad": true})
		eng := diffEngine(plugin)
		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
			diffResource("bad", DiffOperationCreate, "t3.micro", ""),
			diffResource("good", DiffOperationCreate, "t3.micro", ""),
		})
		require.NoError(t, err)
		require.Len(t, diff.Entries, 2)
		assert.NotEmpty(t, diff.Errors)
		assert.InDelta(t, 10.0, diff.Entries[1].DeltaMonthly, 1e-9)
		assert.Equal(t, "good", diff.Entries[1].ResourceID)
	})

	t.Run("duplicate ids are priced separately", func(t *testing.T) {
		t.Parallel()
		plugin := newSKUPricePlugin(map[string]float64{"t3.micro": 10, "m5.large": 40}, nil)
		eng := diffEngine(plugin)
		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
			diffResource("same-id", DiffOperationCreate, "t3.micro", ""),
			diffResource("same-id", DiffOperationCreate, "m5.large", ""),
		})
		require.NoError(t, err)
		require.Len(t, diff.Entries, 2)
		assert.InDelta(t, 10.0, diff.Entries[0].DeltaMonthly, 1e-9)
		assert.InDelta(t, 40.0, diff.Entries[1].DeltaMonthly, 1e-9)
	})
}

func TestGetProjectedCostDiffReferencedRegion(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	prices := map[string]float64{"Standard_D2s_v3": 10, "Standard_D4s_v3": 40}

	t.Run("update prices both sides with the inherited region", func(t *testing.T) {
		t.Parallel()
		plugin := newRegionPlugin(prices)
		eng := New([]*pluginhost.Client{{Name: "prices", API: plugin}}, nil)

		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
			referencedCluster(DiffOperationSame),
			referencedNodePool(DiffOperationUpdate, "Standard_D4s_v3", "Standard_D2s_v3"),
		})
		require.NoError(t, err)

		pool := diff.Entries[1]
		assert.InDelta(t, 10.0, monthlyOf(pool.Before), 1e-9)
		assert.InDelta(t, 40.0, monthlyOf(pool.After), 1e-9)
		assert.InDelta(t, 30.0, pool.DeltaMonthly, 1e-9)
		assert.Equal(t, []string{"westeurope", "westeurope"}, plugin.regionsFor(nodePoolURN))
	})

	t.Run("delete prices the baseline with the inherited region", func(t *testing.T) {
		t.Parallel()
		plugin := newRegionPlugin(prices)
		eng := New([]*pluginhost.Client{{Name: "prices", API: plugin}}, nil)

		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
			referencedCluster(DiffOperationSame),
			referencedNodePool(DiffOperationDelete, "Standard_D4s_v3", "Standard_D4s_v3"),
		})
		require.NoError(t, err)

		pool := diff.Entries[1]
		assert.InDelta(t, 40.0, monthlyOf(pool.Before), 1e-9)
		assert.InDelta(t, -40.0, pool.DeltaMonthly, 1e-9)
		assert.Equal(t, []string{"westeurope"}, plugin.regionsFor(nodePoolURN))
	})
}

const (
	clusterURN  = "urn:pulumi:dev::demo::azure:containerservice/kubernetesCluster:KubernetesCluster::cluster"
	nodePoolURN = "urn:pulumi:dev::demo::azure:containerservice/kubernetesClusterNodePool:" +
		"KubernetesClusterNodePool::pool"
)

func referencedCluster(op string) ResourceDescriptor {
	return ResourceDescriptor{
		Type:       "azure:containerservice/kubernetesCluster:KubernetesCluster",
		ID:         clusterURN,
		Provider:   "azure",
		Operation:  op,
		Properties: map[string]any{"location": "westeurope", "skuTier": "Free"},
	}
}

func referencedNodePool(op, vmSize, oldVMSize string) ResourceDescriptor {
	resource := ResourceDescriptor{
		Type:       "azure:containerservice/kubernetesClusterNodePool:KubernetesClusterNodePool",
		ID:         nodePoolURN,
		Provider:   "azure",
		Operation:  op,
		Properties: map[string]any{"vmSize": vmSize},
		Refs:       map[string][]string{"kubernetesClusterId": {clusterURN}},
	}
	if oldVMSize != "" {
		resource.OldProperties = map[string]any{"vmSize": oldVMSize}
	}
	return resource
}

type regionPlugin struct {
	mockCostSourceClient

	mu      sync.Mutex
	prices  map[string]float64
	regions map[string][]string
}

func newRegionPlugin(prices map[string]float64) *regionPlugin {
	return &regionPlugin{prices: prices, regions: map[string][]string{}}
}

func (p *regionPlugin) regionsFor(id string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.regions[id]...)
}

func (p *regionPlugin) GetProjectedCost(
	_ context.Context, in *proto.GetProjectedCostRequest, _ ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if in == nil || len(in.Resources) == 0 || in.Resources[0] == nil {
		return &proto.GetProjectedCostResponse{}, nil
	}
	resource := in.Resources[0]
	p.regions[resource.ID] = append(p.regions[resource.ID], resource.Properties["ref.kubernetesClusterId.region"])
	monthly := p.prices[resource.Properties["vmSize"]]
	return &proto.GetProjectedCostResponse{Results: []*proto.CostResult{{
		Currency:    "USD",
		MonthlyCost: monthly,
		HourlyCost:  monthly / hoursPerMonth,
	}}}, nil
}

func TestGetProjectedCostDiffCachedResults(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	prices := map[string]float64{"t3.micro": 10}

	plan := func() []ResourceDescriptor {
		return []ResourceDescriptor{
			diffResource("web-0", DiffOperationCreate, "t3.micro", ""),
			diffResource("web-1", DiffOperationCreate, "t3.micro", ""),
			diffResource("web-2", DiffOperationSame, "t3.micro", ""),
		}
	}

	plugin := newSKUPricePlugin(prices, nil)
	eng := diffEngine(plugin).WithCache(newMockCache(true))

	_, err := eng.GetProjectedCostDiff(ctx, plan())
	require.NoError(t, err)
	callsAfterWarmup := plugin.calls

	diff, err := eng.GetProjectedCostDiff(ctx, plan())
	require.NoError(t, err)

	assert.Equal(t, callsAfterWarmup, plugin.calls, "second run must be served from the cache")
	require.Len(t, diff.Entries, 3)
	for i, id := range []string{"web-0", "web-1", "web-2"} {
		entry := diff.Entries[i]
		assert.Equal(t, id, entry.ResourceID)
		assert.Equal(t, id, entry.After.ResourceID)
		assert.InDelta(t, 10.0, monthlyOf(entry.After), 1e-9, id)
		assert.NotEqual(t, adapterNone, entry.After.Adapter, id)
	}
	assert.InDelta(t, 30.0, diff.Summary.TotalAfter, 1e-9)
	assert.InDelta(t, 10.0, diff.Summary.TotalBefore, 1e-9)
	assert.InDelta(t, 20.0, diff.Summary.TotalDelta, 1e-9)
}

func TestGetProjectedCostCacheHitUsesRequestingResourceID(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	plugin := newSKUPricePlugin(map[string]float64{"t3.micro": 10}, nil)
	eng := diffEngine(plugin).WithCache(newMockCache(true))

	_, err := eng.GetProjectedCost(ctx, []ResourceDescriptor{diffResource("web-0", "", "t3.micro", "")})
	require.NoError(t, err)

	results, err := eng.GetProjectedCost(ctx, []ResourceDescriptor{diffResource("web-1", "", "t3.micro", "")})
	require.NoError(t, err)

	require.Len(t, results, 1)
	assert.Equal(t, "web-1", results[0].ResourceID)
	assert.Contains(t, results[0].Adapter, "(cached)")
}

func TestGetProjectedCostDiffSkipsUnpricedInternalPulumiTypes(t *testing.T) {
	t.Parallel()

	plugin := newSKUPricePlugin(map[string]float64{"t3.micro": 10}, nil)
	eng := diffEngine(plugin)

	diff, err := eng.GetProjectedCostDiff(context.Background(), []ResourceDescriptor{
		{Type: "pulumi:pulumi:Stack", ID: "stack", Provider: "pulumi", Operation: DiffOperationSame},
		{Type: "pulumi:providers:aws", ID: "provider", Provider: "pulumi", Operation: DiffOperationCreate},
		diffResource("web", DiffOperationCreate, "t3.micro", ""),
	})
	require.NoError(t, err)

	assert.Equal(t, []string{"web"}, entryIDs(diff))
	assert.Equal(t, 1, diff.Summary.Creates)
	assert.Equal(t, 0, diff.Summary.Unchanged)
	assert.InDelta(t, 10.0, diff.Summary.TotalAfter, 1e-9)
}

func TestGetProjectedCostDiffReplacement(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	prices := map[string]float64{"t3.micro": 10, "m5.large": 40}

	t.Run("create-replacement and delete-replaced become one update", func(t *testing.T) {
		t.Parallel()
		plugin := newSKUPricePlugin(prices, nil)
		eng := diffEngine(plugin)

		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
			replacementStep("create-replacement", "m5.large"),
			replacementStep("delete-replaced", "t3.micro"),
		})
		require.NoError(t, err)

		require.Len(t, diff.Entries, 1)
		entry := diff.Entries[0]
		assert.Equal(t, DiffOperationUpdate, entry.Operation)
		assert.InDelta(t, 10.0, monthlyOf(entry.Before), 1e-9)
		assert.InDelta(t, 40.0, monthlyOf(entry.After), 1e-9)
		assert.InDelta(t, 30.0, entry.DeltaMonthly, 1e-9)
		assert.Equal(t, 1, diff.Summary.Updates)
		assert.Equal(t, 0, diff.Summary.Deletes)
		assert.InDelta(t, 10.0, diff.Summary.TotalBefore, 1e-9)
		assert.InDelta(t, 40.0, diff.Summary.TotalAfter, 1e-9)
		assert.InDelta(t, 30.0, diff.Summary.TotalDelta, 1e-9)
	})

	t.Run("all three replace steps keep the first position", func(t *testing.T) {
		t.Parallel()
		plugin := newSKUPricePlugin(prices, nil)
		eng := diffEngine(plugin)

		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
			diffResource("before", DiffOperationCreate, "t3.micro", ""),
			replacementStep("create-replacement", "m5.large"),
			replacementStep("replace", "m5.large"),
			diffResource("after", DiffOperationCreate, "t3.micro", ""),
			replacementStep("delete-replaced", "t3.micro"),
		})
		require.NoError(t, err)

		require.Len(t, diff.Entries, 3)
		assert.Equal(t, []string{"before", "box", "after"}, entryIDs(diff))
		assert.InDelta(t, 30.0, diff.Entries[1].DeltaMonthly, 1e-9)
		assert.InDelta(t, 50.0, diff.Summary.TotalDelta, 1e-9)
		assert.Equal(t, 2, diff.Summary.Creates)
		assert.Equal(t, 1, diff.Summary.Updates)
	})

	t.Run("a lone replace step is unchanged", func(t *testing.T) {
		t.Parallel()
		plugin := newSKUPricePlugin(prices, nil)
		eng := diffEngine(plugin)

		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
			replacementStep("replace", "m5.large"),
		})
		require.NoError(t, err)
		require.Len(t, diff.Entries, 1)
		assert.InDelta(t, 30.0, diff.Entries[0].DeltaMonthly, 1e-9)
	})

	t.Run("duplicate ids still resolve references for other resources", func(t *testing.T) {
		t.Parallel()
		plugin := newRegionPlugin(map[string]float64{"Standard_D4s_v3": 40})
		eng := New([]*pluginhost.Client{{Name: "prices", API: plugin}}, nil)

		dupA := referencedCluster(DiffOperationCreate)
		dupB := referencedCluster(DiffOperationCreate)
		dupB.Properties = map[string]any{"location": "eastus"}
		diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
			dupA,
			dupB,
			referencedNodePool(DiffOperationCreate, "Standard_D4s_v3", ""),
		})
		require.NoError(t, err)
		require.Len(t, diff.Entries, 3)
		assert.Equal(t, []string{"westeurope"}, plugin.regionsFor(nodePoolURN))
	})
}

func replacementStep(op, sku string) ResourceDescriptor {
	resource := diffResource("box", op, sku, "")
	resource.OldProperties = map[string]any{"instanceType": "t3.micro"}
	return resource
}

func entryIDs(diff *DiffResult) []string {
	ids := make([]string, len(diff.Entries))
	for i := range diff.Entries {
		ids[i] = diff.Entries[i].ResourceID
	}
	return ids
}

func TestRenderProjectedDiff(t *testing.T) {
	t.Parallel()

	diff := sampleDiff()

	t.Run("table", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		err := RenderProjectedDiff(&buf, OutputTable, diff, true)
		require.NoError(t, err)
		text := buf.String()
		t.Log(text)
		assert.Contains(t, text, "COST DIFF")
		assert.Contains(t, text, "+")
		assert.Contains(t, text, "~")
		assert.Contains(t, text, "-")
		assert.Contains(t, text, "=")
		assert.Contains(t, text, "compute")
		assert.Contains(t, text, "Before")
		assert.Contains(t, text, "After")
		assert.Contains(t, text, "Change")
	})

	t.Run("table keeps plugin notes", func(t *testing.T) {
		t.Parallel()
		noted := sampleDiff()
		noted.Entries[0].After.Notes = "No pricing information available " +
			"(declined by kubernetes: type not served)"
		noted.Entries[2].Before.Notes = "delete baseline note"
		var buf bytes.Buffer
		err := RenderProjectedDiff(&buf, OutputTable, noted, false)
		require.NoError(t, err)
		text := buf.String()
		assert.Contains(t, text, "declined by kubernetes")
		assert.Contains(t, text, "delete baseline note")
	})

	t.Run("json marks an empty plan only when flagged", func(t *testing.T) {
		t.Parallel()
		render := func(empty bool) string {
			var buf bytes.Buffer
			require.NoError(t, RenderProjectedDiff(&buf, OutputJSON, &DiffResult{EmptyPlan: empty}, false))
			return buf.String()
		}
		assert.Contains(t, render(true), `"emptyPlan": true`)
		assert.NotContains(t, render(false), "emptyPlan")
	})

	t.Run("json keeps after total and zero before", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		err := RenderProjectedDiff(&buf, OutputJSON, diff, true)
		require.NoError(t, err)
		payload := buf.String()
		assert.NotContains(t, payload, "├─")

		var decoded struct {
			Finfocus struct {
				Summary struct {
					TotalMonthly float64 `json:"totalMonthly"`
				} `json:"summary"`
				Diff struct {
					TotalBefore float64 `json:"totalBefore"`
					TotalAfter  float64 `json:"totalAfter"`
					TotalDelta  float64 `json:"totalDelta"`
				} `json:"diff"`
				Resources []struct {
					ResourceID    string  `json:"resourceId"`
					Operation     string  `json:"operation"`
					Monthly       float64 `json:"monthly"`
					BeforeMonthly float64 `json:"beforeMonthly"`
					DeltaMonthly  float64 `json:"deltaMonthly"`
				} `json:"resources"`
			} `json:"finfocus"`
		}
		require.NoError(t, json.Unmarshal(buf.Bytes(), &decoded))
		assert.InDelta(t, 60.0, decoded.Finfocus.Summary.TotalMonthly, 1e-9)
		assert.InDelta(t, 60.0, decoded.Finfocus.Diff.TotalBefore, 1e-9)
		assert.InDelta(t, 60.0, decoded.Finfocus.Diff.TotalAfter, 1e-9)
		assert.InDelta(t, 0.0, decoded.Finfocus.Diff.TotalDelta, 1e-9)
		require.Len(t, decoded.Finfocus.Resources, 4)
		assert.Equal(t, "create", decoded.Finfocus.Resources[0].Operation)
		assert.InDelta(t, 0.0, decoded.Finfocus.Resources[0].BeforeMonthly, 1e-9)
		assert.InDelta(t, 10.0, decoded.Finfocus.Resources[0].Monthly, 1e-9)
		assert.Contains(t, payload, `"beforeMonthly": 0`)
	})

	t.Run("ndjson is one entry per line", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		err := RenderProjectedDiff(&buf, OutputNDJSON, diff, true)
		require.NoError(t, err)
		lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
		require.Len(t, lines, 4)
		assert.Contains(t, lines[0], `"operation":"create"`)
		assert.Contains(t, lines[2], `"operation":"delete"`)
		assert.Contains(t, lines[3], `"deltaMonthly":0`)
	})
}

func sampleDiff() *DiffResult {
	newRes := diffResource("new", DiffOperationCreate, "t3.micro", "")
	resized := diffResource("resized", DiffOperationUpdate, "m5.large", "t3.micro")
	gone := diffResource("gone", DiffOperationDelete, "m5.large", "m5.large")
	kept := diffResource("kept", DiffOperationSame, "t3.micro", "")
	entries := []DiffEntry{
		finishDiffEntry(newRes, DiffOperationCreate, nil, costOf(newRes, 10), 10),
		finishDiffEntry(resized, DiffOperationUpdate, costOf(resized, 10), costOf(resized, 40), 30),
		finishDiffEntry(gone, DiffOperationDelete, costOf(gone, 40), nil, -40),
		finishDiffEntry(kept, DiffOperationSame, costOf(kept, 10), costOf(kept, 10), 0),
	}
	result := &DiffResult{Entries: entries}
	for i := range entries {
		addDiffSummary(&result.Summary, entries[i])
	}
	result.Summary.TotalDelta = result.Summary.TotalAfter - result.Summary.TotalBefore
	result.Summary.Currency = summaryCurrency(result.Entries)
	return result
}

func costOf(resource ResourceDescriptor, monthly float64) *CostResult {
	return &CostResult{
		ResourceType: resource.Type,
		ResourceID:   resource.ID,
		Currency:     "USD",
		Monthly:      monthly,
		Breakdown:    map[string]float64{"compute": monthly * 0.6, "storage": monthly * 0.4},
	}
}

func diffEngine(plugin *skuPricePlugin) *Engine {
	return New([]*pluginhost.Client{{Name: "prices", API: plugin}}, nil)
}

func diffResource(id, op, sku, oldSKU string) ResourceDescriptor {
	resource := ResourceDescriptor{
		Type:       "aws:ec2/instance:Instance",
		ID:         id,
		Provider:   "aws",
		Operation:  op,
		Properties: map[string]any{},
	}
	if sku != "" {
		resource.Properties["instanceType"] = sku
	}
	if oldSKU != "" {
		resource.OldProperties = map[string]any{"instanceType": oldSKU}
	}
	return resource
}

func cloneDescriptors(in []ResourceDescriptor) []ResourceDescriptor {
	out := make([]ResourceDescriptor, len(in))
	copy(out, in)
	return out
}

func sumMonthly(results []CostResult) float64 {
	total := 0.0
	for _, result := range results {
		total += result.Monthly
	}
	return total
}

type skuPricePlugin struct {
	mockCostSourceClient

	mu     sync.Mutex
	prices map[string]float64
	fail   map[string]bool
	calls  int
	byID   map[string]int
	attrs  []*structpb.Struct
	// emptyUnknown answers a SKU missing from prices with no results, which
	// the engine reports as NO_COST_DATA. Otherwise such a SKU is priced $0.
	emptyUnknown bool
}

func newSKUPricePlugin(prices map[string]float64, fail map[string]bool) *skuPricePlugin {
	return &skuPricePlugin{prices: prices, fail: fail, byID: map[string]int{}}
}

func (p *skuPricePlugin) callsFor(id string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.byID[id]
}

func (p *skuPricePlugin) GetProjectedCost(
	_ context.Context, in *proto.GetProjectedCostRequest, _ ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	if in == nil || len(in.Resources) == 0 || in.Resources[0] == nil {
		return &proto.GetProjectedCostResponse{}, nil
	}
	resource := in.Resources[0]
	p.byID[resource.ID]++
	p.attrs = append(p.attrs, resource.Attributes)
	if p.fail[resource.ID] {
		return nil, errors.New("plugin down")
	}
	sku := resource.Properties["instanceType"]
	monthly, priced := p.prices[sku]
	if !priced && p.emptyUnknown {
		return &proto.GetProjectedCostResponse{}, nil
	}
	return &proto.GetProjectedCostResponse{Results: []*proto.CostResult{{
		Currency:    "USD",
		MonthlyCost: monthly,
		HourlyCost:  monthly / hoursPerMonth,
	}}}, nil
}

func TestGetProjectedCostDiffSendsEachSidesAttributes(t *testing.T) {
	t.Parallel()

	sizesSeen := func(plugin *skuPricePlugin) []string {
		plugin.mu.Lock()
		defer plugin.mu.Unlock()
		var sizes []string
		for _, attrs := range plugin.attrs {
			value, ok := pluginsdk.AttributeValue(attrs, "spec.size")
			if ok {
				sizes = append(sizes, value.GetStringValue())
			}
		}
		return sizes
	}
	sized := func(op string) ResourceDescriptor {
		resource := diffResource("db", op, "m5.large", "t3.micro")
		resource.Properties["spec"] = map[string]any{"size": "new"}
		resource.OldProperties["spec"] = map[string]any{"size": "old"}
		return resource
	}

	t.Run("update prices each side with its own attributes", func(t *testing.T) {
		t.Parallel()
		plugin := newSKUPricePlugin(map[string]float64{"t3.micro": 10, "m5.large": 40}, nil)

		_, err := diffEngine(plugin).GetProjectedCostDiff(context.Background(),
			[]ResourceDescriptor{sized(DiffOperationUpdate)})
		require.NoError(t, err)

		assert.ElementsMatch(t, []string{"old", "new"}, sizesSeen(plugin))
	})

	t.Run("delete uses the old properties' attributes", func(t *testing.T) {
		t.Parallel()
		plugin := newSKUPricePlugin(map[string]float64{"t3.micro": 10, "m5.large": 40}, nil)

		_, err := diffEngine(plugin).GetProjectedCostDiff(context.Background(),
			[]ResourceDescriptor{sized(DiffOperationDelete)})
		require.NoError(t, err)

		assert.Equal(t, []string{"old"}, sizesSeen(plugin))
	})
}

func TestProjectedDiffUnavailableBaseline(t *testing.T) {
	t.Parallel()
	for _, op := range []string{DiffOperationUpdate, "replace"} {
		t.Run(op, func(t *testing.T) {
			t.Parallel()
			plugin := newSKUPricePlugin(map[string]float64{"m5.large": 110}, nil)
			resource := diffResource("server", op, "m5.large", "")
			resource.BaselineUnavailable = true
			diff, err := diffEngine(plugin).GetProjectedCostDiff(t.Context(), []ResourceDescriptor{resource})
			require.NoError(t, err)
			require.Len(t, diff.Entries, 1)
			assert.Equal(t, 1, diff.Summary.Updates)
			assert.InDelta(t, 110, diff.Summary.TotalAfter, 1e-9)
			assert.Equal(t, 1, plugin.calls)
			for _, format := range []OutputFormat{OutputJSON, OutputNDJSON, OutputTable} {
				var out bytes.Buffer
				require.NoError(t, RenderProjectedDiff(&out, format, diff, false))
				if format == OutputTable {
					assert.Contains(t, out.String(), "unknown")
					assert.NotContains(t, out.String(), "+110.00")
					continue
				}
				var doc map[string]any
				require.NoError(t, json.Unmarshal(out.Bytes(), &doc))
				if format == OutputJSON {
					plan := doc["finfocus"].(map[string]any)
					summary := plan["diff"].(map[string]any)
					assert.Contains(t, summary, "totalDelta")
					assert.Nil(t, summary["totalDelta"])
					assert.Nil(t, summary["totalBefore"])
					doc = plan["resources"].([]any)[0].(map[string]any)
					assert.Nil(t, doc["beforeMonthly"])
				}
				assert.Contains(t, doc, "deltaMonthly")
				assert.Nil(t, doc["deltaMonthly"])
				assert.NotNil(t, doc["beforeError"])
			}
		})
	}
}
