package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"google.golang.org/protobuf/types/known/timestamppb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/ingest"
	"github.com/rshade/finfocus/internal/support"
	"github.com/rshade/finfocus/internal/writers"
	"github.com/rshade/finfocus/pkg/version"
)

func TestOverviewQueryParityWithCLIJSON(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../testdata/simple-plan.json")
	require.NoError(t, err)
	plan, err := ingest.ParsePulumiPlan(data)
	require.NoError(t, err)
	steps := make([]engine.PlanStep, 0, len(plan.Steps))
	for _, step := range plan.Steps {
		steps = append(
			steps,
			engine.PlanStep{URN: step.URN, Type: step.Type, Op: step.Op, ProjectedProperties: step.Inputs},
		)
	}
	rows, err := engine.MergeResourcesForOverview(context.Background(), nil, steps)
	require.NoError(t, err)
	result := engine.ComputeOverviewResult(rows, 7)
	var cli bytes.Buffer
	require.NoError(
		t,
		engine.RenderOverviewAsJSON(context.Background(), &cli, result, engine.StackContext{StackName: "fixture"}, nil),
	)
	var canonical engine.OverviewJSONOutput
	require.NoError(t, json.Unmarshal(cli.Bytes(), &canonical))
	session := NewSession(context.Background(), SessionOptions{DayOfMonth: 7})
	session.SetData(nil, rows, engine.DateRange{}, "fixture")
	session.Ready(rows)
	s := newRunningServer(t, Options{Session: session})
	page := decodeOverviewPage(t, overviewRequest(t, s, "POST", "/api/overview/query", `{"sort":"name"}`))
	require.Len(t, page.Rows, len(canonical.Resources))
	sources := make(map[string]engine.OverviewRow, len(page.Rows))
	for _, row := range page.Rows {
		sources[row.URN] = row.Source
	}
	for _, row := range canonical.Resources {
		assert.Equal(t, row.OverviewRow, sources[row.URN])
	}
	assert.InDelta(t, canonical.Summary.TotalActualMTD, page.Totals.TotalActual, 1e-9)
	assert.InDelta(t, canonical.Summary.ProjectedMonthly, page.Totals.TotalProjected, 1e-9)
	assert.InDelta(t, canonical.Summary.ProjectedDelta, page.Totals.TotalDelta, 1e-9)
	assert.InDelta(t, canonical.Summary.PotentialSavings, page.Totals.TotalSavings, 1e-9)
	assert.Equal(t, canonical.Summary.Currency, page.Totals.Currency)
	assert.Equal(t, canonical.Summary.ActualCoverage, page.Totals.ActualCoverage)
	assert.Equal(t, canonical.Summary.ProjectedCoverage, page.Totals.ProjectedCoverage)
	assert.Equal(t, canonical.Summary.Display.Actual, page.Totals.TotalActualDisplay)
	assert.Equal(t, canonical.Summary.Display.Projected, page.Totals.TotalProjectedDisplay)
	assert.Equal(t, canonical.Summary.Display.Delta, page.Totals.TotalDeltaDisplay)
	assert.Equal(t, canonical.Summary.Display.Notes, page.Totals.Notes)
}

// TestOverviewUnpricedTotalsParity pins one fixture where nothing is priced:
// the CLI table, the CLI JSON, and the web totals all say "n/a" with the
// same note instead of "$0.00".
func TestOverviewUnpricedTotalsParity(t *testing.T) {
	t.Parallel()
	rows := []engine.OverviewRow{
		{URN: "urn:a", Type: "aws:ec2/instance:Instance", Status: engine.StatusActive},
		{URN: "urn:b", Type: "aws:s3/bucket:Bucket", Status: engine.StatusCreating},
		{URN: "urn:p", Type: "pulumi:providers:aws", Status: engine.StatusActive},
	}
	result := engine.ComputeOverviewResult(rows, 7)
	stackCtx := engine.StackContext{StackName: "fixture", TotalResources: len(rows)}

	var table bytes.Buffer
	require.NoError(t, engine.RenderOverviewAsTable(&table, result, stackCtx))
	var cli bytes.Buffer
	require.NoError(t, engine.RenderOverviewAsJSON(context.Background(), &cli, result, stackCtx, nil))
	var canonical engine.OverviewJSONOutput
	require.NoError(t, json.Unmarshal(cli.Bytes(), &canonical))

	session := NewSession(context.Background(), SessionOptions{DayOfMonth: 7})
	session.SetData(nil, rows, engine.DateRange{}, "fixture")
	session.Ready(rows)
	s := newRunningServer(t, Options{Session: session})
	totals := decodeOverviewPage(t, overviewRequest(t, s, "POST", "/api/overview/query", `{}`)).Totals

	assert.Equal(t, "n/a", canonical.Summary.Display.Projected)
	assert.Equal(t, "n/a", totals.TotalProjectedDisplay)
	assert.Equal(t, "n/a", totals.TotalActualDisplay)
	assert.Equal(t, "n/a", totals.TotalDeltaDisplay)
	assert.Equal(t, "n/a", totals.TotalSavingsDisplay)
	require.Len(t, totals.Notes, 1)
	assert.Equal(t, canonical.Summary.Display.Notes, totals.Notes)
	assert.Contains(t, table.String(), totals.Notes[0])
	assert.NotContains(t, table.String(), "$0.00")
	assert.Equal(t, engine.TotalCoverage{Unpriced: 2}, totals.ProjectedCoverage)
	assert.Empty(t, totals.UnavailableReason)
}

// TestOverviewTotalsWhilePricing pins that rows installed before enrichment
// are not reported as unpriced: until the session is ready the totals are the
// running sums with no notes.
func TestOverviewTotalsWhilePricing(t *testing.T) {
	t.Parallel()
	rows := []engine.OverviewRow{
		{URN: "urn:a", Type: "aws:ec2/instance:Instance", Status: engine.StatusActive},
	}
	session := NewSession(context.Background(), SessionOptions{DayOfMonth: 7})
	session.SetData(nil, rows, engine.DateRange{}, "fixture")
	s := newRunningServer(t, Options{Session: session})

	totals := decodeOverviewPage(t, overviewRequest(t, s, "POST", "/api/overview/query", `{}`)).Totals
	assert.Equal(t, "$0.00", totals.TotalProjectedDisplay)
	assert.Empty(t, totals.Notes)
	assert.Empty(t, snapshotTotals(session).Notes)

	session.Ready(rows)
	totals = decodeOverviewPage(t, overviewRequest(t, s, "POST", "/api/overview/query", `{}`)).Totals
	assert.Equal(t, "n/a", totals.TotalProjectedDisplay)
	assert.Len(t, totals.Notes, 1)
	assert.Len(t, snapshotTotals(session).Notes, 1)
}

// TestOverviewNoBaselineNoActualDeltaDisplay pins that an update with no
// current price and no actual cost reaches the page as "-", not its whole new
// price, and stays out of the totals delta (#2605).
func TestOverviewNoBaselineNoActualDeltaDisplay(t *testing.T) {
	t.Parallel()
	diffs := []engine.PropertyDiff{{Key: "instanceType", OldValue: "m5.large", NewValue: "m5.xlarge"}}
	rows := []engine.OverviewRow{
		{
			URN:           "urn:upd-no-base",
			Type:          "aws:ec2/instance:Instance",
			Status:        engine.StatusUpdating,
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 99, Currency: "USD"},
			PropertyDiffs: diffs,
		},
		{
			URN:                   "urn:upd-priced",
			Type:                  "aws:ec2/instance:Instance",
			Status:                engine.StatusUpdating,
			BaselineProjectedCost: &engine.ProjectedCostData{MonthlyCost: 90, Currency: "USD"},
			ProjectedCost:         &engine.ProjectedCostData{MonthlyCost: 99, Currency: "USD"},
			PropertyDiffs:         diffs,
		},
	}
	session := NewSession(context.Background(), SessionOptions{DayOfMonth: 14})
	session.SetData(nil, rows, engine.DateRange{}, "fixture")
	session.Ready(rows)
	s := newRunningServer(t, Options{Session: session})

	page := decodeOverviewPage(t, overviewRequest(t, s, "POST", "/api/overview/query", `{"sort":"name"}`))
	displays := make(map[string]string, len(page.Rows))
	for _, row := range page.Rows {
		displays[row.URN] = row.DeltaDisplay
	}
	assert.Equal(t, map[string]string{"urn:upd-no-base": "-", "urn:upd-priced": "+$9.00"}, displays)
	assert.Equal(t, "+$9.00", page.Totals.TotalDeltaDisplay)
}

func snapshotTotals(session *Session) OverviewTotalsPayload {
	session.mu.Lock()
	defer session.mu.Unlock()
	return session.snapshotLocked().Totals
}

// TestOverviewPushParityAndRedaction verifies that POST /api/overview/push/preview
// and POST /api/overview/push forward the shared Publication/WriteResult contract
// without web-only cost calculation and pass RedactJSON without dropping datakey tags.
func TestOverviewPushParityAndRedaction(t *testing.T) {
	t.Parallel()
	rows := []engine.OverviewRow{
		{
			URN:           "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
			Type:          "aws:ec2/instance:Instance",
			Status:        engine.StatusActive,
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 73.0, Currency: "USD"},
			ActualCost: &engine.ActualCostData{
				MTDCost:  1.65,
				Currency: "USD",
				Period: engine.DateRange{
					Start: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
					End:   time.Date(2026, 12, 1, 18, 0, 0, 0, time.UTC),
				},
			},
		},
	}
	overview := engine.ComputeOverviewResult(rows, 1)
	pub, err := writers.BuildPublication(writers.PublicationInput{
		Org:             "myorg",
		Project:         "app",
		Stack:           "dev",
		StackVersion:    12,
		GeneratedAt:     time.Date(2026, 12, 1, 18, 0, 0, 0, time.UTC),
		FinFocusVersion: version.Version("0.5.11"),
		UsageProfile:    "default",
		Period:          rows[0].ActualCost.Period,
		Overview:        overview,
	})
	require.NoError(t, err)

	makeResult := func(dryRun bool) writers.WriteResult {
		status := writers.OutcomeWritten
		if dryRun {
			status = writers.OutcomeSkipped
		}
		return writers.WriteResult{
			Stack:             pub.StackPath(),
			StackVersion:      pub.StackVersion,
			DryRun:            dryRun,
			UsageProfile:      pub.UsageProfile,
			Currency:          pub.Currency,
			AnnotationBytes:   420,
			ProjectedCoverage: pub.ProjectedCoverage,
			ActualCoverage:    pub.ActualCoverage,
			Tags: map[string]string{
				"finfocus:projected": "73.00 USD",
				"finfocus:mtd":       "1.65 USD as of 2026-12-01",
				"finfocus:unpriced":  "0",
			},
			Outcomes: []writers.WriteOutcome{
				{Target: "finfocus:projected", Kind: "tag", Status: status, Value: "73.00 USD"},
				{Target: "finfocus:mtd", Kind: "tag", Status: status, Value: "1.65 USD as of 2026-12-01"},
				{Target: "finfocus:unpriced", Kind: "tag", Status: status, Value: "0"},
				{Target: "finfocus-cost", Kind: "annotation", Status: status, SizeBytes: 420},
			},
		}
	}

	session := NewSession(context.Background(), SessionOptions{
		DayOfMonth:  1,
		PushPreview: func(context.Context) (writers.WriteResult, error) { return makeResult(true), nil },
		PushExecute: func(context.Context) (writers.WriteResult, error) { return makeResult(false), nil },
	})
	session.SetData(nil, rows, rows[0].ActualCost.Period, "dev")
	session.Ready(rows)
	s := newRunningServer(t, Options{Session: session, AllowPush: true})

	prevResp := overviewRequest(t, s, http.MethodPost, "/api/overview/push/preview", `{}`)
	require.Equal(t, http.StatusOK, prevResp.StatusCode)
	var prev writers.WriteResult
	require.NoError(t, json.NewDecoder(prevResp.Body).Decode(&prev))
	assert.Equal(t, makeResult(true), prev)

	execResp := overviewRequest(t, s, http.MethodPost, "/api/overview/push", `{}`)
	require.Equal(t, http.StatusOK, execResp.StatusCode)
	var execRes writers.WriteResult
	require.NoError(t, json.NewDecoder(execResp.Body).Decode(&execRes))
	assert.Equal(t, makeResult(false), execRes)
}

func TestMixedCurrencyTotalsKeepSupportNotes(t *testing.T) {
	t.Parallel()
	notes := []string{
		"1 resource enters extended within 90 days: +30.00 EUR/month",
		"1 resource enters extended within 90 days: +10.00 USD/month",
	}
	result := totalsPayload(engine.OverviewTotals{MixedCurrencies: true, SupportNotes: notes}, true)
	assert.NotEmpty(t, result.UnavailableReason)
	assert.Equal(t, notes, result.Notes)
	assert.Empty(t, result.TotalProjectedDisplay)
}

func overviewUpcoming(days int) time.Time {
	at := time.Now().UTC()
	day := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, days)
	if day.Month() == time.February && day.Day() == 29 {
		day = day.AddDate(0, 0, 1)
	}
	return day
}

func TestOverviewQuerySupportLabels(t *testing.T) {
	t.Parallel()
	move := overviewUpcoming(40)
	enter := overviewUpcoming(30)
	low, high, standard := 200.0, 346.0, 54.0
	yearMove := support.FromProto(&pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
		Phases: []*pbc.SupportPhaseWindow{
			{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
				Start:       timestamppb.New(move.AddDate(-2, 0, 0)),
				End:         timestamppb.New(move),
				MonthlyCost: &low,
			},
			{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
				Start:       timestamppb.New(move),
				End:         timestamppb.New(move.AddDate(1, 0, 0)),
				MonthlyCost: &high,
			},
		},
	})
	unknown := support.FromProto(&pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{
		{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: timestamppb.New(enter), MonthlyCost: &standard},
		{
			Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
			Start: timestamppb.New(enter),
			End:   timestamppb.New(enter.AddDate(2, 0, 0)),
		},
		{
			Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
			Start: timestamppb.New(enter.AddDate(2, 0, 0)),
			End:   timestamppb.New(enter.AddDate(3, 0, 0)),
		},
	}})
	require.NotNil(t, yearMove)
	require.NotNil(t, unknown)
	rows := []engine.OverviewRow{
		{
			URN:    "urn:fixture::pg13",
			Type:   "fixture:db",
			Status: engine.StatusActive,
			ProjectedCost: &engine.ProjectedCostData{
				MonthlyCost: low, Currency: "USD", SupportLifecycle: yearMove,
			},
		},
		{
			URN:    "urn:fixture::pg14",
			Type:   "fixture:db",
			Status: engine.StatusActive,
			ProjectedCost: &engine.ProjectedCostData{
				MonthlyCost: standard, Currency: "USD", SupportLifecycle: unknown,
			},
		},
	}
	session := NewSession(context.Background(), SessionOptions{DayOfMonth: 15})
	session.SetData(nil, rows, engine.DateRange{}, "dev")
	session.Ready(rows)
	page := decodeOverviewPage(
		t,
		overviewRequest(
			t,
			newRunningServer(t, Options{Session: session}),
			http.MethodPost,
			"/api/overview/query",
			`{}`,
		),
	)
	byURN := map[string]string{}
	for _, row := range page.Rows {
		assert.Contains(t, row.LifetimeDisplay, "over 36 months")
		byURN[row.URN] = row.SupportDisplay
	}
	assert.Equal(t,
		"extended years 1-2 → extended year 3, "+move.Format(time.DateOnly)+" (+146.00 USD/month)",
		byURN["urn:fixture::pg13"],
	)
	assert.Equal(t,
		"standard → extended years 1-2, "+enter.Format(time.DateOnly)+" (price change unknown)",
		byURN["urn:fixture::pg14"],
	)
	assert.Contains(t, page.Totals.Notes, "1 resource moves to extended year 3 within 90 days: +146.00 USD/month")
	assert.Contains(t, page.Totals.Notes, "1 resource enters extended years 1-2 within 90 days (price change unknown)")
}
