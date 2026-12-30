package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tagpolicy "github.com/rshade/finfocus/plugins/tag-policy"
)

func TestRunRejectsABrokenPolicyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.hujson")
	t.Setenv(tagpolicy.EnvPolicyFile, path)

	orig := os.Stderr
	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	os.Stderr = writer //nolint:reassign // capture the startup log
	t.Cleanup(func() {
		os.Stderr = orig //nolint:reassign // restore stderr after the test
	})

	code := run()
	require.NoError(t, writer.Close())
	logged, err := io.ReadAll(reader)
	require.NoError(t, err)

	assert.Equal(t, 1, code)
	loggedText := string(logged)
	assert.Contains(t, loggedText, path)
	assert.Contains(t, loggedText, "invalid tag policy configuration")
}
