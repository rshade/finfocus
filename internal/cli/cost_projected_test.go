package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rshade/ax-go"
	"github.com/rshade/ax-go/axtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/cli"
	"github.com/rshade/finfocus/internal/engine"
)

//nolint:paralleltest // t.Setenv changes the process-wide environment
func TestNewCostProjectedCmd(t *testing.T) {
	// Set log level to error to avoid cluttering test output with debug logs
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	tests := []struct {
		name        string
		args        []string
		expectError bool
		errorMsg    string
	}{
		{
			name:        "no flags triggers auto-detection (T017)",
			args:        []string{},
			expectError: true,
			// Without pulumi-json, auto-detection kicks in and fails because
			// pulumi isn't available or no Pulumi project found.
			// The error must NOT be "required flag(s) \"pulumi-json\" not set".
			errorMsg: "",
		},
		{
			name:        "help flag",
			args:        []string{"--help"},
			expectError: false,
		},
		{
			name: "with all flags",
			args: []string{
				"--pulumi-json", "test.json",
				"--spec-dir", "/tmp/specs",
				"--adapter", "test-adapter",
				"--output", "json",
				"--filter", "type=aws:ec2/instance",
			},
			expectError: true, // Will fail because file doesn't exist
			errorMsg:    "loading Pulumi plan",
		},
		{
			name:        "with only pulumi-json flag",
			args:        []string{"--pulumi-json", "test.json"},
			expectError: true, // Will fail because file doesn't exist
			errorMsg:    "loading Pulumi plan",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			cmd := cli.NewCostProjectedCmd()
			cmd.SetOut(&buf)
			cmd.SetErr(&buf)
			cmd.SetArgs(tt.args)

			err := cmd.Execute()

			if tt.expectError {
				require.Error(t, err)
				if tt.errorMsg != "" {
					assert.Contains(t, err.Error(), tt.errorMsg)
				}
			} else {
				require.NoError(t, err)
			}
		})
	}
}

// TestCostProjectedWithoutPulumiJson verifies the command does not error with
// "required flag not set" when --pulumi-json is omitted (T017).
func TestCostProjectedWithoutPulumiJson(t *testing.T) {
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")

	isolateFromPulumiProject(t)

	var buf bytes.Buffer
	cmd := cli.NewCostProjectedCmd()
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs([]string{})

	err := cmd.Execute()

	// Command will error (no Pulumi project in test env), but the error
	// must NOT be about a required flag.
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "required flag")
	assert.NotContains(t, err.Error(), "pulumi-json\" not set")
}

// TestCostProjectedFlagHelp verifies help text says "optional" for --pulumi-json (T018).
func TestCostProjectedFlagHelp(t *testing.T) {
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")

	var buf bytes.Buffer
	cmd := cli.NewCostProjectedCmd()
	cmd.SetOut(&buf)
	cmd.SetArgs([]string{"--help"})

	err := cmd.Execute()
	require.NoError(t, err)

	output := buf.String()
	assert.Contains(t, output, "optional")
	assert.Contains(t, output, "auto-detected")
	assert.NotContains(t, output, "(required)")
}

func TestCostProjectedCmdFlags(t *testing.T) {
	// Set log level to error to avoid cluttering test output with debug logs
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	cmd := cli.NewCostProjectedCmd()

	// Check required flags
	pulumiJSONFlag := cmd.Flags().Lookup("pulumi-json")
	assert.NotNil(t, pulumiJSONFlag)
	assert.Equal(t, "string", pulumiJSONFlag.Value.Type())
	assert.Empty(t, pulumiJSONFlag.DefValue)

	// Check optional flags
	specDirFlag := cmd.Flags().Lookup("spec-dir")
	assert.NotNil(t, specDirFlag)
	assert.Equal(t, "string", specDirFlag.Value.Type())

	adapterFlag := cmd.Flags().Lookup("adapter")
	assert.NotNil(t, adapterFlag)
	assert.Equal(t, "string", adapterFlag.Value.Type())

	outputFlag := cmd.Flags().Lookup("output")
	assert.NotNil(t, outputFlag)
	assert.Equal(t, "string", outputFlag.Value.Type())
	assert.Empty(t, outputFlag.DefValue)

	filterFlag := cmd.Flags().Lookup("filter")
	assert.NotNil(t, filterFlag)
	assert.Equal(t, "stringArray", filterFlag.Value.Type())
	assert.Equal(t, "[]", filterFlag.DefValue)
}

func TestCostProjectedCmdHelp(t *testing.T) {
	// Set log level to error to avoid cluttering test output with debug logs
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	var buf bytes.Buffer
	cmd := cli.NewCostProjectedCmd()
	cmd.SetOut(&buf)
	cmd.SetArgs([]string{"--help"})

	err := cmd.Execute()
	require.NoError(t, err)

	output := buf.String()
	assert.Contains(t, output, "Calculate projected costs")
	assert.Contains(t, output, "auto-detect")
	assert.Contains(t, output, "--pulumi-json")
	assert.Contains(t, output, "--spec-dir")
	assert.Contains(t, output, "--adapter")
	assert.Contains(t, output, "--output")
	assert.Contains(t, output, "--filter")
	assert.Contains(t, output, "Resource filter expressions")
}

func TestCostProjectedCmdExamples(t *testing.T) {
	// Set log level to error to avoid cluttering test output with debug logs
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	cmd := cli.NewCostProjectedCmd()

	// Check that examples are present
	assert.NotEmpty(t, cmd.Example)
	assert.Contains(t, cmd.Example, "finfocus cost projected")
	assert.Contains(t, cmd.Example, "--pulumi-json plan.json")
	assert.Contains(t, cmd.Example, "--stack production")
	assert.Contains(t, cmd.Example, "--filter \"type=aws:ec2/instance\"")
	assert.Contains(t, cmd.Example, "--output json")
	assert.Contains(t, cmd.Example, "--adapter aws-plugin")
	assert.Contains(t, cmd.Example, "--spec-dir ./custom-specs")
}

// TestStackFlagExists verifies the --stack flag is present on the cost parent
// command and inherited by the projected subcommand (T028).
func TestStackFlagExists(t *testing.T) {
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")

	root := cli.NewRootCmd("test")
	costCmd, _, err := root.Find([]string{"cost"})
	require.NoError(t, err)
	require.NotNil(t, costCmd)

	stackFlag := costCmd.PersistentFlags().Lookup("stack")
	require.NotNil(t, stackFlag, "--stack flag should be on cost parent command")
	assert.Equal(t, "string", stackFlag.Value.Type())
	assert.Empty(t, stackFlag.DefValue)
	assert.Contains(t, stackFlag.Usage, "auto-detection")
}

// TestStackFlagPassedThrough verifies that --stack is accepted during
// auto-detection (no --pulumi-json). The error should come from auto-detection,
// not from an unknown flag (T029).
func TestStackFlagPassedThrough(t *testing.T) {
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")

	isolateFromPulumiProject(t)

	root := cli.NewRootCmd("test")
	result := axtest.Run(context.Background(), t, root, []string{"cost", "projected", "--stack", "production"})

	// Command errors because auto-detection fails (no pulumi binary or project),
	// but the --stack flag must be accepted without "unknown flag" error.
	assert.NotEqual(t, 0, result.ExitCode)
	assert.NotContains(t, string(result.Stderr), "unknown flag")
	assert.NotContains(t, string(result.Stderr), "unknown shorthand flag")
}

// TestStackFlagIgnoredWithPulumiJson verifies that --stack is ignored when
// --pulumi-json is provided. The error should be about loading the plan file,
// not about auto-detection or stack resolution (T030).
func TestStackFlagIgnoredWithPulumiJson(t *testing.T) {
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")

	root := cli.NewRootCmd("test")
	result := axtest.Run(context.Background(), t, root, []string{
		"cost", "projected",
		"--pulumi-json", "nonexistent.json",
		"--stack", "production",
	})

	assert.NotEqual(t, 0, result.ExitCode)
	// Should fail on file loading, not on stack resolution
	assert.Contains(t, string(result.Stderr), "loading Pulumi plan")
}

func TestCostProjectedCmd_JobsFlag(t *testing.T) {
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	cmd := cli.NewCostProjectedCmd()

	jobsFlag := cmd.Flags().Lookup("jobs")
	require.NotNil(t, jobsFlag, "--jobs flag should exist")
	assert.Equal(t, "int", jobsFlag.Value.Type())
	assert.Equal(t, "0", jobsFlag.DefValue)

	// Check shorthand
	jobsShortFlag := cmd.Flags().ShorthandLookup("j")
	require.NotNil(t, jobsShortFlag, "-j shorthand should exist")
	assert.Equal(t, "jobs", jobsShortFlag.Name)
}

func TestCostProjectedCmd_NegativeJobs(t *testing.T) {
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")

	var buf bytes.Buffer
	cmd := cli.NewCostProjectedCmd()
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs([]string{"--pulumi-json", "test.json", "--jobs", "-1"})

	err := cmd.Execute()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--jobs must be non-negative")
}

func TestCostProjectedCmdErrorSummaryDisplay(t *testing.T) {
	// Set log level to error to avoid cluttering test output with debug logs
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	// This test verifies that the CLI correctly displays error summary after table output
	// when there are errors during cost calculation.
	//
	// Note: This is a structural test. Full integration testing with actual errors
	// requires a mock plugin that returns errors, which would be in test/integration/.
	// For now, we verify the command structure supports error display.

	cmd := cli.NewCostProjectedCmd()

	// Verify the command has the expected structure for error handling
	assert.NotNil(t, cmd.RunE, "Command should have RunE for error handling")

	// Verify output streams can be set (needed for error summary display)
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)

	// Verify the command accepts the required flags
	pulumiJSONFlag := cmd.Flags().Lookup("pulumi-json")
	assert.NotNil(t, pulumiJSONFlag, "Should have pulumi-json flag for plan input")

	outputFlag := cmd.Flags().Lookup("output")
	assert.NotNil(t, outputFlag, "Should have output flag for format selection")
}

// createTestPlan creates a temporary Pulumi plan JSON file for testing.
func createTestPlan(t *testing.T, resources []map[string]interface{}) string {
	t.Helper()

	plan := map[string]interface{}{
		"resources": resources,
	}

	tempDir := t.TempDir()
	planPath := filepath.Join(tempDir, "plan.json")

	data, err := json.Marshal(plan)
	require.NoError(t, err)

	err = os.WriteFile(planPath, data, 0644)
	require.NoError(t, err)

	return planPath
}

// TestCostProjectedCmd_Success tests basic projected cost calculation.
func TestCostProjectedCmd_Success(t *testing.T) {
	// Set log level to error to avoid cluttering test output with debug logs
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	isolateConfig(t)

	resources := []map[string]interface{}{
		{
			"type": "aws:ec2/instance:Instance",
			"urn":  "urn:pulumi:stack::project::aws:ec2/instance:Instance::my-instance",
			"inputs": map[string]interface{}{
				"instanceType": "t3.micro",
			},
		},
	}

	planPath := createTestPlan(t, resources)

	cmd := cli.NewCostProjectedCmd()
	cmd.SetArgs([]string{"--pulumi-json", planPath, "--output", "json"})

	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)

	err := cmd.Execute()

	// Should succeed (without plugins/specs, returns empty results)
	require.NoError(t, err)
	assert.Contains(t, errOut.String(), "no resources to price", "a plan with no steps is an empty plan")

	// Verify JSON output (AggregatedResults format)
	var results engine.AggregatedResults
	err = json.Unmarshal(out.Bytes(), &results)
	require.NoError(t, err)

	// Without plugins or specs, returns empty resources
	assert.Empty(t, results.Resources)
	assert.Empty(t, results.Summary.Currency)
}

// TestCostProjectedCmd_MissingPlanFile tests error handling for missing file.
func TestCostProjectedCmd_MissingPlanFile(t *testing.T) {
	// Set log level to error to avoid cluttering test output with debug logs
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	cmd := cli.NewCostProjectedCmd()
	cmd.SetArgs([]string{"--pulumi-json", "/nonexistent/plan.json"})

	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)

	err := cmd.Execute()

	require.Error(t, err)
	assert.Contains(t, err.Error(), "loading Pulumi plan")
}

// TestCostProjectedCmd_InvalidJSON tests error handling for invalid JSON.
func TestCostProjectedCmd_InvalidJSON(t *testing.T) {
	// Set log level to error to avoid cluttering test output with debug logs
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	tempDir := t.TempDir()
	planPath := filepath.Join(tempDir, "invalid.json")

	err := os.WriteFile(planPath, []byte("not valid json"), 0644)
	require.NoError(t, err)

	cmd := cli.NewCostProjectedCmd()
	cmd.SetArgs([]string{"--pulumi-json", planPath})

	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)

	err = cmd.Execute()

	require.Error(t, err)
	assert.Contains(t, err.Error(), "loading Pulumi plan")
}

// TestCostProjectedCmd_MultipleResources tests calculation with multiple resources.
func TestCostProjectedCmd_MultipleResources(t *testing.T) {
	// Set log level to error to avoid cluttering test output with debug logs
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	isolateConfig(t)

	resources := []map[string]interface{}{
		{
			"type": "aws:ec2/instance:Instance",
			"urn":  "urn:pulumi:stack::project::aws:ec2/instance:Instance::instance-1",
		},
		{
			"type": "aws:s3/bucket:Bucket",
			"urn":  "urn:pulumi:stack::project::aws:s3/bucket:Bucket::bucket-1",
		},
		{
			"type": "aws:rds/instance:Instance",
			"urn":  "urn:pulumi:stack::project::aws:rds/instance:Instance::db-1",
		},
	}

	planPath := createTestPlan(t, resources)

	cmd := cli.NewCostProjectedCmd()
	cmd.SetArgs([]string{"--pulumi-json", planPath, "--output", "json"})

	var out bytes.Buffer
	cmd.SetOut(&out)

	err := cmd.Execute()
	require.NoError(t, err)

	var results engine.AggregatedResults
	err = json.Unmarshal(out.Bytes(), &results)
	require.NoError(t, err)

	assert.Empty(t, results.Resources) // No plugins/specs = empty
}

// TestCostProjectedCmd_OutputFormatsAndFilters consolidates tests for table/NDJSON output
// formats and type/provider filtering into a single table-driven test (#782).
//
//nolint:paralleltest // t.Setenv changes the process-wide environment
func TestCostProjectedCmd_OutputFormatsAndFilters(t *testing.T) {
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	isolateConfig(t)

	tests := []struct {
		name          string
		resources     []map[string]interface{}
		args          []string
		checkTable    bool     // if true, check for table-specific strings
		tableContains []string // substrings expected in table output
		checkNDJSON   bool     // if true, expect empty NDJSON output
		checkJSON     bool     // if true, unmarshal JSON and check empty resources
	}{
		{
			name: "table output",
			resources: []map[string]interface{}{
				{
					"type": "aws:ec2/instance:Instance",
					"urn":  "urn:pulumi:stack::project::aws:ec2/instance:Instance::my-instance",
				},
			},
			args:          []string{"--output", "table"},
			checkTable:    true,
			tableContains: []string{"COST DIFF", "Before", "After"},
		},
		{
			name: "NDJSON output",
			resources: []map[string]interface{}{
				{
					"type": "aws:ec2/instance:Instance",
					"urn":  "urn:pulumi:stack::project::aws:ec2/instance:Instance::instance-1",
				},
				{
					"type": "aws:s3/bucket:Bucket",
					"urn":  "urn:pulumi:stack::project::aws:s3/bucket:Bucket::bucket-1",
				},
			},
			args:        []string{"--output", "ndjson"},
			checkNDJSON: true,
		},
		{
			name: "filter by type",
			resources: []map[string]interface{}{
				{
					"type": "aws:ec2/instance:Instance",
					"urn":  "urn:pulumi:stack::project::aws:ec2/instance:Instance::instance-1",
				},
				{
					"type": "aws:s3/bucket:Bucket",
					"urn":  "urn:pulumi:stack::project::aws:s3/bucket:Bucket::bucket-1",
				},
			},
			args:      []string{"--filter", "type=ec2", "--output", "json"},
			checkJSON: true,
		},
		{
			name: "filter by provider",
			resources: []map[string]interface{}{
				{
					"type": "aws:ec2/instance:Instance",
					"urn":  "urn:pulumi:stack::project::aws:ec2/instance:Instance::instance-1",
				},
				{
					"type": "azure:compute/virtualMachine:VirtualMachine",
					"urn":  "urn:pulumi:stack::project::azure:compute/virtualMachine:VirtualMachine::vm-1",
				},
			},
			args:      []string{"--filter", "provider=aws", "--output", "json"},
			checkJSON: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			planPath := createTestPlan(t, tt.resources)

			cmd := cli.NewCostProjectedCmd()
			cmd.SetArgs(append([]string{"--pulumi-json", planPath}, tt.args...))

			var out bytes.Buffer
			cmd.SetOut(&out)

			err := cmd.Execute()
			require.NoError(t, err)

			output := out.String()

			switch {
			case tt.checkTable:
				for _, s := range tt.tableContains {
					assert.Contains(t, output, s)
				}
			case tt.checkNDJSON:
				assert.Empty(t, output) // No plugins/specs = no NDJSON lines
			case tt.checkJSON:
				var results engine.AggregatedResults
				err = json.Unmarshal(out.Bytes(), &results)
				require.NoError(t, err)
				assert.Empty(t, results.Resources) // No plugins/specs = empty
			}
		})
	}
}

// TestCostProjectedCmd_EmptyPlan tests handling of plan with no resources.
func TestCostProjectedCmd_EmptyPlan(t *testing.T) {
	// Set log level to error to avoid cluttering test output with debug logs
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	isolateConfig(t)

	resources := []map[string]interface{}{}
	planPath := createTestPlan(t, resources)

	cmd := cli.NewCostProjectedCmd()
	cmd.SetArgs([]string{"--pulumi-json", planPath, "--output", "json"})

	var out bytes.Buffer
	cmd.SetOut(&out)

	err := cmd.Execute()
	require.NoError(t, err)

	var results engine.AggregatedResults
	err = json.Unmarshal(out.Bytes(), &results)
	require.NoError(t, err)

	assert.Empty(t, results.Resources)
	assert.InDelta(t, 0.0, results.Summary.TotalMonthly, 1e-9)
}

// TestCostProjectedCmd_NoArgs tests error when command invoked with no arguments.
func TestCostProjectedCmd_NoArgs(t *testing.T) {
	// Set log level to error to avoid cluttering test output with debug logs
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	cmd := cli.NewCostProjectedCmd()
	cmd.SetArgs([]string{}) // No flags

	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)

	err := cmd.Execute()

	require.Error(t, err)
}

// TestCostProjectedCmd_InvalidOutputFormat tests handling of invalid output format.
func TestCostProjectedCmd_InvalidOutputFormat(t *testing.T) {
	// Set log level to error to avoid cluttering test output with debug logs
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	resources := []map[string]interface{}{
		{
			"type": "aws:ec2/instance:Instance",
			"urn":  "urn:pulumi:stack::project::aws:ec2/instance:Instance::my-instance",
		},
	}

	planPath := createTestPlan(t, resources)

	cmd := cli.NewCostProjectedCmd()
	cmd.SetArgs([]string{"--pulumi-json", planPath, "--output", "invalid-format"})

	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)

	err := cmd.Execute()

	require.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported output format")
}

// TestCostProjectedCmd_ComplexResourceProperties tests resources with complex properties.
func TestCostProjectedCmd_ComplexResourceProperties(t *testing.T) {
	// Set log level to error to avoid cluttering test output with debug logs
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	isolateConfig(t)

	resources := []map[string]interface{}{
		{
			"type": "aws:ec2/instance:Instance",
			"urn":  "urn:pulumi:stack::project::aws:ec2/instance:Instance::my-instance",
			"inputs": map[string]interface{}{
				"instanceType": "t3.micro",
				"tags": map[string]interface{}{
					"Environment": "production",
					"Team":        "backend",
				},
				"ebsBlockDevices": []interface{}{
					map[string]interface{}{
						"volumeSize": 100,
						"volumeType": "gp3",
					},
				},
			},
		},
	}

	planPath := createTestPlan(t, resources)

	cmd := cli.NewCostProjectedCmd()
	cmd.SetArgs([]string{"--pulumi-json", planPath, "--output", "json"})

	var out bytes.Buffer
	cmd.SetOut(&out)

	err := cmd.Execute()
	require.NoError(t, err)

	var results engine.AggregatedResults
	err = json.Unmarshal(out.Bytes(), &results)
	require.NoError(t, err)

	assert.Empty(t, results.Resources) // No plugins/specs = empty
}

//nolint:paralleltest // t.Setenv changes the process-wide environment
func TestCostProjectedTerraformStateFlagValidation(t *testing.T) {
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	tests := []struct {
		name     string
		args     []string
		errorMsg string
	}{
		{
			name:     "terraform-state with pulumi-json is mutually exclusive",
			args:     []string{"--terraform-state", "t.tfstate", "--pulumi-json", "p.json"},
			errorMsg: "mutually exclusive",
		},
		{
			name:     "terraform-state missing file",
			args:     []string{"--terraform-state", "missing.tfstate"},
			errorMsg: "loading terraform state",
		},
		{
			name: "terraform-state encrypted",
			args: []string{
				"--terraform-state", "../../examples/plans/terraform-encrypted-state.json",
			},
			errorMsg: "encrypted",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			cmd := cli.NewCostProjectedCmd()
			cmd.SetOut(&buf)
			cmd.SetErr(&buf)
			cmd.SetArgs(tt.args)

			err := cmd.Execute()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.errorMsg)
			assert.Equal(t, ax.ExitValidation, ax.ErrorExitCode(err))
		})
	}
}

func TestCostProjectedTerraformStateEndToEnd(t *testing.T) {
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	t.Setenv("FINFOCUS_CACHE_TTL", "0")
	var buf bytes.Buffer
	cmd := cli.NewCostProjectedCmd()
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs([]string{
		"--terraform-state", "../../examples/plans/terraform-simple-state.json",
		// No such plugin exists, so the registry deterministically opens zero
		// clients and every resource lands at $0 / no-cost-data.
		"--adapter", "finfocus-plugin-nonexistent",
		"--output", "json",
	})

	err := cmd.Execute()
	require.NoError(t, err)
	assert.Contains(t, buf.String(), "aws_instance.web")
	assert.Contains(t, buf.String(), "aws_s3_bucket.assets")
	assert.Equal(t, 1, strings.Count(buf.String(), "resolve_resource_types capability"))
}

//nolint:paralleltest // isolates process-wide configuration and the working directory
func TestCostProjected_FailedPulumiPreview(t *testing.T) {
	isolateConfig(t)
	isolateFromPulumiProject(t)
	planPath := filepath.Join(t.TempDir(), "preview.json")
	const preview = `{
		"steps":[{"op":"create","type":"aws:s3/bucket:Bucket","urn":"urn:pulumi:dev::demo::aws:s3/bucket:Bucket::data"}],
		"diagnostics":[{"severity":"error","message":"token=secret"}]
	}`
	require.NoError(t, os.WriteFile(planPath, []byte(preview), 0600))

	result := axtest.Run(t.Context(), t, cli.NewRootCmd("test"),
		[]string{"cost", "projected", "--pulumi-json", planPath, "--output", "json"})
	assert.Equal(t, ax.ExitValidation, result.ExitCode)
	assert.Empty(t, result.Stdout)
	// A logging notice may precede the JSON error on stderr.
	stderr := bytes.TrimSpace(result.Stderr)
	lastLine := stderr[bytes.LastIndexByte(stderr, '\n')+1:]
	var envelope ax.Error
	require.NoError(t, json.Unmarshal(lastLine, &envelope), "%s", result.Stderr)
	assert.Equal(t, "validation_error", envelope.ErrorCode)
	assert.Contains(t, envelope.Message, "preview failed")
	assert.Contains(t, envelope.Message, "plan may be incomplete")
	assert.NotContains(t, string(result.Stderr), "token=secret")
}
