package webui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/greenops"
	"github.com/rshade/finfocus/internal/viewmodel"
)

func TestActualQueryValidation(t *testing.T) {
	t.Parallel()
	s := newRunningServer(t, Options{Session: NewSession(context.Background(), SessionOptions{})})
	for _, body := range []string{`{"groupBy":"bad"}`, `{"tag":"broken"}`, `{"tag":"=prod"}`, `{"tag":"env="}`, `{"tag":"env=prod=bad"}`, `{"sort":"bad"}`, `{"page":-1}`, `{"basis":"nope"}`} {
		assert.Equal(t, http.StatusBadRequest, overviewRequest(t, s, "POST", "/api/cost/actual/query", body).StatusCode)
	}
	assert.Equal(
		t,
		http.StatusServiceUnavailable,
		overviewRequest(t, s, "POST", "/api/cost/actual/query", `{}`).StatusCode,
	)
}

func TestActualQueryBasis(t *testing.T) {
	t.Parallel()

	row := engine.CostResult{
		ResourceID: "web", ResourceType: "aws:ec2:Instance", Currency: "USD", TotalCost: 3.26,
		BilledCost: 2.75, CalculatedCost: 0.52, BilledThrough: "2026-12-14",
	}
	cases := []struct {
		name    string
		method  string
		target  string
		body    string
		want    bool
		status  int
		called  bool
		warning bool
	}{
		{
			name:    "empty query is calculated",
			method:  "POST",
			target:  "/api/cost/actual/query",
			body:    `{}`,
			status:  http.StatusOK,
			called:  true,
			warning: true,
		},
		{
			name:    "calculated",
			method:  "POST",
			target:  "/api/cost/actual/query",
			body:    `{"basis":"calculated"}`,
			status:  http.StatusOK,
			called:  true,
			warning: true,
		},
		{
			name:    "list",
			method:  "POST",
			target:  "/api/cost/actual/query",
			body:    `{"basis":"list"}`,
			status:  http.StatusOK,
			called:  true,
			warning: true,
		},
		{
			name:    "billed",
			method:  "POST",
			target:  "/api/cost/actual/query",
			body:    `{"basis":"billed"}`,
			want:    true,
			status:  http.StatusOK,
			called:  true,
			warning: true,
		},
		{
			name:   "unknown basis",
			method: "POST",
			target: "/api/cost/actual/query",
			body:   `{"basis":"nope"}`,
			status: http.StatusBadRequest,
		},
		{
			name:   "resource billed",
			method: "GET",
			target: "/api/cost/actual/resource?id=web&basis=billed",
			want:   true,
			status: http.StatusOK,
			called: true,
		},
		{
			name:   "resource calculated",
			method: "GET",
			target: "/api/cost/actual/resource?id=web&basis=calculated",
			status: http.StatusOK,
			called: true,
		},
		{
			name:   "resource list",
			method: "GET",
			target: "/api/cost/actual/resource?id=web&basis=list",
			status: http.StatusOK,
			called: true,
		},
		{
			name:   "resource unknown",
			method: "GET",
			target: "/api/cost/actual/resource?id=web&basis=nope",
			status: http.StatusBadRequest,
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var got bool
			var called bool
			session := NewSession(context.Background(), SessionOptions{
				ActualCosts: func(_ context.Context, _ string, _ map[string]string, billedOnly bool) (*engine.CostResultWithErrors, error) {
					called = true
					got = billedOnly
					return &engine.CostResultWithErrors{Results: []engine.CostResult{row}}, nil
				},
			})
			session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "dev")
			s := newRunningServer(t, Options{Session: session})
			resp := overviewRequest(t, s, tt.method, tt.target, tt.body)
			assert.Equal(t, tt.status, resp.StatusCode)
			assert.Equal(t, tt.called, called)
			if !tt.called {
				return
			}
			assert.Equal(t, tt.want, got)
			if tt.method == "GET" {
				var detail viewmodel.ActualCostDetail
				require.NoError(t, json.NewDecoder(resp.Body).Decode(&detail))
				assert.Equal(t, "$2.75 USD", detail.BilledDisplay)
				assert.Equal(t, "$0.52 USD", detail.CalculatedDisplay)
				assert.Equal(t, "2026-12-14", detail.BilledThrough)
				assert.Contains(t, detail.CalculatedNote, "calculated, not a bill")
				return
			}
			if !tt.warning {
				return
			}
			var page viewmodel.ActualCostPage
			require.NoError(t, json.NewDecoder(resp.Body).Decode(&page))
			assert.Equal(t, []string{engine.ActualCostWarning("2026-12-14")}, page.Warnings)
		})
	}
}

func TestActualQueryParity(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	fixture := []engine.CostResult{
		{
			ResourceID:      "a",
			ResourceType:    "aws:ec2:Instance",
			TotalCost:       12,
			Monthly:         12,
			Currency:        "USD",
			StartDate:       start,
			EndDate:         start.AddDate(0, 0, 2),
			DailyCosts:      []float64{5, 7},
			Breakdown:       map[string]float64{"compute": 12},
			Sustainability:  map[string]engine.SustainabilityMetric{"carbon_footprint": {Value: 1000, Unit: "g"}},
			Recommendations: []engine.Recommendation{{ID: "rec", Type: "Resize"}},
		},
	}
	for _, group := range []string{"", "resource", "type", "provider", "daily", "monthly", "date"} {
		t.Run(group, func(t *testing.T) {
			t.Parallel()
			session := NewSession(
				context.Background(),
				SessionOptions{
					ActualCosts: func(_ context.Context, got string, tags map[string]string, _ bool) (*engine.CostResultWithErrors, error) {
						assert.Equal(t, group, got)
						assert.Equal(t, map[string]string{"env": "prod"}, tags)
						return &engine.CostResultWithErrors{Results: fixture}, nil
					},
				},
			)
			session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "dev")
			s := newRunningServer(t, Options{Session: session})
			resp := overviewRequest(
				t,
				s,
				"POST",
				"/api/cost/actual/query",
				fmt.Sprintf(`{"groupBy":%q,"tag":"env=prod"}`, group),
			)
			require.Equal(t, 200, resp.StatusCode)
			var page struct {
				Results json.RawMessage             `json:"results"`
				Summary viewmodel.ActualCostSummary `json:"summary"`
				Carbon  greenops.CarbonInput        `json:"carbon"`
			}
			require.NoError(t, json.NewDecoder(resp.Body).Decode(&page))
			if engine.GroupBy(group).IsTimeBasedGrouping() {
				want, err := engine.CreateCrossProviderAggregation(fixture, engine.GroupBy(group))
				require.NoError(t, err)
				var got []engine.CrossProviderAggregation
				require.NoError(t, json.Unmarshal(page.Results, &got))
				assert.ElementsMatch(t, want, got, "canonical aggregation values are unchanged")
				viewmodel.SortTimeAggregations(want, viewmodel.SortByCost)
				assert.Equal(t, want, got, "display follows the requested cost order")
			} else {
				var got []engine.CostResult
				require.NoError(t, json.Unmarshal(page.Results, &got))
				assert.Equal(t, engine.New(nil, nil).GroupResults(fixture, engine.GroupBy(group)), got)
			}
			wantCarbon, _ := engine.AggregateSustainability(context.Background(), fixture)
			assert.Equal(t, wantCarbon, page.Carbon)
			assert.Equal(t, wantCarbon, page.Summary.Carbon)
			assert.Equal(t, engine.AggregateResults(fixture).Summary, page.Summary.CostSummary)
		})
	}
}

func TestActualDailyQueryKeepsStateEstimate(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	fixture := []engine.CostResult{
		{
			ResourceID:   "i-billed",
			ResourceType: "aws:ec2:Instance",
			Currency:     "USD",
			TotalCost:    10,
			DailyCosts:   []float64{10},
			StartDate:    start,
			EndDate:      start.AddDate(0, 0, 1),
		},
		{
			ResourceID:   "i-estimated",
			ResourceType: "aws:ec2:Instance",
			Currency:     "USD",
			TotalCost:    57.60,
			StartDate:    start,
			EndDate:      start.AddDate(0, 0, 1),
		},
	}
	session := NewSession(context.Background(), SessionOptions{
		ActualCosts: func(context.Context, string, map[string]string, bool) (*engine.CostResultWithErrors, error) {
			return &engine.CostResultWithErrors{Results: fixture}, nil
		},
	})
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "dev")
	s := newRunningServer(t, Options{Session: session})

	daily := overviewRequest(t, s, "POST", "/api/cost/actual/query", `{"groupBy":"daily"}`)
	require.Equal(t, http.StatusOK, daily.StatusCode)
	var dailyPage viewmodel.ActualCostPage
	require.NoError(t, json.NewDecoder(daily.Body).Decode(&dailyPage))
	assert.Equal(t, "$67.60 USD", dailyPage.TotalDisplay)
	require.Len(t, dailyPage.Rows, 1)
	assert.Equal(t, "$67.60 USD", dailyPage.Rows[0].Cost)
	require.Len(t, dailyPage.SummaryDisplay.Providers, 1)
	assert.Equal(t, "aws", dailyPage.SummaryDisplay.Providers[0].Name)
	var periods []engine.CrossProviderAggregation
	require.NoError(t, json.Unmarshal(mustResults(t, dailyPage), &periods))
	require.Len(t, periods, 1)
	assert.InDelta(t, 67.60, periods[0].Providers["aws"], 1e-9)
	assert.NotContains(t, periods[0].Providers, "2026-09-01")

	byType := overviewRequest(t, s, "POST", "/api/cost/actual/query", `{"groupBy":"type"}`)
	require.Equal(t, http.StatusOK, byType.StatusCode)
	var typePage viewmodel.ActualCostPage
	require.NoError(t, json.NewDecoder(byType.Body).Decode(&typePage))
	assert.Equal(t, "$67.60 USD", typePage.TotalDisplay)
	require.Len(t, typePage.Rows, 1)
	assert.Equal(t, "aggregated-2-resources", typePage.Rows[0].ID)
	assert.Equal(t, 2, typePage.SummaryDisplay.ResourceCount)
	detail := overviewRequest(
		t, s, "GET", "/api/cost/actual/resource?id=aggregated-2-resources&groupBy=type", "",
	)
	require.Equal(t, http.StatusOK, detail.StatusCode)
}

func TestActualGroupedDetailUsesListingFilter(t *testing.T) {
	t.Parallel()

	session := NewSession(context.Background(), SessionOptions{
		ActualCosts: func(context.Context, string, map[string]string, bool) (*engine.CostResultWithErrors, error) {
			return &engine.CostResultWithErrors{Results: []engine.CostResult{
				{ResourceID: "i-web-1", ResourceType: "aws:ec2:Instance", Currency: "USD", TotalCost: 10},
				{ResourceID: "i-web-2", ResourceType: "aws:ec2:Instance", Currency: "USD", TotalCost: 20},
				{ResourceID: "i-other", ResourceType: "aws:ec2:Instance", Currency: "USD", TotalCost: 30},
			}}, nil
		},
	})
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "dev")
	s := newRunningServer(t, Options{Session: session})

	listed := overviewRequest(t, s, "POST", "/api/cost/actual/query", `{"groupBy":"type","filter":"web"}`)
	require.Equal(t, http.StatusOK, listed.StatusCode)
	var page viewmodel.ActualCostPage
	require.NoError(t, json.NewDecoder(listed.Body).Decode(&page))
	require.Len(t, page.Rows, 1)
	assert.Equal(t, "aggregated-2-resources", page.Rows[0].ID)

	missing := overviewRequest(
		t, s, "GET", "/api/cost/actual/resource?id=aggregated-2-resources&groupBy=type", "",
	)
	assert.Equal(t, http.StatusNotFound, missing.StatusCode)

	detail := overviewRequest(
		t, s, "GET",
		"/api/cost/actual/resource?id=aggregated-2-resources&groupBy=type&filter=web",
		"",
	)
	require.Equal(t, http.StatusOK, detail.StatusCode)

	alone := overviewRequest(
		t, s, "GET",
		"/api/cost/actual/resource?id=i-other&groupBy=type&filter=other",
		"",
	)
	require.Equal(t, http.StatusOK, alone.StatusCode)
}

func mustResults(t *testing.T, page viewmodel.ActualCostPage) []byte {
	t.Helper()
	raw, err := json.Marshal(page.Results)
	require.NoError(t, err)
	return raw
}

func TestActualDetailGroupContext(t *testing.T) {
	t.Parallel()
	session := NewSession(
		context.Background(),
		SessionOptions{
			ActualCosts: func(_ context.Context, group string, tags map[string]string, _ bool) (*engine.CostResultWithErrors, error) {
				assert.Equal(t, "provider", group)
				assert.Equal(t, map[string]string{"env": "prod"}, tags)
				return &engine.CostResultWithErrors{
					Results: []engine.CostResult{
						{
							ResourceID:   "aggregated-2-resources",
							ResourceType: "aws",
							TotalCost:    12,
							Currency:     "USD",
							Breakdown:    map[string]float64{"compute": 12},
							Sustainability: map[string]engine.SustainabilityMetric{
								"carbon_footprint": {Value: 1, Unit: "kg"},
							},
							Recommendations: []engine.Recommendation{
								{ID: "resize", Type: "Resize", EstimatedSavings: 3, Currency: "USD"},
							},
						},
					},
				}, nil
			},
		},
	)
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "dev")
	s := newRunningServer(t, Options{Session: session})
	resp := overviewRequest(
		t,
		s,
		"GET",
		"/api/cost/actual/resource?id=aggregated-2-resources&groupBy=provider&tag=env%3Dprod",
		"",
	)
	require.Equal(t, 200, resp.StatusCode)
	var detail map[string]json.RawMessage
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&detail))
	assert.Contains(t, detail, "breakdown")
	assert.Contains(t, detail, "recommendations")
	assert.Contains(t, detail, "sustainability")
	assert.Equal(t, 400, overviewRequest(t, s, "GET", "/api/cost/actual/resource?id=a&groupBy=bad", "").StatusCode)
}

func TestActualGroupedDetailDisambiguatesEqualSizedGroups(t *testing.T) {
	t.Parallel()
	fixture := []engine.CostResult{
		{ResourceID: "aggregated-2-resources", ResourceType: "aws", TotalCost: 10},
		{ResourceID: "aggregated-2-resources", ResourceType: "azure", TotalCost: 20},
	}
	session := NewSession(
		context.Background(),
		SessionOptions{
			ActualCosts: func(context.Context, string, map[string]string, bool) (*engine.CostResultWithErrors, error) {
				return &engine.CostResultWithErrors{Results: fixture}, nil
			},
		},
	)
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "")
	s := newRunningServer(t, Options{Session: session})
	resp := overviewRequest(
		t,
		s,
		"GET",
		"/api/cost/actual/resource?id=aggregated-2-resources&groupBy=provider&type=azure",
		"",
	)
	require.Equal(t, 200, resp.StatusCode)
	var detail viewmodel.ActualCostDetail
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&detail))
	assert.InDelta(t, 20.0, detail.Result.TotalCost, 1e-9)
	assert.Equal(t, "azure", detail.Result.ResourceType)
}

func TestActualTrendsAndAggregationFailure(t *testing.T) {
	t.Parallel()
	fixture := []engine.CostResult{
		{ResourceID: "a", Currency: "USD", TotalCost: 1},
		{ResourceID: "b", Currency: "EUR", TotalCost: 2},
	}
	session := NewSession(
		context.Background(),
		SessionOptions{
			ActualCosts: func(context.Context, string, map[string]string, bool) (*engine.CostResultWithErrors, error) {
				return &engine.CostResultWithErrors{Results: fixture}, nil
			},
			Trends: func() (map[string]string, string) {
				return map[string]string{"a": "▁▂▃▄▅▆█"}, "▁▂▃▄▅▆█"
			},
		},
	)
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "")
	s := newRunningServer(t, Options{Session: session})
	resp := overviewRequest(t, s, "POST", "/api/cost/actual/query", "{}")
	require.Equal(t, 200, resp.StatusCode)
	var page viewmodel.ActualCostPage
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&page))
	assert.Equal(t, "▁▂▃▄▅▆█", page.TotalTrend)
	assert.Equal(t, "▁▂▃▄▅▆█", page.Trends["a"])
	assert.Equal(t, 502, overviewRequest(t, s, "POST", "/api/cost/actual/query", `{"groupBy":"daily"}`).StatusCode)
	assert.Equal(t, 404, overviewRequest(t, s, "GET", "/api/cost/actual/resource?id=missing", "").StatusCode)
}

func TestActualPartialErrorsRemainVisibleAndSafe(t *testing.T) {
	t.Parallel()
	session := NewSession(
		context.Background(),
		SessionOptions{
			ActualCosts: func(context.Context, string, map[string]string, bool) (*engine.CostResultWithErrors, error) {
				return &engine.CostResultWithErrors{
					Results: []engine.CostResult{{ResourceID: "healthy", TotalCost: 12, Currency: "USD"}},
					Errors: []engine.ErrorDetail{
						{ResourceID: "failed", PluginName: "fixture", Error: errors.New("secret-password-value")},
					},
				}, nil
			},
		},
	)
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "")
	s := newRunningServer(t, Options{Session: session})
	resp := overviewRequest(t, s, "POST", "/api/cost/actual/query", "{}")
	require.Equal(t, 200, resp.StatusCode)
	var page struct {
		Results []engine.CostResult `json:"results"`
		Errors  []map[string]any    `json:"errors"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&page))
	assert.Len(t, page.Results, 1)
	require.Len(t, page.Errors, 1)
	assert.Equal(t, "failed", page.Errors[0]["resourceId"])
	assert.Equal(t, "Actual cost unavailable", page.Errors[0]["message"])
}

func TestActualTimeEmptyQueryContracts(t *testing.T) {
	t.Parallel()
	for _, group := range []string{"daily", "monthly", ""} {
		for _, empty := range []string{"source", "substring", "tag"} {
			t.Run(group+"/"+empty, func(t *testing.T) {
				t.Parallel()
				session := NewSession(
					context.Background(),
					SessionOptions{
						ActualCosts: func(_ context.Context, _ string, tags map[string]string, _ bool) (*engine.CostResultWithErrors, error) {
							if empty == "source" || tags["env"] == "missing" {
								return &engine.CostResultWithErrors{}, nil
							}
							return &engine.CostResultWithErrors{
								Results: []engine.CostResult{{ResourceID: "known", TotalCost: 10, Currency: "USD"}},
							}, nil
						},
					},
				)
				session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "")
				s := newRunningServer(t, Options{Session: session})
				query := CostQuery{GroupBy: group}
				if empty == "substring" {
					query.Filter = "missing"
				}
				if empty == "tag" {
					query.Tag = "env=missing"
				}
				body, err := json.Marshal(query)
				require.NoError(t, err)
				resp := overviewRequest(t, s, "POST", "/api/cost/actual/query", string(body))
				require.Equal(t, 200, resp.StatusCode)
				var page struct {
					Results    json.RawMessage         `json:"results"`
					Rows       []viewmodel.CostDisplay `json:"rows"`
					Page       int                     `json:"page"`
					TotalPages int                     `json:"totalPages"`
				}
				require.NoError(t, json.NewDecoder(resp.Body).Decode(&page))
				assert.JSONEq(t, "[]", string(page.Results))
				assert.Empty(t, page.Rows)
				assert.Equal(t, 1, page.Page)
				assert.Equal(t, 1, page.TotalPages)
			})
		}
	}
}

func TestActualTimeSortBeforePagination(t *testing.T) {
	t.Parallel()
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	fixture := make([]engine.CostResult, 251)
	for i := range fixture {
		day := start.AddDate(0, 0, i)
		fixture[i] = engine.CostResult{
			ResourceID:   fmt.Sprintf("r-%d", i),
			ResourceType: "aws:ec2:Instance",
			Currency:     "USD",
			TotalCost:    float64(i + 1),
			DailyCosts:   []float64{float64(i + 1)},
			StartDate:    day,
			EndDate:      day.AddDate(0, 0, 1),
		}
	}
	session := NewSession(
		context.Background(),
		SessionOptions{
			ActualCosts: func(context.Context, string, map[string]string, bool) (*engine.CostResultWithErrors, error) {
				return &engine.CostResultWithErrors{Results: fixture}, nil
			},
		},
	)
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "")
	s := newRunningServer(t, Options{Session: session})
	for _, tc := range []struct {
		sort       string
		page       int
		wantPeriod string
		want       float64
	}{{"cost", 1, start.AddDate(0, 0, 250).Format("2006-01-02"), 251}, {"cost", 2, start.Format("2006-01-02"), 1}, {"name", 1, start.Format("2006-01-02"), 1}} {
		resp := overviewRequest(
			t,
			s,
			"POST",
			"/api/cost/actual/query",
			fmt.Sprintf(`{"groupBy":"daily","sort":%q,"page":%d}`, tc.sort, tc.page),
		)
		require.Equal(t, 200, resp.StatusCode)
		var page struct {
			Results []engine.CrossProviderAggregation `json:"results"`
		}
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&page))
		require.NotEmpty(t, page.Results)
		assert.Equal(t, tc.wantPeriod, page.Results[0].Period)
		assert.InDelta(t, tc.want, page.Results[0].Total, 1e-9)
	}
	for _, sort := range []string{"type", "delta"} {
		assert.Equal(
			t,
			400,
			overviewRequest(
				t,
				s,
				"POST",
				"/api/cost/actual/query",
				fmt.Sprintf(`{"groupBy":"daily","sort":%q}`, sort),
			).StatusCode,
		)
	}
}

// An empty Actual Costs page says why for a parser project, and only when it
// names nothing that exists.
func TestActualCostQueryExplainsParserProject(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		parser bool
		status engine.ResourceStatus
		want   bool
	}{
		{"declared by a parser", true, engine.StatusCreating, true},
		{"existing in a parser project", true, engine.StatusActive, false},
		{"no parser", false, engine.StatusCreating, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			session := NewSession(t.Context(), SessionOptions{
				ActualCosts: func(context.Context, string, map[string]string, bool) (*engine.CostResultWithErrors, error) {
					return &engine.CostResultWithErrors{}, nil
				},
			})
			if tc.parser {
				session.SetParserSource(ParserSource{Format: "cfn"})
			}
			session.SetData(
				engine.New(nil, nil),
				[]engine.OverviewRow{{URN: "a", Status: tc.status}},
				engine.DateRange{},
				"",
			)
			response := overviewRequest(
				t, newRunningServer(t, Options{Session: session}), "POST", "/api/cost/actual/query", `{}`,
			)
			require.Equal(t, http.StatusOK, response.StatusCode)
			var page viewmodel.ActualCostPage
			require.NoError(t, json.NewDecoder(response.Body).Decode(&page))
			assert.Equal(t, tc.want, slices.Contains(page.Warnings, parserActualCostNote))
		})
	}
}
