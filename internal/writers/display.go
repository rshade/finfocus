package writers

import (
	"fmt"
	"strconv"
)

const (
	// OutcomeKindTag marks an outcome for one stack tag.
	OutcomeKindTag = "tag"
	// OutcomeKindAnnotation marks an outcome for the stack annotation.
	OutcomeKindAnnotation = "annotation"
)

// ResultDisplay is the report text for a WriteResult. The CLI's text output and
// the dashboard's confirmation dialog and status line print these strings and
// format nothing themselves.
type ResultDisplay struct {
	Stack    string `json:"stack"`
	Coverage string `json:"coverage"`
	// BasisNote is the mixed-total sentence, empty for a homogeneous total.
	BasisNote string           `json:"basisNote,omitempty"`
	Outcomes  []OutcomeDisplay `json:"outcomes"`
}

// OutcomeDisplay is one item's outcome as text. Detail is the tag value or the
// annotation size, followed by the reason when there is one.
type OutcomeDisplay struct {
	Target string `json:"target"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

// Display builds the report text for r.
func (r WriteResult) Display() ResultDisplay {
	mode := "live"
	if r.DryRun {
		mode = "dry-run"
	}
	projected := r.ProjectedCoverage
	actual := r.ActualCoverage
	outcomes := make([]OutcomeDisplay, 0, len(r.Outcomes))
	for _, o := range r.Outcomes {
		outcomes = append(outcomes, OutcomeDisplay{
			Target: o.Target,
			Status: string(o.Status),
			Detail: outcomeDetail(o),
		})
	}
	basis := ""
	if r.ProjectedBasis != "" {
		basis = ", basis " + r.ProjectedBasis
		if r.EffectiveBasis != "" && r.EffectiveBasis != r.ProjectedBasis {
			basis += " (effective " + r.EffectiveBasis + ")"
		}
	}
	return ResultDisplay{
		Stack: fmt.Sprintf(
			"%s (update version %d, profile %s%s, currency %s, %s)",
			r.Stack, r.StackVersion, r.UsageProfile, basis, r.Currency, mode,
		),
		Coverage: fmt.Sprintf(
			"projected %d/%d priced (%d unpriced), mtd %d/%d priced, annotation %s",
			projected.Priced, projected.Priced+projected.Unpriced, projected.Unpriced,
			actual.Priced, actual.Priced+actual.Unpriced, byteSize(r.AnnotationBytes),
		),
		BasisNote: r.BasisNote,
		Outcomes:  outcomes,
	}
}

func outcomeDetail(o WriteOutcome) string {
	detail := o.Value
	if o.Kind == OutcomeKindAnnotation {
		detail = byteSize(o.SizeBytes)
	}
	switch {
	case detail == "" && o.Reason == "":
		return "-"
	case detail == "":
		return o.Reason
	case o.Reason == "":
		return detail
	default:
		return detail + " (" + o.Reason + ")"
	}
}

func byteSize(n int) string {
	return strconv.Itoa(n) + " bytes"
}
