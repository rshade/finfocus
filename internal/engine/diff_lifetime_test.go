package engine

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/support"
)

func TestPopulateDiffLifetimeAndRender(t *testing.T) {
	t.Parallel()

	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	extStart := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	eolStart := time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC)
	stdPrice, extPrice := 100.0, 150.0

	lc := support.FromProto(&pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
		Phases: []*pbc.SupportPhaseWindow{
			{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
				Start:       timestamppb.New(base),
				End:         timestamppb.New(extStart),
				MonthlyCost: &stdPrice,
			},
			{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
				Start:       timestamppb.New(extStart),
				End:         timestamppb.New(eolStart),
				MonthlyCost: &extPrice,
			},
			{
				Phase: pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE,
				Start: timestamppb.New(eolStart),
			},
		},
	})
	require.NotNil(t, lc)

	newDiff := func() *DiffResult {
		return &DiffResult{
			Summary: DiffSummary{
				TotalAfter: 150,
				Currency:   "USD",
				Creates:    1,
				Deletes:    1,
				Unchanged:  1,
			},
			Entries: []DiffEntry{
				{
					Operation:    DiffOperationCreate,
					ResourceType: "aws:rds/instance:Instance",
					ResourceID:   "db-1",
					After: &CostResult{
						ResourceType:     "aws:rds/instance:Instance",
						ResourceID:       "db-1",
						Monthly:          100,
						Currency:         "USD",
						SupportLifecycle: lc,
					},
					DeltaMonthly: 100,
					Currency:     "USD",
				},
				{
					Operation:    DiffOperationSame,
					ResourceType: "aws:ec2/instance:Instance",
					ResourceID:   "web-1",
					Before:       &CostResult{Monthly: 50, Currency: "USD"},
					After: &CostResult{
						ResourceType: "aws:ec2/instance:Instance",
						ResourceID:   "web-1",
						Monthly:      50,
						Currency:     "USD",
					},
					DeltaMonthly: 0,
					Currency:     "USD",
				},
				{
					Operation:    DiffOperationDelete,
					ResourceType: "aws:ec2/instance:Instance",
					ResourceID:   "old-1",
					Before:       &CostResult{Monthly: 40, Currency: "USD"},
					DeltaMonthly: -40,
					Currency:     "USD",
				},
			},
		}
	}

	// Verify output without lifetime does not contain LIFETIME headers/fields.
	plain := newDiff()
	var plainTable bytes.Buffer
	require.NoError(t, RenderProjectedDiff(&plainTable, OutputTable, plain, false))
	assert.NotContains(t, plainTable.String(), "LIFETIME")
	assert.NotContains(t, plainTable.String(), "Lifetime Horizon")

	var plainJSON bytes.Buffer
	require.NoError(t, RenderProjectedDiff(&plainJSON, OutputJSON, plain, false))
	assert.NotContains(t, plainJSON.String(), `"lifetime"`)

	// Populate lifetime and verify table, JSON, and NDJSON output.
	diff := newDiff()
	require.NoError(t, PopulateDiffLifetime(diff, base, 36))

	require.NotNil(t, diff.Lifetime)
	assert.Equal(t, 36, diff.Lifetime.HorizonMonths)
	assert.InDelta(t, 1200, diff.Lifetime.StandardCost, 1e-9)  // 12*100 (db-1)
	assert.InDelta(t, 1800, diff.Lifetime.EstimatedCost, 1e-9) // 36*50 (web-1)
	assert.InDelta(t, 1800, diff.Lifetime.ExtendedCost, 1e-9)  // 12*150 (db-1)
	assert.InDelta(t, 4800, diff.Lifetime.TotalCost, 1e-9)
	assert.Nil(t, diff.Entries[2].Lifetime) // deleted resource skipped

	require.NotNil(t, diff.Entries[0].Lifetime)
	assert.True(t, diff.Entries[0].Lifetime.UsedLifecycle)
	assert.Equal(t, 12, diff.Entries[0].Lifetime.StandardMonths)
	assert.Equal(t, 12, diff.Entries[0].Lifetime.ExtendedMonths)

	require.NotNil(t, diff.Entries[1].Lifetime)
	assert.False(t, diff.Entries[1].Lifetime.UsedLifecycle)
	assert.Equal(t, 36, diff.Entries[1].Lifetime.EstimatedMonths)

	var tableOut bytes.Buffer
	require.NoError(t, renderDiffTableAt(&tableOut, diff, false, base))
	tableStr := tableOut.String()
	assert.Contains(t, tableStr, "Lifetime Horizon")
	assert.Contains(t, tableStr, "36 months")
	assert.Contains(t, tableStr, "Lifetime Standard")
	assert.Contains(t, tableStr, "Lifetime Extended")
	assert.Contains(t, tableStr, "LIFETIME")
	assert.Contains(t, tableStr, "3000.00 (12m std + 12m ext)")
	assert.Contains(t, tableStr, "1800.00 (36m est)")

	path := filepath.Join("testdata", "lifetime", "crosses_into_extended.table.golden")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, tableOut.Bytes(), 0o600))
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(want), tableStr)

	var jsonOut bytes.Buffer
	require.NoError(t, RenderProjectedDiff(&jsonOut, OutputJSON, diff, false))
	var parsed struct {
		Finfocus struct {
			Lifetime  *LifetimeSummary `json:"lifetime"`
			Resources []struct {
				ResourceID string                `json:"resourceId"`
				Lifetime   *support.LifetimeCost `json:"lifetime"`
			} `json:"resources"`
		} `json:"finfocus"`
	}
	require.NoError(t, json.Unmarshal(jsonOut.Bytes(), &parsed))
	require.NotNil(t, parsed.Finfocus.Lifetime)
	assert.Equal(t, 36, parsed.Finfocus.Lifetime.HorizonMonths)
	assert.InDelta(t, 4800, parsed.Finfocus.Lifetime.TotalCost, 1e-9)
	require.Len(t, parsed.Finfocus.Resources, 3)
	require.NotNil(t, parsed.Finfocus.Resources[0].Lifetime)
	assert.True(t, parsed.Finfocus.Resources[0].Lifetime.UsedLifecycle)
	require.NotNil(t, parsed.Finfocus.Resources[1].Lifetime)
	assert.False(t, parsed.Finfocus.Resources[1].Lifetime.UsedLifecycle)
	assert.Nil(t, parsed.Finfocus.Resources[2].Lifetime)

	var ndjsonOut bytes.Buffer
	require.NoError(t, RenderProjectedDiff(&ndjsonOut, OutputNDJSON, diff, false))
	lines := strings.Split(strings.TrimSpace(ndjsonOut.String()), "\n")
	require.Len(t, lines, 3)
	assert.Contains(t, lines[0], `"lifetime"`)
	assert.Contains(t, lines[0], `"extendedMonths":12`)
	assert.Contains(t, lines[1], `"usedLifecycle":false`)
	assert.NotContains(t, lines[2], `"lifetime"`)
}

func TestPopulateDiffLifetimeErrors(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	err := PopulateDiffLifetime(nil, now, 36)
	require.Error(t, err)
	require.ErrorIs(t, err, ErrEmptyResults)

	err = PopulateDiffLifetime(&DiffResult{}, now, 0)
	require.Error(t, err)
	require.ErrorIs(t, err, support.ErrInvalidHorizon)

	err = PopulateDiffLifetime(&DiffResult{}, now, -3)
	require.Error(t, err)
	require.ErrorIs(t, err, support.ErrInvalidHorizon)
}

func TestPopulateDiffLifetime_StackAndUnpricedEntries(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	diff := &DiffResult{
		IncludeStack: true,
		Summary:      DiffSummary{Currency: "USD", StackComplete: true, StackCurrency: "USD"},
		Entries: []DiffEntry{{
			Operation: DiffOperationSame, ResourceID: "unpriced",
			After: &CostResult{ResourceID: "unpriced", Error: &StructuredError{Code: ErrCodeNoCostData}},
		}},
		StackUnchanged: []DiffEntry{{
			Operation: DiffOperationSame, ResourceID: "kept",
			After: &CostResult{ResourceID: "kept", Monthly: 10, Currency: "USD"},
		}},
	}
	diff.Entries = append(diff.Entries, finishDiffEntry(
		ResourceDescriptor{ID: "pricing-failed"}, DiffOperationCreate, nil, nil, 0))
	require.NoError(t, PopulateDiffLifetime(diff, now, 12))

	assert.Nil(t, diff.Entries[0].Lifetime, "an unpriced resource is not free")
	assert.Nil(t, diff.Entries[1].Lifetime, "nor is one whose pricing call failed")
	require.NotNil(t, diff.StackUnchanged[0].Lifetime)
	assert.InDelta(t, 120, diff.StackUnchanged[0].Lifetime.TotalCost, 1e-9)
	assert.Zero(t, diff.Lifetime.TotalCost, "the plan total leaves unchanged stack resources out")

	var out bytes.Buffer
	require.NoError(t, RenderProjectedDiff(&out, OutputTable, diff, false))
	assert.Contains(t, out.String(), "120.00 (12m est)")
	out.Reset()
	require.NoError(t, RenderProjectedDiff(&out, OutputJSON, diff, false))
	assert.Contains(t, out.String(), `"estimatedMonths": 12`)

	diff.Entries, diff.EmptyPlan = nil, true
	out.Reset()
	require.NoError(t, RenderProjectedDiff(&out, OutputTable, diff, false))
	assert.Contains(t, out.String(), "12 months", "an empty plan still names the horizon")
	assert.Contains(t, out.String(), "120.00 (12m est)")
}

func TestOverviewLifetimeDisplay(t *testing.T) {
	t.Parallel()

	row := OverviewRow{
		URN:           "urn:db",
		Status:        StatusActive,
		ProjectedCost: &ProjectedCostData{MonthlyCost: 100, Currency: "USD"},
	}
	assert.Empty(t, computeOverviewRowAt(row, time.Now()).LifetimeDisplay)

	row.ProjectedCost.SupportLifecycle = support.FromProto(&pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
	})
	assert.Equal(t, "3600.00 USD (36m est) over 36 months", computeOverviewRowAt(row, time.Now()).LifetimeDisplay)

	deleting := row
	deleting.Status = StatusDeleting
	assert.Empty(t, computeOverviewRowAt(deleting, time.Now()).LifetimeDisplay)

	failed := row
	failed.ProjectedError = &OverviewRowError{Message: "pricing unavailable"}
	assert.Empty(t, computeOverviewRowAt(failed, time.Now()).LifetimeDisplay)
}
