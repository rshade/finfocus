package engine_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
)

// ---------------------------------------------------------------------------
// ApplyDismissalDeltaToRow
// ---------------------------------------------------------------------------

func TestApplyDismissalDeltaToRow_NoRecords(t *testing.T) {
	t.Parallel()

	row := engine.OverviewRow{URN: "urn:test", ResourceID: "i-123", Type: "aws:ec2:Instance"}
	engine.ApplyDismissalDeltaToRow(&row, nil)
	assert.Empty(t, row.Recommendations)
}

func TestApplyDismissalDeltaToRow_EmptyRecords(t *testing.T) {
	t.Parallel()

	row := engine.OverviewRow{URN: "urn:test", ResourceID: "i-123", Type: "aws:ec2:Instance"}
	engine.ApplyDismissalDeltaToRow(&row, map[string]*config.DismissalRecord{})
	assert.Empty(t, row.Recommendations)
}

func TestApplyDismissalDeltaToRow_ActiveRecordSkipped(t *testing.T) {
	t.Parallel()

	row := engine.OverviewRow{URN: "urn:test", ResourceID: "i-123", Type: "aws:ec2:Instance"}
	records := map[string]*config.DismissalRecord{
		"rec-1": {
			RecommendationID: "rec-1",
			Status:           config.StatusActive,
			LastKnown: &config.LastKnownRecommendation{
				ResourceID: "i-123",
				Type:       "Right-sizing",
			},
		},
	}
	engine.ApplyDismissalDeltaToRow(&row, records)
	assert.Empty(t, row.Recommendations)
}

func TestApplyDismissalDeltaToRow_DismissedRecAppended(t *testing.T) {
	t.Parallel()

	row := engine.OverviewRow{URN: "urn:test", ResourceID: "i-123", Type: "aws:ec2:Instance"}
	records := map[string]*config.DismissalRecord{
		"rec-1": {
			RecommendationID: "rec-1",
			Status:           config.StatusDismissed,
			LastKnown: &config.LastKnownRecommendation{
				ResourceID:       "i-123",
				Type:             "Right-sizing",
				Description:      "Downsize to t3.small",
				EstimatedSavings: 20.0,
				Currency:         "USD",
			},
		},
	}
	engine.ApplyDismissalDeltaToRow(&row, records)
	require.Len(t, row.Recommendations, 1)
	rec := row.Recommendations[0]
	assert.Equal(t, engine.RecommendationStatusDismissed, rec.Status)
	assert.Equal(t, "i-123", rec.ResourceID)
	assert.Equal(t, "Right-sizing", rec.Type)
	assert.Equal(t, "Downsize to t3.small", rec.Description)
	assert.InDelta(t, 20.0, rec.EstimatedSavings, 1e-9)
	assert.Equal(t, "USD", rec.Currency)
}

func TestApplyDismissalDeltaToRow_SnoozedRecAppended(t *testing.T) {
	t.Parallel()

	expiresAt := time.Now().Add(7 * 24 * time.Hour)
	row := engine.OverviewRow{URN: "urn:test", ResourceID: "i-456", Type: "aws:ec2:Instance"}
	records := map[string]*config.DismissalRecord{
		"rec-2": {
			RecommendationID: "rec-2",
			Status:           config.StatusSnoozed,
			ExpiresAt:        &expiresAt,
			LastKnown: &config.LastKnownRecommendation{
				ResourceID:       "i-456",
				Type:             "Terminate",
				Description:      "Instance not in use",
				EstimatedSavings: 50.0,
				Currency:         "USD",
			},
		},
	}
	engine.ApplyDismissalDeltaToRow(&row, records)
	require.Len(t, row.Recommendations, 1)
	assert.Equal(t, engine.RecommendationStatusSnoozed, row.Recommendations[0].Status)
}

func TestApplyDismissalDeltaToRow_NoLastKnownSkipped(t *testing.T) {
	t.Parallel()

	row := engine.OverviewRow{URN: "urn:test", ResourceID: "i-789", Type: "aws:ec2:Instance"}
	records := map[string]*config.DismissalRecord{
		"rec-3": {
			RecommendationID: "rec-3",
			Status:           config.StatusDismissed,
			LastKnown:        nil, // No LastKnown — cannot match to a row.
		},
	}
	engine.ApplyDismissalDeltaToRow(&row, records)
	assert.Empty(t, row.Recommendations)
}

func TestApplyDismissalDeltaToRow_URNFallbackMatch(t *testing.T) {
	t.Parallel()

	// ResourceID is empty; match by URN instead.
	row := engine.OverviewRow{
		URN:        "urn:pulumi:stack::proj::aws:ec2:Instance::my-instance",
		ResourceID: "",
		Type:       "aws:ec2:Instance",
	}
	records := map[string]*config.DismissalRecord{
		"rec-4": {
			RecommendationID: "rec-4",
			Status:           config.StatusDismissed,
			LastKnown: &config.LastKnownRecommendation{
				ResourceID: "urn:pulumi:stack::proj::aws:ec2:Instance::my-instance",
				Type:       "Right-sizing",
			},
		},
	}
	engine.ApplyDismissalDeltaToRow(&row, records)
	require.Len(t, row.Recommendations, 1)
	assert.Equal(t, engine.RecommendationStatusDismissed, row.Recommendations[0].Status)
}

func TestApplyDismissalDeltaToRow_NonMatchingResourceIDSkipped(t *testing.T) {
	t.Parallel()

	row := engine.OverviewRow{URN: "urn:test", ResourceID: "i-111", Type: "aws:ec2:Instance"}
	records := map[string]*config.DismissalRecord{
		"rec-5": {
			RecommendationID: "rec-5",
			Status:           config.StatusDismissed,
			LastKnown: &config.LastKnownRecommendation{
				ResourceID: "i-999", // Different resource — should not match.
				Type:       "Right-sizing",
			},
		},
	}
	engine.ApplyDismissalDeltaToRow(&row, records)
	assert.Empty(t, row.Recommendations)
}

func TestApplyDismissalDeltaToRow_MultipleMatchesAppended(t *testing.T) {
	t.Parallel()

	row := engine.OverviewRow{URN: "urn:test", ResourceID: "i-222", Type: "aws:ec2:Instance"}
	records := map[string]*config.DismissalRecord{
		"rec-a": {
			RecommendationID: "rec-a",
			Status:           config.StatusDismissed,
			LastKnown: &config.LastKnownRecommendation{
				ResourceID: "i-222",
				Type:       "Right-sizing",
			},
		},
		"rec-b": {
			RecommendationID: "rec-b",
			Status:           config.StatusSnoozed,
			LastKnown: &config.LastKnownRecommendation{
				ResourceID: "i-222",
				Type:       "Terminate",
			},
		},
	}
	engine.ApplyDismissalDeltaToRow(&row, records)
	assert.Len(t, row.Recommendations, 2)

	statusSet := make(map[engine.RecommendationStatus]bool)
	for _, r := range row.Recommendations {
		statusSet[r.Status] = true
	}
	assert.True(t, statusSet[engine.RecommendationStatusDismissed])
	assert.True(t, statusSet[engine.RecommendationStatusSnoozed])
}

func TestApplyDismissalDeltaToRow_PreservesExistingActiveRecs(t *testing.T) {
	t.Parallel()

	row := engine.OverviewRow{
		URN:        "urn:test",
		ResourceID: "i-333",
		Type:       "aws:ec2:Instance",
		Recommendations: []engine.Recommendation{
			{ResourceID: "i-333", Type: "Purchase Commitment", Status: engine.RecommendationStatusActive},
		},
	}
	records := map[string]*config.DismissalRecord{
		"rec-z": {
			RecommendationID: "rec-z",
			Status:           config.StatusDismissed,
			LastKnown: &config.LastKnownRecommendation{
				ResourceID: "i-333",
				Type:       "Right-sizing",
			},
		},
	}
	engine.ApplyDismissalDeltaToRow(&row, records)
	require.Len(t, row.Recommendations, 2)
	// First rec remains active.
	assert.Equal(t, engine.RecommendationStatusActive, row.Recommendations[0].Status)
	// Second rec is the appended dismissed stub.
	assert.Equal(t, engine.RecommendationStatusDismissed, row.Recommendations[1].Status)
}

// ---------------------------------------------------------------------------
// CountRecsActiveAndDismissed
// ---------------------------------------------------------------------------

func TestCountRecsActiveAndDismissed(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		recs          []engine.Recommendation
		wantActive    int
		wantDismissed int
	}{
		{
			name:          "empty",
			recs:          nil,
			wantActive:    0,
			wantDismissed: 0,
		},
		{
			name: "all_active",
			recs: []engine.Recommendation{
				{Status: engine.RecommendationStatusActive},
				{Status: ""},
			},
			wantActive:    2,
			wantDismissed: 0,
		},
		{
			name: "all_dismissed",
			recs: []engine.Recommendation{
				{Status: engine.RecommendationStatusDismissed},
				{Status: engine.RecommendationStatusSnoozed},
			},
			wantActive:    0,
			wantDismissed: 2,
		},
		{
			name: "mixed",
			recs: []engine.Recommendation{
				{Status: engine.RecommendationStatusActive},
				{Status: engine.RecommendationStatusDismissed},
				{Status: ""},
				{Status: engine.RecommendationStatusSnoozed},
			},
			wantActive:    2,
			wantDismissed: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			active, dismissed := engine.CountRecsActiveAndDismissed(tt.recs)
			assert.Equal(t, tt.wantActive, active, "active count mismatch")
			assert.Equal(t, tt.wantDismissed, dismissed, "dismissed count mismatch")
		})
	}
}

func TestApplyDismissalDeltaToRow_SpotSnapshotKeepsLabel(t *testing.T) {
	t.Parallel()

	row := engine.OverviewRow{URN: "urn:test", ResourceID: "i-789", Type: "aws:ec2:Instance"}
	records := map[string]*config.DismissalRecord{
		"rec-spot": {
			RecommendationID: "rec-spot",
			Status:           config.StatusDismissed,
			LastKnown: &config.LastKnownRecommendation{
				ResourceID:           "i-789",
				Type:                 "RECOMMENDATION_ACTION_TYPE_MODIFY",
				EstimatedSavings:     62,
				Currency:             "USD",
				PricingCategory:      "DYNAMIC",
				SpotInterruptionRisk: 0.12,
			},
		},
	}
	engine.ApplyDismissalDeltaToRow(&row, records)
	require.Len(t, row.Recommendations, 1)
	assert.Equal(t, "rec-spot", row.Recommendations[0].ID)
	assert.Equal(t, "SPOT · risk 0.12", row.Recommendations[0].SpotDisplay())
}

func TestRecommendationSnapshotRoundTrip(t *testing.T) {
	t.Parallel()

	rec := engine.Recommendation{
		ID:                   "rec-spot",
		ResourceID:           "i-789",
		Type:                 "RECOMMENDATION_ACTION_TYPE_MODIFY",
		Description:          "Move to spot",
		EstimatedSavings:     62,
		Currency:             "USD",
		PricingCategory:      engine.PricingCategoryDynamic,
		SpotInterruptionRisk: 0.12,
	}
	snap := engine.NewRecommendationSnapshot(&rec)
	require.NotNil(t, snap)

	data, err := json.Marshal(snap)
	require.NoError(t, err)
	var decoded config.LastKnownRecommendation
	require.NoError(t, json.Unmarshal(data, &decoded))

	got := engine.RecommendationFromSnapshot("rec-spot", engine.RecommendationStatusDismissed, &decoded)
	assert.Equal(t, rec.ResourceID, got.ResourceID)
	assert.Equal(t, rec.Description, got.Description)
	assert.Equal(t, engine.RecommendationStatusDismissed, got.Status)
	assert.Equal(t, "SPOT · risk 0.12", got.SpotDisplay())

	assert.Nil(t, engine.NewRecommendationSnapshot(nil))
}

func TestRecommendationSnapshotKeepsAnomalyCategory(t *testing.T) {
	t.Parallel()

	anomaly := engine.Recommendation{
		ID: "anom-1", ResourceID: "i-1", Type: "RECOMMENDATION_ACTION_TYPE_INVESTIGATE",
		Category: "RECOMMENDATION_CATEGORY_ANOMALY", EstimatedSavings: -120, Currency: "USD",
	}
	data, err := json.Marshal(engine.NewRecommendationSnapshot(&anomaly))
	require.NoError(t, err)
	var decoded config.LastKnownRecommendation
	require.NoError(t, json.Unmarshal(data, &decoded))
	dismissed := engine.RecommendationFromSnapshot("anom-1", engine.RecommendationStatusDismissed, &decoded)
	require.True(t, dismissed.IsAnomaly())

	rightsize := engine.Recommendation{ResourceID: "i-2", Type: "RIGHTSIZE", EstimatedSavings: 50, Currency: "USD"}
	summary := engine.BuildRecommendationSummary([]engine.Recommendation{rightsize, dismissed})
	assert.Equal(t, map[string]float64{"RIGHTSIZE": 50}, summary.SavingsByAction)
	assert.InDelta(t, 50.0, summary.TotalSavings, 1e-9)
	assert.InDelta(t, 120.0, summary.TotalAnomalyOverspend, 1e-9)
}

func TestLastKnownRecommendation_OldFileHasNoSpot(t *testing.T) {
	t.Parallel()

	var snap config.LastKnownRecommendation
	require.NoError(t, json.Unmarshal(
		[]byte(
			`{"description":"Downsize","estimated_savings":5,"currency":"USD","type":"RIGHTSIZE","resource_id":"i-1"}`,
		),
		&snap,
	))
	got := engine.RecommendationFromSnapshot("rec-old", engine.RecommendationStatusDismissed, &snap)
	assert.Empty(t, got.SpotDisplay())
	assert.False(t, got.IsAnomaly(), "a record without category is never guessed to be an anomaly")

	data, err := json.Marshal(config.LastKnownRecommendation{Type: "RIGHTSIZE"})
	require.NoError(t, err)
	assert.NotContains(t, string(data), "pricing_category")
	assert.NotContains(t, string(data), "spot_interruption_risk")
	assert.NotContains(t, string(data), "category")
}
