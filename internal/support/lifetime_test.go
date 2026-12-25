package support

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

func float64Ptr(v float64) *float64 { return &v }

func TestCalculateLifetimeCost(t *testing.T) {
	t.Parallel()

	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	extStart := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	extYear2 := time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC)
	eolStart := time.Date(2029, 1, 1, 0, 0, 0, 0, time.UTC)

	crossingLC := FromProto(&pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
		Phases: []*pbc.SupportPhaseWindow{
			{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
				Start:       timestamppb.New(base),
				End:         timestamppb.New(extStart),
				MonthlyCost: float64Ptr(100),
			},
			{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
				Start:       timestamppb.New(extStart),
				End:         timestamppb.New(extYear2),
				MonthlyCost: float64Ptr(150),
			},
			{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
				Start:       timestamppb.New(extYear2),
				End:         timestamppb.New(eolStart),
				MonthlyCost: float64Ptr(250),
			},
			{
				Phase: pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE,
				Start: timestamppb.New(eolStart),
			},
		},
	})
	require.NotNil(t, crossingLC)

	missingPriceLC := FromProto(&pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
		Phases: []*pbc.SupportPhaseWindow{
			{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
				Start:       timestamppb.New(base),
				End:         timestamppb.New(extStart),
				MonthlyCost: float64Ptr(100),
			},
			{
				Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
				Start: timestamppb.New(extStart),
				End:   timestamppb.New(extYear2),
			},
			{
				Phase: pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE,
				Start: timestamppb.New(extYear2),
			},
		},
	})
	require.NotNil(t, missingPriceLC)

	zeroPriceLC := FromProto(&pbc.SupportLifecycle{
		CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
		Phases: []*pbc.SupportPhaseWindow{
			{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
				Start:       timestamppb.New(base),
				End:         timestamppb.New(extStart),
				MonthlyCost: float64Ptr(0),
			},
			{
				Phase:       pbc.SupportPhase_SUPPORT_PHASE_EXTENDED,
				Start:       timestamppb.New(extStart),
				MonthlyCost: float64Ptr(50),
			},
		},
	})
	require.NotNil(t, zeroPriceLC)

	currentOnly := func(phase pbc.SupportPhase) *Lifecycle {
		return FromProto(&pbc.SupportLifecycle{CurrentPhase: phase})
	}

	tests := []struct {
		name        string
		monthlyCost float64
		lc          *Lifecycle
		now         time.Time
		horizon     int
		want        LifetimeCost
		wantErr     error
		errContains string
	}{
		{
			name:        "zero horizon rejected",
			monthlyCost: 100,
			lc:          nil,
			now:         base,
			horizon:     0,
			wantErr:     ErrInvalidHorizon,
			errContains: "got 0",
		},
		{
			name:        "negative horizon rejected",
			monthlyCost: 100,
			lc:          crossingLC,
			now:         base,
			horizon:     -6,
			wantErr:     ErrInvalidHorizon,
			errContains: "got -6",
		},
		{
			name:        "no lifecycle data falls back to monthly cost times horizon",
			monthlyCost: 100,
			lc:          nil,
			now:         base,
			horizon:     DefaultLifetimeHorizonMonths,
			want: LifetimeCost{
				EstimatedMonths: 36,
				EstimatedCost:   3600,
				TotalCost:       3600,
				HorizonMonths:   36,
				UsedLifecycle:   false,
				EndDate:         nil,
			},
		},
		{
			name:        "crosses standard into two extended tiers ending at EOL",
			monthlyCost: 100,
			lc:          crossingLC,
			now:         base,
			horizon:     48,
			want: LifetimeCost{
				StandardMonths: 12,
				StandardCost:   1200,
				ExtendedMonths: 24,
				ExtendedCost:   4800, // 12*150 + 12*250
				TotalCost:      6000,
				HorizonMonths:  48,
				UsedLifecycle:  true,
				EndDate:        &eolStart,
			},
		},
		{
			name:        "horizon caps before EOL inside extended support",
			monthlyCost: 100,
			lc:          crossingLC,
			now:         base,
			horizon:     18,
			want: LifetimeCost{
				StandardMonths: 12,
				StandardCost:   1200,
				ExtendedMonths: 6,
				ExtendedCost:   900, // 6*150
				TotalCost:      2100,
				HorizonMonths:  18,
				UsedLifecycle:  true,
				EndDate:        &eolStart,
			},
		},
		{
			name:        "already in extended support",
			monthlyCost: 150,
			lc:          crossingLC,
			now:         time.Date(2027, 7, 1, 0, 0, 0, 0, time.UTC),
			horizon:     36,
			want: LifetimeCost{
				StandardMonths: 0,
				StandardCost:   0,
				ExtendedMonths: 18,
				ExtendedCost:   3900, // 6*150 + 12*250
				TotalCost:      3900,
				HorizonMonths:  36,
				UsedLifecycle:  true,
				EndDate:        &eolStart,
			},
		},
		{
			name:        "already past EOL returns zero cost",
			monthlyCost: 100,
			lc:          crossingLC,
			now:         time.Date(2029, 6, 1, 0, 0, 0, 0, time.UTC),
			horizon:     36,
			want: LifetimeCost{
				StandardMonths: 0,
				StandardCost:   0,
				ExtendedMonths: 0,
				ExtendedCost:   0,
				TotalCost:      0,
				HorizonMonths:  36,
				UsedLifecycle:  true,
				EndDate:        &eolStart,
			},
		},
		{
			name:        "a phase with no price keeps the quoted price as an estimate",
			monthlyCost: 120,
			lc:          missingPriceLC,
			now:         base,
			horizon:     36,
			want: LifetimeCost{
				StandardMonths:  12,
				StandardCost:    1440,
				EstimatedMonths: 12,
				EstimatedCost:   1440, // 12*120
				TotalCost:       2880,
				HorizonMonths:   36,
				UsedLifecycle:   true,
				EndDate:         &extYear2,
			},
		},
		{
			name:        "a price never goes below zero",
			monthlyCost: 20,
			lc: FromProto(&pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{
				{
					Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, Start: timestamppb.New(base),
					End: timestamppb.New(base.AddDate(0, 1, 0)), MonthlyCost: new(100.0),
				},
				{
					Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: timestamppb.New(base.AddDate(0, 1, 0)),
					MonthlyCost: new(50.0),
				},
			}}),
			now:     base,
			horizon: 3,
			want: LifetimeCost{
				StandardMonths: 1, StandardCost: 20, ExtendedMonths: 2, TotalCost: 20,
				HorizonMonths: 3, UsedLifecycle: true,
			},
		},
		{
			name:        "a window with no price keeps the stepped-up price before it",
			monthlyCost: 100,
			lc: FromProto(&pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{
				{
					Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, Start: timestamppb.New(base),
					End: timestamppb.New(base.AddDate(0, 1, 0)), MonthlyCost: new(100.0),
				},
				{
					Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: timestamppb.New(base.AddDate(0, 1, 0)),
					End: timestamppb.New(base.AddDate(0, 2, 0)), MonthlyCost: new(150.0),
				},
				{Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: timestamppb.New(base.AddDate(0, 2, 0))},
			}}),
			now:     base,
			horizon: 3,
			want: LifetimeCost{
				StandardMonths: 1, StandardCost: 100, ExtendedMonths: 1, ExtendedCost: 150,
				EstimatedMonths: 1, EstimatedCost: 150, TotalCost: 400, HorizonMonths: 3, UsedLifecycle: true,
			},
		},
		{
			name:        "explicit zero price is respected",
			monthlyCost: 0,
			lc:          zeroPriceLC,
			now:         base,
			horizon:     24,
			want: LifetimeCost{
				StandardMonths: 12,
				StandardCost:   0,
				ExtendedMonths: 12,
				ExtendedCost:   600, // 12*50
				TotalCost:      600,
				HorizonMonths:  24,
				UsedLifecycle:  true,
				EndDate:        nil,
			},
		},
		{
			name:        "a quoted price above the window price moves by the window step",
			monthlyCost: 112,
			lc:          crossingLC,
			now:         base,
			horizon:     13,
			want: LifetimeCost{
				StandardMonths: 12, StandardCost: 1344, ExtendedMonths: 1, ExtendedCost: 162, TotalCost: 1506,
				HorizonMonths: 13, UsedLifecycle: true, EndDate: &eolStart,
			},
		},
		{
			name:        "current phase alone: end of life costs nothing",
			monthlyCost: 100,
			lc:          currentOnly(pbc.SupportPhase_SUPPORT_PHASE_END_OF_LIFE),
			now:         base,
			horizon:     36,
			want:        LifetimeCost{HorizonMonths: 36, UsedLifecycle: true},
		},
		{
			name:        "current phase alone: extended is an estimate",
			monthlyCost: 100,
			lc:          currentOnly(pbc.SupportPhase_SUPPORT_PHASE_EXTENDED),
			now:         base,
			horizon:     36,
			want: LifetimeCost{
				EstimatedMonths: 36, EstimatedCost: 3600, TotalCost: 3600, HorizonMonths: 36, UsedLifecycle: true,
			},
		},
		{
			name:        "months in one unpriced window keep the quoted price and its phase",
			monthlyCost: 100,
			lc: FromProto(&pbc.SupportLifecycle{Phases: []*pbc.SupportPhaseWindow{
				{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, Start: timestamppb.New(base)},
			}}),
			now:     base,
			horizon: 3,
			want: LifetimeCost{
				StandardMonths: 3, StandardCost: 300, TotalCost: 300, HorizonMonths: 3, UsedLifecycle: true,
			},
		},
		{
			name:        "the current phase holds until the first dated window and not after the last",
			monthlyCost: 100,
			lc: FromProto(&pbc.SupportLifecycle{
				CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
				Phases: []*pbc.SupportPhaseWindow{
					{
						Phase: pbc.SupportPhase_SUPPORT_PHASE_EXTENDED, Start: timestamppb.New(base.AddDate(0, 2, 0)),
						End: timestamppb.New(base.AddDate(0, 3, 0)), MonthlyCost: new(150.0),
					},
				},
			}),
			now:     base,
			horizon: 5,
			want: LifetimeCost{
				StandardMonths: 2, StandardCost: 200, EstimatedMonths: 3, EstimatedCost: 300, TotalCost: 500,
				HorizonMonths: 5, UsedLifecycle: true,
			},
		},
		{
			name:        "months after the last known window are estimated",
			monthlyCost: 100,
			lc: FromProto(&pbc.SupportLifecycle{
				CurrentPhase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD,
				Phases: []*pbc.SupportPhaseWindow{
					{Phase: pbc.SupportPhase_SUPPORT_PHASE_STANDARD, End: timestamppb.New(extStart)},
				},
			}),
			now:     base,
			horizon: 14,
			want: LifetimeCost{
				StandardMonths: 12, StandardCost: 1200, EstimatedMonths: 2, EstimatedCost: 200, TotalCost: 1400,
				HorizonMonths: 14, UsedLifecycle: true,
			},
		},
		{
			name:        "horizon past the maximum rejected",
			horizon:     MaxLifetimeHorizonMonths + 1,
			wantErr:     ErrInvalidHorizon,
			errContains: "got 121",
		},
		{
			name:        "month-end clamping does not skip February",
			monthlyCost: 100,
			lc:          crossingLC,
			now:         time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC),
			horizon:     14,
			want: LifetimeCost{
				StandardMonths: 12,
				StandardCost:   1200,
				ExtendedMonths: 2,
				ExtendedCost:   300,
				TotalCost:      1500,
				HorizonMonths:  14,
				UsedLifecycle:  true,
				EndDate:        &eolStart,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := CalculateLifetimeCost(tc.monthlyCost, tc.lc, tc.now, tc.horizon)
			if tc.wantErr != nil {
				require.Error(t, err)
				assert.ErrorIs(t, err, tc.wantErr)
				if tc.errContains != "" {
					assert.Contains(t, err.Error(), tc.errContains)
				}
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want.StandardMonths, got.StandardMonths)
			assert.InDelta(t, tc.want.StandardCost, got.StandardCost, 1e-9)
			assert.Equal(t, tc.want.ExtendedMonths, got.ExtendedMonths)
			assert.InDelta(t, tc.want.ExtendedCost, got.ExtendedCost, 1e-9)
			assert.Equal(t, tc.want.EstimatedMonths, got.EstimatedMonths)
			assert.InDelta(t, tc.want.EstimatedCost, got.EstimatedCost, 1e-9)
			assert.InDelta(t, tc.want.TotalCost, got.TotalCost, 1e-9)
			assert.Equal(t, tc.want.HorizonMonths, got.HorizonMonths)
			assert.Equal(t, tc.want.UsedLifecycle, got.UsedLifecycle)
			if tc.want.EndDate == nil {
				assert.Nil(t, got.EndDate)
			} else {
				require.NotNil(t, got.EndDate)
				assert.True(t, tc.want.EndDate.Equal(*got.EndDate), "expected %s, got %s", tc.want.EndDate, got.EndDate)
			}
		})
	}
}
