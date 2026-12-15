package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func vendorWindowStart() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }

func vendorWindowEnd() time.Time { return time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC) }

func vendorAsOf() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) }

const (
	vendorDBURN   = "urn:pulumi:dev::app::aws:rds/instance:Instance::db"
	vendorWebURN  = "urn:pulumi:dev::app::aws:ec2/instance:Instance::web"
	vendorDBCloud = "db-instance-1"
)

// vendorRec is an ANOMALY recommendation with a full anomaly detail for
// resourceID; expected and observed are the vendor's window totals.
func vendorRec(id, resourceID string, expected, observed float64) Recommendation {
	start, end := vendorWindowStart(), vendorWindowEnd()
	detected := vendorWindowEnd().Add(time.Hour)
	deviation := 4.2
	return Recommendation{
		ID:         id,
		ResourceID: resourceID,
		Type:       "RECOMMENDATION_ACTION_TYPE_INVESTIGATE",
		Category:   recommendationCategoryAnomaly,
		Source:     "flexera",
		Currency:   "USD",
		ActionDetail: &RecommendationActionDetail{Anomaly: &AnomalyActionDetail{
			WindowStart:     &start,
			WindowEnd:       &end,
			DetectedAt:      &detected,
			ExpectedCost:    &expected,
			ObservedCost:    &observed,
			Deviation:       &deviation,
			DeviationUnit:   "stddev",
			DetectionMethod: "ai_model",
			AnomalyType:     "cost spike",
			Metric:          "BilledCost",
		}},
	}
}

// vendorInput does the caller's locate step before SelectAnomalies runs: a
// cloud id is matched against the whole vendor stack, and a resource id that
// is a URN is an exact URN match whatever rows a test selects from.
func vendorInput(recs ...Recommendation) *VendorRecommendations {
	LocateRecommendations(recs, vendorStackRows())
	for i := range recs {
		if recs[i].URN == "" && strings.HasPrefix(recs[i].ResourceID, "urn:") {
			recs[i].URN = recs[i].ResourceID
		}
	}
	return &VendorRecommendations{Recommendations: recs, AsOf: vendorAsOf()}
}

// vendorStackRows are two stack rows with no drift of their own.
func vendorStackRows() []OverviewRow {
	return []OverviewRow{
		{URN: vendorDBURN, Type: "aws:rds/instance:Instance", ResourceID: vendorDBCloud},
		{URN: vendorWebURN, Type: "aws:ec2/instance:Instance", ResourceID: "i-web"},
	}
}

func TestSelectAnomalies_VendorRow(t *testing.T) {
	t.Parallel()

	t.Run("a vendor anomaly for a stack URN is listed with the vendor's figures", func(t *testing.T) {
		t.Parallel()
		report := SelectAnomalies(vendorStackRows(), nil, vendorInput(vendorRec("anom-1", vendorDBURN, 40, 120)))

		assert.Equal(t, 2, report.Considered)
		require.Len(t, report.Anomalies, 1)
		got := report.Anomalies[0]
		assert.Equal(t, vendorDBURN, got.Resource)
		assert.Equal(t, "aws:rds/instance:Instance", got.Type)
		assert.Equal(t, AnomalyMethodVendor, got.Method)
		assert.Equal(t, AnomalySeverityWarning, got.Severity)
		assert.Equal(t, "flexera", got.Source)
		assert.InDelta(t, 40.0, got.Baseline, 1e-9)
		assert.InDelta(t, 120.0, got.Observed, 1e-9)
		assert.InDelta(t, 80.0, got.Deviation, 1e-9)
		assert.InDelta(t, 200.0, got.PercentDrift, 1e-9)
		assert.Equal(t, "USD", got.Currency)
		assert.Equal(t, DateRange{Start: vendorWindowStart(), End: vendorWindowEnd()}, got.Period)
		assert.Empty(t, got.Scope)
		require.NotNil(t, got.Vendor)
		assert.Equal(t, "anom-1", got.Vendor.RecommendationID)
		assert.Equal(t, vendorDBURN, got.Vendor.ResourceID)
		assert.Equal(t, "ai_model", got.Vendor.DetectionMethod)
		assert.Equal(t, "cost spike", got.Vendor.AnomalyType)
		assert.Equal(t, "BilledCost", got.Vendor.Metric)
		require.NotNil(t, got.Vendor.Deviation)
		assert.InDelta(t, 4.2, *got.Vendor.Deviation, 1e-9, "the vendor's own deviation is kept, not the currency gap")
		assert.Equal(t, "stddev", got.Vendor.DeviationUnit)
		assert.False(t, got.Vendor.Ongoing)
		assert.Nil(t, report.Vendor, "nothing was skipped or unavailable")
		assert.Empty(t, report.OutsideStack)
	})

	t.Run("a unique cloud id matches the stack resource", func(t *testing.T) {
		t.Parallel()
		report := SelectAnomalies(vendorStackRows(), nil, vendorInput(vendorRec("anom-1", vendorDBCloud, 40, 120)))

		require.Len(t, report.Anomalies, 1)
		assert.Equal(t, vendorDBURN, report.Anomalies[0].Resource)
		assert.Equal(t, vendorDBCloud, report.Anomalies[0].Vendor.ResourceID)
	})

	t.Run("an earlier located URN is used as it is", func(t *testing.T) {
		t.Parallel()
		rec := vendorRec("anom-1", "arn:aws:rds:us-east-1:1:db:db", 40, 120)
		rec.URN = vendorDBURN
		report := SelectAnomalies(vendorStackRows(), nil,
			&VendorRecommendations{Recommendations: []Recommendation{rec}, AsOf: vendorAsOf()})

		require.Len(t, report.Anomalies, 1)
		assert.Equal(t, vendorDBURN, report.Anomalies[0].Resource)
	})

	t.Run("a zero expected cost leaves the percent out", func(t *testing.T) {
		t.Parallel()
		report := SelectAnomalies(vendorStackRows(), nil, vendorInput(vendorRec("anom-1", vendorDBURN, 0, 15)))

		require.Len(t, report.Anomalies, 1)
		got := report.Anomalies[0]
		assert.InDelta(t, 15.0, got.Deviation, 1e-9)
		assert.Zero(t, got.PercentDrift)
		assert.False(t, got.HasPercentDrift())
		data, err := json.Marshal(got)
		require.NoError(t, err)
		assert.NotContains(t, string(data), "percentDrift")
	})

	t.Run("a blank currency is USD", func(t *testing.T) {
		t.Parallel()
		rec := vendorRec("anom-1", vendorDBURN, 40, 120)
		rec.Currency = ""
		report := SelectAnomalies(vendorStackRows(), nil, vendorInput(rec))

		require.Len(t, report.Anomalies, 1)
		assert.Equal(t, "USD", report.Anomalies[0].Currency)
	})

	t.Run("an ongoing window ends at the list time and says so", func(t *testing.T) {
		t.Parallel()
		rec := vendorRec("anom-1", vendorDBURN, 40, 120)
		rec.ActionDetail.Anomaly.WindowEnd = nil
		report := SelectAnomalies(vendorStackRows(), nil, vendorInput(rec))

		require.Len(t, report.Anomalies, 1)
		got := report.Anomalies[0]
		assert.Equal(t, DateRange{Start: vendorWindowStart(), End: vendorAsOf()}, got.Period)
		assert.True(t, got.Vendor.Ongoing)
	})

	t.Run("a row FinFocus cannot price still gets its vendor row", func(t *testing.T) {
		t.Parallel()
		rows := vendorStackRows()
		rows[0].Status = StatusDeleting
		rows[1].Error = &OverviewRowError{ErrorType: ErrorTypeNetwork, Message: "timeout"}
		rows[1].ProjectedPricingFailed = true
		report := SelectAnomalies(rows, nil, vendorInput(
			vendorRec("anom-1", vendorDBURN, 40, 120),
			vendorRec("anom-2", vendorWebURN, 10, 30),
		))

		assert.Equal(t, []string{vendorDBURN, vendorWebURN}, anomalyResources(report.Anomalies))
	})
}

func TestSelectAnomalies_VendorSkips(t *testing.T) {
	t.Parallel()

	noDetail := vendorRec("no-detail", vendorDBURN, 40, 120)
	noDetail.ActionDetail = nil
	noStart := vendorRec("no-start", vendorDBURN, 40, 120)
	noStart.ActionDetail.Anomaly.WindowStart = nil
	noExpected := vendorRec("no-expected", vendorDBURN, 40, 120)
	noExpected.ActionDetail.Anomaly.ExpectedCost = nil
	noObserved := vendorRec("no-observed", vendorWebURN, 40, 120)
	noObserved.ActionDetail.Anomaly.ObservedCost = nil
	cost := vendorRec("cost-rec", vendorDBURN, 40, 120)
	cost.Category = "RECOMMENDATION_CATEGORY_COST"

	report := SelectAnomalies(vendorStackRows(), nil, vendorInput(noDetail, noStart, noExpected, noObserved, cost))

	assert.Empty(t, report.Anomalies, "a COST recommendation is never an anomaly")
	require.NotNil(t, report.Vendor)
	assert.Equal(t, VendorAnomalyStatus{SkippedNoDetail: 2, SkippedMissingCost: 2}, *report.Vendor)
}

func TestSelectAnomalies_NilVendorKeepsReport(t *testing.T) {
	t.Parallel()

	rows := []OverviewRow{anomalyRow(t, "urn:over", "USD", 360, 730, 10)}
	withNil := SelectAnomalies(rows, nil, nil)
	withEmpty := SelectAnomalies(rows, nil, vendorInput())

	assert.Equal(t, withNil, withEmpty)
	require.Len(t, withNil.Anomalies, 1)
	assert.Equal(t, AnomalyMethodDrift, withNil.Anomalies[0].Method)
	assert.Nil(t, withNil.Vendor)
	assert.Nil(t, withNil.OutsideStack)
}

func TestVendorRecommendationsFrom(t *testing.T) {
	t.Parallel()

	recs := []Recommendation{vendorRec("anom-1", vendorDBURN, 40, 120)}

	t.Run("a clean result is available", func(t *testing.T) {
		t.Parallel()
		got := VendorRecommendationsFrom(&RecommendationsResult{Recommendations: recs}, nil, vendorAsOf())
		require.NotNil(t, got)
		assert.False(t, got.Unavailable)
		assert.Equal(t, recs, got.Recommendations)
		assert.Equal(t, vendorAsOf(), got.AsOf)
	})

	t.Run("a plugin error marks the list unavailable but keeps what arrived", func(t *testing.T) {
		t.Parallel()
		got := VendorRecommendationsFrom(&RecommendationsResult{
			Recommendations: recs,
			Errors:          []RecommendationError{{PluginName: "p", Error: "boom"}},
		}, nil, vendorAsOf())
		assert.True(t, got.Unavailable)
		assert.Equal(t, recs, got.Recommendations)
	})

	t.Run("a fetch error marks the list unavailable", func(t *testing.T) {
		t.Parallel()
		got := VendorRecommendationsFrom(nil, errors.New("closed"), vendorAsOf())
		assert.True(t, got.Unavailable)
		assert.Empty(t, got.Recommendations)

		report := SelectAnomalies(vendorStackRows(), nil, got)
		require.NotNil(t, report.Vendor)
		assert.True(t, report.Vendor.Unavailable)
	})
}

func anomalyResources(anomalies []Anomaly) []string {
	out := make([]string, 0, len(anomalies))
	for _, a := range anomalies {
		out = append(out, a.Resource)
	}
	return out
}

func TestSelectAnomalies_OutsideStack(t *testing.T) {
	t.Parallel()

	dims := vendorRec("anom-dims", "", 900, 1000)
	dims.ActionDetail.Anomaly.Dimensions = map[string]string{"service": "Amazon EC2"}
	unmatched := vendorRec("anom-elsewhere", "i-not-in-stack", 10, 400)
	unmatched.ResourceInfo = &RecommendationResourceInfo{ResourceType: "ec2.instance"}
	inStack := vendorRec("anom-db", vendorDBURN, 40, 120)

	report := SelectAnomalies(vendorStackRows(), nil, vendorInput(dims, unmatched, inStack))

	assert.Equal(t, 2, report.Considered, "outside anomalies never count as considered resources")
	assert.Equal(t, []string{vendorDBURN}, anomalyResources(report.Anomalies))
	require.Len(t, report.OutsideStack, 2)
	first, second := report.OutsideStack[0], report.OutsideStack[1]
	assert.Equal(t, "i-not-in-stack", first.Resource, "ordered by absolute deviation: 390 before 100")
	assert.Equal(t, "ec2.instance", first.Type)
	assert.Empty(t, second.Resource, "a dimension-scoped anomaly names no resource")
	assert.Equal(t, "service=Amazon EC2", second.ScopeLabel())
	for _, a := range report.OutsideStack {
		assert.Equal(t, AnomalyScopeOutsideStack, a.Scope)
		assert.Equal(t, AnomalyMethodVendor, a.Method)
	}
}

func TestSelectAnomalies_FilteredOutResourceIsDropped(t *testing.T) {
	t.Parallel()

	// The snapshot located this recommendation to the web resource, but the
	// caller's --filter left only the database row.
	located := vendorRec("anom-web", "i-web", 10, 30)
	located.URN = vendorWebURN
	rows := vendorStackRows()[:1]

	report := SelectAnomalies(rows, nil, vendorInput(located))

	assert.Empty(t, report.Anomalies)
	assert.Empty(t, report.OutsideStack, "a filtered-out stack resource is not outside the stack")
	assert.Nil(t, report.Vendor)
}

// TestSelectAnomalies_VendorLocatedOnceAgainstTheStack pins FR-005: matching
// is the caller's one locate step over the whole stack. An anomaly that step
// left unlocated, such as a cloud id two stack resources share, must not be
// matched again against the filtered rows, where the id can look unique.
func TestSelectAnomalies_VendorLocatedOnceAgainstTheStack(t *testing.T) {
	t.Parallel()

	stack := vendorStackRows()
	stack[1].ResourceID = vendorDBCloud
	recs := []Recommendation{vendorRec("anom-1", vendorDBCloud, 40, 120)}
	LocateRecommendations(recs, stack)
	require.Empty(t, recs[0].URN, "the shared cloud id stays unlocated")

	filtered := stack[:1]
	report := SelectAnomalies(filtered, nil, &VendorRecommendations{Recommendations: recs, AsOf: vendorAsOf()})

	assert.Empty(t, report.Anomalies, "the filtered row must not take the anomaly")
	require.Len(t, report.OutsideStack, 1)
	assert.Equal(t, vendorDBCloud, report.OutsideStack[0].Vendor.ResourceID)
}

// TestSelectAnomalies_VendorNegativeExpectedHasNoPercent pins FR-003: the
// percent exists only when the expected cost is above zero, so a credit
// shows no percent rather than a computed +0.0%.
func TestSelectAnomalies_VendorNegativeExpectedHasNoPercent(t *testing.T) {
	t.Parallel()

	report := SelectAnomalies(vendorStackRows(), nil, vendorInput(vendorRec("anom-1", vendorDBURN, -40, 80)))

	require.Len(t, report.Anomalies, 1)
	got := report.Anomalies[0]
	assert.InDelta(t, 120.0, got.Deviation, 1e-9)
	assert.False(t, got.HasPercentDrift())
	var buf bytes.Buffer
	require.NoError(t, RenderAnomaliesAsTable(&buf, report))
	assert.Regexp(t, `\+120\.00\s+n/a\s+USD`, buf.String())
}

// TestSelectAnomalies_OutsideStackTieBreaks pins the order of outside rows
// with the same absolute deviation: by resource, then recommendation id.
func TestSelectAnomalies_OutsideStackTieBreaks(t *testing.T) {
	t.Parallel()

	report := SelectAnomalies(vendorStackRows(), nil, vendorInput(
		vendorRec("anom-b", "i-zeta", 10, 60),
		vendorRec("anom-z", "i-alpha", 10, 60),
		vendorRec("anom-a", "i-alpha", 60, 10),
	))

	require.Len(t, report.OutsideStack, 3)
	got := make([]string, 0, 3)
	for _, a := range report.OutsideStack {
		got = append(got, a.Resource+"/"+a.Vendor.RecommendationID)
	}
	assert.Equal(t, []string{"i-alpha/anom-a", "i-alpha/anom-z", "i-zeta/anom-b"}, got)
}

// TestSelectAnomalies_VendorNonFiniteValues pins that a NaN or infinite
// cost is not a usable cost, so one bad record cannot stop the report from
// rendering, and that a non-finite vendor deviation is left out.
func TestSelectAnomalies_VendorNonFiniteValues(t *testing.T) {
	t.Parallel()

	nanDeviation := vendorRec("anom-dev", vendorWebURN, 10, 20)
	nan := math.NaN()
	nanDeviation.ActionDetail.Anomaly.Deviation = &nan

	report := SelectAnomalies(vendorStackRows(), nil, vendorInput(
		vendorRec("anom-nan", vendorDBURN, 40, math.NaN()),
		vendorRec("anom-inf", vendorDBURN, math.Inf(1), 120),
		vendorRec("anom-overflow", vendorDBURN, -math.MaxFloat64, math.MaxFloat64),
		vendorRec("anom-percent", vendorDBURN, 1, 1e308),
		nanDeviation,
	))

	require.Len(t, report.Anomalies, 1)
	got := report.Anomalies[0]
	assert.Equal(t, "anom-dev", got.Vendor.RecommendationID)
	assert.Nil(t, got.Vendor.Deviation, "a NaN vendor deviation is left out")
	require.NotNil(t, report.Vendor)
	assert.Equal(t, 4, report.Vendor.SkippedMissingCost)
	var buf bytes.Buffer
	require.NoError(t, RenderAnomaliesAsJSON(&buf, report))
}
