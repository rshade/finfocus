package pluginhost_test

import (
	"context"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

type fakeParseServer struct {
	pbc.UnimplementedCostParseServiceServer

	resp *pbc.ParseResponse
	err  error
	got  *pbc.ParseRequest
}

func (f *fakeParseServer) Parse(_ context.Context, req *pbc.ParseRequest) (*pbc.ParseResponse, error) {
	f.got = req
	if f.err != nil {
		return nil, f.err
	}
	return f.resp, nil
}

func TestClient_ParseLimits(t *testing.T) {
	t.Parallel()

	c := &pluginhost.Client{
		Metadata: &proto.PluginMetadata{
			Capabilities: []string{pluginhost.CapabilityCostParse},
			Metadata: map[string]string{
				pluginhost.MetadataParseFormats:       "cfn, bicep, helm",
				pluginhost.MetadataParseInputModes:    "content, path",
				pluginhost.MetadataParseMaxInputBytes: "1048576",
			},
		},
	}

	limits := c.ParseLimits()
	assert.Equal(t, []string{"cfn", "bicep", "helm"}, limits.Formats)
	assert.Equal(t, []string{"content", "path"}, limits.InputModes)
	assert.Equal(t, int64(1048576), limits.MaxInputBytes)

	assert.True(t, c.SupportsParseFormat("cfn"))
	assert.True(t, c.SupportsParseFormat("bicep"))
	assert.False(t, c.SupportsParseFormat("kustomize"))
	assert.True(t, c.SupportsParseInputMode("content"))
	assert.True(t, c.SupportsParseInputMode("path"))
	assert.False(t, c.SupportsParseInputMode("stream"))
}

func TestSelectParserPlugin(t *testing.T) {
	t.Parallel()

	noCap := &pluginhost.Client{
		Name: "no-cap",
		Metadata: &proto.PluginMetadata{
			Capabilities: []string{"projected_costs"},
			Metadata: map[string]string{
				pluginhost.MetadataParseFormats:    "cfn",
				pluginhost.MetadataParseInputModes: "content",
			},
		},
	}
	contentOnly := &pluginhost.Client{
		Name: "content-only",
		Metadata: &proto.PluginMetadata{
			Capabilities: []string{pluginhost.CapabilityCostParse},
			Metadata: map[string]string{
				pluginhost.MetadataParseFormats:    "helm",
				pluginhost.MetadataParseInputModes: "content",
			},
		},
	}
	both := &pluginhost.Client{
		Name: "aws-public",
		Metadata: &proto.PluginMetadata{
			Capabilities: []string{pluginhost.CapabilityCostParse},
			Metadata: map[string]string{
				pluginhost.MetadataParseFormats:    "cfn",
				pluginhost.MetadataParseInputModes: "content,path",
			},
		},
	}

	clients := []*pluginhost.Client{nil, noCap, contentOnly, both}

	assert.Same(t, both, pluginhost.SelectParserPlugin(clients, "cfn", "path"))
	assert.Same(t, contentOnly, pluginhost.SelectParserPlugin(clients, "helm", "content"))
	assert.Nil(t, pluginhost.SelectParserPlugin(clients, "helm", "path"))
	assert.Nil(t, pluginhost.SelectParserPlugin(clients, "bicep", "content"))
}

func TestClient_Parse_Errors(t *testing.T) {
	t.Parallel()

	t.Run("missing capability", func(t *testing.T) {
		t.Parallel()
		c := &pluginhost.Client{Metadata: &proto.PluginMetadata{Capabilities: []string{"projected_costs"}}}
		_, err := c.Parse(t.Context(), &pbc.ParseRequest{Format: "cfn"})
		require.Error(t, err)
		assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	})

	t.Run("nil connection", func(t *testing.T) {
		t.Parallel()
		c := &pluginhost.Client{Metadata: &proto.PluginMetadata{Capabilities: []string{pluginhost.CapabilityCostParse}}}
		_, err := c.Parse(t.Context(), &pbc.ParseRequest{Format: "cfn"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "connection unavailable")
	})

	t.Run("nil request", func(t *testing.T) {
		t.Parallel()
		lis := bufconn.Listen(1024 * 1024)
		srv := grpc.NewServer()
		pbc.RegisterCostParseServiceServer(srv, &fakeParseServer{})
		go func() { _ = srv.Serve(lis) }()
		t.Cleanup(srv.Stop)

		conn, err := grpc.NewClient(
			"passthrough:///bufnet",
			grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return lis.Dial() }),
			grpc.WithTransportCredentials(insecure.NewCredentials()),
		)
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.Close() })

		c := &pluginhost.Client{
			Conn:     conn,
			Metadata: &proto.PluginMetadata{Capabilities: []string{pluginhost.CapabilityCostParse}},
		}
		_, err = c.Parse(t.Context(), nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "request is nil")
	})
}

func TestClient_Parse_Roundtrip(t *testing.T) {
	t.Parallel()

	lis := bufconn.Listen(1024 * 1024)
	srv := grpc.NewServer()
	fake := &fakeParseServer{
		resp: &pbc.ParseResponse{
			Resources: []*pbc.ParsedResource{{
				SourceId: "WebServer",
				Resource: &pbc.ResourceDescriptor{
					Provider:     "aws",
					ResourceType: "aws:ec2/instance:Instance",
				},
			}},
		},
	}
	pbc.RegisterCostParseServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return lis.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	c := &pluginhost.Client{
		Conn:     conn,
		Metadata: &proto.PluginMetadata{Capabilities: []string{pluginhost.CapabilityCostParse}},
	}
	req := &pbc.ParseRequest{
		Format: "cfn",
		Input:  &pbc.ParseRequest_RootPath{RootPath: "/tmp/stack"},
	}

	resp, err := c.Parse(t.Context(), req)
	require.NoError(t, err)
	require.Len(t, resp.GetResources(), 1)
	assert.Equal(t, "WebServer", resp.GetResources()[0].GetSourceId())
	assert.Equal(t, "cfn", fake.got.GetFormat())
}
