package cli

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/tui"
)

func TestRenderBudgetStatus_Nil(t *testing.T) {
	t.Parallel()

	err := RenderBudgetStatus(io.Discard, nil)
	assert.NoError(t, err)
}

func TestRenderPlainBudget(t *testing.T) {
	t.Parallel()

	status := &engine.BudgetStatus{
		Budget: config.BudgetConfig{
			Amount:   1000.0,
			Currency: "USD",
			Period:   "monthly",
		},
		CurrentSpend:       500.0,
		Percentage:         50.0,
		Currency:           "USD",
		ForecastedSpend:    1200.0,
		ForecastPercentage: 120.0,
		Alerts: []engine.ThresholdStatus{
			{Threshold: 80.0, Status: engine.ThresholdStatusOK},
		},
	}

	var buf bytes.Buffer
	err := renderPlainBudget(&buf, status)
	require.NoError(t, err)

	output := buf.String()
	assert.Contains(t, output, "BUDGET STATUS")
	assert.Contains(t, output, "Budget: $1000.00/monthly")
	assert.Contains(t, output, "Current Spend: $500.00 (50.0%)")
	assert.Contains(t, output, "Status: [OK] Within budget")
	assert.Contains(t, output, "Forecasted: $1200.00 (120.0%)")
}

func TestGetStatusMessage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status *engine.BudgetStatus
		want   string
	}{
		{
			name: "OK",
			status: &engine.BudgetStatus{
				Alerts: []engine.ThresholdStatus{},
			},
			want: "[OK] Within budget",
		},
		{
			name: "Exceeded",
			status: &engine.BudgetStatus{
				Alerts: []engine.ThresholdStatus{
					{Threshold: 100.0, Status: engine.ThresholdStatusExceeded},
				},
			},
			want: "[WARNING] Exceeds 100% threshold",
		},
		{
			name: "Approaching",
			status: &engine.BudgetStatus{
				Alerts: []engine.ThresholdStatus{
					{Threshold: 80.0, Status: engine.ThresholdStatusApproaching},
				},
			},
			want: "[WARNING] Near budget threshold",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := getStatusMessage(tt.status)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestCurrencySymbol(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "$", currencySymbol("USD"))
	assert.Equal(t, "€", currencySymbol("EUR"))
	assert.Equal(t, "£", currencySymbol("GBP"))
	assert.Equal(t, "¥", currencySymbol("JPY"))
	assert.Equal(t, "¥", currencySymbol("CNY"))
	assert.Equal(t, "C$", currencySymbol("CAD"))
	assert.Equal(t, "A$", currencySymbol("AUD"))
	assert.Equal(t, "₹", currencySymbol("INR"))
	assert.Equal(t, "₩", currencySymbol("KRW"))
	assert.Equal(t, "BRL ", currencySymbol("BRL"))
}

func TestCalculateBoxWidth(t *testing.T) {
	t.Parallel()

	assert.Equal(t, minBoxWidth, calculateBoxWidth(20))
	assert.Equal(t, defaultBoxWidth, calculateBoxWidth(100))
	assert.Equal(t, 32, calculateBoxWidth(40))
}

func TestCalculateProgressBarWidth(t *testing.T) {
	t.Parallel()

	assert.Equal(t, minProgressBarWidth, calculateProgressBarWidth(20))
	assert.Equal(t, progressBarWidth, calculateProgressBarWidth(100))
}

func TestIsWriterTerminal(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	assert.False(t, isWriterTerminal(&buf))
}

func TestRenderProgressBar(t *testing.T) {
	t.Parallel()

	status := &engine.BudgetStatus{
		Percentage: 50.0,
		Alerts: []engine.ThresholdStatus{
			{Threshold: 80.0, Status: engine.ThresholdStatusOK},
		},
	}
	// Use a small width to make it easy to verify
	bar := renderProgressBar(status, 10, false)
	assert.Contains(t, bar, "50%")
}

func TestRenderProgressBar_NoAlerts(t *testing.T) {
	t.Parallel()

	status := &engine.BudgetStatus{
		Percentage: 6773.9,
	}
	bar := renderProgressBar(status, 10, false)
	assert.NotContains(t, bar, "%")
}

// The over-budget label and the critical-scopes notice must use the same red as
// an exceeded bar in each mode; high contrast keeps ANSI 196 as before.
func TestExceededTextMatchesBarColor(t *testing.T) {
	t.Parallel()

	for _, highContrast := range []bool{false, true} {
		t.Run(fmt.Sprintf("highContrast=%t", highContrast), func(t *testing.T) {
			t.Parallel()

			barColor := progressColor(110.0, highContrast)
			label := lipgloss.NewStyle().Foreground(barColor).Bold(true).Render(" 110%")
			bar := renderProgressBar(&engine.BudgetStatus{
				Percentage: 110.0,
				Alerts: []engine.ThresholdStatus{
					{Threshold: 100.0, Status: engine.ThresholdStatusExceeded},
				},
			}, 10, highContrast)
			assert.True(t, strings.HasSuffix(bar, label), "label color differs from the bar: %q", bar)

			notice := lipgloss.NewStyle().Bold(true).Foreground(barColor).Render("⚠ CRITICAL SCOPES:")
			assert.True(t, strings.HasPrefix(renderCriticalScopesWarning([]string{"global"}, highContrast), notice))
		})
	}
	assert.Equal(t, tui.Palette(true).Critical, progressExceededColor(true))
}

func TestDetermineProgressBarColor(t *testing.T) {
	t.Parallel()

	assert.Equal(t, progressOKColor(), determineProgressBarColor(50.0))
	assert.Equal(t, progressWarningColor(), determineProgressBarColor(85.0))
	assert.Equal(t, progressCriticalColor(), determineProgressBarColor(95.0))
	assert.Equal(t, progressExceededColor(false), determineProgressBarColor(110.0))
	assert.NotEqual(t, progressWarningColor(), progressCriticalColor())
	assert.NotEqual(t, progressCriticalColor(), progressExceededColor(false))
	assert.NotEqual(
		t,
		healthStatusColor(pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_CRITICAL, false),
		healthStatusColor(pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_EXCEEDED, false),
	)
}

func TestFormatAlertMessage(t *testing.T) {
	t.Parallel()

	alert := engine.ThresholdStatus{
		Threshold: 80.0,
		Type:      config.AlertTypeActual,
	}
	assert.Equal(t, "WARNING - spend exceeds 80% threshold", formatAlertMessage(alert, "WARNING"))

	alert.Type = config.AlertTypeForecasted
	assert.Equal(t, "WARNING - forecasted spend exceeds 80% threshold", formatAlertMessage(alert, "WARNING"))
}

func TestRenderAlertMessages(t *testing.T) {
	t.Parallel()

	status := &engine.BudgetStatus{
		Alerts: []engine.ThresholdStatus{
			{Threshold: 100.0, Status: engine.ThresholdStatusExceeded, Type: config.AlertTypeActual},
			{Threshold: 80.0, Status: engine.ThresholdStatusApproaching, Type: config.AlertTypeActual},
		},
	}
	messages := renderAlertMessages(status, false)
	assert.Contains(t, messages, "WARNING - spend exceeds 100% threshold")
	assert.Contains(t, messages, "APPROACHING - spend exceeds 80% threshold")
}

func TestRenderStyledBudget(t *testing.T) {
	t.Parallel()

	status := &engine.BudgetStatus{
		Budget: config.BudgetConfig{
			Amount:   1000.0,
			Currency: "USD",
			Period:   "monthly",
		},
		CurrentSpend:       500.0,
		Percentage:         50.0,
		Currency:           "USD",
		ForecastedSpend:    1200.0,
		ForecastPercentage: 120.0,
		Alerts: []engine.ThresholdStatus{
			{Threshold: 80.0, Status: engine.ThresholdStatusOK},
		},
	}

	var buf bytes.Buffer
	err := renderStyledBudget(&buf, status, false)
	require.NoError(t, err)
	assert.NotEmpty(t, buf.String())

	// Verify key data is present in output
	output := buf.String()
	assert.Contains(t, output, "1,000") // Budget amount (formatted)
	assert.Contains(t, output, "$")     // Currency symbol (for USD)
	assert.Contains(t, output, "50")    // Percentage
}

func TestRenderBudgets_NoAlertsOmitsPercentage(t *testing.T) {
	t.Parallel()

	status := &engine.BudgetStatus{
		Budget: config.BudgetConfig{
			Amount:   1.0,
			Currency: "USD",
			Period:   "monthly",
		},
		CurrentSpend:       67.74,
		Percentage:         6773.9,
		Currency:           "USD",
		ForecastedSpend:    67.74,
		ForecastPercentage: 6773.9,
	}

	var plainBuf bytes.Buffer
	require.NoError(t, renderPlainBudget(&plainBuf, status))
	plainOut := plainBuf.String()
	assert.Contains(t, plainOut, "Budget: $1.00/monthly")
	assert.Contains(t, plainOut, "Current Spend: $67.74\n")
	assert.Contains(t, plainOut, "Forecasted: $67.74\n")
	assert.Contains(t, plainOut, "Status: [OK] Within budget")
	assert.NotContains(t, plainOut, "%")

	var styledBuf bytes.Buffer
	require.NoError(t, renderStyledBudget(&styledBuf, status, false))
	styledOut := styledBuf.String()
	assert.Contains(t, styledOut, "$1.00/monthly")
	assert.Contains(t, styledOut, "$67.74")
	assert.Contains(t, styledOut, "[OK] Within budget")
	assert.NotContains(t, styledOut, "%")
}
