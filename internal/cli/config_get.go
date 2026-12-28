package cli

import (
	"fmt"
	"path/filepath"
	"sort"

	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/config"
)

// NewConfigGetCmd creates the config get command for retrieving configuration values.
func NewConfigGetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get <key>",
		Short: "Get a configuration value",
		Long: `Gets a configuration value using dot notation from the project config (when a project is detected) over ~/.finfocus/config.hujson.

Note: Sensitive values should be stored as environment variables (e.g., FINFOCUS_VANTAGE_TOKEN)
and will not appear in configuration files.

Plugin settings print as [REDACTED] until the plugin advertises the key.
A setting the plugin marks secret stays [REDACTED].`,
		Example: `  # Get output format
  finfocus config get output.default_format

  # Get output precision
  finfocus config get output.precision

  # Get plugin configuration
  finfocus config get plugins.aws-ce.carbon_enabled
  finfocus config get plugins.aws-ce

  # Get all plugins
  finfocus config get plugins

  # Get logging level
  finfocus config get logging.level`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			key := args[0]

			// NewWithProjectDir shallow-merges the project tier over the global
			// tier and applies env overrides last, as run time does.
			cfg := config.NewWithProjectDir(cmd.Context(), config.GetResolvedProjectDir()).MaskedForDisplay()

			// Get the value
			value, err := cfg.Get(key)
			if err != nil {
				globalPath := filepath.Join(config.ResolveConfigDir(), "config.hujson")
				// Blame the project only when the global config would have supplied
				// the value: a key nobody set is not hidden by anything.
				_, globalErr := config.New().Get(key)
				if path, shadowed := config.ProjectShadowsKey(
					globalPath,
					config.GetResolvedProjectDir(),
					key,
				); shadowed && globalErr == nil {
					section := config.SectionOf(key)
					return toValidationError(cmd.Context(), fmt.Errorf(
						"failed to get config value: %w (project config %s defines %s, "+
							"which replaces the global %s section)",
						err, path, section, section,
					))
				}
				return toValidationError(cmd.Context(), fmt.Errorf("failed to get config value: %w", err))
			}

			if machineOutputRequested(cmd) {
				return writeJSON(cmd, map[string]any{"key": key, "value": value})
			}

			// Format and output the value
			formatAndPrintValue(cmd, key, value)

			return nil
		},
	}

	return cmd
}

// formatAndPrintValue formats and prints configuration values based on their type.
func formatAndPrintValue(cmd *cobra.Command, key string, value any) {
	switch v := value.(type) {
	case string:
		cmd.Printf("%s\n", v)
	case int:
		cmd.Printf("%d\n", v)
	case map[string]any:
		cmd.Printf("%s:\n", key)
		// Sort keys for deterministic output
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, subKey := range keys {
			cmd.Printf("  %s: %v\n", subKey, v[subKey])
		}
	case map[string]config.PluginConfig:
		cmd.Printf("%s:\n", key)
		// Sort plugin names for deterministic output
		pluginNames := make([]string, 0, len(v))
		for name := range v {
			pluginNames = append(pluginNames, name)
		}
		sort.Strings(pluginNames)
		for _, pluginName := range pluginNames {
			pluginConfig := v[pluginName]
			cmd.Printf("  %s:\n", pluginName)
			// Sort config keys for deterministic output
			configKeys := make([]string, 0, len(pluginConfig.Config))
			for k := range pluginConfig.Config {
				configKeys = append(configKeys, k)
			}
			sort.Strings(configKeys)
			for _, configKey := range configKeys {
				cmd.Printf("    %s: %v\n", configKey, pluginConfig.Config[configKey])
			}
		}
	default:
		cmd.Printf("%v\n", v)
	}
}
