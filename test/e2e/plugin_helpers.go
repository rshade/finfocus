//go:build e2e
// +build e2e

package e2e

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
)

// PluginManager handles plugin installation and removal for E2E tests.
type PluginManager struct {
	T          *testing.T
	BinaryPath string
}

// NewPluginManager creates a new PluginManager.
func NewPluginManager(t *testing.T) *PluginManager {
	binaryPath := findFinFocusBinaryForPlugin()
	if binaryPath == "" {
		t.Fatal("finfocus binary not found - run 'make build' first")
	}
	return &PluginManager{
		T:          t,
		BinaryPath: binaryPath,
	}
}

// findFinFocusBinaryForPlugin locates the finfocus binary for plugin operations.
func findFinFocusBinaryForPlugin() string {
	return findFinFocusBinary()
}

// InstallPlugin installs a plugin by name (e.g., "aws-public").
// aws-public is installed at E2E_AWS_PUBLIC_VERSION.
func (pm *PluginManager) InstallPlugin(ctx context.Context, name string) error {
	spec := name
	if name == awsPublicPlugin {
		pinned, err := awsPublicInstallSpec(os.Getenv("E2E_AWS_PUBLIC_VERSION"))
		if err != nil {
			return err
		}
		spec = pinned
	}
	pm.T.Logf("Installing plugin: %s", spec)
	home := os.Getenv("FINFOCUS_HOME")
	if err := runPluginCLI(ctx, pm.BinaryPath, home, "plugin", "install", spec, "--force"); err != nil {
		return fmt.Errorf("failed to install plugin %s: %w", spec, err)
	}
	pm.T.Logf("Plugin %s installed successfully", spec)
	return nil
}

// RemovePlugin removes a plugin by name.
func (pm *PluginManager) RemovePlugin(ctx context.Context, name string) error {
	pm.T.Logf("Removing plugin: %s", name)

	cmd := pluginCLICommand(ctx, pm.BinaryPath, os.Getenv("FINFOCUS_HOME"), "plugin", "remove", name, "--yes")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		pm.T.Logf("Plugin remove stdout: %s", stdout.String())
		pm.T.Logf("Plugin remove stderr: %s", stderr.String())
		return fmt.Errorf("failed to remove plugin %s: %w", name, err)
	}

	pm.T.Logf("Plugin %s removed successfully", name)
	return nil
}

// IsPluginInstalled reports whether name is installed in the run's
// FINFOCUS_HOME. The match is the plugin name, not a substring, and it does
// not treat a different version as the pinned aws-public.
func (pm *PluginManager) IsPluginInstalled(ctx context.Context, name string) bool {
	_, ok, err := pluginVersion(ctx, pm.BinaryPath, os.Getenv("FINFOCUS_HOME"), name)
	if err != nil {
		pm.T.Logf("plugin list failed: %v", err)
		return false
	}
	return ok
}

// ListPlugins returns the output of plugin list command.
func (pm *PluginManager) ListPlugins(ctx context.Context) (string, error) {
	cmd := pluginCLICommand(ctx, pm.BinaryPath, os.Getenv("FINFOCUS_HOME"), "plugin", "list")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		return "", fmt.Errorf("failed to list plugins: %w\nstderr: %s", err, stderr.String())
	}

	return stdout.String(), nil
}

// EnsurePluginInstalled installs name when it is missing. aws-public is
// installed at E2E_AWS_PUBLIC_VERSION, replacing a different version.
func (pm *PluginManager) EnsurePluginInstalled(ctx context.Context, name string) error {
	want := ""
	if name == awsPublicPlugin {
		spec, err := awsPublicInstallSpec(os.Getenv("E2E_AWS_PUBLIC_VERSION"))
		if err != nil {
			return err
		}
		want = strings.TrimPrefix(spec, awsPublicPlugin+"@")
	}
	got, ok, err := pluginVersion(ctx, pm.BinaryPath, os.Getenv("FINFOCUS_HOME"), name)
	if err != nil {
		return err
	}
	if ok && (want == "" || versionsEqual(got, want)) {
		pm.T.Logf("Plugin %s %s already installed", name, got)
		return nil
	}
	if ok {
		pm.T.Logf("Plugin %s %s does not match pin %s", name, got, want)
	}
	return pm.InstallPlugin(ctx, name)
}

// ShouldCleanupPlugins returns true if plugins should be removed after tests.
// Controlled by E2E_CLEANUP_PLUGINS environment variable (default: false).
// Set to "true" or "1" to enable plugin cleanup.
func ShouldCleanupPlugins() bool {
	val := os.Getenv("E2E_CLEANUP_PLUGINS")
	return val == "true" || val == "1"
}

// CleanupPluginIfEnabled removes a plugin only if E2E_CLEANUP_PLUGINS is set.
// This is useful for test teardown to restore the system state.
func (pm *PluginManager) CleanupPluginIfEnabled(_ context.Context, name string) {
	if !ShouldCleanupPlugins() {
		pm.T.Logf("Plugin cleanup disabled (set E2E_CLEANUP_PLUGINS=true to enable)")
		return
	}
	// The pinned plugin is shared by every test in the process. Removing it
	// here would make the next test fail. The temporary home is deleted when
	// the process exits.
	pm.T.Logf("leaving %s installed; the temporary FINFOCUS_HOME is removed when the run exits", name)
}

// DeferPluginCleanup returns a function suitable for defer that cleans up a plugin.
// Usage: defer pm.DeferPluginCleanup(ctx, "aws-public")()
func (pm *PluginManager) DeferPluginCleanup(ctx context.Context, name string) func() {
	return func() {
		pm.CleanupPluginIfEnabled(ctx, name)
	}
}
