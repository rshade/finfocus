// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package proto

import (
	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

// Provenance ranks. Lower is better, and none is worse than every real rank
// so the first row always wins.
const (
	provenanceRankBilled = iota
	provenanceRankUnspecified
	provenanceRankEstimated
	provenanceRankNone
)

// bestActualProvenance is the most authoritative provenance in one plugin
// response. A bill outranks an unset value, which outranks an estimate. A
// response that mixes billed rows with an estimate for the current day ranks
// as billed, because the bill is present. The summed total still includes
// every row. An empty list is unspecified.
func bestActualProvenance(results []*pbc.ActualCostResult) pbc.CostProvenance {
	best := pbc.CostProvenance_COST_PROVENANCE_UNSPECIFIED
	bestRank := provenanceRankNone
	for _, result := range results {
		p := pluginsdk.ActualCostProvenance(result)
		rank := provenanceRank(p)
		if rank < bestRank {
			best = p
			bestRank = rank
		}
	}
	return best
}

// provenanceRank maps a plugin provenance onto the host's order. An unknown
// value ranks as unspecified.
func provenanceRank(p pbc.CostProvenance) int {
	switch p {
	case pbc.CostProvenance_COST_PROVENANCE_BILLED:
		return provenanceRankBilled
	case pbc.CostProvenance_COST_PROVENANCE_UNSPECIFIED:
		return provenanceRankUnspecified
	case pbc.CostProvenance_COST_PROVENANCE_ESTIMATED:
		return provenanceRankEstimated
	default:
		return provenanceRankUnspecified
	}
}

// MarkedCosts adds up a response by what the plugin marked each bucket. It
// covers buckets with no timestamp or several days, which count in the total
// but never become an observation.
type MarkedCosts struct {
	Billed       float64
	Estimated    float64
	HasEstimated bool
	// HasUndated reports a cost that is in the total and in no observation, so
	// the observations are not the whole cost of their days.
	HasUndated bool
}

func markedCosts(results []*pbc.ActualCostResult) MarkedCosts {
	var marked MarkedCosts
	for _, result := range results {
		if result.GetCost() != 0 && !isDayBucket(result) {
			marked.HasUndated = true
		}
		switch pluginsdk.ActualCostProvenance(result) {
		case pbc.CostProvenance_COST_PROVENANCE_BILLED:
			marked.Billed += result.GetCost()
		case pbc.CostProvenance_COST_PROVENANCE_ESTIMATED:
			marked.Estimated += result.GetCost()
			marked.HasEstimated = true
		case pbc.CostProvenance_COST_PROVENANCE_UNSPECIFIED:
		}
	}
	return marked
}
