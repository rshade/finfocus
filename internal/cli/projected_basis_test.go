// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package cli

import (
	"context"
	"testing"

	"github.com/rshade/ax-go/axtest"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
)

func TestResolveProjectedBasis(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		declared bool
		args     []string
		saved    string
		want     config.ProjectedBasis
		wantErr  string
	}{
		{
			name:  "no flag declared stays list whatever the config says",
			saved: "billed",
			want:  config.ProjectedBasisList,
		},
		{name: "config applies", declared: true, saved: "billed", want: config.ProjectedBasisBilled},
		{name: "flag overrides config", declared: true, args: []string{"--basis=list"}, saved: "billed",
			want: config.ProjectedBasisList},
		{name: "default is list", declared: true, want: config.ProjectedBasisList},
		{name: "unknown flag value is an error", declared: true, args: []string{"--basis=bill"},
			wantErr: "use list or billed"},
		{name: "unknown saved value is an error", declared: true, saved: "actual", wantErr: "use list or billed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cmd := &cobra.Command{Use: "projected"}
			if tt.declared {
				addProjectedBasisFlag(cmd)
			}
			require.NoError(t, cmd.ParseFlags(tt.args))
			cfg := &config.Config{}
			cfg.Cost.Projected.Basis = tt.saved
			got, err := resolveProjectedBasis(cmd, cfg)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestApplyProjectedBasis(t *testing.T) {
	t.Parallel()

	cmd := &cobra.Command{Use: "projected"}
	addProjectedBasisFlag(cmd)
	require.NoError(t, cmd.ParseFlags([]string{"--basis", "billed"}))
	eng := engine.New(nil, nil)
	require.NoError(t, applyProjectedBasis(cmd, eng, &config.Config{}))
	assert.Equal(t, config.ProjectedBasisBilled, eng.ProjectedBasis())
	require.NoError(t, applyProjectedBasis(cmd, nil, &config.Config{}))
}

// A bad --basis is the user's input: exit 2, before any plan or state is read.
func TestProjectedBasisFlagRejectedBeforeStateLoads(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	t.Chdir(t.TempDir())
	config.ResetGlobalConfigForTest()
	t.Cleanup(config.ResetGlobalConfigForTest)

	for _, args := range [][]string{
		{"cost", "projected", "--pulumi-json", "missing.json", "--basis", "bogus"},
		{"cost", "forecast", "--pulumi-json", "missing.json", "--basis", "bogus"},
		{"overview", "--pulumi-state", "missing.json", "--basis", "bogus"},
	} {
		result := axtest.Run(context.Background(), t, NewRootCmd("test"), args)
		assert.Equal(t, 2, result.ExitCode, args)
		assert.Contains(t, string(result.Stderr), "use list or billed", args)
		assert.NotContains(t, string(result.Stderr), "missing.json", args)
	}

	result := axtest.Run(
		context.Background(),
		t,
		NewRootCmd("test"),
		[]string{"cost", "anomalies", "--basis", "billed"},
	)
	assert.NotEqual(t, 0, result.ExitCode)
	assert.Contains(t, string(result.Stderr), "unknown flag: --basis", "anomalies always projects list price")
}

// cost actual declares --basis and must not read cost.projected.basis.
// The singleton is process-wide, so this test stays sequential.
func TestActualBilledOnlyIgnoresProjectedConfig(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	config.ResetGlobalConfigForTest()
	t.Cleanup(config.ResetGlobalConfigForTest)
	cfg := &config.Config{}
	cfg.Cost.Projected.Basis = string(config.ProjectedBasisBilled)
	config.SetGlobalConfig(cfg)

	absent := NewCostActualCmd()
	got, err := actualBilledOnly(absent)
	require.NoError(t, err)
	assert.False(t, got)

	listed := NewCostActualCmd()
	require.NoError(t, listed.ParseFlags([]string{"--basis", "list"}))
	got, err = actualBilledOnly(listed)
	require.NoError(t, err)
	assert.False(t, got)

	billed := NewCostActualCmd()
	require.NoError(t, billed.ParseFlags([]string{"--basis", "billed"}))
	got, err = actualBilledOnly(billed)
	require.NoError(t, err)
	assert.True(t, got)

	bad := NewCostActualCmd()
	require.NoError(t, bad.ParseFlags([]string{"--basis", "nope"}))
	_, err = actualBilledOnly(bad)
	require.ErrorContains(t, err, "use list or billed")
}
