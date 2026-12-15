package engine

import (
	"math"
	"slices"
	"sort"

	"github.com/rshade/finfocus/internal/history"
)

const (
	// AnomalySeverityWarning is the only severity: a row is emitted only when
	// its evidence already crosses a documented cutoff.
	AnomalySeverityWarning = "warning"
	// AnomalyMethodDrift marks an anomaly derived from overview run-rate drift.
	AnomalyMethodDrift = "drift"
	// AnomalyMethodRobustMedian marks an anomaly derived from one resource's
	// own recent daily actuals: the latest complete day against the median of
	// the days before it.
	AnomalyMethodRobustMedian = "robust-median"
	// unavailableAnomalyDrift is what human-facing renderers print for a
	// robust-median anomaly whose baseline is zero: the percent would be a
	// division by zero, so no percent exists to show.
	unavailableAnomalyDrift = "n/a"
)

const (
	// robustMedianMinBaseline is the number of qualifying earlier daily points
	// in one currency a resource needs before its latest day is scored. A
	// missing day is a gap and does not count; it is never filled with zero.
	robustMedianMinBaseline = 14
	// robustMedianZCutoff is the absolute robust z-score above which a day is
	// reported, on either side of the median. It is a documented cutoff, not a
	// probability or confidence, and deliberately not a config key.
	robustMedianZCutoff = 3.5
	// robustZNormalScore scales a MAD-based deviation onto the scale of a
	// standard z-score for a normal sample (0.6745 is the MAD of the standard
	// normal distribution in formula terms). Cost days are not normal.
	robustZNormalScore = 0.6745
	// medianHalfDivisor splits an even-length sorted sample between its two
	// middle values.
	medianHalfDivisor = 2
)

// Anomaly is one resource whose monthly run-rate or daily cost has diverged
// from its own reference. For drift rows Baseline and Observed are monthly
// figures and Observed is the extrapolated run-rate, never the raw
// month-to-date spend; for robust-median rows they are one day's amount and
// the median of the earlier days; for vendor rows they are the vendor's
// expected and observed totals over the vendor's window.
type Anomaly struct {
	Resource     string    `json:"resource"`
	Type         string    `json:"type"`
	Period       DateRange `json:"period"`
	Baseline     float64   `json:"baseline"`
	Observed     float64   `json:"observed"`
	Deviation    float64   `json:"deviation"`
	PercentDrift float64   `json:"percentDrift,omitempty"`
	Severity     string    `json:"severity"`
	Method       string    `json:"method"`
	Currency     string    `json:"currency"`
	// BaselineWindow is the first and last day inside the median for
	// robust-median rows, so a reader can see what was compared. Drift rows
	// leave it unset.
	BaselineWindow *DateRange `json:"baselineWindow,omitempty"`
	// Source is the plugin-reported source of a vendor row.
	Source string `json:"source,omitempty"`
	// Scope is AnomalyScopeOutsideStack on a row of AnomalyReport.OutsideStack
	// and empty otherwise, so an NDJSON reader can tell the two apart.
	Scope string `json:"scope,omitempty"`
	// Vendor carries a vendor row's own detail.
	Vendor *VendorAnomalyDetail `json:"vendor,omitempty"`
	// AlsoFlagged holds the vendor anomalies for this resource that were not
	// listed, strongest first, so nothing the vendor reported is hidden.
	AlsoFlagged []Anomaly `json:"alsoFlagged,omitempty"`
}

// AnomalyReport is the anomaly list together with the number of rows the
// overview produced, so an empty list differs from a failed load.
//
// OutsideStack lists vendor anomalies that name no stack resource; they never
// count toward Considered. Vendor explains vendor anomalies that could not be
// listed and is nil when there is nothing to explain.
type AnomalyReport struct {
	Considered   int                  `json:"considered"`
	Anomalies    []Anomaly            `json:"anomalies"`
	OutsideStack []Anomaly            `json:"outsideStack,omitempty"`
	Vendor       *VendorAnomalyStatus `json:"vendor,omitempty"`
}

// SelectAnomalies projects overview rows onto the rows that carry drift data
// or a qualifying daily series. It applies its own thresholds in two places
// only: the drift path reuses the overview's own picks, and the daily path
// needs robustMedianMinBaseline earlier points and a robust z-score of at
// least robustMedianZCutoff.
//
// Series holds complete UTC days inside the requested window, one point per
// resource, day, and currency; the loaders drop the current partial day, and
// neither here nor anywhere else is a missing day turned into a zero. A
// resource's series is split by currency and each side is scored on its own;
// the row reports the qualifying currency with the larger absolute deviation.
//
// vendor adds the anomalies plugins reported (see selectVendorAnomalies); nil
// means no vendor input and leaves the report as the FinFocus methods alone
// produce it.
//
// Per resource URN the listed row is chosen in this order: a qualifying
// statistical row, then the strongest vendor anomaly, then the drift row, so
// a resource appears at most once. Vendor anomalies for that resource that
// are not listed are kept on the listed row in AlsoFlagged. A row with an
// error is never a drift or statistical anomaly, and neither is a row a
// preview marks for deletion: it has no forward projection, but enrichment
// still prices it and a web preview can change a row's status after its drift
// was set, so the status is checked here. A row whose projected pricing
// failed in a plugin call is excluded by the flag alone, because enrichment
// can leave row.Error unset while the costs are still missing. Those skips do
// not apply to vendor rows, whose figures are the vendor's own. The result is
// ordered by absolute deviation, largest first, then by resource URN. No
// input is modified.
func SelectAnomalies(rows []OverviewRow, series []history.DailyPoint, vendor *VendorRecommendations) AnomalyReport {
	report := AnomalyReport{Considered: len(rows), Anomalies: []Anomaly{}}
	statistical := scoreDailyAnomalies(series)
	vendors := selectVendorAnomalies(vendor, rows)
	presented := make(map[string]struct{}, len(rows))
	for i := range rows {
		row := &rows[i]
		urn := row.URN
		if _, dup := presented[urn]; dup {
			// One row per resource: the first occurrence stands.
			continue
		}
		listed, ok := listedAnomaly(row, statistical, vendors.byURN[urn])
		if !ok {
			continue
		}
		report.Anomalies = append(report.Anomalies, listed)
		presented[urn] = struct{}{}
	}
	sort.SliceStable(report.Anomalies, func(i, j int) bool {
		a, b := report.Anomalies[i], report.Anomalies[j]
		if da, db := math.Abs(a.Deviation), math.Abs(b.Deviation); da != db {
			return da > db
		}
		return a.Resource < b.Resource
	})
	report.OutsideStack = vendors.outside
	if !vendors.status.isZero() {
		status := vendors.status
		report.Vendor = &status
	}
	return report
}

// listedAnomaly picks the one row to list for a stack resource: robust-median,
// then the strongest vendor anomaly (vendors is ordered strongest first),
// then drift. The FinFocus methods need the row's own figures, so they skip a
// row with an error, a failed projected price, or a pending delete. Vendor
// anomalies that are not listed ride along in AlsoFlagged.
func listedAnomaly(row *OverviewRow, statistical statisticalSeries, vendors []Anomaly) (Anomaly, bool) {
	core := row.Error == nil && !row.ProjectedPricingFailed && row.Status != StatusDeleting
	var listed Anomaly
	switch stat, ok := statistical.pick(row.URN); {
	case core && ok:
		stat.Type = row.Type
		listed = stat
	case len(vendors) > 0:
		listed = vendors[0]
		vendors = vendors[1:]
	case core && row.CostDrift != nil:
		listed = driftAnomaly(row)
	default:
		return Anomaly{}, false
	}
	if len(vendors) > 0 {
		listed.AlsoFlagged = vendors
	}
	return listed, true
}

// driftAnomaly is the drift row for an overview row that carries drift data.
func driftAnomaly(row *OverviewRow) Anomaly {
	anomaly := Anomaly{
		Resource:     row.URN,
		Type:         row.Type,
		Baseline:     row.CostDrift.Projected,
		Observed:     row.CostDrift.ExtrapolatedMonthly,
		Deviation:    row.CostDrift.Delta,
		PercentDrift: row.CostDrift.PercentDrift,
		Severity:     AnomalySeverityWarning,
		Method:       AnomalyMethodDrift,
	}
	if row.ActualCost != nil {
		anomaly.Period = row.ActualCost.Period
		anomaly.Currency = row.ActualCost.Currency
	}
	return anomaly
}

// statisticalSeries scores every series in points and keeps the
// qualifying rows keyed by resource URN. Points reaching one currency are
// scored on their own, and the same currency is never compared across
// resources.
//
// pick returns the row to emit for one resource: the qualified currency with
// the larger absolute deviation, ties broken by currency code, or no row when
// no currency qualifies.
type statisticalSeries map[string][]Anomaly

func (s statisticalSeries) pick(urn string) (Anomaly, bool) {
	candidates := s[urn]
	if len(candidates) == 0 {
		return Anomaly{}, false
	}
	best := candidates[0]
	for _, candidate := range candidates[1:] {
		if strongerDeviation(candidate, best) {
			best = candidate
		}
	}
	return best, true
}

// strongerDeviation reports whether candidate's absolute deviation exceeds
// best's, or matches it with the alphabetically smaller currency.
func strongerDeviation(candidate, best Anomaly) bool {
	if da, db := math.Abs(candidate.Deviation), math.Abs(best.Deviation); da != db {
		return da > db
	}
	return candidate.Currency < best.Currency
}

// scoreDailyAnomalies evaluates, per resource and currency, whether the
// latest stored day diverges from the median of the days before it by
// robustMedianZCutoff robust z-scores or more.
func scoreDailyAnomalies(series []history.DailyPoint) statisticalSeries {
	if len(series) == 0 {
		return nil
	}
	// Group by resource, then currency, so two currencies are never one
	// series.
	type grouped struct {
		byCurrency map[string][]history.DailyPoint
	}
	byResource := make(map[string]*grouped)
	for _, point := range series {
		group, ok := byResource[point.ResourceID]
		if !ok {
			group = &grouped{byCurrency: make(map[string][]history.DailyPoint)}
			byResource[point.ResourceID] = group
		}
		group.byCurrency[point.Currency] = append(group.byCurrency[point.Currency], point)
	}

	result := make(statisticalSeries, len(byResource))
	for urn, group := range byResource {
		for currency, points := range group.byCurrency {
			slices.SortFunc(points, func(a, b history.DailyPoint) int {
				return a.Day.Compare(b.Day)
			})
			if candidate, ok := dailySeriesAnomaly(urn, currency, points); ok {
				result[urn] = append(result[urn], candidate)
			}
		}
	}
	return result
}

// dailySeriesAnomaly scores one resource-currency series: the latest point is
// the observation, every earlier point is the baseline, and the row is
// proposed only when the baseline reaches robustMedianMinBaseline points, the
// MAD is not zero, and the absolute robust z crosses robustMedianZCutoff.
func dailySeriesAnomaly(urn, currency string, points []history.DailyPoint) (Anomaly, bool) {
	observed := points[len(points)-1]
	baseline := points[:len(points)-1]
	if len(baseline) < robustMedianMinBaseline {
		return Anomaly{}, false
	}
	amounts := make([]float64, len(baseline))
	for i, point := range baseline {
		amounts[i] = point.Amount
	}
	median := medianOf(amounts)
	deviations := make([]float64, len(baseline))
	for i, amount := range amounts {
		deviations[i] = math.Abs(amount - median)
	}
	deviation := medianOf(deviations)
	if deviation == 0 {
		// A flat series hides a spike from the MAD; no second threshold
		// catches that here.
		return Anomaly{}, false
	}
	z := robustZNormalScore * (observed.Amount - median) / deviation
	if math.Abs(z) < robustMedianZCutoff {
		return Anomaly{}, false
	}

	anomaly := Anomaly{
		Resource:  urn,
		Period:    DateRange{Start: observed.Day, End: observed.Day},
		Baseline:  median,
		Observed:  observed.Amount,
		Deviation: observed.Amount - median,
		Severity:  AnomalySeverityWarning,
		Method:    AnomalyMethodRobustMedian,
		Currency:  currency,
	}
	// A zero median leaves the percent drift undefined; the deviation still
	// reports the day's gap.
	if median != 0 {
		anomaly.PercentDrift = anomaly.Deviation / median * driftPercentMultiplier
	}
	first, last := baseline[0], baseline[len(baseline)-1]
	anomaly.BaselineWindow = &DateRange{Start: first.Day, End: last.Day}
	return anomaly, true
}

// medianOf returns the median of values: the middle value for an odd count,
// the average of the two middle values for an even count. It does not modify
// the input.
func medianOf(values []float64) float64 {
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	middle := len(sorted) / medianHalfDivisor
	if len(sorted)%medianHalfDivisor != 0 {
		// An odd count leaves one middle value.
		return sorted[middle]
	}
	return (sorted[middle-1] + sorted[middle]) / medianHalfDivisor
}
