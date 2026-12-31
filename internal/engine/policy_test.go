package engine

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

func policyEvaluation(result pbc.PolicyOutcome) *pbc.PolicyEvaluation {
	return &pbc.PolicyEvaluation{Outcomes: []*pbc.PolicyRuleOutcome{{
		RuleId: "tags", Outcome: result, Severity: pbc.PolicySeverity_POLICY_SEVERITY_ADVISORY,
	}}}
}

func TestPolicyWeights(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		prices   []*CostResult
		unpriced int
		percent  *float64
	}{
		{"priced", []*CostResult{{Monthly: 30}, {Monthly: 70}}, 0, new(30.0)},
		{"free", []*CostResult{{}, {}}, 0, nil},
		{"missing", []*CostResult{nil, {Adapter: adapterNone}}, 2, nil},
		{"partial", []*CostResult{nil, {Monthly: 70}}, 1, new(0.0)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var report PolicyReport
			resources := []*pbc.ResourceDescriptor{{Id: "failed"}, {Id: "passed"}, {}, {}, {}}
			answers := []*pbc.PolicyEvaluation{
				policyEvaluation(pbc.PolicyOutcome_POLICY_OUTCOME_FAIL),
				policyEvaluation(pbc.PolicyOutcome_POLICY_OUTCOME_PASS),
				policyEvaluation(pbc.PolicyOutcome_POLICY_OUTCOME_NOT_APPLICABLE), nil, {}}
			prices := tc.prices
			prices = append(prices, &CostResult{Monthly: 50}, nil, nil)
			report.addPolicySource("source", resources, answers, make([]bool, len(resources)), prices)
			require.Len(t, report.Rules, 1)
			rule := report.Rules[0]
			assert.Equal(t, tc.percent, rule.FailingPercent)
			assert.Equal(t, tc.unpriced, rule.Unpriced)
			assert.Equal(t, []string{"failed"}, rule.FailedResources)
			assert.Equal(t, 1, rule.Pass)
			assert.Equal(t, 1, rule.Fail)
			assert.Equal(t, 2, rule.NotApplicable)
			assert.Equal(t, 1, rule.Unknown)
			assert.False(t, report.MandatoryFailure)
			require.Len(t, report.Errors, 1)
			assert.Equal(t, 1, report.Errors[0].Unknown)
		})
	}
}

type policyConn struct {
	grpc.ClientConnInterface

	sizes []int
}

func (c *policyConn) Invoke(_ context.Context, _ string, in, out any, _ ...grpc.CallOption) error {
	req := in.(*pbc.EvaluatePoliciesRequest)
	c.sizes = append(c.sizes, len(req.GetResources()))
	if len(c.sizes) == 1 {
		return errors.New("unavailable")
	}
	resp := out.(*pbc.EvaluatePoliciesResponse)
	for range req.GetResources() {
		resp.Results = append(resp.Results, &pbc.PolicyResult{Result: &pbc.PolicyResult_Evaluation{
			Evaluation: policyEvaluation(pbc.PolicyOutcome_POLICY_OUTCOME_FAIL),
		}})
	}
	return nil
}

func TestPolicyBatchAlignment(t *testing.T) {
	t.Parallel()
	conn := &policyConn{}
	resources := make([]*pbc.ResourceDescriptor, 101)
	for i := range resources {
		resources[i] = &pbc.ResourceDescriptor{Id: strconv.Itoa(i), Provider: "aws", ResourceType: "instance"}
	}
	answers, partial := policyAnswers(t.Context(), &pluginhost.Client{Conn: conn}, resources)
	assert.Equal(t, []int{100, 1}, conn.sizes)
	var report PolicyReport
	report.addPolicySource("test", resources, answers, partial, make([]*CostResult, len(resources)))
	require.Len(t, report.Rules, 1)
	assert.Equal(t, 100, report.Rules[0].Unknown)
	assert.Equal(t, []string{"100"}, report.Rules[0].FailedResources)
}

func TestPolicyInvalidDescriptorDoesNotHideNeighbors(t *testing.T) {
	t.Parallel()
	valid := &pbc.ResourceDescriptor{Provider: "aws", ResourceType: "instance"}
	invalid := &pbc.ResourceDescriptor{
		Provider:     "aws",
		ResourceType: "instance",
		Tags:         map[string]string{"big": strings.Repeat("a", 2049)},
	}
	conn := &policyConn{sizes: []int{1}}
	answers, _ := policyAnswers(
		t.Context(),
		&pluginhost.Client{Conn: conn},
		[]*pbc.ResourceDescriptor{valid, invalid, valid},
	)
	require.Len(t, answers, 3)
	require.NotNil(t, answers[0])
	require.Nil(t, answers[1])
	require.NotNil(t, answers[2])
}

func TestPolicyBilledBasis(t *testing.T) {
	t.Parallel()
	plugin := &billedPlugin{
		skuPricePlugin: newSKUPricePlugin(map[string]float64{"t3.micro": 10}, nil),
		buckets:        map[string][]proto.ActualCostPoint{"i-kept": twoBilledDays(1.2, "")},
	}
	eng := billedEngine(plugin, config.ProjectedBasisBilled)
	resources := []ResourceDescriptor{billedResource("kept", DiffOperationSame, "t3.micro", "", "i-kept", "")}
	sources := []*pluginhost.Client{{Name: "test", Conn: &policyConn{sizes: []int{1}}}}
	report, err := eng.CheckPolicies(t.Context(), resources, sources)
	require.NoError(t, err)
	require.Len(t, report.Rules, 1)
	assert.InDelta(t, 36.5, report.Rules[0].FailingMonthly, 0.001)
}

func TestPolicyBilledRateFailure(t *testing.T) {
	t.Parallel()
	plugin := &billedPlugin{
		skuPricePlugin: newSKUPricePlugin(map[string]float64{"t3.micro": 10}, nil),
		buckets:        map[string][]proto.ActualCostPoint{"i-billed": twoBilledDays(1.2, "")},
		failActual:     map[string]bool{"i-failed": true},
	}
	eng := billedEngine(plugin, config.ProjectedBasisBilled)
	resources := []ResourceDescriptor{
		billedResource("billed", DiffOperationSame, "t3.micro", "", "i-billed", ""),
		billedResource("failed", DiffOperationSame, "t3.micro", "", "i-failed", ""),
	}
	sources := []*pluginhost.Client{{Name: "test", Conn: &policyConn{sizes: []int{1}}}}
	report, err := eng.CheckPolicies(t.Context(), resources, sources)
	require.NoError(t, err)

	require.Len(t, report.BasisErrors, 1)
	assert.Equal(t, "failed", report.BasisErrors[0].ResourceID)
	assert.Contains(t, report.BasisErrors[0].Message, "kept list price")
	assert.Empty(t, report.Errors)
	require.Len(t, report.Rules, 1)
	rule := report.Rules[0]
	assert.Zero(t, rule.Unknown)
	assert.Zero(t, rule.Unpriced)
	assert.Equal(t, "mixed", rule.Basis)
	assert.Equal(t, 1, rule.BilledRateFailed)
	assert.InDelta(t, 46.5, rule.FailingMonthly, 0.001)
	assert.Equal(t, "46.50 / 46.50 USD mixed", rule.Display().Monthly)
	assert.Equal(t, "yes", (&PolicyRule{MandatoryFailure: true}).Display().MandatoryFailure)
	assert.Equal(t, "no", (&PolicyRule{}).Display().MandatoryFailure)
}

type hungPricePlugin struct{ *skuPricePlugin }

func (hungPricePlugin) GetProjectedCost(
	ctx context.Context, _ *proto.GetProjectedCostRequest, _ ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestPolicyPricingDeadline(t *testing.T) {
	t.Parallel()
	plugin := hungPricePlugin{newSKUPricePlugin(nil, nil)}
	eng := New([]*pluginhost.Client{{Name: "hung", API: plugin}}, nil)
	eng.policyPricingTimeout = 20 * time.Millisecond
	// The guard keeps an unbounded run from hanging the suite.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn := &policyConn{}
	report, err := eng.CheckPolicies(
		ctx,
		[]ResourceDescriptor{billedResource("hung", DiffOperationSame, "t3.micro", "", "", "")},
		[]*pluginhost.Client{{Name: "test", Conn: conn}},
	)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.NoError(t, ctx.Err(), "pricing must stop on its own deadline")
	assert.Empty(t, report.Rules)
	assert.Empty(t, conn.sizes, "no source is asked without prices")
}

type policyFuncConn struct {
	grpc.ClientConnInterface

	invoke func(*pbc.EvaluatePoliciesRequest, *pbc.EvaluatePoliciesResponse) error
}

func (c policyFuncConn) Invoke(_ context.Context, _ string, in, out any, _ ...grpc.CallOption) error {
	return c.invoke(in.(*pbc.EvaluatePoliciesRequest), out.(*pbc.EvaluatePoliciesResponse))
}

func policyResult(evaluation *pbc.PolicyEvaluation) *pbc.PolicyResult {
	return &pbc.PolicyResult{Result: &pbc.PolicyResult_Evaluation{Evaluation: evaluation}}
}

func TestPolicySourceSeesProviderRegion(t *testing.T) {
	t.Parallel()
	var sent *pbc.ResourceDescriptor
	conn := policyFuncConn{invoke: func(req *pbc.EvaluatePoliciesRequest, _ *pbc.EvaluatePoliciesResponse) error {
		sent = req.GetResources()[0]
		return errors.New("only the request matters here")
	}}
	_, err := New(nil, nil).CheckPolicies(t.Context(), []ResourceDescriptor{{
		ID: "b", Provider: "aws", Type: "aws:s3/bucket:Bucket",
		Properties: map[string]any{
			proto.ProviderRegionProperty: "eu-west-1",
			"__provider":                 "serialized-provider-code",
			"masterPassword":             "must-be-redacted",
		},
	}}, []*pluginhost.Client{{Name: "test", Conn: conn}})
	require.NoError(t, err)
	require.NotNil(t, sent)
	assert.Equal(t, "eu-west-1", sent.GetRegion())
	assert.NotContains(t, sent.GetTags(), "__provider")
	assert.NotContains(t, sent.GetTags(), "masterPassword")
}

func TestPolicyBadAnswerKeepsOthers(t *testing.T) {
	t.Parallel()
	conn := policyFuncConn{invoke: func(_ *pbc.EvaluatePoliciesRequest, resp *pbc.EvaluatePoliciesResponse) error {
		mandatory := policyEvaluation(pbc.PolicyOutcome_POLICY_OUTCOME_FAIL)
		mandatory.Outcomes[0].Severity = pbc.PolicySeverity_POLICY_SEVERITY_MANDATORY
		invalid := policyEvaluation(pbc.PolicyOutcome_POLICY_OUTCOME_FAIL)
		invalid.Outcomes[0].Severity = pbc.PolicySeverity_POLICY_SEVERITY_UNSPECIFIED
		resp.Results = []*pbc.PolicyResult{policyResult(mandatory), policyResult(invalid)}
		return nil
	}}
	resource := &pbc.ResourceDescriptor{Provider: "aws", ResourceType: "instance"}
	answers, _ := policyAnswers(
		t.Context(),
		&pluginhost.Client{Name: "test", Conn: conn},
		[]*pbc.ResourceDescriptor{resource, resource},
	)
	require.NotNil(t, answers[0])
	assert.Nil(t, answers[1])
}

func TestPolicyUnknownCausesAreLogged(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	ctx := zerolog.New(&logs).WithContext(t.Context())
	conn := policyFuncConn{invoke: func(*pbc.EvaluatePoliciesRequest, *pbc.EvaluatePoliciesResponse) error {
		return errors.New("token expired")
	}}
	policyAnswers(ctx, &pluginhost.Client{Name: "guard", Conn: conn}, []*pbc.ResourceDescriptor{
		{Id: "sent", Provider: "aws", ResourceType: "instance"},
		{Id: "rejected", Provider: "aws", ResourceType: "instance",
			Tags: map[string]string{"big": strings.Repeat("a", 2049)}},
	})
	for _, want := range []string{"guard", "token expired", "rejected"} {
		assert.Contains(t, logs.String(), want)
	}
}

func TestPolicyUnsetResultIsNotLogged(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	ctx := zerolog.New(&logs).WithContext(t.Context())
	conn := policyFuncConn{invoke: func(_ *pbc.EvaluatePoliciesRequest, resp *pbc.EvaluatePoliciesResponse) error {
		resp.Results = []*pbc.PolicyResult{{}}
		return nil
	}}
	answers, _ := policyAnswers(ctx, &pluginhost.Client{Name: "guard", Conn: conn},
		[]*pbc.ResourceDescriptor{{Provider: "aws", ResourceType: "instance"}})
	require.Len(t, answers, 1)
	assert.Nil(t, answers[0])
	assert.Empty(t, logs.String())
}

func TestPolicyInvalidOutcomeKeepsTheRest(t *testing.T) {
	t.Parallel()
	outcome := func(rule string, result pbc.PolicyOutcome, severity pbc.PolicySeverity) *pbc.PolicyRuleOutcome {
		return &pbc.PolicyRuleOutcome{RuleId: rule, Outcome: result, Severity: severity}
	}
	const (
		pass      = pbc.PolicyOutcome_POLICY_OUTCOME_PASS
		fail      = pbc.PolicyOutcome_POLICY_OUTCOME_FAIL
		unset     = pbc.PolicySeverity_POLICY_SEVERITY_UNSPECIFIED
		advisory  = pbc.PolicySeverity_POLICY_SEVERITY_ADVISORY
		mandatory = pbc.PolicySeverity_POLICY_SEVERITY_MANDATORY
	)
	for _, tc := range []struct {
		name     string
		outcomes []*pbc.PolicyRuleOutcome
	}{
		{"invalid sibling", []*pbc.PolicyRuleOutcome{outcome("owner", fail, mandatory), outcome("tags", fail, unset)}},
		{"pass then fail", []*pbc.PolicyRuleOutcome{outcome("owner", pass, unset), outcome("owner", fail, mandatory)}},
		{"fail then pass", []*pbc.PolicyRuleOutcome{outcome("owner", fail, mandatory), outcome("owner", pass, unset)}},
		{"severity", []*pbc.PolicyRuleOutcome{outcome("owner", fail, advisory), outcome("owner", fail, mandatory)}},
		{"pass beside invalid fail", []*pbc.PolicyRuleOutcome{
			outcome("tags", pass, unset), outcome("tags", fail, unset), outcome("owner", fail, mandatory),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			conn := policyFuncConn{
				invoke: func(req *pbc.EvaluatePoliciesRequest, resp *pbc.EvaluatePoliciesResponse) error {
					for i := range req.GetResources() {
						outcomes := tc.outcomes
						if i > 0 {
							outcomes = []*pbc.PolicyRuleOutcome{outcome("other", pass, unset)}
						}
						resp.Results = append(resp.Results, policyResult(&pbc.PolicyEvaluation{Outcomes: outcomes}))
					}
					return nil
				},
			}
			report, err := New(nil, nil).CheckPolicies(t.Context(), []ResourceDescriptor{
				{ID: "a", Provider: "aws", Type: "aws:s3/bucket:Bucket"},
				{ID: "b", Provider: "aws", Type: "aws:s3/bucket:Bucket"},
			}, []*pluginhost.Client{{Name: "guard", Conn: conn}})
			require.NoError(t, err)
			assert.True(t, report.MandatoryFailure)
			require.Len(t, report.Errors, 1)
			assert.Equal(t, 1, report.Errors[0].Unknown)
			require.Len(t, report.Rules, 2)
			owner := report.Rules[1]
			assert.Equal(t, "owner", owner.RuleID)
			assert.Equal(t, 1, owner.Fail)
			assert.Zero(t, owner.Pass)
			assert.Equal(t, []string{"a"}, owner.FailedResources)
			// Resource b answered in full, so owner does not apply to it. The
			// partial answer for a must not count as "not applicable" for other.
			assert.Equal(t, 1, owner.NotApplicable)
			assert.Equal(t, 1, report.Rules[0].Unknown)
			assert.Zero(t, report.Rules[0].NotApplicable)
		})
	}
}

func TestPolicyRepeatedRuleIgnoresOrder(t *testing.T) {
	t.Parallel()
	pass := &pbc.PolicyRuleOutcome{RuleId: "tags", Outcome: pbc.PolicyOutcome_POLICY_OUTCOME_PASS}
	skipped := &pbc.PolicyRuleOutcome{RuleId: "tags", Outcome: pbc.PolicyOutcome_POLICY_OUTCOME_NOT_APPLICABLE}
	for _, outcomes := range [][]*pbc.PolicyRuleOutcome{{pass, skipped}, {skipped, pass}} {
		kept := usableOutcomes(&pbc.PolicyEvaluation{Outcomes: outcomes})
		require.Len(t, kept.GetOutcomes(), 1)
		assert.Equal(t, pbc.PolicyOutcome_POLICY_OUTCOME_PASS, kept.GetOutcomes()[0].GetOutcome())
	}
}
