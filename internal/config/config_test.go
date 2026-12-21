package config

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
)

// stubHome sets up an isolated HOME directory for testing to prevent
// tests from reading/writing the real ~/.finfocus directory.
func stubHome(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)  // Windows
	t.Setenv("FINFOCUS_HOME", "") // Prevent real FINFOCUS_HOME from leaking into tests
}

//nolint:paralleltest // t.Setenv changes the process-wide environment (via stubHome)
func TestConfig_NewAndDefaults(t *testing.T) {
	stubHome(t)
	cfg := New()

	assert.Equal(t, "table", cfg.Output.DefaultFormat)
	assert.Equal(t, 2, cfg.Output.Precision)
	assert.Equal(t, "info", cfg.Logging.Level)
	assert.NotEmpty(t, cfg.Logging.File)
	assert.NotNil(t, cfg.Plugins)
	assert.NotEmpty(t, cfg.PluginDir)
	assert.NotEmpty(t, cfg.SpecDir)
}

//nolint:paralleltest // t.Setenv changes the process-wide environment (via stubHome)
func TestConfig_NewStrict(t *testing.T) {
	t.Run("success with no config file", func(t *testing.T) {
		stubHome(t)
		cfg, err := NewStrict()

		require.NoError(t, err)
		assert.NotNil(t, cfg)
		assert.Equal(t, "table", cfg.Output.DefaultFormat)
		assert.Equal(t, "info", cfg.Logging.Level)
	})

	t.Run("success with valid config file", func(t *testing.T) {
		stubHome(t)

		// Create a valid config file
		cfg := New()
		cfg.Output.DefaultFormat = "json"
		err := cfg.Save()
		require.NoError(t, err)

		// NewStrict should load the config successfully
		strictCfg, err := NewStrict()
		require.NoError(t, err)
		assert.NotNil(t, strictCfg)
		assert.Equal(t, "json", strictCfg.Output.DefaultFormat)
	})

	t.Run("failure with corrupted config file", func(t *testing.T) {
		stubHome(t)

		// Create a corrupted config file
		configDir := filepath.Join(os.Getenv("HOME"), ".finfocus")
		err := os.MkdirAll(configDir, 0755)
		require.NoError(t, err)

		configPath := filepath.Join(configDir, "config.yaml")
		err = os.WriteFile(configPath, []byte("invalid: yaml: content: [unclosed"), 0644)
		require.NoError(t, err)

		// NewStrict should fail with corrupted config
		cfg, err := NewStrict()
		require.Error(t, err)
		assert.Nil(t, cfg)
		assert.Contains(t, err.Error(), "corrupted")
	})
}

//nolint:paralleltest // ResetGlobalConfigForTest resets the process-wide global config singleton
func TestGetOutputFormat(t *testing.T) {
	// Reset global config for clean state
	ResetGlobalConfigForTest()

	t.Run("returns user choice when provided", func(t *testing.T) {
		result := GetOutputFormat("json")
		assert.Equal(t, "json", result)
	})

	t.Run("returns config default when no user choice", func(t *testing.T) {
		// Set a custom default format
		cfg := GetGlobalConfig()
		cfg.Output.DefaultFormat = "table"

		result := GetOutputFormat("")
		assert.Equal(t, "table", result)
	})
}

//nolint:paralleltest // t.Setenv changes the process-wide environment (via stubHome)
func TestConfig_SetGetValues(t *testing.T) {
	stubHome(t)
	cfg := New()

	// Test output values
	err := cfg.Set("output.default_format", "json")
	require.NoError(t, err)

	value, err := cfg.Get("output.default_format")
	require.NoError(t, err)
	assert.Equal(t, "json", value)

	err = cfg.Set("output.precision", "4")
	require.NoError(t, err)

	value, err = cfg.Get("output.precision")
	require.NoError(t, err)
	assert.Equal(t, 4, value)

	// Test plugin values
	err = cfg.Set("plugins.aws.region", "us-west-2")
	require.NoError(t, err)

	value, err = cfg.Get("plugins.aws.region")
	require.NoError(t, err)
	assert.Equal(t, "us-west-2", value)

	// Test logging values
	err = cfg.Set("logging.level", "debug")
	require.NoError(t, err)

	value, err = cfg.Get("logging.level")
	require.NoError(t, err)
	assert.Equal(t, "debug", value)

	// Test plugin_host values
	err = cfg.Set("plugin_host.strict_compatibility", "true")
	require.NoError(t, err)

	value, err = cfg.Get("plugin_host.strict_compatibility")
	require.NoError(t, err)
	assert.Equal(t, true, value)

	// Test setting to false
	err = cfg.Set("plugin_host.strict_compatibility", "false")
	require.NoError(t, err)

	value, err = cfg.Get("plugin_host.strict_compatibility")
	require.NoError(t, err)
	assert.Equal(t, false, value)
}

//nolint:paralleltest // t.Setenv changes the process-wide environment (via stubHome)
func TestConfig_SetErrors(t *testing.T) {
	stubHome(t)
	cfg := New()

	// Invalid section
	err := cfg.Set("invalid.key", "value")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown configuration section")

	// Invalid output key
	err = cfg.Set("output.invalid", "value")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown output setting")

	// Invalid precision value
	err = cfg.Set("output.precision", "invalid")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "precision must be a number")

	// Invalid plugin key format
	err = cfg.Set("plugins.aws", "value")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "plugin key must be in format")

	// Invalid plugin_host key
	err = cfg.Set("plugin_host.invalid", "true")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown plugin_host setting")

	// Invalid plugin_host strict_compatibility value
	err = cfg.Set("plugin_host.strict_compatibility", "not-a-bool")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "strict_compatibility must be a boolean")
}

//nolint:paralleltest // t.Setenv changes the process-wide environment (via stubHome)
func TestConfig_GetErrors(t *testing.T) {
	stubHome(t)
	cfg := New()

	// Unknown section
	_, err := cfg.Get("invalid.key")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown configuration section")

	// Unknown output key
	_, err = cfg.Get("output.invalid")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown output setting")

	// Unknown plugin
	_, err = cfg.Get("plugins.nonexistent.key")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "plugin not found")

	// Unknown plugin_host key
	_, err = cfg.Get("plugin_host.invalid")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown plugin_host setting")
}

//nolint:paralleltest // t.Setenv changes the process-wide environment (via stubHome)
func TestConfig_Validation(t *testing.T) {
	stubHome(t)
	cfg := New()

	// Valid configuration should pass
	err := cfg.Validate()
	require.NoError(t, err)

	// Invalid output format
	cfg.Output.DefaultFormat = "invalid"
	err = cfg.Validate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid output format")

	// Reset and test invalid precision
	cfg.Output.DefaultFormat = "table"
	cfg.Output.Precision = -1
	err = cfg.Validate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid precision")

	// Reset and test invalid log level
	cfg.Output.Precision = 2
	cfg.Logging.Level = "invalid"
	err = cfg.Validate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid log level")
}

func TestConfig_SaveLoad(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()

	cfg := &Config{
		Output: OutputConfig{
			DefaultFormat: "json",
			Precision:     4,
		},
		Plugins: map[string]PluginConfig{
			"aws": {Config: map[string]interface{}{"region": "us-west-2"}},
		},
		Logging: LoggingConfig{
			Level: "debug",
			File:  filepath.Join(t.TempDir(), "test.log"),
		},
		configPath: filepath.Join(tmpDir, "config.yaml"),
	}

	// Save configuration
	err := cfg.Save()
	require.NoError(t, err)

	// Load configuration
	cfg2 := &Config{
		configPath: cfg.configPath,
	}
	err = cfg2.Load()
	require.NoError(t, err)

	assert.Equal(t, cfg.Output.DefaultFormat, cfg2.Output.DefaultFormat)
	assert.Equal(t, cfg.Output.Precision, cfg2.Output.Precision)
	assert.Equal(t, cfg.Logging.Level, cfg2.Logging.Level)
	assert.Equal(t, cfg.Logging.File, cfg2.Logging.File)
	assert.Len(t, cfg2.Plugins, len(cfg.Plugins))

	awsConfig, exists := cfg2.Plugins["aws"]
	assert.True(t, exists)
	assert.Equal(t, "us-west-2", awsConfig.Config["region"])
}

//nolint:paralleltest // t.Setenv changes the process-wide environment (via stubHome)
func TestConfig_List(t *testing.T) {
	stubHome(t)
	cfg := New()
	cfg.Set("plugins.aws.region", "us-west-2")
	cfg.Set("output.default_format", "json")

	list := cfg.List()

	assert.Contains(t, list, "output")
	assert.Contains(t, list, "plugins")
	assert.Contains(t, list, "logging")

	output := list["output"].(OutputConfig)
	assert.Equal(t, "json", output.DefaultFormat)
}

//nolint:paralleltest // t.Setenv changes the process-wide environment (via stubHome)
func TestConfig_PluginMethods(t *testing.T) {
	stubHome(t)
	cfg := New()

	// Test GetPluginConfig for non-existent plugin
	config, err := cfg.GetPluginConfig("nonexistent")
	require.NoError(t, err)
	assert.Empty(t, config)

	// Test SetPluginConfig
	pluginConfig := map[string]interface{}{
		"region":  "us-east-1",
		"profile": "production",
	}
	cfg.SetPluginConfig("aws", pluginConfig)

	// Test GetPluginConfig for existing plugin
	retrievedConfig, err := cfg.GetPluginConfig("aws")
	require.NoError(t, err)
	assert.Equal(t, pluginConfig, retrievedConfig)
}

func TestConfig_EnvironmentOverrides(t *testing.T) {
	// Set environment variables
	customLogFile := filepath.Join(t.TempDir(), "custom.log")
	t.Setenv("FINFOCUS_OUTPUT_FORMAT", "json")
	t.Setenv("FINFOCUS_OUTPUT_PRECISION", "5")
	t.Setenv("FINFOCUS_LOG_LEVEL", "debug")
	t.Setenv("FINFOCUS_LOG_FILE", customLogFile)
	t.Setenv("FINFOCUS_PLUGIN_AWS_REGION", "eu-west-1")
	t.Setenv("FINFOCUS_PLUGIN_AWS_PROFILE", "test")

	stubHome(t)
	cfg := New()

	assert.Equal(t, "json", cfg.Output.DefaultFormat)
	assert.Equal(t, 5, cfg.Output.Precision)
	assert.Equal(t, "debug", cfg.Logging.Level)
	assert.Equal(t, customLogFile, cfg.Logging.File)

	awsConfig, exists := cfg.Plugins["aws"]
	assert.True(t, exists)
	assert.Equal(t, "eu-west-1", awsConfig.Config["region"])
	assert.Equal(t, "test", awsConfig.Config["profile"])
}

//nolint:paralleltest // t.Setenv changes the process-wide environment (via stubHome)
func TestConfig_BackwardCompatibility(t *testing.T) {
	stubHome(t)
	cfg := New()

	// Test legacy methods still work
	assert.NotEmpty(t, cfg.PluginDir)
	assert.NotEmpty(t, cfg.SpecDir)

	pluginPath := cfg.PluginPath("test-plugin", "1.0.0")
	assert.Contains(t, pluginPath, "test-plugin")
	assert.Contains(t, pluginPath, "1.0.0")
}

// T044: Unit test for configuration precedence (CLI > env > config).
func TestConfig_Precedence_EnvOverridesConfigFile(t *testing.T) {
	// Create a temporary config file with specific values
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".finfocus", "config.yaml")
	err := os.MkdirAll(filepath.Dir(configPath), 0700)
	require.NoError(t, err)

	configContent := `
logging:
  level: error
  format: json
`
	err = os.WriteFile(configPath, []byte(configContent), 0600)
	require.NoError(t, err)

	// Set HOME to use our test config
	t.Setenv("HOME", tmpDir)
	t.Setenv("USERPROFILE", tmpDir)

	// Set environment variables that should override config file
	t.Setenv("FINFOCUS_LOG_LEVEL", "debug")
	t.Setenv("FINFOCUS_LOG_FORMAT", "text")

	cfg := New()

	// Environment should override config file values
	assert.Equal(t, "debug", cfg.Logging.Level, "env should override config file level")
	assert.Equal(t, "text", cfg.Logging.Format, "env should override config file format")
}

// T045: Unit test for FINFOCUS_LOG_LEVEL environment variable.
func TestConfig_FINFOCUS_LOG_LEVEL_EnvVar(t *testing.T) {
	stubHome(t)

	// Test various log levels via environment variable
	tests := []struct {
		envValue      string
		expectedLevel string
	}{
		{"debug", "debug"},
		{"info", "info"},
		{"warn", "warn"},
		{"error", "error"},
		{"trace", "trace"},
	}

	for _, tt := range tests {
		t.Run(tt.envValue, func(t *testing.T) {
			t.Setenv("FINFOCUS_LOG_LEVEL", tt.envValue)

			cfg := New()
			assert.Equal(t, tt.expectedLevel, cfg.Logging.Level)
		})
	}
}

// T046: Unit test for FINFOCUS_LOG_FORMAT environment variable.
func TestConfig_FINFOCUS_LOG_FORMAT_EnvVar(t *testing.T) {
	stubHome(t)

	// Test various log formats via environment variable
	// Note: Only "json" and "text" are valid formats per isValidFormat()
	tests := []struct {
		envValue       string
		expectedFormat string
	}{
		{"json", "json"},
		{"text", "text"},
	}

	for _, tt := range tests {
		t.Run(tt.envValue, func(t *testing.T) {
			t.Setenv("FINFOCUS_LOG_FORMAT", tt.envValue)

			cfg := New()
			assert.Equal(t, tt.expectedFormat, cfg.Logging.Format)
		})
	}
}

// T047: Unit test for invalid log level fallback to INFO.
//
//nolint:paralleltest // t.Setenv changes the process-wide environment (via stubHome)
func TestConfig_InvalidLogLevel_Validation(t *testing.T) {
	stubHome(t)
	cfg := New()

	// Set an invalid log level
	cfg.Logging.Level = "invalid_level"

	// Validation should fail with invalid level
	err := cfg.Validate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid log level")
}

// Test that defaults work correctly when no env vars are set.
func TestConfig_Defaults_NoEnvVars(t *testing.T) {
	// Clear all relevant env vars
	t.Setenv("FINFOCUS_LOG_LEVEL", "")
	t.Setenv("FINFOCUS_LOG_FORMAT", "")
	t.Setenv("FINFOCUS_LOG_FILE", "")
	t.Setenv("FINFOCUS_OUTPUT_FORMAT", "")
	t.Setenv("FINFOCUS_OUTPUT_PRECISION", "")

	stubHome(t)
	cfg := New()

	// Should have default values
	assert.Equal(t, "info", cfg.Logging.Level)
	assert.Equal(t, "text", cfg.Logging.Format)
	assert.Equal(t, "table", cfg.Output.DefaultFormat)
	assert.Equal(t, 2, cfg.Output.Precision)
}

// T011: Test PULUMI_HOME precedence for config path resolution.
// When PULUMI_HOME is set, config should be loaded from $PULUMI_HOME/finfocus/.
func TestConfig_PULUMI_HOME_Precedence(t *testing.T) {
	t.Run("PULUMI_HOME set - uses finfocus subdir", func(t *testing.T) {
		// Create a fake PULUMI_HOME with a config file
		pulumiHome := t.TempDir()
		finfocusDir := filepath.Join(pulumiHome, "finfocus")
		err := os.MkdirAll(finfocusDir, 0700)
		require.NoError(t, err)

		// Create a config file with a distinctive value
		configContent := `
output:
  default_format: ndjson
  precision: 7
`
		configPath := filepath.Join(finfocusDir, "config.yaml")
		err = os.WriteFile(configPath, []byte(configContent), 0600)
		require.NoError(t, err)

		// Set up environment
		t.Setenv("PULUMI_HOME", pulumiHome)
		stubHome(t) // Set HOME to something else to ensure PULUMI_HOME takes precedence

		cfg := New()

		// Config should come from PULUMI_HOME/finfocus/
		assert.Equal(t, "ndjson", cfg.Output.DefaultFormat, "should use config from PULUMI_HOME")
		assert.Equal(t, 7, cfg.Output.Precision, "should use precision from PULUMI_HOME config")
	})

	t.Run("PULUMI_HOME not set - uses default HOME path", func(t *testing.T) {
		// Create a fake HOME with a config file
		homeDir := t.TempDir()
		finfocusDir := filepath.Join(homeDir, ".finfocus")
		err := os.MkdirAll(finfocusDir, 0700)
		require.NoError(t, err)

		// Create a config file with a distinctive value
		configContent := `
output:
  default_format: json
  precision: 3
`
		configPath := filepath.Join(finfocusDir, "config.yaml")
		err = os.WriteFile(configPath, []byte(configContent), 0600)
		require.NoError(t, err)

		// Ensure PULUMI_HOME is NOT set
		t.Setenv("PULUMI_HOME", "")
		t.Setenv("HOME", homeDir)
		t.Setenv("USERPROFILE", homeDir) // Windows

		cfg := New()

		// Config should come from HOME/.finfocus/
		assert.Equal(t, "json", cfg.Output.DefaultFormat, "should use config from HOME/.finfocus")
		assert.Equal(t, 3, cfg.Output.Precision, "should use precision from HOME config")
	})

	t.Run("PULUMI_HOME set but no config file - uses defaults", func(t *testing.T) {
		// Create a fake PULUMI_HOME without config file
		pulumiHome := t.TempDir()

		t.Setenv("PULUMI_HOME", pulumiHome)
		stubHome(t)

		cfg := New()

		// Should use defaults
		assert.Equal(t, "table", cfg.Output.DefaultFormat, "should use default format")
		assert.Equal(t, 2, cfg.Output.Precision, "should use default precision")
	})

	t.Run("PULUMI_HOME takes precedence over HOME", func(t *testing.T) {
		// Create both PULUMI_HOME and HOME with different config files
		pulumiHome := t.TempDir()
		homeDir := t.TempDir()

		// Create PULUMI_HOME config
		finfocusDirPulumi := filepath.Join(pulumiHome, "finfocus")
		err := os.MkdirAll(finfocusDirPulumi, 0700)
		require.NoError(t, err)
		pulumiConfig := `
output:
  default_format: ndjson
`
		err = os.WriteFile(filepath.Join(finfocusDirPulumi, "config.yaml"), []byte(pulumiConfig), 0600)
		require.NoError(t, err)

		// Create HOME config with different value
		finfocusDirHome := filepath.Join(homeDir, ".finfocus")
		err = os.MkdirAll(finfocusDirHome, 0700)
		require.NoError(t, err)
		homeConfig := `
output:
  default_format: json
`
		err = os.WriteFile(filepath.Join(finfocusDirHome, "config.yaml"), []byte(homeConfig), 0600)
		require.NoError(t, err)

		// Set both
		t.Setenv("PULUMI_HOME", pulumiHome)
		t.Setenv("HOME", homeDir)
		t.Setenv("USERPROFILE", homeDir)

		cfg := New()

		// PULUMI_HOME should win
		assert.Equal(t, "ndjson", cfg.Output.DefaultFormat, "PULUMI_HOME should take precedence over HOME")
	})
}

// TestConfig_Compatibility tests legacy environment variable support.
func TestConfig_Compatibility(t *testing.T) {
	t.Run("legacy env vars ignored by default", func(t *testing.T) {
		t.Setenv("FINFOCUS_COMPAT", "")
		t.Setenv("PULUMICOST_LOG_LEVEL", "debug")
		stubHome(t)
		cfg := New()
		assert.Equal(t, "info", cfg.Logging.Level)
	})

	t.Run("legacy env vars respected when FINFOCUS_COMPAT=1", func(t *testing.T) {
		t.Logf("pluginsdk.EnvLogLevel: %s", pluginsdk.EnvLogLevel)
		t.Setenv("FINFOCUS_COMPAT", "1")
		t.Setenv("PULUMICOST_LOG_LEVEL", "debug")
		stubHome(t)
		cfg := New()
		assert.Equal(t, "debug", cfg.Logging.Level)
	})

	t.Run("FINFOCUS_ takes precedence over PULUMICOST_ even with compat", func(t *testing.T) {
		t.Setenv("FINFOCUS_COMPAT", "1")
		t.Setenv("FINFOCUS_LOG_LEVEL", "warn")
		t.Setenv("PULUMICOST_LOG_LEVEL", "debug")
		stubHome(t)
		cfg := New()
		assert.Equal(t, "warn", cfg.Logging.Level)
	})
}

// TestResolveConfigDir tests the config directory resolution logic.
func TestResolveConfigDir(t *testing.T) {
	t.Run("with PULUMI_HOME", func(t *testing.T) {
		pulumiHome := "/fake/pulumi/home"
		t.Setenv("PULUMI_HOME", pulumiHome)
		stubHome(t)

		dir := ResolveConfigDir()
		assert.Equal(t, filepath.Join(pulumiHome, "finfocus"), dir)
	})

	t.Run("without PULUMI_HOME", func(t *testing.T) {
		t.Setenv("PULUMI_HOME", "")
		homeDir := t.TempDir()
		t.Setenv("HOME", homeDir)
		t.Setenv("USERPROFILE", homeDir)

		dir := ResolveConfigDir()
		assert.Equal(t, filepath.Join(homeDir, ".finfocus"), dir)
	})

	t.Run("fallback when HOME is unset", func(t *testing.T) {
		// This tests the fallback when os.UserHomeDir() fails
		t.Setenv("PULUMI_HOME", "")
		t.Setenv("HOME", "")
		t.Setenv("USERPROFILE", "")

		dir := ResolveConfigDir()
		// Should not return empty string or root directory - should use CWD fallback
		assert.NotEmpty(t, dir)
		assert.NotEqual(t, "/", dir)
		assert.NotEqual(t, "\\", dir)
		assert.Contains(t, dir, ".finfocus")
	})
}

// =============================================================================
// Budget Exit Environment Variable Tests (Issue #219 - Phase 4)
// =============================================================================

// T028: Unit test for FINFOCUS_BUDGET_EXIT_ON_THRESHOLD=true enables exit.
func TestConfig_FINFOCUS_BUDGET_EXIT_ON_THRESHOLD_True(t *testing.T) {
	stubHome(t)
	t.Setenv("FINFOCUS_BUDGET_EXIT_ON_THRESHOLD", "true")

	cfg := New()
	require.NotNil(t, cfg.Cost.Budgets)
	require.NotNil(t, cfg.Cost.Budgets.Global)
	require.NotNil(t, cfg.Cost.Budgets.Global.ExitOnThreshold)
	require.True(t, *cfg.Cost.Budgets.Global.ExitOnThreshold,
		"FINFOCUS_BUDGET_EXIT_ON_THRESHOLD=true should enable exit")
}

// T029: Unit test for FINFOCUS_BUDGET_EXIT_ON_THRESHOLD=1 enables exit.
func TestConfig_FINFOCUS_BUDGET_EXIT_ON_THRESHOLD_One(t *testing.T) {
	stubHome(t)
	t.Setenv("FINFOCUS_BUDGET_EXIT_ON_THRESHOLD", "1")

	cfg := New()
	require.NotNil(t, cfg.Cost.Budgets)
	require.NotNil(t, cfg.Cost.Budgets.Global)
	require.NotNil(t, cfg.Cost.Budgets.Global.ExitOnThreshold)
	require.True(t, *cfg.Cost.Budgets.Global.ExitOnThreshold,
		"FINFOCUS_BUDGET_EXIT_ON_THRESHOLD=1 should enable exit")
}

// T030: Unit test for FINFOCUS_BUDGET_EXIT_ON_THRESHOLD=false disables exit.
func TestConfig_FINFOCUS_BUDGET_EXIT_ON_THRESHOLD_False(t *testing.T) {
	stubHome(t)
	t.Setenv("FINFOCUS_BUDGET_EXIT_ON_THRESHOLD", "false")

	cfg := New()
	require.NotNil(t, cfg.Cost.Budgets)
	require.NotNil(t, cfg.Cost.Budgets.Global)
	require.NotNil(t, cfg.Cost.Budgets.Global.ExitOnThreshold)
	assert.False(t, *cfg.Cost.Budgets.Global.ExitOnThreshold,
		"FINFOCUS_BUDGET_EXIT_ON_THRESHOLD=false should disable exit")
}

// T031: Unit test for FINFOCUS_BUDGET_EXIT_CODE=42 sets exit code.
func TestConfig_FINFOCUS_BUDGET_EXIT_CODE(t *testing.T) {
	stubHome(t)
	t.Setenv("FINFOCUS_BUDGET_EXIT_CODE", "42")

	cfg := New()
	require.NotNil(t, cfg.Cost.Budgets)
	require.NotNil(t, cfg.Cost.Budgets.Global)
	require.NotNil(t, cfg.Cost.Budgets.Global.ExitCode)
	assert.Equal(t, 42, *cfg.Cost.Budgets.Global.ExitCode,
		"FINFOCUS_BUDGET_EXIT_CODE should set the exit code")
}

// T032: Unit test for env var overriding config file value.
func TestConfig_Budget_EnvOverridesConfigFile(t *testing.T) {
	// Create a temporary config file with exit_on_threshold: false
	tmpDir := t.TempDir()
	configDir := filepath.Join(tmpDir, ".finfocus")
	err := os.MkdirAll(configDir, 0700)
	require.NoError(t, err)

	// Use the new hierarchical budget format
	configContent := `
cost:
  budgets:
    global:
      amount: 1000
      currency: USD
      exit_on_threshold: false
      exit_code: 1
`
	err = os.WriteFile(filepath.Join(configDir, "config.yaml"), []byte(configContent), 0600)
	require.NoError(t, err)

	t.Setenv("HOME", tmpDir)
	t.Setenv("USERPROFILE", tmpDir)
	t.Setenv("FINFOCUS_BUDGET_EXIT_ON_THRESHOLD", "true")
	t.Setenv("FINFOCUS_BUDGET_EXIT_CODE", "5")

	cfg := New()

	// Environment should override config file values
	require.NotNil(t, cfg.Cost.Budgets)
	require.NotNil(t, cfg.Cost.Budgets.Global)
	require.NotNil(t, cfg.Cost.Budgets.Global.ExitOnThreshold)
	require.True(t, *cfg.Cost.Budgets.Global.ExitOnThreshold,
		"env should override config file exit_on_threshold")
	require.NotNil(t, cfg.Cost.Budgets.Global.ExitCode)
	assert.Equal(t, 5, *cfg.Cost.Budgets.Global.ExitCode,
		"env should override config file exit_code")
	// Config file values should still be loaded for non-overridden fields
	assert.InDelta(t, 1000.0, cfg.Cost.Budgets.Global.Amount, 1e-9,
		"config file budget amount should still be loaded")
}

// Additional edge case tests for environment variables.
func TestConfig_FINFOCUS_BUDGET_EXIT_ENV_EdgeCases(t *testing.T) {
	tests := []budgetExitEnvCase{
		{
			name:            "TRUE uppercase enables",
			exitOnThreshold: "TRUE",
			exitCode:        "",
			expectEnabled:   true,
			expectCode:      0, // Default when not set
		},
		{
			name:            "0 disables",
			exitOnThreshold: "0",
			exitCode:        "",
			expectEnabled:   false,
			expectCode:      0,
		},
		{
			name:            "max exit code 255",
			exitOnThreshold: "true",
			exitCode:        "255",
			expectEnabled:   true,
			expectCode:      255,
		},
		{
			name:            "exit code 0 (warning-only)",
			exitOnThreshold: "true",
			exitCode:        "0",
			expectEnabled:   true,
			expectCode:      0,
		},
		{
			name:            "invalid exit code defaults to 0",
			exitOnThreshold: "true",
			exitCode:        "abc",
			expectEnabled:   true,
			expectCode:      0, // Invalid value, not parsed
		},
		{
			name:            "invalid boolean defaults to false",
			exitOnThreshold: "maybe",
			exitCode:        "",
			expectEnabled:   false, // Invalid value, not parsed
			expectCode:      0,
		},
		{
			name:            "negative exit code parsed",
			exitOnThreshold: "true",
			exitCode:        "-1",
			expectEnabled:   true,
			expectCode:      -1,
		},
		{
			name:            "out-of-range exit code parsed",
			exitOnThreshold: "true",
			exitCode:        "256",
			expectEnabled:   true,
			expectCode:      256,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stubHome(t)
			if tc.exitOnThreshold != "" {
				t.Setenv("FINFOCUS_BUDGET_EXIT_ON_THRESHOLD", tc.exitOnThreshold)
			}
			if tc.exitCode != "" {
				t.Setenv("FINFOCUS_BUDGET_EXIT_CODE", tc.exitCode)
			}

			cfg := New()
			tc.assertConfig(t, cfg)
		})
	}
}

// budgetExitEnvCase describes one FINFOCUS_BUDGET_EXIT_* environment edge case.
type budgetExitEnvCase struct {
	name            string
	exitOnThreshold string
	exitCode        string
	expectEnabled   bool
	expectCode      int
}

func (tc budgetExitEnvCase) assertConfig(t *testing.T, cfg *Config) {
	t.Helper()
	// Access budget values through the Global scope.
	if cfg.Cost.Budgets == nil || cfg.Cost.Budgets.Global == nil {
		// If no budgets configured, expect disabled behavior.
		assert.False(t, tc.expectEnabled, "expected ExitOnThreshold to be disabled when Budgets is nil")
		return
	}

	tc.assertExitOnThreshold(t, cfg)
	tc.assertExitCode(t, cfg)
}

func (tc budgetExitEnvCase) assertExitOnThreshold(t *testing.T, cfg *Config) {
	t.Helper()
	exitOnThreshold := cfg.Cost.Budgets.Global.ExitOnThreshold
	if exitOnThreshold == nil {
		assert.False(t, tc.expectEnabled, "expected ExitOnThreshold to be set")
		return
	}
	assert.Equal(t, tc.expectEnabled, *exitOnThreshold)
}

func (tc budgetExitEnvCase) assertExitCode(t *testing.T, cfg *Config) {
	t.Helper()
	exitCodeNotSet := tc.exitCode == "" || tc.exitCode == "abc"
	if !exitCodeNotSet {
		require.NotNil(t, cfg.Cost.Budgets.Global.ExitCode)
		assert.Equal(t, tc.expectCode, *cfg.Cost.Budgets.Global.ExitCode)
		return
	}
	if cfg.Cost.Budgets.Global.ExitCode != nil {
		assert.Equal(t, tc.expectCode, *cfg.Cost.Budgets.Global.ExitCode)
	}
}

// =============================================================================
// Analyzer Threshold Config Tests (Issue #604 - Policy-Compatible Cost Output)
// =============================================================================

// T003-T005: Table-driven analyzer threshold config tests (YAML, defaults, env overrides, validation).
func TestConfig_AnalyzerThreshold(t *testing.T) {
	tests := []struct {
		name                string
		env                 map[string]string
		configFileContent   string
		useStubHome         bool
		validate            bool
		setMaxMonthlyCost   *float64
		setEnforcement      string
		expectedMaxMonthly  float64
		expectedEnforcement string
	}{
		{
			name: "YAML parsing",
			configFileContent: `
analyzer:
  max_monthly_cost: 5000.50
  enforcement: mandatory
`,
			expectedMaxMonthly:  5000.50,
			expectedEnforcement: "mandatory",
		},
		{
			name:                "defaults when no config",
			useStubHome:         true,
			expectedMaxMonthly:  0,
			expectedEnforcement: "advisory",
		},
		{
			name:                "FINFOCUS_MAX_MONTHLY_COST overrides config",
			useStubHome:         true,
			env:                 map[string]string{"FINFOCUS_MAX_MONTHLY_COST": "7500.25"},
			expectedMaxMonthly:  7500.25,
			expectedEnforcement: "advisory",
		},
		{
			name:                "FINFOCUS_ENFORCEMENT overrides config",
			useStubHome:         true,
			env:                 map[string]string{"FINFOCUS_ENFORCEMENT": "mandatory"},
			expectedMaxMonthly:  0,
			expectedEnforcement: "mandatory",
		},
		{
			name: "env vars override YAML values",
			configFileContent: `
analyzer:
  max_monthly_cost: 1000.00
  enforcement: advisory
`,
			env: map[string]string{
				"FINFOCUS_MAX_MONTHLY_COST": "9999.99",
				"FINFOCUS_ENFORCEMENT":      "mandatory",
			},
			expectedMaxMonthly:  9999.99,
			expectedEnforcement: "mandatory",
		},
		{
			name:                "invalid FINFOCUS_MAX_MONTHLY_COST ignored",
			useStubHome:         true,
			env:                 map[string]string{"FINFOCUS_MAX_MONTHLY_COST": "not-a-number"},
			expectedMaxMonthly:  0,
			expectedEnforcement: "advisory",
		},
		{
			name:                "zero threshold passes validation",
			useStubHome:         true,
			validate:            true,
			setMaxMonthlyCost:   ptrFloat64(0),
			expectedMaxMonthly:  0,
			expectedEnforcement: "advisory",
		},
		{
			name:                "negative threshold normalized to zero",
			useStubHome:         true,
			validate:            true,
			setMaxMonthlyCost:   ptrFloat64(-100),
			expectedMaxMonthly:  0,
			expectedEnforcement: "advisory",
		},
		{
			name:                "invalid enforcement defaults to advisory",
			useStubHome:         true,
			validate:            true,
			setEnforcement:      "unknown",
			expectedMaxMonthly:  0,
			expectedEnforcement: "advisory",
		},
		{
			name:                "valid enforcement advisory",
			useStubHome:         true,
			validate:            true,
			setEnforcement:      "advisory",
			expectedMaxMonthly:  0,
			expectedEnforcement: "advisory",
		},
		{
			name:                "valid enforcement mandatory",
			useStubHome:         true,
			validate:            true,
			setEnforcement:      "mandatory",
			expectedMaxMonthly:  0,
			expectedEnforcement: "mandatory",
		},
		{
			name:                "positive threshold passes validation",
			useStubHome:         true,
			validate:            true,
			setMaxMonthlyCost:   ptrFloat64(5000),
			setEnforcement:      "mandatory",
			expectedMaxMonthly:  5000,
			expectedEnforcement: "mandatory",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.useStubHome {
				stubHome(t)
			}

			// Write config file if provided
			if tc.configFileContent != "" {
				tmpDir := t.TempDir()
				configDir := filepath.Join(tmpDir, ".finfocus")
				require.NoError(t, os.MkdirAll(configDir, 0o700))
				require.NoError(t, os.WriteFile(
					filepath.Join(configDir, "config.yaml"),
					[]byte(tc.configFileContent), 0o600,
				))
				t.Setenv("HOME", tmpDir)
				t.Setenv("USERPROFILE", tmpDir)
			}

			// Set env vars
			for k, v := range tc.env {
				t.Setenv(k, v)
			}

			cfg := New()

			// Apply manual overrides for validation tests
			if tc.setMaxMonthlyCost != nil {
				cfg.Analyzer.MaxMonthlyCost = *tc.setMaxMonthlyCost
			}
			if tc.setEnforcement != "" {
				cfg.Analyzer.Enforcement = tc.setEnforcement
			}

			if tc.validate {
				err := cfg.Validate()
				require.NoError(t, err)
			}

			assert.InDelta(t, tc.expectedMaxMonthly, cfg.Analyzer.MaxMonthlyCost, 1e-9)
			assert.Equal(t, tc.expectedEnforcement, cfg.Analyzer.Enforcement)
		})
	}
}

func ptrFloat64(v float64) *float64 { return &v }

// T049: Test validation of budget exit codes from environment variables.
func TestConfig_BudgetExitCode_Validation(t *testing.T) {
	tests := []struct {
		name            string
		exitOnThreshold string
		exitCode        string
		wantErr         bool
		errContains     string
	}{
		{
			name:            "negative exit code fails validation",
			exitOnThreshold: "true",
			exitCode:        "-1",
			wantErr:         true,
			errContains:     "exit code must be between 0 and 255",
		},
		{
			name:            "out-of-range exit code fails validation",
			exitOnThreshold: "true",
			exitCode:        "256",
			wantErr:         true,
			errContains:     "exit code must be between 0 and 255",
		},
		{
			name:            "valid exit code 255 passes validation",
			exitOnThreshold: "true",
			exitCode:        "255",
			wantErr:         false,
		},
		{
			name:            "valid exit code 0 passes validation",
			exitOnThreshold: "true",
			exitCode:        "0",
			wantErr:         false,
		},
		{
			name:            "negative exit code with ExitOnThreshold=false passes validation",
			exitOnThreshold: "false",
			exitCode:        "-1",
			wantErr:         false, // Validation only happens when ExitOnThreshold is true
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stubHome(t)
			// Mock environment variables
			t.Setenv("FINFOCUS_BUDGET_EXIT_ON_THRESHOLD", tc.exitOnThreshold)
			t.Setenv("FINFOCUS_BUDGET_EXIT_CODE", tc.exitCode)

			cfg := New()
			// Ensure budgets config structure exists with required fields
			if cfg.Cost.Budgets == nil {
				cfg.Cost.Budgets = &BudgetsConfig{}
			}
			if cfg.Cost.Budgets.Global == nil {
				cfg.Cost.Budgets.Global = &ScopedBudget{}
			}
			// Manually set required fields so Validate doesn't fail on currency/amount
			cfg.Cost.Budgets.Global.Amount = 100
			cfg.Cost.Budgets.Global.Currency = "USD"

			_, err := cfg.Cost.Budgets.Validate()
			if tc.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.errContains)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

// TestConfigPaths tests all configuration path retrieval functions.
//
//nolint:paralleltest // t.Setenv changes the process-wide environment (via stubHome)
func TestConfigPaths(t *testing.T) {
	t.Run("all config paths are accessible", func(t *testing.T) {
		stubHome(t)
		configDir, err := GetConfigDir()
		require.NoError(t, err)
		pluginDir, err := GetPluginDir()
		require.NoError(t, err)
		specDir, err := GetSpecDir()
		require.NoError(t, err)

		// All paths should be non-empty
		assert.NotEmpty(t, configDir)
		assert.NotEmpty(t, pluginDir)
		assert.NotEmpty(t, specDir)

		// Plugin and spec dirs should be under the resolved config dir
		assert.Contains(t, pluginDir, configDir)
		assert.Contains(t, specDir, configDir)

		// Paths should be absolute
		assert.True(t, filepath.IsAbs(configDir))
	})
}

// TestConfigPermissions tests that created directories have correct permissions.
//
//nolint:paralleltest // t.Setenv changes the process-wide environment (via setHomeDir)
func TestConfigPermissions(t *testing.T) {
	t.Run("config directories have correct permissions", func(t *testing.T) {
		// Create a temporary directory for testing
		tempDir := t.TempDir()

		// Override the config dir for testing
		setHomeDir(t, tempDir)

		err := EnsureConfigDir()
		require.NoError(t, err)

		err = EnsureSubDirs()
		require.NoError(t, err)

		// Check permissions on created directories
		configDir := filepath.Join(tempDir, ".finfocus")
		pluginDir := filepath.Join(tempDir, ".finfocus", "plugins")
		specDir := filepath.Join(tempDir, ".finfocus", "specs")

		for _, dir := range []string{configDir, pluginDir, specDir} {
			info, statErr := os.Stat(dir)
			require.NoError(t, statErr)

			// Should be a directory
			assert.True(t, info.IsDir())

			// Should have reasonable permissions (readable and writable by owner)
			mode := info.Mode().Perm()
			assert.NotEqual(t, 0, mode&0700, "Directory should be readable/writable by owner: %s", dir)
		}
	})
}

// TestConfig_FinfocusPluginDirEnvOverride verifies that FINFOCUS_PLUGIN_DIR env var
// overrides the computed PluginDir in New(). Issue #752.
func TestConfig_FinfocusPluginDirEnvOverride(t *testing.T) {
	stubHome(t)
	t.Setenv("FINFOCUS_PLUGIN_DIR", "/custom/plugin/path")

	cfg := New()

	assert.Equal(t, "/custom/plugin/path", cfg.PluginDir,
		"FINFOCUS_PLUGIN_DIR must override the computed PluginDir")
}

// TestConfig_PluginDirYAMLKey verifies that the plugin_dir: top-level YAML key sets
// cfg.PluginDir when loaded from a config file. Issue #753.
//
//nolint:paralleltest // t.Setenv changes the process-wide environment (via stubHome)
func TestConfig_PluginDirYAMLKey(t *testing.T) {
	stubHome(t)

	// Create a config file with plugin_dir set.
	configDir := filepath.Join(os.Getenv("HOME"), ".finfocus")
	require.NoError(t, os.MkdirAll(configDir, 0700))
	configPath := filepath.Join(configDir, "config.yaml")
	require.NoError(t, os.WriteFile(configPath, []byte("plugin_dir: /yaml/plugin/path\n"), 0644))

	cfg := New()

	assert.Equal(t, "/yaml/plugin/path", cfg.PluginDir,
		"plugin_dir YAML key must set PluginDir when loaded from config file")
}

// TestMigrateFromLegacyYAML covers migrateFromLegacyYAML's branches directly:
// new-file-exists no-op, neither-file-exists no-op, a successful migration
// that preserves the legacy file, and the corrupted-legacy-YAML error path.
//
//nolint:paralleltest // t.Setenv changes the process-wide environment
func TestMigrateFromLegacyYAML(t *testing.T) {
	t.Run("new file already exists is a no-op", func(t *testing.T) {
		dir := t.TempDir()
		configPath := filepath.Join(dir, "config.hujson")
		require.NoError(t, os.WriteFile(configPath, []byte(`{"foo": "bar"}`), 0600))

		err := migrateFromLegacyYAML(configPath)

		require.NoError(t, err)
		data, readErr := os.ReadFile(configPath)
		require.NoError(t, readErr)
		assert.JSONEq(t, `{"foo": "bar"}`, string(data), "existing new-format file must be left untouched")
	})

	t.Run("neither file exists is a no-op", func(t *testing.T) {
		dir := t.TempDir()
		configPath := filepath.Join(dir, "config.hujson")

		err := migrateFromLegacyYAML(configPath)

		require.NoError(t, err)
		_, statErr := os.Stat(configPath)
		assert.True(t, os.IsNotExist(statErr), "no config file should be created when neither exists")
	})

	t.Run("valid legacy YAML is migrated and preserved", func(t *testing.T) {
		dir := t.TempDir()
		configPath := filepath.Join(dir, "config.hujson")
		legacyPath := filepath.Join(dir, "config.yaml")
		require.NoError(t, os.WriteFile(legacyPath, []byte("plugin_dir: /legacy/plugins\n"), 0600))

		err := migrateFromLegacyYAML(configPath)
		require.NoError(t, err)

		migrated, readErr := os.ReadFile(configPath)
		require.NoError(t, readErr)
		var got map[string]interface{}
		require.NoError(t, json.Unmarshal(migrated, &got))
		assert.Equal(t, "/legacy/plugins", got["plugin_dir"])

		_, legacyStatErr := os.Stat(legacyPath)
		assert.NoError(t, legacyStatErr, "legacy YAML file must be left in place, not deleted")
	})

	t.Run("unreadable legacy YAML returns permission error", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Windows does not enforce Unix permission bits")
		}
		if os.Geteuid() == 0 {
			t.Skip("root can read files regardless of permission bits")
		}
		dir := t.TempDir()
		configPath := filepath.Join(dir, "config.hujson")
		legacyPath := filepath.Join(dir, "config.yaml")
		require.NoError(t, os.WriteFile(legacyPath, []byte("output: {}\n"), 0600))
		t.Cleanup(func() { require.NoError(t, os.Chmod(legacyPath, 0600)) })
		require.NoError(t, os.Chmod(legacyPath, 0000))

		err := migrateFromLegacyYAML(configPath)
		require.Error(t, err)
		require.ErrorIs(t, err, fs.ErrPermission)
		assert.NoFileExists(t, configPath)
		t.Setenv("FINFOCUS_HOME", dir)
		_, err = NewStrict()
		require.ErrorIs(t, err, fs.ErrPermission)
		assert.NotErrorIs(t, err, ErrConfigCorrupted)
	})

	t.Run("corrupted legacy YAML returns an error", func(t *testing.T) {
		dir := t.TempDir()
		configPath := filepath.Join(dir, "config.hujson")
		legacyPath := filepath.Join(dir, "config.yaml")
		require.NoError(t, os.WriteFile(legacyPath, []byte("plugin_dir: [unterminated\n"), 0600))

		err := migrateFromLegacyYAML(configPath)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "parsing corrupted legacy YAML config")
		_, statErr := os.Stat(configPath)
		assert.True(t, os.IsNotExist(statErr), "no new config file should be written when migration fails")
	})
}

//nolint:paralleltest // t.Setenv changes the process-wide environment
func TestPluginConfigJSON(t *testing.T) {
	for _, input := range []string{`{}`, `null`, `{"region":"us-east-1"}`} {
		t.Run(input, func(t *testing.T) {
			var plugin PluginConfig
			require.NoError(t, json.Unmarshal([]byte(input), &plugin))
			require.NotNil(t, plugin.Config)
			cfg := &Config{Plugins: map[string]PluginConfig{"aws": plugin}}
			require.NoError(t, cfg.Set("plugins.aws.region", "us-west-2"))
			assert.Equal(t, "us-west-2", cfg.Plugins["aws"].Config["region"])
		})
	}
	data, err := json.Marshal(PluginConfig{})
	require.NoError(t, err)
	assert.JSONEq(t, `{}`, string(data))
	cfg := &Config{Plugins: map[string]PluginConfig{"aws": {}}}
	require.NoError(t, cfg.Set("plugins.aws.region", "us-west-2"))
	assert.Equal(t, "us-west-2", cfg.Plugins["aws"].Config["region"])

	t.Setenv("FINFOCUS_HOME", t.TempDir())
	require.NoError(t, os.WriteFile(filepath.Join(ResolveConfigDir(), "config.hujson"),
		[]byte(`{"plugins":{"aws":42}}`), 0600))
	_, err = NewStrict()
	require.ErrorIs(t, err, ErrConfigCorrupted)
	require.ErrorContains(t, err, "plugins configuration section")
	var typeErr *json.UnmarshalTypeError
	assert.ErrorAs(t, err, &typeErr)
}

func TestConfig_UpdatesCheckGetSet(t *testing.T) {
	t.Parallel()

	cfg := &Config{Updates: UpdateConfig{Check: true}}
	got, err := cfg.Get("updates.check")
	require.NoError(t, err)
	assert.Equal(t, true, got)

	require.NoError(t, cfg.Set("updates.check", "false"))
	assert.False(t, cfg.Updates.Check)
	require.Error(t, cfg.Set("updates.check", "maybe"))
	_, err = cfg.Get("updates.other")
	require.Error(t, err)
}

func TestConfig_UpdatesRoundTripUsesStruct(t *testing.T) {
	t.Parallel()

	var cfg Config
	require.NoError(t, json.Unmarshal([]byte(`{"updates":{"check":false}}`), &cfg))
	assert.Empty(t, cfg.extraKeys, "updates must be a recognized key, not an extra key")
	cfg.Updates.Check = true

	data, err := json.Marshal(&cfg)
	require.NoError(t, err)
	var parsed struct {
		Updates struct {
			Check bool `json:"check"`
		} `json:"updates"`
	}
	require.NoError(t, json.Unmarshal(data, &parsed))
	assert.True(t, parsed.Updates.Check)
}
