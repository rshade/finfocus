package registry

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/rshade/finfocus/internal/resourcetype"
)

const (
	capabilityCostProjection = "cost_projection"
	capabilityCostRetrieval  = "cost_retrieval"
)

// PublicInstallAction is the decision for one provider.
type PublicInstallAction string

const (
	// PublicInstallInstall is the one marked public plugin for a provider.
	PublicInstallInstall PublicInstallAction = "install"
	// PublicInstallAmbiguous means two or more marked plugins price one provider.
	PublicInstallAmbiguous PublicInstallAction = "ambiguous"
)

// PublicInstallChoice is the install decision for one provider that is not
// already covered. Providers with no marked plugin are omitted.
type PublicInstallChoice struct {
	Provider string
	Plugin   string
	Plugins  []string
	Action   PublicInstallAction
}

// CoverageInstall is one installed plugin. ManifestProviders apply only when
// Name is not a catalog entry or alias.
type CoverageInstall struct {
	Name              string
	ManifestProviders []string
}

// ExplicitProvider returns the billing provider when name names one cloud.
// Aliases such as aws-native and azurerm use the same names as the catalog.
// Empty, unknown, pulumi, and * are not providers.
func ExplicitProvider(name string) (string, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	switch name {
	case "", "unknown", "pulumi", "*":
		return "", false
	default:
		return resourcetype.NormalizeProvider(name), true
	}
}

// SelectPublicPlugins chooses the marked public pricing plugins for providers.
// covered providers are skipped. adapter, when set, keeps only the catalog
// entry whose name or alias equals it. The result is sorted by provider.
// Plugin names inside an ambiguous choice are sorted.
func SelectPublicPlugins(
	entries []RegistryEntry,
	covered map[string]struct{},
	providers []string,
	adapter string,
) []PublicInstallChoice {
	candidates := map[string][]string{}
	for _, entry := range entries {
		if entry.Deprecated || !entry.AutoInstall || !entryPrices(entry) {
			continue
		}
		if adapter != "" && entry.Name != adapter && !slices.Contains(entry.Aliases, adapter) {
			continue
		}
		for _, raw := range entry.SupportedProviders {
			provider, ok := ExplicitProvider(raw)
			if !ok {
				continue
			}
			candidates[provider] = append(candidates[provider], entry.Name)
		}
	}

	wanted := explicitProviders(providers)
	choices := make([]PublicInstallChoice, 0, len(wanted))
	for _, provider := range wanted {
		if _, ok := covered[provider]; ok {
			continue
		}
		names := uniqueSorted(candidates[provider])
		switch len(names) {
		case 0:
			continue
		case 1:
			choices = append(choices, PublicInstallChoice{
				Provider: provider,
				Plugin:   names[0],
				Action:   PublicInstallInstall,
			})
		default:
			choices = append(choices, PublicInstallChoice{
				Provider: provider,
				Plugins:  names,
				Action:   PublicInstallAmbiguous,
			})
		}
	}
	return choices
}

// PricingCoverage returns the providers installed plugins can price.
// A catalogued plugin covers a provider only when the catalog names that
// provider and the plugin can price or retrieve cost. Any other install
// covers the providers named on its manifest.
func PricingCoverage(entries []RegistryEntry, installed []CoverageInstall) map[string]struct{} {
	byName := catalogByName(entries)
	covered := map[string]struct{}{}
	for _, item := range installed {
		if entry, ok := byName[item.Name]; ok {
			if !entryPrices(entry) {
				continue
			}
			addExplicit(covered, entry.SupportedProviders)
			continue
		}
		addExplicit(covered, item.ManifestProviders)
	}
	return covered
}

// ScanInstalledPricingCoverage reads dir the way plugin discovery does and
// returns PricingCoverage for those installs. A missing directory covers
// nothing. A directory read error is returned.
func ScanInstalledPricingCoverage(dir string, entries []RegistryEntry) (map[string]struct{}, error) {
	infos, _, err := New(dir).ListLatestPlugins()
	if err != nil {
		return nil, err
	}
	installed := make([]CoverageInstall, 0, len(infos))
	for _, info := range infos {
		item := CoverageInstall{Name: info.Name}
		manifest, loadErr := LoadManifest(filepath.Join(filepath.Dir(info.Path), manifestFileName))
		if loadErr == nil && manifest != nil {
			item.ManifestProviders = manifest.Providers
		}
		installed = append(installed, item)
	}
	return PricingCoverage(entries, installed), nil
}

const manifestFileName = "plugin.manifest.json"

func entryPrices(entry RegistryEntry) bool {
	return slices.Contains(entry.Capabilities, capabilityCostProjection) ||
		slices.Contains(entry.Capabilities, capabilityCostRetrieval)
}

func catalogByName(entries []RegistryEntry) map[string]RegistryEntry {
	byName := make(map[string]RegistryEntry, len(entries))
	for _, entry := range entries {
		byName[entry.Name] = entry
		for _, alias := range entry.Aliases {
			if _, exists := byName[alias]; !exists {
				byName[alias] = entry
			}
		}
	}
	return byName
}

func explicitProviders(providers []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(providers))
	for _, raw := range providers {
		provider, ok := ExplicitProvider(raw)
		if !ok {
			continue
		}
		if _, exists := seen[provider]; exists {
			continue
		}
		seen[provider] = struct{}{}
		out = append(out, provider)
	}
	slices.Sort(out)
	return out
}

func uniqueSorted(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	seen := map[string]struct{}{}
	out := make([]string, 0, len(names))
	for _, name := range names {
		if name == "" {
			continue
		}
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

func addExplicit(dst map[string]struct{}, providers []string) {
	for _, raw := range providers {
		provider, ok := ExplicitProvider(raw)
		if !ok {
			continue
		}
		dst[provider] = struct{}{}
	}
}
