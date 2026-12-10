package tui

import "github.com/rshade/finfocus/internal/tui/palette"

// Status colors. Values and contrast ratios live in package palette.
//
//nolint:gochecknoglobals // Re-exported immutable color lookup values from palette; var required because color.Color is an interface.
var (
	// ColorOK marks healthy and savings states.
	ColorOK = palette.OK
	// ColorWarning marks approaching thresholds and warnings.
	ColorWarning = palette.Warning
	// ColorBudgetCritical marks the critical (90-99%) budget band.
	ColorBudgetCritical = palette.BudgetCritical
	// ColorCritical marks errors and exceeded thresholds.
	ColorCritical = palette.Critical
	// ColorInfo marks informational text and secondary series.
	ColorInfo = palette.Info
	// ColorSpot marks spot pricing accents.
	ColorSpot = palette.Spot
)

// UI element colors. Values and contrast ratios live in package palette.
//
//nolint:gochecknoglobals // Re-exported immutable color lookup values from palette; var required because color.Color is an interface.
var (
	// ColorHeader styles section and table headings.
	ColorHeader = palette.Header
	// ColorLabel styles field labels and secondary metadata.
	ColorLabel = palette.Label
	// ColorValue styles primary content and values.
	ColorValue = palette.Value
	// ColorBorder styles container and table borders.
	ColorBorder = palette.Border
	// ColorHighlight styles changed values and selected row text.
	ColorHighlight = palette.Highlight
	// ColorMuted styles de-emphasized text.
	ColorMuted = palette.Muted
	// ColorSelectedBg fills the selected row background.
	ColorSelectedBg = palette.SelectedBg
	// ColorSpinner styles loading indicators.
	ColorSpinner = palette.Spinner
	// ColorSubtle styles supplementary notes and hints.
	ColorSubtle = palette.Subtle
)

// Recommendation priority and chart series colors. Values and contrast ratios live in package palette.
//
//nolint:gochecknoglobals // Re-exported immutable color lookup values from palette; var required because color.Color is an interface.
var (
	// ColorPriorityCritical styles critical recommendation priority.
	ColorPriorityCritical = palette.PriorityCritical
	// ColorPriorityHigh styles high recommendation priority.
	ColorPriorityHigh = palette.PriorityHigh
	// ColorPriorityMedium styles medium recommendation priority.
	ColorPriorityMedium = palette.PriorityMedium
	// ColorPriorityLow styles low recommendation priority.
	ColorPriorityLow = palette.PriorityLow
	// ColorSeriesPurple is a categorical chart series hue.
	ColorSeriesPurple = palette.SeriesPurple
	// ColorSeriesPink is a categorical chart series hue.
	ColorSeriesPink = palette.SeriesPink
)
