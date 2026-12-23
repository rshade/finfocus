package scoring

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/support"
)

func TestScore_SendsLifecycleAndVulnerabilities(t *testing.T) {
	t.Parallel()

	checkedAt := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	zero := int32(0)
	high := int32(2)

	r := rec("rec-risk-1", "i-risk-1")
	r.ResourceInfo.SupportLifecycle = support.FromProto(&pbc.SupportLifecycle{
		Product:      "postgresql",
		Version:      "12.18",
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE,
		AsOf:         timestamppb.New(checkedAt),
	})
	r.ResourceInfo.Vulnerabilities = &support.VulnerabilitySummary{
		Critical: &zero,
		High:     &high,
		Medium:   nil,
		Low:      nil,
		AsOf:     &checkedAt,
	}

	scorer := &fakeScorer{}
	svc := newService(t, scorer, Options{})
	_, err := svc.Score(context.Background(), []engine.Recommendation{r}, false)
	require.NoError(t, err)

	sent := scorer.sentRecommendations()
	require.Len(t, sent, 1)

	res := sent[0].GetResource()
	require.NotNil(t, res)

	require.NotNil(t, res.GetSupportLifecycle())
	assert.Equal(t, "postgresql", res.GetSupportLifecycle().GetProduct())
	assert.Equal(t, "12.18", res.GetSupportLifecycle().GetVersion())
	assert.Equal(t, pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE, res.GetSupportLifecycle().GetCurrentPhase())
	assert.Equal(t, checkedAt, res.GetSupportLifecycle().GetAsOf().AsTime())

	vulns := res.GetVulnerabilities()
	require.NotNil(t, vulns)
	require.NotNil(t, vulns.Critical, "zero count must remain present (non-nil)")
	assert.Equal(t, int32(0), vulns.GetCritical())
	require.NotNil(t, vulns.High)
	assert.Equal(t, int32(2), vulns.GetHigh())
	assert.Nil(t, vulns.Medium, "unknown count must remain nil")
	assert.Nil(t, vulns.Low, "unknown count must remain nil")
	assert.Equal(t, checkedAt, vulns.GetAsOf().AsTime())

	// Ensure outgoing proto is cloned so mutations do not affect engine.Recommendation.
	res.SupportLifecycle.Version = "mutated"
	*res.Vulnerabilities.High = 99
	assert.Equal(t, "12.18", r.ResourceInfo.SupportLifecycle.ToProto().GetVersion())
	assert.Equal(t, int32(2), *r.ResourceInfo.Vulnerabilities.High)
}

func TestScore_LifecycleAndVulnerabilitiesAllowlist(t *testing.T) {
	t.Parallel()

	zero := int32(0)
	base := func() engine.Recommendation {
		r := rec("rec-allow-1", "i-allow-1")
		r.ResourceInfo.SupportLifecycle = support.FromProto(&pbc.SupportLifecycle{
			Product:      "postgresql",
			Version:      "13.15",
			CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
		})
		r.ResourceInfo.Vulnerabilities = &support.VulnerabilitySummary{
			Critical: &zero,
		}
		return r
	}

	tests := []struct {
		name      string
		allowlist []string
		wantRes   bool
		wantLC    bool
		wantVuln  bool
	}{
		{
			name:      "empty allowlist sends both",
			allowlist: nil,
			wantRes:   true,
			wantLC:    true,
			wantVuln:  true,
		},
		{
			name:      "resource only excludes both",
			allowlist: []string{"resource"},
			wantRes:   true,
			wantLC:    false,
			wantVuln:  false,
		},
		{
			name:      "resource and support_lifecycle excludes vulnerabilities",
			allowlist: []string{"resource", "support_lifecycle"},
			wantRes:   true,
			wantLC:    true,
			wantVuln:  false,
		},
		{
			name:      "resource and vulnerabilities excludes support_lifecycle",
			allowlist: []string{"resource", "vulnerabilities"},
			wantRes:   true,
			wantLC:    false,
			wantVuln:  true,
		},
		{
			name:      "all three included sends both",
			allowlist: []string{"resource", "support_lifecycle", "vulnerabilities"},
			wantRes:   true,
			wantLC:    true,
			wantVuln:  true,
		},
		{
			name:      "excluding resource omits both",
			allowlist: []string{"impact", "support_lifecycle", "vulnerabilities"},
			wantRes:   false,
			wantLC:    false,
			wantVuln:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			scorer := &fakeScorer{}
			svc := newService(t, scorer, Options{FieldAllowlist: tt.allowlist})

			input := []engine.Recommendation{base()}
			_, err := svc.Score(context.Background(), input, false)
			require.NoError(t, err)

			sent := scorer.sentRecommendations()
			require.Len(t, sent, 1)

			if !tt.wantRes {
				assert.Nil(t, sent[0].GetResource())
				return
			}
			res := sent[0].GetResource()
			require.NotNil(t, res)
			if tt.wantLC {
				assert.NotNil(t, res.GetSupportLifecycle())
			} else {
				assert.Nil(t, res.GetSupportLifecycle())
			}
			if tt.wantVuln {
				require.NotNil(t, res.GetVulnerabilities())
				require.NotNil(t, res.GetVulnerabilities().Critical)
				assert.Equal(t, int32(0), res.GetVulnerabilities().GetCritical())
			} else {
				assert.Nil(t, res.GetVulnerabilities())
			}

			// Source recommendation must remain intact.
			assert.NotNil(t, input[0].ResourceInfo.SupportLifecycle)
			assert.NotNil(t, input[0].ResourceInfo.Vulnerabilities)
		})
	}
}

func TestScore_NoLifecycleOrVulnerabilitiesUnchanged(t *testing.T) {
	t.Parallel()

	scorer := &fakeScorer{}
	svc := newService(t, scorer, Options{})
	_, err := svc.Score(context.Background(), []engine.Recommendation{rec("rec-plain", "i-plain")}, false)
	require.NoError(t, err)

	sent := scorer.sentRecommendations()
	require.Len(t, sent, 1)
	res := sent[0].GetResource()
	require.NotNil(t, res)
	assert.Nil(t, res.GetSupportLifecycle())
	assert.Nil(t, res.GetVulnerabilities())
}

func TestScore_LifecycleTextFollowsTheIdentifierMode(t *testing.T) {
	t.Parallel()

	for _, mode := range []string{
		config.ScoringIdentifierPseudonymized, config.ScoringIdentifierOmitted, config.ScoringIdentifierRaw,
	} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()

			r := rec("rec-mask", "i-mask")
			r.ResourceInfo.Name = "orders-db"
			r.ResourceInfo.SupportLifecycle = support.FromProto(&pbc.SupportLifecycle{
				Product:      "mysql-orders-db",
				Version:      "5.7-i-mask",
				CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
			})
			scorer := &fakeScorer{}
			_, err := newService(t, scorer, Options{IdentifierMode: mode}).
				Score(context.Background(), []engine.Recommendation{r}, false)
			require.NoError(t, err)

			sent := scorer.sentRecommendations()
			require.Len(t, sent, 1)
			lifecycle := sent[0].GetResource().GetSupportLifecycle()
			wantProduct, wantVersion := "", ""
			if mode == config.ScoringIdentifierRaw {
				wantProduct, wantVersion = "mysql-orders-db", "5.7-i-mask"
			}
			assert.Equal(t, wantProduct, lifecycle.GetProduct())
			assert.Equal(t, wantVersion, lifecycle.GetVersion())
			assert.Equal(t, pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, lifecycle.GetCurrentPhase())
			assert.Equal(t, "mysql-orders-db", r.ResourceInfo.SupportLifecycle.ToProto().GetProduct())
		})
	}
}
