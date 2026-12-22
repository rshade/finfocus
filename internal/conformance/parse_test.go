package conformance

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	spectest "github.com/rshade/finfocus-spec/sdk/go/testing"
	"github.com/rshade/finfocus/internal/ingest"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

func TestParserPluginConformance(t *testing.T) {
	t.Parallel()
	parser := spectest.NewMockCostParser()
	info, err := parser.GetPluginInfo(t.Context(), nil)
	require.NoError(t, err)
	client := &pluginhost.Client{Metadata: &proto.PluginMetadata{
		Capabilities: pluginhost.ConvertCapabilities(info.GetCapabilities()), Metadata: info.GetMetadata(),
	}}
	limits := client.ParseLimits()
	clients := []*pluginhost.Client{client}
	require.Same(t, client, pluginhost.SelectParserPlugin(clients, "fixture", "content"))
	require.Same(t, client, pluginhost.SelectParserPlugin(clients, "fixture", "path"))
	client.Metadata.Capabilities = nil
	require.Nil(t, pluginhost.SelectParserPlugin(clients, "fixture", "content"))

	dir := t.TempDir()
	path := filepath.Join(dir, "input.fixture")
	require.NoError(t, os.WriteFile(path, []byte("resource server\n"), 0o600))
	content, err := ingest.BuildParseFileRequest("fixture", path, limits.MaxInputBytes, nil)
	require.NoError(t, err)
	root, err := ingest.BuildParseRootPathRequest("fixture", dir, nil)
	require.NoError(t, err)
	spectest.RunCostParseConformance(t, parser, spectest.CostParseConformanceConfig{
		Limits: spectest.ParseLimits(limits), ValidRequest: content, ContentRequest: content, PathRequest: root,
	})
}
