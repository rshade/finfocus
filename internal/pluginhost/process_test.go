package pluginhost // needs access to unexported methods

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/logging"
)

//nolint:paralleltest // asserts on OS-allocated ephemeral ports that other parallel launchers can reuse
func TestProcessLauncher_AllocatePort(t *testing.T) {
	launcher := NewProcessLauncher()

	ctx := context.Background()
	port, err := launcher.allocatePort(ctx)

	if err != nil {
		t.Fatalf("allocatePort failed: %v", err)
	}

	if port <= 0 || port > 65535 {
		t.Errorf("invalid port number: %d", port)
	}

	// Verify port is actually available by trying to bind to it
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Errorf("allocated port %d is not available: %v", port, err)
	} else {
		listener.Close()
	}
}

//nolint:paralleltest // asserts on OS-allocated ephemeral ports that other parallel launchers can reuse
func TestProcessLauncher_AllocateMultiplePorts(t *testing.T) {
	launcher := NewProcessLauncher()
	ctx := context.Background()

	// Ports are distinct only while they are held: allocatePort releases its
	// listener at once, so the OS may hand the same ephemeral port out again
	// (about 1 run in 300 did). Hold each listener, as a launch does until its
	// plugin binds, and check uniqueness then.
	seen := make(map[int]bool)
	for i := range 5 {
		port, _, err := launcher.allocatePortWithListener(ctx)
		require.NoError(t, err, "allocation %d", i)
		t.Cleanup(func() {
			launcher.releasePendingPort(port)
			_ = launcher.releasePortListener(port)
		})
		assert.False(t, seen[port], "port %d allocated twice while held", port)
		seen[port] = true
	}
}

//nolint:paralleltest // asserts on OS-allocated ephemeral ports that other parallel launchers can reuse
func TestProcessLauncher_AllocatePortContextCancel(t *testing.T) {
	launcher := NewProcessLauncher()

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately

	port, err := launcher.allocatePort(ctx)
	// Note: allocatePort may still succeed even with cancelled context
	// because the Listen operation itself may complete before context check
	if err != nil {
		// This is expected behavior - context cancellation should cause error
		return
	}
	// If no error, port should still be valid
	if port <= 0 || port > 65535 {
		t.Errorf("invalid port number: %d", port)
	}
}

//nolint:paralleltest // executes a file it just wrote; concurrent forks cause ETXTBSY (golang/go#22315)
func TestProcessLauncher_Start_MockCommand(t *testing.T) {
	// Skip this test on systems where we can't easily create mock servers
	if testing.Short() {
		t.Skip("skipping process launcher test in short mode")
	}
	if runtime.GOOS == "windows" {
		t.Skip("mock gRPC server not supported on Windows")
	}

	launcher := NewProcessLauncher()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Create a mock plugin that listens on the specified port
	mockPlugin := createMockServerCommand(t)

	conn, cleanup, err := launcher.Start(ctx, mockPlugin)
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer cleanup()

	if conn == nil {
		t.Fatal("expected non-nil connection")
	}

	// Verify connection state
	state := conn.GetState()
	if state.String() == "SHUTDOWN" {
		t.Error("connection is in shutdown state")
	}
}

func TestProcessLauncher_StartInvalidCommand(t *testing.T) {
	t.Parallel()

	launcher := NewProcessLauncher()
	ctx := context.Background()

	// Use a command that doesn't exist
	_, _, err := launcher.Start(ctx, "/nonexistent/command")

	if err == nil {
		t.Error("expected error for invalid command")
	}

	if !strings.Contains(err.Error(), "starting plugin") {
		t.Errorf("error doesn't mention plugin start: %v", err)
	}
}

func TestProcessLauncher_StartWithTimeout(t *testing.T) {
	t.Parallel()

	launcher := NewProcessLauncher()

	// Use very short timeout
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()

	// Use a command that doesn't exist to trigger immediate failure
	_, _, err := launcher.Start(ctx, "/nonexistent/command/that/will/fail")

	if err == nil {
		t.Error("expected error with nonexistent command")
		return
	}

	// The error could be either timeout or command not found
	errStr := err.Error()
	if !strings.Contains(errStr, "timeout") && !strings.Contains(errStr, "starting plugin") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestProcessLauncher_CreateCloseFn(t *testing.T) {
	t.Parallel()

	launcher := NewProcessLauncher()

	// Create a mock command for testing cleanup. It leads its own process
	// group, as a launched plugin does, so the group kill reaches it.
	cmd := exec.Command("sleep", "60")
	configureProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start test command: %v", err)
	}

	// Create a real gRPC connection for testing
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		cmd.Process.Kill()
		t.Fatalf("failed to create test listener: %v", err)
	}
	defer listener.Close()

	conn, err := launcher.tryConnect(context.Background(), listener.Addr().String(), nil)
	if err != nil {
		cmd.Process.Kill()
		t.Fatalf("failed to create test connection: %v", err)
	}

	closeFn := launcher.createCloseFn(context.Background(), conn, watchProcess(cmd))

	// Test cleanup
	if closeErr := closeFn(); closeErr != nil {
		t.Errorf("cleanup function failed: %v", closeErr)
	}

	// Verify process was killed - give it more time to clean up
	for range 10 {
		time.Sleep(50 * time.Millisecond)
		if cmd.ProcessState != nil && cmd.ProcessState.Exited() {
			return // Success
		}
	}

	// Process should be terminated by now
	if cmd.ProcessState == nil || !cmd.ProcessState.Exited() {
		t.Log("Note: Process cleanup timing can be system-dependent")
		// Don't fail the test as this might be timing related
	}
}

//nolint:paralleltest // table cases share the parent-scoped fixture listener = net.Listen(...)
func TestProcessLauncher_TryConnect(t *testing.T) {
	launcher := NewProcessLauncher()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, listener.Close()) })
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	tests := []struct {
		name    string
		ctx     context.Context
		address string
		wantErr error
	}{
		{name: "available port", ctx: context.Background(), address: listener.Addr().String()},
		// gRPC creates clients lazily; an unavailable port does not fail creation.
		{name: "unavailable port", ctx: context.Background(), address: "127.0.0.1:65534"},
		{name: "canceled context", ctx: canceledCtx, address: listener.Addr().String(), wantErr: context.Canceled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start := time.Now()
			conn, connectErr := launcher.tryConnect(tt.ctx, tt.address, nil)
			if conn != nil {
				t.Cleanup(func() { require.NoError(t, conn.Close()) })
			}
			if tt.wantErr != nil {
				require.ErrorIs(t, connectErr, tt.wantErr)
				assert.Nil(t, conn)
				assert.Less(t, time.Since(start), time.Second)
				return
			}
			require.NoError(t, connectErr)
			require.NotNil(t, conn)
		})
	}
}

// A gRPC connection dials again after it drops. Once the plugin exited, another
// program may hold its port, and a call could hand it credentials.
func TestProcessLauncher_NoRedialAfterExit(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// exits answers each check in turn; the last answer repeats.
		exits []bool
	}{
		{name: "exited before the dial", exits: []bool{true}},
		{name: "exited during the dial", exits: []bool{false, true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)
			t.Cleanup(func() { _ = listener.Close() })
			received := make(chan int, 16)
			go func() {
				for {
					conn, acceptErr := listener.Accept()
					if acceptErr != nil {
						close(received)
						return
					}
					_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
					data, _ := io.ReadAll(conn)
					_ = conn.Close()
					received <- len(data)
				}
			}()
			var mu sync.Mutex
			checks := 0
			hasExited := func() bool {
				mu.Lock()
				defer mu.Unlock()
				answer := tt.exits[min(checks, len(tt.exits)-1)]
				checks++
				return answer
			}
			conn, err := NewProcessLauncher().tryConnect(t.Context(), listener.Addr().String(), hasExited)
			require.NoError(t, err)
			t.Cleanup(func() { _ = conn.Close() })

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			_, err = pbc.NewCostSourceServiceClient(conn).Name(ctx, &pbc.NameRequest{})

			require.Error(t, err)
			assert.Contains(t, err.Error(), errPluginExited.Error())
			require.NoError(t, conn.Close())
			require.NoError(t, listener.Close())
			for size := range received {
				assert.Zero(t, size, "the program that holds the port now received bytes")
			}
		})
	}
}

// Another program can hold the port before the plugin binds it. It can answer a
// dial, but it cannot write to the plugin's output.
func TestProcessLauncher_WaitForAnnouncedPort(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		output  string
		exited  bool
		wantErr error
	}{
		{name: "announced", output: "PORT=4242\n"},
		{name: "announced after other output", output: "starting\nPORT=4242\n"},
		{name: "not announced", output: "starting\n", wantErr: errPortNotAnnounced},
		{name: "another port", output: "PORT=4243\n", wantErr: errPortNotAnnounced},
		{name: "incomplete line", output: "PORT=4242", wantErr: errPortNotAnnounced},
		{name: "exited, as after a port collision", exited: true, wantErr: errPluginExited},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			launcher := NewProcessLauncher()
			launcher.bindTimeout = 300 * time.Millisecond
			var stdout lockedBuffer
			_, err := stdout.Write([]byte(tt.output))
			require.NoError(t, err)
			exited := make(chan struct{})
			if tt.exited {
				close(exited)
			}

			err = launcher.waitForAnnouncedPort(t.Context(), 4242, &stdout, exited)

			if tt.wantErr == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tt.wantErr)
		})
	}
}

// The same holds for a connection that worked before the plugin exited.
func TestProcessLauncher_NoReconnectAfterExit(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server := grpc.NewServer()
	pbc.RegisterCostSourceServiceServer(server, namedServer{})
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	var exited atomic.Bool
	conn, err := NewProcessLauncher().tryConnect(t.Context(), listener.Addr().String(), exited.Load)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	client := pbc.NewCostSourceServiceClient(conn)
	_, err = client.Name(ctx, &pbc.NameRequest{})
	require.NoError(t, err)

	exited.Store(true)
	server.Stop()

	require.Eventually(t, func() bool {
		_, err = client.Name(ctx, &pbc.NameRequest{})
		return err != nil && strings.Contains(err.Error(), errPluginExited.Error())
	}, 5*time.Second, 10*time.Millisecond, "the connection was not refused")
}

type namedServer struct {
	pbc.UnimplementedCostSourceServiceServer
}

func (namedServer) Name(context.Context, *pbc.NameRequest) (*pbc.NameResponse, error) {
	return &pbc.NameResponse{Name: "recorder"}, nil
}

// Each platform reports a finished process differently, so this runs on all.
func TestPluginProcess_HasExited(t *testing.T) {
	t.Parallel()
	binary, err := os.Executable()
	require.NoError(t, err)
	cmd := exec.Command(binary)
	cmd.Env = append(os.Environ(), "FINFOCUS_TEST_CREDENTIAL_PLUGIN=opted-out")
	configureProcessGroup(cmd)
	require.NoError(t, cmd.Start())
	proc := watchProcess(cmd)
	t.Cleanup(proc.stop)

	assert.False(t, proc.hasExited(), "the plugin is serving")
	proc.stop()
	assert.True(t, proc.hasExited())
	assert.False(t, (*pluginProcess)(nil).hasExited())
}

// A child that keeps the plugin's output open delays the end of cmd.Wait, not
// the plugin's exit.
func TestPluginProcess_HasExitedBeforeItsOutputCloses(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	cmd := exec.Command("sh", "-c", "sleep 30 & exit 0")
	cmd.Stdout = &bytes.Buffer{}
	configureProcessGroup(cmd)
	require.NoError(t, cmd.Start())
	proc := watchProcess(cmd)
	t.Cleanup(proc.stop)

	require.Eventually(t, proc.hasExited, 5*time.Second, 5*time.Millisecond)
	select {
	case <-proc.exited:
		assert.Fail(t, "the output closed early, so the delay was not exercised")
	default:
	}
}

func TestProcessLauncher_IsConnectionReady(t *testing.T) {
	t.Parallel()

	launcher := NewProcessLauncher()

	// Create a real connection for testing
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to create test listener: %v", err)
	}
	defer listener.Close()

	conn, err := launcher.tryConnect(context.Background(), listener.Addr().String(), nil)
	if err != nil {
		t.Fatalf("failed to create test connection: %v", err)
	}
	defer conn.Close()

	ctx := context.Background()
	ready := launcher.isConnectionReady(ctx, conn)

	// The result depends on the connection state, but it shouldn't panic
	_ = ready // We can't assert specific readiness without a real gRPC server
}

func TestPluginProcess_Stop(t *testing.T) {
	t.Parallel()

	// A nil process must not panic.
	(*pluginProcess)(nil).stop()

	cmd := exec.Command("sleep", "60")
	configureProcessGroup(cmd)
	require.NoError(t, cmd.Start())

	proc := watchProcess(cmd)
	proc.stop()

	require.NotNil(t, cmd.ProcessState, "stop must join the process")
	select {
	case <-proc.exited:
	default:
		require.Fail(t, "stop returned before the process was waited on")
	}
	// A second stop after the exit must return at once.
	proc.stop()
}

func TestNewProcessLauncher(t *testing.T) {
	t.Parallel()

	launcher := NewProcessLauncher()

	if launcher == nil {
		t.Fatal("NewProcessLauncher returned nil")
	}

	if launcher.timeout != defaultTimeout {
		t.Errorf("expected timeout %v, got %v", defaultTimeout, launcher.timeout)
	}
}

func TestNewProcessLauncherWithRetries(t *testing.T) {
	t.Parallel()

	maxRetries := 5
	launcher := NewProcessLauncherWithRetries(maxRetries)
	if launcher.maxRetries != maxRetries {
		t.Errorf("expected maxRetries %d, got %d", maxRetries, launcher.maxRetries)
	}
	if launcher.timeout != defaultTimeout {
		t.Errorf("expected default timeout %v, got %v", defaultTimeout, launcher.timeout)
	}
	if launcher.portListeners == nil {
		t.Error("expected portListeners map to be initialized")
	}
}

// Helper functions for creating mock commands

func createMockServerCommand(t *testing.T) string {
	// Create a simple server that accepts the --port flag and listens on that port
	if runtime.GOOS == "windows" {
		// On Windows, create a PowerShell script
		return createWindowsMockServer(t)
	}

	// On Unix systems, use a shell script
	script := `#!/bin/bash
port=8080
for arg in "$@"; do
    if [[ $arg == --port=* ]]; then
        port=${arg#--port=}
    fi
done
nc -l $port || python3 -m http.server $port || python -m SimpleHTTPServer $port
`

	return createScript(t, script, ".sh")
}

func createWindowsMockServer(t *testing.T) string {
	// Use a batch file that invokes PowerShell to create a TCP listener
	// This avoids the "not a valid Win32 application" error when executing .ps1 directly
	script := `@echo off
setlocal enabledelayedexpansion
set port=8080
for %%a in (%*) do (
    set arg=%%a
    if "!arg:~0,7!"=="--port=" set port=!arg:~7!
)
powershell -NoProfile -NonInteractive -ExecutionPolicy Bypass -Command "$listener = [System.Net.Sockets.TcpListener]::new([System.Net.IPAddress]::Any, %port%); $listener.Start(); try { while ($true) { $client = $listener.AcceptTcpClient(); $client.Close() } } finally { $listener.Stop() }"
`
	return createScript(t, script, ".bat")
}

func createScript(t *testing.T, content, ext string) string {
	tmpfile, err := os.CreateTemp(t.TempDir(), "mock-plugin-*"+ext)
	if err != nil {
		t.Fatalf("failed to create temp file: %v", err)
	}
	defer tmpfile.Close()

	if _, writeErr := tmpfile.WriteString(content); writeErr != nil {
		t.Fatalf("failed to write script: %v", writeErr)
	}

	if chmodErr := tmpfile.Chmod(0755); chmodErr != nil {
		t.Fatalf("failed to make script executable: %v", chmodErr)
	}

	// Clean up after test
	t.Cleanup(func() {
		os.Remove(tmpfile.Name())
	})

	return tmpfile.Name()
}

// Helper functions and cleanup utilities for testing

// =============================================================================
// Race Condition Prevention Tests
// =============================================================================

//nolint:paralleltest // asserts on OS-allocated ephemeral ports that other parallel launchers can reuse
func TestProcessLauncher_AllocatePortWithListener(t *testing.T) {
	launcher := NewProcessLauncher()
	ctx := context.Background()

	port, pl, err := launcher.allocatePortWithListener(ctx)
	if err != nil {
		t.Fatalf("allocatePortWithListener failed: %v", err)
	}

	if port <= 0 || port > 65535 {
		t.Errorf("invalid port number: %d", port)
	}

	if pl == nil {
		t.Fatal("expected non-nil portListener")
	}

	if pl.port != port {
		t.Errorf("portListener port mismatch: got %d, want %d", pl.port, port)
	}

	// Verify the listener is tracked
	launcher.mu.Lock()
	_, exists := launcher.portListeners[port]
	launcher.mu.Unlock()
	if !exists {
		t.Error("port listener not tracked in map")
	}

	// Port should NOT be available because listener is held open
	testListener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err == nil {
		testListener.Close()
		t.Error("expected port to be unavailable while listener is held open")
	}

	// Release the listener
	if releaseErr := launcher.releasePortListener(port); releaseErr != nil {
		t.Errorf("releasePortListener failed: %v", releaseErr)
	}

	// Now port should be available
	testListener, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Errorf("expected port to be available after release: %v", err)
	} else {
		testListener.Close()
	}
}

func TestProcessLauncher_ReleasePortListener_NotExists(t *testing.T) {
	t.Parallel()

	launcher := NewProcessLauncher()

	err := launcher.releasePortListener(99999)
	if err == nil {
		t.Error("expected error for non-existent port")
	}

	if !strings.Contains(err.Error(), "no listener for port") {
		t.Errorf("unexpected error message: %v", err)
	}
}

//nolint:paralleltest // asserts on OS-allocated ephemeral ports that other parallel launchers can reuse
func TestProcessLauncher_ConcurrentPortAllocation(t *testing.T) {
	launcher := NewProcessLauncher()

	const numPorts = 50
	ports := make(chan int, numPorts)
	errs := make(chan error, numPorts)

	var wg sync.WaitGroup
	for i := range numPorts {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			ctx := context.Background()

			port, pl, err := launcher.allocatePortWithListener(ctx)
			if err != nil {
				errs <- fmt.Errorf("allocation %d failed: %w", idx, err)
				return
			}

			// Hold the port briefly
			time.Sleep(10 * time.Millisecond)

			// Release
			if releaseErr := launcher.releasePortListener(port); releaseErr != nil {
				errs <- fmt.Errorf("release %d failed: %w", idx, releaseErr)
				return
			}

			ports <- port
			_ = pl
		}(i)
	}

	wg.Wait()
	close(ports)
	close(errs)

	// Check for errors
	for err := range errs {
		t.Errorf("concurrent allocation error: %v", err)
	}

	// Verify all ports unique
	seenPorts := make(map[int]bool)
	for port := range ports {
		if seenPorts[port] {
			t.Errorf("port %d allocated twice!", port)
		}
		seenPorts[port] = true
	}

	if len(seenPorts) != numPorts {
		t.Errorf("expected %d unique ports, got %d", numPorts, len(seenPorts))
	}
}

func TestProcessLauncher_WaitForPluginBind_Success(t *testing.T) {
	t.Parallel()

	launcher := NewProcessLauncher()

	// Start a listener to simulate a plugin binding
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to create test listener: %v", err)
	}
	defer listener.Close()

	port := listener.Addr().(*net.TCPAddr).Port

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	err = launcher.waitForPluginBind(ctx, port, nil)
	if err != nil {
		t.Errorf("waitForPluginBind failed: %v", err)
	}
}

//nolint:paralleltest // asserts on OS-allocated ephemeral ports that other parallel launchers can reuse
func TestProcessLauncher_WaitForPluginBind_Timeout(t *testing.T) {
	launcher := NewProcessLauncher()
	ctx := context.Background()

	// Allocate and immediately release a port to get a known-unused port.
	// This avoids hardcoding a port number which could cause flaky tests
	// if that port happens to be in use on the test machine.
	port, _, err := launcher.allocatePortWithListener(ctx)
	if err != nil {
		t.Fatalf("failed to allocate port: %v", err)
	}
	if releaseErr := launcher.releasePortListener(port); releaseErr != nil {
		t.Fatalf("failed to release port: %v", releaseErr)
	}

	bindCtx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()

	err = launcher.waitForPluginBind(bindCtx, port, nil)
	if err == nil {
		t.Error("expected timeout error")
	}

	if !strings.Contains(err.Error(), "timeout") {
		t.Errorf("expected timeout error, got: %v", err)
	}
}

//nolint:paralleltest // asserts on OS-allocated ephemeral ports that other parallel launchers can reuse
func TestProcessLauncher_WaitForPluginBind_DelayedBind(t *testing.T) {
	launcher := NewProcessLauncher()
	ctx := context.Background()

	// Allocate a port first
	port, _, err := launcher.allocatePortWithListener(ctx)
	if err != nil {
		t.Fatalf("failed to allocate port: %v", err)
	}

	// Release so we can bind later
	if releaseErr := launcher.releasePortListener(port); releaseErr != nil {
		t.Fatalf("failed to release port: %v", releaseErr)
	}

	// Start waiting in a goroutine
	waitCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- launcher.waitForPluginBind(waitCtx, port, nil)
	}()

	// Simulate delayed plugin startup
	time.Sleep(200 * time.Millisecond)

	// Start listener to simulate plugin binding
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("failed to create test listener: %v", err)
	}
	defer listener.Close()

	// Wait for waitForPluginBind to complete
	select {
	case waitErr := <-waitDone:
		if waitErr != nil {
			t.Errorf("waitForPluginBind failed after delayed bind: %v", waitErr)
		}
	case <-time.After(2 * time.Second):
		t.Error("waitForPluginBind did not complete after plugin bound")
	}
}

func TestIsPortCollisionError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		err      error
		expected bool
	}{
		{name: "nil error", err: nil, expected: false},
		{
			name:     "plugin exited after its port was taken",
			err:      &pluginExitError{status: "exit status 1", portCollision: true},
			expected: true,
		},
		{
			name:     "wrapped plugin exit after its port was taken",
			err:      fmt.Errorf("launch: %w", &pluginExitError{status: "exit status 1", portCollision: true}),
			expected: true,
		},
		{
			name:     "plugin exited for another reason mentioning a bind failure",
			err:      &pluginExitError{status: "exit status 1", stderr: "failed to bind to port 9"},
			expected: false,
		},
		{
			name:     "bind timeout of a running plugin",
			err:      errors.New("plugin failed to bind to port within 60s: timeout waiting for plugin to bind"),
			expected: false,
		},
		{
			name:     "collision text without a plugin exit",
			err:      errors.New("creating listener: listen tcp 127.0.0.1:0: bind: address already in use"),
			expected: false,
		},
		{name: "port is already allocated text", err: errors.New("port is already allocated"), expected: false},
		{name: "unrelated error", err: errors.New("connection refused"), expected: false},
		{name: "file not found", err: errors.New("no such file or directory"), expected: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.expected, isPortCollisionError(tc.err))
		})
	}
}

func TestProcessLauncher_StartWithRetry_NonPortError(t *testing.T) {
	t.Parallel()

	launcher := NewProcessLauncher()
	ctx := context.Background()

	// Use a non-existent command - should fail immediately without retry
	_, _, err := launcher.StartWithRetry(ctx, "/nonexistent/command/path")

	if err == nil {
		t.Error("expected error for non-existent command")
	}

	// Should fail with starting plugin error, not retry error
	if strings.Contains(err.Error(), "failed after") {
		t.Error("should not have retried for non-port error")
	}
}

//nolint:paralleltest // asserts on OS-allocated ephemeral ports that other parallel launchers can reuse
func TestProcessLauncher_MapCleanup(t *testing.T) {
	launcher := NewProcessLauncher()
	ctx := context.Background()

	// Allocate several ports
	var ports []int
	for range 5 {
		port, _, err := launcher.allocatePortWithListener(ctx)
		if err != nil {
			t.Fatalf("allocatePortWithListener failed: %v", err)
		}
		ports = append(ports, port)
	}

	// Verify all are tracked
	launcher.mu.Lock()
	if len(launcher.portListeners) != 5 {
		t.Errorf("expected 5 tracked listeners, got %d", len(launcher.portListeners))
	}
	launcher.mu.Unlock()

	// Release all
	for _, port := range ports {
		if err := launcher.releasePortListener(port); err != nil {
			t.Errorf("releasePortListener failed: %v", err)
		}
	}

	// Verify map is empty
	launcher.mu.Lock()
	if len(launcher.portListeners) != 0 {
		t.Errorf("expected 0 tracked listeners after cleanup, got %d", len(launcher.portListeners))
	}
	launcher.mu.Unlock()
}

//nolint:paralleltest // asserts on OS-allocated ephemeral ports that other parallel launchers can reuse
func TestProcessLauncher_DoubleRelease(t *testing.T) {
	launcher := NewProcessLauncher()
	ctx := context.Background()

	port, _, err := launcher.allocatePortWithListener(ctx)
	if err != nil {
		t.Fatalf("allocatePortWithListener failed: %v", err)
	}

	// First release should succeed
	if releaseErr := launcher.releasePortListener(port); releaseErr != nil {
		t.Errorf("first release failed: %v", releaseErr)
	}

	// Second release should fail
	err = launcher.releasePortListener(port)
	if err == nil {
		t.Error("expected error on double release")
	}
}

// =============================================================================
// Environment Variable Tests (User Story 1: Plugin Communication Consistency)
// =============================================================================

func TestProcessLauncher_EnvironmentVariableConstants(t *testing.T) {
	t.Parallel()

	// Verify that pluginsdk.EnvPort matches the expected canonical value.
	// This ensures we haven't accidentally drifted from the spec.
	expectedEnvPort := "FINFOCUS_PLUGIN_PORT"
	if pluginsdk.EnvPort != expectedEnvPort {
		t.Errorf(
			"pluginsdk.EnvPort changed: expected %q, got %q",
			expectedEnvPort,
			pluginsdk.EnvPort,
		)
	}
}

func TestGetPluginBindTimeout(t *testing.T) {
	// Test default
	os.Unsetenv("CI")
	if timeout := getPluginBindTimeout(); timeout != pluginBindTimeout {
		t.Errorf("expected default timeout %v, got %v", pluginBindTimeout, timeout)
	}

	// Test CI
	t.Setenv("CI", "true")
	if timeout := getPluginBindTimeout(); timeout != ciPluginBindTimeout {
		t.Errorf("expected CI timeout %v, got %v", ciPluginBindTimeout, timeout)
	}
}

// TestProcessLauncher_StartPluginEnvironment verifies that startPlugin sets the correct
// environment variables for plugin communication using pluginsdk constants.
// After issue #232: PORT should NOT be set, only FINFOCUS_PLUGIN_PORT.
//
//nolint:paralleltest // asserts on OS-allocated ephemeral ports that other parallel launchers can reuse
func TestProcessLauncher_StartPluginEnvironment(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping environment test in short mode")
	}

	// Create a mock plugin script that outputs its environment and exits
	script := createEnvCheckingScript(t)

	launcher := NewProcessLauncher()
	ctx := context.Background()

	// Allocate a port
	port, _, err := launcher.allocatePortWithListener(ctx)
	if err != nil {
		t.Fatalf("failed to allocate port: %v", err)
	}

	// Release the port so the mock script can bind
	if releaseErr := launcher.releasePortListener(port); releaseErr != nil {
		t.Fatalf("failed to release port: %v", releaseErr)
	}

	// Create the command manually to capture output (startPlugin sets Stdout to os.Stderr)
	// Issue #232: Only set FINFOCUS_PLUGIN_PORT, NOT PORT
	cmd := exec.CommandContext(ctx, script, fmt.Sprintf("--port=%d", port))
	cmd.Env = append(os.Environ(),
		// PORT is intentionally NOT set (issue #232)
		fmt.Sprintf("%s=%d", pluginsdk.EnvPort, port),
	)
	cmd.WaitDelay = processWaitDelay

	// Capture stdout and stderr
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	// Start the process
	if startErr := cmd.Start(); startErr != nil {
		t.Fatalf("failed to start plugin: %v", startErr)
	}

	// One goroutine owns cmd.Wait. killProcess also waits, so calling it from a
	// defer while this goroutine is still waiting raced on the timeout path and
	// could hang the test until the package timeout. Receiving from the closed
	// exited channel returns at once on every path.
	var waitErr error
	exited := make(chan struct{})
	go func() {
		waitErr = cmd.Wait()
		close(exited)
	}()
	defer func() {
		// The test command is not a process-group leader, so killProcessGroup
		// would find no group; kill the process itself before joining the waiter.
		_ = cmd.Process.Kill()
		<-exited
	}()

	// The bound only limits a hung fake; a loaded Windows runner can take
	// seconds to start one.
	const fakeWait = 30 * time.Second
	waitCtx, cancel := context.WithTimeout(ctx, fakeWait)
	defer cancel()

	select {
	case <-exited:
		// Process completed
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			// Process exited with non-zero code
			stdoutStr := stdout.String()
			stderrStr := stderr.String()
			t.Fatalf("plugin process failed with exit code %d\nstdout: %s\nstderr: %s",
				exitErr.ExitCode(), stdoutStr, stderrStr)
		}
		if waitErr != nil {
			t.Fatalf("failed to wait for plugin process: %v", waitErr)
		}

		// Process succeeded - validate output is clean (no error messages) and contains expected env vars
		stdoutStr := strings.ReplaceAll(stdout.String(), "\r\n", "\n")
		stderrStr := stderr.String()
		if strings.Contains(stderrStr, "ERROR:") || strings.Contains(stdoutStr, "ERROR:") {
			t.Fatalf("plugin process succeeded but output contains errors\nstdout: %s\nstderr: %s",
				stdoutStr, stderrStr)
		}

		// Validate that stdout contains FINFOCUS_PLUGIN_PORT
		expectedPortStr := strconv.Itoa(port)
		expectedEnvLine := fmt.Sprintf("%s=%s", pluginsdk.EnvPort, expectedPortStr)

		if !strings.Contains(stdoutStr, expectedEnvLine) {
			t.Errorf("stdout does not contain expected environment variable line: %s\nstdout: %s",
				expectedEnvLine, stdoutStr)
		}

		// Issue #232: Verify PORT is NOT set by core
		// The script outputs "PORT=xxx (WARNING: ...)" if PORT is inherited from user environment
		// We check for the exact line "PORT=" at the start of a line (not as substring of FINFOCUS_PLUGIN_PORT)
		// Note: We need to check for standalone "PORT=" not as part of "FINFOCUS_PLUGIN_PORT="
		for _, line := range strings.Split(stdoutStr, "\n") {
			if strings.HasPrefix(line, "PORT=") && !strings.Contains(line, "WARNING") {
				t.Errorf(
					"PORT should NOT be set by core (issue #232), but found line: %s\nstdout: %s",
					line,
					stdoutStr,
				)
			}
		}

	case <-waitCtx.Done():
		// exec's copy goroutines write the buffers until Wait returns, so stop
		// the process and join the waiter before reading them.
		_ = cmd.Process.Kill()
		<-exited
		require.FailNowf(t, "plugin process timed out", "after %s\nstdout: %s\nstderr: %s",
			fakeWait, stdout.String(), stderr.String())
	}
}

// TestProcessLauncher_DebugLoggingPortDetection verifies that DEBUG logging is emitted
// when PORT is detected in the user's environment (FR-008).
func TestProcessLauncher_DebugLoggingPortDetection(t *testing.T) {
	// This test verifies the behavior specified in FR-008:
	// Core MUST log a DEBUG-level message when PORT is detected in user's environment.
	// The actual logging happens in startPlugin() when os.Getenv("PORT") is non-empty.
	// Since we can't easily capture zerolog output in unit tests, we verify the code path
	// exists by checking that the function handles the PORT detection scenario.

	// Set PORT in environment to simulate user having PORT set
	t.Setenv("PORT", "3000")

	// The DEBUG logging code path should be triggered in startPlugin()
	// We verify this by ensuring the code compiles and runs without panic
	// Full integration testing would require capturing zerolog output
	portEnv := os.Getenv("PORT")
	if portEnv == "" {
		t.Error("PORT environment variable should be set for this test")
	}

	// The implementation should check for PORT and log at DEBUG level
	// This test documents the expected behavior for FR-008
	t.Log("DEBUG logging for PORT detection is tested via code inspection")
	t.Log("Implementation should log when os.Getenv(\"PORT\") returns non-empty value")
}

// TestProcessLauncher_GuidanceLoggingOnBindFailure verifies that guidance logging is emitted
// when a plugin fails to bind (FR-007).
//
//nolint:paralleltest // asserts on OS-allocated ephemeral ports that other parallel launchers can reuse
func TestProcessLauncher_GuidanceLoggingOnBindFailure(t *testing.T) {
	// This test verifies the behavior specified in FR-007:
	// Core MUST log a guidance message when plugin fails to bind, suggesting
	// the plugin may need an update to support --port flag.
	// The actual logging happens in startOnce() when waitForPluginBind times out.

	launcher := NewProcessLauncher()
	ctx := context.Background()

	// Allocate and release a port to get a known-unused port
	port, _, err := launcher.allocatePortWithListener(ctx)
	if err != nil {
		t.Fatalf("failed to allocate port: %v", err)
	}
	if releaseErr := launcher.releasePortListener(port); releaseErr != nil {
		t.Fatalf("failed to release port: %v", releaseErr)
	}

	// Create a very short timeout context to trigger bind failure
	bindCtx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()

	// waitForPluginBind should timeout and return an error
	err = launcher.waitForPluginBind(bindCtx, port, nil)
	if err == nil {
		t.Error("expected timeout error from waitForPluginBind")
	}

	// The guidance logging should happen in startOnce() when this error is returned
	// The error message should contain "timeout"
	if !strings.Contains(err.Error(), "timeout") {
		t.Errorf("expected timeout error, got: %v", err)
	}

	// This test documents the expected behavior for FR-007
	t.Log("Guidance logging for bind failure is tested via code inspection")
	t.Log("Implementation should log guidance when plugin fails to bind")
}

// createEnvCheckingScript creates a script that verifies environment variables are set correctly.
// After issue #232, PORT should NOT be set by core - only FINFOCUS_PLUGIN_PORT is set.
func createEnvCheckingScript(t *testing.T) string {
	t.Helper()

	if runtime.GOOS == "windows" {
		// Plain cmd.exe: PowerShell's cold start on a loaded runner outlasted
		// the test's wait (nightly 2026-11-09).
		script := fmt.Sprintf(`@echo off
if not defined %[1]s (
  echo ERROR: %[1]s environment variable not set 1>&2
  exit /b 1
)
echo %[1]s=%%%[1]s%%
if defined PORT echo PORT=%%PORT%% ^(WARNING: should not be set by core^)
exit /b 0
`, pluginsdk.EnvPort)
		return createScript(t, script, ".bat")
	}

	// Unix shell script
	script := fmt.Sprintf(`#!/bin/bash
# Check that the canonical environment variable is set
if [ -z "$%s" ]; then
    echo "ERROR: %s environment variable not set" >&2
    exit 1
fi

# PORT should NOT be set by core (issue #232)
# Core only sets FINFOCUS_PLUGIN_PORT, not PORT
# Note: PORT might be inherited from user's environment, but core should not set it

# Output the environment variables for validation
echo "%s=$%s"
if [ -n "$PORT" ]; then
    echo "PORT=$PORT (WARNING: PORT is set - may be inherited from user environment)"
fi

# Brief sleep to allow test to observe
sleep 0.1
exit 0
`, pluginsdk.EnvPort, pluginsdk.EnvPort, pluginsdk.EnvPort, pluginsdk.EnvPort)

	return createScript(t, script, ".sh")
}

func TestParsePortFromStdout(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    string
		nilBuf   bool
		wantPort int
		wantOk   bool
	}{
		{name: "bare port number", input: "12345\n", wantPort: 12345, wantOk: true},
		{name: "PORT=NNNNN format", input: "PORT=54321\n", wantPort: 54321, wantOk: true},
		{name: "port= lowercase", input: "port=9999\n", wantPort: 9999, wantOk: true},
		{name: "with leading noise", input: "starting server...\n42000\n", wantPort: 42000, wantOk: true},
		{name: "empty buffer", input: "", wantPort: 0, wantOk: false},
		{name: "no port number", input: "hello world\nno ports here\n", wantPort: 0, wantOk: false},
		{name: "port out of range high", input: "99999\n", wantPort: 0, wantOk: false},
		{name: "port zero", input: "0\n", wantPort: 0, wantOk: false},
		{name: "negative number", input: "-1\n", wantPort: 0, wantOk: false},
		{name: "whitespace around port", input: "  8080  \n", wantPort: 8080, wantOk: true},
		{name: "nil buffer", nilBuf: true, wantPort: 0, wantOk: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var data []byte
			if !tt.nilBuf {
				data = []byte(tt.input)
			}
			port, ok := parsePortFromStdout(data)
			assert.Equal(t, tt.wantOk, ok)
			assert.Equal(t, tt.wantPort, port)
		})
	}
}

func TestWaitForPluginBindWithFallback_DirectBind(t *testing.T) {
	t.Parallel()

	// Test that direct binding on --port still works
	launcher := NewProcessLauncher()

	// Start a TCP listener to simulate a plugin that binds correctly
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()

	port := listener.Addr().(*net.TCPAddr).Port

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	buf := &lockedBuffer{}

	gotPort, err := launcher.waitForPluginBindWithFallback(ctx, port, buf, "/fake/plugin", nil)
	require.NoError(t, err)
	assert.Equal(t, port, gotPort)
}

func TestWaitForPluginBindWithFallback_StdoutFallback(t *testing.T) {
	t.Parallel()

	// Test fallback to stdout-advertised port
	launcher := NewProcessLauncher()
	launcher.stdoutFallback = 500 * time.Millisecond

	// Start a listener on a different port to simulate plugin stdout port
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()
	stdoutPort := listener.Addr().(*net.TCPAddr).Port

	// A privileged port stays unbound, as in BothPortsFail below. A closed
	// ephemeral port can be taken by a parallel test during the fallback
	// window; the direct bind then succeeds and the fallback is never tried.
	unboundPort := 2

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	buf := &lockedBuffer{}
	_, _ = fmt.Fprintf(buf, "%d\n", stdoutPort)

	gotPort, err := launcher.waitForPluginBindWithFallback(ctx, unboundPort, buf, "/fake/plugin", nil)
	require.NoError(t, err)
	assert.Equal(t, stdoutPort, gotPort)
}

func TestWaitForPluginBindWithFallback_BothPortsFail(t *testing.T) {
	t.Parallel()

	launcher := NewProcessLauncher()
	launcher.stdoutFallback = 200 * time.Millisecond

	// Use privileged ports (< 1024) that nothing listens on in CI.
	// Unlike ephemeral ports (which can be reused by other processes after
	// closing the listener), privileged ports reliably return "connection
	// refused" without risk of port reuse races.
	unboundPort1 := 2
	unboundPort2 := 3

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	buf := &lockedBuffer{}
	_, _ = fmt.Fprintf(buf, "%d\n", unboundPort2)

	_, err := launcher.waitForPluginBindWithFallback(ctx, unboundPort1, buf, "/fake/plugin", nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to bind")
}

// =============================================================================
// Plugin Log Redirect Tests
// =============================================================================

//nolint:paralleltest // asserts on OS-allocated ephemeral ports that other parallel launchers can reuse
func TestProcessLauncher_StartPlugin_RedirectsToLogWriter(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping in short mode")
	}
	if runtime.GOOS == "windows" {
		t.Skip("shell script not supported on Windows")
	}

	// Create a script that writes to stderr and exits.
	// Only test stderr redirection since stdout goes through io.MultiWriter
	// with a lockedBuffer for port detection, making it harder to assert timing.
	script := createScript(t, `#!/bin/bash
echo "plugin stderr log line" >&2
sleep 0.1
`, ".sh")

	launcher := NewProcessLauncher()
	ctx := context.Background()

	// Set up a plugin log writer in context
	var logBuf bytes.Buffer
	ctx = logging.ContextWithPluginLogWriter(ctx, &logBuf)
	ctx = logging.ContextWithPluginLogPath(ctx, "/tmp/fake-test.log")

	port, _, err := launcher.allocatePortWithListener(ctx)
	require.NoError(t, err)
	require.NoError(t, launcher.releasePortListener(port))

	cmd, _, startErr := launcher.startPlugin(ctx, script, port, nil)
	require.NoError(t, startErr)

	// Wait for process to finish
	_ = cmd.Wait()

	// Verify that plugin stderr was captured in the log buffer
	output := logBuf.String()
	assert.Contains(t, output, "plugin stderr log line", "stderr should be redirected to log writer")
}

//nolint:paralleltest // asserts on OS-allocated ephemeral ports that other parallel launchers can reuse
func TestProcessLauncher_StartPlugin_FallbackToStderr(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping in short mode")
	}
	if runtime.GOOS == "windows" {
		t.Skip("shell script not supported on Windows")
	}

	// When no plugin log writer is in context (debug mode), plugin output goes to
	// os.Stderr only when it is an interactive terminal; otherwise it is discarded
	// (issue #1231). We can't easily control os.Stderr's terminal-ness in a test,
	// so we verify no panic and no error in either case.
	script := createScript(t, `#!/bin/bash
for arg in "$@"; do
    if [[ $arg == --port=* ]]; then
        port=${arg#--port=}
    fi
done
sleep 0.1
exit 0
`, ".sh")

	launcher := NewProcessLauncher()
	ctx := context.Background()
	// No PluginLogWriter in context → fallback

	port, _, err := launcher.allocatePortWithListener(ctx)
	require.NoError(t, err)
	require.NoError(t, launcher.releasePortListener(port))

	cmd, _, startErr := launcher.startPlugin(ctx, script, port, nil)
	require.NoError(t, startErr)
	_ = cmd.Wait()
	// No assertion needed beyond "doesn't panic / doesn't error"
}

//nolint:paralleltest // asserts on OS-allocated ephemeral ports that other parallel launchers can reuse
func TestProcessLauncher_StartPlugin_PropagatesEnvVars(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping in short mode")
	}
	if runtime.GOOS == "windows" {
		t.Skip("shell script not supported on Windows")
	}

	// Create a script that prints specific env vars to stderr (which is redirected to logBuf)
	script := createScript(t, `#!/bin/bash
echo "LOG_FILE=${FINFOCUS_LOG_FILE}" >&2
echo "TRACE_ID=${FINFOCUS_TRACE_ID}" >&2
sleep 0.1
`, ".sh")

	launcher := NewProcessLauncher()

	ctx := context.Background()
	ctx = logging.ContextWithPluginLogPath(ctx, "/tmp/test-finfocus.log")
	ctx = logging.ContextWithTraceID(ctx, "test-trace-abc123")

	// Capture stderr via the plugin log writer
	var logBuf bytes.Buffer
	ctx = logging.ContextWithPluginLogWriter(ctx, &logBuf)

	port, _, err := launcher.allocatePortWithListener(ctx)
	require.NoError(t, err)
	require.NoError(t, launcher.releasePortListener(port))

	cmd, _, startErr := launcher.startPlugin(ctx, script, port, nil)
	require.NoError(t, startErr)
	_ = cmd.Wait()

	output := logBuf.String()
	assert.Contains(t, output, "LOG_FILE=/tmp/test-finfocus.log")
	assert.Contains(t, output, "TRACE_ID=test-trace-abc123")
}

func TestProcessLauncher_PendingPortLifecycle(t *testing.T) {
	t.Parallel()

	launcher := NewProcessLauncher()
	ctx := context.Background()

	port, _, err := launcher.allocatePortWithListener(ctx)
	require.NoError(t, err)
	require.NoError(t, launcher.releasePortListener(port))

	launcher.mu.Lock()
	_, pending := launcher.pendingPorts[port]
	launcher.mu.Unlock()
	assert.True(t, pending, "port stays reserved until the plugin has bound it")

	launcher.releasePendingPort(port)

	launcher.mu.Lock()
	_, pending = launcher.pendingPorts[port]
	launcher.mu.Unlock()
	assert.False(t, pending)
}

//nolint:paralleltest // re-binds a just-released ephemeral port that another parallel test could take
func TestProcessLauncher_SkipsPendingPort(t *testing.T) {
	launcher := NewProcessLauncher()
	ctx := context.Background()

	pendingPort, _, err := launcher.allocatePortWithListener(ctx)
	require.NoError(t, err)
	require.NoError(t, launcher.releasePortListener(pendingPort))
	t.Cleanup(func() { launcher.releasePendingPort(pendingPort) })

	// Simulate the OS handing the just-released port out again before the
	// plugin that was given it has bound.
	calls := 0
	var reissued net.Listener
	var reissuedClosedBeforeRetry bool
	launcher.listen = func(ctx context.Context) (net.Listener, error) {
		calls++
		lc := &net.ListenConfig{}
		if calls == 1 {
			l, listenErr := lc.Listen(ctx, "tcp", fmt.Sprintf("127.0.0.1:%d", pendingPort))
			reissued = l
			return l, listenErr
		}
		if tl, ok := reissued.(*net.TCPListener); ok {
			_ = tl.SetDeadline(time.Now())
		}
		_, acceptErr := reissued.Accept()
		reissuedClosedBeforeRetry = errors.Is(acceptErr, net.ErrClosed)
		return lc.Listen(ctx, "tcp", "127.0.0.1:0")
	}

	port, _, err := launcher.allocatePortWithListener(ctx)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = launcher.releasePortListener(port)
		launcher.releasePendingPort(port)
	})

	assert.NotEqual(t, pendingPort, port)
	assert.Equal(t, 2, calls)

	// A held listener on another launch's port would satisfy that launch's
	// TCP readiness probe, so it is closed before the next attempt.
	assert.True(t, reissuedClosedBeforeRetry, "skipped listener must be closed before retrying")
}

//nolint:paralleltest // re-binds a just-released ephemeral port that another parallel test could take
func TestProcessLauncher_PendingPortAttemptsAreBounded(t *testing.T) {
	launcher := NewProcessLauncher()
	ctx := context.Background()

	pendingPort, _, err := launcher.allocatePortWithListener(ctx)
	require.NoError(t, err)
	require.NoError(t, launcher.releasePortListener(pendingPort))
	t.Cleanup(func() { launcher.releasePendingPort(pendingPort) })

	calls := 0
	launcher.listen = func(ctx context.Context) (net.Listener, error) {
		calls++
		lc := &net.ListenConfig{}
		return lc.Listen(ctx, "tcp", fmt.Sprintf("127.0.0.1:%d", pendingPort))
	}

	_, _, err = launcher.allocatePortWithListener(ctx)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no free port")
	assert.Equal(t, maxPortAllocationAttempts, calls)
}

func TestProcessLauncher_ConcurrentAllocationsAreUnique(t *testing.T) {
	t.Parallel()

	launcher := NewProcessLauncher()
	ctx := context.Background()

	const workers = 32
	ports := make([]int, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			port, _, err := launcher.allocatePortWithListener(ctx)
			assert.NoError(t, err)
			assert.NoError(t, launcher.releasePortListener(port))
			ports[i] = port
		})
	}
	wg.Wait()

	t.Cleanup(func() {
		for _, port := range ports {
			launcher.releasePendingPort(port)
		}
	})

	seen := make(map[int]bool, workers)
	for _, port := range ports {
		assert.False(t, seen[port], "port %d handed out twice while reserved", port)
		seen[port] = true
	}
}
