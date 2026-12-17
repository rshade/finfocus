package writers

import (
	"fmt"
	"sort"
	"strings"

	"github.com/rshade/finfocus/internal/engine"
)

// BuildPublication projects an engine.OverviewResult into a whitelisted Publication
// without computing any costs of its own (FR-008, FR-013).
func BuildPublication(input PublicationInput) (Publication, error) {
	if err := validatePublicationInput(input); err != nil {
		return Publication{}, err
	}

	period := engine.DateRange{
		Start: input.Period.Start.UTC(),
		End:   input.Period.End.UTC(),
	}

	projTotal := coveredTotalPtr(input.Overview.Summary.ProjectedCoverage, input.Overview.Summary.TotalProjected)
	mtdTotal := coveredTotalPtr(input.Overview.Summary.ActualCoverage, input.Overview.Summary.TotalActual)

	resources := make([]ResourceEntry, 0, len(input.Overview.Rows))
	for _, row := range input.Overview.Rows {
		if row.ExpansionSource == engine.ExpansionSourceLive {
			continue
		}
		entry := ResourceEntry{
			URN:       row.URN,
			Type:      row.Type,
			Status:    row.Status.String(),
			Projected: projectedCostValue(row),
			MTD:       mtdCostValue(row),
		}
		if entry.Projected.Kind == CostValuePriced && row.ProjectedCost != nil {
			entry.ProjectedBasis = row.ProjectedCost.Basis
		}
		if err := entry.Projected.Validate(); err != nil {
			return Publication{}, fmt.Errorf("resource %q projected cost: %w", row.URN, err)
		}
		if err := entry.MTD.Validate(); err != nil {
			return Publication{}, fmt.Errorf("resource %q mtd cost: %w", row.URN, err)
		}
		resources = append(resources, entry)
	}
	sort.Slice(resources, func(i, j int) bool {
		if resources[i].URN != resources[j].URN {
			return resources[i].URN < resources[j].URN
		}
		return resources[i].Type < resources[j].Type
	})

	effective, note := effectiveBasis(resources, projTotal)
	return Publication{
		Org:               input.Org,
		Project:           input.Project,
		Stack:             input.Stack,
		StackVersion:      input.StackVersion,
		GeneratedAt:       input.GeneratedAt.UTC(),
		FinFocusVersion:   input.FinFocusVersion,
		UsageProfile:      input.UsageProfile,
		ProjectedBasis:    input.ProjectedBasis,
		EffectiveBasis:    effective,
		BasisNote:         note,
		HoursPerMonth:     engine.HoursPerMonth,
		Currency:          input.Overview.Summary.Currency,
		Period:            period,
		ProjectedTotal:    projTotal,
		MTDTotal:          mtdTotal,
		ProjectedCoverage: input.Overview.Summary.ProjectedCoverage,
		ActualCoverage:    input.Overview.Summary.ActualCoverage,
		Resources:         resources,
	}, nil
}

func validatePublicationInput(input PublicationInput) error {
	if input.Overview.Summary.MixedCurrencies {
		return engine.ErrMixedCurrencies
	}
	if strings.TrimSpace(input.Org) == "" || strings.TrimSpace(input.Project) == "" ||
		strings.TrimSpace(input.Stack) == "" {
		return fmt.Errorf("%w: org, project, and stack are required", ErrInvalidPublication)
	}
	if strings.TrimSpace(input.Overview.Summary.Currency) == "" {
		return fmt.Errorf("%w: overview currency is required", ErrInvalidPublication)
	}
	if strings.TrimSpace(input.UsageProfile) == "" {
		return fmt.Errorf("%w: usage profile is required", ErrInvalidPublication)
	}
	if input.StackVersion < 0 {
		return fmt.Errorf("%w: stack version must be >= 0, got %d", ErrInvalidPublication, input.StackVersion)
	}
	if input.GeneratedAt.IsZero() {
		return fmt.Errorf("%w: generated timestamp is required", ErrInvalidPublication)
	}
	if err := input.FinFocusVersion.Validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidPublication, err)
	}
	if err := input.Period.Validate(); err != nil {
		return fmt.Errorf("%w: invalid period: %w", ErrInvalidPublication, err)
	}
	return nil
}

func coveredTotalPtr(cov engine.TotalCoverage, total float64) *float64 {
	if cov.Unavailable() {
		return nil
	}
	rounded := RoundCents(total)
	return &rounded
}

func projectedCostValue(row engine.OverviewRowResult) CostValue {
	if row.ProjectedFailed {
		return CostDataError()
	}
	if row.Projected != nil {
		return NewPricedCost(*row.Projected)
	}
	if row.Source.ProjectedPricingFailed {
		return CostDataError()
	}
	return NoCostData()
}

func mtdCostValue(row engine.OverviewRowResult) CostValue {
	if row.ActualFailed {
		return CostDataError()
	}
	if row.ActualMTD != nil {
		return NewPricedCost(*row.ActualMTD)
	}
	return NoCostData()
}

// effectiveBasis names what a projected total holds, from the priced rows that
// make it up: an unlabeled amount is list price. It is empty when the total is
// unavailable, like the projected tag it describes.
func effectiveBasis(resources []ResourceEntry, total *float64) (string, string) {
	if total == nil {
		return "", ""
	}
	billed, list := 0, 0
	for _, entry := range resources {
		if entry.Projected.Kind != CostValuePriced {
			continue
		}
		if entry.ProjectedBasis == "billed" {
			billed++
		} else {
			list++
		}
	}
	return engine.BasisOfCounts(billed, list), engine.BasisCountsNote(billed, list)
}
