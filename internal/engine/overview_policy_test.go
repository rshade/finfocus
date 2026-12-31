package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/pluginhost"
)

func policyOverviewRow(name string, status ResourceStatus, monthly float64) OverviewRow {
	return OverviewRow{
		URN: name, Type: "aws:ec2/instance:Instance", Status: status,
		ProjectedCost: &ProjectedCostData{MonthlyCost: monthly, Currency: "USD", Basis: basisList},
	}
}

func policyOverviewRows() []OverviewRow {
	unpriced := policyOverviewRow("good", StatusUpdating, 0)
	unpriced.ProjectedCost = nil
	child := policyOverviewRow("pod", StatusActive, 5)
	child.ExpansionSource = ExpansionSourceLive
	return []OverviewRow{
		policyOverviewRow("bad", StatusCreating, 30), policyOverviewRow("gone", StatusDeleting, 10),
		unpriced, policyOverviewRow("odd", StatusActive, 10), policyOverviewRow("old", StatusActive, 20), child,
	}
}

func TestCheckOverviewPoliciesUsesTheShownPrices(t *testing.T) {
	t.Parallel()
	var asked []string
	rows := policyOverviewRows()
	policies, err := New(nil, nil).CheckOverviewPolicies(t.Context(), rows, []*pluginhost.Client{ownerPolicy(&asked)})
	require.NoError(t, err)
	assert.Equal(t, []string{"bad", "good", "odd", "old"}, asked, "deleted and live child rows are not planned")

	policies.Apply(rows)
	got := map[string]string{}
	for i := range rows {
		got[rows[i].URN] = ComputeOverviewRowResult(rows[i]).PolicyDisplay
	}
	assert.Equal(t, map[string]string{
		"bad": "mandatory fail", "gone": "", "good": "pass", "odd": "unknown", "old": "advisory fail", "pod": "",
	}, got)
	require.Len(t, policies.Report.Rules, 1)
	rule := policies.Report.Rules[0]
	assert.InDelta(t, 50, rule.FailingMonthly, 0.001)
	assert.Equal(t, 1, rule.Unpriced)
	assert.Empty(t, rule.Basis, "policy check leaves list prices unlabeled")
	assert.Equal(t, "1 mandatory fail, 1 advisory fail, 1 unknown, 1 pass", policies.Headline())

	(*OverviewPolicies)(nil).Apply(rows)
	assert.Nil(t, rows[0].Policy, "applying no result clears the old one")
}

func TestCheckOverviewPoliciesFailedPrices(t *testing.T) {
	t.Parallel()
	failed := policyOverviewRow("bad", StatusActive, 30)
	failed.ProjectedError = &OverviewRowError{Message: "price lookup failed"}
	unbilled := policyOverviewRow("old", StatusActive, 20)
	unbilled.BasisError = "bill lookup failed"

	policies, err := New(nil, nil).CheckOverviewPolicies(
		t.Context(), []OverviewRow{failed, unbilled}, []*pluginhost.Client{ownerPolicy(new([]string))})
	require.NoError(t, err)
	rule := policies.Report.Rules[0]
	assert.Equal(t, 1, rule.Unpriced, "a failed price lookup is unpriced, as in the overview totals")
	assert.InDelta(t, 20, rule.FailingMonthly, 0.001)
	assert.Equal(t, 1, rule.BilledRateFailed)
}

func TestCheckOverviewPoliciesWithoutWork(t *testing.T) {
	t.Parallel()
	policies, err := New(nil, nil).CheckOverviewPolicies(t.Context(), policyOverviewRows(), nil)
	require.NoError(t, err)
	assert.Nil(t, policies, "no source")

	var asked []string
	policies, err = New(nil, nil).CheckOverviewPolicies(t.Context(),
		[]OverviewRow{policyOverviewRow("gone", StatusDeleting, 10)}, []*pluginhost.Client{ownerPolicy(&asked)})
	require.NoError(t, err)
	assert.Nil(t, policies, "nothing planned")
	assert.Empty(t, asked)
}

func TestCheckOverviewPoliciesHungAndCanceled(t *testing.T) {
	t.Parallel()
	eng := New(nil, nil)
	eng.policyReportTimeout = 20 * time.Millisecond
	hung := []*pluginhost.Client{{Name: "hung", Conn: hungPolicyConn{}}}
	policies, err := eng.CheckOverviewPolicies(t.Context(), policyOverviewRows(), hung)
	require.NoError(t, err)
	assert.Equal(t, "unknown", policies.ByURN["bad"].Display(), "a missing result never reads as a pass")
	assert.Equal(t, "4 unknown", policies.Headline())

	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = eng.CheckOverviewPolicies(canceled, policyOverviewRows(), hung)
	require.ErrorIs(t, err, context.Canceled)
}

func TestOverviewRenderersShowPolicyOnlyWithAReport(t *testing.T) {
	t.Parallel()
	var asked []string
	rows := policyOverviewRows()
	policies, err := New(nil, nil).CheckOverviewPolicies(t.Context(), rows, []*pluginhost.Client{ownerPolicy(&asked)})
	require.NoError(t, err)
	stack := StackContext{StackName: "dev"}
	render := func(with bool) (string, map[string]any) {
		var applied *OverviewPolicies
		if with {
			applied = policies
		}
		applied.Apply(rows)
		result := ComputeOverviewResult(rows, 15)
		if with {
			result.Policy = policies.Report
		}
		var table, lines bytes.Buffer
		require.NoError(t, RenderOverviewAsTable(&table, result, stack))
		require.NoError(t, RenderOverviewAsNDJSON(&lines, result))
		output, buildErr := BuildOverviewJSONOutput(t.Context(), result, stack, nil)
		require.NoError(t, buildErr)
		data, marshalErr := json.Marshal(output)
		require.NoError(t, marshalErr)
		assert.Equal(t, with, bytes.Contains(lines.Bytes(), []byte(`"policy"`)))
		var doc map[string]any
		require.NoError(t, json.Unmarshal(data, &doc))
		return table.String(), doc
	}

	table, doc := render(true)
	assert.Regexp(t, `WARN\s+POLICY\n`, table)
	assert.Regexp(t, `mandatory fail\s*\n`, table)
	assert.Contains(t, table, `"missing\ttag\x1b[31m\nowner <b>"`, "plugin text is on one line")
	assert.Equal(t, true, doc["policy"].(map[string]any)["mandatoryFailure"])
	first := doc["resources"].([]any)[0].(map[string]any)
	assert.Equal(t, "mandatory fail", first["display"].(map[string]any)["policy"])
	assert.NotEmpty(t, first["policy"].(map[string]any)["outcomes"])

	table, doc = render(false)
	assert.NotContains(t, table, "POLICY")
	assert.NotContains(t, doc, "policy")
}
