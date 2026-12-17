package engine

import (
	"bytes"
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
