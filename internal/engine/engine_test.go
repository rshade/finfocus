package engine_test

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/test/mocks/plugin"
)

func TestAggregateResults(t *testing.T) {
	t.Parallel()

	results := []engine.CostResult{
		{
			ResourceType: "aws:ec2:Instance",
			ResourceID:   "i-123",
			Adapter:      "aws-plugin",
			Currency:     "USD",
			Monthly:      10.0,
			Hourly:       0.014,
		},
		{
			ResourceType: "aws:rds:Instance",
			ResourceID:   "db-456",
			Adapter:      "aws-plugin",
			Currency:     "USD",
			Monthly:      50.0,
			Hourly:       0.068,
		},
		{
			ResourceType: "azure:compute:VirtualMachine",
			ResourceID:   "vm-789",
			Adapter:      "local-spec",
			Currency:     "USD",
			Monthly:      25.0,
			Hourly:       0.034,
		},
	}

	aggregated := engine.AggregateResults(results)

	// Check summary totals
	assert.InDelta(t, 85.0, aggregated.Summary.TotalMonthly, 0.01)
	assert.InDelta(t, 0.116, aggregated.Summary.TotalHourly, 0.001)
	assert.Equal(t, "USD", aggregated.Summary.Currency)

	// Check provider breakdown
	assert.InDelta(t, 60.0, aggregated.Summary.ByProvider["aws"], 0.01)
	assert.InDelta(t, 25.0, aggregated.Summary.ByProvider["azure"], 0.01)

	// Check service breakdown
	assert.InDelta(t, 10.0, aggregated.Summary.ByService["ec2"], 0.01)
	assert.InDelta(t, 50.0, aggregated.Summary.ByService["rds"], 0.01)
	assert.InDelta(t, 25.0, aggregated.Summary.ByService["compute"], 0.01)

	// Check adapter breakdown
	assert.InDelta(t, 60.0, aggregated.Summary.ByAdapter["aws-plugin"], 0.01)
	assert.InDelta(t, 25.0, aggregated.Summary.ByAdapter["local-spec"], 0.01)

	// Check resources are preserved
	assert.Len(t, aggregated.Resources, 3)
}

//nolint:paralleltest // subtests share the parent-scoped fixture resources (composite value mutated by a subtest)
func TestFilterResources(t *testing.T) {
	resources := []engine.ResourceDescriptor{
		{
			Type:     "aws:ec2:Instance",
			ID:       "i-123",
			Provider: "aws",
			Properties: map[string]interface{}{
				"instanceType": "t3.micro",
			},
		},
		{
			Type:     "aws:rds:Instance",
			ID:       "db-456",
			Provider: "aws",
		},
		{
			Type:     "azure:compute:VirtualMachine",
			ID:       "vm-789",
			Provider: "azure",
		},
	}

	tests := []struct {
		name     string
		filter   string
		expected int
	}{
		{
			name:     "no filter",
			filter:   "",
			expected: 3,
		},
		{
			name:     "filter by provider",
			filter:   "provider=aws",
			expected: 2,
		},
		{
			name:     "filter by type",
			filter:   "type=ec2",
			expected: 1,
		},
		{
			name:     "filter by service",
			filter:   "service=rds",
			expected: 1,
		},
		{
			name:     "filter by property",
			filter:   "instanceType=t3.micro",
			expected: 1,
		},
		{
			name:     "invalid filter",
			filter:   "invalid",
			expected: 3, // Should include all on invalid filter
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			filtered := engine.FilterResources(resources, tt.filter)
			assert.Len(t, filtered, tt.expected)
		})
	}
}

func TestValidateFilter(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		filter    string
		wantError bool
		errorMsg  string
	}{
		{
			name:      "empty filter is valid",
			filter:    "",
			wantError: false,
		},
		{
			name:      "valid filter",
			filter:    "type=aws:ec2/instance",
			wantError: false,
		},
		{
			name:      "valid tag filter",
			filter:    "tag:env=prod",
			wantError: false,
		},
		{
			name:      "missing equals sign",
			filter:    "type",
			wantError: true,
			errorMsg:  "invalid filter syntax",
		},
		{
			name:      "empty value",
			filter:    "type=",
			wantError: true,
			errorMsg:  "filter key and value must be non-empty",
		},
		{
			name:      "empty key",
			filter:    "=value",
			wantError: true,
			errorMsg:  "filter key and value must be non-empty",
		},
		{
			name:      "whitespace only value",
			filter:    "type=   ",
			wantError: true,
			errorMsg:  "filter key and value must be non-empty",
		},
		{
			name:      "whitespace only key",
			filter:    "   =value",
			wantError: true,
			errorMsg:  "filter key and value must be non-empty",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := engine.ValidateFilter(tt.filter)
			if tt.wantError {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.errorMsg)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestGetProjectedCostEmpty(t *testing.T) {
	t.Parallel()

	t.Run("colon_format", func(t *testing.T) {
		t.Parallel()
		eng := engine.New(nil, nil)

		results, err := eng.GetProjectedCost(context.Background(), []engine.ResourceDescriptor{
			{
				Type: "aws:ec2:Instance",
				ID:   "i-123",
			},
		})

		require.NoError(t, err)
		require.Len(t, results, 1)

		result := results[0]
		assert.Equal(t, "aws:ec2:Instance", result.ResourceType)
		assert.Equal(t, "i-123", result.ResourceID)
		assert.Equal(t, "none", result.Adapter)
		assert.Equal(t, "USD", result.Currency)
		assert.InDelta(t, 0.0, result.Monthly, 0.01)
		assert.InDelta(t, 0.0, result.Hourly, 0.01)
		assert.Contains(t, result.Notes, "No pricing information available")
	})

	t.Run("slash_format", func(t *testing.T) {
		t.Parallel()
		eng := engine.New(nil, nil)

		results, err := eng.GetProjectedCost(context.Background(), []engine.ResourceDescriptor{
			{Type: "aws:ec2/instance:Instance", ID: "i-001", Provider: "aws"},
		})

		require.NoError(t, err)
		require.Len(t, results, 1)

		result := results[0]
		assert.Equal(t, "none", result.Adapter)
		assert.InDelta(t, 0.0, result.Monthly, 1e-9)
		assert.InDelta(t, 0.0, result.Hourly, 1e-9)
		assert.Contains(t, result.Notes, "No pricing information available")
	})
}

// MockSpecLoader for testing.
type MockSpecLoader struct {
	specs map[string]*engine.PricingSpec
}

func (m *MockSpecLoader) LoadSpec(provider, service, sku string) (interface{}, error) {
	key := provider + "-" + service + "-" + sku
	if spec, ok := m.specs[key]; ok {
		return spec, nil
	}
	return nil, engine.ErrNoCostData
}

func TestGetProjectedCostWithSpecLoader(t *testing.T) {
	t.Parallel()

	loader := &MockSpecLoader{
		specs: map[string]*engine.PricingSpec{
			"aws-ec2-t3.micro": {
				Provider: "aws",
				Service:  "ec2",
				SKU:      "t3.micro",
				Currency: "USD",
				Pricing: map[string]interface{}{
					"monthlyEstimate": 7.59,
				},
			},
		},
	}

	eng := engine.New(nil, loader)

	results, err := eng.GetProjectedCost(context.Background(), []engine.ResourceDescriptor{
		{
			Type:     "aws:ec2:Instance",
			ID:       "i-123",
			Provider: "aws",
			Properties: map[string]interface{}{
				"instanceType": "t3.micro",
			},
		},
	})

	require.NoError(t, err)
	require.Len(t, results, 1)

	result := results[0]
	assert.Equal(t, "aws:ec2:Instance", result.ResourceType)
	assert.Equal(t, "i-123", result.ResourceID)
	assert.Equal(t, "local-spec", result.Adapter)
	assert.Equal(t, "USD", result.Currency)
	assert.InDelta(t, 7.59, result.Monthly, 0.01)
	assert.InDelta(t, 7.59/730, result.Hourly, 0.001)
	assert.Contains(t, result.Notes, "local spec")
}

func TestGetProjectedCost_PropagatesContextError(t *testing.T) {
	t.Parallel()

	eng := engine.New(nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	results, err := eng.GetProjectedCost(ctx, []engine.ResourceDescriptor{
		{Type: "aws:ec2:Instance", ID: "i-123"},
	})

	require.Error(t, err)
	require.ErrorIs(t, err, context.Canceled)
	assert.Empty(t, results)
}

func TestFormatPeriod(t *testing.T) {
	t.Parallel()

	base := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	day := 24 * time.Hour

	tests := []struct {
		name     string
		length   time.Duration
		expected string
	}{
		{name: "zero length", length: 0, expected: "0 minutes"},
		{name: "negative length", length: -time.Hour, expected: "0 minutes"},
		{name: "under a minute", length: 30 * time.Second, expected: "under 1 minute"},
		{name: "1 minute", length: time.Minute, expected: "1 minute"},
		{name: "45 minutes", length: 45 * time.Minute, expected: "45 minutes"},
		{name: "1 hour", length: time.Hour, expected: "1 hour"},
		{name: "1 hour 1 minute", length: time.Hour + time.Minute, expected: "1 hour 1 minute"},
		{name: "2 hours 30 minutes", length: 2*time.Hour + 30*time.Minute, expected: "2 hours 30 minutes"},
		{name: "6 hours", length: 6 * time.Hour, expected: "6 hours"},
		{name: "18 hours", length: 18 * time.Hour, expected: "18 hours"},
		{name: "seconds below the last unit are dropped", length: 6*time.Hour + 59*time.Second, expected: "6 hours"},
		{name: "1 day", length: day, expected: "1 day"},
		{name: "1 day 1 hour", length: day + time.Hour, expected: "1 day 1 hour"},
		{name: "1 day 12 hours", length: day + 12*time.Hour, expected: "1 day 12 hours"},
		{
			name:     "minutes past a day are dropped",
			length:   10*day + 14*time.Hour + 23*time.Minute,
			expected: "10 days 14 hours",
		},
		{name: "3 days", length: 3 * day, expected: "3 days"},
		{name: "7 days", length: 7 * day, expected: "7 days"},
		{name: "10 days", length: 10 * day, expected: "10 days"},
		{name: "14 days", length: 14 * day, expected: "14 days"},
		{name: "30 days", length: 30 * day, expected: "30 days"},
		{name: "31 days", length: 31 * day, expected: "31 days"},
		{name: "365 days", length: 365 * day, expected: "365 days"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.expected, engine.FormatPeriod(base, base.Add(tt.length)))
		})
	}
}

func TestMatchesTags(t *testing.T) {
	t.Parallel()

	secret := map[string]any{"4dabf18193072939515e22adb298388d": "1", "ciphertext": "platform"}
	withProps := func(props map[string]any) engine.ResourceDescriptor {
		return engine.ResourceDescriptor{Properties: props}
	}
	tests := []struct {
		name     string
		resource engine.ResourceDescriptor
		tags     map[string]string
		expected bool
	}{
		{
			name:     "empty tags match any resource",
			resource: withProps(map[string]any{"env": "prod"}),
			tags:     map[string]string{},
			expected: true,
		},
		{
			name:     "matching tag in the map form",
			resource: withProps(map[string]any{"tags": map[string]any{"env": "prod", "team": "backend"}}),
			tags:     map[string]string{"env": "prod"},
			expected: true,
		},
		{
			name:     "multiple matching tags",
			resource: withProps(map[string]any{"tags": map[string]any{"env": "prod", "team": "backend"}}),
			tags:     map[string]string{"env": "prod", "team": "backend"},
			expected: true,
		},
		{
			name: "matching tag in the aws-native list form",
			resource: withProps(map[string]any{"tags": []any{
				map[string]any{"key": "team", "value": "backend"},
				map[string]any{"key": "env", "value": "prod"},
			}}),
			tags:     map[string]string{"env": "prod"},
			expected: true,
		},
		{
			name:     "matching label",
			resource: withProps(map[string]any{"labels": map[string]any{"env": "prod"}}),
			tags:     map[string]string{"env": "prod"},
			expected: true,
		},
		{
			name: "tags split across tags and labels",
			resource: withProps(map[string]any{
				"tags":   map[string]any{"team": "backend"},
				"labels": map[string]any{"env": "prod"},
			}),
			tags:     map[string]string{"env": "prod", "team": "backend"},
			expected: true,
		},
		{
			name:     "non-matching tag value",
			resource: withProps(map[string]any{"tags": map[string]any{"env": "staging"}}),
			tags:     map[string]string{"env": "prod"},
			expected: false,
		},
		{
			name:     "value must match exactly",
			resource: withProps(map[string]any{"tags": map[string]any{"env": "production"}}),
			tags:     map[string]string{"env": "prod"},
			expected: false,
		},
		{
			name:     "value case must match",
			resource: withProps(map[string]any{"tags": map[string]any{"env": "prod"}}),
			tags:     map[string]string{"env": "Prod"},
			expected: false,
		},
		{
			name:     "key case must match",
			resource: withProps(map[string]any{"tags": map[string]any{"env": "prod"}}),
			tags:     map[string]string{"Env": "prod"},
			expected: false,
		},
		{
			name:     "empty tag value matches only a present tag",
			resource: withProps(map[string]any{"tags": map[string]any{"env": ""}}),
			tags:     map[string]string{"env": ""},
			expected: true,
		},
		{
			name:     "empty tag value does not match a missing tag",
			resource: withProps(map[string]any{"tags": map[string]any{"team": "backend"}}),
			tags:     map[string]string{"env": ""},
			expected: false,
		},
		{
			name:     "missing tag",
			resource: withProps(map[string]any{"tags": map[string]any{"team": "backend"}}),
			tags:     map[string]string{"env": "prod"},
			expected: false,
		},
		{
			name:     "one of several tags missing",
			resource: withProps(map[string]any{"tags": map[string]any{"env": "prod"}}),
			tags:     map[string]string{"env": "prod", "team": "backend"},
			expected: false,
		},
		{
			name:     "top-level property that only shares the tag name",
			resource: withProps(map[string]any{"env": "prod"}),
			tags:     map[string]string{"env": "prod"},
			expected: false,
		},
		{
			name:     "secret tag value",
			resource: withProps(map[string]any{"tags": map[string]any{"team": secret}}),
			tags:     map[string]string{"team": "platform"},
			expected: false,
		},
		{
			name:     "secret tags property",
			resource: withProps(map[string]any{"tags": secret}),
			tags:     map[string]string{"ciphertext": "platform"},
			expected: false,
		},
		{
			name:     "no properties",
			resource: engine.ResourceDescriptor{},
			tags:     map[string]string{"env": "prod"},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := engine.MatchesTags(tt.resource, tt.tags)
			assert.Equal(t, tt.expected, result)
		})
	}
}

//nolint:paralleltest // subtests share the parent-scoped fixture eng
func TestGroupResults(t *testing.T) {
	eng := &engine.Engine{}

	results := []engine.CostResult{
		{
			ResourceType: "aws:ec2/instance:Instance",
			ResourceID:   "i-123",
			Adapter:      "aws",
			TotalCost:    10.0,
		},
		{
			ResourceType: "aws:ec2/instance:Instance",
			ResourceID:   "i-456",
			Adapter:      "aws",
			TotalCost:    15.0,
		},
		{
			ResourceType: "gcp:compute/instance:Instance",
			ResourceID:   "vm-789",
			Adapter:      "gcp",
			TotalCost:    20.0,
		},
	}

	tests := []struct {
		name             string
		groupBy          engine.GroupBy
		expectedGroups   int
		expectedTotalSum float64
	}{
		{
			name:             "no grouping",
			groupBy:          engine.GroupByNone,
			expectedGroups:   3,
			expectedTotalSum: 45.0,
		},
		{
			name:             "group by type",
			groupBy:          engine.GroupByType,
			expectedGroups:   2, // aws:ec2 and gcp:compute grouped separately
			expectedTotalSum: 45.0,
		},
		{
			name:             "group by provider",
			groupBy:          engine.GroupByProvider,
			expectedGroups:   2, // aws and gcp
			expectedTotalSum: 45.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			grouped := eng.GroupResults(results, tt.groupBy)
			assert.Len(t, grouped, tt.expectedGroups)
			assert.Equal(t, grouped, eng.GroupResults(results, tt.groupBy))
			if tt.groupBy == engine.GroupByType {
				assert.Equal(t, "aws:ec2/instance:Instance", grouped[0].ResourceType)
				assert.Equal(t, "gcp:compute/instance:Instance", grouped[1].ResourceType)
			}

			// Calculate total cost across all groups
			var totalCost float64
			for _, result := range grouped {
				totalCost += result.TotalCost
			}
			assert.InDelta(t, tt.expectedTotalSum, totalCost, 0.01)
		})
	}
}

func TestDisplayActualResultsKeepsTimeRows(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	results := []engine.CostResult{
		{ResourceType: "aws:ec2:Instance", ResourceID: "i-1", TotalCost: 10, StartDate: start},
		{ResourceType: "aws:ec2:Instance", ResourceID: "i-2", TotalCost: 20, StartDate: start},
	}

	assert.Equal(t, results, engine.DisplayActualResults(results, engine.GroupByNone))
	assert.Equal(t, results, engine.DisplayActualResults(results, engine.GroupByDaily))
	assert.Equal(t, results, engine.DisplayActualResults(results, engine.GroupByMonthly))

	grouped := engine.DisplayActualResults(results, engine.GroupByType)
	require.Len(t, grouped, 1)
	assert.Equal(t, "aggregated-2-resources", grouped[0].ResourceID)
	assert.InDelta(t, 30.0, grouped[0].TotalCost, 1e-9)
}

func TestAggregateResultsFunction(t *testing.T) {
	t.Parallel()

	results := []engine.CostResult{
		{
			ResourceType: "aws:ec2/instance:Instance",
			ResourceID:   "i-123",
			TotalCost:    10.0,
			Monthly:      100.0,
			Breakdown:    map[string]float64{"compute": 10.0},
		},
		{
			ResourceType: "aws:ec2/instance:Instance",
			ResourceID:   "i-456",
			TotalCost:    15.0,
			Monthly:      150.0,
			Breakdown:    map[string]float64{"compute": 15.0},
		},
	}

	aggregated := engine.AggregateResultsInternal(results, "test-group")

	assert.Equal(t, "test-group", aggregated.ResourceType)
	assert.Equal(t, "aggregated", aggregated.Adapter)
	assert.InDelta(t, 25.0, aggregated.TotalCost, 0.01)
	assert.InDelta(t, 250.0, aggregated.Monthly, 0.01)
	assert.InDelta(t, 25.0, aggregated.Breakdown["compute"], 0.01)
	assert.Contains(t, aggregated.Notes, "2 resources")
}

func TestAggregateResultsPreservesHistoryImport(t *testing.T) {
	t.Parallel()

	t.Run("preserves status without summing unreadable counts or aliasing inputs", func(t *testing.T) {
		t.Parallel()

		status := &engine.HistoryImportStatus{Incomplete: true, UnreadableUpdates: 2}
		results := []engine.CostResult{
			{ResourceType: "aws:ec2/instance:Instance", ResourceID: "i-1", TotalCost: 10, HistoryImport: status},
			{ResourceType: "aws:ec2/instance:Instance", ResourceID: "i-2", TotalCost: 20, HistoryImport: status},
		}

		aggregated := engine.AggregateResultsInternal(results, "aws:ec2/instance:Instance")
		require.NotNil(t, aggregated.HistoryImport)
		assert.Equal(t, engine.HistoryImportStatus{Incomplete: true, UnreadableUpdates: 2}, *aggregated.HistoryImport)

		aggregated.HistoryImport.UnreadableUpdates = 99
		assert.Equal(t, 2, results[0].HistoryImport.UnreadableUpdates)
	})

	t.Run("preserves status when only a non-first row carries it", func(t *testing.T) {
		t.Parallel()

		results := []engine.CostResult{
			{ResourceType: "aws:ec2/instance:Instance", ResourceID: "i-1", TotalCost: 10},
			{
				ResourceType:  "aws:ec2/instance:Instance",
				ResourceID:    "i-2",
				TotalCost:     20,
				HistoryImport: &engine.HistoryImportStatus{Incomplete: true, UnreadableUpdates: 3},
			},
		}

		aggregated := engine.AggregateResultsInternal(results, "aws:ec2/instance:Instance")
		require.NotNil(t, aggregated.HistoryImport)
		assert.Equal(t, engine.HistoryImportStatus{Incomplete: true, UnreadableUpdates: 3}, *aggregated.HistoryImport)
	})

	t.Run("leaves HistoryImport nil when all rows are nil", func(t *testing.T) {
		t.Parallel()

		results := []engine.CostResult{
			{ResourceType: "aws:ec2/instance:Instance", ResourceID: "i-1", TotalCost: 10},
			{ResourceType: "aws:ec2/instance:Instance", ResourceID: "i-2", TotalCost: 20},
		}

		aggregated := engine.AggregateResultsInternal(results, "aws:ec2/instance:Instance")
		assert.Nil(t, aggregated.HistoryImport)
	})
}

func TestDisplayActualResultsPreservesHistoryImport(t *testing.T) {
	t.Parallel()

	status := &engine.HistoryImportStatus{Incomplete: true, UnreadableUpdates: 2}
	results := []engine.CostResult{
		{
			ResourceType:  "aws:ec2/instance:Instance",
			ResourceID:    "i-1",
			Currency:      "USD",
			TotalCost:     10,
			HistoryImport: status,
		},
		{
			ResourceType:  "aws:ec2/instance:Instance",
			ResourceID:    "i-2",
			Currency:      "USD",
			TotalCost:     20,
			HistoryImport: status,
		},
	}

	for _, groupBy := range []engine.GroupBy{engine.GroupByType, engine.GroupByProvider} {
		grouped := engine.DisplayActualResults(results, groupBy)
		require.Len(t, grouped, 1)
		assert.Equal(t, "aggregated-2-resources", grouped[0].ResourceID)
		require.NotNil(t, grouped[0].HistoryImport)
		assert.Equal(t, *status, *grouped[0].HistoryImport)
	}
}

func TestCreateCrossProviderAggregation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		results     []engine.CostResult
		groupBy     engine.GroupBy
		expected    []engine.CrossProviderAggregation
		expectError bool
	}{
		{
			name:        "daily aggregation with multiple providers",
			expectError: false,
			results: []engine.CostResult{
				{
					ResourceType: "aws:ec2:Instance",
					TotalCost:    100.0,
					Currency:     "USD",
					StartDate:    time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
				},
				{
					ResourceType: "azure:compute:VirtualMachine",
					TotalCost:    50.0,
					Currency:     "USD",
					StartDate:    time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
				},
				{
					ResourceType: "aws:rds:Instance",
					TotalCost:    75.0,
					Currency:     "USD",
					StartDate:    time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC),
				},
			},
			groupBy: engine.GroupByDaily,
			expected: []engine.CrossProviderAggregation{
				{
					Period: "2025-01-01",
					Providers: map[string]float64{
						"aws":   100.0,
						"azure": 50.0,
					},
					Total:    150.0,
					Currency: "USD",
				},
				{
					Period: "2025-01-02",
					Providers: map[string]float64{
						"aws": 75.0,
					},
					Total:    75.0,
					Currency: "USD",
				},
			},
		},
		{
			name:        "monthly aggregation",
			expectError: false,
			results: []engine.CostResult{
				{
					ResourceType: "aws:ec2:Instance",
					TotalCost:    1500.0,
					Currency:     "USD",
					StartDate:    time.Date(2025, 1, 15, 0, 0, 0, 0, time.UTC),
				},
				{
					ResourceType: "aws:rds:Instance",
					TotalCost:    800.0,
					Currency:     "USD",
					StartDate:    time.Date(2025, 2, 10, 0, 0, 0, 0, time.UTC),
				},
			},
			groupBy: engine.GroupByMonthly,
			expected: []engine.CrossProviderAggregation{
				{
					Period: "2025-01",
					Providers: map[string]float64{
						"aws": 1500.0,
					},
					Total:    1500.0,
					Currency: "USD",
				},
				{
					Period: "2025-02",
					Providers: map[string]float64{
						"aws": 800.0,
					},
					Total:    800.0,
					Currency: "USD",
				},
			},
		},
		{
			name:        "invalid groupby returns error",
			results:     []engine.CostResult{{ResourceType: "aws:ec2:Instance", Currency: "USD"}},
			groupBy:     engine.GroupByResource,
			expected:    nil,
			expectError: true,
		},
		{
			name:        "empty results returns error",
			results:     []engine.CostResult{},
			groupBy:     engine.GroupByDaily,
			expected:    nil,
			expectError: true,
		},
		{
			name: "mixed currencies returns error",
			results: []engine.CostResult{
				{
					ResourceType: "aws:ec2:Instance",
					TotalCost:    100.0,
					Currency:     "USD",
					StartDate:    time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
				},
				{
					ResourceType: "azure:compute:VirtualMachine",
					TotalCost:    50.0,
					Currency:     "EUR",
					StartDate:    time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
				},
			},
			groupBy:     engine.GroupByDaily,
			expected:    nil,
			expectError: true,
		},
		{
			name: "invalid date range returns error",
			results: []engine.CostResult{
				{
					ResourceType: "aws:ec2:Instance",
					TotalCost:    100.0,
					Currency:     "USD",
					StartDate:    time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC),
					EndDate:      time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), // End before start
				},
			},
			groupBy:     engine.GroupByDaily,
			expected:    nil,
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result, err := engine.CreateCrossProviderAggregation(tt.results, tt.groupBy)

			if tt.expectError {
				assert.Error(t, err, "expected an error")
				return
			}
			require.NoError(t, err)
			require.Len(t, result, len(tt.expected), "aggregation count")

			assertCrossProviderAggregations(t, tt.expected, result)
		})
	}
}

// assertCrossProviderAggregations compares actual aggregations to the expected
// ones, keyed by period.
func assertCrossProviderAggregations(
	t *testing.T,
	expected, actual []engine.CrossProviderAggregation,
) {
	t.Helper()

	actualByPeriod := make(map[string]engine.CrossProviderAggregation, len(actual))
	for _, agg := range actual {
		actualByPeriod[agg.Period] = agg
	}

	for _, exp := range expected {
		agg, exists := actualByPeriod[exp.Period]
		if !assert.True(t, exists, "expected period %s not found in results", exp.Period) {
			continue
		}
		assert.InDelta(t, exp.Total, agg.Total, 1e-9, "period %s total", exp.Period)
		assert.Equal(t, exp.Currency, agg.Currency, "period %s currency", exp.Period)
		assert.Equal(t, exp.Providers, agg.Providers, "period %s providers", exp.Period)
	}
}

//nolint:paralleltest // subtests share the parent-scoped fixture eng = engine.New(...)
func TestGetActualCostWithOptions(t *testing.T) {
	eng := engine.New(nil, nil) // No plugins for this test

	resources := []engine.ResourceDescriptor{
		{
			Type:       "aws:ec2/instance:Instance",
			ID:         "i-123",
			Provider:   "aws",
			Properties: map[string]interface{}{"tags": map[string]interface{}{"env": "prod"}},
		},
		{
			Type:       "aws:s3/bucket:Bucket",
			ID:         "bucket-456",
			Provider:   "aws",
			Properties: map[string]interface{}{"tags": map[string]interface{}{"env": "staging"}},
		},
	}

	from := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2025, 1, 8, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name            string
		request         engine.ActualCostRequest
		expectedResults int
	}{
		{
			name: "no filters",
			request: engine.ActualCostRequest{
				Resources: resources,
				From:      from,
				To:        to,
			},
			expectedResults: 2,
		},
		{
			name: "filter by tag",
			request: engine.ActualCostRequest{
				Resources: resources,
				From:      from,
				To:        to,
				Tags:      map[string]string{"env": "prod"},
			},
			expectedResults: 1,
		},
		{
			name: "group by provider",
			request: engine.ActualCostRequest{
				Resources: resources,
				From:      from,
				To:        to,
				GroupBy:   "provider",
			},
			expectedResults: 2, // The fetch stays per resource; display groups.
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			results, err := eng.GetActualCostWithOptions(ctx, tt.request)

			require.NoError(t, err)
			assert.Len(t, results, tt.expectedResults)

			for _, result := range results {
				assert.Equal(t, "none", result.Adapter)
				assert.Equal(t, "7 days", result.CostPeriod)
			}
		})
	}
}

func TestGetActualCostWithOptions_PropagatesContextError(t *testing.T) {
	t.Parallel()

	eng := engine.New(nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	req := engine.ActualCostRequest{
		Resources: []engine.ResourceDescriptor{
			{Type: "aws:ec2:Instance", ID: "i-123", Provider: "aws"},
		},
		From: time.Now().Add(-1 * time.Hour),
		To:   time.Now(),
	}

	results, err := eng.GetActualCostWithOptions(ctx, req)
	require.Error(t, err)
	require.ErrorIs(t, err, context.Canceled)
	assert.Empty(t, results)
}

func TestGroupByValidation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		groupBy     engine.GroupBy
		isValid     bool
		isTimeBased bool
	}{
		{"resource grouping", engine.GroupByResource, true, false},
		{"type grouping", engine.GroupByType, true, false},
		{"provider grouping", engine.GroupByProvider, true, false},
		{"date grouping", engine.GroupByDate, true, false},
		{"daily grouping", engine.GroupByDaily, true, true},
		{"monthly grouping", engine.GroupByMonthly, true, true},
		{"none grouping", engine.GroupByNone, true, false},
		{"invalid grouping", engine.GroupBy("invalid"), false, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.isValid, tt.groupBy.IsValid())
			assert.Equal(t, tt.isTimeBased, tt.groupBy.IsTimeBasedGrouping())
			assert.Equal(t, string(tt.groupBy), tt.groupBy.String())
		})
	}
}

func TestCurrencySymbolMapping(t *testing.T) {
	t.Parallel()

	// Test via the renderCrossProviderTable function - create minimal aggregations to test currency symbol
	aggregations := []engine.CrossProviderAggregation{
		{
			Period:    "2025-01-01",
			Total:     100.0,
			Currency:  "USD",
			Providers: map[string]float64{"aws": 100.0},
		},
		{
			Period:    "2025-01-02",
			Total:     200.0,
			Currency:  "EUR",
			Providers: map[string]float64{"azure": 200.0},
		},
	}

	// We can't easily test the output formatting without mocking stdout,
	// but we can at least verify the function doesn't panic with different currencies
	err := engine.RenderCrossProviderAggregation(
		io.Discard,
		engine.OutputJSON,
		aggregations,
		engine.GroupByDaily,
	)
	require.NoError(t, err)
}

func TestGetProjectedCostWithErrorsReturnType(t *testing.T) {
	t.Parallel()

	// Test that GetProjectedCostWithErrors returns *CostResultWithErrors
	eng := engine.New(nil, nil)

	result, err := eng.GetProjectedCostWithErrors(context.Background(), []engine.ResourceDescriptor{
		{
			Type: "aws:ec2:Instance",
			ID:   "i-123",
		},
	})

	require.NoError(t, err)
	require.NotNil(t, result, "Result should not be nil")

	// Verify the result contains expected fields
	assert.NotNil(t, result.Results, "Results slice should not be nil")
	assert.NotNil(t, result.Errors, "Errors slice should not be nil")
	assert.Len(t, result.Results, 1, "Should have one result for the input resource")

	// Verify the result has the expected resource info
	assert.Equal(t, "aws:ec2:Instance", result.Results[0].ResourceType)
	assert.Equal(t, "i-123", result.Results[0].ResourceID)
	assert.Equal(t, "none", result.Results[0].Adapter, "Should have 'none' adapter when no plugins")
	assert.Contains(t, result.Results[0].Notes, "No pricing information available")

	// Verify HasErrors works correctly
	assert.False(t, result.HasErrors(), "Should not have errors for this scenario")
	assert.Empty(t, result.ErrorSummary())
}

func TestGetProjectedCostWithErrorsMultipleResources(t *testing.T) {
	t.Parallel()

	// Test with multiple resources to ensure all are processed
	eng := engine.New(nil, nil)

	resources := []engine.ResourceDescriptor{
		{Type: "aws:ec2:Instance", ID: "i-123"},
		{Type: "aws:rds:Instance", ID: "db-456"},
		{Type: "azure:compute:VirtualMachine", ID: "vm-789"},
	}

	result, err := eng.GetProjectedCostWithErrors(context.Background(), resources)

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Len(t, result.Results, 3, "Should have one result per resource")
	assert.Empty(t, result.Errors, "Should have no errors with no plugins")

	// Verify each resource type is preserved
	for i, res := range resources {
		assert.Equal(t, res.Type, result.Results[i].ResourceType)
		assert.Equal(t, res.ID, result.Results[i].ResourceID)
	}
}

func TestGetActualCostWithOptionsAndErrors(t *testing.T) {
	t.Parallel()

	t.Run("returns results for resources without plugins", func(t *testing.T) {
		t.Parallel()
		eng := engine.New(nil, nil)
		request := engine.ActualCostRequest{
			Resources: []engine.ResourceDescriptor{
				{Type: "aws:ec2:Instance", ID: "i-123"},
				{Type: "aws:rds:Instance", ID: "db-456"},
			},
			From:             time.Now().Add(-24 * time.Hour),
			To:               time.Now(),
			FallbackEstimate: true,
		}

		result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), request)

		require.NoError(t, err)
		require.NotNil(t, result)
		assert.Len(t, result.Results, 2, "Should have one result per resource")
		assert.False(t, result.HasErrors(), "Should have no errors with no plugins")
	})

	t.Run("filters resources by tags", func(t *testing.T) {
		t.Parallel()
		eng := engine.New(nil, nil)
		request := engine.ActualCostRequest{
			Resources: []engine.ResourceDescriptor{
				{
					Type: "aws:ec2:Instance",
					ID:   "i-123",
					Properties: map[string]interface{}{
						"tags": map[string]interface{}{"env": "prod"},
					},
				},
				{
					Type: "aws:ec2:Instance",
					ID:   "i-456",
					Properties: map[string]interface{}{
						"tags": map[string]interface{}{"env": "dev"},
					},
				},
			},
			From:             time.Now().Add(-24 * time.Hour),
			To:               time.Now(),
			Tags:             map[string]string{"env": "prod"},
			FallbackEstimate: true,
		}

		result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), request)

		require.NoError(t, err)
		require.NotNil(t, result)
		assert.Len(t, result.Results, 1, "Should only include prod resources")
		assert.Equal(t, "i-123", result.Results[0].ResourceID)
	})

	t.Run("empty resources returns empty results", func(t *testing.T) {
		t.Parallel()
		eng := engine.New(nil, nil)
		request := engine.ActualCostRequest{
			Resources: []engine.ResourceDescriptor{},
			From:      time.Now().Add(-24 * time.Hour),
			To:        time.Now(),
		}

		result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), request)

		require.NoError(t, err)
		require.NotNil(t, result)
		assert.Empty(t, result.Results)
		assert.False(t, result.HasErrors())
	})

	t.Run("groupBy does not group the fetch", func(t *testing.T) {
		t.Parallel()
		eng := engine.New(nil, nil)
		request := engine.ActualCostRequest{
			Resources: []engine.ResourceDescriptor{
				{Type: "aws:ec2:Instance", ID: "i-123"},
				{Type: "aws:ec2:Instance", ID: "i-456"},
			},
			From:             time.Now().Add(-24 * time.Hour),
			To:               time.Now(),
			GroupBy:          "type",
			FallbackEstimate: true,
		}

		result, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), request)

		require.NoError(t, err)
		require.NotNil(t, result)
		require.Len(t, result.Results, 2)
		ids := []string{result.Results[0].ResourceID, result.Results[1].ResourceID}
		assert.ElementsMatch(t, []string{"i-123", "i-456"}, ids)
	})
}

// T050: Test Engine.GetRecommendationsForResources method returns empty results when no plugins available.
func TestGetRecommendationsForResources_NoPlugins(t *testing.T) {
	t.Parallel()

	eng := engine.New(nil, nil) // No plugins

	resources := []engine.ResourceDescriptor{
		{
			Type:     "aws:ec2:Instance",
			ID:       "i-123",
			Provider: "aws",
		},
	}

	result, err := eng.GetRecommendationsForResources(context.Background(), resources)

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Empty(t, result.Recommendations, "Should return empty recommendations when no plugins")
	assert.Empty(t, result.Errors, "Should have no errors when no plugins")
}

// T050: Test Engine.GetRecommendationsForResources with empty resource list.
func TestGetRecommendationsForResources_EmptyResources(t *testing.T) {
	t.Parallel()

	eng := engine.New(nil, nil)

	result, err := eng.GetRecommendationsForResources(context.Background(), []engine.ResourceDescriptor{})

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Empty(t, result.Recommendations)
}

// T051: Test MergeRecommendations function combines recommendations from multiple sources.
func TestMergeRecommendations(t *testing.T) {
	t.Parallel()

	costResults := []engine.CostResult{
		{
			ResourceType: "aws:ec2:Instance",
			ResourceID:   "i-123",
			Monthly:      100.0,
		},
		{
			ResourceType: "aws:rds:Instance",
			ResourceID:   "db-456",
			Monthly:      200.0,
		},
	}

	recommendations := []engine.Recommendation{
		{
			ResourceID:       "i-123",
			Type:             "Right-sizing",
			Description:      "Downsize instance to t3.small",
			EstimatedSavings: 25.0,
			Currency:         "USD",
		},
		{
			ResourceID:       "db-456",
			Type:             "Terminate",
			Description:      "Terminate idle instance",
			EstimatedSavings: 100.0,
			Currency:         "USD",
		},
	}

	// Test merging recommendations based on resource IDs
	merged := engine.MergeRecommendations(costResults, recommendations)

	require.Len(t, merged, 2)
	// First resource should have first recommendation
	assert.Len(t, merged[0].Recommendations, 1)
	assert.Equal(t, "Right-sizing", merged[0].Recommendations[0].Type)
	// Second resource should have second recommendation
	assert.Len(t, merged[1].Recommendations, 1)
	assert.Equal(t, "Terminate", merged[1].Recommendations[0].Type)
}

// T051: Test MergeRecommendations with no recommendations.
func TestMergeRecommendations_Empty(t *testing.T) {
	t.Parallel()

	costResults := []engine.CostResult{
		{
			ResourceType: "aws:ec2:Instance",
			ResourceID:   "i-123",
			Monthly:      100.0,
		},
	}

	merged := engine.MergeRecommendations(costResults, nil)

	require.Len(t, merged, 1)
	assert.Empty(t, merged[0].Recommendations)
}

// T052: Test RecommendationsResult type structure.
func TestRecommendationsResult_Structure(t *testing.T) {
	t.Parallel()

	result := &engine.RecommendationsResult{
		Recommendations: []engine.Recommendation{
			{
				Type:             "Right-sizing",
				Description:      "Switch to t3.small",
				EstimatedSavings: 15.0,
				Currency:         "USD",
			},
		},
		Errors: []engine.RecommendationError{
			{
				PluginName: "aws-plugin",
				Error:      "connection timeout",
			},
		},
		TotalSavings: 15.0,
		Currency:     "USD",
	}

	assert.True(t, result.HasErrors())
	assert.Len(t, result.Recommendations, 1)
	assert.InDelta(t, 15.0, result.TotalSavings, 1e-9)
}

// T053: Test error handling for recommendation failures.
func TestRecommendationsResult_ErrorHandling(t *testing.T) {
	t.Parallel()

	result := &engine.RecommendationsResult{
		Recommendations: []engine.Recommendation{},
		Errors: []engine.RecommendationError{
			{
				PluginName: "plugin-1",
				Error:      "error 1",
			},
			{
				PluginName: "plugin-2",
				Error:      "error 2",
			},
		},
	}

	assert.True(t, result.HasErrors())
	summary := result.ErrorSummary()
	assert.Contains(t, summary, "plugin-1")
	assert.Contains(t, summary, "plugin-2")
	assert.Contains(t, summary, "error 1")
}

// T053: Test RecommendationsResult without errors.
func TestRecommendationsResult_NoErrors(t *testing.T) {
	t.Parallel()

	result := &engine.RecommendationsResult{
		Recommendations: []engine.Recommendation{
			{Type: "Right-sizing", EstimatedSavings: 50.0, Currency: "USD"},
		},
		TotalSavings: 50.0,
		Currency:     "USD",
	}

	assert.False(t, result.HasErrors())
	assert.Empty(t, result.ErrorSummary())
}

// TestConvertValueToString tests the convertValueToString helper function.
func TestConvertValueToString(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    interface{}
		expected string
	}{
		{
			name:     "nil value",
			input:    nil,
			expected: "",
		},
		{
			name:     "string value",
			input:    "t2.micro",
			expected: "t2.micro",
		},
		{
			name:     "integer as float64",
			input:    float64(42),
			expected: "42",
		},
		{
			name:     "float value",
			input:    3.14,
			expected: "3.14",
		},
		{
			name:     "boolean true",
			input:    true,
			expected: "true",
		},
		{
			name:     "boolean false",
			input:    false,
			expected: "false",
		},
		{
			name:     "nested map with value key",
			input:    map[string]interface{}{"value": "t3.medium"},
			expected: "t3.medium",
		},
		{
			name:     "nested map with id key",
			input:    map[string]interface{}{"id": "subnet-12345"},
			expected: "subnet-12345",
		},
		{
			name:     "nested map with name key",
			input:    map[string]interface{}{"name": "my-resource"},
			expected: "my-resource",
		},
		{
			name:     "nested map with single arbitrary key",
			input:    map[string]interface{}{"instanceType": "t2.large"},
			expected: "t2.large",
		},
		{
			name:     "nested map with multiple keys (no value/id/name)",
			input:    map[string]interface{}{"foo": "bar", "baz": "qux"},
			expected: "map[baz:qux foo:bar]",
		},
		{
			name:     "deeply nested value",
			input:    map[string]interface{}{"value": map[string]interface{}{"value": "deep"}},
			expected: "deep",
		},
		{
			name:     "single element array",
			input:    []interface{}{"only-one"},
			expected: "only-one",
		},
		{
			name:     "multi element array",
			input:    []interface{}{"a", "b", "c"},
			expected: "a,b,c",
		},
		{
			name:     "empty array",
			input:    []interface{}{},
			expected: "",
		},
		{
			name:     "array with nested map",
			input:    []interface{}{map[string]interface{}{"value": "nested-in-array"}},
			expected: "nested-in-array",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := engine.ConvertValueToString(tt.input)
			assert.Equal(t, tt.expected, result)
		})
	}
}

// TestConvertToProto tests the convertToProto function with various property types.
func TestConvertToProto(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		properties map[string]interface{}
		expected   map[string]string
	}{
		{
			name:       "nil properties",
			properties: nil,
			expected:   map[string]string{},
		},
		{
			name:       "empty properties",
			properties: map[string]interface{}{},
			expected:   map[string]string{},
		},
		{
			name: "simple string properties",
			properties: map[string]interface{}{
				"instanceType": "t2.micro",
				"region":       "us-east-1",
			},
			expected: map[string]string{
				"instanceType": "t2.micro",
				"region":       "us-east-1",
			},
		},
		{
			name: "nested value pattern from Pulumi",
			properties: map[string]interface{}{
				"instanceType": map[string]interface{}{"value": "t3.large"},
				"ami":          map[string]interface{}{"id": "ami-12345678"},
				"subnetId":     map[string]interface{}{"id": "subnet-abcdef"},
			},
			expected: map[string]string{
				"instanceType":       "t3.large",
				"instanceType.value": "t3.large",
				"ami":                "ami-12345678",
				"ami.id":             "ami-12345678",
				"subnetId":           "subnet-abcdef",
				"subnetId.id":        "subnet-abcdef",
			},
		},
		{
			name: "mixed property types",
			properties: map[string]interface{}{
				"instanceType":   "t2.micro",
				"availableZone":  map[string]interface{}{"value": "us-east-1a"},
				"count":          float64(3),
				"enableMonitor":  true,
				"securityGroups": []interface{}{"sg-1", "sg-2"},
				"singleSG":       []interface{}{"sg-only"},
			},
			expected: map[string]string{
				"instanceType":        "t2.micro",
				"availableZone":       "us-east-1a",
				"availableZone.value": "us-east-1a",
				"count":               "3",
				"enableMonitor":       "true",
				"securityGroups":      "sg-1,sg-2",
				"securityGroups.0":    "sg-1",
				"securityGroups.1":    "sg-2",
				"singleSG":            "sg-only",
				"singleSG.0":          "sg-only",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := engine.ConvertToProto(tt.properties)
			assert.Equal(t, tt.expected, result)
		})
	}
}

// TestGetProjectedCost_WithPlugin tests projected cost calculation using a mock plugin.
func TestGetProjectedCost_WithPlugin(t *testing.T) {
	t.Parallel()

	// Setup mock plugin server
	helper := plugin.NewTestHelper(t)
	helper.ConfigureScenario(plugin.ScenarioSuccess)

	// Create plugin client
	conn := helper.Dial()
	client := &pluginhost.Client{
		Name: "test-plugin",
		API:  proto.NewCostSourceClient(conn),
	}

	// Create engine with plugin client
	eng := engine.New([]*pluginhost.Client{client}, nil)

	// Test data
	resources := []engine.ResourceDescriptor{
		{
			Type:     "aws:ec2/instance:Instance",
			ID:       "i-1234567890abcdef0",
			Provider: "aws",
			Properties: map[string]interface{}{
				"instanceType": "t3.micro",
			},
		},
	}

	// Execute
	ctx := context.Background()
	results, err := eng.GetProjectedCost(ctx, resources)

	// Verify
	require.NoError(t, err)
	require.Len(t, results, 1)

	result := results[0]
	assert.Equal(t, "aws:ec2/instance:Instance", result.ResourceType)
	assert.Equal(t, "i-1234567890abcdef0", result.ResourceID)
	assert.Equal(t, "test-plugin", result.Adapter)
	assert.Equal(t, "USD", result.Currency)
	assert.InDelta(t, 7.30, result.Monthly, 1e-9)
	assert.InDelta(t, 0.01, result.Hourly, 1e-9)
	assert.Contains(t, result.Notes, "t3.micro")
}

// TestGetProjectedCost_MultipleResources tests calculation for multiple resources.
func TestGetProjectedCost_MultipleResources(t *testing.T) {
	t.Parallel()

	helper := plugin.NewTestHelper(t)
	helper.ConfigureScenario(plugin.ScenarioSuccess)

	conn := helper.Dial()
	client := &pluginhost.Client{
		Name: "test-plugin",
		API:  proto.NewCostSourceClient(conn),
	}

	eng := engine.New([]*pluginhost.Client{client}, nil)

	resources := []engine.ResourceDescriptor{
		{Type: "aws:ec2/instance:Instance", ID: "i-001", Provider: "aws"},
		{Type: "aws:s3/bucket:Bucket", ID: "bucket-001", Provider: "aws"},
		{Type: "aws:rds/instance:Instance", ID: "db-001", Provider: "aws"},
	}

	ctx := context.Background()
	results, err := eng.GetProjectedCost(ctx, resources)

	require.NoError(t, err)
	require.Len(t, results, 3)

	// Build map for order-independent assertions
	resultsByID := make(map[string]engine.CostResult, len(results))
	for _, result := range results {
		resultsByID[result.ResourceID] = result
	}

	for _, res := range resources {
		result, ok := resultsByID[res.ID]
		require.True(t, ok, "expected result for resource %s", res.ID)
		assert.Equal(t, "test-plugin", result.Adapter)
		assert.Equal(t, "USD", result.Currency)
		assert.Greater(t, result.Monthly, 0.0)
	}
}

// TestGetProjectedCost_PluginError tests handling of plugin errors.
func TestGetProjectedCost_PluginError(t *testing.T) {
	t.Parallel()

	helper := plugin.NewTestHelper(t)

	// Configure plugin to return errors
	helper.SetError("GetProjectedCost", plugin.ErrorTimeout)

	conn := helper.Dial()
	client := &pluginhost.Client{
		Name: "test-plugin",
		API:  proto.NewCostSourceClient(conn),
	}

	eng := engine.New([]*pluginhost.Client{client}, nil)

	resources := []engine.ResourceDescriptor{
		{Type: "aws:ec2/instance:Instance", ID: "i-001", Provider: "aws"},
	}

	ctx := context.Background()
	results, err := eng.GetProjectedCost(ctx, resources)

	require.NoError(t, err) // Engine doesn't fail on plugin errors
	require.Len(t, results, 1)

	// Should fall back to "none" adapter
	result := results[0]
	assert.Equal(t, "none", result.Adapter)
}

// TestGetProjectedCost_MultiPluginSupport tests multiple plugins — only the first
// successful result should be used (break on first success, matching actual cost behavior).
func TestGetProjectedCost_MultiPluginSupport(t *testing.T) {
	t.Parallel()

	// Create first plugin
	helper1 := plugin.NewTestHelper(t)
	helper1.Plugin().SetProjectedCostResponse("aws:ec2/instance:Instance",
		plugin.QuickResponse("USD", 10.0, 0.014))

	// Create second plugin
	helper2 := plugin.NewTestHelper(t)
	helper2.Plugin().SetProjectedCostResponse("aws:ec2/instance:Instance",
		plugin.QuickResponse("USD", 12.0, 0.016))

	conn1 := helper1.Dial()
	conn2 := helper2.Dial()

	clients := []*pluginhost.Client{
		{Name: "plugin1", API: proto.NewCostSourceClient(conn1)},
		{Name: "plugin2", API: proto.NewCostSourceClient(conn2)},
	}

	eng := engine.New(clients, nil)

	resources := []engine.ResourceDescriptor{
		{Type: "aws:ec2/instance:Instance", ID: "i-001", Provider: "aws"},
	}

	ctx := context.Background()
	results, err := eng.GetProjectedCost(ctx, resources)

	require.NoError(t, err)
	require.Len(t, results, 1) // Only first successful plugin result is used

	// Verify only the first plugin contributed
	assert.Equal(t, "plugin1", results[0].Adapter)
	assert.InDelta(t, 10.0, results[0].Monthly, 1e-9)
}

// TestGetProjectedCost_PartialData tests scenario with missing data for some resources.
func TestGetProjectedCost_PartialData(t *testing.T) {
	t.Parallel()

	helper := plugin.NewTestHelper(t)
	helper.ConfigureScenario(plugin.ScenarioPartialData)

	conn := helper.Dial()
	client := &pluginhost.Client{
		Name: "test-plugin",
		API:  proto.NewCostSourceClient(conn),
	}

	eng := engine.New([]*pluginhost.Client{client}, nil)

	resources := []engine.ResourceDescriptor{
		{Type: "aws:ec2/instance:Instance", ID: "i-001", Provider: "aws"},
		{Type: "aws:s3/bucket:Bucket", ID: "bucket-001", Provider: "aws"},
	}

	ctx := context.Background()
	results, err := eng.GetProjectedCost(ctx, resources)

	require.NoError(t, err)
	require.Len(t, results, 2)

	byID := make(map[string]engine.CostResult, len(results))
	for _, r := range results {
		byID[r.ResourceID] = r
	}

	// EC2 resource should have data from plugin
	ec2 := byID["i-001"]
	assert.Equal(t, "test-plugin", ec2.Adapter)
	assert.Greater(t, ec2.Monthly, 0.0)

	// S3 resource should fall back to "none"
	s3 := byID["bucket-001"]
	assert.Equal(t, "none", s3.Adapter)
	assert.InDelta(t, 0.0, s3.Monthly, 1e-9)
}

// TestGetProjectedCost_HighCost tests high-cost scenario.
func TestGetProjectedCost_HighCost(t *testing.T) {
	t.Parallel()

	helper := plugin.NewTestHelper(t)
	helper.ConfigureScenario(plugin.ScenarioHighCost)

	conn := helper.Dial()
	client := &pluginhost.Client{
		Name: "test-plugin",
		API:  proto.NewCostSourceClient(conn),
	}

	eng := engine.New([]*pluginhost.Client{client}, nil)

	resources := []engine.ResourceDescriptor{
		{Type: "aws:ec2/instance:Instance", ID: "i-001", Provider: "aws"},
	}

	ctx := context.Background()
	results, err := eng.GetProjectedCost(ctx, resources)

	require.NoError(t, err)
	require.Len(t, results, 1)

	result := results[0]
	assert.Equal(t, "test-plugin", result.Adapter)
	assert.Greater(t, result.Monthly, 1000.0) // High cost scenario
	assert.Contains(t, result.Notes, "GPU")   // Should indicate expensive resource
}

// TestGetProjectedCost_ZeroCost tests free-tier resources.
func TestGetProjectedCost_ZeroCost(t *testing.T) {
	t.Parallel()

	helper := plugin.NewTestHelper(t)
	helper.ConfigureScenario(plugin.ScenarioZeroCost)

	conn := helper.Dial()
	client := &pluginhost.Client{
		Name: "test-plugin",
		API:  proto.NewCostSourceClient(conn),
	}

	eng := engine.New([]*pluginhost.Client{client}, nil)

	resources := []engine.ResourceDescriptor{
		{Type: "aws:s3/bucket:Bucket", ID: "bucket-001", Provider: "aws"},
	}

	ctx := context.Background()
	results, err := eng.GetProjectedCost(ctx, resources)

	require.NoError(t, err)
	require.Len(t, results, 1)

	result := results[0]
	assert.Equal(t, "test-plugin", result.Adapter)
	assert.InDelta(t, 0.0, result.Monthly, 1e-9)
	assert.InDelta(t, 0.0, result.Hourly, 1e-9)
	assert.Contains(t, result.Notes, "Free tier")
}

// TestGetProjectedCost_MultiCurrency tests mixed currency handling.
func TestGetProjectedCost_MultiCurrency(t *testing.T) {
	t.Parallel()

	helper := plugin.NewTestHelper(t)
	helper.ConfigureScenario(plugin.ScenarioMultiCurrency)

	conn := helper.Dial()
	client := &pluginhost.Client{
		Name: "test-plugin",
		API:  proto.NewCostSourceClient(conn),
	}

	eng := engine.New([]*pluginhost.Client{client}, nil)

	resources := []engine.ResourceDescriptor{
		{Type: "aws:ec2/instance:Instance", ID: "i-001", Provider: "aws"},
		{Type: "aws:rds/instance:Instance", ID: "db-001", Provider: "aws"},
	}

	ctx := context.Background()
	results, err := eng.GetProjectedCost(ctx, resources)

	require.NoError(t, err)
	require.Len(t, results, 2)

	// Verify different currencies
	currencies := make(map[string]bool)
	for _, result := range results {
		currencies[result.Currency] = true
	}
	assert.Greater(t, len(currencies), 1, "Should have multiple currencies")
}

// TestGetProjectedCost_WithBreakdown tests cost breakdown data.
func TestGetProjectedCost_WithBreakdown(t *testing.T) {
	t.Parallel()

	helper := plugin.NewTestHelper(t)
	helper.ConfigureScenario(plugin.ScenarioSuccess)

	conn := helper.Dial()
	client := &pluginhost.Client{
		Name: "test-plugin",
		API:  proto.NewCostSourceClient(conn),
	}

	eng := engine.New([]*pluginhost.Client{client}, nil)

	resources := []engine.ResourceDescriptor{
		{Type: "aws:lambda/function:Function", ID: "func-001", Provider: "aws"},
	}

	ctx := context.Background()
	results, err := eng.GetProjectedCost(ctx, resources)

	require.NoError(t, err)
	require.Len(t, results, 1)

	result := results[0]
	assert.NotNil(t, result.Breakdown)
	// Mock plugin returns unit_price breakdown
	assert.Contains(t, result.Breakdown, "unit_price")
}

// TestGetActualCost_WithPlugin tests actual cost retrieval.
func TestGetActualCost_WithPlugin(t *testing.T) {
	t.Parallel()

	helper := plugin.NewTestHelper(t)

	// Configure actual cost response
	helper.Plugin().ConfigureActualCostScenario("i-1234567890abcdef0", 45.67, map[string]float64{
		"compute": 30.00,
		"storage": 15.67,
	})

	conn := helper.Dial()
	client := &pluginhost.Client{
		Name: "test-plugin",
		API:  proto.NewCostSourceClient(conn),
	}

	eng := engine.New([]*pluginhost.Client{client}, nil)

	resources := []engine.ResourceDescriptor{
		{Type: "aws:ec2/instance:Instance", ID: "i-1234567890abcdef0", Provider: "aws"},
	}

	from := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2024, 1, 31, 23, 59, 59, 0, time.UTC)

	ctx := context.Background()
	results, err := eng.GetActualCost(ctx, resources, from, to)

	require.NoError(t, err)
	require.Len(t, results, 1)

	result := results[0]
	assert.Equal(t, "test-plugin", result.Adapter)
	assert.InDelta(t, 45.67, result.TotalCost, 1e-9)
	assert.NotEmpty(t, result.CostPeriod)
	assert.Equal(t, from, result.StartDate)
	assert.Equal(t, to, result.EndDate)
	assert.Contains(t, result.Breakdown, "compute")
	assert.Contains(t, result.Breakdown, "storage")
}

// TestGetActualCost_NoPlugin tests actual cost with no plugin.
func TestGetActualCost_NoPlugin(t *testing.T) {
	t.Parallel()

	eng := engine.New(nil, nil)

	resources := []engine.ResourceDescriptor{
		{Type: "aws:ec2/instance:Instance", ID: "i-001", Provider: "aws"},
	}

	from := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2024, 1, 31, 23, 59, 59, 0, time.UTC)

	ctx := context.Background()
	results, err := eng.GetActualCost(ctx, resources, from, to)

	require.NoError(t, err)
	require.Len(t, results, 1)

	// Should return placeholder with "none" adapter
	result := results[0]
	assert.Equal(t, "none", result.Adapter)
	assert.InDelta(t, 0.0, result.TotalCost, 1e-9)
	assert.Contains(t, result.Notes, "No actual cost data")
}

// TestGetActualCost_TimeRange tests time range handling.
func TestGetActualCost_TimeRange(t *testing.T) {
	t.Parallel()

	helper := plugin.NewTestHelper(t)
	helper.Plugin().ConfigureActualCostScenario("i-001", 100.0, map[string]float64{
		"compute": 100.0,
	})

	conn := helper.Dial()
	client := &pluginhost.Client{
		Name: "test-plugin",
		API:  proto.NewCostSourceClient(conn),
	}

	eng := engine.New([]*pluginhost.Client{client}, nil)

	resources := []engine.ResourceDescriptor{
		{Type: "aws:ec2/instance:Instance", ID: "i-001", Provider: "aws"},
	}

	from := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2024, 1, 10, 23, 59, 59, 0, time.UTC)

	ctx := context.Background()
	results, err := eng.GetActualCost(ctx, resources, from, to)

	require.NoError(t, err)
	require.Len(t, results, 1)

	result := results[0]
	assert.InDelta(t, 100.0, result.TotalCost, 1e-9)
	// Period can be in days or weeks depending on duration
	assert.NotEmpty(t, result.CostPeriod)

	// Verify monthly projection is calculated
	assert.Greater(t, result.Monthly, 0.0)
	assert.Greater(t, result.Hourly, 0.0)
}

// TestGetProjectedCost_SupportsFilterUnsupported tests that plugins declaring
// Supported=false via Supports() RPC are filtered out of plugin selection.
func TestGetProjectedCost_SupportsFilterUnsupported(t *testing.T) {
	t.Parallel()

	// Create supporting plugin (default: SupportsAll=true)
	helperSupported := plugin.NewTestHelper(t)
	helperSupported.Plugin().SetProjectedCostResponse("aws:ec2/instance:Instance",
		plugin.QuickResponse("USD", 10.0, 0.014))

	// Create non-supporting plugin (e.g., recorder)
	helperUnsupported := plugin.NewTestHelper(t)
	helperUnsupported.Plugin().SetSupportsAll(false)
	// Also configure a $0 response to verify it doesn't contaminate
	helperUnsupported.Plugin().SetProjectedCostResponse("aws:ec2/instance:Instance",
		plugin.QuickResponse("USD", 0.0, 0.0))

	connSupported := helperSupported.Dial()
	connUnsupported := helperUnsupported.Dial()

	// Put unsupported plugin first to prove filtering works regardless of order
	clients := []*pluginhost.Client{
		{Name: "recorder", API: proto.NewCostSourceClient(connUnsupported)},
		{Name: "aws-public", API: proto.NewCostSourceClient(connSupported)},
	}

	eng := engine.New(clients, nil)

	resources := []engine.ResourceDescriptor{
		{Type: "aws:ec2/instance:Instance", ID: "i-001", Provider: "aws"},
	}

	ctx := context.Background()
	results, err := eng.GetProjectedCost(ctx, resources)

	require.NoError(t, err)
	require.Len(t, results, 1)

	// Only the supported plugin's result should be used
	assert.Equal(t, "aws-public", results[0].Adapter)
	assert.InDelta(t, 10.0, results[0].Monthly, 1e-9)
}

// TestGetProjectedCost_SupportsFailOpen tests that if a plugin's Supports()
// RPC fails (e.g., unimplemented), the plugin is still included (fail-open).
func TestGetProjectedCost_SupportsFailOpen(t *testing.T) {
	t.Parallel()

	// Default mock server uses UnimplementedCostSourceServiceServer, which
	// returns Unimplemented for Supports(). The engine should treat this as
	// "supports everything" (fail-open for backward compatibility).
	helper := plugin.NewTestHelper(t)
	helper.Plugin().SetSupportsAll(true)
	helper.Plugin().SetProjectedCostResponse("aws:ec2/instance:Instance",
		plugin.QuickResponse("USD", 10.0, 0.014))

	conn := helper.Dial()
	client := &pluginhost.Client{
		Name: "test-plugin",
		API:  proto.NewCostSourceClient(conn),
	}

	eng := engine.New([]*pluginhost.Client{client}, nil)

	resources := []engine.ResourceDescriptor{
		{Type: "aws:ec2/instance:Instance", ID: "i-001", Provider: "aws"},
	}

	ctx := context.Background()
	results, err := eng.GetProjectedCost(ctx, resources)

	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.Equal(t, "test-plugin", results[0].Adapter)
	assert.InDelta(t, 10.0, results[0].Monthly, 1e-9)
}

// TestGetProjectedCost_AllUnsupported tests that when all plugins declare
// Supported=false, the engine falls back to spec or no-cost-data result.
func TestGetProjectedCost_AllUnsupported(t *testing.T) {
	t.Parallel()

	helper := plugin.NewTestHelper(t)
	helper.Plugin().SetSupportsAll(false)
	helper.Plugin().SetProjectedCostResponse("aws:ec2/instance:Instance",
		plugin.QuickResponse("USD", 0.0, 0.0))

	conn := helper.Dial()
	client := &pluginhost.Client{
		Name: "recorder",
		API:  proto.NewCostSourceClient(conn),
	}

	eng := engine.New([]*pluginhost.Client{client}, nil)

	resources := []engine.ResourceDescriptor{
		{Type: "aws:ec2/instance:Instance", ID: "i-001", Provider: "aws"},
	}

	ctx := context.Background()
	results, err := eng.GetProjectedCost(ctx, resources)

	require.NoError(t, err)
	require.Len(t, results, 1)

	// Should fall back to "none" adapter with no pricing info
	assert.Equal(t, "none", results[0].Adapter)
	assert.Contains(t, results[0].Notes, "No pricing information available")
}

// TestGetProjectedCost_BreakOnFirstSuccess tests that the projected cost loop
// stops after the first successful plugin result.
func TestGetProjectedCost_BreakOnFirstSuccess(t *testing.T) {
	t.Parallel()

	// Create two plugins, both support the resource
	helper1 := plugin.NewTestHelper(t)
	helper1.Plugin().SetProjectedCostResponse("aws:ec2/instance:Instance",
		plugin.QuickResponse("USD", 10.0, 0.014))

	helper2 := plugin.NewTestHelper(t)
	helper2.Plugin().SetProjectedCostResponse("aws:ec2/instance:Instance",
		plugin.QuickResponse("USD", 999.0, 1.369))

	conn1 := helper1.Dial()
	conn2 := helper2.Dial()

	clients := []*pluginhost.Client{
		{Name: "plugin1", API: proto.NewCostSourceClient(conn1)},
		{Name: "plugin2", API: proto.NewCostSourceClient(conn2)},
	}

	eng := engine.New(clients, nil)

	resources := []engine.ResourceDescriptor{
		{Type: "aws:ec2/instance:Instance", ID: "i-001", Provider: "aws"},
	}

	ctx := context.Background()
	results, err := eng.GetProjectedCost(ctx, resources)

	require.NoError(t, err)
	require.Len(t, results, 1) // Only first result, not both

	// First plugin wins
	assert.Equal(t, "plugin1", results[0].Adapter)
	assert.InDelta(t, 10.0, results[0].Monthly, 1e-9)
}

// TestGetProjectedCost_FallbackOnFirstPluginError tests that when the first
// plugin fails, the engine falls back to the next plugin.
func TestGetProjectedCost_FallbackOnFirstPluginError(t *testing.T) {
	t.Parallel()

	// First plugin has error injection
	helper1 := plugin.NewTestHelper(t)
	helper1.Plugin().SetError("GetProjectedCost", plugin.ErrorUnavailable)

	// Second plugin works
	helper2 := plugin.NewTestHelper(t)
	helper2.Plugin().SetProjectedCostResponse("aws:ec2/instance:Instance",
		plugin.QuickResponse("USD", 12.0, 0.016))

	conn1 := helper1.Dial()
	conn2 := helper2.Dial()

	clients := []*pluginhost.Client{
		{Name: "plugin1", API: proto.NewCostSourceClient(conn1)},
		{Name: "plugin2", API: proto.NewCostSourceClient(conn2)},
	}

	eng := engine.New(clients, nil)

	resources := []engine.ResourceDescriptor{
		{Type: "aws:ec2/instance:Instance", ID: "i-001", Provider: "aws"},
	}

	ctx := context.Background()
	results, err := eng.GetProjectedCost(ctx, resources)

	require.NoError(t, err)
	require.Len(t, results, 1)

	// Second plugin should provide the result (fallback from first)
	assert.Equal(t, "plugin2", results[0].Adapter)
	assert.InDelta(t, 12.0, results[0].Monthly, 1e-9)
}
