package cli

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/migration"
)

// isTerminal checks if the given file is a terminal.
func isTerminal(f *os.File) bool {
	return term.IsTerminal(int(f.Fd()))
}

// Application and command names shared across the cli package.
const (
	appName        = "finfocus"
	cmdNameCost    = "cost"
	cmdNameHistory = "history"
	cmdNamePlugin  = "plugin"
	cmdNameList    = "list"
)

// NewRootCmd creates the root Cobra command for the finfocus CLI.
// It wires up logging, tracing, audit logging, and subcommands (cost, plugin, config, analyzer, overview, setup).
// The command dynamically adjusts its Use and Example strings based on whether it's running
// as a Pulumi tool plugin (detected via binary name or FINFOCUS_PLUGIN_MODE env var).
func NewRootCmd(ver string) *cobra.Command {
	return NewRootCmdWithArgs(ver, os.Args, os.LookupEnv)
}

// NewRootCmdWithArgs creates the root command with explicit args and env lookup for testability.
// This allows tests to inject custom args and environment variables.
func NewRootCmdWithArgs(
	ver string,
	args []string,
	lookupEnv func(string) (string, bool),
) *cobra.Command {
	var (
		lifecycle      commandLifecycle
		projectDirFlag string
	)
	webFlags := &webFlagValues{}
	// Detect plugin mode from binary name or environment variable
	pluginMode := DetectPluginMode(args, lookupEnv)

	// Select the appropriate Use and Example strings based on mode
	useName := appName
	example := rootCmdExample
	if pluginMode {
		useName = "pulumi plugin run tool cost"
		example = pluginCmdExample
	}

	cmd := &cobra.Command{
		Use:   useName,
		Short: "FinFocus CLI and plugin host",
		Long: `FinFocus: Calculate projected and actual cloud costs via plugins.

With no subcommand, show overview for a detected Pulumi or Terraform project.
Terraform projections run OpenTofu plan and show without running init.
Projection commands accept --terraform-plan for saved show -json output and
--include-workspace for workspace-scoped Terraform history.`,
		Version: ver,
		Example: example,
		// RunE provides context-aware default behaviour: when the working directory is
		// inside a Pulumi or Terraform project, delegate to the overview command for an immediate
		// cost dashboard. Outside a Pulumi project, display help as before.
		// --help is always handled by Cobra before RunE is reached.
		RunE: rootRunE(&lifecycle, webFlags, &projectDirFlag, ver),
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			suppressAuxOutput := suppressAuxiliaryOutput(cmd, args)
			cmd.SetContext(contextWithSuppressAuxOutput(cmd.Context(), suppressAuxOutput))
			cmd.SetContext(contextWithNoPluginsHint(cmd, suppressAuxOutput))

			// Validate cache-ttl is non-negative (negative values cause undefined cache expiry behavior)
			cacheTTL, _ := cmd.Flags().GetInt("cache-ttl")
			if cacheTTL < 0 {
				return fmt.Errorf("cache-ttl must be >= 0, got %d", cacheTTL)
			}

			// Check for migration if in interactive terminal. Never for MCP: stdin and
			// stdout carry the protocol, so a prompt would corrupt the session.
			_, skipMigration := lookupEnv("FINFOCUS_SKIP_MIGRATION_CHECK")
			if isTerminal(os.Stdin) && !skipMigration && !lifecycle.hostsMCP(cmd) {
				if err := migration.RunMigration(cmd.OutOrStdout(), cmd.InOrStdin()); err != nil {
					// We log the error but don't fail the command as migration is best-effort
					cmd.PrintErrf("Warning: migration check failed: %v\n", err)
				}

				// Alias reminder - use injected lookupEnv for test isolation
				_, hideAlias := lookupEnv("FINFOCUS_HIDE_ALIAS_HINT")
				if !hideAlias && !pluginMode && !suppressAuxOutput {
					msg := "Tip: Add 'alias fin=finfocus' to your shell profile for a shorter command!"
					cmd.PrintErrln(msg)
				}
			}

			if err := lifecycle.loadConfig(cmd, projectDirFlag); err != nil {
				return err
			}
			enabled := !lifecycle.hostsMCP(cmd) && config.GetGlobalConfig().Updates.Check
			cmd.SetContext(context.WithValue(cmd.Context(), updatesEnabledKey{}, enabled))
			return nil
		},
		PersistentPostRunE: func(_ *cobra.Command, _ []string) error {
			return lifecycle.stopLogging()
		},
	}

	cmd.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		ctx := c.Context()
		if ctx == nil {
			ctx = context.Background()
		}
		return toValidationError(ctx, err)
	})

	cmd.PersistentFlags().Bool(autoInstallFlag, false, "install public pricing plugins")
	cmd.PersistentFlags().Bool("debug", false, "enable debug logging")
	cmd.PersistentFlags().
		Bool("skip-version-check", false, "skip plugin spec version compatibility check")
	cmd.PersistentFlags().
		Int("cache-ttl", 0, "cache TTL in seconds; when set, overrides FINFOCUS_CACHE_TTL and config (0 disables the cache)")
	cmd.PersistentFlags().StringVar(&projectDirFlag, "project-dir", "",
		"explicit Pulumi project directory for config resolution")
	cmd.Flags().Bool(mcpFlag, false,
		"serve finfocus as a Model Context Protocol server over stdio (alias for mcp-server)")
	registerWebFlags(cmd, webFlags)
	registerImportCloudHistoryFlags(cmd)
	cmd.AddCommand(newPolicyCmd())
	cmd.AddCommand(newCarbonCmd(), newCostCmd(), newPluginCmd(), newConfigCmd(), newAssetCmd())
	cmd.AddCommand(NewAnalyzerCmd(), NewOverviewCmd(), NewSetupCmd(), newLogsCmd())
	cmd.AddCommand(newMCPServerCmd(cmd, ver, &lifecycle), newSchemaCmd(cmd, ver))
	wrapArgumentErrors(cmd)
	applyMCPExclusions(cmd)
	closeLoggingOnFailure(cmd, &lifecycle)

	return cmd
}

// loadConfig resolves the project directory, loads the global config with
// the project overlay, starts logging, reports plugin naming problems, and
// attaches the ESC source. It is the root pre-run's config step.
func (lc *commandLifecycle) loadConfig(cmd *cobra.Command, projectDirFlag string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("determining current directory: %w", err)
	}
	resolvedDir := config.ResolveProjectDir(cmd.Context(), projectDirFlag, cwd)
	config.SetResolvedProjectDir(resolvedDir)

	// Catalog names resolve FINFOCUS_PLUGIN_<NAME>_<KEY> while the config
	// loads, so they must be installed first.
	config.SetCatalogPluginNames(embeddedCatalogNames)
	config.InitGlobalConfigWithProject(cmd.Context(), resolvedDir)

	if logErr := lc.startLogging(cmd); logErr != nil {
		return logErr
	}
	if envErr := lc.reportPluginEnvIssues(cmd, resolvedDir); envErr != nil {
		return envErr
	}
	return attachESCSource(cmd, cwd)
}

// rootRunE builds the root command's RunE. A dispatched MCP tools/call
// (lifecycle.serving) is rejected first, so a nested execution carrying --web
// still gets errRootNotATool and can never start a server inside a tool call;
// only then are the --web flag combination rules checked (a dispatched call
// sees the serving root's --mcp flag state, which is not a user conflict).
func rootRunE(
	lifecycle *commandLifecycle,
	webFlags *webFlagValues,
	projectDirFlag *string,
	ver string,
) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		if lifecycle.serving {
			return lifecycle.runRootMCP(cmd, ver)
		}
		if err := validateImportCloudHistoryFlags(cmd); err != nil {
			return toValidationError(cmd.Context(), err)
		}
		importCloud, _ := cmd.Flags().GetBool(importCloudHistoryFlag)
		if importCloud {
			return runImportCloudHistory(cmd, args)
		}
		if !webFlags.web && (cmd.Flags().Changed("from") || cmd.Flags().Changed("to")) {
			return toValidationError(
				cmd.Context(),
				errors.New("--from and --to require --web or --import-cloud-history"),
			)
		}
		if err := webFlags.validate(cmd); err != nil {
			return toValidationError(cmd.Context(), err)
		}
		if lifecycle.hostsMCP(cmd) {
			return lifecycle.runRootMCP(cmd, ver)
		}
		if webFlags.web {
			return runWebSession(cmd, webFlags)
		}
		return runRootDefault(cmd, args, *projectDirFlag)
	}
}

// runRootDefault delegates to the overview command inside a Pulumi or Terraform project
// (searched from projectDir, or the working directory) and prints help otherwise.
func runRootDefault(cmd *cobra.Command, args []string, projectDir string) error {
	searchDir := projectDir
	if searchDir == "" {
		searchDir = "."
	}
	if _, err := DetectProjectSource(searchDir); err == nil {
		return runOverviewDelegation(cmd, args)
	}
	return cmd.Help()
}

// runOverviewDelegation delegates root command execution to the overview command.
//
// We call overviewCmd.RunE directly (not overviewCmd.Execute) because:
//  1. root's PersistentPreRunE has already run (logging/tracing set up).
//  2. overview flags use auto-detect defaults; no flag parsing is needed.
//  3. root's PersistentPostRunE will still run after RunE returns.
//
// Caution: any PreRunE/PersistentPreRunE added to NewOverviewCmd() in the
// future will be skipped by this path.
func runOverviewDelegation(cmd *cobra.Command, args []string) error {
	log := logging.FromContext(cmd.Context())
	log.Debug().
		Str("component", "cli").
		Str("operation", "root_default").
		Msg("Infrastructure project detected; delegating to overview")
	overviewCmd := NewOverviewCmd()
	overviewCmd.SetOut(cmd.OutOrStdout())
	overviewCmd.SetErr(cmd.ErrOrStderr())
	overviewCmd.SetIn(cmd.InOrStdin())
	if ctx := cmd.Context(); ctx != nil {
		overviewCmd.SetContext(ctx)
	}
	// Suppress root command usage on error: when overview fails the
	// user should see the overview error message, not root help.
	cmd.SilenceUsage = true
	if err := copyAutoInstallFlag(cmd, overviewCmd); err != nil {
		return err
	}
	return runDelegatedOverview(overviewCmd, args)
}

// runDelegatedOverview runs the overview command built for bare finfocus.
//
//nolint:gochecknoglobals // Test seam so delegation can be observed without a stack.
var runDelegatedOverview = func(cmd *cobra.Command, args []string) error {
	return cmd.RunE(cmd, args)
}

const rootCmdExample = `  # Calculate projected costs from a Pulumi plan
  finfocus cost projected --pulumi-json plan.json

  # Get actual costs for the last 7 days
  finfocus cost actual --pulumi-json plan.json --from 2025-01-07

  # Get cost recommendations with custom cache TTL (5 minutes)
  finfocus cost recommendations --pulumi-json plan.json --cache-ttl 300

  # Install a plugin from registry
  finfocus plugin install opencost

  # List installed plugins
  finfocus plugin list

  # Initialize a new plugin project
  finfocus plugin init aws-plugin --author "Your Name" --providers aws

  # Validate all plugins
  finfocus plugin validate

  # Initialize configuration
  finfocus config init

  # Set configuration values
  finfocus config set output.default_format json

  # Open the browser dashboard for the current Pulumi or Terraform project
  finfocus --web

  # Serve on a pinned port without opening a browser (for example over SSH)
  finfocus --web --port 8484 --no-browser

  # Use pre-exported files instead of running Pulumi CLI commands
  finfocus --web --pulumi-state state.json --pulumi-json plan.json

  # Open two stacks as tabs in one dashboard
  finfocus --web --stack dev,prod`

// pluginCmdExample is the example text shown when running as a Pulumi tool plugin.
const pluginCmdExample = `  # Calculate projected costs from a Pulumi plan
  pulumi plugin run tool cost -- cost projected --pulumi-json plan.json

  # Get actual costs for the last 7 days
  pulumi plugin run tool cost -- cost actual --pulumi-json plan.json --from 2025-01-07

  # List installed plugins
  pulumi plugin run tool cost -- plugin list

  # Validate all plugins
  pulumi plugin run tool cost -- plugin validate

  # Initialize configuration
  pulumi plugin run tool cost -- config init

  # Set configuration values
  pulumi plugin run tool cost -- config set output.default_format json`

// CostFlags holds the budget exit flags for the cost command group.
// These are persistent flags that apply to all cost subcommands.
type CostFlags struct {
	ExitOnThreshold bool
	ExitCode        int
	BudgetScope     string // Filter which budget scopes to display (T025)
	Stack           string // Pulumi stack name for auto-detection
	Notify          bool   // Send budget alert notifications for exceeded thresholds
}

// newCostCmd creates the "cost" command group with persistent flags, budget-related overrides, validation, and subcommands.
//
// The returned *cobra.Command includes persistent flags for budget behavior (--exit-on-threshold, --exit-code, --notify, --budget-scope)
// and a --stack flag for Pulumi stack selection used during auto-detection. Its PersistentPreRunE arranges for the root command's
// PersistentPreRunE to run, stores explicit CLI budget flags on the command context, and validates the effective
// exit settings when exit-on-threshold is enabled. It does not write those flags onto the global config.
//
// Returns a configured command that contains the projected, actual, recommendations, and estimate cost subcommands.
func newCostCmd() *cobra.Command {
	var flags CostFlags

	cmd := &cobra.Command{
		Use:   cmdNameCost,
		Short: "Cost calculation commands",
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			// Call root command's PersistentPreRunE to ensure logging/tracing is set up.
			// Cobra child commands override parent's PersistentPreRunE, so we must call explicitly.
			// Invoke the root hook directly with the executing command so global flags
			// and context values (including dry-run) reach the subcommand.
			root := cmd.Root()
			if root != nil && root.PersistentPreRunE != nil && root != cmd {
				if err := root.PersistentPreRunE(cmd, args); err != nil {
					return err
				}
			}

			overrides := budgetFlagOverridesFromCmd(cmd)
			storeBudgetFlagOverrides(cmd, overrides)
			cfg := config.GetGlobalConfig()
			if _, err := resolveUsageProfile(cmd, cfg); err != nil {
				return toValidationError(cmd.Context(), err)
			}
			if _, err := resolveProjectedBasis(cmd, cfg); err != nil {
				return toValidationError(cmd.Context(), err)
			}
			if err := validateBudgetFlagOverrides(cfg, overrides); err != nil {
				if overrides.ExitCode != nil && errors.Is(err, config.ErrExitCodeOutOfRange) {
					return toValidationError(commandContext(cmd), err)
				}
				return err
			}
			// The budget configuration only checks exit codes when thresholds are active.
			if err := validateExitCode(flags.ExitCode); err != nil {
				return toValidationError(commandContext(cmd), err)
			}
			return validateCostConfig(cmd, costConfigPaths(cfg))
		},
	}

	// Add persistent flags for budget exit behavior (T046, T047)
	cmd.PersistentFlags().BoolVar(&flags.ExitOnThreshold, "exit-on-threshold", false,
		"Exit with non-zero code when budget thresholds are exceeded")
	cmd.PersistentFlags().IntVar(&flags.ExitCode, "exit-code", 1,
		"Exit code to use when budget thresholds are exceeded (0-255)")
	cmd.PersistentFlags().BoolVar(&flags.Notify, notifyFlag, false, notifyFlagUsage)

	// Add persistent flag for budget scope filtering (T025)
	cmd.PersistentFlags().StringVar(&flags.BudgetScope, "budget-scope", "",
		"Filter budget scopes to display: global, provider, provider=aws, tag, type (comma-separated)")

	// Add persistent flag for Pulumi stack selection during auto-detection
	cmd.PersistentFlags().StringVar(&flags.Stack, "stack", "",
		"Pulumi stack name for auto-detection (ignored with --pulumi-json/--pulumi-state)")
	cmd.PersistentFlags().String("profile", "", usageProfileFlagHelp)

	cmd.AddCommand(NewCostProjectedCmd(), NewCostActualCmd(), NewCostRecommendationsCmd(), NewCostEstimateCmd(),
		NewCostForecastCmd(), NewCostClusterCmd(), NewCostHistoryCmd(), NewCostAnomaliesCmd(), NewCostBlameCmd(),
		NewCostPushCmd(),
		NewCostCompareCmd())
	return cmd
}

// newPluginCmd creates the plugin command group with management subcommands.
func newPluginCmd() *cobra.Command {
	cmd := &cobra.Command{Use: cmdNamePlugin, Short: "Plugin management commands"}
	cmd.AddCommand(
		NewPluginValidateCmd(), NewPluginListCmd(), NewPluginInitCmd(),
		NewPluginInstallCmd(), NewPluginUpdateCmd(), NewPluginUpgradeCmd(), NewPluginRemoveCmd(),
		NewPluginConformanceCmd(), NewPluginCertifyCmd(), NewPluginInspectCmd(), newPluginRegistryCmd(),
	)
	return cmd
}

// newConfigCmd returns a Cobra command for the "config" command group.
// The command exposes subcommands for managing configuration: init, set,
// get, list, validate, and routes. The returned *cobra.Command is ready to
// be attached to the CLI command tree.
func newConfigCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "config", Short: "Configuration management commands"}
	cmd.AddCommand(
		NewConfigInitCmd(), NewConfigSetCmd(), NewConfigGetCmd(),
		NewConfigListCmd(), NewConfigValidateCmd(), NewConfigRoutesCmd(),
	)
	return cmd
}
