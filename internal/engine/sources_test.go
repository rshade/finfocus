// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"bytes"
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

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
	"github.com/rshade/finfocus/internal/support"
)

type engineFakeLifecycleSrv struct {
	pbc.UnimplementedSupportLifecycleSourceServiceServer

	fn func(context.Context, *pbc.GetSupportLifecyclesRequest) (*pbc.GetSupportLifecyclesResponse, error)
}

func (f *engineFakeLifecycleSrv) GetSupportLifecycles(
	ctx context.Context,
	req *pbc.GetSupportLifecyclesRequest,
) (*pbc.GetSupportLifecyclesResponse, error) {
	return f.fn(ctx, req)
}

type engineFakeVulnSrv struct {
	pbc.UnimplementedVulnerabilitySourceServiceServer

	fn func(context.Context, *pbc.GetVulnerabilitiesRequest) (*pbc.GetVulnerabilitiesResponse, error)
}

func (f *engineFakeVulnSrv) GetVulnerabilities(
	ctx context.Context,
	req *pbc.GetVulnerabilitiesRequest,
) (*pbc.GetVulnerabilitiesResponse, error) {
	return f.fn(ctx, req)
}

func startEngineTestGRPC(t *testing.T, register func(*grpc.Server)) *grpc.ClientConn {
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

func TestEnrichProjectedSourcesMergesDatesAndPreservesPrices(t *testing.T) {
	t.Parallel()

	t1 := timestamppb.New(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))
	t2 := timestamppb.New(time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC))
	t3 := timestamppb.New(time.Date(2028, 6, 1, 0, 0, 0, 0, time.UTC))
	stdCost := 120.0
	extCost := 240.0
	bogusCost := 9999.0

	var seenProduct, seenVersion string
	lcConn := startEngineTestGRPC(t, func(s *grpc.Server) {
		pbc.RegisterSupportLifecycleSourceServiceServer(s, &engineFakeLifecycleSrv{
			fn: func(_ context.Context, req *pbc.GetSupportLifecyclesRequest) (*pbc.GetSupportLifecyclesResponse, error) {
				require.Len(t, req.GetItems(), 1)
				seenProduct = req.GetItems()[0].GetProduct()
				seenVersion = req.GetItems()[0].GetVersion()
				return &pbc.GetSupportLifecyclesResponse{
					Results: []*pbc.SupportLifecycleResult{
						{
							Result: &pbc.SupportLifecycleResult_Lifecycle{
								Lifecycle: &pbc.SupportLifecycle{
									CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE,
									Phases: []*pbc.SupportPhaseWindow{
										{
											Phase:       pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
											Start:       t1,
											End:         t2,
											MonthlyCost: &bogusCost,
										},
										{
											Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
											Start:       t2,
											End:         t3,
											MonthlyCost: &bogusCost,
										},
										{
											Phase:       pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE,
											Start:       t3,
											MonthlyCost: &bogusCost,
										},
									},
								},
							},
						},
					},
				}, nil
			},
		})
	})

	lcClient := &pluginhost.Client{
		Name:     "lifecycle-src",
		Conn:     lcConn,
		Metadata: &proto.PluginMetadata{Capabilities: []string{pluginhost.CapabilityLifecycleSource}},
	}

	eng := New([]*pluginhost.Client{lcClient}, nil)
	resources := []ResourceDescriptor{
		{ID: "db-1", Type: "aws:rds/instance:Instance", Provider: "aws"},
	}
	results := []CostResult{
		{
			ResourceID:   "db-1",
			ResourceType: "aws:rds/instance:Instance",
			Currency:     "USD",
			Monthly:      stdCost,
			SupportLifecycle: support.FromProto(&pbc.SupportLifecycle{
				Product:      "postgresql",
				Version:      "13",
				CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
				Phases: []*pbc.SupportPhaseWindow{
					{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, MonthlyCost: &stdCost},
					{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, MonthlyCost: &extCost},
				},
			}),
		},
	}

	eng.enrichProjectedSources(context.Background(), resources, results)

	assert.Equal(t, "postgresql", seenProduct)
	assert.Equal(t, "13", seenVersion)
	require.NotNil(t, results[0].SupportLifecycle)
	assert.True(t, results[0].SupportLifecycle.IsComplete())
	// Display should show the pricing plugin's delta (+120.00 USD/month), never the bogus 9999.
	display := results[0].SupportLifecycle.Display(time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), "USD")
	assert.Equal(t, "standard → extended 2026-06-01 (+120.00 USD/month)", display)
	var rendered bytes.Buffer
	require.NoError(t, RenderResults(&rendered, OutputJSON, results))
	assert.Contains(t, rendered.String(), `"2026-06-01T00:00:00Z"`)
	assert.NotContains(t, rendered.String(), "9999")
	assert.InDelta(t, stdCost, results[0].Monthly, 1e-9)
}

func TestEnrichProjectedSourcesVulnerabilitiesNilVsZero(t *testing.T) {
	t.Parallel()

	zero := int32(0)
	high := int32(2)
	vulnConn := startEngineTestGRPC(t, func(s *grpc.Server) {
		pbc.RegisterVulnerabilitySourceServiceServer(s, &engineFakeVulnSrv{
			fn: func(_ context.Context, _ *pbc.GetVulnerabilitiesRequest) (*pbc.GetVulnerabilitiesResponse, error) {
				return &pbc.GetVulnerabilitiesResponse{
					Results: []*pbc.VulnerabilityResult{
						{
							Result: &pbc.VulnerabilityResult_Summary{
								Summary: &pbc.VulnerabilitySummary{
									Critical: &zero,
									High:     &high,
									// Medium and Low intentionally unset (nil).
								},
							},
						},
					},
				}, nil
			},
		})
	})

	vulnClient := &pluginhost.Client{
		Name:     "vuln-src",
		Conn:     vulnConn,
		Metadata: &proto.PluginMetadata{Capabilities: []string{pluginhost.CapabilityVulnerabilitySource}},
	}
	eng := New([]*pluginhost.Client{vulnClient}, nil)
	resources := []ResourceDescriptor{{ID: "k8s-1", Type: "aws:eks/cluster:Cluster", Provider: "aws"}}
	results := []CostResult{{ResourceID: "k8s-1", ResourceType: "aws:eks/cluster:Cluster", Monthly: 73.0}}

	eng.enrichProjectedSources(context.Background(), resources, results)

	require.NotNil(t, results[0].Vulnerabilities)
	require.NotNil(t, results[0].Vulnerabilities.Critical)
	assert.Equal(t, int32(0), *results[0].Vulnerabilities.Critical)
	require.NotNil(t, results[0].Vulnerabilities.High)
	assert.Equal(t, int32(2), *results[0].Vulnerabilities.High)
	assert.Nil(t, results[0].Vulnerabilities.Medium)
	assert.Nil(t, results[0].Vulnerabilities.Low)
}

func TestEnrichProjectedSourcesBatchingAndCoverageSkip(t *testing.T) {
	t.Parallel()

	var batchSizes []int
	var calls atomic.Int32
	lcConn := startEngineTestGRPC(t, func(s *grpc.Server) {
		pbc.RegisterSupportLifecycleSourceServiceServer(s, &engineFakeLifecycleSrv{
			fn: func(_ context.Context, req *pbc.GetSupportLifecyclesRequest) (*pbc.GetSupportLifecyclesResponse, error) {
				calls.Add(1)
				batchSizes = append(batchSizes, len(req.GetItems()))
				out := make([]*pbc.SupportLifecycleResult, len(req.GetItems()))
				for i := range out {
					out[i] = &pbc.SupportLifecycleResult{}
				}
				return &pbc.GetSupportLifecyclesResponse{Results: out}, nil
			},
		})
	})

	lcClient := &pluginhost.Client{
		Name:     "lifecycle-src",
		Conn:     lcConn,
		Metadata: &proto.PluginMetadata{Capabilities: []string{pluginhost.CapabilityLifecycleSource}},
		PluginInfo: &pbc.GetPluginInfoResponse{
			SupportedLifecycle: map[string]*pbc.ProviderResources{
				"aws": {ResourceTypes: []string{"aws:rds/*"}},
			},
		},
	}

	eng := New([]*pluginhost.Client{lcClient}, nil)
	const matchingCount = 105
	resources := make([]ResourceDescriptor, 0, matchingCount+1)
	results := make([]CostResult, 0, matchingCount+1)
	for i := range matchingCount {
		id := "db-" + time.Now().Format("150405") + string(rune('a'+(i%26)))
		resources = append(resources, ResourceDescriptor{ID: id, Type: "aws:rds/instance:Instance", Provider: "aws"})
		results = append(results, CostResult{ResourceID: id, ResourceType: "aws:rds/instance:Instance", Monthly: 10})
	}
	// Non-matching type must be skipped by AdvertisesLifecycle.
	resources = append(resources, ResourceDescriptor{ID: "ec2-1", Type: "aws:ec2/instance:Instance", Provider: "aws"})
	results = append(results, CostResult{ResourceID: "ec2-1", ResourceType: "aws:ec2/instance:Instance", Monthly: 20})

	eng.enrichProjectedSources(context.Background(), resources, results)

	assert.Equal(t, int32(2), calls.Load())
	assert.Equal(t, []int{100, 5}, batchSizes)
}

func TestEnrichProjectedSourcesNoSourceAndErrorsKeepPricingResult(t *testing.T) {
	t.Parallel()

	t.Run("no source installed leaves output unchanged", func(t *testing.T) {
		t.Parallel()
		eng := New(nil, nil)
		resources := []ResourceDescriptor{{ID: "r1", Type: "aws:rds/instance:Instance", Provider: "aws"}}
		results := []CostResult{{ResourceID: "r1", ResourceType: "aws:rds/instance:Instance", Monthly: 42.0}}
		eng.enrichProjectedSources(context.Background(), resources, results)
		assert.InDelta(t, 42.0, results[0].Monthly, 1e-9)
		assert.Nil(t, results[0].SupportLifecycle)
		assert.Nil(t, results[0].Vulnerabilities)
	})

	t.Run("source RPC error does not drop pricing result", func(t *testing.T) {
		t.Parallel()
		conn := startEngineTestGRPC(t, func(s *grpc.Server) {
			pbc.RegisterSupportLifecycleSourceServiceServer(s, &engineFakeLifecycleSrv{
				fn: func(context.Context, *pbc.GetSupportLifecyclesRequest) (*pbc.GetSupportLifecyclesResponse, error) {
					return nil, status.Error(codes.Unavailable, "source down")
				},
			})
			pbc.RegisterVulnerabilitySourceServiceServer(s, &engineFakeVulnSrv{
				fn: func(context.Context, *pbc.GetVulnerabilitiesRequest) (*pbc.GetVulnerabilitiesResponse, error) {
					return nil, status.Error(codes.Unavailable, "vuln down")
				},
			})
		})
		client := &pluginhost.Client{
			Name: "flaky-src",
			Conn: conn,
			Metadata: &proto.PluginMetadata{
				Capabilities: []string{
					pluginhost.CapabilityLifecycleSource,
					pluginhost.CapabilityVulnerabilitySource,
				},
			},
		}
		eng := New([]*pluginhost.Client{client}, nil)
		resources := []ResourceDescriptor{{ID: "r1", Type: "aws:rds/instance:Instance", Provider: "aws"}}
		results := []CostResult{{ResourceID: "r1", ResourceType: "aws:rds/instance:Instance", Monthly: 42.0}}

		eng.enrichProjectedSources(context.Background(), resources, results)

		assert.InDelta(t, 42.0, results[0].Monthly, 1e-9)
		assert.Nil(t, results[0].SupportLifecycle)
		assert.Nil(t, results[0].Vulnerabilities)
	})
}

// vulnerabilityEngine prices every resource at 10 and asks answer for
// vulnerability counts.
func vulnerabilityEngine(
	t *testing.T, answer func(context.Context, *pbc.GetVulnerabilitiesRequest) (*pbc.GetVulnerabilitiesResponse, error),
) *Engine {
	t.Helper()
	conn := startEngineTestGRPC(t, func(s *grpc.Server) {
		pbc.RegisterVulnerabilitySourceServiceServer(s, &engineFakeVulnSrv{fn: answer})
	})
	return New([]*pluginhost.Client{
		{Name: "pricer", API: &mockBatchCostSourceClient{
			getProjectedCostFunc: func(
				_ context.Context, in *proto.GetProjectedCostRequest, _ ...grpc.CallOption,
			) (*proto.GetProjectedCostResponse, error) {
				results := make([]*proto.CostResult, len(in.Resources))
				for i := range results {
					results[i] = &proto.CostResult{Currency: "USD", MonthlyCost: 10}
				}
				return &proto.GetProjectedCostResponse{Results: results}, nil
			},
		}},
		{Name: "vuln", Conn: conn, Metadata: &proto.PluginMetadata{
			Capabilities: []string{pluginhost.CapabilityVulnerabilitySource},
		}},
	}, nil)
}

func TestProjectedCost_AttachesSourceAnswersToTheirResource(t *testing.T) {
	t.Parallel()

	high := int32(1)
	eng := vulnerabilityEngine(t, func(
		_ context.Context, req *pbc.GetVulnerabilitiesRequest,
	) (*pbc.GetVulnerabilitiesResponse, error) {
		out := make([]*pbc.VulnerabilityResult, len(req.GetItems()))
		for i, item := range req.GetItems() {
			out[i] = &pbc.VulnerabilityResult{}
			if item.GetResource().GetId() == "vulnerable" {
				out[i].Result = &pbc.VulnerabilityResult_Summary{Summary: &pbc.VulnerabilitySummary{High: &high}}
			}
		}
		return &pbc.GetVulnerabilitiesResponse{Results: out}, nil
	})
	resources := []ResourceDescriptor{
		{ID: "clean", Type: "aws:rds/instance:Instance", Provider: "aws"},
		{ID: "vulnerable", Type: "aws:rds/instance:Instance", Provider: "aws"},
	}
	check := func(results []CostResult) {
		require.Len(t, results, 2)
		for _, result := range results {
			assert.Equal(t, result.ResourceID == "vulnerable", result.Vulnerabilities != nil, result.ResourceID)
		}
	}

	results, err := eng.GetProjectedCost(context.Background(), resources)
	require.NoError(t, err)
	check(results)

	withErrors, err := eng.GetProjectedCostWithErrors(context.Background(), resources)
	require.NoError(t, err)
	check(withErrors.Results)
}

func TestProjectedCost_ReportsCancellationDuringASourceLookup(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	eng := vulnerabilityEngine(t, func(
		context.Context, *pbc.GetVulnerabilitiesRequest,
	) (*pbc.GetVulnerabilitiesResponse, error) {
		cancel()
		return nil, status.Error(codes.Canceled, "canceled")
	})
	resources := []ResourceDescriptor{{ID: "db", Type: "aws:rds/instance:Instance", Provider: "aws"}}

	results, err := eng.GetProjectedCost(ctx, resources)
	require.ErrorIs(t, err, context.Canceled)
	assert.Len(t, results, 1, "the priced result is kept")
}

// A short or long answer can't be matched to its items: a source that drops an
// unknown product would put the next product's counts on the wrong resource.
func TestProjectedCost_IgnoresASourceAnswerOfTheWrongLength(t *testing.T) {
	t.Parallel()

	high := int32(1)
	counts := &pbc.VulnerabilityResult{
		Result: &pbc.VulnerabilityResult_Summary{Summary: &pbc.VulnerabilitySummary{High: &high}},
	}
	resources := []ResourceDescriptor{
		{ID: "unknown", Type: "aws:rds/instance:Instance", Provider: "aws"},
		{ID: "vulnerable", Type: "aws:rds/instance:Instance", Provider: "aws"},
	}
	for name, answers := range map[string][]*pbc.VulnerabilityResult{
		"short": {counts},
		"long":  {counts, counts, counts},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			eng := vulnerabilityEngine(t, func(
				context.Context, *pbc.GetVulnerabilitiesRequest,
			) (*pbc.GetVulnerabilitiesResponse, error) {
				return &pbc.GetVulnerabilitiesResponse{Results: answers}, nil
			})
			results, err := eng.GetProjectedCost(context.Background(), resources)
			require.NoError(t, err)
			require.Len(t, results, 2)
			for _, result := range results {
				assert.Nil(t, result.Vulnerabilities, result.ResourceID)
				assert.InDelta(t, 10.0, result.Monthly, 1e-9)
			}
		})
	}
}

func TestProjectedCost_AsksTheNextSourceOnlyForWhatIsMissing(t *testing.T) {
	t.Parallel()

	answerWith := func(high int32, known string, asked *[]string) func(
		context.Context, *pbc.GetVulnerabilitiesRequest,
	) (*pbc.GetVulnerabilitiesResponse, error) {
		return func(
			_ context.Context, req *pbc.GetVulnerabilitiesRequest,
		) (*pbc.GetVulnerabilitiesResponse, error) {
			out := make([]*pbc.VulnerabilityResult, len(req.GetItems()))
			for i, item := range req.GetItems() {
				id := item.GetResource().GetId()
				*asked = append(*asked, id)
				out[i] = &pbc.VulnerabilityResult{}
				if known == "" || known == id {
					out[i].Result = &pbc.VulnerabilityResult_Summary{Summary: &pbc.VulnerabilitySummary{High: &high}}
				}
			}
			return &pbc.GetVulnerabilitiesResponse{Results: out}, nil
		}
	}
	var askedFirst, askedSecond []string
	eng := vulnerabilityEngine(t, answerWith(1, "a", &askedFirst))
	second := vulnerabilityEngine(t, answerWith(5, "", &askedSecond))
	eng.clients = append(eng.clients, second.clients[1])

	results, err := eng.GetProjectedCost(context.Background(), []ResourceDescriptor{
		{ID: "a", Type: "aws:rds/instance:Instance", Provider: "aws"},
		{ID: "b", Type: "aws:rds/instance:Instance", Provider: "aws"},
	})
	require.NoError(t, err)

	assert.ElementsMatch(t, []string{"a", "b"}, askedFirst)
	assert.Equal(t, []string{"b"}, askedSecond)
	high := map[string]int32{}
	for _, result := range results {
		require.NotNil(t, result.Vulnerabilities, result.ResourceID)
		high[result.ResourceID] = *result.Vulnerabilities.High
	}
	assert.Equal(t, map[string]int32{"a": 1, "b": 5}, high)
}
