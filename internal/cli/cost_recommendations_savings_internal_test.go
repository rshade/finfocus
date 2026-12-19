package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"text/tabwriter"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
)

// demoPRRecommendations are the recommendations of rshade/finfocus-demo#1: the
// plain sum is 26.72 and the achievable figure is 20.15.
func demoPRRecommendations() []engine.Recommendation {
	modify := func(resource string, savings float64, current, recommended map[string]string) engine.Recommendation {
		return engine.Recommendation{
			ResourceID: resource, Type: "MODIFY", Currency: "USD", EstimatedSavings: savings,
			ActionDetail: &engine.RecommendationActionDetail{Modify: &engine.ModifyActionDetail{
				CurrentConfig: current, RecommendedConfig: recommended,
			}},
		}
	}
	upgrade := func(resource string, savings float64) engine.Recommendation {
		return modify(resource, savings,
			map[string]string{"instance_type": "t3.micro"}, map[string]string{"instance_type": "t3a.micro"})
	}
	graviton := func(resource string, savings float64) engine.Recommendation {
		return modify(resource, savings,
			map[string]string{"instance_type": "t3.micro", "architecture": "x86_64"},
			map[string]string{"instance_type": "t4g.micro", "architecture": "arm64"})
	}
	return []engine.Recommendation{
		upgrade("demo-instance", 0.73), graviton("demo-instance", 1.46),
		upgrade("legacy-instance", 7.01),
		upgrade("demo-instance-large", 5.84), graviton("demo-instance-large", 11.68),
	}
}

func TestRecommendationSavingsTotalsAreAchievable(t *testing.T) {
	t.Parallel()
	recs := demoPRRecommendations()

	t.Run("view total", func(t *testing.T) {
		t.Parallel()
		assert.InDelta(t, 20.15, calculateTotalSavings(recs), 1e-9)
	})

	t.Run("table summary", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		renderRecommendationsSummary(&buf, recs, "")
		assert.Contains(t, buf.String(), "Total Potential Savings: 20.15 USD")
	})

	t.Run("JSON and NDJSON summary", func(t *testing.T) {
		t.Parallel()
		summary := buildJSONSummary(recs)
		assert.InDelta(t, 20.15, summary.TotalSavings, 1e-9)
		assert.InDelta(t, 26.72, summary.SavingsByAction["MODIFY"], 1e-9)
	})
}

func TestRecommendationSummariesReportAnomalyOverspend(t *testing.T) {
	t.Parallel()
	overspend := anomalyEngineRecommendation()
	overspend.EstimatedSavings = -120
	overspend.Currency = "USD"
	rightsize := engine.Recommendation{ResourceID: "i-1", Type: "RIGHTSIZE", EstimatedSavings: 50, Currency: "USD"}

	tests := []struct {
		name          string
		recs          []engine.Recommendation
		wantOverspend bool
	}{
		{name: "with an overspend anomaly", recs: []engine.Recommendation{rightsize, overspend}, wantOverspend: true},
		{name: "without anomalies", recs: []engine.Recommendation{rightsize}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := &engine.RecommendationsResult{
				Recommendations: tt.recs, Currency: "USD", TotalSavings: calculateTotalSavings(tt.recs),
			}

			var table bytes.Buffer
			renderRecommendationsSummary(&table, tt.recs, "")
			assert.Contains(t, table.String(), "Total Potential Savings: 50.00 USD")
			assert.Contains(t, table.String(), "Rightsize: 1 (50.00 USD)")

			var out bytes.Buffer
			require.NoError(t, renderRecommendationsJSON(&out, result, nil))
			var doc struct {
				Summary      map[string]any `json:"summary"`
				TotalSavings float64        `json:"total_savings"`
			}
			require.NoError(t, json.Unmarshal(out.Bytes(), &doc))

			out.Reset()
			require.NoError(t, renderRecommendationsNDJSON(&out, result, nil))
			firstLine, _, _ := strings.Cut(out.String(), "\n")
			var line map[string]any
			require.NoError(t, json.Unmarshal([]byte(firstLine), &line))

			assert.InDelta(t, 50.0, doc.TotalSavings, 1e-9)
			assert.InDelta(t, 50.0, doc.Summary["total_savings"], 1e-9)
			assert.InDelta(t, 50.0, line["total_savings"], 1e-9)
			assert.Equal(t, map[string]any{"RIGHTSIZE": 50.0}, doc.Summary["savings_by_action_type"])
			assert.Equal(t, map[string]any{"RIGHTSIZE": 50.0}, line["savings_by_action_type"])
			if !tt.wantOverspend {
				assert.NotContains(t, table.String(), "Anomaly Overspend")
				assert.NotContains(t, doc.Summary, "total_anomaly_overspend")
				assert.NotContains(t, line, "total_anomaly_overspend")
				return
			}
			assert.Contains(t, table.String(), "Anomaly Overspend: 120.00 USD")
			assert.InDelta(t, 120.0, doc.Summary["total_anomaly_overspend"], 1e-9)
			assert.InDelta(t, 120.0, line["total_anomaly_overspend"], 1e-9)
		})
	}
}

func TestRecommendationRowHidesAnomalyAmount(t *testing.T) {
	t.Parallel()
	anomaly := anomalyEngineRecommendation()
	anomaly.ResourceID = "i-2"
	anomaly.EstimatedSavings = 40
	anomaly.Currency = "USD"

	var buf bytes.Buffer
	tw := tabwriter.NewWriter(&buf, 0, 0, tabPadding, ' ', 0)
	writeRecommendationRow(tw, anomaly, recommendationColumns{})
	require.NoError(t, tw.Flush())
	assert.NotContains(t, buf.String(), "40.00")
}
