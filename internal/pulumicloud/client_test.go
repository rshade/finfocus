package pulumicloud

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/esc"
)

func TestClientListAndExport(t *testing.T) {
	t.Parallel()
	page1, err := os.ReadFile("testdata/updates.json")
	require.NoError(t, err)
	page2, err := os.ReadFile("testdata/updates-page2.json")
	require.NoError(t, err)
	export, err := os.ReadFile("testdata/export.json")
	require.NoError(t, err)
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		assert.Equal(t, "token secret", r.Header.Get("Authorization"))
		assert.Equal(t, "application/vnd.pulumi+8", r.Header.Get("Accept"))
		if strings.Contains(r.URL.Path, "/export/") {
			_, _ = w.Write(export)
			return
		}
		assert.Equal(t, "100", r.URL.Query().Get("pageSize"))
		switch r.URL.Query().Get("page") {
		case "1":
			w.Header().Set("ETag", "list-tag")
			_, _ = w.Write(page1)
		case "2":
			_, _ = w.Write(page2)
		default:
			_, _ = w.Write([]byte(`{"updates":[]}`))
		}
	}))
	t.Cleanup(server.Close)
	client := NewClient(esc.Session{Backend: server.URL, Token: "secret"}, server.Client())
	list, err := client.ListUpdates(context.Background(), StackRef{"org", "project", "stack"}, "")
	require.NoError(t, err)
	require.Len(t, list.Updates, 131)
	assert.Equal(t, "list-tag", list.ETag)
	for i := 1; i < len(list.Updates); i++ {
		assert.Greater(t, list.Updates[i-1].Version, list.Updates[i].Version)
	}
	ids, err := client.ExportIdentities(
		context.Background(),
		StackRef{"org", "project", "stack"},
		1,
	)
	require.NoError(t, err)
	require.Len(t, ids, 1)
	assert.Equal(t, int64(4), requests.Load())
}

func TestClientListStopsWhenPulumiSendsNullPage(t *testing.T) {
	t.Parallel()
	var pages atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages.Add(1)
		if r.URL.Query().Get("page") == "1" {
			_, _ = w.Write([]byte(`{"updates":[{"version":2,"kind":"update","startTime":10,"endTime":20}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"updates":null}`))
	}))
	t.Cleanup(server.Close)
	client := NewClient(esc.Session{Backend: server.URL, Token: "secret"}, server.Client())
	list, err := client.ListUpdates(context.Background(), StackRef{"org", "project", "stack"}, "")
	require.NoError(t, err)
	require.Len(t, list.Updates, 1)
	assert.Equal(t, 2, list.Updates[0].Version)
	assert.Equal(t, int64(2), pages.Load())
}

func TestClientErrorsAndRedirect(t *testing.T) {
	t.Parallel()
	for _, code := range []int{400, 401, 403, 404, 429, 500, 503} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Retry-After", "0")
					w.WriteHeader(code)
					_, _ = w.Write([]byte("SECRET-RESPONSE"))
				}),
			)
			t.Cleanup(server.Close)
			client := NewClient(
				esc.Session{Backend: server.URL, Token: "SECRET-TOKEN"},
				server.Client(),
			)
			_, err := client.ListUpdates(
				context.Background(),
				StackRef{"org", "project", "stack"},
				"",
			)
			require.Error(t, err)
			assert.NotContains(t, err.Error(), "SECRET")
			switch code {
			case 401:
				require.ErrorIs(t, err, ErrUnauthorized)
			case 403:
				require.ErrorIs(t, err, ErrForbidden)
			case 404:
				require.ErrorIs(t, err, ErrNotFound)
			case 400:
				require.ErrorIs(t, err, ErrBadRequest)
			}
		})
	}
	var reached atomic.Int64
	target := httptest.NewServer(
		http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) { reached.Add(1) }),
	)
	t.Cleanup(target.Close)
	server := httptest.NewServer(
		http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) },
		),
	)
	t.Cleanup(server.Close)
	_, err := NewClient(
		esc.Session{Backend: server.URL, Token: "secret"},
		server.Client(),
	).ListUpdates(context.Background(), StackRef{"o", "p", "s"}, "")
	require.Error(t, err)
	assert.Zero(t, reached.Load())
}

func TestClientNestedAndConditional(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == "cached" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		if r.URL.Query().Get("page") == "1" {
			_, _ = w.Write(
				[]byte(
					`{"updates":[{"version":3,"info":{"kind":"update","result":"succeeded","startTime":10,"endTime":20}}]}`,
				),
			)
			return
		}
		_, _ = w.Write([]byte(`{"updates":[{"version":3,"kind":"update"}]}`))
	}))
	t.Cleanup(server.Close)
	client := NewClient(esc.Session{Backend: server.URL, Token: "secret"}, server.Client())
	list, err := client.ListUpdates(context.Background(), StackRef{"o", "p", "s"}, "")
	require.NoError(t, err)
	require.Len(t, list.Updates, 1)
	assert.Equal(t, int64(20), list.Updates[0].End)
	assert.Equal(t, "update", list.Updates[0].Kind)
	list, err = client.ListUpdates(context.Background(), StackRef{"o", "p", "s"}, "cached")
	require.NoError(t, err)
	assert.True(t, list.NotModified)
}

func TestClientListDecodesDeploymentMetadata(t *testing.T) {
	t.Parallel()
	const metadata = `"environment":{"git.head":" a91f3c2 ","git.headName":"main\u0007","ci.pr.number":"312",` +
		`"git.author.email":"person@example.com"},"resourceChanges":{"update":1,"same":9}`
	const secret = `"environment":{"git.head":{"4dabf18193072939515e22adb298388d":"x"}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") != "1" {
			_, _ = w.Write([]byte(`{"updates":[]}`))
			return
		}
		_, _ = w.Write([]byte(`{"updates":[` +
			`{"version":4,"kind":"update","result":"succeeded",` + metadata + `},` +
			`{"version":3,"info":{"kind":"update","result":"succeeded",` + metadata + `}},` +
			`{"version":2,"info":{"kind":"update","result":"succeeded"}},` +
			`{"version":1,"info":{"kind":"update","result":"failed",` + secret + `}}]}`))
	}))
	t.Cleanup(server.Close)
	client := NewClient(esc.Session{Backend: server.URL, Token: "secret"}, server.Client())
	list, err := client.ListUpdates(context.Background(), StackRef{"o", "p", "s"}, "")
	require.NoError(t, err)
	require.Len(t, list.Updates, 4)
	for _, update := range list.Updates[:2] {
		assert.Equal(t, "a91f3c2", update.Commit)
		assert.Equal(t, "main", update.Branch)
		assert.Equal(t, "312", update.PullRequest)
		assert.Equal(t, map[string]int{"update": 1, "same": 9}, update.ResourceChanges)
	}
	assert.Empty(t, list.Updates[2].Commit)
	assert.Empty(t, list.Updates[2].ResourceChanges)
	assert.Empty(t, list.Updates[3].Commit)
}

func TestClientRetriesTransientFailures(t *testing.T) {
	t.Parallel()
	for _, code := range []int{http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			t.Parallel()
			var attempts atomic.Int64
			server := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					if attempts.Add(1) < 3 {
						w.Header().Set("Retry-After", "2")
						w.WriteHeader(code)
						return
					}
					_, _ = w.Write([]byte(`{"updates":[]}`))
				}),
			)
			t.Cleanup(server.Close)
			client := NewClient(esc.Session{Backend: server.URL, Token: "secret"}, server.Client()).(*restClient)
			var waits []time.Duration
			client.sleep = func(_ context.Context, delay time.Duration) error { waits = append(waits, delay); return nil }
			_, err := client.ListUpdates(context.Background(), StackRef{"o", "p", "s"}, "")
			require.NoError(t, err)
			assert.Equal(t, int64(3), attempts.Load())
			assert.Equal(t, []time.Duration{2 * time.Second, 2 * time.Second}, waits)
		})
	}
}

func TestClientRetryExhaustionAndDelay(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, header string
		wantDelay    time.Duration
	}{
		{"seconds", "2", 2 * time.Second},
		{"HTTP date", now.Add(5 * time.Second).Format(http.TimeFormat), 5 * time.Second},
		{"no header", "", 0},
		{"invalid header", "bad", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var attempts atomic.Int64
			server := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					attempts.Add(1)
					w.Header().Set("Retry-After", tc.header)
					w.WriteHeader(http.StatusServiceUnavailable)
				}),
			)
			t.Cleanup(server.Close)
			client := NewClient(esc.Session{Backend: server.URL, Token: "secret"}, server.Client()).(*restClient)
			client.now = func() time.Time { return now }
			var waits []time.Duration
			client.sleep = func(_ context.Context, delay time.Duration) error { waits = append(waits, delay); return nil }
			_, err := client.ExportIdentities(context.Background(), StackRef{"o", "p", "s"}, 1)
			var throttled *RateLimitError
			require.ErrorAs(t, err, &throttled)
			assert.Equal(t, int64(3), attempts.Load())
			require.Len(t, waits, 2)
			if tc.wantDelay > 0 {
				assert.Equal(t, []time.Duration{tc.wantDelay, tc.wantDelay}, waits)
				assert.Equal(t, tc.wantDelay, throttled.RetryAfter)
			} else {
				for _, delay := range waits {
					assert.GreaterOrEqual(t, delay, 250*time.Millisecond)
					assert.LessOrEqual(t, delay, time.Second)
				}
			}
		})
	}
}

func TestClientCancellationStopsRetryWait(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var attempts atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.Header().Set("Retry-After", "20")
		w.WriteHeader(http.StatusTooManyRequests)
		cancel()
	}))
	t.Cleanup(server.Close)
	_, err := NewClient(
		esc.Session{Backend: server.URL, Token: "secret"},
		server.Client(),
	).ListUpdates(ctx, StackRef{"o", "p", "s"}, "")
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, int64(1), attempts.Load())
}

func TestClientConditionalHeaderOnlyOnFirstPage(t *testing.T) {
	t.Parallel()
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Query().Get("page") == "1" {
			assert.Equal(t, "stored-etag", r.Header.Get("If-None-Match"))
			_, _ = w.Write([]byte(`{"updates":[{"version":1,"kind":"update"}]}`))
			return
		}
		assert.Empty(t, r.Header.Get("If-None-Match"))
		_, _ = w.Write([]byte(`{"updates":[]}`))
	}))
	t.Cleanup(server.Close)
	list, err := NewClient(
		esc.Session{Backend: server.URL, Token: "t"},
		server.Client(),
	).ListUpdates(context.Background(), StackRef{"o", "p", "s"}, "stored-etag")
	require.NoError(t, err)
	assert.Len(t, list.Updates, 1)
	assert.Equal(t, int64(2), requests.Load())
}

func TestClientNeverRetriesPermanentFailures(t *testing.T) {
	t.Parallel()
	for _, code := range []int{400, 401, 403, 404, 500} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			t.Parallel()
			var attempts atomic.Int64
			server := httptest.NewServer(
				http.HandlerFunc(
					func(w http.ResponseWriter, _ *http.Request) { attempts.Add(1); w.WriteHeader(code) },
				),
			)
			t.Cleanup(server.Close)
			_, err := NewClient(
				esc.Session{Backend: server.URL, Token: "t"},
				server.Client(),
			).ListUpdates(context.Background(), StackRef{"o", "p", "s"}, "")
			require.Error(t, err)
			assert.Equal(t, int64(1), attempts.Load())
		})
	}
}

type countingTransport struct{ calls atomic.Int64 }

func (c *countingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	c.calls.Add(1)
	return nil, http.ErrUseLastResponse
}

func TestClientRefusesInsecureRemoteBackendBeforeAnyRequest(t *testing.T) {
	t.Parallel()
	transport := &countingTransport{}
	client := NewClient(
		esc.Session{Backend: "http://pulumi.example.test", Token: "SECRET-TOKEN"},
		&http.Client{Transport: transport},
	)
	stack := StackRef{"o", "p", "s"}
	_, listErr := client.ListUpdates(context.Background(), stack, "")
	_, exportErr := client.ExportIdentities(context.Background(), stack, 1)
	for _, err := range []error{listErr, exportErr} {
		require.Error(t, err)
		assert.Contains(t, err.Error(), "HTTPS")
		assert.NotContains(t, err.Error(), "SECRET")
	}
	assert.Zero(t, transport.calls.Load())
}

func TestClientExportErrorsMapToTypedErrors(t *testing.T) {
	t.Parallel()
	for code, want := range map[int]error{
		400: ErrBadRequest,
		401: ErrUnauthorized,
		403: ErrForbidden,
		404: ErrNotFound,
	} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(code)
				_, _ = w.Write([]byte(`{"code":` + strconv.Itoa(code) + `,"message":"SECRET-RESPONSE"}`))
			}))
			t.Cleanup(server.Close)
			_, err := NewClient(
				esc.Session{Backend: server.URL, Token: "SECRET-TOKEN"},
				server.Client(),
			).ExportIdentities(context.Background(), StackRef{"o", "p", "s"}, 7)
			require.ErrorIs(t, err, want)
			assert.NotContains(t, err.Error(), "SECRET")
		})
	}
}

func TestClientExportRetriesRateLimitThenSucceeds(t *testing.T) {
	t.Parallel()
	export, err := os.ReadFile("testdata/export.json")
	require.NoError(t, err)
	var attempts atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if attempts.Add(1) == 1 {
			w.Header().Set("Retry-After", "3")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write(export)
	}))
	t.Cleanup(server.Close)
	client := NewClient(esc.Session{Backend: server.URL, Token: "t"}, server.Client()).(*restClient)
	var waits []time.Duration
	client.sleep = func(_ context.Context, delay time.Duration) error { waits = append(waits, delay); return nil }
	ids, err := client.ExportIdentities(context.Background(), StackRef{"o", "p", "s"}, 1)
	require.NoError(t, err)
	assert.Len(t, ids, 1)
	assert.Equal(t, []time.Duration{3 * time.Second}, waits)
}

func TestClientEscapesStackPathSegments(t *testing.T) {
	t.Parallel()
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.EscapedPath())
		if strings.Contains(r.URL.Path, "/export/") {
			_, _ = w.Write([]byte(`{"version":3,"deployment":{"resources":[]}}`))
			return
		}
		_, _ = w.Write([]byte(`{"updates":null}`))
	}))
	t.Cleanup(server.Close)
	client := NewClient(esc.Session{Backend: server.URL, Token: "t"}, server.Client())
	stack := StackRef{"o rg", "p", "a b/c"}
	_, err := client.ListUpdates(context.Background(), stack, "")
	require.NoError(t, err)
	_, err = client.ExportIdentities(context.Background(), stack, 12)
	require.NoError(t, err)
	assert.Equal(t, []string{
		"/api/stacks/o%20rg/p/a%20b%2Fc/updates",
		"/api/stacks/o%20rg/p/a%20b%2Fc/export/12",
	}, paths)
}

func TestClientKeepsBackendPathPrefix(t *testing.T) {
	t.Parallel()
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.EscapedPath())
		if strings.Contains(r.URL.Path, "/export/") {
			_, _ = w.Write([]byte(`{"version":3,"deployment":{"resources":[]}}`))
			return
		}
		_, _ = w.Write([]byte(`{"updates":null}`))
	}))
	t.Cleanup(server.Close)
	client := NewClient(esc.Session{Backend: server.URL + "/gateway/", Token: "t"}, server.Client())
	stack := StackRef{"o", "p", "s"}
	_, err := client.ListUpdates(context.Background(), stack, "")
	require.NoError(t, err)
	_, err = client.ExportIdentities(context.Background(), stack, 2)
	require.NoError(t, err)
	assert.Equal(t, []string{
		"/gateway/api/stacks/o/p/s/updates",
		"/gateway/api/stacks/o/p/s/export/2",
	}, paths)
}

func TestClientExportStopsAtByteLimit(t *testing.T) {
	t.Parallel()
	const limit = 1024
	for _, tc := range []struct {
		name    string
		padding int
		wantErr bool
	}{
		{"within limit", 0, false},
		{"exactly at limit", limit - len(`{"version":3,"deployment":{"resources":[]}}`), false},
		{"one byte over", limit - len(`{"version":3,"deployment":{"resources":[]}}`) + 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var sent atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				body := `{"version":3,"deployment":{"resources":[]}}` + strings.Repeat(" ", tc.padding)
				sent.Store(int64(len(body)))
				_, _ = w.Write([]byte(body))
			}))
			t.Cleanup(server.Close)
			client := NewClient(esc.Session{Backend: server.URL, Token: "t"}, server.Client()).(*restClient)
			client.maxExportBytes = limit
			ids, err := client.ExportIdentities(context.Background(), StackRef{"o", "p", "s"}, 1)
			if tc.wantErr {
				require.ErrorIs(t, err, errExportTooLarge)
				assert.Contains(t, err.Error(), "exceeds 256 MiB limit")
				return
			}
			require.NoError(t, err)
			assert.Empty(t, ids)
		})
	}
}

func TestClientUpdateListStopsAtByteLimit(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"updates":[` + strings.Repeat(`{"version":1},`, 8) + `{"version":2}]}`))
	}))
	t.Cleanup(server.Close)
	client := NewClient(esc.Session{Backend: server.URL, Token: "t"}, server.Client()).(*restClient)
	client.maxUpdateListBytes = 64
	_, err := client.ListUpdates(context.Background(), StackRef{"o", "p", "s"}, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid Pulumi Cloud update-list response")
}

func TestClientRetryAfterBeyondCapFailsFast(t *testing.T) {
	t.Parallel()
	var attempts atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.Header().Set("Retry-After", "86400")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(server.Close)
	client := NewClient(esc.Session{Backend: server.URL, Token: "secret"}, server.Client()).(*restClient)
	client.sleep = func(context.Context, time.Duration) error {
		assert.Fail(t, "a wait beyond the cap must not sleep")
		return nil
	}
	_, err := client.ListUpdates(context.Background(), StackRef{"o", "p", "s"}, "")
	var throttled *RateLimitError
	require.ErrorAs(t, err, &throttled)
	assert.Equal(t, 24*time.Hour, throttled.RetryAfter)
	assert.Equal(t, int64(1), attempts.Load())
}

func TestMetadataClientGetStack(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "/api/stacks/myorg/myproj/dev", r.URL.Path)
		assert.Equal(t, "token secret", r.Header.Get("Authorization"))
		if r.Header.Get("X-Op") == "active" {
			_, _ = w.Write([]byte(`{
				"orgName":"myorg","projectName":"myproj","stackName":"dev",
				"version":42,
				"currentOperation":{"kind":"update","author":"alice","started":1700000000},
				"tags":{"env":"dev"}
			}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"orgName":"myorg","projectName":"myproj","stackName":"dev",
			"version":42,
			"tags":{"env":"dev","finfocus:projected":"10.00 USD"}
		}`))
	}))
	t.Cleanup(server.Close)

	client := NewMetadataClient(esc.Session{Backend: server.URL, Token: "secret"}, server.Client())
	meta, err := client.GetStack(context.Background(), StackRef{"myorg", "myproj", "dev"})
	require.NoError(t, err)
	assert.Equal(t, 42, meta.Version)
	assert.False(t, meta.OperationInProgress)
	assert.Equal(t, map[string]string{"env": "dev", "finfocus:projected": "10.00 USD"}, meta.Tags)

	// Verify CurrentOperation != nil sets OperationInProgress.
	activeClient := newRestClient(esc.Session{Backend: server.URL, Token: "secret"}, server.Client())
	stack, err := activeClient.api.GetStack(
		withCallState(context.Background(), &callState{}),
		"myorg", "myproj", "dev",
		http.Header{"X-Op": {"active"}},
	)
	require.NoError(t, err)
	require.NotNil(t, stack.CurrentOperation)
}

func TestMetadataClientGetStackOperationInProgress(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{
			"orgName":"myorg","projectName":"myproj","stackName":"dev",
			"version":43,
			"currentOperation":{"kind":"update","author":"alice","started":1700000000}
		}`))
	}))
	t.Cleanup(server.Close)

	client := NewMetadataClient(esc.Session{Backend: server.URL, Token: "secret"}, server.Client())
	meta, err := client.GetStack(context.Background(), StackRef{"myorg", "myproj", "dev"})
	require.NoError(t, err)
	assert.Equal(t, 43, meta.Version)
	assert.True(t, meta.OperationInProgress)
}

func TestMetadataClientSetStackTagAndFallbacks(t *testing.T) {
	t.Parallel()
	t.Run("create then update", func(t *testing.T) {
		t.Parallel()
		var seen []string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			seen = append(seen, r.Method+" "+r.URL.Path+" "+string(body))
			w.WriteHeader(http.StatusNoContent)
		}))
		t.Cleanup(server.Close)

		client := NewMetadataClient(esc.Session{Backend: server.URL, Token: "secret"}, server.Client())
		stack := StackRef{"myorg", "myproj", "dev"}
		require.NoError(t, client.SetStackTag(context.Background(), stack, "finfocus:projected", "10.00 USD", false))
		require.NoError(t, client.SetStackTag(context.Background(), stack, "finfocus:projected", "12.00 USD", true))
		require.Len(t, seen, 2)
		assert.Contains(t, seen[0], "POST /api/stacks/myorg/myproj/dev/tags ")
		assert.Contains(t, seen[0], `"finfocus:projected"`)
		assert.Contains(t, seen[1], "PATCH /api/stacks/myorg/myproj/dev/tags/finfocus:projected ")
		assert.Contains(t, seen[1], `"12.00 USD"`)
	})

	t.Run("PATCH 404 falls back to POST", func(t *testing.T) {
		t.Parallel()
		var methods []string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			methods = append(methods, r.Method)
			if r.Method == http.MethodPatch {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}))
		t.Cleanup(server.Close)

		client := NewMetadataClient(esc.Session{Backend: server.URL, Token: "secret"}, server.Client())
		err := client.SetStackTag(
			context.Background(),
			StackRef{"o", "p", "s"},
			"finfocus:mtd",
			"1.00 USD as of 2026-12-01",
			true,
		)
		require.NoError(t, err)
		assert.Equal(t, []string{http.MethodPatch, http.MethodPost}, methods)
	})

	t.Run("POST 409 falls back to PATCH", func(t *testing.T) {
		t.Parallel()
		var methods []string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			methods = append(methods, r.Method)
			if r.Method == http.MethodPost {
				w.WriteHeader(http.StatusConflict)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}))
		t.Cleanup(server.Close)

		client := NewMetadataClient(esc.Session{Backend: server.URL, Token: "secret"}, server.Client())
		err := client.SetStackTag(context.Background(), StackRef{"o", "p", "s"}, "finfocus:unpriced", "5", false)
		require.NoError(t, err)
		assert.Equal(t, []string{http.MethodPost, http.MethodPatch}, methods)
	})
}

func TestMetadataClientDeleteStackTagIdempotent(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodDelete, r.Method)
		if strings.HasSuffix(r.URL.Path, "/tags/finfocus:projected") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)

	client := NewMetadataClient(esc.Session{Backend: server.URL, Token: "secret"}, server.Client())
	stack := StackRef{"o", "p", "s"}

	removed, err := client.DeleteStackTag(context.Background(), stack, "finfocus:projected")
	require.NoError(t, err)
	assert.True(t, removed)

	removed, err = client.DeleteStackTag(context.Background(), stack, "finfocus:mtd")
	require.NoError(t, err)
	assert.False(t, removed)
}

func TestMetadataClientUpsertAnnotationAndRetryBodyRewind(t *testing.T) {
	t.Parallel()
	var bodies []string
	var queries []string
	var paths []string
	var attempts atomic.Int64

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		bodies = append(bodies, string(raw))
		queries = append(queries, r.URL.RawQuery)
		paths = append(paths, r.Method+" "+r.URL.Path)
		if n == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)

	rc := newRestClient(esc.Session{Backend: server.URL, Token: "secret"}, server.Client())
	rc.sleep = func(context.Context, time.Duration) error { return nil }
	payload := map[string]any{"schemaVersion": 1, "currency": "USD"}
	err := rc.UpsertStackAnnotation(
		context.Background(),
		StackRef{"o", "p", "s"},
		"finfocus-cost",
		"finfocus",
		1,
		payload,
	)
	require.NoError(t, err)
	require.Equal(t, int64(2), attempts.Load())
	assert.Equal(t, []string{
		"PATCH /api/stacks/o/p/s/annotations/finfocus-cost",
		"PATCH /api/stacks/o/p/s/annotations/finfocus-cost",
	}, paths)
	assert.Equal(t, []string{"source=finfocus&version=1", "source=finfocus&version=1"}, queries)
	assert.NotEmpty(t, bodies[0])
	assert.Equal(t, bodies[0], bodies[1], "retry must rewind request body identically")

	var decoded map[string]any
	require.NoError(t, json.Unmarshal([]byte(bodies[1]), &decoded))
	assert.InDelta(t, 1.0, decoded["schemaVersion"], 1e-9)
	assert.Equal(t, "USD", decoded["currency"])
}

func TestMetadataClientErrorMappingStripsBodyAndToken(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		code int
		want error
	}{
		{http.StatusConflict, ErrConflict},
		{http.StatusRequestEntityTooLarge, ErrPayloadTooLarge},
		{http.StatusForbidden, ErrForbidden},
	} {
		t.Run(strconv.Itoa(tc.code), func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.code)
				_, _ = w.Write([]byte("SECRET-BODY-LEAK"))
			}))
			t.Cleanup(server.Close)

			client := NewMetadataClient(esc.Session{Backend: server.URL, Token: "SECRET-TOKEN"}, server.Client())
			err := client.UpsertStackAnnotation(
				context.Background(),
				StackRef{"o", "p", "s"},
				"finfocus-cost",
				"finfocus",
				1,
				map[string]int{"v": 1},
			)
			require.ErrorIs(t, err, tc.want)
			assert.NotContains(t, err.Error(), "SECRET")
		})
	}
}
