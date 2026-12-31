package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

const (
	policyTestLimit    = 200 * time.Millisecond
	policyTestMessage  = "missing\ttag\x1b[31m\nowner <b>"
	policyTestStackURN = "urn:pulumi:dev::app::pulumi:pulumi:Stack::app-dev"
)

// ownerPolicy fails "bad" and "old", cannot judge "odd", and passes the rest.
func ownerPolicy(asked *[]string) *pluginhost.Client {
	return &pluginhost.Client{Name: "tags", Conn: policyFuncConn{
		invoke: func(req *pbc.EvaluatePoliciesRequest, resp *pbc.EvaluatePoliciesResponse) error {
			for _, resource := range req.GetResources() {
				*asked = append(*asked, resource.GetId())
				rule := &pbc.PolicyRuleOutcome{RuleId: "owner", Outcome: pbc.PolicyOutcome_POLICY_OUTCOME_PASS}
				switch resource.GetId() {
				case "odd":
					resp.Results = append(resp.Results, &pbc.PolicyResult{})
					continue
				case "bad":
					rule.Outcome = pbc.PolicyOutcome_POLICY_OUTCOME_FAIL
					rule.Severity = pbc.PolicySeverity_POLICY_SEVERITY_MANDATORY
					rule.Message = policyTestMessage
				case "old":
					rule.Outcome = pbc.PolicyOutcome_POLICY_OUTCOME_FAIL
					rule.Severity = pbc.PolicySeverity_POLICY_SEVERITY_ADVISORY
				}
				resp.Results = append(resp.Results, policyResult(
					&pbc.PolicyEvaluation{Outcomes: []*pbc.PolicyRuleOutcome{rule}},
				))
			}
			return nil
		},
	}}
}

func policyDiffResources() []ResourceDescriptor {
	unchanged := diffResource("old", DiffOperationSame, "ten", "")
	unchanged.Origin = OriginState
	replaced := func(op string) ResourceDescriptor { return diffResource("swap", op, "ten", "ten") }
	return []ResourceDescriptor{
		{ID: policyTestStackURN, Type: "pulumi:pulumi:Stack", Provider: "pulumi", Operation: DiffOperationSame},
		diffResource("gone", DiffOperationDelete, "ten", "ten"),
		diffResource("bad", DiffOperationCreate, "thirty", ""),
		replaced(opCreateReplacement), replaced(opDeleteReplaced),
		diffResource("good", DiffOperationUpdate, "fifty", "ten"),
		diffResource("odd", DiffOperationCreate, "ten", ""),
		unchanged,
	}
}

func policyDiff(t *testing.T, sources ...*pluginhost.Client) (*DiffResult, *skuPricePlugin) {
	t.Helper()
	plugin := newSKUPricePlugin(map[string]float64{"ten": 10, "thirty": 30, "fifty": 50}, nil)
	diff, err := diffEngine(plugin).WithPolicySources(sources).GetProjectedCostDiff(t.Context(), policyDiffResources())
	require.NoError(t, err)
	diff.IncludeStack = true
	return diff, plugin
}

func TestDiffPolicyMatchesRowsAndPrices(t *testing.T) {
	t.Parallel()
	var asked []string
	diff, withPolicy := policyDiff(t, ownerPolicy(&asked))
	_, without := policyDiff(t)
	assert.Equal(t, without.calls, withPolicy.calls, "policy must not price again")
	assert.Equal(t, []string{policyTestStackURN, "bad", "swap", "good", "odd", "old"}, asked)

	got := map[string]string{}
	for _, entry := range append(append([]DiffEntry{}, diff.Entries...), diff.StackUnchanged...) {
		got[entry.ResourceID] = entry.Policy.Display()
	}
	assert.Equal(t, map[string]string{
		"gone": "-", "bad": "mandatory fail", "swap": "pass", "good": "pass", "odd": "unknown", "old": "advisory fail",
	}, got)
	assert.Nil(t, diff.Entries[0].Policy, "a deleted resource has no policy status")

	require.Len(t, diff.Policy.Rules, 1)
	rule := diff.Policy.Rules[0]
	assert.InDelta(t, 40, rule.FailingMonthly, 0.001)
	assert.InDelta(t, 100, rule.ApplicableMonthly, 0.001)
	assert.Equal(t, 1, rule.Unknown)
	assert.Empty(t, rule.Basis, "policy check leaves list prices unlabeled")
	assert.True(t, diff.Policy.MandatoryFailure)
}

func TestDiffPolicyHungSourceKeepsCosts(t *testing.T) {
	t.Parallel()
	plugin := newSKUPricePlugin(map[string]float64{"thirty": 30}, nil)
	eng := diffEngine(plugin).WithPolicySources([]*pluginhost.Client{{Name: "hung", Conn: hungPolicyConn{}}})
	eng.policyReportTimeout = 20 * time.Millisecond
	diff, err := eng.GetProjectedCostDiff(t.Context(), []ResourceDescriptor{
		diffResource("bad", DiffOperationCreate, "thirty", ""),
	})
	require.NoError(t, err)
	assert.InDelta(t, 30, diff.Summary.TotalAfter, 0.001)
	assert.Equal(t, "unknown", diff.Entries[0].Policy.Display())
	assert.Equal(t, 1, diff.Policy.Errors[0].Unknown)
}

func renderedDiff(t *testing.T, format OutputFormat, diff *DiffResult) string {
	t.Helper()
	var out bytes.Buffer
	require.NoError(t, RenderProjectedDiff(&out, format, diff, false))
	return out.String()
}

func TestDiffPolicyTable(t *testing.T) {
	t.Parallel()
	var asked []string
	diff, _ := policyDiff(t, ownerPolicy(&asked))
	out := renderedDiff(t, OutputTable, diff)
	t.Log("\n" + out)

	assert.Less(t, strings.Index(out, "Resources"), strings.Index(out, "\nPOLICY\n"))
	assert.Less(t, strings.Index(out, "\nPOLICY\n"), strings.Index(out, "OP  "))
	assert.Contains(t, out, "40.00 / 100.00 USD")
	assert.Contains(t, out, "\"tags\": policy results unavailable (1 unknown)\n")
	assert.NotContains(t, out, "FAILED RESOURCES")
	assert.Regexp(t, `(?m)^OP .*POLICY$`, out)
	assert.Regexp(t, `(?m)bad .*mandatory fail$`, out)
	assert.Regexp(t, `(?m)old .*advisory fail$`, out)
	assert.Contains(t, out, "\nPOLICY FAILURES\n"+
		`bad: "tags" "owner" mandatory: "missing\ttag\x1b[31m\nowner <b>"`+"\n"+
		`old: "tags" "owner" advisory`+"\n")
	assert.NotContains(t, out, "\x1b")

	slices.Reverse(diff.Policy.failures)
	assert.Equal(t, out, renderedDiff(t, OutputTable, diff), "mandatory failures come first in any order")
	slices.Reverse(diff.Policy.failures)
	diff.Policy.failures[1].resourceID = policyTestStackURN
	assert.Contains(t, renderedDiff(t, OutputTable, diff), "\n"+policyTestStackURN+`: "tags"`)
	diff.Policy.failures[1].resourceID = "x\x1b[31m\ny"
	assert.Contains(t, renderedDiff(t, OutputTable, diff), "\n"+`"x\x1b[31m\ny": "tags"`)
	diff.Policy.failures[0].outcome.Message = strings.Repeat("é", 500)
	assert.Contains(t, renderedDiff(t, OutputTable, diff), `"`+strings.Repeat("é", 200)+`..."`)
}

func TestDiffPolicyTableWithoutRules(t *testing.T) {
	t.Parallel()
	silent := &pluginhost.Client{Name: "tags", Conn: policyFuncConn{
		invoke: func(req *pbc.EvaluatePoliciesRequest, resp *pbc.EvaluatePoliciesResponse) error {
			for range req.GetResources() {
				resp.Results = append(resp.Results, policyResult(&pbc.PolicyEvaluation{}))
			}
			return nil
		},
	}}
	diff, _ := policyDiff(t, silent)
	out := renderedDiff(t, OutputTable, diff)
	assert.Contains(t, out, "\nPOLICY\nNo policy rule applies to these resources.\n")
	assert.NotContains(t, out, "POLICY FAILURES")
}

func TestDiffPolicyNoChangesKeepsShortText(t *testing.T) {
	t.Parallel()
	var asked []string
	diff, _ := policyDiff(t, ownerPolicy(&asked))
	diff.EmptyPlan, diff.Entries = true, nil
	out := renderedDiff(t, OutputTable, diff)
	assert.True(t, strings.HasPrefix(out, "No changes."), out)
	assert.NotContains(t, out, "COST DIFF")
	assert.Contains(t, out, "\nPOLICY\n")
	assert.Contains(t, out, "\n\nPOLICY FAILURES\n")
	assert.NotContains(t, out, "\n\n\nPOLICY FAILURES\n")
}

func TestDiffPolicyJSON(t *testing.T) {
	t.Parallel()
	var asked []string
	diff, _ := policyDiff(t, ownerPolicy(&asked))
	type row struct {
		ResourceID string          `json:"resourceId"`
		Policy     *ResourcePolicy `json:"policy"`
	}
	var doc struct {
		Finfocus struct {
			Policy    *PolicyReport `json:"policy"`
			Resources []row         `json:"resources"`
			Stack     struct {
				Unchanged []row `json:"unchanged"`
			} `json:"stack"`
		} `json:"finfocus"`
	}
	require.NoError(t, json.Unmarshal([]byte(renderedDiff(t, OutputJSON, diff)), &doc))
	require.NotNil(t, doc.Finfocus.Policy)
	assert.True(t, doc.Finfocus.Policy.MandatoryFailure)
	want := &ResourcePolicy{Status: "mandatory_failure", Outcomes: []PolicyOutcome{{
		Source: "tags", RuleID: "owner", Outcome: "fail", Severity: "mandatory", Message: policyTestMessage,
	}}}
	assert.Nil(t, doc.Finfocus.Resources[0].Policy)
	assert.Equal(t, want, doc.Finfocus.Resources[1].Policy)
	require.Len(t, doc.Finfocus.Stack.Unchanged, 1)
	assert.Equal(t, "advisory_failure", doc.Finfocus.Stack.Unchanged[0].Policy.Status)

	var line row
	lines := strings.Split(strings.TrimSpace(renderedDiff(t, OutputNDJSON, diff)), "\n")
	require.Len(t, lines, len(diff.Entries))
	require.NoError(t, json.Unmarshal([]byte(lines[1]), &line))
	assert.Equal(t, want, line.Policy)
}

func TestDiffWithoutPolicySourceHasNoPolicyOutput(t *testing.T) {
	t.Parallel()
	diff, _ := policyDiff(t)
	assert.Nil(t, diff.Policy)
	for _, format := range []OutputFormat{OutputTable, OutputJSON, OutputNDJSON} {
		assert.NotContains(t, strings.ToLower(renderedDiff(t, format, diff)), "policy", string(format))
	}
}

// A source that is down must not print a warning for every resource. The
// causes stay available at debug level.
func TestDiffPolicyLogsCausesOnlyAtDebug(t *testing.T) {
	t.Parallel()
	for _, level := range []zerolog.Level{zerolog.InfoLevel, zerolog.DebugLevel} {
		t.Run(level.String(), func(t *testing.T) {
			t.Parallel()
			var logs bytes.Buffer
			ctx := zerolog.New(&logs).Level(level).WithContext(t.Context())
			down := &pluginhost.Client{Name: "down", Conn: &policyConn{}}
			_, err := diffEngine(newSKUPricePlugin(map[string]float64{"ten": 10}, nil)).
				WithPolicySources([]*pluginhost.Client{down}).
				GetProjectedCostDiff(ctx, []ResourceDescriptor{diffResource("web", DiffOperationCreate, "ten", "")})
			require.NoError(t, err)
			assert.Equal(
				t,
				level == zerolog.DebugLevel,
				strings.Contains(logs.String(), "policy result unavailable"),
				logs.String(),
			)
		})
	}
}

func TestDiffPolicyUsesBilledPrice(t *testing.T) {
	t.Parallel()
	plugin := &billedPlugin{
		skuPricePlugin: newSKUPricePlugin(map[string]float64{"t3.micro": 10}, nil),
		buckets:        map[string][]proto.ActualCostPoint{"i-kept": twoBilledDays(1.2, "")},
	}
	eng := billedEngine(plugin, config.ProjectedBasisBilled).
		WithPolicySources([]*pluginhost.Client{{Name: "test", Conn: &policyConn{sizes: []int{1}}}})
	diff, err := eng.GetProjectedCostDiff(t.Context(), []ResourceDescriptor{
		billedResource("kept", DiffOperationSame, "t3.micro", "", "i-kept", ""),
	})
	require.NoError(t, err)
	assert.InDelta(t, 36.5, diff.Policy.Rules[0].FailingMonthly, 0.001)
	assert.Equal(t, "billed", diff.Policy.Rules[0].Basis)
}

// A pass next to an unusable outcome must not make the resource read as a pass.
func TestDiffPolicyPartialAnswerIsUnknown(t *testing.T) {
	t.Parallel()
	source := &pluginhost.Client{Name: "tags", Conn: policyFuncConn{
		invoke: func(req *pbc.EvaluatePoliciesRequest, resp *pbc.EvaluatePoliciesResponse) error {
			for range req.GetResources() {
				resp.Results = append(resp.Results, policyResult(&pbc.PolicyEvaluation{
					Outcomes: []*pbc.PolicyRuleOutcome{
						{RuleId: "owner", Outcome: pbc.PolicyOutcome_POLICY_OUTCOME_PASS},
						{RuleId: "broken"},
					},
				}))
			}
			return nil
		},
	}}
	diff, _ := policyDiff(t, source)
	policy := diff.Entries[1].Policy
	assert.Equal(t, "unknown", policy.Display())
	assert.Equal(t, []PolicyOutcome{
		{Source: "tags", RuleID: "owner", Outcome: "pass"},
		{Source: "tags", Outcome: "unknown"},
	}, policy.Outcomes)
}

func TestWriteUnchangedNotes(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	require.NoError(t, WriteUnchangedNotes(&out, &DiffResult{}))
	assert.Empty(t, out.String())
	require.NoError(t, WriteUnchangedNotes(&out, &DiffResult{
		PluginStartupErrors: []PluginStartupError{{Name: "tags", Message: "bad rules file"}},
	}))
	assert.Equal(t, "\nPLUGIN STARTUP ERRORS\n  - tags: bad rules file\n", out.String())

	out.Reset()
	require.NoError(t, WriteUnchangedNotes(&out, &DiffResult{Policy: &PolicyReport{failures: []policyFailure{{
		resourceID: "web", outcome: PolicyOutcome{Source: "tags", RuleID: "owner", Severity: policyMandatory},
	}}}}))
	assert.Contains(t, out.String(), "resources.\n\nPOLICY FAILURES\n", "one blank line, which ends the policy block")
}

// Only the policy limit turns a slow source into unknown results. A canceled
// command stops, as it does in policy check.
func TestDiffPolicyCanceledCommandStops(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	source := &pluginhost.Client{Name: "tags", Conn: policyFuncConn{
		invoke: func(*pbc.EvaluatePoliciesRequest, *pbc.EvaluatePoliciesResponse) error {
			cancel()
			return ctx.Err()
		},
	}}
	_, err := diffEngine(newSKUPricePlugin(map[string]float64{"ten": 10}, nil)).
		WithPolicySources([]*pluginhost.Client{source}).
		GetProjectedCostDiff(ctx, []ResourceDescriptor{diffResource("web", DiffOperationCreate, "ten", "")})
	require.ErrorIs(t, err, context.Canceled)
}
