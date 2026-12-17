package webui

import (
	"net/http"
	"time"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/viewmodel"
)

// AnomalyRow is one anomaly as the page receives it: the same fields the CLI
// prints, plus the display text the browser shows.
type AnomalyRow struct {
	engine.Anomaly

	Display viewmodel.AnomalyDisplay `json:"display"`
}

// AnomalyPage is the Anomalies view payload. Removing summary, status,
// notes, showMethod, and every display object leaves exactly the CLI JSON.
type AnomalyPage struct {
	Considered int    `json:"considered"`
	Summary    string `json:"summary"`
	// Status is the whole status line when notes follow the count. It is
	// absent without notes, so a page with no vendor input is unchanged.
	Status       string                      `json:"status,omitempty"`
	Anomalies    []AnomalyRow                `json:"anomalies"`
	OutsideStack []AnomalyRow                `json:"outsideStack,omitempty"`
	Vendor       *engine.VendorAnomalyStatus `json:"vendor,omitempty"`
	// Notes are the status-line sentences explaining vendor anomalies the
	// list could not show.
	Notes []string `json:"notes,omitempty"`
	// ShowMethod is true when the table shows a method column
	// (engine.AnomalyReport.ShowsMethod).
	ShowMethod bool `json:"showMethod,omitempty"`
}

// handleAnomalies serves the same anomaly list as `finfocus cost anomalies`.
// It selects from the session's current overview rows, the session stack's
// daily actuals, and the plugins' recommendations for those rows, and starts
// no pipeline. Drift is set during enrichment, so
// before the session is ready an empty list would be wrong, and the handler
// answers not_ready instead.
func (s *Server) handleAnomalies(w http.ResponseWriter, r *http.Request) {
	if !s.session.IsReady() {
		s.writeError(w, http.StatusServiceUnavailable, "not_ready", "overview data is loading")
		return
	}
	var series []history.DailyPoint
	if s.session.opts.DailyPoints != nil {
		points, err := s.session.opts.DailyPoints(r.Context())
		if err != nil {
			s.logger.Warn().
				Str("component", "webui").
				Str("operation", "anomalies").
				Err(err).
				Msg("reading daily actuals")
			s.writeError(w, http.StatusInternalServerError, "daily_actuals", "daily actuals unavailable")
			return
		}
		series = points
	}
	rows := s.session.Rows()
	report := engine.SelectAnomalies(rows, series, s.anomalyVendorInput(r, rows))
	showMethod := report.ShowsMethod()
	notes := viewmodel.AnomalyNotes(report.Vendor)
	page := AnomalyPage{
		Considered:   report.Considered,
		Summary:      viewmodel.AnomalySummary(len(report.Anomalies), report.Considered),
		Anomalies:    anomalyRows(report.Anomalies, showMethod),
		OutsideStack: anomalyRows(report.OutsideStack, showMethod),
		Vendor:       report.Vendor,
		Notes:        notes,
		ShowMethod:   showMethod,
	}
	if len(notes) > 0 {
		page.Status = viewmodel.AnomalyStatusLine(len(report.Anomalies), report.Considered, notes)
	}
	s.WriteJSON(w, http.StatusOK, page)
}

// anomalyVendorInput asks the session's recommendation provider about rows.
// The call is a session query (beginQuery): it has the query timeout, ends
// with the session, and is joined on shutdown before plugins stop. A failure
// is logged and reported on the page as unavailable vendor anomalies, never
// as an HTTP error.
func (s *Server) anomalyVendorInput(r *http.Request, rows []engine.OverviewRow) *engine.VendorRecommendations {
	fetch := s.session.opts.AnomalyRecommendations
	if fetch == nil {
		return nil
	}
	ctx, done, err := s.session.beginQuery(r.Context())
	var recs *engine.RecommendationsResult
	if err == nil {
		recs, err = fetch(ctx, rows)
		done()
	}
	if err != nil {
		s.logger.Warn().
			Str("component", "webui").
			Str("operation", "anomalies").
			Err(err).
			Msg("vendor anomalies unavailable")
	}
	return engine.VendorRecommendationsFrom(recs, err, time.Now())
}

func anomalyRows(anomalies []engine.Anomaly, showMethod bool) []AnomalyRow {
	out := make([]AnomalyRow, 0, len(anomalies))
	for _, anomaly := range anomalies {
		out = append(out, AnomalyRow{
			Anomaly: anomaly,
			Display: viewmodel.BuildAnomalyDisplay(anomaly, showMethod),
		})
	}
	return out
}
