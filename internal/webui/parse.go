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
