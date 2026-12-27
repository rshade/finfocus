package docexamples_test

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/rogpeppe/go-internal/testscript"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/docexamples"
)

const (
	repoRoot       = "../.."
	fixtureVersion = "0.1.0"
	updateEnv      = "UPDATE_DOCS_EXAMPLES"
)

// TestScripts runs every documented command with the real binary. Prices come
// from a fixture plugin and stack data from a stand-in pulumi, so nothing
// leaves the machine. The scripts are not parallel with the builds before them:
// a concurrent fork can hold a just-written binary open (golang/go#22315).
//
//nolint:paralleltest // builds binaries and then executes them
func TestScripts(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the real binary")
	}
	if runtime.GOOS == "windows" {
		t.Skip("the documented examples are POSIX shell")
	}
	root, err := filepath.Abs(repoRoot)
	require.NoError(t, err)
	trackSources(t, root)

	bin, plugins := t.TempDir(), t.TempDir()
	build(t, root, filepath.Join(bin, "finfocus"), "./cmd/finfocus")
	build(t, root, filepath.Join(bin, "pulumi"), "./internal/docexamples/testdata/fakepulumi")
	fixture := filepath.Join(plugins, "fixture")
	build(t, root, fixture, "./internal/docexamples/testdata/fixtureplugin")
	carbon := filepath.Join(plugins, "finfocus-plugin-carbon")
	build(t, filepath.Join(root, "plugins", "carbon"), carbon, "./cmd")
	releases := serveCarbonRelease(t, carbon)

	jq := jqWorks(t)
	if os.Getenv("CI") != "" {
		require.True(t, jq, "CI must run the examples that use jq")
	}

	testscript.Run(t, testscript.Params{
		Dir:                 filepath.Join(root, docexamples.ScriptsDir),
		UpdateScripts:       os.Getenv(updateEnv) != "",
		RequireExplicitExec: true,
		RequireUniqueNames:  true,
		Setup: func(env *testscript.Env) error {
			env.Setenv("PATH", bin+string(os.PathListSeparator)+env.Getenv("PATH"))
			env.Setenv("HOME", env.WorkDir)
			env.Setenv("FINFOCUS_HOME", filepath.Join(env.WorkDir, "home"))
			env.Setenv("FINFOCUS_UPDATE_CHECK", "false")
			env.Setenv("FINFOCUS_GITHUB_API", releases)
			// Loopback bypasses the proxy, so only a call that leaves the
			// machine reaches this closed port and fails.
			env.Setenv("HTTP_PROXY", "http://127.0.0.1:2")
			env.Setenv("HTTPS_PROXY", "http://127.0.0.1:2")
			return os.CopyFS(env.WorkDir, os.DirFS(filepath.Join(root, docexamples.ScriptsDir, "fixtures")))
		},
		Condition: func(condition string) (bool, error) {
			if condition != "jq" {
				return false, fmt.Errorf("unknown condition %q", condition)
			}
			return jq, nil
		},
		Cmds: map[string]func(*testscript.TestScript, bool, []string){
			"fixture-plugin": func(ts *testscript.TestScript, _ bool, names []string) {
				for _, name := range names {
					ts.Check(installFixture(ts.Getenv("FINFOCUS_HOME"), fixture, name))
				}
			},
			"configure": func(ts *testscript.TestScript, _ bool, args []string) {
				if len(args) != 1 {
					ts.Fatalf("usage: configure config.yaml")
				}
				ts.Check(configure(ts.Getenv("FINFOCUS_HOME"), ts.ReadFile(args[0])))
			},
		},
	})
}

// TestPagesMatchScripts fails when a page was edited without its script, or a
// script without `make docs-examples`.
func TestPagesMatchScripts(t *testing.T) {
	t.Parallel()
	scripts, err := docexamples.Load(repoRoot)
	require.NoError(t, err)
	pages := make([]string, 0, len(scripts))
	for _, script := range scripts {
		pages = append(pages, script.Page)
	}
	assert.Subset(t, pages, []string{
		"docs/src/content/docs/getting-started/quickstart.md",
		"docs/src/content/docs/guides/budgets.md",
		"docs/src/content/docs/plugins/carbon.md",
		"docs/src/content/docs/reference/cli/finfocus_cost_projected.md",
	}, "these pages must keep an archive")
	for _, script := range scripts {
		t.Run(script.Name, func(t *testing.T) {
			t.Parallel()
			data, readErr := os.ReadFile(filepath.Join(repoRoot, script.Page))
			require.NoError(t, readErr)
			page := string(data)
			rendered, renderErr := script.Render(page)
			require.NoError(t, renderErr)
			assert.Equal(t, rendered, page, "%s is out of date. Run 'make docs-examples'", script.Page)
			assert.NotEmpty(t, docexamples.Commands(page))
			assert.Empty(t, script.Uncovered(page), "%s documents commands %s does not run", script.Page, script.Name)
		})
	}
}

// trackSources lists the directories the binaries are built from. The builds run
// in child processes, which go test's result cache does not see: without this, a
// cached pass would hide a change to the CLI or the carbon plugin. The cache
// records each directory the test opens, with its files' sizes and times.
func trackSources(t *testing.T, root string) {
	t.Helper()
	for _, dir := range []string{"cmd", "internal", "pkg", "plugins/carbon"} {
		require.NoError(t, filepath.WalkDir(filepath.Join(root, dir), func(_ string, _ fs.DirEntry, err error) error {
			return err
		}))
	}
}

// jqWorks reports whether jq runs without the caller's home directory, as it
// does in a script. A version manager's shim can be on PATH and still fail.
func jqWorks(t *testing.T) bool {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "jq", "--version")
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + cmd.Dir}
	return cmd.Run() == nil
}

func build(t *testing.T, dir, output, pkg string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", output, pkg)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

func installFixture(home, binary, name string) error {
	file := "finfocus-plugin-" + name
	dir := filepath.Join(home, "plugins", name, fixtureVersion)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	return os.Symlink(binary, filepath.Join(dir, file))
}

// configure installs a documented YAML example as the global config. finfocus
// migrates it to config.hujson on the next run.
func configure(home, yaml string) error {
	if err := os.MkdirAll(home, 0o750); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(home, "config.hujson")); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(home, "config.yaml"), []byte(yaml), 0o600)
}

// serveCarbonRelease stands in for the GitHub API with one carbon release that
// holds the plugin built from this repository. It returns the server's URL.
func serveCarbonRelease(t *testing.T, binary string) string {
	t.Helper()
	asset := fmt.Sprintf("finfocus-plugin-carbon_%s_%s_%s.tar.gz", fixtureVersion, runtime.GOOS, runtime.GOARCH)
	archive := filepath.Join(t.TempDir(), asset)
	writeArchive(t, archive, binary)
	data, err := os.ReadFile(archive)
	require.NoError(t, err)

	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	releases, err := json.Marshal([]map[string]any{{
		"tag_name": "carbon-v" + fixtureVersion,
		"assets": []map[string]any{
			{"name": asset, "size": len(data), "browser_download_url": server.URL + "/download/" + asset},
			{"name": "checksums.txt", "size": 1, "browser_download_url": server.URL + "/download/checksums.txt"},
		},
	}})
	require.NoError(t, err)
	mux.HandleFunc("GET /repos/rshade/finfocus/releases", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(releases)
	})
	mux.HandleFunc("GET /download/"+asset, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(data)
	})
	mux.HandleFunc("GET /download/checksums.txt", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, "%x  %s\n", sha256.Sum256(data), asset)
	})
	return server.URL
}

func writeArchive(t *testing.T, path, binary string) {
	t.Helper()
	data, err := os.ReadFile(binary)
	require.NoError(t, err)
	file, err := os.Create(path)
	require.NoError(t, err)
	compressed := gzip.NewWriter(file)
	archive := tar.NewWriter(compressed)
	require.NoError(t, archive.WriteHeader(&tar.Header{
		Name: filepath.Base(binary), Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg,
	}))
	_, err = archive.Write(data)
	require.NoError(t, err)
	require.NoError(t, archive.Close())
	require.NoError(t, compressed.Close())
	require.NoError(t, file.Close())
}
