package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/pulumi"
)

// resolvedProjectDir holds the resolved project directory path for use
// by other config functions during the lifetime of a CLI invocation.
var (
	resolvedProjectDir   string       //nolint:gochecknoglobals // Set once at startup, read by config loaders
	resolvedProjectDirMu sync.RWMutex //nolint:gochecknoglobals // Protects resolvedProjectDir
)

// SetResolvedProjectDir stores the resolved project directory for use by other config functions.
func SetResolvedProjectDir(dir string) {
	resolvedProjectDirMu.Lock()
	defer resolvedProjectDirMu.Unlock()
	resolvedProjectDir = dir
}

// GetResolvedProjectDir returns the stored resolved project directory.
func GetResolvedProjectDir() string {
	resolvedProjectDirMu.RLock()
	defer resolvedProjectDirMu.RUnlock()
	return resolvedProjectDir
}

// ResolveProjectDir determines the project-local .finfocus directory path.
// It checks (in order):
//  1. flagValue (--project-dir CLI flag)
//  2. FINFOCUS_PROJECT_DIR env var
//  3. pulumi.FindProject(startDir) walk-up
//
// Returns the path to $PROJECT/.finfocus/ or empty string if no project found.
// Does NOT create the directory (read-only operation).
// Returned path is always absolute (or empty).
func ResolveProjectDir(ctx context.Context, flagValue, startDir string) string {
	if flagValue != "" {
		return toAbsFinfocusDir(ctx, flagValue)
	}

	if envDir := os.Getenv("FINFOCUS_PROJECT_DIR"); envDir != "" {
		return toAbsFinfocusDir(ctx, envDir)
	}

	projectRoot, err := pulumi.FindProject(startDir)
	if err != nil {
		if !errors.Is(err, pulumi.ErrNoProject) {
			logger := logging.FromContext(ctx)
			logger.Warn().
				Str("component", "config").
				Err(err).
				Str("start_dir", startDir).
				Msg("unexpected error during Pulumi project discovery")
		}
		return ""
	}

	return toAbsFinfocusDir(ctx, projectRoot)
}

// NewWithProjectDir creates a Config by loading global config, shallow-merging
// project-local config on top, and then applying environment overrides, so
// the environment wins over both file tiers. If projectDir is empty or holds
// no config file, it behaves identically to New().
func NewWithProjectDir(ctx context.Context, projectDir string) *Config {
	if projectDir == "" {
		return New()
	}

	overlayPath := ProjectConfigPath(projectDir)
	if _, err := os.Stat(overlayPath); err != nil {
		return New()
	}

	global := newFromGlobalFile()
	merged := newFromGlobalFile()
	if err := ShallowMergeYAML(merged, overlayPath); err != nil {
		logger := logging.FromContext(ctx)
		logger.Warn().
			Str("component", "config").
			Str("operation", "merge_project_config").
			Err(err).
			Str("overlay_path", overlayPath).
			Msg("failed to merge project config, using global defaults")
		global.resolveEnv(nil)
		return global
	}

	merged.resolveEnv(global.Plugins)
	return merged
}

// ProjectConfigPath returns the project config file that NewWithProjectDir
// merges: config.hujson in projectDir, or the legacy config.yaml when only
// that exists. It returns the config.hujson path when neither exists.
func ProjectConfigPath(projectDir string) string {
	hujsonPath := filepath.Join(projectDir, "config.hujson")
	if _, err := os.Stat(hujsonPath); err == nil {
		return hujsonPath
	}
	legacyPath := filepath.Join(projectDir, "config.yaml")
	if _, err := os.Stat(legacyPath); err == nil {
		return legacyPath
	}
	return hujsonPath
}

// ProjectHistoryDirectory returns the cost.history.directory value set by the
// project-tier overlay in projectDir, or empty when there is no project, no
// overlay, or the overlay does not set it. The merged Config cannot say which
// tier a value came from, so callers compare against this.
func ProjectHistoryDirectory(projectDir string) string {
	return ProjectHistory(projectDir).Directory
}

// ProjectHistory returns the cost.history section of the project-tier overlay
// in projectDir, or the zero value when there is no project, no overlay, or
// the overlay does not set it.
func ProjectHistory(projectDir string) HistoryConfig {
	return projectHistory(projectDir)
}

func projectHistory(projectDir string) HistoryConfig {
	if projectDir == "" {
		return HistoryConfig{}
	}
	overlayPath := ProjectConfigPath(projectDir)
	if _, err := os.Stat(overlayPath); err != nil {
		return HistoryConfig{}
	}
	overlay := &Config{}
	if err := ShallowMergeYAML(overlay, overlayPath); err != nil {
		return HistoryConfig{}
	}
	return overlay.Cost.History
}

// HistoryRetentionFields says which cost.history.retention keys the project
// overlay contains. An absent key is not an explicit false or zero: those
// values are also the zero value of an omitted key.
type HistoryRetentionFields struct {
	AutoPrune    bool
	MaxAgeDays   bool
	MaxSnapshots bool
}

// ProjectHistoryRetentionFields reads the project overlay and reports which
// retention keys it sets. A missing overlay or a missing key reports false.
func ProjectHistoryRetentionFields(projectDir string) HistoryRetentionFields {
	var fields HistoryRetentionFields
	if projectDir == "" {
		return fields
	}
	overlayPath := ProjectConfigPath(projectDir)
	data, err := os.ReadFile(overlayPath)
	if err != nil {
		return fields
	}
	overlay, err := parseProjectOverlay(data, overlayPath)
	if err != nil {
		return fields
	}
	raw, ok := overlay["cost"]
	if !ok {
		return fields
	}
	var cost struct {
		History struct {
			Retention map[string]json.RawMessage `json:"retention"`
		} `json:"history"`
	}
	if json.Unmarshal(raw, &cost) != nil || cost.History.Retention == nil {
		return fields
	}
	_, fields.AutoPrune = cost.History.Retention["auto_prune"]
	_, fields.MaxAgeDays = cost.History.Retention["max_age_days"]
	_, fields.MaxSnapshots = cost.History.Retention["max_snapshots"]
	return fields
}

// projectSkeletonHujson is the minimal template written by SaveProjectSkeleton.
// It contains only comments explaining the override structure, not actual config.
// Uses Hujson format to allow comments in the config file.
const projectSkeletonHujson = `{
  // FinFocus project configuration.
  // Only add keys you want to override from the global ~/.finfocus/config.hujson.
  // Keys absent here inherit from the global config (shallow merge by top-level key).
  //
  // Example overrides:
  // "output": {
  //   "default_format": "json"
  // },
  // "cost": {
  //   "budgets": {
  //     "global": {
  //       "amount": 1000,
  //       "currency": "USD"
  //     }
  //   }
  // }
}
`

// SaveProjectSkeleton writes a minimal project-level configuration file at the
// given path. Unlike Config.Save(), which writes the full merged config, this
// writes only a commented template showing available override keys so that the
// project config contains overrides rather than a copy of all global defaults.
func SaveProjectSkeleton(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("creating project config directory: %w", err)
	}

	return os.WriteFile(path, []byte(projectSkeletonHujson), 0o600)
}

// toAbsFinfocusDir converts dir to an absolute path and appends ".finfocus".
// If the path already ends with ".finfocus", it is returned as-is (after
// resolving to an absolute path) to prevent double-append.
func toAbsFinfocusDir(ctx context.Context, dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		logger := logging.FromContext(ctx)
		logger.Warn().
			Str("component", "config").
			Err(err).
			Str("dir", dir).
			Msg("failed to resolve absolute path for project directory")
		abs = dir
	}

	if filepath.Base(abs) == ".finfocus" {
		return abs
	}

	return filepath.Join(abs, ".finfocus")
}
