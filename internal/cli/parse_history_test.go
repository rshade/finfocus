package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/rshade/ax-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/webui"
)

const historyTestTemplate = "AWSTemplateFormatVersion: '2010-09-09'\n"

// parserHistoryProject makes the working directory a new project holding files
// and returns the history directory. The callers must not run in parallel.
func parserHistoryProject(t *testing.T, files map[string]string) string {
	t.Helper()
	project := t.TempDir()
	for name, content := range files {
		require.NoError(t, os.WriteFile(filepath.Join(project, name), []byte(content), 0o600))
	}
	t.Chdir(project)
	dir := filepath.Join(t.TempDir(), "history")
	t.Setenv(config.HistoryEnvDir, dir)
	t.Setenv(config.HistoryEnvEnabled, "true")
	previous := config.GetGlobalConfig()
	config.SetGlobalConfig(config.New())
	t.Cleanup(func() { config.SetGlobalConfig(previous) })
	return dir
}

func recordedTotals(t *testing.T, target historyTarget) []float64 {
	t.Helper()
	db, err := history.OpenCostDBRead(target.Path)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()
	snapshots, err := db.Snapshots(time.Time{}, time.Time{})
	require.NoError(t, err)
	totals := make([]float64, len(snapshots))
	for i, snapshot := range snapshots {
		totals[i] = snapshot.TotalMonthly
	}
	return totals
}

// A CloudFormation projection run beside Terraform files used to land in the
// Terraform project's timeline.
//
//nolint:paralleltest // parserHistoryProject changes the working directory and the global config.
func TestProjectionHistorySeparatesTerraformAndTemplate(t *testing.T) {
	dir := parserHistoryProject(t, map[string]string{
		"main.tf": "terraform {}\n", "template.yaml": historyTestTemplate,
	})
	projected, _ := preparedHistoryCmd(t, NewCostHistoryViewCmd())
	recordProjection(context.Background(), projected,
		costProjectedParams{inputPath: "template.yaml", inputFormat: formatCFN},
		[]engine.CostResult{{ResourceID: "Web", ResourceType: "aws:ec2/instance:Instance", Monthly: 30}})
	recordProjection(context.Background(), projected, costProjectedParams{},
		[]engine.CostResult{{ResourceID: "aws_instance.web", ResourceType: "aws_instance", Monthly: 12}})

	terraformTarget, err := resolveHistoryReadTarget(projected, dir)
	require.NoError(t, err)
	assert.Equal(t, []float64{12}, recordedTotals(t, terraformTarget))

	selected, _ := preparedHistoryCmd(t, NewCostHistoryViewCmd(), "--input", "template.yaml")
	templateTarget, err := resolveHistoryReadTarget(selected, dir)
	require.NoError(t, err)
	assert.Equal(t, []float64{30}, recordedTotals(t, templateTarget))
	assert.Contains(t, templateTarget.Label, "template.yaml")

	list, out := preparedHistoryCmd(t, NewCostHistoryListCmd(), "--input", "template.yaml")
	require.NoError(t, runList(list, dir))
	assert.Contains(t, out.String(), templateTarget.Project)
	assert.NotContains(t, out.String(), terraformTarget.Project)
}

//nolint:paralleltest // parserHistoryProject changes the working directory and the global config.
func TestParserHistoryTargetIsTheSameForEveryName(t *testing.T) {
	for _, tc := range []struct { //nolint:paralleltest // The working directory is process-wide.
		name, file, content, format string
	}{
		{"template", "template.yaml", historyTestTemplate, formatCFN},
		{"chart", "Chart.yaml", "name: web\n", formatHelm},
		{"overlay", "kustomization.yaml", "resources: []\n", formatKustomize},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := parserHistoryProject(t, map[string]string{tc.file: tc.content})
			cwd, err := os.Getwd()
			require.NoError(t, err)
			detected, _ := preparedHistoryCmd(t, NewCostHistoryViewCmd())
			want, err := resolveHistoryReadTarget(detected, dir)
			require.NoError(t, err)
			for _, args := range [][]string{
				{"--input", "."},
				{"--input", tc.file},
				{"--input", cwd},
				{"--input", cwd + string(filepath.Separator)},
				{"--input", "." + string(filepath.Separator)},
				{"--input", tc.file, "--input-format", tc.format},
			} {
				cmd, _ := preparedHistoryCmd(t, NewCostHistoryViewCmd(), args...)
				got, targetErr := resolveHistoryReadTarget(cmd, dir)
				require.NoError(t, targetErr, args)
				assert.Equal(t, want, got, args)
			}
		})
	}
}

//nolint:paralleltest // parserHistoryProject changes the working directory and the global config.
func TestHistoryInputSelection(t *testing.T) {
	dir := parserHistoryProject(t, map[string]string{"template.yaml": historyTestTemplate, "notes.txt": "x"})
	for _, tc := range []struct { //nolint:paralleltest // The working directory is process-wide.
		name, want string
		args       []string
	}{
		{"with stack", "cannot be used together", []string{"--input", "template.yaml", "--stack", "dev"}},
		{"format alone", "--input-format requires --input", []string{"--input-format", "cfn"}},
		{"missing file", "missing.yaml", []string{"--input", "missing.yaml"}},
		{"unknown format", "could not detect format", []string{"--input", "notes.txt"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd, _ := preparedHistoryCmd(t, NewCostHistoryViewCmd(), tc.args...)
			_, err := resolveHistoryReadTarget(cmd, dir)
			require.ErrorContains(t, err, tc.want)
			var axErr *ax.Error
			require.ErrorAs(t, err, &axErr)
			assert.Equal(t, ax.ExitValidation, axErr.ExitCode())
		})
	}

	stack, _ := preparedHistoryCmd(t, NewCostHistoryViewCmd(), "--stack", "dev")
	target, err := resolveHistoryReadTarget(stack, dir)
	require.NoError(t, err)
	assert.Equal(t, "dev", target.Stack, "--stack must still name a Pulumi history beside a template")

	seedHistory(t, dir, "dev", viewSnap(1, time.January, 10, nil))
	list, out := preparedHistoryCmd(t, NewCostHistoryListCmd(), "--stack", "dev")
	require.NoError(t, runList(list, dir))
	assert.Contains(t, out.String(), "dev")
}

// An explicit format is free text, so "tf" must not name the Terraform history.
//
//nolint:paralleltest // parserHistoryProject changes the working directory and the global config.
func TestParserFormatCannotSelectTerraformHistory(t *testing.T) {
	dir := parserHistoryProject(t, map[string]string{"main.tf": "terraform {}\n"})
	native, _ := preparedHistoryCmd(t, NewCostHistoryViewCmd())
	want, err := resolveHistoryReadTarget(native, dir)
	require.NoError(t, err)
	explicit, _ := preparedHistoryCmd(t, NewCostHistoryPruneCmd(), "--input", ".", "--input-format", "tf")
	got, err := resolveHistoryReadTarget(explicit, dir)
	require.NoError(t, err)
	assert.NotEqual(t, want.Path, got.Path)
}

// The whole command, so the projection is stored where the history commands and
// the dashboard read it, and never in the neighboring Terraform history.
func TestCostProjectedRecordsTemplateHistory(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
		args  []string
	}{
		{"template only", map[string]string{"template.yaml": historyTestTemplate}, nil},
		{"beside Terraform", map[string]string{"main.tf": "terraform {}\n", "template.yaml": historyTestTemplate},
			[]string{"--input", "template.yaml"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := parserHistoryProject(t, tc.files)
			t.Setenv("FINFOCUS_HOME", t.TempDir())
			fake := &cliFakeParseServer{resp: &pbc.ParseResponse{Resources: []*pbc.ParsedResource{{
				SourceId: "server",
				Resource: &pbc.ResourceDescriptor{Provider: "aws", ResourceType: "aws:ec2/instance:Instance"},
			}}}}
			clients := []*pluginhost.Client{
				newFakeParserClient(t, fake), newResolverTestClient(false, parserTestPrices{}),
			}
			projected := newCostProjectedCmd(
				func(context.Context, string, *auditContext) ([]*pluginhost.Client, func(), error) {
					return clients, func() {}, nil
				})
			projected.SetOut(&bytes.Buffer{})
			projected.SetArgs(append([]string{"--output", "json"}, tc.args...))
			require.NoError(t, projected.ExecuteContext(t.Context()))

			view, _ := preparedHistoryCmd(t, NewCostHistoryViewCmd(), tc.args...)
			target, err := resolveHistoryReadTarget(view, dir)
			require.NoError(t, err)
			assert.Equal(t, []float64{42}, recordedTotals(t, target))
			files, err := filepath.Glob(filepath.Join(dir, "*.history.db"))
			require.NoError(t, err)
			assert.Equal(t, []string{target.Path}, files)

			if len(tc.args) > 0 {
				return
			}
			seedHistory(t, dir, "other", viewSnap(1, time.January, 10, nil))
			list, out := preparedHistoryCmd(t, NewCostHistoryListCmd())
			require.NoError(t, runList(list, dir))
			assert.Contains(t, out.String(), target.Project)
			assert.NotContains(t, out.String(), "other")
			page, err := historyWebData(dir, "", nil).historyView(t.Context(), webui.HistoryViewQuery{})
			require.NoError(t, err)
			assert.Contains(t, redacted(t, page), "42")
		})
	}
}

// A file named like a chart is still one template when --input-format says so.
//
//nolint:paralleltest // parserHistoryProject changes the working directory and the global config.
func TestParserHistoryFormatOverridesFileName(t *testing.T) {
	dir := parserHistoryProject(t, map[string]string{"Chart.yaml": "", "kustomization.yaml": ""})
	target := func(file string) string {
		cmd, _ := preparedHistoryCmd(t, NewCostHistoryViewCmd(), "--input", file, "--input-format", formatCFN)
		got, err := resolveHistoryReadTarget(cmd, dir)
		require.NoError(t, err)
		return got.Path
	}
	assert.NotEqual(t, target("Chart.yaml"), target("kustomization.yaml"))
}

// A project reached through a symbolic link is one history. The link is
// created here, so the test fails on Linux when a relative name and detection
// hash apart. t.Chdir sets PWD to the link, which is the spelling Getwd keeps.
func TestParserHistoryThroughSymbolicLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("os.Symlink may require elevation on Windows")
	}
	dir := parserHistoryProject(t, map[string]string{"template.yaml": historyTestTemplate})
	project, err := os.Getwd()
	require.NoError(t, err)
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(project, link))
	t.Chdir(link)

	record, _ := preparedHistoryCmd(t, NewCostHistoryViewCmd())
	results := []engine.CostResult{{
		ResourceID: "Web", ResourceType: "aws:ec2/instance:Instance", Monthly: 30,
	}}
	recordProjection(t.Context(), record,
		costProjectedParams{inputPath: "template.yaml", inputFormat: formatCFN}, results)

	assertListsTheHistory := func(t *testing.T, args ...string) {
		t.Helper()
		list, out := preparedHistoryCmd(t, NewCostHistoryListCmd(), args...)
		require.NoError(t, runList(list, dir))
		assert.NotContains(t, out.String(), "No cost history databases.")
	}
	assertListsTheHistory(t)
	linkedFile := filepath.Join(link, "template.yaml")
	assertListsTheHistory(t, "--input", "template.yaml")
	assertListsTheHistory(t, "--input", linkedFile)

	results[0].Monthly = 40
	recordProjection(t.Context(), record,
		costProjectedParams{inputPath: linkedFile, inputFormat: formatCFN}, results)
	files, err := filepath.Glob(filepath.Join(dir, "*.history.db"))
	require.NoError(t, err)
	require.Len(t, files, 1)

	detected, _ := preparedHistoryCmd(t, NewCostHistoryViewCmd())
	target, err := resolveHistoryReadTarget(detected, dir)
	require.NoError(t, err)
	assert.Equal(t, []float64{30, 40}, recordedTotals(t, target))
	realFile := filepath.Join(project, "template.yaml")
	for _, args := range [][]string{
		{"--input", "template.yaml"},
		{"--input", "."},
		{"--input", linkedFile},
		{"--input", realFile},
		{"--input", link},
	} {
		cmd, _ := preparedHistoryCmd(t, NewCostHistoryViewCmd(), args...)
		got, targetErr := resolveHistoryReadTarget(cmd, dir)
		require.NoError(t, targetErr, args)
		assert.Equal(t, target, got, args)
	}

	page, err := historyWebData(dir, "", nil).historyView(t.Context(), webui.HistoryViewQuery{})
	require.NoError(t, err)
	assert.Contains(t, redacted(t, page), "40")
}

// The chart directory itself is the symbolic link, so resolving only its parent
// would keep the link spelling and split it from the real path.
func TestParserHistoryDirectorySymbolicLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("os.Symlink may require elevation on Windows")
	}
	dir := parserHistoryProject(t, map[string]string{"Chart.yaml": "name: web\n"})
	project, err := os.Getwd()
	require.NoError(t, err)
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(project, link))
	t.Chdir(link)

	detected, _ := preparedHistoryCmd(t, NewCostHistoryViewCmd())
	want, err := resolveHistoryReadTarget(detected, dir)
	require.NoError(t, err)
	for _, args := range [][]string{
		{"--input", "."},
		{"--input", "Chart.yaml"},
		{"--input", link},
		{"--input", project},
	} {
		cmd, _ := preparedHistoryCmd(t, NewCostHistoryViewCmd(), args...)
		got, targetErr := resolveHistoryReadTarget(cmd, dir)
		require.NoError(t, targetErr, args)
		assert.Equal(t, want, got, args)
	}
}

// Several templates are priced together, which is not the first one's total.
//
//nolint:paralleltest // parserHistoryProject changes the working directory and the global config.
func TestParserHistoryOfSeveralTemplates(t *testing.T) {
	dir := parserHistoryProject(t, map[string]string{"a.yaml": historyTestTemplate})
	record := func(monthly float64) {
		cmd, _ := preparedHistoryCmd(t, NewCostHistoryViewCmd())
		recordProjection(t.Context(), cmd, costProjectedParams{inputPath: "."},
			[]engine.CostResult{{ResourceID: "Server", ResourceType: "aws:ec2/instance:Instance", Monthly: monthly}})
	}
	totals := func(args ...string) []float64 {
		cmd, _ := preparedHistoryCmd(t, NewCostHistoryViewCmd(), args...)
		target, err := resolveHistoryReadTarget(cmd, dir)
		require.NoError(t, err)
		return recordedTotals(t, target)
	}
	record(42)
	require.NoError(t, os.WriteFile("b.yaml", []byte(historyTestTemplate), 0o600))
	record(84)
	assert.Equal(t, []float64{84}, totals())
	assert.Equal(t, []float64{42}, totals("--input", "a.yaml"))
}

// Every history command must act on the template --input names, above all prune,
// which deletes.
//
//nolint:paralleltest // parserHistoryProject changes the working directory and the global config.
func TestHistoryCommandsUseTheInputTimeline(t *testing.T) {
	dir := parserHistoryProject(t, map[string]string{
		"main.tf": "terraform {}\n", "template.yaml": historyTestTemplate,
	})
	record, _ := preparedHistoryCmd(t, NewCostHistoryViewCmd())
	for _, monthly := range []float64{7030, 7031} {
		recordProjection(t.Context(), record, costProjectedParams{inputPath: "template.yaml"},
			[]engine.CostResult{{ResourceID: "Template", ResourceType: "aws:ec2/instance:Instance", Monthly: monthly}})
		recordProjection(
			t.Context(),
			record,
			costProjectedParams{},
			[]engine.CostResult{
				{ResourceID: "aws_instance.web", ResourceType: "aws_instance", Monthly: monthly - 2000},
			},
		)
	}

	diff, out := preparedHistoryCmd(t, NewCostHistoryDiffCmd(),
		"--input", "template.yaml", "--from", "v1", "--output", "json")
	require.NoError(t, runDiff(diff, dir))
	assert.Contains(t, out.String(), "Template")
	assert.NotContains(t, out.String(), "aws_instance.web")

	view, out := preparedHistoryCmd(t, NewCostHistoryViewCmd(), "--input", "template.yaml", "--plain")
	require.NoError(t, runView(view, viewDeps{dir: dir}))
	assert.Contains(t, out.String(), "$7,031/mo")
	assert.Contains(t, out.String(), "Template projected cost")
	assert.NotContains(t, out.String(), "5,031")
	assert.NotContains(t, out.String(), "Terraform")

	export, out := preparedHistoryCmd(t, NewCostHistoryExportCmd(),
		"--input", "template.yaml", "--format", "json")
	require.NoError(t, runExport(export, dir))
	assert.Contains(t, out.String(), "7031")

	prune, _ := preparedHistoryCmd(t, NewCostHistoryPruneCmd(), "--input", "template.yaml", "--keep", "1", "--force")
	pruned, err := resolveHistoryReadTarget(prune, dir)
	require.NoError(t, err)
	require.NoError(t, runPrune(prune, dir))
	assert.Equal(t, []float64{7031}, recordedTotals(t, pruned))
	kept, err := resolveHistoryReadTarget(record, dir)
	require.NoError(t, err)
	assert.Equal(t, []float64{5030, 5031}, recordedTotals(t, kept))
}
