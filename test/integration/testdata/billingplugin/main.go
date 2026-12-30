// Fixture plugin that sends one cost for each UTC day, as a billing plugin does.
// The resource id says how its days are marked.
package main

import (
	"context"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/rs/zerolog"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

const (
	pluginName   = "billing-fixture"
	hourlyCost   = 0.5
	monthlyHours = 730
)

type plugin struct {
	*pluginsdk.BasePlugin
}

func (p *plugin) Supports(context.Context, *pbc.SupportsRequest) (*pbc.SupportsResponse, error) {
	return &pbc.SupportsResponse{Supported: true}, nil
}

func (p *plugin) GetProjectedCost(
	context.Context, *pbc.GetProjectedCostRequest,
) (*pbc.GetProjectedCostResponse, error) {
	return &pbc.GetProjectedCostResponse{
		Currency: "USD", UnitPrice: hourlyCost, CostPerMonth: hourlyCost * monthlyHours,
	}, nil
}

func (p *plugin) GetActualCost(
	_ context.Context, req *pbc.GetActualCostRequest,
) (*pbc.GetActualCostResponse, error) {
	mark := pbc.CostProvenance_COST_PROVENANCE_BILLED
	switch {
	case strings.Contains(req.GetResourceId(), "estimated"):
		mark = pbc.CostProvenance_COST_PROVENANCE_ESTIMATED
	case strings.Contains(req.GetResourceId(), "unmarked"):
		mark = pbc.CostProvenance_COST_PROVENANCE_UNSPECIFIED
	}
	response := &pbc.GetActualCostResponse{}
	end := req.GetEnd().AsTime()
	for from := req.GetStart().AsTime(); from.Before(end); {
		to := from.Truncate(24*time.Hour).AddDate(0, 0, 1)
		if to.After(end) {
			to = end
		}
		response.Results = append(response.Results, &pbc.ActualCostResult{
			Timestamp: timestamppb.New(from), Cost: hourlyCost * to.Sub(from).Hours(), Source: pluginName, Provenance: mark,
		})
		from = to
	}
	return response, nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	logger := zerolog.New(os.Stderr)
	if err := pluginsdk.Serve(ctx, pluginsdk.ServeConfig{
		Plugin: &plugin{BasePlugin: pluginsdk.NewBasePlugin(pluginName)},
		PluginInfo: pluginsdk.NewPluginInfo(pluginName, "0.1.0",
			pluginsdk.WithProviders("aws"),
			pluginsdk.WithCapabilities(
				pbc.PluginCapability_PLUGIN_CAPABILITY_PROJECTED_COSTS,
				pbc.PluginCapability_PLUGIN_CAPABILITY_ACTUAL_COSTS,
			),
		),
		Logger: &logger,
	}); err != nil {
		logger.Error().Err(err).Msg("serve")
		os.Exit(1)
	}
}
