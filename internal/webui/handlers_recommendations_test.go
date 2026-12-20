package webui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/sourcepos"
	"github.com/rshade/finfocus/internal/viewmodel"
)

func TestRecommendationsQueryValidation(t *testing.T) {
	t.Parallel()
	s := newRunningServer(t, Options{Session: NewSession(context.Background(), SessionOptions{})})
	for _, body := range []string{`{"sort":"bad"}`, `{"page":-1}`, `{"unexpected":true}`} {
		assert.Equal(
			t,
			http.StatusBadRequest,
			overviewRequest(t, s, "POST", "/api/recommendations/query", body).StatusCode,
		)
	}
	assert.Equal(
		t,
		http.StatusServiceUnavailable,
		overviewRequest(t, s, "POST", "/api/recommendations/query", `{}`).StatusCode,
	)
}

func TestRecommendationsQueryParity(t *testing.T) {
	t.Parallel()
	fixture := []engine.Recommendation{
		{ID: "a", ResourceID: "database", Type: "Resize", Description: "Resize", EstimatedSavings: 3, Currency: "USD"},
		{ID: "b", ResourceID: "server", Type: "Delete", EstimatedSavings: 8, Currency: "USD"},
	}
	session := NewSession(
		context.Background(),
		SessionOptions{Recommendations: func(_ context.Context, include bool) (*engine.RecommendationsResult, error) {
			recs := append([]engine.Recommendation(nil), fixture...)
			if include {
				recs = append(
					recs,
					engine.Recommendation{
						ID:               "c",
						ResourceID:       "old",
						Type:             "Delete",
						Status:           engine.RecommendationStatusDismissed,
						EstimatedSavings: 2,
					},
				)
			}
			return &engine.RecommendationsResult{Recommendations: recs}, nil
		}},
	)
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "dev")
	s := newRunningServer(t, Options{Session: session})
	for _, include := range []bool{false, true} {
		resp := overviewRequest(
			t,
			s,
			"POST",
			"/api/recommendations/query",
			fmt.Sprintf(`{"includeDismissed":%t,"sort":"savings"}`, include),
		)
		require.Equal(t, 200, resp.StatusCode)
		var page viewmodel.RecommendationPage
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&page))
		expected := append([]engine.Recommendation(nil), fixture...)
		if include {
			expected = append(
				expected,
				engine.Recommendation{
					ID:               "c",
					ResourceID:       "old",
					Type:             "Delete",
					Status:           engine.RecommendationStatusDismissed,
					EstimatedSavings: 2,
				},
			)
		}
		viewmodel.SortRecommendations(expected, viewmodel.SortBySavings)
		assert.Equal(t, expected, page.Items)
		assert.Equal(t, engine.BuildRecommendationSummary(expected), page.Summary)
	}
	resp := overviewRequest(t, s, "POST", "/api/recommendations/query", `{"filter":"DATABASE","sort":"resource"}`)
	var page viewmodel.RecommendationPage
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&page))
	require.Len(t, page.Items, 1)
	assert.Equal(t, "a", page.Items[0].ID)
}

func TestRecommendationsQueryAnomalyOverspend(t *testing.T) {
	t.Parallel()
	rightsize := engine.Recommendation{
		ID: "a", ResourceID: "server", Type: "RIGHTSIZE", EstimatedSavings: 50, Currency: "USD",
	}
	anomaly := engine.Recommendation{
		ID: "b", ResourceID: "server", Type: "RIGHTSIZE", Category: "RECOMMENDATION_CATEGORY_ANOMALY",
		EstimatedSavings: -120, Currency: "USD",
	}
	tests := []struct {
		name          string
		recs          []engine.Recommendation
		wantOverspend string
	}{
		{
			name:          "with an overspend anomaly",
			recs:          []engine.Recommendation{rightsize, anomaly},
			wantOverspend: "$120.00 USD",
		},
		{name: "without anomalies", recs: []engine.Recommendation{rightsize}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			session := NewSession(
				context.Background(),
				SessionOptions{Recommendations: func(context.Context, bool) (*engine.RecommendationsResult, error) {
					recs := append([]engine.Recommendation(nil), tt.recs...)
					return &engine.RecommendationsResult{Recommendations: recs}, nil
				}},
			)
			session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "dev")
			s := newRunningServer(t, Options{Session: session})
			resp := overviewRequest(t, s, "POST", "/api/recommendations/query", `{}`)
			require.Equal(t, http.StatusOK, resp.StatusCode)
			var raw map[string]json.RawMessage
			require.NoError(t, json.NewDecoder(resp.Body).Decode(&raw))
			var summary engine.RecommendationSummary
			require.NoError(t, json.Unmarshal(raw["summary"], &summary))

			assert.Equal(t, engine.BuildRecommendationSummary(tt.recs), summary)
			assert.JSONEq(t, `"$50.00 USD"`, string(raw["savingsDisplay"]))
			assert.Equal(t, map[string]float64{"RIGHTSIZE": 50}, summary.SavingsByAction)
			if tt.wantOverspend == "" {
				assert.NotContains(t, raw, "overspendDisplay")
				assert.NotContains(t, string(raw["summary"]), "total_anomaly_overspend")
				return
			}
			assert.InDelta(t, 120.0, summary.TotalAnomalyOverspend, 1e-9)
			assert.JSONEq(t, fmt.Sprintf("%q", tt.wantOverspend), string(raw["overspendDisplay"]))
		})
	}
}

func TestRecommendationDetailSignals(t *testing.T) {
	t.Parallel()
	risk, falsePositive, worth, priority, evidence := 0.1, 0.2, 0.8, 3.0, 0.4
	scores := &engine.RecommendationScores{
		Risk:                 &risk,
		FalsePositive:        &falsePositive,
		WorthActing:          &worth,
		Priority:             &priority,
		InsufficientEvidence: &evidence,
		DuplicateGroupID:     "group-1",
		NeedsReview:          true,
	}
	session := NewSession(
		context.Background(),
		SessionOptions{Recommendations: func(_ context.Context, include bool) (*engine.RecommendationsResult, error) {
			assert.True(t, include)
			return &engine.RecommendationsResult{
				Recommendations: []engine.Recommendation{
					{ID: "signal", ResourceID: "r", Type: "Resize", Scores: scores},
				},
			}, nil
		}},
	)
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "")
	s := newRunningServer(t, Options{Session: session})
	require.Equal(
		t,
		http.StatusOK,
		overviewRequest(t, s, "POST", "/api/recommendations/query", `{"includeDismissed":true}`).StatusCode,
	)
	resp := overviewRequest(t, s, "GET", "/api/recommendations/item?id=signal", "")
	require.Equal(t, 200, resp.StatusCode)
	var detail struct {
		Item engine.Recommendation `json:"item"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&detail))
	assert.Equal(t, scores, detail.Item.Scores)
	assert.Equal(t, 404, overviewRequest(t, s, "GET", "/api/recommendations/item?id=missing", "").StatusCode)
}

func newRecommendationServer(
	t *testing.T,
	fn func(context.Context, bool) (*engine.RecommendationsResult, error),
) *Server {
	t.Helper()
	session := NewSession(context.Background(), SessionOptions{Recommendations: fn})
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "")
	return newRunningServer(t, Options{Session: session})
}

func TestRecommendationItemDeclaredAt(t *testing.T) {
	t.Parallel()
	const urn = "urn:pulumi:dev::proj::aws:ec2/instance:Instance::web"
	located := &sourcepos.Location{File: "infra/web/index.ts", Line: 12, Column: 5}
	tests := []struct {
		name       string
		location   *sourcepos.Location
		unresolved bool
		want       map[string]any
	}{
		{
			name:     "located",
			location: located,
			want:     map[string]any{"declaredAt": "infra/web/index.ts:12"},
		},
		{
			name: "no recorded location",
			want: map[string]any{"declaredAtNote": viewmodel.DeclaredAtUnrecorded},
		},
		{
			name:       "no project directory",
			unresolved: true,
			want:       map[string]any{"declaredAtNote": viewmodel.DeclaredAtUnavailable},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			session := NewSession(
				context.Background(),
				SessionOptions{Recommendations: func(context.Context, bool) (*engine.RecommendationsResult, error) {
					return &engine.RecommendationsResult{Recommendations: []engine.Recommendation{
						{ID: "rec", ResourceID: "i-123", Type: "Resize", URN: urn, Location: tt.location},
					}}, nil
				}},
			)
			session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "")
			session.SetLocationsUnresolved(tt.unresolved)
			s := newRunningServer(t, Options{Session: session})

			resp := overviewRequest(t, s, "GET", "/api/recommendations/item?id=rec", "")
			require.Equal(t, http.StatusOK, resp.StatusCode)
			var body struct {
				Item           engine.Recommendation `json:"item"`
				DeclaredAt     *string               `json:"declaredAt"`
				DeclaredAtNote *string               `json:"declaredAtNote"`
			}
			require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
			assert.Equal(t, urn, body.Item.URN)
			assert.Equal(t, tt.location, body.Item.Location)
			got := map[string]any{}
			if body.DeclaredAt != nil {
				got["declaredAt"] = *body.DeclaredAt
			}
			if body.DeclaredAtNote != nil {
				got["declaredAtNote"] = *body.DeclaredAtNote
			}
			assert.Equal(t, tt.want, got, "exactly one of declaredAt and declaredAtNote is sent")
		})
	}
}

func TestRecommendationItemFallsBackWhenNoQueryRan(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	s := newRecommendationServer(t, func(context.Context, bool) (*engine.RecommendationsResult, error) {
		calls.Add(1)
		return &engine.RecommendationsResult{Recommendations: []engine.Recommendation{
			{ID: "a", ResourceID: "r1", Type: "Resize"},
		}}, nil
	})
	assert.Equal(t, 200, overviewRequest(t, s, "GET", "/api/recommendations/item?id=a", "").StatusCode)
	assert.Equal(t, 200, overviewRequest(t, s, "GET", "/api/recommendations/item?id=a", "").StatusCode)
	assert.Equal(t, int32(1), calls.Load())
	assert.Equal(t, 404, overviewRequest(t, s, "GET", "/api/recommendations/item?id=missing", "").StatusCode)
}

func TestRecommendationItemUnstableIDsAndDismissal(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	s := newRecommendationServer(t, func(_ context.Context, include bool) (*engine.RecommendationsResult, error) {
		n := calls.Add(1)
		recs := []engine.Recommendation{
			{ID: fmt.Sprintf("fresh-%d-a", n), ResourceID: "r1", Type: "Resize", Description: "first"},
		}
		if include {
			recs = append(recs, engine.Recommendation{
				ID: "gone", ResourceID: "r2", Type: "Delete", Status: engine.RecommendationStatusDismissed,
			})
		}
		return &engine.RecommendationsResult{Recommendations: recs}, nil
	})
	var page viewmodel.RecommendationPage
	resp := overviewRequest(t, s, "POST", "/api/recommendations/query", `{}`)
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&page))
	require.Len(t, page.Items, 1)
	key := viewmodel.RecommendationDetailKey(page.Items[0])

	for range 2 {
		resp = overviewRequest(t, s, "GET", "/api/recommendations/item?id=stale&key="+url.QueryEscape(key), "")
		require.Equal(t, 200, resp.StatusCode)
	}
	assert.Equal(t, int32(1), calls.Load())

	assert.Equal(t, 404, overviewRequest(t, s, "GET", "/api/recommendations/item?id=gone", "").StatusCode)

	resp = overviewRequest(t, s, "POST", "/api/recommendations/query", `{"includeDismissed":true}`)
	require.Equal(t, 200, resp.StatusCode)
	resp = overviewRequest(t, s, "GET", "/api/recommendations/item?id=gone", "")
	require.Equal(t, 200, resp.StatusCode)
	var detail struct {
		Item engine.Recommendation `json:"item"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&detail))
	assert.Equal(t, engine.RecommendationStatusDismissed, detail.Item.Status)

	require.Equal(t, 200, overviewRequest(t, s, "POST", "/api/recommendations/query", `{}`).StatusCode)
	assert.Equal(t, 404, overviewRequest(t, s, "GET", "/api/recommendations/item?id=gone", "").StatusCode)
}

func TestReadOnlyAPIFailureContracts(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name               string
		opts               SessionOptions
		ready              bool
		closed             bool
		method, path, body string
		want               int
	}{
		{name: "actual invalid json", method: "POST", path: "/api/cost/actual/query", body: "{", want: 400},
		{name: "actual detail id", method: "GET", path: "/api/cost/actual/resource", want: 400},
		{name: "rec detail id", method: "GET", path: "/api/recommendations/item", want: 400},
		{name: "actual detail not ready", method: "GET", path: "/api/cost/actual/resource?id=x", want: 503},
		{name: "rec detail not ready", method: "GET", path: "/api/recommendations/item?id=x", want: 503},
	}
	failActual := func(context.Context, string, map[string]string, bool) (*engine.CostResultWithErrors, error) {
		return nil, errors.New("password=private-source-error")
	}
	failRecs := func(context.Context, bool) (*engine.RecommendationsResult, error) {
		return nil, errors.New("password=private-source-error")
	}
	for _, route := range []struct{ method, path, body string }{
		{"POST", "/api/cost/actual/query", "{}"}, {"GET", "/api/cost/actual/resource?id=x", ""}, {"POST", "/api/recommendations/query", "{}"}, {"GET", "/api/recommendations/item?id=x", ""},
	} {
		opts := SessionOptions{ActualCosts: failActual, Recommendations: failRecs}
		errWant := http.StatusBadGateway
		if route.path == "/api/recommendations/item?id=x" {
			errWant = http.StatusBadGateway
		}
		cases = append(cases, struct {
			name               string
			opts               SessionOptions
			ready              bool
			closed             bool
			method, path, body string
			want               int
		}{name: route.path + " error", opts: opts, ready: true, method: route.method, path: route.path, body: route.body, want: errWant}, struct {
			name               string
			opts               SessionOptions
			ready              bool
			closed             bool
			method, path, body string
			want               int
		}{name: route.path + " loading", opts: opts, method: route.method, path: route.path, body: route.body, want: 503}, struct {
			name               string
			opts               SessionOptions
			ready              bool
			closed             bool
			method, path, body string
			want               int
		}{name: route.path + " closed", opts: opts, ready: true, closed: true, method: route.method, path: route.path, body: route.body, want: 503})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			session := NewSession(context.Background(), tc.opts)
			if tc.ready {
				session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "")
			}
			if tc.closed {
				session.Close()
			}
			s := newRunningServer(t, Options{Session: session})
			resp := overviewRequest(t, s, tc.method, tc.path, tc.body)
			assert.Equal(t, tc.want, resp.StatusCode)
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			assert.NotContains(t, string(body), "private-source-error")
		})
	}
}

func TestReadOnlyQueriesJoinSessionShutdown(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	stopped := make(chan struct{})
	session := NewSession(
		context.Background(),
		SessionOptions{Recommendations: func(ctx context.Context, _ bool) (*engine.RecommendationsResult, error) {
			close(started)
			<-ctx.Done()
			close(stopped)
			return nil, ctx.Err()
		}},
	)
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "")
	s := newRunningServer(t, Options{Session: session})
	done := make(chan struct{})
	go func() {
		defer close(done)
		req := httptest.NewRequest(http.MethodPost, s.BaseURL()+"/api/recommendations/query", strings.NewReader("{}"))
		rec := httptest.NewRecorder()
		s.handleRecommendationsQuery(rec, req)
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		require.FailNow(t, "query did not start")
	}
	session.Close()
	select {
	case <-stopped:
	default:
		require.FailNow(t, "session closed before query was joined")
	}
	<-done
}

func TestRecommendationDetailDisambiguatesIDlessActions(t *testing.T) {
	t.Parallel()
	fixture := []engine.Recommendation{
		{ResourceID: "server", Type: "Resize", Description: "Resize to small", EstimatedSavings: 3},
		{ResourceID: "server", Type: "Delete", Description: "Delete unused", EstimatedSavings: 8},
	}
	session := NewSession(
		context.Background(),
		SessionOptions{Recommendations: func(context.Context, bool) (*engine.RecommendationsResult, error) {
			return &engine.RecommendationsResult{Recommendations: fixture}, nil
		}},
	)
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "")
	s := newRunningServer(t, Options{Session: session})
	require.Equal(t, http.StatusOK, overviewRequest(t, s, "POST", "/api/recommendations/query", "{}").StatusCode)
	resp := overviewRequest(
		t,
		s,
		"GET",
		"/api/recommendations/item?id=server&type=Delete&description=Delete%20unused",
		"",
	)
	require.Equal(t, 200, resp.StatusCode)
	var detail struct {
		Item engine.Recommendation `json:"item"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&detail))
	assert.Equal(t, "Delete", detail.Item.Type)
	assert.InDelta(t, 8.0, detail.Item.EstimatedSavings, 1e-9)
}

func TestRecommendationDetailKeysAndActionSort(t *testing.T) {
	t.Parallel()
	fixture := []engine.Recommendation{
		{ResourceID: "r", Type: "Resize", Description: "resize"},
		{ResourceID: "r", Type: "Delete", Description: "delete"},
	}
	session := NewSession(
		context.Background(),
		SessionOptions{Recommendations: func(context.Context, bool) (*engine.RecommendationsResult, error) {
			return &engine.RecommendationsResult{Recommendations: fixture}, nil
		}},
	)
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "")
	s := newRunningServer(t, Options{Session: session})
	resp := overviewRequest(t, s, "POST", "/api/recommendations/query", `{"sort":"action"}`)
	require.Equal(t, 200, resp.StatusCode)
	var page viewmodel.RecommendationPage
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&page))
	require.Len(t, page.ItemKeys, 2)
	assert.NotEqual(t, page.ItemKeys[0], page.ItemKeys[1])
	resp = overviewRequest(t, s, "GET", "/api/recommendations/item?id=r&key="+page.ItemKeys[0], "")
	require.Equal(t, 200, resp.StatusCode)
	var detail struct {
		Item engine.Recommendation `json:"item"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&detail))
	assert.Equal(t, "Delete", detail.Item.Type)
	assert.Equal(
		t,
		404,
		overviewRequest(t, s, "GET", "/api/recommendations/item?id=r&type=Delete&description=wrong", "").StatusCode,
	)
}

func TestRecommendationDetailSurvivesUnstablePluginIDs(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	session := NewSession(
		context.Background(),
		SessionOptions{Recommendations: func(_ context.Context, _ bool) (*engine.RecommendationsResult, error) {
			n := calls.Add(1)
			items := []engine.Recommendation{
				{
					ID:               fmt.Sprintf("resize-%d", n),
					ResourceID:       "db",
					Type:             "Resize",
					Description:      "smaller",
					EstimatedSavings: 3,
				},
				{
					ID:               fmt.Sprintf("delete-%d", n),
					ResourceID:       "db",
					Type:             "Delete",
					Description:      "unused",
					EstimatedSavings: 8,
				},
			}
			if n > 1 {
				items = items[1:]
			}
			return &engine.RecommendationsResult{Recommendations: items}, nil
		}},
	)
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "")
	s := newRunningServer(t, Options{Session: session})

	resp := overviewRequest(t, s, "POST", "/api/recommendations/query", "{}")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var page viewmodel.RecommendationPage
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&page))
	require.Len(t, page.Items, 2)
	assert.Equal(t, int32(1), calls.Load())

	opened := map[string]engine.Recommendation{}
	for _, item := range page.Items {
		path := "/api/recommendations/item?id=" + url.QueryEscape(item.ID) + "&key=" + url.QueryEscape(item.ID)
		resp = overviewRequest(t, s, "GET", path, "")
		require.Equal(t, http.StatusOK, resp.StatusCode, item.ID)
		var detail struct {
			Item engine.Recommendation `json:"item"`
		}
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&detail))
		assert.Equal(t, item.ID, detail.Item.ID)
		assert.Equal(t, item.Description, detail.Item.Description)
		assert.Equal(t, item.ResourceID, detail.Item.ResourceID)
		opened[item.Description] = detail.Item
	}
	assert.Equal(t, int32(1), calls.Load(), "detail must not refetch")
	require.Contains(t, opened, "smaller")
	require.Contains(t, opened, "unused")
	assert.NotEqual(t, opened["smaller"].ID, opened["unused"].ID)
	assert.Equal(
		t,
		http.StatusNotFound,
		overviewRequest(t, s, "GET", "/api/recommendations/item?id=missing", "").StatusCode,
	)

	resp = overviewRequest(t, s, "POST", "/api/recommendations/query", "{}")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var refreshed viewmodel.RecommendationPage
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&refreshed))
	require.Len(t, refreshed.Items, 1)
	assert.Equal(t, "unused", refreshed.Items[0].Description)
	assert.NotEqual(t, opened["unused"].ID, refreshed.Items[0].ID)

	assert.Equal(
		t,
		http.StatusNotFound,
		overviewRequest(
			t,
			s,
			"GET",
			"/api/recommendations/item?id="+url.QueryEscape(opened["smaller"].ID),
			"",
		).StatusCode,
	)
	resp = overviewRequest(
		t,
		s,
		"GET",
		"/api/recommendations/item?id="+url.QueryEscape(
			refreshed.Items[0].ID,
		)+"&key="+url.QueryEscape(
			refreshed.Items[0].ID,
		),
		"",
	)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var survivor struct {
		Item engine.Recommendation `json:"item"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&survivor))
	assert.Equal(t, "unused", survivor.Item.Description)
	assert.Equal(t, refreshed.Items[0].ID, survivor.Item.ID)
	assert.NotEqual(t, "smaller", survivor.Item.Description)
}

func TestRecommendationPartialErrorsRemainVisibleAndSafe(t *testing.T) {
	t.Parallel()
	session := NewSession(
		context.Background(),
		SessionOptions{Recommendations: func(context.Context, bool) (*engine.RecommendationsResult, error) {
			return &engine.RecommendationsResult{
				Recommendations: []engine.Recommendation{{ID: "healthy", Type: "Resize"}},
				Errors:          []engine.RecommendationError{{PluginName: "failed", Error: "secret-password-value"}},
			}, nil
		}},
	)
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "")
	s := newRunningServer(t, Options{Session: session})
	resp := overviewRequest(t, s, "POST", "/api/recommendations/query", "{}")
	require.Equal(t, 200, resp.StatusCode)
	var page struct {
		Items  []engine.Recommendation      `json:"items"`
		Errors []engine.RecommendationError `json:"errors"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&page))
	assert.Len(t, page.Items, 1)
	require.Len(t, page.Errors, 1)
	assert.Equal(t, "failed", page.Errors[0].PluginName)
	assert.Equal(t, "Recommendation data unavailable", page.Errors[0].Error)
}

type blockedJSONWriter struct {
	*httptest.ResponseRecorder

	entered chan struct{}
	release chan struct{}
}

func (w *blockedJSONWriter) Write(data []byte) (int, error) {
	close(w.entered)
	<-w.release
	return w.ResponseRecorder.Write(data)
}

func TestReadOnlyShutdownDoesNotWaitForSlowResponseWriter(t *testing.T) {
	t.Parallel()
	session := NewSession(
		context.Background(),
		SessionOptions{Recommendations: func(context.Context, bool) (*engine.RecommendationsResult, error) {
			return &engine.RecommendationsResult{
				Recommendations: []engine.Recommendation{{ID: "ready", Type: "Resize"}},
			}, nil
		}},
	)
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "")
	s := newRunningServer(t, Options{Session: session})
	writer := &blockedJSONWriter{
		ResponseRecorder: httptest.NewRecorder(),
		entered:          make(chan struct{}),
		release:          make(chan struct{}),
	}
	returned := make(chan struct{})
	go func() {
		defer close(returned)
		s.handleRecommendationsQuery(
			writer,
			httptest.NewRequest(http.MethodPost, s.BaseURL()+"/api/recommendations/query", strings.NewReader("{}")),
		)
	}()
	<-writer.entered
	closed := make(chan struct{})
	go func() { session.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(time.Second):
		assert.Fail(t, "session shutdown waited for a slow socket write")
	}
	close(writer.release)
	<-returned
	<-closed
}

func TestRecommendationItemFallbackDoesNotReplaceALaterQuery(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	s := newRecommendationServer(t, func(context.Context, bool) (*engine.RecommendationsResult, error) {
		if calls.Add(1) == 1 {
			close(started)
			<-release
			return &engine.RecommendationsResult{
				Recommendations: []engine.Recommendation{{ID: "old", Type: "Resize"}},
			}, nil
		}
		return &engine.RecommendationsResult{Recommendations: []engine.Recommendation{{ID: "new", Type: "Resize"}}}, nil
	})
	detail := make(chan int, 1)
	go func() {
		req, err := http.NewRequest(http.MethodGet, s.BaseURL()+"/api/recommendations/item?id=old", nil)
		if err != nil {
			detail <- 0
			return
		}
		req.AddCookie(&http.Cookie{Name: s.cookieName(), Value: s.token})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			detail <- 0
			return
		}
		_ = resp.Body.Close()
		detail <- resp.StatusCode
	}()
	<-started
	require.Equal(t, 200, overviewRequest(t, s, "POST", "/api/recommendations/query", `{}`).StatusCode)
	close(release)
	assert.Equal(t, 404, <-detail)
	assert.Equal(t, 200, overviewRequest(t, s, "GET", "/api/recommendations/item?id=new", "").StatusCode)
}

func TestReadOnlyShutdownDoesNotWaitForSlowErrorWriter(t *testing.T) {
	t.Parallel()
	for name, fn := range map[string]func(context.Context, bool) (*engine.RecommendationsResult, error){
		"error": func(context.Context, bool) (*engine.RecommendationsResult, error) {
			return nil, errors.New("plugin down")
		},
		"nil result": func(context.Context, bool) (*engine.RecommendationsResult, error) { return nil, nil }, //nolint:nilnil // a nil result is the case under test
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			session := NewSession(context.Background(), SessionOptions{Recommendations: fn})
			session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "")
			s := newRunningServer(t, Options{Session: session})
			writer := &blockedJSONWriter{
				ResponseRecorder: httptest.NewRecorder(),
				entered:          make(chan struct{}),
				release:          make(chan struct{}),
			}
			returned := make(chan struct{})
			go func() {
				defer close(returned)
				s.handleRecommendationsQuery(
					writer,
					httptest.NewRequest(
						http.MethodPost,
						s.BaseURL()+"/api/recommendations/query",
						strings.NewReader("{}"),
					),
				)
			}()
			<-writer.entered
			closed := make(chan struct{})
			go func() { session.Close(); close(closed) }()
			select {
			case <-closed:
			case <-time.After(time.Second):
				assert.Fail(t, "session shutdown waited for a slow error write")
			}
			close(writer.release)
			<-returned
			<-closed
		})
	}
}

func TestRecommendationHistoryShutdownDoesNotWaitForSlowResponseWriter(t *testing.T) {
	t.Parallel()
	s := newHistoryServer(
		t,
		[]engine.Recommendation{{ID: "rec-1", Type: "Resize"}},
		func(context.Context, string) ([]config.LifecycleEvent, []string, error) {
			return []config.LifecycleEvent{{Action: config.ActionDismissed}}, nil, nil
		},
	)
	writer := &blockedJSONWriter{
		ResponseRecorder: httptest.NewRecorder(),
		entered:          make(chan struct{}),
		release:          make(chan struct{}),
	}
	returned := make(chan struct{})
	go func() {
		defer close(returned)
		s.handleRecommendationHistory(
			writer,
			httptest.NewRequest(http.MethodGet, s.BaseURL()+"/api/recommendations/history?id=rec-1", nil),
		)
	}()
	<-writer.entered
	closed := make(chan struct{})
	go func() { s.session.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(time.Second):
		assert.Fail(t, "session shutdown waited for a slow history write")
	}
	close(writer.release)
	<-returned
	<-closed
	assert.Equal(t, http.StatusOK, writer.Code)
}

func TestRecommendationHistoryHTTP(t *testing.T) {
	t.Parallel()
	when := time.Date(2026, time.January, 2, 15, 4, 5, 0, time.UTC)
	events := []config.LifecycleEvent{
		{
			Action:       config.ActionDismissed,
			Reason:       "password rotation note",
			CustomReason: "see the token procedure",
			Actor:        "ada",
			Timestamp:    when,
		},
		{
			Action:    config.ActionSnoozed,
			Reason:    "later",
			Timestamp: when.Add(time.Hour),
		},
	}
	listed := []engine.Recommendation{{ID: "rec-1", ResourceID: "database", Type: "Resize"}}

	t.Run("missing id", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		s := newHistoryServer(t, listed, func(context.Context, string) ([]config.LifecycleEvent, []string, error) {
			calls.Add(1)
			return []config.LifecycleEvent{}, []string{}, nil
		})
		resp := overviewRequest(t, s, http.MethodGet, "/api/recommendations/history", "")
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		assert.Zero(t, calls.Load())
	})

	t.Run("unknown id does not call history", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		s := newHistoryServer(t, listed, func(context.Context, string) ([]config.LifecycleEvent, []string, error) {
			calls.Add(1)
			return events, nil, nil
		})
		resp := overviewRequest(t, s, http.MethodPost, "/api/recommendations/query", `{}`)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		resp = overviewRequest(t, s, http.MethodGet, "/api/recommendations/history?id=missing", "")
		assert.Equal(t, http.StatusNotFound, resp.StatusCode)
		assert.Zero(t, calls.Load())
	})

	t.Run("not ready", func(t *testing.T) {
		t.Parallel()
		session := NewSession(context.Background(), SessionOptions{
			Recommendations: func(context.Context, bool) (*engine.RecommendationsResult, error) {
				return &engine.RecommendationsResult{Recommendations: listed}, nil
			},
		})
		session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "")
		s := newRunningServer(t, Options{Session: session})
		resp := overviewRequest(t, s, http.MethodGet, "/api/recommendations/history?id=rec-1", "")
		assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	})

	t.Run("matches command events and keeps free text", func(t *testing.T) {
		t.Parallel()
		s := newHistoryServer(t, listed, func(_ context.Context, id string) ([]config.LifecycleEvent, []string, error) {
			assert.Equal(t, "rec-1", id)
			return events, nil, nil
		})
		resp := overviewRequest(t, s, http.MethodGet, "/api/recommendations/history?id=rec-1", "")
		require.Equal(t, http.StatusOK, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		var decoded recommendationHistoryResponse
		require.NoError(t, json.Unmarshal(body, &decoded))
		assert.Equal(t, events, decoded.Events)
		assert.Equal(t, "rec-1", decoded.RecommendationID)
		assert.Equal(t, 2, decoded.EventCount)
		assert.Empty(t, decoded.Warnings)
		assert.Contains(t, string(body), "password rotation note")
		assert.Contains(t, string(body), "see the token procedure")
		assert.Contains(t, string(body), "ada")
		assert.NotContains(t, string(body), `"password"`)
	})

	t.Run("plugin warning keeps events", func(t *testing.T) {
		t.Parallel()
		s := newHistoryServer(t, listed, func(context.Context, string) ([]config.LifecycleEvent, []string, error) {
			return events[:1], []string{"aws: recommendation history unavailable"}, nil
		})
		resp := overviewRequest(t, s, http.MethodGet, "/api/recommendations/history?id=rec-1", "")
		require.Equal(t, http.StatusOK, resp.StatusCode)
		var decoded recommendationHistoryResponse
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&decoded))
		assert.Equal(t, events[:1], decoded.Events)
		assert.Equal(t, []string{"aws: recommendation history unavailable"}, decoded.Warnings)
		assert.NotContains(t, decoded.Warnings[0], "history backend down")
	})

	t.Run("lookup error hides the go error", func(t *testing.T) {
		t.Parallel()
		s := newHistoryServer(t, listed, func(context.Context, string) ([]config.LifecycleEvent, []string, error) {
			return nil, nil, errors.New("dismissal state file is corrupted; remove or fix /tmp/secret-path")
		})
		resp := overviewRequest(t, s, http.MethodGet, "/api/recommendations/history?id=rec-1", "")
		require.Equal(t, http.StatusBadGateway, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Contains(t, string(body), "history_unavailable")
		assert.NotContains(t, string(body), "secret-path")
		assert.NotContains(t, string(body), "events")
	})

	t.Run("loads the list once when none is cached", func(t *testing.T) {
		t.Parallel()
		var lists atomic.Int32
		var looked atomic.Int32
		session := NewSession(context.Background(), SessionOptions{
			Recommendations: func(context.Context, bool) (*engine.RecommendationsResult, error) {
				lists.Add(1)
				return &engine.RecommendationsResult{Recommendations: listed}, nil
			},
			RecommendationHistory: func(context.Context, string) ([]config.LifecycleEvent, []string, error) {
				looked.Add(1)
				return []config.LifecycleEvent{}, nil, nil
			},
		})
		session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "")
		s := newRunningServer(t, Options{Session: session})
		resp := overviewRequest(t, s, http.MethodGet, "/api/recommendations/history?id=rec-1", "")
		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, int32(1), lists.Load())
		assert.Equal(t, int32(1), looked.Load())
	})
}

func TestRecommendationHistoryRedactsCredentialKeys(t *testing.T) {
	t.Parallel()
	body, err := RedactJSON(map[string]any{
		"events": []any{map[string]any{
			"reason":   "ok",
			"actor":    "ada",
			"password": "hunter2",
		}},
	})
	require.NoError(t, err)
	assert.Contains(t, string(body), "ada")
	assert.Contains(t, string(body), "ok")
	assert.NotContains(t, string(body), "hunter2")
	assert.NotContains(t, string(body), "password")
}

func newHistoryServer(
	t *testing.T,
	recs []engine.Recommendation,
	history func(context.Context, string) ([]config.LifecycleEvent, []string, error),
) *Server {
	t.Helper()
	session := NewSession(context.Background(), SessionOptions{
		Recommendations: func(context.Context, bool) (*engine.RecommendationsResult, error) {
			return &engine.RecommendationsResult{Recommendations: append([]engine.Recommendation(nil), recs...)}, nil
		},
		RecommendationHistory: history,
	})
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "")
	return newRunningServer(t, Options{Session: session})
}
