package viewmodel

import (
	"fmt"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/internal/sourcepos"
)

// OverviewDetailRecommendation pairs an active recommendation with its canonical
// savings display for both overview detail renderers.
type OverviewDetailRecommendation struct {
	Recommendation engine.Recommendation `json:"recommendation"`
	ActionDisplay  string                `json:"actionDisplay"`
	SavingsDisplay string                `json:"savingsDisplay"`
	// SpotDisplay is the recommendation's spot label, omitted when it does not target spot.
	SpotDisplay string `json:"spotDisplay,omitempty"`
}

// OverviewDetailRecommendations selects the active recommendations shown in the
// overview detail. Dismissed and snoozed items remain available in list counts.
func OverviewDetailRecommendations(recs []engine.Recommendation) []OverviewDetailRecommendation {
	result := make([]OverviewDetailRecommendation, 0, len(recs))
	for _, rec := range recs {
		if rec.Status == engine.RecommendationStatusDismissed || rec.Status == engine.RecommendationStatusSnoozed {
			continue
		}
		result = append(
			result,
			OverviewDetailRecommendation{
				Recommendation: rec,
				ActionDisplay:  proto.ActionTypeLabelFromString(rec.Type),
				SavingsDisplay: engine.FormatOverviewCurrency(rec.EstimatedSavings),
				SpotDisplay:    rec.SpotDisplay(),
			},
		)
	}
	return result
}

const (
	// DeclaredAtUnrecorded is the detail sentence when a project was loaded and
	// this resource has no recorded declaration location.
	DeclaredAtUnrecorded = "No recorded location."
	// DeclaredAtUnavailable is the detail sentence when the load had no project
	// directory, so declaration locations were not resolved.
	DeclaredAtUnavailable = "Not available for this run. There is no project directory, " +
		"so declaration locations are not resolved."
)

// DeclaredAtDisplay is the one "Declared at" rule for the Overview detail and
// the Recommendations dialog. It returns "file:line" when loc is set, and
// otherwise the sentence that explains why it is missing: DeclaredAtUnavailable
// when the load had no project directory (resolved is false), or
// DeclaredAtUnrecorded. Exactly one of the two results is non-empty.
func DeclaredAtDisplay(loc *sourcepos.Location, resolved bool) (string, string) {
	switch {
	case loc != nil:
		return fmt.Sprintf("%s:%d", loc.File, loc.Line), ""
	case !resolved:
		return "", DeclaredAtUnavailable
	default:
		return "", DeclaredAtUnrecorded
	}
}

// OverviewDetailDisplay projects the existing overview detail sections without changing source JSON.
type OverviewDetailDisplay struct {
	ActualBreakdown    []CostBreakdown `json:"actualBreakdown"`
	ProjectedBreakdown []CostBreakdown `json:"projectedBreakdown"`
	Impact             []DisplayField  `json:"impact"`
	Drift              []DisplayField  `json:"drift"`
	// DeclaredAt is "file:line" of the declaration, omitted when none is recorded.
	DeclaredAt string `json:"declaredAt,omitempty"`
	// DeclaredAtNote explains a missing DeclaredAt. It is omitted when DeclaredAt is set.
	DeclaredAtNote string `json:"declaredAtNote,omitempty"`
	// Unpriced lists why the resource has no projected price, one line per
	// plugin that declined it.
	Unpriced []string `json:"unpriced,omitempty"`
	// Policy lists each rule's outcome. It is omitted for a row that was not
	// checked, and empty when no rule applies.
	Policy []PolicyOutcomeDisplay `json:"policy,omitzero"`
	// BilledCostDisplay, CalculatedCostDisplay, BilledThrough, and
	// CalculatedNote describe an actual cost that continues past the settled
	// bill. They are empty when nothing was calculated. The browser prints
	// them as written.
	BilledCostDisplay     string `json:"billedCostDisplay,omitempty"`
	CalculatedCostDisplay string `json:"calculatedCostDisplay,omitempty"`
	BilledThrough         string `json:"billedThrough,omitempty"`
	CalculatedNote        string `json:"calculatedNote,omitempty"`
}

// PolicyOutcomeDisplay is one rule's outcome for a resource. The names and the
// reason can be plugin text, so a page writes them as plain text.
type PolicyOutcomeDisplay struct {
	Source string `json:"source"`
	Rule   string `json:"rule"`
	Result string `json:"result"`
	Reason string `json:"reason"`
}

func policyOutcomeDisplays(policy *engine.ResourcePolicy) []PolicyOutcomeDisplay {
	if policy == nil {
		return nil
	}
	displays := make([]PolicyOutcomeDisplay, 0, len(policy.Outcomes))
	for _, outcome := range policy.Outcomes {
		displays = append(displays, PolicyOutcomeDisplay{
			Source: outcome.Source, Rule: outcome.RuleID, Result: outcome.Display(), Reason: outcome.Reason(),
		})
	}
	return displays
}

// BuildOverviewDetailDisplay shares overview detail currency, impact and drift conventions.
// locationsResolved is false when the load had no project directory.
func BuildOverviewDetailDisplay(
	row engine.OverviewRowResult,
	dayOfMonth int,
	locationsResolved bool,
) OverviewDetailDisplay {
	display := OverviewDetailDisplay{Impact: OverviewImpactDisplay(row, dayOfMonth), Drift: OverviewDriftDisplay(row)}
	display.DeclaredAt, display.DeclaredAtNote = DeclaredAtDisplay(row.Location, locationsResolved)
	if row.ActualCost != nil {
		display.ActualBreakdown = BreakdownDisplay(row.ActualCost.Breakdown, false)
		if row.ActualCost.CalculatedCost != 0 {
			display.BilledCostDisplay = engine.FormatOverviewCurrency(row.ActualCost.BilledCost)
			display.CalculatedCostDisplay = engine.FormatOverviewCurrency(row.ActualCost.CalculatedCost)
			display.BilledThrough = row.ActualCost.BilledThrough
			display.CalculatedNote = engine.CalculatedActualNote(row.ActualCost.BilledThrough)
		}
	}
	display.Unpriced = row.Source.UnpricedLines(false)
	display.Policy = policyOutcomeDisplays(row.Source.Policy)
	if row.ProjectedCost != nil {
		display.ProjectedBreakdown = BreakdownDisplay(row.ProjectedCost.Breakdown, false)
	}
	return display
}

// OverviewImpactDisplay projects status-dependent cost impact using shared engine calculations.
func OverviewImpactDisplay(row engine.OverviewRowResult, dayOfMonth int) []DisplayField {
	if (row.Status == engine.StatusActive && !row.Source.PriceMovedByReference()) || row.Delta == nil {
		return nil
	}
	fields := []DisplayField{}
	switch row.Status {
	case engine.StatusUpdating, engine.StatusReplacing, engine.StatusActive:
		current := engine.ForceExtrapolateActual(row.Source, dayOfMonth)
		if baseline, ok := engine.GetBaselineProjectedMonthlyCost(row.Source); ok {
			current = baseline
		}
		fields = append(
			fields,
			DisplayField{Name: "Current (est. monthly)", Value: engine.FormatOverviewCurrency(current)},
			DisplayField{
				Name:  "After Change",
				Value: engine.FormatOverviewCurrency(engine.GetProjectedMonthlyCost(row.Source)),
			},
		)
	case engine.StatusCreating:
		fields = append(
			fields,
			DisplayField{
				Name:  "New Monthly Cost",
				Value: engine.FormatOverviewCurrency(engine.GetProjectedMonthlyCost(row.Source)),
			},
		)
	case engine.StatusDeleting:
		fields = append(
			fields,
			DisplayField{
				Name:  "Current (est. monthly)",
				Value: engine.FormatOverviewCurrency(engine.GetExtrapolatedActual(row.Source, dayOfMonth)),
			},
		)
	}
	return append(fields, DisplayField{Name: "Delta", Value: engine.FormatOverviewDelta(*row.Delta)})
}

// OverviewDriftDisplay projects the existing extrapolated, projected and delta amounts.
func OverviewDriftDisplay(row engine.OverviewRowResult) []DisplayField {
	if row.CostDrift == nil {
		return nil
	}
	return []DisplayField{
		{Name: "Extrapolated Monthly", Value: engine.FormatOverviewCurrency(row.CostDrift.ExtrapolatedMonthly)},
		{Name: "Projected", Value: engine.FormatOverviewCurrency(row.CostDrift.Projected)},
		{Name: "Delta", Value: engine.FormatOverviewCurrency(row.CostDrift.Delta)},
		{Name: "Drift", Value: fmt.Sprintf("%.1f%%", row.CostDrift.PercentDrift)},
	}
}
