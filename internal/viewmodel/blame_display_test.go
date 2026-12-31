package viewmodel

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
)

func blameTestDay(day int) time.Time { return time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC) }

func blameTestURN(resourceType, name string) string {
	return "urn:pulumi:prod::demo::" + resourceType + "::" + name
}

func blameFloat(v float64) *float64 { return &v }

func blameTestUpdate48() blame.DeploymentEvent {
	return blame.DeploymentEvent{
		Version: 48, Timestamp: time.Date(2026, 12, 25, 21, 14, 0, 0, time.UTC),
		Commit: "a91f3c2d9e8b", PullRequest: "312", Result: blame.ResultSucceeded,
	}
}

func blameTestReport() blame.Report {
	update48 := blameTestUpdate48()
	update47 := blame.DeploymentEvent{
		Version: 47, Timestamp: time.Date(2026, 12, 24, 18, 2, 0, 0, time.UTC), Result: blame.ResultSucceeded,
	}
	baseline := engine.DateRange{Start: blameTestDay(19), End: blameTestDay(25)}
	return blame.Report{
		Window:     engine.DateRange{Start: blameTestDay(20), End: blameTestDay(26)},
		Considered: 14, Currency: "USD",
		Availability: blame.AvailabilityStatus{
			SettledThrough: "2026-12-26", Notes: []string{"one update could not be read"},
		},
		Inflections: []blame.SpendInflection{
			{
				Date: "2026-12-26", DailyDelta: 43.1, MonthlyDelta: 1310.96, Currency: "USD",
				Causes: []blame.AttributionCause{
					{
						URN:          blameTestURN("aws:rds/instance:Instance", "analytics-db"),
						ResourceType: "aws:rds/instance:Instance", Classification: blame.Direct,
						Provenance:    history.DailyProvenanceBilled,
						BaselineDaily: 9.8, ObservedDaily: 39.1, DailyDelta: 29.3, MonthlyDelta: 891.21,
						PercentChange: blameFloat(298.98), SharePercent: blameFloat(67.98),
						BaselineWindow: &baseline, PrimaryUpdate: &update48,
						Transitions: []blame.PricingTransition{
							{Field: blame.FieldSKU, Before: "db.t4g.large", After: "db.r6g.2xlarge"},
						},
						Location: &blame.DeclarationSite{File: "infra/database.ts", Line: 47},
					},
					blameTestIndirectCause(),
				},
			},
			{
				Date: "2026-12-25", DailyDelta: 12, MonthlyDelta: 365, Currency: "USD",
				Causes: []blame.AttributionCause{
					{
						URN:          blameTestURN("aws:ecs/service:Service", "api"),
						ResourceType: "aws:ecs/service:Service", Classification: blame.Direct,
						DailyDelta: 9, MonthlyDelta: 273.75, SharePercent: blameFloat(75),
						PrimaryUpdate: &update47, ChangedInputs: []string{"desiredCount"},
						Location: &blame.DeclarationSite{File: "infra/api.ts", Line: 31},
					},
					{
						URN:          blameTestURN("aws:s3/bucket:Bucket", "logs"),
						ResourceType: "aws:s3/bucket:Bucket", Classification: blame.Unattributed,
						BaselineDaily: 2, ObservedDaily: 5, DailyDelta: 3, MonthlyDelta: 91.25,
						PercentChange: blameFloat(150), SharePercent: blameFloat(25),
						UnattributedReason: blame.ReasonUnverifiedUpdate,
						CandidateUpdates: []blame.DeploymentEvent{{
							Version: 46, Timestamp: time.Date(2026, 12, 24, 9, 15, 0, 0, time.UTC),
							Result: blame.ResultFailed,
						}},
					},
				},
			},
		},
	}
}

func renderBlame(t *testing.T, report blame.Report) string {
	t.Helper()
	PopulateBlameDisplay(&report)
	var out bytes.Buffer
	require.NoError(t, RenderBlameTable(&out, report))
	return out.String()
}

func TestRenderBlameTableGolden(t *testing.T) {
	t.Parallel()

	got := renderBlame(t, blameTestReport())
	golden := filepath.Join("testdata", "blame_table.golden")
	if os.Getenv("UPDATE_GOLDEN") != "" {
		require.NoError(t, os.WriteFile(golden, []byte(got), 0o600))
	}
	want, err := os.ReadFile(golden)
	require.NoError(t, err, "golden file %s missing; run UPDATE_GOLDEN=1", golden)
	assert.Equal(t, string(want), got)
}

func TestPopulateBlameDisplay(t *testing.T) {
	t.Parallel()

	report := blameTestReport()
	PopulateBlameDisplay(&report)

	require.NotNil(t, report.Display)
	assert.Equal(t, &blame.ReportDisplay{
		Window:  "2026-12-20 – 2026-12-26",
		Summary: "2 spend inflections across 14 resources",
		Status:  "2 spend inflections across 14 resources (settled through 2026-12-26)",
	}, report.Display)

	first := report.Inflections[0]
	assert.Equal(t, blame.InflectionDisplay{
		DailyDelta:   "+$43.10/day",
		MonthlyDelta: "+$1,310.96/mo",
		Headline:     "+$43.10/day (+$1,310.96/mo) inflection on 2026-12-26",
	}, first.Display)

	direct := first.Causes[0]
	const label = "Pulumi Update #48 (commit a91f3c2, PR #312, 2026-12-25 21:14Z)"
	assert.Equal(t, label, direct.PrimaryUpdate.Display)
	assert.Equal(t, "sku: db.t4g.large → db.r6g.2xlarge", direct.Transitions[0].Display)
	assert.Equal(t, "infra/database.ts:47", direct.Location.Display)
	assert.Equal(t, blame.CauseDisplay{
		BaselineDaily: "$9.80/day", ObservedDaily: "$39.10/day",
		DailyDelta: "+$29.30/day", MonthlyDelta: "+$891.21/mo",
		PercentChange: "+299.0%", Share: "68.0%",
		BaselineWindow: "2026-12-19 – 2026-12-25",
		Classification: "Direct", Provenance: "billed",
		Update: label, Change: "sku: db.t4g.large → db.r6g.2xlarge",
		Location: "infra/database.ts:47",
	}, direct.Display)

	unattributed := report.Inflections[1].Causes[1]
	assert.Equal(t, "unknown", unattributed.Display.Provenance)
	assert.Equal(t, "Unattributed", unattributed.Display.Classification)
	assert.Equal(t, "updates in the window could not be verified", unattributed.Display.UnattributedReason)
	assert.Equal(t, "Pulumi Update #46 (2026-12-24 09:15Z, failed)", unattributed.CandidateUpdates[0].Display)
}

func TestPopulateBlameDisplayVariants(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		currency string
		cause    blame.AttributionCause
		check    func(*testing.T, blame.AttributionCause)
	}{
		{
			name:     "other currency shows its code",
			currency: "EUR",
			cause:    blame.AttributionCause{DailyDelta: 43.1, BaselineDaily: 2},
			check: func(t *testing.T, c blame.AttributionCause) {
				assert.Equal(t, "+$43.10 EUR/day", c.Display.DailyDelta)
				assert.Equal(t, "$2.00 EUR/day", c.Display.BaselineDaily)
			},
		},
		{
			name:  "decrease without percent or share",
			cause: blame.AttributionCause{DailyDelta: -5},
			check: func(t *testing.T, c blame.AttributionCause) {
				assert.Equal(t, "-$5.00/day", c.Display.DailyDelta)
				assert.Empty(t, c.Display.PercentChange)
				assert.Empty(t, c.Display.Share)
			},
		},
		{
			name: "projected monthly and missing values",
			cause: blame.AttributionCause{
				Transitions: []blame.PricingTransition{
					{Field: blame.FieldProjectedMonthly, Before: "12.5", After: "40"},
					{Field: blame.FieldRegion, After: "us-east-1"},
				},
				ChangedInputs: []string{"a", "b"},
			},
			check: func(t *testing.T, c blame.AttributionCause) {
				assert.Equal(t,
					"projected monthly: $12.50 → $40.00; region: none → us-east-1; changed inputs: a, b",
					c.Display.Change)
			},
		},
		{
			name: "update without commit or pull request",
			cause: blame.AttributionCause{PrimaryUpdate: &blame.DeploymentEvent{
				Version: 7, Timestamp: blameTestDay(3),
			}},
			check: func(t *testing.T, c blame.AttributionCause) {
				assert.Equal(t, "Pulumi Update #7 (2026-12-03 00:00Z)", c.Display.Update)
			},
		},
		{
			name:  "update with nothing recorded",
			cause: blame.AttributionCause{PrimaryUpdate: &blame.DeploymentEvent{Version: 7}},
			check: func(t *testing.T, c blame.AttributionCause) {
				assert.Equal(t, "Pulumi Update #7", c.Display.Update)
			},
		},
		{
			name: "update without a version",
			cause: blame.AttributionCause{PrimaryUpdate: &blame.DeploymentEvent{
				Commit: "a91f3c2d9e8b", Timestamp: blameTestDay(3), Result: blame.ResultFailed,
			}},
			check: func(t *testing.T, c blame.AttributionCause) {
				assert.Equal(t, "Pulumi update (commit a91f3c2, 2026-12-03 00:00Z, failed)", c.Display.Update)
			},
		},
		{
			name:  "no deployment",
			cause: blame.AttributionCause{UnattributedReason: blame.ReasonNoDeployment},
			check: func(t *testing.T, c blame.AttributionCause) {
				assert.Equal(t, "no deployment in the correlation window explains this change",
					c.Display.UnattributedReason)
			},
		},
		{
			name:  "history unavailable",
			cause: blame.AttributionCause{UnattributedReason: blame.ReasonHistoryUnavailable},
			check: func(t *testing.T, c blame.AttributionCause) {
				assert.Equal(t, "deployment history is unavailable", c.Display.UnattributedReason)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			report := blame.Report{Inflections: []blame.SpendInflection{{
				Currency: tt.currency, Causes: []blame.AttributionCause{tt.cause},
			}}}
			PopulateBlameDisplay(&report)
			tt.check(t, report.Inflections[0].Causes[0])
		})
	}
}

func TestRenderBlameTableNoInflections(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		considered int
		notes      []string
		want       string
	}{
		{
			name:       "plural",
			considered: 14,
			want:       "No spend inflections detected in 2026-12-20..2026-12-26 (14 resources considered).\n",
		},
		{
			name:       "singular with a note",
			considered: 1,
			notes:      []string{"run finfocus cost history collect"},
			want: "No spend inflections detected in 2026-12-20..2026-12-26 (1 resource considered).\n" +
				"Note: run finfocus cost history collect\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, renderBlame(t, blame.Report{
				Window:       engine.DateRange{Start: blameTestDay(20), End: blameTestDay(26)},
				Considered:   tt.considered,
				Availability: blame.AvailabilityStatus{SettledThrough: "2026-12-26", Notes: tt.notes},
			}))
		})
	}
}

func TestRenderBlameTableEstimatedAndControlCharacters(t *testing.T) {
	t.Parallel()

	got := renderBlame(t, blame.Report{Inflections: []blame.SpendInflection{{
		Date: "2026-12-26",
		Causes: []blame.AttributionCause{{
			URN:          blameTestURN("aws:s3/bucket:Bucket", "lo\x1b[31mgs\n"),
			ResourceType: "aws:s3/bucket:Bucket", Classification: blame.Direct,
			Provenance: history.DailyProvenanceEstimated, DailyDelta: 3, MonthlyDelta: 91.25,
		}},
	}}})

	assert.Contains(t, got, "  └─ Direct\n")
	assert.Contains(t, got, "aws:s3/bucket:Bucket::lo[31mgs  (+$3.00/day, +$91.25/mo) [estimated]\n")
	assert.NotContains(t, got, "\x1b")
}
