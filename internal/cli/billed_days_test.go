package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	bolt "go.etcd.io/bbolt"
	"google.golang.org/grpc"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/internal/webui"
)

// lockedBuffer is a command's stderr that a background save can write to.
type lockedBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

func billedSaver(t *testing.T, stack string) (*billedDaySaver, *lockedBuffer) {
	t.Helper()
	stderr := &lockedBuffer{}
	cmd := &cobra.Command{Use: "test"}
	cmd.SetErr(stderr)
	saver := newBilledDaySaver(cmd, stack, "")
	saver.historyDir = t.TempDir()
	return saver, stderr
}

// setBilledDaysAgeLimit sets a user-level age limit. A root command run by an
// earlier test leaves its project directory behind, and inside a project a save
// ignores this config and reads the limit from FINFOCUS_HOME.
func setBilledDaysAgeLimit(t *testing.T, days int) {
	t.Helper()
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	previous := config.GetResolvedProjectDir()
	config.SetResolvedProjectDir("")
	t.Cleanup(func() { config.SetResolvedProjectDir(previous) })
	cfg := config.New()
	cfg.Cost.History.Retention.AutoPrune = true
	cfg.Cost.History.Retention.MaxAgeDays = days
	config.SetGlobalConfig(cfg)
	t.Cleanup(config.ResetGlobalConfigForTest)
}

func billedFetch(ids ...string) *actualFetches {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	fetch := engine.ActualCostFetch{From: from, To: from.AddDate(0, 0, 5), Cutoff: from.AddDate(0, 0, 3)}
	for _, id := range ids {
		row := engine.FetchedActualCost{
			Resource: engine.ResourceDescriptor{
				ID: id, Properties: map[string]any{engine.PropertyPulumiCloudID: "i-1"},
			},
			Result: &engine.CostResult{ResourceID: id},
		}
		for day := range 5 {
			row.Result.DailyObservations = append(row.Result.DailyObservations, engine.DailyObservation{
				Timestamp: from.AddDate(0, 0, day), Cost: 2, Currency: "USD", Billed: true,
			})
		}
		fetch.Rows = append(fetch.Rows, row)
	}
	fetches := &actualFetches{}
	fetches.RecordActualCosts(fetch)
	return fetches
}

func dailyFiles(t *testing.T, dir string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.daily.db"))
	require.NoError(t, err)
	names := make([]string, len(paths))
	for i, path := range paths {
		names[i] = filepath.Base(path)
	}
	return names
}

// Not parallel: a save reads the process-wide config and working directory.
func TestBilledDaySaver_File(t *testing.T) {
	const web = "urn:pulumi:dev::demo::aws:ec2/instance:Instance::web"
	terraformRoot := func(t *testing.T) {
		require.NoError(t, os.WriteFile("main.tf", []byte("terraform {}\n"), 0o600))
	}
	pulumiProject := func(t *testing.T) { writePulumiProject(t, ".", false) }
	tests := []struct {
		name    string
		project func(*testing.T)
		stack   string
		input   string
		ids     []string
		want    []string
	}{
		{name: "no stack given", ids: []string{web}, want: []string{"demo@dev.daily.db"}},
		{name: "the same stack", stack: "dev", ids: []string{web}, want: []string{"demo@dev.daily.db"}},
		{name: "a full stack name", stack: "org/demo/dev", ids: []string{web}, want: []string{"demo@dev.daily.db"}},
		{name: "another stack", stack: "prod", ids: []string{web}},
		{name: "another project", stack: "org/other/dev", ids: []string{web}},
		{name: "two stacks in one input", ids: []string{web, strings.Replace(web, ":dev:", ":prod:", 1)}},
		{name: "two projects in one input", ids: []string{web, strings.Replace(web, ":demo:", ":other:", 1)}},
		{
			name: "a pulumi input in a terraform root", project: terraformRoot, ids: []string{web},
			want: []string{"demo@dev.daily.db"},
		},
		{name: "terraform resources in a pulumi project", project: pulumiProject, ids: []string{"aws_instance.web"}},
		{name: "terraform resources with no project", ids: []string{"aws_instance.web"}},
		{
			name: "a terraform state from elsewhere", project: terraformRoot,
			input: "elsewhere/terraform.tfstate", ids: []string{"aws_instance.web"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if tc.project != nil {
				tc.project(t)
			}
			saver, stderr := billedSaver(t, tc.stack)
			saver.terraformInput = tc.input
			saver.save(t.Context(), billedFetch(tc.ids...))
			assert.ElementsMatch(t, tc.want, dailyFiles(t, saver.historyDir))
			assert.Empty(t, stderr.String())
		})
	}

	t.Run("two stacks and only one has bills", func(t *testing.T) {
		t.Chdir(t.TempDir())
		saver, _ := billedSaver(t, "")
		fetches := billedFetch(web, strings.Replace(web, ":dev:", ":prod:", 1))
		fetches.list[0].Rows[1].Result = nil
		saver.save(t.Context(), fetches)
		assert.Empty(t, dailyFiles(t, saver.historyDir))
	})

	t.Run("a terraform state linked from elsewhere", func(t *testing.T) {
		elsewhere := filepath.Join(t.TempDir(), "terraform.tfstate")
		require.NoError(t, os.WriteFile(elsewhere, []byte("{}"), 0o600))
		t.Chdir(t.TempDir())
		terraformRoot(t)
		require.NoError(t, os.Symlink(elsewhere, "terraform.tfstate"))
		saver, _ := billedSaver(t, "")
		saver.terraformInput = "terraform.tfstate"
		saver.save(t.Context(), billedFetch("aws_instance.web"))
		assert.Empty(t, dailyFiles(t, saver.historyDir))
	})

	// collect-daily picks the file of a Terraform root, so ask it.
	for _, input := range []string{"", "terraform.tfstate"} {
		t.Run("terraform root with input "+input, func(t *testing.T) {
			// A shell that enters the root through a link reports the link.
			link := filepath.Join(t.TempDir(), "link")
			require.NoError(t, os.Symlink(t.TempDir(), link))
			t.Chdir(link)
			terraformRoot(t)
			require.NoError(t, os.WriteFile("terraform.tfstate", []byte("{}"), 0o600))
			saver, stderr := billedSaver(t, "")
			saver.terraformInput = input
			saver.save(t.Context(), billedFetch("aws_instance.web"))
			cmd, _, _ := dailyCmd(t)
			target, err := dailyTarget(cmd, dailyCollectDeps{}, saver.historyDir)
			require.NoError(t, err)
			want, err := history.DailyFileNameFor(target.Project, target.Stack)
			require.NoError(t, err)
			assert.Equal(t, []string{want}, dailyFiles(t, saver.historyDir), stderr.String())
		})
	}
}

// Not parallel: sets the process-wide config.
func TestBilledDaySaver_AppliesTheAgeLimit(t *testing.T) {
	t.Chdir(t.TempDir())
	setBilledDaysAgeLimit(t, 30)

	const prefix = "urn:pulumi:dev::demo::aws:ec2/instance:Instance::"
	saver, stderr := billedSaver(t, "")
	saver.now = func() time.Time { return time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC) }
	old := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	for _, name := range []string{"web", "failing", "broken"} {
		seedDaily(t, saver.historyDir, history.DailyPoint{
			ResourceID: prefix + name, CloudIdentity: "i-1", Day: old, Currency: "USD", Amount: 1, WrittenAt: old,
			Provenance: history.DailyProvenanceBilled,
		})
	}
	fetches := billedFetch(prefix + "web")
	fetches.list[0].Rows = append(fetches.list[0].Rows, engine.FetchedActualCost{
		Resource: engine.ResourceDescriptor{ID: prefix + "failing"},
	}, engine.FetchedActualCost{
		Resource: engine.ResourceDescriptor{ID: prefix + "broken"},
		Result:   &engine.CostResult{Error: &engine.StructuredError{Message: "no price"}},
	})

	saver.save(t.Context(), &actualFetches{})
	stored, err := readDailySeries(historyTarget{
		Path: filepath.Join(saver.historyDir, "demo@dev.daily.db"), Project: "demo", Stack: "dev",
	})
	require.NoError(t, err)
	assert.Len(t, stored, 3, "with nothing to save the file is not pruned")

	saver.save(t.Context(), fetches)
	assert.Empty(t, stderr.String())
	kept := map[string]int{}
	for _, point := range readDaily(t, saver.historyDir) {
		kept[strings.TrimPrefix(point.ResourceID, prefix)]++
	}
	assert.Equal(t, map[string]int{"web": 3, "failing": 1, "broken": 1}, kept, "a failed resource keeps its older days")
}

// Not parallel: sets the environment, the project directory, and the config.
func TestBilledDaySaver_ProjectAgeLimit(t *testing.T) {
	const web = "urn:pulumi:dev::demo::aws:ec2/instance:Instance::web"
	old := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		// place returns the directory the project names and the one used.
		place   func(t *testing.T, home, projectDir string) (string, string)
		oldKept bool
	}{
		{
			name: "names the user's default directory", oldKept: true,
			place: func(_ *testing.T, home, _ string) (string, string) {
				dir := filepath.Join(home, "history")
				return dir, dir
			},
		},
		{
			name: "names the FINFOCUS_HISTORY_DIR directory", oldKept: true,
			place: func(t *testing.T, _, _ string) (string, string) {
				dir := t.TempDir()
				t.Setenv(config.HistoryEnvDir, dir)
				return dir, dir
			},
		},
		{
			name: "FINFOCUS_HISTORY_DIR is in the project, both relative", oldKept: true,
			place: func(t *testing.T, _, _ string) (string, string) {
				t.Setenv(config.HistoryEnvDir, "bills")
				return "bills", "bills"
			},
		},
		{
			name: "FINFOCUS_HISTORY_DIR is in the project, both absolute", oldKept: true,
			place: func(t *testing.T, _, projectDir string) (string, string) {
				dir := filepath.Join(filepath.Dir(projectDir), "bills")
				t.Setenv(config.HistoryEnvDir, dir)
				return dir, dir
			},
		},
		{
			name: "names a directory inside the project",
			place: func(_ *testing.T, _, projectDir string) (string, string) {
				return "bills", filepath.Join(filepath.Dir(projectDir), "bills")
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, root := t.TempDir(), t.TempDir()
			t.Chdir(root)
			t.Setenv("FINFOCUS_HOME", home)
			t.Setenv(config.HistoryEnvDir, "")
			projectDir := filepath.Join(root, ".finfocus")
			named, used := tc.place(t, home, projectDir)
			require.NoError(t, os.MkdirAll(projectDir, 0o750))
			require.NoError(t, os.WriteFile(config.ProjectConfigPath(projectDir), fmt.Appendf(
				nil,
				`{"cost":{"history":{"directory":%q,"retention":{"auto_prune":true,"max_age_days":30}}}}`,
				named,
			), 0o600))
			previous := config.GetResolvedProjectDir()
			config.SetResolvedProjectDir(projectDir)
			config.SetGlobalConfig(config.NewWithProjectDir(t.Context(), projectDir))
			t.Cleanup(func() {
				config.SetResolvedProjectDir(previous)
				config.ResetGlobalConfigForTest()
			})
			require.NoError(t, os.MkdirAll(used, 0o750))
			seedDaily(t, used, history.DailyPoint{
				ResourceID: web, CloudIdentity: "i-old", Day: old, Currency: "USD", Amount: 1, WrittenAt: old,
				Provenance: history.DailyProvenanceBilled,
			})

			saver, stderr := billedSaver(t, "")
			saver.historyDir = ""
			saver.now = func() time.Time { return time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC) }
			saver.save(t.Context(), billedFetch(web))
			assert.Empty(t, stderr.String())

			points := readDaily(t, used)
			kept := slices.ContainsFunc(points, func(p history.DailyPoint) bool { return p.Day.Equal(old) })
			assert.Equal(t, tc.oldKept, kept)
			assert.Greater(t, len(points), 1, "the new bills are saved")
		})
	}
}

// A single dated amount is ambiguous, so the first day of a new resource waits.
//
// Not parallel: a save reads the process-wide config and working directory.
func TestBilledDaySaver_NewResourceKeepsItsFirstDay(t *testing.T) {
	t.Chdir(t.TempDir())
	const web = "urn:pulumi:dev::demo::aws:ec2/instance:Instance::web"
	saver, _ := billedSaver(t, "")
	run := func(billedDays int) {
		fetches := billedFetch(web)
		row := fetches.list[0].Rows[0]
		row.Result.DailyObservations = row.Result.DailyObservations[:billedDays]
		saver.save(t.Context(), fetches)
	}
	run(1)
	assert.Empty(t, dailyFiles(t, saver.historyDir))
	run(2)
	points := readDaily(t, saver.historyDir)
	require.Len(t, points, 2)
	assert.Equal(t, 1, points[0].Day.Day(), "the first day is saved by the later run")
}

// Not parallel: a save reads the process-wide config and working directory.
func TestBilledDaySaver_Messages(t *testing.T) {
	t.Chdir(t.TempDir())
	const web = "urn:pulumi:dev::demo::aws:ec2/instance:Instance::web"
	saver, stderr := billedSaver(t, "")
	path := filepath.Join(saver.historyDir, "demo@dev.daily.db")
	require.NoError(t, os.WriteFile(path, []byte("not a database\n"), 0o600))

	saver.hold()
	saver.save(t.Context(), billedFetch(web))
	assert.Empty(t, stderr.String(), "nothing is printed over the TUI")
	saver.release()
	want := "Warning: billed days were not saved to " + path + ": opening daily actuals: invalid database\n"
	assert.Equal(t, want, stderr.String())

	saver.save(t.Context(), billedFetch(web))
	assert.Equal(t, want, stderr.String(), "a repeated query does not repeat the warning")

	require.NoError(t, os.Remove(path))
	db, err := bolt.Open(path, 0o600, nil)
	require.NoError(t, err)
	saver.save(t.Context(), billedFetch(web))
	require.NoError(t, db.Close())
	assert.Equal(t, want+"Warning: billed days were not saved to "+path+": another process is using the file\n",
		stderr.String())

	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	require.NoError(t, os.Remove(path))
	saver.save(canceled, billedFetch(web))
	assert.NoFileExists(t, path, "a canceled command saves nothing")
}

// A Git lookup that is cut off reads as "no repository", which names another
// file than collect-daily does. The shell's child outlives the shell and holds
// its output open, as a wrapper script's does.
//
// Not parallel: changes the working directory and PATH, and runs scripts it wrote.
func TestBilledDaySaver_SlowTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses shell scripts")
	}
	const hangs = "#!/bin/sh\nsleep 20\necho x\n"
	const leavesChild = "#!/bin/sh\nsleep 20 &\necho x\n"
	for _, tc := range []struct{ name, slow, script string }{
		{name: "git", slow: "git", script: hangs},
		{name: "tofu", slow: "tofu", script: hangs},
		{name: "git that leaves a child", slow: "git", script: leavesChild},
		{name: "tofu that leaves a child", slow: "tofu", script: leavesChild},
	} {
		t.Run(tc.name, func(t *testing.T) {
			slow := tc.slow
			t.Chdir(t.TempDir())
			require.NoError(t, os.WriteFile("main.tf", []byte("terraform {}\n"), 0o600))
			bin := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(bin, slow), []byte(tc.script), 0o700))
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			saver, stderr := billedSaver(t, "")
			saver.includeWorkspace = slow == "tofu"
			// Longer than the wait for a child, which must not end the lookup first.
			saver.targetTimeout = 2 * time.Second

			started := time.Now()
			saver.save(t.Context(), billedFetch("aws_instance.web"))
			assert.Less(t, time.Since(started), 10*time.Second)
			assert.Empty(t, dailyFiles(t, saver.historyDir))
			assert.Equal(t, "Warning: billed days were not saved: "+errBilledDaysTarget.Error()+"\n", stderr.String())
		})
	}
}

func TestHeldBilledDays(t *testing.T) {
	t.Parallel()
	stderr := &lockedBuffer{}
	cmd := &cobra.Command{Use: "test"}
	cmd.SetErr(stderr)
	saver := heldBilledDays(cmd, overviewParams{})
	saver.report("a message")
	assert.Empty(t, stderr.String(), "nothing is printed over the TUI")
	saver.release()
	assert.Equal(t, "a message\n", stderr.String())
}

// A version 1 file holds one amount for every resource under a URN. A bill with
// no cloud ID can't be stored, so the other bill must not replace that amount.
//
// Not parallel: changes the working directory.
func TestBilledDaySaver_ABillWithNoCloudIDKeepsTheMigratedTotal(t *testing.T) {
	t.Chdir(t.TempDir())
	const web = "urn:pulumi:dev::demo::aws:ec2/instance:Instance::web"
	saver, stderr := billedSaver(t, "")
	seedDailyV1(t, saver.historyDir, web+"\x002026-12-02\x00USD",
		`{"amount":10,"written_at":"2026-12-05T00:00:00Z","provenance":"billed"}`)
	fetches := billedFetch(web, web)
	delete(fetches.list[0].Rows[1].Resource.Properties, engine.PropertyPulumiCloudID)
	saver.save(t.Context(), fetches)

	series := dailySeries(t, saver.historyDir)
	require.Len(t, series, 1, stderr.String())
	assert.InDelta(t, 10, series[0].Amount, 0)
}

// Not parallel: sets the process-wide config.
func TestBilledDaySaver_UnusableAmounts(t *testing.T) {
	t.Chdir(t.TempDir())
	setBilledDaysAgeLimit(t, 30)

	const prefix = "urn:pulumi:dev::demo::aws:ec2/instance:Instance::"
	saver, stderr := billedSaver(t, "")
	saver.now = func() time.Time { return time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC) }
	old := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	seedDaily(t, saver.historyDir, history.DailyPoint{
		ResourceID: prefix + "bad", CloudIdentity: "i-1", Day: old, Currency: "USD", Amount: 1, WrittenAt: old,
		Provenance: history.DailyProvenanceBilled,
	})
	fetches := billedFetch(prefix+"web", prefix+"bad", prefix+"worse")
	for _, row := range fetches.list[0].Rows[1:] {
		row.Result.DailyObservations[0].Cost = math.NaN()
	}
	saver.save(t.Context(), fetches)
	path := filepath.Join(saver.historyDir, "demo@dev.daily.db")
	assert.Contains(t, stderr.String(), "Warning: some billed days were not saved to "+path)

	all, allErr := billedSaver(t, "")
	unusable := billedFetch(prefix + "bad")
	unusable.list[0].Rows[0].Result.DailyObservations[0].Cost = math.NaN()
	all.save(t.Context(), unusable)
	assert.Contains(t, allErr.String(),
		"Warning: billed days were not saved to "+filepath.Join(all.historyDir, "demo@dev.daily.db"))
	assert.Empty(t, dailyFiles(t, all.historyDir))

	kept := map[string]int{}
	for _, point := range readDaily(t, saver.historyDir) {
		kept[strings.TrimPrefix(point.ResourceID, prefix)]++
	}
	assert.Equal(t, map[string]int{"web": 3, "bad": 1}, kept, "a resource with an unusable amount keeps its older days")
	assert.Equal(t, 1, strings.Count(stderr.String(), "\n"), stderr.String())
}

// A day is stored for a URN as a whole or not at all, so one unusable amount
// also holds back the bill of the other resource under its URN.
//
// Not parallel: changes the working directory.
func TestBilledDaySaver_AnUnusableAmountHoldsBackItsURN(t *testing.T) {
	const web = "urn:pulumi:dev::demo::aws:ec2/instance:Instance::web"
	const other = "urn:pulumi:dev::demo::aws:ec2/instance:Instance::other"
	for name, unusable := range map[string]int{"the first resource": 0, "the second resource": 1} {
		t.Run(name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			saver, stderr := billedSaver(t, "")
			seedDailyV1(t, saver.historyDir, web+"\x002026-12-02\x00USD",
				`{"amount":10,"written_at":"2026-12-05T00:00:00Z","provenance":"billed"}`)
			fetches := billedFetch(web, web, other)
			rows := fetches.list[0].Rows
			rows[1].Resource.Properties[engine.PropertyPulumiCloudID] = "i-2"
			rows[unusable].Result.DailyObservations[1].Cost = math.NaN()
			saver.save(t.Context(), fetches)

			stored := map[string]int{}
			for _, point := range readDaily(t, saver.historyDir) {
				stored[point.ResourceID]++
				if point.ResourceID == web {
					assert.InDelta(t, 10, point.Amount, 0)
				}
			}
			assert.Equal(t, map[string]int{web: 1, other: 3}, stored)
			assert.Contains(t, stderr.String(), "Warning: some billed days were not saved to ")
		})
	}
}

// Not parallel: sets the process-wide config and project directory.
func TestBilledDaySaver_CreatesNoDirectoryForAnotherStack(t *testing.T) {
	root := t.TempDir()
	t.Setenv(config.HistoryEnvDir, "")
	writePulumiProject(t, root, false)
	t.Chdir(root)
	dir := filepath.Join(root, ".finfocus")
	require.NoError(t, os.MkdirAll(dir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.hujson"),
		[]byte(`{"cost":{"history":{"directory":"bills"}}}`), 0o600))
	config.SetResolvedProjectDir(dir)
	t.Cleanup(func() { config.SetResolvedProjectDir("") })
	config.SetGlobalConfig(config.NewWithProjectDir(t.Context(), dir))
	t.Cleanup(config.ResetGlobalConfigForTest)

	const web = "urn:pulumi:dev::demo::aws:ec2/instance:Instance::web"
	other, _ := billedSaver(t, "prod")
	other.historyDir = ""
	other.save(t.Context(), billedFetch(web))
	assert.NoDirExists(t, filepath.Join(root, "bills"))

	same, stderr := billedSaver(t, "dev")
	same.historyDir = ""
	same.save(t.Context(), billedFetch(web))
	assert.Equal(t, []string{"demo@dev.daily.db"}, dailyFiles(t, filepath.Join(root, "bills")), stderr.String())
}

//nolint:paralleltest // sets the environment
func TestAutomaticHistoryEnabled(t *testing.T) {
	on, off := &config.Config{}, &config.Config{}
	disabled := false
	off.Cost.History.Enabled = &disabled
	for _, tc := range []struct {
		env     string
		on, off bool
	}{
		{env: "", on: true, off: false},
		{env: "false", on: false, off: false},
		{env: "true", on: true, off: true},
		{env: "nonsense", on: true, off: false},
	} {
		t.Setenv(config.HistoryEnvEnabled, tc.env)
		assert.Equal(t, tc.on, automaticHistoryEnabled(on), tc.env)
		assert.Equal(t, tc.off, automaticHistoryEnabled(off), tc.env)
	}
}

// dailyBillClient bills one dollar for each UTC day.
type dailyBillClient struct {
	proto.CostSourceClient

	fail error
}

func (c *dailyBillClient) Supports(
	context.Context, *pbc.SupportsRequest, ...grpc.CallOption,
) (*pbc.SupportsResponse, error) {
	return &pbc.SupportsResponse{Supported: true}, nil
}

func (c *dailyBillClient) GetActualCost(
	_ context.Context, in *proto.GetActualCostRequest, _ ...grpc.CallOption,
) (*proto.GetActualCostResponse, error) {
	if c.fail != nil {
		return nil, c.fail
	}
	billed := pbc.CostProvenance_COST_PROVENANCE_BILLED
	result := &proto.ActualCostResult{Currency: "USD", Provenance: billed}
	for at := time.Unix(in.StartTime, 0).UTC(); at.Unix() < in.EndTime; at = utcDayFloor(at).AddDate(0, 0, 1) {
		result.TotalCost++
		result.Observations = append(result.Observations, proto.ActualCostPoint{
			Timestamp: at, Cost: 1, Currency: "USD", Provenance: billed,
		})
	}
	return &proto.GetActualCostResponse{Results: []*proto.ActualCostResult{result}}, nil
}

func (c *dailyBillClient) GetProjectedCost(
	context.Context, *proto.GetProjectedCostRequest, ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	return &proto.GetProjectedCostResponse{}, nil
}

func (c *dailyBillClient) GetRecommendations(
	context.Context, *proto.GetRecommendationsRequest, ...grpc.CallOption,
) (*proto.GetRecommendationsResponse, error) {
	return &proto.GetRecommendationsResponse{}, nil
}

func (c *dailyBillClient) GetBudgets(
	context.Context, *pbc.GetBudgetsRequest, ...grpc.CallOption,
) (*pbc.GetBudgetsResponse, error) {
	return &pbc.GetBudgetsResponse{}, nil
}

// billedStackHook gives each stack its own instance and a plugin that bills it.
func billedStackHook(p *OverviewPipeline) {
	stack := p.cfg.params.stack
	clients := []*pluginhost.Client{{Name: "bills", API: &dailyBillClient{}}}
	p.cfg.openPlugins = func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
		return clients, func() {}, nil
	}
	p.cfg.newEngine = func(context.Context, *cobra.Command, []*pluginhost.Client) (*engine.Engine, func()) {
		return engine.New(clients, nil), func() {}
	}
	p.cfg.dateRange = engine.DateRange{
		Start: time.Now().UTC().AddDate(0, 0, -10).Truncate(24 * time.Hour),
		End:   time.Now(),
	}
	p.cfg.loader = fakePipelineLoader([]engine.OverviewRow{{
		URN:  "urn:pulumi:" + stack + "::app::aws:ec2/instance:Instance::" + stack + "-web",
		Type: "aws:ec2/instance:Instance", ResourceID: "i-" + stack, Status: engine.StatusActive,
	}})
}

func waitForStacks(t *testing.T, origin string, cookie *http.Cookie, names ...string) {
	t.Helper()
	for _, name := range names {
		resp := webAPI(t, origin, cookie, "/api/stacks/"+name+"/activate", `{}`)
		require.Equal(t, http.StatusAccepted, resp.StatusCode)
	}
	require.Eventually(t, func() bool {
		states := fetchStackStates(t, origin, cookie)
		for _, name := range names {
			if states[name] != webui.StackStateReady {
				return false
			}
		}
		return true
	}, 15*time.Second, 20*time.Millisecond)
}

//nolint:paralleltest // builds the root command, changes cwd, and sets the web pipeline hook
func TestBilledDays_EachWebStackHasItsOwnFile(t *testing.T) {
	dir := t.TempDir()
	origin, cookie, stop := startMultiStackDashboard(t, "dev,prod,test", func(p *OverviewPipeline) {
		t.Setenv(config.HistoryEnvEnabled, "true")
		t.Setenv(config.HistoryEnvDir, dir)
		billedStackHook(p)
	})
	waitForStacks(t, origin, cookie, "dev", "prod")
	require.NoError(t, stop(), "stopping waits for a save")

	assert.ElementsMatch(t, []string{"app@dev.daily.db", "app@prod.daily.db"}, dailyFiles(t, dir),
		"a stack that was not opened has no file")
	for _, stack := range []string{"dev", "prod"} {
		points, err := readDailySeries(historyTarget{
			Path: filepath.Join(dir, "app@"+stack+".daily.db"), Project: "app", Stack: stack,
		})
		require.NoError(t, err)
		require.NotEmpty(t, points)
		for _, point := range points {
			assert.Contains(t, point.ResourceID, "::"+stack+"-web")
		}
	}
}

// Not parallel: builds the root command, changes cwd, and sets the web pipeline hook.
func TestBilledDays_WebStacksIgnoreAProjectAgeLimit(t *testing.T) {
	const keepAMonth = `{"cost":{"history":{"retention":{"auto_prune":true,"max_age_days":30}}}}`
	for tier, oldBills := range map[string]int{"project": 1, "global": 0} {
		t.Run(tier, func(t *testing.T) {
			dir := t.TempDir()
			old := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
			for _, stack := range []string{"dev", "prod"} {
				_, err := writeDailyActuals(dir, historyTarget{Project: "app", Stack: stack}, []history.DailyPoint{{
					ResourceID:    "urn:pulumi:" + stack + "::app::aws:ec2/instance:Instance::" + stack + "-web",
					CloudIdentity: "i-" + stack, Day: old, Currency: "USD", Amount: 1, WrittenAt: old,
					Provenance: history.DailyProvenanceBilled,
				}}, config.CostHistoryRetention{}, old, nil)
				require.NoError(t, err)
			}
			var configure sync.Once
			origin, cookie, stop := startMultiStackDashboard(t, "dev,prod", func(p *OverviewPipeline) {
				t.Setenv(config.HistoryEnvEnabled, "true")
				t.Setenv(config.HistoryEnvDir, dir)
				configure.Do(func() {
					projectDir := config.GetResolvedProjectDir()
					require.NotEmpty(t, projectDir)
					path := config.ProjectConfigPath(projectDir)
					if tier == "global" {
						path = filepath.Join(os.Getenv("FINFOCUS_HOME"), "config.hujson")
					}
					require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
					require.NoError(t, os.WriteFile(path, []byte(keepAMonth), 0o600))
					merged := config.NewWithProjectDir(t.Context(), projectDir)
					require.True(t, merged.Cost.History.Retention.AutoPrune)
					config.SetGlobalConfig(merged)
				})
				billedStackHook(p)
			})
			waitForStacks(t, origin, cookie, "dev", "prod")
			require.NoError(t, stop(), "stopping waits for a save")

			for _, stack := range []string{"dev", "prod"} {
				points, err := readDailySeries(historyTarget{
					Path: filepath.Join(dir, "app@"+stack+".daily.db"), Project: "app", Stack: stack,
				})
				require.NoError(t, err)
				added := slices.DeleteFunc(
					slices.Clone(points),
					func(p history.DailyPoint) bool { return p.Day.Equal(old) },
				)
				assert.Equal(t, oldBills, len(points)-len(added), stack)
				assert.NotEmpty(t, added, "%s saved its new bills", stack)
			}
		})
	}
}

// Not parallel: a save reads the process-wide config and working directory.
func TestBilledDays_OverviewSavesAfterItsResult(t *testing.T) {
	t.Chdir(t.TempDir())
	newPipe := func(t *testing.T) (*OverviewPipeline, *billedDaySaver) {
		saver, _ := billedSaver(t, "dev")
		pipe := newOverviewPipeline(overviewPipelineConfig{params: overviewParams{stack: "dev"}, billedDays: saver})
		billedStackHook(pipe)
		return pipe, saver
	}

	pipe, saver := newPipe(t)
	ready := false
	pipe.OnReady = func(OverviewPipelineResult) {
		ready = true
		assert.Empty(t, dailyFiles(t, saver.historyDir), "the result is shown before the save")
	}
	require.NoError(t, pipe.Run(t.Context()))
	assert.True(t, ready)
	assert.Equal(t, []string{"app@dev.daily.db"}, dailyFiles(t, saver.historyDir))

	t.Setenv(config.HistoryEnvDir, t.TempDir())
	unsaved := newOverviewPipeline(overviewPipelineConfig{params: overviewParams{stack: "dev"}})
	billedStackHook(unsaved)
	require.NoError(t, unsaved.Run(t.Context()))
	assert.Empty(t, dailyFiles(t, os.Getenv(config.HistoryEnvDir)),
		"a command that shares the pipeline saves nothing unless it asks to")

	pipe, saver = newPipe(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	pipe.OnAllRowsLoaded = cancel
	require.ErrorIs(t, pipe.Run(ctx), context.Canceled)
	assert.Empty(t, dailyFiles(t, saver.historyDir), "a view closed before its result saves nothing")

	pipe, saver = newPipe(t)
	ctx, cancel = context.WithCancel(t.Context())
	defer cancel()
	pipe.OnReady = func(OverviewPipelineResult) { cancel() }
	require.NoError(t, pipe.Run(ctx))
	assert.Equal(t, []string{"app@dev.daily.db"}, dailyFiles(t, saver.historyDir),
		"a view closed right after its result keeps the days it showed")
}

//nolint:paralleltest // a save reads the process-wide config and working directory
func TestBilledDays_WebCostQuery(t *testing.T) {
	t.Chdir(t.TempDir())
	const web = "urn:pulumi:dev::demo::aws:ec2/instance:Instance::web"
	newData := func(t *testing.T, client *dailyBillClient) (*webData, *lockedBuffer) {
		end := utcDayFloor(time.Now())
		stderr := &lockedBuffer{}
		cmd := &cobra.Command{Use: "test"}
		cmd.SetErr(stderr)
		cmd.SetContext(t.Context())
		data := newWebData(cmd, overviewParams{cfg: config.New(), stack: "dev"},
			engine.DateRange{Start: end.AddDate(0, 0, -10), End: end}, newAuditContext(t.Context(), "test", nil))
		data.eng = engine.New([]*pluginhost.Client{{Name: "bills", API: client}}, nil)
		data.hasInput = true
		data.inputDeployed = []engine.ResourceDescriptor{{
			ID: web, Type: "aws:ec2/instance:Instance", Provider: "aws",
			Properties: map[string]any{engine.PropertyPulumiCloudID: "i-1"},
		}}
		data.billedDays.historyDir = t.TempDir()
		return data, stderr
	}

	t.Run("a repeated query", func(t *testing.T) {
		data, stderr := newData(t, &dailyBillClient{})
		for range 5 {
			result, err := data.actualCosts(t.Context(), "", nil, false)
			require.NoError(t, err)
			require.Len(t, result.Results, 1)
			assert.Empty(t, result.Results[0].DailyObservations)
		}
		data.billedDays.wait()
		assert.Empty(t, stderr.String(), "saves of one process do not wait for each other's lock")
		days := int(engine.SettledCutoff(time.Now()).Sub(data.dates.Start).Hours() / hoursPerDay)
		assert.Len(t, readDaily(t, data.billedDays.historyDir), days)
	})

	t.Run("after a plugin reload", func(t *testing.T) {
		data, _ := newData(t, &dailyBillClient{fail: errors.New("down")})
		_, err := data.actualCosts(t.Context(), "", nil, false)
		require.NoError(t, err)
		data.eng = engine.New([]*pluginhost.Client{{Name: "bills", API: &dailyBillClient{}}}, nil)
		_, err = data.actualCosts(t.Context(), "", nil, false)
		require.NoError(t, err)
		data.billedDays.wait()
		assert.NotEmpty(t, readDaily(t, data.billedDays.historyDir))
	})

	t.Run("the request ends with its answer", func(t *testing.T) {
		data, _ := newData(t, &dailyBillClient{})
		for range 20 {
			data.billedDays.historyDir = t.TempDir()
			request, answered := context.WithCancel(t.Context())
			_, err := data.actualCosts(request, "", nil, false)
			require.NoError(t, err)
			answered()
			data.billedDays.wait()
			require.NotEmpty(t, dailyFiles(t, data.billedDays.historyDir))
		}
	})

	t.Run("a locked file does not delay the answer", func(t *testing.T) {
		data, stderr := newData(t, &dailyBillClient{})
		db, err := bolt.Open(filepath.Join(data.billedDays.historyDir, "demo@dev.daily.db"), 0o600, nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })

		// A save reads the clock once, before it opens the file. Holding it there
		// keeps the first save unfinished until every query has its answer.
		var saves atomic.Int32
		saving, unblock := make(chan struct{}, 10), make(chan struct{})
		release := sync.OnceFunc(func() { close(unblock) })
		t.Cleanup(release)
		data.billedDays.now = func() time.Time {
			saves.Add(1)
			saving <- struct{}{}
			<-unblock
			return time.Now()
		}
		answered := make(chan error, 1)
		go func() {
			var failed error
			for i := range 10 {
				_, queryErr := data.actualCosts(t.Context(), "", nil, false)
				failed = errors.Join(failed, queryErr)
				if i > 0 {
					continue
				}
				select {
				case <-saving:
				case <-t.Context().Done():
				}
			}
			answered <- failed
		}()
		select {
		case err = <-answered:
			require.NoError(t, err)
		case <-time.After(30 * time.Second):
			require.FailNow(t, "a query waited for a save, or no save started")
		}
		assert.Equal(t, int32(1), saves.Load(), "every query is answered while the first save is unfinished")
		release()
		data.billedDays.wait()
		assert.Equal(t, int32(2), saves.Load(), "saves that wait are tried together, not one by one")
		require.NoError(t, db.Close())
		assert.Equal(t, 1, strings.Count(stderr.String(), "another process is using the file"))
	})

	t.Run("a failed query", func(t *testing.T) {
		data, stderr := newData(t, &dailyBillClient{fail: errors.New("down")})
		_, err := data.actualCosts(t.Context(), "", nil, false)
		require.NoError(t, err)
		data.billedDays.wait()
		assert.Empty(t, dailyFiles(t, data.billedDays.historyDir))
		assert.Empty(t, stderr.String())
	})
}

// Not parallel: builds a web stack that reads process-wide config.
func TestBilledDays_StoppingAStackWaitsForItsSave(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	config.SetGlobalConfig(config.New())
	t.Cleanup(config.ResetGlobalConfigForTest)
	cmd := &cobra.Command{Use: "test"}
	cmd.SetErr(io.Discard)
	cmd.SetContext(t.Context())
	stack := newWebStack(t.Context(), cmd, overviewParams{stack: "dev", cfg: config.New()},
		engine.DateRange{}, nil, nil, false)
	saver := stack.data.billedDays
	saver.historyDir = t.TempDir()

	saver.writing.Lock()
	saver.saveInBackground(stack.pipeCtx, billedFetch("urn:pulumi:dev::demo::aws:ec2/instance:Instance::web"))
	stopped := make(chan struct{})
	go func() { stack.stop(); close(stopped) }()
	select {
	case <-stopped:
		require.Fail(t, "the stack stopped while a save was still waiting to write")
	case <-time.After(200 * time.Millisecond):
	}
	saver.writing.Unlock()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		require.Fail(t, "the stack did not stop after the save")
	}
	assert.Len(t, readDaily(t, saver.historyDir), 3)
}

// Not parallel: sets the environment and the process-wide config.
func TestBilledDaySaver_TurnedOff(t *testing.T) {
	t.Chdir(t.TempDir())
	const web = "urn:pulumi:dev::demo::aws:ec2/instance:Instance::web"

	saver, stderr := billedSaver(t, "")
	saver.dryRun = true
	saver.save(t.Context(), billedFetch(web))
	assert.Empty(t, dailyFiles(t, saver.historyDir), "dry run")
	assert.Empty(t, stderr.String())

	t.Setenv(config.HistoryEnvEnabled, "false")
	saver, stderr = billedSaver(t, "")
	saver.save(t.Context(), billedFetch(web))
	assert.Empty(t, dailyFiles(t, saver.historyDir), "history disabled")
	assert.Empty(t, stderr.String())

	cmd := &cobra.Command{Use: "test"}
	cmd.Flags().Bool("dry-run", true, "")
	assert.True(t, newBilledDaySaver(cmd, "", "").dryRun)
}

// Not parallel: a save reads the process-wide config and working directory.
func TestBilledDaySaver_AQueryDuringASaveIsSavedToo(t *testing.T) {
	t.Chdir(t.TempDir())
	const prefix = "urn:pulumi:dev::demo::aws:ec2/instance:Instance::"
	saver, stderr := billedSaver(t, "")

	saver.writing.Lock()
	for _, name := range []string{"first", "second", "third"} {
		saver.saveInBackground(t.Context(), billedFetch(prefix+name))
	}
	saver.writing.Unlock()
	saver.wait()

	saver.saveInBackground(t.Context(), billedFetch(prefix+"after the queue was empty"))
	saver.wait()
	assert.Len(t, readDaily(t, saver.historyDir), 12)
	assert.Empty(t, stderr.String())
}
