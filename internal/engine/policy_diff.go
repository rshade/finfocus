package engine

import (
	"context"

	"github.com/rs/zerolog"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/pluginhost"
)

// WithPolicySources makes a projected diff carry the policy results of these
// sources. With none, the diff has no policy data and no source is called.
func (e *Engine) WithPolicySources(sources []*pluginhost.Client) *Engine {
	if e == nil {
		return nil
	}
	e.policySources = sources
	return e
}

// attachPolicies asks the policy sources about every resource that remains after
// the plan, weighted by the prices the diff already holds. It runs before
// splitDiffOrigins, while resource and entry indexes still line up. Like
// reportPolicies, it fails only for a canceled caller.
func (e *Engine) attachPolicies(
	ctx context.Context,
	resources []ResourceDescriptor,
	plan diffPricingPlan,
	before, after []*CostResult,
	diff *DiffResult,
) error {
	if len(e.policySources) == 0 || len(plan.after) == 0 {
		return nil
	}
	prices := make([]*CostResult, len(plan.after))
	for i, at := range plan.afterAt {
		prices[i] = after[at]
	}
	report, err := e.reportPolicies(ctx, plan.after, e.policySources, prices)
	if err != nil {
		return err
	}
	policies := make([]*ResourcePolicy, len(resources))
	for i, at := range plan.afterAt {
		policies[at] = newResourcePolicy(report.outcomes[i])
	}
	entry := 0
	for i, resource := range resources {
		if isUnpricedInternalType(resource.Type, before[i], after[i]) {
			continue
		}
		diff.Entries[entry].Policy = policies[i]
		entry++
	}
	diff.Policy = report
	return nil
}

// reportPolicies is the evaluation inside a cost report: bounded in time, quiet
// about causes, and weighted by the prices the report shows, which line up with
// resources. A source that fails or runs out of time leaves unknown results. The
// only error is a canceled caller, whose report must not be shown.
func (e *Engine) reportPolicies(
	ctx context.Context, resources []ResourceDescriptor, sources []*pluginhost.Client, prices []*CostResult,
) (*PolicyReport, error) {
	caller := ctx
	timeout := e.policyReportTimeout
	if timeout <= 0 {
		timeout = defaultQueryTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// The report prints how many results are missing. A warning for each
	// resource would bury the costs when a source is down, so the causes are
	// logged only at debug level. The policy check command shows them.
	if log := logging.FromContext(ctx); log.GetLevel() > zerolog.DebugLevel {
		ctx = log.Level(zerolog.ErrorLevel).WithContext(ctx)
	}
	report := newPolicyReport()
	report.evaluate(ctx, resources, sources, prices)
	if err := caller.Err(); err != nil {
		return nil, err
	}
	if e.ProjectedBasis() != config.ProjectedBasisBilled {
		// The report labels list prices. Its policy results leave them unlabeled.
		for i := range report.Rules {
			report.Rules[i].Basis = ""
		}
	}
	return &report, nil
}
