package main

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"

	tagpolicy "github.com/rshade/finfocus/plugins/tag-policy"
)

func TestRunRejectsABrokenPolicyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.hujson")
	t.Setenv(tagpolicy.EnvPolicyFile, path)
	assert.Equal(t, 1, run())
}
