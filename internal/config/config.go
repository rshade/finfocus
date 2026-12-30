package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/rshade/ax-go"
	"gopkg.in/yaml.v3"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
)

// Duration is a wrapper around [time.Duration] that supports YAML/JSON parsing.
type Duration time.Duration

// UnmarshalYAML implements yaml.Unmarshaler for Duration.
func (d *Duration) UnmarshalYAML(value *yaml.Node) error {
	var s string
	if err := value.Decode(&s); err != nil {
		return err
	}
	parsed, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", s, err)
	}
	*d = Duration(parsed)
	return nil
}

// MarshalYAML implements yaml.Marshaler for Duration.
func (d Duration) MarshalYAML() (any, error) {
	return time.Duration(d).String(), nil
}

// UnmarshalJSON implements [json.Unmarshaler] for Duration.
func (d *Duration) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return fmt.Errorf("invalid duration JSON: %w", err)
	}
	parsed, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", s, err)
	}
	*d = Duration(parsed)
	return nil
}

// MarshalJSON implements [json.Marshaler] for Duration.
func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Duration(d).String())
}

// Duration returns the underlying [time.Duration] value.
func (d Duration) Duration() time.Duration {
	return time.Duration(d)
}

const (
	defaultPrecision  = 2
	minPluginKeyParts = 2

	// Analyzer timeout defaults.
	defaultPerResourceTimeout   = 5 * time.Second
	defaultTotalTimeout         = 60 * time.Second
	defaultWarnThresholdTimeout = 30 * time.Second
)

// ErrConfigCorrupted is returned in strict mode when the config file exists but cannot be parsed.
var ErrConfigCorrupted = errors.New("configuration file appears corrupted")

// Config represents the complete configuration structure.
type Config struct {
	Updates UpdateConfig `yaml:"updates" json:"updates"`
	// Legacy fields for backward compatibility
	PluginDir string `yaml:"-" json:"-"`
	SpecDir   string `yaml:"-" json:"-"`

	// PluginDirOverride overrides the computed PluginDir when set via the plugin_dir: config key.
	// Applied before the FINFOCUS_PLUGIN_DIR env var override, which takes higher precedence.
	PluginDirOverride string `yaml:"plugin_dir,omitempty" json:"plugin_dir,omitempty"`

	// New comprehensive configuration
	Output           OutputConfig            `yaml:"output"      json:"output"`
	Plugins          map[string]PluginConfig `yaml:"plugins"     json:"plugins"`
	Logging          LoggingConfig           `yaml:"logging"     json:"logging"`
	Analyzer         AnalyzerConfig          `yaml:"analyzer"    json:"analyzer"`
	PluginHostConfig PluginHostConfig        `yaml:"plugin_host" json:"plugin_host"`
	Cost             CostConfig              `yaml:"cost"        json:"cost"`

	// Routing configures plugin routing behavior.
	// If nil, automatic provider-based routing is used (FR-023 backward compatibility).
	Routing *RoutingConfig `yaml:"routing,omitempty" json:"routing,omitempty"`

	// Scoring configures the optional recommendation scoring step (off by default).
	Scoring *ScoringConfig `yaml:"scoring,omitempty" json:"scoring,omitempty"`

	// Overview configures the overview command. Nil means defaults everywhere.
	Overview *OverviewConfig `yaml:"overview,omitempty" json:"overview,omitempty"`

	// ESC selects Pulumi ESC environments for plugin credentials.
	// Nil means the section is unset.
	ESC *ESCConfig `yaml:"esc,omitempty" json:"esc,omitempty"`

	// Web configures the dashboard (finfocus --web). Nil means defaults everywhere.
	Web *WebConfig `yaml:"web,omitempty" json:"web,omitempty"`

	// PluginRegistries are trusted source settings loaded only from global config.
	PluginRegistries []PluginRegistrySource `yaml:"plugin_registries,omitempty" json:"plugin_registries,omitempty"`
	// PluginRegistryConfirmations stores a fingerprint for each approved source.
	PluginRegistryConfirmations map[string]string `yaml:"plugin_registry_confirmations,omitempty" json:"plugin_registry_confirmations,omitempty"`

	InstalledPlugins []InstalledPlugin `yaml:"installed_plugins,omitempty" json:"installed_plugins,omitempty"`

	// Internal fields
	configPath string
	extraKeys  map[string]json.RawMessage
}

// PluginHostConfig defines plugin host behavior settings.
type PluginHostConfig struct {
	// StrictCompatibility blocks plugin initialization on spec version mismatch.
	// When true, plugins with incompatible spec versions will fail to load.
	// When false (default), a warning is logged but initialization continues.
	StrictCompatibility bool `yaml:"strict_compatibility" json:"strict_compatibility"`
	// AutoInstall installs the public pricing plugins a plan needs.
	// Off unless the user sets it. --auto-install and FINFOCUS_AUTO_INSTALL win.
	AutoInstall bool `yaml:"auto_install" json:"auto_install"`
}

// OutputConfig defines output formatting preferences.
type OutputConfig struct {
	DefaultFormat string `yaml:"default_format" json:"default_format"`
	Precision     int    `yaml:"precision"      json:"precision"`
}

// PluginConfig defines plugin-specific configuration.
type PluginConfig struct {
	Config map[string]any `yaml:",inline" json:",inline"`
}

// UnmarshalJSON implements [json.Unmarshaler] for PluginConfig.
// It treats the entire JSON object as the Config map (simulating the YAML inline behavior).
func (pc *PluginConfig) UnmarshalJSON(data []byte) error {
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return fmt.Errorf("parsing plugins configuration section: %w", err)
	}
	if m == nil {
		m = make(map[string]any)
	}
	pc.Config = m
	return nil
}

// MarshalJSON implements [json.Marshaler] for PluginConfig.
// It marshals the Config map directly (simulating the YAML inline behavior).
func (pc PluginConfig) MarshalJSON() ([]byte, error) {
	if pc.Config == nil {
		return json.Marshal(map[string]any{})
	}
	return json.Marshal(pc.Config)
}

// LoggingConfig defines logging preferences.
type LoggingConfig struct {
	Level   string      `yaml:"level"   json:"level"`
	Format  string      `yaml:"format"  json:"format"`  // "json" or "text"
	Outputs []LogOutput `yaml:"outputs" json:"outputs"` // Multiple output destinations
	File    string      `yaml:"file"    json:"file"`    // Legacy: single file output
	Audit   AuditConfig `yaml:"audit"   json:"audit"`   // Audit logging configuration
}

// AuditConfig defines audit logging settings for cost query operations.
type AuditConfig struct {
	Enabled bool   `yaml:"enabled" json:"enabled"` // Enable audit logging
	File    string `yaml:"file"    json:"file"`    // Separate audit file (optional, empty = main log)
}

// LogOutput defines a logging output destination.
type LogOutput struct {
	Type      string `yaml:"type"                  json:"type"`                  // "console", "file", "syslog"
	Level     string `yaml:"level,omitempty"       json:"level,omitempty"`       // Optional: override global level
	Path      string `yaml:"path,omitempty"        json:"path,omitempty"`        // For file type
	Format    string `yaml:"format,omitempty"      json:"format,omitempty"`      // Optional: override global format
	MaxSizeMB int    `yaml:"max_size_mb,omitempty" json:"max_size_mb,omitempty"` // File rotation
	MaxFiles  int    `yaml:"max_files,omitempty"   json:"max_files,omitempty"`   // File rotation
}

// AnalyzerConfig defines analyzer-specific configuration for the Pulumi Analyzer plugin.
type AnalyzerConfig struct {
	Timeout        AnalyzerTimeout           `yaml:"timeout"          json:"timeout"`
	Plugins        map[string]AnalyzerPlugin `yaml:"plugins"          json:"plugins"`
	MaxMonthlyCost float64                   `yaml:"max_monthly_cost" json:"max_monthly_cost"`
	Enforcement    string                    `yaml:"enforcement"      json:"enforcement"`
}

// AnalyzerTimeout defines timeout settings for cost analysis operations.
type AnalyzerTimeout struct {
	PerResource   Duration `yaml:"per_resource"   json:"per_resource"`   // Per-resource timeout (default: 5s)
	Total         Duration `yaml:"total"          json:"total"`          // Overall analysis timeout (default: 60s)
	WarnThreshold Duration `yaml:"warn_threshold" json:"warn_threshold"` // Warning threshold (default: 30s)
}

// AnalyzerPlugin defines a cost plugin configuration for the analyzer.
type AnalyzerPlugin struct {
	Path    string            `yaml:"path"    json:"path"`    // Path to plugin binary
	Enabled bool              `yaml:"enabled" json:"enabled"` // Whether plugin is enabled
	Env     map[string]string `yaml:"env"     json:"env"`     // Environment variables for plugin
}

// ResolveConfigDir determines the configuration directory based on environment variables.
// It follows this precedence order:
// 1. $FINFOCUS_HOME - explicit override.
// 2. $PULUMI_HOME/finfocus/ - if PULUMI_HOME is set (Pulumi ecosystem integration).
// 3. $HOME/.finfocus/ - default fallback (standard behavior).
// 4. ./.finfocus - fallback of last resort if home directory cannot be determined.
func ResolveConfigDir() string {
	dir, _ := resolveConfigDir()
	return dir
}

// UsesWorkingDirFallback reports whether ResolveConfigDir falls back to
// ./.finfocus because no FINFOCUS_HOME, PULUMI_HOME, or home directory is set.
// That directory may be a committed project config, so its notification
// destinations are treated as project-sourced.
func UsesWorkingDirFallback() bool {
	_, fallback := resolveConfigDir()
	return fallback
}

func resolveConfigDir() (string, bool) {
	// Check explicit FINFOCUS_HOME first
	if ffHome := os.Getenv("FINFOCUS_HOME"); ffHome != "" {
		return ffHome, false
	}

	// Check PULUMI_HOME (Pulumi ecosystem integration)
	if pulumiHome := os.Getenv("PULUMI_HOME"); pulumiHome != "" {
		return filepath.Join(pulumiHome, "finfocus"), false
	}

	// Fall back to HOME/.finfocus
	homeDir, err := os.UserHomeDir()
	if err != nil || homeDir == "" {
		// Last resort fallback - use current working directory
		cwd, cwdErr := os.Getwd()
		if cwdErr != nil {
			return ".finfocus", true
		}
		return filepath.Join(cwd, ".finfocus"), true
	}
	return filepath.Join(homeDir, ".finfocus"), false
}

// New creates and returns a Config populated with sensible defaults and, if a config file exists,
// values loaded from that file. It falls back to defaults when the file is missing, applies
// environment variable overrides, and normalizes analyzer threshold values (e.g., MaxMonthlyCost
// and Enforcement).
//
// In strict mode (when FINFOCUS_CONFIG_STRICT is "true" or "1"), permission errors reading the
// config file or detection of a corrupted config file cause a panic; otherwise such conditions
// emit warnings and the defaults are used.
func New() *Config {
	cfg := newFromGlobalFile()
	cfg.resolveEnv(nil)
	return cfg
}

// newFromGlobalFile returns the defaults with the global config file applied,
// before any environment override. NewWithProjectDir merges the project file
// onto it first, so the environment wins over both file tiers.
func newFromGlobalFile() *Config {
	finfocusDir := ResolveConfigDir()

	cfg := &Config{
		Updates: UpdateConfig{Check: true},
		// Legacy fields
		PluginDir: filepath.Join(finfocusDir, "plugins"),
		SpecDir:   filepath.Join(finfocusDir, "specs"),

		// New configuration
		Output: OutputConfig{
			DefaultFormat: formatTable,
			Precision:     defaultPrecision,
		},
		Plugins: make(map[string]PluginConfig),
		Logging: LoggingConfig{
			Level:  levelInfo,
			Format: formatText,
			File:   filepath.Join(finfocusDir, "logs", "finfocus.log"),
			Outputs: []LogOutput{
				{
					Type:   outputTypeConsole,
					Level:  levelInfo,
					Format: formatText,
				},
			},
		},
		Analyzer: AnalyzerConfig{
			Timeout: AnalyzerTimeout{
				PerResource:   Duration(defaultPerResourceTimeout),
				Total:         Duration(defaultTotalTimeout),
				WarnThreshold: Duration(defaultWarnThresholdTimeout),
			},
			Plugins:        make(map[string]AnalyzerPlugin),
			MaxMonthlyCost: 0,
			Enforcement:    enforcementAdvisory,
		},
		Cost: CostConfig{
			Cache: CacheConfig{
				Enabled:    true,
				TTLSeconds: CacheDefaultTTLSeconds,
				Directory:  filepath.Join(finfocusDir, "cache"),
				MaxSizeMB:  CacheDefaultMaxSizeMB,
			},
		},

		configPath: filepath.Join(finfocusDir, "config.hujson"),
	}

	// Check for strict mode
	strictMode := os.Getenv("FINFOCUS_CONFIG_STRICT") == envBoolTrue ||
		os.Getenv("FINFOCUS_CONFIG_STRICT") == "1"

	// Load from file if exists
	if err := cfg.Load(); err != nil {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			// Config file doesn't exist - this is fine, use defaults
		case errors.Is(err, fs.ErrPermission):
			// Permission error - warn but continue (or fail in strict mode)
			if strictMode {
				panic(fmt.Sprintf("STRICT MODE: Permission denied reading config file: %v", err))
			}
			fmt.Fprintf(os.Stderr, "Warning: Permission denied reading config file: %v\n", err)
		default:
			// Likely a corrupted config file - fail in strict mode
			if strictMode {
				panic(fmt.Sprintf("STRICT MODE: Config file appears corrupted: %v", err))
			}
			fmt.Fprintf(
				os.Stderr,
				"Warning: Config file may be corrupted, using defaults: %v\n",
				err,
			)
		}
	}

	if UsesWorkingDirFallback() {
		markProjectDestinations(cfg.Cost.Budgets)
		cfg.PluginRegistries = nil
		cfg.PluginRegistryConfirmations = nil
	}

	// Apply YAML plugin_dir override (lower precedence than env var, applied first).
	if cfg.PluginDirOverride != "" {
		cfg.PluginDir = cfg.PluginDirOverride
	}

	return cfg
}

// NewStrict creates a new configuration with strict error handling.
// It returns an error instead of using defaults if the config file exists but cannot be parsed.
// validation failure is returned.
func NewStrict() (*Config, error) {
	finfocusDir := ResolveConfigDir()

	cfg := &Config{
		Updates: UpdateConfig{Check: true},
		// Legacy fields
		PluginDir: filepath.Join(finfocusDir, "plugins"),
		SpecDir:   filepath.Join(finfocusDir, "specs"),

		// New configuration
		Output: OutputConfig{
			DefaultFormat: formatTable,
			Precision:     defaultPrecision,
		},
		Plugins: make(map[string]PluginConfig),
		Logging: LoggingConfig{
			Level:  levelInfo,
			Format: formatText,
			File:   filepath.Join(finfocusDir, "logs", "finfocus.log"),
			Outputs: []LogOutput{
				{
					Type:   outputTypeConsole,
					Level:  levelInfo,
					Format: formatText,
				},
			},
		},
		Analyzer: AnalyzerConfig{
			Timeout: AnalyzerTimeout{
				PerResource:   Duration(defaultPerResourceTimeout),
				Total:         Duration(defaultTotalTimeout),
				WarnThreshold: Duration(defaultWarnThresholdTimeout),
			},
			Plugins:        make(map[string]AnalyzerPlugin),
			MaxMonthlyCost: 0,
			Enforcement:    enforcementAdvisory,
		},
		Cost: CostConfig{
			Cache: CacheConfig{
				Enabled:    true,
				TTLSeconds: CacheDefaultTTLSeconds,
				Directory:  filepath.Join(finfocusDir, "cache"),
				MaxSizeMB:  CacheDefaultMaxSizeMB,
			},
		},

		configPath: filepath.Join(finfocusDir, "config.hujson"),
	}

	// Load from file with strict error handling
	if loadErr := cfg.Load(); loadErr != nil {
		switch {
		case errors.Is(loadErr, fs.ErrNotExist):
			// Config file doesn't exist - this is fine, use defaults
		case errors.Is(loadErr, fs.ErrPermission):
			// Permission error - fail immediately
			return nil, fmt.Errorf("permission denied reading config file: %w", loadErr)
		default:
			// Likely a corrupted config file - fail immediately
			return nil, fmt.Errorf("%w: %w", ErrConfigCorrupted, loadErr)
		}
	}

	if UsesWorkingDirFallback() {
		markProjectDestinations(cfg.Cost.Budgets)
		cfg.PluginRegistries = nil
		cfg.PluginRegistryConfirmations = nil
	}

	// Apply YAML plugin_dir override (lower precedence than env var, applied first).
	if cfg.PluginDirOverride != "" {
		cfg.PluginDir = cfg.PluginDirOverride
	}

	// Apply environment variable overrides
	cfg.applyEnvOverrides(nil)

	// Validate the configuration
	if validateErr := cfg.Validate(); validateErr != nil {
		return nil, fmt.Errorf("configuration validation failed: %w", validateErr)
	}

	return cfg, nil
}

// UnmarshalJSON preserves unrecognized top-level keys for subsequent saves.
func (c *Config) UnmarshalJSON(data []byte) error {
	type plainConfig Config
	if err := json.Unmarshal(data, (*plainConfig)(c)); err != nil {
		return err
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(data, &keys); err != nil {
		return err
	}
	for _, key := range []string{keyOutput, keyPlugins, keyLogging, keyAnalyzer, keyPluginHost,
		keyCost, keyRouting, keyScoring, keyOverview, keyESC, keyWeb, keyUpdates, keyPluginDir, keyInstalledPlugin,
		keyPluginRegistries, keyPluginRegistryConfirmations} {
		delete(keys, key)
	}
	c.extraKeys = keys
	return nil
}

// MarshalJSON includes unrecognized top-level keys retained while loading.
func (c *Config) MarshalJSON() ([]byte, error) {
	type plainConfig Config
	data, err := json.Marshal(plainConfig(*c))
	if err != nil {
		return nil, err
	}
	var keys map[string]json.RawMessage
	if unmarshalErr := json.Unmarshal(data, &keys); unmarshalErr != nil {
		return nil, unmarshalErr
	}
	maps.Copy(keys, c.extraKeys)
	return json.Marshal(keys)
}

// SetConfigPath overrides the config file path used by Load and Save.
func (c *Config) SetConfigPath(path string) {
	c.configPath = path
}

// ConfigPath returns the config file path.
func (c *Config) ConfigPath() string {
	return c.configPath
}

// migrateFromLegacyYAML checks for a legacy .yaml config file and migrates it to .hujson format.
// If the new .hujson file doesn't exist but a legacy .yaml file does, it reads the YAML,
// parses it into a map to preserve the original structure, and writes it as fresh JSON to the new path.
// The legacy .yaml file is left in place (not deleted).
// Returns an error only if a legacy file exists but is corrupted.
func migrateFromLegacyYAML(configPath string) error {
	if _, err := os.Stat(configPath); err == nil {
		// New file exists, no migration needed
		return nil
	}

	dir := filepath.Dir(configPath)
	legacyPath := filepath.Join(dir, "config.yaml")

	if _, err := os.Stat(legacyPath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("checking legacy YAML config: %w", err)
	}

	data, err := os.ReadFile(legacyPath)
	if err != nil {
		return fmt.Errorf("reading legacy YAML config: %w", err)
	}

	var yamlMap map[string]any
	if unmarshalErr := yaml.Unmarshal(data, &yamlMap); unmarshalErr != nil {
		return fmt.Errorf("parsing corrupted legacy YAML config: %w", unmarshalErr)
	}

	jsonData, err := json.MarshalIndent(yamlMap, "", "  ")
	if err != nil {
		return fmt.Errorf("marshaling config to JSON: %w", err)
	}

	// Write to new .hujson path atomically (temp file + rename), matching Save()'s convention.
	tmpPath := configPath + ".tmp"
	if writeErr := os.WriteFile(tmpPath, jsonData, 0600); writeErr != nil {
		return fmt.Errorf("writing new config file: %w", writeErr)
	}
	if renameErr := os.Rename(tmpPath, configPath); renameErr != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("renaming migrated config file: %w", renameErr)
	}

	return nil
}

// Load loads configuration from the config file.
// It attempts to load from the .hujson file, and if it doesn't exist,
// checks for a legacy .yaml file and migrates it automatically.
// Returns an error if the config file cannot be parsed or if a legacy
// file exists but is corrupted.
func (c *Config) Load() error {
	return loadConfig(c.configPath, c)
}

// loadConfig reads either format through the shared migration path.
func loadConfig(configPath string, dst any) error {
	if err := migrateFromLegacyYAML(configPath); err != nil {
		return err
	}

	file, err := os.Open(configPath)
	if err != nil {
		return err
	}
	defer file.Close()

	var data json.RawMessage
	if parseErr := ax.ParseConfig(context.Background(), file, &data); parseErr != nil {
		return parseErr
	}
	if unmarshalErr := json.Unmarshal(data, dst); unmarshalErr != nil {
		return fmt.Errorf("parsing configuration: %w", unmarshalErr)
	}
	return nil
}

// Save saves the current configuration to the config file using JSON format.
// It creates the directory if needed and performs an atomic write using a temp file.
func (c *Config) Save() error {
	return saveConfig(c.configPath, c)
}

// saveConfig atomically writes a configuration document as JSON.
func saveConfig(configPath string, cfg any) error {
	// Ensure directory exists
	if err := os.MkdirAll(filepath.Dir(configPath), 0700); err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	tmpPath := configPath + ".tmp"
	if writeErr := os.WriteFile(tmpPath, data, 0600); writeErr != nil {
		return fmt.Errorf("failed to write config: %w", writeErr)
	}
	if renameErr := os.Rename(tmpPath, configPath); renameErr != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("failed to save config: %w", renameErr)
	}

	return nil
}

// Set sets a configuration value using dot notation.
func (c *Config) Set(key, value string) error {
	parts := strings.Split(key, ".")
	if len(parts) < 1 {
		return errors.New("invalid key format")
	}

	switch parts[0] {
	case keyOutput:
		return c.setOutputValue(parts[1:], value)
	case keyPlugins:
		return c.setPluginValue(parts[1:], value)
	case keyLogging:
		return c.setLoggingValue(parts[1:], value)
	case keyPluginHost:
		return c.setPluginHostValue(parts[1:], value)
	case keyCost:
		return c.setCostValue(parts[1:], value)
	case keyScoring:
		return c.setScoringValue(parts[1:], value)
	case keyOverview:
		return c.setOverviewValue(parts[1:], value)
	case keyESC:
		return c.setESCValue(parts[1:], value)
	case keyWeb:
		return c.setWebValue(parts[1:], value)
	case keyUpdates:
		return c.setUpdatesValue(parts[1:], value)
	default:
		return fmt.Errorf("unknown configuration section: %s", parts[0])
	}
}

// Get gets a configuration value using dot notation.
func (c *Config) Get(key string) (any, error) {
	parts := strings.Split(key, ".")
	if len(parts) < 1 {
		return nil, errors.New("invalid key format")
	}

	switch parts[0] {
	case keyOutput:
		return c.getOutputValue(parts[1:])
	case keyPlugins:
		return c.getPluginValue(parts[1:])
	case keyLogging:
		return c.getLoggingValue(parts[1:])
	case keyPluginHost:
		return c.getPluginHostValue(parts[1:])
	case keyCost:
		return c.getCostValue(parts[1:])
	case keyScoring:
		return c.getScoringValue(parts[1:])
	case keyOverview:
		return c.getOverviewValue(parts[1:])
	case keyESC:
		return c.getESCValue(parts[1:])
	case keyWeb:
		return c.getWebValue(parts[1:])
	case keyUpdates:
		return c.getUpdatesValue(parts[1:])
	case keyPluginRegistries:
		if len(parts) == 1 {
			return slices.Clone(c.PluginRegistries), nil
		}
		return nil, fmt.Errorf("unknown registry setting: %s", key)
	default:
		return nil, fmt.Errorf("unknown configuration section: %s", parts[0])
	}
}

// List returns all configuration as a map.
func (c *Config) List() map[string]any {
	values := map[string]any{
		keyOutput:     c.Output,
		keyPlugins:    c.Plugins,
		keyLogging:    c.Logging,
		keyAnalyzer:   c.Analyzer,
		keyPluginHost: c.PluginHostConfig,
		keyCost:       c.Cost,
		keyRouting:    c.Routing,
		keyScoring:    c.Scoring,
		keyOverview:   c.Overview,
		keyESC:        c.ESC,
		keyWeb:        c.Web,
		keyUpdates:    c.Updates,
	}
	if c.PluginRegistries != nil {
		values[keyPluginRegistries] = slices.Clone(c.PluginRegistries)
	}
	return values
}

// Validate validates the configuration.
func (c *Config) Validate() error {
	// Validate output format
	validFormats := []string{formatTable, formatJSON, "ndjson"}
	valid := slices.Contains(validFormats, c.Output.DefaultFormat)
	if !valid {
		return fmt.Errorf(
			"invalid output format: %s (must be one of: %v)",
			c.Output.DefaultFormat,
			validFormats,
		)
	}

	// Validate precision
	if c.Output.Precision < 0 || c.Output.Precision > 10 {
		return fmt.Errorf("invalid precision: %d (must be between 0 and 10)", c.Output.Precision)
	}

	// Validate logging configuration
	if err := c.validateLogging(); err != nil {
		return fmt.Errorf("logging configuration validation failed: %w", err)
	}

	// Validate plugin configurations
	if err := c.validatePluginConfigurations(); err != nil {
		return fmt.Errorf("plugin configuration validation failed: %w", err)
	}

	if err := validatePluginRegistrySources(c.PluginRegistries); err != nil {
		return fmt.Errorf("plugin registry configuration validation failed: %w", err)
	}

	// Validate cost configuration
	if err := c.Cost.Validate(); err != nil {
		return fmt.Errorf("cost configuration validation failed: %w", err)
	}

	// Normalize analyzer threshold configuration (logs warnings for invalid values)
	c.validateAnalyzerThreshold()

	if err := c.Scoring.Validate(); err != nil {
		return fmt.Errorf("scoring configuration validation failed: %w", err)
	}

	// Validate routing configuration if present
	if c.Routing != nil {
		if err := c.Routing.Validate(); err != nil {
			return fmt.Errorf("routing configuration validation failed: %w", err)
		}
	}

	return nil
}

// validateAnalyzerThreshold normalizes analyzer cost threshold settings.
// A threshold < 0 is treated as "no threshold configured" and logs a warning.
// An unrecognized enforcement mode defaults to "advisory" with a warning.
func (c *Config) validateAnalyzerThreshold() {
	if c.Analyzer.MaxMonthlyCost < 0 {
		log.Warn().
			Float64("max_monthly_cost", c.Analyzer.MaxMonthlyCost).
			Msg("negative max_monthly_cost treated as disabled")
		c.Analyzer.MaxMonthlyCost = 0
	}

	if c.Analyzer.Enforcement == "" {
		c.Analyzer.Enforcement = enforcementAdvisory
	} else {
		validEnforcement := map[string]bool{
			enforcementAdvisory: true,
			"mandatory":         true,
		}
		if !validEnforcement[c.Analyzer.Enforcement] {
			log.Warn().
				Str("enforcement", c.Analyzer.Enforcement).
				Msg("unrecognized enforcement mode, defaulting to advisory")
			c.Analyzer.Enforcement = enforcementAdvisory
		}
	}
}

// validateLogging validates logging configuration.
func (c *Config) validateLogging() error {
	// Validate logging level
	if c.Logging.Level != "" {
		if err := isValidLevel(c.Logging.Level); err != nil {
			return err
		}
	}

	// Validate logging format
	if c.Logging.Format != "" {
		if err := isValidFormat(c.Logging.Format); err != nil {
			return err
		}
	}

	// Validate legacy file path (if specified)
	if c.Logging.File != "" {
		if err := validateFilePath(c.Logging.File); err != nil {
			return err
		}
	}

	// Validate outputs
	for i, output := range c.Logging.Outputs {
		if err := validateLogOutput(output); err != nil {
			return fmt.Errorf("output %d: %w", i, err)
		}
	}

	// Validate audit configuration
	if err := c.validateAuditConfig(); err != nil {
		return fmt.Errorf("audit configuration: %w", err)
	}

	return nil
}

// validateAuditConfig validates the audit logging configuration.
func (c *Config) validateAuditConfig() error {
	// If audit logging is disabled, no further validation needed
	if !c.Logging.Audit.Enabled {
		return nil
	}

	// Validate audit file path if specified
	if c.Logging.Audit.File != "" {
		if err := validateFilePath(c.Logging.Audit.File); err != nil {
			return fmt.Errorf("audit file: %w", err)
		}
	}

	return nil
}

func isValidLevel(level string) error {
	validLevels := []string{"debug", levelInfo, "warn", "error"}
	if slices.Contains(validLevels, level) {
		return nil
	}
	return fmt.Errorf("invalid log level: %s (must be one of: %v)", level, validLevels)
}

func isValidFormat(format string) error {
	validFormats := []string{formatJSON, formatText}
	if slices.Contains(validFormats, format) {
		return nil
	}
	return fmt.Errorf("invalid log format: %s (must be one of: %v)", format, validFormats)
}

func validateFilePath(path string) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("log file path must be absolute: %s", path)
	}

	// Check if parent directory is accessible
	logDir := filepath.Dir(path)
	if _, statErr := os.Stat(logDir); statErr != nil && os.IsNotExist(statErr) {
		// Try to create the directory
		if mkdirErr := os.MkdirAll(logDir, 0700); mkdirErr != nil {
			return fmt.Errorf("cannot create log directory %s: %w", logDir, mkdirErr)
		}
	}

	return nil
}

const (
	outputTypeFile    = "file"
	outputTypeConsole = "console"

	formatTable = "table"
	formatJSON  = "json"
	formatText  = "text"

	envBoolTrue = "true"

	levelInfo = "info"

	enforcementAdvisory = "advisory"
)

// validateLogOutput validates a single log output configuration.
func validateLogOutput(output LogOutput) error {
	// Validate output type
	if err := validateOutputType(output.Type); err != nil {
		return err
	}

	// Validate level if specified
	if output.Level != "" {
		if err := isValidLevel(output.Level); err != nil {
			return err
		}
	}

	// Validate format if specified
	if output.Format != "" {
		if err := isValidFormat(output.Format); err != nil {
			return err
		}
	}

	// File-specific validations
	if output.Type == outputTypeFile {
		return validateFileOutput(output)
	}

	return nil
}

func validateOutputType(outputType string) error {
	validTypes := []string{outputTypeConsole, outputTypeFile, "syslog"}
	if slices.Contains(validTypes, outputType) {
		return nil
	}
	return fmt.Errorf("invalid output type: %s (must be one of: %v)", outputType, validTypes)
}

// - MaxSizeMB or MaxFiles is negative (values of 0 are allowed and mean unlimited).
func validateFileOutput(output LogOutput) error {
	if output.Path == "" {
		return errors.New("file output requires 'path' field")
	}
	if !filepath.IsAbs(output.Path) {
		return fmt.Errorf("file path must be absolute: %s", output.Path)
	}

	// Check if parent directory is accessible
	logDir := filepath.Dir(output.Path)
	if _, statErr := os.Stat(logDir); statErr != nil && os.IsNotExist(statErr) {
		// Try to create the directory
		if mkdirErr := os.MkdirAll(logDir, 0700); mkdirErr != nil {
			return fmt.Errorf("cannot create log directory %s: %w", logDir, mkdirErr)
		}
	}

	// Validate rotation settings
	if output.MaxSizeMB < 0 {
		return fmt.Errorf(
			"max_size_mb must be non-negative (0 means unlimited), got: %d",
			output.MaxSizeMB,
		)
	}
	if output.MaxFiles < 0 {
		return fmt.Errorf(
			"max_files must be non-negative (0 means unlimited), got: %d",
			output.MaxFiles,
		)
	}

	return nil
}

// validatePluginConfigurations validates plugin-specific configurations.
func (c *Config) validatePluginConfigurations() error {
	for pluginName, pluginConfig := range c.Plugins {
		// Validate plugin name (must be valid identifier)
		if pluginName == "" {
			return errors.New("plugin name cannot be empty")
		}

		// Check for suspicious characters that might cause issues
		for _, char := range pluginName {
			if (char < 'a' || char > 'z') &&
				(char < 'A' || char > 'Z') &&
				(char < '0' || char > '9') &&
				char != '-' && char != '_' {
				return fmt.Errorf("plugin name contains invalid character: %s", pluginName)
			}
		}

		// Validate plugin configuration keys
		for configKey := range pluginConfig.Config {
			if configKey == "" {
				return fmt.Errorf("plugin %s has empty configuration key", pluginName)
			}
		}
	}

	return nil
}

// PluginPath returns the path for a specific plugin version (backward compatibility).
func (c *Config) PluginPath(name, version string) string {
	return filepath.Join(c.PluginDir, name, version)
}

// GetPluginConfig returns configuration for a specific plugin.
func (c *Config) GetPluginConfig(pluginName string) (map[string]any, error) {
	if plugin, exists := c.Plugins[pluginName]; exists {
		return plugin.Config, nil
	}
	return make(map[string]any), nil
}

// SetPluginConfig sets configuration for a specific plugin.
func (c *Config) SetPluginConfig(pluginName string, config map[string]any) {
	if c.Plugins == nil {
		c.Plugins = make(map[string]PluginConfig)
	}
	c.Plugins[pluginName] = PluginConfig{Config: config}
}

// resolveEnv applies the environment over the file tiers already loaded into
// c, then normalizes analyzer threshold values the environment may have set
// (a negative FINFOCUS_MAX_MONTHLY_COST or an unknown FINFOCUS_ENFORCEMENT).
// replaced is the plugins section of a file tier the project merge replaced.
func (c *Config) resolveEnv(replaced map[string]PluginConfig) {
	c.applyEnvOverrides(replaced)
	c.validateAnalyzerThreshold()
}

// applyEnvOverrides applies environment variable overrides. Plugin variables
// resolve against the plugins c names and those in replaced (see resolveEnv).
//
//nolint:gocognit // Complexity is inherent to handling multiple env overrides
func (c *Config) applyEnvOverrides(replaced map[string]PluginConfig) {
	if enabled, err := strconv.ParseBool(os.Getenv("FINFOCUS_UPDATE_CHECK")); err == nil {
		c.Updates.Check = enabled
	}
	environ := os.Environ()
	var pluginNames pluginEnvNames
	if hasPluginEnv(environ) {
		pluginNames = c.pluginEnvNames(replaced)
	}

	// Compatibility layer for legacy PULUMICOST_ variables
	if os.Getenv("FINFOCUS_COMPAT") == "1" || os.Getenv("FINFOCUS_COMPAT") == envBoolTrue {
		c.applyLegacyEnvOverrides(pluginNames, environ)
	}

	// Output overrides
	if format := os.Getenv("FINFOCUS_OUTPUT_FORMAT"); format != "" {
		c.Output.DefaultFormat = format
	}
	if precision := os.Getenv("FINFOCUS_OUTPUT_PRECISION"); precision != "" {
		if p, err := strconv.Atoi(precision); err == nil {
			c.Output.Precision = p
		}
	}

	// Logging overrides using pluginsdk constants for consistency with plugins
	if level := os.Getenv(pluginsdk.EnvLogLevel); level != "" {
		c.Logging.Level = level
	}
	if format := os.Getenv(pluginsdk.EnvLogFormat); format != "" {
		c.Logging.Format = format
	}
	if logFile := os.Getenv(pluginsdk.EnvLogFile); logFile != "" {
		c.Logging.File = logFile
	}

	// Cache configuration overrides (T067)
	if enabled := os.Getenv("FINFOCUS_CACHE_ENABLED"); enabled != "" {
		if e, err := strconv.ParseBool(enabled); err == nil {
			c.Cost.Cache.Enabled = e
		}
	}
	if ttl := os.Getenv(CacheEnvTTLSeconds); ttl != "" {
		if t, err := strconv.Atoi(ttl); err == nil {
			c.Cost.Cache.TTLSeconds = t
		}
	} else if ttlLegacy := os.Getenv(CacheEnvTTLSecondsLegacy); ttlLegacy != "" {
		if t, err := strconv.Atoi(ttlLegacy); err == nil {
			c.Cost.Cache.TTLSeconds = t
		}
	}
	if dir := os.Getenv("FINFOCUS_CACHE_DIR"); dir != "" {
		c.Cost.Cache.Directory = dir
	}
	c.applyCacheLRUOverrides()

	if maxSize := os.Getenv("FINFOCUS_CACHE_MAX_SIZE_MB"); maxSize != "" {
		if m, err := strconv.Atoi(maxSize); err == nil {
			c.Cost.Cache.MaxSizeMB = m
		} else {
			log.Debug().
				Str("env_var", "FINFOCUS_CACHE_MAX_SIZE_MB").
				Str("value", maxSize).
				Err(err).
				Msg("failed to parse cache max size, using default")
		}
	}

	// Budget exit configuration overrides (Issue #219)
	if exitOnThreshold := os.Getenv("FINFOCUS_BUDGET_EXIT_ON_THRESHOLD"); exitOnThreshold != "" {
		if e, err := strconv.ParseBool(exitOnThreshold); err == nil {
			c.ensureBudgetsConfig()
			c.Cost.Budgets.Global.ExitOnThreshold = &e
		}
	}
	if exitCode := os.Getenv("FINFOCUS_BUDGET_EXIT_CODE"); exitCode != "" {
		if code, err := strconv.Atoi(exitCode); err == nil {
			c.ensureBudgetsConfig()
			c.Cost.Budgets.Global.ExitCode = &code
		}
	}

	// Analyzer threshold overrides
	if maxCost := os.Getenv("FINFOCUS_MAX_MONTHLY_COST"); maxCost != "" {
		if cost, err := strconv.ParseFloat(maxCost, 64); err == nil {
			c.Analyzer.MaxMonthlyCost = cost
		} else {
			log.Debug().
				Str("env_var", "FINFOCUS_MAX_MONTHLY_COST").
				Str("value", maxCost).
				Err(err).
				Msg("failed to parse max monthly cost, using default")
		}
	}
	if enforcement := os.Getenv("FINFOCUS_ENFORCEMENT"); enforcement != "" {
		c.Analyzer.Enforcement = enforcement
	}

	// Plugin overrides (FINFOCUS_PLUGIN_<NAME>_<KEY>=value)
	c.applyPluginEnv(pluginNames, environ, PluginEnvPrefix)

	// Plugin directory override (FINFOCUS_PLUGIN_DIR takes highest precedence, #752).
	if pluginDir := os.Getenv("FINFOCUS_PLUGIN_DIR"); pluginDir != "" {
		c.PluginDir = pluginDir
	}
}

// applyCacheLRUOverrides copies the optional memory-tier settings from the
// environment. An empty or unparsable value leaves the config-file setting.
// A non-negative max-items value is stored as given; zero means the cache
// package's default capacity.
func (c *Config) applyCacheLRUOverrides() {
	if raw := os.Getenv(CacheEnvLRUEnabled); raw != "" {
		if enabled, err := strconv.ParseBool(raw); err == nil {
			c.Cost.Cache.LRUEnabled = enabled
		}
	}
	if raw := os.Getenv(CacheEnvLRUMaxItems); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			c.Cost.Cache.LRUMaxItems = n
		}
	}
}

// applyLegacyEnvOverrides handles backward compatibility for PULUMICOST_ variables.
func (c *Config) applyLegacyEnvOverrides(pluginNames pluginEnvNames, environ []string) {
	if format := os.Getenv("PULUMICOST_OUTPUT_FORMAT"); format != "" {
		c.Output.DefaultFormat = format
	}
	if precision := os.Getenv("PULUMICOST_OUTPUT_PRECISION"); precision != "" {
		if p, err := strconv.Atoi(precision); err == nil {
			c.Output.Precision = p
		}
	}
	if level := os.Getenv("PULUMICOST_LOG_LEVEL"); level != "" {
		c.Logging.Level = level
	}
	if format := os.Getenv("PULUMICOST_LOG_FORMAT"); format != "" {
		c.Logging.Format = format
	}
	if logFile := os.Getenv("PULUMICOST_LOG_FILE"); logFile != "" {
		c.Logging.File = logFile
	}

	c.applyPluginEnv(pluginNames, environ, legacyPluginEnvPrefix)
}

// Helper methods for setting values.
func (c *Config) setOutputValue(parts []string, value string) error {
	if len(parts) != 1 {
		return errors.New("invalid output key")
	}

	switch parts[0] {
	case "default_format":
		c.Output.DefaultFormat = value
	case "precision":
		p, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("precision must be a number: %w", err)
		}
		c.Output.Precision = p
	default:
		return fmt.Errorf("unknown output setting: %s", parts[0])
	}

	return nil
}

func (c *Config) setPluginValue(parts []string, value string) error {
	if len(parts) < minPluginKeyParts {
		return errors.New("plugin key must be in format plugins.<name>.<key>")
	}

	pluginName := parts[0]
	configKey := strings.Join(parts[1:], ".")

	if c.Plugins == nil {
		c.Plugins = make(map[string]PluginConfig)
	}

	if c.Plugins[pluginName].Config == nil {
		c.Plugins[pluginName] = PluginConfig{Config: make(map[string]any)}
	}

	c.Plugins[pluginName].Config[configKey] = value
	return nil
}

func (c *Config) setLoggingValue(parts []string, value string) error {
	if len(parts) != 1 {
		return errors.New("invalid logging key")
	}

	switch parts[0] {
	case "level":
		c.Logging.Level = value
	case "file":
		c.Logging.File = value
	default:
		return fmt.Errorf("unknown logging setting: %s", parts[0])
	}

	return nil
}

// Helper methods for getting values.
func (c *Config) getOutputValue(parts []string) (any, error) {
	if len(parts) != 1 {
		return nil, errors.New("invalid output key")
	}

	switch parts[0] {
	case "default_format":
		return c.Output.DefaultFormat, nil
	case "precision":
		return c.Output.Precision, nil
	default:
		return nil, fmt.Errorf("unknown output setting: %s", parts[0])
	}
}

func (c *Config) getPluginValue(parts []string) (any, error) {
	if len(parts) < 1 {
		return c.Plugins, nil
	}

	pluginName := parts[0]
	plugin, exists := c.Plugins[pluginName]
	if !exists {
		return nil, fmt.Errorf("plugin not found: %s", pluginName)
	}

	if len(parts) == 1 {
		return plugin.Config, nil
	}

	configKey := strings.Join(parts[1:], ".")
	value, exists := plugin.Config[configKey]
	if !exists {
		return nil, fmt.Errorf("config key not found: %s", configKey)
	}

	return value, nil
}

func (c *Config) getLoggingValue(parts []string) (any, error) {
	if len(parts) != 1 {
		return nil, errors.New("invalid logging key")
	}

	switch parts[0] {
	case "level":
		return c.Logging.Level, nil
	case "file":
		return c.Logging.File, nil
	default:
		return nil, fmt.Errorf("unknown logging setting: %s", parts[0])
	}
}

// Helper methods for plugin_host values.
func (c *Config) setPluginHostValue(parts []string, value string) error {
	if len(parts) != 1 {
		return errors.New("invalid plugin_host key")
	}

	switch parts[0] {
	case "strict_compatibility":
		boolVal, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("strict_compatibility must be a boolean: %w", err)
		}
		c.PluginHostConfig.StrictCompatibility = boolVal
	case "auto_install":
		boolVal, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("auto_install must be a boolean: %w", err)
		}
		c.PluginHostConfig.AutoInstall = boolVal
	default:
		return fmt.Errorf("unknown plugin_host setting: %s", parts[0])
	}

	return nil
}

func (c *Config) getPluginHostValue(parts []string) (any, error) {
	if len(parts) != 1 {
		return nil, errors.New("invalid plugin_host key")
	}

	switch parts[0] {
	case "strict_compatibility":
		return c.PluginHostConfig.StrictCompatibility, nil
	case "auto_install":
		return c.PluginHostConfig.AutoInstall, nil
	default:
		return nil, fmt.Errorf("unknown plugin_host setting: %s", parts[0])
	}
}

// Helper methods for cost values.
func (c *Config) setCostValue(parts []string, value string) error {
	if len(parts) < 1 {
		return errors.New("invalid cost key")
	}

	switch parts[0] {
	case "budgets":
		return c.setCostBudgetsValue(parts[1:], value)
	default:
		return fmt.Errorf("unknown cost setting: %s", parts[0])
	}
}

func (c *Config) setCostBudgetsValue(parts []string, value string) error {
	field, legacy, err := budgetField(parts)
	if err != nil {
		return err
	}
	if legacy {
		warnLegacyBudgetKey(field)
	}
	c.ensureBudgetsConfig()
	return setBudgetField(c.Cost.Budgets.Global, field, value)
}

// ensureBudgetsConfig ensures that the Budgets and Global structures are initialized.
func (c *Config) ensureBudgetsConfig() {
	if c.Cost.Budgets == nil {
		c.Cost.Budgets = &BudgetsConfig{}
	}
	if c.Cost.Budgets.Global == nil {
		c.Cost.Budgets.Global = &ScopedBudget{}
	}
}

func (c *Config) getCostValue(parts []string) (any, error) {
	if len(parts) < 1 {
		return c.Cost, nil
	}

	switch parts[0] {
	case "budgets":
		return c.getCostBudgetsValue(parts[1:])
	case "history":
		return c.getCostHistoryValue(parts[1:])
	case "projected":
		return c.getCostProjectedValue(parts[1:])
	default:
		return nil, fmt.Errorf("unknown cost setting: %s", parts[0])
	}
}

// getCostProjectedValue reads cost.projected. An unset basis reads as list,
// its default; a saved value is returned as written, even when invalid.
func (c *Config) getCostProjectedValue(parts []string) (any, error) {
	if len(parts) == 0 {
		return c.Cost.Projected, nil
	}
	switch strings.Join(parts, ".") {
	case "basis":
		if c.Cost.Projected.Basis == "" {
			return string(ProjectedBasisList), nil
		}
		return c.Cost.Projected.Basis, nil
	default:
		return nil, fmt.Errorf("unknown cost.projected setting: %s", strings.Join(parts, "."))
	}
}

func (c *Config) getCostHistoryValue(parts []string) (any, error) {
	if len(parts) == 0 {
		return c.Cost.History, nil
	}
	switch strings.Join(parts, ".") {
	case "enabled":
		return c.Cost.History.IsEnabled(), nil
	case "retention_days":
		return c.Cost.History.GetRetentionDays(), nil
	case "directory":
		return c.Cost.History.Directory, nil
	case "pulumi_cloud":
		return c.Cost.History.PulumiCloud, nil
	case "pulumi_cloud.enabled":
		return c.Cost.History.PulumiCloud.Enabled.String(), nil
	default:
		return nil, fmt.Errorf("unknown cost.history setting: %s", strings.Join(parts, "."))
	}
}

func (c *Config) getCostBudgetsValue(parts []string) (any, error) {
	if len(parts) < 1 {
		return c.Cost.Budgets, nil
	}

	field, legacy, err := budgetField(parts)
	if err != nil {
		return nil, err
	}
	if c.Cost.Budgets == nil || c.Cost.Budgets.Global == nil {
		return nil, errors.New("no budget configured")
	}
	if legacy {
		warnLegacyBudgetKey(field)
	}
	return getBudgetField(c.Cost.Budgets.Global, field)
}

// budgetField is the single table of cost.budgets keys that set and get share.
// Flat amount, currency, and period are legacy aliases of the global scope.
func budgetField(parts []string) (string, bool, error) {
	if len(parts) == 0 {
		return "", false, errors.New("invalid cost.budgets key")
	}
	if len(parts) == 2 && parts[0] == "global" {
		if _, known := lookupBudgetField(parts[1]); !known {
			return "", false, fmt.Errorf("unknown cost.budgets setting: %s", parts[1])
		}
		return parts[1], false, nil
	}
	if len(parts) != 1 {
		return "", false, fmt.Errorf("unknown cost.budgets setting: %s", parts[0])
	}
	if parts[0] == fieldAlerts {
		return "", false, errors.New("cost.budgets.alerts must be configured via YAML")
	}
	if _, known := lookupBudgetField(parts[0]); !known {
		return "", false, fmt.Errorf("unknown cost.budgets setting: %s", parts[0])
	}
	return parts[0], true, nil
}

func warnLegacyBudgetKey(field string) {
	log.Warn().
		Str("key", "cost.budgets."+field).
		Str("replacement", "cost.budgets.global."+field).
		Msg("flat cost.budgets key is deprecated; use the global scope")
}

type budgetFieldDef struct {
	name string
	set  func(*ScopedBudget, string) error
	get  func(*ScopedBudget) any
}

func budgetFieldDefs() []budgetFieldDef {
	return []budgetFieldDef{
		{
			name: fieldAmount,
			set: func(b *ScopedBudget, value string) error {
				amount, err := strconv.ParseFloat(value, 64)
				if err != nil {
					return fmt.Errorf("amount must be a number: %w", err)
				}
				b.Amount = amount
				return nil
			},
			get: func(b *ScopedBudget) any { return b.Amount },
		},
		{
			name: fieldCurrency,
			set:  func(b *ScopedBudget, value string) error { b.Currency = value; return nil },
			get:  func(b *ScopedBudget) any { return b.Currency },
		},
		{
			name: fieldPeriod,
			set:  func(b *ScopedBudget, value string) error { b.Period = value; return nil },
			get:  func(b *ScopedBudget) any { return b.GetPeriod() },
		},
	}
}

func lookupBudgetField(field string) (budgetFieldDef, bool) {
	for _, def := range budgetFieldDefs() {
		if def.name == field {
			return def, true
		}
	}
	return budgetFieldDef{}, false
}

func setBudgetField(budget *ScopedBudget, field, value string) error {
	def, ok := lookupBudgetField(field)
	if !ok {
		return fmt.Errorf("unknown cost.budgets setting: %s", field)
	}
	return def.set(budget, value)
}

func getBudgetField(budget *ScopedBudget, field string) (any, error) {
	def, ok := lookupBudgetField(field)
	if !ok {
		return nil, fmt.Errorf("unknown cost.budgets setting: %s", field)
	}
	return def.get(budget), nil
}

// GetOutputFormat selects the output format, preferring the provided userChoice over the configured default.
// It returns userChoice if non-empty; otherwise it returns the DefaultFormat from the global configuration.
func GetOutputFormat(userChoice string) string {
	// If user provided a format, use it
	if userChoice != "" {
		return userChoice
	}

	// Try to get default from configuration (use singleton to avoid side effects)
	cfg := GetGlobalConfig()
	return cfg.Output.DefaultFormat
}

// UpdateConfig controls automatic plugin release lookups.
type UpdateConfig struct {
	Check bool `yaml:"check" json:"check"`
}

func (c *Config) setUpdatesValue(parts []string, value string) error {
	if len(parts) != 1 || parts[0] != "check" {
		return fmt.Errorf("unknown updates setting: %s", strings.Join(parts, "."))
	}
	enabled, err := strconv.ParseBool(value)
	if err != nil {
		return fmt.Errorf("invalid updates.check %q: %w", value, err)
	}
	c.Updates.Check = enabled
	return nil
}

func (c *Config) getUpdatesValue(parts []string) (any, error) {
	if len(parts) != 1 || parts[0] != "check" {
		return nil, fmt.Errorf("unknown updates setting: %s", strings.Join(parts, "."))
	}
	return c.Updates.Check, nil
}
