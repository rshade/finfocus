package webui

import (
	"context"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/logging"
)

// Policy states the page shows. The empty state is no policy results at all,
// which is every session without a policy source.
const (
	policyStateChecking = "checking"
	policyStateReady    = "ready"
)

// PolicyPayload is the Overview's policy summary and rule table. Each resource's
// own outcomes are on its row and in its detail.
type PolicyPayload struct {
	State string `json:"state"`
	// Headline is engine.OverviewPolicies.Headline, or that the check is running.
	Headline         string              `json:"headline"`
	MandatoryFailure bool                `json:"mandatoryFailure"`
	Rules            []PolicyRulePayload `json:"rules"`
	// Missing says which sources left results out, one line each.
	Missing []string `json:"missing"`
}

// PolicyRulePayload is a rule with the table cells built from it.
type PolicyRulePayload struct {
	engine.PolicyRule

	Display engine.PolicyDisplay `json:"display"`
}

func newPolicyPayload(policies *engine.OverviewPolicies) PolicyPayload {
	report := policies.Report
	payload := PolicyPayload{
		State: policyStateReady, Headline: policies.Headline(), MandatoryFailure: report.MandatoryFailure,
		Rules: make([]PolicyRulePayload, len(report.Rules)), Missing: make([]string, len(report.Errors)),
	}
	for i := range report.Rules {
		payload.Rules[i] = PolicyRulePayload{PolicyRule: report.Rules[i], Display: report.Rules[i].Display()}
	}
	for i, missing := range report.Errors {
		payload.Missing[i] = missing.Display()
	}
	return payload
}

// RefreshPolicies checks the current rows again, after the plugins changed. It
// does nothing until the costs are ready, because that starts the first check.
func (s *Session) RefreshPolicies() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ready {
		s.checkPoliciesLocked()
	}
}

// checkPoliciesLocked starts a background check of the current rows and stops an
// earlier one, whose rows are out of date. The old results are cleared at once so
// they never stand beside a new plan. The caller holds s.mu.
func (s *Session) checkPoliciesLocked() {
	if s.opts.Policies == nil || s.closed || s.ctx.Err() != nil {
		return
	}
	if s.stopPolicies != nil {
		s.stopPolicies()
	}
	s.setPoliciesLocked(nil, PolicyPayload{})
	ctx, cancel := context.WithCancel(s.ctx)
	s.stopPolicies = cancel
	rows := cloneData(s.rows)
	s.workers.Go(func() {
		defer cancel()
		s.runPolicies(ctx, rows)
	})
}

func (s *Session) runPolicies(ctx context.Context, rows []engine.OverviewRow) {
	// A superseding check cancels ctx under s.mu, so testing it under the lock is
	// enough to keep an old answer out.
	set := func(policies *engine.OverviewPolicies, payload PolicyPayload) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if ctx.Err() == nil {
			s.setPoliciesLocked(policies, payload)
		}
	}
	policies, err := s.opts.Policies(ctx, rows, func() {
		set(nil, PolicyPayload{State: policyStateChecking, Headline: "checking..."})
	})
	if err != nil {
		logging.FromContext(ctx).Debug().Ctx(ctx).Err(err).Str("component", "webui").
			Str("operation", "overview_policies").Msg("policy check stopped")
	}
	payload := PolicyPayload{}
	if policies != nil {
		payload = newPolicyPayload(policies)
	}
	set(policies, payload)
}

// setPoliciesLocked installs the results on the rows and publishes the summary.
// The caller holds s.mu.
func (s *Session) setPoliciesLocked(policies *engine.OverviewPolicies, payload PolicyPayload) {
	if payload.State == "" && s.policies.State == "" {
		return
	}
	policies.Apply(s.rows)
	s.policies = payload
	s.publishLocked("policy", payload)
}
