package scoring

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/durationpb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine/cache"
)

func TestContractSessionAcrossBatches(t *testing.T) {
	t.Parallel()
	scorer := &fakeScorer{}
	svc := New(scorer, Options{
		IdentifierMode: config.ScoringIdentifierPseudonymized,
		ProbeBatchSize: 10,
	})
	first, err := svc.Score(context.Background(), recs(25), true)
	require.NoError(t, err)

	outcome, err := svc.Score(context.Background(), recs(25), true)
	require.NoError(t, err)
	require.Len(t, outcome.Requests, 3)
	session := outcome.Requests[0].GetSessionId()
	assert.NotEmpty(t, session)
	assert.NotEqual(t, first.Requests[0].GetSessionId(), session)
	for _, request := range outcome.Requests {
		assert.Equal(t, session, request.GetSessionId())
	}
}

func TestContractAdvertisedLimitAndStableTokens(t *testing.T) {
	t.Parallel()
	scorer := &fakeScorer{}
	input := recs(25)
	input[10].ResourceID = input[0].ResourceID
	svc := newService(t, scorer, Options{AdvertisedMaxBatchSize: 10})
	outcome, err := svc.Score(context.Background(), input, false)
	require.NoError(t, err)
	assert.Equal(t, 25, outcome.Summary.Scored)
	require.Len(t, scorer.requests, 3)
	session := scorer.requests[0].GetSessionId()
	assert.NotEmpty(t, session)
	for _, request := range scorer.requests {
		assert.LessOrEqual(t, len(request.GetRecommendations()), 10)
		assert.Equal(t, session, request.GetSessionId())
	}
	firstID := scorer.requests[0].GetRecommendations()[0].GetResource().GetId()
	matches := 0
	for _, request := range scorer.requests {
		for _, recommendation := range request.GetRecommendations() {
			if recommendation.GetResource().GetId() == firstID {
				matches++
			}
		}
	}
	assert.Equal(t, 2, matches)
}

func TestContractValidityAndSummary(t *testing.T) {
	t.Parallel()
	store := newMemCache()
	validity := 50 * time.Millisecond
	scorer := &fakeScorer{handler: func(
		req *pbc.ScoreRecommendationsRequest,
	) (*pbc.ScoreRecommendationsResponse, error) {
		response := okResponse(req, "primary", 10)
		response.Scorer.Models = []string{"primary", "secondary"}
		response.Scorer.ProviderRequestIds = []string{"request-1", "request-2"}
		response.Scorer.ValidFor = durationpb.New(validity)
		return response, nil
	}}
	opts := Options{Cache: store, ScorerName: "fake", PluginVersion: "1.0"}
	first, err := New(scorer, opts).Score(context.Background(), recs(1), false)
	require.NoError(t, err)
	assert.Equal(t, []string{"primary", "secondary"}, first.Summary.Models)
	assert.Equal(t, []string{"request-1", "request-2"}, first.Summary.ProviderRequestIDs)
	second, err := New(scorer, opts).Score(context.Background(), recs(1), false)
	require.NoError(t, err)
	assert.Equal(t, 1, second.Summary.FromCache)
	assert.Empty(t, second.Summary.ProviderRequestIDs)
	time.Sleep(validity + 10*time.Millisecond)
	third, err := New(scorer, opts).Score(context.Background(), recs(1), false)
	require.NoError(t, err)
	assert.Equal(t, 0, third.Summary.FromCache)
	assert.Equal(t, 2, scorer.calls())
	for key, data := range store.entries {
		if cache.BucketFromKey(key) == cache.BucketScores && !strings.HasSuffix(key, "_model") {
			assert.NotContains(t, string(data), "request-1")
		}
	}
}

func TestContractOmittedFields(t *testing.T) {
	t.Parallel()
	svc := New(&fakeScorer{}, Options{
		FieldAllowlist: []string{"category", "resource", "vulnerabilities"},
	})
	outcome, err := svc.Score(context.Background(), recs(1), true)
	require.NoError(t, err)
	require.Len(t, outcome.Requests, 1)
	request := outcome.Requests[0]
	assert.Contains(t, request.GetOmittedFields(), "metadata")
	assert.Contains(t, request.GetOmittedFields(), "resource.support_lifecycle")
}

func TestContractCacheInputs(t *testing.T) {
	t.Parallel()
	opts := Options{Cache: newMemCache(), ScorerName: "fake"}
	scorer := &fakeScorer{}
	input := recs(1)
	for i := range 3 {
		if i == 1 {
			now := time.Now()
			input[0].CreatedAt = &now
		}
		if i == 2 {
			opts.AdvertisedSignals = []pbc.ScoreSignal{pbc.ScoreSignal_SCORE_SIGNAL_RISK}
		}
		result, err := New(scorer, opts).Score(t.Context(), input, false)
		require.NoError(t, err)
		assert.Zero(t, result.Summary.FromCache)
	}
}

func TestContractSignalCache(t *testing.T) {
	t.Parallel()
	opts := Options{Cache: newMemCache(), AdvertisedSignals: []pbc.ScoreSignal{
		pbc.ScoreSignal_SCORE_SIGNAL_PRIORITY, pbc.ScoreSignal_SCORE_SIGNAL_RISK,
		pbc.ScoreSignal_SCORE_SIGNAL_DUPLICATE_GROUP,
	}}
	scorer := &fakeScorer{}
	svc := newService(t, scorer, opts)
	first, err := svc.Score(t.Context(), recs(1), false)
	require.NoError(t, err)
	require.Equal(t, 1, first.Summary.Scored)
	second, err := svc.Score(t.Context(), recs(1), false)
	require.NoError(t, err)
	assert.Equal(t, 1, second.Summary.FromCache)
	assert.Equal(t, 1, scorer.calls())
}
