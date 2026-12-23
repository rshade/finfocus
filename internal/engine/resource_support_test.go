package engine

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/internal/support"
)

func TestAttachResourceSupport(t *testing.T) {
	t.Parallel()

	phase := func(p pbc.SupportPhase) *support.Lifecycle {
		return support.FromProto(&pbc.SupportLifecycle{CurrentPhase: p})
	}
	stack := phase(pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE)
	plugin := phase(pbc.SupportPhase_SUPPORT_PHASE_EXTENDED)
	counts := &support.VulnerabilitySummary{High: new(int32(2))}
	shared := &RecommendationResourceInfo{Name: "db", SupportLifecycle: plugin}
	idOnly := &RecommendationResourceInfo{}
	recs := []Recommendation{
		{ResourceID: "db-1", ResourceInfo: shared},
		{ResourceID: "twin"},
		{ResourceID: ""},
		{ResourceID: "half-known"},
		{ResourceID: "bare"},
		{ResourceID: "db-1", ResourceInfo: idOnly},
		{ResourceID: "db-1"},
	}

	AttachResourceSupport(recs, []ResourceSupport{
		{URN: "urn:db", CloudID: "db-1", Lifecycle: stack, Vulnerabilities: counts},
		{URN: "urn:a", CloudID: "twin", Lifecycle: stack},
		{URN: "urn:b", CloudID: "twin", Lifecycle: stack},
		{URN: "urn:c", CloudID: "half-known", Lifecycle: stack},
		{URN: "urn:d", CloudID: "half-known"},
		{URN: "urn:e", CloudID: "bare"},
	})

	require.NotNil(t, recs[0].ResourceInfo)
	assert.Equal(t, plugin, recs[0].ResourceInfo.SupportLifecycle, "the recommending plugin's record wins")
	assert.Equal(t, counts, recs[0].ResourceInfo.Vulnerabilities)
	assert.Equal(t, "db", recs[0].ResourceInfo.Name)
	assert.Nil(t, shared.Vulnerabilities, "a cached recommendation's info is not changed in place")
	assert.Nil(t, recs[1].ResourceInfo, "a cloud ID two resources share names neither")
	assert.Nil(t, recs[2].ResourceInfo)
	assert.Nil(t, recs[3].ResourceInfo, "a twin with no support data still makes the ID ambiguous")
	assert.Nil(t, recs[4].ResourceInfo, "no data adds nothing")
}

func TestResourceCloudID(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		resource ResourceDescriptor
		want     string
	}{
		"pulumi":    {ResourceDescriptor{Properties: map[string]any{PropertyPulumiCloudID: "db-1"}}, "db-1"},
		"terraform": {ResourceDescriptor{Properties: map[string]any{propertyTerraformCloudID: "db-1"}}, "db-1"},
		"terraform change": {ResourceDescriptor{
			OldProperties: map[string]any{propertyTerraformCloudID: "db-old"},
			Properties:    map[string]any{propertyTerraformCloudID: "db-new"},
		}, "db-new"},
		"terraform replacement": {ResourceDescriptor{
			OldProperties: map[string]any{propertyTerraformCloudID: "db-old"},
			Properties:    map[string]any{"engine_version": "8.0"},
		}, ""},
		"none": {ResourceDescriptor{ID: "aws_db_instance.db"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, resourceCloudID(tc.resource))
		})
	}
}

func TestResourceSupport_CountsWithoutSupportDates(t *testing.T) {
	t.Parallel()

	eng := vulnerabilityEngine(t, func(
		_ context.Context, req *pbc.GetVulnerabilitiesRequest,
	) (*pbc.GetVulnerabilitiesResponse, error) {
		out := make([]*pbc.VulnerabilityResult, len(req.GetItems()))
		for i := range out {
			out[i] = &pbc.VulnerabilityResult{Result: &pbc.VulnerabilityResult_Summary{
				Summary: &pbc.VulnerabilitySummary{Critical: new(int32(0))},
			}}
		}
		return &pbc.GetVulnerabilitiesResponse{Results: out}, nil
	})
	selected := ResourceDescriptor{ID: "db", Type: "aws:rds/instance:Instance", Provider: "aws"}
	dropped := ResourceDescriptor{ID: "other", Type: "aws:rds/instance:Instance", Provider: "aws"}

	got, err := eng.ResourceSupport(t.Context(),
		[]ResourceDescriptor{selected, dropped}, []ResourceDescriptor{selected})
	require.NoError(t, err)
	assert.Equal(t, []ResourceSupport{
		{URN: "db", Vulnerabilities: &support.VulnerabilitySummary{Critical: new(int32(0))}},
		{URN: "other"},
	}, got)
}

func TestAttachResourceSupport_KeepsThePluginsOwnVulnerabilityCounts(t *testing.T) {
	t.Parallel()

	none, many := int32(0), int32(9)
	recs := []Recommendation{{ResourceID: "db-1", ResourceInfo: &RecommendationResourceInfo{
		Vulnerabilities: &support.VulnerabilitySummary{Critical: &none},
	}}}
	AttachResourceSupport(recs, []ResourceSupport{
		{CloudID: "db-1", Vulnerabilities: &support.VulnerabilitySummary{Critical: &many}},
	})
	assert.Equal(t, int32(0), *recs[0].ResourceInfo.Vulnerabilities.Critical, "a known zero is not a missing count")
}

func TestResourceSupport_BoundsThePricingCall(t *testing.T) {
	t.Parallel()

	var limit time.Duration
	eng := New([]*pluginhost.Client{{Name: "pricer", API: &mockBatchCostSourceClient{
		getProjectedCostFunc: func(
			ctx context.Context, _ *proto.GetProjectedCostRequest, _ ...grpc.CallOption,
		) (*proto.GetProjectedCostResponse, error) {
			if deadline, ok := ctx.Deadline(); ok {
				limit = time.Until(deadline)
			}
			return &proto.GetProjectedCostResponse{Results: []*proto.CostResult{{Currency: "USD"}}}, nil
		},
	}}}, nil)
	resources := []ResourceDescriptor{{ID: "db", Type: "aws:rds/instance:Instance", Provider: "aws"}}

	_, err := eng.ResourceSupport(context.Background(), resources, resources)
	require.NoError(t, err)
	assert.Greater(t, limit, time.Duration(0), "a plugin that never answers must not hang the command")
	assert.LessOrEqual(t, limit, defaultQueryTimeout)

	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	_, err = eng.ResourceSupport(ctx, resources, resources)
	require.NoError(t, err)
	assert.Greater(t, limit, defaultQueryTimeout, "a caller's own deadline is kept")
}

func TestResourceSupport_KeepsWhatPricedWhenItsOwnLimitExpires(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		eng := New([]*pluginhost.Client{{Name: "pricer", API: &mockBatchCostSourceClient{
			getProjectedCostFunc: func(
				ctx context.Context, req *proto.GetProjectedCostRequest, _ ...grpc.CallOption,
			) (*proto.GetProjectedCostResponse, error) {
				if req.Resources[0].ID == "stuck" {
					<-ctx.Done()
					return nil, ctx.Err()
				}
				return &proto.GetProjectedCostResponse{Results: []*proto.CostResult{{
					Currency: "USD", MonthlyCost: 1,
					SupportLifecycle: support.FromProto(&pbc.SupportLifecycle{
						Product: "mysql", CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
					}),
				}}}, nil
			},
		}}}, nil)
		resources := []ResourceDescriptor{
			{ID: "db", Type: "aws:rds/instance:Instance", Provider: "aws"},
			{ID: "stuck", Type: "aws:rds/instance:Instance", Provider: "aws"},
		}

		found, err := eng.ResourceSupport(context.Background(), resources, resources)
		require.NoError(t, err)
		require.Len(t, found, 2)
		assert.NotNil(t, found[0].Lifecycle)
		assert.Nil(t, found[1].Lifecycle)

		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_, err = eng.ResourceSupport(ctx, resources, resources)
		require.ErrorIs(t, err, context.DeadlineExceeded, "the caller's own limit still ends the call")
	})
}
