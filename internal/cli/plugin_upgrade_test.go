package cli_test

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/rshade/ax-go/axtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"

	"github.com/rshade/finfocus/internal/cli"
)

type upgradeOutput struct {
	Plan struct {
		Current    string `json:"current"`
		Target     string `json:"target"`
		UpToDate   bool   `json:"up_to_date"`
		RequiredGo string `json:"required_go"`
		Hops       []struct {
			To       string `json:"to"`
			Summary  string `json:"summary"`
			Guide    string `json:"guide"`
			GuideURL string `json:"guide_url"`
		} `json:"hops"`
	} `json:"plan"`
	DryRun    bool     `json:"dry_run"`
	Changed   []string `json:"changed_files"`
	NextSteps []string `json:"next_steps"`
	Skill     *struct {
		Installed bool     `json:"installed"`
		Command   string   `json:"command"`
		Paths     []string `json:"paths"`
		Warning   string   `json:"warning"`
	} `json:"skill"`
}

// copyUpgradeFixture copies a pluginupgrade fixture into a temporary directory.
func copyUpgradeFixture(t *testing.T, name string) string {
	t.Helper()
	src := filepath.Join("..", "pluginupgrade", "testdata", name)
	dst := t.TempDir()
	require.NoError(t, filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(src, path)
		if relErr != nil {
			return relErr
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o750)
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o600)
	}))
	return dst
}

func runUpgrade(t *testing.T, args ...string) axtest.Result {
	t.Helper()
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	root := cli.NewRootCmd("test")
	return axtest.Run(context.Background(), t, root, append([]string{"plugin", "upgrade"}, args...))
}

//nolint:paralleltest // Builds a root command and sets FINFOCUS_HOME.
func TestPluginUpgradeDryRunJSON(t *testing.T) {
	dir := copyUpgradeFixture(t, "finfocus-v0.5.3")
	before, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	require.NoError(t, err)

	result := runUpgrade(t, "--dir", dir, "--dry-run", "--output", "json")
	require.Zero(t, result.ExitCode, string(result.Stderr))

	var out upgradeOutput
	require.NoError(t, json.Unmarshal(result.Stdout, &out), string(result.Stdout))
	assert.True(t, out.DryRun)
	assert.Equal(t, "v0.5.3", out.Plan.Current)
	assert.Equal(t, pluginsdk.SpecVersion, out.Plan.Target)
	assert.Equal(t, "1.27.1", out.Plan.RequiredGo)
	require.NotEmpty(t, out.Plan.Hops)
	assert.Equal(t, "v0.5.7", out.Plan.Hops[0].To)
	assert.Equal(t, "to-v0.5.7.md", out.Plan.Hops[0].Guide)
	assert.Contains(t, out.Plan.Hops[0].GuideURL, "agent-skills/finfocus-plugin-upgrade/references/to-v0.5.7.md")
	summaries := make(map[string]string, len(out.Plan.Hops))
	for _, hop := range out.Plan.Hops {
		summaries[hop.To] = hop.Summary
	}
	assert.Equal(t, "Batch fallback passes the resource descriptor to GetActualCost", summaries["v0.8.6"])
	assert.Equal(t, "Standalone Go conformance runners and a TypeScript servePlugin helper", summaries["v0.8.7"])
	assert.Equal(t, "Additive release; ownership, scoped cost, unit metric, and SKU price sources", summaries["v0.8.8"])
	assert.Equal(t, "Additive release; actual costs can declare which billed days they cover", summaries["v0.8.9"])
	assert.Empty(t, out.Changed)

	after, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	require.NoError(t, err)
	assert.Equal(t, string(before), string(after), "a dry run writes nothing")
}

//nolint:paralleltest // Builds a root command and sets FINFOCUS_HOME.
func TestPluginUpgradeDryRunTable(t *testing.T) {
	dir := copyUpgradeFixture(t, "finfocus-v0.5.3")

	result := runUpgrade(t, "--dir", dir, "--dry-run", "--to", "v0.6.0")
	require.Zero(t, result.ExitCode, string(result.Stderr))

	out := string(result.Stdout)
	assert.Contains(t, out, "github.com/rshade/finfocus-spec v0.5.3 (go 1.25.5)")
	assert.Contains(t, out, "Target:  v0.6.0")
	assert.Contains(t, out, "Go:      raise the go directive to 1.25.7")
	assert.Contains(t, out, "v0.5.7  DryRun handlers take a context")
	assert.Contains(t, out, "v0.6.0  Batch validation returns a result type")
	assert.NotContains(t, out, "v0.6.1")
	assert.Contains(t, out, "! internal/plugin/plugin.go declares SpecVersion \"v0.5.2\"")
	assert.Contains(t, out, "Dry run: no files changed.")
}

//nolint:paralleltest // Builds a root command and sets FINFOCUS_HOME.
func TestPluginUpgradeApply(t *testing.T) {
	dir := copyUpgradeFixture(t, "finfocus-v0.6.1")

	result := runUpgrade(t, "--dir", dir, "--allow-dirty")
	require.Zero(t, result.ExitCode, string(result.Stderr))

	out := string(result.Stdout)
	assert.Contains(t, out, `! internal/pricing/calculator.go declares SpecVersion "0.6.1" without the v prefix`)
	assert.Contains(t, out, "Changed files:\n  go.mod\n  internal/pricing/calculator.go\n")
	assert.Contains(t, out, "go mod tidy")

	gomod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	require.NoError(t, err)
	assert.Contains(t, string(gomod), "github.com/rshade/finfocus-spec "+pluginsdk.SpecVersion)
}

//nolint:paralleltest // Builds a root command and sets FINFOCUS_HOME.
func TestPluginUpgradeUpToDate(t *testing.T) {
	dir := t.TempDir()
	gomod := "module example.com/current\n\ngo 1.27.1\n\nrequire github.com/rshade/finfocus-spec " +
		pluginsdk.SpecVersion + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0o600))

	result := runUpgrade(t, "--dir", dir)
	require.Zero(t, result.ExitCode, string(result.Stderr))
	assert.Contains(t, string(result.Stdout), "Plugin is up to date (finfocus-spec "+pluginsdk.SpecVersion+").")
	assert.NotContains(t, string(result.Stdout), "go mod tidy")
}

//nolint:paralleltest // Builds a root command and sets FINFOCUS_HOME.
func TestPluginUpgradeErrors(t *testing.T) {
	tests := []struct {
		name    string
		args    func(t *testing.T) []string
		wantErr string
	}{
		{
			name:    "invalid output is rejected before reading the project",
			args:    func(t *testing.T) []string { return []string{"--dir", t.TempDir(), "--output", "yaml"} },
			wantErr: "unsupported output format: yaml",
		},
		{
			name: "not a plugin",
			args: func(t *testing.T) []string {
				return []string{"--dir", copyUpgradeFixture(t, "no-spec"), "--dry-run"}
			},
			wantErr: "not a FinFocus plugin",
		},
		{
			name: "target above core",
			args: func(t *testing.T) []string {
				return []string{"--dir", copyUpgradeFixture(t, "finfocus-v0.5.3"), "--dry-run", "--to", "v99.0.0"}
			},
			wantErr: "invalid target version",
		},
		{
			name: "apply refuses a directory outside git",
			args: func(t *testing.T) []string {
				return []string{"--dir", copyUpgradeFixture(t, "finfocus-v0.5.3")}
			},
			wantErr: "not a git repository",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := runUpgrade(t, tc.args(t)...)
			assert.NotZero(t, result.ExitCode)
			assert.Contains(t, string(result.Stderr), tc.wantErr)
		})
	}
}

//nolint:paralleltest // Builds a root command and sets FINFOCUS_HOME.
func TestPluginUpgradeDryRunShowsSkillCommand(t *testing.T) {
	dir := copyUpgradeFixture(t, "finfocus-v0.5.3")

	result := runUpgrade(t, "--dir", dir, "--dry-run", "--output", "json")
	require.Zero(t, result.ExitCode, string(result.Stderr))
	var out upgradeOutput
	require.NoError(t, json.Unmarshal(result.Stdout, &out), string(result.Stdout))
	require.NotNil(t, out.Skill)
	assert.False(t, out.Skill.Installed)
	assert.Equal(t, "skill install skipped (dry run)", out.Skill.Warning)
	assert.Contains(t, out.Skill.Command, " add https://github.com/rshade/finfocus/tree/")
	assert.False(t, skillInstalledIn(t, dir))

	table := runUpgrade(t, "--dir", dir, "--dry-run")
	require.Zero(t, table.ExitCode, string(table.Stderr))
	assert.Contains(t, string(table.Stdout), "Would reinstall the FinFocus agent skills with:\n  npx -y skills@")

	noSkill := runUpgrade(t, "--dir", dir, "--dry-run", "--no-skill")
	require.Zero(t, noSkill.ExitCode, string(noSkill.Stderr))
	assert.NotContains(t, string(noSkill.Stdout), "Would reinstall")
}

//nolint:paralleltest // Builds a root command and sets FINFOCUS_HOME.
func TestPluginUpgradeApplyInstallsSkill(t *testing.T) {
	dir := copyUpgradeFixture(t, "finfocus-v0.6.1")

	result := runUpgrade(t, "--dir", dir, "--allow-dirty", "--output", "json")
	require.Zero(t, result.ExitCode, string(result.Stderr))

	var out upgradeOutput
	require.NoError(t, json.Unmarshal(result.Stdout, &out), string(result.Stdout))
	require.NotNil(t, out.Skill)
	assert.True(t, out.Skill.Installed)
	assert.True(t, skillInstalledIn(t, dir))
	assert.Equal(t, []string{
		"go.mod", "internal/pricing/calculator.go",
		".agents/skills/finfocus-plugin-dev", "skills-lock.json",
	}, out.Changed)
}

//nolint:paralleltest // Builds a root command and sets FINFOCUS_HOME.
func TestPluginUpgradeUpToDateInstallsSkill(t *testing.T) {
	dir := t.TempDir()
	gomod := "module example.com/current\n\ngo 1.27.1\n\nrequire github.com/rshade/finfocus-spec " +
		pluginsdk.SpecVersion + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0o600))

	result := runUpgrade(t, "--dir", dir)
	require.Zero(t, result.ExitCode, string(result.Stderr))
	assert.Contains(
		t,
		string(result.Stdout),
		"Installed FinFocus agent skills:\n  .agents/skills/finfocus-plugin-dev\n",
	)
	assert.True(t, skillInstalledIn(t, dir))
}

//nolint:paralleltest // Builds a root command and sets FINFOCUS_HOME.
func TestPluginUpgradeNoSkill(t *testing.T) {
	dir := copyUpgradeFixture(t, "finfocus-v0.6.1")

	result := runUpgrade(t, "--dir", dir, "--allow-dirty", "--no-skill")
	require.Zero(t, result.ExitCode, string(result.Stderr))

	out := string(result.Stdout)
	assert.Contains(t, out, "skill install skipped (--no-skill)")
	assert.Contains(t, out, "To add the agent skills later, run in the plugin directory:\n  npx -y skills@")
	assert.Contains(t, out, "Changed files:\n  go.mod\n  internal/pricing/calculator.go\n\nNext steps:")
	assert.False(t, skillInstalledIn(t, dir))
}
