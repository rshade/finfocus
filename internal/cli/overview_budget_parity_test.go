package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/viewmodel"
	"github.com/rshade/finfocus/internal/webui"
)

// TestOverviewBudgetSurfacesAgree checks SC-001: overview JSON, the web budget
// payload, and the TUI footer show the same scoped entries and footer.
func TestOverviewBudgetSurfacesAgree(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	rows := scopedBudgetRows()
	budget := overviewConfigBudget(ctx, fiveBudgetConfig(), rows, "")
	require.NotNil(t, budget)

	cmd := &cobra.Command{}
	cmd.SetContext(ctx)
	var out bytes.Buffer
	cmd.SetOut(&out)
	require.NoError(t, renderOverviewJSON(cmd, engine.ComputeOverviewResult(rows, 15), engine.StackContext{}, budget))
	var doc struct {
		Budgets       []engine.BudgetHealthResult `json:"budgets"`
		BudgetDisplay viewmodel.BudgetDisplay     `json:"budgetDisplay"`
	}
	require.NoError(t, json.Unmarshal(out.Bytes(), &doc))

	web := webui.BudgetHealthPayload(ctx, budget)
	// The web session and the TUI footer both build their display here.
	display := viewmodel.BuildBudgetDisplay(budget)

	require.Len(t, doc.Budgets, len(fiveScopeIDs()))
	require.Len(t, web, len(fiveScopeIDs()))
	for i, id := range fiveScopeIDs() {
		assert.Equal(t, id, doc.Budgets[i].BudgetID)
		assert.Equal(t, doc.Budgets[i].BudgetID, web[i].BudgetID)
		assert.Equal(t, doc.Budgets[i].Scope, web[i].Scope)
		assert.Equal(t, doc.Budgets[i].Health, web[i].Health)
		assert.InDelta(t, doc.Budgets[i].Limit, web[i].Limit, 1e-9)
		assert.InDelta(t, doc.Budgets[i].CurrentSpend, web[i].CurrentSpend, 1e-9)
		assert.Equal(t, doc.BudgetDisplay.Details[i].Name, display.Details[i].Name)
		assert.Equal(t, doc.BudgetDisplay.Details[i].HealthDisplay, display.Details[i].HealthDisplay)
	}
	assert.Equal(t, "Budget: CRITICAL $100.00 / $500.00 (20.0%)", doc.BudgetDisplay.FooterDisplay)
	assert.Equal(t, doc.BudgetDisplay.FooterDisplay, display.FooterDisplay)
}
