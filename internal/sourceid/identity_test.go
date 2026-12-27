package sourceid

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveSeparatesNamespacesAndSources(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	first, second := filepath.Join(dir, "a.yaml"), filepath.Join(dir, "b.yaml")
	require.NoError(t, os.WriteFile(first, nil, 0o600))
	keys := map[string]struct{}{}
	for _, in := range []struct{ namespace, source string }{
		{"tf-id", dir}, {"cfn-id", dir}, {"cfn-id", first}, {"cfn-id", second},
	} {
		id, err := Resolve(context.Background(), in.namespace, dir, in.source, "")
		require.NoError(t, err)
		assert.Equal(t, Unscoped, id.Stack)
		keys[id.Project] = struct{}{}
	}
	assert.Len(t, keys, 4)
}

func TestNormalizeRemoteVariants(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		remote, want string
		valid        bool
	}{
		{"https://user:password@GITHUB.COM/org/repo.git?secret=x#fragment", "github.com/org/repo", true},
		{"ssh://git@GitHub.com/org/repo.git", "github.com/org/repo", true},
		{"git@GITHUB.COM:org/repo.git", "github.com/org/repo", true},
		{"https://github.com/", "", false}, {"https:///nohost", "", false}, {"https://[invalid", "", false},
		{"/local/path", "", false}, {"host:org/repo", "", false}, {"git@:repo", "", false}, {"git@host:.git", "", false},
	} {
		t.Run(tc.remote, func(t *testing.T) {
			t.Parallel()
			got, ok := normalizeRemote(tc.remote)
			assert.Equal(t, tc.valid, ok)
			assert.Equal(t, tc.want, got)
		})
	}
}
