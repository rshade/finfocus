package engine

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/esc"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

func TestCacheKey_EngineSettingsDigest(t *testing.T) {
	t.Parallel()

	resource := ResourceDescriptor{Provider: "aws", Type: "aws:ec2:Instance", ID: "i-1"}
	request := ActualCostRequest{From: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	bare := New(nil, nil)
	before, err := bare.projectedCostCacheKey(resource)
	require.NoError(t, err)
	assert.NotContains(t, before, "/penv-")
	assert.NotContains(t, bare.actualCostCacheKey(request), "/penv-")

	withSettings := New([]*pluginhost.Client{{Name: "recorder", DeliveredDigest: "aaa"}}, nil)
	after, err := withSettings.projectedCostCacheKey(resource)
	require.NoError(t, err)
	assert.Contains(t, after, "/penv-")
	assert.NotEqual(t, before, after)
	assert.NotEqual(t, bare.actualCostCacheKey(request), withSettings.actualCostCacheKey(request))

	changedEngine := New([]*pluginhost.Client{{Name: "recorder", DeliveredDigest: "bbb"}}, nil)
	changed, err := changedEngine.projectedCostCacheKey(resource)
	require.NoError(t, err)
	assert.NotEqual(t, after, changed)

	// Another engine keeps the key it was built with.
	again, err := withSettings.projectedCostCacheKey(resource)
	require.NoError(t, err)
	assert.Equal(t, after, again)
}

// TestCacheKey_PluginIdentitySeparatesEmptySettings is issue #2678.
// Two pricing plugins that deliver no settings must not share a projected,
// actual, or recommendations entry. The same set in another order does.
func TestCacheKey_PluginIdentitySeparatesEmptySettings(t *testing.T) {
	t.Parallel()

	resource := ResourceDescriptor{Provider: "aws", Type: "aws:ec2/instance:Instance", ID: "i-1"}
	request := ActualCostRequest{From: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	resources := []ResourceDescriptor{resource}
	alpha := &pluginhost.Client{Name: "alpha"}
	beta := &pluginhost.Client{Name: "beta"}
	forward := New([]*pluginhost.Client{alpha, beta}, nil)
	reverse := New([]*pluginhost.Client{beta, alpha}, nil)
	onlyAlpha := New([]*pluginhost.Client{alpha}, nil)
	onlyBeta := New([]*pluginhost.Client{beta}, nil)

	forwardKey, err := forward.projectedCostCacheKey(resource)
	require.NoError(t, err)
	reverseKey, err := reverse.projectedCostCacheKey(resource)
	require.NoError(t, err)
	alphaKey, err := onlyAlpha.projectedCostCacheKey(resource)
	require.NoError(t, err)
	betaKey, err := onlyBeta.projectedCostCacheKey(resource)
	require.NoError(t, err)

	assert.Equal(t, forwardKey, reverseKey)
	assert.NotEqual(t, alphaKey, betaKey)
	assert.NotEqual(t, forwardKey, alphaKey)
	assert.NotEqual(t, forwardKey, betaKey)
	assert.Contains(t, alphaKey, "/penv-")

	assert.Equal(t, forward.actualCostCacheKey(request), reverse.actualCostCacheKey(request))
	assert.NotEqual(t, onlyAlpha.actualCostCacheKey(request), onlyBeta.actualCostCacheKey(request))

	assert.Equal(t,
		forward.recommendationsCacheKey(resources, nil, false),
		reverse.recommendationsCacheKey(resources, nil, false))
	assert.NotEqual(t,
		onlyAlpha.recommendationsCacheKey(resources, nil, false),
		onlyBeta.recommendationsCacheKey(resources, nil, false))

	store := newMockCache(true)
	ctx := t.Context()
	onlyAlpha.cache = store
	onlyAlpha.storeProjectedCostCache(ctx, resource, []CostResult{{
		Adapter: "alpha", Monthly: 10, Currency: "USD",
	}})
	hit := onlyAlpha.tryProjectedCostCache(ctx, resource)
	require.Len(t, hit, 1)
	assert.Equal(t, "alpha (cached)", hit[0].Adapter)

	again := New([]*pluginhost.Client{alpha}, nil)
	again.cache = store
	second := again.tryProjectedCostCache(ctx, resource)
	require.Len(t, second, 1)
	assert.Equal(t, "alpha (cached)", second[0].Adapter)

	onlyBeta.cache = store
	assert.Nil(t, onlyBeta.tryProjectedCostCache(ctx, resource))
}

func TestCacheKey_ScorerDoesNotChangeCostKey(t *testing.T) {
	t.Parallel()

	resource := ResourceDescriptor{Provider: "aws", Type: "aws:ec2/instance:Instance", ID: "i-1"}
	pricing := &pluginhost.Client{Name: "alpha"}
	excluded := []*pluginhost.Client{
		{
			Name:            "scorer",
			DeliveredDigest: "scorer-settings",
			Metadata: &proto.PluginMetadata{
				Capabilities:         []string{pluginhost.CapabilityRecommendationScoring},
				CapabilitiesDeclared: true,
			},
		},
		{
			Name:            "carbon",
			DeliveredDigest: "carbon-settings",
			Metadata: &proto.PluginMetadata{
				Capabilities:         []string{"carbon"},
				CapabilitiesDeclared: true,
			},
		},
		{
			Name:            "usage",
			DeliveredDigest: "usage-settings",
			Metadata: &proto.PluginMetadata{
				Capabilities:         []string{pluginhost.CapabilityUsageStats, pluginhost.CapabilityAllocation},
				CapabilitiesDeclared: true,
			},
		},
	}
	without := New([]*pluginhost.Client{pricing}, nil)
	with := New(append([]*pluginhost.Client{pricing}, excluded...), nil)

	withoutKey, err := without.projectedCostCacheKey(resource)
	require.NoError(t, err)
	withKey, err := with.projectedCostCacheKey(resource)
	require.NoError(t, err)
	assert.Equal(t, withoutKey, withKey)
	request := ActualCostRequest{From: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	assert.Equal(t, without.actualCostCacheKey(request), with.actualCostCacheKey(request))
	assert.Equal(t, without.recommendationsCacheKey([]ResourceDescriptor{resource}, nil, false),
		with.recommendationsCacheKey([]ResourceDescriptor{resource}, nil, false))
}

func TestCacheKey_ESCRotationKeepsDigest(t *testing.T) {
	t.Parallel()
	settings := []pluginhost.SettingDesc{{Key: "token", Env: "AWS_ACCESS_KEY_ID"}}
	ref := esc.Ref{Org: "acme", Project: "billing", Name: "prod"}
	first := pluginhost.ResolveDeliveredEnv(t.Context(), "aws", nil, nil, nil, settings, esc.Delivery{
		Values:       map[string]string{"AWS_ACCESS_KEY_ID": "AKIA-one"},
		Origins:      map[string]esc.Ref{"AWS_ACCESS_KEY_ID": ref},
		Fingerprints: map[string]string{"AWS_ACCESS_KEY_ID": "etag-1"},
	})
	rotated := pluginhost.ResolveDeliveredEnv(t.Context(), "aws", nil, nil, nil, settings, esc.Delivery{
		Values:       map[string]string{"AWS_ACCESS_KEY_ID": "AKIA-two"},
		Origins:      map[string]esc.Ref{"AWS_ACCESS_KEY_ID": ref},
		Fingerprints: map[string]string{"AWS_ACCESS_KEY_ID": "etag-1"},
	})
	assert.Equal(t, first.Digest, rotated.Digest)
	edited := pluginhost.ResolveDeliveredEnv(t.Context(), "aws", nil, nil, nil, settings, esc.Delivery{
		Values:       map[string]string{"AWS_ACCESS_KEY_ID": "AKIA-two"},
		Origins:      map[string]esc.Ref{"AWS_ACCESS_KEY_ID": ref},
		Fingerprints: map[string]string{"AWS_ACCESS_KEY_ID": "etag-2"},
	})
	assert.NotEqual(t, first.Digest, edited.Digest)

	resource := ResourceDescriptor{Provider: "aws", Type: "aws:ec2:Instance", ID: "i-1"}
	stable := New([]*pluginhost.Client{{Name: "aws", DeliveredDigest: first.Digest}}, nil)
	same := New([]*pluginhost.Client{{Name: "aws", DeliveredDigest: rotated.Digest}}, nil)
	changed := New([]*pluginhost.Client{{Name: "aws", DeliveredDigest: edited.Digest}}, nil)
	stableKey, err := stable.projectedCostCacheKey(resource)
	require.NoError(t, err)
	sameKey, err := same.projectedCostCacheKey(resource)
	require.NoError(t, err)
	changedKey, err := changed.projectedCostCacheKey(resource)
	require.NoError(t, err)
	assert.Equal(t, stableKey, sameKey)
	assert.NotEqual(t, stableKey, changedKey)
	assert.Contains(t, stableKey, "/penv-")
}
