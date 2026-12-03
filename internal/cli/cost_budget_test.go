package cli

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/rshade/ax-go"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
)

// T037: Unit test for warning log when exit_code: 0 and threshold exceeded.
func TestCheckBudgetExit_WarningOnlyMode(t *testing.T) {
	t.Parallel()

	// Create a test command to capture output
	cmd := &cobra.Command{}
	var errBuf bytes.Buffer
	cmd.SetErr(&errBuf)

	// Create budget status with warning-only mode (exit_code: 0)
	status := &engine.BudgetStatus{
		Budget: config.BudgetConfig{
			Amount:          1000.0,
			Currency:        "USD",
			ExitOnThreshold: true,
			ExitCode:        0, // Warning-only mode
		},
		Alerts: []engine.ThresholdStatus{
			{Threshold: 80.0, Status: engine.ThresholdStatusExceeded},
		},
	}

	// checkBudgetExit should return nil (no exit) but log a warning
	err := checkBudgetExit(cmd, status, nil)

	// Should not return an error (no exit)
	require.NoError(t, err, "warning-only mode should not return an error")

	// Should have logged a warning to stderr
	assert.Contains(t, errBuf.String(), "WARNING:")
	assert.Contains(t, errBuf.String(), "budget threshold exceeded")
}

// T036: Unit test for exit_code: 0 with exit_on_threshold: true returns exit 0.
func TestBudgetStatus_ExitCode_WarningOnly(t *testing.T) {
	t.Parallel()

	status := &engine.BudgetStatus{
		Budget: config.BudgetConfig{
			Amount:          1000.0,
			Currency:        "USD",
			ExitOnThreshold: true,
			ExitCode:        0, // Warning-only mode
		},
		Alerts: []engine.ThresholdStatus{
			{Threshold: 80.0, Status: engine.ThresholdStatusExceeded},
		},
	}

	// ShouldExit should return true (threshold is exceeded and exit is enabled)
	assert.True(t, status.ShouldExit())

	// GetExitCode should return 0 (warning-only mode)
	assert.Equal(t, 0, status.GetExitCode())
}

// T038: Integration test for warning-only mode (tested at CLI level).
func TestCheckBudgetExit_WarningOnlyNoExitError(t *testing.T) {
	t.Parallel()

	cmd := &cobra.Command{}
	var errBuf bytes.Buffer
	cmd.SetErr(&errBuf)

	status := &engine.BudgetStatus{
		Budget: config.BudgetConfig{
			Amount:          1000.0,
			Currency:        "USD",
			ExitOnThreshold: true,
			ExitCode:        0, // Warning-only mode
		},
		CurrentSpend: 1500.0,
		Percentage:   150.0,
		Alerts: []engine.ThresholdStatus{
			{Threshold: 100.0, Status: engine.ThresholdStatusExceeded},
		},
	}

	err := checkBudgetExit(cmd, status, nil)

	// Warning-only mode should NOT return a BudgetExitError
	require.NoError(t, err)

	// But should log the warning
	warningOutput := errBuf.String()
	assert.Contains(t, warningOutput, "WARNING:")
}

// Test checkBudgetExit returns BudgetExitError for non-zero exit codes.
func TestCheckBudgetExit_ReturnsExitError(t *testing.T) {
	t.Parallel()

	cmd := &cobra.Command{}
	var errBuf bytes.Buffer
	cmd.SetErr(&errBuf)

	status := &engine.BudgetStatus{
		Budget: config.BudgetConfig{
			Amount:          1000.0,
			Currency:        "USD",
			ExitOnThreshold: true,
			ExitCode:        2,
		},
		Alerts: []engine.ThresholdStatus{
			{Threshold: 80.0, Status: engine.ThresholdStatusExceeded},
		},
	}

	err := checkBudgetExit(cmd, status, nil)

	require.Error(t, err)
	var budgetErr *BudgetExitError
	require.ErrorAs(t, err, &budgetErr, "error should be *BudgetExitError")
	assert.Equal(t, 2, budgetErr.ExitCode)
	assert.Contains(t, budgetErr.Reason, "budget threshold exceeded")
}

// Test checkBudgetExit returns nil when no budget status.
func TestCheckBudgetExit_NilStatus(t *testing.T) {
	t.Parallel()

	cmd := &cobra.Command{}

	err := checkBudgetExit(cmd, nil, nil)

	assert.NoError(t, err, "nil status should return nil")
}

// Test checkBudgetExit returns nil when exit is disabled.
func TestCheckBudgetExit_ExitDisabled(t *testing.T) {
	t.Parallel()

	cmd := &cobra.Command{}

	status := &engine.BudgetStatus{
		Budget: config.BudgetConfig{
			Amount:          1000.0,
			Currency:        "USD",
			ExitOnThreshold: false, // Disabled
			ExitCode:        2,
		},
		Alerts: []engine.ThresholdStatus{
			{Threshold: 80.0, Status: engine.ThresholdStatusExceeded},
		},
	}

	err := checkBudgetExit(cmd, status, nil)

	assert.NoError(t, err, "disabled exit should return nil")
}

// Test checkBudgetExit returns nil when no thresholds exceeded.
func TestCheckBudgetExit_NoExceeded(t *testing.T) {
	t.Parallel()

	cmd := &cobra.Command{}

	status := &engine.BudgetStatus{
		Budget: config.BudgetConfig{
			Amount:          1000.0,
			Currency:        "USD",
			ExitOnThreshold: true,
			ExitCode:        2,
		},
		Alerts: []engine.ThresholdStatus{
			{Threshold: 80.0, Status: engine.ThresholdStatusOK},
		},
	}

	err := checkBudgetExit(cmd, status, nil)

	assert.NoError(t, err, "no exceeded thresholds should return nil")
}

// T020a/T027a: Test checkBudgetExit returns exit code 1 for evaluation errors (FR-009).
func TestCheckBudgetExit_EvaluationError(t *testing.T) {
	t.Parallel()

	cmd := &cobra.Command{}
	var errBuf bytes.Buffer
	cmd.SetErr(&errBuf)

	// Evaluation error should return exit code 1 regardless of configuration
	evalErr := engine.ErrCurrencyMismatch

	err := checkBudgetExit(cmd, nil, evalErr)

	require.Error(t, err)
	var budgetErr *BudgetExitError
	require.ErrorAs(t, err, &budgetErr, "error should be *BudgetExitError")
	assert.Equal(t, engine.ExitCodeBudgetEvaluationError, budgetErr.ExitCode)
	assert.Equal(t, 1, budgetErr.ExitCode, "evaluation error should return exit code 1")
	assert.Contains(t, budgetErr.Reason, "budget evaluation failed")
}

// T040: ExitReason indicates warning-only mode.
func TestBudgetStatus_ExitReason_WarningOnly(t *testing.T) {
	t.Parallel()

	status := &engine.BudgetStatus{
		Budget: config.BudgetConfig{
			Amount:          1000.0,
			Currency:        "USD",
			ExitOnThreshold: true,
			ExitCode:        0, // Warning-only mode
		},
		Alerts: []engine.ThresholdStatus{
			{Threshold: 100.0, Status: engine.ThresholdStatusExceeded},
		},
	}

	reason := status.ExitReason()
	assert.Contains(t, reason, "warning only")
	assert.Contains(t, reason, "exit code 0")
}

// T041: Unit test for --exit-on-threshold flag parsing.
//
//nolint:paralleltest // opens the default BoltDB file under ~/.finfocus, which is locked per process and shared by every test (via newCostCmd)
func TestCostCmd_ExitOnThresholdFlag(t *testing.T) {
	// Create a fresh cost command
	cmd := newCostCmd()

	// Parse the --exit-on-threshold flag
	err := cmd.ParseFlags([]string{"--exit-on-threshold"})
	require.NoError(t, err)

	// Verify the flag was parsed correctly
	exitOnThreshold, err := cmd.Flags().GetBool("exit-on-threshold")
	require.NoError(t, err)
	assert.True(t, exitOnThreshold, "--exit-on-threshold should be true when set")

	// Verify the flag was marked as changed
	assert.True(t, cmd.Flags().Changed("exit-on-threshold"))
}

// T041b: Unit test for --exit-on-threshold=false flag parsing.
//
//nolint:paralleltest // opens the default BoltDB file under ~/.finfocus, which is locked per process and shared by every test (via newCostCmd)
func TestCostCmd_ExitOnThresholdFlagFalse(t *testing.T) {
	cmd := newCostCmd()

	err := cmd.ParseFlags([]string{"--exit-on-threshold=false"})
	require.NoError(t, err)

	exitOnThreshold, err := cmd.Flags().GetBool("exit-on-threshold")
	require.NoError(t, err)
	assert.False(t, exitOnThreshold, "--exit-on-threshold=false should be false")
}

// T042: Unit test for --exit-code flag parsing.
//
//nolint:paralleltest // opens the default BoltDB file under ~/.finfocus, which is locked per process and shared by every test (via newCostCmd)
func TestCostCmd_ExitCodeFlag(t *testing.T) {
	cmd := newCostCmd()

	// Parse the --exit-code flag with value 42
	err := cmd.ParseFlags([]string{"--exit-code=42"})
	require.NoError(t, err)

	// Verify the flag was parsed correctly
	exitCode, err := cmd.Flags().GetInt("exit-code")
	require.NoError(t, err)
	assert.Equal(t, 42, exitCode, "--exit-code should be 42")

	// Verify the flag was marked as changed
	assert.True(t, cmd.Flags().Changed("exit-code"))
}

// T042b: Unit test for --exit-code flag default value.
//
//nolint:paralleltest // opens the default BoltDB file under ~/.finfocus, which is locked per process and shared by every test (via newCostCmd)
func TestCostCmd_ExitCodeFlagDefault(t *testing.T) {
	cmd := newCostCmd()

	// Don't set any flags - check default via PersistentFlags
	exitCode, err := cmd.PersistentFlags().GetInt("exit-code")
	require.NoError(t, err)
	assert.Equal(t, 1, exitCode, "default --exit-code should be 1")

	// Flag should NOT be changed when not explicitly set
	assert.False(t, cmd.PersistentFlags().Changed("exit-code"))
}

// T043: Unit test for CLI flags overriding environment variables.
func TestCostCmd_CLIFlagsOverrideEnv(t *testing.T) {
	// Set environment variables
	t.Setenv("FINFOCUS_BUDGET_EXIT_ON_THRESHOLD", "false")
	t.Setenv("FINFOCUS_BUDGET_EXIT_CODE", "5")

	// Save and restore global config
	prev := config.GetGlobalConfig()
	t.Cleanup(func() { config.SetGlobalConfig(prev) })

	// Initialize config from env (simulating what happens in real CLI)
	exitOnThreshold := false
	exitCode := 5
	cfg := &config.Config{
		Cost: config.CostConfig{
			Budgets: &config.BudgetsConfig{
				Global: &config.ScopedBudget{
					ExitOnThreshold: &exitOnThreshold, // From env
					ExitCode:        &exitCode,        // From env
				},
			},
		},
	}
	config.SetGlobalConfig(cfg)

	// Create cost command and parse CLI flags that override env
	cmd := newCostCmd()
	err := cmd.ParseFlags([]string{"--exit-on-threshold", "--exit-code=99"})
	require.NoError(t, err)

	// Simulate PersistentPreRunE execution
	preRunE := cmd.PersistentPreRunE
	require.NotNil(t, preRunE, "PersistentPreRunE should be set")
	err = preRunE(cmd, []string{})
	require.NoError(t, err)

	// The env values stay on the config. The CLI values are overrides.
	require.False(t, *cfg.Cost.Budgets.Global.ExitOnThreshold)
	require.Equal(t, 5, *cfg.Cost.Budgets.Global.ExitCode)
	overrides := storedBudgetFlagOverrides(cmd)
	require.NotNil(t, overrides.ExitOnThreshold)
	require.NotNil(t, overrides.ExitCode)
	resolved := legacyBudgetConfig(cfg.Cost.Budgets, overrides)
	assert.True(t, resolved.ExitOnThreshold, "CLI flag should override env to true")
	assert.Equal(t, 99, resolved.ExitCode, "CLI flag should override env to 99")
}

// T044: Unit test for CLI flags overriding config file values.
//
//nolint:paralleltest // SetGlobalConfig replaces the process-wide global config singleton
func TestCostCmd_CLIFlagsOverrideConfig(t *testing.T) {
	// Save and restore global config
	prev := config.GetGlobalConfig()
	t.Cleanup(func() { config.SetGlobalConfig(prev) })

	// Simulate config loaded from file
	exitOnThreshold := false
	exitCode := 3
	cfg := &config.Config{
		Cost: config.CostConfig{
			Budgets: &config.BudgetsConfig{
				Global: &config.ScopedBudget{
					Amount:          1000.0,
					Currency:        "USD",
					ExitOnThreshold: &exitOnThreshold, // From config file
					ExitCode:        &exitCode,        // From config file
				},
			},
		},
	}
	config.SetGlobalConfig(cfg)

	// Create cost command and parse CLI flags
	cmd := newCostCmd()
	err := cmd.ParseFlags([]string{"--exit-on-threshold=true", "--exit-code=7"})
	require.NoError(t, err)

	// Execute PersistentPreRunE
	err = cmd.PersistentPreRunE(cmd, []string{})
	require.NoError(t, err)

	// Config file values stay put. CLI values win only in the resolved budget.
	require.False(t, *cfg.Cost.Budgets.Global.ExitOnThreshold)
	require.Equal(t, 3, *cfg.Cost.Budgets.Global.ExitCode)
	assert.InDelta(t, 1000.0, cfg.Cost.Budgets.Global.Amount, 1e-9, "budget amount should be preserved")
	assert.Equal(t, "USD", cfg.Cost.Budgets.Global.Currency, "currency should be preserved")
	resolved := legacyBudgetConfig(cfg.Cost.Budgets, storedBudgetFlagOverrides(cmd))
	assert.True(t, resolved.ExitOnThreshold, "CLI flag should override config to true")
	assert.Equal(t, 7, resolved.ExitCode, "CLI flag should override config to 7")
	assert.InDelta(t, 1000.0, resolved.Amount, 1e-9)
	assert.Equal(t, "USD", resolved.Currency)
}

// T045: Integration test for CLI flag overrides - only changed flags are applied.
//
//nolint:paralleltest // SetGlobalConfig replaces the process-wide global config singleton
func TestCostCmd_OnlyChangedFlagsApplied(t *testing.T) {
	// Save and restore global config
	prev := config.GetGlobalConfig()
	t.Cleanup(func() { config.SetGlobalConfig(prev) })

	// Simulate config with specific values
	exitOnThreshold := true
	exitCode := 42
	cfg := &config.Config{
		Cost: config.CostConfig{
			Budgets: &config.BudgetsConfig{
				Global: &config.ScopedBudget{
					ExitOnThreshold: &exitOnThreshold,
					ExitCode:        &exitCode,
				},
			},
		},
	}
	config.SetGlobalConfig(cfg)

	// Create cost command but only set --exit-code flag
	cmd := newCostCmd()
	err := cmd.ParseFlags([]string{"--exit-code=99"})
	require.NoError(t, err)

	// Execute PersistentPreRunE
	err = cmd.PersistentPreRunE(cmd, []string{})
	require.NoError(t, err)

	// An unchanged flag does not replace the config value.
	require.True(t, *cfg.Cost.Budgets.Global.ExitOnThreshold)
	require.Equal(t, 42, *cfg.Cost.Budgets.Global.ExitCode)
	overrides := storedBudgetFlagOverrides(cmd)
	assert.Nil(t, overrides.ExitOnThreshold, "unchanged flag should not produce an override")
	require.NotNil(t, overrides.ExitCode)
	resolved := legacyBudgetConfig(cfg.Cost.Budgets, overrides)
	assert.True(t, resolved.ExitOnThreshold, "unchanged flag should preserve config value")
	assert.Equal(t, 99, resolved.ExitCode, "changed flag should override config value")
}

// T003: Test that checkBudgetExitFromResult returns the BudgetExitError
// (not just logs it), ensuring cost actual propagates budget errors.
func TestCheckBudgetExitFromResult_ReturnsBudgetError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		result       *BudgetRenderResult
		evalErr      error
		wantErr      bool
		wantExitCode int
	}{
		{
			name: "legacy budget exceeded returns BudgetExitError",
			result: &BudgetRenderResult{
				LegacyStatus: &engine.BudgetStatus{
					Budget: config.BudgetConfig{
						Amount:          100.0,
						Currency:        "USD",
						ExitOnThreshold: true,
						ExitCode:        2,
					},
					Alerts: []engine.ThresholdStatus{
						{Threshold: 80.0, Status: engine.ThresholdStatusExceeded},
					},
				},
			},
			wantErr:      true,
			wantExitCode: 2,
		},
		{
			name:         "evaluation error returns exit code 1",
			evalErr:      engine.ErrCurrencyMismatch,
			wantErr:      true,
			wantExitCode: 1,
		},
		{
			name:    "nil result returns nil",
			result:  nil,
			wantErr: false,
		},
		{
			name: "no exceeded thresholds returns nil",
			result: &BudgetRenderResult{
				LegacyStatus: &engine.BudgetStatus{
					Budget: config.BudgetConfig{
						Amount:          100.0,
						Currency:        "USD",
						ExitOnThreshold: true,
						ExitCode:        2,
					},
					Alerts: []engine.ThresholdStatus{
						{Threshold: 80.0, Status: engine.ThresholdStatusOK},
					},
				},
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cmd := &cobra.Command{}
			var errBuf bytes.Buffer
			cmd.SetErr(&errBuf)

			err := checkBudgetExitFromResult(cmd, tt.result, tt.evalErr)
			if tt.wantErr {
				require.Error(t, err)
				var budgetErr *BudgetExitError
				require.ErrorAs(t, err, &budgetErr)
				assert.Equal(t, tt.wantExitCode, budgetErr.ExitCode)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

// T045b: Test that PersistentPreRunE handles nil global config gracefully.
//
//nolint:paralleltest // SetGlobalConfig replaces the process-wide global config singleton
func TestCostCmd_NilGlobalConfig(t *testing.T) {
	// Save and restore global config
	prev := config.GetGlobalConfig()
	t.Cleanup(func() { config.SetGlobalConfig(prev) })

	// Ensure no global config is set
	config.SetGlobalConfig(nil)

	cmd := newCostCmd()
	err := cmd.ParseFlags([]string{"--exit-on-threshold", "--exit-code=5"})
	require.NoError(t, err)

	// PersistentPreRunE should not panic or error with nil config
	err = cmd.PersistentPreRunE(cmd, []string{})
	require.NoError(t, err, "should handle nil global config gracefully")
	overrides := storedBudgetFlagOverrides(cmd)
	require.NotNil(t, overrides.ExitOnThreshold)
	require.NotNil(t, overrides.ExitCode)
	assert.True(t, *overrides.ExitOnThreshold)
	assert.Equal(t, 5, *overrides.ExitCode)
}

// TestToAxExitError verifies that toAxExitError preserves a BudgetExitError's
// user-configured exit code (set via --exit-code, 0-255) through ax.ErrorExitCode,
// the same resolution ax.Execute uses at the top of the process. This replaces
// cmd/finfocus's former TestExtractBudgetExitCode now that exit-code resolution
// happens inside ax.Execute rather than in main().
func TestToAxExitError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		err          error
		wantExitCode int
		wantIsBudget bool
	}{
		{
			name:         "BudgetExitError with exit code 2",
			err:          &BudgetExitError{ExitCode: 2, Reason: "budget exceeded"},
			wantExitCode: 2,
			wantIsBudget: true,
		},
		{
			name:         "BudgetExitError with exit code 42",
			err:          &BudgetExitError{ExitCode: 42, Reason: "over limit"},
			wantExitCode: 42,
			wantIsBudget: true,
		},
		{
			name:         "wrapped BudgetExitError",
			err:          errors.Join(errors.New("outer"), &BudgetExitError{ExitCode: 3, Reason: "wrapped budget"}),
			wantExitCode: 3,
			wantIsBudget: true,
		},
		{
			name:         "non-BudgetExitError falls through unchanged",
			err:          errors.New("generic error"),
			wantExitCode: ax.ExitInternal,
			wantIsBudget: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			converted := toAxExitError(context.Background(), tt.err)
			assert.Equal(t, tt.wantExitCode, ax.ErrorExitCode(converted))

			var budgetErr *BudgetExitError
			isBudget := errors.As(converted, &budgetErr)
			assert.Equal(t, tt.wantIsBudget, isBudget,
				"original *BudgetExitError should remain reachable via errors.As for backward compatibility")

			if !tt.wantIsBudget {
				assert.Same(t, tt.err, converted, "non-budget errors must pass through unchanged")
			}
		})
	}
}

func fiveBudgetConfig() *config.BudgetsConfig {
	return &config.BudgetsConfig{
		Global: &config.ScopedBudget{Amount: 500, Currency: "USD"},
		Providers: map[string]*config.ScopedBudget{
			"aws":   {Amount: 300},
			"azure": {Amount: 150},
		},
		Tags:  []config.TagBudget{tagBudget("team:platform", 0, 100)},
		Types: map[string]*config.ScopedBudget{"aws:ec2/instance:Instance": {Amount: 80}},
	}
}

func TestScopedBudgetResult(t *testing.T) {
	t.Parallel()

	const ec2 = "aws:ec2/instance:Instance"
	spend := budgetSpend{
		Results: []engine.CostResult{
			{ResourceID: "urn:web", ResourceType: ec2, Currency: "USD", Monthly: 76},
			{ResourceID: "urn:bucket", ResourceType: "aws:s3/bucket:Bucket", Currency: "USD", Monthly: 24},
		},
		Total: 100,
		Basis: engine.SpendBasisFullPeriod,
		Tags:  map[string]map[string]string{"urn:web": {"team": "platform"}},
	}

	cfg := fiveBudgetConfig()
	result := scopedBudgetResult(context.Background(), cfg, spend, BudgetFlagOverrides{})
	require.NotNil(t, result)
	want := evaluateScopedBudgets(
		context.Background(), engine.NewScopedBudgetEvaluator(cfg), cfg, spend, BudgetFlagOverrides{})

	require.NotNil(t, result.Global)
	assert.InDelta(t, want.Global.CurrentSpend, result.Global.CurrentSpend, 1e-9)
	assert.InDelta(t, 100.0, result.Global.CurrentSpend, 1e-9)
	assert.InDelta(t, 100.0, result.ByProvider["aws"].CurrentSpend, 1e-9)
	assert.InDelta(t, 0.0, result.ByProvider["azure"].CurrentSpend, 1e-9)
	assert.InDelta(t, 76.0, tagSpendBySelector(result)["team:platform"], 1e-9)
	assert.InDelta(t, 76.0, result.ByType[ec2].CurrentSpend, 1e-9)
	assert.Equal(t, want.OverallHealth, result.OverallHealth)
	assert.Equal(t, want.CriticalScopes, result.CriticalScopes)

	t.Run("global only", func(t *testing.T) {
		t.Parallel()
		globalOnly := &config.BudgetsConfig{Global: &config.ScopedBudget{Amount: 500, Currency: "USD"}}
		assert.Nil(t, scopedBudgetResult(context.Background(), globalOnly, spend, BudgetFlagOverrides{}))
	})

	t.Run("no budgets", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, scopedBudgetResult(context.Background(), nil, spend, BudgetFlagOverrides{}))
		assert.Nil(t, scopedBudgetResult(context.Background(), &config.BudgetsConfig{}, spend, BudgetFlagOverrides{}))
	})
}
