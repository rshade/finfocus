package tui

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/internal/support"
)

// goldenDayOfMonth is the fixed day used for all golden file tests so that
// delta / cost-impact calculations produce deterministic output regardless
// of the actual date the tests are run.
const goldenDayOfMonth = 15

// goldenWidth is the terminal width used for golden file tests.
const goldenWidth = 100

// newGoldenModel creates a minimal OverviewModel in ViewStateDetail with
// fixed width for deterministic golden file output.
func newGoldenModel(t *testing.T, rows []engine.OverviewRow) OverviewModel {
	t.Helper()
	// Pre-populate ComputedDelta with a fixed day for deterministic output.
	engine.PopulateComputedDeltas(rows, goldenDayOfMonth)
	ctx := context.Background()
	model, _ := NewOverviewModel(ctx, rows, len(rows), nil, nil)
	model.state = ViewStateDetail
	model.selected = 0
	model.width = goldenWidth
	model.allRows = computeRowResults(rows)
	model.rows = computeRowResults(rows)
	return model
}

// TestGolden_DetailView_ActiveResource verifies the detail view for an active
// resource with both actual and projected cost data.
func TestGolden_DetailView_ActiveResource(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, goldenDayOfMonth, 12, 0, 0, 0, time.UTC)
	period := engine.DateRange{Start: now.Add(-14 * 24 * time.Hour), End: now}

	rows := []engine.OverviewRow{
		{
			URN:    "urn:pulumi:prod::myapp::aws:ec2/instance:Instance::web-server",
			Type:   "aws:ec2/instance:Instance",
			Status: engine.StatusActive,
			ActualCost: &engine.ActualCostData{
				MTDCost:  75.50,
				Currency: "USD",
				Period:   period,
				Breakdown: map[string]float64{
					"compute": 60.00,
					"storage": 15.50,
				},
			},
			ProjectedCost: &engine.ProjectedCostData{
				MonthlyCost: 150.00,
				Currency:    "USD",
				Breakdown: map[string]float64{
					"compute": 120.00,
					"storage": 30.00,
				},
			},
		},
	}

	model := newGoldenModel(t, rows)
	output := model.renderDetailViewForDay(goldenDayOfMonth)
	testGolden(t, "detail_active_resource", output)
}

// TestGolden_DetailView_UpdatingResource verifies the detail view for a resource
// being updated, including property changes and cost impact.
func TestGolden_DetailView_UpdatingResource(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, goldenDayOfMonth, 12, 0, 0, 0, time.UTC)
	period := engine.DateRange{Start: now.Add(-14 * 24 * time.Hour), End: now}

	rows := []engine.OverviewRow{
		{
			URN:    "urn:pulumi:prod::myapp::aws:ec2/instance:Instance::web-server",
			Type:   "aws:ec2/instance:Instance",
			Status: engine.StatusUpdating,
			PropertyDiffs: []engine.PropertyDiff{
				{Key: "instanceType", OldValue: "t3.medium", NewValue: "t3.large"},
				{Key: "rootBlockDevice", OldValue: "20", NewValue: "50"},
			},
			ActualCost: &engine.ActualCostData{
				MTDCost:  50.00,
				Currency: "USD",
				Period:   period,
			},
			ProjectedCost: &engine.ProjectedCostData{
				MonthlyCost: 150.00,
				Currency:    "USD",
			},
		},
	}

	model := newGoldenModel(t, rows)
	output := model.renderDetailViewForDay(goldenDayOfMonth)
	testGolden(t, "detail_updating_resource", output)
}

// TestGolden_DetailView_ReferencedChange verifies the detail view for an
// unchanged resource whose price changes with one it references.
func TestGolden_DetailView_ReferencedChange(t *testing.T) {
	t.Parallel()

	model := newGoldenModel(t, []engine.OverviewRow{{
		URN:                   "urn:pulumi:prod::myapp::aws:ecs/service:Service::api",
		Type:                  "aws:ecs/service:Service",
		Status:                engine.StatusActive,
		ProjectedCost:         &engine.ProjectedCostData{MonthlyCost: 36.04, Currency: "USD"},
		BaselineProjectedCost: &engine.ProjectedCostData{MonthlyCost: 18.02, Currency: "USD"},
	}})
	testGolden(t, "detail_referenced_change", model.renderDetailViewForDay(goldenDayOfMonth))
}

// TestGolden_DetailView_CreatingResource verifies the detail view for a new
// resource being created with projected cost and cost impact.
func TestGolden_DetailView_CreatingResource(t *testing.T) {
	t.Parallel()

	rows := []engine.OverviewRow{
		{
			URN:    "urn:pulumi:prod::myapp::aws:s3/bucket:Bucket::data-lake",
			Type:   "aws:s3/bucket:Bucket",
			Status: engine.StatusCreating,
			ProjectedCost: &engine.ProjectedCostData{
				MonthlyCost: 33.87,
				Currency:    "USD",
				Breakdown: map[string]float64{
					"storage":  25.00,
					"requests": 8.87,
				},
			},
		},
	}

	model := newGoldenModel(t, rows)
	output := model.renderDetailViewForDay(goldenDayOfMonth)
	testGolden(t, "detail_creating_resource", output)
}

// TestGolden_DetailView_DeletingResource verifies the detail view for a resource
// being deleted with actual cost and cost impact (savings).
func TestGolden_DetailView_DeletingResource(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, goldenDayOfMonth, 12, 0, 0, 0, time.UTC)
	period := engine.DateRange{Start: now.Add(-14 * 24 * time.Hour), End: now}

	rows := []engine.OverviewRow{
		{
			URN:    "urn:pulumi:prod::myapp::aws:ec2/instance:Instance::legacy",
			Type:   "aws:ec2/instance:Instance",
			Status: engine.StatusDeleting,
			ActualCost: &engine.ActualCostData{
				MTDCost:  45.00,
				Currency: "USD",
				Period:   period,
			},
		},
	}

	model := newGoldenModel(t, rows)
	output := model.renderDetailViewForDay(goldenDayOfMonth)
	testGolden(t, "detail_deleting_resource", output)
}

// TestGolden_DetailView_ReplacingResource verifies the detail view for a resource
// being replaced, including property changes and cost impact.
func TestGolden_DetailView_ReplacingResource(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, goldenDayOfMonth, 12, 0, 0, 0, time.UTC)
	period := engine.DateRange{Start: now.Add(-14 * 24 * time.Hour), End: now}

	rows := []engine.OverviewRow{
		{
			URN:    "urn:pulumi:prod::myapp::aws:ec2/instance:Instance::api-server",
			Type:   "aws:ec2/instance:Instance",
			Status: engine.StatusReplacing,
			PropertyDiffs: []engine.PropertyDiff{
				{Key: "ami", OldValue: "ami-old12345", NewValue: "ami-new67890"},
				{Key: "instanceType", OldValue: "t3.small", NewValue: "t3.xlarge"},
			},
			ActualCost: &engine.ActualCostData{
				MTDCost:  30.00,
				Currency: "USD",
				Period:   period,
			},
			ProjectedCost: &engine.ProjectedCostData{
				MonthlyCost: 120.00,
				Currency:    "USD",
			},
		},
	}

	model := newGoldenModel(t, rows)
	output := model.renderDetailViewForDay(goldenDayOfMonth)
	testGolden(t, "detail_replacing_resource", output)
}

// TestGolden_DetailView_WithRecommendations verifies the detail view with
// active recommendations displayed.
func TestGolden_DetailView_WithRecommendations(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, goldenDayOfMonth, 12, 0, 0, 0, time.UTC)
	period := engine.DateRange{Start: now.Add(-14 * 24 * time.Hour), End: now}

	rows := []engine.OverviewRow{
		{
			URN:    "urn:pulumi:prod::myapp::aws:ec2/instance:Instance::overprovisioned",
			Type:   "aws:ec2/instance:Instance",
			Status: engine.StatusActive,
			ActualCost: &engine.ActualCostData{
				MTDCost:  200.00,
				Currency: "USD",
				Period:   period,
			},
			ProjectedCost: &engine.ProjectedCostData{
				MonthlyCost: 400.00,
				Currency:    "USD",
			},
			Recommendations: []engine.Recommendation{
				{
					Type:             "Right-sizing",
					Description:      "Downsize from m5.2xlarge to m5.large based on CPU utilization (avg 12%)",
					EstimatedSavings: 150.00,
					Currency:         "USD",
					Status:           engine.RecommendationStatusActive,
				},
				{
					Type:             "Purchase Commitment",
					Description:      "Purchase 1-year reserved instance for 30% savings",
					EstimatedSavings: 120.00,
					Currency:         "USD",
					Status:           engine.RecommendationStatusActive,
				},
			},
		},
	}

	model := newGoldenModel(t, rows)
	output := model.renderDetailViewForDay(goldenDayOfMonth)
	testGolden(t, "detail_with_recommendations", output)
}

// TestGolden_DetailView_WithError verifies the detail view when a resource
// has an error condition.
func TestGolden_DetailView_WithError(t *testing.T) {
	t.Parallel()

	rows := []engine.OverviewRow{
		{
			URN:    "urn:pulumi:prod::myapp::aws:rds/instance:Instance::database",
			Type:   "aws:rds/instance:Instance",
			Status: engine.StatusActive,
			Error: &engine.OverviewRowError{
				URN:       "urn:pulumi:prod::myapp::aws:rds/instance:Instance::database",
				ErrorType: engine.ErrorTypeNetwork,
				Message:   "connection refused: dial tcp 10.0.1.5:443: i/o timeout",
				Retryable: true,
			},
		},
	}

	model := newGoldenModel(t, rows)
	output := model.renderDetailViewForDay(goldenDayOfMonth)
	testGolden(t, "detail_with_error", output)
}

// TestGolden_ListView_SourceWarningWraps verifies a long source warning wraps
// to the terminal width and shrinks the table by the rows it occupies.
func TestGolden_ListView_SourceWarningWraps(t *testing.T) {
	t.Parallel()

	rows := []engine.OverviewRow{
		{
			URN:    "urn:pulumi:prod::myapp::aws:ec2/instance:Instance::web-server",
			Type:   "aws:ec2/instance:Instance",
			Status: engine.StatusActive,
			ProjectedCost: &engine.ProjectedCostData{
				MonthlyCost: 150.00,
				Currency:    "USD",
			},
		},
	}
	const warning = "preview-only resources could not be fully inventoried because the " +
		"pending preview was incomplete, so totals may omit resources that are still being created"

	base := newListModel(t, rows)
	base.height = 40
	base.rebuildTable()

	model := newListModel(t, rows)
	model.height = 40
	model.sourceWarning = warning
	model.rebuildTable()

	require.Greater(t, model.sourceWarningRows(), 1, "warning must wrap")
	assert.Equal(t, base.table.Height()-model.sourceWarningRows(), model.table.Height())
	testGolden(t, "overview_source_warning_wrapped", model.renderListView())
}

// TestGolden_ListView_ActualLookupFailed verifies a row whose actual lookup
// failed shows ERR only in the actual column and still shows its projected
// cost. The list view renders no totals line; the engine and cli tests pin the
// totals.
func TestGolden_ListView_ActualLookupFailed(t *testing.T) {
	t.Parallel()

	failure := &engine.OverviewRowError{
		URN:       "urn:pulumi:prod::myapp::aws:ec2/instance:Instance::web-server",
		ErrorType: engine.ErrorTypeNetwork,
		Message:   "billing API unavailable",
	}
	rows := []engine.OverviewRow{
		{
			URN:           failure.URN,
			Type:          "aws:ec2/instance:Instance",
			Status:        engine.StatusActive,
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 150.00, Currency: "USD"},
			ActualError:   failure,
			Error:         failure,
			Warnings:      []engine.OverviewWarning{engine.WarnError},
		},
		{
			URN:           "urn:pulumi:prod::myapp::aws:s3/bucket:Bucket::assets",
			Type:          "aws:s3/bucket:Bucket",
			Status:        engine.StatusActive,
			ActualCost:    &engine.ActualCostData{MTDCost: 4.20, Currency: "USD"},
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 12.00, Currency: "USD"},
		},
	}

	model := newListModel(t, rows)
	model.height = 40
	model.rebuildTable()
	testGolden(t, "overview_actual_lookup_failed", model.renderListView())
}

// TestGolden_ListView_UpdateNoBaselineNoActual verifies that updating and
// replacing rows with no baseline projected cost and no actual cost show "-"
// in the Delta column instead of their full projected cost.
func TestGolden_ListView_UpdateNoBaselineNoActual(t *testing.T) {
	t.Parallel()

	diffs := []engine.PropertyDiff{{Key: "instanceType", OldValue: "m5.large", NewValue: "m5.xlarge"}}
	rows := []engine.OverviewRow{
		{
			URN:           "urn:pulumi:prod::myapp::aws:ec2/instance:Instance::upd-no-base",
			Type:          "aws:ec2/instance:Instance",
			Status:        engine.StatusUpdating,
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 99.00, Currency: "USD"},
			PropertyDiffs: diffs,
		},
		{
			URN:           "urn:pulumi:prod::myapp::aws:ec2/instance:Instance::rep-no-base",
			Type:          "aws:ec2/instance:Instance",
			Status:        engine.StatusReplacing,
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 99.00, Currency: "USD"},
			PropertyDiffs: diffs,
		},
		{
			URN:                   "urn:pulumi:prod::myapp::aws:ec2/instance:Instance::upd-priced",
			Type:                  "aws:ec2/instance:Instance",
			Status:                engine.StatusUpdating,
			BaselineProjectedCost: &engine.ProjectedCostData{MonthlyCost: 90.00, Currency: "USD"},
			ProjectedCost:         &engine.ProjectedCostData{MonthlyCost: 99.00, Currency: "USD"},
			PropertyDiffs:         diffs,
		},
	}

	engine.PopulateComputedDeltas(rows, goldenDayOfMonth)
	model := newListModel(t, rows)
	model.height = 40
	model.rebuildTable()
	testGolden(t, "overview_update_no_baseline_no_actual", model.renderListView())
}

const blastGoldenPrefix = "urn:pulumi:prod::myapp::"

func blastGoldenRow(kind, name string, monthly float64) engine.OverviewRow {
	return engine.OverviewRow{
		URN:           blastGoldenPrefix + kind + "::" + name,
		Type:          kind,
		Status:        engine.StatusActive,
		ProjectedCost: &engine.ProjectedCostData{MonthlyCost: monthly, Currency: "USD"},
	}
}

func blastGoldenChain() ([]engine.OverviewRow, engine.DependencyGraph) {
	rows := []engine.OverviewRow{
		blastGoldenRow("aws:rds/instance:Instance", "orders-db", 182.50),
		blastGoldenRow("aws:ecs/service:Service", "orders-api", 61.20),
		blastGoldenRow("aws:lb/loadBalancer:LoadBalancer", "public-lb", 18.40),
	}
	graph := engine.DependencyGraph{
		Available: true,
		Nodes: map[string]engine.DependencyNode{
			rows[0].URN: {URN: rows[0].URN},
			rows[1].URN: {URN: rows[1].URN, DependsOn: []string{rows[0].URN}},
			rows[2].URN: {URN: rows[2].URN, DependsOn: []string{rows[1].URN}},
		},
	}
	return rows, graph
}

// TestGolden_DetailView_BlastRadius verifies the BLAST RADIUS section for a
// populated tree, a resource nothing depends on, and an unavailable graph.
func TestGolden_DetailView_BlastRadius(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		golden   string
		selected int
		graph    func(engine.DependencyGraph) engine.DependencyGraph
	}{
		{name: "populated tree", golden: "detail_blast_radius_tree", selected: 0},
		{name: "nothing depends on it", golden: "detail_blast_radius_empty", selected: 2},
		{
			name:   "graph unavailable",
			golden: "detail_blast_radius_unavailable",
			graph:  func(engine.DependencyGraph) engine.DependencyGraph { return engine.DependencyGraph{} },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rows, graph := blastGoldenChain()
			if tt.graph != nil {
				graph = tt.graph(graph)
			}
			model := newGoldenModel(t, rows)
			model.selected = tt.selected
			model.graph = graph
			model.graphLoaded = true
			output := model.renderDetailViewForDay(goldenDayOfMonth)
			testGolden(t, tt.golden, output)
		})
	}
}

// TestGolden_DetailView_BlastRadiusMidChange verifies the markers for a new,
// a deleting, an unpriced and a component dependent, and the left-out note.
func TestGolden_DetailView_BlastRadiusMidChange(t *testing.T) {
	t.Parallel()

	rows := []engine.OverviewRow{
		blastGoldenRow("aws:rds/instance:Instance", "orders-db", 182.50),
		blastGoldenRow("aws:ecs/service:Service", "orders-api", 61.20),
		blastGoldenRow("aws:elasticache/cluster:Cluster", "orders-cache", 44.00),
		blastGoldenRow("aws:sqs/queue:Queue", "orders-queue", 0),
		blastGoldenRow("aws:cloudwatch/dashboard:Dashboard", "orders-dash", 0),
		blastGoldenRow("demo:index:Group", "orders-group", 0),
	}
	rows[1].Status = engine.StatusCreating
	rows[2].Status = engine.StatusDeleting
	rows[4].ProjectedCost = nil
	graph := engine.DependencyGraph{
		Available: true,
		Nodes: map[string]engine.DependencyNode{
			rows[0].URN: {URN: rows[0].URN},
			rows[1].URN: {URN: rows[1].URN, DependsOn: []string{rows[0].URN}},
			rows[2].URN: {URN: rows[2].URN, DependsOn: []string{rows[0].URN}},
			rows[3].URN: {URN: rows[3].URN, DependsOn: []string{rows[1].URN}},
			rows[4].URN: {URN: rows[4].URN, DependsOn: []string{rows[1].URN}},
			rows[5].URN: {URN: rows[5].URN, DependsOn: []string{rows[0].URN}, Component: true},
		},
	}
	model := newGoldenModel(t, rows)
	model.graph = graph
	model.graphLoaded = true

	testGolden(t, "detail_blast_radius_midchange", model.renderDetailViewForDay(goldenDayOfMonth))
}

// TestGolden_DetailView_BlastRadiusAfterPreview verifies that the section
// follows the rows and the graph after a preview on a state-only run.
func TestGolden_DetailView_BlastRadiusAfterPreview(t *testing.T) {
	t.Parallel()

	rows, graph := blastGoldenChain()
	stateGraph := engine.DependencyGraph{
		Available: true,
		Nodes: map[string]engine.DependencyNode{
			rows[0].URN: graph.Nodes[rows[0].URN],
			rows[1].URN: graph.Nodes[rows[1].URN],
			rows[2].URN: {URN: rows[2].URN},
		},
	}
	model := newGoldenModel(t, rows)
	model.state = ViewStateList
	model.isStateOnly = true
	model.graph = stateGraph
	model.graphLoaded = true
	before := model.renderDetailViewForDay(goldenDayOfMonth)
	require.Contains(t, before, "1 dependent, $61.20/month")

	updated, _ := model.Update(OverviewChangesReadyMsg{
		StatusByURN: map[string]engine.ResourceStatus{rows[1].URN: engine.StatusReplacing},
	})
	updated, _ = updated.(OverviewModel).Update(OverviewGraphReadyMsg{Graph: graph})
	model = updated.(OverviewModel)
	model.state = ViewStateDetail
	model.selected = 0

	testGolden(t, "detail_blast_radius_preview", model.renderDetailViewForDay(goldenDayOfMonth))
}

func TestBlastRadiusCopy(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "nothing depends on this resource", strings.TrimSpace(blastEmptyMsg))
	assert.Equal(t, "dependency information is not available", strings.TrimSpace(blastUnavailableMsg))
}

// TestRenderDetailBlastRadius_EmptyKeepsNote checks that a resource with no
// dependents still reports its own unresolved references (FR-007).
func TestRenderDetailBlastRadius_EmptyKeepsNote(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		note string
	}{
		{"no note", ""},
		{"unresolved note", "1 unresolved reference"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var content strings.Builder

			renderDetailBlastRadius(&content, engine.BlastRadius{Available: true, NoteDisplay: tt.note})

			out := content.String()
			assert.Contains(t, out, "nothing depends on this resource")
			assert.True(t, strings.HasSuffix(out, "\n\n"), "the section ends with one blank line")
			if tt.note == "" {
				assert.Equal(t, 1, strings.Count(out, "\n\n"))
				return
			}
			assert.Contains(t, out, tt.note)
			assert.Less(t, strings.Index(out, "nothing depends"), strings.Index(out, tt.note))
		})
	}
}

// TestDetailView_BlastRadiusScrollKeepsSummaryWithHeading checks that on a tall
// tree the count and total sit on the line right under the heading, so
// scrolling to the section always brings both into view together.
func TestDetailView_BlastRadiusScrollKeepsSummaryWithHeading(t *testing.T) {
	t.Parallel()

	const dependents = 40
	rows := []engine.OverviewRow{blastGoldenRow("aws:rds/instance:Instance", "orders-db", 100)}
	nodes := map[string]engine.DependencyNode{rows[0].URN: {URN: rows[0].URN}}
	for i := range dependents {
		row := blastGoldenRow("aws:ecs/service:Service", fmt.Sprintf("svc-%02d", i), 2)
		rows = append(rows, row)
		nodes[row.URN] = engine.DependencyNode{URN: row.URN, DependsOn: []string{rows[0].URN}}
	}
	model := newGoldenModel(t, rows)
	model.selected = 0
	model.graph = engine.DependencyGraph{Available: true, Nodes: nodes}
	model.graphLoaded = true

	content := model.renderDetailViewForDay(goldenDayOfMonth)
	lines := strings.Split(content, "\n")
	heading := -1
	for i, line := range lines {
		if strings.Contains(line, "BLAST RADIUS") {
			heading = i
			break
		}
	}
	require.GreaterOrEqual(t, heading, 0, "the section must be present")
	require.Greater(t, len(lines), 24, "the tree must be taller than the window")

	shown, offset := visibleDetail(content, heading, 12)
	require.Equal(t, heading, offset)
	shownLines := strings.Split(shown, "\n")
	assert.Contains(t, shownLines[0], "BLAST RADIUS")
	assert.Contains(t, shownLines[1], "40 dependents, $80.00/month")
	assert.Contains(t, shown, "svc-")
}

// TestGolden_InitializingChecklist pins the loading checklist mid-load: done
// phases keep the label their event reported, the active phase spins, and
// pending phases show their default names.
func TestGolden_InitializingChecklist(t *testing.T) {
	t.Parallel()

	model, _ := NewOverviewModel(t.Context(), nil, 0, nil, nil)
	sized, _ := model.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	for i, phase := range []string{
		"Loading stack state...",
		"Skipping change detection (--state-only)...",
		"Skipping preview (current state only)...",
		"Merging resources...",
	} {
		sized, _ = sized.Update(OverviewPhaseMsg{Index: i, Phase: phase})
	}

	testGolden(t, "overview_initializing_checklist", sized.View().Content)
}

// TestGolden_DetailView_ScopedBudgets verifies the detail view's budget section
// lists every configured scope in order when config scopes are shown.
func TestGolden_DetailView_ScopedBudgets(t *testing.T) {
	t.Parallel()

	rows := []engine.OverviewRow{
		{
			URN:    "urn:pulumi:prod::myapp::aws:ec2/instance:Instance::web-server",
			Type:   "aws:ec2/instance:Instance",
			Status: engine.StatusActive,
			ProjectedCost: &engine.ProjectedCostData{
				MonthlyCost: 76.00,
				Currency:    "USD",
			},
		},
	}

	model := newGoldenModel(t, rows)
	model.budgetLoaded = true
	model.budgetResult = scopedTUIBudgetResult()
	output := model.renderDetailViewForDay(goldenDayOfMonth)
	testGolden(t, "detail_scoped_budgets", output)
}

// TestGolden_DetailView_PricingFailed verifies the NOT PRICED section names the
// failed plugin with its error and lists the earlier declines, one per line.
func TestGolden_DetailView_PricingFailed(t *testing.T) {
	t.Parallel()

	model := newListModel(t, []engine.OverviewRow{{
		URN:                    "urn:pulumi:prod::myapp::aws:s3/bucket:Bucket::assets",
		Type:                   "aws:s3/bucket:Bucket",
		Status:                 engine.StatusActive,
		ProjectedPricingFailed: true,
		PricingFailure: &engine.PluginFailure{
			Plugin: "aws-public",
			Code:   "Unavailable",
			Error:  "rpc error: code = Unavailable desc = connection closed",
		},
		FailureDeclines: []string{"kubernetes: unsupported\nresource type"},
	}})
	model.height = 40

	testGolden(t, "overview_detail_pricing_failed", model.renderDetailViewForDay(goldenDayOfMonth))
}

func TestGoldenSupportColumn(t *testing.T) {
	t.Parallel()
	l := support.FromProto(&pbc.SupportLifecycle{CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED})
	model := newListModel(
		t,
		[]engine.OverviewRow{
			{
				URN:           "urn:fixture::db",
				Type:          "fixture:db",
				Status:        engine.StatusActive,
				ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 130, Currency: "EUR", SupportLifecycle: l},
			},
		},
	)
	testGolden(t, "overview_support", model.renderListView())
}

func supportTransitionLifecycle(start time.Time, standard, extended float64) *support.Lifecycle {
	ts := timestamppb.New(start)
	return support.FromProto(&pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
		Phases: []*pbc.SupportPhaseWindow{
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: ts, MonthlyCost: &standard},
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: ts, MonthlyCost: &extended},
		},
	})
}

func TestGolden_DetailView_SupportTransition(t *testing.T) {
	t.Parallel()
	// The date is far ahead so the label stays the same whenever the test runs.
	start := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	model := newGoldenModel(t, []engine.OverviewRow{{
		URN:    "urn:pulumi:prod::myapp::fixture:db/instance:Instance::db",
		Type:   "fixture:db/instance:Instance",
		Status: engine.StatusActive,
		ProjectedCost: &engine.ProjectedCostData{
			MonthlyCost:      100,
			Currency:         "EUR",
			SupportLifecycle: supportTransitionLifecycle(start, 100, 130),
		},
	}})
	model.height = 40

	testGolden(t, "overview_detail_support_transition", model.renderDetailViewForDay(goldenDayOfMonth))
}

func TestListViewFooterNamesUpcomingSupportTransition(t *testing.T) {
	t.Parallel()
	rows := func(start time.Time) []engine.OverviewRow {
		return []engine.OverviewRow{{
			URN:    "urn:fixture::db",
			Type:   "fixture:db",
			Status: engine.StatusActive,
			ProjectedCost: &engine.ProjectedCostData{
				MonthlyCost:      100,
				Currency:         "EUR",
				SupportLifecycle: supportTransitionLifecycle(start, 100, 130),
			},
		}}
	}
	soon := newListModel(t, rows(time.Now().UTC().AddDate(0, 0, 14))).renderListView()
	assert.Contains(t, soon, "1 resource enters extended within 90 days: +30.00 EUR/month")

	later := newListModel(t, rows(time.Now().UTC().AddDate(0, 0, 200))).renderListView()
	assert.NotContains(t, later, "within 90 days")
}

// supportUpcoming is a UTC midnight inside the 90-day window. February 29 moves
// forward so a calendar-year step keeps the same month and day.
func supportUpcoming(days int) time.Time {
	at := time.Now().UTC()
	day := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, days)
	if day.Month() == time.February && day.Day() == 29 {
		day = day.AddDate(0, 0, 1)
	}
	return day
}

func yearMoveLifecycle(move time.Time) *support.Lifecycle {
	low, high := 200.0, 346.0
	return support.FromProto(&pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
		Phases: []*pbc.SupportPhaseWindow{
			{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
				Start:       timestamppb.New(move.AddDate(-2, 0, 0)),
				End:         timestamppb.New(move),
				MonthlyCost: &low,
			},
			{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
				Start:       timestamppb.New(move),
				End:         timestamppb.New(move.AddDate(1, 0, 0)),
				MonthlyCost: &high,
			},
		},
	})
}

func unpricedExtendedRun(start time.Time) *support.Lifecycle {
	price := 54.0
	return support.FromProto(&pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{
		{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: timestamppb.New(start), MonthlyCost: &price},
		{
			Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
			Start: timestamppb.New(start),
			End:   timestamppb.New(start.AddDate(2, 0, 0)),
		},
		{
			Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
			Start: timestamppb.New(start.AddDate(2, 0, 0)),
			End:   timestamppb.New(start.AddDate(3, 0, 0)),
		},
	}})
}

func TestListAndDetailNameYearMoveAndUnknownPrice(t *testing.T) {
	t.Parallel()
	move := supportUpcoming(40)
	enter := supportUpcoming(30)
	rows := []engine.OverviewRow{
		{
			URN:    "urn:fixture::pg13",
			Type:   "fixture:db",
			Status: engine.StatusActive,
			ProjectedCost: &engine.ProjectedCostData{
				MonthlyCost: 200, Currency: "USD", SupportLifecycle: yearMoveLifecycle(move),
			},
		},
		{
			URN:    "urn:fixture::pg14",
			Type:   "fixture:db",
			Status: engine.StatusActive,
			ProjectedCost: &engine.ProjectedCostData{
				MonthlyCost: 54, Currency: "USD", SupportLifecycle: unpricedExtendedRun(enter),
			},
		},
	}
	require.NotNil(t, rows[0].ProjectedCost.SupportLifecycle)
	require.NotNil(t, rows[1].ProjectedCost.SupportLifecycle)
	narrow := newListModel(t, rows)
	list := narrow.renderListView()
	assert.Contains(t, list, "1 resource moves to extended year 3 within 90 days: +146.00 USD/month")
	assert.Contains(t, list, "1 resource enters extended years 1-2 within 90 days (price change unknown)")
	assert.NotContains(t, list, "with unknown price change")

	// listGoldenWidth leaves about 14 columns for Support, which hides the year
	// number. supportLabelGoldenWidth keeps that number and leaves Resource and Type readable.
	wide := narrow
	wide.width = supportLabelGoldenWidth
	wide.rebuildTable()
	wideView := wide.renderListView()
	detail := newGoldenModel(t, rows)
	detail.height = 40
	// The month split depends on the day the test runs, so the goldens pin it.
	for i := range detail.rows {
		assert.Contains(t, detail.rows[i].LifetimeDisplay, "over 36 months")
		detail.rows[i].LifetimeDisplay = "3000.00 USD (12m std + 12m ext) over 36 months"
	}
	first := detail.renderDetailViewForDay(goldenDayOfMonth)
	detail.selected = 1
	second := detail.renderDetailViewForDay(goldenDayOfMonth)

	assert.Contains(t, supportRow(wideView, "pg13"), "year 3")
	assert.Contains(t, supportRow(wideView, "pg14"), "years 1-2")
	testGolden(t, "overview_support_year_labels", freezeSupportDates(wideView))
	assert.Contains(
		t,
		first,
		"extended years 1-2 → extended year 3, "+move.Format(time.DateOnly)+" (+146.00 USD/month)",
	)
	assert.Contains(t, second, "standard → extended years 1-2, "+enter.Format(time.DateOnly)+" (price change unknown)")
	testGolden(t, "overview_detail_support_year_move", freezeSupportDates(first))
	testGolden(t, "overview_detail_support_unpriced", freezeSupportDates(second))
}

// supportLabelGoldenWidth is the list width where a year label stays visible.
const supportLabelGoldenWidth = 160

const frozenSupportDate = "2006-01-02"

// supportDatePattern also matches a date the Support cell cut after the month.
var supportDatePattern = regexp.MustCompile(`\d{4}-\d{2}-(\d{2})?`)

// freezeSupportDates replaces the real transition dates so the golden stays put.
func freezeSupportDates(view string) string {
	return supportDatePattern.ReplaceAllStringFunc(ansi.Strip(view), func(date string) string {
		return frozenSupportDate[:len(date)]
	})
}

func supportRow(view, name string) string {
	for line := range strings.SplitSeq(ansi.Strip(view), "\n") {
		if strings.Contains(line, name) {
			return line
		}
	}
	return ""
}

// TestGolden_DetailView_BilledCommitment verifies the detail view for a billed
// projection: the basis line with its window and the commitment warning.
func TestGolden_DetailView_BilledCommitment(t *testing.T) {
	t.Parallel()

	ends := time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	rows := []engine.OverviewRow{
		{
			URN:    "urn:pulumi:prod::myapp::aws:ec2/instance:Instance::web-server",
			Type:   "aws:ec2/instance:Instance",
			Status: engine.StatusActive,
			ProjectedCost: &engine.ProjectedCostData{
				MonthlyCost: 36.50,
				Currency:    "USD",
				Basis:       "billed",
				BilledWindow: &engine.BilledWindow{
					From: time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC),
					To:   time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC),
					Days: 2,
				},
				Commitments: []engine.BilledCommitment{{ID: "sp-1", EndsAt: &ends, EndsSoon: true}},
			},
		},
	}

	model := newGoldenModel(t, rows)
	output := model.renderDetailViewForDay(goldenDayOfMonth)
	testGolden(t, "detail_billed_commitment", output)
}

// TestGolden_DetailView_BilledRateUnavailableNoPrice verifies a row with no
// projected price whose bill could not be read still says why.
func TestGolden_DetailView_BilledRateUnavailableNoPrice(t *testing.T) {
	t.Parallel()

	rows := []engine.OverviewRow{
		{
			URN:        "urn:pulumi:prod::myapp::aws:ec2/instance:Instance::web-server",
			Type:       "aws:ec2/instance:Instance",
			Status:     engine.StatusActive,
			BasisError: "billed rate unavailable, kept list price: cost explorer throttled",
		},
	}

	model := newGoldenModel(t, rows)
	output := model.renderDetailViewForDay(goldenDayOfMonth)
	testGolden(t, "detail_billed_rate_unavailable_no_price", output)
}

func TestGolden_DetailView_License(t *testing.T) {
	t.Parallel()
	saved := 13.
	model := newGoldenModel(t, []engine.OverviewRow{
		{
			URN:    "urn:pulumi:prod::myapp::aws:ec2/instance:Instance::vm",
			Type:   "aws:ec2/instance:Instance",
			Status: engine.StatusActive,
			ProjectedCost: &engine.ProjectedCostData{
				Currency:    "USD",
				MonthlyCost: 45,
				Breakdown:   map[string]float64{"license": 15},
				License: &proto.IncludedLicense{
					Publisher:      "Vendor",
					Product:        "DB",
					Edition:        "Pro",
					MonthlySavings: &saved,
				},
			},
			AvailableLicenses: []engine.LicenseAvailability{
				{Source: "inventory", Metric: "core", Units: 4, Display: "inventory reports 4 available (core)"},
			},
		},
	})
	testGolden(t, "detail_license", model.renderDetailViewForDay(goldenDayOfMonth))
}
