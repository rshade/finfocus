package webui

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// holdListener stalls a successful Accept until release is closed. A nil
// release returns the connection immediately. The stall sits after the TCP
// handshake, so Dial has returned while [http.Server] has not recorded the
// connection yet. held, when non-nil, is signaled once the connection is in
// hand and before the stall.
type holdListener struct {
	net.Listener

	release <-chan struct{}
	held    chan<- struct{}
}

func (l holdListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil || l.release == nil {
		return conn, err
	}
	if l.held != nil {
		l.held <- struct{}{}
	}
	<-l.release
	return conn, nil
}

// serveUnused dials one connection that sends nothing. release, when non-nil,
// holds that connection inside Accept until it is closed. held is signaled
// after the handshake and before that wait.
func serveUnused(t *testing.T, s *Server, release <-chan struct{}, held chan<- struct{}) <-chan http.ConnState {
	t.Helper()
	require.NoError(t, s.Listen())
	states := make(chan http.ConnState, 8)
	previous := s.httpServer.ConnState
	s.httpServer.ConnState = func(conn net.Conn, state http.ConnState) {
		if previous != nil {
			previous(conn, state)
		}
		states <- state
	}
	s.listener = holdListener{Listener: s.listener, release: release, held: held}
	served := make(chan error, 1)
	go func() { served <- s.Serve() }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.Shutdown(ctx)
		<-served
	})
	conn, err := net.Dial("tcp", s.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return states
}

func waitForState(t *testing.T, states <-chan http.ConnState, want http.ConnState) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case state := <-states:
			if state == want {
				return
			}
		case <-deadline:
			require.FailNow(t, "timed out waiting for connection state "+want.String())
		}
	}
}

func shutdownDuration(s *Server) (time.Duration, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	err := s.Shutdown(ctx)
	return time.Since(start), err
}

func assertShutdownUnderOneSecond(t *testing.T, s *Server) {
	t.Helper()
	elapsed, err := shutdownDuration(s)
	require.NoError(t, err)
	assert.Less(t, elapsed, time.Second)
}

func waitUntilRefused(t *testing.T, addr string) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
		} else {
			var timeout net.Error
			if !errors.As(err, &timeout) || !timeout.Timeout() {
				return
			}
		}
		select {
		case <-deadline:
			require.FailNow(t, "listener stayed open")
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func TestShutdownClosesUnusedConnection(t *testing.T) {
	t.Parallel()
	s, err := New(Options{})
	require.NoError(t, err)
	states := serveUnused(t, s, nil, nil)
	waitForState(t, states, http.StateNew)

	assertShutdownUnderOneSecond(t, s)
}

func TestShutdownClosesUnusedConnectionArrivingDuringDrain(t *testing.T) {
	t.Parallel()
	s, err := New(Options{})
	require.NoError(t, err)
	release := make(chan struct{})
	held := make(chan struct{}, 1)
	free := sync.OnceFunc(func() { close(release) })
	serveUnused(t, s, release, held)
	t.Cleanup(free)
	select {
	case <-held:
	case <-time.After(2 * time.Second):
		require.FailNow(t, "server did not accept the connection before shutdown")
	}

	type result struct {
		elapsed time.Duration
		err     error
	}
	done := make(chan result, 1)
	go func() {
		elapsed, shutdownErr := shutdownDuration(s)
		done <- result{elapsed: elapsed, err: shutdownErr}
	}()
	waitUntilRefused(t, s.Addr().String())
	free()

	select {
	case got := <-done:
		require.NoError(t, got.err)
		assert.Less(t, got.elapsed, time.Second)
	case <-time.After(8 * time.Second):
		require.FailNow(t, "shutdown did not finish after the held connection was released")
	}
}

func TestShutdownKeepsConnectionThatAlreadyReadRequestBytes(t *testing.T) {
	t.Parallel()
	s, err := New(Options{})
	require.NoError(t, err)
	held := make(chan struct{})
	release := make(chan struct{})
	free := sync.OnceFunc(func() { close(release) })
	s.afterRequestByte = func() {
		close(held)
		<-release
	}
	require.NoError(t, s.Listen())
	served := make(chan error, 1)
	go func() { served <- s.Serve() }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.Shutdown(ctx)
		<-served
	})
	t.Cleanup(free)

	conn, err := net.Dial("tcp", s.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	_, err = conn.Write([]byte("GET /partial HTTP/1.1\r\nHost: " + s.Addr().String() + "\r\n"))
	require.NoError(t, err)
	select {
	case <-held:
	case <-time.After(2 * time.Second):
		require.FailNow(t, "server never read the partial request")
	}

	done := make(chan time.Duration, 1)
	go func() {
		start := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = s.Shutdown(ctx)
		done <- time.Since(start)
	}()

	_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	buf := make([]byte, 8)
	_, readErr := conn.Read(buf)
	var timeout net.Error
	require.Error(t, readErr)
	require.ErrorAs(t, readErr, &timeout)
	require.True(t, timeout.Timeout(), "shutdown closed a connection that had already read request bytes: %v", readErr)

	free()
	select {
	case elapsed := <-done:
		assert.Greater(t, elapsed, 100*time.Millisecond)
	case <-time.After(3 * time.Second):
		require.FailNow(t, "shutdown did not finish after the partial read was released")
	}
}

func TestRequestByteConnHalfClosesTCP(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	client, err := net.Dial("tcp", listener.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	raw, err := listener.Accept()
	require.NoError(t, err)
	wrapped := &requestByteConn{Conn: raw}
	t.Cleanup(func() { _ = wrapped.Close() })

	require.NoError(t, wrapped.CloseWrite())
	_ = client.SetReadDeadline(time.Now().Add(time.Second))
	_, err = client.Read(make([]byte, 1))
	require.ErrorIs(t, err, io.EOF)
	_, err = client.Write([]byte("x"))
	require.NoError(t, err)
}

func TestShutdownClosesUnusedConnectionWithTwoStacks(t *testing.T) {
	t.Parallel()
	s, err := New(Options{})
	require.NoError(t, err)
	require.NoError(t, s.AddStack("dev", StackOptions{}))
	require.NoError(t, s.AddStack("prod", StackOptions{}))
	states := serveUnused(t, s, nil, nil)
	waitForState(t, states, http.StateNew)

	assertShutdownUnderOneSecond(t, s)
}
