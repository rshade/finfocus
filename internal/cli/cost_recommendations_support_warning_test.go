package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
)

func TestRenderRecommendationsSupportWarning(t *testing.T) {
	t.Parallel()

	warningText := "Commitment term (3 Years) extends past standard support end 2027-06-30 for 2 resources"
	withWarning := &engine.RecommendationsResult{
		Recommendations: []engine.Recommendation{
			{
				ResourceID:       "db-1",
				Type:             "PURCHASE_COMMITMENT",
				Description:      "Buy 3-year RI",
				EstimatedSavings: 120,
				Currency:         "USD",
				SupportWarning:   warningText,
			},
			{
				ResourceID:       "i-1",
				Type:             "RIGHTSIZE",
				Description:      "Downsize instance",
				EstimatedSavings: 40,
				Currency:         "USD",
			},
		},
		TotalSavings: 160,
		Currency:     "USD",
	}

	withoutWarning := &engine.RecommendationsResult{
		Recommendations: []engine.Recommendation{
			{
				ResourceID:       "i-1",
				Type:             "RIGHTSIZE",
				Description:      "Downsize instance",
				EstimatedSavings: 40,
				Currency:         "USD",
			},
		},
		TotalSavings: 40,
		Currency:     "USD",
	}

	t.Run("JSON includes support_warning when set and omits when empty", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		require.NoError(t, renderRecommendationsJSON(&buf, withWarning, nil))

		var out struct {
			Recommendations []map[string]any `json:"recommendations"`
		}
		require.NoError(t, json.Unmarshal(buf.Bytes(), &out))
		require.Len(t, out.Recommendations, 2)
		assert.Equal(t, warningText, out.Recommendations[0]["support_warning"])
		_, hasWarning := out.Recommendations[1]["support_warning"]
		assert.False(t, hasWarning)
	})

	t.Run("NDJSON includes support_warning when set and omits when empty", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		require.NoError(t, renderRecommendationsNDJSON(&buf, withWarning, nil))

		lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
		require.Len(t, lines, 3)

		var first, second map[string]any
		require.NoError(t, json.Unmarshal([]byte(lines[1]), &first))
		require.NoError(t, json.Unmarshal([]byte(lines[2]), &second))
		assert.Equal(t, warningText, first["support_warning"])
		_, hasWarning := second["support_warning"]
		assert.False(t, hasWarning)
	})

	t.Run("table shows WARNING column only when warnings exist", func(t *testing.T) {
		t.Parallel()
		var bufWith bytes.Buffer
		require.NoError(t, renderRecommendationsTableWithVerbose(&bufWith, withWarning, true))
		assert.Contains(t, bufWith.String(), "WARNING")
		assert.Contains(t, bufWith.String(), warningText)

		var bufWithout bytes.Buffer
		require.NoError(t, renderRecommendationsTableWithVerbose(&bufWithout, withoutWarning, true))
		assert.NotContains(t, bufWithout.String(), "WARNING")
	})
}
