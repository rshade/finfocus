package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/pulumi"
)

const terraformDB = "aws_db_instance.db"

func planChange(address, action string, before, after map[string]any) map[string]any {
	resourceType, _, _ := strings.Cut(address, ".")
	return map[string]any{
		"address": address, "mode": "managed", "type": resourceType,
		"provider_name": "registry.opentofu.org/hashicorp/aws",
		"change":        map[string]any{"actions": []string{action}, "before": before, "after": after},
	}
}

// inTerraformProject makes the working directory a Terraform root whose plan
// holds changes, and returns the empty cost history directory.
func inTerraformProject(t *testing.T, changes ...map[string]any) string {
	t.Helper()
	requirePOSIXShell(t)
	bin, project, dir := t.TempDir(), t.TempDir(), t.TempDir()
	plan, err := json.Marshal(map[string]any{"format_version": "1.2", "resource_changes": changes})
	require.NoError(t, err)
	planFile := filepath.Join(bin, "plan.json")
	require.NoError(t, os.WriteFile(planFile, plan, 0o600))
	script := `#!/bin/sh
case "$1" in
version) echo '{"terraform_version":"1.6.0"}';;
plan) for arg in "$@"; do case "$arg" in -out=*) : > "${arg#-out=}";; esac; done;;
show) /bin/cat "$BLAME_TF_PLAN";;
*) exit 1;;
esac
`
	require.NoError(t, os.WriteFile(filepath.Join(bin, "tofu"), []byte(script), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(project, "main.tf"), []byte("# Terraform root\n"), 0o600))
	t.Setenv("BLAME_TF_PLAN", planFile)
	t.Setenv("PATH", bin)
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvDir, dir)
	t.Chdir(project)
	return dir
}

// collectTerraformDays stores points in the file that collect-daily picks for the
// Terraform root in the working directory.
func collectTerraformDays(t *testing.T, dir string, points []history.DailyPoint) {
	t.Helper()
	target, err := resolveHistoryCommandTarget(&cobra.Command{}, dir)
	require.NoError(t, err)
	name, err := history.DailyFileNameFor(target.Project, target.Stack)
	require.NoError(t, err)
	db, err := history.OpenDailyDB(filepath.Join(dir, name), target.Project, target.Stack)
	require.NoError(t, err)
	_, err = db.Replace(points)
	require.NoError(t, err)
	require.NoError(t, db.Close())
}

//nolint:paralleltest // inTerraformProject sets the environment and the working directory
func TestCostBlameTerraformProject(t *testing.T) {
	small, large := map[string]any{"instance_class": "db.t4g.large"}, map[string]any{"instance_class": "db.r6g.large"}
	for name, changes := range map[string][]map[string]any{
		"unchanged plan": {planChange(terraformDB, "no-op", small, small)},
		"pending changes": {
			planChange(terraformDB, "update", small, large),
			planChange("aws_s3_bucket.new", "create", nil, map[string]any{"bucket": "new"}),
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := inTerraformProject(t, changes...)
			collectTerraformDays(t, dir, steppedDays(terraformDB, 24, 28, 1, 9))
			var input []engine.ResourceDescriptor
			cmd := newCostBlameCmd(blameCommandDeps{
				pipeline: anomaliesDeps{
					openPlugins: fakeOpenPlugins, newEngine: fakeNewEngine, enrichRows: passThroughEnrichment,
				},
				now:     blameNow,
				readers: func(deps *costBlameDeps) { input = deps.input },
			})
			var stdout, stderr bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetErr(&stderr)
			cmd.SetArgs([]string{"--output", "json"})
			require.NoError(t, cmd.ExecuteContext(t.Context()), stderr.String())

			var report blame.Report
			require.NoError(t, json.Unmarshal(stdout.Bytes(), &report))
			assert.Equal(t, 1, report.Considered, "a planned resource has no bill")
			assert.Equal(t, blame.SourceStored, report.Availability.DailySource)
			assert.False(t, report.Availability.DependencyGraph)
			require.Len(t, report.Availability.Notes, 1)
			assert.Contains(t, report.Availability.Notes[0], "Only a Pulumi stack has a deployment history")
			require.Len(t, report.Inflections, 1)
			assert.Equal(t, "2026-12-24", report.Inflections[0].Date)
			require.Len(t, input, 1)
			assert.Equal(t, "db.t4g.large", input[0].Properties["instanceClass"], "the plan is not applied yet")
		})
	}
}

// recordedIdentities returns what the resource history in dir holds for the dev
// stack.
func recordedIdentities(t *testing.T, dir string) []history.ResourceHistoryEntry {
	t.Helper()
	store, err := history.NewBoltStore(t.Context(), dir, true, 90)
	require.NoError(t, err)
	entries, err := store.GetAllForStack(devStack().Hash(), 0, time.Now().Add(time.Hour).Unix())
	require.NoError(t, err)
	require.NoError(t, store.Close())
	return entries
}

func TestCostBlameReadsIdentitiesWithoutRecording(t *testing.T) {
	dir, project := t.TempDir(), t.TempDir()
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvEnabled, "true")
	t.Setenv(config.HistoryEnvDir, dir)
	t.Chdir(project)
	installFakePulumi(t)
	require.NoError(t, os.WriteFile("Pulumi.yaml", []byte("name: shop\nruntime: yaml\n"), 0o600))
	t.Cleanup(pulumi.SetRunnerForTest(scriptedPulumi{export: stackExportJSON(t, bucketExport())}))

	store, err := history.NewBoltStore(t.Context(), dir, true, 90)
	require.NoError(t, err)
	require.NoError(t, store.Upsert(devStack().Hash(), history.ResourceHistoryEntry{
		URN: blameURN(blameDBType, "db"), CloudID: "db-1", Type: blameDBType, Provider: "aws",
		FirstSeen: time.Now().AddDate(0, 0, -10).Unix(), LastSeen: time.Now().AddDate(0, 0, -4).Unix(),
		Source: history.SourceStateSnapshot,
	}))
	require.NoError(t, store.Close())
	before := recordedIdentities(t, dir)
	require.Len(t, before, 1)

	pipeline := anomaliesDeps{
		openPlugins: fakeOpenPlugins, newEngine: fakeNewEngine, enrichRows: passThroughEnrichment,
	}
	cmd := newCostBlameCmd(blameCommandDeps{pipeline: pipeline, readers: func(deps *costBlameDeps) {
		deps.daily, deps.history.page = (&fakeDaily{}).deps(), nil
	}})
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"--output", "json"})
	require.NoError(t, cmd.ExecuteContext(t.Context()), stderr.String())
	var report blame.Report
	require.NoError(t, json.Unmarshal(stdout.Bytes(), &report))
	assert.Equal(t, 2, report.Considered, "the deployed bucket and the database that left the stack")
	assert.Equal(t, before, recordedIdentities(t, dir))

	other := newCostAnomaliesCmd(pipeline)
	other.SetOut(&bytes.Buffer{})
	other.SetErr(&stderr)
	other.SetArgs([]string{"--output", "json"})
	require.NoError(t, other.ExecuteContext(t.Context()), stderr.String())
	assert.Len(t, recordedIdentities(t, dir), 2, "other commands still record the deployed bucket")
}
