package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rshade/ax-go"
	"github.com/rshade/ax-go/axtest"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/cloudhistory"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/pulumicloud"
	"github.com/rshade/finfocus/internal/stackload"
)

const blameBucketType = "aws:s3/bucket:Bucket"

func usePlugins(eng *engine.Engine) pluginUse {
	return func(_ context.Context, use func(*engine.Engine, []*pluginhost.Client) error) error {
		return use(eng, nil)
	}
}

// steppedDays costs before a day from December 13 until day, and after from then on.
func steppedDays(urn string, day, to int, before, after float64) []history.DailyPoint {
	var points []history.DailyPoint
	for number := 13; number <= to; number++ {
		amount := before
		if number >= day {
			amount = after
		}
		points = append(points, history.DailyPoint{
			ResourceID: urn, CloudIdentity: urn, Day: december(number), Currency: "USD",
			Amount: amount, WrittenAt: blameNow(), Provenance: history.DailyProvenanceBilled,
		})
	}
	return points
}

func bucketExport() exportResource {
	return exportResource{
		"urn": blameURN(blameBucketType, "logs"), "type": blameBucketType, "id": "logs", "custom": true,
	}
}

func snapshotOf(t *testing.T, export []byte) *stackload.Snapshot {
	t.Helper()
	snapshot, err := stackload.LoadState(t.Context(), stackload.Source{StateData: export})
	require.NoError(t, err)
	return snapshot
}

// resizedDB is a stack whose database grew on December 24 (update 6).
func resizedDB(t *testing.T) ([]byte, blameHistoryDeps) {
	t.Helper()
	small := stackExportJSON(t, bucketExport(), dbExport("db", "db-1",
		map[string]any{"instanceClass": "db.t4g.large"}, nil))
	large := stackExportJSON(t, bucketExport(), dbExport("db", "db-1",
		map[string]any{"instanceClass": "db.r6g.2xlarge"}, nil))
	client := &exportsClient{exports: map[int][]byte{5: small, 6: large}}
	return large, blameHistoryDeps{
		stack: devStack(),
		cloud: cloudListing(client, cloudUpdate(6, "update", "succeeded", december(24).Add(time.Hour))),
	}
}

type blameRun struct {
	stdout, stderr string
	err            error
}

// runBlame runs the command over a state file, with every source replaced.
func runBlame(t *testing.T, export []byte, replace func(*costBlameDeps), args ...string) blameRun {
	t.Helper()
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	state := filepath.Join(t.TempDir(), "state.json")
	require.NoError(t, os.WriteFile(state, export, 0o600))
	cmd := newCostBlameCmd(blameCommandDeps{
		pipeline: anomaliesDeps{
			openPlugins: fakeOpenPlugins, newEngine: fakeNewEngine, enrichRows: passThroughEnrichment,
		},
		now:     blameNow,
		readers: replace,
	})
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs(append([]string{"--pulumi-state", state}, args...))
	err := cmd.ExecuteContext(t.Context())
	return blameRun{stdout: stdout.String(), stderr: stderr.String(), err: err}
}

func resizedReaders(past blameHistoryDeps) func(*costBlameDeps) {
	return func(deps *costBlameDeps) {
		deps.history = past
		daily := &fakeDaily{stored: append(
			steppedDays(blameURN(blameDBType, "db"), 24, 28, 9.8, 39.1),
			steppedDays(blameURN(blameBucketType, "logs"), 24, 28, 2, 2)...)}
		deps.daily = daily.deps()
	}
}

func (r blameRun) report(t *testing.T) blame.Report {
	t.Helper()
	require.NoError(t, r.err)
	var report blame.Report
	require.NoError(t, json.Unmarshal([]byte(r.stdout), &report))
	return report
}

//nolint:paralleltest // runBlame sets the environment and the working directory
func TestCostBlameFormats(t *testing.T) {
	export, past := resizedDB(t)
	table := runBlame(t, export, resizedReaders(past))
	require.NoError(t, table.err)
	assert.Contains(t, table.stdout, "+$29.30/day (+$891.21/mo) inflection on 2026-12-24")
	assert.Contains(t, table.stdout, "Direct (100.0%): Pulumi Update #6")
	assert.Contains(t, table.stdout, "db.t4g.large → db.r6g.2xlarge")

	report := runBlame(t, export, resizedReaders(past), "--output", "json").report(t)
	assert.Equal(t, 2, report.Considered)
	assert.Equal(t, "dev", report.Stack)
	assert.Equal(t, blame.SourceStored, report.Availability.DailySource)
	assert.Equal(t, blame.SourcePulumiCloud, report.Availability.DeploymentHistory)
	assert.Empty(t, report.Availability.Notes)
	require.Len(t, report.Inflections, 1)
	require.Len(t, report.Inflections[0].Causes, 1)
	cause := report.Inflections[0].Causes[0]
	assert.Equal(t, blame.Direct, cause.Classification)
	assert.Equal(t, "+$29.30/day", cause.Display.DailyDelta)

	lines := runBlame(t, export, resizedReaders(past), "--output", "ndjson")
	require.NoError(t, lines.err)
	var inflection blame.SpendInflection
	require.Equal(t, 1, strings.Count(lines.stdout, "\n"))
	require.NoError(t, json.Unmarshal([]byte(lines.stdout), &inflection))
	assert.Equal(t, report.Inflections[0], inflection)
}

//nolint:paralleltest // runBlame sets the environment and the working directory
func TestCostBlameScope(t *testing.T) {
	export, past := resizedDB(t)
	bucket := blameURN(blameBucketType, "logs")
	for name, args := range map[string][]string{
		"urn":    {"--urn", bucket},
		"filter": {"--filter", "type=" + blameBucketType},
	} {
		t.Run(name, func(t *testing.T) {
			report := runBlame(t, export, resizedReaders(past), append(args, "--output", "json")...).report(t)
			assert.Equal(t, 1, report.Considered)
			assert.Empty(t, report.Inflections)
		})
	}
	unknown := runBlame(t, export, resizedReaders(past), "--urn", "urn:none", "--output", "json").report(t)
	assert.Zero(t, unknown.Considered)
	assert.Contains(t, strings.Join(unknown.Availability.Notes, "\n"), "urn:none")
}

//nolint:paralleltest // runBlame sets the environment and the working directory
func TestCostBlameWithoutHistoryOrInflections(t *testing.T) {
	export, _ := resizedDB(t)
	flat := func(deps *costBlameDeps) {
		deps.history = blameHistoryDeps{stack: devStack()}
		deps.daily = (&fakeDaily{stored: steppedDays(blameURN(blameDBType, "db"), 24, 28, 5, 5)}).deps()
	}
	run := runBlame(t, export, flat, "--output", "ndjson")
	require.NoError(t, run.err)
	assert.Empty(t, run.stdout)
	assert.Contains(t, run.stderr, "Note: No deployment history is available.")

	table := runBlame(t, export, flat)
	require.NoError(t, table.err)
	assert.Contains(t, table.stdout, "No spend inflections detected")
}

//nolint:paralleltest // runBlame sets the environment and the working directory
func TestCostBlameSaysWhatTheMinimumHid(t *testing.T) {
	const note = "1 shift below the minimum daily change is not listed. " +
		"To list every shift, run finfocus cost blame with --min-delta 0."
	export, past := resizedDB(t)
	small := func(deps *costBlameDeps) {
		deps.history = past
		deps.daily = (&fakeDaily{stored: steppedDays(blameURN(blameDBType, "db"), 24, 28, 2, 2.5)}).deps()
	}
	table := runBlame(t, export, small)
	require.NoError(t, table.err)
	assert.Contains(t, table.stdout, "No spend inflections detected")
	assert.Equal(t, 1, strings.Count(table.stdout, "Note: "+note))

	report := runBlame(t, export, small, "--output", "json").report(t)
	assert.Empty(t, report.Inflections)
	assert.Contains(t, report.Availability.Notes, note)

	lines := runBlame(t, export, small, "--output", "ndjson")
	require.NoError(t, lines.err)
	assert.Empty(t, lines.stdout)
	assert.Equal(t, 1, strings.Count(lines.stderr, "Note: "+note))

	all := runBlame(t, export, small, "--min-delta", "0", "--output", "json").report(t)
	assert.Len(t, all.Inflections, 1)
	assert.Empty(t, all.Availability.Notes)
}

//nolint:paralleltest // runBlame sets the environment and the working directory
func TestCostBlameNamesTheSettingThatVerifies(t *testing.T) {
	export, _ := resizedDB(t)
	page, _ := pages(historyEntry(6, "update", "succeeded", december(24).Add(time.Hour)))
	report := runBlame(t, export, resizedReaders(blameHistoryDeps{stack: devStack(), page: page}),
		"--output", "json").report(t)
	assert.Contains(t, strings.Join(report.Availability.Notes, "\n"), "cost.history.pulumi_cloud.enabled to auto")
	cause := report.Inflections[0].Causes[0]
	assert.Equal(t, blame.Unattributed, cause.Classification)
	assert.Equal(t, blame.ReasonUnverifiedUpdate, cause.UnattributedReason)
}

//nolint:paralleltest // runBlame sets the environment and the working directory
func TestCostBlameFailures(t *testing.T) {
	export, past := resizedDB(t)
	failed := &fakeDaily{priced: &engine.CostResultWithErrors{
		Errors: []engine.ErrorDetail{lookupError("db"), lookupError("logs")},
	}}
	run := runBlame(t, export, func(deps *costBlameDeps) { deps.history, deps.daily = past, failed.deps() })
	require.ErrorIs(t, run.err, errAllCostLookupsFailed)
	assert.NotEqual(t, ax.ExitValidation, exitCode(run.err))

	for _, validation := range []bool{true, false} {
		refused := func(context.Context) (cloudhistory.UpdateListing, cloudhistory.Request, error) {
			return cloudhistory.UpdateListing{}, cloudhistory.Request{}, &cloudhistory.RequiredError{
				Validation: validation,
			}
		}
		run = runBlame(t, export, resizedReaders(blameHistoryDeps{stack: devStack(), cloud: refused, required: true}))
		require.Error(t, run.err)
		assert.Equal(t, validation, exitCode(run.err) == ax.ExitValidation)
	}
}

func exitCode(err error) int {
	var coded interface{ ExitCode() int }
	if errors.As(err, &coded) {
		return coded.ExitCode()
	}
	return ax.ExitInternal
}

func TestCostBlameRejectsBadInputBeforeAnyWork(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	//nolint:paralleltest // building a command reads process-wide state
	for name, args := range map[string][]string{
		"from":          {"--from", "yesterday-ish"},
		"to":            {"--to", "2026-13-01"},
		"to before":     {"--from", "2026-12-20", "--to", "2026-12-10"},
		"direction":     {"--direction", "sideways"},
		"output":        {"--output", "xml"},
		"zero window":   {"--correlation-window", "0s"},
		"long window":   {"--correlation-window", "721h"},
		"negative":      {"--min-delta", "-1"},
		"not a number":  {"--min-delta", "NaN"},
		"infinite":      {"--min-delta", "+Inf"},
		"urn":           {"--urn", strings.Repeat("u", 1025)},
		"filter":        {"--filter", "nonsense"},
		"filter key":    {"--filter", "color=red"},
		"extra operand": {"operand"},
	} {
		t.Run(name, func(t *testing.T) {
			unused := func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
				assert.Fail(t, "plugins were opened")
				return nil, func() {}, nil
			}
			cmd := newCostBlameCmd(blameCommandDeps{pipeline: anomaliesDeps{
				openPlugins: unused,
				loader: func(context.Context, *OverviewPipeline) (*OverviewPipelineData, error) {
					assert.Fail(t, "state was loaded")
					return nil, errors.New("unexpected")
				},
			}})
			root := &cobra.Command{Use: "finfocus", SilenceErrors: true, SilenceUsage: true}
			root.AddCommand(cmd)
			root.SetArgs(append([]string{"blame"}, args...))
			root.SetOut(&bytes.Buffer{})
			root.SetErr(&bytes.Buffer{})
			err := root.ExecuteContext(t.Context())
			require.Error(t, err)
			if name != "extra operand" {
				assert.Equal(t, ax.ExitValidation, exitCode(err), "%v", err)
			}
		})
	}
}

func TestCostBlameFormatJSONThroughRoot(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	require.NoError(t, os.WriteFile("state.json", stackExportJSON(t, bucketExport()), 0o600))
	result := axtest.Run(t.Context(), t, NewRootCmd("test-version"),
		[]string{"cost", "blame", "--pulumi-state", "state.json", "--format", "json"})
	require.Equal(t, ax.ExitSuccess, result.ExitCode, string(result.Stderr))
	var report blame.Report
	require.NoError(t, json.Unmarshal(result.Stdout, &report))
	assert.Equal(t, 1, report.Considered)
	assert.Equal(t, blame.SourceUnavailable, report.Availability.DeploymentHistory)
}

func TestExecuteCostBlameTerraform(t *testing.T) {
	t.Parallel()
	resource := engine.ResourceDescriptor{ID: "aws_db_instance.db", Type: "aws_db_instance", Provider: "aws"}
	report, err := executeCostBlame(t.Context(), blameQuery(t, blame.RawQuery{}), costBlameDeps{
		input: []engine.ResourceDescriptor{resource}, now: blameNow(),
		daily: (&fakeDaily{stored: steppedDays(resource.ID, 24, 28, 1, 9)}).deps(),
	})
	require.NoError(t, err)
	assert.False(t, report.Availability.DependencyGraph)
	assert.Equal(t, blame.SourceUnavailable, report.Availability.DeploymentHistory)
	require.Len(t, report.Availability.Notes, 1)
	require.Len(t, report.Inflections, 1)
	assert.Equal(t, blame.ReasonHistoryUnavailable, report.Inflections[0].Causes[0].UnattributedReason)
}

func TestExecuteCostBlameStopsWhenCanceled(t *testing.T) {
	t.Parallel()
	export, past := resizedDB(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	deps := costBlameDeps{snapshot: snapshotOf(t, export), now: blameNow()}
	resizedReaders(past)(&deps)
	_, err := executeCostBlame(ctx, blameQuery(t, blame.RawQuery{}), deps)
	require.ErrorIs(t, err, context.Canceled)
}

// cancelingClient ends the caller's context while an export downloads.
type cancelingClient struct {
	*exportsClient

	cancel context.CancelFunc
}

func (c cancelingClient) ExportVersion(ctx context.Context, _ pulumicloud.StackRef, _ int) ([]byte, error) {
	c.cancel()
	return nil, ctx.Err()
}

func TestExecuteCostBlameStopsDuringAComparison(t *testing.T) {
	t.Parallel()
	export, past := resizedDB(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	past.cloud = cloudListing(cancelingClient{cancel: cancel},
		cloudUpdate(6, "update", "succeeded", december(24).Add(time.Hour)))
	deps := costBlameDeps{snapshot: snapshotOf(t, export), now: blameNow(), plugins: usePlugins(engine.New(nil, nil))}
	resizedReaders(past)(&deps)
	_, err := executeCostBlame(ctx, blameQuery(t, blame.RawQuery{}), deps)
	require.ErrorIs(t, err, context.Canceled)
}

func TestExecuteCostBlameRejectsAnUnparsedFilter(t *testing.T) {
	t.Parallel()
	query := blameQuery(t, blame.RawQuery{})
	query.Filter = []string{"nonsense"}
	_, err := executeCostBlame(t.Context(), query, costBlameDeps{now: blameNow()})
	require.Error(t, err)
}

// departedStore knows one database that is no longer in the state.
type departedStore struct{ history.Store }

func (departedStore) IsEnabled() bool { return true }

func (departedStore) GetAllForStack(string, int64, int64) ([]history.ResourceHistoryEntry, error) {
	return nil, nil
}

func (departedStore) GetDeletedResources(
	string, map[string]bool, int64, int64,
) ([]history.ResourceHistoryEntry, error) {
	return []history.ResourceHistoryEntry{{
		URN: blameURN(blameDBType, "db"), Type: blameDBType, Provider: "aws", CloudID: "db-1",
		FirstSeen: december(1).Unix(), LastSeen: december(24).Unix(),
	}}, nil
}

func TestExecuteCostBlameDeletedResource(t *testing.T) {
	t.Parallel()
	before := stackExportJSON(t, bucketExport(), dbExport("db", "db-1", nil, nil))
	after := stackExportJSON(t, bucketExport())
	client := &exportsClient{exports: map[int][]byte{5: before, 6: after}}
	deps := costBlameDeps{
		snapshot: snapshotOf(t, after), store: departedStore{}, now: blameNow(),
		daily: (&fakeDaily{stored: steppedDays(blameURN(blameDBType, "db"), 25, 23, 10, 10)}).deps(),
		history: blameHistoryDeps{
			stack: devStack(),
			cloud: cloudListing(client, cloudUpdate(6, "update", "succeeded", december(23).Add(23*time.Hour))),
		},
	}
	report, err := executeCostBlame(t.Context(), blameQuery(t, blame.RawQuery{Direction: "decrease"}), deps)
	require.NoError(t, err)
	assert.Equal(t, 2, report.Considered)
	require.Len(t, report.Inflections, 1)
	assert.Equal(t, "2026-12-24", report.Inflections[0].Date)
	cause := report.Inflections[0].Causes[0]
	assert.Equal(t, blame.OperationDelete, cause.Operation)
	assert.InDelta(t, -10, cause.DailyDelta, 1e-9)
}

func TestCostBlameSourcesReadCollectedHistory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("FINFOCUS_HOME", home)
	project := t.TempDir()
	require.NoError(
		t,
		os.WriteFile(filepath.Join(project, "Pulumi.yaml"), []byte("name: shop\nruntime: yaml\n"), 0o600),
	)
	t.Chdir(project)
	dir := t.TempDir()
	name, err := history.DailyFileNameFor("shop", "dev")
	require.NoError(t, err)
	daily, err := history.OpenDailyDB(filepath.Join(dir, name), "shop", "dev")
	require.NoError(t, err)
	urn := blameURN(blameDBType, "db")
	points := steppedDays(urn, 24, 28, 1, 9)
	_, err = daily.Replace(points)
	require.NoError(t, err)
	require.NoError(t, daily.Close())

	name, err = history.CostFileNameFor("shop", "dev")
	require.NoError(t, err)
	costs, err := history.OpenCostDBFor(filepath.Join(dir, name), "shop", "dev")
	require.NoError(t, err)
	for _, snapshot := range []history.CostSnapshot{
		checkpoint(5, december(20), pricedDB("db", "small", 30)), checkpoint(6, december(24), pricedDB("db", "big", 270)),
	} {
		require.NoError(t, costs.Put(snapshot, history.CostAnnotation{Version: snapshot.Version, Kind: "update"}))
	}
	require.NoError(t, costs.Close())

	snapshot := snapshotOf(t, stackExportJSON(t, dbExport("db", "db-1", nil, nil)))
	deps := newCostBlameDeps(t.Context(), blameSource{
		result: OverviewPipelineResult{Snapshot: snapshot, StackName: "state.json", ProjectDir: project},
		params: overviewParams{stack: "dev"}, now: blameNow(), historyDir: dir,
	})
	deps.history.page = nil
	report, err := executeCostBlame(t.Context(), blameQuery(t, blame.RawQuery{}), deps)
	require.NoError(t, err)
	assert.Equal(t, blame.SourceStored, report.Availability.DailySource)
	assert.Equal(t, blame.SourceLocal, report.Availability.DeploymentHistory)
	require.Len(t, report.Inflections, 1)
	assert.Equal(t, blame.Direct, report.Inflections[0].Causes[0].Classification)

	deps = newCostBlameDeps(t.Context(), blameSource{
		result: OverviewPipelineResult{Snapshot: snapshot, StackName: "state.json", ProjectDir: t.TempDir()},
		params: overviewParams{pulumiState: "state.json"}, now: blameNow(), historyDir: dir,
	})
	assert.Equal(t, "dev", deps.stack, "a state file's name is not its stack")
	assert.Equal(t, devStack(), deps.history.stack)
	assert.Nil(t, deps.history.page, "there is no project to ask")
}

func TestStackHistoryPages(t *testing.T) {
	t.Parallel()
	found := func() (string, error) { return "pulumi", nil }
	calls := 0
	unpaged := stackHistoryPages("dev", found, func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls++
		if len(args) > 5 {
			return nil, errors.New("unknown flag: --page-size")
		}
		return []byte("[" + historyEntry(2, "update", "succeeded", december(27)) + "]"), nil
	})
	loaded := loadHistory(t, blameHistoryDeps{page: unpaged})
	assert.Equal(t, []int{2}, versions(loaded))
	assert.Equal(t, 2, calls, "a Pulumi without paging is not asked for a second page")

	missing := stackHistoryPages("dev", func() (string, error) { return "", errors.New("no pulumi") }, nil)
	assert.Equal(t, blame.SourceUnavailable, loadHistory(t, blameHistoryDeps{page: missing}).source)
}
