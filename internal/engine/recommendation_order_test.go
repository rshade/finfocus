package engine

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

const (
	orderURNPrefix = "urn:pulumi:dev::initial-30::aws:ec2/instance:Instance::"
	orderModify    = "RECOMMENDATION_ACTION_TYPE_MODIFY"
	orderRightsize = "RECOMMENDATION_ACTION_TYPE_RIGHTSIZE"
)

func orderRec(name, actionType, description string, savings float64) *proto.Recommendation {
	return &proto.Recommendation{
		ID:          "minted-" + name + "-" + description,
		ResourceID:  orderURNPrefix + name,
		ActionType:  actionType,
		Description: description,
		Impact:      &proto.RecommendationImpact{EstimatedSavings: savings, Currency: "USD"},
	}
}

type orderKey struct {
	name, actionType, description string
	savings                       float64
}

func orderKeys(recs []Recommendation) []orderKey {
	keys := make([]orderKey, 0, len(recs))
	for _, rec := range recs {
		keys = append(keys, orderKey{
			name:        ExtractResourceDisplayName(rec.ResourceID),
			actionType:  rec.Type,
			description: rec.Description,
			savings:     rec.EstimatedSavings,
		})
	}
	return keys
}

// A plugin that answers in a different order on every call must still produce one order.
func TestGetRecommendationsForResources_CanonicalOrderIgnoresPluginOrder(t *testing.T) {
	t.Parallel()

	answer := []*proto.Recommendation{
		orderRec("webServer", orderModify, "t3a", 0.73),
		orderRec("webServer", orderModify, "t4g", 1.46),
		orderRec("exitNode", orderModify, "t3a", 0.73),
		orderRec("exitNode", orderModify, "t4g", 1.46),
		orderRec("appConnector", orderModify, "t3a", 0.73),
		orderRec("appConnector", orderModify, "t4g", 1.46),
		orderRec("appConnector", orderRightsize, "t3a", 0.73),
		orderRec("windowsClient", orderModify, "t4g", 5.84),
	}
	plugin := &recordingRecClient{
		name: "aws-public",
		recs: func(*proto.GetRecommendationsRequest) []*proto.Recommendation {
			shuffled := append([]*proto.Recommendation(nil), answer...)
			rand.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
			return shuffled
		},
	}
	eng := New([]*pluginhost.Client{plugin.client()}, nil).WithDismissalStore(newRecDismissals(t))

	want := []orderKey{
		{"windowsClient", orderModify, "t4g", 5.84},
		{"appConnector", orderModify, "t4g", 1.46},
		{"exitNode", orderModify, "t4g", 1.46},
		{"webServer", orderModify, "t4g", 1.46},
		{"appConnector", orderModify, "t3a", 0.73},
		{"appConnector", orderRightsize, "t3a", 0.73},
		{"exitNode", orderModify, "t3a", 0.73},
		{"webServer", orderModify, "t3a", 0.73},
	}
	for range 20 {
		result, err := eng.GetRecommendationsForResources(context.Background(), []ResourceDescriptor{ec2("i-1")})
		require.NoError(t, err)
		require.Equal(t, want, orderKeys(result.Recommendations))
	}
}

func TestCompareRecommendations(t *testing.T) {
	t.Parallel()

	base := Recommendation{
		ResourceID:       orderURNPrefix + "b",
		Type:             orderModify,
		Description:      "d",
		EstimatedSavings: 1,
	}
	with := func(edit func(*Recommendation)) Recommendation {
		rec := base
		edit(&rec)
		return rec
	}

	tests := []struct {
		name  string
		first Recommendation
	}{
		{"larger savings first", with(func(r *Recommendation) { r.EstimatedSavings = 2 })},
		{"logical name before full id", with(func(r *Recommendation) {
			r.ResourceID = "urn:pulumi:zzz::proj::aws:ec2/instance:Instance::a"
		})},
		{"full id breaks a name tie", with(func(r *Recommendation) {
			r.ResourceID = "urn:pulumi:aaa::proj::aws:ec2/instance:Instance::b"
		})},
		{"action type breaks an id tie", with(func(r *Recommendation) { r.Type = "A" })},
		{"description breaks an action tie", with(func(r *Recommendation) { r.Description = "c" })},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Negative(t, CompareRecommendations(tt.first, base))
			assert.Positive(t, CompareRecommendations(base, tt.first))
		})
	}

	t.Run("id is not part of the order", func(t *testing.T) {
		t.Parallel()
		assert.Zero(t, CompareRecommendations(
			with(func(r *Recommendation) { r.ID = "a" }),
			with(func(r *Recommendation) { r.ID = "b" }),
		))
	})
}

// An entry cached before the canonical order existed is ordered on read.
func TestGetRecommendationsForResources_CachedEntryIsOrdered(t *testing.T) {
	t.Parallel()

	plugin := &recordingRecClient{
		name: "p",
		recs: func(*proto.GetRecommendationsRequest) []*proto.Recommendation {
			return []*proto.Recommendation{orderRec("b", orderModify, "d", 1), orderRec("a", orderModify, "d", 1)}
		},
	}
	store := newRecCache(t)
	eng := New([]*pluginhost.Client{plugin.client()}, nil).WithCache(store)
	resources := []ResourceDescriptor{ec2("r-0")}
	ctx := context.Background()

	_, err := eng.GetRecommendationsForResources(ctx, resources)
	require.NoError(t, err)

	key := eng.recommendationsCacheKey(resources, nil, false)
	entry, err := store.Get(key)
	require.NoError(t, err)
	require.NotNil(t, entry)
	var stored RecommendationsResult
	require.NoError(t, json.Unmarshal(entry.Data, &stored))
	slices.Reverse(stored.Recommendations)
	data, err := json.Marshal(stored)
	require.NoError(t, err)
	require.NoError(t, store.Set(key, json.RawMessage(data)))

	result, err := eng.GetRecommendationsForResources(ctx, resources)
	require.NoError(t, err)
	assert.Equal(t, 1, plugin.calls(), "the second call is served from the cache")
	want := []orderKey{{"a", orderModify, "d", 1}, {"b", orderModify, "d", 1}}
	assert.Equal(t, want, orderKeys(result.Recommendations))
}
