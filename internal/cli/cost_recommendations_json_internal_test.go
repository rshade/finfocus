package cli

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
)

func fullEngineRecommendation() engine.Recommendation {
	score := 0.75
	implCost := 20.0
	effort := 2.5
	createdAt := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	return engine.Recommendation{
		ID:               "rec-1",
		ResourceID:       "i-123",
		Type:             "RECOMMENDATION_ACTION_TYPE_RIGHTSIZE",
		Category:         "RECOMMENDATION_CATEGORY_COST",
		Priority:         "RECOMMENDATION_PRIORITY_HIGH",
		ConfidenceScore:  &score,
		Source:           "kubecost",
		CreatedAt:        &createdAt,
		Metadata:         map[string]string{"team": "core"},
		Description:      "Downsize",
		EstimatedSavings: 40,
		Currency:         "USD",
		Reasoning:        []string{"check arm64"},
		ImpactDetail: &engine.RecommendationImpactDetail{
			ProjectionPeriod:     "monthly",
			CurrentCost:          100,
			ProjectedCost:        60,
			SavingsPercentage:    40,
			ImplementationCost:   &implCost,
			MigrationEffortHours: &effort,
		},
		ResourceInfo: &engine.RecommendationResourceInfo{
			Name:         "web",
			Provider:     "aws",
			ResourceType: "aws:ec2/instance:Instance",
			Region:       "us-east-1",
			SKU:          "m5.large",
			Tags:         map[string]string{"env": "prod"},
			Utilization: &engine.RecommendationUtilizationInfo{
				CPUPercent:    12.5,
				CustomMetrics: map[string]float64{"iops": 100},
			},
		},
	}
}

func TestRenderRecommendationsJSON_FullRecordAdditiveKeys(t *testing.T) {
	t.Parallel()

	result := &engine.RecommendationsResult{
		Recommendations: []engine.Recommendation{fullEngineRecommendation()},
		TotalSavings:    40,
		Currency:        "USD",
	}

	var buf bytes.Buffer
	require.NoError(t, renderRecommendationsJSON(&buf, result, nil))

	var out struct {
		Recommendations []map[string]any `json:"recommendations"`
	}
	require.NoError(t, json.Unmarshal(buf.Bytes(), &out))
	require.Len(t, out.Recommendations, 1)
	rec := out.Recommendations[0]

	assert.Equal(t, "i-123", rec["resource_id"])
	assert.Equal(t, "RECOMMENDATION_ACTION_TYPE_RIGHTSIZE", rec["action_type"])
	assert.Equal(t, "Downsize", rec["description"])
	assert.InDelta(t, 40.0, rec["estimated_savings"], 1e-9)
	assert.Equal(t, "USD", rec["currency"])

	assert.Equal(t, "rec-1", rec["id"])
	assert.Equal(t, "RECOMMENDATION_CATEGORY_COST", rec["category"])
	assert.Equal(t, "RECOMMENDATION_PRIORITY_HIGH", rec["priority"])
	assert.InDelta(t, 0.75, rec["confidence_score"], 1e-9)
	assert.Equal(t, "kubecost", rec["source"])
	assert.Equal(t, "2026-03-01T12:00:00Z", rec["created_at"])
	assert.Equal(t, map[string]any{"team": "core"}, rec["metadata"])
	assert.Equal(t, []any{"check arm64"}, rec["reasoning"])

	impact, ok := rec["impact"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "monthly", impact["projection_period"])
	assert.InDelta(t, 100.0, impact["current_cost"], 1e-9)
	assert.InDelta(t, 60.0, impact["projected_cost"], 1e-9)
	assert.InDelta(t, 40.0, impact["savings_percentage"], 1e-9)
	assert.InDelta(t, 20.0, impact["implementation_cost"], 1e-9)
	assert.InDelta(t, 2.5, impact["migration_effort_hours"], 1e-9)

	res, ok := rec["resource"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "web", res["name"])
	assert.Equal(t, "aws", res["provider"])
	assert.Equal(t, "aws:ec2/instance:Instance", res["resource_type"])
	assert.Equal(t, "us-east-1", res["region"])
	assert.Equal(t, "m5.large", res["sku"])
	assert.Equal(t, map[string]any{"env": "prod"}, res["tags"])
	util, ok := res["utilization"].(map[string]any)
	require.True(t, ok)
	assert.InDelta(t, 12.5, util["cpu_percent"], 1e-9)
	assert.Equal(t, map[string]any{"iops": 100.0}, util["custom_metrics"])
}

func TestRenderRecommendationsJSON_LegacyRecordKeysUnchanged(t *testing.T) {
	t.Parallel()

	result := &engine.RecommendationsResult{
		Recommendations: []engine.Recommendation{
			{ResourceID: "r", Type: "RIGHTSIZE", Description: "d", EstimatedSavings: 5, Currency: "USD"},
		},
	}

	var buf bytes.Buffer
	require.NoError(t, renderRecommendationsJSON(&buf, result, nil))

	var out struct {
		Recommendations []map[string]any `json:"recommendations"`
	}
	require.NoError(t, json.Unmarshal(buf.Bytes(), &out))
	require.Len(t, out.Recommendations, 1)

	keys := make([]string, 0)
	for k := range out.Recommendations[0] {
		keys = append(keys, k)
	}
	assert.ElementsMatch(t,
		[]string{"resource_id", "action_type", "description", "estimated_savings", "currency"}, keys)
}

func TestRenderRecommendationsNDJSON_FullRecord(t *testing.T) {
	t.Parallel()

	result := &engine.RecommendationsResult{
		Recommendations: []engine.Recommendation{fullEngineRecommendation()},
	}

	var buf bytes.Buffer
	require.NoError(t, renderRecommendationsNDJSON(&buf, result, nil))

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	require.Len(t, lines, 2)

	var rec map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[1]), &rec))
	assert.Equal(t, "rec-1", rec["id"])
	assert.Equal(t, "RECOMMENDATION_PRIORITY_HIGH", rec["priority"])
	assert.Contains(t, rec, "impact")
	assert.Contains(t, rec, "resource")
}

func TestMergeDismissalRecordsIntoResult_SkipsActiveByRecommendationID(t *testing.T) {
	t.Parallel()

	result := &engine.RecommendationsResult{
		Recommendations: []engine.Recommendation{
			{ID: "rec-1", ResourceID: "i-123", Type: "RIGHTSIZE"},
		},
	}
	records := map[string]*config.DismissalRecord{
		"rec-1": {
			RecommendationID: "rec-1",
			Status:           config.StatusDismissed,
			LastKnown:        &config.LastKnownRecommendation{ResourceID: "different-resource"},
		},
		"rec-2": {
			RecommendationID: "rec-2",
			Status:           config.StatusDismissed,
			LastKnown:        &config.LastKnownRecommendation{ResourceID: "other"},
		},
	}

	mergeDismissalRecordsIntoResult(records, result)

	require.Len(t, result.Recommendations, 2)
	assert.Equal(t, "other", result.Recommendations[1].ResourceID)
}

// A dismissed recommendation stays listed beside another active
// recommendation on the same resource, even one with the same action type.
// The same resource, action, and description is the same recommendation under
// a new id, and is not listed twice.
func TestMergeDismissalRecordsIntoResult_MatchesSameRecommendation(t *testing.T) {
	t.Parallel()

	result := &engine.RecommendationsResult{
		Recommendations: []engine.Recommendation{
			{ID: "rec-new-id", ResourceID: "i-123", Type: "MODIFY", Description: "Move to t3a.micro"},
		},
	}
	records := map[string]*config.DismissalRecord{
		"rec-graviton": {
			RecommendationID: "rec-graviton",
			Status:           config.StatusDismissed,
			LastKnown: &config.LastKnownRecommendation{
				ResourceID: "i-123", Type: "MODIFY", Description: "Move to t4g.micro", PricingCategory: "DYNAMIC",
			},
		},
		"rec-old-id": {
			RecommendationID: "rec-old-id",
			Status:           config.StatusSnoozed,
			LastKnown: &config.LastKnownRecommendation{
				ResourceID: "i-123", Type: "MODIFY", Description: "Move to t3a.micro",
			},
		},
	}

	mergeDismissalRecordsIntoResult(records, result)

	require.Len(t, result.Recommendations, 2)
	merged := result.Recommendations[1]
	assert.Equal(t, "rec-graviton", merged.ID)
	assert.Equal(t, engine.RecommendationStatusDismissed, merged.Status)
	assert.Equal(t, "Move to t4g.micro", merged.Description)
	assert.Equal(t, engine.PricingCategory("DYNAMIC"), merged.PricingCategory)
}

// A resource id is not a recommendation id: an active recommendation on
// resource "rec-7" does not hide a different dismissed recommendation whose
// id is "rec-7".
func TestMergeDismissalRecordsIntoResult_ResourceIDIsNotRecommendationID(t *testing.T) {
	t.Parallel()

	result := &engine.RecommendationsResult{
		Recommendations: []engine.Recommendation{
			{ID: "rec-1", ResourceID: "rec-7", Type: "MODIFY", Description: "Move to t3a.micro"},
		},
	}
	records := map[string]*config.DismissalRecord{
		"rec-7": {
			RecommendationID: "rec-7",
			Status:           config.StatusDismissed,
			LastKnown: &config.LastKnownRecommendation{
				ResourceID: "i-999", Type: "TERMINATE", Description: "Delete idle instance",
			},
		},
	}

	mergeDismissalRecordsIntoResult(records, result)

	require.Len(t, result.Recommendations, 2)
	assert.Equal(t, "rec-7", result.Recommendations[0].ID, "i-999 sorts before rec-7")
	assert.Equal(t, "rec-1", result.Recommendations[1].ID)
}

// Dismissed records come from a map, so the merged list is put in the
// canonical order rather than map order, dismissed and active together.
func TestMergeDismissalRecordsIntoResult_AppendsInCanonicalOrder(t *testing.T) {
	t.Parallel()

	dismissed := func(id, resource string, savings float64) *config.DismissalRecord {
		return &config.DismissalRecord{
			RecommendationID: id,
			Status:           config.StatusDismissed,
			LastKnown: &config.LastKnownRecommendation{
				ResourceID: "urn:pulumi:dev::proj::aws:ec2/instance:Instance::" + resource,
				Type:       "MODIFY", Description: "Move to t4g.micro", EstimatedSavings: savings,
			},
		}
	}
	records := map[string]*config.DismissalRecord{
		"rec-a": dismissed("rec-a", "webServer", 1.46),
		"rec-b": dismissed("rec-b", "exitNode", 1.46),
		"rec-c": dismissed("rec-c", "appConnector", 1.46),
		"rec-d": dismissed("rec-d", "windowsClient", 5.84),
		"rec-e": {RecommendationID: "rec-e", Status: config.StatusSnoozed},
		"rec-f": {RecommendationID: "rec-f", Status: config.StatusDismissed},
	}

	for range 20 {
		result := &engine.RecommendationsResult{
			Recommendations: []engine.Recommendation{{ID: "active", ResourceID: "i-1", EstimatedSavings: 0.5}},
		}
		mergeDismissalRecordsIntoResult(records, result)

		ids := make([]string, 0, len(result.Recommendations))
		for _, rec := range result.Recommendations {
			ids = append(ids, rec.ID)
		}
		require.Equal(t, []string{"rec-d", "rec-c", "rec-b", "rec-a", "active", "rec-e", "rec-f"}, ids)
	}
}

// An explicit --sort decides the table order, ties included; the canonical
// order the engine returns is only the default.
func TestRenderTable_KeepsExplicitSort(t *testing.T) {
	t.Parallel()

	result := &engine.RecommendationsResult{Recommendations: []engine.Recommendation{
		{ResourceID: "stack::exitNode", Type: "MODIFY", Description: "t3a", EstimatedSavings: 0.73},
		{ResourceID: "stack::appConnector", Type: "MODIFY", Description: "t3a", EstimatedSavings: 0.73},
		{ResourceID: "stack::webServer", Type: "MODIFY", Description: "t3a", EstimatedSavings: 0.73},
		{ResourceID: "stack::windowsClient", Type: "MODIFY", Description: "t4g", EstimatedSavings: 5.84},
	}}
	order := func(out string, names ...string) {
		t.Helper()
		for i := 1; i < len(names); i++ {
			before, after := names[i-1], names[i]
			assert.Less(t, strings.Index(out, before), strings.Index(out, after), "%s before %s", before, after)
		}
	}

	tests := []struct {
		sort, header string
		want         []string
	}{
		{"", "SORTED BY SAVINGS", []string{"windowsClient", "appConnector", "exitNode", "webServer"}},
		{"name:desc", "SORTED BY NAME", []string{"windowsClient", "webServer", "exitNode", "appConnector"}},
		{"resourceType", "SORTED BY RESOURCE TYPE", []string{"windowsClient", "appConnector", "exitNode", "webServer"}},
	}
	for _, tt := range tests {
		t.Run(tt.sort, func(t *testing.T) {
			t.Parallel()
			input := &engine.RecommendationsResult{Recommendations: slices.Clone(result.Recommendations)}
			engine.SortRecommendations(input.Recommendations)
			view, _, _, err := buildRecommendationsView(t.Context(), input, costRecommendationsParams{sort: tt.sort})
			require.NoError(t, err)

			var buf bytes.Buffer
			require.NoError(t, renderRecommendationsTableWithVerbose(&buf, view, true))
			out := buf.String()
			assert.Contains(t, out, tt.header)
			order(out, tt.want...)
		})
	}
}
