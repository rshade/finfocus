package support

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

func TestLifecyclePricesAndPresence(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	price := 0.0
	higher := 20.0
	l := FromProto(
		&pbc.SupportLifecycle{CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, Phases: []*pbc.SupportPhaseWindow{
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: timestamppb.New(start), MonthlyCost: &price},
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: timestamppb.New(start), MonthlyCost: &higher},
			{Phase: pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE, Start: timestamppb.New(start.AddDate(0, 1, 0))},
		}},
	)
	require.NotNil(t, l)
	changes := l.Changes("db", start.Add(-time.Hour), start.AddDate(0, 1, 0))
	require.Len(t, changes, 2)
	require.NotNil(t, changes[0].Delta)
	assert.InDelta(t, 20.0, *changes[0].Delta, 1e-9)
	assert.Nil(t, changes[1].Delta)
	assert.Contains(t, l.Display(start.Add(-time.Hour), "EUR"), "2026-12-15")
	encoded, err := json.Marshal(l)
	require.NoError(t, err)
	assert.Contains(t, string(encoded), `"monthlyCost":0`)
	var restored Lifecycle
	require.NoError(t, json.Unmarshal(encoded, &restored))
	assert.Equal(t, changes, restored.Changes("db", start.Add(-time.Hour), start.AddDate(0, 1, 0)))
	assert.Nil(t, FromProto(nil))
}

func TestSummaryBoundariesAndUnknownPrices(t *testing.T) {
	t.Parallel()
	at := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	until := at.AddDate(0, 0, 90)
	free, paid := 0.0, 12.5
	first := &pbc.SupportPhaseWindow{
		Phase:       pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
		End:         timestamppb.New(until),
		MonthlyCost: &free,
	}
	w := &pbc.SupportPhaseWindow{
		Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
		Start:       timestamppb.New(until),
		MonthlyCost: &paid,
	}
	l := FromProto(&pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{first, w}})
	require.NotNil(t, l)
	var summary Summary
	summary.Add(l, "EUR", at.Add(-time.Second))
	summary.Add(l, "EUR", until)
	summary.Add(nil, "USD", at)
	assert.Empty(t, summary.Notes())
	summary.Add(l, "EUR", at)
	summary.Add(l, "USD", at)
	assert.Equal(
		t,
		[]string{
			"1 resource enters extended within 90 days: +12.50 EUR/month",
			"1 resource enters extended within 90 days: +12.50 USD/month",
		},
		summary.Notes(),
	)
	// Neither a temporal gap nor a completely undated previous window provides a known price immediately before the change.
	for _, end := range []*timestamppb.Timestamp{nil, timestamppb.New(until.Add(-time.Second))} {
		prior := &pbc.SupportPhaseWindow{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: end, MonthlyCost: &free}
		gapped := FromProto(&pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{prior, w}})
		c := gapped.Changes("db", at, until)
		require.Len(t, c, 1)
		assert.Nil(t, c[0].Delta)
		summary.Add(gapped, "EUR", at)
		summary.Add(gapped, "GBP", at)
	}
	assert.Contains(
		t,
		summary.Notes(),
		"3 resources enter extended within 90 days: +12.50 EUR/month (2 with unknown price change)",
	)
	assert.Contains(t, summary.Notes(), "2 resources enter extended within 90 days: GBP (2 with unknown price change)")
	assert.Nil(t, FromProto(&pbc.SupportLifecycle{Version: "hint with no product"}))
	var record Lifecycle
	require.Error(t, json.Unmarshal([]byte(`{"currentPhase":"INVALID"}`), &record))
	require.Error(t, json.Unmarshal([]byte(`{"version":"only"}`), &record))
}

func TestLifecycleDisplayUsesReportedPhaseAndCalendar(t *testing.T) {
	t.Parallel()
	at := time.Date(2030, 2, 1, 0, 0, 0, 0, time.UTC)
	start := timestamppb.New(at.AddDate(0, -1, 0))
	extended := &pbc.SupportPhaseWindow{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: start}
	cases := []struct {
		name   string
		record *pbc.SupportLifecycle
		want   string
	}{
		{"absent", nil, ""},
		{"phase unknown", &pbc.SupportLifecycle{Product: "fixture-db"}, "phase unknown"},
		{"derive from dates", &pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{extended}}, "extended"},
		{
			"report past support end",
			&pbc.SupportLifecycle{
				CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
				Phases:       []*pbc.SupportPhaseWindow{extended},
			},
			"standard (past support end)",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			l := FromProto(tc.record)
			assert.Equal(t, tc.want, l.Display(at, "USD"))
			assert.Empty(t, l.Changes("db", at, at.AddDate(0, 1, 0)))
		})
	}
}
