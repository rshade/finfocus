package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
)

// collectDays writes the daily costs of one stack of the shop project.
func collectDays(t *testing.T, dir, stack string, points []history.DailyPoint) {
	t.Helper()
	name, err := history.DailyFileNameFor("shop", stack)
	require.NoError(t, err)
	db, err := history.OpenDailyDB(filepath.Join(dir, name), "shop", stack)
	require.NoError(t, err)
	_, err = db.Replace(points)
	require.NoError(t, err)
	require.NoError(t, db.Close())
}

func blameSession(t *testing.T, dir string, params overviewParams, result OverviewPipelineResult) *webData {
	t.Helper()
	params.cfg = &config.Config{}
	data := newWebData(&cobra.Command{}, params, engine.DateRange{}, nil)
	data.eng = engine.New(nil, nil)
	data.historyDirOverride, data.forecastNow = dir, blameNow()
	require.NoError(t, data.setPipelineSource(t.Context(), result))
	return data
}

func TestWebBlameMatchesTheCommand(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	dir := t.TempDir()
	t.Setenv("FINFOCUS_HISTORY_DIR", dir)
	database, bucket := blameURN(blameDBType, "db"), blameURN(blameBucketType, "logs")
	collectDays(t, dir, "dev", append(steppedDays(database, 24, 28, 9.8, 39.1), steppedDays(bucket, 22, 28, 2, 9)...))
	export, _ := resizedDB(t)
	state := filepath.Join(t.TempDir(), "state.json")
	require.NoError(t, os.WriteFile(state, export, 0o600))

	//nolint:paralleltest // the parent sets the environment and the working directory
	for name, filter := range map[string][]string{
		"none": nil, "type": {"type=" + blameDBType}, "status": {"status=active"}, "provider": {"provider=aws"},
	} {
		t.Run(name, func(t *testing.T) {
			cmd := newCostBlameCmd(blameCommandDeps{
				pipeline: anomaliesDeps{
					openPlugins: fakeOpenPlugins, newEngine: fakeNewEngine, enrichRows: passThroughEnrichment,
				},
				now: blameNow,
			})
			var stdout, stderr strings.Builder
			cmd.SetOut(&stdout)
			cmd.SetErr(&stderr)
			args := []string{"--pulumi-state", state, "--output", "json"}
			for _, value := range filter {
				args = append(args, "--filter", value)
			}
			cmd.SetArgs(args)
			require.NoError(t, cmd.ExecuteContext(t.Context()), stderr.String())

			data := blameSession(t, dir, overviewParams{pulumiState: state},
				OverviewPipelineResult{Snapshot: snapshotOf(t, export)})
			report, err := data.costBlame(t.Context(), blameQuery(t, blame.RawQuery{Filter: filter}), nil)
			require.NoError(t, err)
			require.NotEmpty(t, report.Inflections)
			page, err := json.Marshal(report)
			require.NoError(t, err)
			assert.JSONEq(t, stdout.String(), string(page))
		})
	}
}

func TestWebBlameJoinsTheLaunchFilter(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	export := stackExportJSON(t, bucketExport())
	data := blameSession(t, t.TempDir(), overviewParams{pulumiState: "state.json", filter: []string{"provider=aws"}},
		OverviewPipelineResult{Snapshot: snapshotOf(t, export)})
	data.history = departedStore{}
	for filter, considered := range map[string]int{
		"": 2, "type=" + blameDBType: 1, "status=active": 1, "provider=gcp": 0,
	} {
		raw := blame.RawQuery{}
		if filter != "" {
			raw.Filter = []string{filter}
		}
		report, err := data.costBlame(t.Context(), blameQuery(t, raw), nil)
		require.NoError(t, err)
		assert.Equal(t, considered, report.Considered, filter)
	}
}

func TestWebBlameReadsItsOwnStack(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	project := t.TempDir()
	require.NoError(
		t,
		os.WriteFile(filepath.Join(project, "Pulumi.yaml"), []byte("name: shop\nruntime: yaml\n"), 0o600),
	)
	t.Chdir(project)
	dir := t.TempDir()
	for stack, day := range map[string]int{"dev": 24, "test": 23} {
		urn := strings.Replace(blameURN(blameDBType, "db"), ":dev::", ":"+stack+"::", 1)
		collectDays(t, dir, stack, steppedDays(urn, day, 28, 1, 9))
		export := strings.ReplaceAll(
			string(stackExportJSON(t, dbExport("db", "db-1", nil, nil))),
			":dev::",
			":"+stack+"::",
		)
		data := blameSession(t, dir, overviewParams{stack: stack},
			OverviewPipelineResult{Snapshot: snapshotOf(t, []byte(export)), StackName: stack})
		report, err := data.costBlame(t.Context(), blameQuery(t, blame.RawQuery{}), nil)
		require.NoError(t, err)
		assert.Equal(t, stack, report.Stack)
		require.Len(t, report.Inflections, 1)
		assert.Equal(t, december(day).Format("2006-01-02"), report.Inflections[0].Date)
	}
}

func TestWebBlameWithoutAPulumiStack(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	resources := []engine.ResourceDescriptor{
		{ID: "kept", Type: "aws_db_instance", Provider: "aws", Operation: engine.DiffOperationSame},
		{ID: "new", Type: "aws_db_instance", Provider: "aws", Operation: engine.DiffOperationCreate},
	}
	for name, result := range map[string]OverviewPipelineResult{
		"terraform": {TerraformResources: resources},
		"parser":    {ParsedResources: resources},
	} {
		data := blameSession(t, t.TempDir(), overviewParams{}, result)
		report, err := data.costBlame(t.Context(), blameQuery(t, blame.RawQuery{}), nil)
		require.NoError(t, err, name)
		assert.Equal(t, 1, report.Considered, "%s: a planned resource has no bill", name)
		assert.False(t, report.Availability.DependencyGraph, name)
		assert.Equal(t, blame.SourceUnavailable, report.Availability.DeploymentHistory, name)
		assert.NotEmpty(t, report.Availability.Notes, name)
	}
}

func TestWebBlameUsesTheProjectSetting(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	data := blameSession(t, t.TempDir(), overviewParams{pulumiState: "state.json"},
		OverviewPipelineResult{Snapshot: snapshotOf(t, stackExportJSON(t, bucketExport()))})
	merged := &config.Config{}
	merged.Cost.History.PulumiCloud.Enabled = config.Required
	data.mergedCfg = merged
	_, err := data.costBlame(t.Context(), blameQuery(t, blame.RawQuery{}), nil)
	require.Error(t, err, "Pulumi Cloud is required and there is no stack to read")
}
