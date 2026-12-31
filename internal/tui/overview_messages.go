package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/rshade/finfocus/internal/engine"
)

// OverviewLicensesReadyMsg updates inventory without replacing computed row values.
type OverviewLicensesReadyMsg map[string][]engine.LicenseAvailability

// OverviewPoliciesReadyMsg delivers the policy results, which are checked after
// the costs are shown. Nil Policies means there are none to show. AfterPreview
// marks the check of the previewed rows: an earlier check that finishes later is
// for rows the model no longer holds, so it is dropped.
type OverviewPoliciesReadyMsg struct {
	Policies     *engine.OverviewPolicies
	AfterPreview bool
}

// OverviewPreviewTickMsg is sent every second while preview is running.
// The TUI uses it to trigger an elapsed-time update (computed from m.previewLoadStart).
type OverviewPreviewTickMsg struct{}

// OverviewChangesReadyMsg is sent when pulumi preview completes.
// StatusByURN maps Pulumi URN strings to their ResourceStatus (creating/updating/etc.).
// Rows whose URN is absent retain StatusActive.
//
// If preview failed, StatusByURN is empty and HasChanges is false; the error
// is logged by the sender. The TUI remains usable in state-only mode.
//
// PricedRows are the rows the preview turned into updates or replacements, and
// unchanged rows that reference a resource it changes,
// already priced from their projected properties by the sender; the model
// replaces its row with the same URN by each one.
//
// AddedRows are the resources only the preview holds, already priced. The model
// appends each one it does not show yet.
type OverviewChangesReadyMsg struct {
	StatusByURN         map[string]engine.ResourceStatus
	PropertyDiffsByURN  map[string][]engine.PropertyDiff
	ProjectedPropsByURN map[string]map[string]any
	PricedRows          []engine.OverviewRow
	AddedRows           []engine.OverviewRow
	HasChanges          bool
	ChangeCount         int
}

// OverviewSetStateOnlyMsg is sent after OverviewDataReadyMsg when state-only
// loading is active. It sets isStateOnly=true and provides the on-demand
// preview command for the 'p' key binding. This cannot be embedded in
// OverviewDataReadyMsg because previewCmd is only built after plugin startup,
// which happens after initial data loading.
//
// DetectErrMsg is a short (≤60 chars) human-readable description of any error
// that occurred during change detection. When non-empty it is surfaced in the
// status bar so the user knows why state-only mode is active.
type OverviewSetStateOnlyMsg struct {
	PreviewCmd   tea.Cmd
	DetectErrMsg string
}

// BudgetDataReadyMsg delivers budget health data from the background fetch
// goroutine to the TUI model. It is sent once by the budget fetch goroutine
// in overviewInitAndEnrich(). The TUI stores the result and triggers a
// re-render of the list view footer and detail view budget section.
type BudgetDataReadyMsg struct {
	Result *engine.BudgetResult // Complete budget result (nil on failure)
	Error  error                // Fetch error (nil on success)
}

// OverviewExpansionReadyMsg is sent after enrichment completes when cluster
// expansion changed the row set (projected workloads re-parented, live
// allocation children added, or projected rows suppressed in favor of live
// data). Rows replaces the model's full row list; Notes are rendered as
// `†` footnotes in the list view.
type OverviewExpansionReadyMsg struct {
	Rows  []engine.OverviewRow
	Notes []string
}

// OverviewGraphReadyMsg delivers the stack's dependency graph to the model.
// It is sent when the pipeline publishes rows and again after a preview
// replaces the snapshot, so the BLAST RADIUS section follows the rows.
type OverviewGraphReadyMsg struct {
	Graph engine.DependencyGraph
}
