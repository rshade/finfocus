package webui

import (
	"net/http"

	"github.com/rshade/finfocus/internal/engine"
)

// UnpricedPage is the response of GET /api/overview/unpriced.
type UnpricedPage struct {
	Summary   string                    `json:"summary"`
	Resources []engine.UnpricedResource `json:"resources"`
}

// handleUnpriced serves the list behind `finfocus overview --show-unpriced`
// from the session's current rows. Prices arrive during enrichment, so before
// the session is ready every row would look unpriced.
func (s *Server) handleUnpriced(w http.ResponseWriter, _ *http.Request) {
	if !s.session.IsReady() {
		s.writeError(w, http.StatusServiceUnavailable, "not_ready", "overview data is loading")
		return
	}
	list := engine.UnpricedResources(s.session.Rows())
	s.WriteJSON(w, http.StatusOK, UnpricedPage{
		Summary:   engine.UnpricedSummary(len(list)),
		Resources: list,
	})
}
