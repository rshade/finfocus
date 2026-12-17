package viewmodel

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/rshade/finfocus/internal/engine"
)

func TestBuildAnomalyDisplay(t *testing.T) {
	t.Parallel()

	period := engine.DateRange{
		Start: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		End:   time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC),
	}
	tests := []struct {
		name    string
		anomaly engine.Anomaly
		want    AnomalyDisplay
	}{
		{
			name: "overspend in USD",
			anomaly: engine.Anomaly{
				Period: period, Baseline: 720, Observed: 1080, Deviation: 360, PercentDrift: 50, Currency: "USD",
			},
			want: AnomalyDisplay{
				Baseline: "$720.00", Observed: "$1,080.00", Deviation: "+$360.00",
				Drift: "+50.0%", Period: "Oct 1 – Oct 11, 2026",
			},
		},
		{
			name: "underspend keeps the sign",
			anomaly: engine.Anomaly{
				Period: period, Baseline: 500, Observed: 300, Deviation: -200, PercentDrift: -40, Currency: "USD",
			},
			want: AnomalyDisplay{
				Baseline: "$500.00", Observed: "$300.00", Deviation: "-$200.00",
				Drift: "-40.0%", Period: "Oct 1 – Oct 11, 2026",
			},
		},
		{
			name: "euro uses its own symbol",
			anomaly: engine.Anomaly{
				Period: period, Baseline: 1000, Observed: 1234.5, Deviation: 234.5,
				PercentDrift: 23.46, Currency: "EUR",
			},
			want: AnomalyDisplay{
				Baseline: "€1,000.00", Observed: "€1,234.50", Deviation: "+€234.50",
				Drift: "+23.5%", Period: "Oct 1 – Oct 11, 2026",
			},
		},
		{
			name: "missing currency falls back to dollars",
			anomaly: engine.Anomaly{
				Period: period, Baseline: 10, Observed: 20, Deviation: 10, PercentDrift: 100,
			},
			want: AnomalyDisplay{
				Baseline: "$10.00", Observed: "$20.00", Deviation: "+$10.00",
				Drift: "+100.0%", Period: "Oct 1 – Oct 11, 2026",
			},
		},
		{
			name: "zero period is empty",
			anomaly: engine.Anomaly{
				Baseline: 100, Observed: 150, Deviation: 50, PercentDrift: 50, Currency: "USD",
			},
			want: AnomalyDisplay{
				Baseline: "$100.00", Observed: "$150.00", Deviation: "+$50.00", Drift: "+50.0%",
			},
		},
		{
			name: "a zero-baseline robust-median row has no defined drift",
			anomaly: engine.Anomaly{
				Period: period, Baseline: 0, Observed: 90, Deviation: 90, Currency: "USD",
				Method: engine.AnomalyMethodRobustMedian,
			},
			want: AnomalyDisplay{
				Baseline: "$0.00", Observed: "$90.00", Deviation: "+$90.00",
				Drift: unavailableAnomalyDrift, Period: "Oct 1 – Oct 11, 2026",
			},
		},
		{
			name: "period across a year boundary names both years",
			anomaly: engine.Anomaly{
				Period: engine.DateRange{
					Start: time.Date(2025, 12, 28, 0, 0, 0, 0, time.UTC),
					End:   time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC),
				},
				Baseline: 100, Observed: 150, Deviation: 50, PercentDrift: 50, Currency: "USD",
			},
			want: AnomalyDisplay{
				Baseline: "$100.00", Observed: "$150.00", Deviation: "+$50.00",
				Drift: "+50.0%", Period: "Dec 28, 2025 – Jan 4, 2026",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, BuildAnomalyDisplay(tt.anomaly, false))
		})
	}
}

func TestAnomalySummary(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "2 of 10 resources", AnomalySummary(2, 10))
	assert.Equal(t, "0 of 0 resources", AnomalySummary(0, 0))
}

func TestBuildAnomalyDisplay_Vendor(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	vendorRow := engine.Anomaly{
		Resource: "urn:db", Period: engine.DateRange{Start: start, End: end},
		Baseline: 40, Observed: 120, Deviation: 80, PercentDrift: 200,
		Method: engine.AnomalyMethodVendor, Source: "flexera", Currency: "USD",
		Vendor: &engine.VendorAnomalyDetail{RecommendationID: "anom-1"},
	}

	t.Run("method label only when the table shows the column", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "vendor (flexera)", BuildAnomalyDisplay(vendorRow, true).Method)
		assert.Empty(t, BuildAnomalyDisplay(vendorRow, false).Method)

		won := engine.Anomaly{
			Method:      engine.AnomalyMethodRobustMedian,
			Baseline:    2,
			AlsoFlagged: []engine.Anomaly{vendorRow},
		}
		assert.Equal(t, "robust-median +vendor", BuildAnomalyDisplay(won, true).Method)
	})

	t.Run("an ongoing window", func(t *testing.T) {
		t.Parallel()
		ongoing := vendorRow
		ongoing.Vendor = &engine.VendorAnomalyDetail{Ongoing: true}
		ongoing.Period.End = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
		assert.Equal(t, "Dec 1, 2026 – ongoing", BuildAnomalyDisplay(ongoing, false).Period)
		assert.Equal(t, "Dec 1 – Dec 3, 2026", BuildAnomalyDisplay(vendorRow, false).Period)

		lastYear := ongoing
		lastYear.Period.Start = time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)
		assert.Equal(t, "Dec 1, 2025 – ongoing", BuildAnomalyDisplay(lastYear, false).Period,
			"an ongoing window names its start year, as the CLI does")
	})

	t.Run("a zero expected cost has no percent", func(t *testing.T) {
		t.Parallel()
		zero := vendorRow
		zero.Baseline, zero.Deviation, zero.PercentDrift = 0, 120, 0
		assert.Equal(t, "n/a", BuildAnomalyDisplay(zero, false).Drift)
	})

	t.Run("outside rows name their scope", func(t *testing.T) {
		t.Parallel()
		dims := vendorRow
		dims.Resource = ""
		dims.Scope = engine.AnomalyScopeOutsideStack
		dims.Vendor = &engine.VendorAnomalyDetail{Dimensions: map[string]string{
			"service": "Amazon EC2", "account": "123456789012",
		}}
		assert.Equal(t, "account=123456789012 service=Amazon EC2", BuildAnomalyDisplay(dims, false).Scope)

		resource := vendorRow
		resource.Resource = "i-not-in-stack"
		resource.Scope = engine.AnomalyScopeOutsideStack
		assert.Equal(t, "i-not-in-stack", BuildAnomalyDisplay(resource, false).Scope)

		assert.Empty(t, BuildAnomalyDisplay(vendorRow, false).Scope, "a stack row has no scope text")
	})
}

func TestAnomalyNotes(t *testing.T) {
	t.Parallel()

	assert.Nil(t, AnomalyNotes(nil))
	assert.Equal(t, []string{
		"Vendor anomalies unavailable: a plugin's recommendations call failed.",
		"Skipped 1 vendor anomaly without anomaly detail.",
		"Skipped 3 vendor anomalies without both expected and observed cost.",
	}, AnomalyNotes(&engine.VendorAnomalyStatus{Unavailable: true, SkippedNoDetail: 1, SkippedMissingCost: 3}))
}

func TestAnomalyStatusLine(t *testing.T) {
	t.Parallel()

	notes := []string{"Skipped 1 vendor anomaly without anomaly detail."}
	tests := []struct {
		name         string
		shown, total int
		notes        []string
		want         string
	}{
		{"rows without notes", 2, 7, nil, "2 of 7 resources"},
		{"rows with notes", 1, 10, notes, "1 of 10 resources. Skipped 1 vendor anomaly without anomaly detail."},
		{"empty list", 0, 49, nil, "No anomalies found (0 of 49 resources)."},
		{"empty list with notes", 0, 3, notes,
			"No anomalies found (0 of 3 resources). Skipped 1 vendor anomaly without anomaly detail."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, AnomalyStatusLine(tt.shown, tt.total, tt.notes))
		})
	}
}
