// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	overviewOwnARN       = "arn:aws:ec2:us-east-1:123456789012:instance/i-web"
	overviewInstanceURN  = "urn:pulumi:dev::shop::aws:ec2/instance:Instance::web"
	overviewInstanceType = "aws:ec2/instance:Instance"
	overviewPluginReason = "non-EC2 resource-level cost requires an ARN; use aws:account or aws:service for explicit totals"
)

func TestOverviewJSONOmitsStampedARN(t *testing.T) {
	t.Parallel()

	row := OverviewRow{
		URN:        overviewInstanceURN,
		Type:       overviewInstanceType,
		ResourceID: "i-web",
		Status:     StatusActive,
		Properties: map[string]any{
			"arn":             overviewOwnARN,
			"instanceType":    "t3.micro",
			"publicIp":        "54.1.2.3",
			PropertyPulumiARN: overviewOwnARN,
		},
	}
	withoutARN := maps.Clone(row.Properties)
	delete(withoutARN, PropertyPulumiARN)
	assert.True(t, establishedAWSRegion(row.Properties))
	assert.Equal(t, establishedAWSRegion(withoutARN), establishedAWSRegion(row.Properties))

	var ndjson bytes.Buffer
	require.NoError(t, RenderOverviewAsNDJSON(&ndjson, ComputeOverviewResult([]OverviewRow{row}, 1)))
	assert.NotContains(t, ndjson.String(), `"pulumi:arn"`)
	assert.Contains(t, ndjson.String(), `"publicIp"`)
	assert.Contains(t, ndjson.String(), `"arn"`)

	page, err := json.Marshal(ComputeOverviewResult([]OverviewRow{row}, 1).Rows[0])
	require.NoError(t, err)
	assert.NotContains(t, string(page), `"pulumi:arn"`)
	assert.Contains(t, string(page), `"publicIp"`)
}

func TestOverviewStateEstimateWarning(t *testing.T) {
	t.Parallel()

	t.Run("plugin refusal keeps the estimate and its reason", func(t *testing.T) {
		t.Parallel()
		row := enrichEstimate(t, &CostResultWithErrors{
			Results: []CostResult{{TotalCost: 3.05, Currency: "USD", Adapter: adapterEstimate}},
			Errors:  []ErrorDetail{{Error: pluginRefusal(overviewPluginReason)}},
		})
		assert.Nil(t, row.Error)
		assert.Equal(t, []OverviewWarning{WarnEstimate}, row.Warnings)
		require.NotNil(t, row.ActualCost)
		assert.InDelta(t, 3.05, row.ActualCost.MTDCost, 0.001)

		var ndjson bytes.Buffer
		require.NoError(t, RenderOverviewAsNDJSON(&ndjson, ComputeOverviewResult([]OverviewRow{row}, 1)))
		var decoded struct {
			Warnings       []string `json:"warnings"`
			EstimateReason string   `json:"estimateReason"`
		}
		require.NoError(t, json.Unmarshal(ndjson.Bytes(), &decoded))
		assert.Equal(t, []string{"estimate"}, decoded.Warnings)
		assert.Equal(t, overviewPluginReason, decoded.EstimateReason)
		assert.NotContains(t, ndjson.String(), "plugin call failed")
		assert.NotContains(t, ndjson.String(), "InvalidArgument")

		var table bytes.Buffer
		require.NoError(t, RenderOverviewAsTable(&table, ComputeOverviewResult([]OverviewRow{row}, 1), StackContext{}))
		assert.Contains(t, table.String(), "estimate")

		rows := []OverviewRow{row}
		ApplyChangesToRows(rows, map[string]ResourceStatus{row.URN: StatusUpdating})
		assert.Equal(t, StatusUpdating, rows[0].Status)
		assert.Equal(t, []OverviewWarning{WarnEstimate}, rows[0].Warnings)
	})

	t.Run("state estimate without a plugin error", func(t *testing.T) {
		t.Parallel()
		row := enrichEstimate(t, &CostResultWithErrors{
			Results: []CostResult{{TotalCost: 1.25, Currency: "USD", Adapter: adapterEstimate}},
		})
		assert.Nil(t, row.Error)
		assert.Equal(t, []OverviewWarning{WarnEstimate}, row.Warnings)
		var ndjson bytes.Buffer
		require.NoError(t, RenderOverviewAsNDJSON(&ndjson, ComputeOverviewResult([]OverviewRow{row}, 1)))
		assert.NotContains(t, ndjson.String(), "estimateReason")
		assert.Contains(t, ndjson.String(), `"warnings":["estimate"]`)
	})

	t.Run("billed result has no estimate warning", func(t *testing.T) {
		t.Parallel()
		row := enrichEstimate(t, &CostResultWithErrors{
			Results: []CostResult{{TotalCost: 2.78, Currency: "USD", Adapter: "aws-ce"}},
		})
		assert.NotContains(t, row.Warnings, WarnEstimate)
		var ndjson bytes.Buffer
		require.NoError(t, RenderOverviewAsNDJSON(&ndjson, ComputeOverviewResult([]OverviewRow{row}, 1)))
		assert.NotContains(t, ndjson.String(), "estimateReason")
		assert.NotContains(t, ndjson.String(), `"estimate"`)
	})

	t.Run("a fetch error is listed before the estimate", func(t *testing.T) {
		t.Parallel()
		row := OverviewRow{Error: &OverviewRowError{}, actualFromEstimate: true}
		deriveWarnings(&row)
		assert.Equal(t, []OverviewWarning{WarnError, WarnEstimate}, row.Warnings)
	})

	t.Run("refused resource with no cost is not an error", func(t *testing.T) {
		t.Parallel()
		row := enrichEstimate(t, &CostResultWithErrors{
			Errors: []ErrorDetail{{Error: pluginRefusal(overviewPluginReason)}},
		})
		assert.Nil(t, row.Error)
		assert.Nil(t, row.ActualCost)
		assert.NotContains(t, row.Warnings, WarnEstimate)
		assert.NotContains(t, row.Warnings, WarnError)
	})
}

func TestOverviewCalculatedActualWarning(t *testing.T) {
	t.Parallel()

	t.Run("a calculated bill is marked calc and keeps its amounts", func(t *testing.T) {
		t.Parallel()
		row := enrichEstimate(t, &CostResultWithErrors{
			Results: []CostResult{{
				TotalCost:      3.2622,
				BilledCost:     2.7456,
				CalculatedCost: 0.5166,
				BilledThrough:  "2026-12-14",
				Currency:       "USD",
				Adapter:        "aws-ce",
			}},
		})
		assert.Nil(t, row.Error)
		assert.False(t, row.actualFromEstimate)
		assert.Empty(t, row.EstimateReason)
		assert.Equal(t, []OverviewWarning{WarnCalculated}, row.Warnings)
		require.NotNil(t, row.ActualCost)
		assert.InDelta(t, 3.2622, row.ActualCost.MTDCost, 0.0001)
		assert.InDelta(t, 2.7456, row.ActualCost.BilledCost, 0.0001)
		assert.InDelta(t, 0.5166, row.ActualCost.CalculatedCost, 0.0001)
		assert.Equal(t, "2026-12-14", row.ActualCost.BilledThrough)

		rows := []OverviewRow{row}
		ApplyChangesToRows(rows, map[string]ResourceStatus{row.URN: StatusUpdating})
		assert.Equal(t, []OverviewWarning{WarnCalculated}, rows[0].Warnings)
		assert.NotContains(t, rows[0].Warnings, WarnEstimate)

		var ndjson bytes.Buffer
		require.NoError(t, RenderOverviewAsNDJSON(&ndjson, ComputeOverviewResult([]OverviewRow{row}, 1)))
		assert.Contains(t, ndjson.String(), `"calc"`)
		assert.Contains(t, ndjson.String(), `"billedCost"`)
		assert.Contains(t, ndjson.String(), `"calculatedCost"`)
		assert.Contains(t, ndjson.String(), `"billedThrough":"2026-12-14"`)
		assert.NotContains(t, ndjson.String(), "estimateReason")
	})

	t.Run("a posted amount with nothing calculated has no calc warning", func(t *testing.T) {
		t.Parallel()
		row := enrichEstimate(t, &CostResultWithErrors{
			Results: []CostResult{{
				TotalCost:  2.7456,
				BilledCost: 2.7456,
				Currency:   "USD",
				Adapter:    "aws-ce",
			}},
		})
		assert.NotContains(t, row.Warnings, WarnCalculated)
		assert.NotContains(t, row.Warnings, WarnEstimate)
	})

	t.Run("calc is listed before estimate", func(t *testing.T) {
		t.Parallel()
		row := OverviewRow{
			Error:              &OverviewRowError{},
			actualFromEstimate: true,
			ActualCost:         &ActualCostData{CalculatedCost: 0.5, BilledThrough: "2026-12-14"},
		}
		deriveWarnings(&row)
		assert.Equal(t, []OverviewWarning{WarnError, WarnCalculated, WarnEstimate}, row.Warnings)
	})
}

func TestOverviewPluginEstimateWarning(t *testing.T) {
	t.Parallel()

	t.Run("plugin-estimated row gets estimate warning, reason, estimatedCost, and drift", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
		row := OverviewRow{
			URN:        overviewInstanceURN,
			Type:       overviewInstanceType,
			ResourceID: "i-web",
			Status:     StatusActive,
			Properties: map[string]any{"instanceType": "t3.micro"},
		}
		eng := &mockEnricher{
			actualResult: &CostResultWithErrors{
				Results: []CostResult{{
					TotalCost:       6.0,
					EstimatedCost:   6.0,
					PluginEstimated: true,
					Currency:        "USD",
					Adapter:         "aws-public",
				}},
			},
			projectedResult: &CostResultWithErrors{
				Results: []CostResult{{Monthly: 9.27, Currency: "USD"}},
			},
		}
		// 10 elapsed days in a 30-day month: extrapolated = 18.0 vs projected = 9.27 (>10% drift).
		enrichOverviewRow(context.Background(), &row, eng, DateRange{Start: start, End: start.Add(10 * 24 * time.Hour)})

		assert.Nil(t, row.Error)
		require.NotNil(t, row.CostDrift)
		assert.True(t, row.CostDrift.IsWarning)
		assert.Equal(t, []OverviewWarning{WarnDrift, WarnEstimate}, row.Warnings)
		assert.Equal(t, notePluginEstimate, row.EstimateReason)
		require.NotNil(t, row.ActualCost)
		assert.InDelta(t, 6.0, row.ActualCost.MTDCost, 1e-9)
		assert.InDelta(t, 6.0, row.ActualCost.EstimatedCost, 1e-9)
		assert.Zero(t, row.ActualCost.BilledCost)

		var ndjson bytes.Buffer
		require.NoError(t, RenderOverviewAsNDJSON(&ndjson, ComputeOverviewResult([]OverviewRow{row}, 10)))
		var decoded struct {
			Warnings       []string `json:"warnings"`
			EstimateReason string   `json:"estimateReason"`
			ActualCost     struct {
				MTDCost       float64 `json:"mtdCost"`
				EstimatedCost float64 `json:"estimatedCost"`
				BilledCost    float64 `json:"billedCost"`
			} `json:"actualCost"`
		}
		require.NoError(t, json.Unmarshal(ndjson.Bytes(), &decoded))
		assert.Equal(t, []string{"drift", "estimate"}, decoded.Warnings)
		assert.Equal(t, notePluginEstimate, decoded.EstimateReason)
		assert.InDelta(t, 6.0, decoded.ActualCost.EstimatedCost, 1e-9)
		assert.Zero(t, decoded.ActualCost.BilledCost)

		var table bytes.Buffer
		require.NoError(t, RenderOverviewAsTable(&table, ComputeOverviewResult([]OverviewRow{row}, 10), StackContext{}))
		assert.Contains(t, table.String(), "estimate")
	})

	t.Run("zero-dollar plugin estimate without observations still gets estimate mark", func(t *testing.T) {
		t.Parallel()
		row := enrichEstimate(t, &CostResultWithErrors{
			Results: []CostResult{{
				TotalCost:       0,
				EstimatedCost:   0,
				PluginEstimated: true,
				Currency:        "USD",
				Adapter:         "aws-public",
			}},
		})
		assert.Equal(t, []OverviewWarning{WarnEstimate}, row.Warnings)
		assert.Equal(t, notePluginEstimate, row.EstimateReason)
	})

	t.Run("mixed billed and estimated days report both parts adding up to total", func(t *testing.T) {
		t.Parallel()
		row := enrichEstimate(t, &CostResultWithErrors{
			Results: []CostResult{{
				TotalCost:       5.25,
				BilledCost:      3.50,
				EstimatedCost:   1.75,
				PluginEstimated: true,
				Currency:        "USD",
				Adapter:         "aws-ce",
			}},
		})
		assert.Equal(t, []OverviewWarning{WarnEstimate}, row.Warnings)
		assert.Equal(t, notePluginEstimate, row.EstimateReason)
		require.NotNil(t, row.ActualCost)
		assert.InDelta(t, 3.50, row.ActualCost.BilledCost, 1e-9)
		assert.InDelta(t, 1.75, row.ActualCost.EstimatedCost, 1e-9)
		assert.InDelta(t, row.ActualCost.MTDCost, row.ActualCost.BilledCost+row.ActualCost.EstimatedCost, 1e-9)

		var ndjson bytes.Buffer
		require.NoError(t, RenderOverviewAsNDJSON(&ndjson, ComputeOverviewResult([]OverviewRow{row}, 1)))
		assert.Contains(t, ndjson.String(), `"billedCost":3.5`)
		assert.Contains(t, ndjson.String(), `"estimatedCost":1.75`)
		assert.Contains(t, ndjson.String(), `"estimateReason":"`+notePluginEstimate+`"`)
	})

	t.Run("fully billed row has no estimate warning or estimatedCost", func(t *testing.T) {
		t.Parallel()
		row := enrichEstimate(t, &CostResultWithErrors{
			Results: []CostResult{{
				TotalCost:  4.0,
				BilledCost: 4.0,
				Currency:   "USD",
				Adapter:    "aws-ce",
			}},
		})
		assert.NotContains(t, row.Warnings, WarnEstimate)
		assert.Empty(t, row.EstimateReason)
		require.NotNil(t, row.ActualCost)
		assert.Zero(t, row.ActualCost.EstimatedCost)
	})

	t.Run("plugin estimate mark survives cache hit", func(t *testing.T) {
		t.Parallel()
		cached := []CostResult{{
			ResourceType:    overviewInstanceType,
			ResourceID:      overviewInstanceURN,
			Adapter:         "aws-public",
			Currency:        "USD",
			TotalCost:       6.0,
			EstimatedCost:   6.0,
			PluginEstimated: true,
		}}
		start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
		end := start.Add(48 * time.Hour)
		req := ActualCostRequest{
			Resources: []ResourceDescriptor{{
				Type:     overviewInstanceType,
				ID:       overviewInstanceURN,
				Provider: "aws",
				Properties: map[string]any{
					"instanceType":        "t3.micro",
					PropertyPulumiCloudID: "i-web",
					PropertyPulumiURN:     overviewInstanceURN,
				},
			}},
			From: start,
			To:   end,
		}
		mc := newMockCache(true)
		eng := New(nil, nil)
		eng.cache = mc
		prepared := eng.prepareActualRequest(req)
		key := generateActualCostCacheKey(prepared)
		mc.preloadResults(key, cached)

		row := OverviewRow{
			URN:        overviewInstanceURN,
			Type:       overviewInstanceType,
			ResourceID: "i-web",
			Status:     StatusActive,
			Properties: map[string]any{"instanceType": "t3.micro"},
		}
		enrichOverviewRow(context.Background(), &row, eng, DateRange{Start: start, End: end})
		assert.Equal(t, []OverviewWarning{WarnEstimate}, row.Warnings)
		assert.Equal(t, notePluginEstimate, row.EstimateReason)
		require.NotNil(t, row.ActualCost)
		assert.InDelta(t, 6.0, row.ActualCost.EstimatedCost, 1e-9)
	})
}

func enrichEstimate(t *testing.T, actual *CostResultWithErrors) OverviewRow {
	t.Helper()
	row := OverviewRow{
		URN:        overviewInstanceURN,
		Type:       overviewInstanceType,
		ResourceID: "i-web",
		Status:     StatusActive,
		Properties: map[string]any{"instanceType": "t3.micro"},
	}
	eng := &mockEnricher{
		actualResult:    actual,
		projectedResult: &CostResultWithErrors{Results: []CostResult{{Monthly: 9.27, Currency: "USD"}}},
	}
	start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	enrichOverviewRow(context.Background(), &row, eng, DateRange{Start: start, End: start.Add(12 * time.Hour)})
	return row
}

func pluginRefusal(reason string) error {
	return fmt.Errorf("plugin call failed: %w", pluginStatusError(status.Error(codes.InvalidArgument, reason)))
}

func TestPluginEstimateInRenderedJSON(t *testing.T) {
	t.Parallel()

	row := OverviewRow{
		URN: "urn:pulumi:dev::app::aws:ec2/instance:Instance::web", Type: "aws:ec2/instance:Instance",
		Warnings: []OverviewWarning{WarnEstimate}, EstimateReason: notePluginEstimate,
		ActualCost: &ActualCostData{MTDCost: 5.25, BilledCost: 3.5, EstimatedCost: 1.75, Currency: "USD"},
	}
	var overview bytes.Buffer
	require.NoError(t, RenderOverviewAsJSON(
		context.Background(), &overview, ComputeOverviewResult([]OverviewRow{row}, 10), StackContext{}, nil))

	cost := CostResult{
		ResourceID:      "web",
		TotalCost:       5.25,
		BilledCost:      3.5,
		EstimatedCost:   1.75,
		PluginEstimated: true,
		Currency:        "USD",
	}
	var actual, lines bytes.Buffer
	require.NoError(t, RenderActualCostJSON(&actual, []CostResult{cost}, false))
	require.NoError(t, RenderActualCostNDJSON(&lines, []CostResult{cost}, false))

	for name, tc := range map[string]struct {
		out  string
		want []string
	}{
		"overview":      {overview.String(), []string{`"estimatedCost":1.75`, `"billedCost":3.5`, `"warnings":["estimate"]`, `"estimateReason":"` + notePluginEstimate + `"`}},
		"actual json":   {actual.String(), []string{`"estimatedCost":1.75`, `"billedCost":3.5`, `"pluginEstimated":true`}},
		"actual ndjson": {lines.String(), []string{`"estimatedCost":1.75`, `"billedCost":3.5`, `"pluginEstimated":true`}},
	} {
		compact := strings.NewReplacer(" ", "", "\n", "").Replace(tc.out)
		for _, want := range tc.want {
			assert.Contains(t, compact, strings.ReplaceAll(want, " ", ""), name)
		}
	}
}
