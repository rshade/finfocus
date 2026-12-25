package webui

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
)

type stacksBody struct {
	Stacks []StackEntry `json:"stacks"`
}

func authPostJSON(t *testing.T, s *Server, cookie *http.Cookie, path, origin string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(
		context.Background(), http.MethodPost, s.BaseURL()+path, strings.NewReader("{}"))
	require.NoError(t, err)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	req.Header.Set("Content-Type", "application/json")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := noRedirectClient().Do(req)
	require.NoError(t, err)
	defer func() { assert.NoError(t, resp.Body.Close()) }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp, string(body)
}

func decodeStacks(t *testing.T, body string) []StackEntry {
	t.Helper()
	var parsed stacksBody
	require.NoError(t, json.Unmarshal([]byte(body), &parsed))
	return parsed.Stacks
}

func TestStacksListIsEmptyWithNoneRegistered(t *testing.T) {
	t.Parallel()
	s := newRunningServer(t, Options{Session: readySession(t, "urn::root")})
	cookie := bootstrapSession(t, s)

	resp, body := authGet(t, s, cookie, "/api/stacks")
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.JSONEq(t, `{"stacks":[]}`, body)
}

func TestStacksListReportsOrderAndState(t *testing.T) {
	t.Parallel()
	prod := readySession(t, "urn::prod")
	s := newRunningServer(t, Options{Session: readySession(t, "urn::root")})
	require.NoError(t, s.AddStack("prod", StackOptions{Session: prod}))
	require.NoError(t, s.AddStack("dev", StackOptions{Session: NewSession(context.Background(), SessionOptions{})}))
	cookie := bootstrapSession(t, s)

	_, body := authGet(t, s, cookie, "/api/stacks")
	assert.Equal(t, []StackEntry{
		{Name: "prod", State: StackStateIdle},
		{Name: "dev", State: StackStateIdle},
	}, decodeStacks(t, body))

	_, ok := s.activateStack("prod")
	require.True(t, ok)
	_, body = authGet(t, s, cookie, "/api/stacks")
	assert.Equal(t, []StackEntry{
		{Name: "prod", State: StackStateReady},
		{Name: "dev", State: StackStateIdle},
	}, decodeStacks(t, body))
}

func TestStackActivateIsIdempotentAndRunsOnce(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	s := newRunningServer(t, Options{Session: readySession(t, "urn::root")})
	require.NoError(t, s.AddStack("dev", StackOptions{
		Session:  NewSession(context.Background(), SessionOptions{}),
		Activate: func() { calls.Add(1) },
	}))
	cookie := bootstrapSession(t, s)

	for range 3 {
		resp, body := authPostJSON(t, s, cookie, "/api/stacks/dev/activate", s.BaseURL())
		assert.Equal(t, http.StatusAccepted, resp.StatusCode)
		assert.JSONEq(t, `{"name":"dev","state":"loading"}`, body)
	}
	assert.Equal(t, int32(1), calls.Load())
}

func TestStackPageActivatesOnlyItsOwnStack(t *testing.T) {
	t.Parallel()
	var devCalls, prodCalls atomic.Int32
	s := newRunningServer(t, Options{Session: readySession(t, "urn::root")})
	require.NoError(t, s.AddStack("dev", StackOptions{
		Session:  NewSession(context.Background(), SessionOptions{}),
		Activate: func() { devCalls.Add(1) },
	}))
	require.NoError(t, s.AddStack("prod", StackOptions{
		Session:  NewSession(context.Background(), SessionOptions{}),
		Activate: func() { prodCalls.Add(1) },
	}))
	cookie := bootstrapSession(t, s)

	resp, _ := authGet(t, s, cookie, "/")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	resp, _ = authGet(t, s, cookie, "/s/prod/api/overview/budget")
	require.NotEqual(t, http.StatusNotFound, resp.StatusCode)
	assert.Zero(t, devCalls.Load(), "the root page starts no stack")
	assert.Zero(t, prodCalls.Load(), "an API request under a stack does not start it")

	for range 2 {
		resp, _ = authGet(t, s, cookie, "/s/prod/")
		require.Equal(t, http.StatusOK, resp.StatusCode)
	}
	assert.Equal(t, int32(1), prodCalls.Load(), "opening the stack's page starts it once")
	assert.Zero(t, devCalls.Load())

	_, body := authGet(t, s, cookie, "/api/stacks")
	assert.JSONEq(t, `{"stacks":[{"name":"dev","state":"idle"},{"name":"prod","state":"loading"}]}`, body)
}

func TestStackActivateUnknownOrInvalidNameIs404(t *testing.T) {
	t.Parallel()
	s := newStackServer(t)
	cookie := bootstrapSession(t, s)

	for _, name := range []string{"nope", "bad$name", "a%2Fb", "a b"} {
		resp, body := authPostJSON(t, s, cookie, "/api/stacks/"+name+"/activate", s.BaseURL())
		assert.Equal(t, http.StatusNotFound, resp.StatusCode, name)
		assert.JSONEq(t, `{"error":"unknown stack","code":"not_found"}`, body, name)
	}
}

func TestStacksRoutesNeedAuthenticationAndOrigin(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	s := newRunningServer(t, Options{Session: readySession(t, "urn::root")})
	require.NoError(t, s.AddStack("dev", StackOptions{Activate: func() { calls.Add(1) }}))
	cookie := bootstrapSession(t, s)

	resp, body := authGet(t, s, nil, "/api/stacks")
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	assert.Contains(t, body, `"code":"unauthorized"`)

	resp, body = authPostJSON(t, s, nil, "/api/stacks/dev/activate", s.BaseURL())
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	assert.Contains(t, body, `"code":"unauthorized"`)

	resp, _ = authPostJSON(t, s, cookie, "/api/stacks/dev/activate", "http://evil.example")
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	resp, _ = authPostJSON(t, s, cookie, "/api/stacks/dev/activate", "")
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)

	assert.Zero(t, calls.Load(), "a rejected request must not start the stack")
}

func TestStacksRoutesAreRootOnly(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	s := newRunningServer(t, Options{Session: readySession(t, "urn::root")})
	require.NoError(t, s.AddStack("dev", StackOptions{
		Session:  readySession(t, "urn::dev"),
		Activate: func() { calls.Add(1) },
	}))
	cookie := bootstrapSession(t, s)

	resp, body := authGet(t, s, cookie, "/s/dev/api/stacks")
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	assert.NotContains(t, body, `"stacks"`)

	resp, _ = authPostJSON(t, s, cookie, "/s/dev/api/stacks/dev/activate", s.BaseURL())
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	assert.Zero(t, calls.Load())
}

func TestShellListsStacksOnlyOnTheRootWithTwoOrMore(t *testing.T) {
	t.Parallel()
	const stacksMeta = `<meta name="finfocus-stacks"`

	none := newRunningServer(t, Options{Session: readySession(t, "urn::root")})
	one := newRunningServer(t, Options{Session: readySession(t, "urn::root")})
	require.NoError(t, one.AddStack("dev", StackOptions{}))
	several := newRunningServer(t, Options{Session: readySession(t, "urn::root")})
	for _, name := range []string{"prod", "dev", "test"} {
		require.NoError(t, several.AddStack(name, StackOptions{}))
	}

	tests := []struct {
		name   string
		server *Server
		path   string
		want   string
	}{
		{"no stacks", none, "/", ""},
		{"one stack is the single-stack page", one, "/", ""},
		{
			"several stacks, in registration order", several, "/",
			`<meta name="finfocus-stacks" content="prod,dev,test">`,
		},
		{"a stack's own page never lists stacks", several, "/s/dev/", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cookie := bootstrapSession(t, tt.server)
			resp, body := authGet(t, tt.server, cookie, tt.path)
			require.Equal(t, http.StatusOK, resp.StatusCode)
			assert.Contains(t, body, `<meta name="finfocus-base"`)
			if tt.want == "" {
				assert.NotContains(t, body, stacksMeta)
				return
			}
			assert.Contains(t, body, tt.want)
		})
	}
}

// A shell loaded by following a link from another site must not act on the
// route that link names, so the root page says how it was opened (#2292): the
// browser then opens Overview and, with several stacks, waits for a tab pick.
// A typed address, a same-origin load, and a stack's own page carry no marker.
func TestShellMarksOnlyALinkFromAnotherSite(t *testing.T) {
	t.Parallel()
	const marker = `<meta name="finfocus-opened-from" content="other-site">`

	single := newRunningServer(t, Options{Session: readySession(t, "urn::root"), StackName: "dev"})
	several := newRunningServer(t, Options{Session: readySession(t, "urn::root")})
	for _, name := range []string{"dev", "prod"} {
		require.NoError(t, several.AddStack(name, StackOptions{}))
	}

	tests := []struct {
		name   string
		server *Server
		path   string
		site   string
		want   bool
	}{
		{name: "link from another site", server: several, path: "/", site: "cross-site", want: true},
		{name: "link from another localhost port", server: several, path: "/", site: "same-site", want: true},
		{name: "typed address", server: several, path: "/", site: "none"},
		{name: "same origin", server: several, path: "/", site: "same-origin"},
		{name: "no fetch metadata", server: several, path: "/"},
		{name: "single stack from another site", server: single, path: "/", site: "cross-site", want: true},
		{name: "a stack's own page", server: several, path: "/s/dev/", site: "none"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cookie := bootstrapSession(t, tt.server)
			req, err := http.NewRequestWithContext(
				context.Background(),
				http.MethodGet,
				tt.server.BaseURL()+tt.path,
				nil,
			)
			require.NoError(t, err)
			req.AddCookie(cookie)
			req.Header.Set("Sec-Fetch-Mode", "navigate")
			req.Header.Set("Sec-Fetch-Dest", "document")
			if tt.site != "" {
				req.Header.Set("Sec-Fetch-Site", tt.site)
			}
			resp, err := noRedirectClient().Do(req)
			require.NoError(t, err)
			defer func() { assert.NoError(t, resp.Body.Close()) }()
			require.Equal(t, http.StatusOK, resp.StatusCode)
			data, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			if tt.want {
				assert.Contains(t, string(data), marker)
				return
			}
			assert.NotContains(t, string(data), `finfocus-opened-from`)
		})
	}
}

// The single-stack page names the Pulumi stack it prices, so the browser shows
// a one-tab bar at boot without a request (#2088). A plan file, state file, or
// Terraform run has no stack name and shows no tab. The name is display text,
// so it may be org-qualified and is always escaped.
func TestShellNamesTheSingleStack(t *testing.T) {
	t.Parallel()
	const singleMeta = `<meta name="finfocus-stack"`

	named := newRunningServer(t, Options{Session: readySession(t, "urn::root"), StackName: "dev"})
	qualified := newRunningServer(t, Options{Session: readySession(t, "urn::root"), StackName: `acme/"web"/dev`})
	unnamed := newRunningServer(t, Options{Session: readySession(t, "urn::root")})
	several := newRunningServer(t, Options{Session: readySession(t, "urn::root"), StackName: "dev"})
	for _, name := range []string{"prod", "dev"} {
		require.NoError(t, several.AddStack(name, StackOptions{}))
	}

	tests := []struct {
		name   string
		server *Server
		path   string
		want   string
	}{
		{"a named stack", named, "/", `<meta name="finfocus-stack" content="dev">`},
		{
			"an org-qualified name is escaped", qualified, "/",
			`<meta name="finfocus-stack" content="acme/&#34;web&#34;/dev">`,
		},
		{"no stack name", unnamed, "/", ""},
		{"several stacks keep their list instead", several, "/", ""},
		{"a stack's own page names nothing", several, "/s/dev/", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cookie := bootstrapSession(t, tt.server)
			resp, body := authGet(t, tt.server, cookie, tt.path)
			require.Equal(t, http.StatusOK, resp.StatusCode)
			if tt.want == "" {
				assert.NotContains(t, body, singleMeta)
				return
			}
			assert.Contains(t, body, tt.want)
			assert.NotContains(t, body, `<meta name="finfocus-stacks"`)
		})
	}
}

// A stack list served through `tailscale serve` (--allowed-host,
// --trusted-proxy, --allowed-user) admits the identity header on the stack
// list, activation, and every stack's own tree, and refuses an unlisted login
// on each of them.
func TestStacksRoutesAdmitTrustedProxyIdentity(t *testing.T) {
	t.Parallel()
	const loopbackPeer = "127.0.0.1:50000"
	var activations atomic.Int32
	opts := trustedOptions()
	opts.Session = readySession(t, "urn::root")
	s, err := New(opts)
	require.NoError(t, err)
	require.NoError(t, s.AddStack("dev", StackOptions{
		Session:  readySession(t, "urn::dev"),
		Activate: func() { activations.Add(1) },
	}))
	require.NoError(t, s.AddStack("prod", StackOptions{Session: readySession(t, "urn::prod")}))

	request := func(method, path, login string) *http.Request {
		req := identityRequest(method, proxyHost, login)
		req.URL.Path = path
		if method == http.MethodPost {
			req = withHeader(withOrigin(req, "https://"+proxyHost), "Content-Type", "application/json")
		}
		return req
	}
	tests := []struct {
		method string
		path   string
		want   int
	}{
		{method: http.MethodGet, path: "/api/stacks", want: http.StatusOK},
		{method: http.MethodPost, path: "/api/stacks/dev/activate", want: http.StatusAccepted},
		{method: http.MethodGet, path: "/s/dev/", want: http.StatusOK},
		{method: http.MethodGet, path: "/s/prod/api/overview/budget", want: http.StatusOK},
	}
	for _, tt := range tests {
		admitted := serve(t, s, request(tt.method, tt.path, proxyUser), loopbackPeer)
		assert.Equal(t, tt.want, admitted.Code, tt.path)
		assert.Empty(t, admitted.Result().Cookies(), "identity admission must not issue a cookie: %s", tt.path)

		refused := serve(t, s, request(tt.method, tt.path, "mallory@example.com"), loopbackPeer)
		assert.Equal(t, http.StatusUnauthorized, refused.Code, tt.path)
	}
	assert.Equal(t, int32(1), activations.Load(), "only the admitted activation runs the stack")
}

func TestStackCompare_ReadyStacks(t *testing.T) {
	t.Parallel()

	dev := NewSession(context.Background(), SessionOptions{})
	dev.Ready([]engine.OverviewRow{{
		URN:           "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
		Type:          "aws:ec2/instance:Instance",
		ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 50, Currency: "USD"},
	}})
	prod := NewSession(context.Background(), SessionOptions{})
	prod.Ready([]engine.OverviewRow{{
		URN:           "urn:pulumi:prod::app::aws:ec2/instance:Instance::web",
		Type:          "aws:ec2/instance:Instance",
		ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 200, Currency: "USD"},
	}})

	s := newRunningServer(t, Options{
		Session: readySession(t, "urn::root"),
		CompareStacks: func(_ context.Context, a, b string) (engine.StackComparison, error) {
			return engine.CompareStacks(dev.Rows(), prod.Rows(), engine.CompareOptions{
				StackA: a,
				StackB: b,
				Basis:  engine.CompareBasisProjected,
			})
		},
	})
	require.NoError(t, s.AddStack("dev", StackOptions{Session: dev}))
	require.NoError(t, s.AddStack("prod", StackOptions{Session: prod}))
	_, ok := s.activateStack("dev")
	require.True(t, ok)
	_, ok = s.activateStack("prod")
	require.True(t, ok)
	cookie := bootstrapSession(t, s)

	resp, body := authGet(t, s, cookie, "/api/stacks/compare?a=dev&b=prod")
	require.Equal(t, http.StatusOK, resp.StatusCode, body)

	var decoded engine.StackComparison
	require.NoError(t, json.Unmarshal([]byte(body), &decoded))
	assert.Equal(t, "app", decoded.Project)
	assert.Equal(t, "dev", decoded.StackA)
	assert.Equal(t, "prod", decoded.StackB)
	require.NotNil(t, decoded.Gap)
	assert.InDelta(t, 150.0, *decoded.Gap, 1e-6)
}

func TestStackCompare_ErrorsAndNotReady(t *testing.T) {
	t.Parallel()

	var devActivations atomic.Int32
	dev := NewSession(context.Background(), SessionOptions{})
	prod := readySession(t, "urn:pulumi:prod::app::t::web")

	s := newRunningServer(t, Options{
		Session: readySession(t, "urn::root"),
		CompareStacks: func(_ context.Context, a, b string) (engine.StackComparison, error) {
			t.Fatalf("compare callback must not run for invalid or unready stacks (%s, %s)", a, b)
			return engine.StackComparison{}, nil
		},
	})
	require.NoError(t, s.AddStack("dev", StackOptions{
		Session:  dev,
		Activate: func() { devActivations.Add(1) },
	}))
	require.NoError(t, s.AddStack("prod", StackOptions{Session: prod}))
	_, ok := s.activateStack("prod")
	require.True(t, ok)
	cookie := bootstrapSession(t, s)

	tests := []struct {
		name     string
		query    string
		wantCode int
		wantErr  string
	}{
		{name: "missing params", query: "", wantCode: http.StatusBadRequest, wantErr: "bad_request"},
		{name: "missing b", query: "?a=dev", wantCode: http.StatusBadRequest, wantErr: "bad_request"},
		{name: "same stack", query: "?a=prod&b=prod", wantCode: http.StatusBadRequest, wantErr: "bad_request"},
		{name: "unknown stack", query: "?a=prod&b=nope", wantCode: http.StatusNotFound, wantErr: "not_found"},
		{
			name:     "unready idle stack",
			query:    "?a=dev&b=prod",
			wantCode: http.StatusServiceUnavailable,
			wantErr:  "not_ready",
		},
	}

	t.Cleanup(func() {
		assert.Zero(t, devActivations.Load(), "compare must never activate an idle stack")
	})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			resp, body := authGet(t, s, cookie, "/api/stacks/compare"+tt.query)
			assert.Equal(t, tt.wantCode, resp.StatusCode, body)
			assert.Contains(t, body, tt.wantErr)
		})
	}
}
