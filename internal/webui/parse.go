package webui

import (
	"context"

	"github.com/rshade/finfocus/internal/engine"
)

// LoadParsedOverview calls the CLI's local input loader and converts its
// descriptors to rows for the normal overview enrichment pipeline.
func LoadParsedOverview(
	ctx context.Context,
	load func(context.Context) ([]engine.ResourceDescriptor, error),
) ([]engine.OverviewRow, error) {
	resources, err := load(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]engine.OverviewRow, 0, len(resources))
	for _, resource := range engine.CollapseReplacements(resources) {
		op := resource.Operation
		if op == "" {
			op = engine.DiffOperationCreate
		}
		rows = append(rows, engine.OverviewRow{
			URN: resource.ID, Type: resource.Type, Provider: resource.Provider,
			Status: engine.MapOperationToStatus(op), Properties: resource.Properties,
			BaselineUnavailable: resource.BaselineUnavailable,
		})
	}
	return rows, nil
}

// ParserSource identifies a locally selected input without exposing its full
// path, options, or the plugin's raw warning text.
type ParserSource struct {
	Format   string `json:"format"`
	Input    string `json:"input"`
	Plugin   string `json:"plugin,omitempty"`
	Warnings int    `json:"warnings,omitempty"`
	// DeclaresOnly says the parser named no resource that already exists. It
	// covers the whole input, before any filter.
	DeclaresOnly bool `json:"-"`
}

// SetParserSource sends parser metadata to live and reconnecting dashboards.
func (s *Session) SetParserSource(source ParserSource) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.parserSource = &source
	s.publishLocked("run_status", s.runStatusLocked())
}

// parserActualCostNote explains an empty Actual Costs page of a parser project.
const parserActualCostNote = "FinFocus reads this project from its files, which don't say what is deployed, " +
	"so there are no actual costs to show. Overview shows the projected costs."

// parserDeclaresOnly reports whether the resources come from an input that says
// of none that it already exists.
func (s *Session) parserDeclaresOnly() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.parserSource != nil && s.parserSource.DeclaresOnly
}

func overviewDeltaDisplay(t engine.OverviewTotals, display string) string {
	if t.BaselineUnavailable {
		return "Unknown"
	}
	return display
}
