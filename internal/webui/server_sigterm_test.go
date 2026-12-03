//go:build unix

package webui

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

//nolint:paralleltest // Sends SIGTERM to the whole test process; must not overlap other tests.
func TestGracefulShutdownOnSIGTERM(t *testing.T) {
	// Hold the signal so a missing server handler cannot kill this process.
	caught := make(chan os.Signal, 1)
	signal.Notify(caught, syscall.SIGTERM)
	t.Cleanup(func() { signal.Stop(caught) })

	s, err := New(Options{})
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() {
		done <- s.Run(context.Background())
	}()

	require.Eventually(t, func() bool {
		resp, getErr := noRedirectClient().Get(s.URL())
		if getErr != nil {
			return false
		}
		_ = resp.Body.Close()
		return resp.StatusCode == http.StatusSeeOther
	}, 10*time.Second, 25*time.Millisecond)

	require.NoError(t, syscall.Kill(syscall.Getpid(), syscall.SIGTERM))

	select {
	case runErr := <-done:
		require.NoError(t, runErr)
	case <-time.After(15 * time.Second):
		require.FailNow(t, "Run did not return after SIGTERM")
	}

	_, getErr := noRedirectClient().Get(s.URL())
	require.Error(t, getErr)
}

//nolint:paralleltest // Sends os.Interrupt to the whole test process; must not overlap other tests.
func TestGracefulShutdownOnInterrupt(t *testing.T) {
	s, err := New(Options{})
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() {
		done <- s.Run(context.Background())
	}()

	// Wait until the server answers.
	require.Eventually(t, func() bool {
		resp, getErr := noRedirectClient().Get(s.URL())
		if getErr != nil {
			return false
		}
		_ = resp.Body.Close()
		return resp.StatusCode == http.StatusSeeOther
	}, 10*time.Second, 25*time.Millisecond)

	proc, err := os.FindProcess(os.Getpid())
	require.NoError(t, err)
	require.NoError(t, proc.Signal(os.Interrupt))

	select {
	case runErr := <-done:
		require.NoError(t, runErr)
	case <-time.After(15 * time.Second):
		require.FailNow(t, "Run did not return after interrupt")
	}

	// The listener is closed: new connections fail.
	_, getErr := noRedirectClient().Get(s.URL())
	require.Error(t, getErr)
}

//nolint:paralleltest // Sends SIGTERM to the whole test process; must not overlap other tests.
func TestServeUntilInterruptOnSIGTERMAfterListen(t *testing.T) {
	caught := make(chan os.Signal, 1)
	signal.Notify(caught, syscall.SIGTERM)
	t.Cleanup(func() { signal.Stop(caught) })

	s, err := New(Options{})
	require.NoError(t, err)
	require.NoError(t, s.Listen())

	done := make(chan error, 1)
	go func() {
		done <- s.ServeUntilInterrupt(context.Background())
	}()

	require.Eventually(t, func() bool {
		resp, getErr := noRedirectClient().Get(s.URL())
		if getErr != nil {
			return false
		}
		_ = resp.Body.Close()
		return resp.StatusCode == http.StatusSeeOther
	}, 10*time.Second, 25*time.Millisecond)

	require.NoError(t, syscall.Kill(syscall.Getpid(), syscall.SIGTERM))

	select {
	case runErr := <-done:
		require.NoError(t, runErr)
	case <-time.After(15 * time.Second):
		require.FailNow(t, "ServeUntilInterrupt did not return after SIGTERM")
	}

	_, getErr := noRedirectClient().Get(s.URL())
	require.Error(t, getErr)
}

// signalChildEnv selects the child half of
// TestServeUntilInterruptSecondSignalEndsProcess.
const signalChildEnv = "FINFOCUS_WEBUI_SIGNAL_CHILD"

//nolint:paralleltest // re-executes the test binary and sends it signals
func TestServeUntilInterruptSecondSignalEndsProcess(t *testing.T) {
	if os.Getenv(signalChildEnv) == "1" {
		runStuckShutdownChild(t)
		return
	}
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			child := startSignalChild(t)

			require.NoError(t, child.cmd.Process.Signal(sig))
			child.waitLine(t, shutdownStartedLine)
			ended, _ := child.waitExit(100 * time.Millisecond)
			require.False(t, ended, "the first signal must start a graceful shutdown, not end the process; stderr: %s",
				child.stderrText())

			require.NoError(t, child.cmd.Process.Signal(sig))
			ended, waitErr := child.waitExit(5 * time.Second)
			require.True(t, ended, "a second signal during shutdown did not end the process")
			var exitErr *exec.ExitError
			require.ErrorAs(t, waitErr, &exitErr)
			status, ok := exitErr.Sys().(syscall.WaitStatus)
			require.True(t, ok)
			require.True(t, status.Signaled(), "the child must die from the signal: %v", waitErr)
			require.Equal(t, sig, status.Signal())
		})
	}
}

// signalChild is a re-executed test binary running runStuckShutdownChild.
type signalChild struct {
	cmd    *exec.Cmd
	stderr *os.File
	lines  chan string
	exited chan error
}

// Lines the child prints: once it serves with its signal handler registered,
// and once the first signal has started the shutdown.
const (
	readyLine           = "READY"
	shutdownStartedLine = "SHUTDOWN_STARTED"
)

// startSignalChild starts the child and returns once it prints readyLine.
// Cleanup kills it if it is still running.
func startSignalChild(t *testing.T) *signalChild {
	t.Helper()
	child := &signalChild{lines: make(chan string, 16), exited: make(chan error, 1)}
	child.cmd = exec.CommandContext(t.Context(), os.Args[0],
		"-test.run=^TestServeUntilInterruptSecondSignalEndsProcess$")
	child.cmd.Env = append(os.Environ(), signalChildEnv+"=1")
	stderr, err := os.CreateTemp(t.TempDir(), "stderr")
	require.NoError(t, err)
	t.Cleanup(func() { _ = stderr.Close() })
	child.stderr = stderr
	child.cmd.Stderr = stderr
	stdout, err := child.cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, child.cmd.Start())
	t.Cleanup(func() {
		_ = child.cmd.Process.Kill()
		<-child.exited
	})

	go func() {
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			select {
			case child.lines <- scanner.Text():
			default:
			}
		}
		child.exited <- child.cmd.Wait()
	}()
	child.waitLine(t, readyLine)
	return child
}

// waitLine waits until the child prints want on stdout.
func (c *signalChild) waitLine(t *testing.T, want string) {
	t.Helper()
	deadline := time.After(15 * time.Second)
	for {
		select {
		case line := <-c.lines:
			if line == want {
				return
			}
		case <-deadline:
			require.FailNow(t, "child never printed "+want, "stderr: %s", c.stderrText())
		}
	}
}

// stderrText returns what the child has written to stderr so far.
func (c *signalChild) stderrText() string {
	text, err := os.ReadFile(c.stderr.Name())
	if err != nil {
		return err.Error()
	}
	return string(text)
}

// waitExit reports the child's exit error if it exits within timeout. The
// result stays available to the cleanup.
func (c *signalChild) waitExit(timeout time.Duration) (bool, error) {
	select {
	case err := <-c.exited:
		c.exited <- err
		return true, err
	case <-time.After(timeout):
		return false, nil
	}
}

// runStuckShutdownChild serves until a signal arrives, with a session worker
// that never finishes, so the graceful shutdown never ends on its own.
func runStuckShutdownChild(t *testing.T) {
	t.Helper()
	session := NewSession(context.Background(), SessionOptions{})
	session.workers.Add(1)
	s, err := New(Options{Session: session})
	require.NoError(t, err)
	require.NoError(t, s.Listen())
	done := make(chan error, 1)
	go func() {
		done <- s.ServeUntilInterrupt(context.Background())
	}()
	// A 303 proves Serve runs, and ServeUntilInterrupt registers its signal
	// handler before it starts Serve.
	require.Eventually(t, func() bool {
		resp, getErr := noRedirectClient().Get(s.URL())
		if getErr != nil {
			return false
		}
		_ = resp.Body.Close()
		return resp.StatusCode == http.StatusSeeOther
	}, 10*time.Second, 25*time.Millisecond)
	_, _ = fmt.Fprintln(os.Stdout, readyLine)
	// Shutdown cancels the session only after ServeUntilInterrupt has
	// stopped catching signals, so the parent's second signal cannot race it.
	require.Eventually(t, func() bool { return session.Context().Err() != nil },
		time.Minute, 5*time.Millisecond)
	_, _ = fmt.Fprintln(os.Stdout, shutdownStartedLine)
	select {
	case runErr := <-done:
		require.FailNow(t, "ServeUntilInterrupt returned with a worker still running", "err: %v", runErr)
	case <-time.After(time.Minute):
		require.FailNow(t, "the parent never ended the child")
	}
}
