// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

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
	"google.golang.org/protobuf/types/known/timestamppb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

type fakeLifecycleServer struct {
	pbc.UnimplementedSupportLifecycleSourceServiceServer

	fn func(context.Context, *pbc.GetSupportLifecyclesRequest) (*pbc.GetSupportLifecyclesResponse, error)
}

func (f *fakeLifecycleServer) GetSupportLifecycles(
	ctx context.Context,
	req *pbc.GetSupportLifecyclesRequest,
) (*pbc.GetSupportLifecyclesResponse, error) {
	return f.fn(ctx, req)
}

type fakeVulnServer struct {
	pbc.UnimplementedVulnerabilitySourceServiceServer

	fn func(context.Context, *pbc.GetVulnerabilitiesRequest) (*pbc.GetVulnerabilitiesResponse, error)
}

func (f *fakeVulnServer) GetVulnerabilities(
	ctx context.Context,
	req *pbc.GetVulnerabilitiesRequest,
) (*pbc.GetVulnerabilitiesResponse, error) {
	return f.fn(ctx, req)
}

func startBufConnGRPC(t *testing.T, register func(*grpc.Server)) *grpc.ClientConn {
	t.Helper()
	const bufSize = 1024 * 1024
	lis := bufconn.Listen(bufSize)
	srv := grpc.NewServer()
	register(srv)
	go func() {
		_ = srv.Serve(lis)
	}()
	t.Cleanup(func() {
		srv.Stop()
		_ = lis.Close()
	})
	conn, err := grpc.NewClient(
		"passthrough:///bufconn",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
			return lis.Dial()
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func TestClientAdvertisesLifecycle(t *testing.T) {
	t.Parallel()

	info := &pbc.GetPluginInfoResponse{
		SupportedLifecycle: map[string]*pbc.ProviderResources{
			"aws": {ResourceTypes: []string{"aws:rds/*"}},
		},
	}

	tests := []struct {
		name     string
		client   *pluginhost.Client
		provider string
		resType  string
		want     bool
	}{
		{
			name:     "nil client",
			client:   nil,
			provider: "aws",
			resType:  "aws:rds/instance:Instance",
			want:     false,
		},
		{
			name:     "missing capability",
			client:   &pluginhost.Client{Metadata: &proto.PluginMetadata{}, PluginInfo: info},
			provider: "aws",
			resType:  "aws:rds/instance:Instance",
			want:     false,
		},
		{
			name: "nil plugin info fails open",
			client: &pluginhost.Client{
				Metadata: &proto.PluginMetadata{Capabilities: []string{pluginhost.CapabilityLifecycleSource}},
			},
			provider: "aws",
			resType:  "aws:rds/instance:Instance",
			want:     true,
		},
		{
			name: "matching resource pattern",
			client: &pluginhost.Client{
				Metadata:   &proto.PluginMetadata{Capabilities: []string{pluginhost.CapabilityLifecycleSource}},
				PluginInfo: info,
			},
			provider: "aws",
			resType:  "aws:rds/instance:Instance",
			want:     true,
		},
		{
			name: "non-matching resource pattern",
			client: &pluginhost.Client{
				Metadata:   &proto.PluginMetadata{Capabilities: []string{pluginhost.CapabilityLifecycleSource}},
				PluginInfo: info,
			},
			provider: "aws",
			resType:  "aws:ec2/instance:Instance",
			want:     false,
		},
		{
			name: "absent provider key fails open",
			client: &pluginhost.Client{
				Metadata:   &proto.PluginMetadata{Capabilities: []string{pluginhost.CapabilityLifecycleSource}},
				PluginInfo: info,
			},
			provider: "gcp",
			resType:  "gcp:sql/databaseInstance:DatabaseInstance",
			want:     true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, tc.client.AdvertisesLifecycle(tc.provider, tc.resType))
		})
	}
}

func TestClientAdvertisesVulnerabilities(t *testing.T) {
	t.Parallel()

	info := &pbc.GetPluginInfoResponse{
		SupportedVulnerabilities: map[string]*pbc.ProviderResources{
			"aws": {ResourceTypes: []string{"aws:eks/*"}},
		},
	}

	client := &pluginhost.Client{
		Metadata:   &proto.PluginMetadata{Capabilities: []string{pluginhost.CapabilityVulnerabilitySource}},
		PluginInfo: info,
	}
	assert.True(t, client.AdvertisesVulnerabilities("aws", "aws:eks/cluster:Cluster"))
	assert.False(t, client.AdvertisesVulnerabilities("aws", "aws:ec2/instance:Instance"))
	assert.True(t, client.AdvertisesVulnerabilities("azure", "azure:containerservice/managedCluster:ManagedCluster"))
}

func TestClientGetSupportLifecycles(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	conn := startBufConnGRPC(t, func(s *grpc.Server) {
		pbc.RegisterSupportLifecycleSourceServiceServer(s, &fakeLifecycleServer{
			fn: func(_ context.Context, req *pbc.GetSupportLifecyclesRequest) (*pbc.GetSupportLifecyclesResponse, error) {
				require.Len(t, req.GetItems(), 1)
				return &pbc.GetSupportLifecyclesResponse{
					Results: []*pbc.SupportLifecycleResult{
						{
							Result: &pbc.SupportLifecycleResult_Lifecycle{
								Lifecycle: &pbc.SupportLifecycle{
									Product: req.GetItems()[0].GetProduct(),
									Version: req.GetItems()[0].GetVersion(),
								},
							},
						},
					},
				}, nil
			},
		})
	})

	t.Run("missing capability returns FailedPrecondition", func(t *testing.T) {
		t.Parallel()
		c := &pluginhost.Client{Conn: conn, Metadata: &proto.PluginMetadata{}}
		_, err := c.GetSupportLifecycles(ctx, &pbc.GetSupportLifecyclesRequest{})
		require.Error(t, err)
		assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	})

	t.Run("nil connection returns error", func(t *testing.T) {
		t.Parallel()
		c := &pluginhost.Client{
			Metadata: &proto.PluginMetadata{Capabilities: []string{pluginhost.CapabilityLifecycleSource}},
		}
		_, err := c.GetSupportLifecycles(ctx, &pbc.GetSupportLifecyclesRequest{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "connection unavailable")
	})

	t.Run("success round trip", func(t *testing.T) {
		t.Parallel()
		c := &pluginhost.Client{
			Conn:     conn,
			Metadata: &proto.PluginMetadata{Capabilities: []string{pluginhost.CapabilityLifecycleSource}},
		}
		resp, err := c.GetSupportLifecycles(ctx, &pbc.GetSupportLifecyclesRequest{
			Items: []*pbc.ProductLookup{{Product: "postgresql", Version: "14"}},
		})
		require.NoError(t, err)
		require.Len(t, resp.GetResults(), 1)
		assert.Equal(t, "postgresql", resp.GetResults()[0].GetLifecycle().GetProduct())
	})
}

func TestClientGetVulnerabilities(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	zero := int32(0)
	high := int32(3)
	conn := startBufConnGRPC(t, func(s *grpc.Server) {
		pbc.RegisterVulnerabilitySourceServiceServer(s, &fakeVulnServer{
			fn: func(_ context.Context, _ *pbc.GetVulnerabilitiesRequest) (*pbc.GetVulnerabilitiesResponse, error) {
				return &pbc.GetVulnerabilitiesResponse{
					Results: []*pbc.VulnerabilityResult{
						{
							Result: &pbc.VulnerabilityResult_Summary{
								Summary: &pbc.VulnerabilitySummary{
									Critical: &zero,
									High:     &high,
									// Medium and Low intentionally nil (unknown).
									AsOf: timestamppb.Now(),
								},
							},
						},
					},
				}, nil
			},
		})
	})

	c := &pluginhost.Client{
		Conn:     conn,
		Metadata: &proto.PluginMetadata{Capabilities: []string{pluginhost.CapabilityVulnerabilitySource}},
	}
	resp, err := c.GetVulnerabilities(ctx, &pbc.GetVulnerabilitiesRequest{
		Items: []*pbc.ProductLookup{{Product: "kubernetes", Version: "1.29"}},
	})
	require.NoError(t, err)
	require.Len(t, resp.GetResults(), 1)
	sum := resp.GetResults()[0].GetSummary()
	require.NotNil(t, sum)
	require.NotNil(t, sum.Critical)
	assert.Equal(t, int32(0), sum.GetCritical())
	require.NotNil(t, sum.High)
	assert.Equal(t, int32(3), sum.GetHigh())
	assert.Nil(t, sum.Medium)
	assert.Nil(t, sum.Low)
}
