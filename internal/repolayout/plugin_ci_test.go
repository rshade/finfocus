package repolayout_test

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	return filepath.Join(filepath.Dir(file), "..", "..")
}

// TestEveryPluginModuleHasCI fails when a nested plugin module has no
// plugin-<name>.yml caller or is missing from the ci.yml go.mod sync list,
// which is how plugins/prometheus went untested in CI (#2475).
func TestEveryPluginModuleHasCI(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)

	mods, err := filepath.Glob(filepath.Join(root, "plugins", "*", "go.mod"))
	require.NoError(t, err)
	require.NotEmpty(t, mods)

	ci, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "ci.yml"))
	require.NoError(t, err)
	syncLine := regexp.MustCompile(`(?m)^\s*for MOD in (.+); do$`).FindSubmatch(ci)
	require.NotNil(t, syncLine, "ci.yml has no go.mod sync loop")
	synced := strings.Fields(string(syncLine[1]))

	for _, mod := range mods {
		name := filepath.Base(filepath.Dir(mod))
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			caller, readErr := os.ReadFile(filepath.Join(root, ".github", "workflows", "plugin-"+name+".yml"))
			require.NoError(
				t,
				readErr,
				"plugins/%s needs .github/workflows/plugin-%s.yml (copy plugin-scorer.yml)",
				name,
				name,
			)
			assert.Contains(t, string(caller), "plugin: "+name+"\n")
			assert.Contains(t, string(caller), "- plugins/"+name+"/**\n")
			assert.Contains(
				t,
				synced,
				"plugins/"+name+"/go.mod",
				"add plugins/%s/go.mod to the go.mod sync loop in ci.yml",
				name,
			)
		})
	}
}
