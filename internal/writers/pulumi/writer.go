package pulumi

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pulumicloud"
	"github.com/rshade/finfocus/internal/writers"
	"github.com/rshade/finfocus/pkg/version"
)

const (
	// TagProjected is the stack tag carrying projected monthly cost.
	TagProjected = "finfocus:projected"
	// TagMTD is the stack tag carrying month-to-date cost and UTC date.
	TagMTD = "finfocus:mtd"
	// TagUnpriced is the stack tag carrying the unpriced projected resource count.
	TagUnpriced = "finfocus:unpriced"
	// TagBasis is the stack tag carrying what the projected total holds: list,
	// billed, or mixed. It is removed with TagProjected when the total is
	// unavailable.
	TagBasis = "finfocus:basis"
	// AnnotationKind is the Pulumi Cloud annotation kind for FinFocus cost documents.
	AnnotationKind = "finfocus-cost"
	// AnnotationSource is the Pulumi Cloud annotation source identifier.
	AnnotationSource = "finfocus"
	// AnnotationAPIVersion is the Pulumi Cloud annotation API version query parameter.
	AnnotationAPIVersion = 1
	// AnnotationSchemaVersion is the JSON schemaVersion inside the finfocus-cost document.
	AnnotationSchemaVersion = 1

	expectedTagCount = 4
)

// AnnotationPeriod represents the UTC month-to-date window inside AnnotationDocument.
type AnnotationPeriod struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// AnnotationTotals holds the projected and month-to-date totals in AnnotationDocument.
type AnnotationTotals struct {
	Projected *float64 `json:"projected"`
	MTD       *float64 `json:"mtd"`
}

// AnnotationCoverage holds the projected and month-to-date resource coverage counts.
type AnnotationCoverage struct {
	Projected engine.TotalCoverage `json:"projected"`
	MTD       engine.TotalCoverage `json:"mtd"`
}

// AnnotationDocument is the JSON body written to the finfocus-cost stack annotation.
type AnnotationDocument struct {
	SchemaVersion      int                     `json:"schemaVersion"`
	GeneratedAt        string                  `json:"generatedAt"`
	FinFocusVersion    version.Version         `json:"finfocusVersion"`
	StackUpdateVersion int                     `json:"stackUpdateVersion"`
	UsageProfile       string                  `json:"usageProfile"`
	ProjectedBasis     string                  `json:"projectedBasis,omitempty"`
	EffectiveBasis     string                  `json:"effectiveBasis,omitempty"`
	HoursPerMonth      int                     `json:"hoursPerMonth"`
	Currency           string                  `json:"currency"`
	MTDPeriod          AnnotationPeriod        `json:"mtdPeriod"`
	Totals             AnnotationTotals        `json:"totals"`
	Coverage           AnnotationCoverage      `json:"coverage"`
	Resources          []writers.ResourceEntry `json:"resources"`
}

// Writer publishes cost publications to Pulumi Cloud stack tags and annotations.
type Writer struct {
	client pulumicloud.MetadataClient
}

// NewWriter constructs a Pulumi Cloud Writer backed by client.
func NewWriter(client pulumicloud.MetadataClient) *Writer {
	return &Writer{client: client}
}

// Write publishes pub as three stack tags and the finfocus-cost stack annotation.
// In dry-run mode it computes exact tag values and annotation size with zero HTTP writes.
func (w *Writer) Write(
	ctx context.Context,
	pub writers.Publication,
	opts writers.WriteOptions,
) (writers.WriteResult, error) {
	if w == nil || (!opts.DryRun && w.client == nil) {
		return writers.WriteResult{}, errors.New("pulumi metadata client is required")
	}

	doc := buildAnnotationDocument(pub)
	rawDoc, err := json.Marshal(doc)
	if err != nil {
		return writers.WriteResult{}, fmt.Errorf("marshaling cost annotation: %w", err)
	}

	tagOps, tagsMap := buildTagSpecs(pub)
	result := writers.WriteResult{
		Stack:             pub.StackPath(),
		StackVersion:      pub.StackVersion,
		DryRun:            opts.DryRun,
		UsageProfile:      pub.UsageProfile,
		ProjectedBasis:    pub.ProjectedBasis,
		EffectiveBasis:    pub.EffectiveBasis,
		BasisNote:         pub.BasisNote,
		Currency:          pub.Currency,
		AnnotationBytes:   len(rawDoc),
		ProjectedCoverage: pub.ProjectedCoverage,
		ActualCoverage:    pub.ActualCoverage,
		Tags:              tagsMap,
	}

	if opts.DryRun {
		result.Outcomes = buildDryRunOutcomes(tagOps, len(rawDoc))
		return result, nil
	}

	stackRef := pulumicloud.StackRef{Org: pub.Org, Project: pub.Project, Stack: pub.Stack}
	meta, err := w.client.GetStack(ctx, stackRef)
	if err != nil {
		return writers.WriteResult{}, MapMetadataError(err, stackRef)
	}
	if err = RefuseDuringDeployment(meta, stackRef); err != nil {
		return writers.WriteResult{}, err
	}
	if meta.Version != pub.StackVersion {
		return writers.WriteResult{}, fmt.Errorf(
			"%w for %s (priced version %d, current version %d)",
			writers.ErrStackVersionChanged, pub.StackPath(), pub.StackVersion, meta.Version,
		)
	}

	var writeErrs []error
	outcomes := make([]writers.WriteOutcome, 0, len(tagOps)+1)
	for _, op := range tagOps {
		outcome, opErr := w.applyTagOp(ctx, stackRef, meta.Tags, op)
		outcomes = append(outcomes, outcome)
		if opErr != nil {
			writeErrs = append(writeErrs, opErr)
		}
	}

	annotOutcome, annotErr := w.applyAnnotation(ctx, stackRef, doc, len(rawDoc))
	outcomes = append(outcomes, annotOutcome)
	if annotErr != nil {
		writeErrs = append(writeErrs, annotErr)
	}

	result.Outcomes = outcomes
	if len(writeErrs) > 0 {
		return result, errors.Join(writeErrs...)
	}
	return result, nil
}

type tagOp struct {
	name   string
	value  string
	remove bool
	// reason says why a removal is planned; a dry run reports it.
	reason string
}

const (
	removeReasonUnavailable = "dry-run: earlier tag would be removed if present (total unavailable)"
	removeReasonNoPriced    = "dry-run: earlier tag would be removed if present (no priced resource to name)"
)

func buildTagSpecs(pub writers.Publication) ([]tagOp, map[string]string) {
	tagsMap := make(map[string]string, expectedTagCount)
	ops := make([]tagOp, 0, expectedTagCount)

	if pub.ProjectedTotal != nil {
		val := fmt.Sprintf("%.2f %s", writers.RoundCents(*pub.ProjectedTotal), pub.Currency)
		tagsMap[TagProjected] = val
		ops = append(ops, tagOp{name: TagProjected, value: val})
	} else {
		ops = append(ops, tagOp{name: TagProjected, remove: true})
	}

	if pub.MTDTotal != nil {
		val := fmt.Sprintf(
			"%.2f %s as of %s",
			writers.RoundCents(*pub.MTDTotal),
			pub.Currency,
			pub.Period.End.UTC().Format("2006-01-02"),
		)
		tagsMap[TagMTD] = val
		ops = append(ops, tagOp{name: TagMTD, value: val})
	} else {
		ops = append(ops, tagOp{name: TagMTD, remove: true})
	}

	unpricedVal := strconv.Itoa(pub.ProjectedCoverage.Unpriced)
	tagsMap[TagUnpriced] = unpricedVal
	ops = append(ops, tagOp{name: TagUnpriced, value: unpricedVal})

	switch {
	case pub.ProjectedTotal == nil:
		ops = append(ops, tagOp{name: TagBasis, remove: true, reason: removeReasonUnavailable})
	case pub.EffectiveBasis == "":
		ops = append(ops, tagOp{name: TagBasis, remove: true, reason: removeReasonNoPriced})
	default:
		tagsMap[TagBasis] = pub.EffectiveBasis
		ops = append(ops, tagOp{name: TagBasis, value: pub.EffectiveBasis})
	}

	return ops, tagsMap
}

func buildDryRunOutcomes(ops []tagOp, annotationBytes int) []writers.WriteOutcome {
	outcomes := make([]writers.WriteOutcome, 0, len(ops)+1)
	for _, op := range ops {
		if op.remove {
			outcomes = append(outcomes, writers.WriteOutcome{
				Target: op.name,
				Kind:   writers.OutcomeKindTag,
				Status: writers.OutcomeSkipped,
				Reason: cmp.Or(op.reason, removeReasonUnavailable),
			})
			continue
		}
		outcomes = append(outcomes, writers.WriteOutcome{
			Target: op.name,
			Kind:   writers.OutcomeKindTag,
			Status: writers.OutcomeSkipped,
			Value:  op.value,
		})
	}
	outcomes = append(outcomes, writers.WriteOutcome{
		Target:    AnnotationKind,
		Kind:      writers.OutcomeKindAnnotation,
		Status:    writers.OutcomeSkipped,
		SizeBytes: annotationBytes,
	})
	return outcomes
}

func (w *Writer) applyTagOp(
	ctx context.Context,
	stack pulumicloud.StackRef,
	existingTags map[string]string,
	op tagOp,
) (writers.WriteOutcome, error) {
	_, exists := existingTags[op.name]
	if op.remove {
		if !exists {
			return writers.WriteOutcome{
				Target: op.name,
				Kind:   writers.OutcomeKindTag,
				Status: writers.OutcomeAlreadyAbsent,
			}, nil
		}
		removed, err := w.client.DeleteStackTag(ctx, stack, op.name)
		if err != nil {
			mapped := MapMetadataError(err, stack)
			return writers.WriteOutcome{
				Target: op.name,
				Kind:   writers.OutcomeKindTag,
				Status: writers.OutcomeFailed,
				Reason: mapped.Error(),
			}, fmt.Errorf("removing tag %s: %w", op.name, mapped)
		}
		status := writers.OutcomeAlreadyAbsent
		if removed {
			status = writers.OutcomeRemoved
		}
		return writers.WriteOutcome{
			Target: op.name,
			Kind:   writers.OutcomeKindTag,
			Status: status,
		}, nil
	}

	if err := w.client.SetStackTag(ctx, stack, op.name, op.value, exists); err != nil {
		mapped := MapMetadataError(err, stack)
		return writers.WriteOutcome{
			Target: op.name,
			Kind:   writers.OutcomeKindTag,
			Status: writers.OutcomeFailed,
			Value:  op.value,
			Reason: mapped.Error(),
		}, fmt.Errorf("writing tag %s: %w", op.name, mapped)
	}
	return writers.WriteOutcome{
		Target: op.name,
		Kind:   writers.OutcomeKindTag,
		Status: writers.OutcomeWritten,
		Value:  op.value,
	}, nil
}

func (w *Writer) applyAnnotation(
	ctx context.Context,
	stack pulumicloud.StackRef,
	doc AnnotationDocument,
	sizeBytes int,
) (writers.WriteOutcome, error) {
	err := w.client.UpsertStackAnnotation(
		ctx, stack, AnnotationKind, AnnotationSource, AnnotationAPIVersion, doc,
	)
	if err != nil {
		mapped := MapMetadataError(err, stack)
		return writers.WriteOutcome{
			Target:    AnnotationKind,
			Kind:      writers.OutcomeKindAnnotation,
			Status:    writers.OutcomeFailed,
			SizeBytes: sizeBytes,
			Reason:    mapped.Error(),
		}, fmt.Errorf("writing annotation %s: %w", AnnotationKind, mapped)
	}
	return writers.WriteOutcome{
		Target:    AnnotationKind,
		Kind:      writers.OutcomeKindAnnotation,
		Status:    writers.OutcomeWritten,
		SizeBytes: sizeBytes,
	}, nil
}

func buildAnnotationDocument(pub writers.Publication) AnnotationDocument {
	resources := pub.Resources
	if resources == nil {
		resources = []writers.ResourceEntry{}
	}
	return AnnotationDocument{
		SchemaVersion:      AnnotationSchemaVersion,
		GeneratedAt:        pub.GeneratedAt.UTC().Format(time.RFC3339),
		FinFocusVersion:    pub.FinFocusVersion,
		StackUpdateVersion: pub.StackVersion,
		UsageProfile:       pub.UsageProfile,
		ProjectedBasis:     pub.ProjectedBasis,
		EffectiveBasis:     pub.EffectiveBasis,
		HoursPerMonth:      pub.HoursPerMonth,
		Currency:           pub.Currency,
		MTDPeriod: AnnotationPeriod{
			Start: pub.Period.Start.UTC().Format(time.RFC3339),
			End:   pub.Period.End.UTC().Format(time.RFC3339),
		},
		Totals: AnnotationTotals{
			Projected: pub.ProjectedTotal,
			MTD:       pub.MTDTotal,
		},
		Coverage: AnnotationCoverage{
			Projected: pub.ProjectedCoverage,
			MTD:       pub.ActualCoverage,
		},
		Resources: resources,
	}
}

// RefuseDuringDeployment returns writers.ErrDeploymentInProgress when meta shows a
// running stack operation. A push checks it before pricing and again before writing.
func RefuseDuringDeployment(meta pulumicloud.StackMetadata, stack pulumicloud.StackRef) error {
	if !meta.OperationInProgress {
		return nil
	}
	return fmt.Errorf(
		"%w on %s: refuse to publish while a deployment is running",
		writers.ErrDeploymentInProgress, stack.Path(),
	)
}

// MapMetadataError turns a Pulumi Cloud metadata error into the publishing error
// FinFocus reports: a 403 names the stack write permission and a 401 the rejected
// token, without any response body.
func MapMetadataError(err error, stack pulumicloud.StackRef) error {
	switch {
	case errors.Is(err, pulumicloud.ErrForbidden):
		return fmt.Errorf(
			"%w for %s: token lacks Pulumi Cloud stack write permission (requires stack write/admin access)",
			writers.ErrPermissionDenied, stack.Path(),
		)
	case errors.Is(err, pulumicloud.ErrPayloadTooLarge):
		return fmt.Errorf("%w for %s", writers.ErrPayloadTooLarge, stack.Path())
	default:
		return err
	}
}
