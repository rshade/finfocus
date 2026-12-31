package tui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/lipgloss/v2"

	"charm.land/bubbles/v2/table"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/tui/detail"
	"github.com/rshade/finfocus/internal/viewmodel"
)

// maxOverviewResourcesPerPage is the pagination threshold.
const maxOverviewResourcesPerPage = viewmodel.ClusterPageSize

// Column width constants for the overview table.
// All columns except Resource have fixed widths; Resource absorbs extra terminal width.
const (
	// colWidthType is the preferred width for the Type column when space allows.
	colWidthType      = 20
	colWidthStatus    = 12
	colWidthActual    = 12
	colWidthProjected = 12
	colWidthDelta     = 12
	colWidthDrift     = 8
	colWidthRecs      = 9
	// colWidthWarn fits "estimate", the longest single warning name. A wider
	// column would take more of the spare Resource width at 120 columns.
	colWidthWarn = 8
	// fixedOverviewColumnsTotal is the sum of fixed columns excluding Resource and Type.
	fixedOverviewColumnsTotal = colWidthStatus + colWidthActual +
		colWidthProjected + colWidthDelta + colWidthDrift + colWidthRecs + colWidthWarn
	// overviewColumnCount is the number of columns in the overview table.
	overviewColumnCount = 9
	// minResourceColWidth is the minimum width for the Resource column.
	minResourceColWidth = 12
	// minTypeColWidth is the minimum width for the Type column.
	minTypeColWidth = 12
	// minCompactColWidth is the minimum width when the terminal is too narrow.
	minCompactColWidth = 1
)

// OverviewResourceLoadedMsg is sent when a single resource's data is enriched.
type OverviewResourceLoadedMsg struct {
	Index int
	Row   engine.OverviewRow
}

// OverviewLoadingProgressMsg is sent periodically during loading.
type OverviewLoadingProgressMsg struct {
	Loaded int
	Total  int
}

// OverviewAllResourcesLoadedMsg is sent when all resources are enriched.
type OverviewAllResourcesLoadedMsg struct{}

// phaseNames is the ordered list of loading phases for the checklist display.
//
//nolint:gochecknoglobals // Package-level slice used across tui package for phase rendering.
var phaseNames = []string{
	"Loading stack state",
	"Detecting changes",
	"Running pulumi preview",
	"Merging resources",
	"Starting cost plugins",
	"Preparing cost engine",
	"Enriching resources",
}

// withPhaseLabel returns the label overrides with index set to label, so the
// checklist can show the variant a loader reported (for example "Skipping
// preview (current state only)") instead of the default phase name.
func withPhaseLabel(labels []string, index int, label string) []string {
	label = strings.TrimSuffix(label, "...")
	if index < 0 || index >= len(phaseNames) || label == "" {
		return labels
	}
	updated := make([]string, max(len(labels), index+1))
	copy(updated, labels)
	updated[index] = label
	return updated
}

// GetPhaseNames returns a defensive copy of the phaseNames slice.
// The returned copy is safe to modify without affecting the original phaseNames.
func GetPhaseNames() []string {
	names := make([]string, len(phaseNames))
	copy(names, phaseNames)
	return names
}

// OverviewPhaseMsg reports which phase of data loading is active.
// It is sent by the background goroutine to update the initializing spinner text.
type OverviewPhaseMsg struct {
	Phase string // human-readable label (kept for logging/compat)
	Index int    // 0-based index into PhaseNames
}

// OverviewPassphraseRequiredMsg signals that the stack is encrypted
// and PULUMI_CONFIG_PASSPHRASE must be collected from the user.
type OverviewPassphraseRequiredMsg struct{}

// OverviewDataReadyMsg signals that initial data loading is complete and the
// model should transition from ViewStateInitializing to ViewStateLoading.
type OverviewDataReadyMsg struct {
	Rows          []engine.OverviewRow
	TotalCount    int
	StackName     string
	SourceWarning string
}

// OverviewInitErrorMsg signals that initial data loading failed.
// The TUI transitions to ViewStateError and exits.
type OverviewInitErrorMsg struct {
	Err error
}

// OverviewModel is the Bubble Tea model for the interactive overview dashboard.
//
//nolint:recvcheck // Bubble Tea requires value receivers for Init/Update/View interface methods.
type OverviewModel struct {
	// View state
	state     ViewState
	allRows   []engine.OverviewRowResult // All loaded rows (source of truth)
	rows      []engine.OverviewRowResult // Filtered/sorted rows
	ctx       context.Context            // Context for trace ID
	stackName string                     // Stack name from data loading

	// Interactive components
	table     table.Model
	textInput textinput.Model
	selected  int

	// Display configuration
	width      int
	height     int
	sortBy     SortField
	showFilter bool

	// Loading state
	loadedCount int
	totalCount  int
	progressMsg string

	// Pagination
	paginationEnabled bool
	currentPage       int
	totalPages        int

	// Loading spinner
	loadingState *LoadingState

	// Phase checklist tracking
	currentPhaseIndex int
	phaseLabels       []string // per-phase label overrides from OverviewPhaseMsg; "" keeps the default

	// Passphrase prompt (inline TUI input when stack is encrypted)
	showPassphraseInput bool
	passphraseInput     textinput.Model
	passphraseChan      chan<- string

	// Error state
	err error

	// State-only / on-demand preview fields (Issue 3).
	isStateOnly      bool          // true when no preview has been loaded yet
	isPreviewLoading bool          // true while pulumi preview is running in background
	previewLoadStart time.Time     // when preview started (for elapsed display)
	previewLoaded    bool          // true after OverviewChangesReadyMsg received
	previewCmd       tea.Cmd       // command that starts background preview (injected at construction)
	previewElapsed   time.Duration // elapsed time since preview started
	detectErrMsg     string        // short description of change-detection failure (empty = none)
	sourceWarning    string        // safe notice for an incomplete preview-only inventory

	// Budget health fields (populated by BudgetDataReadyMsg from background goroutine).
	budgetResult *engine.BudgetResult // Budget data from plugins (nil until loaded)
	budgetErr    error                // Budget fetch error (nil on success)
	budgetLoaded bool                 // True after BudgetDataReadyMsg received

	// policy holds the results behind the Policy column, nil until a check
	// finishes and always nil without a policy source.
	policy *engine.OverviewPolicies

	// graph holds the stack's dependency edges for the BLAST RADIUS section.
	// graphLoaded is false until the first OverviewGraphReadyMsg, so the
	// section stays out of the detail view while the pipeline is loading.
	graph       engine.DependencyGraph
	graphLoaded bool

	// Cluster expansion state (spec 624).
	expanded       map[string]bool // parent URN → expanded
	displayToRows  []int           // display row index → index into m.rows
	expansionNotes []string        // `†` footnotes for the list view

	// historyLoader reads stored cost history for the stack and resource URN.
	// A nil loader leaves the detail view unchanged.
	historyLoader func(context.Context, string, string) ([]detail.Point, error)

	// webRequested is set when w is pressed in the list view. The program
	// reads it after exit and does not reset it.
	webRequested bool
	history      *detail.Model
	detailScroll int
}

// NewOverviewModel creates a new interactive overview model.
// When skeletonRows is nil, the model starts in ViewStateInitializing
// (before data is available). When non-nil, it starts in ViewStateLoading
// (enrichment phase), preserving existing behavior.
//
// passphraseChan is an optional channel used to deliver a PULUMI_CONFIG_PASSPHRASE
// when the stack uses passphrase encryption. Pass nil if no passphrase check is needed.
//
// previewCmd is an optional Bubble Tea command that, when invoked, runs
// pulumi preview in the background and sends OverviewChangesReadyMsg.
// Pass nil when preview has already been run before TUI launch or in tests.
// When non-nil and isStateOnly is true, the user can press 'p' to trigger it.
func NewOverviewModel(
	ctx context.Context,
	skeletonRows []engine.OverviewRow,
	totalCount int,
	passphraseChan chan<- string,
	previewCmd tea.Cmd,
) (OverviewModel, tea.Cmd) {
	initialState := ViewStateLoading
	if skeletonRows == nil {
		initialState = ViewStateInitializing
		skeletonRows = []engine.OverviewRow{}
	}
	rowResults := computeRowResults(skeletonRows)

	pi := textinput.New()
	pi.EchoMode = textinput.EchoPassword
	pi.Placeholder = "passphrase"

	m := OverviewModel{
		state:           initialState,
		allRows:         rowResults,
		rows:            slices.Clone(rowResults),
		ctx:             ctx,
		totalCount:      totalCount,
		loadedCount:     0,
		width:           defaultWidth,
		height:          defaultHeight,
		sortBy:          SortByCost,
		textInput:       newTextInput(),
		currentPage:     1,
		passphraseInput: pi,
		passphraseChan:  passphraseChan,
		previewCmd:      previewCmd,
		expanded:        map[string]bool{},
	}

	// Initialize table with skeleton data
	m.table = m.buildOverviewTable()

	// Initialize loading spinner
	m.loadingState = NewLoadingState()
	return m, m.loadingState.Init()
}

// Err returns any error that caused the TUI to exit (e.g., init failure).
func (m OverviewModel) Err() error {
	return m.err
}

// WebRequested reports whether w was pressed in the list view to open the
// web dashboard. It is false until that key is handled, and the caller reads
// it after the program exits.
func (m OverviewModel) WebRequested() bool {
	return m.webRequested
}

// overviewColumnWidths reserves the optional Policy and Support cells and their
// padding before Resource and Type share the remaining terminal width. It
// returns the Resource, Type, Policy, and Support widths.
func (m *OverviewModel) overviewColumnWidths() (int, int, int, int) {
	available := m.width - borderPadding - tablePaddingForColumns(overviewColumnCount) -
		fixedOverviewColumnsTotal - m.spotColumnExtra()
	policyWidth := m.policyColumnWidth(available)
	if policyWidth > 0 {
		available -= policyWidth + defaultCellPadding
	}
	supportWidth := m.supportColumnWidth(available)
	if supportWidth > 0 {
		available -= supportWidth + defaultCellPadding
	}
	resourceWidth, typeWidth := m.variableColumnWidths(available)
	return resourceWidth, typeWidth, policyWidth, supportWidth
}

// variableColumnWidths divides the remaining content space between Resource and Type.
func (m *OverviewModel) variableColumnWidths(available int) (int, int) {
	if available <= 0 {
		return minCompactColWidth, minCompactColWidth
	}
	if available == 1 {
		return minCompactColWidth, minCompactColWidth
	}

	if available < minResourceColWidth+minTypeColWidth {
		// Terminal too narrow for minimum target widths; split proportionally
		// while preserving at least one character per column.
		resourceWidth := (available + 1) / 2 //nolint:mnd // Splitting available width between 2 variable columns.
		typeWidth := available - resourceWidth
		if resourceWidth < minCompactColWidth {
			resourceWidth = minCompactColWidth
		}
		if typeWidth < minCompactColWidth {
			typeWidth = minCompactColWidth
		}
		return resourceWidth, typeWidth
	}

	resourceTarget, typeTarget := m.targetVariableColumnWidths()
	targetTotal := resourceTarget + typeTarget
	if targetTotal <= available {
		// Assign any remaining width to Resource to avoid ragged table width.
		return resourceTarget + (available - targetTotal), typeTarget
	}

	overflow := targetTotal - available
	resourceSlack := resourceTarget - minResourceColWidth
	typeSlack := typeTarget - minTypeColWidth
	totalSlack := resourceSlack + typeSlack
	if totalSlack <= 0 {
		return minResourceColWidth, minTypeColWidth
	}

	reduceResource := min((overflow*resourceSlack)/totalSlack, resourceSlack)
	reduceType := overflow - reduceResource
	if reduceType > typeSlack {
		extra := reduceType - typeSlack
		reduceType = typeSlack
		reduceResource += extra
	}
	if reduceResource > resourceSlack {
		extra := reduceResource - resourceSlack
		reduceResource = resourceSlack
		reduceType += extra
	}

	resourceWidth := resourceTarget - reduceResource
	typeWidth := typeTarget - reduceType
	if resourceWidth < minResourceColWidth {
		resourceWidth = minResourceColWidth
	}
	if typeWidth < minTypeColWidth {
		typeWidth = minTypeColWidth
	}
	return resourceWidth, typeWidth
}

// targetVariableColumnWidths computes desired widths for Resource and Type
// based on visible data.
func (m *OverviewModel) targetVariableColumnWidths() (int, int) {
	resourceTarget := minResourceColWidth
	typeTarget := minTypeColWidth

	resourceTarget = max(resourceTarget, utf8.RuneCountInString(columnTitleResource))
	typeTarget = max(typeTarget, utf8.RuneCountInString(columnTitleType))

	for _, entry := range m.displayEntries() {
		resourceTarget = max(resourceTarget, utf8.RuneCountInString(m.entryResourceName(entry)))
		typeTarget = max(typeTarget, utf8.RuneCountInString(entry.row.Type))
	}
	return resourceTarget, typeTarget
}

// Init initializes the model (Bubble Tea interface).
func (m OverviewModel) Init() tea.Cmd {
	if m.loadingState != nil {
		return m.loadingState.Init()
	}
	return NewLoadingState().Init()
}

// Update handles messages and updates the model state (Bubble Tea interface).
//
//nolint:funlen,gocognit // Bubble Tea Update dispatches across all message types and view states; extraction would harm readability.
func (m OverviewModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Handle window resizing
	if winMsg, ok := msg.(tea.WindowSizeMsg); ok {
		m.width = winMsg.Width
		m.height = winMsg.Height
		m.rebuildTable()
		return m, nil
	}

	// Handle resource loaded
	if loadedMsg, ok := msg.(OverviewResourceLoadedMsg); ok {
		return m.handleResourceLoaded(loadedMsg)
	}

	// Handle passphrase required
	if _, ok := msg.(OverviewPassphraseRequiredMsg); ok {
		m.showPassphraseInput = true
		m.passphraseInput.Focus()
		return m, textinput.Blink
	}

	// Handle passphrase input (when prompt is visible, intercept key events only).
	// Non-key messages (e.g. spinner ticks) are forwarded to both inputs so the
	// loading animation continues while the user types the passphrase.
	if m.showPassphraseInput {
		if _, isKey := msg.(tea.KeyPressMsg); isKey {
			return m.handlePassphraseInput(msg)
		}
		var passCmd tea.Cmd
		m.passphraseInput, passCmd = m.passphraseInput.Update(msg)
		if m.loadingState != nil {
			spinCmd := m.loadingState.Update(msg)
			return m, tea.Batch(passCmd, spinCmd)
		}
		return m, passCmd
	}

	// Handle phase message (initializing state)
	if phaseMsg, ok := msg.(OverviewPhaseMsg); ok {
		m.progressMsg = phaseMsg.Phase
		m.currentPhaseIndex = phaseMsg.Index
		m.phaseLabels = withPhaseLabel(m.phaseLabels, phaseMsg.Index, phaseMsg.Phase)
		return m, nil
	}

	// Handle data ready (initializing → loading transition)
	if dataMsg, ok := msg.(OverviewDataReadyMsg); ok {
		if m.state != ViewStateInitializing {
			return m, nil // Ignore stale message
		}
		// allRows and rows must not share backing arrays because
		// refreshTable sorts m.rows in-place.
		m.allRows = computeRowResults(dataMsg.Rows)
		m.rows = slices.Clone(m.allRows)
		m.totalCount = dataMsg.TotalCount
		m.stackName = dataMsg.StackName
		m.sourceWarning = dataMsg.SourceWarning
		m.state = ViewStateLoading
		m.table = m.buildOverviewTable()
		return m, nil
	}

	// Handle data delivered by background goroutines (budget fetch, dependency graph).
	if m.applyBackgroundData(msg) {
		return m, nil
	}

	// Handle init error
	if errMsg, ok := msg.(OverviewInitErrorMsg); ok {
		if m.state != ViewStateInitializing {
			return m, nil // Ignore stale message
		}
		m.state = ViewStateError
		m.err = errMsg.Err
		return m, tea.Quit
	}

	// Handle progress update
	if progressMsg, ok := msg.(OverviewLoadingProgressMsg); ok {
		return m.handleLoadingProgress(progressMsg)
	}

	// Handle all resources loaded
	if _, ok := msg.(OverviewAllResourcesLoadedMsg); ok {
		return m.handleAllResourcesLoaded()
	}

	if _, ok := msg.(OverviewPreviewTickMsg); ok {
		if m.isPreviewLoading {
			// Compute elapsed from previewLoadStart, ignoring the tick's own elapsed.
			m.previewElapsed = time.Since(m.previewLoadStart)
			return m, tickPreviewCmd()
		}
		return m, nil
	}

	if changesMsg, ok := msg.(OverviewChangesReadyMsg); ok {
		m.applyPreviewChanges(changesMsg)
		return m, nil
	}

	// Handle state-only activation (sent after OverviewDataReadyMsg when no preview ran).
	if setStateMsg, ok := msg.(OverviewSetStateOnlyMsg); ok {
		m.isStateOnly = true
		m.previewCmd = setStateMsg.PreviewCmd
		m.detectErrMsg = setStateMsg.DetectErrMsg
		m.rebuildTable() // Rebuild to show "Projected*" header.
		return m, nil
	}

	if m.applyEnrichmentResult(msg) {
		return m, nil
	}

	// Handle filter input
	if m.showFilter {
		return m.handleFilterInput(msg)
	}

	// Handle state-specific updates
	switch m.state {
	case ViewStateInitializing:
		// Handle quit keys during initialization
		if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
			switch keyMsg.String() {
			case keyQuit, keyCtrlC:
				m.state = ViewStateQuitting
				return m, tea.Quit
			}
		}
		// Forward spinner ticks to keep the spinner animated
		if m.loadingState != nil {
			return m, m.loadingState.Update(msg)
		}
		return m, nil
	case ViewStateLoading:
		return m, nil
	case ViewStateList:
		return m.handleListUpdate(msg)
	case ViewStateDetail:
		return m.handleDetailUpdate(msg)
	case ViewStateQuitting, ViewStateError:
		return m, nil
	default:
		return m, nil
	}
}

func (m OverviewModel) handleResourceLoaded(msg OverviewResourceLoadedMsg) (tea.Model, tea.Cmd) {
	if msg.Index >= 0 && msg.Index < len(m.allRows) {
		m.allRows[msg.Index] = engine.ComputeOverviewRowResult(msg.Row)
		m.loadedCount++

		// Update filtered/sorted view (applyFilter calls refreshTable)
		m.applyFilter(m.textInput.Value())
	}
	return m, nil
}

func (m OverviewModel) handleLoadingProgress(msg OverviewLoadingProgressMsg) (tea.Model, tea.Cmd) {
	percent := 0
	if msg.Total > 0 {
		percent = (msg.Loaded * 100) / msg.Total //nolint:mnd // Percentage calculation.
	}
	m.progressMsg = fmt.Sprintf("Loading: %d/%d resources (%d%%)", msg.Loaded, msg.Total, percent)
	return m, nil
}

func (m OverviewModel) handleAllResourcesLoaded() (tea.Model, tea.Cmd) {
	m.state = ViewStateList
	m.loadedCount = m.totalCount
	m.progressMsg = ""

	// Apply initial sort and filter (applyFilter calls refreshTable internally)
	m.applyFilter(m.textInput.Value())
	m.enablePaginationIfNeeded()

	return m, nil
}

func (m OverviewModel) handleFilterInput(msg tea.Msg) (tea.Model, tea.Cmd) {
	if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
		switch keyMsg.String() {
		case keyEnter, keyEsc:
			m.showFilter = false
			m.textInput.Blur()
			m.applyFilter(m.textInput.Value())
			return m, nil
		}
	}
	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)
	return m, cmd
}

// handlePassphraseInput handles key events when the passphrase prompt is visible.
// On Enter: sends the passphrase to passphraseChan and hides the prompt.
// On Esc or Ctrl+C: quits the TUI (goroutine unblocks via context cancellation).
// Other keys are forwarded to the text input for character entry.
func (m OverviewModel) handlePassphraseInput(msg tea.Msg) (tea.Model, tea.Cmd) {
	if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
		switch keyMsg.String() {
		case keyEnter:
			if m.passphraseChan != nil {
				select {
				case m.passphraseChan <- m.passphraseInput.Value():
				default:
				}
			}
			m.passphraseInput.SetValue("")
			m.showPassphraseInput = false
			return m, nil
		case keyCtrlC, keyEsc:
			m.state = ViewStateQuitting
			return m, tea.Quit
		}
	}
	var cmd tea.Cmd
	m.passphraseInput, cmd = m.passphraseInput.Update(msg)
	return m, cmd
}

// SetHistoryLoader attaches the fetch used when a detail view opens.
// The function receives the stack name and the resource URN.
func (m *OverviewModel) SetHistoryLoader(load func(context.Context, string, string) ([]detail.Point, error)) {
	if m == nil {
		return
	}
	m.historyLoader = load
}

func (m OverviewModel) openDetail() (tea.Model, tea.Cmd) {
	m.selected = m.displayIndex(m.table.Cursor())
	if m.selected < 0 || m.selected >= len(m.rows) {
		return m, nil
	}
	m.state = ViewStateDetail
	m.detailScroll = 0
	return m, m.openHistory()
}

func (m *OverviewModel) openHistory() tea.Cmd {
	if m.historyLoader == nil || m.selected < 0 || m.selected >= len(m.rows) {
		m.history = nil
		return nil
	}
	resourceID := m.rows[m.selected].URN
	stack := m.stackName
	load := m.historyLoader
	m.history = detail.New(resourceID, func(ctx context.Context, id string) ([]detail.Point, error) {
		return load(ctx, stack, id)
	})
	return m.history.Activate(m.ctx)
}

func (m OverviewModel) handleListUpdate(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, isKey := msg.(tea.KeyPressMsg); !isKey && m.history != nil {
		_, cmd := m.history.Update(msg)
		return m, cmd
	}
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		var cmd tea.Cmd
		m.table, cmd = m.table.Update(msg)
		return m, cmd
	}

	return m.handleListKeypress(keyMsg)
}

// quitToWeb leaves the list view and records that the caller should start
// the web session after the program exits.
func (m OverviewModel) quitToWeb() (tea.Model, tea.Cmd) {
	m.webRequested = true
	m.state = ViewStateQuitting
	return m, tea.Quit
}

func (m OverviewModel) handleListKeypress(keyMsg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch keyMsg.String() {
	case keyQuit, keyCtrlC:
		m.state = ViewStateQuitting
		return m, tea.Quit
	case keyW:
		return m.quitToWeb()
	case keyEnter:
		return m.openDetail()
	case keyE:
		m.toggleExpansion(m.table.Cursor())
		return m, nil
	case keyRight:
		m.setExpansion(m.table.Cursor(), true)
		return m, nil
	case keyLeft:
		m.setExpansion(m.table.Cursor(), false)
		return m, nil
	case keySlash:
		m.showFilter = true
		m.textInput.Focus()
		return m, textinput.Blink
	case keyS:
		m.cycleSort()
		return m, nil
	case keyP:
		// Load pending changes on demand when in state-only mode.
		// Set isPreviewLoading synchronously so rapid double-presses cannot
		// pass the guard while the first preview is still starting.
		if m.isStateOnly && !m.isPreviewLoading && !m.previewLoaded && m.previewCmd != nil {
			m.isPreviewLoading = true
			m.previewLoadStart = time.Now()
			return m, tea.Batch(m.previewCmd, tickPreviewCmd())
		}
		return m, nil
	case keyEsc:
		if m.textInput.Value() != "" {
			m.textInput.SetValue("")
			m.applyFilter("")
		}
		return m, nil
	case keyPgUp:
		if m.paginationEnabled && m.currentPage > 1 {
			m.currentPage--
			m.rebuildTable()
		}
		return m, nil
	case keyPgDown:
		if m.paginationEnabled && m.currentPage < m.totalPages {
			m.currentPage++
			m.rebuildTable()
		}
		return m, nil
	default:
		var cmd tea.Cmd
		m.table, cmd = m.table.Update(keyMsg)
		return m, cmd
	}
}

// absoluteIndex converts a page-relative table cursor to an absolute row index.
func (m OverviewModel) absoluteIndex(cursor int) int {
	if m.paginationEnabled {
		return (m.currentPage-1)*maxOverviewResourcesPerPage + cursor
	}
	return cursor
}

// displayIndex converts a table cursor position to an index into m.rows,
// honoring the expansion display order built by buildOverviewTable.
func (m OverviewModel) displayIndex(cursor int) int {
	if cursor >= 0 && cursor < len(m.displayToRows) {
		return m.displayToRows[cursor]
	}
	return m.absoluteIndex(cursor)
}

// expandableRow returns the rows index at a display cursor when that row is a
// cluster row with children, or -1 otherwise.
func (m OverviewModel) expandableRow(cursor int) int {
	idx := m.displayIndex(cursor)
	if idx < 0 || idx >= len(m.rows) || len(m.rows[idx].ChildURNs) == 0 {
		return -1
	}
	return idx
}

// toggleExpansion flips the expanded state of the cluster row at cursor.
func (m *OverviewModel) toggleExpansion(cursor int) {
	idx := m.expandableRow(cursor)
	if idx < 0 {
		return
	}
	urn := m.rows[idx].URN
	if m.expanded == nil {
		m.expanded = map[string]bool{}
	}
	m.expanded[urn] = !m.expanded[urn]
	m.rebuildTable()
}

// setExpansion expands (true) or collapses (false) the cluster row at cursor.
func (m *OverviewModel) setExpansion(cursor int, expand bool) {
	idx := m.expandableRow(cursor)
	if idx < 0 {
		return
	}
	if m.expanded == nil {
		m.expanded = map[string]bool{}
	}
	urn := m.rows[idx].URN
	if m.expanded[urn] != expand {
		m.expanded[urn] = expand
		m.rebuildTable()
	}
}

func (m OverviewModel) detailLineCount() int {
	return strings.Count(m.renderDetailViewForDay(time.Now().Day()), "\n") + 1
}

func (m OverviewModel) handleDetailUpdate(msg tea.Msg) (tea.Model, tea.Cmd) {
	if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
		switch keyMsg.String() {
		case keyQuit, keyCtrlC:
			m.state = ViewStateQuitting
			return m, tea.Quit
		case keyEsc:
			if m.history != nil {
				m.history.Invalidate()
			}
			m.state = ViewStateList
			m.detailScroll = 0
			m.table.Focus()
			return m, nil
		case "up", "k":
			m.detailScroll = clampDetailScroll(m.detailScroll-1, m.detailLineCount(), m.height)
			return m, nil
		case "down", "j":
			m.detailScroll = clampDetailScroll(m.detailScroll+1, m.detailLineCount(), m.height)
			return m, nil
		case keyPgUp:
			m.detailScroll = clampDetailScroll(m.detailScroll-m.height, m.detailLineCount(), m.height)
			return m, nil
		case keyPgDown:
			m.detailScroll = clampDetailScroll(m.detailScroll+m.height, m.detailLineCount(), m.height)
			return m, nil
		}
	}
	if m.history != nil {
		_, cmd := m.history.Update(msg)
		return m, cmd
	}
	return m, nil
}

// cycleSortField advances to the next sort field.
func (m *OverviewModel) cycleSort() {
	m.sortBy = (m.sortBy + 1) % numSortFields
	m.refreshTable()
}

// refreshTable re-sorts and rebuilds the table.
func (m *OverviewModel) refreshTable() {
	viewmodel.SortOverviewRows(m.rows, m.sortBy)
	m.rebuildTable()
}

// rebuildTable reconstructs the table with current rows and pagination.
func (m *OverviewModel) rebuildTable() {
	m.table = m.buildOverviewTable()
}

// formatOverviewWarnCell renders the TUI Warn cell. The comma-separated list
// is kept when it fits in the column. A longer list shows the first name and
// +N for the rest, so Resource keeps its width on a 120-column terminal.
func formatOverviewWarnCell(warnings []engine.OverviewWarning) string {
	full := engine.FormatOverviewWarnings(warnings)
	if utf8.RuneCountInString(full) <= colWidthWarn {
		return full
	}
	return string(warnings[0]) + "+" + strconv.Itoa(len(warnings)-1)
}

// overviewDisplayEntry pairs a row to render with its index in m.rows and
// whether it is an expansion child (rendered indented).
type overviewDisplayEntry struct {
	row     engine.OverviewRowResult
	rowsIdx int
	child   bool
}

// displayEntries computes the rows to show in the table: the current page's
// pagination units in sorted order, each followed by its children when
// expanded. Children are hidden while their parent is collapsed. When the
// filter box has text the list is rendered flat, preserving the filter's
// substring semantics.
func (m *OverviewModel) displayEntries() []overviewDisplayEntry {
	flattened, state := viewmodel.FlattenClusterRows(m.rows, m.expanded, m.textInput.Value() != "", m.currentPage)
	m.paginationEnabled = state.Enabled
	m.totalPages = state.TotalPages
	m.currentPage = state.Page

	entries := make([]overviewDisplayEntry, len(flattened))
	for i, e := range flattened {
		entries[i] = overviewDisplayEntry{row: e.Row, rowsIdx: e.RowsIdx, child: e.Child}
	}
	return entries
}

// expansionDisplayName renders a compact name for an expansion child row:
// live allocation rows show their namespace (or "(idle)"); projected rows
// use the regular URN display name.
func expansionDisplayName(row engine.OverviewRowResult) string {
	if row.LiveChildName != "" {
		return row.LiveChildName
	}
	return row.DisplayName
}

// entryResourceName is the untruncated Resource cell for a display entry:
// the ▸/▾ marker on cluster rows, the ↳ indent on children, else the
// regular URN display name.
func (m *OverviewModel) entryResourceName(entry overviewDisplayEntry) string {
	switch {
	case entry.child:
		return "  ↳ " + expansionDisplayName(entry.row)
	case len(entry.row.ChildURNs) > 0:
		if m.expanded[entry.row.URN] {
			return "▾ " + expansionDisplayName(entry.row)
		}
		return "▸ " + expansionDisplayName(entry.row)
	default:
		return entry.row.DisplayName
	}
}

// overviewTableRow renders one display entry as a table row, applying the
// expansion marker (▸/▾) to cluster rows and the ↳ indent to child rows.
func (m *OverviewModel) overviewTableRow(entry overviewDisplayEntry, resourceWidth int) table.Row {
	row := entry.row
	cells := table.Row{
		engine.TruncateOverviewResource(m.entryResourceName(entry), resourceWidth),
		row.Type,
		row.StatusDisplay,
		row.ActualDisplay,
		projectedCell(row),
		row.DeltaDisplay,
		row.DriftDisplay,
		row.RecsDisplay,
		formatOverviewWarnCell(row.Warnings),
	}
	return cells
}

// spotListSuffix marks a spot row in the Projected cell. The list shows the
// short tag; the detail view shows the full label with the risk.
const spotListSuffix = " SPOT"

// projectedCell is the Projected cell: the amount, plus the spot tag on a row
// priced as spot. An error row shows no tag.
func projectedCell(row engine.OverviewRowResult) string {
	if row.SpotDisplay == "" {
		return row.ProjectedDisplay
	}
	return row.ProjectedDisplay + spotListSuffix
}

// spotColumnExtra widens the Projected column only while a spot row is in the
// list, so lists without spot rows keep their layout.
func (m *OverviewModel) spotColumnExtra() int {
	for i := range m.allRows {
		if m.allRows[i].SpotDisplay != "" {
			return len(spotListSuffix)
		}
	}
	return 0
}

const (
	supportTitle    = "Support"
	maxSupportWidth = 40
)

// supportColumnWidth leaves room for the resource identity columns. When
// the header cannot fit, the resource detail still shows the complete label.
func (m *OverviewModel) supportColumnWidth(available int) int {
	budget := min(maxSupportWidth, available-defaultCellPadding-len(columnTitleResource)-len(columnTitleType))
	if budget < len(supportTitle) {
		return 0
	}
	width := 0
	for i := range m.allRows {
		if label := m.allRows[i].SupportDisplay; label != "" {
			width = max(width, len(supportTitle), lipgloss.Width(label))
			if width >= budget {
				return budget
			}
		}
	}
	return width
}

const (
	policyTitle = "Policy"
	// policyWidth fits "mandatory fail". A terminal without that much room gets
	// policyShortWidth and the short words of shortPolicyStatus.
	policyWidth      = 14
	policyShortWidth = 9
)

// policyColumnWidth is 0 without policy results. It is also 0 when the header
// would leave no room for the resource, whose detail still lists every outcome.
func (m *OverviewModel) policyColumnWidth(available int) int {
	if m.policy == nil {
		return 0
	}
	budget := available - defaultCellPadding - len(columnTitleResource) - len(columnTitleType)
	switch {
	case budget >= policyWidth:
		return policyWidth
	case budget >= policyShortWidth:
		return policyShortWidth
	default:
		return 0
	}
}

func policyCell(row engine.OverviewRowResult, width int) string {
	status := cmp.Or(row.PolicyDisplay, "-")
	if width < policyWidth {
		status = strings.NewReplacer("mandatory", "mand", "advisory", "adv").Replace(status)
	}
	return status
}

// renderPolicySummary is the list view's policy line: resources by status, then
// each source with missing results. It wraps to the terminal width.
func (m OverviewModel) renderPolicySummary() string {
	if m.policy == nil {
		return ""
	}
	lines := []string{"Policy: " + m.policy.Headline()}
	if _, _, width, _ := m.overviewColumnWidths(); width == 0 {
		lines[0] += " (widen the terminal to see each resource)"
	}
	for _, missing := range m.policy.Report.Errors {
		lines = append(lines, "Policy: "+missing.Display())
	}
	style := SubtleStyle
	if m.policy.Report.MandatoryFailure {
		style = WarningStyle
	}
	if m.width > 0 {
		style = style.Width(m.width)
	}
	return style.Render(strings.Join(lines, "\n"))
}

func (m OverviewModel) policySummaryRows() int {
	if m.policy == nil {
		return 0
	}
	return lipgloss.Height(m.renderPolicySummary())
}

// applyPolicies replaces every row's policy result.
func (m *OverviewModel) applyPolicies(policies *engine.OverviewPolicies) {
	sources := make([]engine.OverviewRow, len(m.allRows))
	for i := range m.allRows {
		sources[i] = m.allRows[i].Source
	}
	policies.Apply(sources)
	m.allRows = computeRowResults(sources)
	m.policy = policies
}

// buildOverviewTable creates a new table model with current configuration.
func (m *OverviewModel) buildOverviewTable() table.Model {
	projectedHeader := "Projected"
	if m.isStateOnly && !m.previewLoaded {
		projectedHeader = "Projected*"
	}
	resourceWidth, typeWidth, policyCellWidth, supportWidth := m.overviewColumnWidths()
	columns := []table.Column{
		{Title: columnTitleResource, Width: resourceWidth},
		{Title: columnTitleType, Width: typeWidth},
		{Title: "Status", Width: colWidthStatus},
		{Title: "Actual", Width: colWidthActual},
		{Title: projectedHeader, Width: colWidthProjected + m.spotColumnExtra()},
		{Title: columnTitleDelta, Width: colWidthDelta},
		{Title: "Drift%", Width: colWidthDrift},
		{Title: "Recs", Width: colWidthRecs},
		{Title: "Warn", Width: colWidthWarn},
	}

	if policyCellWidth > 0 {
		columns = append(columns, table.Column{Title: policyTitle, Width: policyCellWidth})
	}
	if supportWidth > 0 {
		columns = append(columns, table.Column{Title: supportTitle, Width: supportWidth})
	}
	entries := m.displayEntries()
	rows := make([]table.Row, len(entries))
	m.displayToRows = make([]int, len(entries))

	for i, entry := range entries {
		m.displayToRows[i] = entry.rowsIdx
		rows[i] = m.overviewTableRow(entry, resourceWidth)
		if policyCellWidth > 0 {
			rows[i] = append(rows[i], policyCell(entry.row, policyCellWidth))
		}
		if supportWidth > 0 {
			cell := entry.row.SupportDisplay
			if cell == "" {
				cell = "-"
			}
			rows[i] = append(rows[i], cell)
		}
	}

	availableHeight := max(m.height-summaryHeight-1-m.sourceWarningRows()-m.policySummaryRows(), minHeight)

	t := table.New(
		table.WithColumns(columns),
		table.WithRows(rows),
		table.WithFocused(true),
		table.WithHeight(availableHeight),
		table.WithWidth(tableWidthFromColumns(columns)),
	)

	s := table.DefaultStyles()
	s.Header = TableHeaderStyle
	s.Selected = TableSelectedStyle
	t.SetStyles(s)

	return t
}

// applyBackgroundData stores budget and dependency-graph messages and reports
// whether msg was one of them.
func (m *OverviewModel) applyBackgroundData(msg tea.Msg) bool {
	switch typed := msg.(type) {
	case BudgetDataReadyMsg:
		m.budgetResult = typed.Result
		m.budgetErr = typed.Error
		m.budgetLoaded = true
	case OverviewGraphReadyMsg:
		m.graph = typed.Graph
		m.graphLoaded = true
	default:
		return false
	}
	return true
}

// applyPreviewChanges applies preview statuses, property diffs, and projected
// properties to the source rows, swaps in the repriced rows, then recomputes
// deltas and row results.
// Safe: Bubble Tea Update() is single-threaded; no concurrent reads on allRows.
func (m *OverviewModel) applyPreviewChanges(changesMsg OverviewChangesReadyMsg) {
	m.isPreviewLoading = false
	m.previewLoaded = true
	m.isStateOnly = false
	sources := make([]engine.OverviewRow, 0, len(m.allRows)+len(changesMsg.AddedRows))
	for i := range m.allRows {
		sources = append(sources, m.allRows[i].Source)
	}
	engine.ApplyChangesToRows(sources, changesMsg.StatusByURN)
	engine.ApplyPropertyDiffsToRows(sources, changesMsg.PropertyDiffsByURN)
	engine.ApplyProjectedPropertiesToRows(sources, changesMsg.ProjectedPropsByURN)
	priced := make(map[string]engine.OverviewRow, len(changesMsg.PricedRows))
	for _, row := range changesMsg.PricedRows {
		priced[row.URN] = row
	}
	for i := range sources {
		if row, ok := priced[sources[i].URN]; ok {
			// The model's recommendations carry the dismissal delta, which the
			// pipeline's rows do not.
			row.Recommendations = sources[i].Recommendations
			sources[i] = row
		}
	}
	for _, row := range changesMsg.AddedRows {
		if !slices.ContainsFunc(sources, func(have engine.OverviewRow) bool { return have.URN == row.URN }) {
			sources = append(sources, row)
		}
	}
	engine.PopulateComputedDeltas(sources, time.Now().Day())
	m.allRows = computeRowResults(sources)
	// Results for the old plan must not stand beside the new one. The sender
	// checks the previewed rows next.
	m.applyPolicies(nil)
	m.applyFilter(m.textInput.Value())
}

// computeRowResults converts enriched overview rows into pre-computed,
// display-ready row results. Rows must already carry ComputedDelta
// (populated by the enrichment bridge or PopulateComputedDeltas).
func computeRowResults(rows []engine.OverviewRow) []engine.OverviewRowResult {
	results := make([]engine.OverviewRowResult, len(rows))
	for i := range rows {
		results[i] = engine.ComputeOverviewRowResult(rows[i])
	}
	return results
}

// applyFilter filters rows based on text input. It always calls refreshTable
// and enablePaginationIfNeeded to keep pagination state consistent.
func (m *OverviewModel) applyFilter(filterText string) {
	// FilterOverviewRows copies when filterText is empty; refreshTable sorts
	// m.rows in-place and must not reorder the source m.allRows.
	m.rows = viewmodel.FilterOverviewRows(m.allRows, filterText)

	m.enablePaginationIfNeeded()
	m.refreshTable()
}

// overviewRowSortCost returns the primary cost for sorting.
func overviewRowSortCost(row engine.OverviewRowResult) float64 {
	return viewmodel.OverviewRowSortCost(row)
}

// overviewRowSortDelta returns the pre-computed delta for sorting, keeping
// display and sort order consistent.
func overviewRowSortDelta(row engine.OverviewRowResult) float64 {
	return viewmodel.OverviewRowSortDelta(row)
}

// enablePaginationIfNeeded checks if pagination should be enabled and clamps
// the current page to valid bounds.
func (m *OverviewModel) enablePaginationIfNeeded() {
	state := viewmodel.ClusterPagination(m.rows, m.textInput.Value() != "", m.currentPage)
	m.paginationEnabled = state.Enabled
	m.totalPages = state.TotalPages
	m.currentPage = state.Page
}

// getVisibleRows returns the pagination units on the current page.
func (m *OverviewModel) getVisibleRows() []engine.OverviewRowResult {
	entries, _ := viewmodel.FlattenClusterRows(m.rows, m.expanded, m.textInput.Value() != "", m.currentPage)
	rows := make([]engine.OverviewRowResult, 0, len(entries))
	for _, e := range entries {
		if e.Unit {
			rows = append(rows, e.Row)
		}
	}
	return rows
}

// renderPaginationFooter displays page info at the bottom.
func (m *OverviewModel) renderPaginationFooter() string {
	if !m.paginationEnabled {
		return ""
	}

	return fmt.Sprintf("Page %d/%d | Use PgUp/PgDn to navigate", m.currentPage, m.totalPages)
}

// tickPreviewCmd returns a command that fires OverviewPreviewTickMsg after 1 second.
// The model computes the actual elapsed from m.previewLoadStart in the handler.
func tickPreviewCmd() tea.Cmd {
	return tea.Tick(time.Second, func(_ time.Time) tea.Msg {
		return OverviewPreviewTickMsg{}
	})
}

// applyEnrichmentResult handles follow-up data after the initial row stream.
func (m *OverviewModel) applyEnrichmentResult(msg tea.Msg) bool {
	selected := m.cursorURN()
	switch result := msg.(type) {
	case OverviewLicensesReadyMsg:
		// Preserve computed deltas and recommendation dismissals.
		for i := range m.allRows {
			row := &m.allRows[i]
			row.Source.AvailableLicenses = result[row.URN]
		}
	case OverviewPoliciesReadyMsg:
		if m.previewLoaded && !result.AfterPreview {
			return true
		}
		m.applyPolicies(result.Policies)
	case OverviewExpansionReadyMsg:
		m.allRows = computeRowResults(result.Rows)
		m.expansionNotes = result.Notes
	default:
		return false
	}
	m.applyFilter(m.textInput.Value())
	m.moveCursorTo(selected)
	return true
}

// cursorURN is the resource under the list cursor, or empty without one.
func (m *OverviewModel) cursorURN() string {
	index := m.displayIndex(m.table.Cursor())
	if index < 0 || index >= len(m.rows) {
		return ""
	}
	return m.rows[index].URN
}

// moveCursorTo puts the cursor back on a resource after the table was rebuilt
// under the user. It stays on the first row when the page no longer shows it.
func (m *OverviewModel) moveCursorTo(urn string) {
	for display, index := range m.displayToRows {
		if urn != "" && m.rows[index].URN == urn {
			m.table.SetCursor(display)
			return
		}
	}
}
