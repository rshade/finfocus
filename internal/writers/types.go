// Package writers defines the domain model, publication builder, and
// destination interface for publishing deployed stack costs.
package writers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/pkg/version"
)

const (
	centsMultiplier = 100
)

var (
	// ErrStackVersionChanged indicates the Pulumi Cloud stack update version changed before writing.
	ErrStackVersionChanged = errors.New("stack update version changed while gathering costs")
	// ErrDeploymentInProgress indicates a Pulumi Cloud stack operation is currently running.
	ErrDeploymentInProgress = errors.New("stack deployment is currently in progress")
	// ErrPermissionDenied indicates the Pulumi Cloud token lacks stack write permission.
	ErrPermissionDenied = errors.New("pulumi cloud stack write permission denied")
	// ErrPayloadTooLarge indicates the annotation payload exceeded the backend size limit.
	ErrPayloadTooLarge = errors.New("cost annotation payload exceeds Pulumi Cloud size limit")
	// ErrPushUnavailable indicates publishing is unavailable for the current session or stack.
	ErrPushUnavailable = errors.New("cost publishing unavailable for this stack")
	// ErrInvalidCostValue indicates a malformed CostValue.
	ErrInvalidCostValue = errors.New("invalid cost value")
	// ErrInvalidPublication indicates invalid publication input metadata.
	ErrInvalidPublication = errors.New("invalid publication input")
)

// Writer publishes a cost publication to an external destination.
type Writer interface {
	Write(ctx context.Context, pub Publication, opts WriteOptions) (WriteResult, error)
}

// CostValueKind identifies the state of a per-resource cost cell.
type CostValueKind string

const (
	// CostValuePriced indicates a finite non-negative numeric cost rounded to two decimals.
	CostValuePriced CostValueKind = "priced"
	// CostValueNoData indicates no pricing source returned a price for the resource.
	CostValueNoData CostValueKind = "no_cost_data"
	// CostValueError indicates a pricing lookup failed for the resource.
	CostValueError CostValueKind = "no_cost_data:error"
)

// CostValue represents one resource cost cell for either projected monthly or month-to-date cost.
type CostValue struct {
	Kind   CostValueKind
	Amount *float64
}

// NewPricedCost constructs a priced CostValue rounded to two decimal places.
func NewPricedCost(amount float64) CostValue {
	rounded := RoundCents(amount)
	return CostValue{Kind: CostValuePriced, Amount: &rounded}
}

// NoCostData constructs an unpriced CostValue ("no_cost_data").
func NoCostData() CostValue {
	return CostValue{Kind: CostValueNoData}
}

// CostDataError constructs a failed-lookup CostValue ("no_cost_data:error").
func CostDataError() CostValue {
	return CostValue{Kind: CostValueError}
}

// RoundCents rounds amount to two decimal places and normalizes -0.0 to 0.0.
func RoundCents(amount float64) float64 {
	if math.IsNaN(amount) || math.IsInf(amount, 0) {
		return amount
	}
	rounded := math.Round(amount*centsMultiplier) / centsMultiplier
	if rounded == 0 {
		return 0
	}
	return rounded
}

// Validate checks that the CostValue is well-formed.
func (c CostValue) Validate() error {
	switch c.Kind {
	case CostValuePriced:
		if c.Amount == nil {
			return fmt.Errorf("%w: priced value requires non-nil amount", ErrInvalidCostValue)
		}
		if math.IsNaN(*c.Amount) || math.IsInf(*c.Amount, 0) || *c.Amount < 0 {
			return fmt.Errorf("%w: amount must be finite and >= 0, got %v", ErrInvalidCostValue, *c.Amount)
		}
		return nil
	case CostValueNoData, CostValueError:
		if c.Amount != nil {
			return fmt.Errorf("%w: non-priced kind %q must not carry an amount", ErrInvalidCostValue, c.Kind)
		}
		return nil
	default:
		return fmt.Errorf("%w: unknown kind %q", ErrInvalidCostValue, c.Kind)
	}
}

// MarshalJSON encodes priced values as a JSON number and missing/failed values as string sentinels.
func (c CostValue) MarshalJSON() ([]byte, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	if c.Kind == CostValuePriced {
		return json.Marshal(RoundCents(*c.Amount))
	}
	return json.Marshal(string(c.Kind))
}

// UnmarshalJSON decodes a numeric cost or a sentinel string ("no_cost_data" / "no_cost_data:error").
func (c *CostValue) UnmarshalJSON(data []byte) error {
	var num float64
	if err := json.Unmarshal(data, &num); err == nil {
		val := NewPricedCost(num)
		if valErr := val.Validate(); valErr != nil {
			return valErr
		}
		*c = val
		return nil
	}
	var str string
	if err := json.Unmarshal(data, &str); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidCostValue, err)
	}
	switch CostValueKind(str) {
	case CostValueNoData:
		*c = NoCostData()
		return nil
	case CostValueError:
		*c = CostDataError()
		return nil
	case CostValuePriced:
		return fmt.Errorf("%w: priced kind must be a JSON number", ErrInvalidCostValue)
	default:
		return fmt.Errorf("%w: unknown sentinel %q", ErrInvalidCostValue, str)
	}
}

// ResourceEntry is the strictly whitelisted per-resource cost record for publication (FR-013).
type ResourceEntry struct {
	URN       string    `json:"urn"`
	Type      string    `json:"type"`
	Status    string    `json:"status"`
	Projected CostValue `json:"projected"`
	MTD       CostValue `json:"mtd"`
	// ProjectedBasis is list or billed for a priced projected cost.
	ProjectedBasis string `json:"projectedBasis,omitempty"`
}

// PublicationInput carries the inputs needed by BuildPublication.
type PublicationInput struct {
	Org             string
	Project         string
	Stack           string
	StackVersion    int
	GeneratedAt     time.Time
	FinFocusVersion version.Version
	UsageProfile    string
	// ProjectedBasis is the basis choice the rows were priced with.
	ProjectedBasis string
	Period         engine.DateRange
	Overview       engine.OverviewResult
}

// Publication is the complete, whitelisted cost snapshot for one deployed stack.
type Publication struct {
	Org             string          `json:"org"`
	Project         string          `json:"project"`
	Stack           string          `json:"stack"`
	StackVersion    int             `json:"stackUpdateVersion"`
	GeneratedAt     time.Time       `json:"generatedAt"`
	FinFocusVersion version.Version `json:"finfocusVersion"`
	UsageProfile    string          `json:"usageProfile"`
	ProjectedBasis  string          `json:"projectedBasis,omitempty"`
	// EffectiveBasis is what the projected total holds: list, billed, or
	// mixed. It differs from ProjectedBasis, the requested mode, when rows fell
	// back to list price. Empty when the total is unavailable.
	EffectiveBasis string `json:"effectiveBasis,omitempty"`
	// BasisNote is the mixed-total sentence, empty when the total is homogeneous.
	BasisNote         string               `json:"basisNote,omitempty"`
	HoursPerMonth     int                  `json:"hoursPerMonth"`
	Currency          string               `json:"currency"`
	Period            engine.DateRange     `json:"mtdPeriod"`
	ProjectedTotal    *float64             `json:"projectedTotal"`
	MTDTotal          *float64             `json:"mtdTotal"`
	ProjectedCoverage engine.TotalCoverage `json:"projectedCoverage"`
	ActualCoverage    engine.TotalCoverage `json:"actualCoverage"`
	Resources         []ResourceEntry      `json:"resources"`
}

// StackPath returns the "<org>/<project>/<stack>" identifier.
func (p Publication) StackPath() string {
	return p.Org + "/" + p.Project + "/" + p.Stack
}

// WriteOptions controls how a Writer executes a publication write.
type WriteOptions struct {
	DryRun bool
}

// OutcomeStatus describes the result of publishing one tag or annotation target.
type OutcomeStatus string

const (
	// OutcomeWritten indicates the target tag or annotation was written.
	OutcomeWritten OutcomeStatus = "written"
	// OutcomeRemoved indicates an obsolete tag was removed because its total is unavailable.
	OutcomeRemoved OutcomeStatus = "removed"
	// OutcomeAlreadyAbsent indicates an unavailable total's tag did not exist on the stack.
	OutcomeAlreadyAbsent OutcomeStatus = "already_absent"
	// OutcomeSkipped indicates the write was simulated under dry-run mode.
	OutcomeSkipped OutcomeStatus = "skipped"
	// OutcomeFailed indicates writing or removing the target failed.
	OutcomeFailed OutcomeStatus = "failed"
)

// WriteOutcome records the result for one published tag or annotation.
type WriteOutcome struct {
	Target    string        `json:"target"`
	Kind      string        `json:"kind"`
	Status    OutcomeStatus `json:"status"`
	Value     string        `json:"value,omitempty"`
	SizeBytes int           `json:"sizeBytes,omitempty"`
	Reason    string        `json:"reason,omitempty"`
}

// WriteResult summarizes the outcome of a Writer.Write call for CLI and Web UI reporting.
type WriteResult struct {
	Stack             string               `json:"stack"`
	StackVersion      int                  `json:"stackUpdateVersion"`
	DryRun            bool                 `json:"dryRun"`
	UsageProfile      string               `json:"usageProfile,omitempty"`
	ProjectedBasis    string               `json:"projectedBasis,omitempty"`
	EffectiveBasis    string               `json:"effectiveBasis,omitempty"`
	BasisNote         string               `json:"basisNote,omitempty"`
	Currency          string               `json:"currency"`
	AnnotationBytes   int                  `json:"annotationBytes"`
	ProjectedCoverage engine.TotalCoverage `json:"projectedCoverage"`
	ActualCoverage    engine.TotalCoverage `json:"actualCoverage"`
	Tags              map[string]string    `json:"tags,omitempty"           datakey:"true"`
	Outcomes          []WriteOutcome       `json:"outcomes"`
}

// HasFailures reports whether any outcome recorded a write failure.
func (r WriteResult) HasFailures() bool {
	for _, o := range r.Outcomes {
		if o.Status == OutcomeFailed {
			return true
		}
	}
	return false
}
