package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/registry"
)

const updateBudget = 2 * time.Second
const updateLifetime = 24 * time.Hour

type updatesEnabledKey struct{}

type releaseRecord struct {
	Version string    `json:"version,omitempty"`
	Checked time.Time `json:"checked"`
}

func releasePath(name string, source any) string {
	// JSON keeps asset hints stable across processes, including pointer fields.
	key, _ := json.Marshal([]any{runtime.GOOS, runtime.GOARCH, os.Getenv("FINFOCUS_GITHUB_API"), name, source})
	filename := fmt.Sprintf("%x.json", sha256.Sum256(key))
	return filepath.Join(config.ResolveConfigDir(), "cache", "updates", filename)
}

func cachedRelease(path string) (string, bool) {
	data, err := os.ReadFile(path)
	var record releaseRecord
	if err != nil || json.Unmarshal(data, &record) != nil {
		return "", false
	}
	age := time.Since(record.Checked)
	if age < 0 || age >= updateLifetime {
		return "", false
	}
	// A timestamp alone records an unsuccessful attempt, including rate limits.
	if record.Version != "" {
		if _, err = registry.CompareVersions(record.Version, "0.0.0"); err != nil {
			return "", false
		}
	}
	return record.Version, true
}

func saveRelease(path, version string) {
	dir := filepath.Dir(path)
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	file, err := os.CreateTemp(dir, ".release-*")
	if err != nil {
		return
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(releaseRecord{version, time.Now()})
	if file.Close() == nil && err == nil {
		_ = os.Rename(file.Name(), path)
	}
}

func latestPluginVersion(ctx context.Context, entry registry.RegistryEntry, path string) (string, error) {
	if version, ok := cachedRelease(path); ok {
		if version == "" {
			return "", errors.New("release unavailable at last check")
		}
		return version, nil
	}
	owner, repo, err := splitOwnerRepo(entry.Repository)
	if err != nil {
		return "", err
	}
	client := registry.NewAnonymousGitHubClient()
	release, _, err := client.FindReleaseWithAsset(ctx, owner, repo, "", entry.Name, registry.HintsForEntry(&entry))
	if err != nil {
		// A caller that stops the lookup, including the two-second budget and
		// an aborted web request, has not learned that the release is missing.
		if !lookupStopped(ctx, err) {
			saveRelease(path, "")
		}
		return "", err
	}
	version := registry.CanonicalVersion(release.TagName, entry.TagPrefix)
	if _, err = registry.CompareVersions(version, "0.0.0"); err != nil {
		saveRelease(path, "")
		return "", err
	}
	saveRelease(path, version)
	return version, nil
}

func lookupStopped(ctx context.Context, err error) bool {
	return ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

type customCatalog struct {
	plugins []registry.CustomPlugin
	err     error
}

type updateCatalog struct {
	builtin map[string]registry.RegistryEntry
	sources []config.PluginRegistrySource
	custom  func() customCatalog
}

// A warm custom entry avoids fetching the index as well as the release.
func (c updateCatalog) lookup(ctx context.Context, name string) string {
	if entry, ok := c.builtin[name]; ok {
		version, _ := latestPluginVersion(ctx, entry, releasePath(name, entry))
		return version
	}
	if len(c.sources) == 0 {
		return ""
	}
	// An index failure is cached apart from a resolved entry, so a later
	// repository change does not reuse the previous entry's version.
	failedPath := releasePath(name, c.sources)
	if version, ok := cachedRelease(failedPath); ok {
		return version
	}
	result := c.custom()
	for _, plugin := range result.plugins {
		if plugin.Entry.Name == name {
			version, _ := latestPluginVersion(ctx, plugin.Entry, releasePath(name, plugin.Entry))
			return version
		}
	}
	if result.err != nil && !lookupStopped(ctx, result.err) {
		saveRelease(failedPath, "")
	}
	return ""
}

func installedUpdates(ctx context.Context, installed []registry.PluginInfo) []registry.CatalogPlugin {
	if len(installed) == 0 {
		return nil
	}
	entries, err := registry.GetAllPluginEntries()
	if err != nil {
		return nil
	}
	custom := registry.NewCustomRegistryService(nil)
	sources, _ := custom.List(ctx)
	catalog := updateCatalog{
		builtin: make(map[string]registry.RegistryEntry, len(entries)),
		sources: sources,
		custom: sync.OnceValue(func() customCatalog {
			plugins, catalogErr := custom.Catalog(ctx)
			return customCatalog{plugins: plugins, err: catalogErr}
		}),
	}
	for _, entry := range entries {
		catalog.builtin[entry.Name] = entry
	}
	// Merge once to deduplicate installed names before starting network work.
	names := registry.MergeCatalog(nil, installed, nil)
	type result struct{ name, version string }
	results := make(chan result, len(names))
	for _, row := range names {
		go func() { results <- result{row.Name, catalog.lookup(ctx, row.Name)} }()
	}
	var matched []registry.RegistryEntry
	versions := map[string]string{}
	for range names {
		r := <-results
		if r.version != "" {
			matched = append(matched, registry.RegistryEntry{Name: r.name})
			versions[r.name] = r.version
		}
	}
	rows := registry.MergeCatalog(matched, installed, func(e registry.RegistryEntry) (string, error) {
		return versions[e.Name], nil
	})
	valid := rows[:0]
	for _, row := range rows {
		if row.LatestVersion != "" {
			valid = append(valid, row)
		}
	}
	return valid
}

func startPluginUpdates(ctx context.Context, installed []registry.PluginInfo) func() []registry.CatalogPlugin {
	if ctx.Value(updatesEnabledKey{}) != true {
		return func() []registry.CatalogPlugin { return nil }
	}
	ctx, cancel := context.WithTimeout(ctx, updateBudget)
	done := make(chan []registry.CatalogPlugin, 1)
	go func() {
		if installed == nil {
			installed, _, _ = registry.NewDefault().ListLatestPlugins()
		}
		// Leave time to merge successful results when another host stalls.
		lookupCtx, stop := context.WithTimeout(ctx, updateBudget-100*time.Millisecond)
		defer stop()
		done <- installedUpdates(lookupCtx, installed)
	}()
	return func() []registry.CatalogPlugin {
		defer cancel()
		select {
		case rows := <-done:
			return rows
		default:
		}
		select {
		case rows := <-done:
			return rows
		case <-ctx.Done():
			return nil
		}
	}
}

// pricingUpdates warns about outdated plugins on human pricing output.
// An empty --output flag uses output.default_format. Overview's flag default
// is "table", so a configured JSON default does not silence overview.
func pricingUpdates(cmd *cobra.Command) func() {
	ctx := cmd.Context()
	if ctx == nil || ctx.Value(noPluginsHintKey{}) == nil {
		return func() {}
	}
	output, err := cmd.Flags().GetString("output")
	if err == nil && isStructuredOutputFormat(resolveOutputFormatWithConfig(cmd, output)) {
		return func() {}
	}
	finish := startPluginUpdates(ctx, nil)
	return func() { warnPluginUpdates(escWarnFrom(ctx), finish()) }
}

func warnPluginUpdates(sink *escWarnSink, rows []registry.CatalogPlugin) {
	if len(rows) == 0 {
		return
	}
	installed, _ := config.LoadInstalledPlugins()
	registries := map[string]string{}
	for _, p := range installed {
		registries[p.Name] = p.Registry
	}
	for _, row := range rows {
		if row.UpdateAvailable {
			command := "finfocus plugin update " + row.Name
			if source := registries[row.Name]; source != "" {
				command = "finfocus plugin registry install " + source + " " + row.Name
			}
			sink.writeLine(fmt.Sprintf(`WARNING: %s %s is out of date (latest %s). Run "%s".`,
				row.Name, row.InstalledVersions[len(row.InstalledVersions)-1], row.LatestVersion, command))
		}
	}
}
