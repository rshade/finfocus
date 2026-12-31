package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
)

// Not parallel: sets the environment, the working directory, and the config.
func TestHistoryRetentionFollowsTheDirectoryTier(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("PULUMI_HOME", "")
	t.Setenv("FINFOCUS_PROJECT_DIR", "")
	t.Setenv(config.HistoryEnvDir, "")
	t.Setenv(config.HistoryEnvRetentionDays, "")

	const globalDays = `{"cost":{"history":{"retention_days":365}}}`
	tests := []struct {
		name         string
		global       string
		project      func(home, root string) string
		historyEnv   func(home, root string) string
		retentionEnv string
		store        func(home, root string) string
		wantDays     int
		wantWarns    int
		symlink      bool
	}{
		{
			name:     "budget only keeps the global limit",
			global:   globalDays,
			project:  func(_, _ string) string { return `{"cost":{"budgets":{"global":{"amount":10,"currency":"USD"}}}}` },
			store:    globalHistoryDir,
			wantDays: 365,
		},
		{
			name:      "project retention_days is ignored in the global directory",
			global:    globalDays,
			project:   func(_, _ string) string { return `{"cost":{"history":{"retention_days":1}}}` },
			store:     globalHistoryDir,
			wantDays:  365,
			wantWarns: 1,
		},
		{
			name:   "an absolute path to the global directory is ignored",
			global: globalDays,
			project: func(home, _ string) string {
				return fmt.Sprintf(
					`{"cost":{"history":{"directory":%q,"retention_days":1}}}`,
					globalHistoryDir(home, ""),
				)
			},
			store:     globalHistoryDir,
			wantDays:  365,
			wantWarns: 1,
		},
		{
			name:   "FINFOCUS_HISTORY_DIR inside the project is ignored",
			global: globalDays,
			project: func(_, _ string) string {
				return `{"cost":{"history":{"retention_days":1}}}`
			},
			historyEnv: func(_, root string) string { return filepath.Join(root, "envhist") },
			store:      func(_, root string) string { return filepath.Join(root, "envhist") },
			wantDays:   365,
			wantWarns:  1,
		},
		{
			name:     "a directory the project set inside the project uses the project limit",
			global:   globalDays,
			project:  func(_, _ string) string { return `{"cost":{"history":{"directory":"hist","retention_days":1}}}` },
			store:    func(_, root string) string { return filepath.Join(root, "hist") },
			wantDays: 1,
		},
		{
			name:     "no project file uses the global limit",
			global:   globalDays,
			store:    globalHistoryDir,
			wantDays: 365,
		},
		{
			name:         "the environment variable beats both files",
			global:       globalDays,
			project:      func(_, _ string) string { return `{"cost":{"history":{"directory":"hist","retention_days":1}}}` },
			retentionEnv: "10",
			store:        func(_, root string) string { return filepath.Join(root, "hist") },
			wantDays:     10,
		},
		{
			name:         "a valid environment variable suppresses the retention_days warning",
			global:       globalDays,
			project:      func(_, _ string) string { return `{"cost":{"history":{"retention_days":1}}}` },
			retentionEnv: "10",
			store:        globalHistoryDir,
			wantDays:     10,
		},
		{
			name:      "a symlink database keeps the global limit for cleanup and import",
			global:    globalDays,
			project:   func(_, _ string) string { return `{"cost":{"history":{"directory":"hist","retention_days":1}}}` },
			store:     globalHistoryDir,
			wantDays:  365,
			wantWarns: 1,
			symlink:   true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.symlink && runtime.GOOS == goosWindows {
				t.Skip("creating symlinks needs elevated privileges on Windows")
			}
			home, root := t.TempDir(), t.TempDir()
			t.Setenv("FINFOCUS_HOME", home)
			t.Setenv("PULUMI_HOME", "")
			t.Setenv("FINFOCUS_PROJECT_DIR", "")
			t.Setenv(config.HistoryEnvDir, "")
			t.Setenv(config.HistoryEnvRetentionDays, tc.retentionEnv)
			t.Chdir(root)
			if tc.historyEnv != nil {
				t.Setenv(config.HistoryEnvDir, tc.historyEnv(home, root))
			}
			body := ""
			if tc.project != nil {
				body = tc.project(home, root)
			}
			cfg, projectDir := writeRetentionTiers(t, home, root, tc.global, body)
			outside := filepath.Join(t.TempDir(), "outside.db")
			if tc.symlink {
				require.NoError(t, os.MkdirAll(filepath.Join(root, "hist"), 0o750))
				require.NoError(t, os.Symlink(outside, filepath.Join(root, "hist", "history.db")))
			}
			dir := tc.store(home, root)
			seedObservations(t, dir)

			var logs bytes.Buffer
			logger := zerolog.New(&logs).Level(zerolog.WarnLevel)
			ctx := logger.WithContext(context.Background())
			store, cleanup, err := initHistoryFromConfigWithError(ctx, cfg, projectDir)
			require.NoError(t, err)
			t.Cleanup(cleanup)
			require.NotNil(t, store)

			got := observationURNs(t, store)
			assert.ElementsMatch(t, keptObservationURNs(tc.wantDays), got)
			assert.Equal(t, tc.wantWarns, bytes.Count(logs.Bytes(), []byte("cost.history.retention_days")))
			if tc.wantWarns > 0 {
				assert.Contains(t, logs.String(), ignoredProjectRetentionMsg)
				assert.NotContains(t, logs.String(), ":1")
			}
			cmd := &cobra.Command{}
			cmd.SetContext(ctx)
			_, req, err := cloudHistoryRequest(cmd, cfg, nil, time.Now(), time.Now())
			require.NoError(t, err)
			assert.Equal(t, tc.wantDays, req.RetentionDays)
			assert.Equal(t, tc.wantDays, resolvedHistoryRetention(ctx, cfg, projectDir, cfg.Cost.History.Directory))
			if tc.symlink {
				_, statErr := os.Stat(outside)
				assert.ErrorIs(t, statErr, os.ErrNotExist)
			}
		})
	}
}

func TestIgnoredCostHistoryRetentionNamesOnlyChangedKeys(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("PULUMI_HOME", "")
	t.Setenv("FINFOCUS_PROJECT_DIR", "")
	t.Setenv(config.HistoryEnvDir, "")
	t.Setenv(config.HistoryEnvRetentionDays, "")

	t.Run("max_snapshots only", func(t *testing.T) {
		home, root := t.TempDir(), t.TempDir()
		t.Setenv("FINFOCUS_HOME", home)
		t.Chdir(root)
		cfg, _ := writeRetentionTiers(t, home, root,
			`{"cost":{"history":{}}}`,
			`{"cost":{"history":{"retention":{"max_snapshots":4}}}}`,
		)
		log := loggedRetentionWarning(t, cfg, globalHistoryDir(home, root))
		assert.Contains(t, log, "cost.history.retention.max_snapshots")
		assert.NotContains(t, log, "auto_prune")
		assert.NotContains(t, log, "max_age_days")
		assert.NotContains(t, log, "4")
	})
	t.Run("auto_prune only", func(t *testing.T) {
		home, root := t.TempDir(), t.TempDir()
		t.Setenv("FINFOCUS_HOME", home)
		t.Chdir(root)
		cfg, _ := writeRetentionTiers(t, home, root,
			`{"cost":{"history":{"retention":{"max_age_days":30}}}}`,
			`{"cost":{"history":{"retention":{"auto_prune":true}}}}`,
		)
		log := loggedRetentionWarning(t, cfg, globalHistoryDir(home, root))
		assert.Contains(t, log, "cost.history.retention.auto_prune")
		assert.NotContains(t, log, "max_age_days")
		assert.NotContains(t, log, "max_snapshots")
		assert.NotContains(t, log, "30")
	})
	t.Run("explicit false and zero", func(t *testing.T) {
		home, root := t.TempDir(), t.TempDir()
		t.Setenv("FINFOCUS_HOME", home)
		t.Chdir(root)
		cfg, _ := writeRetentionTiers(t, home, root,
			`{"cost":{"history":{"retention":{"auto_prune":true,"max_age_days":30}}}}`,
			`{"cost":{"history":{"retention":{"auto_prune":false,"max_age_days":0}}}}`,
		)
		log := loggedRetentionWarning(t, cfg, globalHistoryDir(home, root))
		assert.Contains(t, log, "cost.history.retention.auto_prune")
		assert.Contains(t, log, "cost.history.retention.max_age_days")
		assert.NotContains(t, log, "max_snapshots")
		assert.NotContains(t, log, "false")
		assert.NotContains(t, log, "30")
	})
}

// Not parallel: sets the environment, the working directory, and the config.
func TestHistoryRetentionWhenTheProjectDirectoryCannotBeCreated(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can create a child of a mode 0555 directory")
	}
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("PULUMI_HOME", "")
	t.Setenv("FINFOCUS_PROJECT_DIR", "")
	t.Setenv(config.HistoryEnvDir, "")
	t.Setenv(config.HistoryEnvRetentionDays, "")

	home, root := t.TempDir(), t.TempDir()
	t.Setenv("FINFOCUS_HOME", home)
	t.Chdir(root)
	cfg, projectDir := writeRetentionTiers(t, home, root,
		`{"cost":{"history":{"retention_days":365}}}`,
		`{"cost":{"history":{"directory":"hist","retention_days":1}}}`,
	)
	seedObservations(t, globalHistoryDir(home, root))
	require.NoError(t, os.Chmod(root, 0o555))
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })
	if err := os.Mkdir(filepath.Join(root, "probe-write"), 0o750); err == nil {
		_ = os.Remove(filepath.Join(root, "probe-write"))
		t.Skip("this platform still creates a child of a mode 0555 directory")
	}

	var logs bytes.Buffer
	logger := zerolog.New(&logs).Level(zerolog.WarnLevel)
	ctx := logger.WithContext(context.Background())
	store, cleanup, err := initHistoryFromConfigWithError(ctx, cfg, projectDir)
	require.NoError(t, err)
	t.Cleanup(cleanup)
	require.NotNil(t, store)

	assert.ElementsMatch(t, keptObservationURNs(365), observationURNs(t, store))
	assert.Equal(t, 1, bytes.Count(logs.Bytes(), []byte("cost.history.retention_days")))
	assert.NotContains(t, logs.String(), ":1")

	cmd := &cobra.Command{}
	cmd.SetContext(ctx)
	_, req, err := cloudHistoryRequest(cmd, cfg, nil, time.Now(), time.Now())
	require.NoError(t, err)
	assert.Equal(t, 365, req.RetentionDays)
	assert.Equal(t, 365, resolvedHistoryRetention(ctx, cfg, projectDir, cfg.Cost.History.Directory))
	_, statErr := os.Stat(filepath.Join(root, "hist"))
	assert.ErrorIs(t, statErr, os.ErrNotExist)
}

// Not parallel: sets the environment, the working directory, and the config.
func TestHistoryRetentionWhenTheProjectDirectoryIsADanglingSymlink(t *testing.T) {
	if runtime.GOOS == goosWindows {
		t.Skip("creating symlinks needs elevated privileges on Windows")
	}
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("PULUMI_HOME", "")
	t.Setenv("FINFOCUS_PROJECT_DIR", "")
	t.Setenv(config.HistoryEnvDir, "")
	t.Setenv(config.HistoryEnvRetentionDays, "")

	for _, directory := range []string{"hist", "hist/"} {
		t.Run(directory, func(t *testing.T) {
			home, root := t.TempDir(), t.TempDir()
			t.Setenv("FINFOCUS_HOME", home)
			t.Chdir(root)
			cfg, projectDir := writeRetentionTiers(t, home, root,
				`{"cost":{"history":{"retention_days":365}}}`,
				fmt.Sprintf(
					`{"cost":{"history":{"directory":%q,"retention_days":1}}}`,
					directory,
				),
			)
			link := filepath.Join(root, "hist")
			target := filepath.Join(root, "missing-target")
			require.NoError(t, os.Symlink(target, link))
			seedObservations(t, globalHistoryDir(home, root))

			var logs bytes.Buffer
			logger := zerolog.New(&logs).Level(zerolog.WarnLevel)
			ctx := logger.WithContext(context.Background())
			store, cleanup, err := initHistoryFromConfigWithError(ctx, cfg, projectDir)
			require.NoError(t, err)
			t.Cleanup(cleanup)
			require.NotNil(t, store)

			assert.ElementsMatch(t, keptObservationURNs(365), observationURNs(t, store))
			assert.Equal(t, 1, bytes.Count(logs.Bytes(), []byte("cost.history.retention_days")))
			assert.NotContains(t, logs.String(), ":1")

			cmd := &cobra.Command{}
			cmd.SetContext(ctx)
			_, req, err := cloudHistoryRequest(cmd, cfg, nil, time.Now(), time.Now())
			require.NoError(t, err)
			assert.Equal(t, 365, req.RetentionDays)
			assert.Equal(t, 365, resolvedHistoryRetention(ctx, cfg, projectDir, cfg.Cost.History.Directory))

			info, statErr := os.Lstat(link)
			require.NoError(t, statErr)
			assert.NotZero(t, info.Mode()&os.ModeSymlink)
			_, statErr = os.Stat(target)
			assert.ErrorIs(t, statErr, os.ErrNotExist)
		})
	}
}

// Not parallel: sets the environment, the working directory, and the config.
func TestHistoryRetentionForAMissingProjectDirectory(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("PULUMI_HOME", "")
	t.Setenv("FINFOCUS_PROJECT_DIR", "")
	t.Setenv(config.HistoryEnvDir, "")
	t.Setenv(config.HistoryEnvRetentionDays, "")

	home, root := t.TempDir(), t.TempDir()
	t.Setenv("FINFOCUS_HOME", home)
	t.Chdir(root)
	cfg, projectDir := writeRetentionTiers(t, home, root,
		`{"cost":{"history":{"retention_days":365}}}`,
		`{"cost":{"history":{"directory":"nested/hist","retention_days":1}}}`,
	)
	dir := filepath.Join(root, "nested", "hist")

	var logs bytes.Buffer
	logger := zerolog.New(&logs).Level(zerolog.WarnLevel)
	ctx := logger.WithContext(context.Background())
	assert.Equal(t, 1, resolvedHistoryRetention(ctx, cfg, projectDir, cfg.Cost.History.Directory))
	cmd := &cobra.Command{}
	cmd.SetContext(ctx)
	_, req, err := cloudHistoryRequest(cmd, cfg, nil, time.Now(), time.Now())
	require.NoError(t, err)
	assert.Equal(t, 1, req.RetentionDays)
	_, statErr := os.Lstat(filepath.Join(root, "nested"))
	require.ErrorIs(t, statErr, os.ErrNotExist)
	assert.NotContains(t, logs.String(), ignoredProjectRetentionMsg)

	store, cleanup, err := initHistoryFromConfigWithError(ctx, cfg, projectDir)
	require.NoError(t, err)
	t.Cleanup(cleanup)
	require.NotNil(t, store)
	info, statErr := os.Stat(dir)
	require.NoError(t, statErr)
	assert.True(t, info.IsDir())
}

// Not parallel: sets the environment, the working directory, and the config.
func TestHistoryRetentionWhenTheProjectDirectorySymlinkNamesADirectory(t *testing.T) {
	if runtime.GOOS == goosWindows {
		t.Skip("creating symlinks needs elevated privileges on Windows")
	}
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("PULUMI_HOME", "")
	t.Setenv("FINFOCUS_PROJECT_DIR", "")
	t.Setenv(config.HistoryEnvDir, "")
	t.Setenv(config.HistoryEnvRetentionDays, "")

	home, root := t.TempDir(), t.TempDir()
	t.Setenv("FINFOCUS_HOME", home)
	t.Chdir(root)
	cfg, projectDir := writeRetentionTiers(t, home, root,
		`{"cost":{"history":{"retention_days":365}}}`,
		`{"cost":{"history":{"directory":"hist","retention_days":1}}}`,
	)
	realDir := filepath.Join(root, "real-hist")
	require.NoError(t, os.MkdirAll(realDir, 0o750))
	require.NoError(t, os.Symlink(realDir, filepath.Join(root, "hist")))
	seedObservations(t, filepath.Join(root, "hist"))

	var logs bytes.Buffer
	logger := zerolog.New(&logs).Level(zerolog.WarnLevel)
	ctx := logger.WithContext(context.Background())
	store, cleanup, err := initHistoryFromConfigWithError(ctx, cfg, projectDir)
	require.NoError(t, err)
	t.Cleanup(cleanup)
	require.NotNil(t, store)

	assert.ElementsMatch(t, keptObservationURNs(1), observationURNs(t, store))
	assert.NotContains(t, logs.String(), "cost.history.retention_days")

	cmd := &cobra.Command{}
	cmd.SetContext(ctx)
	_, req, err := cloudHistoryRequest(cmd, cfg, nil, time.Now(), time.Now())
	require.NoError(t, err)
	assert.Equal(t, 1, req.RetentionDays)
}

// Not parallel: sets the environment, the working directory, and the config.
func TestMonthToDateImportUsesGlobalRetention(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("PULUMI_HOME", "")
	t.Setenv("FINFOCUS_PROJECT_DIR", "")
	t.Setenv(config.HistoryEnvDir, "")
	t.Setenv(config.HistoryEnvRetentionDays, "")

	home, root := t.TempDir(), t.TempDir()
	t.Setenv("FINFOCUS_HOME", home)
	t.Chdir(root)
	writeRetentionTiers(t, home, root,
		`{"cost":{"history":{"retention_days":365}}}`,
		`{"cost":{"budgets":{"global":{"amount":10,"currency":"USD"}},"history":{"retention_days":1}}}`,
	)
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	from := now.AddDate(0, 0, -1)

	gotFrom, gotTo := monthToDateImportWindow(context.Background(), from, now, now)

	monthStart := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	assert.True(t, gotFrom.Equal(monthStart), "from %s", gotFrom)
	assert.True(t, gotTo.Equal(now), "to %s", gotTo)
}

func TestCostHistoryRetentionNilConfig(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	assert.Equal(t, config.CostHistoryRetention{}, costHistoryRetention(context.Background(), nil, "hist"))
}

// Not parallel: sets the history environment.
func TestInvalidRetentionEnvIsQuietWhenHistoryIsDisabled(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv(config.HistoryEnvRetentionDays, "0")
	t.Setenv(config.HistoryEnvEnabled, "false")
	cfg := config.New()
	days := 17
	cfg.Cost.History.RetentionDays = &days

	var logs bytes.Buffer
	logger := zerolog.New(&logs).Level(zerolog.WarnLevel)
	got := resolvedHistoryRetention(logger.WithContext(context.Background()), cfg, "", "")
	assert.Equal(t, 17, got)
	assert.NotContains(t, logs.String(), "invalid history retention")

	t.Setenv(config.HistoryEnvEnabled, "")
	got = resolvedHistoryRetention(logger.WithContext(context.Background()), cfg, "", "")
	assert.Equal(t, 17, got)
	assert.Contains(t, logs.String(), "invalid history retention")
	assert.NotContains(t, logs.String(), "0")
}

// Not parallel: sets the environment, the working directory, and the config.
func TestCollectRetentionFollowsTheDirectoryTier(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("PULUMI_HOME", "")
	t.Setenv("FINFOCUS_PROJECT_DIR", "")
	t.Setenv(config.HistoryEnvDir, "")
	t.Setenv(config.HistoryEnvRetentionDays, "")

	const projectPrune = `{"cost":{"history":{"retention":{"auto_prune":true,"max_snapshots":1,"max_age_days":1}}}}`
	t.Run("project limits do not prune the global directory", func(t *testing.T) {
		home, root := t.TempDir(), t.TempDir()
		t.Setenv("FINFOCUS_HOME", home)
		t.Chdir(root)
		cfg, _ := writeRetentionTiers(t, home, root, `{"cost":{"history":{"retention_days":365}}}`, projectPrune)
		stdout, snaps := collectTwoVersions(t, cfg, globalHistoryDir(home, root))
		assert.Len(t, snaps, 2)
		assert.NotContains(t, stdout, "Pruned")
	})
	t.Run("project limits prune a directory the project set", func(t *testing.T) {
		home, root := t.TempDir(), t.TempDir()
		t.Setenv("FINFOCUS_HOME", home)
		t.Chdir(root)
		cfg, _ := writeRetentionTiers(t, home, root, `{"cost":{"history":{}}}`,
			`{"cost":{"history":{"directory":"hist","retention":{"auto_prune":true,"max_snapshots":1}}}}`)
		_, snaps := collectTwoVersions(t, cfg, "hist")
		require.Len(t, snaps, 1)
		assert.Equal(t, 2, snaps[0].Version)
	})
	t.Run("global limits still prune the global directory", func(t *testing.T) {
		home, root := t.TempDir(), t.TempDir()
		t.Setenv("FINFOCUS_HOME", home)
		t.Chdir(root)
		cfg, _ := writeRetentionTiers(t, home, root,
			`{"cost":{"history":{"retention":{"auto_prune":true,"max_snapshots":1}}}}`,
			`{"cost":{"history":{"retention_days":30}}}`,
		)
		stdout, snaps := collectTwoVersions(t, cfg, globalHistoryDir(home, root))
		assert.Contains(t, stdout, "Pruned 1 snapshots (retention policy).")
		require.Len(t, snaps, 1)
		assert.Equal(t, 2, snaps[0].Version)
	})
}

// Not parallel: sets the environment, the working directory, and the config.
func TestCollectDailyRetentionFollowsTheDirectoryTier(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("PULUMI_HOME", "")
	t.Setenv("FINFOCUS_PROJECT_DIR", "")
	t.Setenv(config.HistoryEnvDir, "")
	t.Setenv(config.HistoryEnvRetentionDays, "")

	const projectAge = `{"cost":{"history":{"retention":{"auto_prune":true,"max_age_days":1,"max_snapshots":1}}}}`
	oldDay := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	t.Run("project age limit does not prune the global directory", func(t *testing.T) {
		home, root := t.TempDir(), t.TempDir()
		t.Setenv("FINFOCUS_HOME", home)
		t.Chdir(root)
		cfg, _ := writeRetentionTiers(t, home, root, `{"cost":{"history":{"retention_days":365}}}`, projectAge)
		points := collectDailyOldAndNew(t, cfg, globalHistoryDir(home, root), oldDay)
		assert.True(t, dailyHas(points, "urn:old", oldDay))
	})
	t.Run("project age limit prunes a directory the project set", func(t *testing.T) {
		home, root := t.TempDir(), t.TempDir()
		t.Setenv("FINFOCUS_HOME", home)
		t.Chdir(root)
		cfg, _ := writeRetentionTiers(t, home, root, `{"cost":{"history":{}}}`,
			`{"cost":{"history":{"directory":"hist","retention":{"auto_prune":true,"max_age_days":1}}}}`)
		points := collectDailyOldAndNew(t, cfg, "hist", oldDay)
		assert.False(t, dailyHas(points, "urn:old", oldDay))
		assert.True(t, dailyHas(points, "urn:new", oldDay.AddDate(0, 0, 1)))
	})
	t.Run("global age limit still prunes the global directory", func(t *testing.T) {
		home, root := t.TempDir(), t.TempDir()
		t.Setenv("FINFOCUS_HOME", home)
		t.Chdir(root)
		cfg, _ := writeRetentionTiers(t, home, root,
			`{"cost":{"history":{"retention":{"auto_prune":true,"max_age_days":1}}}}`,
			`{"cost":{"history":{"retention_days":30}}}`,
		)
		points := collectDailyOldAndNew(t, cfg, globalHistoryDir(home, root), oldDay)
		assert.False(t, dailyHas(points, "urn:old", oldDay))
	})
}

func globalHistoryDir(home, _ string) string {
	return filepath.Join(home, "history")
}

func writeRetentionTiers(t *testing.T, home, root, globalBody, projectBody string) (*config.Config, string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(home, "config.hujson"), []byte(globalBody), 0o600))
	projectDir := filepath.Join(root, ".finfocus")
	if projectBody != "" {
		require.NoError(t, os.MkdirAll(projectDir, 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(projectDir, "config.hujson"), []byte(projectBody), 0o600))
	}
	previous := config.GetResolvedProjectDir()
	config.SetResolvedProjectDir(projectDir)
	cfg := config.NewWithProjectDir(t.Context(), projectDir)
	config.SetGlobalConfig(cfg)
	t.Cleanup(func() {
		config.SetResolvedProjectDir(previous)
		config.ResetGlobalConfigForTest()
	})
	return cfg, projectDir
}

func loggedRetentionWarning(t *testing.T, cfg *config.Config, dir string) string {
	t.Helper()
	var logs bytes.Buffer
	logger := zerolog.New(&logs).Level(zerolog.WarnLevel)
	_ = costHistoryRetention(logger.WithContext(context.Background()), cfg, dir)
	return logs.String()
}

type agedObservation struct {
	urn string
	age time.Duration
}

func observationAges() []agedObservation {
	day := 24 * time.Hour
	return []agedObservation{
		{urn: "urn:hour", age: time.Hour},
		{urn: "urn:two-days", age: 2 * day},
		{urn: "urn:twenty-days", age: 20 * day},
		{urn: "urn:hundred-days", age: 100 * day},
		{urn: "urn:ancient", age: 400 * day},
	}
}

func keptObservationURNs(days int) []string {
	limit := time.Duration(days) * 24 * time.Hour
	var kept []string
	for _, row := range observationAges() {
		if row.age < limit {
			kept = append(kept, row.urn)
		}
	}
	return kept
}

func seedObservations(t *testing.T, dir string) {
	t.Helper()
	store, err := history.NewBoltStore(context.Background(), dir, true, 10000)
	require.NoError(t, err)
	now := time.Now()
	for _, row := range observationAges() {
		seen := now.Add(-row.age)
		require.NoError(t, store.Upsert("other", history.ResourceHistoryEntry{
			URN: row.urn, CloudID: "i-" + row.urn, Type: "aws:ec2/instance:Instance", Provider: "aws",
			FirstSeen: seen.Add(-time.Hour).Unix(), LastSeen: seen.Unix(),
			Source: history.SourceStateSnapshot,
		}))
	}
	require.NoError(t, store.Close())
}

func observationURNs(t *testing.T, store history.Store) []string {
	t.Helper()
	entries, err := store.GetAllForStack("other", 0, time.Now().Add(time.Hour).Unix())
	require.NoError(t, err)
	urns := make([]string, 0, len(entries))
	for _, entry := range entries {
		urns = append(urns, entry.URN)
	}
	return urns
}

func collectTwoVersions(t *testing.T, cfg *config.Config, dir string) (string, []history.CostSnapshot) {
	t.Helper()
	cmd, stdout := preparedHistoryCmd(t, NewCostHistoryCollectCmd(), "--stack", "dev", "--parallel", "1")
	err := runCollect(cmd, collectDeps{
		dir:  dir,
		look: pulumiLook,
		run: scriptedHistoryPulumi(
			historyBody(t, histRow(1, "2025-01-01T00:00:00Z", "one"), histRow(2, "2025-02-01T00:00:00Z", "two")),
			map[int][]byte{1: exportBody("urn:web", "t3.micro"), 2: exportBody("urn:web", "t3.micro")},
			[]byte(`[{"name":"dev"}]`),
		),
		price: fixedPrice(5, "aws-public"),
		cfg:   cfg,
	})
	require.NoError(t, err)
	path, err := historyPath(dir, "dev")
	require.NoError(t, err)
	db, err := history.OpenCostDBRead(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	snaps, err := db.Snapshots(time.Time{}, time.Time{})
	require.NoError(t, err)
	return stdout.String(), snaps
}

func collectDailyOldAndNew(t *testing.T, cfg *config.Config, dir string, oldDay time.Time) []history.DailyPoint {
	t.Helper()
	seedDaily(t, dir, history.DailyPoint{
		CloudIdentity: "i-old", ResourceID: "urn:old", Day: oldDay, Currency: "USD", Amount: 3, WrittenAt: oldDay,
		Provenance: history.DailyProvenanceBilled,
	})
	kept := oldDay.AddDate(0, 0, 1)
	now := time.Date(2026, 10, 3, 8, 0, 0, 0, time.UTC)
	cmd, _, _ := dailyCmd(t, "--from", "2026-10-02", "--to", "2026-10-03")
	err := runDailyCollect(cmd, dailyCollectDeps{
		now: func() time.Time { return now },
		load: func(context.Context, *cobra.Command) ([]engine.ResourceDescriptor, error) {
			return []engine.ResourceDescriptor{{ID: "urn:new"}}, nil
		},
		price: func(
			_ context.Context, _ *cobra.Command, _ []engine.ResourceDescriptor, _, _ time.Time,
		) (*engine.CostResultWithErrors, error) {
			return &engine.CostResultWithErrors{Results: []engine.CostResult{{
				CloudIdentity: "i-new", ResourceID: "urn:new", Currency: "USD",
				StartDate: kept, EndDate: kept.AddDate(0, 0, 1),
				DailyObservations: []engine.DailyObservation{{Timestamp: kept, Cost: 4, Currency: "USD"}},
			}}}, nil
		},
		cfg: cfg, dir: dir, project: "demo", stack: "dev",
	})
	require.NoError(t, err)
	return readDaily(t, dir)
}
