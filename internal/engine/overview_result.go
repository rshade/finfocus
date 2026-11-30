package engine

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/rshade/finfocus/internal/sourcepos"
)

// OverviewRowResult holds display-ready values for a single resource row.
// All values are pre-computed by ComputeOverviewResult (or
// ComputeOverviewRowResult) so that every renderer (table, JSON, NDJSON, TUI)
// reads identical data instead of recomputing it independently.
//
// The JSON tags are the settled serializable form of an overview row (T014a):
// the same type is consumed by RenderOverviewAsJSON (via the Source row) and
// by the web UI payloads, so there is exactly one row schema.
type OverviewRowResult struct {
	// Identity.
	URN         string         `json:"urn"`
	Type        string         `json:"type"`
	DisplayName string         `json:"displayName"` // rightmost URN component
	Status      ResourceStatus `json:"status"`

	// Cluster expansion.
	ParentURN       string   `json:"parentUrn,omitempty"`
	ChildURNs       []string `json:"childUrns,omitempty"`
	ExpansionSource string   `json:"expansionSource,omitempty"`
	LiveChildName   string   `json:"liveChildName,omitempty"` // "ns/<namespace>" or "(idle)" for a live child, else ""

	// Cost values (nil = not applicable).
	ActualMTD    *float64 `json:"actualMtd,omitempty"`    // month-to-date actual cost
	Projected    *float64 `json:"projected,omitempty"`    // projected monthly cost
	Delta        *float64 `json:"delta,omitempty"`        // status-aware delta (from ComputedDelta)
	DriftPct     *float64 `json:"driftPct,omitempty"`     // drift percentage
	DriftWarning bool     `json:"driftWarning,omitempty"` // whether drift exceeds the warning threshold

	// Pre-formatted display strings in the canonical table format.
	ResourceDisplay  string `json:"resourceDisplay"`  // URN, or "↳ " + child name for an expansion child
	StatusDisplay    string `json:"statusDisplay"`    // status icon + label
	ActualDisplay    string `json:"actualDisplay"`    // FormatOverviewCurrency, "-", or "ERR"
	ProjectedDisplay string `json:"projectedDisplay"` // FormatOverviewCurrency, "-", or "ERR"
	DeltaDisplay     string `json:"deltaDisplay"`     // FormatOverviewDelta or "-"
	DriftDisplay     string `json:"driftDisplay"`     // signed percent with optional warning icon, or "-"
	RecsDisplay      string `json:"recsDisplay"`      // "N", "N(-M)", or "-"

	// SpotDisplay is "SPOT · risk 0.12" or "SPOT · risk unknown" for a row
	// priced as spot, else empty. Every renderer reads this one field.
	SpotDisplay string `json:"spotDisplay,omitempty"`

	// Metadata.
	ActiveRecs    int  `json:"activeRecs"`
	DismissedRecs int  `json:"dismissedRecs"`
	HasError      bool `json:"hasError"`

	// Detail data (for the TUI detail view). Pointers and slices are shared
	// with the source row, not copied.
	PropertyDiffs         []PropertyDiff     `json:"propertyDiffs,omitempty"`
	Recommendations       []Recommendation   `json:"recommendations,omitempty"`
	Warnings              []OverviewWarning  `json:"warnings,omitempty"`
	ActualCost            *ActualCostData    `json:"actualCost,omitempty"`
	ProjectedCost         *ProjectedCostData `json:"projectedCost,omitempty"`
	BaselineProjectedCost *ProjectedCostData `json:"-"`
	CostDrift             *CostDriftData     `json:"costDrift,omitempty"`
	Error                 *OverviewRowError  `json:"error,omitempty"`

	// Location is where the resource is declared, copied from the source row.
	Location *sourcepos.Location `json:"location,omitempty"`

	// Source is the original enriched row, retained for JSON/NDJSON
	// serialization (which marshal the full OverviewRow schema) and for
	// day-dependent extrapolation helpers in the TUI detail view.
	Source OverviewRow `json:"source"`
}

// OverviewTotals holds pre-computed aggregate totals across all rows. It is
// serialized as OverviewSummary in the CLI JSON output; the JSON tags here
// are the settled totals form for the web payloads (T014a).
// Computed once by ComputeOverviewResult and shared by every renderer.
type OverviewTotals struct {
	TotalActual    float64 `json:"totalActual"`
	TotalProjected float64 `json:"totalProjected"`
	TotalDelta     float64 `json:"totalDelta"`
	TotalSavings   float64 `json:"totalSavings"`
	Currency       string  `json:"currency"`
	// Errors collects per-row errors for the JSON errors array.
	Errors []OverviewRowError `json:"errors,omitempty"`
	// MixedCurrencies is set when rows carry different non-empty currencies.
	// The totals are then meaningless, so the table and JSON renderers return
	// ErrMixedCurrencies; NDJSON has no totals and still renders.
	MixedCurrencies bool `json:"mixedCurrencies,omitempty"`
	// Spot is the spot share and weighted interruption risk of TotalProjected
	// (MonthlyCost basis). Nil, and omitted, when no counted row is DYNAMIC or
	// the currencies are mixed.
	Spot *SpotExposure `json:"spot,omitempty"`
	// ActualCoverage and ProjectedCoverage count the resources TotalActual
	// and TotalProjected cover. A zero total with no priced resource is
	// unavailable, not free; Display reports it as "n/a".
	ActualCoverage    TotalCoverage `json:"actualCoverage"`
	ProjectedCoverage TotalCoverage `json:"projectedCoverage"`
	// livePriced records a priced live allocation child. Those rows are left
	// out of the totals, so a price there does not mean no plugin answered.
	livePriced bool
}

// OverviewResult holds all pre-computed display values for the overview.
type OverviewResult struct {
	Rows    []OverviewRowResult
	Summary OverviewTotals
}

// ComputeOverviewResult computes every display value for the overview once:
// per-row deltas (via PopulateComputedDeltas), per-row display values, and the
// aggregate summary. Renderers consume the result without recomputing.
// The caller's rows are not modified.
func ComputeOverviewResult(rows []OverviewRow, dayOfMonth int) OverviewResult {
	rows = slices.Clone(rows)
	PopulateComputedDeltas(rows, dayOfMonth)

	results := make([]OverviewRowResult, len(rows))
	for i := range rows {
		results[i] = ComputeOverviewRowResult(rows[i])
	}

	return OverviewResult{Rows: results, Summary: summarizeOverviewRows(rows)}
}

// ComputeOverviewRowResult computes display-ready values for a single row.
// It reads the pre-computed ComputedDelta: PopulateComputedDeltas (or
// ComputeOverviewResult) must run first so deltas match across renderers.
func ComputeOverviewRowResult(row OverviewRow) OverviewRowResult {
	res := OverviewRowResult{
		URN:                   row.URN,
		Type:                  row.Type,
		DisplayName:           ExtractResourceDisplayName(row.URN),
		Status:                row.Status,
		ParentURN:             row.ParentURN,
		ChildURNs:             row.ChildURNs,
		ExpansionSource:       row.ExpansionSource,
		LiveChildName:         LiveChildName(row),
		Delta:                 row.ComputedDelta,
		HasError:              row.Error != nil,
		PropertyDiffs:         row.PropertyDiffs,
		Recommendations:       row.Recommendations,
		Warnings:              row.Warnings,
		ActualCost:            row.ActualCost,
		ProjectedCost:         row.ProjectedCost,
		BaselineProjectedCost: row.BaselineProjectedCost,
		CostDrift:             row.CostDrift,
		Error:                 row.Error,
		Location:              cloneLocation(row.Location),
		Source:                row,
	}

	res.ResourceDisplay = overviewResourceDisplay(row, res.LiveChildName)
	res.StatusDisplay = StatusIcon(row.Status) + " " + row.Status.String()

	if row.ActualCost != nil {
		mtd := row.ActualCost.MTDCost
		res.ActualMTD = &mtd
	}
	if row.ProjectedCost != nil {
		monthly := row.ProjectedCost.MonthlyCost
		res.Projected = &monthly
	}
	if row.CostDrift != nil {
		pct := row.CostDrift.PercentDrift
		res.DriftPct = &pct
		res.DriftWarning = row.CostDrift.IsWarning
	}
	if len(row.Recommendations) > 0 {
		res.ActiveRecs, res.DismissedRecs = CountRecsActiveAndDismissed(row.Recommendations)
	}

	res.computeDisplayStrings()
	return res
}

// computeDisplayStrings derives the canonical table-format display strings.
func (r *OverviewRowResult) computeDisplayStrings() {
	if r.HasError {
		r.ActualDisplay = "ERR"
		r.ProjectedDisplay = "ERR"
		r.DeltaDisplay = "-"
		r.DriftDisplay = "-"
		r.RecsDisplay = "-"
		return
	}

	r.ActualDisplay = "-"
	if r.ActualMTD != nil {
		r.ActualDisplay = FormatOverviewCurrency(*r.ActualMTD)
	}

	r.ProjectedDisplay = "-"
	if r.Projected != nil {
		r.ProjectedDisplay = FormatOverviewCurrency(*r.Projected)
	}

	if r.ProjectedCost != nil {
		r.SpotDisplay = SpotDisplay(
			r.ProjectedCost.PricingCategory, r.ProjectedCost.SpotInterruptionRisk, r.ProjectedCost.SpotSavingsPercent)
	}

	r.DeltaDisplay = "-"
	if r.Delta != nil {
		r.DeltaDisplay = FormatOverviewDelta(*r.Delta)
	}

	r.DriftDisplay = "-"
	if r.DriftPct != nil {
		r.DriftDisplay = FormatOverviewDrift(*r.DriftPct, r.DriftWarning)
	}

	r.RecsDisplay = "-"
	if total := r.ActiveRecs + r.DismissedRecs; total > 0 {
		r.RecsDisplay = strconv.Itoa(total)
		if r.DismissedRecs > 0 {
			r.RecsDisplay = fmt.Sprintf("%d(-%d)", total, r.DismissedRecs)
		}
	}
}

// FormatOverviewDrift formats a drift percentage with an explicit +/- sign
// and appends a warning icon when the drift exceeds the warning threshold.
func FormatOverviewDrift(percentDrift float64, isWarning bool) string {
	sign := "+"
	if percentDrift < 0 {
		sign = ""
	}
	result := fmt.Sprintf("%s%.0f%%", sign, percentDrift)
	if isWarning {
		result += " \u26a0"
	}
	return result
}

// checkCurrency validates that currency is consistent. On first non-empty
// value it sets *current; on subsequent non-empty values it returns
// ErrMixedCurrencies if they differ.
func checkCurrency(current *string, next string) error {
	if next == "" {
		return nil
	}
	if *current == "" {
		*current = next
	} else if next != *current {
		return ErrMixedCurrencies
	}
	return nil
}

// summarizeOverviewRows computes the aggregate summary across overview rows
// with currency consistency checking. Per-row deltas are summed from the
// pre-computed ComputedDelta values so the summary matches the rendered rows.
func summarizeOverviewRows(rows []OverviewRow) OverviewTotals {
	var s OverviewTotals
	savings := NewSavingsGrouper()
	for i := range rows {
		if rows[i].ComputedDelta != nil {
			s.TotalDelta += *rows[i].ComputedDelta
		}
		if err := s.accumulateRow(&rows[i], savings); err != nil {
			s.MixedCurrencies = true
			break
		}
	}
	s.TotalSavings = savings.Total()
	if !s.MixedCurrencies {
		s.Spot = ComputeSpotExposure(overviewSpotItems(rows))
	}
	if s.Currency == "" {
		s.Currency = defaultCurrency
	}
	return s
}

// overviewSpotItems lists the rows that make up TotalProjected, with their
// MonthlyCost, so the spot share has the same denominator as that total.
func overviewSpotItems(rows []OverviewRow) []SpotExposureItem {
	items := make([]SpotExposureItem, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		if row.Error != nil || row.ExpansionSource == ExpansionSourceLive || row.ProjectedCost == nil {
			continue
		}
		items = append(items, SpotExposureItem{
			Cost:     row.ProjectedCost.MonthlyCost,
			Currency: row.ProjectedCost.Currency,
			Category: row.ProjectedCost.PricingCategory,
			Risk:     row.ProjectedCost.SpotInterruptionRisk,
		})
	}
	return items
}

// rowSavingsResource is the resource a row recommendation's savings are grouped
// under: rec.ResourceID, falling back to the row URN. The row URN is unique to
// the row, so recommendations of different rows are never alternatives.
func rowSavingsResource(row *OverviewRow, rec Recommendation) string {
	if rec.ResourceID != "" {
		return rec.ResourceID
	}
	return row.URN
}

// accumulateRow adds a single row's costs, savings, and errors to the summary.
// Savings go into the shared grouper so alternatives are not double counted;
// the caller sets TotalSavings from it once every row has been added.
// Live allocation children re-allocate node cost already represented by the
// cluster's node rows, so their costs are skipped to avoid double counting.
func (s *OverviewTotals) accumulateRow(row *OverviewRow, savings *SavingsGrouper) error {
	s.countCoverage(row)
	if row.Error != nil {
		s.Errors = append(s.Errors, *row.Error)
		return nil
	}
	if row.ExpansionSource == ExpansionSourceLive {
		return nil
	}
	if row.ActualCost != nil {
		s.TotalActual += row.ActualCost.MTDCost
		if err := checkCurrency(&s.Currency, row.ActualCost.Currency); err != nil {
			return err
		}
	}
	if row.ProjectedCost != nil {
		s.TotalProjected += row.ProjectedCost.MonthlyCost
		if err := checkCurrency(&s.Currency, row.ProjectedCost.Currency); err != nil {
			return err
		}
	}
	for _, rec := range row.Recommendations {
		if rec.Status != RecommendationStatusDismissed &&
			rec.Status != RecommendationStatusSnoozed {
			savings.Add(rowSavingsResource(row, rec), 0, rec)
		}
	}
	return nil
}

// countCoverage counts the row toward ActualCoverage and ProjectedCoverage
// with the same inclusions as the totals: a live allocation child is skipped,
// a row with an error is unpriced because its costs are left out, and any
// other row with a cost is priced, whatever its status.
func (s *OverviewTotals) countCoverage(row *OverviewRow) {
	actualPriced := row.Error == nil && row.ActualCost != nil
	projectedPriced := row.Error == nil && row.ProjectedCost != nil
	if row.ExpansionSource == ExpansionSourceLive {
		s.livePriced = s.livePriced || actualPriced || projectedPriced
		return
	}
	s.ActualCoverage.count(row, actualPriced, row.Status != StatusCreating)
	s.ProjectedCoverage.count(row, projectedPriced, row.Status != StatusDeleting)
}

// overviewResourceDisplay returns the RESOURCE column text: the URN, or for
// an expansion child a "↳ " indent before the namespace (live rows) or URN
// (projected rows).
func overviewResourceDisplay(row OverviewRow, liveChildName string) string {
	if row.ParentURN == "" {
		return row.URN
	}
	if liveChildName != "" {
		return "↳ " + liveChildName
	}
	return "↳ " + row.URN
}

// ExtractResourceDisplayName returns the rightmost "::"-separated URN
// component for display.
func ExtractResourceDisplayName(urn string) string {
	if urn == "" {
		return urn
	}
	parts := strings.Split(urn, "::")
	return parts[len(parts)-1]
}

// TruncateOverviewResource shortens s to maxLen runes, appending an ellipsis
// when truncation occurs. It is rune-aware so multibyte UTF-8 characters are
// never split. Returns "" when maxLen <= 0.
func TruncateOverviewResource(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	if maxLen <= truncateMinLen {
		return string(runes[:maxLen])
	}
	return string(runes[:maxLen-truncateMinLen]) + "..."
}
