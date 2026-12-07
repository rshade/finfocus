// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"errors"
	"fmt"
	"time"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

// Actual-cost ranks. Lower is better: billed, then unspecified, then
// estimated. The order is the one on ActualCostResult.provenance.
const (
	actualProvenanceBilledRank = iota
	actualProvenanceUnspecifiedRank
	actualProvenanceEstimatedRank
)

// actualProvenanceRank reports how a result ranks against another plugin's
// result for the same resource. An unknown value ranks as unspecified.
func actualProvenanceRank(p CostProvenance) int {
	switch p {
	case CostProvenanceBilled:
		return actualProvenanceBilledRank
	case CostProvenanceUnspecified:
		return actualProvenanceUnspecifiedRank
	case CostProvenanceEstimated:
		return actualProvenanceEstimatedRank
	default:
		return actualProvenanceUnspecifiedRank
	}
}

// isFinalBatchResult reports a batch result that ends the search for its
// resource: a bill, or a pre-flight validation placeholder. The placeholder
// carries no provenance and no price, so ranking it would lose its
// VALIDATION_ERROR row to the generic no-data row.
func isFinalBatchResult(result *CostResult) bool {
	return result.Error != nil || actualProvenanceRank(result.Provenance) == actualProvenanceBilledRank
}

// costProvenanceFromProto maps a plugin's provenance onto the engine value.
// An undefined value becomes unspecified, which ranks between a bill and an
// estimate.
func costProvenanceFromProto(p pbc.CostProvenance) CostProvenance {
	raw := pbc.ActualCostResult{Provenance: p}
	switch pluginsdk.ActualCostProvenance(&raw) {
	case pbc.CostProvenance_COST_PROVENANCE_BILLED:
		return CostProvenanceBilled
	case pbc.CostProvenance_COST_PROVENANCE_ESTIMATED:
		return CostProvenanceEstimated
	case pbc.CostProvenance_COST_PROVENANCE_UNSPECIFIED:
		return CostProvenanceUnspecified
	default:
		return CostProvenanceUnspecified
	}
}

// isNoActualCostData reports a plugin response that carried no rows.
// getActualCostForResource names its error slice errors, so this check lives
// where the errors package is visible.
func isNoActualCostData(err error) bool {
	return errors.Is(err, ErrNoCostData)
}

// keepNoActualCostData records a no-rows response until some plugin answers.
// haveResult drops it, so a later price does not mark the resource failed.
func keepNoActualCostData(
	details []ErrorDetail, resource ResourceDescriptor, pluginName string, err error, haveResult bool,
) []ErrorDetail {
	if haveResult {
		return details
	}
	return append(details, ErrorDetail{
		ResourceType: resource.Type,
		ResourceID:   resource.ID,
		PluginName:   pluginName,
		Error:        fmt.Errorf("plugin call failed: %w", err),
		Timestamp:    time.Now(),
	})
}

// copyActualResult copies a plugin result and its sustainability map, so a
// later ranking step does not share the plugin's map.
func copyActualResult(costResult *CostResult) *CostResult {
	engineResult := *costResult
	if len(costResult.Sustainability) == 0 {
		return &engineResult
	}
	engineResult.Sustainability = make(map[string]SustainabilityMetric, len(costResult.Sustainability))
	for k, v := range costResult.Sustainability {
		engineResult.Sustainability[k] = SustainabilityMetric{
			Value: v.Value,
			Unit:  v.Unit,
		}
	}
	return &engineResult
}
