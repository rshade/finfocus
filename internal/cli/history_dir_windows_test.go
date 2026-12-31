//go:build windows

package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

func TestDirWritableMatchesMkdirOnWindows(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		setup func(t *testing.T, dir string)
		want  bool
	}{
		{name: "plain directory", setup: func(*testing.T, string) {}, want: true},
		{name: "read-only attribute", setup: setReadOnlyAttribute, want: true},
		{name: "ACL denies subdirectories", setup: denySubdirectories, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			tt.setup(t, dir)

			assert.Equal(t, tt.want, dirWritable(dir))
			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			assert.Empty(t, entries, "the check must not create anything")

			mkdirErr := os.Mkdir(filepath.Join(dir, "hist"), 0o750)
			assert.Equal(t, tt.want, mkdirErr == nil, "mkdir: %v", mkdirErr)
		})
	}
}

func TestDirWritableMissingDirectoryOnWindows(t *testing.T) {
	t.Parallel()
	assert.False(t, dirWritable(filepath.Join(t.TempDir(), "missing")))
}

func setReadOnlyAttribute(t *testing.T, dir string) {
	t.Helper()
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { assert.NoError(t, os.Chmod(dir, 0o700)) })
}

func denySubdirectories(t *testing.T, dir string) {
	t.Helper()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	require.NoError(t, err)
	sid := "*" + user.User.Sid.String()

	out, err := exec.CommandContext(t.Context(), "icacls", dir, "/deny", sid+":(AD)").CombinedOutput()
	require.NoError(t, err, string(out))
	t.Cleanup(func() {
		// Not t.Context: it is already canceled when cleanup runs.
		undo, undoErr := exec.Command("icacls", dir, "/remove:d", sid).CombinedOutput()
		assert.NoError(t, undoErr, string(undo))
	})
}
