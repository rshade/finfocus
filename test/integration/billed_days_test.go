package integration_test

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	bolt "go.etcd.io/bbolt"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
)

const billedDaysFile = "demo@dev.daily.db"

type billedDaysEnv struct {
	*mcpTestEnv

	state string
	from  string
	// to is fixed, so two runs answer the same question.
	to string
}

// newBilledDaysEnv installs a billing plugin and writes a stack whose resources
// have a billed, an estimated, and an unmarked cost, and a billed one with no
// cloud id.
func newBilledDaysEnv(t *testing.T) *billedDaysEnv {
	t.Helper()
	env := &billedDaysEnv{
		mcpTestEnv: newMCPTestEnv(t),
		from:       time.Now().UTC().AddDate(0, 0, -10).Format(time.DateOnly),
		to:         time.Now().UTC().Format(time.DateOnly),
	}
	exe := strings.TrimPrefix(filepath.Base(env.binary), "finfocus")
	plugin := filepath.Join(env.home, "plugins", "billing-fixture", "0.1.0", "finfocus-plugin-billing-fixture"+exe)
	require.NoError(t, os.MkdirAll(filepath.Dir(plugin), 0o755))
	out, err := exec.Command("go", "build", "-o", plugin, "./testdata/billingplugin").CombinedOutput()
	require.NoError(t, err, "build billing plugin: %s", out)

	require.NoError(t, os.WriteFile(
		filepath.Join(env.workDir, "Pulumi.yaml"), []byte("name: demo\nruntime: yaml\n"), 0o600,
	))
	env.state = env.writeState(t, "dev", "billed", "estimated", "unmarked", "")
	return env
}

func billedDaysURN(stack, name string) string {
	return fmt.Sprintf("urn:pulumi:%s::demo::aws:ec2/instance:Instance::%s", stack, name)
}

// writeState writes a stack with one instance for each way of billing. An empty
// one is billed and has no cloud id.
func (e *billedDaysEnv) writeState(t *testing.T, stack string, billing ...string) string {
	t.Helper()
	resources := make([]map[string]any, len(billing))
	for i, kind := range billing {
		name, id := kind, "i-"+kind
		if kind == "" {
			name, id = "no-id", ""
		}
		resources[i] = map[string]any{
			"urn": billedDaysURN(stack, name), "type": "aws:ec2/instance:Instance", "custom": true, "id": id,
			"created": "2024-01-15T00:00:00Z",
			"inputs":  map[string]any{"instanceType": "t3.micro"},
			"outputs": map[string]any{"instanceType": "t3.micro"},
		}
	}
	body, err := json.Marshal(map[string]any{
		"version": 3,
		"deployment": map[string]any{
			"manifest": map[string]any{"time": "2024-01-15T00:00:00Z"}, "resources": resources,
		},
	})
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "state.json")
	require.NoError(t, os.WriteFile(path, body, 0o600))
	return path
}

type billedDaysRun struct {
	stdout, stderr string
	exit           int
}

func (e *billedDaysEnv) run(t *testing.T, historyDir string, args ...string) billedDaysRun {
	t.Helper()
	return e.runWith(t, []string{"FINFOCUS_HISTORY_DIR=" + historyDir}, args...)
}

func (e *billedDaysEnv) runWith(t *testing.T, extra []string, args ...string) billedDaysRun {
	t.Helper()
	cmd := exec.Command(e.binary, args...)
	cmd.Dir = e.workDir
	cmd.Env = append(e.environ(),
		"FINFOCUS_CACHE_ENABLED=false", "FINFOCUS_UPDATE_CHECK=false", "FINFOCUS_LOG_LEVEL=error")
	cmd.Env = append(cmd.Env, extra...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil {
		require.ErrorAs(t, err, &exit)
	}
	return billedDaysRun{stdout: stdout.String(), stderr: stderr.String(), exit: cmd.ProcessState.ExitCode()}
}

func (e *billedDaysEnv) commands() map[string][]string {
	overview := []string{"overview", "--pulumi-state", e.state, "--from", e.from, "--to", e.to, "--plain", "--yes"}
	actual := []string{"cost", "actual", "--pulumi-state", e.state, "--from", e.from, "--to", e.to}
	return map[string][]string{
		"overview table":     append(overview[:len(overview):len(overview)], "--output", "table"),
		"overview json":      append(overview[:len(overview):len(overview)], "--output", "json"),
		"overview ndjson":    append(overview[:len(overview):len(overview)], "--output", "ndjson"),
		"cost actual table":  append(actual[:len(actual):len(actual)], "--output", "table"),
		"cost actual json":   append(actual[:len(actual):len(actual)], "--output", "json"),
		"cost actual ndjson": append(actual[:len(actual):len(actual)], "--output", "ndjson"),
		"cost actual daily":  append(actual[:len(actual):len(actual)], "--group-by", "daily"),
	}
}

// savedBills lists the stored days as "resource day amount provenance".
func savedBills(t *testing.T, path string) []string {
	t.Helper()
	db, err := history.OpenDailyDBRead(path, "demo", "dev")
	require.NoError(t, err)
	defer db.Close()
	points, err := db.Points()
	require.NoError(t, err)
	bills := make([]string, len(points))
	for i, point := range points {
		bills[i] = fmt.Sprintf("%s %s %s %.4f %s", point.ResourceID, point.CloudIdentity,
			point.Day.Format(time.DateOnly), point.Amount, point.Provenance)
	}
	return bills
}

// settledDays is how many whole days a window from e.from has before the cutoff.
func (e *billedDaysEnv) settledDays(t *testing.T) int {
	t.Helper()
	from, err := time.Parse(time.DateOnly, e.from)
	require.NoError(t, err)
	return int(engine.SettledCutoff(time.Now()).Sub(from).Hours() / 24)
}

func (e *billedDaysEnv) requireSettledBills(t *testing.T, historyDir string) {
	t.Helper()
	bills := savedBills(t, filepath.Join(historyDir, billedDaysFile))
	require.Len(t, bills, e.settledDays(t))
	for _, bill := range bills {
		assert.Contains(t, bill, "::billed i-billed ")
		assert.Contains(t, bill, " 12.0000 ")
	}
}

//nolint:paralleltest // runs binaries it has just built, and two subtests write the shared config
func TestBilledDays(t *testing.T) {
	env := newBilledDaysEnv(t)

	t.Run("saved by each command", func(t *testing.T) {
		for name, args := range env.commands() {
			t.Run(name, func(t *testing.T) {
				dir := t.TempDir()
				first := env.run(t, dir, args...)
				require.Zero(t, first.exit, first.stderr)
				assert.NotContains(t, first.stderr, "billed days")
				assert.NotContains(t, first.stderr, "upgraded")
				env.requireSettledBills(t, dir)
				env.run(t, dir, args...)
				env.requireSettledBills(t, dir)
			})
		}
	})

	t.Run("same days as collect-daily", func(t *testing.T) {
		collected, automatic := t.TempDir(), t.TempDir()
		run := env.run(t, collected, "cost", "history", "collect-daily", "--stack", "dev", "--pulumi-state", env.state,
			"--from", env.from, "--to", engine.SettledCutoff(time.Now()).Format(time.DateOnly))
		assert.Equal(t, 1, run.exit, "the billed resource with no cloud id is an error there")
		run = env.run(t, automatic, env.commands()["cost actual json"]...)
		require.Zero(t, run.exit, run.stderr)

		var billed []string
		for _, bill := range savedBills(t, filepath.Join(collected, billedDaysFile)) {
			if strings.HasSuffix(bill, " billed") {
				billed = append(billed, bill)
			}
		}
		assert.Equal(t, billed, savedBills(t, filepath.Join(automatic, billedDaysFile)))
	})

	// A default overview at a month's start covers no settled day of the month
	// before. Either command below can still save those days.
	t.Run("earlier days can be added", func(t *testing.T) {
		start := engine.SettledCutoff(time.Now()).AddDate(0, 0, -3)
		window := []string{"--pulumi-state", env.state,
			"--from", start.AddDate(0, 0, -3).Format(time.DateOnly), "--to", start.Format(time.DateOnly)}
		for name, command := range map[string][]string{
			"collect-daily": {"cost", "history", "collect-daily", "--stack", "dev"},
			"cost actual":   {"cost", "actual"},
		} {
			t.Run(name, func(t *testing.T) {
				dir := t.TempDir()
				path := filepath.Join(dir, billedDaysFile)
				run := env.run(t, dir, "overview", "--pulumi-state", env.state, "--plain", "--yes",
					"--from", start.Format(time.DateOnly))
				require.Zero(t, run.exit, run.stderr)
				before := savedBills(t, path)
				require.Len(t, before, 3)
				run = env.run(t, dir, append(command, window...)...)
				t.Logf("exit %d", run.exit)
				var billed []string
				for _, bill := range savedBills(t, path) {
					if strings.Contains(bill, "::billed ") {
						billed = append(billed, bill)
					}
				}
				require.Len(t, billed, 6)
				assert.Equal(t, before, billed[3:])
				assert.Contains(t, billed[0], start.AddDate(0, 0, -3).Format(time.DateOnly))
			})
		}
	})

	t.Run("a project's own directory", func(t *testing.T) {
		config := filepath.Join(env.workDir, ".finfocus", "config.hujson")
		require.NoError(t, os.MkdirAll(filepath.Dir(config), 0o755))
		defer os.RemoveAll(filepath.Dir(config))
		for setting, want := range map[string]string{
			"bills":      filepath.Join(env.workDir, "bills"),
			"../outside": filepath.Join(env.home, "history"),
		} {
			t.Run(setting, func(t *testing.T) {
				require.NoError(t, os.WriteFile(config,
					fmt.Appendf(nil, `{"cost":{"history":{"directory":%q}}}`, setting), 0o600))
				run := env.runWith(t, nil, env.commands()["cost actual json"]...)
				require.Zero(t, run.exit, run.stderr)
				env.requireSettledBills(t, want)
				assert.NoDirExists(t, filepath.Join(env.workDir, "..", "outside"))
			})
		}
	})

	t.Run("retention", func(t *testing.T) { testBilledDaysRetention(t, env) })

	t.Run("a store that cannot be used changes no result", func(t *testing.T) { testUnusableStores(t, env) })
	t.Run("an older file", func(t *testing.T) { testOlderFile(t, env) })
	t.Run("nothing to save", func(t *testing.T) { testNothingToSave(t, env) })
	t.Run("terraform", func(t *testing.T) { testBilledDaysTerraform(t, env) })
	t.Run("two processes", func(t *testing.T) { testTwoProcesses(t, env) })
	t.Run("mcp", func(t *testing.T) { testBilledDaysMCP(t, env) })
	t.Run("a failing budget keeps its exit code", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(
			filepath.Join(env.home, "config.hujson"),
			[]byte(
				`{"cost":{"budgets":{"global":{"amount":1,"currency":"USD","alerts":[{"threshold":50,"type":"actual"}]}}}}`,
			),
			0o600,
		))
		defer os.Remove(filepath.Join(env.home, "config.hujson"))
		run := env.run(t, dir, append(env.commands()["cost actual json"],
			"--exit-on-threshold", "--exit-code", "7")...)
		assert.Equal(t, 7, run.exit, run.stderr)
		assert.GreaterOrEqual(t, len(savedBills(t, filepath.Join(dir, billedDaysFile))), env.settledDays(t),
			"the budget's own query can cover more days")
	})
}

// A cloned project must not be able to delete bills from the user's own file,
// because the provider can't return them any more.
func testBilledDaysRetention(t *testing.T, env *billedDaysEnv) {
	const keepOneDay = `"retention":{"auto_prune":true,"max_age_days":1}`
	global := filepath.Join(env.home, "config.hujson")
	project := filepath.Join(env.workDir, ".finfocus", "config.hujson")
	globalFile := filepath.Join(env.home, "history", billedDaysFile)
	projectFile := filepath.Join(env.workDir, "bills", billedDaysFile)
	tests := []struct {
		name            string
		global, project string
		file            string
		oldBillKept     bool
		warns           bool
	}{
		{name: "project setting, user's file", project: keepOneDay, file: globalFile, oldBillKept: true, warns: true},
		{
			name: "project setting, project's file", project: `"directory":"bills",` + keepOneDay, file: projectFile,
		},
		{
			name: "project setting that names the user's directory", file: globalFile, oldBillKept: true, warns: true,
			project: fmt.Sprintf(`"directory":%q,`, filepath.Dir(globalFile)) + keepOneDay,
		},
		{name: "user's setting", global: keepOneDay, file: globalFile},
		{
			name: "user's setting, project that sets other cost keys", global: keepOneDay,
			project: `"retention_days":30`, file: globalFile, warns: true,
		},
	}
	for _, tc := range tests {
		for command, args := range map[string][]string{
			"cost actual": env.commands()["cost actual json"], "overview": env.commands()["overview json"],
		} {
			t.Run(tc.name+"/"+command, func(t *testing.T) {
				for path, history := range map[string]string{global: tc.global, project: tc.project} {
					if history == "" {
						continue
					}
					require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
					require.NoError(
						t,
						os.WriteFile(path, fmt.Appendf(nil, `{"cost":{"history":{%s}}}`, history), 0o600),
					)
				}
				defer os.Remove(global)
				defer os.RemoveAll(filepath.Dir(project))
				require.NoError(t, os.RemoveAll(filepath.Dir(tc.file)))
				require.NoError(t, os.MkdirAll(filepath.Dir(tc.file), 0o755))
				defer os.RemoveAll(filepath.Dir(tc.file))
				writeVersion1(t, tc.file)

				run := env.runWith(t, []string{"FINFOCUS_LOG_LEVEL=info"}, args...)
				require.Zero(t, run.exit, run.stderr)
				old := slices.ContainsFunc(savedBills(t, tc.file), func(bill string) bool {
					return strings.Contains(bill, " 2026-01-05 ")
				})
				assert.Equal(t, tc.oldBillKept, old)
				log := env.takeLog(t) + run.stderr
				assert.Equal(t, tc.warns, strings.Contains(log, "cost.history.retention"), log)
				assert.Equal(t, !tc.oldBillKept, strings.Contains(log, "removed billed days past the age limit"), log)
			})
		}
	}
}

// takeLog returns what the last run wrote to the log file, and clears it.
func (e *billedDaysEnv) takeLog(t *testing.T) string {
	t.Helper()
	path := filepath.Join(e.home, "logs", "finfocus.log")
	body, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	require.NoError(t, err)
	require.NoError(t, os.Remove(path))
	return string(body)
}

func testUnusableStores(t *testing.T, env *billedDaysEnv) {
	seed := t.TempDir()
	run := env.run(t, seed, env.commands()["cost actual json"]...)
	require.Zero(t, run.exit, run.stderr)
	stored, err := os.ReadFile(filepath.Join(seed, billedDaysFile))
	require.NoError(t, err)

	states := map[string]struct {
		prepare func(t *testing.T, dir, path string)
		warning string
	}{
		"locked": {
			prepare: func(t *testing.T, _, path string) {
				require.NoError(t, os.WriteFile(path, stored, 0o600))
				db, openErr := bolt.Open(path, 0o600, nil)
				require.NoError(t, openErr)
				t.Cleanup(func() { _ = db.Close() })
			},
			warning: "another process is using the file",
		},
		"read-only file": {
			prepare: func(t *testing.T, _, path string) {
				require.NoError(t, os.WriteFile(path, stored, 0o400))
			},
			warning: "permission denied",
		},
		"damaged": {
			prepare: func(t *testing.T, _, path string) {
				require.NoError(t, os.WriteFile(path, stored[:len(stored)/2], 0o600))
			},
			warning: "damaged",
		},
		"text file": {
			prepare: func(t *testing.T, _, path string) {
				require.NoError(t, os.WriteFile(path, []byte("not a database\n"), 0o600))
			},
			warning: "invalid database",
		},
	}
	if runtime.GOOS != "windows" {
		states["read-only directory"] = struct {
			prepare func(t *testing.T, dir, path string)
			warning string
		}{
			prepare: func(t *testing.T, dir, _ string) {
				require.NoError(t, os.Chmod(dir, 0o500))
				t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
			},
			warning: "permission denied",
		}
	}
	for command, args := range env.commands() {
		healthy := env.run(t, t.TempDir(), args...)
		for state, tc := range states {
			t.Run(command+"/"+state, func(t *testing.T) {
				if os.Geteuid() == 0 && strings.HasPrefix(state, "read-only") {
					t.Skip("root ignores file modes")
				}
				dir := t.TempDir()
				path := filepath.Join(dir, billedDaysFile)
				tc.prepare(t, dir, path)
				before, _ := os.ReadFile(path)
				got := env.run(t, dir, args...)
				after, _ := os.ReadFile(path)
				assert.Equal(t, withoutTimes(healthy.stdout), withoutTimes(got.stdout))
				assert.Equal(t, healthy.exit, got.exit)
				assert.Equal(t, before, after, "the file is left as it was")
				assert.Equal(t, 1, strings.Count(got.stderr, "billed days were not saved"), got.stderr)
				assert.Contains(t, got.stderr, tc.warning)
				assert.Equal(t, 1, strings.Count(got.stderr, billedDaysFile), got.stderr)
			})
		}
	}
}

// withoutTimes drops what changes from one run to the next: times and durations.
func withoutTimes(stdout string) string {
	var kept []string
	for line := range strings.Lines(stdout) {
		if strings.Contains(line, "generatedAt") || strings.Contains(line, "timestamp") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "")
}

func testOlderFile(t *testing.T, env *billedDaysEnv) {
	args := env.commands()["overview json"]
	dir := t.TempDir()
	path := filepath.Join(dir, billedDaysFile)
	writeVersion1(t, path)
	run := env.run(t, dir, args...)
	require.Zero(t, run.exit, run.stderr)
	assert.Equal(t, 1, strings.Count(run.stderr, "FinFocus v0.5.19 and earlier can't read it"), run.stderr)
	assert.NotContains(t, run.stderr, "Warning")
	assert.Len(t, savedBills(t, path), env.settledDays(t)+1, "the older day is kept")
	run = env.run(t, dir, args...)
	assert.NotContains(t, run.stderr, "v0.5.19")

	if os.Geteuid() == 0 {
		return
	}
	dir = t.TempDir()
	path = filepath.Join(dir, billedDaysFile)
	writeVersion1(t, path)
	require.NoError(t, os.Chmod(path, 0o400))
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	run = env.run(t, dir, args...)
	require.Zero(t, run.exit, run.stderr)
	assert.NotContains(t, run.stderr, "v0.5.19", "a file that was not upgraded has no notice")
	assert.Contains(t, run.stderr, "billed days were not saved")
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, before, after)
}

// writeVersion1 writes a file as FinFocus v0.5.19 did, with one stored day.
func writeVersion1(t *testing.T, path string) {
	t.Helper()
	db, err := bolt.Open(path, 0o600, nil)
	require.NoError(t, err)
	require.NoError(t, db.Update(func(tx *bolt.Tx) error {
		meta, metaErr := tx.CreateBucket([]byte("meta"))
		points, pointsErr := tx.CreateBucket([]byte("daily_points"))
		return errors.Join(metaErr, pointsErr,
			meta.Put([]byte("daily_schema"), binary.BigEndian.AppendUint64(nil, 1)),
			meta.Put([]byte("project"), []byte("demo")),
			meta.Put([]byte("stack"), []byte("dev")),
			points.Put([]byte(billedDaysURN("dev", "gone")+"\x002026-01-05\x00USD"),
				[]byte(`{"amount":3,"written_at":"2026-01-08T00:00:00Z","provenance":"billed"}`)),
		)
	}))
	require.NoError(t, db.Close())
}

func testNothingToSave(t *testing.T, env *billedDaysEnv) {
	actual := env.commands()["cost actual json"]
	overview := env.commands()["overview json"]
	noBills := env.writeState(t, "dev", "estimated", "unmarked", "")
	otherStack := env.writeState(t, "prod", "billed")
	configured := []byte(`{"cost":{"history":{"enabled":false}}}`)
	recent := []string{"cost", "actual", "--pulumi-state", env.state, "--from", time.Now().UTC().Format(time.DateOnly)}

	tests := map[string]struct {
		args   []string
		extra  []string
		config []byte
	}{
		"disabled by environment":   {args: actual, extra: []string{"FINFOCUS_HISTORY_ENABLED=false"}},
		"disabled by configuration": {args: overview, config: configured},
		"dry run":                   {args: append(actual[:len(actual):len(actual)], "--dry-run")},
		"dry run of overview":       {args: append(overview[:len(overview):len(overview)], "--dry-run")},
		"no billed day":             {args: []string{"cost", "actual", "--pulumi-state", noBills, "--from", env.from}},
		"no settled day":            {args: recent},
		"another stack": {
			args: []string{
				"overview",
				"--pulumi-state",
				otherStack,
				"--stack",
				"dev",
				"--from",
				env.from,
				"--plain",
				"--yes",
			},
		},
		"another stack in cost actual": {args: append(actual[:len(actual):len(actual)], "--stack", "prod")},
		"cost anomalies": {
			args: []string{"cost", "anomalies", "--pulumi-state", env.state, "--from", env.from},
		},
		"asset export": {args: []string{"asset", "export", "--pulumi-state", env.state}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if tc.config != nil {
				path := filepath.Join(env.home, "config.hujson")
				require.NoError(t, os.WriteFile(path, tc.config, 0o600))
				defer os.Remove(path)
			}
			dir := filepath.Join(t.TempDir(), "history")
			run := env.runWith(t, append(tc.extra, "FINFOCUS_HISTORY_DIR="+dir), tc.args...)
			t.Logf("exit %d\n%s", run.exit, run.stderr)
			matches, err := filepath.Glob(filepath.Join(dir, "*.daily.db"))
			require.NoError(t, err)
			assert.Empty(t, matches)
			assert.NotContains(t, run.stderr, "billed days")
			if strings.HasPrefix(name, "disabled") {
				assert.NoDirExists(t, dir)
			}
		})
	}
}

// A Terraform state does not name its root, so its days belong to the root in
// the working directory only when the state is there.
func testBilledDaysTerraform(t *testing.T, env *billedDaysEnv) {
	const state = `{"version":4,"terraform_version":"1.12.6","serial":1,"lineage":"a","outputs":{},"resources":[{
		"mode":"managed","type":"aws_instance","name":"web",
		"provider":"provider[\"registry.opentofu.org/hashicorp/aws\"]",
		"instances":[{"schema_version":1,"attributes":{"id":"i-billed","instance_type":"t3.micro",
		"arn":"arn:aws:ec2:us-east-1:123456789012:instance/i-billed"}}]}]}`
	root, elsewhere := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "main.tf"), []byte("terraform {}\n"), 0o600))
	for _, dir := range []string{root, elsewhere} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "terraform.tfstate"), []byte(state), 0o600))
	}
	inRoot := *env.mcpTestEnv
	inRoot.workDir = root
	terraform := &billedDaysEnv{mcpTestEnv: &inRoot}
	for name, command := range map[string][]string{
		"overview":    {"overview", "--plain", "--yes"},
		"cost actual": {"cost", "actual"},
	} {
		for from, saved := range map[string]int{root: 1, elsewhere: 0} {
			t.Run(fmt.Sprintf("%s saves %d", name, saved), func(t *testing.T) {
				dir := t.TempDir()
				input := []string{
					"--from", env.from, "--to", env.to, "--terraform-state", filepath.Join(from, "terraform.tfstate"),
				}
				run := terraform.run(t, dir, slices.Concat(command, input)...)
				require.Zero(t, run.exit, run.stderr)
				files, err := filepath.Glob(filepath.Join(dir, "*.daily.db"))
				require.NoError(t, err)
				assert.Len(t, files, saved, run.stderr)
			})
		}
	}
}

func testTwoProcesses(t *testing.T, env *billedDaysEnv) {
	t.Run("new file", func(t *testing.T) {
		for range 5 {
			path := filepath.Join(t.TempDir(), billedDaysFile)
			env.runTwice(t, path)
			assert.Len(t, savedBills(t, path), env.settledDays(t))
		}
	})
	t.Run("older file", func(t *testing.T) {
		for range 5 {
			path := filepath.Join(t.TempDir(), billedDaysFile)
			writeVersion1(t, path)
			assert.Equal(t, 1, env.runTwice(t, path), "one process reports the upgrade")
			assert.Len(t, savedBills(t, path), env.settledDays(t)+1)
		}
	})
}

// runTwice runs one command in two processes at once and returns how many
// upgrade notices they printed. At least one of them must save.
func (e *billedDaysEnv) runTwice(t *testing.T, path string) int {
	t.Helper()
	args := e.commands()["cost actual json"]
	var runs [2]billedDaysRun
	var wait sync.WaitGroup
	for i := range runs {
		wait.Go(func() { runs[i] = e.run(t, filepath.Dir(path), args...) })
	}
	wait.Wait()
	notices, unsaved := 0, 0
	for _, run := range runs {
		require.Zero(t, run.exit, run.stderr)
		notices += strings.Count(run.stderr, "v0.5.19")
		unsaved += strings.Count(run.stderr, "billed days were not saved")
	}
	assert.Less(t, unsaved, len(runs))
	return notices
}

func testBilledDaysMCP(t *testing.T, env *billedDaysEnv) {
	args := map[string]any{"pulumi-state": env.state, "from": env.from, "to": env.to}
	call := func(dir string) (string, string) {
		t.Setenv("FINFOCUS_HISTORY_DIR", dir)
		t.Setenv("FINFOCUS_CACHE_ENABLED", "false")
		session := startMCPSession(t, env.mcpTestEnv, "mcp-server")
		result := session.callTool("finfocus-cost-actual", args)
		require.False(t, result.isError, result.text)
		return result.text, session.close()
	}
	healthy := t.TempDir()
	text, stderr := call(healthy)
	assert.NotContains(t, stderr, "billed days were not saved")
	env.requireSettledBills(t, healthy)

	damaged := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(damaged, billedDaysFile), []byte("not a database\n"), 0o600))
	damagedText, stderr := call(damaged)
	assert.Equal(t, withoutTimes(text), withoutTimes(damagedText))
	assert.NotContains(t, damagedText, "not saved")
	assert.Equal(t, 1, strings.Count(stderr, "billed days were not saved"), stderr)
}
