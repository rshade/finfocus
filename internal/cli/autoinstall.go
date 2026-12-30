package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/registry"
	"github.com/rshade/finfocus/internal/resourcetype"
)

const autoInstallFlag = "auto-install"

// publicInstaller replaces the production installer in tests.
type publicInstaller func(ctx context.Context, adapter string, providers []string) (bool, error)

type publicApply struct {
	adapter   string
	providers []string
	entries   []registry.RegistryEntry
	covered   map[string]struct{}
	install   func(ctx context.Context, name string, opts registry.InstallOptions) (registry.InstallResult, error)
	write     func(line string)
}

func rejectBadAutoInstall(ctx context.Context, cmd *cobra.Command) error {
	_, err := autoInstallEnabled(cmd)
	if err != nil {
		return toValidationError(ctx, err)
	}
	return nil
}

func autoInstallEnabled(cmd *cobra.Command) (bool, error) {
	changed, value, err := autoInstallFlagValue(cmd)
	if err != nil {
		return false, err
	}
	configured := false
	if cfg := config.InitializedGlobalConfig(); cfg != nil {
		configured = cfg.PluginHostConfig.AutoInstall
	}
	return config.ResolveAutoInstall(os.Getenv, configured, changed, value)
}

func autoInstallFlagValue(cmd *cobra.Command) (bool, bool, error) {
	if cmd == nil {
		return false, false, nil
	}
	flag := cmd.Flags().Lookup(autoInstallFlag)
	if flag == nil || !flag.Changed {
		return false, false, nil
	}
	value, err := cmd.Flags().GetBool(autoInstallFlag)
	if err != nil {
		return false, false, err
	}
	return true, value, nil
}

// copyAutoInstallFlag copies a changed root --auto-install onto the overview
// command that bare finfocus builds. That command is not in the parsed tree,
// so it would otherwise ignore the flag. An explicit false is copied too.
func copyAutoInstallFlag(src, dst *cobra.Command) error {
	if src == nil || dst == nil {
		return nil
	}
	flag := src.Flags().Lookup(autoInstallFlag)
	if flag == nil || !flag.Changed {
		return nil
	}
	if dst.Flags().Lookup(autoInstallFlag) == nil {
		dst.Flags().Bool(autoInstallFlag, false, "")
	}
	return dst.Flags().Set(autoInstallFlag, flag.Value.String())
}

func installPlanPlugins(
	ctx context.Context,
	cmd *cobra.Command,
	adapter string,
	providers []string,
	seam publicInstaller,
) (bool, error) {
	if seam != nil {
		return seam(ctx, adapter, providers)
	}
	return installPublicPricingPlugins(ctx, cmd, adapter, providers)
}

func installPublicPricingPlugins(
	ctx context.Context,
	cmd *cobra.Command,
	adapter string,
	providers []string,
) (bool, error) {
	enabled, err := autoInstallEnabled(cmd)
	if err != nil || !enabled {
		return false, err
	}
	entries, err := loadPublicCatalog()
	if err != nil {
		writePublicInstallLine(ctx, cmd, fmt.Sprintf(
			"Could not read the plugin catalog, so no public pricing plugin was installed: %s", err,
		))
		return false, nil
	}
	covered, err := registry.ScanInstalledPricingCoverage(registry.DefaultPluginDir(), entries)
	if err != nil {
		writePublicInstallLine(ctx, cmd, fmt.Sprintf(
			"Could not check installed plugins, so no public pricing plugin was installed: %s", err,
		))
		return false, nil
	}
	return applyPublicInstall(ctx, cmd, publicApply{
		adapter:   adapter,
		providers: providers,
		entries:   entries,
		covered:   covered,
		install:   catalogPublicInstaller,
	})
}

func applyPublicInstall(ctx context.Context, cmd *cobra.Command, apply publicApply) (bool, error) {
	choices := registry.SelectPublicPlugins(apply.entries, apply.covered, apply.providers, apply.adapter)
	if len(choices) == 0 {
		return false, nil
	}
	installedVersion := map[string]string{}
	failed := map[string]error{}
	anyInstalled := false
	opts := publicInstallOptions()
	for _, choice := range choices {
		if choice.Action == registry.PublicInstallAmbiguous {
			apply.emit(ctx, cmd, ambiguousInstallLine(choice.Provider, choice.Plugins))
			continue
		}
		version, ok := installedVersion[choice.Plugin]
		if !ok {
			if err, failedBefore := failed[choice.Plugin]; failedBefore {
				apply.emit(ctx, cmd, failedInstallLine(choice.Plugin, choice.Provider, err))
				continue
			}
			result, installErr := apply.install(ctx, choice.Plugin, opts)
			if installErr != nil {
				failed[choice.Plugin] = installErr
				apply.emit(ctx, cmd, failedInstallLine(choice.Plugin, choice.Provider, installErr))
				continue
			}
			version = displayPluginVersion(result.Version)
			installedVersion[choice.Plugin] = version
			anyInstalled = true
		}
		apply.emit(ctx, cmd, fmt.Sprintf(
			"Installed %s %s for provider %s", choice.Plugin, version, choice.Provider,
		))
	}
	return anyInstalled, nil
}

func (apply publicApply) emit(ctx context.Context, cmd *cobra.Command, line string) {
	if apply.write != nil {
		apply.write(line)
		return
	}
	writePublicInstallLine(ctx, cmd, line)
}

func publicInstallOptions() registry.InstallOptions {
	return registry.InstallOptions{
		CatalogOnly:           true,
		RequireChecksumFile:   true,
		AcceptMissingChecksum: false,
		SkipChecksum:          false,
		FallbackToLatest:      true,
	}
}

func catalogPublicInstaller(
	ctx context.Context,
	name string,
	opts registry.InstallOptions,
) (registry.InstallResult, error) {
	result, err := registry.NewInstaller("").Install(ctx, name, opts, nil)
	if err != nil || result == nil {
		return registry.InstallResult{}, err
	}
	return *result, nil
}

// loadPublicCatalog reads the embedded catalog. Tests replace it because a
// committed catalog cannot be made to fail.
//
//nolint:gochecknoglobals // Test seam for the catalog-read stderr line.
var loadPublicCatalog = embeddedCatalogEntries

func embeddedCatalogEntries() ([]registry.RegistryEntry, error) {
	reg, err := registry.GetEmbeddedRegistry()
	if err != nil {
		return nil, err
	}
	entries := make([]registry.RegistryEntry, 0, len(reg.Plugins))
	for _, entry := range reg.Plugins {
		entries = append(entries, entry)
	}
	return entries, nil
}

// projectedInstallProviders is who projected auto-install asks about.
// --filter removes resources from the priced set. A kept resource can still
// reference one of those, now or on the before side, and reference resolution
// type-resolves that target with the plugins that were opened. The target's
// provider is installed too. A provider the filter dropped, and that nothing
// kept references on either side, is not.
func projectedInstallProviders(inventory, filtered []engine.ResourceDescriptor) []string {
	providers := providersFromDescriptors(filtered)
	targets := referencedTargetIDs(filtered)
	if len(targets) == 0 {
		return providers
	}
	byID := make(map[string]engine.ResourceDescriptor, len(inventory))
	for _, resource := range inventory {
		if resource.ID != "" {
			byID[resource.ID] = resource
		}
	}
	for id := range targets {
		resource, ok := byID[id]
		if !ok {
			continue
		}
		providers = append(providers, planProvider(resource.Provider, resource.Type))
	}
	return providers
}

func referencedTargetIDs(resources []engine.ResourceDescriptor) map[string]struct{} {
	targets := make(map[string]struct{})
	for _, resource := range resources {
		collectRefIDs(targets, resource.Refs)
		collectRefIDs(targets, resource.OldRefs)
	}
	return targets
}

func collectRefIDs(targets map[string]struct{}, refs map[string][]string) {
	for _, urns := range refs {
		for _, urn := range urns {
			if urn != "" {
				targets[urn] = struct{}{}
			}
		}
	}
}

func providersFromDescriptors(resources []engine.ResourceDescriptor) []string {
	providers := make([]string, 0, len(resources))
	for _, resource := range resources {
		providers = append(providers, planProvider(resource.Provider, resource.Type))
	}
	return providers
}

func providersFromRows(rows []engine.OverviewRow) []string {
	providers := make([]string, 0, len(rows))
	for _, row := range rows {
		providers = append(providers, planProvider(row.Provider, row.Type))
	}
	return providers
}

func planProvider(provider, resourceType string) string {
	if name, ok := registry.ExplicitProvider(provider); ok {
		return name
	}
	name, ok := registry.ExplicitProvider(resourcetype.ExtractProvider(resourceType))
	if !ok {
		return ""
	}
	return name
}

func displayPluginVersion(version string) string {
	version = strings.TrimSpace(version)
	if version == "" {
		return "v0.0.0"
	}
	if strings.HasPrefix(strings.ToLower(version), "v") {
		return version
	}
	return "v" + version
}

func ambiguousInstallLine(provider string, plugins []string) string {
	return fmt.Sprintf(
		"More than one public pricing plugin can price provider %s (%s). "+
			"Run \"finfocus plugin install\" to choose one.",
		provider,
		strings.Join(plugins, ", "),
	)
}

func failedInstallLine(name, provider string, err error) string {
	return fmt.Sprintf("Could not install %s for provider %s: %s", name, provider, err)
}

func writePublicInstallLine(ctx context.Context, cmd *cobra.Command, line string) {
	if sink := escWarnFrom(ctx); sink != nil {
		sink.writeLine(line)
		return
	}
	if cmd != nil {
		cmd.PrintErrln(line)
		return
	}
	fmt.Fprintln(os.Stderr, line)
}
