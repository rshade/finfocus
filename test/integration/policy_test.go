package integration_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rshade/ax-go/axtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/cli"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/test/integration/helpers"
)

func TestPolicyCheck(t *testing.T) {
	t.Setenv("FINFOCUS_CACHE_ENABLED", "false")
	if testing.Short() {
		t.Skip("builds a policy plugin")
	}
	name := "finfocus-plugin-policysource"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binary := filepath.Join(t.TempDir(), name)
	output, err := exec.Command("go", "build", "-o", binary, "./testdata/policysource").CombinedOutput()
	require.NoError(t, err, string(output))
	home := isolatedClusterHome(t)
	args := []string{
		"policy",
		"check",
		"--pulumi-json",
		"../../examples/plans/aws-simple-plan.json",
		"--output",
		"json",
	}
	run := func(args ...string) int {
		result := axtest.Run(context.Background(), t, cli.NewRootCmd("test"), args)
		return result.ExitCode
	}
	missing := axtest.Run(t.Context(), t, cli.NewRootCmd("test"), args)
	assert.Equal(t, 2, missing.ExitCode)
	assert.Contains(t, string(missing.Stderr), "no policy source installed")
	assert.Contains(t, string(missing.Stderr), "finfocus plugin install")
	broken := filepath.Join(home, "plugins", "broken", "0.1.0")
	require.NoError(t, os.MkdirAll(broken, 0o750))
	brokenName := strings.Replace(name, "policysource", "broken", 1)
	require.NoError(t, os.WriteFile(filepath.Join(broken, brokenName), []byte("not a program"), 0o750))
	unavailable := axtest.Run(t.Context(), t, cli.NewRootCmd("test"), args)
	assert.Equal(t, 2, unavailable.ExitCode)
	assert.Contains(t, string(unavailable.Stderr), "finfocus plugin install")
	assert.Contains(t, string(unavailable.Stderr), "failed to start: broken")
	dir := filepath.Join(home, "plugins", "policysource", "0.1.0")
	require.NoError(t, os.MkdirAll(dir, 0o750))
	require.NoError(t, os.Rename(binary, filepath.Join(dir, name)))
	helper := helpers.NewCLIHelper(t)
	stdout, err := helper.Execute(append(args, "--exit-code", "7")...)
	require.ErrorContains(t, err, "mandatory policy failed")
	var report engine.PolicyReport
	require.NoError(t, json.Unmarshal([]byte(stdout), &report))
	assert.Equal(t, []engine.PolicyError{{Source: "broken", Error: "plugin failed to start"}}, report.Errors)
	require.Len(t, report.Rules, 1)
	rule := report.Rules[0]
	assert.Positive(t, rule.Fail)
	assert.InDelta(t, float64(rule.Fail)*10, rule.FailingMonthly, 0.001)
	require.NotNil(t, rule.FailingPercent)
	assert.InDelta(t, 100, *rule.FailingPercent, 0.001)
	assert.Equal(t, 7, run(append(args, "--exit-code", "7")...))
	assert.Equal(t, 1, run(args...))
	checkIncompletePolicy(t, args, "pass", "broken", "plugin failed to start")
	require.NoError(t, os.Remove(filepath.Join(broken, brokenName)))
	for _, tc := range []struct{ mode, detail string }{
		{"error", "3 unknown"}, {"unset", "3 unknown"}, {"partial", "1 unknown"},
	} {
		checkIncompletePolicy(t, args, tc.mode, "policysource", tc.detail)
	}
	for _, mode := range []string{"pass", "empty"} {
		t.Setenv("FINFOCUS_FIXTURE_POLICY", mode)
		assert.Zero(t, run(args...))
	}
	t.Setenv("FINFOCUS_FIXTURE_POLICY", "mixed")
	for _, extra := range [][]string{nil, {"--allow-unknown"}} {
		result := axtest.Run(t.Context(), t, cli.NewRootCmd("test"), append(args, extra...))
		assert.Equal(t, 1, result.ExitCode)
		assert.Contains(t, string(result.Stderr), "policy_failed")
	}
	assert.Zero(t, run(append(args, "--exit-code", "0")...))
	t.Setenv("FINFOCUS_FIXTURE_POLICY", "")
	checkAdvisoryInputs(t, helper)
}

func checkAdvisoryInputs(t *testing.T, helper *helpers.CLIHelper) {
	t.Helper()
	t.Setenv("FINFOCUS_FIXTURE_ADVISORY", "1")
	for _, tc := range []struct {
		args  []string
		count int
	}{
		{[]string{"--pulumi-json", "../../testdata/overview/plan-no-changes.json", "--pulumi-state", "../../testdata/overview/state-no-changes.json"}, 11},
		{[]string{"--terraform-state", "../../examples/plans/terraform-simple-state.json"}, 2},
	} {
		args := append([]string{"policy", "check", "--output", "ndjson"}, tc.args...)
		var report engine.PolicyReport
		helper.ExecuteJSONOrFail(&report, args...)
		require.Len(t, report.Rules, 1)
		assert.Equal(t, tc.count, report.Rules[0].Fail)
		assert.False(t, report.MandatoryFailure)
	}
}

func checkIncompletePolicy(t *testing.T, args []string, mode, source, detail string) {
	t.Helper()
	t.Setenv("FINFOCUS_FIXTURE_POLICY", mode)
	var baseline engine.PolicyReport
	for _, tc := range []struct {
		flags []string
		code  int
	}{
		{nil, 1}, {[]string{"--exit-code", "7"}, 7}, {[]string{"--allow-unknown"}, 0}, {[]string{"--exit-code", "0"}, 0},
	} {
		result := axtest.Run(t.Context(), t, cli.NewRootCmd("test"), append(args, tc.flags...))
		assert.Equal(t, tc.code, result.ExitCode, "%s %v: %s", mode, tc.flags, result.Stderr)
		var report engine.PolicyReport
		require.NoError(t, json.Unmarshal(result.Stdout, &report))
		if tc.flags == nil {
			baseline = report
			require.Len(t, report.Errors, 1)
			assert.Equal(t, source, report.Errors[0].Source)
		} else {
			assert.Equal(t, baseline, report)
		}
		if tc.code != 0 {
			assert.Contains(t, string(result.Stderr), "policy_incomplete")
			assert.Contains(t, string(result.Stderr), source)
			assert.Contains(t, string(result.Stderr), detail)
		}
	}
}
