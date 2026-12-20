package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

// testDayOfMonth is the fixed day used when computing overview results in
// tests so delta extrapolation is deterministic.
const testDayOfMonth = 15

// ---------------------------------------------------------------------------
// StatusIcon
// ---------------------------------------------------------------------------

func TestStatusIcon(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status ResourceStatus
		want   string
	}{
		{StatusActive, "\u2713"},
		{StatusCreating, "+"},
		{StatusUpdating, "~"},
		{StatusDeleting, "-"},
		{StatusReplacing, "\u21bb"},
		{ResourceStatus(99), "?"},
	}
	for _, tt := range tests {
		t.Run(tt.status.String(), func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, StatusIcon(tt.status))
		})
	}
}

// ---------------------------------------------------------------------------
// FormatOverviewCurrency
// ---------------------------------------------------------------------------

func TestFormatOverviewCurrency(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		amount float64
		want   string
	}{
		{"zero", 0, "$0.00"},
		{"small", 1.50, "$1.50"},
		{"hundreds", 123.45, "$123.45"},
		{"thousands", 1234.56, "$1,234.56"},
		{"large", 12345678.90, "$12,345,678.90"},
		{"negative", -50.00, "-$50.00"},
		{"negative_thousands", -1234.56, "-$1,234.56"},
		{"fractional_cents", 0.99, "$0.99"},
		{"no_cents", 100.00, "$100.00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, FormatOverviewCurrency(tt.amount))
		})
	}
}

// ---------------------------------------------------------------------------
// FormatOverviewDelta
// ---------------------------------------------------------------------------

func TestFormatOverviewDelta(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		amount float64
		want   string
	}{
		{"zero", 0, "$0.00"},
		{"positive", 123.45, "+$123.45"},
		{"negative", -50.00, "-$50.00"},
		{"large_positive", 10000.00, "+$10,000.00"},
		{"large_negative", -5678.90, "-$5,678.90"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, FormatOverviewDelta(tt.amount))
		})
	}
}

// ---------------------------------------------------------------------------
// RenderOverviewAsTable
// ---------------------------------------------------------------------------

func TestRenderOverviewAsTable_EmptyRows(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	stackCtx := StackContext{
		StackName:      "test-stack",
		TimeWindow:     DateRange{Start: now.Add(-24 * time.Hour), End: now},
		TotalResources: 0,
	}

	err := RenderOverviewAsTable(&buf, ComputeOverviewResult(nil, testDayOfMonth), stackCtx)
	require.NoError(t, err)

	output := buf.String()
	assert.Contains(t, output, "RESOURCE")
	assert.Contains(t, output, "SUMMARY")
	assert.Contains(t, output, "0 resources")
}

func TestRenderOverviewAsTable_SingleActiveResource(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	stackCtx := StackContext{
		StackName:      "prod",
		TimeWindow:     DateRange{Start: now.Add(-24 * time.Hour), End: now},
		TotalResources: 1,
	}

	rows := []OverviewRow{
		{
			URN:    "urn:pulumi:prod::myapp::aws:ec2/instance:Instance::web-server",
			Type:   "aws:ec2/instance:Instance",
			Status: StatusActive,
			ActualCost: &ActualCostData{
				MTDCost:  45.67,
				Currency: "USD",
				Period:   stackCtx.TimeWindow,
			},
			ProjectedCost: &ProjectedCostData{
				MonthlyCost: 150.00,
				Currency:    "USD",
			},
		},
	}

	err := RenderOverviewAsTable(&buf, ComputeOverviewResult(rows, testDayOfMonth), stackCtx)
	require.NoError(t, err)

	output := buf.String()
	// Check header
	assert.Contains(t, output, "RESOURCE")
	assert.Contains(t, output, "TYPE")
	assert.Contains(t, output, "STATUS")
	assert.Contains(t, output, "ACTUAL(MTD)")
	assert.Contains(t, output, "PROJECTED")
	assert.Contains(t, output, "DELTA")
	assert.Contains(t, output, "DRIFT%")
	assert.Contains(t, output, "RECS")

	// Check status icon for active
	assert.Contains(t, output, "\u2713 active")

	// Check currency formatting
	assert.Contains(t, output, "$45.67")
	assert.Contains(t, output, "$150.00")
}

func TestRenderOverviewAsTable_AllStatuses(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	stackCtx := StackContext{
		StackName:      "dev",
		TimeWindow:     DateRange{Start: now.Add(-24 * time.Hour), End: now},
		HasChanges:     true,
		TotalResources: 5,
		PendingChanges: 4,
	}

	rows := []OverviewRow{
		{URN: "urn:active", Type: "aws:ec2:Instance", Status: StatusActive},
		{URN: "urn:creating", Type: "aws:s3:Bucket", Status: StatusCreating},
		{URN: "urn:updating", Type: "aws:rds:Instance", Status: StatusUpdating},
		{URN: "urn:deleting", Type: "aws:lambda:Function", Status: StatusDeleting},
		{URN: "urn:replacing", Type: "aws:ec2:SecurityGroup", Status: StatusReplacing},
	}

	err := RenderOverviewAsTable(&buf, ComputeOverviewResult(rows, testDayOfMonth), stackCtx)
	require.NoError(t, err)

	output := buf.String()
	assert.Contains(t, output, "\u2713 active")
	assert.Contains(t, output, "+ creating")
	assert.Contains(t, output, "~ updating")
	assert.Contains(t, output, "- deleting")
	assert.Contains(t, output, "\u21bb replacing")
	assert.Contains(t, output, "4 pending changes")
}

func TestRenderOverviewAsTable_ErrorRow(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	stackCtx := StackContext{
		StackName:      "test",
		TimeWindow:     DateRange{Start: now.Add(-24 * time.Hour), End: now},
		TotalResources: 1,
	}

	rows := []OverviewRow{
		{
			URN:    "urn:error-resource",
			Type:   "aws:ec2:Instance",
			Status: StatusActive,
			Error: &OverviewRowError{
				URN:       "urn:error-resource",
				ErrorType: ErrorTypeNetwork,
				Message:   "connection refused",
			},
		},
	}

	err := RenderOverviewAsTable(&buf, ComputeOverviewResult(rows, testDayOfMonth), stackCtx)
	require.NoError(t, err)

	output := buf.String()
	assert.Contains(t, output, "ERR")
}

func TestRenderOverviewAsTable_DriftWarning(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	stackCtx := StackContext{
		StackName:      "prod",
		TimeWindow:     DateRange{Start: now.Add(-24 * time.Hour), End: now},
		TotalResources: 1,
	}

	rows := []OverviewRow{
		{
			URN:    "urn:drift-resource",
			Type:   "aws:ec2:Instance",
			Status: StatusActive,
			ActualCost: &ActualCostData{
				MTDCost:  200.00,
				Currency: "USD",
				Period:   stackCtx.TimeWindow,
			},
			ProjectedCost: &ProjectedCostData{
				MonthlyCost: 100.00,
				Currency:    "USD",
			},
			CostDrift: &CostDriftData{
				ExtrapolatedMonthly: 200.00,
				Projected:           100.00,
				Delta:               100.00,
				PercentDrift:        100.0,
				IsWarning:           true,
			},
		},
	}

	err := RenderOverviewAsTable(&buf, ComputeOverviewResult(rows, testDayOfMonth), stackCtx)
	require.NoError(t, err)

	output := buf.String()
	assert.Contains(t, output, "+100%")
	assert.Contains(t, output, "\u26a0") // warning icon
}

func TestRenderOverviewAsTable_Recommendations(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	stackCtx := StackContext{
		StackName:      "prod",
		TimeWindow:     DateRange{Start: now.Add(-24 * time.Hour), End: now},
		TotalResources: 1,
	}

	rows := []OverviewRow{
		{
			URN:    "urn:rec-resource",
			Type:   "aws:ec2:Instance",
			Status: StatusActive,
			ProjectedCost: &ProjectedCostData{
				MonthlyCost: 200.00,
				Currency:    "USD",
			},
			Recommendations: []Recommendation{
				{Type: "Right-sizing", EstimatedSavings: 50.00, Currency: "USD"},
				{Type: "Terminate", EstimatedSavings: 25.00, Currency: "USD"},
			},
		},
	}

	err := RenderOverviewAsTable(&buf, ComputeOverviewResult(rows, testDayOfMonth), stackCtx)
	require.NoError(t, err)

	output := buf.String()
	assert.Contains(t, output, "2") // recommendation count
	assert.Contains(t, output, "Potential Savings")
	assert.Contains(t, output, "$75.00")
}

func TestRenderOverviewAsTable_SummaryTotals(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	stackCtx := StackContext{
		StackName:      "prod",
		TimeWindow:     DateRange{Start: now.Add(-24 * time.Hour), End: now},
		TotalResources: 2,
	}

	rows := []OverviewRow{
		{
			URN:    "urn:r1",
			Type:   "aws:ec2:Instance",
			Status: StatusActive,
			ActualCost: &ActualCostData{
				MTDCost:  100.00,
				Currency: "USD",
				Period:   stackCtx.TimeWindow,
			},
			ProjectedCost: &ProjectedCostData{
				MonthlyCost: 300.00,
				Currency:    "USD",
			},
		},
		{
			URN:    "urn:r2",
			Type:   "aws:rds:Instance",
			Status: StatusActive,
			ActualCost: &ActualCostData{
				MTDCost:  200.00,
				Currency: "USD",
				Period:   stackCtx.TimeWindow,
			},
			ProjectedCost: &ProjectedCostData{
				MonthlyCost: 500.00,
				Currency:    "USD",
			},
		},
	}

	err := RenderOverviewAsTable(&buf, ComputeOverviewResult(rows, testDayOfMonth), stackCtx)
	require.NoError(t, err)

	output := buf.String()
	assert.Contains(t, output, "SUMMARY")
	assert.Contains(t, output, "$300.00") // total actual
	assert.Contains(t, output, "$800.00") // total projected
	assert.Contains(t, output, "2 resources")
}

func TestRenderOverviewAsTable_LongURNTruncation(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	stackCtx := StackContext{
		StackName:      "test",
		TimeWindow:     DateRange{Start: now.Add(-24 * time.Hour), End: now},
		TotalResources: 1,
	}

	longURN := "urn:pulumi:prod::myapp::aws:ec2/instance:Instance::this-is-a-very-long-resource-name-that-exceeds-column-width"
	rows := []OverviewRow{
		{URN: longURN, Type: "aws:ec2:Instance", Status: StatusActive},
	}

	err := RenderOverviewAsTable(&buf, ComputeOverviewResult(rows, testDayOfMonth), stackCtx)
	require.NoError(t, err)

	output := buf.String()
	// The URN should be truncated with "..."
	assert.Contains(t, output, "...")
	// Full URN should NOT appear
	assert.NotContains(t, output, longURN)
}

// ---------------------------------------------------------------------------
// TruncateOverviewResource
// ---------------------------------------------------------------------------

func TestTruncateOverviewResource(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		input  string
		maxLen int
		want   string
	}{
		{"short", "abc", 10, "abc"},
		{"exact", "abcde", 5, "abcde"},
		{"truncate", "abcdefghij", 7, "abcd..."},
		{"very_small_max", "abcdef", 3, "abc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, TruncateOverviewResource(tt.input, tt.maxLen))
		})
	}
}

// ---------------------------------------------------------------------------
// formatWithCommas
// ---------------------------------------------------------------------------

func TestFormatWithCommas(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		amount float64
		want   string
	}{
		{"zero", 0, "0.00"},
		{"small", 1.23, "1.23"},
		{"hundreds", 999.99, "999.99"},
		{"thousands", 1234.56, "1,234.56"},
		{"millions", 1234567.89, "1,234,567.89"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, formatWithCommas(tt.amount))
		})
	}
}

// ---------------------------------------------------------------------------
// ComputeOverviewRowResult — RecsDisplay
// ---------------------------------------------------------------------------

func TestComputeOverviewRowResult_RecsDisplay(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		row  OverviewRow
		want string
	}{
		{
			name: "no_recs",
			row:  OverviewRow{},
			want: "-",
		},
		{
			name: "all_active",
			row: OverviewRow{
				Recommendations: []Recommendation{
					{Type: "Right-sizing", Status: RecommendationStatusActive},
					// A zero-value Status is treated as active by CountRecsActiveAndDismissed:
					// the else branch increments active for any status that is not
					// RecommendationStatusDismissed or RecommendationStatusSnoozed.
					{Type: "Terminate"},
				},
			},
			want: "2",
		},
		{
			name: "one_dismissed",
			row: OverviewRow{
				Recommendations: []Recommendation{
					{Type: "Right-sizing", Status: RecommendationStatusActive},
					{Type: "Terminate", Status: RecommendationStatusActive},
					{Type: "Delete Unused", Status: RecommendationStatusDismissed},
				},
			},
			want: "3(-1)",
		},
		{
			name: "one_snoozed",
			row: OverviewRow{
				Recommendations: []Recommendation{
					{Type: "Right-sizing", Status: RecommendationStatusActive},
					{Type: "Delete Unused", Status: RecommendationStatusSnoozed},
				},
			},
			want: "2(-1)",
		},
		{
			name: "all_dismissed",
			row: OverviewRow{
				Recommendations: []Recommendation{
					{Type: "Right-sizing", Status: RecommendationStatusDismissed},
					{Type: "Terminate", Status: RecommendationStatusSnoozed},
				},
			},
			want: "2(-2)",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := ComputeOverviewRowResult(tt.row)
			assert.Equal(t, tt.want, result.RecsDisplay)
		})
	}
}

// ---------------------------------------------------------------------------
// ComputeOverviewResult — savings excludes dismissed recs
// ---------------------------------------------------------------------------

func TestComputeOverviewResult_SavingsExcludesDismissed(t *testing.T) {
	t.Parallel()

	now := time.Now()
	period := DateRange{Start: now.Add(-24 * time.Hour), End: now}

	rows := []OverviewRow{
		{
			URN:    "urn:r1",
			Type:   "aws:ec2:Instance",
			Status: StatusActive,
			ActualCost: &ActualCostData{
				MTDCost:  100.00,
				Currency: "USD",
				Period:   period,
			},
			Recommendations: []Recommendation{
				{Type: "Right-sizing", EstimatedSavings: 30.0, Status: RecommendationStatusActive},
				{Type: "Terminate", EstimatedSavings: 50.0, Status: RecommendationStatusDismissed},
				{Type: "Delete", EstimatedSavings: 10.0, Status: RecommendationStatusSnoozed},
			},
		},
	}

	result := ComputeOverviewResult(rows, testDayOfMonth)
	// Only active rec savings (30.0) should be included; dismissed (50) and snoozed (10) excluded.
	assert.InDelta(t, 30.0, result.Summary.TotalSavings, 1e-9)
}

func TestComputeOverviewResult_MixedCurrencies(t *testing.T) {
	t.Parallel()

	rows := []OverviewRow{
		{
			URN: "urn:r1", Type: "aws:ec2:Instance", Status: StatusActive,
			ActualCost: &ActualCostData{MTDCost: 10, Currency: "USD"},
		},
		{
			URN: "urn:r2", Type: "azure:compute:VirtualMachine", Status: StatusActive,
			ProjectedCost: &ProjectedCostData{MonthlyCost: 20, Currency: "EUR"},
		},
	}
	result := ComputeOverviewResult(rows, testDayOfMonth)
	require.True(t, result.Summary.MixedCurrencies)
	assert.Len(t, result.Rows, 2)

	var tableBuf bytes.Buffer
	err := RenderOverviewAsTable(&tableBuf, result, StackContext{StackName: "s"})
	require.ErrorIs(t, err, ErrMixedCurrencies)

	var jsonBuf bytes.Buffer
	err = RenderOverviewAsJSON(context.Background(), &jsonBuf, result, StackContext{}, nil)
	require.ErrorIs(t, err, ErrMixedCurrencies)
	assert.Empty(t, jsonBuf.String())

	var ndjsonBuf bytes.Buffer
	require.NoError(t, RenderOverviewAsNDJSON(&ndjsonBuf, result))
	assert.Len(t, strings.Split(strings.TrimSpace(ndjsonBuf.String()), "\n"), 2)
}

func TestComputeOverviewResult_SingleCurrency(t *testing.T) {
	t.Parallel()

	rows := []OverviewRow{
		{URN: "urn:r1", Status: StatusActive, ActualCost: &ActualCostData{MTDCost: 10, Currency: "EUR"}},
		{URN: "urn:r2", Status: StatusActive, ProjectedCost: &ProjectedCostData{MonthlyCost: 20}},
		{URN: "urn:r3", Status: StatusActive, Error: &OverviewRowError{URN: "urn:r3", Message: "boom"}},
	}
	result := ComputeOverviewResult(rows, testDayOfMonth)
	assert.False(t, result.Summary.MixedCurrencies)
	assert.Equal(t, "EUR", result.Summary.Currency)
	assert.InDelta(t, 10.0, result.Summary.TotalActual, 1e-9)
	assert.InDelta(t, 20.0, result.Summary.TotalProjected, 1e-9)
	assert.Len(t, result.Summary.Errors, 1)
}

func TestComputeOverviewRowResult_DeltaDisplayUsesPreComputedDelta(t *testing.T) {
	t.Parallel()

	// Pre-compute delta via PopulateComputedDeltas, then verify DeltaDisplay reads it.
	now := time.Now()
	period := DateRange{Start: now.Add(-24 * time.Hour), End: now}

	row := OverviewRow{
		URN:    "urn:replacing-resource",
		Type:   "aws:ec2:Instance",
		Status: StatusReplacing,
		ActualCost: &ActualCostData{
			MTDCost:  15.00,
			Currency: "USD",
			Period:   period,
		},
		ProjectedCost: &ProjectedCostData{
			MonthlyCost: 50.00,
			Currency:    "USD",
		},
		PropertyDiffs: []PropertyDiff{{Key: "instanceType", OldValue: "t3.small", NewValue: "t3.large"}},
	}

	const fixedDay = 15
	rows := []OverviewRow{row}
	PopulateComputedDeltas(rows, fixedDay)

	result := ComputeOverviewRowResult(rows[0])

	expectedDelta, ok := CalculateRowDelta(row, fixedDay)
	require.True(t, ok)
	expected := FormatOverviewDelta(expectedDelta)
	assert.Equal(t, expected, result.DeltaDisplay)
}

func TestComputeOverviewRowResult_DeltaDisplayActiveWithNoDrift(t *testing.T) {
	t.Parallel()

	// Active without drift → ComputedDelta is nil → dash.
	row := OverviewRow{
		URN:    "urn:active-no-drift",
		Type:   "aws:ec2:Instance",
		Status: StatusActive,
		ActualCost: &ActualCostData{
			MTDCost:  100.00,
			Currency: "USD",
		},
		ProjectedCost: &ProjectedCostData{
			MonthlyCost: 300.00,
			Currency:    "USD",
		},
	}

	result := ComputeOverviewRowResult(row)
	assert.Equal(t, "-", result.DeltaDisplay, "active resource without CostDrift should show dash")
}

func TestComputeOverviewRowResult_DeltaDisplayCreatingResource(t *testing.T) {
	t.Parallel()

	// Pre-populate ComputedDelta before computing the row result.
	row := OverviewRow{
		URN:    "urn:creating-resource",
		Type:   "aws:s3:Bucket",
		Status: StatusCreating,
		ProjectedCost: &ProjectedCostData{
			MonthlyCost: 25.00,
			Currency:    "USD",
		},
	}

	rows := []OverviewRow{row}
	PopulateComputedDeltas(rows, 15)

	result := ComputeOverviewRowResult(rows[0])
	assert.Equal(t, "+$25.00", result.DeltaDisplay)
}

func TestComputeOverviewRowResult_DriftDisplay(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		row  OverviewRow
		want string
	}{
		{
			name: "no_drift",
			row:  OverviewRow{},
			want: "-",
		},
		{
			name: "positive_drift_warning",
			row: OverviewRow{
				CostDrift: &CostDriftData{
					PercentDrift: 15.0,
					IsWarning:    true,
				},
			},
			want: "+15% \u26a0",
		},
		{
			name: "negative_drift_warning",
			row: OverviewRow{
				CostDrift: &CostDriftData{
					PercentDrift: -20.0,
					IsWarning:    true,
				},
			},
			want: "-20% \u26a0",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := ComputeOverviewRowResult(tt.row)
			assert.Equal(t, tt.want, result.DriftDisplay)
		})
	}
}

// ---------------------------------------------------------------------------
// RenderOverviewAsJSON
// ---------------------------------------------------------------------------

func TestRenderOverviewAsJSON_EmptyRows(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	stackCtx := StackContext{
		StackName:      "test-stack",
		TimeWindow:     DateRange{Start: now.Add(-24 * time.Hour), End: now},
		TotalResources: 0,
	}

	err := RenderOverviewAsJSON(context.Background(), &buf, ComputeOverviewResult(nil, testDayOfMonth), stackCtx, nil)
	require.NoError(t, err)

	var output OverviewJSONOutput
	err = json.Unmarshal(buf.Bytes(), &output)
	require.NoError(t, err)

	assert.Equal(t, "test-stack", output.Metadata.StackName)
	assert.Equal(t, 0, output.Metadata.TotalResources)
	assert.Empty(t, output.Resources)
	assert.Empty(t, output.Errors)
	assert.InDelta(t, 0.0, output.Summary.TotalActualMTD, 1e-9)
	assert.InDelta(t, 0.0, output.Summary.ProjectedMonthly, 1e-9)
	assert.Equal(t, "USD", output.Summary.Currency)
}

func TestRenderOverviewAsJSON_SingleResource(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	stackCtx := StackContext{
		StackName:      "prod",
		Region:         "us-east-1",
		TimeWindow:     DateRange{Start: now.Add(-24 * time.Hour), End: now},
		TotalResources: 1,
	}

	rows := []OverviewRow{
		{
			URN:        "urn:pulumi:prod::myapp::aws:ec2/instance:Instance::web-server",
			Type:       "aws:ec2/instance:Instance",
			ResourceID: "i-12345",
			Status:     StatusActive,
			ActualCost: &ActualCostData{
				MTDCost:  45.67,
				Currency: "USD",
				Period:   stackCtx.TimeWindow,
			},
			ProjectedCost: &ProjectedCostData{
				MonthlyCost: 150.00,
				Currency:    "USD",
			},
		},
	}

	err := RenderOverviewAsJSON(context.Background(), &buf, ComputeOverviewResult(rows, testDayOfMonth), stackCtx, nil)
	require.NoError(t, err)

	var output OverviewJSONOutput
	err = json.Unmarshal(buf.Bytes(), &output)
	require.NoError(t, err)

	// Verify metadata
	assert.Equal(t, "prod", output.Metadata.StackName)
	assert.Equal(t, "us-east-1", output.Metadata.Region)
	assert.Equal(t, 1, output.Metadata.TotalResources)
	assert.False(t, output.Metadata.HasChanges)

	// Verify resources
	assert.Len(t, output.Resources, 1)
	res := output.Resources[0]
	assert.Equal(t, "urn:pulumi:prod::myapp::aws:ec2/instance:Instance::web-server", res.URN)
	assert.Equal(t, "active", res.Status.String())
	assert.NotNil(t, res.ActualCost)
	assert.InDelta(t, 45.67, res.ActualCost.MTDCost, 1e-9)
	assert.NotNil(t, res.ProjectedCost)
	assert.InDelta(t, 150.00, res.ProjectedCost.MonthlyCost, 1e-9)

	// Verify summary — all-active rows produce zero delta because
	// CalculateProjectedDelta only counts pending-change statuses.
	assert.InDelta(t, 45.67, output.Summary.TotalActualMTD, 1e-9)
	assert.InDelta(t, 150.00, output.Summary.ProjectedMonthly, 1e-9)
	assert.InDelta(t, 0.0, output.Summary.ProjectedDelta, 1e-9)
	assert.Equal(t, "USD", output.Summary.Currency)
}

func TestRenderOverviewAsJSON_MetadataFields(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	stackCtx := StackContext{
		StackName:      "dev-stack",
		Region:         "eu-west-1",
		TimeWindow:     DateRange{Start: now.Add(-24 * time.Hour), End: now},
		HasChanges:     true,
		TotalResources: 5,
		PendingChanges: 2,
	}

	err := RenderOverviewAsJSON(context.Background(), &buf, ComputeOverviewResult(nil, testDayOfMonth), stackCtx, nil)
	require.NoError(t, err)

	var output OverviewJSONOutput
	err = json.Unmarshal(buf.Bytes(), &output)
	require.NoError(t, err)

	assert.Equal(t, "dev-stack", output.Metadata.StackName)
	assert.Equal(t, "eu-west-1", output.Metadata.Region)
	assert.True(t, output.Metadata.HasChanges)
	assert.Equal(t, 5, output.Metadata.TotalResources)
	assert.Equal(t, 2, output.Metadata.PendingChanges)
	assert.False(t, output.Metadata.GeneratedAt.IsZero())
}

func TestRenderOverviewAsJSON_SummaryTotals(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	stackCtx := StackContext{
		StackName:      "prod",
		TimeWindow:     DateRange{Start: now.Add(-24 * time.Hour), End: now},
		TotalResources: 2,
	}

	rows := []OverviewRow{
		{
			URN:    "urn:r1",
			Type:   "aws:ec2:Instance",
			Status: StatusActive,
			ActualCost: &ActualCostData{
				MTDCost:  100.00,
				Currency: "USD",
				Period:   stackCtx.TimeWindow,
			},
			ProjectedCost: &ProjectedCostData{
				MonthlyCost: 300.00,
				Currency:    "USD",
			},
		},
		{
			URN:    "urn:r2",
			Type:   "aws:rds:Instance",
			Status: StatusActive,
			ActualCost: &ActualCostData{
				MTDCost:  200.00,
				Currency: "USD",
				Period:   stackCtx.TimeWindow,
			},
			ProjectedCost: &ProjectedCostData{
				MonthlyCost: 500.00,
				Currency:    "USD",
			},
		},
	}

	err := RenderOverviewAsJSON(context.Background(), &buf, ComputeOverviewResult(rows, testDayOfMonth), stackCtx, nil)
	require.NoError(t, err)

	var output OverviewJSONOutput
	err = json.Unmarshal(buf.Bytes(), &output)
	require.NoError(t, err)

	assert.InDelta(t, 300.00, output.Summary.TotalActualMTD, 1e-9)
	assert.InDelta(t, 800.00, output.Summary.ProjectedMonthly, 1e-9)
	// All-active rows: CalculateProjectedDelta returns 0 (no pending changes).
	assert.InDelta(t, 0.0, output.Summary.ProjectedDelta, 1e-9)
}

func TestRenderOverviewAsJSON_PerRowDeltaAndSummary(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	stackCtx := StackContext{
		StackName:      "prod",
		TimeWindow:     DateRange{Start: now.Add(-24 * time.Hour), End: now},
		HasChanges:     true,
		TotalResources: 4,
		PendingChanges: 3,
	}

	rows := []OverviewRow{
		{
			URN:    "urn:active",
			Type:   "aws:ec2:Instance",
			Status: StatusActive,
			ActualCost: &ActualCostData{
				MTDCost:  100.00,
				Currency: "USD",
				Period:   stackCtx.TimeWindow,
			},
			ProjectedCost: &ProjectedCostData{
				MonthlyCost: 300.00,
				Currency:    "USD",
			},
		},
		{
			URN:    "urn:creating",
			Type:   "aws:s3:Bucket",
			Status: StatusCreating,
			ProjectedCost: &ProjectedCostData{
				MonthlyCost: 50.00,
				Currency:    "USD",
			},
		},
		{
			URN:    "urn:updating",
			Type:   "aws:rds:Instance",
			Status: StatusUpdating,
			ActualCost: &ActualCostData{
				MTDCost:  60.00,
				Currency: "USD",
				Period:   stackCtx.TimeWindow,
			},
			ProjectedCost: &ProjectedCostData{
				MonthlyCost: 200.00,
				Currency:    "USD",
			},
			PropertyDiffs: []PropertyDiff{{Key: "instanceClass", OldValue: "db.t3.small", NewValue: "db.t3.large"}},
		},
		{
			URN:    "urn:deleting",
			Type:   "aws:lambda:Function",
			Status: StatusDeleting,
			ActualCost: &ActualCostData{
				MTDCost:  30.00,
				Currency: "USD",
				Period:   stackCtx.TimeWindow,
			},
		},
	}

	// Compute deltas and display values once (matches production flow).
	dayOfMonth := time.Now().Day()
	overviewResult := ComputeOverviewResult(rows, dayOfMonth)

	err := RenderOverviewAsJSON(context.Background(), &buf, overviewResult, stackCtx, nil)
	require.NoError(t, err)

	var output OverviewJSONOutput
	err = json.Unmarshal(buf.Bytes(), &output)
	require.NoError(t, err)

	// Active resource: no pending change, no drift → no delta.
	assert.Nil(t, output.Resources[0].ComputedDelta,
		"active resource without drift should have nil delta")

	// Creating resource: delta = +projected.
	require.NotNil(t, output.Resources[1].ComputedDelta,
		"creating resource should have computed delta")
	assert.InDelta(t, 50.0, *output.Resources[1].ComputedDelta, 1e-9)

	// Updating resource with PropertyDiffs: delta = projected - extrapolated actual.
	require.NotNil(t, output.Resources[2].ComputedDelta,
		"updating resource with PropertyDiffs should have computed delta")
	expectedUpdating, ok := CalculateRowDelta(rows[2], dayOfMonth)
	require.True(t, ok)
	assert.InDelta(t, expectedUpdating, *output.Resources[2].ComputedDelta, 0.01)

	// Deleting resource: delta = -extrapolated actual.
	require.NotNil(t, output.Resources[3].ComputedDelta,
		"deleting resource should have computed delta")
	expectedDeleting, ok := CalculateRowDelta(rows[3], dayOfMonth)
	require.True(t, ok)
	assert.InDelta(t, expectedDeleting, *output.Resources[3].ComputedDelta, 0.01)

	// Summary delta = sum of per-row ComputedDelta values.
	var expectedTotal float64
	for _, res := range output.Resources {
		if res.ComputedDelta != nil {
			expectedTotal += *res.ComputedDelta
		}
	}
	assert.NotZero(t, expectedTotal)
	assert.InDelta(t, expectedTotal, output.Summary.ProjectedDelta, 0.01)
	for _, row := range rows {
		assert.Nil(t, row.ComputedDelta, "ComputeOverviewResult must not modify the caller's rows")
	}
}

func TestRenderOverviewAsJSON_CurrencyConsistency(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	stackCtx := StackContext{
		StackName:      "prod",
		TimeWindow:     DateRange{Start: now.Add(-24 * time.Hour), End: now},
		TotalResources: 1,
	}

	rows := []OverviewRow{
		{
			URN:    "urn:r1",
			Type:   "aws:ec2:Instance",
			Status: StatusActive,
			ActualCost: &ActualCostData{
				MTDCost:  100.00,
				Currency: "EUR",
				Period:   stackCtx.TimeWindow,
			},
		},
	}

	err := RenderOverviewAsJSON(context.Background(), &buf, ComputeOverviewResult(rows, testDayOfMonth), stackCtx, nil)
	require.NoError(t, err)

	var output OverviewJSONOutput
	err = json.Unmarshal(buf.Bytes(), &output)
	require.NoError(t, err)

	assert.Equal(t, "EUR", output.Summary.Currency)
}

func TestRenderOverviewAsJSON_ErrorsArray(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	stackCtx := StackContext{
		StackName:      "test",
		TimeWindow:     DateRange{Start: now.Add(-24 * time.Hour), End: now},
		TotalResources: 2,
	}

	rows := []OverviewRow{
		{
			URN:    "urn:r1",
			Type:   "aws:ec2:Instance",
			Status: StatusActive,
			Error: &OverviewRowError{
				URN:       "urn:r1",
				ErrorType: ErrorTypeNetwork,
				Message:   "connection refused",
				Retryable: true,
			},
		},
		{
			URN:    "urn:r2",
			Type:   "aws:rds:Instance",
			Status: StatusActive,
			Error: &OverviewRowError{
				URN:       "urn:r2",
				ErrorType: ErrorTypeAuth,
				Message:   "authentication failed",
				Retryable: false,
			},
		},
	}

	err := RenderOverviewAsJSON(context.Background(), &buf, ComputeOverviewResult(rows, testDayOfMonth), stackCtx, nil)
	require.NoError(t, err)

	var output OverviewJSONOutput
	err = json.Unmarshal(buf.Bytes(), &output)
	require.NoError(t, err)

	assert.Len(t, output.Errors, 2)
	assert.Equal(t, "urn:r1", output.Errors[0].URN)
	assert.Equal(t, "network", output.Errors[0].ErrorType.String())
	assert.True(t, output.Errors[0].Retryable)
	assert.Equal(t, "urn:r2", output.Errors[1].URN)
	assert.Equal(t, "auth", output.Errors[1].ErrorType.String())
	assert.False(t, output.Errors[1].Retryable)
}

func TestRenderOverviewAsJSON_Recommendations(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	stackCtx := StackContext{
		StackName:      "prod",
		TimeWindow:     DateRange{Start: now.Add(-24 * time.Hour), End: now},
		TotalResources: 1,
	}

	rows := []OverviewRow{
		{
			URN:    "urn:rec-resource",
			Type:   "aws:ec2:Instance",
			Status: StatusActive,
			ProjectedCost: &ProjectedCostData{
				MonthlyCost: 200.00,
				Currency:    "USD",
			},
			Recommendations: []Recommendation{
				{Type: "Right-sizing", EstimatedSavings: 50.00, Currency: "USD"},
				{Type: "Terminate", EstimatedSavings: 25.00, Currency: "USD"},
			},
		},
	}

	err := RenderOverviewAsJSON(context.Background(), &buf, ComputeOverviewResult(rows, testDayOfMonth), stackCtx, nil)
	require.NoError(t, err)

	var output OverviewJSONOutput
	err = json.Unmarshal(buf.Bytes(), &output)
	require.NoError(t, err)

	assert.InDelta(t, 75.00, output.Summary.PotentialSavings, 1e-9)
	assert.Len(t, output.Resources[0].Recommendations, 2)
}

// ---------------------------------------------------------------------------
// RenderOverviewAsNDJSON
// ---------------------------------------------------------------------------

func TestRenderOverviewAsNDJSON_EmptyRows(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	err := RenderOverviewAsNDJSON(&buf, ComputeOverviewResult(nil, testDayOfMonth))
	require.NoError(t, err)
	assert.Empty(t, buf.String())
}

func TestRenderOverviewAsNDJSON_SingleRow(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	period := DateRange{Start: now.Add(-24 * time.Hour), End: now}

	rows := []OverviewRow{
		{
			URN:        "urn:pulumi:dev::myapp::aws:ec2/instance:Instance::web-1",
			Type:       "aws:ec2/instance:Instance",
			ResourceID: "i-12345",
			Status:     StatusActive,
			ActualCost: &ActualCostData{
				MTDCost:  42.50,
				Currency: "USD",
				Period:   period,
			},
			ProjectedCost: &ProjectedCostData{
				MonthlyCost: 100.00,
				Currency:    "USD",
			},
		},
	}

	err := RenderOverviewAsNDJSON(&buf, ComputeOverviewResult(rows, testDayOfMonth))
	require.NoError(t, err)

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	assert.Len(t, lines, 1)

	var row OverviewRow
	err = json.Unmarshal([]byte(lines[0]), &row)
	require.NoError(t, err)

	assert.Equal(t, "urn:pulumi:dev::myapp::aws:ec2/instance:Instance::web-1", row.URN)
	assert.Equal(t, "active", row.Status.String())
	assert.NotNil(t, row.ActualCost)
	assert.InDelta(t, 42.50, row.ActualCost.MTDCost, 1e-9)
}

func TestRenderOverviewAsNDJSON_MultipleRows(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	period := DateRange{Start: now.Add(-24 * time.Hour), End: now}

	rows := []OverviewRow{
		{
			URN:    "urn:r1",
			Type:   "aws:ec2:Instance",
			Status: StatusActive,
			ActualCost: &ActualCostData{
				MTDCost:  10.00,
				Currency: "USD",
				Period:   period,
			},
		},
		{
			URN:    "urn:r2",
			Type:   "aws:s3:Bucket",
			Status: StatusCreating,
			ProjectedCost: &ProjectedCostData{
				MonthlyCost: 5.00,
				Currency:    "USD",
			},
		},
		{
			URN:    "urn:r3",
			Type:   "aws:rds:Instance",
			Status: StatusUpdating,
		},
	}

	err := RenderOverviewAsNDJSON(&buf, ComputeOverviewResult(rows, testDayOfMonth))
	require.NoError(t, err)

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	assert.Len(t, lines, 3)

	// Verify each line is valid JSON
	for i, line := range lines {
		var row OverviewRow
		err = json.Unmarshal([]byte(line), &row)
		require.NoError(t, err, "line %d should be valid JSON", i)
	}

	// Verify first row
	var row1 OverviewRow
	err = json.Unmarshal([]byte(lines[0]), &row1)
	require.NoError(t, err)
	assert.Equal(t, "urn:r1", row1.URN)
	assert.Equal(t, "active", row1.Status.String())

	// Verify second row
	var row2 OverviewRow
	err = json.Unmarshal([]byte(lines[1]), &row2)
	require.NoError(t, err)
	assert.Equal(t, "urn:r2", row2.URN)
	assert.Equal(t, "creating", row2.Status.String())

	// Verify third row
	var row3 OverviewRow
	err = json.Unmarshal([]byte(lines[2]), &row3)
	require.NoError(t, err)
	assert.Equal(t, "urn:r3", row3.URN)
	assert.Equal(t, "updating", row3.Status.String())
}

func TestRenderOverviewAsNDJSON_AllStatuses(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	rows := []OverviewRow{
		{URN: "urn:active", Type: "aws:ec2:Instance", Status: StatusActive},
		{URN: "urn:creating", Type: "aws:s3:Bucket", Status: StatusCreating},
		{URN: "urn:updating", Type: "aws:rds:Instance", Status: StatusUpdating},
		{URN: "urn:deleting", Type: "aws:lambda:Function", Status: StatusDeleting},
		{URN: "urn:replacing", Type: "aws:ec2:SecurityGroup", Status: StatusReplacing},
	}

	err := RenderOverviewAsNDJSON(&buf, ComputeOverviewResult(rows, testDayOfMonth))
	require.NoError(t, err)

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	assert.Len(t, lines, 5)

	expectedStatuses := []string{"active", "creating", "updating", "deleting", "replacing"}
	for i, line := range lines {
		var row OverviewRow
		err = json.Unmarshal([]byte(line), &row)
		require.NoError(t, err)
		assert.Equal(t, expectedStatuses[i], row.Status.String())
	}
}

// ---------------------------------------------------------------------------
// ResourceStatus JSON Marshaling
// ---------------------------------------------------------------------------

func TestResourceStatus_MarshalJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status ResourceStatus
		want   string
	}{
		{"active", StatusActive, `"active"`},
		{"creating", StatusCreating, `"creating"`},
		{"updating", StatusUpdating, `"updating"`},
		{"deleting", StatusDeleting, `"deleting"`},
		{"replacing", StatusReplacing, `"replacing"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			data, err := json.Marshal(tt.status)
			require.NoError(t, err)
			assert.Equal(t, tt.want, string(data))
		})
	}
}

func TestResourceStatus_UnmarshalJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    ResourceStatus
		wantErr bool
	}{
		{"active", `"active"`, StatusActive, false},
		{"creating", `"creating"`, StatusCreating, false},
		{"updating", `"updating"`, StatusUpdating, false},
		{"deleting", `"deleting"`, StatusDeleting, false},
		{"replacing", `"replacing"`, StatusReplacing, false},
		{"invalid", `"invalid"`, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var status ResourceStatus
			err := json.Unmarshal([]byte(tt.input), &status)
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tt.want, status)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// ErrorType JSON Marshaling
// ---------------------------------------------------------------------------

func TestErrorType_MarshalJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		errorType ErrorType
		want      string
	}{
		{"auth", ErrorTypeAuth, `"auth"`},
		{"network", ErrorTypeNetwork, `"network"`},
		{"rate_limit", ErrorTypeRateLimit, `"rate_limit"`},
		{"unknown", ErrorTypeUnknown, `"unknown"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			data, err := json.Marshal(tt.errorType)
			require.NoError(t, err)
			assert.Equal(t, tt.want, string(data))
		})
	}
}

func TestErrorType_UnmarshalJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    ErrorType
		wantErr bool
	}{
		{"auth", `"auth"`, ErrorTypeAuth, false},
		{"network", `"network"`, ErrorTypeNetwork, false},
		{"rate_limit", `"rate_limit"`, ErrorTypeRateLimit, false},
		{"unknown", `"unknown"`, ErrorTypeUnknown, false},
		{"bad", `"bad"`, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var et ErrorType
			err := json.Unmarshal([]byte(tt.input), &et)
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tt.want, et)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// RenderOverviewAsJSON — budget data (US4)
// ---------------------------------------------------------------------------

func TestRenderOverviewAsJSON_WithBudgets(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	stackCtx := StackContext{
		StackName:      "prod",
		TimeWindow:     DateRange{Start: now.Add(-24 * time.Hour), End: now},
		TotalResources: 1,
	}

	rows := []OverviewRow{
		{
			URN:    "urn:r1",
			Type:   "aws:ec2:Instance",
			Status: StatusActive,
			ProjectedCost: &ProjectedCostData{
				MonthlyCost: 150.00,
				Currency:    "USD",
			},
		},
	}

	budgetResult := &BudgetResult{
		Budgets: []*pbc.Budget{
			{
				Id:     "monthly-infra",
				Name:   "Monthly Infrastructure",
				Source: "aws-budgets",
				Amount: &pbc.BudgetAmount{Limit: 10000, Currency: "USD"},
				Status: &pbc.BudgetStatus{
					Health:               pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_WARNING,
					PercentageUsed:       85.2,
					PercentageForecasted: 102.5,
					CurrentSpend:         8520,
				},
			},
		},
	}

	err := RenderOverviewAsJSON(
		context.Background(), &buf, ComputeOverviewResult(rows, testDayOfMonth), stackCtx, budgetResult,
	)
	require.NoError(t, err)

	var output OverviewJSONOutput
	err = json.Unmarshal(buf.Bytes(), &output)
	require.NoError(t, err)

	// Verify budgets array is present with correct fields
	require.Len(t, output.Budgets, 1)
	b := output.Budgets[0]
	assert.Equal(t, "monthly-infra", b.BudgetID)
	assert.Equal(t, "Monthly Infrastructure", b.BudgetName)
	assert.Equal(t, "aws-budgets", b.Provider)
	assert.Equal(t, pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_WARNING, b.Health)
	assert.InDelta(t, 85.2, b.Utilization, 0.01)
	assert.InDelta(t, 102.5, b.Forecasted, 0.01)
	assert.Equal(t, "USD", b.Currency)
	assert.InDelta(t, 10000.0, b.Limit, 1e-9)
	assert.InDelta(t, 8520.0, b.CurrentSpend, 1e-9)

	// Verify health serializes as string in raw JSON
	rawJSON := buf.String()
	assert.Contains(t, rawJSON, `"health": "WARNING"`)
	assert.Contains(t, rawJSON, `"budgetID": "monthly-infra"`)
}

func TestRenderOverviewAsJSON_MultipleBudgets(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	stackCtx := StackContext{
		StackName:      "prod",
		TimeWindow:     DateRange{Start: now.Add(-24 * time.Hour), End: now},
		TotalResources: 0,
	}

	budgetResult := &BudgetResult{
		Budgets: []*pbc.Budget{
			{
				Id:     "budget-ok",
				Name:   "Dev Budget",
				Source: "aws-budgets",
				Amount: &pbc.BudgetAmount{Limit: 5000, Currency: "USD"},
				Status: &pbc.BudgetStatus{
					Health:         pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_OK,
					PercentageUsed: 45.0,
					CurrentSpend:   2250,
				},
			},
			{
				Id:     "budget-exceeded",
				Name:   "Prod Budget",
				Source: "kubecost",
				Amount: &pbc.BudgetAmount{Limit: 20000, Currency: "EUR"},
				Status: &pbc.BudgetStatus{
					Health:               pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_EXCEEDED,
					PercentageUsed:       110.0,
					PercentageForecasted: 120.0,
					CurrentSpend:         22000,
				},
			},
		},
	}

	err := RenderOverviewAsJSON(
		context.Background(), &buf, ComputeOverviewResult(nil, testDayOfMonth), stackCtx, budgetResult,
	)
	require.NoError(t, err)

	var output OverviewJSONOutput
	err = json.Unmarshal(buf.Bytes(), &output)
	require.NoError(t, err)

	require.Len(t, output.Budgets, 2)

	assert.Equal(t, "budget-ok", output.Budgets[0].BudgetID)
	assert.Equal(t, pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_OK, output.Budgets[0].Health)
	assert.Equal(t, "USD", output.Budgets[0].Currency)

	assert.Equal(t, "budget-exceeded", output.Budgets[1].BudgetID)
	assert.Equal(t, pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_EXCEEDED, output.Budgets[1].Health)
	assert.Equal(t, "EUR", output.Budgets[1].Currency)
	assert.InDelta(t, 110.0, output.Budgets[1].Utilization, 0.01)

	// Verify raw JSON health strings
	rawJSON := buf.String()
	assert.Contains(t, rawJSON, `"health": "OK"`)
	assert.Contains(t, rawJSON, `"health": "EXCEEDED"`)
}

func TestRenderOverviewAsJSON_NilBudgetResult(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	stackCtx := StackContext{
		StackName:      "test",
		TimeWindow:     DateRange{Start: now.Add(-24 * time.Hour), End: now},
		TotalResources: 0,
	}

	err := RenderOverviewAsJSON(context.Background(), &buf, ComputeOverviewResult(nil, testDayOfMonth), stackCtx, nil)
	require.NoError(t, err)

	var output OverviewJSONOutput
	err = json.Unmarshal(buf.Bytes(), &output)
	require.NoError(t, err)

	// Budgets should be nil/empty (omitted via omitempty)
	assert.Empty(t, output.Budgets)

	// Verify "budgets" key is NOT present in raw JSON (omitempty)
	assert.NotContains(t, buf.String(), `"budgets"`)
}

func TestRenderOverviewAsJSON_EmptyBudgetResult(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	now := time.Now()
	stackCtx := StackContext{
		StackName:      "test",
		TimeWindow:     DateRange{Start: now.Add(-24 * time.Hour), End: now},
		TotalResources: 0,
	}

	// BudgetResult with empty budgets slice
	budgetResult := &BudgetResult{
		Budgets: []*pbc.Budget{},
	}

	err := RenderOverviewAsJSON(
		context.Background(), &buf, ComputeOverviewResult(nil, testDayOfMonth), stackCtx, budgetResult,
	)
	require.NoError(t, err)

	var output OverviewJSONOutput
	err = json.Unmarshal(buf.Bytes(), &output)
	require.NoError(t, err)

	assert.Empty(t, output.Budgets)
	assert.NotContains(t, buf.String(), `"budgets"`)
}

func TestRenderOverviewAsNDJSON_ExcludesBudgetData(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	rows := []OverviewRow{
		{URN: "urn:r1", Type: "aws:ec2:Instance", Status: StatusActive},
		{URN: "urn:r2", Type: "aws:s3:Bucket", Status: StatusCreating},
	}

	err := RenderOverviewAsNDJSON(&buf, ComputeOverviewResult(rows, testDayOfMonth))
	require.NoError(t, err)

	// NDJSON should not contain any budget-related fields
	output := buf.String()
	assert.NotContains(t, output, "budget")
	assert.NotContains(t, output, "Budget")

	// Each line should be a valid OverviewRow
	lines := strings.Split(strings.TrimSpace(output), "\n")
	assert.Len(t, lines, 2)
	for _, line := range lines {
		var row OverviewRow
		require.NoError(t, json.Unmarshal([]byte(line), &row))
	}
}

// ---------------------------------------------------------------------------
// BudgetHealthResult JSON Marshaling
// ---------------------------------------------------------------------------

func TestBudgetHealthResult_MarshalJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		result     BudgetHealthResult
		wantHealth string
	}{
		{
			name: "OK health",
			result: BudgetHealthResult{
				BudgetID: "b1",
				Health:   pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_OK,
			},
			wantHealth: "OK",
		},
		{
			name: "WARNING health",
			result: BudgetHealthResult{
				BudgetID: "b2",
				Health:   pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_WARNING,
			},
			wantHealth: "WARNING",
		},
		{
			name: "CRITICAL health",
			result: BudgetHealthResult{
				BudgetID: "b3",
				Health:   pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_CRITICAL,
			},
			wantHealth: "CRITICAL",
		},
		{
			name: "EXCEEDED health",
			result: BudgetHealthResult{
				BudgetID: "b4",
				Health:   pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_EXCEEDED,
			},
			wantHealth: "EXCEEDED",
		},
		{
			name: "UNSPECIFIED health",
			result: BudgetHealthResult{
				BudgetID: "b5",
				Health:   pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_UNSPECIFIED,
			},
			wantHealth: "UNKNOWN",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			data, err := json.Marshal(tt.result)
			require.NoError(t, err)

			var raw map[string]interface{}
			require.NoError(t, json.Unmarshal(data, &raw))
			assert.Equal(t, tt.wantHealth, raw["health"])
			assert.Equal(t, tt.result.BudgetID, raw["budgetID"])
		})
	}
}

func TestBudgetHealthResult_RoundTrip(t *testing.T) {
	t.Parallel()

	original := BudgetHealthResult{
		BudgetID:     "prod-budget",
		BudgetName:   "Production Budget",
		Provider:     "aws-budgets",
		Health:       pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_WARNING,
		Utilization:  85.5,
		Forecasted:   95.0,
		Currency:     "USD",
		Limit:        10000,
		CurrentSpend: 8550,
	}

	data, err := json.Marshal(original)
	require.NoError(t, err)

	var roundTripped BudgetHealthResult
	require.NoError(t, json.Unmarshal(data, &roundTripped))

	assert.Equal(t, original.BudgetID, roundTripped.BudgetID)
	assert.Equal(t, original.BudgetName, roundTripped.BudgetName)
	assert.Equal(t, original.Provider, roundTripped.Provider)
	assert.Equal(t, original.Health, roundTripped.Health)
	assert.InDelta(t, original.Utilization, roundTripped.Utilization, 1e-9)
	assert.InDelta(t, original.Forecasted, roundTripped.Forecasted, 1e-9)
	assert.Equal(t, original.Currency, roundTripped.Currency)
	assert.InDelta(t, original.Limit, roundTripped.Limit, 1e-9)
	assert.InDelta(t, original.CurrentSpend, roundTripped.CurrentSpend, 1e-9)
}

// ---------------------------------------------------------------------------
// BuildOverviewJSONOutput display text (FR-005)
// ---------------------------------------------------------------------------

func displayParityRows() []OverviewRow {
	return []OverviewRow{
		{
			URN: "urn:web", Type: "aws:ec2/instance:Instance",
			Status:        StatusUpdating,
			ActualCost:    &ActualCostData{MTDCost: 18.4, Currency: "USD"},
			ProjectedCost: &ProjectedCostData{MonthlyCost: 1234.5, Currency: "USD"},
			BaselineProjectedCost: &ProjectedCostData{
				MonthlyCost: 1000, Currency: "USD",
			},
			PropertyDiffs: []PropertyDiff{{Key: "instanceType", OldValue: "t3.large", NewValue: "t3.xlarge"}},
		},
		{
			URN: "urn:logs", Type: "aws:s3/bucket:Bucket",
			Status:        StatusCreating,
			ProjectedCost: &ProjectedCostData{MonthlyCost: 0, Currency: "USD"},
		},
		{
			URN: "urn:wait", Type: "command:local:Command",
			Status: StatusActive,
		},
		{
			URN: "urn:db", Type: "aws:rds/instance:Instance",
			Status: StatusActive,
			Error:  &OverviewRowError{URN: "urn:db", ErrorType: ErrorTypeNetwork, Message: "boom"},
		},
	}
}

func TestBuildOverviewJSONOutput_RowDisplayMatchesRowResult(t *testing.T) {
	t.Parallel()

	result := ComputeOverviewResult(displayParityRows(), testDayOfMonth)
	output, err := BuildOverviewJSONOutput(context.Background(), result, StackContext{StackName: "dev"}, nil)
	require.NoError(t, err)
	require.Len(t, output.Resources, len(result.Rows))

	for i, row := range result.Rows {
		got := output.Resources[i].Display
		assert.Equal(t, row.ProjectedDisplay, got.Projected, row.URN)
		assert.Equal(t, row.ActualDisplay, got.Actual, row.URN)
		assert.Equal(t, row.DeltaDisplay, got.Delta, row.URN)
		assert.Equal(t, row.StatusDisplay, got.Status, row.URN)
	}
}

func TestBuildOverviewJSONOutput_UnpricedZeroAndErrorMarkers(t *testing.T) {
	t.Parallel()

	result := ComputeOverviewResult(displayParityRows(), testDayOfMonth)
	output, err := BuildOverviewJSONOutput(context.Background(), result, StackContext{StackName: "dev"}, nil)
	require.NoError(t, err)

	byType := map[string]OverviewRowDisplay{}
	for _, res := range output.Resources {
		byType[res.Type] = res.Display
	}
	assert.Equal(t, "$0.00", byType["aws:s3/bucket:Bucket"].Projected, "a priced zero is a price")
	assert.Equal(t, "-", byType["aws:s3/bucket:Bucket"].Actual)
	assert.Equal(t, "-", byType["command:local:Command"].Projected, "unpriced rows print the table marker")
	assert.Equal(t, "-", byType["command:local:Command"].Actual)
	assert.Equal(t, "ERR", byType["aws:rds/instance:Instance"].Projected)
	assert.Equal(t, "+ creating", byType["aws:s3/bucket:Bucket"].Status)
}

func TestBuildOverviewJSONOutput_DisplayAppearsInTableOutput(t *testing.T) {
	t.Parallel()

	result := ComputeOverviewResult(displayParityRows(), testDayOfMonth)
	stackCtx := StackContext{StackName: "dev", TotalResources: len(result.Rows)}
	output, err := BuildOverviewJSONOutput(context.Background(), result, stackCtx, nil)
	require.NoError(t, err)

	var table bytes.Buffer
	require.NoError(t, RenderOverviewAsTable(&table, result, stackCtx))
	lines := strings.Split(table.String(), "\n")

	for _, res := range output.Resources {
		name := res.URN
		var line string
		for _, candidate := range lines {
			if strings.Contains(candidate, name) {
				line = candidate
				break
			}
		}
		require.NotEmpty(t, line, "table has a line for %s", name)
		assert.Contains(t, line, res.Display.Projected, name)
		assert.Contains(t, line, res.Display.Actual, name)
		assert.Contains(t, line, res.Display.Status, name)
	}
}

func TestBuildOverviewJSONOutput_SummaryDisplay(t *testing.T) {
	t.Parallel()

	result := ComputeOverviewResult(displayParityRows(), testDayOfMonth)
	output, err := BuildOverviewJSONOutput(context.Background(), result, StackContext{StackName: "dev"}, nil)
	require.NoError(t, err)

	assert.Equal(t, FormatOverviewCurrency(result.Summary.TotalProjected), output.Summary.Display.Projected)
	assert.Equal(t, FormatOverviewCurrency(result.Summary.TotalActual), output.Summary.Display.Actual)
	assert.Equal(t, FormatOverviewDelta(result.Summary.TotalDelta), output.Summary.Display.Delta)
	assert.Equal(t, "$1,234.50", output.Summary.Display.Projected)
	assert.Equal(t, "$18.40", output.Summary.Display.Actual)
}

func TestBuildOverviewJSONOutput_EmptyResources(t *testing.T) {
	t.Parallel()

	output, err := BuildOverviewJSONOutput(
		context.Background(), ComputeOverviewResult(nil, testDayOfMonth), StackContext{StackName: "dev"}, nil)
	require.NoError(t, err)

	assert.NotNil(t, output.Resources)
	assert.Empty(t, output.Resources)
	assert.Equal(t, "$0.00", output.Summary.Display.Projected)
	assert.Equal(t, "$0.00", output.Summary.Display.Actual)
	assert.Equal(t, "$0.00", output.Summary.Display.Delta)
}

func TestBuildOverviewJSONOutput_MixedCurrenciesIsAnError(t *testing.T) {
	t.Parallel()

	rows := []OverviewRow{
		{URN: "urn:r1", Type: "aws:ec2:Instance", Status: StatusActive,
			ActualCost: &ActualCostData{MTDCost: 10, Currency: "USD"}},
		{URN: "urn:r2", Type: "azure:compute:VirtualMachine", Status: StatusActive,
			ProjectedCost: &ProjectedCostData{MonthlyCost: 20, Currency: "EUR"}},
	}
	_, err := BuildOverviewJSONOutput(
		context.Background(), ComputeOverviewResult(rows, testDayOfMonth), StackContext{}, nil)
	require.ErrorIs(t, err, ErrMixedCurrencies)
}

func TestRenderOverviewAsJSON_KeepsNumericFieldsAndAddsDisplay(t *testing.T) {
	t.Parallel()

	result := ComputeOverviewResult(displayParityRows(), testDayOfMonth)
	var buf bytes.Buffer
	require.NoError(t, RenderOverviewAsJSON(context.Background(), &buf, result, StackContext{StackName: "dev"}, nil))

	var doc map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &doc))
	summary, ok := doc["summary"].(map[string]any)
	require.True(t, ok)
	assert.InDelta(t, result.Summary.TotalProjected, summary["projectedMonthly"], 1e-9)
	assert.Contains(t, summary, "display")

	resources, ok := doc["resources"].([]any)
	require.True(t, ok)
	first, ok := resources[0].(map[string]any)
	require.True(t, ok)
	assert.Contains(t, first, "display")
	assert.Contains(t, first, "projectedCost")
}

func TestRenderOverview_NoBaselineNoActualDelta(t *testing.T) {
	t.Parallel()

	diffs := []PropertyDiff{{Key: "instanceType", OldValue: "m5.large", NewValue: "m5.xlarge"}}
	rows := []OverviewRow{
		{
			URN:           "urn:upd-no-base",
			Type:          "aws:ec2/instance:Instance",
			Status:        StatusUpdating,
			ProjectedCost: &ProjectedCostData{MonthlyCost: 99, Currency: "USD"},
			PropertyDiffs: diffs,
		},
		{
			URN:           "urn:rep-no-base",
			Type:          "aws:ec2/instance:Instance",
			Status:        StatusReplacing,
			ProjectedCost: &ProjectedCostData{MonthlyCost: 99, Currency: "USD"},
			PropertyDiffs: diffs,
		},
		{
			URN:                   "urn:upd-priced",
			Type:                  "aws:ec2/instance:Instance",
			Status:                StatusUpdating,
			BaselineProjectedCost: &ProjectedCostData{MonthlyCost: 90, Currency: "USD"},
			ProjectedCost:         &ProjectedCostData{MonthlyCost: 99, Currency: "USD"},
			PropertyDiffs:         diffs,
		},
	}

	result := ComputeOverviewResult(rows, 14)

	var tableBuf bytes.Buffer
	err := RenderOverviewAsTable(&tableBuf, result, StackContext{StackName: "dev"})
	require.NoError(t, err)
	tableLines := strings.Split(tableBuf.String(), "\n")
	var foundUpdNoBase, foundRepNoBase, foundUpdPriced bool
	for _, line := range tableLines {
		if strings.Contains(line, "upd-no-base") {
			foundUpdNoBase = true
			assert.NotContains(t, line, "+$99.00", "updating row without baseline or actual should not show +$99.00")
			assert.Contains(t, line, " - ", "updating row without baseline or actual should show dash delta")
		}
		if strings.Contains(line, "rep-no-base") {
			foundRepNoBase = true
			assert.NotContains(t, line, "+$99.00", "replacing row without baseline or actual should not show +$99.00")
			assert.Contains(t, line, " - ", "replacing row without baseline or actual should show dash delta")
		}
		if strings.Contains(line, "upd-priced") {
			foundUpdPriced = true
			assert.Contains(t, line, "+$9.00")
		}
	}
	assert.True(t, foundUpdNoBase)
	assert.True(t, foundRepNoBase)
	assert.True(t, foundUpdPriced)

	var jsonBuf bytes.Buffer
	err = RenderOverviewAsJSON(context.Background(), &jsonBuf, result, StackContext{StackName: "dev"}, nil)
	require.NoError(t, err)

	var doc map[string]any
	require.NoError(t, json.Unmarshal(jsonBuf.Bytes(), &doc))
	summary, ok := doc["summary"].(map[string]any)
	require.True(t, ok)
	assert.InDelta(t, 9.0, summary["projectedDelta"], 1e-9)
	summaryDisplay, ok := summary["display"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "+$9.00", summaryDisplay["delta"])

	resources, ok := doc["resources"].([]any)
	require.True(t, ok)
	require.Len(t, resources, 3)

	for i, name := range []string{"upd-no-base", "rep-no-base"} {
		res, resOK := resources[i].(map[string]any)
		require.True(t, resOK)
		_, hasDelta := res["delta"]
		assert.False(t, hasDelta, "%s should omit delta when baseline and actual are both absent", name)
		disp, dispOK := res["display"].(map[string]any)
		require.True(t, dispOK)
		assert.Equal(t, "-", disp["delta"], "%s display.delta should be '-'", name)
	}

	priced, ok := resources[2].(map[string]any)
	require.True(t, ok)
	assert.InDelta(t, 9.0, priced["delta"], 1e-9)

	var ndjsonBuf bytes.Buffer
	require.NoError(t, RenderOverviewAsNDJSON(&ndjsonBuf, result))
	lines := strings.Split(strings.TrimSpace(ndjsonBuf.String()), "\n")
	require.Len(t, lines, 3)
	for i, name := range []string{"upd-no-base", "rep-no-base"} {
		var line map[string]any
		require.NoError(t, json.Unmarshal([]byte(lines[i]), &line))
		_, hasDelta := line["delta"]
		assert.False(t, hasDelta, "%s NDJSON line should omit delta when baseline and actual are both absent", name)
	}
	var pricedLine map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[2]), &pricedLine))
	assert.InDelta(t, 9.0, pricedLine["delta"], 1e-9)
}
