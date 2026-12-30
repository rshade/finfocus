package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

type licensePricer struct {
	pbc.UnimplementedCostSourceServiceServer
}

func (licensePricer) GetProjectedCost(
	context.Context,
	*pbc.GetProjectedCostRequest,
) (*pbc.GetProjectedCostResponse, error) {
	included, own := 100., 70.
	return &pbc.GetProjectedCostResponse{
		Currency:                   "USD",
		CostPerMonth:               100,
		CostBreakdown:              map[string]float64{"license": 35},
		LicenseModel:               pbc.LicenseModel_LICENSE_MODEL_INCLUDED,
		LicensePublisher:           "Vendor",
		LicenseProduct:             "Database",
		LicenseEdition:             "Pro",
		LicenseIncludedMonthlyCost: &included,
		BringYourOwnMonthlyCost:    &own,
	}, nil
}

type licenseSource struct {
	pbc.UnimplementedLicenseEntitlementSourceServiceServer

	unknown bool
	fail    bool
}

func (s licenseSource) GetLicenseEntitlements(
	_ context.Context,
	r *pbc.GetLicenseEntitlementsRequest,
) (*pbc.GetLicenseEntitlementsResponse, error) {
	if r.GetPublisher() != "Vendor" || r.GetProduct() != "Database" || r.GetEdition() != "Pro" {
		return nil, status.Error(codes.InvalidArgument, "filters")
	}
	units, next := 4., "more"
	if r.GetPageToken() != "" {
		if s.fail {
			return nil, status.Error(codes.Unavailable, "offline")
		}
		units, next = 0, ""
	}
	available := &units
	if s.unknown && next != "" {
		available = nil
	}
	return &pbc.GetLicenseEntitlementsResponse{
		TotalCount:    2,
		NextPageToken: next,
		Entitlements: []*pbc.LicenseEntitlement{
			{
				Publisher:   "vendor",
				Product:     "Database",
				Edition:     "Pro",
				Metric:      pbc.LicenseMetric_LICENSE_METRIC_CORE,
				Owned:       4,
				Available:   available,
				AgreementId: "private" + next,
			},
		},
	}, nil
}

func TestLicenseOverview(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, golden          string
		source, fail, unknown bool
	}{
		{"pricing", "pricing", false, false, false},
		{"both", "both", true, false, false},
		{"failed page", "pricing", true, true, false},
		{"unknown agreement", "pricing", true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			conn := startEngineTestGRPC(
				t,
				func(s *grpc.Server) { pbc.RegisterCostSourceServiceServer(s, licensePricer{}) },
			)
			clients := []*pluginhost.Client{{Name: "pricer", API: proto.NewCostSourceClient(conn)}}
			if tc.source {
				source := startEngineTestGRPC(t, func(s *grpc.Server) {
					pbc.RegisterLicenseEntitlementSourceServiceServer(
						s,
						licenseSource{fail: tc.fail, unknown: tc.unknown},
					)
				})
				clients = append(
					clients,
					&pluginhost.Client{
						Name:     "inventory",
						Conn:     source,
						Metadata: &proto.PluginMetadata{Capabilities: []string{"license_entitlements"}},
					},
				)
			}
			eng := New(clients, nil)
			rows := []OverviewRow{{URN: "urn::vm", Type: "aws:ec2/instance:Instance", Status: StatusActive}}
			ctx := t.Context()
			require.Nil(
				t,
				enrichProjectedCost(
					ctx,
					&rows[0],
					eng,
					ResourceDescriptor{ID: "vm", Type: "aws:ec2/instance:Instance", Provider: "aws"},
				),
			)
			eng.LoadLicenseAvailability(ctx, rows)
			result := ComputeOverviewResult(rows, 1)
			want, err := os.ReadFile("testdata/licenses/" + tc.golden + ".golden")
			require.NoError(t, err)
			var table bytes.Buffer
			require.NoError(t, RenderOverviewAsTable(&table, result, StackContext{StackName: "dev", TotalResources: 1}))
			lines := strings.Split(table.String(), "\n")
			for i, line := range lines {
				lines[i] = strings.TrimRight(line, " ")
			}
			assert.Equal(t, string(want), strings.Join(lines, "\n"))
			output, err := BuildOverviewJSONOutput(ctx, result, StackContext{}, nil)
			require.NoError(t, err)
			data, err := json.Marshal(output)
			require.NoError(t, err)
			assert.NotContains(t, string(data), "private")
			assert.Equal(t, tc.golden == "both", strings.Contains(string(data), `"available":`))
			assert.InDelta(t, 100, result.Summary.TotalProjected, 0.001)
		})
	}
}

func TestRepricedLicenseDropsAvailability(t *testing.T) {
	t.Parallel()
	row := OverviewRow{URN: "urn::vm", AvailableLicenses: []LicenseAvailability{{Source: "old", Units: 5}}}
	conn := startEngineTestGRPC(t, func(s *grpc.Server) { pbc.RegisterCostSourceServiceServer(s, licensePricer{}) })
	eng := New([]*pluginhost.Client{{Name: "pricer", API: proto.NewCostSourceClient(conn)}}, nil)
	require.Nil(
		t,
		enrichProjectedCost(
			t.Context(),
			&row,
			eng,
			ResourceDescriptor{ID: "vm", Type: "aws:ec2/instance:Instance", Provider: "aws"},
		),
	)
	require.NotNil(t, row.ProjectedCost.License)
	assert.Empty(t, row.AvailableLicenses)
}

func TestLicenseGroups(t *testing.T) {
	t.Parallel()
	price := func(edition string) *ProjectedCostData {
		return &ProjectedCostData{
			Currency: "USD",
			License:  &proto.IncludedLicense{Publisher: "Vendor", Product: "Database", Edition: edition},
		}
	}
	rows := []OverviewRow{
		{URN: "a", ProjectedCost: price("Pro")},
		{URN: "b", ProjectedCost: price("pro")},
		{URN: "c", ProjectedCost: price("")},
		{URN: "d", Status: StatusDeleting, ProjectedCost: price("Pro")},
	}
	groups := ComputeOverviewResult(rows, 1).Licenses
	require.Len(t, groups, 2)
	assert.Len(t, groups[0].Resources, 2)
	assert.Len(t, groups[1].Resources, 1)
	assert.False(
		t,
		matchesLicense(
			&pbc.LicenseEntitlement{
				Publisher: "Vendor",
				Product:   "Database",
				Edition:   "Pro",
				Metric:    pbc.LicenseMetric_LICENSE_METRIC_CORE,
			},
			rows[2].ProjectedCost.License,
		),
	)
	assert.Empty(t, ComputeOverviewResult(nil, 1).Licenses)
}

func TestBilledLicenseComparison(t *testing.T) {
	t.Parallel()
	row := OverviewRow{
		URN:           "billed",
		ProjectedCost: &ProjectedCostData{Basis: basisBilled, MonthlyCost: 73, Currency: "USD"},
		listProjected: &ProjectedCostData{
			Currency:    "USD",
			MonthlyCost: 100,
			Breakdown:   map[string]float64{"license": 35},
			License:     &proto.IncludedLicense{Publisher: "Vendor", Product: "Database"},
		},
	}
	result := ComputeOverviewResult([]OverviewRow{row}, 1)
	require.Len(t, result.Licenses, 1)
	assert.Contains(t, FormatLicenses(result.Licenses), "list price")
	assert.InDelta(t, 73, result.Summary.TotalProjected, 0.001)

	row.listProjected.Breakdown = nil
	groups := ComputeOverviewResult([]OverviewRow{row}, 1).Licenses
	require.Len(t, groups, 1)
	require.Len(t, groups[0].Resources, 1)
	assert.Empty(t, groups[0].Resources[0].Display)
	assert.NotContains(t, row.LicenseDisplay(), "list price")
}

func TestPreviewLicenseIdentity(t *testing.T) {
	t.Parallel()
	price := func(product string) *ProjectedCostData {
		return &ProjectedCostData{
			Currency: "USD",
			License:  &proto.IncludedLicense{Publisher: "Vendor", Product: product},
		}
	}
	prior := []OverviewRow{
		{
			URN:               "a",
			ProjectedCost:     price("DB"),
			AvailableLicenses: []LicenseAvailability{{Source: "inventory", Units: 4}},
		},
	}
	rows := []OverviewRow{{URN: "a", ProjectedCost: price("Other")}, {URN: "b", ProjectedCost: price("db")}}
	New(nil, nil).LoadPreviewLicenses(t.Context(), rows, prior)
	assert.Empty(t, rows[0].AvailableLicenses)
	assert.Equal(t, prior[0].AvailableLicenses, rows[1].AvailableLicenses)
}

// licenseDeadlineConn stalls the first product on one source in virtual time.
type licenseDeadlineConn struct {
	grpc.ClientConnInterface

	slow bool
}

func (c licenseDeadlineConn) Invoke(ctx context.Context, _ string, args, reply any, _ ...grpc.CallOption) error {
	req := args.(*pbc.GetLicenseEntitlementsRequest)
	if c.slow && req.GetProduct() == "DB" {
		<-ctx.Done()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	units := 4.
	resp := reply.(*pbc.GetLicenseEntitlementsResponse)
	resp.TotalCount = 1
	resp.Entitlements = []*pbc.LicenseEntitlement{
		{
			Publisher: req.GetPublisher(),
			Product:   req.GetProduct(),
			Metric:    pbc.LicenseMetric_LICENSE_METRIC_CORE,
			Owned:     units,
			Available: &units,
		},
	}
	return nil
}

func TestLicenseDeadlinesPerProductAndSource(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		client := func(name string, slow bool) *pluginhost.Client {
			return &pluginhost.Client{
				Name:     name,
				Conn:     licenseDeadlineConn{slow: slow},
				Metadata: &proto.PluginMetadata{Capabilities: []string{pluginhost.CapabilityLicenseEntitlements}},
			}
		}
		eng := New([]*pluginhost.Client{client("slow", true), client("healthy", false)}, nil)
		row := func(product string) OverviewRow {
			return OverviewRow{
				ProjectedCost: &ProjectedCostData{
					License: &proto.IncludedLicense{Publisher: "Vendor", Product: product},
				},
			}
		}
		rows := []OverviewRow{row("DB"), row("OS")}
		eng.LoadLicenseAvailability(t.Context(), rows)
		assert.Len(t, rows[1].AvailableLicenses, 2)
		require.Len(t, rows[0].AvailableLicenses, 1)
		assert.Equal(t, "healthy", rows[0].AvailableLicenses[0].Source)
	})
}
