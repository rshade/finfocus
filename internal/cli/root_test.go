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

//nolint:paralleltest // t.Setenv changes the process-wide environment
func TestNewRootCmd(t *testing.T) {
	// Set log level to error to avoid cluttering test output with debug logs
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	tests := []struct {
		name        string
		args        []string
		expectError bool
		checkOutput func(t *testing.T, output string)
	}{
		{
			name:        "help flag",
			args:        []string{"--help"},
			expectError: false,
			checkOutput: func(t *testing.T, output string) {
				assert.Contains(
					t,
					output,
					"FinFocus: Calculate projected and actual cloud costs via plugins",
				)
				assert.Contains(t, output, "Available Commands:")
				assert.Contains(t, output, "cost")
				assert.Contains(t, output, "plugin")
			},
		},
		{
			name:        "version flag",
			args:        []string{"--version"},
			expectError: false,
			checkOutput: func(t *testing.T, output string) {
				assert.Contains(t, output, "finfocus version")
			},
		},
		{
			name:        "debug flag",
			args:        []string{"--debug", "--help"},
			expectError: false,
			checkOutput: func(t *testing.T, output string) {
				assert.Contains(t, output, "FinFocus")
			},
		},
		{
			name:        "invalid command",
			args:        []string{"invalid"},
			expectError: true,
		},
		{
			name:        "cost subcommand help",
			args:        []string{"cost", "--help"},
			expectError: false,
			checkOutput: func(t *testing.T, output string) {
				assert.Contains(t, output, "Cost calculation commands")
				assert.Contains(t, output, "projected")
				assert.Contains(t, output, "actual")
			},
		},
		{
			name:        "plugin subcommand help",
			args:        []string{"plugin", "--help"},
			expectError: false,
			checkOutput: func(t *testing.T, output string) {
				assert.Contains(t, output, "Plugin management commands")
				assert.Contains(t, output, "list")
				assert.Contains(t, output, "validate")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := cli.NewRootCmd("test-version")
			result := axtest.Run(context.Background(), t, cmd, tt.args)

			if tt.expectError {
				require.NotEqual(t, 0, result.ExitCode)
			} else {
				require.Equal(t, 0, result.ExitCode)
				if tt.checkOutput != nil {
					tt.checkOutput(t, string(result.Stdout))
				}
			}
		})
	}
}

func TestRootCmdExamples(t *testing.T) {
	// Set log level to error to avoid cluttering test output with debug logs
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	cmd := cli.NewRootCmd("test-version")

	// Check that examples are present
	assert.NotEmpty(t, cmd.Example)
	assert.Contains(t, cmd.Example, "finfocus cost projected")
	assert.Contains(t, cmd.Example, "finfocus cost actual")
	assert.Contains(t, cmd.Example, "finfocus plugin list")
	assert.Contains(t, cmd.Example, "finfocus plugin validate")
}

func TestRootCmdStructure(t *testing.T) {
	// Set log level to error to avoid cluttering test output with debug logs
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	cmd := cli.NewRootCmd("test-version")

	// Check that main subcommands exist
	costCmd, _, err := cmd.Find([]string{"cost"})
	require.NoError(t, err)
	assert.NotNil(t, costCmd)

	pluginCmd, _, err := cmd.Find([]string{"plugin"})
	require.NoError(t, err)
	assert.NotNil(t, pluginCmd)

	// Check that cost subcommands exist
	projectedCmd, _, err := cmd.Find([]string{"cost", "projected"})
	require.NoError(t, err)
	assert.NotNil(t, projectedCmd)

	actualCmd, _, err := cmd.Find([]string{"cost", "actual"})
	require.NoError(t, err)
	assert.NotNil(t, actualCmd)

	// Check that plugin subcommands exist
	listCmd, _, err := cmd.Find([]string{"plugin", "list"})
	require.NoError(t, err)
	assert.NotNil(t, listCmd)

	validateCmd, _, err := cmd.Find([]string{"plugin", "validate"})
	require.NoError(t, err)
	assert.NotNil(t, validateCmd)

	// Check that mcp-server subcommand exists
	mcpServerCmd, _, err := cmd.Find([]string{"mcp-server"})
	require.NoError(t, err)
	assert.NotNil(t, mcpServerCmd)
}

func TestRootCmdFlags(t *testing.T) {
	// Set log level to error to avoid cluttering test output with debug logs
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	cmd := cli.NewRootCmd("test-version")

	// Check persistent flags
	debugFlag := cmd.PersistentFlags().Lookup("debug")
	assert.NotNil(t, debugFlag)
	assert.Equal(t, "bool", debugFlag.Value.Type())
	assert.Equal(t, "false", debugFlag.DefValue)

	// Check version flag is available
	result := axtest.Run(context.Background(), t, cmd, []string{"--version"})
	require.Equal(t, 0, result.ExitCode)
	assert.Contains(t, string(result.Stdout), "test-version")
}

// TestRootCmdPluginMode tests that the root command correctly detects plugin mode
// and adjusts its Use and Example strings accordingly.
//
//nolint:paralleltest // t.Setenv changes the process-wide environment
func TestRootCmdPluginMode(t *testing.T) {
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")

	tests := []struct {
		name           string
		args           []string
		env            map[string]string
		expectedUse    string
		exampleContain string
		exampleNotHave string
	}{
		{
			name:           "standard mode - regular binary name",
			args:           []string{"/usr/bin/finfocus"},
			env:            map[string]string{},
			expectedUse:    "finfocus",
			exampleContain: "finfocus cost projected",
			exampleNotHave: "pulumi plugin run tool cost",
		},
		{
			name:           "plugin mode - plugin binary name",
			args:           []string{"/usr/bin/pulumi-tool-cost"},
			env:            map[string]string{},
			expectedUse:    "pulumi plugin run tool cost",
			exampleContain: "pulumi plugin run tool cost",
			exampleNotHave: "",
		},
		{
			name:           "plugin mode - Windows binary name with .exe",
			args:           []string{"C:\\pulumi\\plugins\\pulumi-tool-cost.exe"},
			env:            map[string]string{},
			expectedUse:    "pulumi plugin run tool cost",
			exampleContain: "pulumi plugin run tool cost",
			exampleNotHave: "",
		},
		{
			name:           "plugin mode - env var override true",
			args:           []string{"/usr/bin/finfocus"},
			env:            map[string]string{"FINFOCUS_PLUGIN_MODE": "true"},
			expectedUse:    "pulumi plugin run tool cost",
			exampleContain: "pulumi plugin run tool cost",
			exampleNotHave: "",
		},
		{
			name:           "plugin mode - env var override 1",
			args:           []string{"/usr/bin/finfocus"},
			env:            map[string]string{"FINFOCUS_PLUGIN_MODE": "1"},
			expectedUse:    "pulumi plugin run tool cost",
			exampleContain: "pulumi plugin run tool cost",
			exampleNotHave: "",
		},
		{
			name:           "standard mode - env var set to false",
			args:           []string{"/usr/bin/finfocus"},
			env:            map[string]string{"FINFOCUS_PLUGIN_MODE": "false"},
			expectedUse:    "finfocus",
			exampleContain: "finfocus cost projected",
			exampleNotHave: "pulumi plugin run tool cost",
		},
		{
			name:           "plugin mode - binary name takes precedence over false env",
			args:           []string{"/usr/bin/pulumi-tool-cost"},
			env:            map[string]string{"FINFOCUS_PLUGIN_MODE": "false"},
			expectedUse:    "pulumi plugin run tool cost",
			exampleContain: "pulumi plugin run tool cost",
			exampleNotHave: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lookupEnv := func(key string) (string, bool) {
				val, ok := tt.env[key]
				return val, ok
			}

			cmd := cli.NewRootCmdWithArgs("test-version", tt.args, lookupEnv)

			assert.Equal(t, tt.expectedUse, cmd.Use, "Use string mismatch")
			assert.Contains(t, cmd.Example, tt.exampleContain, "Example should contain expected string")
			if tt.exampleNotHave != "" {
				assert.NotContains(t, cmd.Example, tt.exampleNotHave, "Example should not contain unexpected string")
			}
		})
	}
}

// TestRootCmdPluginModeHelpOutput verifies the help output in plugin mode.
func TestRootCmdPluginModeHelpOutput(t *testing.T) {
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")

	lookupEnv := func(key string) (string, bool) {
		if key == "FINFOCUS_PLUGIN_MODE" {
			return "true", true
		}
		return "", false
	}

	cmd := cli.NewRootCmdWithArgs("test-version", []string{"/usr/bin/finfocus"}, lookupEnv)

	result := axtest.Run(context.Background(), t, cmd, []string{"--help"})
	require.Equal(t, 0, result.ExitCode)

	output := string(result.Stdout)
	assert.Contains(t, output, "pulumi plugin run tool cost", "Help should show plugin usage")
	assert.Contains(t, output, "pulumi plugin run tool cost -- cost projected", "Examples should use plugin syntax")
}

// TestRootCmdProjectDirFlag verifies the --project-dir persistent flag:
// 1. Exists as a persistent string flag with empty default
// 2. Is available on subcommands (inherited)
// 3. Appears in help output.
//
//nolint:paralleltest // t.Setenv changes the process-wide environment
func TestRootCmdProjectDirFlag(t *testing.T) {
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	t.Setenv("FINFOCUS_SKIP_MIGRATION_CHECK", "1")

	t.Run("flag exists with correct type and default", func(t *testing.T) {
		cmd := cli.NewRootCmd("test-version")

		flag := cmd.PersistentFlags().Lookup("project-dir")
		require.NotNil(t, flag, "--project-dir persistent flag should exist")
		assert.Equal(t, "string", flag.Value.Type(), "flag should be a string type")
		assert.Empty(t, flag.DefValue, "flag should have empty default value")
		assert.Contains(t, flag.Usage, "project directory",
			"flag usage should describe project directory")
	})

	t.Run("flag available on cost subcommand via help", func(t *testing.T) {
		cmd := cli.NewRootCmd("test-version")
		result := axtest.Run(context.Background(), t, cmd, []string{"cost", "--project-dir", "/some/path", "--help"})

		require.Equal(t, 0, result.ExitCode, "cost --project-dir /some/path --help should succeed")

		output := string(result.Stdout)
		assert.Contains(t, output, "Cost calculation commands",
			"cost help output should be displayed")
	})

	t.Run("flag available on config subcommand via help", func(t *testing.T) {
		cmd := cli.NewRootCmd("test-version")
		result := axtest.Run(
			context.Background(),
			t,
			cmd,
			[]string{"config", "--project-dir", "/another/path", "--help"},
		)

		require.Equal(t, 0, result.ExitCode, "config --project-dir /another/path --help should succeed")

		output := string(result.Stdout)
		assert.Contains(t, output, "Configuration management commands",
			"config help output should be displayed")
	})

	t.Run("flag appears in root help output", func(t *testing.T) {
		cmd := cli.NewRootCmd("test-version")
		result := axtest.Run(context.Background(), t, cmd, []string{"--help"})

		require.Equal(t, 0, result.ExitCode)

		output := string(result.Stdout)
		assert.Contains(t, output, "--project-dir",
			"root help should mention --project-dir flag")
	})
}

// TestExitCodeBehavior verifies that the CLI returns proper exit codes:
// - nil (exit 0) for successful commands
// - error (exit 1) for failed commands
// Note: This tests the Execute() error return, not [os.Exit] directly.
// The main() function converts non-nil errors to [os.Exit](1).
//
//nolint:paralleltest // t.Setenv changes the process-wide environment
func TestExitCodeBehavior(t *testing.T) {
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")

	tests := []struct {
		name        string
		args        []string
		expectError bool
	}{
		{
			name:        "success - help command",
			args:        []string{"--help"},
			expectError: false,
		},
		{
			name:        "success - version command",
			args:        []string{"--version"},
			expectError: false,
		},
		{
			name:        "failure - unknown command",
			args:        []string{"unknown-command"},
			expectError: true,
		},
		{
			name:        "failure - unknown flag",
			args:        []string{"--unknown-flag"},
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := cli.NewRootCmd("test-version")
			result := axtest.Run(context.Background(), t, cmd, tt.args)

			if tt.expectError {
				require.NotEqual(t, 0, result.ExitCode, "Command should return non-zero exit code for exit code 1")
			} else {
				require.Equal(t, 0, result.ExitCode, "Command should return zero exit code for exit code 0")
			}
		})
	}
}

// TestRootCmd_OutsidePulumiProject verifies that running finfocus with no args
// outside a Pulumi project shows help (exits 0, no overview delegation).
func TestRootCmd_OutsidePulumiProject(t *testing.T) {
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	t.Setenv("FINFOCUS_SKIP_MIGRATION_CHECK", "1")
	t.Setenv("FINFOCUS_HIDE_ALIAS_HINT", "1")

	// Change to a temp directory that has no Pulumi.yaml in any ancestor.
	tmpDir := t.TempDir()
	t.Chdir(tmpDir)

	cmd := cli.NewRootCmd("test-version")
	result := axtest.Run(context.Background(), t, cmd, []string{}) // no args — bare invocation

	require.Equal(t, 0, result.ExitCode, "outside Pulumi project, bare invocation should show help (exit 0)")
	output := string(result.Stdout)
	assert.Contains(t, output, "Usage:", "help output should contain the usage line")
	assert.Contains(t, output, "FinFocus", "help output should contain product name")
	assert.Contains(t, output, "Available Commands:", "help output should list commands")
	assert.NotContains(t, output, "[w]")
	// The root Example shows `finfocus --web`; the TUI dashboard hint must not appear.
	assert.NotContains(t, output, "web dashboard · finfocus --web")
}

// TestRootCmd_InPulumiProject verifies that running finfocus with no args
// inside a Pulumi project directory delegates to the overview command.
// The overview command will fail to find the Pulumi CLI in the test environment,
// which confirms delegation happened (the error is from overview, not from help).
func TestRootCmd_InPulumiProject(t *testing.T) {
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	t.Setenv("FINFOCUS_SKIP_MIGRATION_CHECK", "1")
	t.Setenv("FINFOCUS_HIDE_ALIAS_HINT", "1")

	// Create a temp directory with a minimal Pulumi.yaml so FindProject succeeds.
	tmpDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "Pulumi.yaml"),
		[]byte("name: test-project\nruntime: go\n"), 0600))
	t.Chdir(tmpDir)

	cmd := cli.NewRootCmd("test-version")
	result := axtest.Run(context.Background(), t, cmd, []string{}) // no args — bare invocation

	// Delegation to overview will try to detect the Pulumi project and run
	// stack export. In the test environment it will fail (no pulumi CLI or
	// real stack), so an error is expected — but it is an overview error,
	// not Cobra's "command not found" error.
	// Either overview fails (expected) or succeeds — both confirm delegation.
	// We can't assert success because pulumi CLI may not be present in CI.
	// What we assert is that the output does NOT contain "Available Commands:"
	// which would mean we fell through to help instead of overview.
	output := string(result.Stdout)
	if result.ExitCode != 0 {
		t.Logf("overview delegation returned non-zero exit code (expected in CI without pulumi): %d", result.ExitCode)
	}
	assert.NotContains(t, output, "Available Commands:",
		"in Pulumi project, should have delegated to overview, not shown help")
}

// TestRootCmd_HelpFlagAlwaysWorks verifies --help shows usage regardless of directory.
func TestRootCmd_HelpFlagAlwaysWorks(t *testing.T) {
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")

	cmd := cli.NewRootCmd("test-version")
	result := axtest.Run(context.Background(), t, cmd, []string{"--help"})

	require.Equal(t, 0, result.ExitCode, "--help should always exit 0")
	assert.Contains(t, string(result.Stdout), "Available Commands:", "help should list commands")
}

// TestRootCmd_DirectOverviewCallUnchanged verifies that 'finfocus overview' still works
// as a direct subcommand regardless of the working directory.
func TestRootCmd_DirectOverviewCallUnchanged(t *testing.T) {
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	t.Setenv("FINFOCUS_SKIP_MIGRATION_CHECK", "1")

	cmd := cli.NewRootCmd("test-version")
	result := axtest.Run(context.Background(), t, cmd, []string{"overview", "--help"})

	require.Equal(t, 0, result.ExitCode, "'overview --help' should succeed")
	// Cobra's help output shows the Long description (not Short) when both are set.
	// The Long description starts with "Display a unified cost dashboard...".
	assert.Contains(t, string(result.Stdout), "unified cost dashboard",
		"overview help should describe the overview command")
}

func TestRootDefaultTerraformDelegatesToOverview(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	t.Setenv("PATH", t.TempDir())
	project := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(project, "main.tf"), []byte("# Terraform root\n"), 0o600))
	t.Chdir(project)
	result := axtest.Run(context.Background(), t, cli.NewRootCmd("test"), nil)
	assert.Equal(t, 1, result.ExitCode)
	assert.Contains(t, string(result.Stderr), "tofu")
	assert.NotContains(t, string(result.Stdout), "Available Commands:")
}

// A parser-only project has no CLI overview, so the bare command shows help.
func TestRootDefaultParserProjectShowsHelp(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	project := t.TempDir()
	template := []byte("AWSTemplateFormatVersion: '2010-09-09'\nResources: {}\n")
	require.NoError(t, os.WriteFile(filepath.Join(project, "template.yaml"), template, 0o600))
	t.Chdir(project)
	result := axtest.Run(context.Background(), t, cli.NewRootCmd("test"), nil)
	assert.Equal(t, 0, result.ExitCode)
	assert.Contains(t, string(result.Stdout), "Available Commands:")
}

// Commands that read only Pulumi or Terraform keep their missing-project error
// in a parser-only directory.
func TestCostActualParserProjectIsMissingProject(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	project := t.TempDir()
	template := []byte("AWSTemplateFormatVersion: '2010-09-09'\nResources: {}\n")
	require.NoError(t, os.WriteFile(filepath.Join(project, "template.yaml"), template, 0o600))
	t.Chdir(project)
	result := axtest.Run(context.Background(), t, cli.NewRootCmd("test"), []string{"cost", "actual"})
	assert.Equal(t, 2, result.ExitCode)
	assert.Contains(t, string(result.Stdout)+string(result.Stderr), "no Pulumi project or Terraform root found")
}
