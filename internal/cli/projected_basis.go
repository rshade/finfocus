// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
)

const (
	projectedBasisFlag     = "basis"
	projectedBasisFlagHelp = "Projected basis: list (default) prices from list price; " +
		"billed projects an existing, unchanged resource from its complete billed days"

	// ownBasisAnnotation marks a --basis flag that chooses something other than
	// the projected basis, as cost compare's does.
	ownBasisAnnotation = "finfocus_own_basis"
)

// addProjectedBasisFlag declares --basis on a command whose projected amounts
// follow the basis choice. It is a local flag: a command without it, such as
// cost anomalies, always projects list price. cost actual declares the same
// flag itself and does not call resolveProjectedBasis: there, list means the
// calculated actual total, and cost.projected.basis does not apply.
func addProjectedBasisFlag(cmd *cobra.Command) {
	cmd.Flags().String(projectedBasisFlag, "", projectedBasisFlagHelp)
}

// resolveProjectedBasis chooses the basis for this command: an explicit
// --basis, then cost.projected.basis, then list. A command that does not
// declare --basis, or that marks it with ownBasisAnnotation, is list whatever
// the config says. An unsupported value is an error, never read as list.
func resolveProjectedBasis(cmd *cobra.Command, cfg *config.Config) (config.ProjectedBasis, error) {
	if cmd == nil {
		return config.ProjectedBasisList, nil
	}
	flag := cmd.Flags().Lookup(projectedBasisFlag)
	if flag == nil {
		return config.ProjectedBasisList, nil
	}
	if _, own := flag.Annotations[ownBasisAnnotation]; own {
		return config.ProjectedBasisList, nil
	}
	if flag.Changed {
		basis, err := config.ParseProjectedBasis(flag.Value.String())
		if err != nil {
			return "", fmt.Errorf("--%s: %w", projectedBasisFlag, err)
		}
		return basis, nil
	}
	if cfg != nil {
		basis, err := config.ParseProjectedBasis(cfg.Cost.Projected.Basis)
		if err != nil {
			return "", fmt.Errorf("%s: %w", config.KeyProjectedBasis, err)
		}
		return basis, nil
	}
	return config.ProjectedBasisList, nil
}

// applyProjectionSettings sets the usage profile and the projected basis on
// an engine that projects costs: `cost projected`, `cost forecast`,
// `overview`, and the dashboard.
func applyProjectionSettings(cmd *cobra.Command, eng *engine.Engine, cfg *config.Config) error {
	if err := applyUsageProfile(cmd, eng, cfg); err != nil {
		return err
	}
	return applyProjectedBasis(cmd, eng, cfg)
}

// validateProjectionSettings rejects an unsupported usage profile or projected
// basis before any work starts.
func validateProjectionSettings(cmd *cobra.Command, cfg *config.Config) error {
	if _, err := resolveUsageProfile(cmd, cfg); err != nil {
		return err
	}
	_, err := resolveProjectedBasis(cmd, cfg)
	return err
}

// applyProjectedBasis sets the resolved basis on an engine.
func applyProjectedBasis(cmd *cobra.Command, eng *engine.Engine, cfg *config.Config) error {
	if eng == nil {
		return nil
	}
	basis, err := resolveProjectedBasis(cmd, cfg)
	if err != nil {
		return err
	}
	eng.WithProjectedBasis(basis)
	return nil
}
