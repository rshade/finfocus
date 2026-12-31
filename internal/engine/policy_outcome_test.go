package engine

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/pluginhost"
)

func ruleOutcome(rule string, outcome pbc.PolicyOutcome, severity pbc.PolicySeverity) *pbc.PolicyRuleOutcome {
	return &pbc.PolicyRuleOutcome{RuleId: rule, Outcome: outcome, Severity: severity, Message: "why " + rule}
}

func TestResourcePolicyStatusIsTheWorstOutcome(t *testing.T) {
	t.Parallel()
	const (
		pass      = pbc.PolicyOutcome_POLICY_OUTCOME_PASS
		fail      = pbc.PolicyOutcome_POLICY_OUTCOME_FAIL
		skip      = pbc.PolicyOutcome_POLICY_OUTCOME_NOT_APPLICABLE
		advisory  = pbc.PolicySeverity_POLICY_SEVERITY_ADVISORY
		mandatory = pbc.PolicySeverity_POLICY_SEVERITY_MANDATORY
	)
	skipped, passed := ruleOutcome("a", skip, 0), ruleOutcome("b", pass, 0)
	warned, blocked := ruleOutcome("c", fail, advisory), ruleOutcome("d", fail, mandatory)
	for _, tc := range []struct {
		name     string
		outcomes []*pbc.PolicyRuleOutcome
		partial  bool
		status   string
		display  string
	}{
		{"no rules", nil, false, "not_applicable", "-"},
		{"not applicable", []*pbc.PolicyRuleOutcome{skipped}, false, "not_applicable", "-"},
		{"pass", []*pbc.PolicyRuleOutcome{passed, skipped}, false, "pass", "pass"},
		{"partial pass is unknown", []*pbc.PolicyRuleOutcome{passed}, true, "unknown", "unknown"},
		{"advisory beats unknown", []*pbc.PolicyRuleOutcome{warned, passed}, true, "advisory_failure", "advisory fail"},
		{"mandatory wins", []*pbc.PolicyRuleOutcome{blocked, warned, passed}, true, "mandatory_failure", "mandatory fail"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := newResourcePolicy(policyOutcomes("src", &pbc.PolicyEvaluation{Outcomes: tc.outcomes}, tc.partial))
			assert.Equal(t, tc.status, got.Status)
			assert.Equal(t, tc.display, got.Display())
			assert.NotNil(t, got.Outcomes)
		})
	}

	unanswered := newResourcePolicy(policyOutcomes("src", nil, false))
	assert.Equal(t, "unknown", unanswered.Status)
	assert.Equal(t, []PolicyOutcome{{Source: "src", Outcome: "unknown"}}, unanswered.Outcomes)

	var deleted *ResourcePolicy
	assert.Equal(t, "-", deleted.Display())
}

func TestPolicyOutcomeKeepsReasonAndFailureSeverity(t *testing.T) {
	t.Parallel()
	got := policyOutcomes("src", &pbc.PolicyEvaluation{Outcomes: []*pbc.PolicyRuleOutcome{
		ruleOutcome("z", pbc.PolicyOutcome_POLICY_OUTCOME_PASS, pbc.PolicySeverity_POLICY_SEVERITY_MANDATORY),
		ruleOutcome("a", pbc.PolicyOutcome_POLICY_OUTCOME_FAIL, pbc.PolicySeverity_POLICY_SEVERITY_ADVISORY),
	}}, false)
	assert.Equal(t, []PolicyOutcome{
		{Source: "src", RuleID: "a", Outcome: "fail", Severity: "advisory", Message: "why a"},
		{Source: "src", RuleID: "z", Outcome: "pass", Message: "why z"},
	}, got)
}

// hungPolicyConn never answers before the caller gives up.
type hungPolicyConn struct{ grpc.ClientConnInterface }

func (hungPolicyConn) Invoke(ctx context.Context, _ string, _, _ any, _ ...grpc.CallOption) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestHungPolicySourceDoesNotHideAnother(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), policyTestLimit)
	defer cancel()
	report := newPolicyReport()
	report.evaluate(ctx, []ResourceDescriptor{diffResource("web", DiffOperationCreate, "s", "")}, []*pluginhost.Client{
		{Name: "hung", Conn: hungPolicyConn{}},
		{Name: "fast", Conn: &policyConn{sizes: []int{1}}},
	}, []*CostResult{{Monthly: 30}})
	require.Len(t, report.Rules, 1)
	assert.Equal(t, "fast", report.Rules[0].Source)
	assert.Equal(t, 1, report.Rules[0].Fail)
	assert.Equal(t, []PolicyError{{Source: "hung", Unknown: 1, Error: "policy results unavailable"}}, report.Errors)
	assert.Equal(t, "advisory_failure", newResourcePolicy(report.outcomes[0]).Status)
}
