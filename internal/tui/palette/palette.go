// Package palette defines the FinFocus brand color palette for terminal views.
package palette

import "charm.land/lipgloss/v2"

// Status colors aligned with the FinFocus brand identity.
// Contrast ratios listed as (vs #0B0F14 FinFocus canvas / vs #1E1E1E dark terminal / vs #000000).
//
//nolint:gochecknoglobals // Immutable color lookup values; var required because lipgloss.Color() returns color.Color interface.
var (
	// OK represents healthy and savings states using the FinFocus brand green text token (--color-green-high; 10.00 / 8.67 / 10.92).
	OK = lipgloss.Color("#34D399")
	// Warning represents approaching thresholds and warnings using accessible amber (8.95 / 7.76 / 9.78).
	Warning = lipgloss.Color("#F59E0B")
	// BudgetCritical represents critical (90-99%) budget thresholds in orange, distinct from Warning and Critical/Exceeded (6.86 / 5.95 / 7.49).
	BudgetCritical = lipgloss.Color("#F97316")
	// Critical represents errors and exceeded thresholds using accessible coral-red (6.95 / 6.03 / 7.59).
	Critical = lipgloss.Color("#F87171")
	// Info represents informational text and secondary series using sky blue, distinct from cyan Spot and Header (8.97 / 7.78 / 9.80).
	Info = lipgloss.Color("#38BDF8")
	// Spot represents spot pricing accents using the FinFocus brand cyan text token (--color-accent-high; 11.03 / 9.56 / 12.05).
	Spot = lipgloss.Color("#62D3EC")
)

// UI element colors aligned with the FinFocus brand identity.
//
//nolint:gochecknoglobals // Immutable color lookup values; var required because lipgloss.Color() returns color.Color interface.
var (
	// Header represents section and table headings using the FinFocus brand cyan token (--color-brand-blue; 7.16 / 6.21 / 7.82).
	Header = lipgloss.Color("#05ACD0")
	// Label represents field labels and secondary metadata using the FinFocus muted slate token (--color-muted; 7.50 / 6.50 / 8.19).
	Label = lipgloss.Color("#94A3B8")
	// Value represents primary content and values using the FinFocus light text token (--color-text; 18.37 / 15.93 / 20.07).
	Value = lipgloss.Color("#F8FAFC")
	// Border represents container and table borders using WCAG 3:1 slate chrome matching web --border (4.51 / 3.91 / 4.93).
	Border = lipgloss.Color("#6B7C93")
	// Highlight represents changed values and selected row foreground text (16.51 / 14.33 / 18.04; 4.60 on SelectedBg).
	Highlight = lipgloss.Color("#FEF08A")
	// Muted represents de-emphasized text using neutral slate that downsamples to bright black (ANSI 8) on
	// 16-color terminals, preserving WCAG AA contrast on dark terminals (5.80 / 5.03 / 6.33).
	Muted = lipgloss.Color("#898D99")
	// SelectedBg represents selected row background fill using brand cyan-teal with >=3:1 contrast against dark terminals (3.59 / 3.11 / 3.92).
	SelectedBg = lipgloss.Color("#0E7490")
	// Spinner represents loading indicators using the FinFocus brand green token (--color-brand-green; 6.84 / 5.93 / 7.47).
	Spinner = lipgloss.Color("#15AF7F")
	// Subtle represents supplementary notes and hints using the FinFocus muted slate token (--color-muted; 7.50 / 6.50 / 8.19).
	Subtle = lipgloss.Color("#94A3B8")
)

// Priority and chart series colors.
//
//nolint:gochecknoglobals // Immutable color lookup values; var required because lipgloss.Color() returns color.Color interface.
var (
	// PriorityCritical maps critical recommendation priority to Critical.
	PriorityCritical = Critical
	// PriorityHigh maps high recommendation priority to Warning.
	PriorityHigh = Warning
	// PriorityMedium represents medium recommendation priority using yellow that stays distinct from Warning after
	// downsampling (ANSI-256 185, ANSI 11) (12.77 / 11.08 / 13.96).
	PriorityMedium = lipgloss.Color("#E8D44D")
	// PriorityLow maps low recommendation priority to OK.
	PriorityLow = OK
	// SeriesPurple represents a categorical chart series hue distinct from cyan and green (7.27 / 6.31 / 7.95).
	SeriesPurple = lipgloss.Color("#C084FC")
	// SeriesPink represents a categorical chart series hue distinct from cyan, green, and purple (7.26 / 6.29 / 7.93).
	SeriesPink = lipgloss.Color("#F472B6")
)

// High-contrast status colors used when FINFOCUS_HIGH_CONTRAST or --high-contrast is enabled.
//
//nolint:gochecknoglobals // Immutable color lookup values; var required because lipgloss.Color() returns color.Color interface.
var (
	// HighContrastOK is the ANSI-256 bright green override for high-contrast mode.
	HighContrastOK = lipgloss.Color("46")
	// HighContrastWarning is the ANSI-256 bright yellow override for high-contrast mode.
	HighContrastWarning = lipgloss.Color("226")
	// HighContrastCritical is the ANSI-256 bright red override for high-contrast mode.
	HighContrastCritical = lipgloss.Color("196")
	// HighContrastHeader is the ANSI-256 bright white override for high-contrast mode.
	HighContrastHeader = lipgloss.Color("231")
)
