// Fixture pricing plugin for the documentation examples. Prices come from one
// fixed table, so documented output never changes and needs no network. It
// takes its name from the installed binary, so one build can stand in for
// several plugins.
package main

import (
	"context"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/rs/zerolog"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

const hoursPerMonth = 730

type price struct {
	monthly     float64
	monthToDate float64
	savings     float64
	advice      string
}

// prices is keyed by the size property of a resource, or by its type for a
// resource that has no size.
func prices() map[string]price {
	return map[string]price{
		"m5.2xlarge":           {monthly: 280.32, monthToDate: 13.82, savings: 140.16, advice: "Resize to m5.xlarge"},
		"m5.4xlarge":           {monthly: 560.64, monthToDate: 27.65},
		"db.t3.medium":         {monthly: 52.56, monthToDate: 2.59},
		"db.r5.4xlarge":        {monthly: 1401.60, monthToDate: 69.12},
		"n2-standard-16":       {monthly: 567.21, monthToDate: 27.97},
		"aws:s3/bucket:Bucket": {monthly: 2.30, monthToDate: 0.11},
	}
}

type plugin struct {
	*pluginsdk.BasePlugin

	name string
}

func lookup(resource *pbc.ResourceDescriptor) (price, bool) {
	table := prices()
	for _, key := range []string{"instanceType", "instanceClass", "machineType"} {
		if found, ok := table[resource.GetTags()[key]]; ok {
			return found, true
		}
	}
	if found, ok := table[resource.GetSku()]; ok {
		return found, true
	}
	found, ok := table[resource.GetResourceType()]
	return found, ok
}

func (p *plugin) Supports(_ context.Context, req *pbc.SupportsRequest) (*pbc.SupportsResponse, error) {
	if _, ok := lookup(req.GetResource()); !ok {
		return &pbc.SupportsResponse{Reason: "not in the fixture price table"}, nil
	}
	return &pbc.SupportsResponse{Supported: true}, nil
}

func (p *plugin) GetProjectedCost(
	_ context.Context, req *pbc.GetProjectedCostRequest,
) (*pbc.GetProjectedCostResponse, error) {
	found, ok := lookup(req.GetResource())
	if !ok {
		return nil, status.Error(codes.InvalidArgument, "not in the fixture price table")
	}
	return &pbc.GetProjectedCostResponse{
		Currency:      "USD",
		CostPerMonth:  found.monthly,
		UnitPrice:     found.monthly / hoursPerMonth,
		BillingDetail: "On-demand, 730 hours/month",
	}, nil
}

func (p *plugin) GetActualCost(
	_ context.Context, req *pbc.GetActualCostRequest,
) (*pbc.GetActualCostResponse, error) {
	found, ok := lookup(req.GetResource())
	if !ok {
		return &pbc.GetActualCostResponse{}, nil
	}
	return &pbc.GetActualCostResponse{Results: []*pbc.ActualCostResult{{
		Cost:      found.monthToDate,
		Timestamp: req.GetStart(),
		Source:    p.name,
	}}}, nil
}

func (p *plugin) GetRecommendations(
	_ context.Context, req *pbc.GetRecommendationsRequest,
) (*pbc.GetRecommendationsResponse, error) {
	response := &pbc.GetRecommendationsResponse{}
	var total float64
	for _, resource := range req.GetTargetResources() {
		found, ok := lookup(resource)
		if !ok || found.savings == 0 {
			continue
		}
		total += found.savings
		response.Recommendations = append(response.Recommendations, &pbc.Recommendation{
			Id:          p.name + ":" + resource.GetId(),
			Category:    pbc.RecommendationCategory_RECOMMENDATION_CATEGORY_COST,
			ActionType:  pbc.RecommendationActionType_RECOMMENDATION_ACTION_TYPE_RIGHTSIZE,
			Description: found.advice,
			Source:      p.name,
			Resource: &pbc.ResourceRecommendationInfo{
				Id:           resource.GetId(),
				Provider:     resource.GetProvider(),
				ResourceType: resource.GetResourceType(),
			},
			Impact: &pbc.RecommendationImpact{EstimatedSavings: found.savings, Currency: "USD"},
		})
	}
	response.Summary = &pbc.RecommendationSummary{
		TotalRecommendations:  int32(len(response.GetRecommendations())),
		TotalEstimatedSavings: total,
		Currency:              "USD",
	}
	return response, nil
}

func main() {
	name := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(os.Args[0]), "finfocus-plugin-"), ".exe")
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	logger := zerolog.New(os.Stderr)
	err := pluginsdk.Serve(ctx, pluginsdk.ServeConfig{
		Plugin: &plugin{BasePlugin: pluginsdk.NewBasePlugin(name), name: name},
		PluginInfo: pluginsdk.NewPluginInfo(name, "0.1.0",
			pluginsdk.WithProviders("aws", "gcp"),
			pluginsdk.WithCapabilities(
				pbc.PluginCapability_PLUGIN_CAPABILITY_PROJECTED_COSTS,
				pbc.PluginCapability_PLUGIN_CAPABILITY_ACTUAL_COSTS,
				pbc.PluginCapability_PLUGIN_CAPABILITY_RECOMMENDATIONS,
			),
		),
		Logger: &logger,
	})
	if err != nil {
		logger.Error().Err(err).Msg("serve")
		os.Exit(1)
	}
}
