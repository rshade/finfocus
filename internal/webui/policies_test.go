package webui

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
)

func failingPolicies(rows []engine.OverviewRow) *engine.OverviewPolicies {
	policy := &engine.ResourcePolicy{Status: "mandatory_failure", Outcomes: []engine.PolicyOutcome{
		{Source: "tags", RuleID: "owner", Outcome: "fail", Severity: "mandatory", Message: "missing <b>owner</b>"},
	}}
	return &engine.OverviewPolicies{
		Report: &engine.PolicyReport{
			MandatoryFailure: true,
			Rules:            []engine.PolicyRule{{Source: "tags", RuleID: "owner"}},
			Errors:           []engine.PolicyError{{Source: "tags", Error: "no answer", Unknown: 2}},
		},
		ByURN: map[string]*engine.ResourcePolicy{rows[0].URN: policy},
	}
}

func policyState(session *Session) PolicyPayload {
	session.mu.Lock()
	defer session.mu.Unlock()
	return session.policies
}

func TestSessionChecksPoliciesAfterCosts(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	asked := make(chan bool, 1)
	var session *Session
	session = NewSession(t.Context(), SessionOptions{Policies: func(
		ctx context.Context, rows []engine.OverviewRow, checking func(),
	) (*engine.OverviewPolicies, error) {
		asked <- session.IsReady()
		checking()
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return failingPolicies(rows), nil
	}})
	defer session.Close()
	rows := overviewFixtureRows()
	session.SetData(nil, rows, engine.DateRange{}, "dev")
	session.RefreshPolicies()
	assert.Empty(t, policyState(session).State, "nothing is checked before the costs are ready")

	session.Ready(rows)
	assert.True(t, <-asked, "the costs are shown first")
	require.Eventually(t, func() bool { return policyState(session).State == policyStateChecking },
		5*time.Second, time.Millisecond)
	close(release)
	require.Eventually(t, func() bool { return policyState(session).State == policyStateReady },
		5*time.Second, time.Millisecond)

	first, _, unsubscribe := session.subscribe()
	defer unsubscribe()
	var snapshot struct {
		Policy PolicyPayload `json:"policy"`
		Rows   []struct {
			PolicyDisplay string `json:"policyDisplay"`
		} `json:"rows"`
	}
	require.NoError(t, json.Unmarshal(first.data, &snapshot))
	assert.True(t, snapshot.Policy.MandatoryFailure)
	require.Len(t, snapshot.Policy.Rules, 1)
	assert.NotEmpty(t, snapshot.Policy.Rules[0].Display.Monthly)
	assert.Len(t, snapshot.Policy.Missing, 1)
	assert.Equal(t, "mandatory fail", snapshot.Rows[0].PolicyDisplay)
}

func TestSessionPreviewReplacesPolicyResults(t *testing.T) {
	t.Parallel()
	rows := overviewFixtureRows()
	previewed := overviewFixtureRows()
	previewed[0].Status = engine.StatusUpdating
	firstStopped := make(chan struct{})
	session := NewSession(t.Context(), SessionOptions{
		Preview: func(context.Context) ([]engine.OverviewRow, error) { return previewed, nil },
		Policies: func(ctx context.Context, got []engine.OverviewRow, checking func()) (*engine.OverviewPolicies, error) {
			checking()
			if got[0].Status != engine.StatusUpdating {
				<-ctx.Done()
				defer close(firstStopped)
				stale := failingPolicies(got)
				stale.Report.Rules[0].RuleID = "stale"
				return stale, nil
			}
			<-firstStopped
			return failingPolicies(got), nil
		},
	})
	defer session.Close()
	session.SetStateOnly(false)
	session.SetData(nil, rows, engine.DateRange{}, "dev")
	session.Ready(rows)
	require.NoError(t, session.startPreview())
	require.Eventually(t, func() bool { return policyState(session).State == policyStateReady },
		5*time.Second, time.Millisecond)
	assert.Equal(t, "owner", policyState(session).Rules[0].RuleID, "the superseded check must not win")
}

func TestSessionWithoutPolicySourceStaysSilent(t *testing.T) {
	t.Parallel()
	done := make(chan struct{})
	session := NewSession(t.Context(), SessionOptions{Policies: func(
		context.Context, []engine.OverviewRow, func(),
	) (*engine.OverviewPolicies, error) {
		defer close(done)
		return nil, nil //nolint:nilnil // no policy source is not a failure
	}})
	_, events, unsubscribe := session.subscribe()
	defer unsubscribe()
	session.Ready(overviewFixtureRows())
	<-done
	session.Close()
	for event := range events {
		assert.NotEqual(t, "policy", event.name)
	}
}

func TestSessionRefreshClearsOldPolicyResults(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	calls := make(chan struct{}, 2)
	session := NewSession(t.Context(), SessionOptions{Policies: func(
		ctx context.Context, rows []engine.OverviewRow, _ func(),
	) (*engine.OverviewPolicies, error) {
		calls <- struct{}{}
		if len(calls) == 2 {
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
		return failingPolicies(rows), nil
	}})
	defer session.Close()
	rows := overviewFixtureRows()
	session.SetData(nil, rows, engine.DateRange{}, "dev")
	session.Ready(rows)
	require.Eventually(t, func() bool { return policyState(session).State == policyStateReady },
		5*time.Second, time.Millisecond)
	require.NotNil(t, session.Rows()[0].Policy)

	session.RefreshPolicies()
	assert.Empty(t, policyState(session).State)
	assert.Nil(t, session.Rows()[0].Policy, "an old result must not stand while the new check runs")
	close(release)
	require.Eventually(t, func() bool { return session.Rows()[0].Policy != nil }, 5*time.Second, time.Millisecond)

	stale, cancel := context.WithCancel(t.Context())
	cancel()
	session.opts.Policies = func(context.Context, []engine.OverviewRow, func()) (*engine.OverviewPolicies, error) {
		return nil, nil //nolint:nilnil // no policy source is not a failure
	}
	session.runPolicies(stale, rows)
	assert.Equal(t, policyStateReady, policyState(session).State, "a superseded answer changes nothing")
}
