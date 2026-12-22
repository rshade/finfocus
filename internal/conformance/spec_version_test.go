package conformance

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

type specVersionClient struct {
	pbc.CostSourceServiceClient

	specVersion string
	infoErr     error
}

func (c specVersionClient) GetPluginInfo(
	context.Context, *pbc.GetPluginInfoRequest, ...grpc.CallOption,
) (*pbc.GetPluginInfoResponse, error) {
	if c.infoErr != nil {
		return nil, c.infoErr
	}
	return &pbc.GetPluginInfoResponse{Name: "demo", SpecVersion: c.specVersion}, nil
}

func TestResolveManifestSpecVersion(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		fileName    string
		content     string
		wantVersion string
		wantErr     bool
	}{
		{
			name:        "no manifest",
			wantVersion: "",
		},
		{
			name:        "plugin.manifest.json with specification.spec_version",
			fileName:    "plugin.manifest.json",
			content:     `{"specification":{"spec_version":"0.8.2"}}`,
			wantVersion: "0.8.2",
		},
		{
			name:        "plugin.manifest.json with flat spec_version",
			fileName:    "plugin.manifest.json",
			content:     `{"name":"demo","version":"0.1.0","spec_version":"0.8.1"}`,
			wantVersion: "0.8.1",
		},
		{
			name:        "plugin.json with specification.spec_version",
			fileName:    "plugin.json",
			content:     `{"specification":{"spec_version":"0.8.2"}}`,
			wantVersion: "0.8.2",
		},
		{
			name:        "plugin.manifest.json without spec_version",
			fileName:    "plugin.manifest.json",
			content:     `{"name":"demo","version":"0.1.0"}`,
			wantVersion: "",
		},
		{
			name:     "invalid json manifest",
			fileName: "plugin.manifest.json",
			content:  `{not json`,
			wantErr:  true,
		},
		{
			name:     "malformed specification is reported beside a flat spec_version",
			fileName: "plugin.manifest.json",
			content:  `{"spec_version":"0.8.2","specification":{"spec_version":123}}`,
			wantErr:  true,
		},
		{
			name:     "malformed specification is not read as undeclared",
			fileName: "plugin.manifest.json",
			content:  `{"name":"demo","version":"0.1.0","specification":{"spec_version":123}}`,
			wantErr:  true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			bin := writeBinary(t, filepath.Join(dir, "finfocus-plugin-demo"))
			if tc.fileName != "" {
				require.NoError(t, os.WriteFile(filepath.Join(dir, tc.fileName), []byte(tc.content), 0o600))
			}

			got := ResolveManifestSpecVersion(bin)
			if tc.wantErr {
				require.Error(t, got.Err)
				assert.Empty(t, got.Version)
				return
			}
			require.NoError(t, got.Err)
			assert.Equal(t, tc.wantVersion, got.Version)
			if tc.fileName != "" {
				assert.Equal(t, filepath.Join(dir, tc.fileName), got.Path)
			}
		})
	}
}

func TestCompareSpecVersions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		manifest string
		reported string
		wantErr  bool
	}{
		{name: "bare vs v-prefixed match", manifest: "0.8.2", reported: "v0.8.2"},
		{name: "v-prefixed vs bare match", manifest: "v0.8.2", reported: "0.8.2"},
		{name: "both v-prefixed match", manifest: "v0.8.2", reported: "v0.8.2"},
		{name: "both bare match", manifest: "0.8.2", reported: "0.8.2"},
		{name: "mismatch names both", manifest: "0.8.1", reported: "v0.8.2", wantErr: true},
		{name: "only one leading v ignored", manifest: "vv0.8.2", reported: "0.8.2", wantErr: true},
		{name: "empty reported version fails", manifest: "0.8.2", reported: "", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := CompareSpecVersions(tc.manifest, tc.reported)
			if !tc.wantErr {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, pluginsdk.ErrSpecVersionMismatch)
			assert.Contains(t, err.Error(), tc.manifest)
			assert.Contains(t, err.Error(), tc.reported)
		})
	}
}

func TestSpecVersionMatchesManifest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		manifest    ManifestSpecVersion
		client      specVersionClient
		wantStatus  Status
		wantContain []string
	}{
		{
			name:        "matches ignoring single leading v",
			manifest:    ManifestSpecVersion{Version: "0.8.2", Path: "/tmp/plugin.manifest.json"},
			client:      specVersionClient{specVersion: "v0.8.2"},
			wantStatus:  StatusPass,
			wantContain: []string{"0.8.2", "v0.8.2"},
		},
		{
			name:        "mismatch fails and names both versions",
			manifest:    ManifestSpecVersion{Version: "0.8.1", Path: "/tmp/plugin.manifest.json"},
			client:      specVersionClient{specVersion: "v0.8.2"},
			wantStatus:  StatusFail,
			wantContain: []string{"0.8.1", "v0.8.2"},
		},
		{
			name:       "no manifest warns",
			manifest:   ManifestSpecVersion{},
			client:     specVersionClient{specVersion: "v0.8.2"},
			wantStatus: StatusWarn,
		},
		{
			name:        "manifest without spec_version warns",
			manifest:    ManifestSpecVersion{Path: "/tmp/plugin.manifest.json"},
			client:      specVersionClient{specVersion: "v0.8.2"},
			wantStatus:  StatusWarn,
			wantContain: []string{"no spec_version"},
		},
		{
			name:        "unimplemented GetPluginInfo warns",
			manifest:    ManifestSpecVersion{Version: "0.8.2", Path: "/tmp/plugin.manifest.json"},
			client:      specVersionClient{infoErr: status.Error(codes.Unimplemented, "no")},
			wantStatus:  StatusWarn,
			wantContain: []string{"not implemented"},
		},
		{
			name:        "GetPluginInfo RPC error fails",
			manifest:    ManifestSpecVersion{Version: "0.8.2", Path: "/tmp/plugin.manifest.json"},
			client:      specVersionClient{infoErr: status.Error(codes.Internal, "boom")},
			wantStatus:  StatusFail,
			wantContain: []string{"boom"},
		},
		{
			name:        "manifest parse error fails",
			manifest:    ManifestSpecVersion{Path: "/tmp/plugin.manifest.json", Err: assert.AnError},
			client:      specVersionClient{specVersion: "v0.8.2"},
			wantStatus:  StatusFail,
			wantContain: []string{assert.AnError.Error()},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			result := testSpecVersionMatchesManifest(&TestContext{
				PluginClient: tc.client,
				Timeout:      5 * time.Second,
				ManifestSpec: tc.manifest,
			})
			assert.Equal(t, tc.wantStatus, result.Status)
			text := result.Error + " " + result.Details
			for _, sub := range tc.wantContain {
				assert.Contains(t, text, sub)
			}
		})
	}
}

func TestSuiteRegistersSpecVersionCheck(t *testing.T) {
	t.Parallel()

	suite, err := NewSuite(SuiteConfig{PluginPath: "/plugins/demo/v0.1.0/finfocus-plugin-demo"})
	require.NoError(t, err)

	var found bool
	for _, tc := range suite.GetTestCases() {
		if tc.Name == "RPCCorrectness_SpecVersionMatchesManifest" {
			found = true
			assert.Equal(t, CategoryProtocol, tc.Category)
			break
		}
	}
	assert.True(t, found, "expected RPCCorrectness_SpecVersionMatchesManifest to be registered")
}

func TestSpecVersionCheckReachesTheRunnerAndCertification(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		manifest      ManifestSpecVersion
		wantStatus    Status
		wantCertified bool
	}{
		{
			name:       "mismatch blocks certification",
			manifest:   ManifestSpecVersion{Version: "0.8.1"},
			wantStatus: StatusFail,
		},
		{name: "no manifest still certifies", wantStatus: StatusWarn, wantCertified: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			runner := NewRunner(zerolog.Nop(), VerbosityNormal)
			runner.manifestSpec = tc.manifest
			result := runner.RunTest(
				context.Background(),
				specVersionTestCases()[0],
				specVersionClient{specVersion: "v0.8.2"},
			)

			assert.Equal(t, tc.wantStatus, result.Status, result.Error)
			assert.Equal(t, tc.wantCertified, Certify(reportWith(*result), "demo", "v0.1.0").Certified)
		})
	}
}

func TestReadManifestSpecVersion_SchemaManifestWithoutSpecVersion(t *testing.T) {
	t.Parallel()

	for name, doc := range map[string]string{
		"valid otherwise": `{"metadata":{"name":"demo","version":"1.0.0","description":"A demo plugin for tests","author":"Demo","keywords":["a","b"]},
			"specification":{"supported_providers":["aws"]},"installation":{"installation_method":"INSTALLATION_METHOD_BINARY"}}`,
		"keywords only": `{"metadata":{"name":"demo","keywords":["a"]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "plugin.manifest.json")
			require.NoError(t, os.WriteFile(path, []byte(doc), 0o600))
			got, err := readManifestSpecVersion(path)
			require.NoError(t, err)
			assert.Empty(t, got)
		})
	}
}
