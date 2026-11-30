package registry

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const stagingTestVersion = "v1.0.0"

func stagingBinaryName(name string) string {
	if runtime.GOOS == osWindows {
		return name + ".exe"
	}
	return name
}

// binaryArchive builds a platform archive holding one executable whose bytes
// are content, so a test can tell two installs of one version apart.
func binaryArchive(t *testing.T, name, content string) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "archive")
	if runtime.GOOS == osWindows {
		require.NoError(t, createZip(path+extZip, stagingBinaryName(name), []byte(content)))
		path += extZip
	} else {
		require.NoError(t, createTarGz(path+extTarGz, stagingBinaryName(name), []byte(content)))
		path += extTarGz
	}
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return data
}

// emptyArchive builds a platform archive with no executable in it.
func emptyArchive(t *testing.T) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "archive")
	files := map[string]string{"README.txt": "no binary here"}
	if runtime.GOOS == osWindows {
		path += extZip
		createTestZip(t, path, files)
	} else {
		path += extTarGz
		createTestTarGz(t, path, files)
	}
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return data
}

// stagingInstaller returns an installer and a release whose only asset is
// archive, served for name at stagingTestVersion.
func stagingInstaller(t *testing.T, name string, archive []byte) (*Installer, *GitHubRelease, string) {
	t.Helper()
	assetName := checksumTestAssetName(name, stagingTestVersion)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/download/"+assetName {
			_, _ = w.Write(archive)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(server.Close)

	client := NewGitHubClient()
	client.HTTPClient = server.Client()
	client.BaseURL = server.URL
	pluginDir := filepath.Join(t.TempDir(), "plugins")
	release := &GitHubRelease{
		TagName: stagingTestVersion,
		Assets: []ReleaseAsset{{
			Name:               assetName,
			Size:               int64(len(archive)),
			BrowserDownloadURL: server.URL + "/download/" + assetName,
		}},
	}
	return NewInstallerWithClient(client, pluginDir), release, pluginDir
}

func stagingOptions(pluginDir string, force bool) InstallOptions {
	return InstallOptions{PluginDir: pluginDir, Force: force, NoSave: true, SkipChecksum: true}
}

// requireCompleteOrAbsent fails unless installDir is missing or holds the
// plugin binary with exactly want as its content.
func requireCompleteOrAbsent(t *testing.T, installDir, name, want string) {
	t.Helper()
	if _, err := os.Stat(installDir); os.IsNotExist(err) {
		return
	}
	got, err := os.ReadFile(filepath.Join(installDir, stagingBinaryName(name)))
	require.NoError(t, err, "version directory %s exists without its binary", installDir)
	require.Equal(t, want, string(got), "version directory %s holds a partial or other install", installDir)
}

func installWorkEntries(t *testing.T, pluginPath string) []string {
	t.Helper()
	entries, err := os.ReadDir(pluginPath)
	require.NoError(t, err)
	var work []string
	for _, entry := range entries {
		if isInstallWorkDir(entry.Name()) {
			work = append(work, entry.Name())
		}
	}
	return work
}

func TestInstallReleaseNeverExposesPartialVersion(t *testing.T) {
	t.Parallel()

	name := "staged-plugin"
	installer, release, pluginDir := stagingInstaller(t, name, binaryArchive(t, name, "new"))
	installDir := filepath.Join(pluginDir, name, stagingTestVersion)

	var steps int
	progress := func(string) {
		steps++
		requireCompleteOrAbsent(t, installDir, name, "new")
	}

	result, err := installer.installRelease(
		context.Background(), name, release, "owner/"+name,
		stagingOptions(pluginDir, false), newProgressReport(progress, nil), nil,
	)
	require.NoError(t, err)
	require.Positive(t, steps)
	assert.Equal(t, installDir, result.Path)
	requireCompleteOrAbsent(t, installDir, name, "new")
	assert.DirExists(t, installDir)
	assert.Empty(t, installWorkEntries(t, filepath.Join(pluginDir, name)))
}

func TestInstallReleaseCanceledDuringExtractionLeavesNoVersion(t *testing.T) {
	t.Parallel()

	name := "canceled-plugin"
	installer, release, pluginDir := stagingInstaller(t, name, binaryArchive(t, name, "new"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	progress := func(msg string) {
		if msg == "Extracting archive..." {
			cancel()
		}
	}

	_, err := installer.installRelease(
		ctx, name, release, "owner/"+name,
		stagingOptions(pluginDir, false), newProgressReport(progress, nil), nil,
	)
	require.ErrorIs(t, err, context.Canceled)
	assert.NoDirExists(t, filepath.Join(pluginDir, name, stagingTestVersion))
	assert.Empty(t, installWorkEntries(t, filepath.Join(pluginDir, name)))
}

func TestInstallReleaseForceFailureKeepsPreviousVersion(t *testing.T) {
	t.Parallel()

	name := "kept-plugin"
	installer, release, pluginDir := stagingInstaller(t, name, binaryArchive(t, name, "old"))
	_, err := installer.installRelease(
		context.Background(), name, release, "owner/"+name,
		stagingOptions(pluginDir, false), newProgressReport(nil, nil), nil,
	)
	require.NoError(t, err)

	broken, brokenRelease, _ := stagingInstaller(t, name, emptyArchive(t))
	_, err = broken.installRelease(
		context.Background(), name, brokenRelease, "owner/"+name,
		stagingOptions(pluginDir, true), newProgressReport(nil, nil), nil,
	)
	require.Error(t, err)

	installDir := filepath.Join(pluginDir, name, stagingTestVersion)
	assert.DirExists(t, installDir)
	requireCompleteOrAbsent(t, installDir, name, "old")
	assert.Empty(t, installWorkEntries(t, filepath.Join(pluginDir, name)))
}

func TestInstallReleaseForceNeverExposesPartialVersion(t *testing.T) {
	t.Parallel()

	name := "replaced-plugin"
	installer, release, pluginDir := stagingInstaller(t, name, binaryArchive(t, name, "new"))
	installDir := filepath.Join(pluginDir, name, stagingTestVersion)
	require.NoError(t, os.MkdirAll(installDir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(installDir, stagingBinaryName(name)), []byte("old"), 0o750))

	progress := func(string) {
		got, err := os.ReadFile(filepath.Join(installDir, stagingBinaryName(name)))
		require.NoError(t, err, "the version directory must stay complete during a forced reinstall")
		require.Contains(t, []string{"old", "new"}, string(got))
	}

	_, err := installer.installRelease(
		context.Background(), name, release, "owner/"+name,
		stagingOptions(pluginDir, true), newProgressReport(progress, nil), nil,
	)
	require.NoError(t, err)
	requireCompleteOrAbsent(t, installDir, name, "new")
	assert.Empty(t, installWorkEntries(t, filepath.Join(pluginDir, name)))
}

func TestInstallReleaseRemovesInterruptedStaging(t *testing.T) {
	t.Parallel()

	name := "retried-plugin"
	installer, release, pluginDir := stagingInstaller(t, name, binaryArchive(t, name, "new"))
	staging := filepath.Join(pluginDir, name, stagingDirPrefix+stagingTestVersion+"-123")
	require.NoError(t, os.MkdirAll(staging, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(staging, stagingBinaryName(name)), []byte("ne"), 0o750))

	_, err := installer.installRelease(
		context.Background(), name, release, "owner/"+name,
		stagingOptions(pluginDir, false), newProgressReport(nil, nil), nil,
	)
	require.NoError(t, err, "a retry after an interrupted install must not need --force")
	requireCompleteOrAbsent(t, filepath.Join(pluginDir, name, stagingTestVersion), name, "new")
	assert.Empty(t, installWorkEntries(t, filepath.Join(pluginDir, name)))
}

func TestInstallReleaseRestoresVersionMovedAsideByInterruptedReplace(t *testing.T) {
	t.Parallel()

	name := "restored-plugin"
	installer, release, pluginDir := stagingInstaller(t, name, binaryArchive(t, name, "new"))
	pluginPath := filepath.Join(pluginDir, name)
	aside := filepath.Join(pluginPath, replacedDirPrefix+stagingTestVersion)
	require.NoError(t, os.MkdirAll(aside, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(aside, stagingBinaryName(name)), []byte("old"), 0o750))

	_, err := installer.installRelease(
		context.Background(), name, release, "owner/"+name,
		stagingOptions(pluginDir, false), newProgressReport(nil, nil), nil,
	)
	require.ErrorContains(t, err, "already installed")
	requireCompleteOrAbsent(t, filepath.Join(pluginPath, stagingTestVersion), name, "old")
	assert.DirExists(t, filepath.Join(pluginPath, stagingTestVersion))
	assert.Empty(t, installWorkEntries(t, pluginPath))
}

func TestInstallReleaseDropsSupersededReplacedVersion(t *testing.T) {
	t.Parallel()

	name := "superseded-plugin"
	installer, release, pluginDir := stagingInstaller(t, name, binaryArchive(t, name, "new"))
	pluginPath := filepath.Join(pluginDir, name)
	for _, dir := range []string{stagingTestVersion, replacedDirPrefix + stagingTestVersion} {
		require.NoError(t, os.MkdirAll(filepath.Join(pluginPath, dir), 0o750))
		require.NoError(t, os.WriteFile(
			filepath.Join(pluginPath, dir, stagingBinaryName(name)), []byte(dir), 0o750))
	}

	_, err := installer.installRelease(
		context.Background(), name, release, "owner/"+name,
		stagingOptions(pluginDir, false), newProgressReport(nil, nil), nil,
	)
	require.ErrorContains(t, err, "already installed")
	requireCompleteOrAbsent(t, filepath.Join(pluginPath, stagingTestVersion), name, stagingTestVersion)
	assert.Empty(t, installWorkEntries(t, pluginPath))
}

func TestPluginDiscoverySkipsInstallWorkDirs(t *testing.T) {
	t.Parallel()

	name := "work-plugin"
	pluginDir := t.TempDir()
	pluginPath := filepath.Join(pluginDir, name)
	for _, dir := range []string{"v2.0.0", stagingDirPrefix + "v3.0.0-123", replacedDirPrefix + "v2.0.0"} {
		require.NoError(t, os.MkdirAll(filepath.Join(pluginPath, dir), 0o750))
		require.NoError(t, os.WriteFile(
			filepath.Join(pluginPath, dir, stagingBinaryName(name)), []byte("bin"), 0o750))
	}

	plugins, err := New(pluginDir).ListPlugins()
	require.NoError(t, err)
	require.Len(t, plugins, 1, "staging and a superseded replaced copy are not installed versions")
	assert.Equal(t, "v2.0.0", plugins[0].Version)
	assert.Equal(t, filepath.Join(pluginPath, "v2.0.0", stagingBinaryName(name)), plugins[0].Path)

	stagingOnly := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(stagingOnly, name, stagingDirPrefix+"v1.0.0-1"), 0o750))
	_, err = NewInstaller(stagingOnly).discoverPluginFromFilesystem(name, stagingOnly)
	require.Error(t, err)
}

func TestExtractArchiveStopsWhenContextIsCanceled(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	archivePath := filepath.Join(tmpDir, "test.tar.gz")
	destDir := filepath.Join(tmpDir, "extracted")
	createTestTarGz(t, archivePath, map[string]string{"file1.txt": "content1"})
	require.NoError(t, os.MkdirAll(destDir, 0o750))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	require.ErrorIs(t, ExtractArchive(ctx, archivePath, destDir), context.Canceled)
	assert.NoFileExists(t, filepath.Join(destDir, "file1.txt"))
}

// Not parallel: Remove reads the installed-plugin config under HOME.
func TestRemoveDropsWorkDirsOfInterruptedReplace(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("FINFOCUS_HOME", t.TempDir())

	name := "removed-plugin"
	pluginDir := t.TempDir()
	pluginPath := filepath.Join(pluginDir, name)
	for _, dir := range []string{
		stagingTestVersion,
		replacedDirPrefix + stagingTestVersion,
		stagingDirPrefix + stagingTestVersion + "-123",
	} {
		require.NoError(t, os.MkdirAll(filepath.Join(pluginPath, dir), 0o750))
		require.NoError(t, os.WriteFile(
			filepath.Join(pluginPath, dir, stagingBinaryName(name)), []byte(dir), 0o750))
	}

	installer := NewInstaller(pluginDir)
	require.NoError(t, installer.Remove(name, RemoveOptions{Version: stagingTestVersion}, nil))
	assert.NoDirExists(t, pluginPath, "a removed version must not come back on the next install")
}

func TestRemoveOtherVersionsRemovesVersionMovedAside(t *testing.T) {
	t.Parallel()

	name := "pruned-plugin"
	pluginDir := t.TempDir()
	pluginPath := filepath.Join(pluginDir, name)
	for _, dir := range []string{"v2.0.0", replacedDirPrefix + stagingTestVersion} {
		require.NoError(t, os.MkdirAll(filepath.Join(pluginPath, dir), 0o750))
		require.NoError(t, os.WriteFile(
			filepath.Join(pluginPath, dir, stagingBinaryName(name)), []byte(dir), 0o750))
	}

	result, err := NewInstaller(pluginDir).RemoveOtherVersions(name, "v2.0.0", pluginDir, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{stagingTestVersion}, result.RemovedVersions)
	assert.Empty(t, installWorkEntries(t, pluginPath))
	assert.DirExists(t, filepath.Join(pluginPath, "v2.0.0"))
}

// lockedReplacedDir creates a replaced copy of version under pluginPath that
// RemoveAll cannot delete, and restores its permissions at cleanup.
func lockedReplacedDir(t *testing.T, pluginPath, version string) {
	t.Helper()
	if runtime.GOOS == osWindows || os.Geteuid() == 0 {
		t.Skip("needs a directory whose entries the process cannot delete")
	}
	aside := filepath.Join(pluginPath, replacedDirPrefix+version)
	require.NoError(t, os.MkdirAll(aside, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(aside, "old"), []byte("old"), 0o600))
	require.NoError(t, os.Chmod(aside, 0o500))
	t.Cleanup(func() { _ = os.Chmod(aside, 0o750) })
}

func TestInstallReleaseForceReportsUndeletableReplacedDir(t *testing.T) {
	t.Parallel()

	name := "stuck-plugin"
	installer, release, pluginDir := stagingInstaller(t, name, binaryArchive(t, name, "new"))
	_, err := installer.installRelease(
		context.Background(), name, release, "owner/"+name,
		stagingOptions(pluginDir, false), newProgressReport(nil, nil), nil,
	)
	require.NoError(t, err)
	pluginPath := filepath.Join(pluginDir, name)
	lockedReplacedDir(t, pluginPath, stagingTestVersion)

	_, err = installer.installRelease(
		context.Background(), name, release, "owner/"+name,
		stagingOptions(pluginDir, true), newProgressReport(nil, nil), nil,
	)
	require.ErrorContains(t, err, "left by an earlier reinstall")
	requireCompleteOrAbsent(t, filepath.Join(pluginPath, stagingTestVersion), name, "new")
	assert.DirExists(t, filepath.Join(pluginPath, stagingTestVersion))
}

// Not parallel: Remove reads the installed-plugin config under HOME.
func TestRemoveKeepsVersionWhenReplacedCopyCannotBeDeleted(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("FINFOCUS_HOME", t.TempDir())

	name := "undeletable-plugin"
	pluginDir := t.TempDir()
	pluginPath := filepath.Join(pluginDir, name)
	versionDir := filepath.Join(pluginPath, stagingTestVersion)
	require.NoError(t, os.MkdirAll(versionDir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(versionDir, stagingBinaryName(name)), []byte("new"), 0o750))
	lockedReplacedDir(t, pluginPath, stagingTestVersion)

	err := NewInstaller(pluginDir).Remove(name, RemoveOptions{Version: stagingTestVersion}, nil)
	require.ErrorContains(t, err, "left by an earlier reinstall")
	assert.DirExists(t, versionDir,
		"the version stays until its replaced copy is gone, or the next install restores the copy")
}

func TestInstallReleaseForceKeepsInstalledMetadata(t *testing.T) {
	t.Parallel()

	name := "regional-plugin"
	region := "us-west-2"
	generic := checksumTestAssetName(name, stagingTestVersion)
	ext := extTarGz
	if runtime.GOOS == osWindows {
		ext = extZip
	}
	regional := strings.TrimSuffix(generic, ext) + "_" + region + ext
	archives := map[string][]byte{
		generic:  binaryArchive(t, name, "generic"),
		regional: binaryArchive(t, name, "regional"),
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if data, ok := archives[strings.TrimPrefix(r.URL.Path, "/download/")]; ok {
			_, _ = w.Write(data)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(server.Close)

	release := &GitHubRelease{TagName: stagingTestVersion}
	for _, asset := range []string{generic, regional} {
		release.Assets = append(release.Assets, ReleaseAsset{
			Name:               asset,
			Size:               int64(len(archives[asset])),
			BrowserDownloadURL: server.URL + "/download/" + asset,
		})
	}
	client := NewGitHubClient()
	client.HTTPClient = server.Client()
	pluginDir := filepath.Join(t.TempDir(), "plugins")
	installer := NewInstallerWithClient(client, pluginDir)

	first := stagingOptions(pluginDir, false)
	first.Metadata = map[string]string{"region": region}
	_, err := installer.installRelease(context.Background(), name, release, "owner/"+name,
		first, newProgressReport(nil, nil), nil)
	require.NoError(t, err)

	_, err = installer.installRelease(context.Background(), name, release, "owner/"+name,
		stagingOptions(pluginDir, true), newProgressReport(nil, nil), nil)
	require.NoError(t, err)

	installDir := filepath.Join(pluginDir, name, stagingTestVersion)
	requireCompleteOrAbsent(t, installDir, name, "regional")
	meta, err := ReadPluginMetadata(installDir)
	require.NoError(t, err, "a forced reinstall without --metadata keeps the installed metadata")
	assert.Equal(t, region, meta["region"])
}

func TestVersionOnDisk(t *testing.T) {
	t.Parallel()

	pluginDir := t.TempDir()
	pluginPath := filepath.Join(pluginDir, "disk-plugin")
	for _, dir := range []string{"v1.0.0", replacedDirPrefix + "v2.0.0", stagingDirPrefix + "v3.0.0-123"} {
		require.NoError(t, os.MkdirAll(filepath.Join(pluginPath, dir), 0o750))
	}

	assert.True(t, VersionOnDisk(pluginDir, "disk-plugin", "v1.0.0"))
	assert.True(t, VersionOnDisk(pluginDir, "disk-plugin", "v2.0.0"), "the next install restores a moved-aside copy")
	assert.False(t, VersionOnDisk(pluginDir, "disk-plugin", "v3.0.0"), "staging never becomes a version on its own")
	assert.False(t, VersionOnDisk(pluginDir, "disk-plugin", "v4.0.0"))
}

func TestInstallReleaseRetrySucceedsAfterProcessEndsDuringExtraction(t *testing.T) {
	t.Parallel()

	name := "ended-plugin"
	installer, release, pluginDir := stagingInstaller(t, name, binaryArchive(t, name, "new"))

	// Goexit ends the install where a killed process would: no error-path
	// cleanup runs, only deferred calls.
	done := make(chan struct{})
	go func() {
		defer close(done)
		progress := func(msg string) {
			if msg == "Extracting archive..." {
				runtime.Goexit()
			}
		}
		_, _ = installer.installRelease(context.Background(), name, release, "owner/"+name,
			stagingOptions(pluginDir, false), newProgressReport(progress, nil), nil)
	}()
	<-done
	assert.NoDirExists(t, filepath.Join(pluginDir, name, stagingTestVersion))

	_, err := installer.installRelease(context.Background(), name, release, "owner/"+name,
		stagingOptions(pluginDir, false), newProgressReport(nil, nil), nil)
	require.NoError(t, err, "a retry after an interrupted install must not need --force")
	requireCompleteOrAbsent(t, filepath.Join(pluginDir, name, stagingTestVersion), name, "new")
	assert.Empty(t, installWorkEntries(t, filepath.Join(pluginDir, name)))
}

func TestInstallReleaseForceWithCorruptArchiveKeepsPreviousVersion(t *testing.T) {
	t.Parallel()

	name := "corrupt-plugin"
	installer, release, pluginDir := stagingInstaller(t, name, binaryArchive(t, name, "old"))
	_, err := installer.installRelease(context.Background(), name, release, "owner/"+name,
		stagingOptions(pluginDir, false), newProgressReport(nil, nil), nil)
	require.NoError(t, err)

	broken, brokenRelease, _ := stagingInstaller(t, name, []byte("not an archive"))
	_, err = broken.installRelease(context.Background(), name, brokenRelease, "owner/"+name,
		stagingOptions(pluginDir, true), newProgressReport(nil, nil), nil)
	require.ErrorContains(t, err, "failed to extract")

	installDir := filepath.Join(pluginDir, name, stagingTestVersion)
	assert.DirExists(t, installDir)
	requireCompleteOrAbsent(t, installDir, name, "old")
	assert.Empty(t, installWorkEntries(t, filepath.Join(pluginDir, name)))
}

func TestInstallReleaseForceKeepsVersionWhenItsFilesCannotBeKept(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == osWindows || os.Geteuid() == 0 {
		t.Skip("needs a directory the process cannot read")
	}

	name := "unreadable-plugin"
	installer, release, pluginDir := stagingInstaller(t, name, binaryArchive(t, name, "new"))
	installDir := filepath.Join(pluginDir, name, stagingTestVersion)
	locked := filepath.Join(installDir, "regions")
	require.NoError(t, os.MkdirAll(locked, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(installDir, stagingBinaryName(name)), []byte("old"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(locked, "east"), []byte("east"), 0o750))
	require.NoError(t, os.Chmod(locked, 0o000))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o750) })

	_, err := installer.installRelease(context.Background(), name, release, "owner/"+name,
		stagingOptions(pluginDir, true), newProgressReport(nil, nil), nil)
	require.ErrorContains(t, err, "failed to keep files of the installed version")
	requireCompleteOrAbsent(t, installDir, name, "old")
	assert.Empty(t, installWorkEntries(t, filepath.Join(pluginDir, name)))
}

func TestPluginDiscoveryListsVersionMovedAsideByTornReinstall(t *testing.T) {
	t.Parallel()

	name := "torn-plugin"
	pluginDir := t.TempDir()
	pluginPath := filepath.Join(pluginDir, name)
	for _, dir := range []string{"v0.9.0", replacedDirPrefix + stagingTestVersion} {
		require.NoError(t, os.MkdirAll(filepath.Join(pluginPath, dir), 0o750))
		require.NoError(t, os.WriteFile(
			filepath.Join(pluginPath, dir, stagingBinaryName(name)), []byte(dir), 0o750))
	}

	latest, _, err := New(pluginDir).ListLatestPlugins()
	require.NoError(t, err)
	require.Len(t, latest, 1)
	assert.Equal(t, stagingTestVersion, latest[0].Version,
		"a reinstall stopped between its renames must not hide the version it was replacing")
	assert.Equal(t, filepath.Join(pluginPath, replacedDirPrefix+stagingTestVersion, stagingBinaryName(name)),
		latest[0].Path)
}

// archiveOf builds a platform archive holding files; executables lists the
// entries that get the executable bit.
func archiveOf(t *testing.T, files map[string]string, executables ...string) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "archive")
	if runtime.GOOS == osWindows {
		path += extZip
		createTestZip(t, path, files)
	} else {
		path += extTarGz
		f, err := os.Create(path)
		require.NoError(t, err)
		gw := gzip.NewWriter(f)
		tw := tar.NewWriter(gw)
		for entry, body := range files {
			mode := int64(0o644)
			for _, exe := range executables {
				if exe == entry {
					mode = 0o755
				}
			}
			require.NoError(t, tw.WriteHeader(&tar.Header{Name: entry, Mode: mode, Size: int64(len(body))}))
			_, err = tw.Write([]byte(body))
			require.NoError(t, err)
		}
		require.NoError(t, tw.Close())
		require.NoError(t, gw.Close())
		require.NoError(t, f.Close())
	}
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return data
}

// A plugin can add files to its own version directory at run time (the
// aws-public router downloads regional binaries beside itself). A forced
// reinstall replaces what the archive ships and keeps everything else.
func TestInstallReleaseForceKeepsFilesTheArchiveLacks(t *testing.T) {
	t.Parallel()

	name := "router-plugin"
	binary := stagingBinaryName(name)
	installer, release, pluginDir := stagingInstaller(t, name,
		archiveOf(t, map[string]string{binary: "new", "README.md": "new readme"}, binary))
	installDir := filepath.Join(pluginDir, name, stagingTestVersion)
	extras := map[string]string{
		stagingBinaryName("finfocus-plugin-" + name + "-us-east-1"): "east",
		stagingBinaryName("finfocus-plugin-" + name + "-us-west-2"): "west",
		filepath.Join("cache", "state.json"):                        "{}",
	}
	require.NoError(t, os.MkdirAll(filepath.Join(installDir, "cache"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(installDir, binary), []byte("old"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(installDir, "README.md"), []byte("old readme"), 0o600))
	for file, body := range extras {
		require.NoError(t, os.WriteFile(filepath.Join(installDir, file), []byte(body), 0o750))
	}

	_, err := installer.installRelease(context.Background(), name, release, "owner/"+name,
		stagingOptions(pluginDir, true), newProgressReport(nil, nil), nil)
	require.NoError(t, err)

	requireCompleteOrAbsent(t, installDir, name, "new")
	readme, err := os.ReadFile(filepath.Join(installDir, "README.md"))
	require.NoError(t, err)
	assert.Equal(t, "new readme", string(readme), "a file the archive ships is replaced")
	for file, body := range extras {
		got, readErr := os.ReadFile(filepath.Join(installDir, file))
		require.NoError(t, readErr, "%s must survive a forced reinstall", file)
		assert.Equal(t, body, string(got))
		if runtime.GOOS != osWindows {
			info, statErr := os.Stat(filepath.Join(installDir, file))
			require.NoError(t, statErr)
			assert.NotZero(t, info.Mode()&0o111, "%s keeps its executable bit", file)
		}
	}
	assert.Empty(t, installWorkEntries(t, filepath.Join(pluginDir, name)))
}

func TestKeepInstalledFilesLinksBesideAndLeavesInstallUnchanged(t *testing.T) {
	t.Parallel()

	pluginPath := t.TempDir()
	installDir := filepath.Join(pluginPath, stagingTestVersion)
	staged := filepath.Join(pluginPath, stagingDirPrefix+stagingTestVersion+"-1")
	require.NoError(t, os.MkdirAll(filepath.Join(installDir, "sub"), 0o750))
	require.NoError(t, os.MkdirAll(staged, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(installDir, "region-bin"), []byte("east"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(installDir, "sub", "data"), []byte("d"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(installDir, "shipped"), []byte("old"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(staged, "shipped"), []byte("new"), 0o600))

	require.NoError(t, keepInstalledFiles(installDir, staged))

	shipped, err := os.ReadFile(filepath.Join(staged, "shipped"))
	require.NoError(t, err)
	assert.Equal(t, "new", string(shipped), "what the archive ships wins")
	for _, file := range []string{"region-bin", filepath.Join("sub", "data")} {
		oldInfo, oldErr := os.Stat(filepath.Join(installDir, file))
		require.NoError(t, oldErr, "the installed version keeps %s", file)
		newInfo, newErr := os.Stat(filepath.Join(staged, file))
		require.NoError(t, newErr)
		assert.True(t, os.SameFile(oldInfo, newInfo), "%s is hard-linked, not copied", file)
	}
	old, err := os.ReadFile(filepath.Join(installDir, "shipped"))
	require.NoError(t, err)
	assert.Equal(t, "old", string(old))
}
