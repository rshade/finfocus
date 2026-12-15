package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
)

// webVendorRecommendation is an ANOMALY recommendation for resourceID with a
// closed window, so the page does not depend on the request time.
func webVendorRecommendation(id, resourceID string, expected, observed float64) engine.Recommendation {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	return engine.Recommendation{
		ID: id, ResourceID: resourceID, Category: "RECOMMENDATION_CATEGORY_ANOMALY",
		Source: "flexera", Currency: "USD",
		ActionDetail: &engine.RecommendationActionDetail{Anomaly: &engine.AnomalyActionDetail{
			WindowStart: &start, WindowEnd: &end, ExpectedCost: &expected, ObservedCost: &observed,
		}},
	}
}

// webVendorResult is what the session's provider returns: recommendations
// already located against the whole stack.
func webVendorResult() *engine.RecommendationsResult {
	dims := webVendorRecommendation("anom-dims", "", 900, 1500)
	dims.ActionDetail.Anomaly.Dimensions = map[string]string{"account": "123456789012", "service": "Amazon EC2"}
	noDetail := webVendorRecommendation("anom-none", "urn::steady", 1, 2)
	noDetail.ActionDetail = nil
	steady := webVendorRecommendation("anom-1", "urn::steady", 40, 120)
	steady.URN = "urn::steady"
	return &engine.RecommendationsResult{Recommendations: []engine.Recommendation{steady, dims, noDetail}}
}

func anomalyPageBody(t *testing.T, opts SessionOptions) []byte {
	t.Helper()
	session := NewSession(context.Background(), opts)
	session.SetData(engine.New(nil, nil), anomalyFixtureRows(), engine.DateRange{}, "dev")
	session.Ready(anomalyFixtureRows())
	s := newRunningServer(t, Options{Session: session})
	response := overviewRequest(t, s, http.MethodGet, "/api/overview/anomalies", "")
	require.Equal(t, http.StatusOK, response.StatusCode)
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return body
}

func TestAnomaliesVendorRows(t *testing.T) {
	t.Parallel()

	var askedRows []engine.OverviewRow
	body := anomalyPageBody(t, SessionOptions{
		AnomalyRecommendations: func(_ context.Context, rows []engine.OverviewRow) (*engine.RecommendationsResult, error) {
			askedRows = rows
			return webVendorResult(), nil
		},
	})
	var got AnomalyPage
	require.NoError(t, json.Unmarshal(body, &got))

	assert.Len(t, askedRows, len(anomalyFixtureRows()), "the callback gets the rows the list selects from")
	assert.True(t, got.ShowMethod)
	require.Len(t, got.Anomalies, 2)
	vendorRow := got.Anomalies[1]
	assert.Equal(t, engine.AnomalyMethodVendor, vendorRow.Method)
	assert.Equal(t, "urn::steady", vendorRow.Resource)
	assert.Equal(t, "vendor (flexera)", vendorRow.Display.Method)
	assert.Equal(t, "drift", got.Anomalies[0].Display.Method, "every row carries method text once the column shows")
	require.Len(t, got.OutsideStack, 1)
	assert.Equal(t, "account=123456789012 service=Amazon EC2", got.OutsideStack[0].Display.Scope)
	require.NotNil(t, got.Vendor)
	assert.Equal(t, 1, got.Vendor.SkippedNoDetail)
	assert.Equal(t, []string{"Skipped 1 vendor anomaly without anomaly detail."}, got.Notes)
	assert.Equal(t, "2 of 3 resources. Skipped 1 vendor anomaly without anomaly detail.", got.Status)
	assert.Contains(t, string(body), `"account":"123456789012"`, "dimension records survive the web redaction")
}

func TestAnomaliesVendorPageMatchesCLIJSON(t *testing.T) {
	t.Parallel()

	body := anomalyPageBody(t, SessionOptions{
		AnomalyRecommendations: func(context.Context, []engine.OverviewRow) (*engine.RecommendationsResult, error) {
			return webVendorResult(), nil
		},
	})
	var page map[string]any
	require.NoError(t, json.Unmarshal(body, &page))
	for _, key := range []string{"summary", "status", "notes", "showMethod"} {
		delete(page, key)
	}
	for _, group := range []string{"anomalies", "outsideStack"} {
		items, _ := page[group].([]any)
		for _, item := range items {
			delete(item.(map[string]any), "display")
		}
	}

	report := engine.SelectAnomalies(anomalyFixtureRows(), nil,
		engine.VendorRecommendationsFrom(webVendorResult(), nil, time.Now()))
	var cli bytes.Buffer
	require.NoError(t, engine.RenderAnomaliesAsJSON(&cli, report))
	var want map[string]any
	require.NoError(t, json.Unmarshal(cli.Bytes(), &want))

	assert.Equal(t, want, page)
}

func TestAnomaliesVendorFailureIsNotAnHTTPError(t *testing.T) {
	t.Parallel()

	body := anomalyPageBody(t, SessionOptions{
		AnomalyRecommendations: func(context.Context, []engine.OverviewRow) (*engine.RecommendationsResult, error) {
			return nil, errors.New("plugin at /home/me/.finfocus is gone")
		},
	})
	var got AnomalyPage
	require.NoError(t, json.Unmarshal(body, &got))

	require.Len(t, got.Anomalies, 1, "the drift row stays")
	require.NotNil(t, got.Vendor)
	assert.True(t, got.Vendor.Unavailable)
	assert.Equal(t, []string{"Vendor anomalies unavailable: a plugin's recommendations call failed."}, got.Notes)
	assert.NotContains(t, string(body), "/home/me", "the plugin error stays in the log")
}

func TestAnomaliesWithoutVendorAnomaliesKeepTheBody(t *testing.T) {
	t.Parallel()

	without := anomalyPageBody(t, SessionOptions{})
	empty := anomalyPageBody(t, SessionOptions{
		AnomalyRecommendations: func(context.Context, []engine.OverviewRow) (*engine.RecommendationsResult, error) {
			return &engine.RecommendationsResult{}, nil
		},
	})

	assert.Equal(t, string(without), string(empty))
	var keys map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(without, &keys))
	assert.Len(t, keys, 3, "considered, summary, and anomalies only")
	var page AnomalyPage
	require.NoError(t, json.Unmarshal(without, &page))
	require.Len(t, page.Anomalies, 1)
	assert.Empty(t, page.Anomalies[0].Display.Method, "no method text without the column")
}

func TestAnomaliesVendorFetchEndsWithTheSession(t *testing.T) {
	t.Parallel()

	sessionCtx, closeSession := context.WithCancel(context.Background())
	started := make(chan struct{})
	session := NewSession(sessionCtx, SessionOptions{
		AnomalyRecommendations: func(ctx context.Context, _ []engine.OverviewRow) (*engine.RecommendationsResult, error) {
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		},
	})
	session.SetData(engine.New(nil, nil), anomalyFixtureRows(), engine.DateRange{}, "dev")
	session.Ready(anomalyFixtureRows())
	s := newRunningServer(t, Options{Session: session})

	type answer struct {
		page AnomalyPage
		err  error
	}
	answers := make(chan answer, 1)
	req, err := http.NewRequest(http.MethodGet, s.BaseURL()+"/api/overview/anomalies", nil)
	require.NoError(t, err)
	req.AddCookie(&http.Cookie{Name: s.cookieName(), Value: s.token})
	go func() {
		response, doErr := http.DefaultClient.Do(req)
		if doErr != nil {
			answers <- answer{err: doErr}
			return
		}
		defer response.Body.Close()
		var page AnomalyPage
		decodeErr := json.NewDecoder(response.Body).Decode(&page)
		answers <- answer{page: page, err: decodeErr}
	}()
	<-started
	closeSession()

	got := <-answers
	require.NoError(t, got.err)
	require.NotNil(t, got.page.Vendor)
	assert.True(t, got.page.Vendor.Unavailable, "a cancelled fetch is reported, not waited on")
}
