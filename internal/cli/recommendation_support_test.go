package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/rshade/ax-go/axtest"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	plugintesting "github.com/rshade/finfocus-spec/sdk/go/testing"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/engine/cache"
	"github.com/rshade/finfocus/internal/ingest"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/internal/support"
)

// supportPricer prices every resource and reports it past its support end.
type supportPricer struct {
	includeDismissedClient

	calls atomic.Int32
}

func (p *supportPricer) GetProjectedCost(
	_ context.Context, in *proto.GetProjectedCostRequest, _ ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	p.calls.Add(1)
	out := &proto.GetProjectedCostResponse{}
	for range in.Resources {
		out.Results = append(out.Results, &proto.CostResult{
			Currency: "USD", MonthlyCost: 100,
			SupportLifecycle: support.FromProto(&pbc.SupportLifecycle{
				Product: "postgresql", Version: "12", CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE,
				Phases: []*pbc.SupportPhaseWindow{
					{
						Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
						End:   timestamppb.New(time.Date(2025, 2, 28, 0, 0, 0, 0, time.UTC)),
					},
				},
			}),
		})
	}
	return out, nil
}

type capturingScorer struct {
	pbc.RecommendationScorerServiceClient

	sent []*pbc.Recommendation
}

func (s *capturingScorer) ScoreRecommendations(
	_ context.Context, in *pbc.ScoreRecommendationsRequest, _ ...grpc.CallOption,
) (*pbc.ScoreRecommendationsResponse, error) {
	s.sent = append(s.sent, in.GetRecommendations()...)
	return &pbc.ScoreRecommendationsResponse{}, nil
}

func TestScoringSupport_PricedResourceReachesTheScorer(t *testing.T) {
	t.Parallel()

	const urn = "urn:pulumi:dev::test::aws:rds/instance:Instance::db"
	on := config.ResolvedScoring{
		Enabled: true, Plugin: "mock", IdentifierMode: config.ScoringIdentifierPseudonymized, TimeoutSeconds: 5,
	}
	withheld := on
	withheld.FieldAllowlist = []string{"resource"}
	lifecycleOnly, vulnerabilitiesOnly := on, on
	lifecycleOnly.FieldAllowlist = []string{"resource", "support_lifecycle"}
	vulnerabilitiesOnly.FieldAllowlist = []string{"resource", "vulnerabilities"}
	tests := []struct {
		name          string
		cfg           config.ResolvedScoring
		resourceID    string
		wantPriced    bool
		wantLifecycle bool
	}{
		{"matched by cloud id", on, "db-1", true, true},
		{"matched by urn", on, urn, true, true},
		{"names no stack resource", on, "db-other", true, false},
		{"allowlist withholds it, so nothing is priced", withheld, "db-1", false, false},
		{"allowlist names support_lifecycle", lifecycleOnly, "db-1", true, true},
		{"allowlist names vulnerabilities", vulnerabilitiesOnly, "db-1", true, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			pricer := &supportPricer{}
			eng := engine.New([]*pluginhost.Client{{Name: "pricer", API: pricer}}, nil)
			resources := []engine.ResourceDescriptor{{
				ID: urn, Type: "aws:rds/instance:Instance", Provider: "aws",
				Properties: map[string]any{
					"instanceClass": "db.t3.micro", engine.PropertyPulumiCloudID: "db-1", "region": "us-east-1",
				},
			}}
			result := &engine.RecommendationsResult{Recommendations: []engine.Recommendation{
				{ID: "r1", ResourceID: tc.resourceID, Type: "MODIFY", Status: engine.RecommendationStatusActive},
			}}

			stack := scoringStack{eng: eng, inventory: resources, selected: resources}
			scorer := &capturingScorer{}
			_, err := scoreRecommendations(
				t.Context(), &bytes.Buffer{}, scorer, tc.cfg, nil, "1.0.0", "", stack, result, false)
			require.NoError(t, err)
			assert.Equal(t, tc.wantPriced, pricer.calls.Load() > 0)
			require.Len(t, scorer.sent, 1)
			sent := scorer.sent[0].GetResource()
			assert.Equal(t, tc.wantLifecycle, sent.GetSupportLifecycle().GetCurrentPhase() ==
				pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE)
			assert.Nil(t, result.Recommendations[0].ResourceInfo, "only the scorer sees the added data")

			var dry bytes.Buffer
			done, err := scoreRecommendations(
				t.Context(), &dry, scorer, tc.cfg, nil, "1.0.0", "", stack, result, true)
			require.NoError(t, err)
			assert.True(t, done)
			assert.Equal(t, tc.wantLifecycle, strings.Contains(dry.String(), "SUPPORT_PHASE_END_OF_LIFE"))
		})
	}
}

// The scores a scorer returns for the enriched copy land on the real
// recommendations, whose own resource description stays as the plugin sent it.
func TestScoringSupport_ScoresReachTheRecommendationsAndTheDataDoesNot(t *testing.T) {
	t.Parallel()

	harness := plugintesting.NewScorerHarness(plugintesting.NewMockRecommendationScorer())
	harness.Start(t)
	t.Cleanup(harness.Stop)
	resources := []engine.ResourceDescriptor{{ID: "db", Type: "aws:rds/instance:Instance", Provider: "aws"}}
	stack := scoringStack{
		eng:       engine.New([]*pluginhost.Client{{Name: "pricer", API: &supportPricer{}}}, nil),
		inventory: resources, selected: resources,
	}
	result := &engine.RecommendationsResult{Recommendations: []engine.Recommendation{
		{ID: "id-only", ResourceID: "db", ResourceInfo: &engine.RecommendationResourceInfo{}},
		{ID: "none", ResourceID: "db"},
	}}

	_, err := scoreRecommendations(t.Context(), &bytes.Buffer{}, harness.Client(),
		config.ResolvedScoring{Enabled: true, Plugin: "mock", TimeoutSeconds: 5},
		nil, "1.0.0", "", stack, result, false)
	require.NoError(t, err)
	assert.NotNil(t, result.Recommendations[0].Scores)
	assert.NotNil(t, result.Recommendations[1].Scores)
	assert.Equal(t, &engine.RecommendationResourceInfo{}, result.Recommendations[0].ResourceInfo)
	assert.Nil(t, result.Recommendations[1].ResourceInfo)
}

// The command reaches the scorer request with support data only when it scores.
//
//nolint:paralleltest // Swaps the plugin opener and builds root commands, which set process-wide state.
func TestCostRecommendations_SendsPricedSupportToTheScorer(t *testing.T) {
	preview, _ := setupLocateProject(t)
	require.NoError(t, os.WriteFile(filepath.Join(os.Getenv("FINFOCUS_HOME"), "config.hujson"),
		[]byte(`{"scoring": {"enabled": true, "plugin": "scorer"}}`), 0o600))
	pricer := &locatedSupportPricer{}
	scorer := &pluginhost.Client{Name: "scorer", API: &includeDismissedClient{}, Metadata: &proto.PluginMetadata{
		Capabilities: []string{pluginhost.CapabilityRecommendationScoring},
	}}
	clients := []*pluginhost.Client{{Name: "fake", API: pricer}, scorer}
	openRecommendationPlugins = func(
		context.Context, string, *auditContext,
	) ([]*pluginhost.Client, func(), error) {
		return clients, func() {}, nil
	}
	run := func(flag string) string {
		result := axtest.Run(t.Context(), t, NewRootCmd("v1.2.3"), []string{
			"cost", "recommendations", "--stack", "dev", "--pulumi-json", preview, "--output", "json", flag,
		})
		require.Zero(t, result.ExitCode, string(result.Stderr))
		return string(result.Stdout)
	}

	assert.NotContains(t, run("--no-scoring"), "SUPPORT_PHASE_END_OF_LIFE")
	assert.Zero(t, pricer.calls.Load(), "a run that does not score prices nothing")

	clients = clients[:1]
	assert.NotContains(t, run("--limit=0"), "SUPPORT_PHASE_END_OF_LIFE")
	assert.Zero(t, pricer.calls.Load(), "a run whose scorer is not installed prices nothing")

	clients = append(clients, scorer)
	assert.Contains(t, run("--scoring-dry-run"), "SUPPORT_PHASE_END_OF_LIFE")
}

// locatedSupportPricer recommends an action on a resource of the recorded stack.
type locatedSupportPricer struct{ supportPricer }

func (p *locatedSupportPricer) GetRecommendations(
	context.Context, *proto.GetRecommendationsRequest, ...grpc.CallOption,
) (*proto.GetRecommendationsResponse, error) {
	return &proto.GetRecommendationsResponse{Recommendations: []*proto.Recommendation{{
		ID: "rec-1", ResourceID: locateFixtureWebURN, ActionType: "RECOMMENDATION_ACTION_TYPE_MODIFY",
	}}}, nil
}

func TestWebRecommendations_SendPricedSupportToTheScorer(t *testing.T) {
	t.Parallel()

	const (
		kept    = "aws:rds/instance:Instance"
		dropped = "aws:ssm/parameter:Parameter"
	)
	tests := []struct {
		name     string
		twinID   string
		filter   []string
		wantSent bool
	}{
		{"unique cloud id", "other", nil, true},
		{"unique cloud id with a filter", "other", []string{"type=" + kept}, true},
		{"id shared with a resource the filter drops", "db-1", []string{"type=" + kept}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			scored := webScoredRecommendation(t, tc.filter, []ingest.StackExportResource{
				{URN: "urn:pulumi:dev::test::" + kept + "::db", Type: kept, ID: "db-1", Custom: true},
				{URN: "urn:pulumi:dev::test::" + dropped + "::twin", Type: dropped, ID: tc.twinID, Custom: true},
			})
			if !tc.wantSent {
				assert.Nil(t, scored.ResourceInfo)
				return
			}
			require.NotNil(t, scored.ResourceInfo)
			assert.Equal(t, pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE,
				scored.ResourceInfo.SupportLifecycle.ToProto().GetCurrentPhase())
		})
	}
}

// webScoredRecommendation returns the dashboard's recommendation for cloud ID
// db-1 as the scoring step receives it.
func webScoredRecommendation(
	t *testing.T, filter []string, state []ingest.StackExportResource,
) engine.Recommendation {
	t.Helper()
	ctx := t.Context()
	cfg := &config.Config{Scoring: &config.ScoringConfig{Enabled: true, Plugin: "scorer"}}
	data := newWebData(&cobra.Command{}, overviewParams{cfg: cfg, filter: filter},
		engine.DateRange{}, newAuditContext(ctx, "test", nil))
	publishWebTestState(t, data, state)
	data.eng = engine.New([]*pluginhost.Client{{Name: "pricer", API: &supportPricer{}}}, nil)
	data.fetchRecommendations = func(
		context.Context, *cobra.Command, *engine.Engine, []engine.ResourceDescriptor, bool,
	) (*engine.RecommendationsResult, error) {
		return &engine.RecommendationsResult{
			Recommendations: []engine.Recommendation{{ID: "r1", ResourceID: "db-1", Type: "MODIFY"}},
		}, nil
	}
	var scored []engine.Recommendation
	data.scoreRecommendations = func(
		ctx context.Context, _ *cobra.Command, _ costRecommendationsParams, cfg config.ResolvedScoring,
		_ []*pluginhost.Client, _ cache.Cache, _ *auditContext, stack scoringStack, result *engine.RecommendationsResult,
	) (bool, func(), error) {
		scored = withScoringSupport(ctx, stack, cfg, result.Recommendations)
		return false, func() {}, nil
	}

	shown, err := data.recommendations(ctx, false)
	require.NoError(t, err)
	require.Len(t, shown.Recommendations, 1)
	assert.Nil(t, shown.Recommendations[0].ResourceInfo, "the page shows only what the plugin sent")
	require.Len(t, scored, 1)
	return scored[0]
}

func TestWithScoringSupport_PricingFailureOnlyWarns(t *testing.T) {
	t.Parallel()

	var logged bytes.Buffer
	ctx, cancel := context.WithCancel(zerolog.New(&logged).WithContext(t.Context()))
	cancel()
	eng := engine.New([]*pluginhost.Client{{Name: "pricer", API: &supportPricer{}}}, nil)
	resources := []engine.ResourceDescriptor{{ID: "db", Type: "aws:rds/instance:Instance", Provider: "aws"}}
	recs := []engine.Recommendation{{ID: "r1", ResourceID: "db"}}

	scored := withScoringSupport(ctx, scoringStack{eng: eng, inventory: resources, selected: resources},
		config.ResolvedScoring{Enabled: true, Plugin: "scorer"}, recs)

	assert.Contains(t, logged.String(), "support data unavailable; scoring without it")
	assert.Nil(t, scored[0].ResourceInfo)
}

// partlyFailingPricer prices like supportPricer but fails for failingType.
type partlyFailingPricer struct{ supportPricer }

const failingType = "aws:lambda/function:Function"

func (p *partlyFailingPricer) GetProjectedCost(
	ctx context.Context, in *proto.GetProjectedCostRequest, opts ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	if in.Resources[0].Type == failingType {
		return nil, status.Error(codes.Unavailable, "pricing is down")
	}
	return p.supportPricer.GetProjectedCost(ctx, in, opts...)
}

func TestWithScoringSupport_OneFailedResourceKeepsTheOthers(t *testing.T) {
	t.Parallel()

	var logged bytes.Buffer
	ctx := zerolog.New(zerolog.SyncWriter(&logged)).WithContext(t.Context())
	eng := engine.New([]*pluginhost.Client{{Name: "pricer", API: &partlyFailingPricer{}}}, nil)
	resources := []engine.ResourceDescriptor{
		{ID: "db", Type: "aws:rds/instance:Instance", Provider: "aws"},
		{ID: "fn", Type: failingType, Provider: "aws"},
	}
	recs := []engine.Recommendation{{ID: "r1", ResourceID: "db"}, {ID: "r2", ResourceID: "fn"}}

	scored := withScoringSupport(ctx, scoringStack{eng: eng, inventory: resources, selected: resources},
		config.ResolvedScoring{Enabled: true, Plugin: "scorer"}, recs)

	require.NotNil(t, scored[0].ResourceInfo, "the priced resource keeps its support data")
	assert.NotNil(t, scored[0].ResourceInfo.SupportLifecycle)
	assert.Nil(t, scored[1].ResourceInfo)
	assert.Contains(t, logged.String(), "support data may be incomplete")
}

func TestCommitmentSupportWarning_UsesPricedResources(t *testing.T) {
	t.Parallel()

	resources := []engine.ResourceDescriptor{{
		ID: "urn:pulumi:dev::test::aws:rds/instance:Instance::db", Type: "aws:rds/instance:Instance", Provider: "aws",
		Properties: map[string]any{"instanceClass": "db.t3.micro", "region": "us-east-1"},
	}}
	run := func(term, region string) (*supportPricer, engine.Recommendation) {
		pricer := &supportPricer{}
		result := &engine.RecommendationsResult{Recommendations: []engine.Recommendation{{
			ID: "ri", ResourceID: "account:1", Type: "PURCHASE_COMMITMENT",
			ResourceInfo: &engine.RecommendationResourceInfo{SKU: "db.t3", Region: region},
			ActionDetail: &engine.RecommendationActionDetail{Commitment: &engine.CommitmentActionDetail{Term: term}},
		}}}
		eng := engine.New([]*pluginhost.Client{{Name: "pricer", API: pricer}}, nil)
		warnAboutCommitmentSupport(t.Context(), eng, resources, resources, result)
		return pricer, result.Recommendations[0]
	}

	pricer, rec := run("ONE_YEAR", "us-east-1")
	assert.Equal(t, int32(1), pricer.calls.Load())
	assert.Equal(t, "Commitment term (ONE_YEAR) extends past standard support end 2025-02-28 for 1 resource",
		rec.SupportWarning)

	pricer, rec = run("flexible", "us-east-1")
	assert.Zero(t, pricer.calls.Load(), "a term that cannot be read prices nothing")
	assert.Empty(t, rec.SupportWarning)

	_, rec = run("ONE_YEAR", "eu-west-1")
	assert.Empty(t, rec.SupportWarning, "a commitment in another region does not cover the resource")
}

// commitmentPricer recommends a commitment on a resource of the recorded stack.
type commitmentPricer struct{ supportPricer }

func (p *commitmentPricer) GetRecommendations(
	context.Context, *proto.GetRecommendationsRequest, ...grpc.CallOption,
) (*proto.GetRecommendationsResponse, error) {
	return &proto.GetRecommendationsResponse{Recommendations: []*proto.Recommendation{{
		ID: "ri", ResourceID: locateFixtureWebURN, ActionType: "RECOMMENDATION_ACTION_TYPE_PURCHASE_COMMITMENT",
		ActionDetail: &proto.RecommendationActionDetail{
			Commitment: &proto.CommitmentActionDetail{Term: "THREE_YEARS"},
		},
	}}}, nil
}

const wantCommitmentWarning = "Commitment term (THREE_YEARS) extends past standard support end 2025-02-28 for 1 resource"

//nolint:paralleltest // Swaps the plugin opener and builds root commands, which set process-wide state.
func TestCostRecommendations_WarnsAboutCommitmentSupport(t *testing.T) {
	preview, _ := setupLocateProject(t)
	openRecommendationPlugins = func(
		context.Context, string, *auditContext,
	) ([]*pluginhost.Client, func(), error) {
		return []*pluginhost.Client{{Name: "fake", API: &commitmentPricer{}}}, func() {}, nil
	}
	for _, output := range []string{"json", "table"} {
		result := axtest.Run(t.Context(), t, NewRootCmd("v1.2.3"), []string{
			"cost", "recommendations", "--stack", "dev", "--pulumi-json", preview, "--output", output,
		})
		require.Zero(t, result.ExitCode, string(result.Stderr))
		assert.Contains(t, string(result.Stdout), wantCommitmentWarning, output)
	}
}

func TestWebRecommendations_WarnAboutCommitmentSupport(t *testing.T) {
	t.Parallel()

	const urn = "urn:pulumi:dev::test::aws:rds/instance:Instance::db"
	data := newWebData(&cobra.Command{}, overviewParams{cfg: &config.Config{}},
		engine.DateRange{}, newAuditContext(t.Context(), "test", nil))
	publishWebTestState(t, data, []ingest.StackExportResource{
		{URN: urn, Type: "aws:rds/instance:Instance", ID: "db-1", Custom: true},
	})
	data.eng = engine.New([]*pluginhost.Client{{Name: "pricer", API: &supportPricer{}}}, nil)
	data.fetchRecommendations = func(
		context.Context, *cobra.Command, *engine.Engine, []engine.ResourceDescriptor, bool,
	) (*engine.RecommendationsResult, error) {
		return &engine.RecommendationsResult{Recommendations: []engine.Recommendation{{
			ID: "ri", ResourceID: urn, Type: "PURCHASE_COMMITMENT",
			ActionDetail: &engine.RecommendationActionDetail{
				Commitment: &engine.CommitmentActionDetail{Term: "THREE_YEARS"},
			},
		}}}, nil
	}

	shown, err := data.recommendations(t.Context(), false)
	require.NoError(t, err)
	require.Len(t, shown.Recommendations, 1)
	assert.Equal(t, wantCommitmentWarning, shown.Recommendations[0].SupportWarning)
}

func TestCommitmentSupportWarning_PricingFailureOnlyLogs(t *testing.T) {
	t.Parallel()

	var logged bytes.Buffer
	ctx, cancel := context.WithCancel(zerolog.New(&logged).WithContext(t.Context()))
	cancel()
	resources := []engine.ResourceDescriptor{{ID: "db", Type: "aws:rds/instance:Instance", Provider: "aws"}}
	result := &engine.RecommendationsResult{Recommendations: []engine.Recommendation{{
		ID: "ri", ResourceID: "db",
		ActionDetail: &engine.RecommendationActionDetail{Commitment: &engine.CommitmentActionDetail{Term: "ONE_YEAR"}},
	}}}

	warnAboutCommitmentSupport(ctx,
		engine.New([]*pluginhost.Client{{Name: "pricer", API: &supportPricer{}}}, nil), resources, resources, result)

	assert.Contains(t, logged.String(), "commitments are not checked against it")
	require.Len(t, result.Recommendations, 1)
	assert.Empty(t, result.Recommendations[0].SupportWarning)
}
