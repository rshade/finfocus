package viewmodel

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/sourcepos"
)

func TestOverviewDetailRecommendations(t *testing.T) {
	t.Parallel()
	recs := []engine.Recommendation{
		{Description: "active", EstimatedSavings: 12.345},
		{Description: "dismissed", Status: engine.RecommendationStatusDismissed},
		{Description: "snoozed", Status: engine.RecommendationStatusSnoozed},
	}
	detail := OverviewDetailRecommendations(recs)
	require.Len(t, detail, 1)
	assert.Equal(t, "active", detail[0].Recommendation.Description)
	assert.Equal(t, engine.FormatOverviewCurrency(12.345), detail[0].SavingsDisplay)
}

// TestDeclaredAtDisplay drives the shared rule directly and through the
// Overview detail, so Overview and the Recommendations dialog stay identical.
func TestDeclaredAtDisplay(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		location *sourcepos.Location
		resolved bool
		want     string
		wantNote string
	}{
		{name: "no location", location: nil, resolved: true, wantNote: DeclaredAtUnrecorded},
		{name: "no project directory", location: nil, resolved: false, wantNote: DeclaredAtUnavailable},
		{
			name:     "file and line",
			location: &sourcepos.Location{File: "src/app.ts", Line: 12, Column: 3},
			resolved: true,
			want:     "src/app.ts:12",
		},
		{
			name:     "nested path",
			location: &sourcepos.Location{File: "infra/net/vpc.py", Line: 4},
			resolved: true,
			want:     "infra/net/vpc.py:4",
		},
		{
			name:     "a recorded location wins over an unresolved load",
			location: &sourcepos.Location{File: "main.go", Line: 3},
			resolved: false,
			want:     "main.go:3",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			declaredAt, note := DeclaredAtDisplay(tt.location, tt.resolved)
			assert.Equal(t, tt.want, declaredAt)
			assert.Equal(t, tt.wantNote, note)

			row := engine.OverviewRowResult{Location: tt.location}
			got := BuildOverviewDetailDisplay(row, 7, tt.resolved)
			assert.Equal(t, tt.want, got.DeclaredAt)
			assert.Equal(t, tt.wantNote, got.DeclaredAtNote)
		})
	}
}

func TestBuildOverviewDetailDisplayCalculatedActual(t *testing.T) {
	t.Parallel()

	row := engine.OverviewRowResult{
		ActualCost: &engine.ActualCostData{
			MTDCost:        3.2622,
			BilledCost:     2.7456,
			CalculatedCost: 0.5166,
			BilledThrough:  "2026-12-14",
			Currency:       "USD",
		},
	}
	display := BuildOverviewDetailDisplay(row, 10, true)
	assert.Equal(t, engine.FormatOverviewCurrency(2.7456), display.BilledCostDisplay)
	assert.Equal(t, engine.FormatOverviewCurrency(0.5166), display.CalculatedCostDisplay)
	assert.Equal(t, "2026-12-14", display.BilledThrough)
	assert.Equal(t, "Billed through 2026-12-14; the rest is calculated, not a bill.", display.CalculatedNote)

	plain := BuildOverviewDetailDisplay(engine.OverviewRowResult{
		ActualCost: &engine.ActualCostData{MTDCost: 2.7456, Currency: "USD"},
	}, 10, true)
	assert.Empty(t, plain.CalculatedNote)
	assert.Empty(t, plain.BilledCostDisplay)
}

func TestBuildOverviewDetailDisplayUnpriced(t *testing.T) {
	t.Parallel()

	row := engine.ComputeOverviewRowResult(engine.OverviewRow{
		URN:      "urn:a",
		Type:     "aws:a:A",
		Unpriced: []string{"Declined by aws-public: no a"},
	})

	display := BuildOverviewDetailDisplay(row, 10, true)

	assert.Equal(t, []string{"Declined by aws-public: no a"}, display.Unpriced)
}

func TestOverviewImpactDisplayReferencedChange(t *testing.T) {
	t.Parallel()
	row := engine.OverviewRow{
		Status:        engine.StatusActive,
		ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 36.04, Currency: "USD"},
	}
	rows := []engine.OverviewRow{row, row}
	rows[1].BaselineProjectedCost = &engine.ProjectedCostData{MonthlyCost: 18.02, Currency: "USD"}
	engine.PopulateComputedDeltas(rows, 15)

	assert.Empty(t, OverviewImpactDisplay(engine.ComputeOverviewRowResult(rows[0]), 15))
	assert.Equal(t, []DisplayField{
		{Name: "Current (est. monthly)", Value: "$18.02"},
		{Name: "After Change", Value: "$36.04"},
		{Name: "Delta", Value: "+$18.02"},
	}, OverviewImpactDisplay(engine.ComputeOverviewRowResult(rows[1]), 15))
}

func TestOverviewDetailPolicyKeepsAnEmptyCheck(t *testing.T) {
	t.Parallel()
	row := engine.OverviewRowResult{}
	encoded := func() string {
		data, err := json.Marshal(BuildOverviewDetailDisplay(row, 1, true))
		require.NoError(t, err)
		return string(data)
	}
	assert.NotContains(t, encoded(), `"policy"`, "not checked")
	row.Source.Policy = &engine.ResourcePolicy{}
	assert.Contains(t, encoded(), `"policy":[]`, "checked, and no rule applies")
}
