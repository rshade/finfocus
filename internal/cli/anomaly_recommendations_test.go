package cli

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/ingest"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

const (
	anomalyRecsDBURN  = "urn:pulumi:dev::app::aws:rds/instance:Instance::db"
	anomalyRecsWebURN = "urn:pulumi:dev::app::aws:ec2/instance:Instance::web"
)

// anomalyRecommendationClient answers GetRecommendations with fixed
// recommendations and records the resources and excluded ids each call sent.
type anomalyRecommendationClient struct {
	proto.CostSourceClient

	recommendations []*proto.Recommendation
	err             error

	mu       sync.Mutex
	asked    []string
	excluded []string
	calls    int
}

func (c *anomalyRecommendationClient) GetRecommendations(
	_ context.Context,
	req *proto.GetRecommendationsRequest,
	_ ...grpc.CallOption,
) (*proto.GetRecommendationsResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	for _, resource := range req.TargetResources {
		c.asked = append(c.asked, resource.ID)
	}
	c.excluded = append(c.excluded, req.ExcludedRecommendationIDs...)
	if c.err != nil {
		return nil, c.err
	}
	return &proto.GetRecommendationsResponse{Recommendations: c.recommendations}, nil
}

func (c *anomalyRecommendationClient) Supports(
	_ context.Context, _ *pbc.SupportsRequest, _ ...grpc.CallOption,
) (*pbc.SupportsResponse, error) {
	return &pbc.SupportsResponse{Supported: true}, nil
}

func (c *anomalyRecommendationClient) callCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

// anomalyProtoRecommendation is an ANOMALY recommendation with the typed
// detail, as the adapter hands it to the engine.
func anomalyProtoRecommendation(id, resourceID string, expected, observed float64) *proto.Recommendation {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	deviation := 4.2
	return &proto.Recommendation{
		ID:          id,
		Category:    "RECOMMENDATION_CATEGORY_ANOMALY",
		ActionType:  "RECOMMENDATION_ACTION_TYPE_INVESTIGATE",
		Description: "Spend spike",
		ResourceID:  resourceID,
		Source:      "flexera",
		Impact:      &proto.RecommendationImpact{Currency: "USD"},
		ActionDetail: &proto.RecommendationActionDetail{Anomaly: &proto.AnomalyActionDetail{
			WindowStart:     &start,
			WindowEnd:       &end,
			ExpectedCost:    &expected,
			ObservedCost:    &observed,
			Deviation:       &deviation,
			DeviationUnit:   "stddev",
			DetectionMethod: "ai_model",
		}},
	}
}

func anomalyRecsDescriptors() []engine.ResourceDescriptor {
	return []engine.ResourceDescriptor{
		{ID: anomalyRecsDBURN, Type: "aws:rds/instance:Instance", Provider: "aws",
			Properties: map[string]any{"instanceClass": "db.t3.micro"}},
		{ID: anomalyRecsWebURN, Type: "aws:ec2/instance:Instance", Provider: "aws",
			Properties: map[string]any{"instanceType": "t3.micro"}},
	}
}

// anomalyRecsEngine builds an engine over the fake client with an empty
// dismissal store in the test's own directory. Without one the engine loads,
// and can rewrite, the dismissal file of the user running the tests.
func anomalyRecsEngine(
	t *testing.T, client *anomalyRecommendationClient,
) (*engine.Engine, *config.DismissalStore, []*pluginhost.Client) {
	t.Helper()
	store, err := config.NewDismissalStore(filepath.Join(t.TempDir(), "dismissed.json"))
	require.NoError(t, err)
	clients := []*pluginhost.Client{{Name: "fake", API: client}}
	return engine.New(clients, nil).WithDismissalStore(store), store, clients
}

func TestFetchAnomalyRecommendations(t *testing.T) {
	t.Parallel()

	t.Run("asks only about the resources the rows list and marks entries active", func(t *testing.T) {
		t.Parallel()
		client := &anomalyRecommendationClient{recommendations: []*proto.Recommendation{
			anomalyProtoRecommendation("anom-1", anomalyRecsDBURN, 40, 120),
		}}
		eng, _, clients := anomalyRecsEngine(t, client)
		// --filter left only the database row.
		rows := []engine.OverviewRow{{URN: anomalyRecsDBURN, Type: "aws:rds/instance:Instance"}}

		result, err := fetchAnomalyRecommendations(
			context.Background(), eng, clients, nil, anomalyRecsDescriptors(), rows, nil)

		require.NoError(t, err)
		require.NotNil(t, result)
		assert.Equal(t, []string{anomalyRecsDBURN}, client.asked)
		require.Len(t, result.Recommendations, 1)
		rec := result.Recommendations[0]
		assert.Equal(t, statusActive, rec.Status)
		assert.Equal(t, anomalyRecsDBURN, rec.URN, "Terraform input locates through its descriptors")
		require.NotNil(t, rec.ActionDetail)
		require.NotNil(t, rec.ActionDetail.Anomaly, "the typed detail reaches the engine")
	})

	t.Run("a cloud id two resources share stays unmatched under a filter", func(t *testing.T) {
		t.Parallel()
		client := &anomalyRecommendationClient{recommendations: []*proto.Recommendation{
			anomalyProtoRecommendation("anom-1", "i-shared", 40, 120),
		}}
		eng, _, clients := anomalyRecsEngine(t, client)
		inventory := anomalyRecsDescriptors()
		for i := range inventory {
			inventory[i].Properties[ingest.PropertyTerraformCloudID] = "i-shared"
		}
		// --filter left only the database row.
		rows := []engine.OverviewRow{{URN: anomalyRecsDBURN, ResourceID: "i-shared"}}

		result, err := fetchAnomalyRecommendations(context.Background(), eng, clients, nil, inventory, rows, nil)

		require.NoError(t, err)
		require.Len(t, result.Recommendations, 1)
		assert.Empty(t, result.Recommendations[0].URN, "the whole inventory decides, not the filtered rows")
	})

	t.Run("a Pulumi stack locates through its snapshot", func(t *testing.T) {
		t.Parallel()
		client := &anomalyRecommendationClient{recommendations: []*proto.Recommendation{
			anomalyProtoRecommendation("anom-cloud", "p", 40, 120),
		}}
		eng, _, clients := anomalyRecsEngine(t, client)
		snapshot := locateFixtureSnapshot(t, filepath.Join(locateFixtureDir(t), "program-edited"))
		rows := []engine.OverviewRow{{URN: locateFixturePacked}}

		result, err := fetchAnomalyRecommendations(
			context.Background(), eng, clients, nil, snapshot.Descriptors(), rows, snapshot)

		require.NoError(t, err)
		require.Len(t, result.Recommendations, 1)
		assert.Equal(t, locateFixturePacked, result.Recommendations[0].URN, "the cloud id names its resource")
	})

	t.Run("a dismissed anomaly is excluded as any recommendation is", func(t *testing.T) {
		t.Parallel()
		client := &anomalyRecommendationClient{}
		eng, store, clients := anomalyRecsEngine(t, client)
		require.NoError(t, store.Set(&config.DismissalRecord{
			RecommendationID: "anom-dismissed",
			Status:           config.StatusDismissed,
			Reason:           "DISMISSAL_REASON_BUSINESS_CONSTRAINT",
			DismissedAt:      time.Now(),
		}))
		rows := []engine.OverviewRow{{URN: anomalyRecsDBURN, Type: "aws:rds/instance:Instance"}}

		_, err := fetchAnomalyRecommendations(
			context.Background(), eng, clients, nil, anomalyRecsDescriptors(), rows, nil)

		require.NoError(t, err)
		assert.Equal(t, []string{"anom-dismissed"}, client.excluded)
	})

	t.Run("no listed resource asks no plugin", func(t *testing.T) {
		t.Parallel()
		client := &anomalyRecommendationClient{}
		eng, _, clients := anomalyRecsEngine(t, client)

		result, err := fetchAnomalyRecommendations(
			context.Background(), eng, clients, nil, anomalyRecsDescriptors(), nil, nil)

		require.NoError(t, err)
		require.NotNil(t, result)
		assert.Empty(t, result.Recommendations)
		assert.Zero(t, client.callCount())
	})

	t.Run("a plugin failure is recorded on the result", func(t *testing.T) {
		t.Parallel()
		client := &anomalyRecommendationClient{err: errors.New("vendor API down")}
		eng, _, clients := anomalyRecsEngine(t, client)
		rows := []engine.OverviewRow{{URN: anomalyRecsWebURN}}

		result, err := fetchAnomalyRecommendations(
			context.Background(), eng, clients, nil, anomalyRecsDescriptors(), rows, nil)

		vendor := engine.VendorRecommendationsFrom(result, err, time.Now())
		assert.True(t, vendor.Unavailable)
	})

	t.Run("a missing engine is an error", func(t *testing.T) {
		t.Parallel()
		rows := []engine.OverviewRow{{URN: anomalyRecsWebURN}}

		_, err := fetchAnomalyRecommendations(
			context.Background(), nil, nil, nil, anomalyRecsDescriptors(), rows, nil)

		require.Error(t, err)
	})
}

func TestAnomalyRecommendationResources(t *testing.T) {
	t.Parallel()

	replaced := engine.ResourceDescriptor{ID: anomalyRecsWebURN, Type: "aws:ec2/instance:Instance",
		Operation: "delete-replaced"}
	resources := append(anomalyRecsDescriptors(), replaced)
	rows := []engine.OverviewRow{{URN: anomalyRecsWebURN}, {URN: anomalyRecsDBURN}, {URN: "urn:not-a-descriptor"}}

	got := anomalyRecommendationResources(resources, rows)

	ids := make([]string, 0, len(got))
	for _, resource := range got {
		ids = append(ids, resource.ID)
		assert.NotEqual(
			t,
			"delete-replaced",
			resource.Operation,
			"the resource a replacement removes is not asked about",
		)
	}
	sort.Strings(ids)
	assert.Equal(t, []string{anomalyRecsWebURN, anomalyRecsDBURN}, ids)
}
