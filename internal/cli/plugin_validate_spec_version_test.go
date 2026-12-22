package cli

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/registry"
	mockplugin "github.com/rshade/finfocus/test/mocks/plugin"
)

func TestManifestSpecVersionWarning(t *testing.T) {
	t.Parallel()

	mock := mockplugin.NewMockPlugin()
	mock.Configure(mockplugin.MockConfig{PluginSpecVersion: "v0.8.2"})
	server, err := mockplugin.StartMockServerWithPlugin(mock)
	require.NoError(t, err)
	t.Cleanup(server.Stop)

	tests := []struct {
		name     string
		manifest string
		want     []string
	}{
		{name: "mismatch names both versions", manifest: `{"spec_version":"0.8.1"}`, want: []string{"0.8.1", "v0.8.2"}},
		{name: "match ignores a leading v", manifest: `{"spec_version":"0.8.2"}`},
		{
			name:     "malformed version is reported",
			manifest: `{"name":"demo","version":"0.1.0","specification":{"spec_version":123}}`,
			want:     []string{"could not read manifest spec_version", "plugin.manifest.json"},
		},
		{name: "undeclared version is silent", manifest: `{"name":"demo"}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "plugin.manifest.json"), []byte(tc.manifest), 0o600))

			got := manifestSpecVersionWarning(context.Background(), mockServerLauncher{server: server},
				registry.PluginInfo{Path: filepath.Join(dir, "finfocus-plugin-demo")})

			if len(tc.want) == 0 {
				assert.Empty(t, got)
			}
			for _, version := range tc.want {
				assert.Contains(t, got, version)
			}
		})
	}

	t.Run("a plugin that does not start is reported", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(
			t,
			os.WriteFile(filepath.Join(dir, "plugin.manifest.json"), []byte(`{"spec_version":"0.8.2"}`), 0o600),
		)
		got := manifestSpecVersionWarning(context.Background(), &deadlineLauncher{},
			registry.PluginInfo{Path: filepath.Join(dir, "finfocus-plugin-demo")})
		assert.Contains(t, got, "could not check manifest spec_version")
	})
}
