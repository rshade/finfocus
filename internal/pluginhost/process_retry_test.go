//go:build unix

package pluginhost

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// slowPluginScript writes a fake plugin that records its pid and then sleeps
// without binding, like a large binary still paging in when its deadline ends.
func slowPluginScript(t *testing.T) (string, string) {
	t.Helper()
	pids := filepath.Join(t.TempDir(), "pids")
	script := createScript(t, fmt.Sprintf(`#!/bin/sh
echo $$ >> '%s'
exec sleep 30
`, pids), ".sh")
	return script, pids
}

// deadPortListener holds a real reservation but reports a privileged port,
// so the plugin is handed a port no unprivileged process can listen on and
// the readiness dial can only be refused.
type deadPortListener struct{ net.Listener }

func (deadPortListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 2}
}

// listenOnDeadPort makes every launch by launcher use port 2.
func listenOnDeadPort(launcher *ProcessLauncher) {
	launcher.listen = func(ctx context.Context) (net.Listener, error) {
		l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
		return deadPortListener{l}, nil
	}
}

func startedPIDs(t *testing.T, path string) []int {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var pids []int
	for field := range strings.FieldsSeq(string(data)) {
		pid, convErr := strconv.Atoi(field)
		require.NoError(t, convErr)
		pids = append(pids, pid)
	}
	return pids
}

//nolint:paralleltest // writes and executes a script; a parallel fork inherits the write fd (text file busy)
func TestStartWithRetry_SlowBindStopsAtDeadline(t *testing.T) {
	script, pids := slowPluginScript(t)
	launcher := NewProcessLauncherWithRetries(5)
	listenOnDeadPort(launcher)
	launcher.stdoutFallback = 200 * time.Millisecond

	var logs lockedBuffer
	logger := zerolog.New(&logs).Level(zerolog.DebugLevel)
	ctx, cancel := context.WithTimeout(logger.WithContext(context.Background()), time.Second)
	defer cancel()

	begin := time.Now()
	conn, closeFn, err := launcher.StartWithRetry(ctx, script)
	elapsed := time.Since(begin)

	require.Error(t, err)
	assert.Nil(t, conn)
	assert.Nil(t, closeFn)
	assert.Less(t, elapsed, 2*time.Second, "an expired context must not be retried")

	msg := err.Error()
	assert.Contains(t, msg, "plugin failed to bind to port within 1s")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.NotContains(t, msg, "starting plugin", "the bind timeout must not be replaced by a retry's start failure")
	assert.NotContains(t, msg, "failed after")

	started := startedPIDs(t, pids)
	require.Len(t, started, 1, "a plugin whose deadline passed is started once")
	require.ErrorIs(t, syscall.Kill(started[0], 0), syscall.ESRCH, "the timed-out plugin must not be left running")
	assert.NotContains(t, string(logs.Snapshot()), bindGuidance,
		"a plugin cut off by the caller's deadline may only be slow, so the --port guidance does not apply")
}

//nolint:paralleltest // writes and executes a script; a parallel fork inherits the write fd (text file busy)
func TestStartWithRetry_BindTimeoutIsNotRetried(t *testing.T) {
	script, pids := slowPluginScript(t)
	launcher := NewProcessLauncherWithRetries(5)
	listenOnDeadPort(launcher)
	launcher.stdoutFallback = 100 * time.Millisecond
	launcher.bindTimeout = 300 * time.Millisecond

	var logs lockedBuffer
	logger := zerolog.New(&logs).Level(zerolog.DebugLevel)
	ctx, cancel := context.WithCancel(logger.WithContext(context.Background()))
	defer cancel()

	conn, closeFn, err := launcher.StartWithRetry(ctx, script)

	require.Error(t, err)
	assert.Nil(t, conn)
	assert.Nil(t, closeFn)
	msg := err.Error()
	assert.Contains(t, msg, "plugin failed to bind to port within")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.NotContains(t, msg, "failed after", "a bind timeout is not a port collision")

	started := startedPIDs(t, pids)
	require.Len(t, started, 1, "a plugin that never binds is started once, even with no caller deadline")
	require.ErrorIs(t, syscall.Kill(started[0], 0), syscall.ESRCH, "the timed-out plugin must not be left running")

	logged := string(logs.Snapshot())
	assert.NotContains(t, logged, "retrying plugin launch")
	assert.Contains(t, logged, bindGuidance, "the full bind timeout passed with nothing listening on --port")
}

// cancelOnRetry ends the caller's context when the launcher logs a retry, which
// it does just before the backoff, so the context never ends during a launch.
type cancelOnRetry struct{ cancel context.CancelFunc }

func (w cancelOnRetry) Write(line []byte) (int, error) {
	if bytes.Contains(line, []byte("retrying plugin launch after port collision")) {
		w.cancel()
	}
	return len(line), nil
}

//nolint:paralleltest // writes and executes a script; a parallel fork inherits the write fd (text file busy)
func TestStartWithRetry_CollisionBackoffStopsWithContext(t *testing.T) {
	script, starts := exitingPluginScript(
		t,
		`{"level":"fatal","error":"failed to listen: listen tcp 127.0.0.1:1: bind: address already in use","message":"serve"}`,
		1,
	)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	logger := zerolog.New(cancelOnRetry{cancel}).Level(zerolog.DebugLevel)

	_, _, err := NewProcessLauncherWithRetries(10).StartWithRetry(logger.WithContext(ctx), script)

	require.Error(t, err)
	require.ErrorIs(t, ctx.Err(), context.Canceled, "the context must end in the backoff")
	assert.Contains(t, err.Error(), "address already in use")
	assert.NotContains(t, err.Error(), "starting plugin")
	var exitErr *pluginExitError
	require.ErrorAs(t, err, &exitErr, "the last collision is reported")
	assert.Equal(t, 1, countStarts(t, starts), "nothing is launched after the context ends")
}

func TestSleepContext_StopsDuringTheWait(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()

		begin := time.Now()
		assert.False(t, sleepContext(ctx, time.Minute))
		assert.Equal(t, time.Second, time.Since(begin), "the wait must end with the context")
	})
}
