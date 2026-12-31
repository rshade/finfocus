package webui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/rshade/finfocus/internal/engine"
)

func TestPolicyCheckParity(t *testing.T) {
	t.Parallel()
	session := NewSession(t.Context(), SessionOptions{PolicyCheck: func(context.Context) (engine.PolicyReport, error) {
		return engine.PolicyReport{MandatoryFailure: true, Rules: []engine.PolicyRule{
			{
				RuleID:            "tags",
				Fail:              1,
				Pass:              1,
				Currency:          "USD",
				FailingMonthly:    30,
				ApplicableMonthly: 100,
				FailingPercent:    new(30.0),
			},
			{RuleID: "owner", Fail: 1, Unpriced: 1},
		}}, nil
	}})
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "test")
	server := newRunningServer(t, Options{Session: session})
	resp := overviewRequest(t, server, http.MethodPost, "/api/policy/check", "{}")
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	body := decodeBody(t, resp)
	assert.Equal(t, true, body["mandatoryFailure"])
	assert.Len(t, body["rules"], 2)
	assert.Equal(t, []any{
		map[string]any{"monthly": "30.00 / 100.00 USD", "percent": "30.00%", "mandatoryFailure": "no"},
		map[string]any{"monthly": "n/a", "percent": "n/a", "mandatoryFailure": "no"},
	}, body["display"])
}

func policyResponse(t *testing.T, check func(context.Context) (engine.PolicyReport, error)) (int, map[string]any) {
	t.Helper()
	session := NewSession(t.Context(), SessionOptions{PolicyCheck: check})
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "test")
	server := newRunningServer(t, Options{Session: session})
	resp := overviewRequest(t, server, http.MethodPost, "/api/policy/check", "{}")
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode, decodeBody(t, resp)
}

// The missing-source message names the plugins that failed to start. Any other
// error can hold subprocess text and stays generic.
func TestPolicyCheckErrorMessage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err     error
		message string
	}{
		{
			&engine.PolicySourceMissingError{Failed: []string{"broken"}},
			"no policy source installed: use finfocus plugin install <name> to add a policy source" +
				" (failed to start: broken)",
		},
		{errors.New("pulumi: secret output"), "check the stack and installed policy sources"},
	} {
		status, body := policyResponse(t, func(context.Context) (engine.PolicyReport, error) {
			return engine.PolicyReport{}, tc.err
		})
		assert.Equal(t, http.StatusBadGateway, status)
		assert.Contains(t, fmt.Sprint(body), "policy_unavailable")
		assert.Contains(t, fmt.Sprint(body), tc.message)
	}
}

func TestPolicyCheckReportsFailedPlugins(t *testing.T) {
	t.Parallel()
	status, body := policyResponse(t, func(context.Context) (engine.PolicyReport, error) {
		return engine.PolicyReport{Errors: []engine.PolicyError{
			{Source: "guard", Unknown: 1, Error: "policy results unavailable"},
			{Source: "broken", Error: "plugin failed to start"},
		}}, nil
	})
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, []any{
		map[string]any{"source": "guard", "unknown": 1.0, "error": "policy results unavailable"},
		map[string]any{"source": "broken", "unknown": 0.0, "error": "plugin failed to start"},
	}, body["errors"])
}
