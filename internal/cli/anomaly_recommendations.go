package cli

import (
	"context"
	"errors"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/engine/cache"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/stackload"
)

// errAnomalyRecommendationsEngine reports a vendor-anomaly fetch that has no
// engine to ask; the anomaly list then says vendor anomalies are unavailable.
var errAnomalyRecommendationsEngine = errors.New("recommendations engine unavailable")

// fetchAnomalyRecommendations asks the plugins for the recommendations that
// `cost anomalies` and the web Anomalies view read vendor anomalies from.
// Both call it, so the CLI and the dashboard list the same vendor anomalies.
//
// The plugins are asked only about the resources the anomaly rows list
// (anomalyRecommendationResources), so a --filter narrows the question the
// way it narrows the rows, with the overview's one filter rule. Entries are
// marked Active and located once against the whole inventory: through the
// snapshot, or for Terraform input (nil snapshot) through its descriptors.
// The scorer never runs and dismissed records are never merged: anomalies
// are not ranked, and a dismissal hides a recommendation, not a spike.
func fetchAnomalyRecommendations(
	ctx context.Context,
	eng *engine.Engine,
	clients []*pluginhost.Client,
	store cache.Cache,
	resources []engine.ResourceDescriptor,
	rows []engine.OverviewRow,
	snapshot *stackload.Snapshot,
) (*engine.RecommendationsResult, error) {
	inventory := resources
	resources = anomalyRecommendationResources(resources, rows)
	if len(resources) == 0 {
		return &engine.RecommendationsResult{}, nil
	}
	if eng == nil {
		return nil, errAnomalyRecommendationsEngine
	}
	resources = prepareRecommendationResources(ctx, clients, store, resources)
	result, err := eng.GetRecommendationsForResources(ctx, resources)
	if err != nil || result == nil {
		return result, err
	}
	annotateActiveStatus(result)
	completeRecommendations(ctx, "anomaly_recommendations", false, nil, snapshot, result)
	if snapshot == nil {
		engine.LocateRecommendations(result.Recommendations, inventoryLocateRows(inventory))
	}
	logAnomalyRecommendationErrors(ctx, result)
	return result, nil
}

// inventoryLocateRows are the rows the one locate rule matches Terraform
// input against: every resource of the input, before --filter narrows it,
// so a cloud id that two resources share stays unmatched (FR-005).
func inventoryLocateRows(inventory []engine.ResourceDescriptor) []engine.OverviewRow {
	rows := make([]engine.OverviewRow, 0, len(inventory))
	for _, resource := range inventory {
		rows = append(rows, engine.OverviewRow{URN: resource.ID, ResourceID: terraformOverviewCloudID(resource)})
	}
	return rows
}

// logAnomalyRecommendationErrors logs each plugin failure behind an
// unavailable vendor input, for the CLI and the dashboard alike.
func logAnomalyRecommendationErrors(ctx context.Context, result *engine.RecommendationsResult) {
	log := logging.FromContext(ctx)
	for _, pluginErr := range result.Errors {
		log.Warn().Ctx(ctx).Str("component", "cli").Str("operation", "anomaly_recommendations").
			Str("plugin", pluginErr.PluginName).Str("error", pluginErr.Error).
			Msg("vendor anomalies unavailable")
	}
}

// anomalyInventory is the inventory `cost anomalies` and the web Anomalies
// view both ask plugins about. Terraform input asks about its own descriptors
// and has no snapshot to locate through. A Pulumi stack asks about the snapshot's descriptors
// with deletions kept, because a vendor anomaly for a resource a preview
// deletes is still listed; anomalyRecommendationResources then drops the
// resource a replacement removes.
func anomalyInventory(
	snapshot *stackload.Snapshot,
	terraform []engine.ResourceDescriptor,
	isTerraform bool,
) ([]engine.ResourceDescriptor, *stackload.Snapshot) {
	if isTerraform {
		return terraform, nil
	}
	if snapshot == nil {
		return nil, nil
	}
	return snapshot.Descriptors(), snapshot
}

// anomalyRecommendationResources keeps the live descriptors whose URN one of
// the anomaly rows names: one per replacement, never the resource a
// replacement removes.
func anomalyRecommendationResources(
	resources []engine.ResourceDescriptor,
	rows []engine.OverviewRow,
) []engine.ResourceDescriptor {
	listed := make(map[string]struct{}, len(rows))
	for i := range rows {
		listed[rows[i].URN] = struct{}{}
	}
	var out []engine.ResourceDescriptor
	for _, resource := range collapseLiveReplacements(resources) {
		if _, ok := listed[resource.ID]; ok {
			out = append(out, resource)
		}
	}
	return out
}
