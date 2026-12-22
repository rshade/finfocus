package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/cobra"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/conformance"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/registry"
)

// ErrPluginValidationFailed is returned when one or more plugins fail validation.
// This replaces [os.Exit](1) to allow proper testing and error handling (SC-002 fix).
var ErrPluginValidationFailed = errors.New("one or more plugins failed validation")

// NewPluginValidateCmd creates the plugin validate command for validating plugin installations.
func NewPluginValidateCmd() *cobra.Command {
	var targetPlugin string

	cmd := &cobra.Command{
		Use:   "validate",
		Short: "Validate installed plugins",
		Long:  "Validate that installed plugins can be loaded and respond to basic API calls",
		Example: `  # Validate all installed plugins
  finfocus plugin validate

  # Validate a specific plugin
  finfocus plugin validate --plugin aws-plugin

  # Validate the opencost plugin specifically
  finfocus plugin validate --plugin opencost`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runPluginValidateCmd(cmd, targetPlugin)
		},
	}

	cmd.Flags().StringVar(&targetPlugin, "plugin", "", "Validate a specific plugin by name")

	return cmd
}

// ValidatePlugin validates a plugin's binary and its optional manifest.
// It ensures the binary exists at plugin.Path, is not a directory, and has the executable bit set.
// If a manifest file named "plugin.manifest.json" exists in the same directory, it is loaded
// and its Name and Version fields are compared to plugin.Name and plugin.Version. The version
// comparison ignores one leading "v" on either side (see sameManifestVersion).
// The function returns nil when all checks pass; otherwise it returns an error describing the
// first failing check (missing binary, stat error, path is a directory, not executable,
// invalid manifest, or manifest name/version mismatch).
//
// ctx is reserved for future use and is not inspected.
// plugin provides the plugin's Path, Name, and Version used for validation.
func ValidatePlugin(_ context.Context, plugin registry.PluginInfo) error {
	info, err := os.Stat(plugin.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("plugin binary not found: %s", plugin.Path)
		}
		return fmt.Errorf("cannot stat plugin binary: %w", err)
	}

	if info.IsDir() {
		return errors.New("plugin path is a directory, not a binary")
	}

	if runtime.GOOS == "windows" {
		if filepath.Ext(plugin.Path) != ".exe" {
			return errors.New("plugin binary is not executable (Windows requires .exe extension)")
		}
	} else {
		if info.Mode()&0111 == 0 {
			return errors.New("plugin binary is not executable")
		}
	}

	manifestPath := filepath.Join(filepath.Dir(plugin.Path), "plugin.manifest.json")
	if _, statErr := os.Stat(manifestPath); statErr == nil {
		manifest, loadErr := registry.LoadManifest(manifestPath)
		if loadErr != nil {
			return fmt.Errorf("invalid manifest: %w", loadErr)
		}
		if manifest.Name != plugin.Name {
			return fmt.Errorf(
				"manifest name mismatch: expected %s, got %s",
				plugin.Name,
				manifest.Name,
			)
		}
		if !sameManifestVersion(manifest.Version, plugin.Version) {
			return fmt.Errorf(
				"manifest version mismatch: expected %s, got %s",
				plugin.Version,
				manifest.Version,
			)
		}
	}

	return nil
}

// runPluginValidateCmd validates installed plugins or a specific plugin and prints status to the provided command output.
// It loads configuration to locate the plugin directory, lists installed plugins from the default registry,
// filters by the optional targetPlugin, and executes the validation run for the selected plugins.
//
// Parameters:
//   - cmd: the Cobra command used for printing progress and messages.
//   - targetPlugin: optional plugin name to validate; when empty all installed plugins are validated.
//
// Returns:
//   - an error if the requested plugin cannot be found (when the plugin directory is missing or no plugins are installed),
//     if listing plugins fails (wrapped), or if filtering plugins fails. Returns nil when validation is performed or when
//     there are no plugins to validate and no specific target was requested.
func runPluginValidateCmd(cmd *cobra.Command, targetPlugin string) error {
	ctx := cmd.Context()
	jsonOutput := machineOutputRequested(cmd)

	cfg := config.New()
	if _, err := os.Stat(cfg.PluginDir); os.IsNotExist(err) {
		if targetPlugin != "" {
			return fmt.Errorf(
				"plugin '%s' not found: plugin directory does not exist",
				targetPlugin,
			)
		}
		if jsonOutput {
			return renderPluginValidationJSON(cmd, nil)
		}
		cmd.Printf("Plugin directory does not exist: %s\n", cfg.PluginDir)
		cmd.Println("No plugins to validate.")
		return nil
	}

	reg := registry.NewDefault()
	plugins, err := reg.ListPlugins()
	if err != nil {
		return fmt.Errorf("listing plugins: %w", err)
	}

	if len(plugins) == 0 {
		if targetPlugin != "" {
			return fmt.Errorf("plugin '%s' not found: no plugins installed", targetPlugin)
		}
		if jsonOutput {
			return renderPluginValidationJSON(cmd, nil)
		}
		cmd.Println("No plugins found to validate.")
		return nil
	}

	plugins, err = filterPlugins(plugins, targetPlugin)
	if err != nil {
		return err
	}

	if jsonOutput {
		return runValidationJSON(ctx, cmd, plugins)
	}
	return runValidation(ctx, cmd, plugins)
}

// filterPlugins returns a slice containing only plugins whose Name equals targetPlugin.
// If targetPlugin is empty, the original plugins slice is returned unchanged.
// If targetPlugin is non-empty and no plugins match, an error is returned.
//
// plugins is the list of available plugins to filter.
// targetPlugin is the plugin name to select.
//
// The returned slice contains all matching PluginInfo entries when matches exist,
// otherwise returns an error indicating the plugin was not found.
func filterPlugins(
	plugins []registry.PluginInfo,
	targetPlugin string,
) ([]registry.PluginInfo, error) {
	if targetPlugin == "" {
		return plugins, nil
	}

	var filtered []registry.PluginInfo
	for _, p := range plugins {
		if p.Name == targetPlugin {
			filtered = append(filtered, p)
		}
	}
	if len(filtered) == 0 {
		return nil, fmt.Errorf("plugin '%s' not found", targetPlugin)
	}
	return filtered, nil
}

// runValidation validates a set of plugins, prints per-plugin progress and a final summary.
//
// It validates each plugin in the provided slice and prints progress messages to the supplied
// Cobra command's output. Returns ErrPluginValidationFailed if any plugin fails validation,
// allowing callers to handle the error appropriately.
//
// Parameters:
//   - ctx: the context for validation operations.
//   - cmd: the Cobra command used for printing progress and summary messages.
//   - plugins: the list of plugins to validate.
//
// Returns:
//   - error: returns ErrPluginValidationFailed if any plugin fails validation,
//     nil otherwise.
func runValidation(ctx context.Context, cmd *cobra.Command, plugins []registry.PluginInfo) error {
	cmd.Printf("Validating %d plugin(s)...\n\n", len(plugins))

	validCount := 0
	for _, plugin := range plugins {
		if validateSinglePlugin(ctx, cmd, plugin) {
			validCount++
		}
	}

	cmd.Printf("\nValidation complete: %d/%d plugins valid\n", validCount, len(plugins))

	if validCount < len(plugins) {
		return ErrPluginValidationFailed
	}
	return nil
}

// displayVersion normalizes a raw version directory name for display, ensuring exactly
// one "v" prefix. registry.ListPlugins returns the raw directory name, which is already
// "v"-prefixed for registry installs (see installer.CanonicalVersion) but bare for
// manual installs. Stripping all leading "v" characters and adding exactly one back
// prevents the doubled "vv0.1.0" in text output (#1682, same pattern as #749).
// JSON output passes plugin.Version through unchanged.
func displayVersion(v string) string {
	return "v" + strings.TrimLeft(v, "v")
}

// sameManifestVersion reports whether a manifest version names the same release as the
// install directory. Registry installs use "v"-prefixed directories while manifests and
// manual installs often use the bare form, so one leading "v" is ignored on each side,
// matching registry.CompareVersions. Non-semver names compare the same way.
func sameManifestVersion(manifestVersion, dirVersion string) bool {
	return strings.TrimPrefix(manifestVersion, "v") == strings.TrimPrefix(dirVersion, "v")
}

// manifestSpecVersionWarning returns a warning message when the plugin's
// manifest declares a spec_version that disagrees with GetPluginInfo(), or one
// that cannot be read or checked.
// It returns "" when no manifest or no spec_version is present, when
// GetPluginInfo is Unimplemented, or when the versions match (ignoring one
// leading "v" on each side).
func manifestSpecVersionWarning(
	ctx context.Context, launcher pluginhost.Launcher, plugin registry.PluginInfo,
) string {
	manifest := conformance.ResolveManifestSpecVersion(plugin.Path)
	if manifest.Err != nil {
		return fmt.Sprintf("could not read manifest spec_version: %v", manifest.Err)
	}
	if manifest.Version == "" {
		return ""
	}

	probeCtx, cancel := context.WithTimeout(ctx, pluginProbeTimeout)
	defer cancel()

	conn, closeFn, err := launcher.Start(probeCtx, plugin.Path)
	if err != nil {
		return fmt.Sprintf("could not check manifest spec_version %q against binary: %v", manifest.Version, err)
	}
	defer func() { _ = closeFn() }()

	client := pbc.NewCostSourceServiceClient(conn)
	info, err := client.GetPluginInfo(probeCtx, &pbc.GetPluginInfoRequest{})
	if err != nil {
		if status.Code(err) == codes.Unimplemented {
			return ""
		}
		return fmt.Sprintf("could not check manifest spec_version %q: GetPluginInfo failed: %v", manifest.Version, err)
	}

	if cmpErr := conformance.CompareSpecVersions(manifest.Version, info.GetSpecVersion()); cmpErr != nil {
		return cmpErr.Error()
	}
	return ""
}

// validateSinglePlugin validates the given plugin and reports progress to the provided command output.
// It prints a per-plugin status line, prints any validation error, and a success message on success.
//
// Parameters:
//
//	ctx: context for cancellation and deadlines affecting validation operations.
//	cmd: Cobra command used to write progress and result messages to the command's output.
//	plugin: plugin information (name, version, path) identifying the plugin to validate.
//
// Returns:
//
//	true if the plugin passed validation and a success message was printed, false if validation failed
//	and an error message was printed.
func validateSinglePlugin(
	ctx context.Context,
	cmd *cobra.Command,
	plugin registry.PluginInfo,
) bool {
	cmd.Printf("Validating %s %s... ", plugin.Name, displayVersion(plugin.Version))

	if err := ValidatePlugin(ctx, plugin); err != nil {
		cmd.Printf("FAILED: %v\n", err)
		return false
	}

	if warning := manifestSpecVersionWarning(ctx, pluginhost.NewProcessLauncher(), plugin); warning != "" {
		cmd.Printf("OK (WARNING: %s)\n", warning)
		return true
	}

	cmd.Println("OK")
	return true
}

// pluginValidationResult is the machine-readable validation outcome for one plugin.
type pluginValidationResult struct {
	Name     string   `json:"name"`
	Version  string   `json:"version"`
	Path     string   `json:"path"`
	Valid    bool     `json:"valid"`
	Error    string   `json:"error,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

// pluginValidationReport is the machine-readable result of plugin validate.
type pluginValidationReport struct {
	Plugins    []pluginValidationResult `json:"plugins"`
	ValidCount int                      `json:"valid_count"`
	Total      int                      `json:"total"`
}

// runValidationJSON validates plugins and writes a single JSON report instead of
// per-plugin progress lines. Like runValidation it returns ErrPluginValidationFailed
// when any plugin fails.
func runValidationJSON(ctx context.Context, cmd *cobra.Command, plugins []registry.PluginInfo) error {
	results := make([]pluginValidationResult, 0, len(plugins))
	for _, plugin := range plugins {
		result := pluginValidationResult{
			Name:    plugin.Name,
			Version: plugin.Version,
			Path:    plugin.Path,
			Valid:   true,
		}
		if err := ValidatePlugin(ctx, plugin); err != nil {
			result.Valid = false
			result.Error = err.Error()
		} else if warning := manifestSpecVersionWarning(ctx, pluginhost.NewProcessLauncher(), plugin); warning != "" {
			result.Warnings = []string{warning}
		}
		results = append(results, result)
	}
	if err := renderPluginValidationJSON(cmd, results); err != nil {
		return err
	}
	for _, result := range results {
		if !result.Valid {
			return ErrPluginValidationFailed
		}
	}
	return nil
}

// renderPluginValidationJSON writes the validation report; nil results render as an
// empty plugin list.
func renderPluginValidationJSON(cmd *cobra.Command, results []pluginValidationResult) error {
	report := pluginValidationReport{Plugins: results, Total: len(results)}
	if report.Plugins == nil {
		report.Plugins = []pluginValidationResult{}
	}
	for _, result := range results {
		if result.Valid {
			report.ValidCount++
		}
	}
	return writeJSON(cmd, report)
}
