package cli_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/rshade/ax-go/axtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/cli"
)

func TestNewPluginCertifyCmd(t *testing.T) {
	t.Parallel()

	cmd := cli.NewPluginCertifyCmd()

	assert.Equal(t, "certify <plugin-path>", cmd.Use)
	assert.NotEmpty(t, cmd.Short)
	assert.NotEmpty(t, cmd.Long)
	assert.NotEmpty(t, cmd.Example)
}

func TestPluginCertifyCmd_Flags(t *testing.T) {
	t.Parallel()

	cmd := cli.NewPluginCertifyCmd()

	// Check all required flags exist
	expectedFlags := []string{
		"output",
		"mode",
		"timeout",
	}

	for _, flag := range expectedFlags {
		assert.NotNil(t, cmd.Flags().Lookup(flag), "flag %q should exist", flag)
	}
}

func TestPluginCertifyCmd_FlagDefaults(t *testing.T) {
	t.Parallel()

	cmd := cli.NewPluginCertifyCmd()

	assert.Empty(t, cmd.Flags().Lookup("output").DefValue)
	assert.Equal(t, "tcp", cmd.Flags().Lookup("mode").DefValue)
	assert.Equal(t, "10m", cmd.Flags().Lookup("timeout").DefValue)
	assert.Equal(t, "none", cmd.Flags().Lookup("level").DefValue)
}

//nolint:paralleltest // SetResolvedProjectDir sets the process-wide project directory (via NewRootCmd)
func TestPluginCertifyCmd_RequiresArg(t *testing.T) {
	// Note: Cannot use t.Parallel() - tests that execute rootCmd modify global logger state

	rootCmd := cli.NewRootCmd("test")

	// Find the certify command
	certifyCmd, _, err := rootCmd.Find([]string{"plugin", "certify"})
	require.NoError(t, err)
	require.NotNil(t, certifyCmd)

	// Execute without argument should fail
	result := axtest.Run(context.Background(), t, rootCmd, []string{"plugin", "certify"})

	assert.NotEqual(t, 0, result.ExitCode)
	// Cobra should report missing argument
}

//nolint:paralleltest // SetResolvedProjectDir sets the process-wide project directory (via NewRootCmd)
func TestPluginCertifyCmd_InvalidMode(t *testing.T) {
	// Note: Cannot use t.Parallel() - tests that execute rootCmd modify global logger state

	// Create a temporary file to act as a plugin
	tmpDir := t.TempDir()
	pluginPath := filepath.Join(tmpDir, "test-plugin")
	err := os.WriteFile(pluginPath, []byte("#!/bin/bash\necho test"), 0o755)
	require.NoError(t, err)

	rootCmd := cli.NewRootCmd("test")

	result := axtest.Run(
		context.Background(),
		t,
		rootCmd,
		[]string{"plugin", "certify", "--mode", "invalid", pluginPath},
	)

	assert.NotEqual(t, 0, result.ExitCode)
	assert.Contains(t, string(result.Stderr), "invalid mode")
}

//nolint:paralleltest // SetResolvedProjectDir sets the process-wide project directory (via NewRootCmd)
func TestPluginCertifyCmd_InvalidLevel(t *testing.T) {
	pluginPath := filepath.Join(t.TempDir(), "test-plugin")
	require.NoError(t, os.WriteFile(pluginPath, []byte("#!/bin/bash\necho test"), 0o755))

	result := axtest.Run(
		context.Background(),
		t,
		cli.NewRootCmd("test"),
		[]string{"plugin", "certify", "--level", "expert", pluginPath},
	)

	assert.Equal(t, 2, result.ExitCode)
	assert.Contains(t, string(result.Stderr), "invalid level")
}

//nolint:paralleltest // SetResolvedProjectDir sets the process-wide project directory (via NewRootCmd)
func TestPluginCertifyCmd_InvalidTimeout(t *testing.T) {
	// Note: Cannot use t.Parallel() - tests that execute rootCmd modify global logger state

	// Create a temporary file to act as a plugin
	tmpDir := t.TempDir()
	pluginPath := filepath.Join(tmpDir, "test-plugin")
	err := os.WriteFile(pluginPath, []byte("#!/bin/bash\necho test"), 0o755)
	require.NoError(t, err)

	rootCmd := cli.NewRootCmd("test")

	result := axtest.Run(
		context.Background(),
		t,
		rootCmd,
		[]string{"plugin", "certify", "--timeout", "invalid", pluginPath},
	)

	assert.NotEqual(t, 0, result.ExitCode)
	assert.Contains(t, string(result.Stderr), "invalid timeout")
}

//nolint:paralleltest // SetResolvedProjectDir sets the process-wide project directory (via NewRootCmd)
func TestPluginCertifyCmd_PluginNotFound(t *testing.T) {
	// Note: Cannot use t.Parallel() - tests that execute rootCmd modify global logger state

	rootCmd := cli.NewRootCmd("test")

	result := axtest.Run(context.Background(), t, rootCmd, []string{"plugin", "certify", "/nonexistent/plugin"})

	assert.NotEqual(t, 0, result.ExitCode)
	assert.Contains(t, string(result.Stderr), "plugin not found")
}

//nolint:paralleltest // SetResolvedProjectDir sets the process-wide project directory (via NewRootCmd)
func TestPluginCertifyCmd_CommandRegistered(t *testing.T) {
	// Note: Cannot use t.Parallel() - tests that execute rootCmd modify global logger state

	rootCmd := cli.NewRootCmd("test")

	// Verify the command is properly registered
	certifyCmd, _, err := rootCmd.Find([]string{"plugin", "certify"})
	require.NoError(t, err)
	require.NotNil(t, certifyCmd)

	assert.Equal(t, "certify <plugin-path>", certifyCmd.Use)
}

func TestPluginCertifyCmd_OutputShortFlag(t *testing.T) {
	t.Parallel()

	cmd := cli.NewPluginCertifyCmd()

	// Verify short flag exists for output
	outputFlag := cmd.Flags().Lookup("output")
	assert.NotNil(t, outputFlag)
	assert.Equal(t, "o", outputFlag.Shorthand)
}
