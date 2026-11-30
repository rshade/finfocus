package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func coverageRow(urn string, status ResourceStatus, actual, projected *float64) OverviewRow {
	row := OverviewRow{URN: urn, Type: "aws:ec2/instance:Instance", Status: status}
	if actual != nil {
		row.ActualCost = &ActualCostData{MTDCost: *actual, Currency: "USD"}
	}
	if projected != nil {
		row.ProjectedCost = &ProjectedCostData{MonthlyCost: *projected, Currency: "USD"}
	}
	return row
}

func amount(v float64) *float64 { return &v }

func TestOverviewTotalsCoverage(t *testing.T) {
	t.Parallel()

	unpricedProvider := OverviewRow{URN: "urn:p", Type: "pulumi:providers:aws", Status: StatusActive}
	errRow := coverageRow("urn:err", StatusActive, amount(4), amount(8))
	errRow.Error = &OverviewRowError{URN: "urn:err", ErrorType: ErrorTypeNetwork, Message: "timeout"}
	liveChild := coverageRow("urn:live", StatusActive, nil, nil)
	liveChild.ExpansionSource = ExpansionSourceLive
	pricedLiveChild := coverageRow("urn:live-priced", StatusActive, nil, amount(120))
	pricedLiveChild.ExpansionSource = ExpansionSourceLive

	tests := []struct {
		name      string
		rows      []OverviewRow
		actual    TotalCoverage
		projected TotalCoverage
		display   OverviewTotalsDisplay
	}{
		{
			name: "nothing priced is unavailable, not free",
			rows: []OverviewRow{
				coverageRow("urn:a", StatusActive, nil, nil),
				coverageRow("urn:b", StatusActive, nil, nil),
				unpricedProvider,
			},
			actual:    TotalCoverage{Unpriced: 2},
			projected: TotalCoverage{Unpriced: 2},
			display: OverviewTotalsDisplay{
				Actual: "n/a", Projected: "n/a", Delta: "n/a", Savings: "n/a",
				Notes: []string{noPriceNote},
			},
		},
		{
			name: "resources priced at zero stay free",
			rows: []OverviewRow{
				coverageRow("urn:a", StatusActive, amount(0), amount(0)),
				unpricedProvider,
				liveChild,
			},
			actual:    TotalCoverage{Priced: 1},
			projected: TotalCoverage{Priced: 1},
			display:   OverviewTotalsDisplay{Actual: "$0.00", Projected: "$0.00", Delta: "$0.00", Savings: "$0.00"},
		},
		{
			name: "partial totals say how many resources they cover",
			rows: []OverviewRow{
				coverageRow("urn:a", StatusActive, amount(10), amount(20)),
				coverageRow("urn:b", StatusActive, nil, nil),
				errRow,
			},
			actual:    TotalCoverage{Priced: 1, Unpriced: 2},
			projected: TotalCoverage{Priced: 1, Unpriced: 2},
			display: OverviewTotalsDisplay{
				Actual: "$10.00", Projected: "$20.00", Delta: "$0.00", Savings: "$0.00",
				Notes: []string{"Actual MTD: 1 of 3 resources priced", "Projected: 1 of 3 resources priced"},
			},
		},
		{
			name: "creating has no actual and deleting has no projected",
			rows: []OverviewRow{
				coverageRow("urn:new", StatusCreating, nil, amount(30)),
				coverageRow("urn:old", StatusDeleting, amount(5), nil),
			},
			actual:    TotalCoverage{Priced: 1},
			projected: TotalCoverage{Priced: 1},
			display: OverviewTotalsDisplay{
				Actual: "$5.00", Projected: "$30.00", Delta: "+$20.00", Savings: "$0.00",
			},
		},
		{
			name: "a priced status without that basis counts as priced",
			rows: []OverviewRow{
				coverageRow("urn:old", StatusDeleting, nil, amount(30)),
				coverageRow("urn:a", StatusActive, nil, nil),
			},
			actual:    TotalCoverage{Unpriced: 2},
			projected: TotalCoverage{Priced: 1, Unpriced: 1},
			display: OverviewTotalsDisplay{
				Actual: "n/a", Projected: "$30.00", Delta: "$0.00", Savings: "$0.00",
				Notes: []string{"Actual MTD: 0 of 2 resources priced", "Projected: 1 of 2 resources priced"},
			},
		},
		{
			name: "priced live children are left out but are not no price",
			rows: []OverviewRow{
				coverageRow("urn:node", StatusActive, nil, nil),
				pricedLiveChild,
			},
			actual:    TotalCoverage{Unpriced: 1},
			projected: TotalCoverage{Unpriced: 1},
			display: OverviewTotalsDisplay{
				Actual: "n/a", Projected: "n/a", Delta: "n/a", Savings: "n/a",
				Notes: []string{"Actual MTD: 0 of 1 resource priced", "Projected: 0 of 1 resource priced"},
			},
		},
		{
			name: "create-only and unpriced keeps a true zero actual",
			rows: []OverviewRow{
				coverageRow("urn:new-a", StatusCreating, nil, nil),
				coverageRow("urn:new-b", StatusCreating, nil, nil),
			},
			projected: TotalCoverage{Unpriced: 2},
			display: OverviewTotalsDisplay{
				Actual: "$0.00", Projected: "n/a", Delta: "n/a", Savings: "n/a",
				Notes: []string{"Projected: 0 of 2 resources priced"},
			},
		},
		{
			name: "one basis unpriced is unavailable on its own",
			rows: []OverviewRow{
				coverageRow("urn:a", StatusActive, nil, amount(20)),
				coverageRow("urn:b", StatusActive, nil, amount(5)),
			},
			actual:    TotalCoverage{Unpriced: 2},
			projected: TotalCoverage{Priced: 2},
			display: OverviewTotalsDisplay{
				Actual: "n/a", Projected: "$25.00", Delta: "$0.00", Savings: "$0.00",
				Notes: []string{"Actual MTD: 0 of 2 resources priced"},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			summary := ComputeOverviewResult(tc.rows, 15).Summary
			assert.Equal(t, tc.actual, summary.ActualCoverage)
			assert.Equal(t, tc.projected, summary.ProjectedCoverage)
			assert.Equal(t, tc.display, summary.Display())
		})
	}
}

func TestOverviewTotalsUnavailableRenderers(t *testing.T) {
	t.Parallel()

	rows := []OverviewRow{
		coverageRow("urn:a", StatusActive, nil, nil),
		coverageRow("urn:b", StatusCreating, nil, nil),
	}
	result := ComputeOverviewResult(rows, 15)

	var table bytes.Buffer
	require.NoError(t, RenderOverviewAsTable(&table, result, StackContext{StackName: "dev", TotalResources: 2}))
	assert.NotContains(t, table.String(), "$0.00")
	assert.Regexp(t, `SUMMARY\s+dev\s+2 resources\s+n/a\s+n/a\s+n/a`, table.String())
	assert.Contains(t, table.String(), noPriceNote)

	var out bytes.Buffer
	require.NoError(t, RenderOverviewAsJSON(context.Background(), &out, result, StackContext{StackName: "dev"}, nil))
	var doc struct {
		Summary struct {
			TotalActualMTD    float64        `json:"totalActualMTD"`
			ProjectedMonthly  float64        `json:"projectedMonthly"`
			ActualCoverage    map[string]int `json:"actualCoverage"`
			ProjectedCoverage map[string]int `json:"projectedCoverage"`
			Display           struct {
				Projected string   `json:"projected"`
				Actual    string   `json:"actual"`
				Delta     string   `json:"delta"`
				Notes     []string `json:"notes"`
			} `json:"display"`
		} `json:"summary"`
	}
	require.NoError(t, json.Unmarshal(out.Bytes(), &doc))
	assert.Zero(t, doc.Summary.TotalActualMTD)
	assert.Zero(t, doc.Summary.ProjectedMonthly)
	assert.Equal(t, map[string]int{"priced": 0, "unpriced": 1}, doc.Summary.ActualCoverage)
	assert.Equal(t, map[string]int{"priced": 0, "unpriced": 2}, doc.Summary.ProjectedCoverage)
	assert.Equal(t, "n/a", doc.Summary.Display.Projected)
	assert.Equal(t, "n/a", doc.Summary.Display.Actual)
	assert.Equal(t, "n/a", doc.Summary.Display.Delta)
	assert.Equal(t, []string{noPriceNote}, doc.Summary.Display.Notes)
}

func TestOverviewTotalsPartialTableNote(t *testing.T) {
	t.Parallel()

	rows := []OverviewRow{
		coverageRow("urn:a", StatusActive, amount(10), amount(20)),
		coverageRow("urn:b", StatusActive, nil, nil),
	}
	var table bytes.Buffer
	require.NoError(t, RenderOverviewAsTable(&table, ComputeOverviewResult(rows, 15), StackContext{StackName: "dev"}))
	assert.Contains(t, table.String(), "$20.00 USD")
	assert.Contains(t, table.String(), "Actual MTD: 1 of 2 resources priced")
	assert.Contains(t, table.String(), "Projected: 1 of 2 resources priced")
}
