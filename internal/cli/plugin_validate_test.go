package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/ax-go/axtest"

	"github.com/rshade/finfocus/internal/cli"
	"github.com/rshade/finfocus/internal/registry"
)

// setupTestEnv sets up test isolation by configuring log level and using a temporary home directory.
func setupTestEnv(t *testing.T) {
	t.Helper()
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	t.Setenv("FINFOCUS_HOME", t.TempDir())
}

//nolint:paralleltest // t.Setenv changes the process-wide environment (via setupTestEnv)
func TestNewPluginValidateCmd(t *testing.T) {
	setupTestEnv(t)

	tests := []struct {
		name        string
		args        []string
		expectError bool
	}{
		{
			name:        "no flags",
			args:        []string{},
			expectError: false,
		},
		{
			name:        "plugin flag with nonexistent plugin",
			args:        []string{"--plugin", "test-plugin"},
			expectError: true, // Plugin doesn't exist, so command should error
		},
		{
			name:        "help flag",
			args:        []string{"--help"},
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			cmd := cli.NewPluginValidateCmd()
			cmd.SetOut(&buf)
			cmd.SetErr(&buf)
			cmd.SetArgs(tt.args)

			err := cmd.Execute()

			if tt.expectError {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

//nolint:paralleltest // t.Setenv changes the process-wide environment (via setupTestEnv)
func TestPluginValidateCmdFlags(t *testing.T) {
	setupTestEnv(t)

	cmd := cli.NewPluginValidateCmd()

	// Check plugin flag
	pluginFlag := cmd.Flags().Lookup("plugin")
	assert.NotNil(t, pluginFlag)
	assert.Equal(t, "string", pluginFlag.Value.Type())
	assert.Empty(t, pluginFlag.DefValue)
	assert.Contains(t, pluginFlag.Usage, "Validate a specific plugin by name")
}

//nolint:paralleltest // t.Setenv changes the process-wide environment (via setupTestEnv)
func TestPluginValidateCmdHelp(t *testing.T) {
	setupTestEnv(t)

	var buf bytes.Buffer
	cmd := cli.NewPluginValidateCmd()
	cmd.SetOut(&buf)
	cmd.SetArgs([]string{"--help"})

	err := cmd.Execute()
	require.NoError(t, err)

	output := buf.String()
	assert.Contains(t, output, "Validate that installed plugins can be loaded and respond to basic API calls")
	assert.Contains(t, output, "--plugin")
	assert.Contains(t, output, "Validate a specific plugin by name")
	assert.Equal(t, "Validate installed plugins", cmd.Short)
}

//nolint:paralleltest // t.Setenv changes the process-wide environment (via setupTestEnv)
func TestPluginValidateCmdExamples(t *testing.T) {
	setupTestEnv(t)

	cmd := cli.NewPluginValidateCmd()

	// Check that examples are present
	assert.NotEmpty(t, cmd.Example)
	assert.Contains(t, cmd.Example, "finfocus plugin validate")
	assert.Contains(t, cmd.Example, "finfocus plugin validate --plugin aws-plugin")
	assert.Contains(t, cmd.Example, "Validate a specific plugin")
	assert.Contains(t, cmd.Example, "--plugin opencost")
}

//nolint:paralleltest // t.Setenv changes the process-wide environment (via setupTestEnv)
func TestValidatePlugin(t *testing.T) {
	setupTestEnv(t)

	// Create a temporary directory for testing
	tmpDir := t.TempDir()

	// Use platform-appropriate binary name and extension
	pluginName := "test-plugin"
	if runtime.GOOS == "windows" {
		pluginName = "test-plugin.exe"
	}

	// Create a mock plugin binary
	pluginPath := filepath.Join(tmpDir, pluginName)
	err := os.WriteFile(pluginPath, []byte("#!/bin/sh\necho test"), 0755)
	require.NoError(t, err)

	// Create a valid manifest
	manifestPath := filepath.Join(tmpDir, "plugin.manifest.json")
	manifestContent := `{
		"name": "test-plugin",
		"version": "1.0.0",
		"description": "Test plugin"
	}`
	err = os.WriteFile(manifestPath, []byte(manifestContent), 0644)
	require.NoError(t, err)

	// Use platform-appropriate name for the non-executable test
	nonExecName := "non-exec"
	if runtime.GOOS == "windows" {
		nonExecName = "non-exec.txt" // Use .txt to ensure it's not recognized as executable
	}

	tests := []struct {
		name        string
		plugin      registry.PluginInfo
		setupFunc   func()
		expectError bool
		errorMsg    string
	}{
		{
			name: "valid plugin",
			plugin: registry.PluginInfo{
				Name:    "test-plugin",
				Version: "1.0.0",
				Path:    pluginPath,
			},
			expectError: false,
		},
		{
			name: "plugin not found",
			plugin: registry.PluginInfo{
				Name:    "missing",
				Version: "1.0.0",
				Path:    filepath.Join(tmpDir, "missing"),
			},
			expectError: true,
			errorMsg:    "plugin binary not found",
		},
		{
			name: "plugin is directory",
			plugin: registry.PluginInfo{
				Name:    "dir-plugin",
				Version: "1.0.0",
				Path:    tmpDir,
			},
			expectError: true,
			errorMsg:    "plugin path is a directory",
		},
		{
			name: "plugin not executable",
			plugin: registry.PluginInfo{
				Name:    "non-exec",
				Version: "1.0.0",
				Path:    filepath.Join(tmpDir, nonExecName),
			},
			setupFunc: func() {
				// Create non-executable file
				nonExecPath := filepath.Join(tmpDir, nonExecName)
				writeErr := os.WriteFile(nonExecPath, []byte("test"), 0644)
				require.NoError(t, writeErr)
			},
			expectError: true,
			errorMsg:    "plugin binary is not executable", // matches both Unix and Windows messages
		},
		{
			name: "manifest name mismatch",
			plugin: registry.PluginInfo{
				Name:    "wrong-name",
				Version: "1.0.0",
				Path:    pluginPath,
			},
			expectError: true,
			errorMsg:    "manifest name mismatch",
		},
		{
			name: "manifest version mismatch",
			plugin: registry.PluginInfo{
				Name:    "test-plugin",
				Version: "2.0.0",
				Path:    pluginPath,
			},
			expectError: true,
			errorMsg:    "manifest version mismatch",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.setupFunc != nil {
				tt.setupFunc()
			}

			ctx := context.Background()
			validateErr := cli.ValidatePlugin(ctx, tt.plugin)

			if tt.expectError {
				require.Error(t, validateErr)
				if tt.errorMsg != "" {
					assert.Contains(t, validateErr.Error(), tt.errorMsg)
				}
			} else {
				require.NoError(t, validateErr)
			}
		})
	}
}

// TestValidatePlugin_ManifestVersionPrefix pins the manifest version rule: one
// leading "v" on either side is ignored, and any other difference fails.
func TestValidatePlugin_ManifestVersionPrefix(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		dir      string
		manifest string
		wantErr  string
	}{
		{name: "bare manifest in v-prefixed dir", dir: "v0.1.2", manifest: "0.1.2"},
		{name: "v-prefixed manifest in bare dir", dir: "0.1.2", manifest: "v0.1.2"},
		{name: "both bare", dir: "0.1.2", manifest: "0.1.2"},
		{name: "both v-prefixed", dir: "v0.1.2", manifest: "v0.1.2"},
		{name: "prerelease across prefixes", dir: "v1.0.0-rc.1", manifest: "1.0.0-rc.1"},
		{
			name:     "real mismatch across prefixes",
			dir:      "v0.1.2",
			manifest: "0.1.0",
			wantErr:  "manifest version mismatch: expected v0.1.2, got 0.1.0",
		},
		{
			name:     "real mismatch bare",
			dir:      "0.1.2",
			manifest: "0.1.0",
			wantErr:  "manifest version mismatch: expected 0.1.2, got 0.1.0",
		},
		{
			name:     "only one v is ignored",
			dir:      "vv0.1.2",
			manifest: "0.1.2",
			wantErr:  "manifest version mismatch: expected vv0.1.2, got 0.1.2",
		},
		{name: "non-semver equal", dir: "dev", manifest: "dev"},
		{name: "non-semver across prefixes", dir: "vdev", manifest: "dev"},
		{
			name:     "non-semver mismatch",
			dir:      "dev",
			manifest: "main",
			wantErr:  "manifest version mismatch: expected dev, got main",
		},
		{
			name:     "empty manifest version",
			dir:      "v0.1.2",
			manifest: "",
			wantErr:  "manifest version mismatch: expected v0.1.2, got ",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			binName := "finfocus-plugin-demo"
			if runtime.GOOS == "windows" {
				binName += ".exe"
			}
			dir := t.TempDir()
			bin := filepath.Join(dir, binName)
			require.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755))
			manifest := `{"name":"demo","version":"` + tt.manifest + `"}`
			require.NoError(t, os.WriteFile(filepath.Join(dir, "plugin.manifest.json"), []byte(manifest), 0o644))

			err := cli.ValidatePlugin(context.Background(), registry.PluginInfo{
				Name:    "demo",
				Version: tt.dir,
				Path:    bin,
			})
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.EqualError(t, err, tt.wantErr)
		})
	}
}

// TestPluginValidateCmd_NoPlugins tests validation with no plugins.
//
//nolint:paralleltest // t.Setenv changes the process-wide environment (via setupTestEnv)
func TestPluginValidateCmd_NoPlugins(t *testing.T) {
	setupTestEnv(t)

	cmd := cli.NewPluginValidateCmd()

	var out bytes.Buffer
	cmd.SetOut(&out)

	err := cmd.Execute()

	// Should succeed and report no plugins
	require.NoError(t, err)

	output := out.String()
	assert.Contains(t, output, "No plugins")
}

// TestPluginValidateCmd_ValidPlugin tests validation with valid plugin.
//
//nolint:paralleltest // t.Setenv changes the process-wide environment (via setupTestEnv)
func TestPluginValidateCmd_ValidPlugin(t *testing.T) {
	setupTestEnv(t)
	tempDir := os.Getenv("FINFOCUS_HOME")
	pluginDir := filepath.Join(tempDir, "plugins")
	kubecostDir := filepath.Join(pluginDir, "kubecost", "v0.1.0")
	err := os.MkdirAll(kubecostDir, 0755)
	require.NoError(t, err)

	// Create valid executable
	createMockPluginBinary(t, kubecostDir, "finfocus-plugin-kubecost")

	cmd := cli.NewPluginValidateCmd()

	var out bytes.Buffer
	cmd.SetOut(&out)

	err = cmd.Execute()
	require.NoError(t, err)

	output := out.String()
	assert.Contains(t, output, "kubecost")
	assert.Contains(t, output, "valid") // Or "✓" depending on implementation
}

// TestPluginValidateCmd_VersionDisplay tests that the text output prints the version
// with exactly one "v" prefix for both "v0.1.0/" and "0.1.0/" directory forms (#1682).
//
//nolint:paralleltest // t.Setenv changes the process-wide environment (via setupTestEnv)
func TestPluginValidateCmd_VersionDisplay(t *testing.T) {
	setupTestEnv(t)
	tempDir := os.Getenv("FINFOCUS_HOME")
	pluginDir := filepath.Join(tempDir, "plugins")

	tests := []struct {
		name      string
		plugin    string
		dirName   string
		wantPrint string
	}{
		{
			name:      "v-prefixed directory (registry install)",
			plugin:    "registry-plugin",
			dirName:   "v0.1.0",
			wantPrint: "Validating registry-plugin v0.1.0...",
		},
		{
			name:      "bare directory (manual install)",
			plugin:    "manual-plugin",
			dirName:   "0.1.0",
			wantPrint: "Validating manual-plugin v0.1.0...",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			versionDir := filepath.Join(pluginDir, tt.plugin, tt.dirName)
			err := os.MkdirAll(versionDir, 0755)
			require.NoError(t, err)
			createMockPluginBinary(t, versionDir, "finfocus-plugin-"+tt.plugin)
		})
	}

	cmd := cli.NewPluginValidateCmd()

	var out bytes.Buffer
	cmd.SetOut(&out)

	err := cmd.Execute()
	require.NoError(t, err)

	output := out.String()
	for _, tt := range tests {
		assert.Contains(t, output, tt.wantPrint)
	}
	assert.NotContains(t, output, "vv0.1.0")
}

// TestPluginValidateCmd_NonExecutable tests validation skips non-executable files.
//
//nolint:paralleltest // t.Setenv changes the process-wide environment (via setupTestEnv)
func TestPluginValidateCmd_NonExecutable(t *testing.T) {
	setupTestEnv(t)
	tempDir := os.Getenv("FINFOCUS_HOME")
	pluginDir := filepath.Join(tempDir, "plugins")
	testDir := filepath.Join(pluginDir, "test-plugin", "v0.1.0")
	err := os.MkdirAll(testDir, 0755)
	require.NoError(t, err)

	// Create non-executable file (no execute permissions)
	pluginBinary := filepath.Join(testDir, "finfocus-plugin-test")
	err = os.WriteFile(pluginBinary, []byte("#!/bin/sh\necho test"), 0644) // 0644 = not executable
	require.NoError(t, err)

	cmd := cli.NewPluginValidateCmd()

	var out bytes.Buffer
	cmd.SetOut(&out)

	err = cmd.Execute()
	require.NoError(t, err)

	output := out.String()
	// Registry filters out non-executable files during discovery, so no plugins found
	assert.Contains(t, output, "No plugins")
}

// TestPluginValidateCmd_SpecVersionWarning tests that a manifest spec_version that
// cannot be checked is a warning on a valid plugin in both formats.
//
//nolint:paralleltest // t.Setenv changes the process-wide environment (via setupTestEnv)
func TestPluginValidateCmd_SpecVersionWarning(t *testing.T) {
	setupTestEnv(t)
	dir := filepath.Join(os.Getenv("FINFOCUS_HOME"), "plugins", "kubecost", "v0.1.0")
	require.NoError(t, os.MkdirAll(dir, 0755))
	createMockPluginBinary(t, dir, "finfocus-plugin-kubecost")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "plugin.manifest.json"),
		[]byte(`{"name":"kubecost","version":"v0.1.0","spec_version":"0.8.1"}`), 0600))

	run := func(args ...string) string {
		result := axtest.Run(
			context.Background(),
			t,
			cli.NewRootCmd("test"),
			append([]string{"plugin", "validate"}, args...),
		)
		require.Equal(t, 0, result.ExitCode, "stderr: %s", result.Stderr)
		return string(result.Stdout)
	}
	const warning = "could not check manifest spec_version"
	assert.Contains(t, run(), "Validating kubecost v0.1.0... OK (WARNING: "+warning)

	var report struct {
		Plugins []struct {
			Valid    bool     `json:"valid"`
			Warnings []string `json:"warnings"`
		} `json:"plugins"`
	}
	require.NoError(t, json.Unmarshal([]byte(run("--format", "json")), &report))
	require.Len(t, report.Plugins, 1)
	assert.True(t, report.Plugins[0].Valid)
	require.Len(t, report.Plugins[0].Warnings, 1)
	assert.Contains(t, report.Plugins[0].Warnings[0], warning)
}

// TestPluginValidateCmd_CanceledContext tests that the spec_version probe stops
// with the command instead of running to its own timeout.
//
//nolint:paralleltest // t.Setenv changes the process-wide environment (via setupTestEnv)
func TestPluginValidateCmd_CanceledContext(t *testing.T) {
	setupTestEnv(t)
	dir := filepath.Join(os.Getenv("FINFOCUS_HOME"), "plugins", "kubecost", "v0.1.0")
	require.NoError(t, os.MkdirAll(dir, 0755))
	createMockPluginBinary(t, dir, "finfocus-plugin-kubecost")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "plugin.manifest.json"),
		[]byte(`{"name":"kubecost","version":"v0.1.0","spec_version":"0.8.1"}`), 0600))

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	cmd := cli.NewPluginValidateCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs(nil)
	_ = cmd.ExecuteContext(ctx)
	assert.Contains(t, out.String(), context.Canceled.Error())
}
