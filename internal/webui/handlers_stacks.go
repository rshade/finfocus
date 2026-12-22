package webui

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/rshade/finfocus/internal/engine"
)

// registerStacks adds the stack list, comparison, and activation routes. They
// exist on the root server only: a stack's own tree has no knowledge of its
// siblings.
func (s *Server) registerStacks(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/stacks", s.handleStackList)
	mux.HandleFunc("GET /api/stacks/compare", s.handleStackCompare)
	mux.HandleFunc("POST /api/stacks/{name}/activate", s.handleStackActivate)
}

// handleStackList answers with plain JSON, not RedactJSON: the body holds only
// stack names (restricted to [A-Za-z0-9_.-] at registration) and fixed state
// words.
func (s *Server) handleStackList(w http.ResponseWriter, _ *http.Request) {
	s.writePlainJSON(w, http.StatusOK, struct {
		Stacks []StackEntry `json:"stacks"`
	}{Stacks: s.stackEntries()})
}

func (s *Server) handleStackCompare(w http.ResponseWriter, r *http.Request) {
	a := strings.TrimSpace(r.URL.Query().Get("a"))
	b := strings.TrimSpace(r.URL.Query().Get("b"))
	if a == "" || b == "" {
		s.writeError(w, http.StatusBadRequest, "bad_request", "both 'a' and 'b' stack query parameters are required")
		return
	}
	if a == b {
		s.writeError(w, http.StatusBadRequest, "bad_request", "cannot compare a stack with itself")
		return
	}
	if !ValidStackName(a) || !ValidStackName(b) {
		s.writeError(w, http.StatusNotFound, "not_found", "unknown stack")
		return
	}
	childA := s.stack(a)
	childB := s.stack(b)
	if childA == nil || childB == nil {
		s.writeError(w, http.StatusNotFound, "not_found", "unknown stack")
		return
	}
	if stateA := stackState(childA); stateA != StackStateReady {
		s.writeError(w, http.StatusServiceUnavailable, "not_ready",
			fmt.Sprintf("stack %q is not ready (%s)", a, stateA))
		return
	}
	if stateB := stackState(childB); stateB != StackStateReady {
		s.writeError(w, http.StatusServiceUnavailable, "not_ready",
			fmt.Sprintf("stack %q is not ready (%s)", b, stateB))
		return
	}
	if s.compareStacks == nil {
		s.writeError(w, http.StatusNotImplemented, "not_implemented", "stack comparison is not configured")
		return
	}
	comparison, err := s.compareStacks(r.Context(), a, b)
	if err != nil {
		if errors.Is(err, engine.ErrCompareValidation) {
			s.writeError(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
		s.writeError(w, http.StatusInternalServerError, "internal_error", "failed to compare stacks")
		return
	}
	s.WriteJSON(w, http.StatusOK, comparison)
}

func (s *Server) handleStackActivate(w http.ResponseWriter, r *http.Request) {
	entry, ok := s.activateStack(r.PathValue("name"))
	if !ok {
		s.writeError(w, http.StatusNotFound, "not_found", "unknown stack")
		return
	}
	s.writePlainJSON(w, http.StatusAccepted, entry)
}
