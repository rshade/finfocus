package webui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/engine"
)

type blameCallback func(context.Context, blame.Query, []engine.OverviewRow) (blame.Report, error)

func newBlameServer(t *testing.T, fn blameCallback, rows ...engine.OverviewRow) *Server {
	t.Helper()
	session := NewSession(context.Background(), SessionOptions{CostBlame: fn})
	session.SetData(engine.New(nil, nil), nil, engine.DateRange{}, "dev")
	session.Ready(rows)
	return newRunningServer(t, Options{Session: session})
}

func blameBody(t *testing.T, s *Server, query string) (int, string) {
	t.Helper()
	response := overviewRequest(t, s, http.MethodGet, "/api/cost/blame"+query, "")
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return response.StatusCode, string(body)
}

func TestCostBlameReturnsTheReport(t *testing.T) {
	t.Parallel()
	var got blame.Query
	var gotRows []engine.OverviewRow
	want := blame.Report{
		Stack: "dev", Considered: 3,
		Availability: blame.AvailabilityStatus{
			DeploymentHistory: blame.SourceUnavailable, Notes: []string{"No deployment history is available."},
		},
		Inflections: []blame.SpendInflection{{Date: "2026-12-24", Causes: []blame.AttributionCause{{URN: "urn:db"}}}},
	}
	server := newBlameServer(t, func(
		_ context.Context, query blame.Query, rows []engine.OverviewRow,
	) (blame.Report, error) {
		got, gotRows = query, rows
		return want, nil
	}, engine.OverviewRow{URN: "urn:db"})

	status, body := blameBody(t, server, "?urn=urn%3Adb&direction=all&correlationWindow=24h&minDelta=0"+
		"&filter=type%3Da&filter=provider%3Daws")
	require.Equal(t, http.StatusOK, status, body)
	var page BlamePage
	require.NoError(t, json.Unmarshal([]byte(body), &page))
	assert.Equal(t, want, page.Report)
	assert.Equal(t, "urn:db", got.URN)
	assert.Equal(t, []string{"type=a", "provider=aws"}, got.Filter)
	assert.Equal(t, 24*time.Hour, got.CorrelationWindow)
	assert.Zero(t, got.MinDelta)
	require.Len(t, gotRows, 1)
	assert.Equal(t, "urn:db", gotRows[0].URN)
}

func TestCostBlameRejectsBadQueries(t *testing.T) {
	t.Parallel()
	server := newBlameServer(t, func(context.Context, blame.Query, []engine.OverviewRow) (blame.Report, error) {
		assert.Fail(t, "a bad query reached the engine")
		return blame.Report{}, nil
	})
	for name, query := range map[string]string{
		"from":       "?from=yesterday",
		"to":         "?to=tomorrow",
		"order":      "?from=2026-12-20&to=2026-12-10",
		"direction":  "?direction=sideways",
		"window":     "?correlationWindow=0s",
		"long":       "?correlationWindow=721h",
		"min delta":  "?minDelta=-1",
		"not finite": "?minDelta=NaN",
		"urn":        "?urn=" + url.QueryEscape(strings.Repeat("u", 1025)),
		"filter":     "?filter=type",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			status, body := blameBody(t, server, query)
			assert.Equal(t, http.StatusBadRequest, status)
			assert.Contains(t, body, `"invalid_query"`)
		})
	}
}

func TestCostBlameNotReady(t *testing.T) {
	t.Parallel()
	callback := func(context.Context, blame.Query, []engine.OverviewRow) (blame.Report, error) {
		return blame.Report{}, nil
	}
	for name, session := range map[string]*Session{
		"loading":     NewSession(context.Background(), SessionOptions{CostBlame: callback}),
		"no callback": NewSession(context.Background(), SessionOptions{}),
	} {
		if name == "no callback" {
			session.Ready(nil)
		}
		status, body := blameBody(t, newRunningServer(t, Options{Session: session}), "")
		assert.Equal(t, http.StatusServiceUnavailable, status, name)
		assert.Contains(t, body, `"not_ready"`, name)
	}
}

func TestCostBlameFailureHidesTheError(t *testing.T) {
	t.Parallel()
	server := newBlameServer(t, func(context.Context, blame.Query, []engine.OverviewRow) (blame.Report, error) {
		return blame.Report{}, errors.New("plugin said account 1234")
	})
	status, body := blameBody(t, server, "")
	assert.Equal(t, http.StatusBadGateway, status)
	assert.Contains(t, body, `"blame_unavailable"`)
	assert.NotContains(t, body, "1234")
}

func TestBlameFailureMessage(t *testing.T) {
	t.Parallel()
	expired, cancel := context.WithDeadline(context.Background(), time.Unix(0, 0))
	defer cancel()
	assert.Contains(t, blameFailureMessage(expired), "finfocus cost blame")
	assert.NotContains(t, blameFailureMessage(context.Background()), "finfocus cost blame")
}
