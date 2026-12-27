package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
)

func TestScopedBudgetResultCountsShortTypeNames(t *testing.T) {
	t.Parallel()
	result := scopedBudgetResult(t.Context(), &config.BudgetsConfig{
		Global: &config.ScopedBudget{Amount: 1000, Currency: "USD"},
		Types: map[string]*config.ScopedBudget{
			"aws:ec2/instance":          {Amount: 50},
			"aws:ec2/instance:Instance": {Amount: 500},
		},
	}, budgetSpend{
		Results: []engine.CostResult{{ResourceType: "aws:ec2/instance:Instance", Monthly: 100}},
		Basis:   engine.SpendBasisFullPeriod,
	}, BudgetFlagOverrides{})

	require.NotNil(t, result)
	assert.InDelta(t, 100, result.Global.CurrentSpend, 0.001, "the resource counts once globally")
	assert.InDelta(t, 100, result.ByType["aws:ec2/instance"].CurrentSpend, 0.001)
	assert.InDelta(t, 100, result.ByType["aws:ec2/instance:Instance"].CurrentSpend, 0.001)
	assert.Equal(t, []string{"type:aws:ec2/instance"}, result.CriticalScopes)
}
