package cli

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/registry"
)

func TestPluginUpdateCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("FINFOCUS_HOME", home)
	t.Setenv("GITHUB_TOKEN", "do-not-send")
	var hits atomic.Int32
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		assert.Empty(t, r.Header.Get("Authorization"))
		ext := "tar.gz"
		if runtime.GOOS == "windows" {
			ext = "zip"
		}
		fmt.Fprintf(
			w,
			`[{"tag_name":"v3.0.0","assets":[{"name":"checksums.txt"}]},{"tag_name":"v2.0.0","assets":[{"name":"aws-public_2.0.0_%s_%s.%s"}]}]`,
			runtime.GOOS,
			runtime.GOARCH,
			ext,
		)
	}))
	defer host.Close()
	t.Setenv("FINFOCUS_GITHUB_API", host.URL)
	installed := []registry.PluginInfo{{Name: "aws-public", Version: "1.0.0"}, {Name: "local-only", Version: "1.0.0"}}
	rows := installedUpdates(t.Context(), installed)
	require.Len(t, rows, 1)
	assert.True(t, rows[0].UpdateAvailable)
	assert.Contains(t, rows[0].LatestVersion, "2.0.0")
	var stderr bytes.Buffer
	cmd := &cobra.Command{Use: "overview"}
	cmd.SetErr(&stderr)
	sink := newESCWarnSink(cmd)
	sink.Hold()
	warnPluginUpdates(sink, rows)
	assert.Empty(t, stderr.String())
	sink.Release()
	assert.Equal(t, "WARNING: aws-public 1.0.0 is out of date (latest v2.0.0). "+
		`Run "finfocus plugin update aws-public".`+"\n", stderr.String())
	installed[0].Version = "v2.0.0"
	assert.False(t, installedUpdates(t.Context(), installed)[0].UpdateAvailable)
	assert.EqualValues(t, 1, hits.Load())
	files, err := filepath.Glob(filepath.Join(config.ResolveConfigDir(), "cache", "updates", "*"))
	require.NoError(t, err)
	require.Len(t, files, 1)
	require.NoError(t, os.WriteFile(files[0], []byte("{"), 0600))
	installedUpdates(t.Context(), installed)
	assert.EqualValues(t, 2, hits.Load())
}

func TestPluginUpdateStablePath(t *testing.T) {
	t.Parallel()
	entry := registry.RegistryEntry{Name: "demo", AssetHints: &registry.RegistryAssetHints{}}
	other := entry
	other.AssetHints = &registry.RegistryAssetHints{}
	assert.Equal(t, releasePath("demo", entry), releasePath("demo", other))
}

func TestPluginUpdateCustomAdvice(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	require.NoError(t, config.SaveInstalledPlugins([]config.InstalledPlugin{{Name: "demo", Registry: "team"}}))
	var stderr bytes.Buffer
	cmd := &cobra.Command{Use: "overview"}
	cmd.SetErr(&stderr)
	warnPluginUpdates(
		newESCWarnSink(cmd),
		[]registry.CatalogPlugin{
			{Name: "demo", InstalledVersions: []string{"1.0.0"}, LatestVersion: "2.0.0", UpdateAvailable: true},
		},
	)
	assert.Contains(t, stderr.String(), "finfocus plugin registry install team demo")
}

func TestPluginUpdateUnavailable(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	t.Setenv("FINFOCUS_GITHUB_API", server.URL)
	for range 2 {
		assert.Empty(t, installedUpdates(t.Context(), []registry.PluginInfo{{Name: "aws-public", Version: "1.0.0"}}))
	}
	assert.EqualValues(t, 1, hits.Load())
}

func TestPluginUpdateStoppedLookupIsNotCached(t *testing.T) {
	plugins := []registry.PluginInfo{{Name: "aws-public", Version: "1.0.0"}}
	for _, mode := range []string{"deadline", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("FINFOCUS_HOME", t.TempDir())
			t.Setenv("GITHUB_TOKEN", "do-not-send")
			started := make(chan struct{})
			var hits atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if hits.Add(1) == 1 {
					close(started)
					<-r.Context().Done()
					return
				}
				ext := "tar.gz"
				if runtime.GOOS == "windows" {
					ext = "zip"
				}
				fmt.Fprintf(w,
					`[{"tag_name":"v2.0.0","assets":[{"name":"aws-public_2.0.0_%s_%s.%s"}]}]`,
					runtime.GOOS, runtime.GOARCH, ext)
			}))
			t.Cleanup(server.Close)
			t.Setenv("FINFOCUS_GITHUB_API", server.URL)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if mode == "deadline" {
				var stop context.CancelFunc
				ctx, stop = context.WithTimeout(t.Context(), 400*time.Millisecond)
				defer stop()
			} else {
				go func() {
					select {
					case <-started:
						cancel()
					case <-t.Context().Done():
					}
				}()
			}

			assert.Empty(t, installedUpdates(ctx, plugins))
			files, err := filepath.Glob(filepath.Join(config.ResolveConfigDir(), "cache", "updates", "*"))
			require.NoError(t, err)
			assert.Empty(t, files)
			require.EqualValues(t, 1, hits.Load())

			rows := installedUpdates(t.Context(), plugins)
			require.Len(t, rows, 1)
			assert.True(t, rows[0].UpdateAvailable)
			assert.EqualValues(t, 2, hits.Load())
		})
	}
}

func TestPluginUpdateDeadline(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	host := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer host.Close()
	t.Setenv("FINFOCUS_GITHUB_API", host.URL)
	ctx := context.WithValue(t.Context(), updatesEnabledKey{}, true)
	start := time.Now()
	finish := startPluginUpdates(ctx, []registry.PluginInfo{{Name: "aws-public", Version: "1.0.0"}})
	assert.Empty(t, finish())
	assert.Less(t, time.Since(start), updateBudget+500*time.Millisecond)
}

func TestPluginUpdateWebDisabled(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_UPDATE_CHECK", "false")
	config.ResetGlobalConfigForTest()
	t.Cleanup(config.ResetGlobalConfigForTest)
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	t.Setenv("FINFOCUS_GITHUB_API", server.URL)
	rows, err := pluginCatalog(t.Context(), registry.NewCustomRegistryService(nil))
	require.NoError(t, err)
	assert.NotEmpty(t, rows)
	assert.Zero(t, hits.Load())
}

func TestPricingUpdatesFollowsConfiguredFormat(t *testing.T) {
	tests := []struct {
		format   string
		wantWarn bool
	}{
		{format: "json", wantWarn: false},
		{format: "ndjson", wantWarn: false},
		{format: "table", wantWarn: true},
	}
	for _, tt := range tests {
		t.Run(tt.format, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("FINFOCUS_HOME", home)
			t.Setenv("GITHUB_TOKEN", "do-not-send")
			require.NoError(t, os.WriteFile(filepath.Join(home, "config.hujson"),
				[]byte(`{"output":{"default_format":"`+tt.format+`"},"updates":{"check":true}}`), 0o600))
			pluginDir := filepath.Join(home, "plugins", "aws-public", "1.0.0")
			require.NoError(t, os.MkdirAll(pluginDir, 0o755))
			name := "finfocus-plugin-aws-public"
			if runtime.GOOS == "windows" {
				name += ".exe"
			}
			require.NoError(t, os.WriteFile(filepath.Join(pluginDir, name), []byte("#!/bin/sh\nexit 0\n"), 0o755))

			var hits atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				hits.Add(1)
				ext := "tar.gz"
				if runtime.GOOS == "windows" {
					ext = "zip"
				}
				fmt.Fprintf(w,
					`[{"tag_name":"v2.0.0","assets":[{"name":"aws-public_2.0.0_%s_%s.%s"}]}]`,
					runtime.GOOS, runtime.GOARCH, ext)
			}))
			t.Cleanup(server.Close)
			t.Setenv("FINFOCUS_GITHUB_API", server.URL)
			config.ResetGlobalConfigForTest()
			t.Cleanup(config.ResetGlobalConfigForTest)

			cmd := &cobra.Command{Use: "projected"}
			cmd.Flags().String("output", "", "output format")
			var stderr bytes.Buffer
			cmd.SetErr(&stderr)
			cmd.SetContext(context.Background())
			ctx := contextWithNoPluginsHint(cmd, false)
			ctx = context.WithValue(ctx, updatesEnabledKey{}, true)
			cmd.SetContext(contextWithESCWarn(ctx, newESCWarnSink(cmd)))

			pricingUpdates(cmd)()

			if tt.wantWarn {
				assert.EqualValues(t, 1, hits.Load())
				assert.Contains(t, stderr.String(), "aws-public 1.0.0 is out of date")
				return
			}
			assert.Zero(t, hits.Load())
			assert.Empty(t, stderr.String())
		})
	}
}
