package engine

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/support"
)

func TestSupportTablesUseDisplayedAfterCosts(t *testing.T) {
	t.Parallel()
	standard, premium := 10.0, 40.0
	start := timestamppb.New(time.Now().UTC().AddDate(0, 0, 14))
	calendar := support.FromProto(
		&pbc.SupportLifecycle{CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, Phases: []*pbc.SupportPhaseWindow{
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: start, MonthlyCost: &standard},
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: start, MonthlyCost: &premium},
		}},
	)
	require.NotNil(t, calendar)
	priced := &CostResult{
		ResourceID:       "db",
		ResourceType:     "fixture:DB",
		Currency:         "GBP",
		Monthly:          standard,
		SupportLifecycle: calendar,
	}
	plain := &CostResult{ResourceID: "db", ResourceType: "fixture:DB", Currency: "GBP", Monthly: standard}
	diff := DiffResult{
		IncludeStack: true,
		Summary:      DiffSummary{StackComplete: true, Currency: "GBP"},
		Entries:      []DiffEntry{{ResourceID: "db", After: priced, stackAfter: plain, Currency: "GBP"}},
	}
	var table bytes.Buffer
	require.NoError(t, RenderProjectedDiff(&table, OutputTable, &diff, false))
	assert.Contains(t, table.String(), "SUPPORT")
	assert.Contains(t, table.String(), "1 resource enters extended within 90 days: +30.00 GBP/month")
	assert.Contains(t, table.String(), start.AsTime().Format(time.DateOnly))
	diff.Entries[0].After, diff.Entries[0].stackAfter = plain, priced
	table.Reset()
	require.NoError(t, RenderProjectedDiff(&table, OutputTable, &diff, false))
	assert.NotContains(t, table.String(), "SUPPORT")
	diff.EmptyPlan = true
	diff.Entries = nil
	diff.StackUnchanged = []DiffEntry{{ResourceID: "db", After: priced}}
	table.Reset()
	require.NoError(t, RenderProjectedDiff(&table, OutputTable, &diff, false))
	assert.Contains(t, table.String(), "1 resource enters extended within 90 days")

	table.Reset()
	rows := []OverviewRow{
		{
			URN:           "db",
			Type:          "fixture:DB",
			ProjectedCost: &ProjectedCostData{Currency: "GBP", SupportLifecycle: calendar, MonthlyCost: standard},
		},
	}
	overview := ComputeOverviewResult(rows, 1)
	require.NoError(t, RenderOverviewAsTable(&table, overview, StackContext{}))
	assert.Contains(t, table.String(), "SUPPORT")
	assert.Contains(t, table.String(), "1 resource enters extended within 90 days: +30.00 GBP/month")
}

func TestSupportTableCurrencyMatchesProjectedRow(t *testing.T) {
	t.Parallel()
	future := timestamppb.New(time.Now().UTC().AddDate(0, 0, 1))
	low, high := 1.0, 3.0
	record := support.FromProto(&pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{
		{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: future, MonthlyCost: &low},
		{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: future, MonthlyCost: &high},
	}})
	require.NotNil(t, record)
	unit := CostResult{SupportLifecycle: record}
	for _, currency := range []string{"USD", "CAD"} {
		t.Run(currency, func(t *testing.T) {
			t.Parallel()
			diff := DiffResult{Entries: []DiffEntry{{After: &unit, Currency: currency}}}
			var out bytes.Buffer
			require.NoError(t, RenderProjectedDiff(&out, OutputTable, &diff, false))
			assert.Contains(t, out.String(), "(+2.00 "+currency+"/month)")
			assert.Contains(t, out.String(), "1 resource enters extended within 90 days: +2.00 "+currency+"/month")
		})
	}
	var out bytes.Buffer
	require.NoError(
		t,
		RenderResults(&out, OutputTable, []CostResult{unit, {Currency: "USD", SupportLifecycle: record}}),
	)
	assert.Contains(t, out.String(), "(+2.00 USD/month)")
	assert.Contains(t, out.String(), "2 resources enter extended within 90 days: +4.00 USD/month")
}

// upcomingDate is a whole-day instant inside the 90-day footer window. February 29
// is moved forward so a two-year step stays on the same month and day.
func upcomingDate(days int) time.Time {
	at := time.Now().UTC()
	day := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, days)
	if day.Month() == time.February && day.Day() == 29 {
		day = day.AddDate(0, 0, 1)
	}
	return day
}

func supportFooterLines(table string) []string {
	var lines []string
	for line := range strings.SplitSeq(table, "\n") {
		if strings.Contains(line, "within 90 days") {
			lines = append(lines, strings.TrimSpace(line))
		}
	}
	return lines
}

func TestSupportTableUnknownPriceOmitsCurrency(t *testing.T) {
	t.Parallel()
	start := timestamppb.New(upcomingDate(14))
	price := 10.0
	calendar := support.FromProto(&pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{
		{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: start, MonthlyCost: &price},
		{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: start},
	}})
	require.NotNil(t, calendar)
	row := CostResult{
		ResourceID:       "db",
		ResourceType:     "fixture:DB",
		Currency:         "USD",
		Monthly:          price,
		SupportLifecycle: calendar,
	}
	var out bytes.Buffer
	require.NoError(t, RenderResults(&out, OutputTable, []CostResult{row}))
	assert.Contains(t, out.String(), start.AsTime().Format(time.DateOnly)+" (price change unknown)")
	assert.Equal(t, []string{
		"1 resource enters extended within 90 days (price change unknown)",
	}, supportFooterLines(out.String()))

	out.Reset()
	require.NoError(t, RenderResults(&out, OutputTable, []CostResult{row, row}))
	assert.Equal(t, []string{
		"2 resources enter extended within 90 days (price change unknown)",
	}, supportFooterLines(out.String()))
}

func TestSupportTableYearMoveStaysSeparateFromEnteringExtended(t *testing.T) {
	t.Parallel()
	move := upcomingDate(40)
	start := move.AddDate(-2, 0, 0)
	end := move.AddDate(1, 0, 0)
	year12, year3 := 200.0, 346.0
	calendar := support.FromProto(&pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
		Phases: []*pbc.SupportPhaseWindow{
			{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
				Start:       timestamppb.New(start),
				End:         timestamppb.New(move),
				MonthlyCost: &year12,
			},
			{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
				Start:       timestamppb.New(move),
				End:         timestamppb.New(end),
				MonthlyCost: &year3,
			},
		},
	})
	require.NotNil(t, calendar)
	before, after := 0.0, 10.0
	enterAt := timestamppb.New(upcomingDate(20))
	enters := support.FromProto(&pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{
		{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: enterAt, MonthlyCost: &before},
		{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: enterAt, MonthlyCost: &after},
	}})
	require.NotNil(t, enters)

	rows := []CostResult{
		{ResourceID: "pg13", ResourceType: "fixture:DB", Currency: "USD", Monthly: year12, SupportLifecycle: calendar},
		{ResourceID: "new", ResourceType: "fixture:DB", Currency: "USD", Monthly: before, SupportLifecycle: enters},
	}
	var out bytes.Buffer
	require.NoError(t, RenderResults(&out, OutputTable, rows))
	text := out.String()
	assert.Contains(t, text, "extended years 1-2 → extended year 3, "+move.Format(time.DateOnly)+" (+146.00 USD/month)")
	assert.Equal(t, []string{
		"1 resource enters extended within 90 days: +10.00 USD/month",
		"1 resource moves to extended year 3 within 90 days: +146.00 USD/month",
	}, supportFooterLines(text))

	overviewRows := []OverviewRow{
		{
			URN:    "urn:fixture::pg13",
			Type:   "fixture:DB",
			Status: StatusActive,
			ProjectedCost: &ProjectedCostData{
				Currency: "USD", MonthlyCost: year12, SupportLifecycle: calendar,
			},
		},
		{
			URN:    "urn:fixture::new",
			Type:   "fixture:DB",
			Status: StatusActive,
			ProjectedCost: &ProjectedCostData{
				Currency: "USD", MonthlyCost: before, SupportLifecycle: enters,
			},
		},
	}
	out.Reset()
	require.NoError(t, RenderOverviewAsTable(&out, ComputeOverviewResult(overviewRows, 1), StackContext{}))
	assert.Equal(t, supportFooterLines(text), supportFooterLines(out.String()))
	assert.Contains(t, out.String(), "extended year 3, "+move.Format(time.DateOnly))
}
