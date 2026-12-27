package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rshade/ax-go"
	"github.com/rshade/ax-go/axtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestToValidationError(t *testing.T) {
	t.Parallel()

	t.Run("nil error passes through", func(t *testing.T) {
		t.Parallel()
		assert.NoError(t, toValidationError(context.Background(), nil))
	})

	t.Run("plain error becomes validation_error with exit code 2", func(t *testing.T) {
		t.Parallel()
		cause := errors.New("--from is required when using --terraform-state")
		err := toValidationError(context.Background(), cause)
		require.Error(t, err)

		assert.Equal(t, ax.ExitValidation, ax.ErrorExitCode(err))

		var axErr *ax.Error
		require.ErrorAs(t, err, &axErr)
		assert.Equal(t, "validation_error", axErr.ErrorCode)
		assert.Equal(t, cause.Error(), axErr.Error())
		require.ErrorIs(t, err, cause)
	})

	t.Run("existing ax error is unchanged", func(t *testing.T) {
		t.Parallel()
		original := ax.NewError(context.Background(), "budget_exceeded", "over budget",
			ax.WithErrorExitCode(42))
		err := toValidationError(context.Background(), original)
		require.Error(t, err)
		assert.Same(t, original, err)
		assert.Equal(t, 42, ax.ErrorExitCode(err))
	})
}

//nolint:paralleltest // NewRootCmd sets the resolved project dir, which is process-wide state.
func TestRootCmdFlagErrorsExitAsValidation(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "unknown flag", args: []string{"cost", "projected", "--web"}, want: "unknown flag: --web"},
		{name: "missing flag argument", args: []string{"--stack"}, want: "flag needs an argument: --stack"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := NewRootCmdWithArgs("test", tt.args, func(string) (string, bool) { return "", false })
			cmd.SetArgs(tt.args)
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)

			err := cmd.Execute()
			require.Error(t, err)
			assert.Equal(t, ax.ExitValidation, ax.ErrorExitCode(err))
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

// TestInvalidCommandInputs exercises Cobra's own argument checks as well as
// command handlers through ax.Execute. Scripts use both the code and the JSON
// envelope to decide whether to fix the invocation or retry.
//
//nolint:paralleltest // Each command uses the process-wide config and environment.
func TestInvalidCommandInputs(t *testing.T) {
	isolateClusterTestConfig(t)
	t.Setenv("FINFOCUS_SKIP_MIGRATION_CHECK", "1")
	state := filepath.Join("..", "..", "testdata", "overview", "state-no-changes.json")
	plan := filepath.Join("..", "..", "testdata", "overview", "plan-mixed-changes.json")
	bad := filepath.Join(t.TempDir(), "bad.json")
	require.NoError(t, os.WriteFile(bad, []byte("{"), 0o600))
	missing := filepath.Join(t.TempDir(), "missing.json")
	overview := func(flags ...string) []string {
		return append([]string{"overview", "--yes", "--plain", "--pulumi-state", state}, flags...)
	}
	recs := func(flags ...string) []string {
		return append([]string{"cost", "recommendations", "--pulumi-json", plan}, flags...)
	}
	tests := []struct {
		args        []string
		errContains string
	}{
		{overview("--from", "nope"), "invalid date range: parsing 'from' date"},
		{overview("--from", "2025-01-02", "--to", "2025-01-01"), "'to' date must be after 'from' date"},
		{overview("--exit-code", "999"), "--exit-code must be between 0 and 255, got 999"},
		{overview("--exit-code", "-1"), "--exit-code must be between 0 and 255, got -1"},
		{[]string{"overview", "--plain", "--pulumi-state", missing}, "resolve overview data: loading Pulumi state"},
		{[]string{"overview", "--plain", "--pulumi-state", bad}, "invalid JSON"},
		{[]string{"overview", "--plain", "--pulumi-json", missing}, "resolve overview data: loading Pulumi plan"},
		{[]string{"overview", "--plain", "--pulumi-json", bad}, "invalid JSON"},
		{overview("--pulumi-json", missing), "resolve overview data: loading Pulumi plan"},
		{recs("--sort", "bogus"), "invalid sort field"},
		{recs("--limit", "-1"), "invalid pagination parameters: limit cannot be negative"},
		{recs("--page", "-1"), "invalid pagination parameters: page cannot be negative"},
		{recs("--offset", "-1"), "invalid pagination parameters: offset cannot be negative"},
		{[]string{"cost", "recommendations", "--pulumi-json", missing}, "loading Pulumi plan"},
		{[]string{"cost", "recommendations", "--pulumi-json", bad}, "invalid JSON"},
		{[]string{"cost", "recommendations", "dismiss", "rec", "--reason", "bogus"}, "invalid dismissal reason"},
		{[]string{"cost", "recommendations", "snooze", "rec", "--until", "nope"}, "invalid date format"},
		{[]string{"cost", "recommendations", "snooze", "rec", "--until", "2001-01-01"}, "must be in the future"},
		{[]string{"cost", "estimate", "--pulumi-json", plan, "--modify", "bad"}, "parsing modifications"},
		{[]string{"cost", "estimate", "--provider", "aws", "--resource-type", "aws:ec2/instance:Instance",
			"--region", "us-east-1", "--property", "bad"}, "parsing properties"},
		{[]string{"config", "validate", "--file", missing}, "reading configuration"},
		{[]string{"config", "get", "invalid_argument"}, "unknown configuration section"},
		{[]string{"plugin", "init", "Bad_Name", "--author", "test", "--providers", "aws"}, "invalid plugin name"},
		{[]string{"plugin", "install"}, "accepts 1 arg(s), received 0"},
		{[]string{"config", "set"}, "accepts 2 arg(s), received 0"},
		{[]string{"cost", "recommendations", "dismiss"}, "accepts 1 arg(s), received 0"},
		{[]string{"cost", "push", "extra"}, `unknown command "extra" for "finfocus cost push"`},
		{[]string{"logs", "extra"}, `unknown command "extra" for "finfocus logs"`},
		{[]string{"nosuch"}, `unknown command "nosuch" for "finfocus"`},
		{[]string{"costt"}, "Did you mean this?\n\tcost"},
		{[]string{"cost", "projected", "--pulumi-json", plan, "--exit-code", "999"}, "--exit-code must be between"},
		{[]string{"cost", "actual", "--pulumi-state", state, "--exit-code", "999"}, "--exit-code must be between"},
		{[]string{"cost", "actual", "--pulumi-state", state, "--group-by", "bogus"}, "invalid --group-by"},
		{recs("--filter", "bogus"), "invalid recommendation filter"},
		{[]string{"plugin", "list", "extra"}, `unknown command "extra" for "finfocus plugin list"`},
		{
			[]string{"setup", "extra", "--skip-analyzer", "--skip-plugins"},
			`unknown command "extra" for "finfocus setup"`,
		},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			res := axtest.Run(t.Context(), t, NewRootCmd("test"), tt.args)
			require.Equal(t, ax.ExitValidation, res.ExitCode, "stderr: %s", res.Stderr)
			code, msg := errorEnvelope(t, res.Stderr)
			assert.Equal(t, "validation_error", code)
			assert.Contains(t, msg, tt.errContains)
		})
	}
}

// A failed live export has no user-supplied file to correct.
//
//nolint:paralleltest // The fake Pulumi project changes the working directory and runner.
func TestOverviewLiveExportFailure(t *testing.T) {
	isolateClusterTestConfig(t)
	runner := newGatedPulumi(nil, nil)
	runner.exportFails = true
	setupParallelOverviewProject(t, runner)

	res := axtest.Run(t.Context(), t, NewRootCmd("test"), []string{"overview", "--plain", "--yes", "--state-only"})
	require.Equal(t, ax.ExitInternal, res.ExitCode, "stderr: %s", res.Stderr)
	code, msg := errorEnvelope(t, res.Stderr)
	assert.Equal(t, "internal_error", code)
	assert.Contains(t, msg, "loading Pulumi state")
}
