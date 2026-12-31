package webui

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/rshade/finfocus/internal/blame"
)

// BlamePage is the document `finfocus cost blame --output json` prints.
type BlamePage struct {
	blame.Report
}

// handleCostBlame answers GET /api/cost/blame. The query goes through the
// command's own validator, and the session callback runs the command's report.
func (s *Server) handleCostBlame(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	query, err := blame.ParseQuery(blame.RawQuery{
		From:              values.Get("from"),
		To:                values.Get("to"),
		Direction:         values.Get("direction"),
		URN:               values.Get("urn"),
		Filter:            values["filter"],
		CorrelationWindow: values.Get("correlationWindow"),
		MinDelta:          values.Get("minDelta"),
	}, time.Now())
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_query", err.Error())
		return
	}
	if s.session == nil || s.session.opts.CostBlame == nil || !s.session.IsReady() {
		s.writeError(w, http.StatusServiceUnavailable, "not_ready", "cost blame data is loading")
		return
	}
	ctx, done, err := s.session.beginQuery(r.Context())
	if err != nil {
		s.writeError(w, http.StatusServiceUnavailable, "not_ready", "cost blame data is loading")
		return
	}
	defer done()
	report, err := s.session.opts.CostBlame(ctx, query, s.session.Rows())
	if err != nil {
		s.logger.Warn().Err(err).Str("component", "webui").Str("operation", "cost_blame").
			Msg("cost blame query failed")
		s.writeError(w, http.StatusBadGateway, "blame_unavailable", blameFailureMessage(ctx))
		return
	}
	s.WriteJSON(w, http.StatusOK, BlamePage{Report: report})
}

// blameFailureMessage names the command when the query's own deadline passed:
// the command has no such limit.
func blameFailureMessage(ctx context.Context) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "cost blame took longer than two minutes; run finfocus cost blame, which has no limit"
	}
	return "cost blame data unavailable"
}
