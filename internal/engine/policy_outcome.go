package engine

import (
	"slices"
	"strconv"
	"strings"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

const (
	policyPass          = "pass"
	policyFail          = "fail"
	policyUnknown       = "unknown"
	policyNotApplicable = "not_applicable"

	policyAdvisory  = "advisory"
	policyMandatory = "mandatory"

	policyAdvisoryFailure  = "advisory_failure"
	policyMandatoryFailure = "mandatory_failure"
)

// PolicyOutcome is one rule's answer for one resource. RuleID is empty when the
// source gave no usable answer, and Severity is set only on a failure.
type PolicyOutcome struct {
	Source   string `json:"source"`
	RuleID   string `json:"ruleId,omitempty"`
	Outcome  string `json:"outcome"`
	Severity string `json:"severity,omitempty"`
	Message  string `json:"message,omitempty"`
}

// ResourcePolicy is every source's answer for one resource. Status is the worst
// of them: a mandatory failure, an advisory failure, unknown, a pass, or not
// applicable.
type ResourcePolicy struct {
	Status   string          `json:"status"`
	Outcomes []PolicyOutcome `json:"outcomes"`
}

// policyFailure is a failed outcome with the resource it belongs to.
type policyFailure struct {
	resourceType, resourceID string
	outcome                  PolicyOutcome
}

func newResourcePolicy(outcomes []PolicyOutcome) *ResourcePolicy {
	policy := &ResourcePolicy{Status: policyNotApplicable, Outcomes: outcomes}
	if policy.Outcomes == nil {
		policy.Outcomes = []PolicyOutcome{}
	}
	worst := 0
	for _, outcome := range outcomes {
		if status, rank := outcome.status(); rank > worst {
			policy.Status, worst = status, rank
		}
	}
	return policy
}

// status returns the resource status this outcome stands for and how bad it is.
func (o PolicyOutcome) status() (string, int) {
	const unapplied, passed, unanswered, warned, blocked = 0, 1, 2, 3, 4
	switch {
	case o.Outcome == policyFail && o.Severity == policyMandatory:
		return policyMandatoryFailure, blocked
	case o.Outcome == policyFail:
		return policyAdvisoryFailure, warned
	case o.Outcome == policyUnknown:
		return policyUnknown, unanswered
	case o.Outcome == policyPass:
		return policyPass, passed
	default:
		return policyNotApplicable, unapplied
	}
}

// Display is the outcome text a resource's detail shows. Unlike the status of a
// whole resource, a rule that does not apply is named.
func (o PolicyOutcome) Display() string {
	status, _ := o.status()
	if status == policyNotApplicable {
		return "not applicable"
	}
	return (&ResourcePolicy{Status: status}).Display()
}

// Reason is the plugin's message, or why an unknown outcome has none.
func (o PolicyOutcome) Reason() string {
	if o.Message == "" && o.Outcome == policyUnknown {
		return "the source gave no usable answer"
	}
	return o.Message
}

// Line is the outcome as one line of terminal text. Names and messages come from
// plugins, so they are quoted.
func (o PolicyOutcome) Line() string {
	line := strconv.Quote(o.Source)
	if o.RuleID != "" {
		line += " " + strconv.Quote(o.RuleID)
	}
	line += " " + o.Display()
	switch {
	case o.Message != "":
		line += ": " + strconv.Quote(shortPolicyMessage(o.Message))
	case o.Reason() != "":
		line += ": " + o.Reason()
	}
	return line
}

// Display is the status text every report shows. A nil policy belongs to a
// resource that was not checked, such as one being deleted.
func (p *ResourcePolicy) Display() string {
	if p == nil {
		return "-"
	}
	switch p.Status {
	case policyMandatoryFailure:
		return "mandatory fail"
	case policyAdvisoryFailure:
		return "advisory fail"
	case policyNotApplicable:
		return "-"
	default:
		return p.Status
	}
}

// policyOutcomes lists one source's outcomes for a resource, by rule. An answer
// that is missing, or that lost some outcomes, adds an unknown one so that the
// resource never reads as a pass.
func policyOutcomes(source string, answer *pbc.PolicyEvaluation, partial bool) []PolicyOutcome {
	outcomes := make([]PolicyOutcome, 0, len(answer.GetOutcomes())+1)
	for _, answered := range answer.GetOutcomes() {
		outcome := PolicyOutcome{
			Source: source, RuleID: answered.GetRuleId(), Outcome: policyNotApplicable, Message: answered.GetMessage(),
		}
		switch answered.GetOutcome() {
		case pbc.PolicyOutcome_POLICY_OUTCOME_PASS:
			outcome.Outcome = policyPass
		case pbc.PolicyOutcome_POLICY_OUTCOME_FAIL:
			outcome.Outcome, outcome.Severity = policyFail, policyAdvisory
			if answered.GetSeverity() == pbc.PolicySeverity_POLICY_SEVERITY_MANDATORY {
				outcome.Severity = policyMandatory
			}
		case pbc.PolicyOutcome_POLICY_OUTCOME_NOT_APPLICABLE, pbc.PolicyOutcome_POLICY_OUTCOME_UNSPECIFIED:
		}
		outcomes = append(outcomes, outcome)
	}
	slices.SortStableFunc(outcomes, func(a, b PolicyOutcome) int { return strings.Compare(a.RuleID, b.RuleID) })
	if answer == nil || partial {
		outcomes = append(outcomes, PolicyOutcome{Source: source, Outcome: policyUnknown})
	}
	return outcomes
}
