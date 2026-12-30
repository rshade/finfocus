package integration_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/blame"
)

// TestMCPServer_CostBlameWithoutStores asks for a report on a machine that has
// one plugin and no history (spec 2763, SC-004).
func TestMCPServer_CostBlameWithoutStores(t *testing.T) {
	env := newMCPTestEnv(t)
	require.NoError(t, os.RemoveAll(filepath.Join(env.home, "plugins")))
	dir := filepath.Join(env.home, "plugins", "dailyfixture", "0.1.0")
	require.NoError(t, os.MkdirAll(dir, 0o750))
	name := "finfocus-plugin-dailyfixture"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	out, err := exec.Command("go", "build", "-o", filepath.Join(dir, name), "./testdata/dailyplugin").CombinedOutput()
	require.NoError(t, err, "build fixture plugin: %s", out)

	step := time.Now().UTC().AddDate(0, 0, -5).Format(time.DateOnly)
	t.Setenv("DAILY_STEP", step)
	state, err := filepath.Abs(writeAWSCEState(t))
	require.NoError(t, err)

	session := startMCPSession(t, env, "mcp-server")
	result := session.callTool("finfocus-cost-blame", map[string]any{
		"pulumi-state": state, "urn": awsCEResourceURN, "output": "json",
	})
	stderr := session.close()
	require.False(t, result.isError, "%s\n%s", result.text, stderr)
	var report blame.Report
	require.NoError(t, json.Unmarshal([]byte(result.text), &report), result.text)
	assert.Equal(t, blame.SourceLivePlugin, report.Availability.DailySource)
	assert.Equal(t, blame.SourceUnavailable, report.Availability.DeploymentHistory)
	require.Len(t, report.Inflections, 1, result.text)
	assert.Equal(t, step, report.Inflections[0].Date)
	assert.InDelta(t, 20, report.Inflections[0].DailyDelta, 1e-6)

	command := exec.Command(env.binary, "cost", "blame",
		"--pulumi-state", state, "--urn", awsCEResourceURN, "--output", "json")
	command.Env, command.Dir = env.environ(), env.workDir
	printed, err := command.Output()
	require.NoError(t, err)
	assert.JSONEq(t, string(printed), result.text)
}
