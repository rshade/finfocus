package webui

import (
	"context"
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
		map[string]any{"monthly": "30.00 / 100.00 USD", "percent": "30.00%"},
		map[string]any{"monthly": "n/a", "percent": "n/a"},
	}, body["display"])
}
