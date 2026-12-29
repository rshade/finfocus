package stackload

import (
	"context"
	"maps"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/ingest"
	"github.com/rshade/finfocus/internal/sourcepos"
)

// Snapshot contains the inventory and availability of one stack load.
type Snapshot struct {
	// StackName identifies the selected stack when known.
	StackName string
	// ProjectDir records the resolved project directory.
	ProjectDir string
	// ManifestTime is the export manifest timestamp.
	ManifestTime string
	// State holds deployed resources used to build overview rows.
	State []engine.StateResource
	// RawState holds deployed custom resources used for descriptor mapping.
	RawState []ingest.StackExportResource
	// ComponentURNs lists deployed non-custom resources. A preview step for one
	// is in the state, though it has no descriptor.
	ComponentURNs []string
	// Plan holds the parsed preview when available.
	Plan *ingest.PulumiPlan
	// Steps holds the preview operations used by the overview engine.
	Steps []engine.PlanStep
	// StateStatus reports whether deployed state is available.
	StateStatus Status
	// PlanStatus reports whether a preview is available.
	PlanStatus Status
	// OmittedUnchanged counts unchanged resources absent from the preview.
	OmittedUnchanged int
	// Mismatches lists resource URNs that disagree between state and preview.
	Mismatches []string
	graph      engine.DependencyGraph
	stateGraph engine.DependencyGraph
	resolver   *sourcepos.Resolver
}

// Graph returns the dependency graph of this load. The graph is shared and
// must not be modified.
func (s *Snapshot) Graph() engine.DependencyGraph {
	return s.graph
}

// LocationsResolved reports whether declaration locations were resolved against
// a project directory. An explicit state file, and any other load with no
// project directory, leaves it false.
func (s *Snapshot) LocationsResolved() bool {
	return s != nil && s.resolver != nil
}

// UseProjectDir marks declaration locations as resolved against projectDir.
// Rows already on the snapshot are left unchanged. An empty directory does
// nothing, so a load that has no project directory stays unresolved.
func (s *Snapshot) UseProjectDir(projectDir string) {
	if s == nil || projectDir == "" {
		return
	}
	s.ProjectDir = projectDir
	s.resolver = locationResolver(Source{ProjectDir: projectDir})
}

// WithPlan returns a new snapshot with a preview attached, preserving the receiver.
func (s *Snapshot) WithPlan(plan *ingest.PulumiPlan) *Snapshot {
	next := *s
	next.Plan = plan
	next.graph = OverlayPlanGraph(s.stateGraph, plan)
	next.Steps = nil
	next.PlanStatus = Status{Reason: ReasonNotRequested}
	if plan != nil {
		next.Steps = convertPlanSteps(plan.Steps, s.resolver)
		next.PlanStatus = Status{Loaded: true, Reason: ReasonNone}
	}
	inventoryProviderScope(next.RawState, plan).annotateSteps(next.Steps)
	next.updateMetadata()
	return &next
}

// Rows returns independent overview rows using the common engine merge.
func (s *Snapshot) Rows(ctx context.Context) ([]engine.OverviewRow, error) {
	if !s.PlanStatus.Loaded {
		return s.DeployedRows(ctx), nil
	}
	rows, err := engine.MergeResourcesForOverview(ctx, s.copyState(), s.Steps)
	if err != nil {
		return nil, err
	}
	s.ApplyRefTags(ctx, rows)
	return rows, nil
}

// ApplyRefTags sets each row's RefTags from references resolved over the whole
// inventory. A row prices alone, so without them its references to other
// resources would vanish. A target the preview omits as unchanged resolves from
// deployed state, so the projection and the baseline stay comparable.
func (s *Snapshot) ApplyRefTags(ctx context.Context, rows []engine.OverviewRow) {
	deployed := engine.RefTagsByID(ctx, s.DeployedDescriptors())
	if !s.PlanStatus.Loaded {
		setRefTags(rows, deployed, deployed)
		return
	}
	setRefTags(rows, engine.RefTagsByID(ctx, s.Descriptors()), deployed)
}

// setRefTags gives each row the tags its references resolve to after the
// preview (projected) and in deployed state (baseline).
func setRefTags(rows []engine.OverviewRow, projected, baseline map[string]map[string]any) {
	for i := range rows {
		rows[i].RefTags = maps.Clone(projected[rows[i].URN])
		rows[i].BaselineRefTags = maps.Clone(baseline[rows[i].URN])
	}
}

// DeployedRows returns overview rows for the deployed state alone, ignoring
// any loaded preview: the rows a state-only overview starts from.
func (s *Snapshot) DeployedRows(ctx context.Context) []engine.OverviewRow {
	rows := engine.NewRowsFromState(ctx, s.copyState())
	deployed := engine.RefTagsByID(ctx, s.DeployedDescriptors())
	setRefTags(rows, deployed, deployed)
	return rows
}

func (s *Snapshot) copyState() []engine.StateResource {
	state := make([]engine.StateResource, len(s.State))
	copy(state, s.State)
	for i := range state {
		state[i].Properties = ingest.CopyProperties(state[i].Properties)
		state[i].CreatedAt = copyTime(state[i].CreatedAt)
		state[i].ModifiedAt = copyTime(state[i].ModifiedAt)
	}
	return state
}

// PendingChanges reports the number of changing preview steps.
func (s *Snapshot) PendingChanges(ctx context.Context) (bool, int) {
	return engine.DetectPendingChanges(ctx, s.Steps)
}
