package engine

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	// AnomalyMethodVendor marks an anomaly a plugin's vendor detected and
	// sent as an ANOMALY recommendation with its typed anomaly detail.
	// Baseline and Observed are the vendor's expected and observed totals
	// over the vendor's window, not monthly or daily figures.
	AnomalyMethodVendor = "vendor"
	// AnomalyScopeOutsideStack marks a vendor anomaly that names no resource
	// of the stack: it is scoped by billing dimensions, or its resource is not
	// in the stack. Such rows are listed in AnomalyReport.OutsideStack.
	AnomalyScopeOutsideStack = "outside-stack"

	recommendationCategoryAnomaly = "RECOMMENDATION_CATEGORY_ANOMALY"
)

// VendorAnomalyDetail is what the vendor reported beyond the amounts: who
// reported it, what it evaluated, and its own deviation, which is in
// DeviationUnit and never a currency amount.
type VendorAnomalyDetail struct {
	RecommendationID string            `json:"recommendationId,omitempty"`
	ResourceID       string            `json:"resourceId,omitempty"`
	DetectedAt       *time.Time        `json:"detectedAt,omitempty"`
	DetectionMethod  string            `json:"detectionMethod,omitempty"`
	AnomalyType      string            `json:"anomalyType,omitempty"`
	Metric           string            `json:"metric,omitempty"`
	Deviation        *float64          `json:"deviation,omitempty"`
	DeviationUnit    string            `json:"deviationUnit,omitempty"`
	Dimensions       map[string]string `json:"dimensions,omitempty"`
	// Ongoing is true when the vendor sent no window end. The row's period
	// then ends at VendorRecommendations.AsOf, the time the list was built.
	Ongoing bool `json:"ongoing,omitempty"`
}

// VendorAnomalyStatus reports why vendor anomalies may be missing from a
// report. It is omitted from the report when every member is zero.
type VendorAnomalyStatus struct {
	// Unavailable is true when asking plugins for recommendations failed, or
	// a plugin's call failed, so the list may be incomplete.
	Unavailable bool `json:"unavailable,omitempty"`
	// SkippedNoDetail counts ANOMALY recommendations without the typed
	// anomaly detail, or whose detail lacks its required window start.
	SkippedNoDetail int `json:"skippedNoDetail,omitempty"`
	// SkippedMissingCost counts anomalies without both a finite expected and
	// a finite observed cost, whose deviation cannot be computed.
	SkippedMissingCost int `json:"skippedMissingCost,omitempty"`
}

func (s VendorAnomalyStatus) isZero() bool {
	return s == VendorAnomalyStatus{}
}

// Notes returns the sentences that explain missing vendor anomalies, in the
// order the CLI table and the web status line show them.
func (s VendorAnomalyStatus) Notes() []string {
	var notes []string
	if s.Unavailable {
		notes = append(notes, "Vendor anomalies unavailable: a plugin's recommendations call failed.")
	}
	if s.SkippedNoDetail > 0 {
		notes = append(notes, fmt.Sprintf("Skipped %s without anomaly detail.",
			vendorAnomalyCount(s.SkippedNoDetail)))
	}
	if s.SkippedMissingCost > 0 {
		notes = append(notes, fmt.Sprintf("Skipped %s without both expected and observed cost.",
			vendorAnomalyCount(s.SkippedMissingCost)))
	}
	return notes
}

func vendorAnomalyCount(n int) string {
	if n == 1 {
		return "1 vendor anomaly"
	}
	return fmt.Sprintf("%d vendor anomalies", n)
}

// VendorRecommendations is the vendor input to SelectAnomalies. A nil value
// means no vendor input at all, which leaves the report exactly as the
// FinFocus methods alone produce it.
type VendorRecommendations struct {
	// Recommendations are the plugins' recommendations, already located
	// with LocateRecommendations against the whole stack, never against
	// filtered rows. Any category may be present; only ANOMALY
	// recommendations are read. One the locate step left without a URN is
	// listed outside the stack.
	Recommendations []Recommendation
	// Unavailable marks a fetch that failed outright or in some plugin.
	Unavailable bool
	// AsOf ends the period of an anomaly that is still ongoing.
	AsOf time.Time
}

// VendorRecommendationsFrom builds the vendor input from a recommendations
// fetch. A fetch error or any recorded plugin error marks it unavailable;
// whatever recommendations did arrive are still used.
func VendorRecommendationsFrom(result *RecommendationsResult, err error, asOf time.Time) *VendorRecommendations {
	vendor := &VendorRecommendations{Unavailable: err != nil, AsOf: asOf}
	if result != nil {
		vendor.Recommendations = result.Recommendations
		if len(result.Errors) > 0 {
			vendor.Unavailable = true
		}
	}
	return vendor
}

// vendorSelection is the vendor input sorted out against the stack rows:
// candidates per stack URN (strongest first), rows outside the stack, and the
// status counters.
type vendorSelection struct {
	byURN   map[string][]Anomaly
	outside []Anomaly
	status  VendorAnomalyStatus
}

// selectVendorAnomalies maps every usable ANOMALY recommendation to an
// anomaly row and places it by the URN the caller's locate step set: a URN
// that names a given row makes it a candidate for that row; a URN that names
// no given row belongs to a resource the caller filtered out, and the anomaly
// is dropped; no URN at all puts it outside the stack. Nothing is located
// here, because rows may be filtered and a cloud id that two stack resources
// share can look unique among them (FR-005).
func selectVendorAnomalies(vendor *VendorRecommendations, rows []OverviewRow) vendorSelection {
	selection := vendorSelection{byURN: make(map[string][]Anomaly)}
	if vendor == nil {
		return selection
	}
	selection.status.Unavailable = vendor.Unavailable

	usable := usableVendorRecommendations(vendor.Recommendations, &selection.status)

	stackURNs := make(map[string]string, len(rows))
	for i := range rows {
		if _, seen := stackURNs[rows[i].URN]; !seen {
			stackURNs[rows[i].URN] = rows[i].Type
		}
	}
	for i := range usable {
		rec := usable[i]
		if rec.URN == "" {
			selection.outside = append(selection.outside, outsideVendorAnomaly(rec, vendor.AsOf))
			continue
		}
		resourceType, inStack := stackURNs[rec.URN]
		if !inStack {
			continue
		}
		anomaly := vendorAnomaly(rec, vendor.AsOf)
		anomaly.Resource = rec.URN
		anomaly.Type = resourceType
		selection.byURN[rec.URN] = append(selection.byURN[rec.URN], anomaly)
	}
	for urn := range selection.byURN {
		sort.SliceStable(selection.byURN[urn], func(i, j int) bool {
			return strongerVendorAnomaly(selection.byURN[urn][i], selection.byURN[urn][j])
		})
	}
	sort.SliceStable(selection.outside, func(i, j int) bool {
		return strongerOutsideAnomaly(selection.outside[i], selection.outside[j])
	})
	return selection
}

// usableVendorRecommendations copies the ANOMALY recommendations that carry
// a window start and both costs, and counts the others in status. A NaN or
// infinite cost, or a deviation or percent that overflows, is no usable
// cost: JSON cannot encode it, so one such record would stop the whole
// report.
func usableVendorRecommendations(recs []Recommendation, status *VendorAnomalyStatus) []Recommendation {
	usable := make([]Recommendation, 0, len(recs))
	for i := range recs {
		if recs[i].Category != recommendationCategoryAnomaly {
			continue
		}
		var detail *AnomalyActionDetail
		if recs[i].ActionDetail != nil {
			detail = recs[i].ActionDetail.Anomaly
		}
		switch {
		case detail == nil || detail.WindowStart == nil:
			status.SkippedNoDetail++
		case !usableVendorCosts(detail):
			status.SkippedMissingCost++
		default:
			usable = append(usable, recs[i])
		}
	}
	return usable
}

func usableVendorCosts(detail *AnomalyActionDetail) bool {
	if detail.ExpectedCost == nil || detail.ObservedCost == nil {
		return false
	}
	expected, observed := *detail.ExpectedCost, *detail.ObservedCost
	deviation := observed - expected
	if !isFinite(expected) || !isFinite(observed) || !isFinite(deviation) {
		return false
	}
	return expected <= 0 || isFinite(deviation/expected*driftPercentMultiplier)
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// strongerOutsideAnomaly orders the outside-the-stack rows: the larger
// absolute deviation first, then the resource, the recommendation id, and
// the source, so two plugins sending one id never depend on plugin order.
func strongerOutsideAnomaly(a, b Anomaly) bool {
	if da, db := math.Abs(a.Deviation), math.Abs(b.Deviation); da != db {
		return da > db
	}
	if a.Resource != b.Resource {
		return a.Resource < b.Resource
	}
	if a.Vendor.RecommendationID != b.Vendor.RecommendationID {
		return a.Vendor.RecommendationID < b.Vendor.RecommendationID
	}
	return a.Source < b.Source
}

// strongerVendorAnomaly orders vendor anomalies of one resource: the larger
// absolute deviation first, then the currency code, the recommendation id,
// and the source, so the listed one never depends on plugin order.
func strongerVendorAnomaly(a, b Anomaly) bool {
	if strongerDeviation(a, b) {
		return true
	}
	if strongerDeviation(b, a) {
		return false
	}
	if a.Vendor.RecommendationID != b.Vendor.RecommendationID {
		return a.Vendor.RecommendationID < b.Vendor.RecommendationID
	}
	return a.Source < b.Source
}

// vendorAnomaly builds the row for a usable ANOMALY recommendation: the
// caller has checked that its detail has a window start and both costs.
func vendorAnomaly(rec Recommendation, asOf time.Time) Anomaly {
	detail := rec.ActionDetail.Anomaly
	expected, observed := *detail.ExpectedCost, *detail.ObservedCost
	currency := rec.Currency
	if currency == "" {
		currency = defaultCurrency
	}
	period := DateRange{Start: *detail.WindowStart, End: asOf}
	if detail.WindowEnd != nil {
		period.End = *detail.WindowEnd
	}
	anomaly := Anomaly{
		Period:    period,
		Baseline:  expected,
		Observed:  observed,
		Deviation: observed - expected,
		Severity:  AnomalySeverityWarning,
		Method:    AnomalyMethodVendor,
		Currency:  currency,
		Source:    rec.Source,
		Vendor: &VendorAnomalyDetail{
			RecommendationID: rec.ID,
			ResourceID:       rec.ResourceID,
			DetectedAt:       detail.DetectedAt,
			DetectionMethod:  detail.DetectionMethod,
			AnomalyType:      detail.AnomalyType,
			Metric:           detail.Metric,
			Deviation:        finiteOrNil(detail.Deviation),
			DeviationUnit:    detail.DeviationUnit,
			Dimensions:       detail.Dimensions,
			Ongoing:          detail.WindowEnd == nil,
		},
	}
	// A zero expected cost leaves the percent undefined; the deviation still
	// reports the gap.
	if expected > 0 {
		anomaly.PercentDrift = anomaly.Deviation / expected * driftPercentMultiplier
	}
	return anomaly
}

// outsideVendorAnomaly builds a row for the outside-the-stack group. Its
// resource is the id the plugin reported, empty for a dimension-scoped
// anomaly.
func outsideVendorAnomaly(rec Recommendation, asOf time.Time) Anomaly {
	anomaly := vendorAnomaly(rec, asOf)
	anomaly.Resource = rec.ResourceID
	anomaly.Scope = AnomalyScopeOutsideStack
	if rec.ResourceInfo != nil {
		anomaly.Type = rec.ResourceInfo.ResourceType
	}
	return anomaly
}

// HasPercentDrift reports whether PercentDrift is defined for this row. A
// robust-median row with a zero median and a vendor row whose expected cost
// is not above zero have no percent: their JSON leaves percentDrift out, and
// renderers show that no value exists instead of a computed zero.
func (a Anomaly) HasPercentDrift() bool {
	switch a.Method {
	case AnomalyMethodVendor:
		return a.Baseline > 0
	case AnomalyMethodRobustMedian:
		return a.Baseline != 0
	default:
		return true
	}
}

// MethodLabel is the method as the table and the web page name it: the
// vendor's source follows "vendor", and a row that also carries vendor
// anomalies it won over ends in "+vendor".
func (a Anomaly) MethodLabel() string {
	label := a.Method
	if a.Method == AnomalyMethodVendor && a.Source != "" {
		label += " (" + a.Source + ")"
	}
	if len(a.AlsoFlagged) > 0 {
		label += " +vendor"
	}
	return label
}

// ScopeLabel names what an outside-the-stack row is about: the resource id
// the plugin reported, or else its dimensions as sorted key=value pairs.
// Credential-like keys never arrive: shownDimensions dropped them.
func (a Anomaly) ScopeLabel() string {
	if a.Resource != "" {
		return a.Resource
	}
	if a.Vendor == nil || len(a.Vendor.Dimensions) == 0 {
		return ""
	}
	keys := make([]string, 0, len(a.Vendor.Dimensions))
	for key := range a.Vendor.Dimensions {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	pairs := make([]string, 0, len(keys))
	for _, key := range keys {
		pairs = append(pairs, key+"="+a.Vendor.Dimensions[key])
	}
	return strings.Join(pairs, " ")
}

// finiteOrNil drops a NaN or infinite vendor deviation. It is optional
// detail, so the row stays listed without it.
func finiteOrNil(v *float64) *float64 {
	if v == nil || !isFinite(*v) {
		return nil
	}
	return v
}
