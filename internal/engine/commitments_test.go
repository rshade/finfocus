// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	gproto "google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

// commitmentConn answers SupplementalDatasetService.GetContractCommitments
// from pages and records each request.
type commitmentConn struct {
	mu       sync.Mutex
	pages    []*pbc.GetContractCommitmentsResponse
	err      error
	requests []*pbc.GetContractCommitmentsRequest
	onCall   func()
}

func (c *commitmentConn) Invoke(_ context.Context, method string, args, reply any, _ ...grpc.CallOption) error {
	if method != pbc.SupplementalDatasetService_GetContractCommitments_FullMethodName {
		return status.Error(codes.Unimplemented, method)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	request, ok := args.(*pbc.GetContractCommitmentsRequest)
	if !ok {
		return errors.New("unexpected request type")
	}
	c.requests = append(c.requests, gproto.CloneOf(request))
	if c.onCall != nil {
		c.onCall()
	}
	if c.err != nil {
		return c.err
	}
	page := len(c.requests) - 1
	if page >= len(c.pages) {
		return status.Error(codes.InvalidArgument, "no such page")
	}
	gproto.Merge(reply.(gproto.Message), c.pages[page])
	return nil
}

func (c *commitmentConn) NewStream(
	context.Context, *grpc.StreamDesc, string, ...grpc.CallOption,
) (grpc.ClientStream, error) {
	return nil, status.Error(codes.Unimplemented, "no streams")
}

func commitmentClient(plugin *billedPlugin, conn *commitmentConn) *pluginhost.Client {
	return &pluginhost.Client{
		Name: "billing",
		API:  plugin,
		Conn: conn,
		Metadata: &proto.PluginMetadata{
			Capabilities: []string{
				"projected_costs", "actual_costs", pluginhost.CapabilityContractCommitments,
			},
			CapabilitiesDeclared: true,
		},
	}
}

func TestGetProjectedCostDiff_CommitmentEnds(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	soon := billedNow().Add(40 * 24 * time.Hour)
	conn := &commitmentConn{pages: []*pbc.GetContractCommitmentsResponse{
		{
			Commitments: []*pbc.ContractCommitment{{
				ContractCommitmentId:          "sp-1",
				ContractCommitmentPeriodStart: timestamppb.New(billedNow().AddDate(-1, 0, 0)),
				ContractCommitmentPeriodEnd:   timestamppb.New(soon),
				ContractPeriodEnd:             timestamppb.New(billedNow().AddDate(2, 0, 0)),
			}},
			NextPageToken: "page-2",
		},
		{Commitments: []*pbc.ContractCommitment{{
			ContractCommitmentId: "ri-2",
			ContractPeriodEnd:    timestamppb.New(billedNow().AddDate(1, 0, 0)),
		}}},
	}}
	plugin := &billedPlugin{
		skuPricePlugin: newSKUPricePlugin(map[string]float64{"t3.micro": 10}, nil),
		buckets: map[string][]proto.ActualCostPoint{
			"i-sp": twoBilledDays(1, "sp-1"),
			"i-ri": twoBilledDays(1, "ri-2"),
		},
	}
	eng := New([]*pluginhost.Client{commitmentClient(plugin, conn)}, nil).
		WithProjectedBasis(config.ProjectedBasisBilled)
	eng.clock = billedNow

	diff, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
		billedResource("sp", DiffOperationSame, "t3.micro", "", "i-sp", ""),
		billedResource("ri", DiffOperationSame, "t3.micro", "", "i-ri", ""),
	})
	require.NoError(t, err)
	require.Len(t, diff.Entries, 2)

	sp := diff.Entries[0].After.Commitments
	require.Len(t, sp, 1)
	assert.Equal(t, "sp-1", sp[0].ID)
	require.NotNil(t, sp[0].EndsAt)
	assert.Equal(t, soon, *sp[0].EndsAt, "the commitment period wins over the contract period")
	assert.True(t, sp[0].EndsSoon)

	ri := diff.Entries[1].After.Commitments
	require.Len(t, ri, 1)
	require.NotNil(t, ri[0].EndsAt, "with no commitment period the contract period ends it")
	assert.False(t, ri[0].EndsSoon)

	require.Len(t, conn.requests, 2, "pages are read once per engine")
	assert.Equal(t, "page-2", conn.requests[1].GetPageToken())
	windowStart, _ := billedWindowFor(billedNow())
	assert.Equal(t, windowStart, conn.requests[0].GetStart().AsTime(),
		"a commitment that expired inside the billed window is still named")
	assert.Equal(t, billedNow().Add(commitmentWarningHorizon), conn.requests[0].GetEnd().AsTime())
}

func TestCommitmentEnds_PluginFailureNamesNoDate(t *testing.T) {
	t.Parallel()

	conn := &commitmentConn{err: status.Error(codes.Unimplemented, "not served")}
	plugin := &billedPlugin{skuPricePlugin: newSKUPricePlugin(nil, nil)}
	eng := New([]*pluginhost.Client{commitmentClient(plugin, conn)}, nil)
	eng.clock = billedNow

	assert.Empty(t, eng.commitmentEnds(context.Background()))
	assert.Empty(t, eng.commitmentEnds(context.Background()))
	assert.Len(t, conn.requests, 1, "a failed read is not retried within one engine")
}

func TestCommitmentEnds_RetriesAFailureThatMayPass(t *testing.T) {
	t.Parallel()

	for _, code := range []codes.Code{codes.Unavailable, codes.DeadlineExceeded, codes.Canceled} {
		t.Run(code.String(), func(t *testing.T) {
			t.Parallel()
			conn := &commitmentConn{err: status.Error(code, "try later")}
			plugin := &billedPlugin{skuPricePlugin: newSKUPricePlugin(nil, nil)}
			eng := New([]*pluginhost.Client{commitmentClient(plugin, conn)}, nil)
			now := billedNow()
			eng.clock = func() time.Time { return now }

			assert.Empty(t, eng.commitmentEnds(context.Background()))
			assert.Empty(t, eng.commitmentEnds(context.Background()))
			assert.Len(t, conn.requests, 1, "rows in one run do not each ask again")

			now = now.Add(commitmentRetryDelay)
			assert.Empty(t, eng.commitmentEnds(context.Background()))
			assert.Len(t, conn.requests, 2, "a long-lived engine asks again later")
		})
	}
}

func TestCommitmentEnds_RetryDelayStartsAfterTheFailedScan(t *testing.T) {
	t.Parallel()

	conn := &commitmentConn{err: status.Error(codes.DeadlineExceeded, "slow")}
	plugin := &billedPlugin{skuPricePlugin: newSKUPricePlugin(nil, nil)}
	eng := New([]*pluginhost.Client{commitmentClient(plugin, conn)}, nil)
	now := billedNow()
	eng.clock = func() time.Time { return now }
	scan := 2 * commitmentRetryDelay
	conn.onCall = func() { now = now.Add(scan) }

	assert.Empty(t, eng.commitmentEnds(context.Background()))
	require.Len(t, conn.requests, 1)

	assert.Empty(t, eng.commitmentEnds(context.Background()))
	assert.Len(t, conn.requests, 1, "the delay is counted from when the scan ended")

	now = now.Add(commitmentRetryDelay)
	assert.Empty(t, eng.commitmentEnds(context.Background()))
	assert.Len(t, conn.requests, 2)
}

func TestCommitmentEnds_SkipsPluginsThatDoNotServeThem(t *testing.T) {
	t.Parallel()

	conn := &commitmentConn{}
	plugin := &billedPlugin{skuPricePlugin: newSKUPricePlugin(nil, nil)}
	client := commitmentClient(plugin, conn)
	client.Metadata.Capabilities = []string{"projected_costs", "actual_costs"}
	eng := New([]*pluginhost.Client{client}, nil)

	assert.Empty(t, eng.commitmentEnds(context.Background()))
	assert.Empty(t, conn.requests)
}

func TestGetProjectedCostDiff_CanceledDuringCommitmentLookup(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn := &commitmentConn{err: status.Error(codes.Canceled, "caller went away")}
	conn.onCall = cancel
	plugin := &billedPlugin{
		skuPricePlugin: newSKUPricePlugin(map[string]float64{"t3.micro": 10}, nil),
		buckets:        map[string][]proto.ActualCostPoint{"i-sp": twoBilledDays(1, "sp-1")},
	}
	eng := New([]*pluginhost.Client{commitmentClient(plugin, conn)}, nil).
		WithProjectedBasis(config.ProjectedBasisBilled)
	eng.clock = billedNow

	_, err := eng.GetProjectedCostDiff(ctx, []ResourceDescriptor{
		billedResource("sp", DiffOperationSame, "t3.micro", "", "i-sp", ""),
	})

	require.ErrorIs(t, err, context.Canceled)
}
