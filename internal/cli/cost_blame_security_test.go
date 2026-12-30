package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/stackload"
	"github.com/rshade/finfocus/internal/webui"
)

const blameLeak = "LEAKED-VALUE"

// TestCostBlameLeaksNoSecret changes a database's secrets together with its
// class, declares it behind a symlink that leaves the project, and lets Pulumi
// print the passphrase. MCP returns the command's own JSON.
func TestCostBlameLeaksNoSecret(t *testing.T) {
	home := t.TempDir()
	t.Setenv("FINFOCUS_HOME", home)
	project, outside := t.TempDir(), t.TempDir()
	require.NoError(
		t,
		os.WriteFile(filepath.Join(project, "Pulumi.yaml"), []byte("name: shop\nruntime: nodejs\n"), 0o600),
	)
	require.NoError(t, os.WriteFile(filepath.Join(outside, "index.ts"), []byte("db\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(project, "app.ts"), []byte("logs\n"), 0o600))
	if err := os.Symlink(outside, filepath.Join(project, "link")); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}
	t.Chdir(project)

	export := func(class, marker string) []byte {
		database := dbExport("db", "db-1", map[string]any{
			"instanceClass": class, "masterPassword": marker, "apiToken": marker,
			"userData": map[string]any{blameSecretKey: blameSecretMark, "plaintext": marker},
			"tags":     map[string]any{"note": marker},
		}, map[string]any{"connectionString": marker})
		database["sourcePosition"] = "project:///link/index.ts#1,1"
		bucket := bucketExport()
		bucket["sourcePosition"] = "project:///app.ts#1,1"
		return stackExportJSON(t, database, bucket)
	}
	before, after := export("db.small", blameLeak+"-1"), export("db.large", blameLeak+"-2")
	state := filepath.Join(t.TempDir(), "state.json")
	require.NoError(t, os.WriteFile(state, after, 0o600))
	snapshot, err := stackload.LoadState(t.Context(), stackload.Source{StatePath: state, ProjectDir: project})
	require.NoError(t, err)

	located := declaredLocations(snapshot)
	require.Contains(t, located, blameURN(blameBucketType, "logs"))
	require.NotContains(t, located, blameURN(blameDBType, "db"))

	var logs bytes.Buffer
	ctx := zerolog.New(&logs).Level(zerolog.InfoLevel).WithContext(t.Context())
	deps := costBlameDeps{
		snapshot: snapshot, now: blameNow(), stack: "dev",
		daily: (&fakeDaily{stored: steppedDays(blameURN(blameDBType, "db"), 24, 28, 10, 40)}).deps(),
		history: blameHistoryDeps{
			stack: devStack(),
			cloud: cloudListing(&exportsClient{exports: map[int][]byte{5: before, 6: after}},
				cloudUpdate(6, "update", "succeeded", december(24))),
			page: stackHistoryPages("dev", func() (string, error) { return "pulumi", nil },
				func(context.Context, string, ...string) ([]byte, error) {
					return nil, errors.New("pulumi: exit status 255: incorrect passphrase " + blameLeak)
				}),
		},
	}
	report, err := executeCostBlame(ctx, blameQuery(t, blame.RawQuery{}), deps)
	require.NoError(t, err)
	require.Len(t, report.Inflections, 1)
	cause := report.Inflections[0].Causes[0]
	assert.Equal(t, blame.Direct, cause.Classification)
	assert.Nil(t, cause.Location, "a declaration outside the project is not shown")

	var out bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	for _, format := range []string{"table", "json", "ndjson"} {
		require.NoError(t, renderBlame(cmd, format, report))
	}
	page, err := webui.RedactJSON(webui.BlamePage{Report: report})
	require.NoError(t, err)
	for name, text := range map[string]string{
		"report": fmt.Sprintf("%+v", report), "output": out.String(), "web": string(page), "logs": logs.String(),
	} {
		assert.NotContains(t, text, blameLeak, name)
		assert.NotContains(t, text, "masterPassword", name)
		assert.NotContains(t, text, "apiToken", name)
		assert.NotContains(t, text, outside, name)
	}
	require.NoError(t, filepath.WalkDir(home, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() {
			return walkErr
		}
		content, readErr := os.ReadFile(path)
		assert.NotContains(t, string(content), blameLeak, path)
		return readErr
	}))
}
