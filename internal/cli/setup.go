package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/analyzer"
	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/registry"
	"github.com/rshade/finfocus/pkg/version"
)

// DefaultPlugins is the set of plugins installed by default during setup.
//
//nolint:gochecknoglobals // Intentionally global for discoverability
var DefaultPlugins = []string{
	"aws-public",
}

// StepStatus represents the outcome of a single setup step.
type StepStatus int

const (
	// StepSuccess indicates the step completed successfully.
	StepSuccess StepStatus = iota
	// StepWarning indicates the step completed with a non-fatal issue.
	StepWarning
	// StepSkipped indicates the step was intentionally skipped via flag.
	StepSkipped
	// StepError indicates the step failed.
	StepError
)

// Setup step names used in StepResult entries.
const (
	stepNameAnalyzerInstall = "Analyzer installation"
	stepNamePluginInstall   = "Plugin installation"
	stepNamePulumiDetection = "Pulumi detection"
	stepNameDirCreation     = "Directory creation"
	stepNameConfigInit      = "Config initialization"
)

// String returns the human-readable label for a StepStatus.
func (s StepStatus) String() string {
	switch s {
	case StepSuccess:
		return "success"
	case StepWarning:
		return "warning"
	case StepSkipped:
		return "skipped"
	case StepError:
		return "error"
	default:
		return fmt.Sprintf("unknown(%d)", int(s))
	}
}

// MarshalJSON implements [json.Marshaler] to output StepStatus as a string.
func (s StepStatus) MarshalJSON() ([]byte, error) {
	return json.Marshal(s.String())
}

// UnmarshalJSON implements [json.Unmarshaler] to parse StepStatus from a string.
func (s *StepStatus) UnmarshalJSON(data []byte) error {
	var str string
	if err := json.Unmarshal(data, &str); err != nil {
		return fmt.Errorf("parsing step status: %w", err)
	}
	switch str {
	case "success":
		*s = StepSuccess
	case "warning":
		*s = StepWarning
	case "skipped":
		*s = StepSkipped
	case "error":
		*s = StepError
	default:
		return fmt.Errorf("unknown step status: %q", str)
	}
	return nil
}

// StepResult describes the outcome of executing a single setup step.
type StepResult struct {
	Name     string     `json:"name"               yaml:"name"`
	Status   StepStatus `json:"status"             yaml:"status"`
	Message  string     `json:"message"            yaml:"message"`
	Critical bool       `json:"critical,omitempty" yaml:"critical,omitempty"`
	Err      error      `json:"-"                  yaml:"-"`
}

// SetupOptions holds the configuration for the setup command, derived from CLI flags.
type SetupOptions struct {
	SkipAnalyzer   bool `json:"skipAnalyzer,omitempty"   yaml:"skipAnalyzer,omitempty"`
	SkipPlugins    bool `json:"skipPlugins,omitempty"    yaml:"skipPlugins,omitempty"`
	NonInteractive bool `json:"nonInteractive,omitempty" yaml:"nonInteractive,omitempty"`
}

// SetupResult is the aggregate outcome of all setup steps.
type SetupResult struct {
	Steps       []StepResult `json:"steps,omitempty"       yaml:"steps,omitempty"`
	HasErrors   bool         `json:"hasErrors,omitempty"   yaml:"hasErrors,omitempty"`
	HasWarnings bool         `json:"hasWarnings,omitempty" yaml:"hasWarnings,omitempty"`
}

// AnalyzerInstaller is the interface for installing the Pulumi analyzer.
type AnalyzerInstaller interface {
	Install(ctx context.Context, opts analyzer.InstallOptions) (*analyzer.InstallResult, error)
}

// AnalyzerInstallerFunc is a function adapter for AnalyzerInstaller.
type AnalyzerInstallerFunc func(ctx context.Context, opts analyzer.InstallOptions) (*analyzer.InstallResult, error)

// Install delegates to the underlying function.
func (f AnalyzerInstallerFunc) Install(
	ctx context.Context,
	opts analyzer.InstallOptions,
) (*analyzer.InstallResult, error) {
	return f(ctx, opts)
}

// PluginInstaller is the interface for installing plugins.
type PluginInstaller interface {
	Install(
		ctx context.Context,
		specifier string,
		opts registry.InstallOptions,
		progress func(string),
	) (*registry.InstallResult, error)
}

// PluginInstallerFunc is a function adapter for PluginInstaller.
type PluginInstallerFunc func(
	ctx context.Context,
	specifier string,
	opts registry.InstallOptions,
	progress func(string),
) (*registry.InstallResult, error)

// Install delegates to the underlying function.
func (f PluginInstallerFunc) Install(
	ctx context.Context,
	specifier string,
	opts registry.InstallOptions,
	progress func(string),
) (*registry.InstallResult, error) {
	return f(ctx, specifier, opts, progress)
}

// DirPermBase is the permission mode for the base and standard directories.
const DirPermBase = 0o700

// DirPermPlugins is the permission mode for the plugins directory.
const DirPermPlugins = 0o750

// pulumiVersionTimeout is the maximum time to wait for `pulumi version` to respond.
const pulumiVersionTimeout = 5 * time.Second

// SetupRunner holds injectable dependencies for setup steps that require
// external services (analyzer installation, plugin installation).
type SetupRunner struct {
	AnalyzerInstaller AnalyzerInstaller
	PluginInstaller   PluginInstaller
	// PluginDir overrides the plugin directory used by StepInstallPlugins.
	// Empty means <baseDir>/plugins.
	PluginDir string
}

// NewSetupRunner returns a SetupRunner wired with production defaults.
func NewSetupRunner() *SetupRunner {
	return &SetupRunner{
		AnalyzerInstaller: AnalyzerInstallerFunc(analyzer.Install),
	}
}

// FormatStatus returns a status marker appropriate for the output mode.
func FormatStatus(status StepStatus, nonInteractive bool) string {
	if nonInteractive {
		switch status {
		case StepSuccess:
			return "[OK]"
		case StepWarning:
			return "[WARN]"
		case StepSkipped:
			return "[SKIP]"
		case StepError:
			return "[ERR]"
		default:
			return "[??]"
		}
	}

	switch status {
	case StepSuccess:
		return "\u2713" // ✓
	case StepWarning:
		return "!"
	case StepSkipped:
		return "-"
	case StepError:
		return "\u2717" // ✗
	default:
		return "?"
	}
}

// NewSetupCmd creates the top-level setup command that bootstraps the FinFocus environment.
func NewSetupCmd() *cobra.Command {
	return NewSetupCmdWithRunner(NewSetupRunner())
}

// NewSetupCmdWithRunner creates the setup command with the given runner for dependency injection.
func NewSetupCmdWithRunner(runner *SetupRunner) *cobra.Command {
	var opts SetupOptions

	cmd := &cobra.Command{
		Use:   "setup",
		Args:  cobra.NoArgs,
		Short: "Bootstrap the FinFocus environment",
		Long: `Sets up the FinFocus environment by creating directories, initializing
configuration, installing the Pulumi analyzer, and installing default plugins.

This command installs a fixed plugin list and does not read a plan. To install
the public pricing plugins a plan needs, pass --auto-install, set
FINFOCUS_AUTO_INSTALL, or set auto_install under plugin_host.

This command is idempotent — it is safe to run multiple times. Existing
configuration files are preserved, and already-installed components are
detected without modification.`,
		Example: `  # Full setup
  finfocus setup

  # CI/CD setup (no TTY-dependent output)
  finfocus setup --non-interactive

  # Setup without plugins (offline environments)
  finfocus setup --skip-plugins

  # Setup directories and config only
  finfocus setup --skip-analyzer --skip-plugins`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runSetup(cmd, &opts, runner)
		},
	}

	cmd.Flags().BoolVar(&opts.NonInteractive, "non-interactive", false,
		"Disable TTY-dependent output (status symbols, color)")
	cmd.Flags().BoolVar(&opts.SkipAnalyzer, "skip-analyzer", false,
		"Skip Pulumi analyzer installation")
	cmd.Flags().BoolVar(&opts.SkipPlugins, "skip-plugins", false,
		"Skip default plugin installation")

	return cmd
}

// runSetup orchestrates all setup steps using a collect-and-continue pattern.
// Each step is executed sequentially. Failures in one step do not prevent
// subsequent steps from running. The function returns an error only if a
// critical step fails.
func runSetup(cmd *cobra.Command, opts *SetupOptions, runner *SetupRunner) error {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}

	if !opts.SkipPlugins {
		if secureErr := registry.CheckSecurePlugins(false); secureErr != nil {
			return toValidationError(ctx, secureErr)
		}
	}

	traceID := logging.GetOrGenerateTraceID(ctx)
	ctx = logging.ContextWithTraceID(ctx, traceID)

	log := logging.FromContext(ctx)

	// Auto-detect non-interactive mode when stdin is not a TTY
	if !opts.NonInteractive && !isTerminal(os.Stdin) {
		opts.NonInteractive = true
	}

	result := &SetupResult{}

	// Step 1: Display version
	step := StepDisplayVersion()
	printStep(cmd, step, opts.NonInteractive)
	result.Steps = append(result.Steps, step)

	// Step 2: Detect Pulumi
	step = StepDetectPulumi(ctx)
	printStep(cmd, step, opts.NonInteractive)
	result.Steps = append(result.Steps, step)

	// Resolve config directory once for all steps that need it
	baseDir := config.ResolveConfigDir()

	pluginRunner := *runner
	if pluginRunner.PluginDir == "" {
		pluginRunner.PluginDir = config.New().PluginDir
	}

	// Step 3: Create directories
	dirSteps := stepCreateDirectories(baseDir, pluginRunner.PluginDir)
	for _, s := range dirSteps {
		printStep(cmd, s, opts.NonInteractive)
		result.Steps = append(result.Steps, s)
	}

	// Step 4: Initialize config
	step = StepInitConfig(baseDir)
	printStep(cmd, step, opts.NonInteractive)
	result.Steps = append(result.Steps, step)

	// Step 5: Install analyzer
	if opts.SkipAnalyzer {
		step = StepResult{
			Name:    stepNameAnalyzerInstall,
			Status:  StepSkipped,
			Message: "Skipped analyzer installation",
		}
	} else {
		step = runner.StepInstallAnalyzer(ctx)
	}
	printStep(cmd, step, opts.NonInteractive)
	result.Steps = append(result.Steps, step)

	// Step 6: Install plugins
	if opts.SkipPlugins {
		step = StepResult{
			Name:    stepNamePluginInstall,
			Status:  StepSkipped,
			Message: "Skipped plugin installation",
		}
		printStep(cmd, step, opts.NonInteractive)
		result.Steps = append(result.Steps, step)
	} else {
		pluginSteps := pluginRunner.StepInstallPlugins(ctx, baseDir)
		for _, s := range pluginSteps {
			printStep(cmd, s, opts.NonInteractive)
			result.Steps = append(result.Steps, s)
		}
	}

	if !opts.SkipPlugins {
		printPluginUpdates(cmd, startPluginUpdates(ctx, nil)())
	}
	// Compute aggregate status
	computeAggregateStatus(result)

	// Print summary
	printSummary(cmd, result)

	if result.HasErrors {
		joinedErr := collectCriticalErrors(result)
		log.Error().
			Ctx(ctx).
			Str("component", "setup").
			Err(joinedErr).
			Msg("setup completed with critical errors")
		return fmt.Errorf("setup failed: one or more critical steps failed: %w", joinedErr)
	}

	return nil
}

// printStep outputs a single step's status line.
func printStep(cmd *cobra.Command, step StepResult, nonInteractive bool) {
	marker := FormatStatus(step.Status, nonInteractive)
	cmd.Printf("%s %s\n", marker, step.Message)
}

// printSummary outputs the final completion message.
func printSummary(cmd *cobra.Command, result *SetupResult) {
	cmd.Println()
	if result.HasErrors {
		cmd.Println("Setup completed with errors. Review the messages above for remediation steps.")
	} else {
		cmd.Println("Setup complete! Run 'finfocus cost projected --pulumi-json plan.json' to get started.")
	}
}

// computeAggregateStatus updates the HasErrors and HasWarnings flags on the result.
func computeAggregateStatus(result *SetupResult) {
	for _, s := range result.Steps {
		if s.Status == StepError && s.Critical {
			result.HasErrors = true
		}
		if s.Status == StepWarning {
			result.HasWarnings = true
		}
	}
}

// collectCriticalErrors returns a joined error from all critical step failures.
func collectCriticalErrors(result *SetupResult) error {
	var stepErrs []error
	for _, s := range result.Steps {
		if s.Status == StepError && s.Critical && s.Err != nil {
			stepErrs = append(stepErrs, s.Err)
		}
	}
	return errors.Join(stepErrs...)
}

// pluginInstalled reports whether the registry can resolve an installed version of
// the named plugin under pluginDir, i.e. at least one valid semver version directory
// (with or without a "v" prefix, symlinks followed) containing a plugin binary.
func pluginInstalled(pluginDir, pluginName string) bool {
	_, found, _, err := registry.New(pluginDir).GetLatestPlugin(pluginName)
	return err == nil && found
}

// StepDisplayVersion prints the FinFocus version and Go runtime info.
func StepDisplayVersion() StepResult {
	ver := version.GetVersion()
	goVer := runtime.Version()
	msg := fmt.Sprintf("FinFocus v%s (%s)", ver, goVer)
	return StepResult{
		Name:    "Version display",
		Status:  StepSuccess,
		Message: msg,
	}
}

// StepDetectPulumi checks if the pulumi CLI is on PATH and reports its version.
func StepDetectPulumi(ctx context.Context) StepResult {
	log := logging.FromContext(ctx)

	_, err := exec.LookPath("pulumi")
	if err != nil {
		log.Debug().
			Ctx(ctx).
			Str("component", "setup").
			Msg("pulumi CLI not found on PATH")
		return StepResult{
			Name:    stepNamePulumiDetection,
			Status:  StepWarning,
			Message: "Pulumi CLI not found on PATH. Install from https://www.pulumi.com/docs/install/",
			Err:     err,
		}
	}

	// Get Pulumi version
	timeoutCtx, cancel := context.WithTimeout(ctx, pulumiVersionTimeout)
	defer cancel()
	out, runErr := exec.CommandContext(timeoutCtx, "pulumi", "version").Output()
	if runErr != nil {
		log.Debug().
			Ctx(ctx).
			Str("component", "setup").
			Err(runErr).
			Msg("failed to get pulumi version")
		return StepResult{
			Name:    stepNamePulumiDetection,
			Status:  StepWarning,
			Message: "Pulumi CLI found but could not determine version",
			Err:     runErr,
		}
	}

	pulumiVer := strings.TrimSpace(string(out))
	return StepResult{
		Name:    stepNamePulumiDetection,
		Status:  StepSuccess,
		Message: fmt.Sprintf("Pulumi CLI detected (%s)", pulumiVer),
	}
}

// StepCreateDirectories creates the required FinFocus directories.
// Returns one StepResult per directory.
func StepCreateDirectories(baseDir string) []StepResult {
	return stepCreateDirectories(baseDir, filepath.Join(baseDir, "plugins"))
}

// stepCreateDirectories is StepCreateDirectories with the plugin directory
// chosen by the caller, so a configured plugin_dir is created instead of an
// unused <baseDir>/plugins.
func stepCreateDirectories(baseDir, pluginDir string) []StepResult {
	dirs := []struct {
		path string
		perm os.FileMode
		name string
	}{
		{baseDir, DirPermBase, baseDir},
		{pluginDir, DirPermPlugins, pluginDir},
		{filepath.Join(baseDir, "cache"), DirPermBase, filepath.Join(baseDir, "cache")},
		{filepath.Join(baseDir, "logs"), DirPermBase, filepath.Join(baseDir, "logs")},
	}

	var results []StepResult
	for _, d := range dirs {
		info, err := os.Stat(d.path)
		if err == nil && info.IsDir() {
			results = append(results, StepResult{
				Name:     stepNameDirCreation,
				Status:   StepSuccess,
				Message:  fmt.Sprintf("Directory exists: %s", d.name),
				Critical: true,
			})
			continue
		}

		if mkErr := os.MkdirAll(d.path, d.perm); mkErr != nil {
			results = append(results, StepResult{
				Name:   stepNameDirCreation,
				Status: StepError,
				Message: fmt.Sprintf(
					"Failed to create %s: %v\n  Try: export FINFOCUS_HOME=/path/to/writable/directory",
					d.name,
					mkErr,
				),
				Critical: true,
				Err:      mkErr,
			})
			continue
		}

		results = append(results, StepResult{
			Name:     stepNameDirCreation,
			Status:   StepSuccess,
			Message:  fmt.Sprintf("Created %s", d.name),
			Critical: true,
		})
	}

	return results
}

// StepInitConfig initializes the default config file if one does not exist.
func StepInitConfig(baseDir string) StepResult {
	configPath := filepath.Join(baseDir, "config.hujson")

	if _, err := os.Stat(configPath); err == nil {
		return StepResult{
			Name:     stepNameConfigInit,
			Status:   StepSuccess,
			Message:  fmt.Sprintf("Config already exists (%s)", configPath),
			Critical: true,
		}
	}

	cfg := config.New()
	cfg.SetConfigPath(configPath)
	err := cfg.Load()
	if err == nil || os.IsNotExist(err) {
		err = cfg.Save()
	}
	if err != nil {
		return StepResult{
			Name:     stepNameConfigInit,
			Status:   StepError,
			Message:  fmt.Sprintf("Failed to initialize config: %v", err),
			Critical: true,
			Err:      err,
		}
	}

	return StepResult{
		Name:     stepNameConfigInit,
		Status:   StepSuccess,
		Message:  fmt.Sprintf("Initialized config (%s)", configPath),
		Critical: true,
	}
}

// StepInstallAnalyzer installs the Pulumi analyzer using the runner's AnalyzerInstaller.
func (r *SetupRunner) StepInstallAnalyzer(ctx context.Context) StepResult {
	result, err := r.AnalyzerInstaller.Install(ctx, analyzer.InstallOptions{})
	if err != nil {
		return StepResult{
			Name:   stepNameAnalyzerInstall,
			Status: StepWarning,
			Message: fmt.Sprintf(
				"Failed to install analyzer: %v\n  Try: finfocus analyzer install",
				err,
			),
			Err: err,
		}
	}

	switch result.Action {
	case analyzer.ActionInstalled:
		return StepResult{
			Name:   stepNameAnalyzerInstall,
			Status: StepSuccess,
			Message: fmt.Sprintf(
				"Installed Pulumi analyzer (v%s, %s)",
				result.Version,
				result.Method,
			),
		}
	case analyzer.ActionAlreadyCurrent:
		return StepResult{
			Name:    stepNameAnalyzerInstall,
			Status:  StepSuccess,
			Message: fmt.Sprintf("Pulumi analyzer already current (v%s)", result.Version),
		}
	case analyzer.ActionUpdateAvailable:
		return StepResult{
			Name:   stepNameAnalyzerInstall,
			Status: StepWarning,
			Message: fmt.Sprintf(
				"Pulumi analyzer installed at v%s, update available (v%s). Use: finfocus analyzer install --force",
				result.Version,
				result.CurrentVersion,
			),
		}
	default:
		return StepResult{
			Name:    stepNameAnalyzerInstall,
			Status:  StepSuccess,
			Message: fmt.Sprintf("Pulumi analyzer (v%s)", result.Version),
		}
	}
}

// StepInstallPlugins installs the default plugin set.
// Returns one StepResult per plugin in the default set.
// baseDir is the resolved FinFocus home directory (e.g., ~/.finfocus); plugins go
// to r.PluginDir when set, so setup installs where discovery reads.
func (r *SetupRunner) StepInstallPlugins(ctx context.Context, baseDir string) []StepResult {
	pluginDir := r.PluginDir
	if pluginDir == "" {
		pluginDir = filepath.Join(baseDir, "plugins")
	}

	var installer PluginInstaller
	if r.PluginInstaller != nil {
		installer = r.PluginInstaller
	} else {
		installer = registry.NewInstaller(pluginDir)
	}

	var results []StepResult
	for _, pluginName := range DefaultPlugins {
		// Check if already installed using the registry's version resolution,
		// so setup agrees with plugin list/inspect about what counts as installed.
		if pluginInstalled(pluginDir, pluginName) {
			results = append(results, StepResult{
				Name:    stepNamePluginInstall,
				Status:  StepSuccess,
				Message: fmt.Sprintf("Plugin already installed: %s", pluginName),
			})
			continue
		}

		installResult, err := installer.Install(ctx, pluginName, registry.InstallOptions{
			FallbackToLatest: true,
			PluginDir:        pluginDir,
		}, nil)
		if err != nil {
			results = append(results, StepResult{
				Name:   stepNamePluginInstall,
				Status: StepWarning,
				Message: fmt.Sprintf(
					"Failed to install plugin %s: %v%s",
					pluginName,
					err,
					setupRetryHint(pluginName, err),
				),
				Err: err,
			})
			continue
		}

		verInfo := installResult.Version
		if verInfo == "" {
			verInfo = "latest"
		}
		results = append(results, StepResult{
			Name:    stepNamePluginInstall,
			Status:  StepSuccess,
			Message: fmt.Sprintf("Installed plugin: %s (%s)", installResult.Name, verInfo),
		})
	}

	return results
}

func setupRetryHint(pluginName string, err error) string {
	if errors.Is(err, registry.ErrSecureModeRefusal) && registry.IsUnverifiableRelease(err) {
		return ""
	}
	return "\n  Try later: finfocus plugin install " + pluginName
}

func printPluginUpdates(cmd *cobra.Command, rows []registry.CatalogPlugin) {
	for _, row := range rows {
		marker := ""
		if row.UpdateAvailable {
			marker = " (update available)"
		}
		current := row.InstalledVersions[len(row.InstalledVersions)-1]
		cmd.Printf("%s %s, latest %s%s\n", row.Name, current, row.LatestVersion, marker)
	}
}
