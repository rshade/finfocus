package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/support"
)

func TestRenderEstimateResultSupportTransition(t *testing.T) {
	t.Parallel()
	nextDate := time.Date(2029, 3, 1, 0, 0, 0, 0, time.UTC)
	saving := -30.0

	withTransition := &engine.EstimateResult{
		Resource: &engine.ResourceDescriptor{
			Provider: "aws",
			Type:     "aws:rds/instance:Instance",
			ID:       "app-db",
		},
		Baseline:    &engine.CostResult{Monthly: 130, Currency: "USD"},
		Modified:    &engine.CostResult{Monthly: 100, Currency: "USD"},
		TotalChange: saving,
		Deltas: []engine.CostDelta{
			{Property: "engineVersion", OriginalValue: "13", NewValue: "16", CostChange: saving},
		},
		SupportTransition: &support.Transition{
			BeforePhase:  "extended",
			AfterPhase:   "standard",
			AfterNext:    &nextDate,
			MonthlyDelta: &saving,
			Currency:     "USD",
			PhaseChanged: true,
		},
	}

	withoutTransition := &engine.EstimateResult{
		Resource: &engine.ResourceDescriptor{
			Provider: "aws",
			Type:     "aws:rds/instance:Instance",
			ID:       "app-db",
		},
		Baseline:    &engine.CostResult{Monthly: 130, Currency: "USD"},
		Modified:    &engine.CostResult{Monthly: 100, Currency: "USD"},
		TotalChange: saving,
		Deltas: []engine.CostDelta{
			{Property: "engineVersion", OriginalValue: "13", NewValue: "16", CostChange: saving},
		},
	}

	cases := []struct {
		name           string
		result         *engine.EstimateResult
		wantLine       string
		wantJSONHasKey bool
	}{
		{
			name:           "extended to standard upgrade includes summary line and json field",
			result:         withTransition,
			wantLine:       "Support: extended → standard, saves $30.00/month (next change 2029-03-01)",
			wantJSONHasKey: true,
		},
		{
			name:           "absent lifecycle omits summary line and json field",
			result:         withoutTransition,
			wantLine:       "",
			wantJSONHasKey: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var tableBuf bytes.Buffer
			require.NoError(t, renderEstimateResultTable(&tableBuf, tc.result))
			if tc.wantLine != "" {
				assert.Contains(t, tableBuf.String(), tc.wantLine)
			} else {
				assert.NotContains(t, tableBuf.String(), "Support:")
			}

			var multiBuf bytes.Buffer
			require.NoError(t, renderMultipleEstimateResultsTable(&multiBuf, []*engine.EstimateResult{tc.result}))
			if tc.wantLine != "" {
				assert.Contains(t, multiBuf.String(), "    "+tc.wantLine)
			} else {
				assert.NotContains(t, multiBuf.String(), "Support:")
			}

			var jsonBuf bytes.Buffer
			require.NoError(t, renderEstimateResultJSON(&jsonBuf, tc.result))
			var decoded map[string]any
			require.NoError(t, json.Unmarshal(jsonBuf.Bytes(), &decoded))
			_, hasKey := decoded["supportTransition"]
			assert.Equal(t, tc.wantJSONHasKey, hasKey)

			var ndjsonBuf bytes.Buffer
			require.NoError(t, renderEstimateResultNDJSON(&ndjsonBuf, tc.result))
			assert.Equal(t, tc.wantJSONHasKey, strings.Contains(ndjsonBuf.String(), `"supportTransition":{`))
		})
	}
}
