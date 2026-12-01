package cli

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/logging"
)

// annotationReportsPluginEnv marks a command that lists plugin naming
// problems in its own report (config validate), so the pre-run does not
// print them a second time.
const annotationReportsPluginEnv = "finfocus.reportsPluginEnv"

var errPluginEnvInvalid = errors.New("plugin settings name no plugin; see the errors above")

// reportPluginEnvIssues prints each plugin naming problem config.ValidatePluginEnv
// finds to stderr and logs it, once per root command: an MCP server runs the
// root pre-run for every tool call. Stdout carries only the command's own
// output. A finding at error severity fails the command with exit 2.
func (lc *commandLifecycle) reportPluginEnvIssues(cmd *cobra.Command, projectDir string) error {
	if lc.pluginEnvReported || cmd.Annotations[annotationReportsPluginEnv] != "" {
		return nil
	}
	lc.pluginEnvReported = true
	ctx := cmd.Context()
	log := logging.FromContext(ctx)
	globalPath := filepath.Join(config.ResolveConfigDir(), "config.hujson")
	result, err := config.ValidatePluginEnv(globalPath, projectDir, os.Environ())
	if err != nil {
		log.Debug().Ctx(ctx).Err(err).
			Str("component", "cli").
			Str("operation", "check_plugin_env").
			Msg("plugin naming check skipped; the config file did not load")
		return nil
	}
	for _, warning := range result.Warnings {
		cmd.PrintErrf("Warning: %s %s\n", warning.Message, warning.Suggestion)
		log.Warn().Ctx(ctx).
			Str("component", "cli").
			Str("operation", "check_plugin_env").
			Str("path", warning.Path).
			Msg(warning.Message)
	}
	for _, problem := range result.Errors {
		cmd.PrintErrf("Error: %s %s\n", problem.Message, problem.Hint)
	}
	if len(result.Errors) > 0 {
		return toValidationError(ctx, errPluginEnvInvalid)
	}
	return nil
}
