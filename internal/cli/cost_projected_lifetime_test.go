package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/support"
)

func TestCostProjectedLifetimeFlagsAndValidation(t *testing.T) {
	t.Parallel()

	cmd := NewCostProjectedCmd()
	lifetimeFlag := cmd.Flags().Lookup("lifetime")
	require.NotNil(t, lifetimeFlag)
	assert.Equal(t, "false", lifetimeFlag.DefValue)

	horizonFlag := cmd.Flags().Lookup("horizon")
	require.NotNil(t, horizonFlag)
	assert.Equal(t, "36", horizonFlag.DefValue)

	tests := []struct {
		name        string
		params      costProjectedParams
		wantErr     error
		errContains string
	}{
		{
			name: "lifetime disabled allows zero horizon default in struct literal",
			params: costProjectedParams{
				output:      "table",
				utilization: 1.0,
				lifetime:    false,
				horizon:     0,
			},
		},
		{
			name: "lifetime enabled with default horizon",
			params: costProjectedParams{
				output:      "table",
				utilization: 1.0,
				lifetime:    true,
				horizon:     36,
			},
		},
		{
			name: "lifetime enabled with zero horizon rejected",
			params: costProjectedParams{
				output:      "table",
				utilization: 1.0,
				lifetime:    true,
				horizon:     0,
			},
			wantErr:     support.ErrInvalidHorizon,
			errContains: "--horizon: lifetime horizon must be 1 to 120 months",
		},
		{
			name: "lifetime enabled with negative horizon rejected",
			params: costProjectedParams{
				output:      "table",
				utilization: 1.0,
				lifetime:    true,
				horizon:     -12,
			},
			wantErr:     support.ErrInvalidHorizon,
			errContains: "--horizon: lifetime horizon must be 1 to 120 months",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateCostProjectedParams(tc.params)
			if tc.wantErr != nil {
				require.Error(t, err)
				require.ErrorIs(t, err, tc.wantErr)
				assert.Contains(t, err.Error(), tc.errContains)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestApplyLifetime_UnchangedPlanStillNamesTheHorizon(t *testing.T) {
	t.Parallel()

	diff := unchangedProjectedDiff()
	require.NoError(t, applyLifetime(diff, costProjectedParams{horizon: 24}))
	assert.Nil(t, diff.Lifetime)
	require.NoError(t, applyLifetime(diff, costProjectedParams{lifetime: true, horizon: 24}))
	require.NotNil(t, diff.Lifetime)
	assert.Equal(t, 24, diff.Lifetime.HorizonMonths)
}

func TestRenderProjectedDiff_LifetimeOnlyWhenAsked(t *testing.T) {
	t.Parallel()

	for _, output := range []string{"table", "json"} {
		render := func(lifetime bool) string {
			cmd := &cobra.Command{}
			var out bytes.Buffer
			cmd.SetOut(&out)
			params := costProjectedParams{output: output, lifetime: lifetime, horizon: 24}
			require.NoError(t, renderProjectedDiff(cmd, params, &engine.DiffResult{
				Summary: engine.DiffSummary{Currency: "USD"},
				Entries: []engine.DiffEntry{{
					Operation: engine.DiffOperationCreate, ResourceID: "web", Currency: "USD",
					After: &engine.CostResult{ResourceID: "web", Monthly: 10, Currency: "USD"},
				}},
			}))
			return strings.ToLower(out.String())
		}
		assert.NotContains(t, render(false), "lifetime", output)
		assert.Contains(t, render(true), "240", output)
	}
}
