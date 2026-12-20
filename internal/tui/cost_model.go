package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/table"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/tui/detail"
	"github.com/rshade/finfocus/internal/viewmodel"
)

// Terminal and layout constants.
const (
	defaultWidth  = 80
	defaultHeight = 20
	minHeight     = 5
	summaryHeight = 8
)

// Filter input constants.
const (
	filterInputWidth     = 30  // Width of the filter text input field.
	filterInputCharLimit = 156 // Maximum characters allowed in filter input.
)

// msgSelectedOutOfBounds is displayed when the selected index exceeds the available rows.
const msgSelectedOutOfBounds = "Error: selected index out of bounds"

// Keyboard constants.
const (
	keyEsc    = "esc"
	keyEnter  = "enter"
	keyQuit   = "q"
	keyCtrlC  = "ctrl+c"
	keySlash  = "/"
	keyS      = "s"
	keyP      = "p"
	keyW      = "w"
	keyE      = "e"
	keyRight  = "right"
	keyLeft   = "left"
	keyPgUp   = "pgup"
	keyPgDown = "pgdown"
)

// ViewState represents the current state of the TUI view.
type ViewState int

const (
	// ViewStateInitializing indicates the TUI is shown before data is available.
	ViewStateInitializing ViewState = iota
	// ViewStateLoading indicates data is being fetched.
	ViewStateLoading
	// ViewStateList shows the resource table.
	ViewStateList
	// ViewStateDetail shows details for a single resource.
	ViewStateDetail
	// ViewStateQuitting indicates the application is exiting.
	ViewStateQuitting
	// ViewStateError indicates a fatal error occurred.
	ViewStateError
)

// SortField represents the field to sort the resource table by.
type SortField = viewmodel.SortField

const (
	// SortByCost sorts by monthly/total cost.
	SortByCost = viewmodel.SortByCost
	// SortByName sorts by resource ID.
	SortByName = viewmodel.SortByName
	// SortByType sorts by resource type.
	SortByType = viewmodel.SortByType
	// SortByDelta sorts by cost delta.
	SortByDelta = viewmodel.SortByDelta
)

const (
	// numSortFields is the number of available sort fields.
	numSortFields = 4
)

// Messages.
type loadingCompleteMsg struct {
	results []engine.CostResult
	err     error
}

// CostViewModel is the Bubble Tea model for interactive cost display.
type CostViewModel struct {
	// View state
	state      ViewState
	allResults []engine.CostResult // All loaded results (source of truth)
	results    []engine.CostResult // Currently visible (filtered/sorted)
	ctx        context.Context     // Context for trace ID propagation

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
	loading       *LoadingState
	fetchCmd      tea.Cmd
	historyLoader detail.Loader
	history       *detail.Model
	detailScroll  int

	// Actual Cost specific
	groupBy      engine.GroupBy
	aggregations []engine.CrossProviderAggregation
	isActual     bool
	trends       map[string]string
	warnings     []string

	// Error handling
	err error
}

func newTextInput() textinput.Model {
	ti := textinput.New()
	ti.Placeholder = "Filter resources..."
	ti.CharLimit = filterInputCharLimit
	ti.SetWidth(filterInputWidth)
	return ti
}

// NewCostViewModel creates a new model with the given results.
// The ctx parameter enables trace ID propagation for contextual logging.
func NewCostViewModel(ctx context.Context, results []engine.CostResult) *CostViewModel {
	m := &CostViewModel{
		state:      ViewStateList,
		allResults: results,
		results:    results,
		ctx:        ctx,
		table:      NewResultTable(results, defaultHeight),
		textInput:  newTextInput(),
	}
	m.applySort() // Apply default sort
	return m
}

// NewCostViewModelWithLoading creates a model that starts in loading state.
// The ctx parameter enables trace ID propagation for contextual logging.
func NewCostViewModelWithLoading(ctx context.Context, fetcher func() ([]engine.CostResult, error)) *CostViewModel {
	m := &CostViewModel{
		state:     ViewStateLoading,
		loading:   NewLoadingState(),
		ctx:       ctx,
		textInput: newTextInput(),
		fetchCmd: func() tea.Msg {
			res, err := fetcher()
			return loadingCompleteMsg{results: res, err: err}
		},
	}
	return m
}

// NewCostViewModelFromActual creates a new model for actual costs.
// The ctx parameter enables trace ID propagation for contextual logging.
func NewCostViewModelFromActual(
	ctx context.Context,
	results []engine.CostResult,
	groupBy engine.GroupBy,
) *CostViewModel {
	shown := engine.DisplayActualResults(results, groupBy)
	m := &CostViewModel{
		state:      ViewStateList,
		allResults: shown,
		results:    shown,
		ctx:        ctx,
		groupBy:    groupBy,
		isActual:   true,
		textInput:  newTextInput(),
	}

	if groupBy.IsTimeBasedGrouping() {
		aggs, err := engine.CreateCrossProviderAggregation(shown, groupBy)
		if err != nil {
			// Fall back to non-aggregated view on error.
			m.table = NewActualCostTable(shown, defaultHeight)
			return m
		}
		m.aggregations = aggs
		m.table = NewAggregationTable(aggs, defaultHeight)
	} else {
		m.table = NewActualCostTable(shown, defaultHeight)
	}
	return m
}

// Init initializes the model.
func (m *CostViewModel) Init() tea.Cmd {
	var cmds []tea.Cmd
	if m.state == ViewStateLoading {
		// Start spinner and fetch
		cmds = append(cmds, m.loading.Init(), m.fetchCmd)
	} else if m.showFilter {
		// Only include blink command when filter is visible (avoids unnecessary command batching).
		cmds = append(cmds, textinput.Blink)
	}
	return tea.Batch(cmds...)
}

// Update handles messages and updates the model state.
func (m *CostViewModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Handle window resizing
	if winMsg, ok := msg.(tea.WindowSizeMsg); ok {
		m.width = winMsg.Width
		m.height = winMsg.Height
		m.rebuildTable()
	}

	// Handle loading complete
	if loadMsg, ok := msg.(loadingCompleteMsg); ok {
		return m.handleLoadingComplete(loadMsg)
	}

	// Handle filter input
	if m.showFilter {
		return m.handleFilterInput(msg)
	}

	// Handle state-specific updates
	switch m.state {
	case ViewStateInitializing:
		// CostViewModel does not use the Initializing state; included for exhaustiveness.
		return m, nil
	case ViewStateLoading:
		return m.handleLoadingUpdate(msg)
	case ViewStateList:
		return m.handleListUpdate(msg)
	case ViewStateDetail, ViewStateQuitting, ViewStateError:
		return m.handleGenericUpdate(msg)
	default:
		return m, nil
	}
}

func (m *CostViewModel) handleLoadingComplete(msg loadingCompleteMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.err = msg.err
		m.state = ViewStateError
		return m, tea.Quit
	}
	m.allResults = msg.results
	m.results = msg.results
	m.state = ViewStateList
	m.applySort()
	m.rebuildTable()
	return m, nil
}

func (m *CostViewModel) handleFilterInput(msg tea.Msg) (tea.Model, tea.Cmd) {
	if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
		switch keyMsg.String() {
		case keyEnter, keyEsc:
			m.showFilter = false
			m.textInput.Blur()
			m.applyFilter()
			return m, nil
		}
	}
	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)
	return m, cmd
}

func (m *CostViewModel) handleLoadingUpdate(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.loading.Update(msg)
}

// WithHistoryLoader attaches the cost-history fetch used when a detail view opens.
// A nil loader leaves the detail view unchanged.
func (m *CostViewModel) WithHistoryLoader(loader detail.Loader) *CostViewModel {
	if m == nil {
		return nil
	}
	m.historyLoader = loader
	return m
}

func (m *CostViewModel) openHistory(resourceID string) tea.Cmd {
	if m.historyLoader == nil || resourceID == "" {
		m.history = nil
		return nil
	}
	m.history = detail.New(resourceID, m.historyLoader)
	m.detailScroll = 0
	return m.history.Activate(m.ctx)
}

func (m *CostViewModel) handleListUpdate(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, isKey := msg.(tea.KeyPressMsg); !isKey && m.history != nil {
		_, cmd := m.history.Update(msg)
		return m, cmd
	}
	if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
		switch keyMsg.String() {
		case keyQuit, keyCtrlC:
			m.state = ViewStateQuitting
			return m, tea.Quit
		case keyEnter:
			if m.isActual && m.groupBy.IsTimeBasedGrouping() {
				return m, nil
			}
			m.selected = m.table.Cursor()
			m.state = ViewStateDetail
			if m.selected < 0 || m.selected >= len(m.results) {
				return m, nil
			}
			return m, m.openHistory(m.results[m.selected].ResourceID)
		case keySlash:
			m.showFilter = true
			m.textInput.Focus()
			return m, nil
		case keyS:
			m.cycleSort()
			return m, nil
		case keyEsc:
			if m.textInput.Value() != "" {
				m.textInput.SetValue("")
				m.applyFilter()
			}
			return m, nil
		}
	}
	var cmd tea.Cmd
	m.table, cmd = m.table.Update(msg)
	return m, cmd
}

func (m *CostViewModel) handleGenericUpdate(msg tea.Msg) (tea.Model, tea.Cmd) {
	if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
		switch keyMsg.String() {
		case keyQuit, keyCtrlC:
			m.state = ViewStateQuitting
			return m, tea.Quit
		case keyEsc:
			if m.state == ViewStateDetail {
				if m.history != nil {
					m.history.Invalidate()
				}
				m.state = ViewStateList
				m.detailScroll = 0
				m.table.Focus()
			}
			return m, nil
		case "up", "k", "down", "j", keyPgUp, keyPgDown:
			if m.state != ViewStateDetail {
				return m, nil
			}
			delta := 1
			switch keyMsg.String() {
			case "up", "k":
				delta = -1
			case keyPgUp:
				delta = -m.height
			case keyPgDown:
				delta = m.height
			}
			m.detailScroll = clampDetailScroll(m.detailScroll+delta, m.detailLineCount(), m.height)
			return m, nil
		}
	}
	if m.state == ViewStateDetail && m.history != nil {
		_, cmd := m.history.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m *CostViewModel) applyFilter() {
	m.results = viewmodel.FilterCostResults(m.allResults, m.textInput.Value())
	m.applySort()
	m.rebuildTable()
}

func (m *CostViewModel) cycleSort() {
	m.sortBy = (m.sortBy + 1) % numSortFields
	m.applySort()
	m.rebuildTable()
}

func (m *CostViewModel) applySort() {
	if m.isActual && m.groupBy.IsTimeBasedGrouping() {
		return
	}

	viewmodel.SortCostResults(m.results, m.sortBy, m.isActual)
}

// WithWarnings adds lines under the list, such as what a filter left out.
func (m *CostViewModel) WithWarnings(lines []string) *CostViewModel {
	m.warnings = lines
	return m
}

// WithTrends adds a Trend column when history sparklines are available.
// A nil map leaves the existing columns in place.
func (m *CostViewModel) WithTrends(trends map[string]string) *CostViewModel {
	if m == nil || trends == nil {
		return m
	}
	m.trends = trends
	if m.height == 0 {
		m.refreshCostTable(defaultHeight)
		return m
	}
	m.rebuildTable()
	return m
}

func (m *CostViewModel) rebuildTable() {
	m.refreshCostTable(max(m.height-summaryHeight-1, minHeight))
}

func (m *CostViewModel) refreshCostTable(height int) {
	switch {
	case m.isActual && m.groupBy.IsTimeBasedGrouping():
		m.table = NewAggregationTable(m.aggregations, height)
	case m.isActual:
		m.table = newActualCostTable(m.results, height, m.trends)
	default:
		m.table = newResultTable(m.results, height, m.trends)
	}
}

// View renders the current view.
func (m *CostViewModel) View() tea.View {
	switch m.state {
	case ViewStateInitializing:
		// CostViewModel does not use the Initializing state; included for exhaustiveness.
		return tea.NewView("")
	case ViewStateQuitting:
		return tea.NewView("")
	case ViewStateError:
		return tea.NewView(fmt.Sprintf("Error: %v\n", m.err))
	case ViewStateLoading:
		return tea.NewView(RenderLoading(m.loading))
	case ViewStateDetail:
		if m.selected >= 0 && m.selected < len(m.results) {
			return tea.NewView(m.renderCostDetail(m.results[m.selected]))
		}
		return tea.NewView(msgSelectedOutOfBounds)
	case ViewStateList:
		return tea.NewView(m.renderListView())
	default:
		return tea.NewView("")
	}
}

func (m *CostViewModel) detailLineCount() int {
	if m.selected < 0 || m.selected >= len(m.results) {
		return 1
	}
	return strings.Count(m.costDetailBody(m.results[m.selected]), "\n") + 1
}

func (m *CostViewModel) costDetailBody(resource engine.CostResult) string {
	body := RenderDetailView(resource, m.width)
	if m.history != nil {
		if section := m.history.View().Content; section != "" {
			body += "\n" + section
		}
	}
	return body
}

func (m *CostViewModel) renderCostDetail(resource engine.CostResult) string {
	shown, _ := visibleDetail(m.costDetailBody(resource), m.detailScroll, m.height)
	return shown
}

func (m *CostViewModel) renderListView() string {
	summary := RenderCostSummary(m.ctx, m.results, m.width)
	tableView := m.table.View()
	parts := []string{summary, tableView}
	if warning := strings.Join(slices.Concat(engine.ActualCostWarnings(m.results), m.warnings), "\n"); warning != "" {
		parts = append(parts, warning)
	}
	if m.showFilter {
		parts = append(parts, "\nFilter: "+m.textInput.View())
	}
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}
