package engine

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/resourcetype"
)

// TestCreateCrossProviderAggregation_DailyGrouping tests daily aggregation.
func TestCreateCrossProviderAggregation_DailyGrouping(t *testing.T) {
	t.Parallel()

	jan1 := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	jan2 := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)

	results := []CostResult{
		{
			ResourceType: "aws:ec2:Instance",
			TotalCost:    100.0,
			Currency:     "USD",
			StartDate:    jan1,
			EndDate:      jan2,
		},
		{
			ResourceType: "azure:compute:VirtualMachine",
			TotalCost:    150.0,
			Currency:     "USD",
			StartDate:    jan1,
			EndDate:      jan2,
		},
	}

	aggregations, err := CreateCrossProviderAggregation(results, GroupByDaily)

	require.NoError(t, err)
	require.Len(t, aggregations, 1)

	agg := aggregations[0]
	assert.Equal(t, "2024-01-01", agg.Period)
	assert.InDelta(t, 250.0, agg.Total, 1e-9) // 100 + 150
	assert.Equal(t, "USD", agg.Currency)
	assert.Contains(t, agg.Providers, "aws")
	assert.Contains(t, agg.Providers, "azure")
	assert.InDelta(t, 100.0, agg.Providers["aws"], 1e-9)
	assert.InDelta(t, 150.0, agg.Providers["azure"], 1e-9)
}

// TestCreateCrossProviderAggregation_MonthlyGrouping tests monthly aggregation.
func TestCreateCrossProviderAggregation_MonthlyGrouping(t *testing.T) {
	t.Parallel()

	jan1 := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	jan31 := time.Date(2024, 1, 31, 23, 59, 59, 0, time.UTC)
	feb1 := time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC)
	feb29 := time.Date(2024, 2, 29, 23, 59, 59, 0, time.UTC)

	results := []CostResult{
		{
			ResourceType: "aws:ec2:Instance",
			TotalCost:    3100.0,
			Currency:     "USD",
			StartDate:    jan1,
			EndDate:      jan31,
		},
		{
			ResourceType: "azure:compute:VirtualMachine",
			TotalCost:    4650.0,
			Currency:     "USD",
			StartDate:    feb1,
			EndDate:      feb29,
		},
	}

	aggregations, err := CreateCrossProviderAggregation(results, GroupByMonthly)

	require.NoError(t, err)
	require.Len(t, aggregations, 2)

	// Verify January
	jan := aggregations[0]
	assert.Equal(t, "2024-01", jan.Period)
	assert.InDelta(t, 3100.0, jan.Total, 1e-9)
	assert.Contains(t, jan.Providers, "aws")

	// Verify February
	feb := aggregations[1]
	assert.Equal(t, "2024-02", feb.Period)
	assert.InDelta(t, 4650.0, feb.Total, 1e-9)
	assert.Contains(t, feb.Providers, "azure")
}

// TestCreateCrossProviderAggregation_MultipleProviders tests aggregation with multiple providers.
func TestCreateCrossProviderAggregation_MultipleProviders(t *testing.T) {
	t.Parallel()

	jan1 := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	jan2 := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)

	results := []CostResult{
		{
			ResourceType: "aws:ec2:Instance",
			TotalCost:    100.0,
			Currency:     "USD",
			StartDate:    jan1,
			EndDate:      jan2,
		},
		{
			ResourceType: "azure:compute:VirtualMachine",
			TotalCost:    150.0,
			Currency:     "USD",
			StartDate:    jan1,
			EndDate:      jan2,
		},
		{
			ResourceType: "gcp:compute:Instance",
			TotalCost:    75.0,
			Currency:     "USD",
			StartDate:    jan1,
			EndDate:      jan2,
		},
	}

	aggregations, err := CreateCrossProviderAggregation(results, GroupByDaily)

	require.NoError(t, err)
	require.Len(t, aggregations, 1)

	agg := aggregations[0]
	assert.InDelta(t, 325.0, agg.Total, 1e-9) // 100 + 150 + 75
	assert.Len(t, agg.Providers, 3)
	assert.InDelta(t, 100.0, agg.Providers["aws"], 1e-9)
	assert.InDelta(t, 150.0, agg.Providers["azure"], 1e-9)
	assert.InDelta(t, 75.0, agg.Providers["gcp"], 1e-9)
}

// TestCreateCrossProviderAggregation_MultipleDays tests aggregation across multiple days.
func TestCreateCrossProviderAggregation_MultipleDays(t *testing.T) {
	t.Parallel()

	jan1 := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	jan2 := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)
	jan3 := time.Date(2024, 1, 3, 0, 0, 0, 0, time.UTC)
	jan4 := time.Date(2024, 1, 4, 0, 0, 0, 0, time.UTC)

	results := []CostResult{
		{
			ResourceType: "aws:ec2:Instance",
			TotalCost:    100.0,
			Currency:     "USD",
			StartDate:    jan1,
			EndDate:      jan2,
		},
		{
			ResourceType: "aws:ec2:Instance",
			TotalCost:    110.0,
			Currency:     "USD",
			StartDate:    jan3,
			EndDate:      jan4,
		},
		{
			ResourceType: "azure:compute:VirtualMachine",
			TotalCost:    200.0,
			Currency:     "USD",
			StartDate:    jan1,
			EndDate:      jan2,
		},
	}

	aggregations, err := CreateCrossProviderAggregation(results, GroupByDaily)

	require.NoError(t, err)
	require.Len(t, aggregations, 2)

	// Verify sorting by period (chronological order)
	assert.Equal(t, "2024-01-01", aggregations[0].Period)
	assert.Equal(t, "2024-01-03", aggregations[1].Period)

	// Verify Day 1 totals
	day1 := aggregations[0]
	assert.InDelta(t, 300.0, day1.Total, 1e-9) // 100 + 200
	assert.InDelta(t, 100.0, day1.Providers["aws"], 1e-9)
	assert.InDelta(t, 200.0, day1.Providers["azure"], 1e-9)

	// Verify Day 3 totals
	day3 := aggregations[1]
	assert.InDelta(t, 110.0, day3.Total, 1e-9)
	assert.InDelta(t, 110.0, day3.Providers["aws"], 1e-9)
}

// TestCreateCrossProviderAggregation_WithDailyCosts tests aggregation with daily cost breakdown.
func TestCreateCrossProviderAggregation_WithDailyCosts(t *testing.T) {
	t.Parallel()

	jan1 := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	jan4 := time.Date(2024, 1, 4, 0, 0, 0, 0, time.UTC)

	results := []CostResult{
		{
			ResourceType: "aws:ec2:Instance",
			Currency:     "USD",
			StartDate:    jan1,
			EndDate:      jan4,
			DailyCosts:   []float64{100.0, 110.0, 120.0}, // 3 days of costs
		},
	}

	aggregations, err := CreateCrossProviderAggregation(results, GroupByDaily)

	require.NoError(t, err)
	require.Len(t, aggregations, 3)

	// Verify daily breakdown
	assert.Equal(t, "2024-01-01", aggregations[0].Period)
	assert.InDelta(t, 100.0, aggregations[0].Total, 1e-9)

	assert.Equal(t, "2024-01-02", aggregations[1].Period)
	assert.InDelta(t, 110.0, aggregations[1].Total, 1e-9)

	assert.Equal(t, "2024-01-03", aggregations[2].Period)
	assert.InDelta(t, 120.0, aggregations[2].Total, 1e-9)
}

// TestCreateCrossProviderAggregation_FallbackToMonthly tests fallback to monthly costs.
func TestCreateCrossProviderAggregation_FallbackToMonthly(t *testing.T) {
	t.Parallel()

	jan1 := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	jan2 := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)

	results := []CostResult{
		{
			ResourceType: "aws:ec2:Instance",
			TotalCost:    0,      // No actual cost
			Monthly:      3100.0, // Fall back to monthly estimate
			Currency:     "USD",
			StartDate:    jan1,
			EndDate:      jan2,
		},
	}

	aggregations, err := CreateCrossProviderAggregation(results, GroupByDaily)

	require.NoError(t, err)
	require.Len(t, aggregations, 1)

	// Should convert monthly to daily (3100 / 30.44 ≈ 101.84)
	agg := aggregations[0]
	assert.InDelta(t, 101.84, agg.Total, 0.1)
}

// TestCreateCrossProviderAggregation_EmptyCurrencyDefaultsToUSD tests empty currency handling.
func TestCreateCrossProviderAggregation_EmptyCurrencyDefaultsToUSD(t *testing.T) {
	t.Parallel()

	jan1 := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	jan2 := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)

	results := []CostResult{
		{
			ResourceType: "aws:ec2:Instance",
			TotalCost:    100.0,
			Currency:     "", // Empty currency
			StartDate:    jan1,
			EndDate:      jan2,
		},
		{
			ResourceType: "azure:compute:VirtualMachine",
			TotalCost:    150.0,
			Currency:     "USD",
			StartDate:    jan1,
			EndDate:      jan2,
		},
	}

	aggregations, err := CreateCrossProviderAggregation(results, GroupByDaily)

	require.NoError(t, err)
	require.Len(t, aggregations, 1)

	// Empty currency should default to USD and match
	agg := aggregations[0]
	assert.Equal(t, "USD", agg.Currency)
	assert.InDelta(t, 250.0, agg.Total, 1e-9)
}

// TestCreateCrossProviderAggregation_ZeroDateHandling tests handling of zero dates.
func TestCreateCrossProviderAggregation_ZeroDateHandling(t *testing.T) {
	t.Parallel()

	jan1 := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)

	results := []CostResult{
		{
			ResourceType: "aws:ec2:Instance",
			TotalCost:    100.0,
			Currency:     "USD",
			StartDate:    jan1,
			EndDate:      time.Time{}, // Zero date (should be valid)
		},
	}

	aggregations, err := CreateCrossProviderAggregation(results, GroupByDaily)

	// Should succeed (zero EndDate is allowed as long as it's not before StartDate)
	require.NoError(t, err)
	require.Len(t, aggregations, 1)
}

// TestCreateCrossProviderAggregation_SortingOrder tests chronological sorting.
func TestCreateCrossProviderAggregation_SortingOrder(t *testing.T) {
	t.Parallel()

	jan1 := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	jan2 := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)
	jan15 := time.Date(2024, 1, 15, 0, 0, 0, 0, time.UTC)
	jan16 := time.Date(2024, 1, 16, 0, 0, 0, 0, time.UTC)
	dec31 := time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC)
	jan1Next := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

	results := []CostResult{
		{
			ResourceType: "aws:ec2:Instance",
			TotalCost:    100.0,
			Currency:     "USD",
			StartDate:    dec31, // Latest date
			EndDate:      jan1Next,
		},
		{
			ResourceType: "aws:ec2:Instance",
			TotalCost:    100.0,
			Currency:     "USD",
			StartDate:    jan1, // Earliest date
			EndDate:      jan2,
		},
		{
			ResourceType: "aws:ec2:Instance",
			TotalCost:    100.0,
			Currency:     "USD",
			StartDate:    jan15, // Middle date
			EndDate:      jan16,
		},
	}

	aggregations, err := CreateCrossProviderAggregation(results, GroupByDaily)

	require.NoError(t, err)
	require.Len(t, aggregations, 3)

	// Verify chronological order
	assert.Equal(t, "2024-01-01", aggregations[0].Period)
	assert.Equal(t, "2024-01-15", aggregations[1].Period)
	assert.Equal(t, "2024-12-31", aggregations[2].Period)
}

// A billed row carries DailyCosts. A state estimate has only TotalCost.
// Period totals must include both, and the provider must stay the cloud.
func TestCrossProviderAggregationKeepsEstimateWithoutDailyCosts(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	results := []CostResult{
		{
			ResourceType: "aws:ec2:Instance",
			ResourceID:   "i-billed",
			Currency:     "USD",
			TotalCost:    10,
			DailyCosts:   []float64{10},
			StartDate:    start,
			EndDate:      start.AddDate(0, 0, 1),
		},
		{
			ResourceType: "aws:ec2:Instance",
			ResourceID:   "i-estimated",
			Currency:     "USD",
			TotalCost:    57.60,
			StartDate:    start,
			EndDate:      start.AddDate(0, 0, 1),
		},
	}

	for _, group := range []GroupBy{GroupByDaily, GroupByMonthly} {
		t.Run(string(group), func(t *testing.T) {
			t.Parallel()
			aggregations, err := CreateCrossProviderAggregation(results, group)
			require.NoError(t, err)
			require.Len(t, aggregations, 1)
			assert.Contains(t, aggregations[0].Providers, "aws")
			assert.NotContains(t, aggregations[0].Providers, "2026-09-01")
			assert.NotContains(t, aggregations[0].Providers, "2026-09")
			assert.InDelta(t, 67.60, aggregations[0].Total, 1e-9)
			assert.InDelta(t, 67.60, aggregations[0].Providers["aws"], 1e-9)
		})
	}
}

// TestAggregateResults_SingleResource tests aggregation with one resource.
func TestAggregateResults_SingleResource(t *testing.T) {
	t.Parallel()

	results := []CostResult{
		{
			ResourceType: "aws:ec2/instance:Instance",
			ResourceID:   "i-001",
			Monthly:      10.0,
			Hourly:       0.014,
			Currency:     "USD",
		},
	}

	aggregated := AggregateResults(results)

	require.NotNil(t, aggregated)
	assert.InDelta(t, 10.0, aggregated.Summary.TotalMonthly, 1e-9)
	assert.InDelta(t, 0.014, aggregated.Summary.TotalHourly, 1e-9)
	assert.Equal(t, "USD", aggregated.Summary.Currency)
	assert.Len(t, aggregated.Resources, 1)
}

// TestAggregateResults_MultipleResources tests aggregation with multiple resources.
func TestAggregateResults_MultipleResources(t *testing.T) {
	t.Parallel()

	results := []CostResult{
		{
			ResourceType: "aws:ec2/instance:Instance",
			Monthly:      10.0,
			Hourly:       0.014,
			Currency:     "USD",
		},
		{
			ResourceType: "aws:s3/bucket:Bucket",
			Monthly:      5.0,
			Hourly:       0.007,
			Currency:     "USD",
		},
		{
			ResourceType: "aws:rds/instance:Instance",
			Monthly:      20.0,
			Hourly:       0.027,
			Currency:     "USD",
		},
	}

	aggregated := AggregateResults(results)

	require.NotNil(t, aggregated)
	assert.InDelta(t, 35.0, aggregated.Summary.TotalMonthly, 1e-9)
	assert.InDelta(t, 0.048, aggregated.Summary.TotalHourly, 0.001)
	assert.Len(t, aggregated.Resources, 3)
}

// TestAggregateResults_ByProvider tests provider-level aggregation.
func TestAggregateResults_ByProvider(t *testing.T) {
	t.Parallel()

	results := []CostResult{
		{
			ResourceType: "aws:ec2/instance:Instance",
			Monthly:      10.0,
			Currency:     "USD",
		},
		{
			ResourceType: "aws:s3/bucket:Bucket",
			Monthly:      5.0,
			Currency:     "USD",
		},
		{
			ResourceType: "azure:compute/virtualMachine:VirtualMachine",
			Monthly:      15.0,
			Currency:     "USD",
		},
	}

	aggregated := AggregateResults(results)

	assert.InDelta(t, 15.0, aggregated.Summary.ByProvider["aws"], 1e-9)
	assert.InDelta(t, 15.0, aggregated.Summary.ByProvider["azure"], 1e-9)
}

// TestAggregateResults_ByService tests service-level aggregation.
func TestAggregateResults_ByService(t *testing.T) {
	t.Parallel()

	results := []CostResult{
		{
			ResourceType: "aws:ec2/instance:Instance",
			Monthly:      10.0,
			Currency:     "USD",
		},
		{
			ResourceType: "aws:ec2/volume:Volume",
			Monthly:      3.0,
			Currency:     "USD",
		},
		{
			ResourceType: "aws:s3/bucket:Bucket",
			Monthly:      5.0,
			Currency:     "USD",
		},
	}

	aggregated := AggregateResults(results)

	assert.InDelta(t, 13.0, aggregated.Summary.ByService["ec2"], 1e-9)
	assert.InDelta(t, 5.0, aggregated.Summary.ByService["s3"], 1e-9)
}

// TestAggregateResults_ByAdapter tests adapter-level aggregation.
func TestAggregateResults_ByAdapter(t *testing.T) {
	t.Parallel()

	results := []CostResult{
		{
			ResourceType: "aws:ec2/instance:Instance",
			Adapter:      "plugin1",
			Monthly:      10.0,
			Currency:     "USD",
		},
		{
			ResourceType: "aws:s3/bucket:Bucket",
			Adapter:      "plugin2",
			Monthly:      5.0,
			Currency:     "USD",
		},
		{
			ResourceType: "aws:rds/instance:Instance",
			Adapter:      "local-spec",
			Monthly:      20.0,
			Currency:     "USD",
		},
	}

	aggregated := AggregateResults(results)

	assert.InDelta(t, 10.0, aggregated.Summary.ByAdapter["plugin1"], 1e-9)
	assert.InDelta(t, 5.0, aggregated.Summary.ByAdapter["plugin2"], 1e-9)
	assert.InDelta(t, 20.0, aggregated.Summary.ByAdapter["local-spec"], 1e-9)
}

func TestAggregation_ZeroCostsNoDivideByZero(t *testing.T) {
	t.Parallel()

	results := []CostResult{
		{
			ResourceType: "aws:ec2:Instance",
			Monthly:      0.0,
			Hourly:       0.0,
			Currency:     "USD",
		},
	}

	aggregated := AggregateResults(results)

	require.NotNil(t, aggregated)
	assert.InDelta(t, 0.0, aggregated.Summary.TotalMonthly, 1e-9)
	assert.InDelta(t, 0.0, aggregated.Summary.TotalHourly, 1e-9)
}

func TestAggregation_SingleResultUnchanged(t *testing.T) {
	t.Parallel()

	results := []CostResult{
		{
			ResourceType: "aws:ec2:Instance",
			Monthly:      123.45,
			Hourly:       0.5,
			Currency:     "EUR",
		},
	}

	aggregated := AggregateResults(results)

	require.NotNil(t, aggregated)

	assert.InDelta(t, 123.45, aggregated.Summary.TotalMonthly, 1e-9)

	assert.InDelta(t, 0.5, aggregated.Summary.TotalHourly, 1e-9)

	assert.Equal(t, "EUR", aggregated.Summary.Currency)
}

func TestEdgeCase_LargeValuesNoOverflow(t *testing.T) {
	t.Parallel()

	// Use very large numbers, much smaller than MaxFloat64 (1.8e308), to allow addition without overflow
	largeValue := float64(1e300)
	numResources := 100
	results := make([]CostResult, numResources)
	for i := 0; i < numResources; i++ {
		results[i] = CostResult{
			ResourceType: "large:resource",
			Monthly:      largeValue,
			Hourly:       largeValue / 730,
			Currency:     "USD",
		}
	}

	aggregated := AggregateResults(results)

	require.NotNil(t, aggregated)
	// Use InDelta for large floating point comparisons due to precision limits
	assert.InDelta(t, largeValue*float64(numResources), aggregated.Summary.TotalMonthly, 1e299)
	assert.InDelta(t, (largeValue/730)*float64(numResources), aggregated.Summary.TotalHourly, 1e296)
	assert.Equal(t, "USD", aggregated.Summary.Currency)
}

// TestEdgeCase_NilPropertiesNoNilPointerPanic verifies that resources with nil Properties
// do not cause nil pointer panics during processing.
func TestEdgeCase_NilPropertiesNoNilPointerPanic(t *testing.T) {
	t.Parallel()

	// Create resource descriptor with nil Properties map
	resource := ResourceDescriptor{
		Type:       "aws:ec2:Instance",
		ID:         "i-nil-props",
		Properties: nil, // Explicitly nil
	}

	// Validate should handle nil Properties gracefully
	err := resource.Validate()
	require.NoError(t, err, "Validate should not panic or error on nil Properties")

	// FilterResources should handle nil Properties
	resources := []ResourceDescriptor{resource}
	filtered := FilterResources(resources, "provider=aws")
	assert.NotNil(t, filtered, "FilterResources should not panic on nil Properties")
}

// TestEdgeCase_UnknownProviderReturnsUnknown verifies extractProviderFromType handles
// malformed resource types by returning "unknown".
func TestEdgeCase_UnknownProviderReturnsUnknown(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		resourceType string
		expected     string
	}{
		{"empty_string", "", "unknown"},
		{"no_colon", "simpleresource", "simpleresource"},
		{"standard_format", "aws:ec2:Instance", "aws"},
		{"azure_format", "azure:compute:VirtualMachine", "azure"},
		{"gcp_format", "gcp:compute:Instance", "gcp"},
		{"leading_colon", ":ec2:Instance", "unknown"},
		{"terraform_aws", "aws_instance", "aws"},
		{"terraform_multi_underscore", "aws_ebs_volume", "aws"},
		{"terraform_azurerm", "azurerm_linux_virtual_machine", "azure"},
		{"terraform_google", "google_compute_instance", "gcp"},
		{"leading_underscore", "_instance", "_instance"},
		{"pulumi_type_with_underscore", "aws:ec2/vpc_endpoint:VpcEndpoint", "aws"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := resourcetype.ExtractProvider(tt.resourceType)
			assert.Equal(t, tt.expected, result)
		})
	}
}
