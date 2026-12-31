package webui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/viewmodel"
)

const queryTimeout = 2 * time.Minute

// CostQuery carries actual-cost selectors without duplicating domain computation.
type CostQuery struct {
	Filter  string `json:"filter"`
	Sort    string `json:"sort"`
	GroupBy string `json:"groupBy"`
	Tag     string `json:"tag"`
	Page    int    `json:"page"`
	// Basis is "" or "calculated" or "list" for the calculated total, or
	// "billed" for the posted part only. It does not read cost.projected.basis.
	Basis string `json:"basis"`
}

// actualCostQueryResponse identifies the trusted engine summary's domain maps.
// Credential-like service names are labels, not resource property keys.
type actualCostQueryResponse struct {
	viewmodel.ActualCostPage

	Errors []actualQueryError `json:"errors"`
}

func (s *Server) registerCost(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/cost/actual/query", s.handleActualQuery)
	mux.HandleFunc("GET /api/cost/actual/resource", s.handleActualResource)
	mux.HandleFunc("GET /api/cost/blame", s.handleCostBlame)
}

// beginQuery joins active operations on shutdown and links request/session cancellation.
func (s *Session) beginQuery(request context.Context) (context.Context, func(), error) {
	return s.beginQueryWithin(request, queryTimeout)
}

// noQueryDeadline makes beginQueryWithin add no deadline of its own.
const noQueryDeadline time.Duration = 0

// beginQueryWithin is beginQuery with its own timeout. noQueryDeadline adds
// none: the request and the session still cancel the query.
func (s *Session) beginQueryWithin(request context.Context, timeout time.Duration) (context.Context, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.eng == nil {
		return nil, nil, errors.New("session unavailable")
	}
	s.workers.Add(1)
	var ctx context.Context
	var cancel context.CancelFunc
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(request, timeout)
	} else {
		ctx, cancel = context.WithCancel(request)
	}
	stop := context.AfterFunc(s.ctx, cancel)
	var once sync.Once
	return ctx, func() { once.Do(func() { stop(); cancel(); s.workers.Done() }) }, nil
}

func (s *Server) handleActualQuery(w http.ResponseWriter, r *http.Request) {
	var query CostQuery
	if !s.decodeJSON(w, r, &query) {
		return
	}
	sort, valid := sortField(query.Sort)
	tags, err := engine.ParseActualTagFilter(query.Tag)
	billedOnly, basisErr := actualQueryBilledOnly(query.Basis)
	if !valid || !engine.GroupBy(query.GroupBy).IsValid() || err != nil || basisErr != nil || query.Page < 0 ||
		engine.GroupBy(query.GroupBy).IsTimeBasedGrouping() && !viewmodel.TimeAggregationSortSupported(sort) {
		s.writeError(w, http.StatusBadRequest, "invalid_query", "invalid cost filter, sort, grouping or page")
		return
	}
	if s.session == nil || s.session.opts.ActualCosts == nil {
		s.writeError(w, http.StatusServiceUnavailable, "not_ready", "actual cost data is loading")
		return
	}
	ctx, done, err := s.session.beginQuery(r.Context())
	if err != nil {
		s.writeError(w, http.StatusServiceUnavailable, "not_ready", "actual cost data is loading")
		return
	}
	defer done()
	result, err := s.session.opts.ActualCosts(ctx, query.GroupBy, tags, billedOnly)
	if err != nil || result == nil {
		done()
		s.writeError(w, http.StatusBadGateway, "cost_unavailable", "actual cost data unavailable")
		return
	}
	result = cloneData(result)
	done()
	trends := map[string]string{}
	totalTrend := ""
	if s.session.opts.Trends != nil {
		trends, totalTrend = s.session.opts.Trends()
	}
	page, err := viewmodel.BuildActualCostPage(
		r.Context(),
		result.Results,
		engine.GroupBy(query.GroupBy),
		query.Filter,
		sort,
		query.Page,
		trends,
		totalTrend,
	)
	if err != nil {
		s.writeError(w, http.StatusBadGateway, "cost_unavailable", "actual cost aggregation unavailable")
		return
	}
	page.Warnings = append(page.Warnings, engine.BilledBasisWarnings(result.Errors)...)
	if len(result.Results) == 0 && len(result.Errors) == 0 && s.session.parserDeclaresOnly() {
		page.Warnings = append(page.Warnings, parserActualCostNote)
	}
	errors := make([]actualQueryError, 0, len(result.Errors))
	for _, failure := range result.Errors {
		errors = append(
			errors,
			actualQueryError{
				ResourceID:   failure.ResourceID,
				ResourceType: failure.ResourceType,
				PluginName:   failure.PluginName,
				Message:      "Actual cost unavailable",
			},
		)
	}
	s.WriteJSON(w, http.StatusOK, actualCostQueryResponse{ActualCostPage: page, Errors: errors})
}

func (s *Server) handleActualResource(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	group := r.URL.Query().Get("groupBy")
	tags, tagErr := engine.ParseActualTagFilter(r.URL.Query().Get("tag"))
	billedOnly, basisErr := actualQueryBilledOnly(r.URL.Query().Get("basis"))
	if !engine.GroupBy(group).IsValid() || tagErr != nil || basisErr != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_query", "invalid cost grouping, tag, or basis")
		return
	}
	if id == "" {
		s.writeError(w, http.StatusBadRequest, "invalid_query", "resource id required")
		return
	}
	if s.session == nil || s.session.opts.ActualCosts == nil {
		s.writeError(w, http.StatusServiceUnavailable, "not_ready", "actual cost data is loading")
		return
	}
	ctx, done, err := s.session.beginQuery(r.Context())
	if err != nil {
		s.writeError(w, http.StatusServiceUnavailable, "not_ready", "actual cost data is loading")
		return
	}
	defer done()
	result, err := s.session.opts.ActualCosts(ctx, group, tags, billedOnly)
	if err != nil || result == nil {
		done()
		s.writeError(w, http.StatusBadGateway, "cost_unavailable", "actual cost data unavailable")
		return
	}
	result = cloneData(result)
	done()
	// The listing groups after the text filter, so the detail must too.
	// Otherwise a filtered group id is not in the unfiltered grouping.
	listed := viewmodel.FilterCostResults(result.Results, r.URL.Query().Get("filter"))
	rows := engine.DisplayActualResults(listed, engine.GroupBy(group))
	for _, cost := range rows {
		if cost.ResourceID == id &&
			(r.URL.Query().Get("type") == "" || cost.ResourceType == r.URL.Query().Get("type")) {
			s.WriteJSON(w, http.StatusOK, viewmodel.BuildActualCostDetail(cost))
			return
		}
	}
	s.writeError(w, http.StatusNotFound, "not_found", "resource not found")
}

// actualQueryBilledOnly accepts the Cost page basis. list and calculated are
// the default total. billed is the posted part only.
func actualQueryBilledOnly(basis string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(basis)) {
	case "", "calculated", "list":
		return false, nil
	case "billed":
		return true, nil
	default:
		return false, fmt.Errorf("unsupported basis %q", basis)
	}
}

type actualQueryError struct {
	ResourceID   string `json:"resourceId"`
	ResourceType string `json:"resourceType"`
	PluginName   string `json:"pluginName"`
	Message      string `json:"message"`
}
