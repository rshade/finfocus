// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package config

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseProjectedBasis(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in      string
		want    ProjectedBasis
		wantErr bool
	}{
		{in: "", want: ProjectedBasisList},
		{in: "list", want: ProjectedBasisList},
		{in: " Billed ", want: ProjectedBasisBilled},
		{in: "auto", wantErr: true},
		{in: "bill", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			got, err := ParseProjectedBasis(tt.in)
			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "list or billed")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestCostConfigValidateRejectsUnknownProjectedBasis(t *testing.T) {
	t.Parallel()

	var cfg CostConfig
	require.NoError(t, json.Unmarshal([]byte(`{"projected":{"basis":"auto"}}`), &cfg))
	err := cfg.Validate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "projected.basis")

	require.NoError(t, json.Unmarshal([]byte(`{"projected":{"basis":"billed"}}`), &cfg))
	require.NoError(t, cfg.Validate())
	assert.Equal(t, "billed", cfg.Projected.Basis)
}

func TestKnownSettingsIncludesProjectedBasis(t *testing.T) {
	t.Parallel()

	setting, ok := LookupSetting(KeyProjectedBasis)
	require.True(t, ok)
	assert.Equal(t, KindEnum, setting.Kind)
	assert.Equal(t, []string{"list", "billed"}, setting.Enum)
	assert.Equal(t, "list", defaultValue(KeyProjectedBasis))
}

func TestGetValueReadsProjectedBasis(t *testing.T) {
	t.Parallel()

	cfg := &Config{}
	got, err := cfg.Get(KeyProjectedBasis)
	require.NoError(t, err)
	assert.Equal(t, "list", got)

	cfg.Cost.Projected.Basis = "billed"
	got, err = cfg.Get(KeyProjectedBasis)
	require.NoError(t, err)
	assert.Equal(t, "billed", got)

	_, err = cfg.Get("cost.projected.rate")
	require.ErrorContains(t, err, "unknown cost.projected setting")
}
