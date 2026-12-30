// Package webui implements the localhost-only HTTP layer for `finfocus
// --web`. It is a thin transport: all cost, filter, sort, aggregation, and
// estimation behavior lives in internal/engine, internal/viewmodel, and
// internal/cli and is consumed, never reimplemented, here (FR-011a/b).
package webui

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/rs/zerolog"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/logging"
)

const (
	// loopbackAddr is the only address the server ever binds (FR-016a).
	loopbackAddr = "127.0.0.1"
	// sessionCookiePrefix prefixes the per-port session cookie name. The port
	// is part of the name because cookies are not isolated by port: a second
	// `finfocus --web` on another port would otherwise overwrite this cookie.
	sessionCookiePrefix = "finfocus_session_"
	// tokenBytes is the session token entropy: 128 bits, hex-encoded.
	tokenBytes = 16
	// shutdownTimeout bounds the graceful shutdown after interrupt.
	shutdownTimeout = 5 * time.Second
	// readHeaderTimeout bounds how long a client may take to send headers.
	readHeaderTimeout = 10 * time.Second
	// maxPort is the largest valid TCP port.
	maxPort = 65535
)

// Options configures a Server.
type Options struct {
	// Session supplies shared engine and overview pipeline state. Nil creates an empty session.
	Session *Session
	// Port pins the listen port. Zero (the default) lets the kernel assign an
	// ephemeral port; the actual port is reported via Port and URL.
	Port int
	// Logger receives request logs. When nil, a logger is taken from the
	// background context (stderr, info level).
	Logger *zerolog.Logger
	// Logs supplies captured log lines for the Logs page. Nil disables the
	// feature: its routes are not registered.
	Logs LogSource
	// AllowedHosts are extra public names the Host and Origin checks accept,
	// for a same-machine HTTPS proxy such as `tailscale serve`. Each is a plain
	// DNS name with an optional port; wildcards and IP literals are refused.
	// The listener stays on loopback regardless.
	AllowedHosts []string
	// TrustedProxy admits a request without the session token when it comes
	// from a loopback peer, for an allowed host, with a Tailscale-User-Login
	// listed in AllowedUsers. It requires AllowedHosts and AllowedUsers.
	TrustedProxy bool
	// AllowedUsers are the logins TrustedProxy admits. Any local process can
	// reach the loopback port and forge the header, so listing users narrows
	// who the proxy admits, not who can spoof.
	AllowedUsers []string
	// StackName is the Pulumi stack a single-stack dashboard prices. The shell
	// names it so the page shows that stack as a lone tab. Empty for a plan
	// file, a state file, or Terraform, which show no tab.
	StackName string
	// AllowPush enables publishing deployed stack costs to Pulumi Cloud from the
	// Overview view when true (opt-in via --allow-push).
	AllowPush bool
	// CompareStacks computes a comparison between two activated, ready stacks
	// for GET /api/stacks/compare on the multi-stack root server.
	CompareStacks func(ctx context.Context, a, b string) (engine.StackComparison, error)
}

// Server is the localhost-only web UI HTTP server. A per-session token,
// generated at construction, bootstraps an HttpOnly session cookie; every
// other request authenticates by that cookie and a matching Host header.
type Server struct {
	session *Session
	mux     *http.ServeMux
	token   string
	logger  zerolog.Logger
	logs    LogSource

	allowedHosts []allowedHost
	trustedProxy bool
	allowedUsers []string

	reqPort    int
	actualPort atomic.Int32

	listenerMu sync.Mutex
	closed     bool
	listener   net.Listener
	httpServer *http.Server

	// afterRequestByte, when set, runs from the connection read that first
	// receives request bytes, before that read returns to net/http. Tests hold
	// a connection in StateNew after bytes have arrived.
	afterRequestByte func()

	// unusedConns are accepted connections still in StateNew.
	// net/http treats one as busy for five seconds. Shutdown closes one
	// that has not read a request byte instead of waiting out that delay.
	unusedMu       sync.Mutex
	unusedConns    map[net.Conn]struct{}
	unusedDraining bool

	opsOnce sync.Once
	ops     *pluginOps

	// parent and prefix are set on a stack's child server (see AddStack). A
	// child never listens; it holds a session and a handler tree only.
	parent *Server
	prefix string

	stacksMu      sync.RWMutex
	stacks        map[string]*Server
	stackOrder    []string
	stacksClosed  bool
	stackName     string
	allowPush     bool
	compareStacks func(ctx context.Context, a, b string) (engine.StackComparison, error)

	// activate and activated belong to a stack's child server (see
	// StackOptions.Activate and activateStack).
	activate  func()
	activated atomic.Bool
}

// New creates a Server with a fresh 128-bit crypto/rand session token.
func New(opts Options) (*Server, error) {
	if opts.Port < 0 || opts.Port > maxPort {
		return nil, fmt.Errorf("webui: port %d out of range (0-%d): %w", opts.Port, maxPort, ErrInvalidPort)
	}
	hosts, users, err := normalizeAccess(opts.AllowedHosts, opts.TrustedProxy, opts.AllowedUsers)
	if err != nil {
		return nil, fmt.Errorf("webui: %w", err)
	}
	raw := make([]byte, tokenBytes)
	if _, err = rand.Read(raw); err != nil {
		return nil, fmt.Errorf("webui: generate session token: %w", err)
	}
	s := &Server{
		token:   hex.EncodeToString(raw),
		session: opts.Session,
		reqPort: opts.Port,

		allowedHosts:  hosts,
		trustedProxy:  opts.TrustedProxy,
		allowedUsers:  users,
		stackName:     opts.StackName,
		allowPush:     opts.AllowPush,
		compareStacks: opts.CompareStacks,
	}
	if opts.Logs != nil && !isNilLogSource(opts.Logs) {
		s.logs = opts.Logs
	}
	if s.session == nil {
		s.session = NewSession(context.Background(), SessionOptions{})
	}
	s.session.SetPushEnabled(s.allowPush)
	if opts.Logger != nil {
		s.logger = *opts.Logger
	} else {
		s.logger = *logging.FromContext(context.Background())
	}
	s.httpServer = &http.Server{
		Handler:           s.handler(),
		ReadHeaderTimeout: readHeaderTimeout,
		ConnState:         s.trackConnState,
	}
	return s, nil
}

// ErrInvalidPort marks an out-of-range requested port.
var ErrInvalidPort = errors.New("invalid port")

// Listen binds 127.0.0.1 on the requested port (or a kernel-assigned port
// when 0) and resolves the actual port. A busy pinned port fails with an
// error naming the port.
func (s *Server) Listen() error {
	s.listenerMu.Lock()
	defer s.listenerMu.Unlock()
	if s.closed {
		return http.ErrServerClosed
	}
	if s.listener != nil {
		return errors.New("webui: server is already listening")
	}
	listener, err := (&net.ListenConfig{}).Listen(
		context.Background(), "tcp", net.JoinHostPort(loopbackAddr, strconv.Itoa(s.reqPort)),
	)
	if err != nil {
		return fmt.Errorf("webui: port %d on %s is unavailable: %w", s.reqPort, loopbackAddr, err)
	}
	s.listener = listener
	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		_ = listener.Close()
		return fmt.Errorf("webui: listener address %s is not TCP", listener.Addr())
	}
	//nolint:gosec // G115: a bound TCP port is 0-65535, the int32 conversion cannot overflow.
	s.actualPort.Store(int32(addr.Port))
	return nil
}

// Serve accepts connections until Shutdown. It must be called after Listen.
func (s *Server) Serve() error {
	s.listenerMu.Lock()
	listener, closed := s.listener, s.closed
	s.listenerMu.Unlock()
	if closed {
		return http.ErrServerClosed
	}
	if listener == nil {
		return errors.New("webui: Listen must be called before Serve")
	}
	return s.httpServer.Serve(&requestByteListener{
		Listener:  listener,
		afterByte: s.afterRequestByte,
	})
}

// Shutdown gracefully stops the server, waiting for in-flight requests until
// ctx expires. Keep-alives are disabled first so idle browser connections do
// not outlive the drain. Connections that have not read a request byte are
// closed before that drain: net/http treats a new connection as busy for five
// seconds, which would hold interrupt for the whole budget. A partial request
// head stays in StateNew until the head has been fully read, and shutdown may
// still close it. If the graceful drain does not finish in time, the remaining
// connections are force-closed: the server must always stop on interrupt (FR-015).
func (s *Server) Shutdown(ctx context.Context) error {
	if s.httpServer == nil {
		return nil
	}
	s.listenerMu.Lock()
	s.closed = true
	listener := s.listener
	s.listenerMu.Unlock()
	s.dropPluginOps()
	// Cancel every session before joining any, so one stack's slow worker
	// does not hold another stack's cancel back.
	s.session.beginClose()
	children := s.cancelStacks()
	s.session.Close()
	for _, child := range children {
		child.session.Close()
	}
	s.httpServer.SetKeepAlivesEnabled(false)
	s.closeUnusedConns()
	err := s.httpServer.Shutdown(ctx)
	// Shutdown first marks net/http closed, so racing Serve returns ErrServerClosed.
	// Its listener registry does not include a listener bound before Serve.
	var listenerErr error
	if listener != nil {
		if closeErr := listener.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
			listenerErr = fmt.Errorf("webui: close listener: %w", closeErr)
		}
	}
	if err == nil || errors.Is(err, http.ErrServerClosed) {
		return listenerErr
	}
	if cerr := s.httpServer.Close(); cerr != nil {
		return fmt.Errorf("webui: shutdown: %w", errors.Join(err, cerr, listenerErr))
	}
	s.logger.Warn().
		Str("component", "webui").
		Err(err).
		Msg("graceful shutdown timed out; remaining connections force-closed")
	return listenerErr
}

// trackConnState records connections that have not left [http.StateNew] and
// closes one that has not read a request byte once Shutdown has started.
// [http.StateNew] lasts until the request head has been fully read. A partial
// head stays in that state, and shutdown may still close it.
func (s *Server) trackConnState(conn net.Conn, state http.ConnState) {
	s.unusedMu.Lock()
	defer s.unusedMu.Unlock()
	if state == http.StateNew {
		if s.unusedDraining && !requestBytesStarted(conn) {
			_ = conn.Close()
			return
		}
		if s.unusedConns == nil {
			s.unusedConns = make(map[net.Conn]struct{})
		}
		s.unusedConns[conn] = struct{}{}
		return
	}
	delete(s.unusedConns, conn)
}

// closeUnusedConns marks shutdown and closes every tracked connection that
// has not read a request byte. One accepted afterwards is closed from
// trackConnState. The first byte does not hand the connection to the drain:
// a partial head remains [http.StateNew] until the head is fully read, and
// shutdown may still close it.
func (s *Server) closeUnusedConns() {
	s.unusedMu.Lock()
	defer s.unusedMu.Unlock()
	s.unusedDraining = true
	for conn := range s.unusedConns {
		if requestBytesStarted(conn) {
			continue
		}
		_ = conn.Close()
	}
	s.unusedConns = nil
}

// requestByteListener records whether an accepted connection has read any
// request bytes. [http.Server] keeps the connection in [http.StateNew] until
// the request head has been fully read.
type requestByteListener struct {
	net.Listener

	afterByte func()
}

func (l *requestByteListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &requestByteConn{Conn: conn, afterByte: l.afterByte}, nil
}

type requestByteConn struct {
	net.Conn

	started   atomic.Bool
	afterByte func()
}

func (c *requestByteConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 && c.started.CompareAndSwap(false, true) && c.afterByte != nil {
		c.afterByte()
	}
	return n, err
}

// CloseWrite half-closes the underlying TCP connection. net/http type-asserts
// the accepted connection to send FIN before it closes a socket that still
// has unread request bytes, so the client can read the response.
func (c *requestByteConn) CloseWrite() error {
	closer, ok := c.Conn.(interface{ CloseWrite() error })
	if !ok {
		return errors.ErrUnsupported
	}
	return closer.CloseWrite()
}

func requestBytesStarted(conn net.Conn) bool {
	counted, ok := conn.(*requestByteConn)
	return ok && counted.started.Load()
}

// Run listens, then serves until ctx is canceled or SIGINT/SIGTERM arrives.
func (s *Server) Run(ctx context.Context) error {
	if err := s.Listen(); err != nil {
		return err
	}
	return s.ServeUntilInterrupt(ctx)
}

// ServeUntilInterrupt serves on the bound listener and blocks until ctx is
// canceled or SIGINT/SIGTERM arrives, then shuts down gracefully. It is the
// only owner of that signal handling. SIGTERM must take this path: it is how
// process supervisors stop the dashboard, and only this path stops plugin
// children. Once shutdown begins it stops catching both signals, so a second
// SIGINT or SIGTERM takes the default action and ends the process.
func (s *Server) ServeUntilInterrupt(ctx context.Context) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	serveErr := make(chan error, 1)
	go func() {
		err := s.Serve()
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		serveErr <- err
	}()

	select {
	case <-ctx.Done():
		stop()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := s.Shutdown(shutdownCtx); err != nil {
			return err
		}
		return <-serveErr
	case err := <-serveErr:
		return err
	}
}

// Port returns the actual bound port. It is 0 until Listen has run.
func (s *Server) Port() int {
	if s.parent != nil {
		return s.parent.Port()
	}
	return int(s.actualPort.Load())
}

// Addr returns the bound listener address, or nil before Listen.
func (s *Server) Addr() net.Addr {
	if s.listener == nil {
		return nil
	}
	return s.listener.Addr()
}

// BaseURL is the server's origin, e.g. http://127.0.0.1:8080.
func (s *Server) BaseURL() string {
	return "http://" + net.JoinHostPort(loopbackAddr, strconv.Itoa(s.Port()))
}

// URL is the bootstrap URL to print and open in the browser: the base URL
// with the session token in the query string (FR-002, FR-016).
func (s *Server) URL() string {
	return s.BaseURL() + "/?token=" + s.token
}

// cookieName returns the per-port session cookie name.
func (s *Server) cookieName() string {
	return sessionCookiePrefix + strconv.Itoa(s.Port())
}

// handler builds the route tree behind the hardening middleware. Order:
// security headers (every response) → Host check → request log → session
// auth → Origin/Content-Type checks → routes.
func (s *Server) handler() http.Handler {
	if s.mux == nil {
		s.mux = s.buildMux()
	}

	return s.securityHeaders(
		s.hostCheck(
			s.requestLog(
				s.authenticate(
					s.requestHardening(s.dispatch(s.mux)),
				),
			),
		),
	)
}

// buildMux registers every route on a fresh mux. The root server and each
// stack's child server get their own tree over their own session.
func (s *Server) buildMux() *http.ServeMux {
	mux := http.NewServeMux()
	s.registerOverview(mux)
	s.registerCost(mux)
	s.registerCarbon(mux)
	s.registerEstimate(mux)
	s.registerRecommendations(mux)
	s.registerForecast(mux)
	s.registerCluster(mux)
	mux.HandleFunc("POST /api/policy/check", s.handlePolicyCheck)
	s.registerHistory(mux)
	s.registerAssets(mux)
	s.registerConfig(mux)
	s.registerPlugins(mux)
	s.registerLogs(mux)
	if s.parent == nil {
		s.registerStacks(mux)
	}
	mux.HandleFunc("/", s.handleRoot)
	mux.Handle("/static/zerolog-viewer/",
		http.StripPrefix("/static/zerolog-viewer/", staticHandler(viewerFiles())))
	mux.Handle("/static/", http.StripPrefix("/static/", staticHandler(staticFiles())))
	return mux
}

// contentSecurityPolicy loads only same-origin resources and forbids framing,
// a <base> element, plugins, and form posts to another origin. The SPA uses
// none of those.
const contentSecurityPolicy = "default-src 'self'; base-uri 'none'; form-action 'self'; " +
	"frame-ancestors 'none'; object-src 'none'"

// securityHeaders sets the contract response headers on every response,
// including rejections: no caching, no referrer, no MIME sniffing, a self-only
// CSP that also refuses framing (the SPA loads no inline script and nothing
// from a CDN), and a same-origin opener
// policy. Without that policy, a page on another site that opened the
// dashboard with window.open keeps a handle to it and can change its address
// fragment, which starts the stack the fragment names, with no request the
// server could refuse.
func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

// hostCheck rejects requests whose Host header is not exactly this server's
// 127.0.0.1:<port> or localhost:<port>, or an exact allowed proxy host
// (DNS-rebinding defense).
func (s *Server) hostCheck(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		port := strconv.Itoa(s.Port())
		switch r.Host {
		case net.JoinHostPort(loopbackAddr, port), net.JoinHostPort("localhost", port):
			next.ServeHTTP(w, r)
		default:
			if matchAllowedHost(s.allowedHosts, r.Host) {
				next.ServeHTTP(w, r)
				return
			}
			s.writeError(w, http.StatusForbidden, "forbidden", "host header is not this server")
		}
	})
}

// statusRecorder captures the response status for request logging.
type statusRecorder struct {
	http.ResponseWriter

	status int
}

// WriteHeader records the response status before forwarding it to the underlying writer.
func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// Unwrap exposes the underlying ResponseWriter so [http.ResponseController]
// (and middleware) can reach optional interfaces such as [http.Flusher].
func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

// requestLog records method, path without query string, and status. The
// session token lives in the query string and request bodies carry
// passphrases and estimate overrides, so neither is ever logged (FR-016).
func (s *Server) requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(stackRoutePath(r.URL.Path), logsPathPrefix) {
			next.ServeHTTP(w, r)
			return
		}
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.logger.Info().
			Ctx(r.Context()).
			Str("component", "webui").
			Str("operation", "http_request").
			Str("method", r.Method).
			Str("path", r.URL.Path).
			Int("status", rec.status).
			Msg("request")
	})
}

// authenticate guards every route with the per-port session cookie. The one
// exception is the token bootstrap: GET / with a ?token= query, which
// handleRoot validates. The token stays valid for the server's lifetime so a
// second tab or a reload with the printed URL works. With TrustedProxy, a
// request that passes identityAuthenticated needs no cookie.
func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && s.isBootstrapPath(r.URL.Path) && r.URL.Query().Has("token") {
			next.ServeHTTP(w, r)
			return
		}
		if s.identityAuthenticated(r) {
			next.ServeHTTP(w, r)
			return
		}
		cookie, err := r.Cookie(s.cookieName())
		if err != nil || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(s.token)) != 1 {
			s.writeError(w, http.StatusUnauthorized,
				"unauthorized", "valid session cookie required; open the URL printed in the terminal")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requestHardening rejects state-changing requests that do not come from the
// SPA itself. SameSite=Strict does not separate two localhost ports, so every
// state-changing method requires a same-origin Origin header and a JSON
// Content-Type; a GET that carries an Origin header must match too. Some GETs
// call plugins and record history, and a page on another localhost port can
// send one with the cookie and no Origin (an <img>), so browser requests whose
// Sec-Fetch-Site is neither same-origin nor a direct navigation are refused,
// except a followed link to the root shell (isShellNavigation).
func (s *Server) requestHardening(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Sec-Fetch-Site") {
		case "", "same-origin", "none":
		case "same-site", "cross-site":
			if !isShellNavigation(r) {
				s.writeError(w, http.StatusForbidden, "forbidden", "request is not from this server")
				return
			}
		default:
			s.writeError(w, http.StatusForbidden, "forbidden", "request is not from this server")
			return
		}
		origin := r.Header.Get("Origin")
		if origin != "" && !s.isOwnOrigin(origin) {
			s.writeError(w, http.StatusForbidden, "forbidden", "origin is not this server")
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			// Read-only methods need no further checks.
		default:
			if origin == "" {
				s.writeError(w, http.StatusForbidden, "forbidden", "origin header required")
				return
			}
			mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || mediaType != "application/json" {
				s.writeError(w, http.StatusUnsupportedMediaType,
					"unsupported_media_type", "Content-Type must be application/json")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// fromOtherSite reports whether the browser says r came from another site,
// including another port on the same host.
func fromOtherSite(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-site", "cross-site":
		return true
	default:
		return false
	}
}

// otherSiteMeta tells the root shell it was opened from a link on another
// site. The browser then ignores the route in the address, opens Overview,
// which only reads data the server already loaded, and with several stacks
// starts none until the user picks a tab.
const otherSiteMeta = `<meta name="finfocus-opened-from" content="other-site">`

// openedFromMeta is otherSiteMeta for a root page requested from another site,
// and empty otherwise. A page under /s/<name>/ is never admitted from another
// site.
func (s *Server) openedFromMeta(r *http.Request) string {
	if s.parent != nil || !fromOtherSite(r) {
		return ""
	}
	return otherSiteMeta
}

// isShellNavigation reports whether r is a top-level page load of the root
// shell, as a browser sends when a user follows a link from another site. The
// root shell starts nothing on the server, and the browser sets the Sec-Fetch
// headers itself, so no page can send them from an <img>, a fetch, or a frame.
// /s/<name>/ is excluded because loading it activates that stack. The shell
// would otherwise act on the route in the address fragment, so handleRoot
// marks such a page (openedFromMeta).
func isShellNavigation(r *http.Request) bool {
	return r.Method == http.MethodGet &&
		r.URL.Path == "/" &&
		r.Header.Get("Sec-Fetch-Mode") == "navigate" &&
		r.Header.Get("Sec-Fetch-Dest") == "document"
}

// isOwnOrigin reports whether origin is this server's own origin on either
// loopback hostname, or the HTTPS origin of an allowed proxy host.
func (s *Server) isOwnOrigin(origin string) bool {
	port := strconv.Itoa(s.Port())
	return origin == "http://"+net.JoinHostPort(loopbackAddr, port) ||
		origin == "http://"+net.JoinHostPort("localhost", port) ||
		matchAllowedOrigin(s.allowedHosts, origin)
}

// basePlaceholder is the empty prefix meta tag in index.html. The frontend
// reads it to build every network URL (CSP forbids an inline script), and
// handleRoot fills it with the stack prefix, which is empty at the root.
const basePlaceholder = `<meta name="finfocus-base" content="">`

// handleRoot serves the SPA shell. With a ?token= query it validates the
// token (constant-time) and answers 303 to / with the session cookie set, so
// the token leaves the address bar and browser history. Without a query it
// serves index.html to the cookie-authenticated session.
func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		s.writeError(w, http.StatusNotFound, "not_found", "unknown path")
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		s.writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "GET only")
		return
	}
	if r.URL.Query().Has("token") {
		if !s.validToken(r.URL.Query().Get("token")) {
			s.rejectInvalidToken(w)
			return
		}
		//nolint:gosec // G124: Secure is set only behind an HTTPS proxy (X-Forwarded-Proto).
		// Plain loopback HTTP would drop the session if it were always set (http-api.md).
		http.SetCookie(w, &http.Cookie{
			Name:     s.cookieName(),
			Value:    s.token,
			Path:     "/",
			HttpOnly: true,
			Secure:   s.forwardedHTTPS(r),
			SameSite: http.SameSiteStrictMode,
		})
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	data, err := fs.ReadFile(staticFiles(), "index.html")
	if err != nil || !bytes.Contains(data, []byte(basePlaceholder)) {
		s.writeError(w, http.StatusInternalServerError, "internal", "SPA shell unavailable")
		return
	}
	if s.parent != nil {
		s.activateSelf()
	}
	data = bytes.Replace(
		data,
		[]byte(basePlaceholder),
		[]byte(
			`<meta name="finfocus-base" content="`+html.EscapeString(s.prefix)+`">`+s.stacksMeta()+s.openedFromMeta(r),
		),
		1,
	)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(data))
}

func (s *Server) validToken(candidate string) bool {
	return subtle.ConstantTimeCompare([]byte(candidate), []byte(s.token)) == 1
}

func (s *Server) rejectInvalidToken(w http.ResponseWriter) {
	s.writeError(w, http.StatusUnauthorized,
		"unauthorized", "invalid session token; open the URL printed in the terminal")
}

// apiError is the contract error shape: { error, code }.
type apiError struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

// writeError answers with the contract JSON error shape.
func (s *Server) writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(apiError{Error: message, Code: code}); err != nil {
		s.logger.Debug().Str("component", "webui").Err(err).Msg("encode error response")
	}
}

// Handle registers additional engine-backed endpoints before Serve starts.
// Every registered handler receives the same authentication and hardening middleware.
// It targets the root tree only; a stack's tree is built by AddStack.
func (s *Server) Handle(pattern string, handler http.Handler) { s.mux.Handle(pattern, handler) }
