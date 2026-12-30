package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/internal/sourcepos"
	"github.com/rshade/finfocus/internal/viewmodel"
)

func overviewFixtureRows() []engine.OverviewRow {
	return []engine.OverviewRow{
		{
			URN:           "urn::cluster",
			Type:          "aws:eks/cluster:Cluster",
			ChildURNs:     []string{"urn::child"},
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 50, Currency: "USD"},
		},
		{
			URN:           "urn::child",
			Type:          "kubernetes:core/v1:Pod",
			ParentURN:     "urn::cluster",
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 10, Currency: "USD"},
		},
		{
			URN:        "urn::database",
			Type:       "aws:rds/instance:Instance",
			ActualCost: &engine.ActualCostData{MTDCost: 4, Currency: "USD"},
			Properties: map[string]any{"instanceType": "db.t3.small", "password": "never-visible"},
		},
	}
}
func overviewRequest(t *testing.T, s *Server, method, path, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, s.BaseURL()+path, strings.NewReader(body))
	require.NoError(t, err)
	req.AddCookie(&http.Cookie{Name: s.cookieName(), Value: s.token})
	if method == http.MethodPost {
		req.Header.Set("Origin", s.BaseURL())
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, resp.Body.Close()) })
	return resp
}
func decodeOverviewPage(t *testing.T, r *http.Response) OverviewPage {
	t.Helper()
	require.Equal(t, 200, r.StatusCode)
	var page OverviewPage
	require.NoError(t, json.NewDecoder(r.Body).Decode(&page))
	return page
}
func TestOverviewContracts(t *testing.T) {
	t.Parallel()
	session := NewSession(context.Background(), SessionOptions{DayOfMonth: 7})
	session.SetData(nil, overviewFixtureRows(), engine.DateRange{}, "dev")
	s := newRunningServer(t, Options{Session: session})
	page := decodeOverviewPage(t, overviewRequest(t, s, "POST", "/api/overview/query", `{"sort":"name"}`))
	require.Len(t, page.Rows, 2)
	assert.Equal(t, "urn::cluster", page.Rows[0].URN)
	assert.InDelta(t, 60.0, page.Totals.TotalProjected, 1e-9)
	expanded := decodeOverviewPage(
		t,
		overviewRequest(
			t,
			s,
			"POST",
			"/api/overview/cluster/toggle",
			`{"urn":"urn::cluster","expanded":[],"sort":"name"}`,
		),
	)
	require.Len(t, expanded.Rows, 3)
	assert.Equal(t, []string{"urn::cluster"}, expanded.Expanded)
	collapsed := decodeOverviewPage(
		t,
		overviewRequest(
			t,
			s,
			"POST",
			"/api/overview/cluster/toggle",
			`{"urn":"urn::cluster","expanded":["urn::cluster"]}`,
		),
	)
	assert.Len(t, collapsed.Rows, 2)
	filtered := decodeOverviewPage(t, overviewRequest(t, s, "POST", "/api/overview/query", `{"filter":"POD"}`))
	require.Len(t, filtered.Rows, 1)
	assert.Equal(t, "urn::child", filtered.Rows[0].URN)
	for _, body := range []string{`{"sort":"bad"}`, `{"page":-1}`, `{"unexpected":1}`, `{} {}`} {
		assert.Equal(t, 400, overviewRequest(t, s, "POST", "/api/overview/query", body).StatusCode)
	}
	assert.Equal(t, 404, overviewRequest(t, s, "GET", "/api/overview/resource?urn=missing", "").StatusCode)
	detail := overviewRequest(t, s, "GET", "/api/overview/resource?urn=urn::database", "")
	require.Equal(t, 200, detail.StatusCode)
	data, err := io.ReadAll(detail.Body)
	require.NoError(t, err)
	assert.Contains(t, string(data), "db.t3.small")
	assert.NotContains(t, string(data), "never-visible")
	assert.Equal(t, 200, overviewRequest(t, s, "GET", "/api/overview/budget", "").StatusCode)
	assert.Equal(t, 409, overviewRequest(t, s, "POST", "/api/passphrase", `{"passphrase":"unexpected"}`).StatusCode)
}
func TestOverviewPaginationAndDataOwnership(t *testing.T) {
	t.Parallel()
	rows := overviewFixtureRows()
	session := NewSession(context.Background(), SessionOptions{DayOfMonth: 7})
	session.SetData(nil, rows, engine.DateRange{}, "dev")
	rows[2].Properties["instanceType"] = "changed"
	copyRows := session.Rows()
	copyRows[2].Properties["instanceType"] = "changed-again"
	assert.Equal(t, "db.t3.small", session.Rows()[2].Properties["instanceType"])
	resources := session.Resources()
	require.Len(t, resources, 3)
	assert.Equal(t, "aws", resources[2].Provider)
	resources[2].Properties["instanceType"] = "changed-third"
	assert.Equal(t, "db.t3.small", session.Resources()[2].Properties["instanceType"])
	large := make([]engine.OverviewRow, 1001)
	for i := range large {
		large[i] = engine.OverviewRow{URN: strings.Repeat("a", i+1), Type: "aws:ec2:Instance"}
	}
	session.SetData(nil, large, engine.DateRange{}, "dev")
	s := newRunningServer(t, Options{Session: session})
	page := decodeOverviewPage(t, overviewRequest(t, s, "POST", "/api/overview/query", `{"page":2}`))
	assert.Len(t, page.Rows, 250)
	assert.Equal(t, 5, page.TotalPages)
}
func TestPreviewSingleFlightAndCancellation(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	session := NewSession(
		context.Background(),
		SessionOptions{Preview: func(ctx context.Context) ([]engine.OverviewRow, error) {
			calls.Add(1)
			close(started)
			select {
			case <-release:
				return overviewFixtureRows(), nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}},
	)
	session.SetStateOnly(false)
	s := newRunningServer(t, Options{Session: session})
	assert.Equal(t, 202, overviewRequest(t, s, "POST", "/api/overview/preview", `{}`).StatusCode)
	<-started
	assert.Equal(t, 202, overviewRequest(t, s, "POST", "/api/overview/preview", `{}`).StatusCode)
	assert.Equal(t, int32(1), calls.Load())
	close(release)
	require.Eventually(t, func() bool { return len(session.Rows()) == 3 }, time.Second, time.Millisecond)
	session.Close()
	assert.Equal(t, 503, overviewRequest(t, s, "POST", "/api/overview/preview", `{}`).StatusCode)
}
func TestPassphraseAcceptedNeverEchoed(t *testing.T) {
	t.Parallel()
	passphrases := make(chan string, 1)
	session := NewSession(
		context.Background(),
		SessionOptions{SubmitPassphrase: func(ctx context.Context, pw string) error {
			select {
			case passphrases <- pw:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}},
	)
	session.RequirePassphrase("dev")
	s := newRunningServer(t, Options{Session: session})
	resp := overviewRequest(t, s, "POST", "/api/passphrase", `{"passphrase":"test-secret"}`)
	assert.Equal(t, 202, resp.StatusCode)
	assert.Equal(t, "test-secret", <-passphrases)
	data, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "test-secret")
	session.Error(1, "Unable to decrypt stack. Try again.")
	session.RequirePassphrase("dev")
	assert.Equal(t, 202, overviewRequest(t, s, "POST", "/api/passphrase", `{"passphrase":"correct"}`).StatusCode)
	assert.Equal(t, "correct", <-passphrases)
}

func TestOverviewFailurePathsAndRegisteredRoutes(t *testing.T) {
	t.Parallel()
	session := NewSession(
		context.Background(),
		SessionOptions{SubmitPassphrase: func(context.Context, string) error { return context.Canceled }},
	)
	session.SetData(engine.New(nil, nil), overviewFixtureRows(), engine.DateRange{}, "dev")
	require.NotNil(t, session.Engine())
	s, err := New(Options{Session: session})
	require.NoError(t, err)
	s.Handle("GET /api/custom", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.WriteJSON(w, http.StatusOK, map[string]string{"value": "safe"})
	}))
	require.NoError(t, s.Listen())
	go func() { _ = s.Serve() }()
	t.Cleanup(func() { assert.NoError(t, s.Shutdown(context.Background())) })
	assert.Equal(t, 200, overviewRequest(t, s, "GET", "/api/custom", "").StatusCode)
	for _, sort := range []string{"type", "delta"} {
		decodeOverviewPage(t, overviewRequest(t, s, "POST", "/api/overview/query", `{"sort":"`+sort+`"}`))
	}
	assert.Equal(t, 400, overviewRequest(t, s, "POST", "/api/overview/cluster/toggle", `invalid`).StatusCode)
	assert.Equal(t, 404, overviewRequest(t, s, "POST", "/api/overview/cluster/toggle", `{"urn":"missing"}`).StatusCode)
	assert.Equal(t, 400, overviewRequest(t, s, "POST", "/api/passphrase", `{"unexpected":true}`).StatusCode)
	session.RequirePassphrase("dev")
	assert.Equal(t, 503, overviewRequest(t, s, "POST", "/api/passphrase", `{"passphrase":"private"}`).StatusCode)
	first, _, unsubscribe := session.subscribe()
	defer unsubscribe()
	assert.Contains(t, string(first.data), `"passphraseRequired":true`)
	assert.Equal(t, 503, overviewRequest(t, s, "POST", "/api/overview/preview", `{}`).StatusCode)
	recorder := httptest.NewRecorder()
	s.WriteJSON(recorder, 200, make(chan struct{}))
	assert.Equal(t, 500, recorder.Code)
}
func TestSessionBudgetExpansionAndClosedSnapshot(t *testing.T) {
	t.Parallel()
	session := NewSession(context.Background(), SessionOptions{})
	_, events, unsubscribe := session.subscribe()
	defer unsubscribe()
	session.Budget(nil, errors.New("sensitive plugin error"))
	event := <-events
	assert.Equal(t, "budget", event.name)
	event = <-events
	assert.NotContains(t, string(event.data), "sensitive plugin error")
	budget := engine.BuildConfigBudgetResult(
		context.Background(),
		&config.BudgetsConfig{Global: &config.ScopedBudget{Amount: 100, Currency: "USD"}},
		40,
	)
	session.Budget(budget, nil)
	event = <-events
	assert.Contains(t, string(event.data), `"limit":100`)
	session.Expansion(overviewFixtureRows(), []string{"expanded"})
	event = <-events
	assert.Equal(t, "expansion", event.name)
	session.Row(-1, engine.OverviewRow{})
	session.Row(99, engine.OverviewRow{})
	assert.Len(t, session.Rows(), 3)
	session.Phase(1, "loading")
	session.Phase(1, "retry")
	session.Close()
	assert.Equal(t, 0, session.SubscriberCount())
	first, closed, _ := session.subscribe()
	assert.Equal(t, "snapshot", first.name)
	_, ok := <-closed
	assert.False(t, ok)
}
func TestSessionExpansionNotesSurviveReconnect(t *testing.T) {
	t.Parallel()
	session := NewSession(context.Background(), SessionOptions{})
	defer session.Close()
	note := "live cluster expansion skipped for eks: several usage sources can serve run-rate usage (a, b)"
	session.Expansion(overviewFixtureRows(), []string{note})
	session.Ready(overviewFixtureRows())

	first, _, unsubscribe := session.subscribe()
	defer unsubscribe()
	require.Equal(t, "snapshot", first.name)
	var snapshot OverviewSnapshot
	require.NoError(t, json.Unmarshal(first.data, &snapshot))
	assert.Equal(t, []string{note}, snapshot.ExpansionNotes)
}
func TestPreviewCancellationJoinsWorkersAndReportsError(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	returned := make(chan struct{})
	session := NewSession(
		context.Background(),
		SessionOptions{Preview: func(ctx context.Context) ([]engine.OverviewRow, error) {
			close(started)
			<-ctx.Done()
			close(returned)
			return nil, ctx.Err()
		}},
	)
	session.SetStateOnly(false)
	require.NoError(t, session.startPreview())
	<-started
	session.Close()
	select {
	case <-returned:
	default:
		require.FailNow(t, "preview worker outlived session shutdown")
	}
	failed := NewSession(
		context.Background(),
		SessionOptions{Preview: func(context.Context) ([]engine.OverviewRow, error) {
			return nil, errors.New("private subprocess output")
		}},
	)
	failed.SetStateOnly(true)
	defer failed.Close()
	_, events, unsubscribe := failed.subscribe()
	defer unsubscribe()
	require.NoError(t, failed.startPreview())
	assert.Equal(t, "preview", (<-events).name)
	errorEvent := <-events
	assert.Equal(t, "error", errorEvent.name)
	assert.NotContains(t, string(errorEvent.data), "private subprocess output")
	assert.Equal(t, "preview", (<-events).name)
}
func TestPreviewFailureSurvivesReconnectAndSuccessfulRetryClearsIt(t *testing.T) {
	t.Parallel()
	var attempts atomic.Int32
	var session *Session
	session = NewSession(context.Background(), SessionOptions{
		Preview: func(context.Context) ([]engine.OverviewRow, error) {
			// The CLI callback announces the preview through the pipeline's OnPhase.
			session.Phase(previewPhase, "Running pulumi preview...")
			if attempts.Add(1) == 1 {
				return nil, errors.New("private subprocess output")
			}
			return overviewFixtureRows(), nil
		},
	})
	t.Cleanup(session.Close)
	session.SetStateOnly(true)
	session.Phase(previewPhase, "Skipping preview (current state only)...")
	session.Phase(previewPhase+1, "Merging resources...")
	previewEntry := func(snapshot OverviewSnapshot) PhaseEvent {
		for _, phase := range snapshot.Phases {
			if phase.Phase == previewPhase {
				return phase
			}
		}
		require.Fail(t, "preview phase missing from snapshot")
		return PhaseEvent{}
	}
	require.NoError(t, session.startPreview())
	require.Eventually(t, func() bool {
		session.mu.Lock()
		defer session.mu.Unlock()
		return session.preview.Status == "error"
	}, time.Second, time.Millisecond)
	first, _, stop := session.subscribe()
	stop()
	var snapshot OverviewSnapshot
	require.NoError(t, json.Unmarshal(first.data, &snapshot))
	require.Equal(t, []ErrorEvent{{Message: "Preview failed", Phase: previewPhase}}, snapshot.Errors)
	assert.NotContains(t, string(first.data), "private subprocess output")
	assert.Equal(t, PhaseEvent{Phase: previewPhase, Name: "Running pulumi preview...", Status: phaseFailed},
		previewEntry(snapshot))

	session.SetStateOnly(false)
	require.NoError(t, session.startPreview())
	require.Eventually(t, func() bool {
		session.mu.Lock()
		defer session.mu.Unlock()
		return session.preview.Status == phaseDone
	}, time.Second, time.Millisecond)
	next, _, stop := session.subscribe()
	stop()
	require.NoError(t, json.Unmarshal(next.data, &snapshot))
	assert.Empty(t, snapshot.Errors)
	assert.NotEmpty(t, snapshot.Rows)
	assert.Equal(t, PhaseEvent{Phase: previewPhase, Name: "Running pulumi preview...", Status: phaseDone},
		previewEntry(snapshot))
}

func TestPreviewFailureLogsReason(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	ctx := zerolog.New(&logs).WithContext(context.Background())
	session := NewSession(ctx, SessionOptions{
		Preview: func(context.Context) ([]engine.OverviewRow, error) {
			return nil, errors.New("no AWS credentials")
		},
	})
	t.Cleanup(session.Close)
	session.SetStateOnly(true)

	require.NoError(t, session.startPreview())
	require.Eventually(t, func() bool {
		session.mu.Lock()
		defer session.mu.Unlock()
		return session.preview.Status == "error"
	}, time.Second, time.Millisecond)

	session.mu.Lock()
	logged := logs.String()
	session.mu.Unlock()
	assert.Contains(t, logged, "pulumi preview failed")
	assert.Contains(t, logged, "no AWS credentials")
}

func TestStateOnlyGatesPreviewAndClearsAfterSuccess(t *testing.T) {
	t.Parallel()
	session := NewSession(context.Background(), SessionOptions{
		Preview: func(context.Context) ([]engine.OverviewRow, error) {
			return overviewFixtureRows(), nil
		},
	})
	t.Cleanup(session.Close)
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "dev")
	s := newRunningServer(t, Options{Session: session})
	denied := overviewRequest(t, s, "POST", "/api/overview/preview", `{}`)
	assert.Equal(t, http.StatusConflict, denied.StatusCode)
	body, err := io.ReadAll(denied.Body)
	require.NoError(t, err)
	assert.Contains(t, string(body), "preview_not_allowed")

	session.SetStateOnly(true)
	first, _, stop := session.subscribe()
	stop()
	var snapshot OverviewSnapshot
	require.NoError(t, json.Unmarshal(first.data, &snapshot))
	assert.True(t, snapshot.StateOnly)
	assert.False(t, snapshot.PreviewLoaded)
	assert.True(t, snapshot.DetectFailed)
	assert.Contains(t, snapshot.Footnote, "730h/mo")
	assert.Equal(t, http.StatusAccepted, overviewRequest(t, s, "POST", "/api/overview/preview", `{}`).StatusCode)
	require.Eventually(t, func() bool {
		next, _, unsubscribe := session.subscribe()
		unsubscribe()
		snapshot = OverviewSnapshot{}
		return json.Unmarshal(next.data, &snapshot) == nil && snapshot.PreviewLoaded
	}, time.Second, time.Millisecond)
	assert.False(t, snapshot.StateOnly)
	assert.False(t, snapshot.DetectFailed)
	assert.Empty(t, snapshot.Footnote)
	assert.Equal(t, http.StatusConflict, overviewRequest(t, s, "POST", "/api/overview/preview", `{}`).StatusCode)
}

func TestOverviewDetailFiltersRecommendationsAndFormatsSavings(t *testing.T) {
	t.Parallel()
	rows := overviewFixtureRows()
	rows[0].Recommendations = []engine.Recommendation{
		{Description: "active", EstimatedSavings: 4.5},
		{Description: "dismissed", Status: engine.RecommendationStatusDismissed},
		{Description: "snoozed", Status: engine.RecommendationStatusSnoozed},
	}
	session := NewSession(context.Background(), SessionOptions{})
	session.SetData(nil, rows, engine.DateRange{}, "dev")
	s := newRunningServer(t, Options{Session: session})
	response := overviewRequest(t, s, "GET", "/api/overview/resource?urn=urn::cluster", "")
	var detail ResourceDetail
	require.NoError(t, json.NewDecoder(response.Body).Decode(&detail))
	require.Len(t, detail.ActiveRecommendations, 1)
	assert.Equal(t, engine.FormatOverviewCurrency(4.5), detail.ActiveRecommendations[0].SavingsDisplay)
	require.Len(t, detail.Row.Recommendations, 1)
	assert.Len(t, session.Rows()[0].Recommendations, 3)
}

func TestAcceptPassphraseBroadcastsAuthoritativeSnapshot(t *testing.T) {
	t.Parallel()
	session := NewSession(
		context.Background(),
		SessionOptions{SubmitPassphrase: func(context.Context, string) error { return nil }},
	)
	session.RequirePassphrase("dev")
	_, events, unsubscribe := session.subscribe()
	defer unsubscribe()
	s := newRunningServer(t, Options{Session: session})
	assert.Equal(
		t,
		http.StatusAccepted,
		overviewRequest(t, s, "POST", "/api/passphrase", `{"passphrase":"private"}`).StatusCode,
	)
	select {
	case event := <-events:
		assert.Equal(t, "snapshot", event.name)
		assert.Contains(t, string(event.data), `"passphraseRequired":false`)
	case <-time.After(100 * time.Millisecond):
		require.FailNow(t, "accepted unlock did not update other tabs")
	}
}

func TestDetectFailureSendsOnlyABoolean(t *testing.T) {
	t.Parallel()
	session := NewSession(context.Background(), SessionOptions{})
	t.Cleanup(session.Close)
	_, events, unsubscribe := session.subscribe()
	defer unsubscribe()

	session.SetStateOnly(true)

	runStatus := <-events
	require.Equal(t, "run_status", runStatus.name)
	var status map[string]any
	require.NoError(t, json.Unmarshal(runStatus.data, &status))
	assert.Equal(t, true, status["detectFailed"])
	assert.NotContains(t, status, "detectError")

	first, _, stop := session.subscribe()
	stop()
	var snapshot map[string]any
	require.NoError(t, json.Unmarshal(first.data, &snapshot))
	assert.Equal(t, true, snapshot["detectFailed"])
	assert.NotContains(t, snapshot, "detectError")
	for _, payload := range [][]byte{runStatus.data, first.data} {
		assert.NotContains(t, string(payload), "/home/")
		assert.NotContains(t, string(payload), "sk-")
	}
}

func blastWebRows() []engine.OverviewRow {
	priced := func(urn, kind string, monthly float64) engine.OverviewRow {
		return engine.OverviewRow{
			URN:    urn,
			Type:   kind,
			Status: engine.StatusActive,
			Properties: map[string]any{
				"password": "never-visible",
			},
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: monthly, Currency: "USD"},
		}
	}
	return []engine.OverviewRow{
		priced("urn::db", "aws:rds/instance:Instance", 100),
		priced("urn::svc", "aws:ecs/service:Service", 40),
		priced("urn::lb", "aws:lb/loadBalancer:LoadBalancer", 20),
	}
}

func blastWebGraph() engine.DependencyGraph {
	return engine.DependencyGraph{
		Available: true,
		Nodes: map[string]engine.DependencyNode{
			"urn::db":  {URN: "urn::db"},
			"urn::svc": {URN: "urn::svc", DependsOn: []string{"urn::db"}},
			"urn::lb":  {URN: "urn::lb", DependsOn: []string{"urn::svc"}},
		},
	}
}

func decodeResourceDetail(t *testing.T, response *http.Response) (ResourceDetail, string) {
	t.Helper()
	require.Equal(t, 200, response.StatusCode)
	raw, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	var detail ResourceDetail
	require.NoError(t, json.Unmarshal(raw, &detail))
	return detail, string(raw)
}

func TestOverviewResourceBlastRadius(t *testing.T) {
	t.Parallel()

	t.Run("matches the shared computation", func(t *testing.T) {
		t.Parallel()
		rows := blastWebRows()
		session := NewSession(context.Background(), SessionOptions{DayOfMonth: 7})
		session.SetData(nil, rows, engine.DateRange{}, "dev")
		session.SetDependencyGraph(blastWebGraph())
		s := newRunningServer(t, Options{Session: session})

		detail, raw := decodeResourceDetail(t, overviewRequest(t, s, "GET", "/api/overview/resource?urn=urn::db", ""))

		require.NotNil(t, detail.BlastRadius)
		want := engine.ComputeBlastRadius(blastWebGraph(), rows, "urn::db")
		assert.Equal(t, want, *detail.BlastRadius)
		assert.Equal(t, 2, detail.BlastRadius.Count)
		assert.Contains(t, raw, `"blastRadius"`)
		assert.NotContains(t, raw, "never-visible")
	})

	t.Run("unknown URN is still 404", func(t *testing.T) {
		t.Parallel()
		session := NewSession(context.Background(), SessionOptions{DayOfMonth: 7})
		session.SetData(nil, blastWebRows(), engine.DateRange{}, "dev")
		session.SetDependencyGraph(blastWebGraph())
		s := newRunningServer(t, Options{Session: session})

		assert.Equal(t, 404, overviewRequest(t, s, "GET", "/api/overview/resource?urn=missing", "").StatusCode)
	})

	t.Run("unavailable graph carries only urn and available", func(t *testing.T) {
		t.Parallel()
		session := NewSession(context.Background(), SessionOptions{DayOfMonth: 7})
		session.SetData(nil, blastWebRows(), engine.DateRange{}, "dev")
		s := newRunningServer(t, Options{Session: session})

		detail, _ := decodeResourceDetail(t, overviewRequest(t, s, "GET", "/api/overview/resource?urn=urn::db", ""))

		require.NotNil(t, detail.BlastRadius)
		assert.Equal(t, engine.BlastRadius{URN: "urn::db", Dependents: nil}, *detail.BlastRadius)
		assert.False(t, detail.BlastRadius.Available)
	})

	t.Run("payload carries only the documented fields", func(t *testing.T) {
		t.Parallel()
		rows := blastWebRows()
		session := NewSession(context.Background(), SessionOptions{DayOfMonth: 7})
		session.SetData(nil, rows, engine.DateRange{}, "dev")
		session.SetDependencyGraph(blastWebGraph())
		s := newRunningServer(t, Options{Session: session})

		_, raw := decodeResourceDetail(t, overviewRequest(t, s, "GET", "/api/overview/resource?urn=urn::db", ""))

		var body struct {
			BlastRadius map[string]json.RawMessage `json:"blastRadius"`
		}
		require.NoError(t, json.Unmarshal([]byte(raw), &body))
		require.NotNil(t, body.BlastRadius)
		allowedRadius := []string{
			"urn", "available", "count", "monthlyTotal", "currency", "mixedCurrency", "leftOut", "dependents",
			"summaryDisplay", "noteDisplay",
		}
		for key := range body.BlastRadius {
			assert.Contains(t, allowedRadius, key)
		}

		var dependents []map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(body.BlastRadius["dependents"], &dependents))
		require.NotEmpty(t, dependents)
		allowedDependent := []string{
			"urn", "type", "displayName", "status", "depth", "via", "monthlyCost", "priced", "component",
			"monthlyDisplay", "statusLabel",
		}
		for _, dependent := range dependents {
			for key := range dependent {
				assert.Contains(t, allowedDependent, key)
			}
		}
	})
}

func TestOverviewResourceDeclaredAt(t *testing.T) {
	t.Parallel()
	located := engine.OverviewRow{
		URN:      "urn::located",
		Type:     "aws:ec2/instance:Instance",
		Status:   engine.StatusActive,
		Location: &sourcepos.Location{File: "src/app.ts", Line: 12, Column: 3},
	}
	unlocated := engine.OverviewRow{
		URN:    "urn::unlocated",
		Type:   "aws:ec2/instance:Instance",
		Status: engine.StatusActive,
	}
	session := NewSession(context.Background(), SessionOptions{DayOfMonth: 7})
	session.SetData(nil, []engine.OverviewRow{located, unlocated}, engine.DateRange{}, "dev")
	s := newRunningServer(t, Options{Session: session})

	t.Run("a located resource carries location and declaredAt", func(t *testing.T) {
		t.Parallel()
		_, raw := decodeResourceDetail(t, overviewRequest(t, s, "GET", "/api/overview/resource?urn=urn::located", ""))
		var body struct {
			Row struct {
				Location *sourcepos.Location `json:"location"`
			} `json:"row"`
			Display struct {
				DeclaredAt string `json:"declaredAt"`
			} `json:"display"`
		}
		require.NoError(t, json.Unmarshal([]byte(raw), &body))
		require.NotNil(t, body.Row.Location)
		assert.Equal(t, sourcepos.Location{File: "src/app.ts", Line: 12, Column: 3}, *body.Row.Location)
		assert.Equal(t, "src/app.ts:12", body.Display.DeclaredAt)
		assert.NotContains(t, raw, "declaredAtNote")
	})

	t.Run("an unlocated resource explains that nothing was recorded", func(t *testing.T) {
		t.Parallel()
		_, raw := decodeResourceDetail(t, overviewRequest(t, s, "GET", "/api/overview/resource?urn=urn::unlocated", ""))
		var body struct {
			Row     map[string]json.RawMessage `json:"row"`
			Display map[string]json.RawMessage `json:"display"`
		}
		require.NoError(t, json.Unmarshal([]byte(raw), &body))
		assert.NotContains(t, body.Row, "location")
		assert.NotContains(t, body.Display, "declaredAt")
		assert.JSONEq(t, `"`+viewmodel.DeclaredAtUnrecorded+`"`, string(body.Display["declaredAtNote"]))
	})
}

func TestOverviewResourceDeclaredAtWithoutProjectDirectory(t *testing.T) {
	t.Parallel()
	unlocated := engine.OverviewRow{
		URN:    "urn::unlocated",
		Type:   "aws:ec2/instance:Instance",
		Status: engine.StatusActive,
	}
	session := NewSession(context.Background(), SessionOptions{DayOfMonth: 7})
	session.SetLocationsUnresolved(true)
	session.SetData(nil, []engine.OverviewRow{unlocated}, engine.DateRange{}, "dev")
	s := newRunningServer(t, Options{Session: session})

	_, raw := decodeResourceDetail(t, overviewRequest(t, s, "GET", "/api/overview/resource?urn=urn::unlocated", ""))
	var body struct {
		Display struct {
			DeclaredAt     string `json:"declaredAt"`
			DeclaredAtNote string `json:"declaredAtNote"`
		} `json:"display"`
	}
	require.NoError(t, json.Unmarshal([]byte(raw), &body))
	assert.Empty(t, body.Display.DeclaredAt)
	assert.Equal(t, viewmodel.DeclaredAtUnavailable, body.Display.DeclaredAtNote)
}

func TestOverviewBudgetScopedEntries(t *testing.T) {
	t.Parallel()

	basis := engine.SpendBasisFullPeriod
	hook := "https://hooks.example.test/secret-path"
	globalCfg := &config.ScopedBudget{
		Amount:   500,
		Currency: "USD",
		Alerts: []config.AlertConfig{{
			Threshold:     10,
			Type:          config.AlertTypeActual,
			Notifications: []config.NotificationDestination{{Type: "webhook", URL: hook}},
		}},
	}
	global := engine.CalculateProviderBudgetStatus("", globalCfg, 100, basis)
	global.ScopeType = engine.ScopeTypeGlobal
	scoped := &engine.ScopedBudgetResult{
		Global: global,
		ByProvider: map[string]*engine.ScopedBudgetStatus{
			"aws": engine.CalculateProviderBudgetStatus("aws", &config.ScopedBudget{Amount: 300}, 100, basis),
		},
		ByType: map[string]*engine.ScopedBudgetStatus{
			"aws:ec2/instance:Instance": engine.CalculateTypeBudgetStatus(
				"aws:ec2/instance:Instance", &config.ScopedBudget{Amount: 80}, 76, basis),
		},
	}

	session := NewSession(context.Background(), SessionOptions{})
	session.SetData(nil, overviewFixtureRows(), engine.DateRange{}, "dev")
	session.Budget(engine.BuildScopedBudgetResult(context.Background(), scoped, nil), nil)
	s := newRunningServer(t, Options{Session: session})

	resp := overviewRequest(t, s, "GET", "/api/overview/budget", "")
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.NotContains(t, string(body), hook, "notification destinations never reach the browser")

	var payload BudgetPayload
	require.NoError(t, json.Unmarshal(body, &payload))
	require.Len(t, payload.Budgets, 3)
	assert.Equal(t, []string{"global", "provider:aws", "type:aws:ec2/instance:Instance"}, []string{
		payload.Budgets[0].Scope, payload.Budgets[1].Scope, payload.Budgets[2].Scope,
	})
	assert.Equal(t, "Budget: CRITICAL $100.00 / $500.00 (20.0%)", payload.Display.FooterDisplay)
	require.Len(t, payload.Display.Details, 3)
	assert.Equal(t, "Type: aws:ec2/instance:Instance", payload.Display.Details[2].Name)
}

func TestOverviewLicenseParity(t *testing.T) {
	t.Parallel()
	rows := []engine.OverviewRow{{URN: "urn::vm", ProjectedCost: &engine.ProjectedCostData{
		Currency:    "USD",
		MonthlyCost: 100,
		License:     &proto.IncludedLicense{Publisher: "Vendor", Product: "Database", Edition: "Pro"},
	}}}
	session := NewSession(t.Context(), SessionOptions{DayOfMonth: 7})
	session.Ready(rows)
	server := newRunningServer(t, Options{Session: session})
	page := decodeOverviewPage(t, overviewRequest(t, server, "POST", "/api/overview/query", `{}`))
	output, err := engine.BuildOverviewJSONOutput(
		t.Context(),
		engine.ComputeOverviewResult(rows, 7),
		engine.StackContext{},
		nil,
	)
	require.NoError(t, err)
	require.Len(t, output.Licenses, 1)
	assert.Equal(t, output.Licenses, page.Licenses)
}
