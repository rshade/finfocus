package tui

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
)

func policyGoldenRows() []engine.OverviewRow {
	return []engine.OverviewRow{
		blastGoldenRow("aws:rds/instance:Instance", "orders-db", 182.50),
		blastGoldenRow("aws:ecs/service:Service", "orders-api", 61.20),
	}
}

func policyMessage(rows []engine.OverviewRow, afterPreview bool) OverviewPoliciesReadyMsg {
	failed := engine.PolicyOutcome{
		Source: "tags", RuleID: "owner", Outcome: "fail", Severity: "mandatory", Message: "missing\ttag\x1b[31m owner",
	}
	return OverviewPoliciesReadyMsg{AfterPreview: afterPreview, Policies: &engine.OverviewPolicies{
		Report: &engine.PolicyReport{
			MandatoryFailure: true, Errors: []engine.PolicyError{{Source: "tags", Error: "no answer", Unknown: 1}},
		},
		ByURN: map[string]*engine.ResourcePolicy{
			rows[0].URN: {Status: "mandatory_failure", Outcomes: []engine.PolicyOutcome{
				failed, {Source: "tags", RuleID: "region", Outcome: "not_applicable"},
			}},
			rows[1].URN: {Status: "unknown", Outcomes: []engine.PolicyOutcome{{Source: "tags", Outcome: "unknown"}}},
		},
	}}
}

func updated(t *testing.T, model OverviewModel, msg any) OverviewModel {
	t.Helper()
	next, _ := model.Update(msg)
	result, ok := next.(OverviewModel)
	require.True(t, ok)
	return result
}

func TestGolden_PolicyResults(t *testing.T) {
	t.Parallel()
	rows := policyGoldenRows()
	engine.PopulateComputedDeltas(rows, goldenDayOfMonth)
	model := newListModel(t, rows)
	model.height = 40
	assert.NotContains(t, model.renderListView(), "Policy")

	model.width = 140
	model = updated(t, model, policyMessage(rows, false))
	testGolden(t, "overview_policy_list", model.renderListView())
	model.width = goldenWidth
	model.rebuildTable()
	testGolden(t, "overview_policy_list_narrow", model.renderListView())

	detail := newGoldenModel(t, rows)
	detail = updated(t, detail, policyMessage(rows, false))
	detail.selected = 0
	testGolden(t, "overview_policy_detail", detail.renderDetailViewForDay(goldenDayOfMonth))
}

func TestPolicyResultsFollowThePreview(t *testing.T) {
	t.Parallel()
	rows := policyGoldenRows()
	model := newListModel(t, rows)
	model = updated(t, model, policyMessage(rows, false))
	require.NotNil(t, model.policy)

	model = updated(t, model, OverviewChangesReadyMsg{})
	assert.Nil(t, model.policy, "results for the old plan are cleared")
	model = updated(t, model, policyMessage(rows, false))
	assert.Nil(t, model.policy, "a late result for the old plan is dropped")
	model = updated(t, model, policyMessage(rows, true))
	assert.NotNil(t, model.policy)
	assert.Equal(t, "mandatory fail", model.allRows[0].PolicyDisplay)
}

func TestPolicyResultsKeepTheSelectedResource(t *testing.T) {
	t.Parallel()
	rows := policyGoldenRows()
	model := newListModel(t, rows)
	model.table.SetCursor(1)
	want := model.rows[model.displayIndex(1)].URN

	model = updated(t, model, policyMessage(rows, false))
	require.Equal(t, 1, model.table.Cursor())
	assert.Equal(t, want, model.rows[model.displayIndex(model.table.Cursor())].URN)
}
