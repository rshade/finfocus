// Fixture plugin that bills every resource by UTC day. The daily cost triples
// on DAILY_STEP (YYYY-MM-DD).
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/rs/zerolog"
	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	pluginName = "dailyfixture"
	dailyCost  = 10
	stepFactor = 3
)

type plugin struct {
	*pluginsdk.BasePlugin

	step time.Time
}

func (p *plugin) Supports(context.Context, *pbc.SupportsRequest) (*pbc.SupportsResponse, error) {
	return &pbc.SupportsResponse{Supported: true}, nil
}

func (p *plugin) GetProjectedCost(
	context.Context, *pbc.GetProjectedCostRequest,
) (*pbc.GetProjectedCostResponse, error) {
	const daysPerMonth = 30
	return &pbc.GetProjectedCostResponse{Currency: "USD", CostPerMonth: dailyCost * daysPerMonth}, nil
}

func (p *plugin) GetActualCost(
	_ context.Context, request *pbc.GetActualCostRequest,
) (*pbc.GetActualCostResponse, error) {
	response := &pbc.GetActualCostResponse{}
	end := request.GetEnd().AsTime()
	for day := request.GetStart().AsTime().Truncate(24 * time.Hour); day.Before(end); day = day.AddDate(0, 0, 1) {
		cost := float64(dailyCost)
		if !day.Before(p.step) {
			cost *= stepFactor
		}
		response.Results = append(response.Results, &pbc.ActualCostResult{
			Timestamp: timestamppb.New(day), Cost: cost, Source: pluginName,
			Provenance:  pbc.CostProvenance_COST_PROVENANCE_BILLED,
			FocusRecord: &pbc.FocusCostRecord{BillingCurrency: "USD"},
		})
	}
	return response, nil
}

func main() {
	step, err := time.Parse(time.DateOnly, os.Getenv("DAILY_STEP"))
	if err != nil {
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	logger := zerolog.New(os.Stderr)
	served := pluginsdk.Serve(ctx, pluginsdk.ServeConfig{
		Plugin:     &plugin{BasePlugin: pluginsdk.NewBasePlugin(pluginName), step: step},
		PluginInfo: pluginsdk.NewPluginInfo(pluginName, "0.1.0"),
		Logger:     &logger,
	})
	if served != nil {
		os.Exit(1)
	}
}
