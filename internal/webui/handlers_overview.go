package webui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/viewmodel"
	"github.com/rshade/finfocus/internal/writers"
)

const maxJSONBodyBytes = 1 << 20

// OverviewQuery carries per-tab view state. All computation delegates to viewmodel.
type OverviewQuery struct {
	Filter   string   `json:"filter"`
	Sort     string   `json:"sort"`
	Page     int      `json:"page"`
	Expanded []string `json:"expanded"`
}

// OverviewPage is a sorted, filtered and cluster-flattened overview page.
type OverviewPage struct {
	Licenses   []engine.LicenseGroup      `json:"licenses,omitempty"`
	Rows       []engine.OverviewRowResult `json:"rows"`
	Totals     OverviewTotalsPayload      `json:"totals"`
	Page       int                        `json:"page"`
	TotalPages int                        `json:"totalPages"`
	Expanded   []string                   `json:"expanded"`
}

// ResourceDetail exposes the same row details and budget health as the CLI.
type ResourceDetail struct {
	Display               viewmodel.OverviewDetailDisplay          `json:"display"`
	BudgetDisplay         viewmodel.BudgetDisplay                  `json:"budgetDisplay"`
	ActiveRecommendations []viewmodel.OverviewDetailRecommendation `json:"activeRecommendations"`
	Row                   engine.OverviewRowResult                 `json:"row"`
	Budgets               []engine.BudgetHealthResult              `json:"budgets"`
	BlastRadius           *engine.BlastRadius                      `json:"blastRadius"`
}

func (s *Server) registerOverview(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/overview/stream", s.handleOverviewStream)
	mux.HandleFunc("POST /api/overview/query", s.handleOverviewQuery)
	mux.HandleFunc("POST /api/overview/cluster/toggle", s.handleClusterToggle)
	mux.HandleFunc("POST /api/overview/preview", s.handlePreview)
	mux.HandleFunc("POST /api/overview/push/preview", s.handlePushPreview)
	mux.HandleFunc("POST /api/overview/push", s.handlePushExecute)
	mux.HandleFunc("GET /api/overview/budget", s.handleBudget)
	mux.HandleFunc("GET /api/overview/resource", s.handleOverviewResource)
	mux.HandleFunc("GET /api/overview/anomalies", s.handleAnomalies)
	mux.HandleFunc("GET /api/overview/unpriced", s.handleUnpriced)
	mux.HandleFunc("POST /api/passphrase", s.handlePassphrase)
}

// decodeJSON rejects unknown fields, oversized input, and trailing values.
func (s *Server) decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON request")
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		s.writeError(w, http.StatusBadRequest, "invalid_request", "request must contain one JSON value")
		return false
	}
	return true
}

// WriteJSON redacts every transport payload before serialization.
func (s *Server) WriteJSON(w http.ResponseWriter, status int, value any) {
	data, err := RedactJSON(value)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "internal", "response unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	//nolint:gosec // G705: RedactJSON uses json.Marshal HTML escaping; Content-Type is application/json.
	_, _ = w.Write(append(data, '\n'))
}
func sortField(value string) (viewmodel.SortField, bool) {
	switch value {
	case "", "cost":
		return viewmodel.SortByCost, true
	case "name":
		return viewmodel.SortByName, true
	case "type":
		return viewmodel.SortByType, true
	case "delta":
		return viewmodel.SortByDelta, true
	default:
		return 0, false
	}
}
func (s *Server) overviewPage(w http.ResponseWriter, q OverviewQuery) (OverviewPage, bool) {
	field, ok := sortField(q.Sort)
	if !ok || q.Page < 0 {
		s.writeError(w, http.StatusBadRequest, "invalid_query", "invalid sort field or page")
		return OverviewPage{}, false
	}
	rows := s.session.Rows()
	result := engine.ComputeOverviewResult(rows, s.session.opts.DayOfMonth)
	filtered := viewmodel.FilterOverviewRows(result.Rows, q.Filter)
	viewmodel.SortOverviewRows(filtered, field)
	expanded := make(map[string]bool, len(q.Expanded))
	for _, urn := range q.Expanded {
		expanded[urn] = true
	}
	entries, pagination := viewmodel.FlattenClusterRows(filtered, expanded, q.Filter != "", q.Page)
	display := make([]engine.OverviewRowResult, 0, len(entries))
	for _, entry := range entries {
		display = append(display, entry.Row)
	}
	if q.Expanded == nil {
		q.Expanded = []string{}
	}
	return OverviewPage{
		Licenses:   result.Licenses,
		Rows:       display,
		Totals:     totalsPayload(result.Summary, s.session.IsReady()),
		Page:       pagination.Page,
		TotalPages: pagination.TotalPages,
		Expanded:   q.Expanded,
	}, true
}
func (s *Server) handleOverviewQuery(w http.ResponseWriter, r *http.Request) {
	var q OverviewQuery
	if !s.decodeJSON(w, r, &q) {
		return
	}
	page, ok := s.overviewPage(w, q)
	if ok {
		s.WriteJSON(w, http.StatusOK, page)
	}
}
func (s *Server) handleClusterToggle(w http.ResponseWriter, r *http.Request) {
	var q struct {
		OverviewQuery

		URN string `json:"urn"`
	}
	if !s.decodeJSON(w, r, &q) {
		return
	}
	found := false
	for _, row := range s.session.Rows() {
		if row.URN == q.URN && len(row.ChildURNs) > 0 {
			found = true
			break
		}
	}
	if !found {
		s.writeError(w, http.StatusNotFound, "not_found", "cluster not found")
		return
	}
	if index := slices.Index(q.Expanded, q.URN); index >= 0 {
		q.Expanded = slices.Delete(q.Expanded, index, index+1)
	} else {
		q.Expanded = append(q.Expanded, q.URN)
	}
	page, ok := s.overviewPage(w, q.OverviewQuery)
	if ok {
		s.WriteJSON(w, http.StatusOK, page)
	}
}
func (s *Server) handleBudget(w http.ResponseWriter, _ *http.Request) {
	s.session.mu.Lock()
	budget := cloneData(s.session.budget)
	s.session.mu.Unlock()
	s.WriteJSON(w, http.StatusOK, budget)
}
func (s *Server) handleOverviewResource(w http.ResponseWriter, r *http.Request) {
	urn := r.URL.Query().Get("urn")
	rows := s.session.Rows()
	for _, row := range engine.ComputeOverviewResult(rows, s.session.opts.DayOfMonth).Rows {
		if row.URN == urn {
			s.session.mu.Lock()
			budget := cloneData(s.session.budget)
			s.session.mu.Unlock()
			active := viewmodel.OverviewDetailRecommendations(row.Recommendations)
			row.Recommendations = make([]engine.Recommendation, 0, len(active))
			for _, rec := range active {
				row.Recommendations = append(row.Recommendations, rec.Recommendation)
			}
			blast := engine.ComputeBlastRadius(s.session.DependencyGraph(), rows, urn)
			s.WriteJSON(
				w,
				http.StatusOK,
				ResourceDetail{
					BlastRadius:   &blast,
					Row:           row,
					Budgets:       budget.Budgets,
					BudgetDisplay: budget.Display,
					Display: viewmodel.BuildOverviewDetailDisplay(
						row,
						s.session.opts.DayOfMonth,
						!s.session.LocationsUnresolved(),
					),
					ActiveRecommendations: active,
				},
			)
			return
		}
	}
	s.writeError(w, http.StatusNotFound, "not_found", "resource not found")
}
func (s *Server) handlePreview(w http.ResponseWriter, _ *http.Request) {
	if err := s.session.startPreview(); err != nil {
		if errors.Is(err, errPreviewNotAllowed) {
			s.writeError(w, http.StatusConflict, "preview_not_allowed",
				"preview is available only before a preview has been loaded on a state-only run")
			return
		}
		s.writeError(w, http.StatusServiceUnavailable, "unavailable", "preview unavailable")
		return
	}
	s.session.mu.Lock()
	preview := cloneData(s.session.preview)
	s.session.mu.Unlock()
	s.WriteJSON(w, http.StatusAccepted, preview)
}
func (s *Server) handlePassphrase(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Passphrase string `json:"passphrase"`
	}
	if !s.decodeJSON(w, r, &request) {
		return
	}
	s.session.mu.Lock()
	required := s.session.passphraseRequired
	submit := s.session.opts.SubmitPassphrase
	if required && submit != nil {
		s.session.passphraseRequired = false
		// Broadcast before handing the secret to Pulumi, so an aborted POST or a
		// closed modal cannot leave another tab's prompt state stale.
		s.session.publishLocked("snapshot", s.session.snapshotLocked())
	}
	s.session.mu.Unlock()
	if !required || submit == nil {
		s.writeError(w, http.StatusConflict, "not_waiting", "stack is not waiting for a passphrase")
		return
	}
	err := submit(r.Context(), request.Passphrase)
	request.Passphrase = ""
	if err != nil {
		s.session.RequirePassphrase("")
		s.writeError(w, http.StatusServiceUnavailable, "unavailable", "passphrase submission unavailable")
		return
	}
	s.WriteJSON(w, http.StatusAccepted, map[string]string{"status": "accepted"})
}

// pushResponse is a push result with the report text the page prints.
type pushResponse struct {
	writers.WriteResult

	Display writers.ResultDisplay `json:"display"`
}

func newPushResponse(res writers.WriteResult) pushResponse {
	return pushResponse{WriteResult: res, Display: res.Display()}
}

type pushFailedPayload struct {
	pushResponse

	Error string `json:"error"`
	Code  string `json:"code"`
}

// pushOperation validates a push request and returns the session's operation
// for it, or false after writing the refusal.
func (s *Server) pushOperation(
	w http.ResponseWriter,
	r *http.Request,
	op func(context.Context) (writers.WriteResult, error),
) (func(context.Context) (writers.WriteResult, error), bool) {
	var body struct{}
	if !s.decodeJSON(w, r, &body) {
		return nil, false
	}
	if !s.allowPush {
		s.writeError(w, http.StatusForbidden, "push_disabled", "publishing to Pulumi Cloud requires --allow-push")
		return nil, false
	}
	if !s.session.IsReady() {
		s.writeError(w, http.StatusConflict, "not_ready", "overview costs are still loading")
		return nil, false
	}
	available, reason := s.session.pushAvailability()
	if !available || op == nil {
		if reason == "" {
			reason = "cost publishing is unavailable for this session"
		}
		s.writeError(w, http.StatusConflict, "push_unavailable", reason)
		return nil, false
	}
	return op, true
}

func (s *Server) handlePushPreview(w http.ResponseWriter, r *http.Request) {
	previewFn, ok := s.pushOperation(w, r, s.session.opts.PushPreview)
	if !ok {
		return
	}
	res, err := previewFn(r.Context())
	if err != nil {
		if !s.writePushRefusal(w, err) {
			s.writeError(w, http.StatusBadGateway, "push_preview_failed", "unable to build cost push preview")
		}
		return
	}
	s.WriteJSON(w, http.StatusOK, newPushResponse(res))
}

func (s *Server) handlePushExecute(w http.ResponseWriter, r *http.Request) {
	execFn, ok := s.pushOperation(w, r, s.session.opts.PushExecute)
	if !ok {
		return
	}
	if !s.session.tryStartPush() {
		s.writeError(w, http.StatusConflict, "push_in_progress", "a cost push is already running for this stack")
		return
	}
	defer s.session.finishPush()

	res, err := execFn(r.Context())
	if err != nil {
		if !s.writePushRefusal(w, err) {
			s.WriteJSON(w, http.StatusBadGateway, pushFailedPayload{
				Error:        "one or more Pulumi Cloud writes failed",
				Code:         "push_failed",
				pushResponse: newPushResponse(res),
			})
		}
		return
	}
	s.WriteJSON(w, http.StatusOK, newPushResponse(res))
}

// writePushRefusal answers a push error that refused the whole operation
// before any write, and reports false for any other error.
func (s *Server) writePushRefusal(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, writers.ErrPushUnavailable):
		s.writeError(w, http.StatusConflict, "push_unavailable", err.Error())
	case errors.Is(err, writers.ErrStackVersionChanged):
		s.writeError(w, http.StatusConflict, "stack_changed",
			"stack update version changed while gathering costs; reload before pushing")
	case errors.Is(err, writers.ErrDeploymentInProgress):
		s.writeError(w, http.StatusConflict, "deployment_in_progress",
			"a Pulumi deployment is currently in progress on this stack")
	case errors.Is(err, writers.ErrPermissionDenied):
		s.writeError(w, http.StatusForbidden, "permission_denied",
			"Pulumi Cloud token lacks stack write permission (requires stack write/admin access)")
	default:
		return false
	}
	return true
}
