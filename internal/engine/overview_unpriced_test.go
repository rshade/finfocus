package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

func declinedRow(typ string, declines ...string) OverviewRow {
	row := OverviewRow{URN: "urn:" + typ, Type: typ, Status: StatusActive}
	for _, decline := range declines {
		row.Unpriced = append(row.Unpriced, "Declined by "+decline)
	}
	return row
}

func TestOverviewTotalsDisplayNamesDeclines(t *testing.T) {
	t.Parallel()

	const lead = "No installed plugin could price any resource, so the totals are unavailable. "
	tests := []struct {
		name string
		rows []OverviewRow
		want string
	}{
		{
			name: "one reason",
			rows: []OverviewRow{declinedRow("aws:a:A", "aws-public: not\nsupported")},
			want: lead + "aws:a:A was declined by aws-public: not supported",
		},
		{
			name: "distinct reasons are counted once each",
			rows: []OverviewRow{
				declinedRow("aws:a:A", "aws-public: no a"),
				declinedRow("aws:a:A", "aws-public: no a"),
				declinedRow("aws:b:B", "aws-public: no b"),
			},
			want: lead + "aws:a:A was declined by aws-public: no a (first of 2 distinct reasons)",
		},
		{
			name: "no plugin was asked",
			rows: []OverviewRow{declinedRow("aws:a:A")},
			want: noPriceNote,
		},
		{
			name: "one unpriced row without a decline keeps the install advice",
			rows: []OverviewRow{declinedRow("aws:a:A", "aws-public: no a"), declinedRow("gcp:b:B")},
			want: noPriceNote,
		},
		{
			name: "provider bookkeeping rows are ignored",
			rows: []OverviewRow{
				declinedRow("pulumi:providers:aws"),
				declinedRow("aws:a:A", "aws-public: no a"),
			},
			want: lead + "aws:a:A was declined by aws-public: no a",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			totals := summarizeOverviewRows(tt.rows)
			assert.Equal(t, []string{tt.want}, totals.Display().Notes)
		})
	}
}

func TestEnrichProjectedCostRecordsDeclines(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		errs       []ErrorDetail
		wantFailed bool
		want       []string
	}{
		{name: "declined", want: []string{"Declined by aws-public: no a"}},
		{
			name:       "a plugin failure is not a decline",
			errs:       []ErrorDetail{{Error: context.DeadlineExceeded}},
			wantFailed: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			eng := &Engine{}
			placeholder := eng.projectedFallbackResult(context.Background(),
				ResourceDescriptor{Type: "aws:a:A", ID: "urn:a"}, nil,
				[]pluginDecline{{plugin: "aws-public", reason: "no a"}}, tt.errs)
			mock := &mockEnricher{projectedResult: &CostResultWithErrors{
				Results: []CostResult{placeholder},
				Errors:  tt.errs,
			}}
			row := OverviewRow{URN: "urn:a", Type: "aws:a:A"}

			require.Nil(t, enrichProjectedCost(context.Background(), &row, mock, ResourceDescriptor{}))

			assert.Equal(t, tt.wantFailed, row.ProjectedPricingFailed)
			assert.Equal(t, tt.want, row.Unpriced)
		})
	}
}

func TestOverviewJSONCarriesUnpricedOutsideErrors(t *testing.T) {
	t.Parallel()

	result := ComputeOverviewResult([]OverviewRow{declinedRow("aws:a:A", "aws-public: no a")}, 10)

	output, err := BuildOverviewJSONOutput(context.Background(), result, StackContext{}, nil)
	require.NoError(t, err)
	var ndjson bytes.Buffer
	require.NoError(t, RenderOverviewAsNDJSON(&ndjson, result))

	assert.Equal(t, []string{"Declined by aws-public: no a"}, output.Resources[0].Unpriced)
	assert.Empty(t, output.Errors)
	assert.Contains(t, ndjson.String(), `"unpriced":["Declined by aws-public: no a"]`)
}

func TestUnpricedResourcesMatchProjectedCoverage(t *testing.T) {
	t.Parallel()

	priced := declinedRow("aws:p:P")
	priced.ProjectedCost = &ProjectedCostData{MonthlyCost: 1, Currency: "USD"}
	deleting := declinedRow("aws:d:D")
	deleting.Status = StatusDeleting
	failed := declinedRow("aws:f:F")
	failed.ProjectedError = &OverviewRowError{Message: "boom\nagain"}
	outage := declinedRow("aws:o:O")
	outage.ProjectedPricingFailed = true
	rows := []OverviewRow{
		priced, deleting, declinedRow("pulumi:providers:aws"),
		declinedRow("aws:a:A", "aws-public: no a"), failed, outage, declinedRow("aws:n:N"),
	}

	list := UnpricedResources(rows)
	totals := summarizeOverviewRows(rows)

	reasons := make([][]string, len(list))
	for i := range list {
		reasons[i] = list[i].Reasons
	}
	assert.Equal(t, [][]string{
		{"Declined by aws-public: no a"},
		{"Price lookup failed: boom again"},
		{"A pricing plugin call failed."},
		{"No installed plugin returned a price."},
	}, reasons)
	assert.Len(t, list, totals.ProjectedCoverage.Unpriced)
	assert.Equal(t, "1 of 5 resources priced, see unpriced", totals.UnpricedLink())
}

func TestRenderOverviewUnpriced(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	require.NoError(t, RenderOverviewUnpriced(&out,
		ComputeOverviewResult([]OverviewRow{declinedRow("aws:a:A", "aws-public: no a")}, 10)))
	assert.Equal(t,
		"\n1 resource has no projected price.\n\nurn:aws:a:A (aws:a:A)\n  Declined by aws-public: no a\n",
		out.String())

	out.Reset()
	deleting := declinedRow("aws:d:D")
	deleting.Status = StatusDeleting
	require.NoError(t, RenderOverviewUnpriced(&out, ComputeOverviewResult([]OverviewRow{deleting}, 10)))
	assert.Equal(t, "\nNo unpriced resources.\n", out.String())
}

func TestUnpricedFailureNamesPluginAndKeepsDetailOffTheWire(t *testing.T) {
	t.Parallel()

	rpcErr := status.Error(codes.Unavailable, "dial /home/me/.finfocus/plugin.sock: token=hunter2")
	errs := []ErrorDetail{{
		PluginName: "aws-ce",
		Error:      fmt.Errorf("plugin call failed: %w", pluginStatusError(rpcErr)),
	}}
	eng := &Engine{}
	placeholder := eng.projectedFallbackResult(context.Background(),
		ResourceDescriptor{Type: "aws:a:A", ID: "urn:a"}, nil,
		[]pluginDecline{{plugin: "aws-public", reason: "no a"}}, errs)
	mock := &mockEnricher{projectedResult: &CostResultWithErrors{Results: []CostResult{placeholder}, Errors: errs}}
	row := OverviewRow{URN: "urn:a", Type: "aws:a:A", Status: StatusActive}

	require.Nil(t, enrichProjectedCost(context.Background(), &row, mock, ResourceDescriptor{}))

	list := UnpricedResources([]OverviewRow{row})
	require.Len(t, list, 1)
	assert.Equal(t, []string{
		"A pricing plugin call failed: aws-ce: Unavailable",
		"Declined by aws-public: no a",
	}, list[0].Reasons)
	wire, err := json.Marshal(struct {
		Row  OverviewRow        `json:"row"`
		List []UnpricedResource `json:"list"`
	}{row, list})
	require.NoError(t, err)
	assert.NotContains(t, string(wire), "hunter2")
	assert.NotContains(t, string(wire), "/home/me")

	var out bytes.Buffer
	require.NoError(t, RenderOverviewUnpriced(&out, ComputeOverviewResult([]OverviewRow{row}, 10)))
	assert.Contains(t, out.String(), "A pricing plugin call failed: aws-ce: Unavailable: dial /home/me")
	assert.Contains(t, out.String(), "Declined by aws-public: no a")
}

func TestUnpricedIsSetOnlyOnRowsCoverageCounts(t *testing.T) {
	t.Parallel()

	placeholder := (&Engine{}).projectedFallbackResult(context.Background(),
		ResourceDescriptor{Type: "aws:a:A", ID: "urn:a"}, nil,
		[]pluginDecline{{plugin: "aws-public", reason: "no a"}}, nil)
	mock := &mockEnricher{projectedResult: &CostResultWithErrors{Results: []CostResult{placeholder}}}
	tests := []struct {
		name string
		row  OverviewRow
		want int
	}{
		{name: "active", row: OverviewRow{Type: "aws:a:A", Status: StatusActive}, want: 1},
		{name: "deleting", row: OverviewRow{Type: "aws:a:A", Status: StatusDeleting}},
		{name: "bookkeeping", row: OverviewRow{Type: "pulumi:providers:aws", Status: StatusActive}},
		{name: "live child", row: OverviewRow{Type: "aws:a:A", ExpansionSource: ExpansionSourceLive}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			row := tt.row
			row.URN = "urn:a"
			require.Nil(t, enrichProjectedCost(context.Background(), &row, mock, ResourceDescriptor{}))
			require.Nil(t, enrichProjectedCost(context.Background(), &row, mock, ResourceDescriptor{}))
			assert.Len(t, row.Unpriced, tt.want)
		})
	}
}

func TestPluginFailureNamesTimeoutsWithoutAGRPCStatus(t *testing.T) {
	t.Parallel()

	for want, err := range map[string]error{
		"DeadlineExceeded": context.DeadlineExceeded,
		"Canceled":         context.Canceled,
		"":                 errors.New("broken"),
	} {
		failure := pluginFailure(
			[]ErrorDetail{{PluginName: "aws-ce", Error: fmt.Errorf("plugin call failed: %w", err)}},
		)
		require.NotNil(t, failure)
		assert.Equal(t, want, failure.Code, err.Error())
	}
}

func TestCarbonFailureIsNotAPricingFailure(t *testing.T) {
	t.Parallel()

	carbon := &carbonTestAPI{query: func(context.Context) (*proto.GetProjectedCostResponse, error) {
		return nil, status.Error(codes.Unavailable, "offline")
	}}
	price := &carbonTestAPI{decline: "no a"}
	eng := New(
		[]*pluginhost.Client{carbonTestClient("money", price), carbonTestClient("carbon", carbon, "carbon")},
		nil,
	)
	row := OverviewRow{URN: "urn:a", Type: "aws:ec2/instance:Instance", Status: StatusActive}

	require.Nil(t, enrichProjectedCost(context.Background(), &row, eng, carbonTestResource()))

	require.Positive(t, carbon.calls.Load(), "carbon must have been asked and failed")
	assert.False(t, row.ProjectedPricingFailed)
	assert.Equal(t, []string{"Declined by money: no a"}, row.Unpriced)
}

func TestUnpricedLinesStayOnOneLineEach(t *testing.T) {
	t.Parallel()

	want := []string{"A pricing plugin call failed: aws-ce: boom", "kubernetes: unsupported region"}
	failed := OverviewRow{
		PricingFailure:  &PluginFailure{Plugin: "aws-ce", Error: "boom"},
		FailureDeclines: []string{"kubernetes: unsupported\nregion"},
	}
	assert.Equal(t, want, failed.UnpricedLines(true))
	assert.Equal(t, "kubernetes: unsupported\nregion", failed.FailureDeclines[0], "row state is unchanged")

	declined := OverviewRow{Unpriced: []string{"kubernetes: unsupported\nregion"}}
	assert.Equal(t, want[1:], declined.UnpricedLines(true))
}

func TestPluginFailureKeepsAnExplicitUnknownCode(t *testing.T) {
	t.Parallel()

	err := fmt.Errorf("plugin call failed: %w", status.Error(codes.Unknown, "backend failed"))
	failure := pluginFailure([]ErrorDetail{{PluginName: "aws-ce", Error: err}})

	require.NotNil(t, failure)
	assert.Equal(t, "Unknown", failure.Code)
}
