package registry

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// An install builds its version directory under a staging name beside the
// other versions of the plugin, on the same filesystem, and renames it into
// place only when it is complete. A forced reinstall first moves the old
// version aside under the replaced name. Discovery skips both names. The next
// install or removal of the plugin settles them (recoverInterruptedInstalls).
const (
	stagingDirPrefix  = ".finfocus-staging-"
	replacedDirPrefix = ".finfocus-replaced-"
)

// isInstallWorkDir reports whether a directory name under a plugin's
// directory belongs to an install in progress rather than an installed version.
func isInstallWorkDir(name string) bool {
	return strings.HasPrefix(name, stagingDirPrefix) || strings.HasPrefix(name, replacedDirPrefix)
}

// VersionOnDisk reports whether name@version is installed under pluginDir,
// counting a copy that an interrupted reinstall moved aside: the next
// install restores that copy before it checks for an existing version.
func VersionOnDisk(pluginDir, name, version string) bool {
	versionDir := filepath.Join(pluginDir, name, version)
	return pathExists(versionDir) || pathExists(replacedPath(versionDir))
}

// discoveredVersion maps a directory under a plugin's directory to the
// version discovery reports for it. Staging never counts. A moved-aside copy
// stands in for its version while the version directory is missing, so a
// reinstall stopped between its renames does not hide that version.
func discoveredVersion(pluginPath, entry string) (string, bool) {
	switch {
	case strings.HasPrefix(entry, stagingDirPrefix):
		return "", false
	case strings.HasPrefix(entry, replacedDirPrefix):
		version := strings.TrimPrefix(entry, replacedDirPrefix)
		if version == "" || pathExists(filepath.Join(pluginPath, version)) {
			return "", false
		}
		return version, true
	default:
		return entry, true
	}
}

func replacedPath(installDir string) string {
	return filepath.Join(filepath.Dir(installDir), replacedDirPrefix+filepath.Base(installDir))
}

func pathExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// recoverInterruptedInstalls cleans up after an install of the plugin at
// pluginPath that stopped part way. A staging directory never became an
// install and is removed. A version moved aside by an interrupted replace is
// the last complete install when its version directory is missing, so it is
// put back; otherwise it was superseded and is removed. The caller holds the
// plugin lock. Failures are warnings, so they never block the install.
func recoverInterruptedInstalls(pluginPath string, report progressReport) {
	entries, err := os.ReadDir(pluginPath)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		path := filepath.Join(pluginPath, name)
		switch {
		case strings.HasPrefix(name, stagingDirPrefix):
			removeInstallWorkDir(path, report)
		case strings.HasPrefix(name, replacedDirPrefix):
			version := strings.TrimPrefix(name, replacedDirPrefix)
			target := filepath.Join(pluginPath, version)
			if version == "" || pathExists(target) {
				removeInstallWorkDir(path, report)
				continue
			}
			if renameErr := os.Rename(path, target); renameErr != nil {
				report.msg(fmt.Sprintf("Warning: failed to restore %s from an interrupted reinstall: %v",
					version, renameErr))
			}
		}
	}
}

// removeVersionDir deletes a version directory together with any copy of it
// that an interrupted reinstall moved aside. The copy goes first: left
// behind, the next install would restore it as the installed version.
func removeVersionDir(versionPath string) error {
	if err := removeReplacedCopy(replacedPath(versionPath)); err != nil {
		return err
	}
	return os.RemoveAll(versionPath)
}

func removeReplacedCopy(aside string) error {
	if err := os.RemoveAll(aside); err != nil {
		return fmt.Errorf("failed to remove %s left by an earlier reinstall: %w", aside, err)
	}
	return nil
}

func removeInstallWorkDir(path string, report progressReport) {
	if err := os.RemoveAll(path); err != nil {
		report.msg(fmt.Sprintf("Warning: failed to remove interrupted install %s: %v", path, err))
	}
}

// stagedMetadata is what an install writes to plugin.metadata.json. kept
// marks values read from the version being replaced: the staged directory
// replaces that version whole, so losing them would drop a pin, such as a
// region, that the user set on an earlier install.
type stagedMetadata struct {
	values map[string]string
	kept   bool
}

// installMetadata is the metadata this install writes. A forced reinstall
// without --metadata keeps the installed version's metadata.
func installMetadata(opts InstallOptions, installDir string, report progressReport) stagedMetadata {
	if len(opts.Metadata) > 0 || !opts.Force {
		return stagedMetadata{values: opts.Metadata}
	}
	existing, err := ReadPluginMetadata(installDir)
	if err != nil {
		if !errors.Is(err, ErrMetadataNotFound) {
			report.msg(fmt.Sprintf("Warning: not keeping the installed plugin metadata: %v", err))
		}
		return stagedMetadata{}
	}
	return stagedMetadata{values: existing, kept: true}
}

// stageRelease extracts archivePath into a new staging directory beside
// installDir, checks that it holds the plugin's binary, and writes metadata
// there. The caller moves the result into place with commitStaged, or
// removes it.
func stageRelease(
	ctx context.Context,
	archivePath, installDir, name string,
	metadata stagedMetadata,
	report progressReport,
) (string, error) {
	pluginPath := filepath.Dir(installDir)
	if err := os.MkdirAll(pluginPath, dirPerm); err != nil {
		return "", fmt.Errorf("failed to create directory: %w", err)
	}
	staged, err := os.MkdirTemp(pluginPath, stagingDirPrefix+filepath.Base(installDir)+"-")
	if err != nil {
		return "", fmt.Errorf("failed to create staging directory: %w", err)
	}
	if fillErr := fillStaged(ctx, archivePath, staged, name, metadata, report); fillErr != nil {
		_ = os.RemoveAll(staged)
		return "", fillErr
	}
	return staged, nil
}

func fillStaged(
	ctx context.Context,
	archivePath, staged, name string,
	metadata stagedMetadata,
	report progressReport,
) error {
	if err := os.Chmod(staged, dirPerm); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	report.msg("Extracting archive...")
	if err := ExtractArchive(ctx, archivePath, staged); err != nil {
		return fmt.Errorf("failed to extract: %w", err)
	}

	binaryPath := findPluginBinary(staged, name)
	if binaryPath == "" {
		return errors.New("no executable found in archive")
	}
	if err := ValidateBinary(binaryPath); err != nil {
		return err
	}

	if len(metadata.values) > 0 {
		if err := WritePluginMetadata(staged, metadata.values); err != nil {
			if metadata.kept {
				return fmt.Errorf("failed to keep the installed plugin metadata: %w", err)
			}
			report.msg(fmt.Sprintf("Warning: failed to write plugin metadata: %v", err))
		}
	}
	return nil
}

// commitStaged renames the complete staged directory to installDir. An
// existing installDir is moved aside first and put back when the second
// rename fails, so a failed replace keeps the previous install. On Windows a
// running plugin binary makes the first rename fail, which leaves the
// previous install as it was. The old directory is removed only after the
// new one is in place.
func commitStaged(staged, installDir string, report progressReport) error {
	aside := replacedPath(installDir)
	replacing := pathExists(installDir)
	if replacing {
		if err := removeReplacedCopy(aside); err != nil {
			return err
		}
		if err := os.Rename(installDir, aside); err != nil {
			return fmt.Errorf("failed to replace the installed version (is the plugin running?): %w", err)
		}
	}

	if err := os.Rename(staged, installDir); err != nil {
		if replacing {
			if restoreErr := os.Rename(aside, installDir); restoreErr != nil {
				return fmt.Errorf("failed to install: %w; the previous version is at %s and could not be restored: %w",
					err, aside, restoreErr)
			}
		}
		return fmt.Errorf("failed to install: %w", err)
	}

	if replacing {
		// A copy left here is removed by the next install or removal.
		if err := os.RemoveAll(aside); err != nil {
			report.msg(fmt.Sprintf("Warning: failed to remove the replaced version at %s: %v", aside, err))
		}
	}
	return nil
}
