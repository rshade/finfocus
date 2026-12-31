package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/pluginhost"
	adapter "github.com/rshade/finfocus/internal/proto"
)

// defaultPolicyPricingTimeout bounds both pricing passes of a check: projected
// prices are otherwise unbounded. It is above the dashboard's two-minute query
// limit so that a large inventory still finishes from the CLI.
const defaultPolicyPricingTimeout = 5 * time.Minute

// PolicySourceMissingError means no plugin can evaluate policies. Failed names
// the plugins that did not start, since one of them may be the source. The
// message is safe to show a dashboard user.
type PolicySourceMissingError struct {
	Failed []string
}

func (e *PolicySourceMissingError) Error() string {
	message := "no policy source installed: use finfocus plugin install <name> to add a policy source"
	if len(e.Failed) > 0 {
		message += fmt.Sprintf(" (failed to start: %s)", strings.Join(e.Failed, ", "))
	}
	return message
}

// PolicyReport keeps rules from different plugins separate.
type PolicyReport struct {
	Rules            []PolicyRule  `json:"rules"`
	Errors           []PolicyError `json:"errors"`
	MandatoryFailure bool          `json:"mandatoryFailure"`
	// BasisErrors are failed billed-rate lookups. Each resource kept its list
	// price, so they are not unknown policy results.
	BasisErrors []PolicyBasisError `json:"basisErrors,omitempty"`
	// outcomes holds each resource's results, in inventory order. failures lists
	// the failed ones. The policy check report has never carried either.
	outcomes [][]PolicyOutcome
	failures []policyFailure
}

func newPolicyReport() PolicyReport {
	return PolicyReport{Rules: []PolicyRule{}, Errors: []PolicyError{}}
}

// PolicyBasisError has the shape of an entry in cost projected's basisErrors.
type PolicyBasisError = diffErrorJSON

// PolicyError accounts for unknown results even when no rule IDs were returned.
type PolicyError struct {
	Source  string `json:"source"`
	Unknown int    `json:"unknown"`
	Error   string `json:"error"`
}

// PolicyRule summarizes one source's answers over the planned inventory.
type PolicyRule struct {
	Source            string   `json:"source"`
	RuleID            string   `json:"ruleId"`
	Pass              int      `json:"pass"`
	Fail              int      `json:"fail"`
	NotApplicable     int      `json:"notApplicable"`
	Unknown           int      `json:"unknown"`
	Unpriced          int      `json:"unpriced"`
	Currency          string   `json:"currency"`
	FailingMonthly    float64  `json:"failingMonthly"`
	ApplicableMonthly float64  `json:"applicableMonthly"`
	FailingPercent    *float64 `json:"failingPercent"`
	FailedResources   []string `json:"failedResources"`
	MandatoryFailure  bool     `json:"mandatoryFailure"`
	// Basis of the priced amounts: list, billed, or mixed. It is empty when
	// the check projects list prices.
	Basis            string `json:"basis,omitempty"`
	BilledRateFailed int    `json:"billedRateFailed,omitempty"`
	billed, list     int
	fromPartial      int
}

// CheckPolicies prices once and sends only redacted inventory to the selected sources.
func (e *Engine) CheckPolicies(
	ctx context.Context,
	resources []ResourceDescriptor,
	sources []*pluginhost.Client,
) (PolicyReport, error) {
	report := newPolicyReport()
	if len(resources) == 0 {
		return report, nil
	}
	resources = uniqueStateInventory(resources)
	ApplyCrossResourceRefs(ctx, resources)
	prices, basisErrs, err := e.boundedPolicyPrices(ctx, resources)
	if err != nil {
		return report, fmt.Errorf("pricing resources for policy check: %w", err)
	}
	report.BasisErrors = diffErrorsJSON(basisErrs)
	report.evaluate(ctx, resources, sources, prices)
	return report, ctx.Err()
}

// evaluate sends the redacted inventory to every source and adds the answers,
// weighted by prices, which line up with resources. It is the one evaluation
// behind the policy check and every cost report. The sources are asked at the
// same time, so one that hangs does not use up the time of the others. A source
// that ctx cuts off leaves unknown results.
func (report *PolicyReport) evaluate(
	ctx context.Context,
	resources []ResourceDescriptor,
	sources []*pluginhost.Client,
	prices []*CostResult,
) {
	descriptors := make([]*pbc.ResourceDescriptor, len(resources))
	for i, r := range resources {
		// The redaction pass drops every "__" internal, including a dynamic
		// resource's serialized provider. The region is restored because the
		// descriptor's Region comes from it.
		props := RedactedProperties(ctx, r.Properties)
		if region, ok := r.Properties[adapter.ProviderRegionProperty]; ok {
			props[adapter.ProviderRegionProperty] = region
		}
		// BuildAttributes redacts its own inputs and needs the typed reference
		// values that the pass above strips.
		descriptors[i] = adapter.PrepareProjectedDescriptor(
			ctx,
			r.ID,
			r.Provider,
			r.Type,
			ConvertToProto(props),
			BuildAttributes(ctx, r.Properties),
		)
	}
	answers := make([][]*pbc.PolicyEvaluation, len(sources))
	partial := make([][]bool, len(sources))
	var asking sync.WaitGroup
	for i, source := range sources {
		asking.Go(func() { answers[i], partial[i] = policyAnswers(ctx, source, descriptors) })
	}
	asking.Wait()
	for i, source := range sources {
		report.addPolicySource(source.Name, descriptors, answers[i], partial[i], prices)
	}
}

func policyAnswers(
	ctx context.Context,
	source *pluginhost.Client,
	resources []*pbc.ResourceDescriptor,
) ([]*pbc.PolicyEvaluation, []bool) {
	const splitFactor = 2
	const maxBatch = 100
	const maxBytes = 4 << 20
	answers := make([]*pbc.PolicyEvaluation, len(resources))
	// partial marks an answer that lost some of its outcomes.
	partial := make([]bool, len(resources))
	if source.Conn == nil {
		return answers, partial
	}
	client := pbc.NewPolicySourceServiceClient(source.Conn)
	log := logging.FromContext(ctx)
	// unknown records why a resource has no policy answer.
	unknown := func(resourceID string, err error) {
		log.Warn().Ctx(ctx).Err(err).Str("component", "engine").Str("operation", "policy_check").
			Str("plugin", source.Name).Str("resource_id", resourceID).Msg("policy result unavailable")
	}
	for start := 0; start < len(resources) && ctx.Err() == nil; {
		end := min(start+maxBatch, len(resources))
		req := &pbc.EvaluatePoliciesRequest{Resources: resources[start:end]}
		// A single invalid descriptor must not hide failures on adjacent resources.
		for end > start && (proto.Size(req) > maxBytes || pluginsdk.ValidateEvaluatePoliciesRequest(req) != nil) {
			end = start + (end-start)/splitFactor
			req.Resources = resources[start:end]
		}
		if end == start {
			one := &pbc.EvaluatePoliciesRequest{Resources: resources[start : start+1]}
			err := pluginsdk.ValidateEvaluatePoliciesRequest(one)
			if err == nil {
				err = errors.New("resource is larger than the request limit")
			}
			unknown(resources[start].GetId(), err)
			start++
			continue
		}
		results, err := policyBatch(ctx, client, req)
		for i, resource := range req.GetResources() {
			if err != nil {
				unknown(resource.GetId(), err)
				continue
			}
			answer, answerErr := policyAnswer(results[i])
			if answerErr != nil {
				unknown(resource.GetId(), answerErr)
				partial[start+i] = answer != nil
			}
			answers[start+i] = answer
		}
		start = end
	}
	return answers, partial
}

// policyBatch returns one result per requested resource. Results are
// positional, so a wrong count makes all of them unusable.
func policyBatch(
	ctx context.Context, client pbc.PolicySourceServiceClient, req *pbc.EvaluatePoliciesRequest,
) ([]*pbc.PolicyResult, error) {
	ctx, cancel := context.WithTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	resp, err := client.EvaluatePolicies(ctx, req)
	if err != nil {
		return nil, err
	}
	if got, want := len(resp.GetResults()), len(req.GetResources()); got != want {
		return nil, fmt.Errorf("%d results for %d resources", got, want)
	}
	return resp.GetResults(), nil
}

// policyAnswer checks one result alone, so that a malformed answer for one
// resource does not discard the failures reported for the others. An evaluation
// returned with an error holds only the outcomes that could be used.
func policyAnswer(result *pbc.PolicyResult) (*pbc.PolicyEvaluation, error) {
	// A result with nothing set is the source's defined "unknown", not a fault.
	if result != nil && result.GetResult() == nil {
		return nil, nil //nolint:nilnil // no evaluation and no error is that answer
	}
	if reported := result.GetError(); reported != nil {
		return nil, fmt.Errorf("source error: %s", reported.GetMessage())
	}
	evaluation := result.GetEvaluation()
	if err := pluginsdk.ValidatePolicyEvaluation(evaluation); err != nil {
		return usableOutcomes(evaluation), err
	}
	return evaluation, nil
}

// usableOutcomes keeps the outcomes of an invalid evaluation that are valid on
// their own, so that one bad rule does not hide a reported failure. A rule
// answered twice keeps its most severe failure, else its pass, and a rule that also has an
// invalid outcome keeps only a failure. It is nil when nothing is left.
func usableOutcomes(evaluation *pbc.PolicyEvaluation) *pbc.PolicyEvaluation {
	var kept []*pbc.PolicyRuleOutcome
	index := make(map[string]int)
	invalid := make(map[string]bool)
	for _, outcome := range evaluation.GetOutcomes() {
		alone := &pbc.PolicyEvaluation{Outcomes: []*pbc.PolicyRuleOutcome{outcome}}
		if pluginsdk.ValidatePolicyEvaluation(alone) != nil {
			invalid[outcome.GetRuleId()] = true
			continue
		}
		i, seen := index[outcome.GetRuleId()]
		if !seen {
			index[outcome.GetRuleId()] = len(kept)
			kept = append(kept, outcome)
		} else if outcomeRank(outcome) > outcomeRank(kept[i]) {
			kept[i] = outcome
		}
	}
	kept = slices.DeleteFunc(kept, func(outcome *pbc.PolicyRuleOutcome) bool {
		return invalid[outcome.GetRuleId()] && outcome.GetOutcome() != pbc.PolicyOutcome_POLICY_OUTCOME_FAIL
	})
	if len(kept) == 0 {
		return nil
	}
	return &pbc.PolicyEvaluation{Outcomes: kept}
}

// outcomeRank orders a repeated rule's answers: a failure by severity, then a
// pass, then not applicable.
func outcomeRank(outcome *pbc.PolicyRuleOutcome) int {
	switch outcome.GetOutcome() {
	case pbc.PolicyOutcome_POLICY_OUTCOME_FAIL:
		return 1 + int(outcome.GetSeverity())
	case pbc.PolicyOutcome_POLICY_OUTCOME_PASS:
		return 1
	case pbc.PolicyOutcome_POLICY_OUTCOME_NOT_APPLICABLE, pbc.PolicyOutcome_POLICY_OUTCOME_UNSPECIFIED:
		return 0
	}
	return 0
}

func (report *PolicyReport) addPolicySource(
	source string,
	resources []*pbc.ResourceDescriptor,
	answers []*pbc.PolicyEvaluation,
	partial []bool,
	prices []*CostResult,
) {
	rules := make(map[string]*PolicyRule)
	unknown, incomplete := 0, 0
	for i, answer := range answers {
		report.recordResource(i, resources[i], policyOutcomes(source, answer, partial[i]))
		if answer == nil {
			unknown++
			continue
		}
		if partial[i] {
			incomplete++
		}
		for _, outcome := range answer.GetOutcomes() {
			id := outcome.GetRuleId()
			if rules[id] == nil {
				rules[id] = &PolicyRule{Source: source, RuleID: id, FailedResources: []string{}}
			}
			resource := resources[i].GetId()
			price := prices[i]
			rules[id].recordOutcome(outcome, resource, price)
			if partial[i] {
				rules[id].fromPartial++
			}
		}
	}
	if unknown+incomplete > 0 {
		report.Errors = append(
			report.Errors,
			PolicyError{Source: source, Unknown: unknown + incomplete, Error: "policy results unavailable"},
		)
	}
	first := len(report.Rules)
	for _, rule := range rules {
		// A partial answer that omits this rule says nothing about it.
		rule.Unknown = unknown + incomplete - rule.fromPartial
		rule.NotApplicable = len(resources) - rule.Unknown - rule.Pass - rule.Fail
		rule.Basis = BasisOfCounts(rule.billed, rule.list)
		if rule.ApplicableMonthly > 0 {
			percent := rule.FailingMonthly / rule.ApplicableMonthly * PercentageMultiplier
			rule.FailingPercent = &percent
		}
		report.MandatoryFailure = report.MandatoryFailure || rule.MandatoryFailure
		report.Rules = append(report.Rules, *rule)
	}
	added := report.Rules[first:]
	sort.Slice(added, func(i, j int) bool { return added[i].RuleID < added[j].RuleID })
}

// recordResource keeps one source's outcomes for the resource at index i.
func (report *PolicyReport) recordResource(i int, resource *pbc.ResourceDescriptor, outcomes []PolicyOutcome) {
	for len(report.outcomes) <= i {
		report.outcomes = append(report.outcomes, nil)
	}
	report.outcomes[i] = append(report.outcomes[i], outcomes...)
	for _, outcome := range outcomes {
		if outcome.Outcome == policyFail {
			report.failures = append(report.failures,
				policyFailure{resource.GetResourceType(), resource.GetId(), outcome})
		}
	}
}

func (r *PolicyRule) recordOutcome(outcome *pbc.PolicyRuleOutcome, id string, cost *CostResult) {
	priced := cost != nil && cost.Adapter != adapterNone && cost.Error == nil
	switch outcome.GetOutcome() {
	case pbc.PolicyOutcome_POLICY_OUTCOME_PASS:
		r.Pass++
	case pbc.PolicyOutcome_POLICY_OUTCOME_FAIL:
		r.Fail++
		r.FailedResources = append(r.FailedResources, id)
		if outcome.GetSeverity() == pbc.PolicySeverity_POLICY_SEVERITY_MANDATORY {
			r.MandatoryFailure = true
		}
		if priced {
			r.FailingMonthly += cost.Monthly
		}
	case pbc.PolicyOutcome_POLICY_OUTCOME_UNSPECIFIED, pbc.PolicyOutcome_POLICY_OUTCOME_NOT_APPLICABLE:
		return
	}
	if cost != nil && cost.BilledRateFailed {
		r.BilledRateFailed++
	}
	if !priced {
		r.Unpriced++
		return
	}
	r.Currency = cost.Currency
	r.ApplicableMonthly += cost.Monthly
	switch cost.ProjectedBasis {
	case basisBilled:
		r.billed++
	case basisList:
		r.list++
	}
}

// PolicyDisplay holds the table cells shared with the dashboard.
type PolicyDisplay struct {
	Monthly          string `json:"monthly"`
	Percent          string `json:"percent"`
	MandatoryFailure string `json:"mandatoryFailure"`
}

// Display builds the text of the rule table cells. It tells an unavailable price
// from a priced zero.
func (r *PolicyRule) Display() PolicyDisplay {
	d := PolicyDisplay{Monthly: "n/a", Percent: "n/a", MandatoryFailure: "no"}
	if r.MandatoryFailure {
		d.MandatoryFailure = "yes"
	}
	if r.FailingPercent != nil {
		d.Percent = fmt.Sprintf("%.2f%%", *r.FailingPercent)
	}
	if r.Pass+r.Fail > r.Unpriced {
		d.Monthly = fmt.Sprintf("%.2f / %.2f %s", r.FailingMonthly, r.ApplicableMonthly, r.Currency)
		if basis := ShownBasis(r.Basis); basis != "" {
			d.Monthly += " " + basis
		}
	}
	return d
}

func (e *Engine) boundedPolicyPrices(
	ctx context.Context, resources []ResourceDescriptor,
) ([]*CostResult, []ErrorDetail, error) {
	timeout := e.policyPricingTimeout
	if timeout <= 0 {
		timeout = defaultPolicyPricingTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return e.policyPrices(ctx, resources)
}

// policyPrices uses the same billed eligibility as the projected diff. A
// changed resource needs its old price to establish whether the rate holds.
// The second result lists failed billed-rate lookups.
func (e *Engine) policyPrices(
	ctx context.Context, resources []ResourceDescriptor,
) ([]*CostResult, []ErrorDetail, error) {
	after, pricingErrs, err := e.priceAligned(ctx, resources)
	if err != nil || e.ProjectedBasis() != config.ProjectedBasisBilled {
		return after, nil, err
	}
	plan := planDiffPricing(ctx, resources)
	old, oldErrs, err := e.priceAligned(ctx, plan.before)
	if err != nil {
		return nil, nil, err
	}
	before := costsByResource(plan.beforeAt, old, len(resources))
	basisErrs, err := e.applyDiffBasis(
		ctx, resources, plan.ops, before, after, slices.Concat(pricingErrs, oldErrs),
	)
	return after, basisErrs, err
}
