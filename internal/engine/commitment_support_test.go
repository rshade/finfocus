package engine_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/support"
)

func standardLifecycleEnding(t *testing.T, end time.Time) *support.Lifecycle {
	t.Helper()
	l := support.FromProto(&pbc.SupportLifecycle{
		Phases: []*pbc.SupportPhaseWindow{
			{
				Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
				Start: timestamppb.New(end.AddDate(-2, 0, 0)),
				End:   timestamppb.New(end),
			},
			{
				Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
				Start: timestamppb.New(end),
			},
		},
	})
	require.NotNil(t, l)
	return l
}

func TestParseCommitmentTermMonths(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		term       string
		wantMonths int
		wantOK     bool
	}{
		{name: "1 Year", term: "1 Year", wantMonths: 12, wantOK: true},
		{name: "3 Years", term: "3 Years", wantMonths: 36, wantOK: true},
		{name: "1yr", term: "1yr", wantMonths: 12, wantOK: true},
		{name: "3yr", term: "3yr", wantMonths: 36, wantOK: true},
		{name: "1_year", term: "1_year", wantMonths: 12, wantOK: true},
		{name: "3-year", term: "3-year", wantMonths: 36, wantOK: true},
		{name: "1y", term: "1y", wantMonths: 12, wantOK: true},
		{name: "3 yrs", term: "3 yrs", wantMonths: 36, wantOK: true},
		{name: "12 months", term: "12 months", wantMonths: 12, wantOK: true},
		{name: "AWS one year", term: "ONE_YEAR", wantMonths: 12, wantOK: true},
		{name: "AWS three years", term: "THREE_YEARS", wantMonths: 36, wantOK: true},
		{name: "unsupported word", term: "several years", wantOK: false},
		{name: "36mo", term: "36mo", wantMonths: 36, wantOK: true},
		{name: "whitespace trimmed", term: "  3  Years  ", wantMonths: 36, wantOK: true},
		{name: "empty", term: "", wantOK: false},
		{name: "zero years", term: "0 years", wantOK: false},
		{name: "negative years", term: "-1 year", wantOK: false},
		{name: "number only", term: "1", wantOK: false},
		{name: "unit only", term: "years", wantOK: false},
		{name: "unknown text", term: "flexible", wantOK: false},
		{name: "unknown unit", term: "1 decade", wantOK: false},
		{name: "too many fields", term: "1 or 3 years", wantOK: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := engine.ParseCommitmentTermMonths(tc.term)
			assert.Equal(t, tc.wantOK, ok)
			assert.Equal(t, tc.wantMonths, got)
		})
	}
}

func TestAnnotateCommitmentSupportWarnings(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	commitRec := func(resourceID, sku, term string) engine.Recommendation {
		rec := engine.Recommendation{
			ResourceID: resourceID,
			Type:       "PURCHASE_COMMITMENT",
			ActionDetail: &engine.RecommendationActionDetail{
				Commitment: &engine.CommitmentActionDetail{
					CommitmentType: "reserved_instance",
					Term:           term,
				},
			},
		}
		if sku != "" {
			rec.ResourceInfo = &engine.RecommendationResourceInfo{SKU: sku}
		}
		return rec
	}

	openEnded := support.FromProto(&pbc.SupportLifecycle{
		Phases: []*pbc.SupportPhaseWindow{
			{
				Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
				Start: timestamppb.New(now.AddDate(-1, 0, 0)),
			},
		},
	})
	require.NotNil(t, openEnded)

	tests := []struct {
		name        string
		recs        []engine.Recommendation
		lifecycles  []engine.ResourceSupport
		wantCount   int
		wantContain []string
	}{
		{
			name: "1 year term ends after standard support",
			recs: []engine.Recommendation{commitRec("", "db.r6g.large", "1 Year")},
			lifecycles: []engine.ResourceSupport{
				{
					CloudID:   "db-1",
					SKU:       "db.r6g.large",
					Lifecycle: standardLifecycleEnding(t, now.AddDate(0, 6, 0)),
				},
			},
			wantCount:   1,
			wantContain: []string{"1 Year", "2026-12-01", "1 resource"},
		},
		{
			name: "1 year term ends before standard support",
			recs: []engine.Recommendation{commitRec("", "db.r6g.large", "1 Year")},
			lifecycles: []engine.ResourceSupport{
				{
					CloudID:   "db-1",
					SKU:       "db.r6g.large",
					Lifecycle: standardLifecycleEnding(t, now.AddDate(2, 0, 0)),
				},
			},
			wantCount: 0,
		},
		{
			name: "3 year term ends after standard support",
			recs: []engine.Recommendation{commitRec("", "db.r6g", "3 Years")},
			lifecycles: []engine.ResourceSupport{
				{
					CloudID:   "db-1",
					SKU:       "db.r6g.large",
					Lifecycle: standardLifecycleEnding(t, now.AddDate(2, 0, 0)),
				},
				{
					CloudID:   "db-2",
					SKU:       "db.r6g.xlarge",
					Lifecycle: standardLifecycleEnding(t, now.AddDate(1, 0, 0)),
				},
				{
					CloudID:   "db-3",
					SKU:       "db.r6g.2xlarge",
					Lifecycle: standardLifecycleEnding(t, now.AddDate(4, 0, 0)),
				},
			},
			wantCount:   1,
			wantContain: []string{"3 Years", "2027-06-01", "2 resources"},
		},
		{
			name: "3 year term ends before standard support",
			recs: []engine.Recommendation{commitRec("", "db.r6g.large", "3yr")},
			lifecycles: []engine.ResourceSupport{
				{
					CloudID:   "db-1",
					SKU:       "db.r6g.large",
					Lifecycle: standardLifecycleEnding(t, now.AddDate(3, 6, 0)),
				},
			},
			wantCount: 0,
		},
		{
			name: "term ending exactly at standard support end is covered",
			recs: []engine.Recommendation{commitRec("", "db.r6g.large", "ONE_YEAR")},
			lifecycles: []engine.ResourceSupport{
				{CloudID: "db-1", SKU: "db.r6g.large", Lifecycle: standardLifecycleEnding(t, now.AddDate(1, 0, 0))},
			},
		},
		{
			name: "only resources in the commitment's region count",
			recs: []engine.Recommendation{func() engine.Recommendation {
				rec := commitRec("", "db.r6g", "THREE_YEARS")
				rec.ResourceInfo.Region = "us-east-1"
				return rec
			}()},
			lifecycles: []engine.ResourceSupport{
				{SKU: "db.r6g.large", Region: "us-east-1", Lifecycle: standardLifecycleEnding(t, now.AddDate(1, 0, 0))},
				{SKU: "db.r6g.large", Region: "eu-west-1", Lifecycle: standardLifecycleEnding(t, now.AddDate(0, 1, 0))},
			},
			wantCount:   1,
			wantContain: []string{"2027-06-01", "1 resource"},
		},
		{
			name: "family prefix does not match unrelated family",
			recs: []engine.Recommendation{commitRec("", "m5", "3 Years")},
			lifecycles: []engine.ResourceSupport{
				{
					CloudID:   "i-1",
					SKU:       "m50.large",
					Lifecycle: standardLifecycleEnding(t, now.AddDate(1, 0, 0)),
				},
				{
					CloudID:   "i-2",
					SKU:       "m5a.large",
					Lifecycle: standardLifecycleEnding(t, now.AddDate(1, 0, 0)),
				},
			},
			wantCount: 0,
		},
		{
			name: "exact case-insensitive sku match",
			recs: []engine.Recommendation{commitRec("", "DB.R6G.LARGE", "1yr")},
			lifecycles: []engine.ResourceSupport{
				{
					CloudID:   "db-1",
					SKU:       "db.r6g.large",
					Lifecycle: standardLifecycleEnding(t, now.AddDate(0, 3, 0)),
				},
			},
			wantCount:   1,
			wantContain: []string{"1yr", "2026-09-01", "1 resource"},
		},
		{
			name: "empty sku falls back to resource id",
			recs: []engine.Recommendation{commitRec("db-1", "", "3 Years")},
			lifecycles: []engine.ResourceSupport{
				{
					CloudID:   "db-1",
					SKU:       "db.r6g.large",
					Lifecycle: standardLifecycleEnding(t, now.AddDate(1, 0, 0)),
				},
			},
			wantCount:   1,
			wantContain: []string{"3 Years", "2027-06-01", "1 resource"},
		},
		{
			name: "empty sku and empty resource id do not match",
			recs: []engine.Recommendation{commitRec("", "", "3 Years")},
			lifecycles: []engine.ResourceSupport{
				{
					CloudID:   "",
					SKU:       "",
					Lifecycle: standardLifecycleEnding(t, now.AddDate(1, 0, 0)),
				},
			},
			wantCount: 0,
		},
		{
			name:       "no lifecycle data produces no warning",
			recs:       []engine.Recommendation{commitRec("", "db.r6g.large", "3 Years")},
			lifecycles: nil,
			wantCount:  0,
		},
		{
			name: "nil lifecycle entry produces no warning",
			recs: []engine.Recommendation{commitRec("", "db.r6g.large", "3 Years")},
			lifecycles: []engine.ResourceSupport{
				{CloudID: "db-1", SKU: "db.r6g.large", Lifecycle: nil},
			},
			wantCount: 0,
		},
		{
			name: "a cloud ID two resources share names neither",
			recs: []engine.Recommendation{commitRec("db-1", "", "3 Years")},
			lifecycles: []engine.ResourceSupport{
				{URN: "a", CloudID: "db-1", Lifecycle: standardLifecycleEnding(t, now.AddDate(0, 6, 0))},
				{URN: "b", CloudID: "db-1"},
			},
			wantCount: 0,
		},
		{
			name: "open-ended standard support produces no warning",
			recs: []engine.Recommendation{commitRec("", "db.r6g.large", "3 Years")},
			lifecycles: []engine.ResourceSupport{
				{CloudID: "db-1", SKU: "db.r6g.large", Lifecycle: openEnded},
			},
			wantCount: 0,
		},
		{
			name: "unparseable term produces no warning",
			recs: []engine.Recommendation{commitRec("", "db.r6g.large", "custom")},
			lifecycles: []engine.ResourceSupport{
				{
					CloudID:   "db-1",
					SKU:       "db.r6g.large",
					Lifecycle: standardLifecycleEnding(t, now.AddDate(0, 6, 0)),
				},
			},
			wantCount: 0,
		},
		{
			name: "non-commitment recommendation ignored",
			recs: []engine.Recommendation{
				{
					ResourceID: "db-1",
					Type:       "RIGHTSIZE",
					ResourceInfo: &engine.RecommendationResourceInfo{
						SKU: "db.r6g.large",
					},
				},
			},
			lifecycles: []engine.ResourceSupport{
				{
					CloudID:   "db-1",
					SKU:       "db.r6g.large",
					Lifecycle: standardLifecycleEnding(t, now.AddDate(0, 6, 0)),
				},
			},
			wantCount: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			engine.AnnotateCommitmentSupportWarnings(tc.recs, tc.lifecycles, now)
			if tc.wantCount == 0 {
				for _, rec := range tc.recs {
					assert.Empty(t, rec.SupportWarning)
				}
				return
			}
			require.NotEmpty(t, tc.recs[0].SupportWarning)
			for _, sub := range tc.wantContain {
				assert.Contains(t, tc.recs[0].SupportWarning, sub)
			}
		})
	}
}
