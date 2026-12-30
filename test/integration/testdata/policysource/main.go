// Command policysource supplies deterministic prices and rules for integration tests.
package main

import (
	"context"
	"errors"
	"os"

	"github.com/rs/zerolog"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

type source struct{ *pluginsdk.BasePlugin }

func (*source) Supports(context.Context, *pbc.SupportsRequest) (*pbc.SupportsResponse, error) {
	return &pbc.SupportsResponse{Supported: true}, nil
}

func (*source) GetProjectedCost(context.Context, *pbc.GetProjectedCostRequest) (*pbc.GetProjectedCostResponse, error) {
	return &pbc.GetProjectedCostResponse{Currency: "USD", CostPerMonth: 10, UnitPrice: 10}, nil
}

func (*source) EvaluatePolicies(
	_ context.Context,
	req *pbc.EvaluatePoliciesRequest,
) (*pbc.EvaluatePoliciesResponse, error) {
	if err := pluginsdk.ValidateEvaluatePoliciesRequest(req); err != nil {
		return nil, err
	}
	mode := os.Getenv("FINFOCUS_FIXTURE_POLICY")
	if mode == "error" {
		return nil, errors.New("policy service unavailable")
	}
	resp := &pbc.EvaluatePoliciesResponse{}
	severity := pbc.PolicySeverity_POLICY_SEVERITY_MANDATORY
	if os.Getenv("FINFOCUS_FIXTURE_ADVISORY") == "1" {
		severity = pbc.PolicySeverity_POLICY_SEVERITY_ADVISORY
	}
	for i := range req.GetResources() {
		if mode == "unset" || (i == 0 && (mode == "partial" || mode == "mixed")) {
			resp.Results = append(resp.Results, &pbc.PolicyResult{})
			continue
		}
		outcome := &pbc.PolicyRuleOutcome{
			RuleId:   "owner",
			Outcome:  pbc.PolicyOutcome_POLICY_OUTCOME_FAIL,
			Severity: severity,
		}
		evaluation := &pbc.PolicyEvaluation{Outcomes: []*pbc.PolicyRuleOutcome{outcome}}
		switch mode {
		case "pass", "partial":
			outcome.Outcome = pbc.PolicyOutcome_POLICY_OUTCOME_PASS
		case "empty":
			evaluation.Outcomes = nil
		}
		resp.Results = append(
			resp.Results,
			&pbc.PolicyResult{Result: &pbc.PolicyResult_Evaluation{Evaluation: evaluation}},
		)
	}
	return resp, nil
}

func main() {
	logger := zerolog.New(os.Stderr)
	plugin := &source{pluginsdk.NewBasePlugin("policysource")}
	info := pluginsdk.NewPluginInfo("policysource", "0.1.0", pluginsdk.WithCapabilities(
		pbc.PluginCapability_PLUGIN_CAPABILITY_POLICY_SOURCE, pbc.PluginCapability_PLUGIN_CAPABILITY_PROJECTED_COSTS))
	if err := pluginsdk.Serve(
		context.Background(),
		pluginsdk.ServeConfig{Plugin: plugin, PluginInfo: info, Logger: &logger},
	); err != nil {
		os.Exit(1)
	}
}
