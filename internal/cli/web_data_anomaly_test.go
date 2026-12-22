package cli

import (
	"context"
	"errors"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/engine/cache"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

func TestWebDataAnomalyRecommendationsSkipsScorerAndDismissals(t *testing.T) {
	t.Parallel()

	client := &anomalyRecommendationClient{recommendations: []*proto.Recommendation{
		anomalyProtoRecommendation("anom-1", anomalyRecsDBURN, 40, 120),
	}}
	eng, _, clients := anomalyRecsEngine(t, client)
	data := &webData{
		gate:             make(chan struct{}, 1),
		eng:              eng,
		clients:          clients,
		terraformSource:  true,
		terraformPlanned: anomalyRecsDescriptors(),
		fetchRecommendations: func(context.Context, *cobra.Command, *engine.Engine,
			[]engine.ResourceDescriptor, bool) (*engine.RecommendationsResult, error) {
			assert.Fail(t, "the anomalies fetch must not use the recommendations view's fetch")
			return nil, errors.New("unexpected recommendations fetch")
		},
		scoreRecommendations: func(context.Context, *cobra.Command, costRecommendationsParams,
			config.ResolvedScoring, []*pluginhost.Client, cache.Cache, *auditContext, scoringStack,
			*engine.RecommendationsResult) (bool, func(), error) {
			assert.Fail(t, "the anomalies fetch must never run the scorer")
			return false, func() {}, nil
		},
		mergeDismissed: func(context.Context, *engine.RecommendationsResult) error {
			assert.Fail(t, "the anomalies fetch must never merge dismissed records")
			return nil
		},
	}
	rows := []engine.OverviewRow{{URN: anomalyRecsDBURN}}

	result, err := data.anomalyRecommendations(context.Background(), rows)

	require.NoError(t, err)
	require.Len(t, result.Recommendations, 1)
	assert.Equal(t, "anom-1", result.Recommendations[0].ID)
	assert.Equal(t, []string{anomalyRecsDBURN}, client.asked)

	options := webSessionOptions(context.Background(), data, nil, nil, nil)
	assert.NotNil(t, options.AnomalyRecommendations, "the dashboard registers the provider")
}

// TestAnomalyInventoryKeepsDeletions pins that the CLI and the dashboard ask
// about a resource a preview deletes: its vendor anomaly is still listed.
func TestAnomalyInventoryKeepsDeletions(t *testing.T) {
	t.Parallel()

	deleting := engine.ResourceDescriptor{ID: anomalyRecsWebURN, Type: "aws:ec2/instance:Instance",
		Operation: engine.DiffOperationDelete}
	client := &anomalyRecommendationClient{}
	eng, _, clients := anomalyRecsEngine(t, client)
	data := &webData{
		gate: make(chan struct{}, 1), eng: eng, clients: clients,
		terraformSource: true, terraformPlanned: []engine.ResourceDescriptor{deleting},
	}
	rows := []engine.OverviewRow{{URN: anomalyRecsWebURN, Status: engine.StatusDeleting}}

	_, err := data.anomalyRecommendations(context.Background(), rows)
	require.NoError(t, err)
	assert.Equal(t, []string{anomalyRecsWebURN}, client.asked, "the dashboard asks about it")

	resources, snapshot := anomalyInventory(nil, []engine.ResourceDescriptor{deleting}, true)
	assert.Nil(t, snapshot, "Terraform input locates nothing")
	assert.Len(t, anomalyRecommendationResources(resources, rows), 1, "the CLI asks about it too")
}
