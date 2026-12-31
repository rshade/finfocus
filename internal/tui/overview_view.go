package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rshade/finfocus/internal/support"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/viewmodel"
)

// stateOnlyFootnote returns the footnote appended to the list view when costs
// are projected from current state without a fresh pulumi preview.
// It derives the hours-per-month value from engine.HoursPerMonth to stay in
// sync with the canonical constant used for all cost projections.
func stateOnlyFootnote() string {
	return fmt.Sprintf("* projected at current state (%dh/mo)", engine.HoursPerMonth)
}

// View renders the current view (Bubble Tea interface).
func (m OverviewModel) View() tea.View {
	var content string
	switch m.state {
	case ViewStateQuitting:
		content = ""
	case ViewStateError:
		content = fmt.Sprintf("Error: %v\n", m.err)
	case ViewStateInitializing:
		content = m.renderInitializingView()
	case ViewStateLoading:
		content = m.renderLoadingView()
	case ViewStateDetail:
		content = m.renderDetailView()
	case ViewStateList:
		content = m.renderListView()
	default:
		content = ""
	}
	v := tea.NewView(content)
	v.AltScreen = true
	return v
}

// renderInitializingView renders the banner and phase checklist during the
// initializing state (before data is available). When the passphrase prompt
// is active it replaces the checklist with an inline password input.
func (m OverviewModel) renderInitializingView() string {
	banner := RenderBanner(m.width)

	// Passphrase prompt replaces checklist when active.
	if m.showPassphraseInput {
		prompt := lipgloss.JoinVertical(lipgloss.Left,
			WarningStyle.Render("This stack uses passphrase encryption."),
			"",
			LabelStyle.Render("Enter PULUMI_CONFIG_PASSPHRASE: ")+m.passphraseInput.View(),
			SubtleStyle.Render("(hidden — press Enter to continue, Esc to cancel)"),
		)
		bannerW := lipgloss.Width(banner)
		constrainedPrompt := lipgloss.NewStyle().Width(bannerW).Render(prompt)
		return lipgloss.JoinVertical(lipgloss.Center, banner, "", constrainedPrompt, "")
	}

	// Phase checklist
	spinnerView := ""
	if m.loadingState != nil {
		spinnerView = m.loadingState.spinner.View()
	}
	lines := make([]string, 0, len(phaseNames))
	for i := range phaseNames {
		name := m.phaseLabel(i)
		switch {
		case i < m.currentPhaseIndex:
			lines = append(lines, OKStyle.Render("  ✓ "+name))
		case i == m.currentPhaseIndex:
			lines = append(lines, InfoStyle.Render("  "+spinnerView+" "+name+"..."))
		default:
			lines = append(lines, SubtleStyle.Render("  · "+name))
		}
	}

	checklist := lipgloss.NewStyle().
		Width(m.width-borderPadding).
		Padding(1, 2). //nolint:mnd // View padding.
		Render(strings.Join(lines, "\n"))
	return lipgloss.JoinVertical(lipgloss.Center, banner, "", checklist, "")
}

// phaseLabel returns the checklist label for phase i: the reported override
// when one exists, otherwise the default from phaseNames.
func (m OverviewModel) phaseLabel(i int) string {
	if i < len(m.phaseLabels) && m.phaseLabels[i] != "" {
		return m.phaseLabels[i]
	}
	return phaseNames[i]
}

// renderLoadingView renders the loading spinner with progress banner.
func (m OverviewModel) renderLoadingView() string {
	banner := m.renderProgressBanner()
	spinner := "Loading..."

	return lipgloss.JoinVertical(lipgloss.Left, banner, spinner)
}

// renderProgressBanner displays loading progress at the top of the screen.
func (m OverviewModel) renderProgressBanner() string {
	if m.progressMsg == "" {
		return ""
	}

	return InfoStyle.
		Width(m.width-borderPadding).
		Padding(0, 1).
		Render(m.progressMsg)
}

// renderListView renders the main table view with optional filter input.
func (m OverviewModel) renderListView() string {
	var sections []string

	// Progress banner (shown during progressive loading)
	if m.loadedCount < m.totalCount && m.progressMsg != "" {
		sections = append(sections, m.renderProgressBanner())
	}

	// Table
	sections = append(sections, m.table.View())

	var changes support.Summary
	now := time.Now()
	for _, row := range m.allRows {
		if row.SupportDisplay != "" && row.Source.CountsProjected() {
			changes.Add(row.ProjectedCost.SupportLifecycle, row.ProjectedCost.Currency, now)
		}
	}
	sections = append(sections, changes.Notes()...)
	if summary := m.renderPolicySummary(); summary != "" {
		sections = append(sections, summary)
	}
	// Pagination footer
	if m.paginationEnabled {
		sections = append(sections, m.renderPaginationFooter())
	}

	// Budget health footer (async-loaded, appears when budget data arrives)
	if budgetFooter := renderBudgetFooter(m); budgetFooter != "" {
		sections = append(sections, budgetFooter)
	}

	// Status bar with sort/filter indicators
	statusBar := m.renderStatusBar()
	sections = append(sections, statusBar)

	if hint := renderWebHint(m.width); hint != "" {
		sections = append(sections, hint)
	}

	// Filter input (if active)
	if m.showFilter {
		filterView := LabelStyle.Render("Filter: ") + m.textInput.View()
		sections = append(sections, filterView)
	}

	// Footer footnote for state-only mode (after filter so filter appears above footnote).
	if m.isStateOnly && !m.previewLoaded {
		footnote := SubtleStyle.Render(stateOnlyFootnote())
		sections = append(sections, footnote)
	}

	if m.sourceWarning != "" {
		sections = append(sections, m.renderSourceWarning())
	}

	// Cluster expansion footnotes (live data preferred, assumed context).
	for _, note := range m.expansionNotes {
		sections = append(sections, SubtleStyle.Render("† "+note))
	}

	return lipgloss.JoinVertical(lipgloss.Left, sections...)
}

// renderSourceWarning renders the incomplete-inventory notice wrapped to the
// terminal width, so a long safe notice never overflows or gets clipped.
func (m OverviewModel) renderSourceWarning() string {
	style := SubtleStyle
	if m.width > 0 {
		style = style.Width(m.width)
	}
	return style.Render("Warning: " + m.sourceWarning)
}

// sourceWarningRows returns how many terminal rows the wrapped warning uses.
func (m OverviewModel) sourceWarningRows() int {
	if m.sourceWarning == "" {
		return 0
	}
	return lipgloss.Height(m.renderSourceWarning())
}

const (
	webHintLongForm  = "[w] web dashboard · finfocus --web"
	webHintShortForm = "[w] web"
)

// renderWebHint returns the dashboard hint for the list view. The long form
// is used when it fits in width, otherwise the short form, otherwise an empty
// string so the caller omits the line. The result is at most width columns.
func renderWebHint(width int) string {
	if width <= 0 {
		return ""
	}
	long := SubtleStyle.Render(webHintLongForm)
	if lipgloss.Width(long) <= width {
		return long
	}
	short := SubtleStyle.Render(webHintShortForm)
	if lipgloss.Width(short) <= width {
		return short
	}
	return ""
}

// renderStatusBar displays current sort field, filter status, and preview hints.
func (m OverviewModel) renderStatusBar() string {
	sortLabel := m.getSortLabel()
	filterStatus := ""
	stackPrefix := ""

	if m.stackName != "" {
		stackPrefix = fmt.Sprintf("Stack: %s | ", m.stackName)
	}

	if m.textInput.Value() != "" {
		filterStatus = fmt.Sprintf(" | Filtered: %d/%d", len(m.rows), len(m.allRows))
	}

	var status string
	switch {
	case m.isPreviewLoading:
		// Show elapsed timer while preview is loading.
		elapsed := formatPreviewElapsed(m.previewElapsed)
		status = fmt.Sprintf(
			"%sLoading pending changes (%s)%s | Sort: %s | Press 's' to cycle, '/' to filter, 'q' to quit",
			stackPrefix, elapsed, filterStatus, sortLabel,
		)
	case m.isStateOnly && !m.previewLoaded:
		// Offer 'p' hint when in state-only mode and preview not loaded.
		detectFailed := ""
		if m.detectErrMsg != "" {
			detectFailed = " (change detection failed)"
		}
		status = fmt.Sprintf(
			"%sSort: %s%s | [p] load pending changes%s | Press 's' to cycle, '/' to filter, 'q' to quit",
			stackPrefix, sortLabel, filterStatus, detectFailed,
		)
	default:
		status = fmt.Sprintf(
			"%sSort: %s%s | Press 's' to cycle, '/' to filter, 'q' to quit",
			stackPrefix, sortLabel, filterStatus,
		)
	}
	return SubtleStyle.Render(status)
}

// formatPreviewElapsed formats a duration as M:SS for the elapsed preview timer.
func formatPreviewElapsed(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	secs := int(d.Seconds())
	return fmt.Sprintf("%d:%02d", secs/60, secs%60) //nolint:mnd // Time formatting.
}

// getSortLabel returns the human-readable label for the current sort field.
func (m OverviewModel) getSortLabel() string {
	switch m.sortBy {
	case SortByCost:
		return "Cost"
	case SortByName:
		return "Name"
	case SortByType:
		return columnTitleType
	case SortByDelta:
		return columnTitleDelta
	default:
		return "Unknown"
	}
}

// renderDetailView renders the detail view for a selected resource.
func (m OverviewModel) renderDetailView() string {
	shown, _ := visibleDetail(m.renderDetailViewForDay(time.Now().Day()), m.detailScroll, m.height)
	return shown
}

// renderDetailViewForDay is the testable core of renderDetailView.
// It accepts a fixed dayOfMonth so golden file tests produce deterministic output.
func (m OverviewModel) renderDetailViewForDay(dayOfMonth int) string {
	if m.selected < 0 || m.selected >= len(m.rows) {
		return msgSelectedOutOfBounds
	}

	row := m.rows[m.selected]
	var content strings.Builder

	// Header and metadata
	content.WriteString(HeaderStyle.Render("RESOURCE DETAIL"))
	content.WriteString("\n\n")
	content.WriteString(LabelStyle.Render("URN:    "))
	content.WriteString(ValueStyle.Render(row.URN))
	content.WriteString("\n")
	content.WriteString(LabelStyle.Render("Type:   "))
	content.WriteString(ValueStyle.Render(row.Type))
	content.WriteString("\n")
	content.WriteString(LabelStyle.Render("Status: "))
	content.WriteString(ValueStyle.Render(row.Status.String()))
	content.WriteString("\n\n")

	// Property changes (why the delta)
	renderDetailPropertyChanges(&content, row)

	// Cost sections
	renderDetailActualCost(&content, row)
	renderDetailProjectedCost(&content, row)
	renderDetailCostImpactForDay(&content, row, dayOfMonth)
	renderDetailCostDrift(&content, row)
	renderDetailPolicy(&content, row)
	renderDetailRecommendations(&content, row)
	renderDetailUnpriced(&content, row)
	renderDetailError(&content, row)
	if m.graphLoaded {
		renderDetailBlastRadius(&content, m.blastRadiusFor(row))
	}

	// Budget status section (async-loaded, appears when budget data arrives)
	if budgetSection := renderDetailBudgetStatus(m); budgetSection != "" {
		content.WriteString(budgetSection)
	}

	content.WriteString(SubtleStyle.Render("\nPress ESC to return"))

	body := BoxStyle.Width(m.width - borderPadding).Render(content.String())
	if m.history != nil {
		if section := m.history.View().Content; section != "" {
			body += "\n" + section
		}
	}
	return body
}

// renderDetailActualCost writes actual cost details to the builder.
func renderDetailActualCost(content *strings.Builder, row engine.OverviewRowResult) {
	if row.ActualCost == nil {
		return
	}
	content.WriteString(HeaderStyle.Render("ACTUAL COST (MTD)"))
	content.WriteString("\n")
	content.WriteString(LabelStyle.Render("  Total: "))
	content.WriteString(ValueStyle.Render(engine.FormatOverviewCurrency(row.ActualCost.MTDCost)))
	content.WriteString("\n")
	if row.ActualCost.CalculatedCost != 0 {
		content.WriteString(LabelStyle.Render("  Billed: "))
		content.WriteString(ValueStyle.Render(engine.FormatOverviewCurrency(row.ActualCost.BilledCost)))
		content.WriteString("\n")
		content.WriteString(LabelStyle.Render("  Calculated: "))
		content.WriteString(ValueStyle.Render(engine.FormatOverviewCurrency(row.ActualCost.CalculatedCost)))
		content.WriteString("\n")
		content.WriteString(LabelStyle.Render("  Billed through: "))
		content.WriteString(ValueStyle.Render(row.ActualCost.BilledThrough))
		content.WriteString("\n")
		writeDetailBasisNote(content, engine.CalculatedActualNote(row.ActualCost.BilledThrough))
	}
	renderBreakdown(content, row.ActualCost.Breakdown)
	content.WriteString("\n")
}

// renderDetailProjectedCost writes projected cost details to the builder.
func renderDetailProjectedCost(content *strings.Builder, row engine.OverviewRowResult) {
	if row.ProjectedCost == nil {
		if row.BasisNote != "" {
			content.WriteString(HeaderStyle.Render("PROJECTED COST (Monthly)"))
			content.WriteString("\n")
			writeDetailBasisNote(content, row.BasisNote)
			content.WriteString("\n")
		}
		return
	}
	content.WriteString(HeaderStyle.Render("PROJECTED COST (Monthly)"))
	content.WriteString("\n")
	content.WriteString(LabelStyle.Render("  Total: "))
	content.WriteString(ValueStyle.Render(engine.FormatOverviewCurrency(row.ProjectedCost.MonthlyCost)))
	content.WriteString("\n")
	if row.SupportDisplay != "" {
		content.WriteString(LabelStyle.Render("  Support: "))
		content.WriteString(ValueStyle.Render(row.SupportDisplay))
		content.WriteString("\n")
	}
	content.WriteString(row.Source.LicenseDisplay())
	if row.LifetimeDisplay != "" {
		content.WriteString(LabelStyle.Render("  Lifetime: "))
		content.WriteString(ValueStyle.Render(row.LifetimeDisplay))
		content.WriteString("\n")
	}
	if row.SpotDisplay != "" {
		content.WriteString(LabelStyle.Render("  Pricing: "))
		content.WriteString(SpotStyle.Render(row.SpotDisplay))
		content.WriteString("\n")
	}
	if row.BasisDisplay != "" {
		content.WriteString(LabelStyle.Render("  Basis: "))
		content.WriteString(ValueStyle.Render(row.BasisDisplay))
		content.WriteString("\n")
	}
	if row.BasisNote != "" {
		writeDetailBasisNote(content, row.BasisNote)
	}
	renderBreakdown(content, row.ProjectedCost.Breakdown)
	content.WriteString("\n")
}

func writeDetailBasisNote(content *strings.Builder, note string) {
	content.WriteString(LabelStyle.Render("  Note: "))
	content.WriteString(ValueStyle.Render(note))
	content.WriteString("\n")
}

// renderDetailCostImpactForDay writes the cost impact section for resources with
// pending changes (updating, replacing, creating, deleting) and for an active
// one whose price a referenced resource changes. For other active resources this
// section is not shown — drift covers that case.
//
// It accepts a fixed dayOfMonth for the sub-line extrapolation display;
// the delta value itself is read from the pre-computed Delta field.
func renderDetailCostImpactForDay(content *strings.Builder, row engine.OverviewRowResult, dayOfMonth int) {
	if row.Status == engine.StatusActive && !row.Source.PriceMovedByReference() {
		return
	}

	if row.Delta == nil {
		return
	}
	delta := *row.Delta

	content.WriteString(HeaderStyle.Render("COST IMPACT"))
	content.WriteString("\n")

	fields := viewmodel.OverviewImpactDisplay(row, dayOfMonth)
	for _, field := range fields[:len(fields)-1] {
		label := "  " + field.Name + ": "
		if field.Name == "After Change" {
			label = "  After Change:           "
		}
		content.WriteString(LabelStyle.Render(label))
		content.WriteString(ValueStyle.Render(field.Value))
		content.WriteString("\n")
	}

	content.WriteString(LabelStyle.Render("  Delta:                  "))
	deltaStyle := ValueStyle
	if delta > 0 {
		deltaStyle = WarningStyle
	} else if delta < 0 {
		deltaStyle = OKStyle
	}
	content.WriteString(deltaStyle.Render(fields[len(fields)-1].Value))
	content.WriteString("\n\n")
}

// renderDetailCostDrift writes cost drift details to the builder.
func renderDetailCostDrift(content *strings.Builder, row engine.OverviewRowResult) {
	if row.CostDrift == nil {
		return
	}
	content.WriteString(HeaderStyle.Render("COST DRIFT"))
	content.WriteString("\n")
	for _, field := range viewmodel.OverviewDriftDisplay(row) {
		content.WriteString(LabelStyle.Render("  " + field.Name + ": "))
		style := ValueStyle
		if field.Name == "Drift" && row.CostDrift.IsWarning {
			style = WarningStyle
		}
		content.WriteString(style.Render(field.Value))
		if field.Name != "Drift" {
			content.WriteString("\n")
		}
	}
	content.WriteString("\n\n")
}

// renderDetailPolicy writes each rule's outcome for the resource.
func renderDetailPolicy(content *strings.Builder, row engine.OverviewRowResult) {
	policy := row.Source.Policy
	if policy == nil {
		return
	}
	content.WriteString(HeaderStyle.Render("POLICY"))
	content.WriteString("\n")
	if len(policy.Outcomes) == 0 {
		content.WriteString(ValueStyle.Render("  No policy rule applies to this resource."))
		content.WriteString("\n")
	}
	for _, outcome := range policy.Outcomes {
		content.WriteString(ValueStyle.Render("  " + outcome.Line()))
		content.WriteString("\n")
	}
	content.WriteString("\n")
}

// renderDetailRecommendations writes active (non-dismissed) recommendations to
// the builder. Dismissed and snoozed recommendations are excluded from the
// detail view — they are only reflected in the count badge.
func renderDetailRecommendations(content *strings.Builder, row engine.OverviewRowResult) {
	active := viewmodel.OverviewDetailRecommendations(row.Recommendations)
	if len(active) == 0 {
		return
	}
	content.WriteString(HeaderStyle.Render("RECOMMENDATIONS"))
	content.WriteString("\n")
	for i, rec := range active {
		fmt.Fprintf(content, "  %d. %s\n", i+1, rec.Recommendation.Description)
		content.WriteString(LabelStyle.Render("     Savings: "))
		content.WriteString(ValueStyle.Render(
			rec.SavingsDisplay,
		))
		content.WriteString("\n")
		if rec.SpotDisplay != "" {
			content.WriteString(LabelStyle.Render("     Pricing: "))
			content.WriteString(ValueStyle.Render(rec.SpotDisplay))
			content.WriteString("\n")
		}
	}
	content.WriteString("\n")
}

// renderDetailUnpriced writes why plugins did not price the resource.
func renderDetailUnpriced(content *strings.Builder, row engine.OverviewRowResult) {
	lines := row.Source.UnpricedLines(true)
	if len(lines) == 0 {
		return
	}
	content.WriteString(HeaderStyle.Render("NOT PRICED"))
	content.WriteString("\n")
	for _, line := range lines {
		content.WriteString(ValueStyle.Render("  " + line))
		content.WriteString("\n")
	}
	content.WriteString("\n")
}

// renderDetailError writes error details to the builder.
func renderDetailError(content *strings.Builder, row engine.OverviewRowResult) {
	if row.Error == nil {
		return
	}
	content.WriteString(HeaderStyle.Render("ERROR"))
	content.WriteString("\n")
	content.WriteString(CriticalStyle.Render(fmt.Sprintf("  Type: %s\n", row.Error.ErrorType.String())))
	content.WriteString(CriticalStyle.Render(fmt.Sprintf("  Message: %s\n", row.Error.Message)))
	content.WriteString("\n")
}

// maxDiffValueLen is the maximum display length for a property diff value.
// Values longer than this are truncated with an ellipsis.
const maxDiffValueLen = 40

// renderDetailPropertyChanges writes the property changes section to the builder.
// Only rendered when the resource has property diffs (update/replace operations).
func renderDetailPropertyChanges(content *strings.Builder, row engine.OverviewRowResult) {
	if len(row.PropertyDiffs) == 0 {
		return
	}
	content.WriteString(HeaderStyle.Render("PROPERTY CHANGES"))
	content.WriteString("\n")

	// Find the longest key (in runes) for alignment.
	maxKeyLen := 0
	for _, d := range row.PropertyDiffs {
		if n := utf8.RuneCountInString(d.Key); n > maxKeyLen {
			maxKeyLen = n
		}
	}

	changeStyle := lipgloss.NewStyle().Foreground(ColorHighlight).Bold(true)
	for _, d := range row.PropertyDiffs {
		// Pad using rune count to align correctly with multi-byte characters.
		keyRunes := []rune(d.Key)
		pad := maxKeyLen - len(keyRunes)
		padded := d.Key
		if pad > 0 {
			padded += strings.Repeat(" ", pad)
		}
		oldVal := truncateDiffValue(d.OldValue)
		if oldVal == "" {
			oldVal = "(none)"
		}
		newVal := truncateDiffValue(d.NewValue)
		if newVal == "" {
			newVal = "(none)"
		}
		content.WriteString(LabelStyle.Render(fmt.Sprintf("  %s: ", padded)))
		content.WriteString(ValueStyle.Render(oldVal))
		content.WriteString(ValueStyle.Render(" \u2192 "))
		content.WriteString(changeStyle.Render(newVal))
		content.WriteString("\n")
	}
	content.WriteString("\n")
}

// truncateDiffValue shortens a property diff value if it exceeds maxDiffValueLen runes.
// Uses rune-based slicing to avoid splitting multi-byte UTF-8 characters.
func truncateDiffValue(s string) string {
	runes := []rune(s)
	if len(runes) <= maxDiffValueLen {
		return s
	}
	const ellipsis = 3
	return string(runes[:maxDiffValueLen-ellipsis]) + "..."
}

// renderBreakdown writes a cost breakdown map to the builder.
// Keys are sorted for deterministic output.
func renderBreakdown(content *strings.Builder, breakdown map[string]float64) {
	if len(breakdown) == 0 {
		return
	}
	content.WriteString(LabelStyle.Render("  Breakdown:\n"))
	for _, item := range viewmodel.BreakdownDisplay(breakdown, false) {
		fmt.Fprintf(content, "    %s: %s\n", item.Name, item.CostDisplay)
	}
}
