package cli

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// assertSkillArchiveMatches checks that agent-skills/<skill>/<skill>.skill packs
// exactly the files on disk: every listed entry is present and every packed
// entry equals its source file.
func assertSkillArchiveMatches(t *testing.T, skill string, entries ...string) {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	dir := filepath.Join(filepath.Dir(file), "..", "..", "agent-skills", skill)

	archive, err := zip.OpenReader(filepath.Join(dir, skill+".skill"))
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, archive.Close())
	})

	names := map[string]bool{}
	for _, packedFile := range archive.File {
		names[packedFile.Name] = true
		rel := strings.TrimPrefix(packedFile.Name, skill+"/")
		packed, openErr := packedFile.Open()
		require.NoError(t, openErr)
		got, readErr := io.ReadAll(packed)
		require.NoError(t, packed.Close())
		require.NoError(t, readErr)
		want, wantErr := os.ReadFile(filepath.Join(dir, rel))
		require.NoError(t, wantErr)
		assert.Equal(t, string(want), string(got), "%s is stale in the archive", packedFile.Name)
	}
	for _, entry := range entries {
		assert.True(t, names[skill+"/"+entry], "%s/%s is missing from the archive", skill, entry)
	}
}

func TestFinfocusInstallSkillArchive(t *testing.T) {
	t.Parallel()
	assertSkillArchiveMatches(t, "finfocus-install",
		"SKILL.md",
		"references/install-commands.md",
		"references/registry-plugins.md",
	)
}
