package engine

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/history"
)

func TestSelectAnomalies_MethodPrecedence(t *testing.T) {
	t.Parallel()

	const urn = "urn:precedence"
	spike := dailyAmounts(urn, "USD", methodBaseline(medianFixture+137.5))

	tests := []struct {
		name        string
		statistical bool
		vendor      bool
		drift       bool
		wantMethod  string
		wantFlagged int
	}{
		{name: "robust-median alone", statistical: true, wantMethod: AnomalyMethodRobustMedian},
		{name: "vendor alone", vendor: true, wantMethod: AnomalyMethodVendor},
		{name: "drift alone", drift: true, wantMethod: AnomalyMethodDrift},
		{
			name: "robust-median over vendor", statistical: true, vendor: true,
			wantMethod: AnomalyMethodRobustMedian, wantFlagged: 1,
		},
		{name: "robust-median over drift", statistical: true, drift: true, wantMethod: AnomalyMethodRobustMedian},
		{name: "vendor over drift", vendor: true, drift: true, wantMethod: AnomalyMethodVendor},
		{
			name: "robust-median over vendor and drift", statistical: true, vendor: true, drift: true,
			wantMethod: AnomalyMethodRobustMedian, wantFlagged: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			row := OverviewRow{URN: urn, Type: "aws:ec2/instance:Instance"}
			if tt.drift {
				row = driftAnomalyRow(urn, 50)
			}
			var series []history.DailyPoint
			if tt.statistical {
				series = spike
			}
			var vendor *VendorRecommendations
			if tt.vendor {
				vendor = vendorInput(vendorRec("anom-1", urn, 40, 120))
			}

			report := SelectAnomalies([]OverviewRow{row}, series, vendor)

			require.Len(t, report.Anomalies, 1, "a resource is listed once")
			got := report.Anomalies[0]
			assert.Equal(t, tt.wantMethod, got.Method)
			assert.Len(t, got.AlsoFlagged, tt.wantFlagged)
			for _, flagged := range got.AlsoFlagged {
				assert.Equal(t, AnomalyMethodVendor, flagged.Method)
			}
		})
	}
}

func TestSelectAnomalies_StrongestVendorAnomalyIsListed(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		recs        func() []Recommendation
		wantListed  string
		wantFlagged []string
	}{
		{
			name: "largest absolute deviation wins, a negative one included",
			recs: func() []Recommendation {
				drop := vendorRec("anom-drop", vendorDBURN, 200, 20) // -180
				return []Recommendation{vendorRec("anom-small", vendorDBURN, 40, 60), drop}
			},
			wantListed:  "anom-drop",
			wantFlagged: []string{"anom-small"},
		},
		{
			name: "an equal deviation goes to the lower currency code",
			recs: func() []Recommendation {
				usd := vendorRec("anom-a", vendorDBURN, 40, 120)
				eur := vendorRec("anom-b", vendorDBURN, 40, 120)
				eur.Currency = "EUR"
				return []Recommendation{usd, eur}
			},
			wantListed:  "anom-b",
			wantFlagged: []string{"anom-a"},
		},
		{
			name: "then the lower recommendation id",
			recs: func() []Recommendation {
				return []Recommendation{
					vendorRec("anom-z", vendorDBURN, 40, 120),
					vendorRec("anom-m", vendorDBURN, 40, 120),
					vendorRec("anom-c", vendorDBURN, 40, 120),
				}
			},
			wantListed:  "anom-c",
			wantFlagged: []string{"anom-m", "anom-z"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			report := SelectAnomalies(vendorStackRows(), nil, vendorInput(tt.recs()...))

			require.Len(t, report.Anomalies, 1)
			got := report.Anomalies[0]
			assert.Equal(t, tt.wantListed, got.Vendor.RecommendationID)
			flagged := make([]string, 0, len(got.AlsoFlagged))
			for _, a := range got.AlsoFlagged {
				flagged = append(flagged, a.Vendor.RecommendationID)
				assert.Empty(t, a.AlsoFlagged, "a flagged anomaly never nests further")
			}
			assert.Equal(t, tt.wantFlagged, flagged)
		})
	}
}

func TestSelectAnomalies_VendorOrderDoesNotChangeTheReport(t *testing.T) {
	t.Parallel()

	a := vendorRec("anom-a", vendorDBURN, 40, 120)
	b := vendorRec("anom-b", vendorDBURN, 10, 200)
	c := vendorRec("anom-c", vendorWebURN, 1, 9)

	forward := SelectAnomalies(vendorStackRows(), nil, vendorInput(a, b, c))
	reverse := SelectAnomalies(vendorStackRows(), nil, vendorInput(c, b, a))

	assert.Equal(t, forward, reverse)
}

func TestSelectAnomalies_RobustMedianWinnerKeepsVendorDetail(t *testing.T) {
	t.Parallel()

	const urn = "urn:both"
	series := dailyAmounts(urn, "USD", methodBaseline(medianFixture+137.5))
	rows := []OverviewRow{{URN: urn, Type: "aws:ec2/instance:Instance"}}

	report := SelectAnomalies(rows, series, vendorInput(vendorRec("anom-1", urn, 40, 120)))

	require.Len(t, report.Anomalies, 1)
	got := report.Anomalies[0]
	assert.Equal(t, AnomalyMethodRobustMedian, got.Method)
	assert.Nil(t, got.Vendor, "the listed row is FinFocus's own")
	require.Len(t, got.AlsoFlagged, 1)
	flagged := got.AlsoFlagged[0]
	assert.Equal(t, urn, flagged.Resource)
	assert.Equal(t, "flexera", flagged.Source)
	assert.InDelta(t, 80.0, flagged.Deviation, 1e-9)
	require.NotNil(t, flagged.Vendor)
	assert.Equal(t, "anom-1", flagged.Vendor.RecommendationID)
	assert.Equal(t, "robust-median +vendor", got.MethodLabel())
}

// TestSelectAnomalies_SameIDFromTwoPluginsIsDeterministic pins the source as
// the last tie-break: two plugins sending one id with equal amounts give the
// same report in either order, for a stack resource and outside the stack.
func TestSelectAnomalies_SameIDFromTwoPluginsIsDeterministic(t *testing.T) {
	t.Parallel()

	fromSource := func(source, resource string) Recommendation {
		r := vendorRec("anom-1", resource, 40, 120)
		r.Source = source
		return r
	}
	a, b := fromSource("apptio", vendorDBURN), fromSource("flexera", vendorDBURN)
	outA, outB := fromSource("apptio", "i-elsewhere"), fromSource("flexera", "i-elsewhere")

	forward := SelectAnomalies(vendorStackRows(), nil, vendorInput(a, b, outA, outB))
	reverse := SelectAnomalies(vendorStackRows(), nil, vendorInput(b, a, outB, outA))

	assert.Equal(t, forward, reverse)
	require.Len(t, forward.Anomalies, 1)
	assert.Equal(t, "apptio", forward.Anomalies[0].Source)
	require.Len(t, forward.Anomalies[0].AlsoFlagged, 1, "both anomalies are kept")
	require.Len(t, forward.OutsideStack, 2)
	assert.Equal(t, "apptio", forward.OutsideStack[0].Source)
}
