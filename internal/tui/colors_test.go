package tui_test

import (
	"image/color"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"

	"github.com/rshade/finfocus/internal/tui"
)

func TestColorConstants(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		color    color.Color
		expected color.Color
	}{
		{"ColorOK", tui.ColorOK, lipgloss.Color("#34D399")},
		{"ColorWarning", tui.ColorWarning, lipgloss.Color("#F59E0B")},
		{"ColorBudgetCritical", tui.ColorBudgetCritical, lipgloss.Color("#F97316")},
		{"ColorCritical", tui.ColorCritical, lipgloss.Color("#F87171")},
		{"ColorInfo", tui.ColorInfo, lipgloss.Color("#38BDF8")},
		{"ColorSpot", tui.ColorSpot, lipgloss.Color("#62D3EC")},
		{"ColorHeader", tui.ColorHeader, lipgloss.Color("#05ACD0")},
		{"ColorLabel", tui.ColorLabel, lipgloss.Color("#94A3B8")},
		{"ColorValue", tui.ColorValue, lipgloss.Color("#F8FAFC")},
		{"ColorBorder", tui.ColorBorder, lipgloss.Color("#6B7C93")},
		{"ColorHighlight", tui.ColorHighlight, lipgloss.Color("#FEF08A")},
		{"ColorMuted", tui.ColorMuted, lipgloss.Color("#898D99")},
		{"ColorSelectedBg", tui.ColorSelectedBg, lipgloss.Color("#0E7490")},
		{"ColorSpinner", tui.ColorSpinner, lipgloss.Color("#15AF7F")},
		{"ColorSubtle", tui.ColorSubtle, lipgloss.Color("#94A3B8")},
		{"ColorPriorityCritical", tui.ColorPriorityCritical, lipgloss.Color("#F87171")},
		{"ColorPriorityHigh", tui.ColorPriorityHigh, lipgloss.Color("#F59E0B")},
		{"ColorPriorityMedium", tui.ColorPriorityMedium, lipgloss.Color("#E8D44D")},
		{"ColorPriorityLow", tui.ColorPriorityLow, lipgloss.Color("#34D399")},
		{"ColorSeriesPurple", tui.ColorSeriesPurple, lipgloss.Color("#C084FC")},
		{"ColorSeriesPink", tui.ColorSeriesPink, lipgloss.Color("#F472B6")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.expected, tt.color)
		})
	}
}
