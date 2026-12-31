package cli

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"io"
	"os"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"
	"golang.org/x/term"
	"golang.org/x/text/language"
	"golang.org/x/text/message"

	"github.com/rshade/ax-go"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/resourcetype"
	"github.com/rshade/finfocus/internal/tui"
)

// Budget rendering constants.
const (
	defaultBoxWidth     = 44
	minBoxWidth         = 30
	progressBarWidth    = 30
	minProgressBarWidth = 10
	progressFilledChar  = "█"
	progressEmptyChar   = "░"
	narrowTerminalWidth = 40
	boxPaddingWidth     = 4 // Padding for box borders.
	layoutWidthPercent  = 0.8
	barPaddingWidth     = 14 // Account for borders, padding, and percentage label.

	// Percentage thresholds.
	thresholdPercent100 = 100
	thresholdPercent90  = 90
	thresholdPercent80  = 80
)

// boxBorderColor returns the color used for budget box borders.
func boxBorderColor() color.Color { return tui.ColorBorder }

// boxTitleColor returns the color used for budget box titles.
func boxTitleColor() color.Color { return tui.ColorHeader }

// colorWarning returns the color used for warning-level (approaching) budget states.
func colorWarning() color.Color { return tui.ColorWarning }

// colorApproaching returns the color used to style alerts and progress indicators when a budget is approaching its threshold.
func colorApproaching() color.Color { return tui.ColorPriorityMedium }

// progressOKColor returns the color used for progress bars that indicate an OK (below warning) budget level.
func progressOKColor() color.Color { return tui.ColorOK }

// progressWarningColor returns the color used to represent a warning state in the progress bar.
func progressWarningColor() color.Color { return tui.ColorWarning }

// progressCriticalColor returns the color used to represent a critical (90-99%) state in the progress bar.
func progressCriticalColor() color.Color { return tui.ColorBudgetCritical }

// progressExceededColor returns the color used for progress bars and alerts when a budget has been
// exceeded: the brand color normally, and the high-contrast palette's critical color otherwise.
func progressExceededColor(highContrast bool) color.Color {
	if highContrast {
		return tui.Palette(true).Critical
	}
	return tui.ColorCritical
}

// RenderBudgetStatus renders the budget status to the writer.
// It automatically detects if the output is a TTY and renders appropriately:
// - TTY: Styled output with colors and borders using Lip Gloss.
// RenderBudgetStatus renders the given budget status to w using a terminal-styled
// bordered box when w is a TTY or plain text suitable for non-interactive outputs
// otherwise.
//
// w is the destination for the rendered output. status is the budget status to
// render; if status is nil, the function performs no output and returns nil.
//
// The function returns any error produced by the chosen rendering implementation.
func RenderBudgetStatus(w io.Writer, status *engine.BudgetStatus) error {
	if status == nil {
		return nil
	}

	// Detect if we're writing to a TTY. Callers that have accessibility flags
	// use renderBudgetForAccess so plain mode and high contrast apply.
	if isWriterTerminal(w) {
		return renderStyledBudget(w, status, false)
	}
	return renderPlainBudget(w, status)
}

// isWriterTerminal checks if the writer is a terminal (TTY).
// isWriterTerminal reports whether the provided [io.Writer] refers to a terminal.
// It returns true when w is an *[os.File] whose file descriptor is a terminal, and false for any other writer.
func isWriterTerminal(w io.Writer) bool {
	// If w is a file (like os.Stdout), check if it's a terminal
	if f, ok := w.(*os.File); ok {
		return isTerminal(f)
	}
	// For other writers (like bytes.Buffer in tests), check if w wraps stdout
	return false
}

// renderStyledBudget renders a styled budget status box using Lip Gloss.
// renderStyledBudget writes a styled, bordered budget status box to the provided writer for TTY output.
//
// It renders title, budget and current spend lines, a colored progress bar, alert messages, and an
// optional forecasted spend line using terminal styling. If `status` contains forecast or alert
// information those are included in the box.
//
// Parameters:
//   - w: the destination [io.Writer] (expected to be a terminal/TTY).
//   - status: the budget status to render; its fields drive the amounts, percentages, alerts, and forecast.
//
// Returns an error if writing the rendered box to `w` fails.
func renderStyledBudget(w io.Writer, status *engine.BudgetStatus, highContrast bool) error {
	// Get terminal width for responsive layout
	width := getTerminalWidth(w)
	boxWidth := calculateBoxWidth(width)
	barWidth := calculateProgressBarWidth(boxWidth)

	titleColor, borderColor := budgetChrome(highContrast)
	titleStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(titleColor)

	borderStyle := lipgloss.NewStyle().
		BorderStyle(lipgloss.RoundedBorder()).
		BorderForeground(borderColor).
		Padding(0, 1).
		Width(boxWidth)

	// Build content
	var content strings.Builder

	// Title
	content.WriteString(titleStyle.Render("BUDGET STATUS"))
	content.WriteString("\n")
	content.WriteString(strings.Repeat("─", boxWidth-boxPaddingWidth))
	content.WriteString("\n\n")

	// Budget amount and period
	p := message.NewPrinter(language.English)
	budgetLine := p.Sprintf("Budget: %s%.2f/%s",
		currencySymbol(status.Currency),
		status.Budget.Amount,
		status.Budget.GetPeriod())
	content.WriteString(budgetLine)
	content.WriteString("\n")

	var spendLine string
	if hasConfiguredAlerts(status) {
		spendLine = p.Sprintf("%s: %s%.2f (%.1f%%)",
			budgetSpendLabel(status),
			currencySymbol(status.Currency),
			status.CurrentSpend,
			status.Percentage)
	} else {
		spendLine = p.Sprintf("%s: %s%.2f",
			budgetSpendLabel(status),
			currencySymbol(status.Currency),
			status.CurrentSpend)
	}
	content.WriteString(spendLine)
	content.WriteString("\n")
	content.WriteString(getStatusMessage(status))
	content.WriteString("\n\n")

	// Progress bar
	progressBar := renderProgressBar(status, barWidth, highContrast)
	content.WriteString(progressBar)
	content.WriteString("\n")

	// Alert messages
	alertMessages := renderAlertMessages(status, highContrast)
	if alertMessages != "" {
		content.WriteString("\n")
		content.WriteString(alertMessages)
	}

	if showsForecast(status) {
		content.WriteString("\n")
		var forecastLine string
		if hasConfiguredAlerts(status) {
			forecastLine = p.Sprintf("Forecasted: %s%.2f (%.1f%%)",
				currencySymbol(status.Currency),
				status.ForecastedSpend,
				status.ForecastPercentage)
		} else {
			forecastLine = p.Sprintf("Forecasted: %s%.2f",
				currencySymbol(status.Currency),
				status.ForecastedSpend)
		}
		forecastColor := tui.ColorLabel
		if highContrast {
			forecastColor = tui.Palette(true).Header
		}
		forecastStyle := lipgloss.NewStyle().Italic(true).Foreground(forecastColor)
		content.WriteString(forecastStyle.Render(forecastLine))
	}

	// Render the box
	box := borderStyle.Render(content.String())
	_, err := fmt.Fprintln(w, box)
	return err
}

// renderPlainBudget renders a plain text budget status for non-TTY environments.
// renderPlainBudget writes a plain-text budget summary to w suitable for non-TTY environments such as CI/CD pipelines and log files.
// It writes a header, the configured budget, current spend with percentage, a status message, and an optional forecasted spend line based on the provided status.
// The status parameter supplies currency, budget amounts, current and forecasted spends, and percentage values used in the output.
// It returns an error if any write operation fails.
func renderPlainBudget(w io.Writer, status *engine.BudgetStatus) error {
	p := message.NewPrinter(language.English)

	if _, err := fmt.Fprintln(w, "BUDGET STATUS"); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "============="); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "Budget: %s%.2f/%s\n",
		currencySymbol(status.Currency),
		status.Budget.Amount,
		status.Budget.GetPeriod()); err != nil {
		return err
	}
	if hasConfiguredAlerts(status) {
		if _, err := fmt.Fprintf(w, "%s: %s%.2f (%.1f%%)\n",
			budgetSpendLabel(status),
			currencySymbol(status.Currency),
			status.CurrentSpend,
			status.Percentage); err != nil {
			return err
		}
	} else {
		if _, err := fmt.Fprintf(w, "%s: %s%.2f\n",
			budgetSpendLabel(status),
			currencySymbol(status.Currency),
			status.CurrentSpend); err != nil {
			return err
		}
	}

	// Status line
	statusMsg := getStatusMessage(status)
	if _, err := p.Fprintf(w, "Status: %s\n", statusMsg); err != nil {
		return err
	}

	if showsForecast(status) {
		if hasConfiguredAlerts(status) {
			if _, err := fmt.Fprintf(w, "Forecasted: %s%.2f (%.1f%%)\n",
				currencySymbol(status.Currency),
				status.ForecastedSpend,
				status.ForecastPercentage); err != nil {
				return err
			}
		} else {
			if _, err := fmt.Fprintf(w, "Forecasted: %s%.2f\n",
				currencySymbol(status.Currency),
				status.ForecastedSpend); err != nil {
				return err
			}
		}
	}

	return nil
}

// budgetSpendLabel names the amount in the budget box: money spent so far, or
// a full-month estimate, which is not spend.
func budgetSpendLabel(status *engine.BudgetStatus) string {
	return basisSpendLabel(status.Basis, "Current Spend")
}

// basisSpendLabel is the one rule for naming a budget amount: a full-month
// estimate is "Projected", anything else keeps the caller's spend label.
func basisSpendLabel(basis engine.SpendBasis, spendLabel string) string {
	if basis == engine.SpendBasisFullPeriod {
		return "Projected"
	}
	return spendLabel
}

// showsForecast reports whether the box has a separate forecast line. A
// full-month estimate is its own forecast, so repeating it adds nothing.
func showsForecast(status *engine.BudgetStatus) bool {
	return status.Basis != engine.SpendBasisFullPeriod && status.ForecastedSpend > 0
}

// renderProgressBar renders a colored ASCII progress bar representing the given budget status.
// It uses status.CappedPercentage to compute the filled portion and `width` as the total bar length.
// The returned string combines colored filled and empty segments and appends a numeric percentage
// label; the percentage label is highlighted with the exceeded style when the status is over budget.
func renderProgressBar(status *engine.BudgetStatus, width int, highContrast bool) string {
	// Calculate filled portion (capped at 100%)
	cappedPercent := status.CappedPercentage()
	filledWidth := int(cappedPercent / thresholdPercent100 * float64(width))
	emptyWidth := width - filledWidth

	// Determine color based on percentage
	barColor := progressColor(status.Percentage, highContrast)

	// Build the bar
	filledStyle := lipgloss.NewStyle().Foreground(barColor)
	emptyStyle := lipgloss.NewStyle().Foreground(tui.ColorMuted)

	filled := filledStyle.Render(strings.Repeat(progressFilledChar, filledWidth))
	empty := emptyStyle.Render(strings.Repeat(progressEmptyChar, emptyWidth))

	if !hasConfiguredAlerts(status) {
		return filled + empty
	}

	// Add percentage label
	percentLabel := fmt.Sprintf(" %.0f%%", status.Percentage)
	if status.IsOverBudget() {
		percentLabel = lipgloss.NewStyle().
			Foreground(progressExceededColor(highContrast)).
			Bold(true).
			Render(percentLabel)
	}

	return filled + empty + percentLabel
}

// determineProgressBarColor chooses a progress bar color based on the percentage of budget used.
// It returns the exceeded color for percentages >= 100%, the critical color for 90-99%, the warning color for
// 80-89%, and the OK color below 80%. High-contrast mode keeps three tiers (see progressColor).
func determineProgressBarColor(percentage float64) color.Color {
	return progressColor(percentage, false)
}

func progressColor(percentage float64, highContrast bool) color.Color {
	if highContrast {
		pal := tui.Palette(true)
		switch {
		case percentage >= thresholdPercent100:
			return pal.Critical
		case percentage >= thresholdPercent80:
			return pal.Warning
		default:
			return pal.OK
		}
	}
	switch {
	case percentage >= thresholdPercent100:
		return progressExceededColor(false)
	case percentage >= thresholdPercent90:
		return progressCriticalColor()
	case percentage >= thresholdPercent80:
		return progressWarningColor()
	default:
		return progressOKColor()
	}
}

func budgetChrome(highContrast bool) (color.Color, color.Color) {
	if !highContrast {
		return boxTitleColor(), boxBorderColor()
	}
	header := tui.Palette(true).Header
	return header, header
}

// renderAlertMessages formats alert messages for the thresholds contained in the provided BudgetStatus.
// It returns the formatted alert lines joined with newline separators; if there are no alerts to show, an empty string is returned.
func renderAlertMessages(status *engine.BudgetStatus, highContrast bool) string {
	var messages []string
	warnColor, approachColor := colorWarning(), colorApproaching()
	if highContrast {
		warnColor = tui.Palette(true).Warning
		approachColor = warnColor
	}

	for _, alert := range status.Alerts {
		switch alert.Status {
		case engine.ThresholdStatusExceeded:
			msg := formatAlertMessage(alert, "WARNING")
			style := lipgloss.NewStyle().Foreground(warnColor).Bold(true)
			messages = append(messages, style.Render("⚠ "+msg))
		case engine.ThresholdStatusApproaching:
			msg := formatAlertMessage(alert, "APPROACHING")
			style := lipgloss.NewStyle().Foreground(approachColor)
			messages = append(messages, style.Render("◉ "+msg))
		case engine.ThresholdStatusOK:
			// OK status doesn't generate an alert message.
		}
	}

	return strings.Join(messages, "\n")
}

// formatAlertMessage returns a formatted alert string that combines the provided prefix with the alert's
// type ("spend" or "forecasted spend") and the alert threshold as a whole percentage. The returned string
// has the form "<prefix> - <type> exceeds <threshold>%".
func formatAlertMessage(alert engine.ThresholdStatus, prefix string) string {
	typeStr := "spend"
	if alert.Type == config.AlertTypeForecasted {
		typeStr = "forecasted spend"
	}
	return fmt.Sprintf("%s - %s exceeds %.0f%% threshold", prefix, typeStr, alert.Threshold)
}

// getStatusMessage returns a plain-text status label that includes a bracketed
// word, so the status is readable without color. Exceeded and approaching
// alerts both use [WARNING]. The exceeded form includes the highest threshold.
func hasConfiguredAlerts(status *engine.BudgetStatus) bool {
	return len(status.Alerts) > 0
}

func getStatusMessage(status *engine.BudgetStatus) string {
	if status.HasExceededAlerts() {
		highest := status.GetHighestExceededThreshold()
		return fmt.Sprintf("[WARNING] Exceeds %.0f%% threshold", highest)
	}
	if status.HasApproachingAlerts() {
		return "[WARNING] Near budget threshold"
	}
	return "[OK] Within budget"
}

// currencySymbols maps ISO currency codes to their typographic symbols.
// Package-level to avoid repeated allocation on each call.
//
//nolint:gochecknoglobals // Intentional: immutable lookup table for performance
var currencySymbols = map[string]string{
	defaultCurrency: "$",
	"EUR":           "€",
	"GBP":           "£",
	"JPY":           "¥",
	"CNY":           "¥",
	"CAD":           "C$",
	"AUD":           "A$",
	"INR":           "₹",
	"KRW":           "₩",
}

// currencySymbol maps a three-letter currency code to its typographic symbol.
// For unrecognized codes the function returns the original code followed by a space.
func currencySymbol(currency string) string {
	if sym, ok := currencySymbols[currency]; ok {
		return sym
	}
	return currency + " "
}

// getTerminalWidth returns the terminal width in columns for the given [io.Writer].
// If the writer is an *[os.File], it queries the terminal size using GetSize.
// If the terminal size cannot be determined or yields a non-positive width,
// it returns a sensible fallback width (defaultBoxWidth + boxPaddingWidth).
func getTerminalWidth(w io.Writer) int {
	// Try to detect if the writer is an *os.File with a file descriptor
	if f, ok := w.(*os.File); ok {
		width, _, err := term.GetSize(int(f.Fd()))
		if err == nil && width > 0 {
			return width
		}
	}
	// Fallback: try os.Stdout as a last resort
	width, _, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || width <= 0 {
		return defaultBoxWidth + boxPaddingWidth
	}
	return width
}

// calculateBoxWidth calculates the appropriate box width based on terminal width.
func calculateBoxWidth(termWidth int) int {
	if termWidth < narrowTerminalWidth {
		return minBoxWidth
	}
	// Use ~80% of terminal width, capped at default.
	boxWidth := int(float64(termWidth) * layoutWidthPercent)
	boxWidth = min(boxWidth, defaultBoxWidth)
	boxWidth = max(boxWidth, minBoxWidth)
	return boxWidth
}

// calculateProgressBarWidth returns the width available for the progress bar given the containing box width.
// It subtracts barPaddingWidth from boxWidth and then clamps the result to be at least minProgressBarWidth
// and at most progressBarWidth.
func calculateProgressBarWidth(boxWidth int) int {
	barWidth := boxWidth - barPaddingWidth
	barWidth = max(barWidth, minProgressBarWidth)
	barWidth = min(barWidth, progressBarWidth)
	return barWidth
}

// budgetSpend is what a cost command hands to budget evaluation.
type budgetSpend struct {
	// Results are allocated to scoped budgets, each counted by Basis.CostOf.
	Results []engine.CostResult
	// Total is the amount the global-only budget is compared with.
	Total float64
	// Basis says whether Total and Results are month-to-date spend or a
	// full-month estimate.
	Basis engine.SpendBasis
	// Period names the budget window above the banner when it differs from
	// the window the command shows; empty otherwise.
	Period string
	// Tags maps a result's ResourceID to the tags its tag budgets match
	// (engine.BudgetTagIndex). A result with no entry matches no tag budget.
	Tags map[string]map[string]string
}

// budgetConfigured reports whether any budget (global or scoped) is enabled.
func budgetConfigured() bool {
	cfg := config.GetGlobalConfig()
	return cfg != nil && cfg.Cost.HasBudget()
}

// writeBudgetPreamble separates the budget banner from the command output and
// names the budget window when it differs from the one shown.
func writeBudgetPreamble(cmd *cobra.Command, spend budgetSpend) {
	cmd.Println()
	if spend.Period != "" {
		cmd.Println("Budget period: " + spend.Period)
	}
}

// evaluateBudgetIfConfigured checks whether a global budget is configured and,
// if so, evaluates it against totalCost/currency on basis without rendering
// any output. It returns nil,nil when no budget is configured.
func evaluateBudgetIfConfigured(
	totalCost float64,
	currency string,
	basis engine.SpendBasis,
	overrides BudgetFlagOverrides,
) (*engine.BudgetStatus, error) {
	// Get the global configuration
	cfg := config.GetGlobalConfig()
	if cfg == nil || !cfg.Cost.HasBudget() {
		return nil, nil //nolint:nilnil // intentionally returns nil,nil when no budget configured
	}

	// Extract global budget from hierarchical config for legacy evaluation
	budgetsCfg := cfg.Cost.Budgets
	if budgetsCfg == nil || budgetsCfg.Global == nil {
		return nil, nil //nolint:nilnil // no global budget configured
	}

	budgetConfig := legacyBudgetConfig(budgetsCfg, overrides)

	// Create budget engine and evaluate
	budgetEngine := engine.NewBudgetEngine()
	status, err := budgetEngine.Evaluate(budgetConfig, totalCost, currency, basis)
	if err != nil {
		// Budget evaluation failed (e.g., currency mismatch)
		return nil, fmt.Errorf("evaluating budget: %w", err)
	}

	return status, nil
}

// renderBudgetIfConfigured evaluates and renders global budget status when configured.
// It returns nil,nil when no budget is configured.
func renderBudgetIfConfigured(
	cmd *cobra.Command,
	spend budgetSpend,
	currency string,
	overrides BudgetFlagOverrides,
) (*engine.BudgetStatus, error) {
	status, err := evaluateBudgetIfConfigured(spend.Total, currency, spend.Basis, overrides)
	if err != nil || status == nil {
		return status, err
	}

	writeBudgetPreamble(cmd, spend)

	// Render the budget status using this command's accessibility flags.
	if renderErr := renderBudgetForAccess(cmd.OutOrStdout(), status, accessibilityFromCmd(cmd)); renderErr != nil {
		return status, renderErr
	}

	return status, nil
}

// BudgetRenderResult holds the result of budget rendering for exit code evaluation.
// It can contain either a legacy BudgetStatus or a ScopedBudgetResult.
type BudgetRenderResult struct {
	// LegacyStatus is set when using legacy budget configuration.
	LegacyStatus *engine.BudgetStatus
	// ScopedResult is set when using scoped budget configuration.
	ScopedResult *engine.ScopedBudgetResult
}

// renderBudgetWithScope renders budget status using either scoped or legacy budgets.
// It automatically detects which configuration style is in use and renders appropriately.
// The scopeFilter parameter is only used when scoped budgets are configured.
//
// This is the main entry point for budget rendering in cost commands.
// When evaluation succeeds but rendering fails, it returns the evaluated result
// together with the render error, so callers can still act on the result.
func renderBudgetWithScope(
	cmd *cobra.Command,
	spend budgetSpend,
	currency string,
	scopeFilter string,
	overrides BudgetFlagOverrides,
) (*BudgetRenderResult, error) {
	cfg := config.GetGlobalConfig()
	if cfg == nil {
		return nil, nil //nolint:nilnil // intentionally returns nil,nil when no config
	}

	// Check if scoped budgets are configured (provider/tag/type)
	budgetsCfg := cfg.Cost.Budgets
	if budgetsCfg != nil && budgetsCfg.HasScopedBudgets() {
		// Use scoped budget rendering
		result, err := renderScopedBudgetIfConfigured(cmd, spend, scopeFilter, overrides)
		if result == nil {
			return nil, err
		}
		return &BudgetRenderResult{ScopedResult: result}, err
	}

	// Fall back to legacy budget rendering
	status, err := renderBudgetIfConfigured(cmd, spend, currency, overrides)
	if status == nil {
		return nil, err
	}
	return &BudgetRenderResult{LegacyStatus: status}, err
}

// evaluateBudgetWithScope evaluates budgets without rendering output.
// It supports both scoped and legacy budget configurations.
func evaluateBudgetWithScope(
	cmd *cobra.Command,
	spend budgetSpend,
	currency string,
	overrides BudgetFlagOverrides,
) (*BudgetRenderResult, error) {
	cfg := config.GetGlobalConfig()
	if cfg == nil {
		return nil, nil //nolint:nilnil // intentionally returns nil,nil when no config
	}

	budgetsCfg := cfg.Cost.Budgets
	if budgetsCfg != nil && budgetsCfg.HasScopedBudgets() {
		result := evaluateScopedBudgetIfConfigured(cmd, spend, overrides)
		return &BudgetRenderResult{ScopedResult: result}, nil
	}

	status, err := evaluateBudgetIfConfigured(spend.Total, currency, spend.Basis, overrides)
	if err != nil {
		return nil, err
	}
	return &BudgetRenderResult{LegacyStatus: status}, nil
}

// checkBudgetExitFromResult evaluates whether the CLI should exit based on budget result.
// It handles both legacy and scoped budget results.
func checkBudgetExitFromResult(cmd *cobra.Command, result *BudgetRenderResult, evalErr error) error {
	// Handle evaluation errors first - propagate them consistently
	if evalErr != nil {
		return checkBudgetExit(cmd, nil, evalErr)
	}

	if result == nil {
		return checkBudgetExit(cmd, nil, nil)
	}

	if result.LegacyStatus != nil {
		return checkBudgetExit(cmd, result.LegacyStatus, nil)
	}

	// For scoped budgets, check if any scope is critical/exceeded
	if result.ScopedResult != nil && result.ScopedResult.HasCriticalBudgets() {
		return checkScopedBudgetExit(cmd, result.ScopedResult)
	}

	return nil
}

// checkScopedBudgetExit checks whether any critical/exceeded scoped budget should trigger a non-zero exit.
func checkScopedBudgetExit(cmd *cobra.Command, scopedResult *engine.ScopedBudgetResult) error {
	isDebug := cmd.Flag("debug") != nil && cmd.Flag("debug").Changed
	reason := fmt.Sprintf("budget exceeded: %d critical scope(s)", len(scopedResult.CriticalScopes))

	if isDebug {
		cmd.PrintErrf("DEBUG: %s: %v\n", reason, scopedResult.CriticalScopes)
	}

	cfg := config.GetGlobalConfig()
	if cfg == nil {
		return nil
	}

	budgetsCfg := cfg.Cost.Budgets
	if budgetsCfg == nil {
		return nil
	}

	// A breached scope whose exit code is 0 only warns, so keep scanning: a
	// later breached scope with a nonzero code still fails the run.
	warnOnly := false
	for _, status := range scopedResult.AllScopes() {
		if status == nil {
			continue
		}
		if status.Health != pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_CRITICAL &&
			status.Health != pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_EXCEEDED {
			continue
		}
		if !budgetsCfg.GetEffectiveExitOnThreshold(status.Budget.ShouldExitOnThreshold()) {
			continue
		}
		exitCode := budgetsCfg.GetEffectiveExitCode(status.Budget.GetExitCode())
		if exitCode != 0 {
			return budgetExitResult(cmd, exitCode, reason)
		}
		warnOnly = true
	}
	if warnOnly {
		return budgetExitResult(cmd, 0, reason)
	}

	return nil
}

// evaluateScopedBudgetIfConfigured evaluates scoped budgets without rendering output.
// Returns nil when scoped budgets are not configured.
func evaluateScopedBudgetIfConfigured(
	cmd *cobra.Command,
	spend budgetSpend,
	overrides BudgetFlagOverrides,
) *engine.ScopedBudgetResult {
	cfg := config.GetGlobalConfig()
	if cfg == nil {
		return nil
	}
	return scopedBudgetResult(cmd.Context(), cfg.Cost.Budgets, spend, overrides)
}

// scopedBudgetResult allocates spend to every configured scope and evaluates
// each one. It is the single scoped evaluation behind budget exit codes and
// overview's budget display. Returns nil when budgets are disabled or only a
// global budget is configured.
func scopedBudgetResult(
	ctx context.Context,
	budgetsCfg *config.BudgetsConfig,
	spend budgetSpend,
	overrides BudgetFlagOverrides,
) *engine.ScopedBudgetResult {
	if budgetsCfg == nil || !budgetsCfg.IsEnabled() || !budgetsCfg.HasScopedBudgets() {
		return nil
	}
	eval := engine.NewScopedBudgetEvaluator(budgetsCfg)
	return evaluateScopedBudgets(ctx, eval, budgetsCfg, spend, overrides)
}

// renderScopedBudgetIfConfigured renders scoped budget status if configured.
// It uses the hierarchical budget configuration with provider, tag, and type scopes.
// The scopeFilter parameter controls which scopes are displayed.
//
// This function is used when scoped budgets (provider/tag/type) are configured.
// For global-only budgets, use renderBudgetIfConfigured instead.
//
// Returns the ScopedBudgetResult for exit code evaluation, or nil if no budgets configured.
func renderScopedBudgetIfConfigured(
	cmd *cobra.Command,
	spend budgetSpend,
	scopeFilter string,
	overrides BudgetFlagOverrides,
) (*engine.ScopedBudgetResult, error) {
	result := evaluateScopedBudgetIfConfigured(cmd, spend, overrides)
	if result == nil {
		return nil, nil //nolint:nilnil // intentionally returns nil,nil when no scoped budget configured
	}

	writeBudgetPreamble(cmd, spend)

	// Render the scoped budget status
	filter := NewBudgetScopeFilter(scopeFilter)
	if renderErr := RenderScopedBudgetStatus(
		cmd.OutOrStdout(),
		result,
		filter,
		accessibilityFromCmd(cmd),
	); renderErr != nil {
		return result, renderErr
	}

	return result, nil
}

// scopedSpend is the spend allocated to each budget scope.
type scopedSpend struct {
	global   float64
	provider map[string]float64
	tag      map[string]float64
	typ      map[string]float64
	warnings []string
}

// allocateScopedSpend counts each of spend.Results toward the global scope,
// its provider, every type budget that covers its type, and the highest-priority
// tag budget its resource's spend.Tags match. Priority-tie warnings are kept
// once each. It reports false when ctx ends first.
func allocateScopedSpend(
	ctx context.Context,
	eval *engine.ScopedBudgetEvaluator,
	spend budgetSpend,
) (scopedSpend, bool) {
	allocated := scopedSpend{
		provider: make(map[string]float64),
		tag:      make(map[string]float64),
		typ:      make(map[string]float64),
	}
	for _, cost := range spend.Results {
		if ctx.Err() != nil {
			return allocated, false
		}
		amount := spend.Basis.CostOf(cost)
		allocated.global += amount

		if provider := eval.AllocateCostToProvider(ctx, cost.ResourceType, amount).Provider; provider != "" {
			allocated.provider[provider] += amount
		}

		tagAllocation := eval.AllocateCostToTag(ctx, cost.ResourceType, spend.Tags[cost.ResourceID], amount)
		if tagAllocation.SelectedTagBudget != "" {
			allocated.tag[tagAllocation.SelectedTagBudget] += amount
		}
		for _, warning := range tagAllocation.Warnings {
			if !slices.Contains(allocated.warnings, warning) {
				allocated.warnings = append(allocated.warnings, warning)
			}
		}

		for _, key := range eval.TypeBudgetKeys(cost.ResourceType) {
			allocated.typ[key] += amount
		}
	}
	return allocated, true
}

// evaluateScopedBudgets allocates spend.Results to scopes (allocateScopedSpend)
// and calculates budget statuses. spend.Basis decides which amount of each
// cost counts (engine.SpendBasis.CostOf) and how each scope is forecast.
func evaluateScopedBudgets(
	ctx context.Context,
	eval *engine.ScopedBudgetEvaluator,
	cfg *config.BudgetsConfig,
	spend budgetSpend,
	overrides BudgetFlagOverrides,
) *engine.ScopedBudgetResult {
	basis := spend.Basis
	result := &engine.ScopedBudgetResult{
		ByProvider: make(map[string]*engine.ScopedBudgetStatus),
		ByType:     make(map[string]*engine.ScopedBudgetStatus),
	}

	allocated, complete := allocateScopedSpend(ctx, eval, spend)
	if !complete {
		return result // Return partial result on cancellation
	}
	// Calculate global status
	if cfg.Global != nil {
		globalBudget := withBudgetFlagOverrides(cfg.Global, overrides)
		result.Global = engine.CalculateProviderBudgetStatus("", globalBudget, allocated.global, basis)
		result.Global.ScopeType = engine.ScopeTypeGlobal
		result.Global.ScopeKey = ""
	}

	// Calculate provider statuses (skip nil budgets)
	for provider, budget := range cfg.Providers {
		if budget == nil {
			continue
		}
		if indexed := eval.GetProviderBudget(provider); indexed != nil && indexed != budget {
			continue
		}
		amount := allocated.provider[resourcetype.NormalizeProvider(provider)]
		status := engine.CalculateProviderBudgetStatus(provider, budget, amount, basis)
		result.ByProvider[provider] = status
	}

	// Calculate tag statuses
	for _, tagBudget := range cfg.Tags {
		if tagBudget.IsDisabled() {
			continue
		}
		amount := allocated.tag[tagBudget.Selector]
		status := engine.CalculateTagBudgetStatus(&tagBudget, amount, basis)
		result.ByTag = append(result.ByTag, status)
	}

	// Calculate type statuses (skip nil budgets)
	for resourceType, budget := range cfg.Types {
		if budget == nil {
			continue
		}
		amount := allocated.typ[resourceType]
		result.ByType[resourceType] = engine.CalculateTypeBudgetStatus(resourceType, budget, amount, basis)
	}

	// Calculate overall health (worst wins)
	healthStatuses := collectHealthStatuses(result)
	result.OverallHealth = engine.AggregateHealthStatuses(healthStatuses)

	// Identify critical scopes
	result.CriticalScopes = identifyCriticalScopes(result)
	result.Warnings = allocated.warnings

	return result
}

// collectHealthStatuses gathers all health statuses from a scoped budget result.
func collectHealthStatuses(result *engine.ScopedBudgetResult) []pbc.BudgetHealthStatus {
	var statuses []pbc.BudgetHealthStatus

	if result.Global != nil {
		statuses = append(statuses, result.Global.Health)
	}

	for _, status := range result.ByProvider {
		statuses = append(statuses, status.Health)
	}

	for _, status := range result.ByTag {
		statuses = append(statuses, status.Health)
	}

	for _, status := range result.ByType {
		statuses = append(statuses, status.Health)
	}

	return statuses
}

// identifyCriticalScopes returns scope identifiers with CRITICAL or EXCEEDED status.
func identifyCriticalScopes(result *engine.ScopedBudgetResult) []string {
	var critical []string

	isCritical := func(health pbc.BudgetHealthStatus) bool {
		return health == pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_CRITICAL ||
			health == pbc.BudgetHealthStatus_BUDGET_HEALTH_STATUS_EXCEEDED
	}

	if result.Global != nil && isCritical(result.Global.Health) {
		critical = append(critical, "global")
	}

	for key, status := range result.ByProvider {
		if isCritical(status.Health) {
			critical = append(critical, "provider:"+key)
		}
	}

	for _, status := range result.ByTag {
		if isCritical(status.Health) {
			critical = append(critical, "tag:"+status.ScopeKey)
		}
	}

	for key, status := range result.ByType {
		if isCritical(status.Health) {
			critical = append(critical, "type:"+key)
		}
	}

	return critical
}

// BudgetExitError is a sentinel error that carries an exit code for budget threshold violations.
// It is used to communicate the exit code from budget evaluation to the CLI layer.
type BudgetExitError struct {
	ExitCode int
	Reason   string
}

func (e *BudgetExitError) Error() string {
	return e.Reason
}

// toAxExitError converts a *BudgetExitError into an *ax.Error carrying the same
// user-configured exit code (0-255, set via the --exit-code flag), so the code
// survives ax.Execute's exit-code resolution instead of being forced into ax's
// default ExitInternal bucket. Non-budget errors are returned unchanged. The
// original *BudgetExitError is preserved as the cause, so existing callers doing
// [errors.As](err, &budgetErr) against the command's returned error keep working.
func toAxExitError(ctx context.Context, err error) error {
	var budgetErr *BudgetExitError
	if !errors.As(err, &budgetErr) {
		return err
	}
	return ax.NewError(ctx, "budget_exceeded", budgetErr.Reason,
		ax.WithErrorExitCode(budgetErr.ExitCode),
		ax.WithErrorCause(budgetErr))
}

// checkBudgetExit evaluates whether the CLI should exit based on budget status.
// It returns a BudgetExitError with the appropriate exit code if a threshold was exceeded
// and exit_on_threshold is enabled, or nil if no exit is needed.
//
// For budget evaluation errors (FR-009), it returns a BudgetExitError with code 1.
// budgetExitResult is the one exit rule for a breached budget, global or
// scoped: exit code 0 is warning-only (stderr, no error), and any other code
// fails the run with that code.
func budgetExitResult(cmd *cobra.Command, exitCode int, reason string) error {
	if exitCode == 0 {
		cmd.PrintErrf("WARNING: %s\n", reason)
		return nil
	}
	return &BudgetExitError{ExitCode: exitCode, Reason: reason}
}

func checkBudgetExit(cmd *cobra.Command, status *engine.BudgetStatus, evalErr error) error {
	isDebug := cmd.Flag("debug") != nil && cmd.Flag("debug").Changed

	// FR-009: Budget evaluation errors return exit code 1
	if evalErr != nil {
		// Log the error for debugging
		if isDebug {
			cmd.PrintErrf("DEBUG: budget evaluation error: %v\n", evalErr)
		}
		return &BudgetExitError{
			ExitCode: engine.ExitCodeBudgetEvaluationError,
			Reason:   fmt.Sprintf("budget evaluation failed: %v", evalErr),
		}
	}

	// No status means no budget configured - no exit needed
	if status == nil {
		return nil
	}

	// Check if we should exit based on threshold violation
	if status.ShouldExit() {
		exitCode := status.GetExitCode()
		reason := status.ExitReason()

		// Log exit reason when debug is enabled
		if isDebug {
			cmd.PrintErrf("DEBUG: %s\n", reason)
		}

		return budgetExitResult(cmd, exitCode, reason)
	}

	return nil
}
