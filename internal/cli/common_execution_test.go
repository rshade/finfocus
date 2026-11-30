package cli

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
	pulumidetect "github.com/rshade/finfocus/internal/pulumi"
)

// mockRecommendationFetcher implements recommendationFetcher for testing.
type mockRecommendationFetcher struct {
	result *engine.RecommendationsResult
	err    error
}

func (m *mockRecommendationFetcher) GetRecommendationsForResources(
	_ context.Context,
	_ []engine.ResourceDescriptor,
) (*engine.RecommendationsResult, error) {
	return m.result, m.err
}

func TestFetchAndMergeRecommendations(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		resources   []engine.ResourceDescriptor
		results     []engine.CostResult
		fetcher     *mockRecommendationFetcher
		wantRecs    map[int][]string // result index -> expected rec types
		wantNilRecs []int            // result indices expected to have nil Recommendations
	}{
		{
			name: "successful merge by ResourceID",
			resources: []engine.ResourceDescriptor{
				{ID: "res-1", Type: "aws:ec2:Instance"},
				{ID: "res-2", Type: "aws:rds:Instance"},
			},
			results: []engine.CostResult{
				{ResourceID: "res-1", Monthly: 10.0},
				{ResourceID: "res-2", Monthly: 50.0},
			},
			fetcher: &mockRecommendationFetcher{
				result: &engine.RecommendationsResult{
					Recommendations: []engine.Recommendation{
						{
							ResourceID:       "res-1",
							Type:             "RIGHTSIZE",
							Description:      "Switch to t3.small",
							EstimatedSavings: 5.0,
							Currency:         "USD",
						},
						{
							ResourceID:  "res-2",
							Type:        "TERMINATE",
							Description: "Idle resource",
						},
					},
				},
			},
			wantRecs: map[int][]string{
				0: {"RIGHTSIZE"},
				1: {"TERMINATE"},
			},
		},
		{
			name: "empty recommendations no-op",
			results: []engine.CostResult{
				{ResourceID: "res-1", Monthly: 10.0},
			},
			fetcher: &mockRecommendationFetcher{
				result: &engine.RecommendationsResult{
					Recommendations: nil,
				},
			},
			wantNilRecs: []int{0},
		},
		{
			name: "nil result from fetcher no-op",
			results: []engine.CostResult{
				{ResourceID: "res-1", Monthly: 10.0},
			},
			fetcher: &mockRecommendationFetcher{
				result: nil,
			},
			wantNilRecs: []int{0},
		},
		{
			name: "fetch error logs warning and returns gracefully",
			results: []engine.CostResult{
				{ResourceID: "res-1", Monthly: 10.0},
			},
			fetcher: &mockRecommendationFetcher{
				err: errors.New("plugin unavailable"),
			},
			wantNilRecs: []int{0},
		},
		{
			name: "recommendation with empty ResourceID is skipped",
			results: []engine.CostResult{
				{ResourceID: "", Monthly: 10.0},
			},
			fetcher: &mockRecommendationFetcher{
				result: &engine.RecommendationsResult{
					Recommendations: []engine.Recommendation{
						{
							ResourceID:  "",
							Type:        "RIGHTSIZE",
							Description: "Should be skipped",
						},
					},
				},
			},
			wantNilRecs: []int{0},
		},
		{
			name: "mixed empty and valid ResourceID recommendations only merge valid",
			resources: []engine.ResourceDescriptor{
				{ID: "res-1", Type: "aws:ec2:Instance"},
			},
			results: []engine.CostResult{
				{ResourceID: "res-1", Monthly: 10.0},
				{ResourceID: "", Monthly: 1.0},
			},
			fetcher: &mockRecommendationFetcher{
				result: &engine.RecommendationsResult{
					Recommendations: []engine.Recommendation{
						{
							ResourceID:  "",
							Type:        "TERMINATE",
							Description: "Skipped",
						},
						{
							ResourceID:  "res-1",
							Type:        "RIGHTSIZE",
							Description: "Resize",
						},
					},
				},
			},
			wantRecs:    map[int][]string{0: {"RIGHTSIZE"}},
			wantNilRecs: []int{1},
		},
		{
			name: "multiple resources with partial recommendation coverage",
			resources: []engine.ResourceDescriptor{
				{ID: "res-1", Type: "aws:ec2:Instance"},
				{ID: "res-2", Type: "aws:rds:Instance"},
				{ID: "res-3", Type: "aws:s3:Bucket"},
			},
			results: []engine.CostResult{
				{ResourceID: "res-1", Monthly: 10.0},
				{ResourceID: "res-2", Monthly: 50.0},
				{ResourceID: "res-3", Monthly: 5.0},
			},
			fetcher: &mockRecommendationFetcher{
				result: &engine.RecommendationsResult{
					Recommendations: []engine.Recommendation{
						{
							ResourceID:  "res-1",
							Type:        "RIGHTSIZE",
							Description: "Resize",
						},
						{
							ResourceID:       "res-1",
							Type:             "MIGRATE",
							Description:      "Use Graviton",
							EstimatedSavings: 8.0,
							Currency:         "USD",
						},
					},
				},
			},
			wantRecs:    map[int][]string{0: {"RIGHTSIZE", "MIGRATE"}},
			wantNilRecs: []int{1, 2},
		},
		{
			name: "match by pulumi:cloudId when plugin returns cloud-native IDs",
			resources: []engine.ResourceDescriptor{
				{
					ID:   "urn:pulumi:dev::proj::aws:eks/cluster:Cluster::my-cluster",
					Type: "aws:eks/cluster:Cluster",
					Properties: map[string]interface{}{
						"pulumi:cloudId": "my-cluster-eksCluster-90b4099",
						"pulumi:urn":     "urn:pulumi:dev::proj::aws:eks/cluster:Cluster::my-cluster",
					},
				},
				{
					ID:   "urn:pulumi:dev::proj::aws:ec2/securityGroup:SecurityGroup::my-sg",
					Type: "aws:ec2/securityGroup:SecurityGroup",
					Properties: map[string]interface{}{
						"pulumi:cloudId": "sg-01c95cf41a7b7565c",
						"pulumi:urn":     "urn:pulumi:dev::proj::aws:ec2/securityGroup:SecurityGroup::my-sg",
					},
				},
			},
			results: []engine.CostResult{
				{ResourceID: "urn:pulumi:dev::proj::aws:eks/cluster:Cluster::my-cluster", Monthly: 100.0},
				{ResourceID: "urn:pulumi:dev::proj::aws:ec2/securityGroup:SecurityGroup::my-sg", Monthly: 0.0},
			},
			fetcher: &mockRecommendationFetcher{
				result: &engine.RecommendationsResult{
					Recommendations: []engine.Recommendation{
						{
							ResourceID:       "my-cluster-eksCluster-90b4099",
							Type:             "RIGHTSIZE",
							Description:      "Consider smaller cluster",
							EstimatedSavings: 20.0,
						},
						{
							ResourceID:  "sg-01c95cf41a7b7565c",
							Type:        "DELETE_UNUSED",
							Description: "Unused security group",
						},
					},
				},
			},
			wantRecs: map[int][]string{
				0: {"RIGHTSIZE"},
				1: {"DELETE_UNUSED"},
			},
		},
		{
			name: "match by pulumi:arn when plugin returns ARN-based IDs",
			resources: []engine.ResourceDescriptor{
				{
					ID:   "urn:pulumi:dev::proj::aws:ec2:Instance::web-server",
					Type: "aws:ec2:Instance",
					Properties: map[string]interface{}{
						"pulumi:cloudId": "i-0abc123",
						"pulumi:arn":     "arn:aws:ec2:us-west-2:123456789:instance/i-0abc123",
					},
				},
			},
			results: []engine.CostResult{
				{ResourceID: "urn:pulumi:dev::proj::aws:ec2:Instance::web-server", Monthly: 50.0},
			},
			fetcher: &mockRecommendationFetcher{
				result: &engine.RecommendationsResult{
					Recommendations: []engine.Recommendation{
						{
							ResourceID:  "arn:aws:ec2:us-west-2:123456789:instance/i-0abc123",
							Type:        "RIGHTSIZE",
							Description: "Switch to t3.small",
						},
					},
				},
			},
			wantRecs: map[int][]string{0: {"RIGHTSIZE"}},
		},
		{
			name: "primary URN match takes precedence over alt ID",
			resources: []engine.ResourceDescriptor{
				{
					ID:   "res-1",
					Type: "aws:ec2:Instance",
					Properties: map[string]interface{}{
						"pulumi:cloudId": "i-0abc123",
					},
				},
			},
			results: []engine.CostResult{
				{ResourceID: "res-1", Monthly: 50.0},
			},
			fetcher: &mockRecommendationFetcher{
				result: &engine.RecommendationsResult{
					Recommendations: []engine.Recommendation{
						{
							ResourceID:  "res-1",
							Type:        "RIGHTSIZE",
							Description: "From URN match",
						},
					},
				},
			},
			wantRecs: map[int][]string{0: {"RIGHTSIZE"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fetchAndMergeRecommendations(context.Background(), tt.fetcher, tt.resources, tt.results)

			for idx, wantTypes := range tt.wantRecs {
				require.Len(t, tt.results[idx].Recommendations, len(wantTypes),
					"result[%d] recommendation count mismatch", idx)
				for j, wantType := range wantTypes {
					assert.Equal(t, wantType, tt.results[idx].Recommendations[j].Type,
						"result[%d].Recommendations[%d].Type", idx, j)
				}
			}
			for _, idx := range tt.wantNilRecs {
				assert.Nil(t, tt.results[idx].Recommendations,
					"result[%d].Recommendations should be nil", idx)
			}
		})
	}
}

func TestDetectPulumiProject_NoBinary(t *testing.T) {
	// When the Pulumi binary is not on PATH, detectPulumiProject should fail
	// with a "find pulumi binary" error.
	t.Setenv("PATH", t.TempDir()) // empty PATH — no pulumi binary

	_, _, err := detectPulumiProject(context.Background(), "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "find pulumi binary")
}

func TestDetectPulumiProject_NoProject(t *testing.T) {
	// Skip if no pulumi binary on real PATH (CI without pulumi installed).
	if _, err := pulumidetect.FindBinary(); err != nil {
		t.Skip("pulumi binary not available")
	}

	// Run from a temp dir with no Pulumi.yaml so project detection fails.
	t.Chdir(t.TempDir())

	_, _, err := detectPulumiProject(context.Background(), "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "find pulumi project")
}

func TestExtractCurrencyFromResults(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		results      []engine.CostResult
		wantCurrency string
		wantMixed    bool
	}{
		{
			name:         "no results defaults to USD",
			results:      nil,
			wantCurrency: "USD",
		},
		{
			name: "single currency",
			results: []engine.CostResult{
				{Currency: "EUR"},
				{Currency: "EUR"},
			},
			wantCurrency: "EUR",
		},
		{
			name: "mixed currencies",
			results: []engine.CostResult{
				{Currency: "USD"},
				{Currency: "EUR"},
			},
			wantCurrency: "USD",
			wantMixed:    true,
		},
		{
			name: "empty currency defaults to USD",
			results: []engine.CostResult{
				{Currency: ""},
			},
			wantCurrency: "USD",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			currency, mixed := extractCurrencyFromResults(tt.results)
			assert.Equal(t, tt.wantCurrency, currency)
			assert.Equal(t, tt.wantMixed, mixed)
		})
	}
}

func TestBuildAltIDIndex(t *testing.T) {
	t.Parallel()

	resources := []engine.ResourceDescriptor{
		{
			ID:   "urn:pulumi:dev::proj::aws:eks/cluster:Cluster::my-cluster",
			Type: "aws:eks/cluster:Cluster",
			Properties: map[string]interface{}{
				"pulumi:cloudId": "my-cluster-90b4099",
				"pulumi:arn":     "arn:aws:eks:us-west-2:123:cluster/my-cluster-90b4099",
				"id":             "my-cluster-90b4099",
			},
		},
		{
			ID:         "urn:pulumi:dev::proj::aws:iam/role:Role::role",
			Type:       "aws:iam/role:Role",
			Properties: map[string]interface{}{},
		},
		{
			ID:   "urn:pulumi:dev::proj::aws:ec2/instance:Instance::web",
			Type: "aws:ec2/instance:Instance",
			Properties: map[string]interface{}{
				"pulumi:cloudId": "i-0abc123",
			},
		},
	}
	results := []engine.CostResult{
		{ResourceID: "urn:pulumi:dev::proj::aws:eks/cluster:Cluster::my-cluster"},
		{ResourceID: "urn:pulumi:dev::proj::aws:iam/role:Role::role"},
		{ResourceID: "urn:pulumi:dev::proj::aws:ec2/instance:Instance::web"},
	}

	altMap := buildAltIDIndex(resources, results)

	// Cloud ID maps to correct result index
	v, ok := altMap["my-cluster-90b4099"]
	require.True(t, ok, "key should exist in altMap")
	assert.Equal(t, 0, v)

	v, ok = altMap["arn:aws:eks:us-west-2:123:cluster/my-cluster-90b4099"]
	require.True(t, ok, "key should exist in altMap")
	assert.Equal(t, 0, v)

	v, ok = altMap["i-0abc123"]
	require.True(t, ok, "key should exist in altMap")
	assert.Equal(t, 2, v)

	// Resource with no properties has no alt IDs
	_, hasRole := altMap["urn:pulumi:dev::proj::aws:iam/role:Role::role"]
	assert.False(t, hasRole, "URN should not appear as alt ID")
}

func TestCreateRouterForEngine_NilConfig(t *testing.T) {
	t.Parallel()

	// Passing a nil cfg should return nil without panicking.
	ctx := context.Background()
	result := createRouterForEngine(ctx, nil, nil)
	assert.Nil(t, result, "nil config should return nil router")
}

func TestCreateRouterForEngine_EmptyClients(t *testing.T) {
	t.Parallel()

	// A config with no routing section should return nil regardless of clients.
	ctx := context.Background()
	result := createRouterForEngine(ctx, &config.Config{}, []*pluginhost.Client{})
	assert.Nil(t, result, "no routing config should return nil regardless of clients")
}

//nolint:paralleltest // SetGlobalConfig replaces the process-wide global config singleton
func TestEvaluateBudgetStatusWithoutRender_SuppressesBudgetOutput(t *testing.T) {
	config.SetGlobalConfig(&config.Config{
		Cost: config.CostConfig{
			Budgets: &config.BudgetsConfig{
				Global: &config.ScopedBudget{
					Amount:   1000.0,
					Currency: "USD",
				},
			},
		},
	})
	t.Cleanup(config.ResetGlobalConfigForTest)

	cmd := &cobra.Command{}
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetContext(context.Background())

	results := []engine.CostResult{{Monthly: 125.0, Currency: "USD"}}
	spend := budgetSpend{Results: results, Total: 125.0, Basis: engine.SpendBasisFullPeriod}
	err := evaluateBudgetStatusWithoutRender(cmd, spend, BudgetFlagOverrides{})
	require.NoError(t, err)
	assert.Empty(t, out.String(), "silent budget evaluation should not render budget text")
}

//nolint:paralleltest // SetGlobalConfig replaces the process-wide global config singleton
func TestEvaluateBudgetStatus_RendersBudgetOutput(t *testing.T) {
	config.SetGlobalConfig(&config.Config{
		Cost: config.CostConfig{
			Budgets: &config.BudgetsConfig{
				Global: &config.ScopedBudget{
					Amount:   1000.0,
					Currency: "USD",
				},
			},
		},
	})
	t.Cleanup(config.ResetGlobalConfigForTest)

	cmd := &cobra.Command{}
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetContext(context.Background())

	results := []engine.CostResult{{Monthly: 125.0, Currency: "USD"}}
	spend := budgetSpend{Results: results, Total: 125.0, Basis: engine.SpendBasisFullPeriod}
	err := evaluateBudgetStatus(cmd, spend, BudgetFlagOverrides{})
	require.NoError(t, err)
	assert.Contains(t, out.String(), "BUDGET STATUS")
}

func BenchmarkCreateRouterForEngine(b *testing.B) {
	ctx := context.Background()
	clients := []*pluginhost.Client{}
	b.ResetTimer()
	for range b.N {
		_ = createRouterForEngine(ctx, nil, clients)
	}
}

func BenchmarkCreateRouterForEngine_WithConfig(b *testing.B) {
	ctx := context.Background()
	cfg := &config.Config{
		Routing: &config.RoutingConfig{
			Plugins: []config.PluginRouting{
				{Name: "test-plugin", Priority: 10},
			},
		},
	}
	clients := []*pluginhost.Client{}
	b.ResetTimer()
	for range b.N {
		_ = createRouterForEngine(ctx, cfg, clients)
	}
}

func TestLoadAndMapResources_NilAudit_NoPanic(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	assert.NotPanics(t, func() {
		_, err := loadAndMapResources(ctx, "/path/does/not/exist.json", nil)
		require.Error(t, err)
	})
}

func TestOpenPlugins_NilAudit_NoPanic(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	var clients []*pluginhost.Client
	var cleanup func()
	var err error

	assert.NotPanics(t, func() {
		clients, cleanup, err = openPlugins(ctx, "__nonexistent_adapter__", nil)
	})

	if err != nil {
		assert.Nil(t, clients)
		assert.Nil(t, cleanup)
	} else {
		// Registry may return 0 plugins without error; verify cleanup is safe.
		require.NotNil(t, cleanup)
		cleanup()
	}
}

func TestConvertDescriptorsToHistoryState_Tags(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		resources []engine.ResourceDescriptor
		wantTags  []map[string]string
	}{
		{
			name: "descriptor with tags populates Tags",
			resources: []engine.ResourceDescriptor{
				{
					ID:       "urn:pulumi:aws:ec2:instance:Web",
					Type:     "aws:ec2/instance:Instance",
					Provider: "aws",
					Properties: map[string]interface{}{
						"pulumi:cloudId": "i-0abc123",
						"tags": map[string]interface{}{
							"Name":        "web-server",
							"Environment": "prod",
						},
					},
				},
			},
			wantTags: []map[string]string{
				{"Name": "web-server", "Environment": "prod"},
			},
		},
		{
			name: "tagsAll takes precedence over tags",
			resources: []engine.ResourceDescriptor{
				{
					ID:       "urn:pulumi:aws:ec2:instance:Web",
					Type:     "aws:ec2/instance:Instance",
					Provider: "aws",
					Properties: map[string]interface{}{
						"pulumi:cloudId": "i-0abc123",
						"tags":           map[string]interface{}{"Name": "web-server"},
						"tagsAll": map[string]interface{}{
							"Name":        "web-server",
							"Environment": "prod",
						},
					},
				},
			},
			wantTags: []map[string]string{
				{"Name": "web-server", "Environment": "prod"},
			},
		},
		{
			name: "descriptor without tags produces empty map",
			resources: []engine.ResourceDescriptor{
				{
					ID:       "urn:pulumi:aws:ec2:instance:Web",
					Type:     "aws:ec2/instance:Instance",
					Provider: "aws",
					Properties: map[string]interface{}{
						"pulumi:cloudId": "i-0abc123",
					},
				},
			},
			wantTags: []map[string]string{{}},
		},
		{
			name: "descriptor without cloudID is skipped",
			resources: []engine.ResourceDescriptor{
				{
					ID:       "urn:pulumi:aws:ec2:instance:Web",
					Type:     "aws:ec2/instance:Instance",
					Provider: "aws",
				},
			},
			wantTags: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := convertDescriptorsToHistoryState(tt.resources)
			require.Len(t, result, len(tt.wantTags))
			for i, want := range tt.wantTags {
				assert.Equal(t, want, result[i].Tags)
				assert.NotNil(t, result[i].Tags)
			}
		})
	}
}

func TestConvertEngineStateToHistoryState_Tags(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		resources []engine.StateResource
		wantTags  []map[string]string
	}{
		{
			name: "resource with tags populates Tags",
			resources: []engine.StateResource{
				{
					URN:  "urn:pulumi:aws:ec2:instance:Web",
					ID:   "i-0abc123",
					Type: "aws:ec2/instance:Instance",
					Properties: map[string]interface{}{
						"tags": map[string]interface{}{
							"Name": "web-server",
						},
					},
				},
			},
			wantTags: []map[string]string{
				{"Name": "web-server"},
			},
		},
		{
			name: "resource without tags produces empty map",
			resources: []engine.StateResource{
				{
					URN:  "urn:pulumi:aws:ec2:instance:Web",
					ID:   "i-0abc123",
					Type: "aws:ec2/instance:Instance",
				},
			},
			wantTags: []map[string]string{{}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := convertEngineStateToHistoryState(tt.resources)
			require.Len(t, result, len(tt.wantTags))
			for i, want := range tt.wantTags {
				assert.Equal(t, want, result[i].Tags)
				assert.NotNil(t, result[i].Tags)
			}
		})
	}
}
