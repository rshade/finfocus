// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package config

import (
	"fmt"
	"strings"
)

// ProjectedBasis is what a projected monthly amount is taken from.
type ProjectedBasis string

const (
	// ProjectedBasisList prices every resource from list price. It is the default.
	ProjectedBasisList ProjectedBasis = "list"
	// ProjectedBasisBilled takes an existing, unchanged resource's projection
	// from its complete billed days. Each eligible resource costs one
	// resource-level bill query, so it is opt-in.
	ProjectedBasisBilled ProjectedBasis = "billed"

	// KeyProjectedBasis is the setting every projected surface reads.
	KeyProjectedBasis = "cost.projected.basis"
)

// ProjectedCostConfig holds projected-cost settings.
type ProjectedCostConfig struct {
	// Basis is list or billed. Empty means list. The --basis flag overrides it.
	Basis string `yaml:"basis,omitempty" json:"basis,omitempty"`
}

// ParseProjectedBasis parses a basis name. Empty is list.
func ParseProjectedBasis(value string) (ProjectedBasis, error) {
	switch ProjectedBasis(strings.ToLower(strings.TrimSpace(value))) {
	case "", ProjectedBasisList:
		return ProjectedBasisList, nil
	case ProjectedBasisBilled:
		return ProjectedBasisBilled, nil
	default:
		return "", fmt.Errorf("projected basis %q is not supported: use list or billed", value)
	}
}
