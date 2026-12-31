package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/internal/support"

	"github.com/rshade/finfocus/internal/sourcepos"
)

// maxMessageLen is the maximum length of an error message in OverviewRowError.
const maxMessageLen = 2048

// maxRegionLen is the maximum length of the Region field in StackContext.
const maxRegionLen = 128

// currencyCodeLen is the required length of ISO 4217 currency codes.
const currencyCodeLen = 3

// driftWarningThreshold is the absolute percent-drift above which IsWarning must be true.
const driftWarningThreshold = 10.0

// ErrOverviewValidation is returned when overview type validation fails.
var ErrOverviewValidation = errors.New("overview validation failed")

// ResourceStatus represents the lifecycle state of a resource in the overview.
type ResourceStatus int

const (
	// StatusActive indicates the resource exists and has no pending changes.
	StatusActive ResourceStatus = iota
	// StatusCreating indicates the resource is being created.
	StatusCreating
	// StatusUpdating indicates the resource is being updated.
	StatusUpdating
	// StatusDeleting indicates the resource is being deleted.
	StatusDeleting
	// StatusReplacing indicates the resource is being replaced (delete + create).
	StatusReplacing
)

// String returns the human-readable label for a ResourceStatus.
func (s ResourceStatus) String() string {
	switch s {
	case StatusActive:
		return "active"
	case StatusCreating:
		return "creating"
	case StatusUpdating:
		return "updating"
	case StatusDeleting:
		return "deleting"
	case StatusReplacing:
		return "replacing"
	default:
		return fmt.Sprintf("unknown(%d)", int(s))
	}
}

// MarshalJSON implements [json.Marshaler] to output ResourceStatus as string.
func (s ResourceStatus) MarshalJSON() ([]byte, error) {
	return json.Marshal(s.String())
}

// UnmarshalJSON implements [json.Unmarshaler] to parse ResourceStatus from string.
func (s *ResourceStatus) UnmarshalJSON(data []byte) error {
	var str string
	if err := json.Unmarshal(data, &str); err != nil {
		return fmt.Errorf("parsing resource status: %w", err)
	}
	switch str {
	case "active":
		*s = StatusActive
	case "creating":
		*s = StatusCreating
	case "updating":
		*s = StatusUpdating
	case "deleting":
		*s = StatusDeleting
	case "replacing":
		*s = StatusReplacing
	default:
		return fmt.Errorf("unknown resource status: %q", str)
	}
	return nil
}

// isValidResourceStatus returns true if the status is within the valid range.
func isValidResourceStatus(s ResourceStatus) bool {
	return s >= StatusActive && s <= StatusReplacing
}

// ErrorType categorises the kind of error encountered for a resource.
type ErrorType int

const (
	// ErrorTypeAuth indicates an authentication or authorisation failure.
	ErrorTypeAuth ErrorType = iota
	// ErrorTypeNetwork indicates a network connectivity failure.
	ErrorTypeNetwork
	// ErrorTypeRateLimit indicates a rate-limit / throttle response.
	ErrorTypeRateLimit
	// ErrorTypeUnknown indicates an unclassified error.
	ErrorTypeUnknown
)

// String returns the human-readable label for an ErrorType.
func (e ErrorType) String() string {
	switch e {
	case ErrorTypeAuth:
		return "auth"
	case ErrorTypeNetwork:
		return "network"
	case ErrorTypeRateLimit:
		return "rate_limit"
	case ErrorTypeUnknown:
		return "unknown"
	default:
		return fmt.Sprintf("unknown(%d)", int(e))
	}
}

// MarshalJSON implements [json.Marshaler] to output ErrorType as string.
func (e ErrorType) MarshalJSON() ([]byte, error) {
	return json.Marshal(e.String())
}

// UnmarshalJSON implements [json.Unmarshaler] to parse ErrorType from string.
func (e *ErrorType) UnmarshalJSON(data []byte) error {
	var str string
	if err := json.Unmarshal(data, &str); err != nil {
		return fmt.Errorf("parsing error type: %w", err)
	}
	switch str {
	case "auth":
		*e = ErrorTypeAuth
	case "network":
		*e = ErrorTypeNetwork
	case "rate_limit":
		*e = ErrorTypeRateLimit
	case "unknown":
		*e = ErrorTypeUnknown
	default:
		return fmt.Errorf("unknown error type: %q", str)
	}
	return nil
}

// isValidErrorType returns true if the error type is within the valid range.
func isValidErrorType(e ErrorType) bool {
	return e >= ErrorTypeAuth && e <= ErrorTypeUnknown
}

// DateRange represents a half-open time interval [Start, End).
type DateRange struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

// Validate checks that the DateRange is well-formed.
func (d DateRange) Validate() error {
	if d.Start.IsZero() {
		return fmt.Errorf("%w: start time is required", ErrOverviewValidation)
	}
	if d.End.IsZero() {
		return fmt.Errorf("%w: end time is required", ErrOverviewValidation)
	}
	if !d.End.After(d.Start) {
		if d.End.Equal(d.Start) {
			return fmt.Errorf("%w: zero-length date range (start and end are both %s)",
				ErrOverviewValidation, d.Start.Format(time.RFC3339))
		}
		return fmt.Errorf("%w: end time (%s) is before start time (%s)",
			ErrOverviewValidation, d.End.Format(time.RFC3339), d.Start.Format(time.RFC3339))
	}
	return nil
}

// ActualCostData holds month-to-date actual cost information for a resource.
type ActualCostData struct {
	MTDCost   float64            `json:"mtdCost"`
	Currency  string             `json:"currency"`
	Period    DateRange          `json:"period"`
	Breakdown map[string]float64 `json:"breakdown,omitempty" datakey:"true"`
	// BilledDays is the length of the interval MTDCost covers when it is
	// shorter than the display window (a resource created mid-window). Zero
	// means MTDCost covers the whole window.
	BilledDays float64 `json:"-"`
	// BilledCost is the posted part of MTDCost. CalculatedCost is the rate of
	// that part applied after BilledThrough. EstimatedCost is the sum of days
	// the plugin marked ESTIMATED when core did not settle the bill.
	BilledCost     float64 `json:"billedCost,omitempty"`
	CalculatedCost float64 `json:"calculatedCost,omitempty"`
	EstimatedCost  float64 `json:"estimatedCost,omitempty"`
	BilledThrough  string  `json:"billedThrough,omitempty"`
}

// Validate checks that the ActualCostData fields are consistent.
func (a *ActualCostData) Validate() error {
	if a.MTDCost < 0 {
		return fmt.Errorf("%w: MTDCost must be >= 0, got %f", ErrOverviewValidation, a.MTDCost)
	}
	if len(a.Currency) != currencyCodeLen {
		return fmt.Errorf("%w: currency must be exactly 3 characters, got %q", ErrOverviewValidation, a.Currency)
	}
	if err := a.Period.Validate(); err != nil {
		return err
	}
	for k, v := range a.Breakdown {
		if v < 0 {
			return fmt.Errorf("%w: breakdown value for %q must be >= 0, got %f", ErrOverviewValidation, k, v)
		}
	}
	return nil
}

// ProjectedCostData holds projected monthly cost information for a resource.
type ProjectedCostData struct {
	License          *proto.IncludedLicense `json:"-"`
	SupportLifecycle *support.Lifecycle     `json:"supportLifecycle,omitempty"`
	MonthlyCost      float64                `json:"monthlyCost"`
	Currency         string                 `json:"currency"`
	Breakdown        map[string]float64     `json:"breakdown,omitempty"        datakey:"true"`
	// PricingCategory and SpotInterruptionRisk are the plugin's values from
	// CostResult, with the same meaning. OverviewRowResult.SpotDisplay is the
	// label every renderer shows.
	PricingCategory      PricingCategory `json:"pricingCategory,omitempty"`
	SpotInterruptionRisk float64         `json:"spotInterruptionRisk,omitempty"`
	// OnDemandEquivalentMonthly and SpotSavingsPercent are the plugin's
	// on-demand price and the savings computed from it (see CostResult).
	OnDemandEquivalentMonthly *float64 `json:"onDemandEquivalentMonthlyCost,omitempty"`
	SpotSavingsPercent        *float64 `json:"spotSavingsPercent,omitempty"`
	// Basis, BilledWindow, and Commitments say what MonthlyCost was taken
	// from, as on a projected CostResult. Basis is "list" or "billed".
	Basis        string             `json:"basis,omitempty"`
	BilledWindow *BilledWindow      `json:"billedWindow,omitempty"`
	Commitments  []BilledCommitment `json:"commitments,omitempty"`
}

// Validate checks that the ProjectedCostData fields are consistent.
func (p *ProjectedCostData) Validate() error {
	if p.MonthlyCost < 0 {
		return fmt.Errorf("%w: MonthlyCost must be >= 0, got %f", ErrOverviewValidation, p.MonthlyCost)
	}
	if len(p.Currency) != currencyCodeLen {
		return fmt.Errorf("%w: currency must be exactly 3 characters, got %q", ErrOverviewValidation, p.Currency)
	}
	for k, v := range p.Breakdown {
		if v < 0 {
			return fmt.Errorf("%w: breakdown value for %q must be >= 0, got %f", ErrOverviewValidation, k, v)
		}
	}
	return nil
}

// CostDriftData captures the difference between extrapolated actual spend and
// the projected monthly cost. It is only populated when the absolute drift
// exceeds the warning threshold (10%).
type CostDriftData struct {
	ExtrapolatedMonthly float64 `json:"extrapolatedMonthly"`
	Projected           float64 `json:"projected"`
	Delta               float64 `json:"delta"`
	PercentDrift        float64 `json:"percentDrift"`
	IsWarning           bool    `json:"isWarning"`
}

// Validate checks that the CostDriftData fields are consistent.
func (c *CostDriftData) Validate() error {
	if c.ExtrapolatedMonthly < 0 {
		return fmt.Errorf("%w: ExtrapolatedMonthly must be >= 0, got %f", ErrOverviewValidation, c.ExtrapolatedMonthly)
	}
	if c.Projected < 0 {
		return fmt.Errorf("%w: Projected must be >= 0, got %f", ErrOverviewValidation, c.Projected)
	}
	if math.Abs(c.PercentDrift) > driftWarningThreshold && !c.IsWarning {
		return fmt.Errorf("%w: IsWarning must be true when abs(PercentDrift) > %.1f (got %.2f%%)",
			ErrOverviewValidation, driftWarningThreshold, c.PercentDrift)
	}
	if c.IsWarning && math.Abs(c.PercentDrift) <= driftWarningThreshold {
		return fmt.Errorf(
			"%w: IsWarning must be false when abs(PercentDrift) <= %.1f (PercentDrift=%.2f%%, IsWarning=true)",
			ErrOverviewValidation, driftWarningThreshold, c.PercentDrift)
	}
	return nil
}

// OverviewRowError captures an error that occurred while fetching cost data
// for a specific resource.
type OverviewRowError struct {
	URN       string    `json:"urn"`
	ErrorType ErrorType `json:"errorType"`
	Message   string    `json:"message"`
	Retryable bool      `json:"retryable"`
}

// Validate checks that the OverviewRowError fields are well-formed.
func (e *OverviewRowError) Validate() error {
	if e.URN == "" {
		return fmt.Errorf("%w: URN is required for OverviewRowError", ErrOverviewValidation)
	}
	if e.Message == "" {
		return fmt.Errorf("%w: Message is required for OverviewRowError", ErrOverviewValidation)
	}
	if len(e.Message) > maxMessageLen {
		return fmt.Errorf(
			"%w: Message too long: %d chars (max %d)",
			ErrOverviewValidation,
			len(e.Message),
			maxMessageLen,
		)
	}
	if !isValidErrorType(e.ErrorType) {
		return fmt.Errorf("%w: invalid ErrorType: %d", ErrOverviewValidation, e.ErrorType)
	}
	return nil
}

// OverviewWarning is a condition highlighted in the overview Warn column.
// stale is reserved until cache age is available.
type OverviewWarning string

const (
	// WarnDrift means calendar-month drift is above the warning threshold.
	WarnDrift OverviewWarning = "drift"
	// WarnEstimate means the actual cost is a state or plugin estimate, not a bill.
	WarnEstimate OverviewWarning = "estimate"
	// WarnCalculated means part of the actual cost is the billed rate applied
	// after the settled cutoff. It is not a state estimate. The name is short
	// so the TUI cell "calc+1" fits the Warn column.
	WarnCalculated OverviewWarning = "calc"
	// WarnStale is reserved for cached data older than its TTL.
	WarnStale OverviewWarning = "stale"
	// WarnError means a cost fetch for this resource failed.
	WarnError OverviewWarning = "error"
	// WarnNew means the resource exists only in the pending plan.
	WarnNew OverviewWarning = "new"
)

// OverviewRow represents a single resource row in the unified cost overview.
// Each row combines state, plan, actual costs, projected costs, drift, and
// recommendations for a resource.
type OverviewRow struct {
	AvailableLicenses   []LicenseAvailability `json:"-"`
	BaselineUnavailable bool                  `json:"-"`
	// Provider preserves the ingestion routing provider; empty derives it from Type.
	Provider   string         `json:"-"`
	URN        string         `json:"urn"`
	Type       string         `json:"type"`
	ResourceID string         `json:"resourceId,omitempty"`
	Status     ResourceStatus `json:"status"`
	Properties map[string]any `json:"properties,omitempty"`
	// ProjectedProperties stores preview-merged properties used for projected
	// cost calls (deep-merge of old state and new inputs). Actual cost calls
	// continue to use Properties from current state.
	ProjectedProperties map[string]any `json:"projectedProperties,omitempty"`
	// RefTags are the ref.<property>.* tags the row's cross-resource references
	// resolve to over the whole stack. Projected and baseline pricing send them
	// with the properties; they are never shown or serialized.
	RefTags map[string]any `json:"-"`
	// BaselineRefTags are the same tags resolved over the deployed state alone.
	// The baseline price and recommendations read the current properties, so
	// they take these; a preview that changes a reference changes RefTags only.
	BaselineRefTags map[string]any     `json:"-"`
	ActualCost      *ActualCostData    `json:"actualCost,omitempty"`
	ProjectedCost   *ProjectedCostData `json:"projectedCost,omitempty"`
	// BaselineProjectedCost captures projected monthly cost using current-state
	// properties (before pending changes). It is internal to delta math and is
	// intentionally omitted from serialized output.
	BaselineProjectedCost *ProjectedCostData `json:"-"`
	Recommendations       []Recommendation   `json:"recommendations,omitempty"`
	CostDrift             *CostDriftData     `json:"costDrift,omitempty"`
	Error                 *OverviewRowError  `json:"error,omitempty"`
	// ActualError and ProjectedError record each lookup's failure. Error stays the
	// actual-first summary used by the Warn column, the JSON error object and the TUI detail.
	ActualError    *OverviewRowError `json:"-"`
	ProjectedError *OverviewRowError `json:"-"`
	// ProjectedPricingFailed is set when a plugin call failed and no price came
	// from any source. The engine reports that as NO_COST_DATA, so Error stays
	// nil and the Warn column is unchanged; callers that must tell a failed
	// price from an unpriced type read this flag.
	ProjectedPricingFailed bool `json:"-"`
	// Unpriced says why the row has no projected price: one "Declined by plugin:
	// reason" line per plugin that declined it. It is set only on rows the
	// projected coverage counts, is empty when a lookup failed, and is not an
	// error.
	Unpriced []string `json:"unpriced,omitempty"`
	// PricingFailure and FailureDeclines explain a row that ProjectedPricingFailed
	// marks: the failed call, and the plugins that declined before it.
	PricingFailure  *PluginFailure `json:"-"`
	FailureDeclines []string       `json:"-"`
	// BasisError is a failed billed-rate lookup. The row keeps its list price,
	// or stays unpriced when it had none, and is not marked failed.
	BasisError string `json:"basisError,omitempty"`
	// actualFromEstimate records that ActualCost came from a state estimate or
	// a plugin-estimated result. deriveWarnings reads it after clearing
	// Warnings, including after a preview.
	actualFromEstimate bool `json:"-"`
	// EstimateReason is the plugin's message for a state estimate, or the fixed
	// note for a plugin-estimated result. It is empty when no plugin refused
	// the row and the result was not estimated. The row is not marked failed.
	EstimateReason string `json:"estimateReason,omitempty"`
	// listProjected is the list-price ProjectedCost behind a billed one, nil
	// when no plugin priced the row. Read it through ListProjectedCost.
	listProjected *ProjectedCostData
	// currentPriceUnknown marks an unchanged row whose referenced resource
	// changes when its current price could not be read.
	currentPriceUnknown bool
	// billedCurrentPrice is the billed monthly rate of an unchanged row whose
	// price moves, nil when it has no bill or projections use list price.
	billedCurrentPrice *float64
	// Warnings lists overview conditions in derivation order: drift, error, new,
	// calc, estimate. stale is not derived yet. calc comes before estimate so
	// a calculated bill is not labeled as a state estimate.
	Warnings      []OverviewWarning `json:"warnings,omitempty"`
	PropertyDiffs []PropertyDiff    `json:"propertyDiffs,omitempty"`
	// ComputedDelta is the per-row cost delta populated by PopulateComputedDeltas
	// after enrichment, before any rendering. All renderers (table, JSON, NDJSON,
	// TUI) read this value instead of computing deltas independently.
	// Nil when no meaningful delta exists (e.g., active resource without drift).
	ComputedDelta *float64 `json:"delta,omitempty"`
	// CreatedAt tracks when the resource was first added to Pulumi state.
	// Used by enrichCostDrift to suppress drift for very new resources with
	// insufficient data points in the current billing window.
	// Nil for resources from Pulumi < v3.60.0 or plan-only resources.
	CreatedAt *time.Time `json:"createdAt,omitempty"`
	// ModifiedAt is when deployed state last changed. Nil for a preview-only
	// create and for state that records no modification time.
	ModifiedAt *time.Time `json:"modifiedAt,omitempty"`
	// External marks an imported resource, whose CreatedAt is the import time
	// and not the cloud creation time.
	External bool `json:"-"`
	// Policy is the resource's policy result. It is nil without a policy source
	// and for a row that is not a planned resource.
	Policy *ResourcePolicy `json:"policy,omitempty"`
	// Location is where the resource is declared, relative to the project.
	// Nil when unknown, and always nil for an expanded cluster child.
	Location *sourcepos.Location `json:"location,omitempty"`
	// ParentURN references the cluster row this row is expanded under.
	// Empty for top-level rows.
	ParentURN string `json:"parentUrn,omitempty"`
	// ExpansionSource marks how an expanded child row was produced:
	// ExpansionSourceLive (synthetic allocation row) or
	// ExpansionSourceProjected (a declared workload row). Empty otherwise.
	ExpansionSource string `json:"expansionSource,omitempty"`
	// ChildURNs lists the expanded children of a cluster row in display order.
	ChildURNs []string `json:"childUrns,omitempty"`
}

// ActualLookupFailed reports whether the actual cost lookup failed. An Error
// with neither ActualError nor ProjectedError set fails both lookups.
func (r *OverviewRow) ActualLookupFailed() bool {
	return r.ActualError != nil || (r.Error != nil && r.ProjectedError == nil)
}

// ProjectedLookupFailed reports whether the projected cost lookup failed. An
// Error with neither ActualError nor ProjectedError set fails both lookups.
func (r *OverviewRow) ProjectedLookupFailed() bool {
	return r.ProjectedError != nil || (r.Error != nil && r.ActualError == nil)
}

// CountsProjected is the one rule for whether the row's projected cost counts
// toward the projected total, coverage, spot share and budgets.
func (r *OverviewRow) CountsProjected() bool {
	return r.ProjectedCost != nil && !r.ProjectedLookupFailed() && r.ExpansionSource != ExpansionSourceLive
}

// ListProjectedCost is the row's projected cost at list price: the shown
// amount of a list row, the list amount kept behind a billed one, or nil when
// no plugin priced it. Cost history and license comparisons read it. Other views read the
// shown ProjectedCost.
func (r *OverviewRow) ListProjectedCost() *ProjectedCostData {
	if r.ProjectedCost != nil && r.ProjectedCost.Basis == basisBilled {
		return r.listProjected
	}
	return r.ProjectedCost
}

// Validate checks that the OverviewRow fields are well-formed. It validates
// required fields, length constraints, status range, and recursively validates
// nested types when present.
func (r *OverviewRow) Validate() error {
	if r.URN == "" {
		return fmt.Errorf("%w: URN is required", ErrOverviewValidation)
	}
	if r.Type == "" {
		return fmt.Errorf("%w: Type is required", ErrOverviewValidation)
	}
	if len(r.Type) > maxResourceTypeLen {
		return fmt.Errorf(
			"%w: Type too long: %d chars (max %d)",
			ErrOverviewValidation,
			len(r.Type),
			maxResourceTypeLen,
		)
	}
	if len(r.ResourceID) > maxResourceIDLen {
		return fmt.Errorf(
			"%w: ResourceID too long: %d chars (max %d)",
			ErrOverviewValidation,
			len(r.ResourceID),
			maxResourceIDLen,
		)
	}
	if !isValidResourceStatus(r.Status) {
		return fmt.Errorf("%w: invalid Status: %d", ErrOverviewValidation, r.Status)
	}
	if r.ActualCost != nil {
		if err := r.ActualCost.Validate(); err != nil {
			return err
		}
	}
	if r.ProjectedCost != nil {
		if err := r.ProjectedCost.Validate(); err != nil {
			return err
		}
	}
	if r.CostDrift != nil {
		if err := r.CostDrift.Validate(); err != nil {
			return err
		}
	}
	if err := r.validateErrors(); err != nil {
		return err
	}
	if r.ExpansionSource != "" && !IsValidExpansionSource(r.ExpansionSource) {
		return fmt.Errorf("%w: invalid ExpansionSource: %q", ErrOverviewValidation, r.ExpansionSource)
	}
	return nil
}

// validateErrors validates the Error summary and each per-basis error that is set.
func (r *OverviewRow) validateErrors() error {
	for _, rowErr := range []*OverviewRowError{r.Error, r.ActualError, r.ProjectedError} {
		if rowErr == nil {
			continue
		}
		if err := rowErr.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// StackContext provides metadata about the Pulumi stack being analysed in
// the overview, including change detection information.
type StackContext struct {
	StackName      string    `json:"stackName"`
	Region         string    `json:"region,omitempty"`
	TimeWindow     DateRange `json:"timeWindow"`
	HasChanges     bool      `json:"hasChanges"`
	TotalResources int       `json:"totalResources"`
	PendingChanges int       `json:"pendingChanges"`
	//nolint:modernize // omitempty is a no-op for time.Time, but omitzero would change serialized output.
	GeneratedAt time.Time `json:"generatedAt,omitempty" ax:"nondeterministic"`
	// IsStateOnly is true when no pulumi preview was run; costs reflect the current state only.
	IsStateOnly bool `json:"isStateOnly,omitempty"`
	// ExpansionNotes carries cluster-expansion footnotes (e.g. live data
	// preferred over suppressed projected rows, assumed kubeconfig context).
	ExpansionNotes []string `json:"expansionNotes,omitempty"`
	// BudgetHealth provides a stack-level budget health summary for JSON output.
	BudgetHealth *BudgetHealthSummary `json:"budgetHealth,omitempty"`
}

// Validate checks that the StackContext fields are well-formed.
func (s *StackContext) Validate() error {
	if s.StackName == "" {
		return fmt.Errorf("%w: StackName is required", ErrOverviewValidation)
	}
	if len(s.Region) > maxRegionLen {
		return fmt.Errorf("%w: Region too long: %d chars (max %d)", ErrOverviewValidation, len(s.Region), maxRegionLen)
	}
	if err := s.TimeWindow.Validate(); err != nil {
		return err
	}
	if s.TotalResources < 0 {
		return fmt.Errorf("%w: TotalResources must be >= 0, got %d", ErrOverviewValidation, s.TotalResources)
	}
	if s.HasChanges && s.PendingChanges <= 0 {
		return fmt.Errorf("%w: PendingChanges must be > 0 when HasChanges is true, got %d",
			ErrOverviewValidation, s.PendingChanges)
	}
	if !s.HasChanges && s.PendingChanges > 0 {
		return fmt.Errorf("%w: HasChanges must be true when PendingChanges > 0, got %d",
			ErrOverviewValidation, s.PendingChanges)
	}
	return nil
}

// BudgetHealthSummary provides a lightweight budget health summary for
// StackContext JSON serialization. It captures the overall health status,
// total number of budgets evaluated, and count of critical/exceeded budgets.
type BudgetHealthSummary struct {
	OverallHealth string `json:"overallHealth,omitempty"`
	TotalBudgets  int    `json:"totalBudgets"`
	CriticalCount int    `json:"criticalCount"`
}

// OverviewRowUpdate carries a row update on a progress channel, pairing the
// row index with the updated row data.
type OverviewRowUpdate struct {
	Index int
	Row   OverviewRow
}

// StateResource represents a resource from Pulumi state for overview merging.
// This is a lightweight projection of ingest.StackExportResource to avoid an
// import cycle (ingest already imports engine).
type StateResource struct {
	// Provider preserves the ingestion routing provider; empty derives it from Type.
	Provider   string         `json:"-"`
	URN        string         `json:"urn,omitempty"`
	Type       string         `json:"type,omitempty"`
	ID         string         `json:"id,omitempty"`
	Custom     bool           `json:"custom,omitempty"`
	Properties map[string]any `json:"properties,omitempty"`
	// CreatedAt tracks when the resource was first added to Pulumi state.
	// Available since Pulumi v3.60.0; nil for older state files.
	// JSON key is "createdAt" (not "created" as in the Pulumi state format);
	// conversion happens in cli.convertStateResources.
	CreatedAt *time.Time `json:"createdAt,omitempty"`
	// ModifiedAt is when Pulumi last altered the resource's state. It is read
	// from deployed state only and never from provider properties; nil for
	// older state files.
	ModifiedAt *time.Time `json:"modifiedAt,omitempty"`
	// External marks an imported resource, whose CreatedAt is the import time
	// and not the cloud creation time.
	External bool `json:"-"`
	// Location is where the resource is declared, resolved against the project.
	// Nil when Pulumi recorded no position inside the project.
	Location *sourcepos.Location `json:"location,omitempty"`
}

// PropertyDiff represents a single property change from a Pulumi plan.
// It captures the before and after values for a property that differs
// between OldState.Inputs and NewState.Inputs in an update or replace operation.
type PropertyDiff struct {
	Key      string `json:"key"`
	OldValue string `json:"oldValue"`
	NewValue string `json:"newValue"`
}

// PlanStep represents a step from a Pulumi plan for overview merging.
// This is a lightweight projection of ingest.PulumiStep to avoid an
// import cycle (ingest already imports engine).
type PlanStep struct {
	// Provider preserves the ingestion routing provider; empty derives it from Type.
	Provider      string         `json:"-"`
	URN           string         `json:"urn,omitempty"`
	Op            string         `json:"op,omitempty"`
	Type          string         `json:"type,omitempty"`
	PropertyDiffs []PropertyDiff `json:"propertyDiffs,omitempty"`
	// ProjectedProperties carries preview properties (deep-merge of old state
	// and new inputs) used to price pending changes accurately.
	ProjectedProperties map[string]any `json:"projectedProperties,omitempty"`
	// OldCloudID is the cloud resource ID from OldState (populated for replace/delete ops).
	OldCloudID string `json:"oldCloudId,omitempty"`
	// NewCloudID is the cloud resource ID from NewState (populated for replace/create ops).
	NewCloudID string `json:"newCloudId,omitempty"`
	// Location is the current declaration of the resource, resolved from the
	// preview's new state. It never comes from a deleted resource's old state,
	// which names code that may no longer exist.
	Location *sourcepos.Location `json:"location,omitempty"`
}
