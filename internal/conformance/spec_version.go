package conformance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/registry"
)

// ManifestSpecVersion holds the spec_version read from a plugin manifest next
// to the binary under test.
type ManifestSpecVersion struct {
	// Version is the spec_version declared by the manifest; empty when no
	// manifest was found or it declares no spec_version.
	Version string
	// Path is the manifest file that supplied Version or failed to load.
	Path string
	// Err is set when a manifest file exists next to the binary but could not
	// be parsed.
	Err error
}

// manifestFileNames are checked in order in the binary's directory.
func manifestFileNames() []string {
	return []string{"plugin.manifest.json", "plugin.json"}
}

// ResolveManifestSpecVersion looks for a plugin manifest beside binPath (the
// install directory for installed plugins) and returns its declared
// spec_version. Both the finfocus-spec schema (specification.spec_version) and
// a top-level spec_version field in plugin.manifest.json are accepted. When no
// manifest is present, a zero ManifestSpecVersion is returned.
func ResolveManifestSpecVersion(binPath string) ManifestSpecVersion {
	dir := filepath.Dir(binPath)
	for _, name := range manifestFileNames() {
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return ManifestSpecVersion{Path: path, Err: fmt.Errorf("stat manifest %s: %w", name, err)}
		}
		if info.IsDir() {
			continue
		}
		version, loadErr := readManifestSpecVersion(path)
		if loadErr != nil {
			return ManifestSpecVersion{Path: path, Err: loadErr}
		}
		return ManifestSpecVersion{Version: version, Path: path}
	}
	return ManifestSpecVersion{}
}

// readManifestSpecVersion prefers the finfocus-spec schema and falls back to the
// flat registry manifest. A document only the registry parser accepts still
// fails when it names no flat spec_version, so a malformed specification is
// reported instead of read as undeclared. A finfocus-spec document that names no
// version need not fit the registry shape.
func readManifestSpecVersion(path string) (string, error) {
	specManifest, specErr := pluginsdk.LoadManifest(path)
	if specErr == nil {
		if v := specManifest.GetSpecification().GetSpecVersion(); v != "" {
			return v, nil
		}
	}
	flat, flatErr := registry.LoadManifest(path)
	if flatErr != nil {
		if specErr == nil {
			return "", nil
		}
		return "", fmt.Errorf("loading manifest %s: %w", filepath.Base(path), flatErr)
	}
	if flat.SpecVersion != "" {
		return flat.SpecVersion, nil
	}
	if specErr != nil && declaresSpecification(path) {
		return "", fmt.Errorf("loading manifest %s: %w", filepath.Base(path), specErr)
	}
	return "", nil
}

// declaresSpecification reports whether the manifest has a specification
// object, which only the finfocus-spec schema defines.
func declaresSpecification(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var doc struct {
		Specification json.RawMessage `json:"specification"`
	}
	return json.Unmarshal(data, &doc) == nil && len(doc.Specification) > 0
}

// CompareSpecVersions reports whether manifestVersion and reportedVersion name
// the same spec version. One leading "v" is ignored on each side, matching
// pluginsdk.CheckManifestSpecVersion.
func CompareSpecVersions(manifestVersion, reportedVersion string) error {
	if strings.TrimPrefix(manifestVersion, "v") == strings.TrimPrefix(reportedVersion, "v") {
		return nil
	}
	return fmt.Errorf(
		"%w: manifest %q, GetPluginInfo %q",
		pluginsdk.ErrSpecVersionMismatch, manifestVersion, reportedVersion,
	)
}

// specVersionTestCases returns the manifest spec_version consistency check.
func specVersionTestCases() []TestCase {
	return []TestCase{
		{
			Name:            "RPCCorrectness_SpecVersionMatchesManifest",
			Category:        CategoryProtocol,
			Description:     "Verifies GetPluginInfo spec_version matches the plugin manifest's spec_version",
			Timeout:         DefaultTimeout,
			RequiredMethods: []string{methodGetPluginInfo},
			TestFunc:        testSpecVersionMatchesManifest,
		},
	}
}

// testSpecVersionMatchesManifest compares the manifest spec_version with the
// spec_version reported by GetPluginInfo. One leading "v" is ignored on each
// side. When there is nothing to compare, the check warns with what is missing:
// a skipped test would block certification of every plugin without a manifest.
func testSpecVersionMatchesManifest(ctx *TestContext) *TestResult {
	spec := ctx.ManifestSpec
	if spec.Err != nil {
		return &TestResult{Status: StatusFail, Error: spec.Err.Error()}
	}
	if spec.Version == "" {
		reason := "no plugin manifest found"
		if spec.Path != "" {
			reason = fmt.Sprintf("manifest %s declares no spec_version", filepath.Base(spec.Path))
		}
		return &TestResult{Status: StatusWarn, Error: reason + ", so spec_version is not checked"}
	}

	client, ok := ctx.PluginClient.(pbc.CostSourceServiceClient)
	if !ok {
		return &TestResult{Status: StatusError, Error: errInvalidPluginClientType}
	}

	rpcCtx, cancel := context.WithTimeout(context.Background(), ctx.Timeout)
	defer cancel()

	info, err := client.GetPluginInfo(rpcCtx, &pbc.GetPluginInfoRequest{})
	switch {
	case status.Code(err) == codes.Unimplemented:
		return &TestResult{
			Status: StatusWarn,
			Error:  "GetPluginInfo is not implemented, so spec_version is not checked",
		}
	case err != nil:
		return &TestResult{
			Status: StatusFail,
			Error:  fmt.Sprintf("GetPluginInfo() RPC failed: %v", err),
		}
	}

	reported := info.GetSpecVersion()
	if cmpErr := CompareSpecVersions(spec.Version, reported); cmpErr != nil {
		return &TestResult{Status: StatusFail, Error: cmpErr.Error()}
	}
	return &TestResult{
		Status:  StatusPass,
		Details: fmt.Sprintf("GetPluginInfo spec_version %q matches manifest %q", reported, spec.Version),
	}
}
