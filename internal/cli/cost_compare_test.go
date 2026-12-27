package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rshade/ax-go"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
)

func TestCostCompare_ValidationExitCodes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		args        []string
		errContains string
	}{
		{
			name:        "missing second stack",
			args:        []string{"dev"},
			errContains: "expected 2 stack names",
		},
		{
			name:        "too many args",
			args:        []string{"dev", "staging", "prod"},
			errContains: "expected 2 stack names",
		},
		{
			name:        "same stack name",
			args:        []string{"dev", "dev"},
			errContains: "with itself",
		},
		{
			name:        "same stack under a qualified name",
			args:        []string{"dev", "org/app/dev"},
			errContains: "with itself",
		},
		{
			name:        "unsupported output format",
			args:        []string{"dev", "prod", "--output", "yaml"},
			errContains: "unsupported output format",
		},
		{
			name:        "unsupported basis",
			args:        []string{"dev", "prod", "--basis", "invalid"},
			errContains: "unsupported basis",
		},
		{
			name:        "negative threshold",
			args:        []string{"dev", "prod", "--threshold", "-5"},
			errContains: "--threshold must be",
		},
		{
			name:        "negative top",
			args:        []string{"dev", "prod", "--top", "-1"},
			errContains: "--top must be",
		},
		{
			name:        "dates without the actual basis",
			args:        []string{"dev", "prod", "--from", "2026-01-01"},
			errContains: "need --basis actual",
		},
		{
			name:        "invalid date range",
			args:        []string{"dev", "prod", "--basis", "actual", "--from", "not-a-date"},
			errContains: "invalid date range",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cmd := NewCostCompareCmd()
			var buf bytes.Buffer
			cmd.SetOut(&buf)
			cmd.SetErr(&buf)
			cmd.SetArgs(tt.args)
			err := cmd.Execute()
			require.Error(t, err)
			var axErr *ax.Error
			require.ErrorAs(t, err, &axErr)
			assert.Equal(t, ax.ExitValidation, axErr.ExitCode())
			assert.Contains(t, axErr.Error(), tt.errContains)
		})
	}
}

//nolint:paralleltest // the command opens the shared stores under FINFOCUS_HOME
func TestCostCompare_RenderFormats(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())

	sampleLoader := func(
		_ context.Context,
		_ *cobra.Command,
		stack string,
		_ costCompareParams,
		_ engine.DateRange,
		_ *config.Config,
		_ *auditContext,
		_ *sharedStores,
	) ([]engine.OverviewRow, error) {
		switch stack {
		case "dev":
			return []engine.OverviewRow{
				{
					URN:           "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
					Type:          "aws:ec2/instance:Instance",
					ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 50, Currency: "USD"},
				},
				{
					URN:  "urn:pulumi:dev::app::aws:iam/role:Role::role",
					Type: "aws:iam/role:Role",
				},
			}, nil
		case "prod":
			return []engine.OverviewRow{
				{
					URN:           "urn:pulumi:prod::app::aws:ec2/instance:Instance::web",
					Type:          "aws:ec2/instance:Instance",
					ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 200, Currency: "USD"},
				},
				{
					URN:           "urn:pulumi:prod::app::aws:rds/instance:Instance::db",
					Type:          "aws:rds/instance:Instance",
					ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 100, Currency: "USD"},
				},
				{
					URN:  "urn:pulumi:prod::app::aws:iam/role:Role::role",
					Type: "aws:iam/role:Role",
				},
			}, nil
		default:
			return nil, errors.New("unexpected stack")
		}
	}

	sampleSource := costCompareSource{
		check: func(context.Context, []string) error { return nil },
		load:  sampleLoader,
	}

	t.Run("table", func(t *testing.T) {
		cmd := &cobra.Command{}
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetContext(context.Background())
		err := runCostCompare(cmd, "dev", "prod", costCompareParams{
			basis:  engine.CompareBasisProjected,
			output: outputFormatTable,
		}, sampleSource)
		require.NoError(t, err)
		text := out.String()
		assert.Contains(t, text, "Stack comparison [app]: dev vs prod (projected)")
		assert.Contains(t, text, "dev: $50.00 USD")
		assert.Contains(t, text, "prod: $300.00 USD")
		assert.Contains(t, text, "Gap: +$250.00 USD")
		assert.Contains(t, text, "Ratio: 6.00x")
		assert.Contains(t, text, "Only in prod (1):\n  aws:rds/instance:Instance::db")
		assert.Contains(t, text, "Unpriced (excluded from gap): 1 total")
	})

	t.Run("json", func(t *testing.T) {
		cmd := &cobra.Command{}
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetContext(context.Background())
		err := runCostCompare(cmd, "dev", "prod", costCompareParams{
			basis:  engine.CompareBasisProjected,
			output: outputFormatJSON,
		}, sampleSource)
		require.NoError(t, err)
		var decoded engine.StackComparison
		require.NoError(t, json.Unmarshal(out.Bytes(), &decoded))
		assert.Equal(t, "app", decoded.Project)
		assert.Equal(t, "dev", decoded.StackA)
		assert.Equal(t, "prod", decoded.StackB)
		require.NotNil(t, decoded.Gap)
		assert.InDelta(t, 250.0, *decoded.Gap, 1e-6)
		assert.Len(t, decoded.Paired, 1)
		assert.Len(t, decoded.OnlyInB, 1)
		assert.Equal(t, 1, decoded.UnpricedTotal)
	})

	t.Run("ndjson", func(t *testing.T) {
		cmd := &cobra.Command{}
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetContext(context.Background())
		err := runCostCompare(cmd, "dev", "prod", costCompareParams{
			basis:  engine.CompareBasisProjected,
			output: outputFormatNDJSON,
		}, sampleSource)
		require.NoError(t, err)
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		require.Len(t, lines, 4) // summary, paired, only_in_b, unpriced
		var kinds []string
		for _, line := range lines {
			var obj map[string]any
			require.NoError(t, json.Unmarshal([]byte(line), &obj))
			kind, _ := obj["kind"].(string)
			kinds = append(kinds, kind)
		}
		assert.Equal(t, []string{"summary", "paired", "only_in_b", "unpriced"}, kinds)
	})
}

// TestCostCompare_BasisThroughTheRootCommand runs the real command tree: the
// cost pre-run also reads a --basis flag, whose values are list and billed.
func TestCostCompare_BasisThroughTheRootCommand(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.tf"), []byte("terraform {}\n"), 0o600))
	t.Chdir(dir)

	for _, basis := range []string{engine.CompareBasisActual, engine.CompareBasisProjected} {
		root := NewRootCmd("test")
		root.SetOut(io.Discard)
		root.SetErr(io.Discard)
		root.SetArgs([]string{"cost", "compare", "dev", "prod", "--basis", basis})
		require.ErrorContains(t, root.Execute(), "needs a Pulumi project", "the basis is accepted")
	}
}

func TestCostCompare_BasisIsNotTheProjectedBasis(t *testing.T) {
	t.Parallel()

	cmd := NewCostCompareCmd()
	require.NoError(t, cmd.Flags().Set("basis", engine.CompareBasisActual))
	cfg := &config.Config{}
	cfg.Cost.Projected.Basis = string(config.ProjectedBasisBilled)
	basis, err := resolveProjectedBasis(cmd, cfg)
	require.NoError(t, err)
	assert.Equal(t, config.ProjectedBasisList, basis)
}

func TestSameStackName(t *testing.T) {
	t.Parallel()

	assert.True(t, sameStackName("dev", "org/app/dev"))
	assert.True(t, sameStackName("org/dev", "org/app/dev"))
	assert.False(t, sameStackName("org/dev", "other/app/dev"))
	assert.False(t, sameStackName("org/dev", "org/app/prod"))
	assert.False(t, sameStackName("dev", "mydev"))
}

func TestCostCompare_ActualUsesOneWindowForBothStacks(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())

	windows := map[string]engine.DateRange{}
	load := func(
		_ context.Context,
		_ *cobra.Command,
		stack string,
		_ costCompareParams,
		window engine.DateRange,
		_ *config.Config,
		_ *auditContext,
		_ *sharedStores,
	) ([]engine.OverviewRow, error) {
		windows[stack] = window
		return []engine.OverviewRow{{
			URN:           "urn:pulumi:" + stack + "::app::t::web",
			Type:          "t",
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 999, Currency: "USD"},
			ActualCost:    &engine.ActualCostData{MTDCost: float64(10 * len(stack)), Currency: "USD"},
		}}, nil
	}

	cmd := &cobra.Command{}
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetContext(t.Context())
	require.NoError(t, runCostCompare(cmd, "dev", "prod", costCompareParams{
		basis: engine.CompareBasisActual, from: "2026-01-01", to: "2026-02-01", output: outputFormatTable,
	}, costCompareSource{check: func(context.Context, []string) error { return nil }, load: load}))

	want, err := resolveOverviewDateRange("2026-01-01", "2026-02-01", time.Now())
	require.NoError(t, err)
	assert.Equal(t, map[string]engine.DateRange{"dev": want, "prod": want}, windows)
	assert.Contains(t, out.String(),
		"Window: "+want.Start.Format(time.RFC3339)+" -> "+want.End.Format(time.RFC3339))
	assert.Contains(t, out.String(), "dev: $30.00 USD  |  prod: $40.00 USD  |  Gap: +$10.00 USD")
}

func TestCostCompare_RejectsATerraformRoot(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.tf"), []byte("terraform {}\n"), 0o600))
	t.Chdir(dir)

	cmd := NewCostCompareCmd()
	cmd.SilenceUsage = true
	cmd.SetArgs([]string{"dev", "prod"})
	err := cmd.Execute()
	var axErr *ax.Error
	require.ErrorAs(t, err, &axErr)
	assert.Equal(t, ax.ExitValidation, axErr.ExitCode())
	assert.Contains(t, err.Error(), "needs a Pulumi project")
}

func TestCostCompare_ExplainsTheEstimateMark(t *testing.T) {
	t.Parallel()

	comparison := engine.StackComparison{
		StackA: "dev", StackB: "prod", EstimateNote: "* includes an estimate",
		PairedTotal: 1,
		Paired: []engine.ComparePairedRow{{
			Key: "web", CostA: 10, CostADisplay: "$10.00*", EstimatedA: true, CostB: 30, CostBDisplay: "$30.00",
		}},
	}
	var table, lines bytes.Buffer
	require.NoError(t, writeCostCompareTable(&table, comparison))
	assert.Regexp(t, `web .*\$10\.00\* .*\$30\.00 `, table.String())
	assert.Contains(t, table.String(), "* includes an estimate")
	require.NoError(t, writeCostCompareNDJSON(&lines, comparison))
	assert.Contains(t, lines.String(), `"estimateNote":"* includes an estimate"`)
	assert.Contains(t, lines.String(), `"estimatedA":true`)
	assert.NotContains(t, lines.String(), `"estimatedB"`)
	table.Reset()
	require.NoError(t, writeCostCompareTable(&table, engine.StackComparison{StackA: "dev", StackB: "prod"}))
	assert.NotContains(t, table.String(), "*")
}
