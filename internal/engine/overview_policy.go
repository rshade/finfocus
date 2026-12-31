package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/rshade/finfocus/internal/pluginhost"
)

// OverviewPolicies is the policy check of one set of overview rows.
type OverviewPolicies struct {
	Report *PolicyReport
	// ByURN holds the result of each checked row.
	ByURN map[string]*ResourcePolicy
}

// Apply sets the policy result of each row. A row that was not checked gets
// none, and a nil receiver clears every row.
func (p *OverviewPolicies) Apply(rows []OverviewRow) {
	for i := range rows {
		rows[i].Policy = nil
		if p != nil {
			rows[i].Policy = p.ByURN[rows[i].URN]
		}
	}
}

// CheckOverviewPolicies asks the policy sources about the planned resources in
// rows, weighted by the projected prices the rows already hold. It prices
// nothing. A row being deleted and a live allocation child are not planned
// resources. The result is nil when there is no source or nothing to check, and
// the only error is a canceled ctx.
func (e *Engine) CheckOverviewPolicies(
	ctx context.Context, rows []OverviewRow, sources []*pluginhost.Client,
) (*OverviewPolicies, error) {
	if e == nil || len(sources) == 0 {
		return nil, nil //nolint:nilnil // no source means no policy results, which is not a failure
	}
	resources := make([]ResourceDescriptor, 0, len(rows))
	prices := make([]*CostResult, 0, len(rows))
	for i := range rows {
		if rows[i].Status == StatusDeleting || rows[i].ExpansionSource == ExpansionSourceLive {
			continue
		}
		_, _, projected := overviewRowDescriptors(rows[i])
		resources = append(resources, projected)
		prices = append(prices, rows[i].policyPrice())
	}
	if len(resources) == 0 {
		return nil, nil //nolint:nilnil // nothing is planned, so there are no policy results
	}
	report, err := e.reportPolicies(ctx, resources, sources, prices)
	if err != nil {
		return nil, err
	}
	policies := &OverviewPolicies{Report: report, ByURN: make(map[string]*ResourcePolicy, len(resources))}
	for i, resource := range resources {
		policies.ByURN[resource.ID] = newResourcePolicy(report.outcomes[i])
	}
	return policies, nil
}

// policyPrice is the projected price the row shows, as the policy report reads
// it. A row without one still says that its billed rate could not be read.
func (r *OverviewRow) policyPrice() *CostResult {
	price := &CostResult{Adapter: adapterNone, BilledRateFailed: r.BasisError != ""}
	if r.CountsProjected() {
		price.Adapter = ""
		price.Monthly = r.ProjectedCost.MonthlyCost
		price.Currency = r.ProjectedCost.Currency
		price.ProjectedBasis = r.ProjectedCost.Basis
	}
	return price
}

// Headline counts the checked resources by status, worst first, in the words of
// the Policy column.
func (p *OverviewPolicies) Headline() string {
	counts := make(map[string]int)
	for _, policy := range p.ByURN {
		counts[policy.Status]++
	}
	var parts []string
	for _, status := range []string{policyMandatoryFailure, policyAdvisoryFailure, policyUnknown, policyPass} {
		if counts[status] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[status], (&ResourcePolicy{Status: status}).Display()))
		}
	}
	if len(parts) == 0 {
		return "no rule applies"
	}
	return strings.Join(parts, ", ")
}
