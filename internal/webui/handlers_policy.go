package webui

import (
	"errors"
	"net/http"

	"github.com/rshade/finfocus/internal/engine"
)

func (s *Server) handlePolicyCheck(w http.ResponseWriter, r *http.Request) {
	if s.session == nil || s.session.opts.PolicyCheck == nil {
		s.writeError(w, http.StatusServiceUnavailable, "not_ready", "policy data unavailable")
		return
	}
	ctx, done, err := s.session.beginQuery(r.Context())
	if err != nil {
		s.writeError(w, http.StatusServiceUnavailable, "not_ready", "policy data unavailable")
		return
	}
	defer done()
	report, err := s.session.opts.PolicyCheck(ctx)
	if err != nil {
		s.logger.Warn().Err(err).Str("component", "webui").Str("operation", "policy_check").
			Msg("policy check failed")
		// Other errors can carry subprocess text, so only this one is shown.
		message := "check the stack and installed policy sources"
		if missing, ok := errors.AsType[*engine.PolicySourceMissingError](err); ok {
			message = missing.Error()
		}
		s.writeError(w, http.StatusBadGateway, "policy_unavailable", message)
		return
	}
	display := make([]engine.PolicyDisplay, len(report.Rules))
	for i := range report.Rules {
		display[i] = report.Rules[i].Display()
	}
	s.WriteJSON(w, http.StatusOK, struct {
		engine.PolicyReport

		Display []engine.PolicyDisplay `json:"display"`
	}{report, display})
}
