// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine/cache"
	"github.com/rshade/finfocus/internal/pluginhost"
)

// tagFilterResources returns resources for the tag:team=platform selector.
// Only i-001 (map form) and i-003 (aws-native list form) carry the tag.
func tagFilterResources() []ResourceDescriptor {
	secret := map[string]any{"4dabf18193072939515e22adb298388d": "1", "ciphertext": "platform"}
	return []ResourceDescriptor{
		instanceWithProps("i-001", map[string]any{"tags": map[string]any{"team": "platform", "env": "prod"}}),
		instanceWithProps("i-002", nil),
		instanceWithProps("i-003", map[string]any{"tags": []any{map[string]any{"key": "team", "value": "platform"}}}),
		instanceWithProps("i-004", map[string]any{"team": "platform"}),
		instanceWithProps("i-005", map[string]any{"tags": map[string]any{"team": secret}}),
		instanceWithProps("i-006", map[string]any{"tags": map[string]any{"team": "platform-eng"}}),
	}
}

func TestActualCostTagFilterReadsResourceTags(t *testing.T) {
	t.Parallel()
	from, to, _ := actualWindow()
	tags := map[string]string{"team": "platform"}
	want := []string{"i-001", "i-003"}

	t.Run("batch plugin", func(t *testing.T) {
		t.Parallel()
		rec := &actualCallRecorder{}
		eng := New([]*pluginhost.Client{makeBatchCapableClient("cloud-billing", rec.api(t))}, nil)

		result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
			Resources: tagFilterResources(), From: from, To: to, Tags: tags,
		})
		require.NoError(t, err)
		assert.Empty(t, result.Errors)
		assert.Equal(t, [][]string{want}, rec.batches, "the batch carries only the tagged resources")
		assert.Empty(t, rec.unary)
		assert.Equal(t, want, resourceIDs(result.Results))
	})

	t.Run("unary plugin with errors", func(t *testing.T) {
		t.Parallel()
		rec := &actualCallRecorder{}
		eng := New([]*pluginhost.Client{makeNonBatchClient("cloud-billing", rec.api(t))}, nil)

		result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
			Resources: tagFilterResources(), From: from, To: to, Tags: tags,
		})
		require.NoError(t, err)
		assert.Empty(t, result.Errors)
		assert.ElementsMatch(t, want, rec.unary)
		assert.Equal(t, want, resourceIDs(result.Results))
	})

	t.Run("unary plugin", func(t *testing.T) {
		t.Parallel()
		rec := &actualCallRecorder{}
		eng := New([]*pluginhost.Client{makeNonBatchClient("cloud-billing", rec.api(t))}, nil)

		results, err := eng.GetActualCostWithOptions(context.Background(), ActualCostRequest{
			Resources: tagFilterResources(), From: from, To: to, Tags: tags,
		})
		require.NoError(t, err)
		assert.ElementsMatch(t, want, rec.unary)
		assert.Equal(t, want, resourceIDs(results))
	})
}

// An entry written while the tag filter compared top-level properties holds
// the wrong rows and must not be served once the filter reads tags.
func TestActualCostTagFilterIgnoresPreFixCacheEntry(t *testing.T) {
	t.Parallel()
	from, to, _ := actualWindow()
	request := ActualCostRequest{
		Resources: tagFilterResources(), From: from, To: to, Tags: map[string]string{"team": "platform"},
	}
	untagged := request
	untagged.Tags = nil

	key := generateActualCostCacheKey(request)
	preFixKey := cacheKeyWithoutTagMatch(t, request)
	require.NotEqual(t, key, preFixKey)
	assert.Equal(t, cacheKeyWithoutTagMatch(t, untagged), generateActualCostCacheKey(untagged),
		"a request without a tag filter keeps its key")

	mc := newMockCache(true)
	mc.preloadResults(preFixKey, []CostResult{})
	rec := &actualCallRecorder{}
	eng := New([]*pluginhost.Client{makeNonBatchClient("cloud-billing", rec.api(t))}, nil)
	eng.cache = mc

	result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), request)
	require.NoError(t, err)
	assert.Equal(t, []string{"i-001", "i-003"}, resourceIDs(result.Results))
	for _, r := range result.Results {
		assert.NotContains(t, r.Adapter, "(cached)")
	}
}

// cacheKeyWithoutTagMatch builds the actual cost key the way it was built
// before the tag_match filter existed.
func cacheKeyWithoutTagMatch(t *testing.T, request ActualCostRequest) string {
	t.Helper()
	require.NotEmpty(t, request.Resources)
	types := make([]string, 0, len(request.Resources))
	for _, r := range request.Resources {
		types = append(types, r.Type)
	}
	filters := actualCostCacheFilters(request)
	delete(filters, "tag_match")
	return cache.BuildActualKey(request.Resources[0].Provider, types, request.From, request.To, filters)
}
