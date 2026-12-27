package config_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/rshade/finfocus/internal/config"
)

func TestBudgetsConfigGlobalBudgetExitSettings(t *testing.T) {
	t.Parallel()
	on, zero, two, three := true, 0, 2, 3
	tests := []struct {
		name     string
		budgets  *config.BudgetsConfig
		wantExit bool
		wantCode int
	}{
		{
			"nothing set",
			&config.BudgetsConfig{Global: &config.ScopedBudget{}},
			false, 1,
		},
		{
			"code defaults to 1",
			&config.BudgetsConfig{Global: &config.ScopedBudget{ExitOnThreshold: &on}},
			true, 1,
		},
		{
			"shared switch defaults to 1",
			&config.BudgetsConfig{ExitOnThreshold: true, Global: &config.ScopedBudget{}},
			true, 1,
		},
		{
			"explicit 0 only warns",
			&config.BudgetsConfig{Global: &config.ScopedBudget{ExitOnThreshold: &on, ExitCode: &zero}},
			true, 0,
		},
		{
			"shared 0 only warns",
			&config.BudgetsConfig{ExitCode: &zero, Global: &config.ScopedBudget{ExitOnThreshold: &on}},
			true, 0,
		},
		{
			"global code wins",
			&config.BudgetsConfig{ExitCode: &two, Global: &config.ScopedBudget{ExitOnThreshold: &on, ExitCode: &three}},
			true, 3,
		},
		{
			"no global budget",
			&config.BudgetsConfig{ExitOnThreshold: true},
			false, 1,
		},
		{
			"nil",
			nil,
			false, 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := tt.budgets.GlobalBudget()
			assert.Equal(t, tt.wantExit, got.ShouldExitOnThreshold())
			assert.Equal(t, tt.wantCode, got.GetExitCode())
		})
	}
}
