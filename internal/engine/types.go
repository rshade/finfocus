package engine

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/internal/sourcepos"
	"github.com/rshade/finfocus/internal/spec"
	"github.com/rshade/finfocus/internal/support"
)

// Validation constants for ResourceDescriptor.
const (
	maxProperties      = 100       // Maximum number of properties allowed
	maxPropertyKeyLen  = 128       // Maximum length of property keys
	maxPropertyValLen  = 10 * 1024 // Maximum length of property values (10KB)
	maxResourceTypeLen = 256       // Maximum length of resource type
	maxResourceIDLen   = 1024      // Maximum length of resource ID
)

// ErrResourceValidation is returned when resource validation fails.
var ErrResourceValidation = errors.New("resource validation failed")

const (
	// maxErrorsToDisplay is the maximum number of errors to show in summary before truncating.
	maxErrorsToDisplay = 5
)

// DescriptorOrigin identifies the inventory source of a resource descriptor.
type DescriptorOrigin uint8

const (
	// OriginPlan preserves plan membership for existing descriptor callers.
	OriginPlan DescriptorOrigin = iota
	// OriginState identifies unchanged inventory appended from stack state.
	OriginState
)

// ResourceDescriptor represents a cloud resource with its type, provider, and properties.
type ResourceDescriptor struct {
	// Origin is internal inventory metadata and is never sent in JSON.
	Origin     DescriptorOrigin `json:"-"`
	Type       string           `json:"type"`
	ID         string           `json:"id"`
	Provider   string           `json:"provider"`
	Properties map[string]any   `json:"properties"`
	// Refs maps an input property name to the Pulumi URNs that produced that
	// property. Empty lists are omitted. Nil when the resource has no
	// cross-resource references. ID remains the resource's own URN.
	Refs map[string][]string `json:"refs,omitempty"`
	// OldRefs is Refs as it was before the change, for pricing that side. Nil
	// when the plan step does not say, and empty when there were none.
	OldRefs map[string][]string `json:"-"`
	// Operation is the Pulumi plan op. Empty means the caller has no plan
	// operation (older tools) and cost diff treats it as create. Terraform state
	// sets "same", because it describes existing infrastructure.
	Operation string `json:"operation,omitempty"`
	// BaselineUnavailable marks a change whose source cannot supply the previous descriptor.
	BaselineUnavailable bool `json:"-"`
	// OldProperties is the previous property map for update, replace, and
	// delete: the step's outputs merged under its old inputs, the same way
	// Properties merges outputs under the new inputs. Nil when the plan step has
	// no old state.
	OldProperties map[string]any `json:"oldProperties,omitempty"`
	// Resolved carries the ref.* tags ResolveInventoryRefs worked out over the
	// whole inventory. A descriptor that has them keeps them through filtering,
	// and pricing uses them instead of resolving against the slice it is handed.
	Resolved *ResolvedRefs `json:"-"`
	// Replacement is set when CollapseReplacements folded a replace's steps
	// into one update, so the diff can tell a replacement from an update.
	Replacement bool `json:"-"`
}

// isReplacement reports whether the descriptor is a replacement: a collapsed
// pair of steps, or a single replace step.
func (r ResourceDescriptor) isReplacement() bool {
	return r.Replacement || isReplacementOperation(r.Operation)
}

// Validate checks that the ResourceDescriptor has valid fields and returns an error if validation fails.
// It validates:
//   - Type is not empty and within length limits
//   - ID is within length limits (can be empty for some resources)
//   - Properties count does not exceed maximum
//   - Property keys are valid identifiers and within length limits
//   - Property values do not exceed size limits
func (r ResourceDescriptor) Validate() error {
	// Validate Type (required)
	if r.Type == "" {
		return fmt.Errorf("%w: resource type is required", ErrResourceValidation)
	}
	if len(r.Type) > maxResourceTypeLen {
		return fmt.Errorf("%w: resource type too long: %d bytes (max %d)",
			ErrResourceValidation, len(r.Type), maxResourceTypeLen)
	}

	// Validate ID (can be empty but must not exceed limit)
	if len(r.ID) > maxResourceIDLen {
		return fmt.Errorf("%w: resource ID too long: %d bytes (max %d)",
			ErrResourceValidation, len(r.ID), maxResourceIDLen)
	}

	// Referenced properties are core's own addition, bounded by the attributes
	// size limit, so they never make the resource itself invalid.
	properties := withoutRefInputs(r.Properties)

	// Validate Properties count
	if len(properties) > maxProperties {
		return fmt.Errorf("%w: too many properties: %d (max %d)",
			ErrResourceValidation, len(properties), maxProperties)
	}

	// Validate each property
	for key, val := range properties {
		if err := validatePropertyKey(key); err != nil {
			return fmt.Errorf("%w: %w", ErrResourceValidation, err)
		}

		valStr := fmt.Sprintf("%v", val)
		if len(valStr) > maxPropertyValLen {
			return fmt.Errorf("%w: property value too large for key %q: %d bytes (max %d)",
				ErrResourceValidation, key, len(valStr), maxPropertyValLen)
		}
	}

	return nil
}

// validatePropertyKey validates a resource property key.
// It ensures the key is not empty, does not exceed the maximum allowed length,
// and contains only letters, digits, underscores (_), hyphens (-), or dots (.).
// Ingestion metadata may use pulumi: or terraform: with a nonempty identifier.
// Returns an error describing the violation when the key is invalid, or nil when valid.
func validatePropertyKey(key string) error {
	if key == "" {
		return errors.New("property key cannot be empty")
	}
	if len(key) > maxPropertyKeyLen {
		return fmt.Errorf("property key too long: %d bytes (max %d)", len(key), maxPropertyKeyLen)
	}

	identifier := key
	switch {
	case strings.HasPrefix(key, "pulumi:"):
		identifier = strings.TrimPrefix(key, "pulumi:")
	case strings.HasPrefix(key, "terraform:"):
		identifier = strings.TrimPrefix(key, "terraform:")
	}
	if identifier == "" {
		return errors.New("property key identifier cannot be empty")
	}
	for _, ch := range identifier {
		if !isValidPropertyKeyChar(ch) {
			return fmt.Errorf(
				"invalid character in property key %q: %c (must be alphanumeric, _, -, or .)",
				key,
				ch,
			)
		}
	}
	return nil
}

// isValidPropertyKeyChar reports whether ch is a valid character for a property key.
// Valid characters are letters, digits, underscore ('_'), hyphen ('-'), or dot ('.').
func isValidPropertyKeyChar(ch rune) bool {
	return unicode.IsLetter(ch) || unicode.IsDigit(ch) || ch == '_' || ch == '-' || ch == '.'
}

// SustainabilityMetric represents a single sustainability impact measurement.
type SustainabilityMetric struct {
	Value float64 `json:"value"`
	Unit  string  `json:"unit"`
}

// Recommendation represents a single cost optimization suggestion.
//
// Recommendations are provided by plugins to suggest ways to reduce costs,
// such as right-sizing instances, terminating idle resources, or purchasing
// reserved capacity.
//
// Usage Examples:
//
//	rec := Recommendation{
//		Type:            "Right-sizing",
//		Description:     "Switch to t3.small to reduce costs",
//		EstimatedSavings: 15.00,
//		Currency:        "USD",
//	}
type Recommendation struct {
	// ResourceID identifies the resource this recommendation applies to.
	ResourceID string `json:"resourceId,omitempty"`

	// URN is the Pulumi URN of the one stack resource ResourceID names, set by
	// LocateRecommendations. Empty when ResourceID matches no resource, or the
	// cloud ID of more than one. Never cached or persisted.
	URN string `json:"urn,omitempty"`

	// Location is where the matched resource is declared, relative to the
	// project root, as Overview reports it. Nil when unmatched, when Pulumi
	// recorded no position, or when the resource is being deleted.
	Location *sourcepos.Location `json:"location,omitempty"`

	// Type categorizes the recommendation (e.g., "Right-sizing", "Terminate",
	// "Purchase Commitment", "Delete Unused", "Adjust Requests")
	Type string `json:"type"`

	// Description provides actionable text explaining the recommendation
	Description string `json:"description"`

	// EstimatedSavings is the projected monthly savings if the recommendation
	// is implemented. Zero indicates savings cannot be estimated.
	EstimatedSavings float64 `json:"estimatedSavings,omitempty"`

	// Currency is the ISO 4217 code for EstimatedSavings (e.g., "USD").
	// Empty if EstimatedSavings is zero.
	Currency string `json:"currency,omitempty"`

	// Status indicates the lifecycle state of this recommendation.
	// Empty or "Active" for active recommendations, "Dismissed" or "Snoozed"
	// for dismissed/snoozed recommendations shown via --include-dismissed.
	Status RecommendationStatus `json:"status,omitempty"`

	// Reasoning carries plugin-provided warnings and caveats explaining
	// prerequisites or risks for implementing this recommendation
	// (e.g., "Ensure application compatibility with ARM64 architecture").
	Reasoning []string `json:"reasoning,omitempty"`

	// ID is the plugin-assigned recommendation identifier. It is the value
	// dismissal and snooze operate on and the value sent back to plugins as an
	// excluded recommendation ID.
	ID string `json:"id,omitempty"`

	// Category is the proto RecommendationCategory enum name (e.g.,
	// "RECOMMENDATION_CATEGORY_COST"). Empty when the plugin left it unspecified.
	Category string `json:"category,omitempty"`

	// Priority is the proto RecommendationPriority enum name (e.g.,
	// "RECOMMENDATION_PRIORITY_HIGH"). Empty when the plugin left it unspecified.
	Priority string `json:"priority,omitempty"`

	// ConfidenceScore is the plugin's confidence in the recommendation (0.0-1.0).
	// Nil when the plugin did not report one; a reported 0 is preserved.
	ConfidenceScore *float64 `json:"confidenceScore,omitempty"`

	// Source identifies the plugin data source (e.g., "kubecost", "aws").
	Source string `json:"source,omitempty"`

	// CreatedAt is when the plugin generated the recommendation, if reported.
	CreatedAt *time.Time `json:"createdAt,omitempty"`

	// Metadata carries plugin-specific key/value context.
	Metadata map[string]string `json:"metadata,omitempty"`

	// ImpactDetail carries the cost detail behind EstimatedSavings.
	ImpactDetail *RecommendationImpactDetail `json:"impact,omitempty"`

	// ResourceInfo carries the plugin's description of the affected resource.
	ResourceInfo *RecommendationResourceInfo `json:"resource,omitempty"`

	// ActionDetail carries the provider-specific detail for the recommended action.
	ActionDetail *RecommendationActionDetail `json:"actionDetail,omitempty"`

	// PrimaryReason is the proto RecommendationReason enum name of the main driver
	// (e.g., "RECOMMENDATION_REASON_OVER_PROVISIONED"). Empty when the plugin left
	// it unspecified.
	PrimaryReason string `json:"primaryReason,omitempty"`

	// SecondaryReasons are the proto RecommendationReason enum names of contributing
	// factors. Unspecified entries are dropped.
	SecondaryReasons []string `json:"secondaryReasons,omitempty"`

	// PricingCategory is the pricing model of the recommended target state, as the
	// plugin reported it. DYNAMIC marks a move to spot. Empty when unspecified.
	PricingCategory PricingCategory `json:"pricingCategory,omitempty"`

	// SpotInterruptionRisk is the spot target's interruption probability
	// (0.0-1.0). Zero means unknown and is always zero when the target is not spot.
	SpotInterruptionRisk float64 `json:"spotInterruptionRisk,omitempty"`

	// Scores holds the scorer plugin's ratings. Nil when scoring is disabled, the
	// scorer was unavailable, or this recommendation could not be scored. Scores
	// order and route recommendations; they never dismiss or apply one.
	Scores *RecommendationScores `json:"scores,omitempty"`

	// SupportWarning flags when a commitment recommendation's term runs past
	// the standard-support end date of one or more covered stack resources.
	// Empty when not applicable or when no lifecycle data matches.
	SupportWarning string `json:"supportWarning,omitempty"`
}

// IsAnomaly reports whether r is an ANOMALY recommendation. Its
// EstimatedSavings is not a saving: a negative value is overspend.
func (r Recommendation) IsAnomaly() bool {
	return r.Category == recommendationCategoryAnomaly
}

// ShowsSavings reports whether r's EstimatedSavings is shown as a saving: it is
// positive and r is not an anomaly.
func (r Recommendation) ShowsSavings() bool {
	return r.EstimatedSavings > 0 && !r.IsAnomaly()
}

// RecommendationActionDetail carries the provider-specific detail behind a
// recommendation's action. Exactly one field is set, matching Type.
type RecommendationActionDetail struct {
	// Rightsize holds detail for right-sizing recommendations.
	Rightsize *RightsizeActionDetail `json:"rightsize,omitempty"`

	// Terminate holds detail for termination recommendations.
	Terminate *TerminateActionDetail `json:"terminate,omitempty"`

	// Commitment holds detail for commitment purchase recommendations.
	Commitment *CommitmentActionDetail `json:"commitment,omitempty"`

	// Kubernetes holds detail for Kubernetes resource adjustments.
	Kubernetes *KubernetesActionDetail `json:"kubernetes,omitempty"`

	// Modify holds detail for generic modification recommendations.
	Modify *ModifyActionDetail `json:"modify,omitempty"`

	// Anomaly holds a cost anomaly the plugin's vendor detected.
	Anomaly *AnomalyActionDetail `json:"anomaly,omitempty"`
}

// AnomalyActionDetail is a cost anomaly a vendor detected, as an ANOMALY
// recommendation carries it. Every number is the vendor's, and amounts use the
// recommendation's impact currency. A nil pointer means the plugin sent no
// value; a reported zero is a value. WindowEnd is nil while the anomaly is
// ongoing.
type AnomalyActionDetail struct {
	// WindowStart is the start of the anomalous period (inclusive).
	WindowStart *time.Time `json:"windowStart,omitempty"`

	// WindowEnd is the end of the anomalous period (exclusive).
	WindowEnd *time.Time `json:"windowEnd,omitempty"`

	// DetectedAt is when the vendor detected the anomaly.
	DetectedAt *time.Time `json:"detectedAt,omitempty"`

	// ExpectedCost is the cost the vendor expected over the window.
	ExpectedCost *float64 `json:"expectedCost,omitempty"`

	// ObservedCost is the cost observed over the window.
	ObservedCost *float64 `json:"observedCost,omitempty"`

	// Deviation is the vendor's deviation value, in DeviationUnit. It is not
	// a currency amount.
	Deviation *float64 `json:"deviation,omitempty"`

	// DeviationUnit is the unit of Deviation (e.g., "stddev", "percent").
	DeviationUnit string `json:"deviationUnit,omitempty"`

	// DetectionMethod is the vendor's detection method (e.g., "ai_model").
	DetectionMethod string `json:"detectionMethod,omitempty"`

	// AnomalyType is the vendor's anomaly type (e.g., "cost spike").
	AnomalyType string `json:"anomalyType,omitempty"`

	// Metric is the cost metric the vendor evaluated (e.g., "BilledCost").
	Metric string `json:"metric,omitempty"`

	// Dimensions are the billing dimensions (account, region, service, ...)
	// that scope an anomaly not tied to one resource, without credential-like
	// or "__" keys (shownDimensions). A plain map on purpose: the web
	// redaction applies the same key rule to it, so it must not be data-keyed.
	Dimensions map[string]string `json:"dimensions,omitempty"`
}

// RightsizeActionDetail contains details for rightsizing recommendations.
type RightsizeActionDetail struct {
	// CurrentSKU is the current SKU/size.
	CurrentSKU string `json:"currentSku,omitempty"`

	// RecommendedSKU is the recommended SKU/size.
	RecommendedSKU string `json:"recommendedSku,omitempty"`

	// CurrentInstanceType is the current instance type.
	CurrentInstanceType string `json:"currentInstanceType,omitempty"`

	// RecommendedInstanceType is the recommended instance type.
	RecommendedInstanceType string `json:"recommendedInstanceType,omitempty"`

	// ProjectedUtilization is the expected utilization after resize.
	ProjectedUtilization *RecommendationUtilizationInfo `json:"projectedUtilization,omitempty"`
}

// TerminateActionDetail contains details for termination recommendations.
type TerminateActionDetail struct {
	// TerminationReason explains why termination is recommended.
	TerminationReason string `json:"terminationReason,omitempty"`

	// IdleDays is the number of days the resource has been idle.
	IdleDays int32 `json:"idleDays,omitempty"`
}

// CommitmentActionDetail contains details for commitment purchase recommendations.
type CommitmentActionDetail struct {
	// CommitmentType is the type of commitment (reserved_instance, savings_plan, cud).
	CommitmentType string `json:"commitmentType,omitempty"`

	// Term is the commitment term (1_year, 3_year).
	Term string `json:"term,omitempty"`

	// PaymentOption is the payment option.
	PaymentOption string `json:"paymentOption,omitempty"`

	// RecommendedQuantity is the recommended purchase quantity.
	RecommendedQuantity float64 `json:"recommendedQuantity,omitempty"`

	// Scope is the commitment scope (account, region, etc.).
	Scope string `json:"scope,omitempty"`
}

// KubernetesActionDetail contains details for Kubernetes resource adjustments.
type KubernetesActionDetail struct {
	// ClusterID identifies the Kubernetes cluster.
	ClusterID string `json:"clusterId,omitempty"`

	// Namespace is the Kubernetes namespace.
	Namespace string `json:"namespace,omitempty"`

	// ControllerKind is the controller type (Deployment, StatefulSet, etc.).
	ControllerKind string `json:"controllerKind,omitempty"`

	// ControllerName is the name of the controller.
	ControllerName string `json:"controllerName,omitempty"`

	// ContainerName is the name of the container.
	ContainerName string `json:"containerName,omitempty"`

	// CurrentRequests are the current resource requests.
	CurrentRequests *KubernetesResourceValues `json:"currentRequests,omitempty"`

	// RecommendedRequests are the recommended resource requests.
	RecommendedRequests *KubernetesResourceValues `json:"recommendedRequests,omitempty"`

	// CurrentLimits are the current resource limits.
	CurrentLimits *KubernetesResourceValues `json:"currentLimits,omitempty"`

	// RecommendedLimits are the recommended resource limits.
	RecommendedLimits *KubernetesResourceValues `json:"recommendedLimits,omitempty"`

	// Algorithm is the recommendation algorithm used.
	Algorithm string `json:"algorithm,omitempty"`
}

// KubernetesResourceValues specifies CPU and memory quantities for a container.
type KubernetesResourceValues struct {
	// CPU is the CPU specification (e.g., "100m", "2").
	CPU string `json:"cpu,omitempty"`

	// Memory is the memory specification (e.g., "256Mi", "2Gi").
	Memory string `json:"memory,omitempty"`
}

// ModifyActionDetail contains details for generic modification recommendations.
type ModifyActionDetail struct {
	// ModificationType describes the type of modification.
	ModificationType string `json:"modificationType,omitempty"`

	// CurrentConfig is the current configuration.
	CurrentConfig map[string]string `json:"currentConfig,omitempty"`

	// RecommendedConfig is the recommended configuration.
	RecommendedConfig map[string]string `json:"recommendedConfig,omitempty"`
}

// RecommendationScores is one recommendation's ratings from a scorer plugin. A nil
// signal was not computed. The scorer's ScorerInfo says whether values are
// probabilities or only rank recommendations.
type RecommendationScores struct {
	// Risk is 0 to 1; high means acting could cause harm that is hard to undo.
	Risk *float64 `json:"risk,omitempty"`

	// FalsePositive is 0 to 1; high means the resource is probably in this state on purpose.
	FalsePositive *float64 `json:"falsePositive,omitempty"`

	// WorthActing is 0 to 1; high means worth an engineer's time now.
	WorthActing *float64 `json:"worthActing,omitempty"`

	// Priority is 0 (ignore) to 3 (high).
	Priority *float64 `json:"priority,omitempty"`

	// InsufficientEvidence is 0 to 1; high means the record is too thin to judge.
	InsufficientEvidence *float64 `json:"insufficientEvidence,omitempty"`

	// DuplicateGroupID is shared by recommendations in this result that duplicate
	// each other. It is only meaningful within one result.
	DuplicateGroupID string `json:"duplicateGroupId,omitempty"`

	// NeedsReview is set by the host when a signal reaches its configured review
	// threshold (widened by the dead band). It flags work for a human; it is not a decision.
	NeedsReview bool `json:"needsReview,omitempty"`
}

// ScoringSummary reports what the scoring step did for one recommendations result.
type ScoringSummary struct {
	// Scorer is the scorer plugin's implementation name; Model is the model behind it.
	Scorer             string   `json:"scorer,omitempty"`
	Model              string   `json:"model,omitempty"`
	Models             []string `json:"models,omitempty"`
	ProviderRequestIDs []string `json:"providerRequestIds,omitempty"`

	// Calibration is "ranking_only", "probability" or "unspecified".
	Calibration string `json:"calibration,omitempty"`

	// Requested counts recommendations eligible for scoring; Scored counts those that
	// received scores (including FromCache); Unscored counts the rest.
	Requested int `json:"requested"`
	Scored    int `json:"scored"`
	FromCache int `json:"fromCache,omitempty"`
	Unscored  int `json:"unscored,omitempty"`

	// OrderedBy names the score signal the list was sorted by, when the user asked for it.
	OrderedBy string `json:"orderedBy,omitempty"`

	// Warnings explain degraded scoring. Scoring never fails the command.
	Warnings []string `json:"warnings,omitempty"`
}

// ImpactMetric is a sustainability measurement reported on a recommendation's
// impact over its projection period. Units are exact (e.g., "gCO2e", "kWh", "L").
type ImpactMetric struct {
	// Kind is the proto MetricKind enum name (e.g., "METRIC_KIND_CARBON_FOOTPRINT").
	Kind string `json:"kind,omitempty"`

	// Value is the numeric measurement; 0 is a real zero.
	Value float64 `json:"value"`

	// Unit is the exact measurement unit (e.g., "gCO2e", "kWh", "L").
	Unit string `json:"unit,omitempty"`

	// Provenance is the proto CostProvenance enum name (e.g., "COST_PROVENANCE_ESTIMATED"),
	// or empty when unspecified.
	Provenance string `json:"provenance,omitempty"`
}

// RecommendationImpactDetail is the full cost impact a plugin reported for a
// recommendation. EstimatedSavings and Currency stay on Recommendation itself.
type RecommendationImpactDetail struct {
	// ProjectionPeriod is the period the figures apply to (e.g., "monthly").
	ProjectionPeriod string `json:"projectionPeriod,omitempty"`

	// CurrentCost is the resource's cost before the recommendation.
	CurrentCost float64 `json:"currentCost,omitempty"`

	// ProjectedCost is the resource's cost after the recommendation.
	ProjectedCost float64 `json:"projectedCost,omitempty"`

	// SavingsPercentage is the savings as a percentage of CurrentCost.
	SavingsPercentage float64 `json:"savingsPercentage,omitempty"`

	// ImplementationCost is the one-time cost of applying the recommendation, if reported.
	ImplementationCost *float64 `json:"implementationCost,omitempty"`

	// MigrationEffortHours is the estimated effort in hours, if reported.
	MigrationEffortHours *float64 `json:"migrationEffortHours,omitempty"`

	// CurrentImpactMetrics are the resource's sustainability metrics before the
	// recommendation, over ProjectionPeriod. Empty means unknown, not zero.
	CurrentImpactMetrics []ImpactMetric `json:"currentImpactMetrics,omitempty"`

	// ProjectedImpactMetrics are the resource's sustainability metrics after the
	// recommendation, over ProjectionPeriod. Empty means unknown, not zero.
	ProjectedImpactMetrics []ImpactMetric `json:"projectedImpactMetrics,omitempty"`
}

// RecommendationResourceInfo is the resource description a plugin attached to a recommendation.
type RecommendationResourceInfo struct {
	Name             string                         `json:"name,omitempty"`
	Provider         string                         `json:"provider,omitempty"`
	ResourceType     string                         `json:"resourceType,omitempty"`
	Region           string                         `json:"region,omitempty"`
	SKU              string                         `json:"sku,omitempty"`
	Tags             map[string]string              `json:"tags,omitempty"`
	Utilization      *RecommendationUtilizationInfo `json:"utilization,omitempty"`
	SupportLifecycle *support.Lifecycle             `json:"supportLifecycle,omitempty"`
	Vulnerabilities  *support.VulnerabilitySummary  `json:"vulnerabilities,omitempty"`
}

// RecommendationUtilizationInfo carries utilization metrics attached to a recommendation.
type RecommendationUtilizationInfo struct {
	CPUPercent     float64            `json:"cpuPercent,omitempty"`
	MemoryPercent  float64            `json:"memoryPercent,omitempty"`
	StoragePercent float64            `json:"storagePercent,omitempty"`
	NetworkInMbps  float64            `json:"networkInMbps,omitempty"`
	NetworkOutMbps float64            `json:"networkOutMbps,omitempty"`
	CustomMetrics  map[string]float64 `json:"customMetrics,omitempty"`
}

// RecommendationStatus represents the lifecycle state of a recommendation.
type RecommendationStatus string

const (
	// RecommendationStatusActive indicates an active (non-dismissed) recommendation.
	RecommendationStatusActive RecommendationStatus = "Active"
	// RecommendationStatusDismissed indicates a permanently dismissed recommendation.
	RecommendationStatusDismissed RecommendationStatus = "Dismissed"
	// RecommendationStatusSnoozed indicates a temporarily snoozed recommendation.
	RecommendationStatusSnoozed RecommendationStatus = "Snoozed"
)

// IsValid returns true if the status is a known value.
func (rs RecommendationStatus) IsValid() bool {
	switch rs {
	case RecommendationStatusActive, RecommendationStatusDismissed, RecommendationStatusSnoozed, "":
		return true
	}
	return false
}

// String returns the string representation of the status.
func (rs RecommendationStatus) String() string {
	return string(rs)
}

// Error code constants for StructuredError. These are stable, additive-only
// identifiers per FR-005 — existing codes will never be removed or renamed.
const (
	ErrCodePluginError     = "PLUGIN_ERROR"
	ErrCodeValidationError = "VALIDATION_ERROR"
	ErrCodeTimeoutError    = "TIMEOUT_ERROR"
	ErrCodeNoCostData      = "NO_COST_DATA"
)

// StructuredError is a machine-readable error representation included in
// JSON/NDJSON output so AI agents can programmatically categorize errors
// without parsing the human-readable Notes field.
type StructuredError struct {
	Code         string `json:"code"`
	Message      string `json:"message"`
	ResourceType string `json:"resourceType"`
}

// CostProvenance says who produced an actual-cost number. It follows
// ActualCostResult.provenance: a bill outranks an unset value, and an unset
// value outranks an estimate. The field is not part of the cached or
// user-facing JSON. Ranking happens before the winner is stored.
type CostProvenance int

const (
	// CostProvenanceUnspecified is an actual-cost result whose plugin did not
	// set provenance. It ranks between a bill and an estimate.
	CostProvenanceUnspecified CostProvenance = iota
	// CostProvenanceBilled is a number read from the provider's billing data.
	CostProvenanceBilled
	// CostProvenanceEstimated is a number the plugin computed, such as a
	// list price times runtime.
	CostProvenanceEstimated
)

// CostResult contains the calculated cost information for a single resource.
type CostResult struct {
	License          *proto.IncludedLicense        `json:"license,omitempty"`
	SupportLifecycle *support.Lifecycle            `json:"supportLifecycle,omitempty"`
	Vulnerabilities  *support.VulnerabilitySummary `json:"vulnerabilities,omitempty"`
	// HistoryImport reports incomplete opted-in identity imports.
	HistoryImport *HistoryImportStatus `json:"historyImport,omitempty"`
	ResourceType  string               `json:"resourceType"`
	ResourceID    string               `json:"resourceId"`
	Adapter       string               `json:"adapter"`
	Currency      string               `json:"currency"`
	Monthly       float64              `json:"monthly"`
	Hourly        float64              `json:"hourly"`
	Notes         string               `json:"notes"`
	Breakdown     map[string]float64   `json:"breakdown"               datakey:"true"`
	// BreakdownReported is true when the plugin sent Breakdown with a projected
	// or estimated price. It is absent when core filled Breakdown in itself; see
	// PluginBreakdown.
	BreakdownReported bool                            `json:"breakdownReported,omitempty"`
	Sustainability    map[string]SustainabilityMetric `json:"sustainability,omitempty"`
	// Recommendations contains cost optimization suggestions from plugins.
	// This field is populated when plugins provide actionable recommendations
	// alongside cost estimates (e.g., right-sizing, termination suggestions).
	Recommendations []Recommendation `json:"recommendations,omitempty"`
	// Error contains a machine-readable structured error for JSON/NDJSON output.
	// When non-nil, callers should prefer this structured error for programmatic
	// handling. The Notes field may still contain ERROR: or VALIDATION: prefixes
	// for backward compatibility (see internal/proto/adapter.go).
	Error *StructuredError `json:"error,omitempty"`
	// Declines lists "plugin: reason" for each plugin that declined this
	// resource. It is set only on a projected placeholder.
	Declines []string `json:"-"`
	// PluginFailure is the plugin call that left a projected placeholder without
	// a price. Its error text can name local paths, so it is never serialized.
	PluginFailure *PluginFailure `json:"-"`
	// Actual cost specific fields
	TotalCost  float64   `json:"totalCost,omitempty"`
	DailyCosts []float64 `json:"dailyCosts,omitempty"`
	// DailyCostEstimated matches DailyCosts. True means that day was calculated
	// after the billed-through date, or the plugin marked it as an estimate.
	DailyCostEstimated []bool `json:"dailyCostEstimated,omitempty"`
	// DayRate is the billed hourly rate over 24 hours. It is set when DailyCosts
	// is left out because the plugin sent no one-cost-per-day series.
	DayRate float64 `json:"dayRate,omitempty"`
	// BilledCost is the plugin total for the settled part of the window, set
	// when the plugin marked that part BILLED. CalculatedCost is that part's
	// rate applied after BilledThrough. EstimatedCost is the sum of amounts the
	// plugin marked ESTIMATED when core did not settle the bill.
	// PluginEstimated is true whenever the plugin marked any included part
	// ESTIMATED, including a $0 estimate with no day buckets.
	BilledCost      float64 `json:"billedCost,omitempty"`
	CalculatedCost  float64 `json:"calculatedCost,omitempty"`
	EstimatedCost   float64 `json:"estimatedCost,omitempty"`
	PluginEstimated bool    `json:"pluginEstimated,omitempty"`
	// BilledThrough is the UTC date the bill runs through, YYYY-MM-DD.
	BilledThrough string `json:"billedThrough,omitempty"`
	// DailyObservations are the plugin's timestamped buckets. A nil slice means
	// the plugin did not send day buckets. Calculated days are not added here.
	DailyObservations []DailyObservation `json:"dailyObservations,omitempty"`
	// CloudIdentity is the cloud id of the resource the actual cost was asked
	// for, or its ARN when it has no cloud id. It tells apart two resources under
	// one URN. CloudARN is its ARN, and empty for a resource that has none. Both
	// are cleared with DailyObservations, so only a request that retains the day
	// buckets, and its cache entry, hold them.
	CloudIdentity string `json:"cloudIdentity,omitempty"`
	CloudARN      string `json:"cloudArn,omitempty"`
	CostPeriod    string `json:"costPeriod,omitempty"`
	//nolint:modernize // omitempty is a no-op for time.Time, but omitzero would change serialized output.
	StartDate time.Time `json:"startDate,omitempty"`
	//nolint:modernize // omitempty is a no-op for time.Time, but omitzero would change serialized output.
	EndDate time.Time `json:"endDate,omitempty"`

	// Delta represents the cost change (trend) compared to a baseline, in the same currency as the cost.
	// Positive values indicate cost increase, negative values indicate decrease.
	// The baseline depends on context (e.g., previous period for actual costs, budget for projected costs).
	Delta float64 `json:"delta,omitempty"`

	// Confidence indicates the reliability level of this cost estimate.
	// HIGH: Real billing data from cloud APIs
	// MEDIUM: Runtime-based estimate from Pulumi timestamps
	// LOW: Imported resource (timestamp may be inaccurate)
	Confidence Confidence `json:"confidence,omitempty"`

	// ExpiresAt is a caching hint from the plugin indicating when this cost data
	// becomes stale. When non-nil, the engine uses it to calculate a custom cache
	// TTL via cache.CalculatePluginTTL instead of the store default. Nil means
	// the plugin did not provide a hint and the default TTL applies.
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`

	// GrowthType is the plugin-reported growth model: "none", "linear",
	// "exponential", or empty when the plugin did not set one. Empty matches
	// none. It does not change Monthly. cost forecast reads it.
	GrowthType string `json:"growthType,omitempty"`

	// PricingCategory is the plugin-reported pricing model. Empty when the
	// plugin left it unspecified. DYNAMIC marks spot pricing; see SpotDisplay.
	PricingCategory PricingCategory `json:"pricingCategory,omitempty"`

	// SpotInterruptionRisk is the plugin's interruption probability in [0, 1].
	// It carries meaning only when PricingCategory is DYNAMIC, and 0 there
	// means the risk is unknown, because proto3 cannot tell zero from unset.
	SpotInterruptionRisk float64 `json:"spotInterruptionRisk,omitempty"`

	// OnDemandEquivalentMonthly is the plugin's own figure for what this
	// DYNAMIC result would cost on demand, on the same basis as Monthly. Nil
	// when the plugin sent none, and always nil off DYNAMIC. Core never
	// estimates it.
	OnDemandEquivalentMonthly *float64 `json:"onDemandEquivalentMonthlyCost,omitempty"`

	// SpotSavingsPercent is (OnDemandEquivalentMonthly - Monthly) /
	// OnDemandEquivalentMonthly * 100, so 62 means spot is 62% cheaper. Nil when
	// the on-demand figure is missing or 0; SpotDisplay then says savings are
	// unavailable rather than 0%.
	SpotSavingsPercent *float64 `json:"spotSavingsPercent,omitempty"`

	// Provenance ranks one plugin's actual cost against another's. It is not
	// stored in the cache and not shown to users: the winner is chosen before
	// the row is cached, and a cache hit is not ranked again.
	Provenance CostProvenance `json:"-"`

	// marked splits TotalCost by what the plugin marked, for settlement only.
	marked proto.MarkedCosts

	// ProjectedBasis is "list" or "billed" on a projected comparison or an
	// Overview projection. Only those set it, on their own copies, so the
	// projected cache never stores it and other commands never show it.
	ProjectedBasis string `json:"basis,omitempty"`
	// BilledWindow is the complete billed days a billed Monthly came from.
	BilledWindow *BilledWindow `json:"billedWindow,omitempty"`
	// Commitments are the RIs or Savings Plans a billed Monthly was billed
	// under. The rate can change when one ends.
	Commitments []BilledCommitment `json:"commitments,omitempty"`
	// BilledRateFailed marks a cost that kept list price because its bill
	// could not be read. The failure itself is in DiffResult.BasisErrors;
	// this lets a consumer of the costs alone, such as the forecast, say so.
	BilledRateFailed bool `json:"-"`
}

// BilledWindow is the span of complete billed days behind a billed rate. From
// and To are UTC dates, both included. Days counts the days that had a bill.
type BilledWindow struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	Days int       `json:"days"`
}

// BilledCommitment is one commitment a billed rate depends on. EndsAt is set
// only when a plugin returned the commitment's end. EndsSoon is set when that
// end falls inside the warning horizon.
type BilledCommitment struct {
	ID       string     `json:"id"`
	EndsAt   *time.Time `json:"endsAt,omitempty"`
	EndsSoon bool       `json:"endsSoon,omitempty"`
}

// ErrorDetail captures information about a failed resource cost calculation.
type ErrorDetail struct {
	ResourceType string
	ResourceID   string
	PluginName   string
	Error        error
	Timestamp    time.Time
}

// PluginFailure describes a failed pricing call.
type PluginFailure struct {
	Plugin string
	// Code is the gRPC status code name, empty when the error carries none.
	Code string
	// Error is the truncated error text, for terminal output only.
	Error string
}

// CostResultWithErrors wraps results and any errors encountered during cost calculation.
type CostResultWithErrors struct {
	// HistoryImport also carries status when Results is empty.
	HistoryImport *HistoryImportStatus
	Results       []CostResult
	Errors        []ErrorDetail
}

// HasErrors returns true if any errors were encountered during cost calculation.
func (c *CostResultWithErrors) HasErrors() bool {
	return len(c.Errors) > 0
}

// ErrorSummary returns a human-readable summary of errors.
// Truncates the output after maxErrorsToDisplay errors to keep it readable.
func (c *CostResultWithErrors) ErrorSummary() string {
	if !c.HasErrors() {
		return ""
	}

	var summary strings.Builder
	fmt.Fprintf(&summary, "%d resource(s) failed:\n", len(c.Errors))

	for i, err := range c.Errors {
		if i >= maxErrorsToDisplay {
			fmt.Fprintf(&summary, "  ... and %d more errors\n", len(c.Errors)-maxErrorsToDisplay)
			break
		}
		fmt.Fprintf(&summary, "  - %s (%s): %v\n", err.ResourceType, err.ResourceID, err.Error)
	}

	return summary.String()
}

// ActualCostRequest contains parameters for querying historical actual costs with filtering and grouping.
type ActualCostRequest struct {
	Resources               []ResourceDescriptor
	From                    time.Time
	To                      time.Time
	Adapter                 string
	GroupBy                 string // Display grouping. The fetch returns per-resource rows and does not apply it.
	Tags                    map[string]string
	EstimateConfidence      bool // Show confidence level in output
	FallbackEstimate        bool // When true, include $0 placeholder results for resources with no plugin data
	SkipStateEstimate       bool // When true, keep the plugin period total and do not estimate from state
	RetainDailyObservations bool // When true, keep plugin day buckets and use a separate cache entry
	// BilledOnly returns the posted part and does not add a calculated tail.
	BilledOnly bool
	// ExactWindow asks the plugin for [From, To] and does not calculate a tail.
	// History collection and billed-rate lookups set it so a calculated amount
	// is never stored or used as a bill.
	ExactWindow bool
	// BeforeCreation asks for the whole window even when Pulumi recorded a later
	// creation time. That time is the import time of an imported resource, so
	// only the plugin knows whether it cost anything before.
	BeforeCreation bool
	// SettledCutoff is the billed-through instant. Zero means the engine fills
	// it from its clock unless ExactWindow is set. It is not stored in a cache
	// body; the cache key hashes it only when the window runs past it.
	SettledCutoff time.Time `json:"-"`
}

// DailyObservation is one timestamped actual-cost bucket from a plugin.
type DailyObservation struct {
	Timestamp time.Time `json:"timestamp"`
	Cost      float64   `json:"cost"`
	Currency  string    `json:"currency"`
	// Estimated is set when the plugin marked this bucket ESTIMATED, such as
	// today's figure ahead of the bill. A billed rate never counts it.
	Estimated bool `json:"estimated,omitempty"`
	// Billed is set when the plugin marked this bucket BILLED. A bucket with
	// neither set came from a plugin that did not say.
	Billed bool `json:"billed,omitempty"`
	// Source is the breakdown key this bucket counts under. It is used before
	// the result is stored, to cut the breakdown with the total.
	Source string `json:"-"`
	// CommitmentIDs are the commitments the bucket was billed under.
	CommitmentIDs []string `json:"commitmentIds,omitempty"`
}

// CrossProviderAggregation represents daily/monthly cost aggregation across providers.
//
// This type enables comprehensive cost analysis across multiple cloud providers
// (AWS, Azure, GCP, etc.) with time-based aggregation for trend analysis and
// cost optimization insights.
//
// Usage Examples:
//
//	// Daily aggregation showing multi-provider costs
//	agg := CrossProviderAggregation{
//		Period: "2024-01-15",
//		Providers: map[string]float64{
//			"aws":   245.67,
//			"azure": 156.23,
//			"gcp":   89.45,
//		},
//		Total:    491.35,
//		Currency: "USD",
//	}
//
//	// Monthly aggregation for cost trending
//	agg := CrossProviderAggregation{
//		Period: "2024-01",
//		Providers: map[string]float64{
//			"aws":   7620.15,
//			"azure": 4843.67,
//		},
//		Total:    12463.82,
//		Currency: "USD",
//	}
type CrossProviderAggregation struct {
	Period    string             `json:"period"`                   // Date (2024-01-01) or Month (2024-01)
	Providers map[string]float64 `json:"providers" datakey:"true"` // Provider name -> cost
	Total     float64            `json:"total"`                    // Total cost for this period
	Currency  string             `json:"currency"`                 // Currency for all costs
}

// GroupBy defines the available grouping strategies for cost result aggregation.
//
// This type enables flexible cost analysis by grouping results along different
// dimensions such as resources, providers, or time periods. Each grouping type
// provides unique insights for cost optimization and analysis.
type GroupBy string

// GroupBy constants define all supported aggregation strategies.
//
// Resource Groupings:
//   - GroupByResource: Groups by individual resource (ResourceType/ResourceID)
//   - GroupByType: Groups by resource type (e.g., "aws:ec2:Instance")
//   - GroupByProvider: Groups by cloud provider (e.g., "aws", "azure", "gcp")
//
// Time-Based Groupings:
//   - GroupByDaily: Groups by calendar date ("2006-01-02") for daily trends
//   - GroupByMonthly: Groups by month ("2006-01") for monthly analysis
//   - GroupByDate: Deprecated legacy date-key grouping (non time-based for cross-provider).
//     Prefer GroupByDaily for time-based aggregations.
//
// Special Values:
//   - GroupByNone: No grouping (empty string) - returns results as-is
//
// Usage Guidelines:
//   - Use resource groupings for cost attribution and resource optimization
//   - Use time-based groupings for trend analysis and forecasting
//   - Time-based groupings require results with valid StartDate/EndDate fields
//   - Cross-provider aggregation only supports time-based groupings
const (
	GroupByResource GroupBy = "resource"
	GroupByType     GroupBy = "type"
	GroupByProvider GroupBy = "provider"
	GroupByDate     GroupBy = "date" // Deprecated: use GroupByDaily
	GroupByDaily    GroupBy = "daily"
	GroupByMonthly  GroupBy = "monthly"
	GroupByNone     GroupBy = ""
)

// IsValid returns true if the GroupBy value is valid.
//
// This method provides compile-time safety for GroupBy values and enables
// validation before processing. All defined GroupBy constants are considered
// valid, including the empty string (GroupByNone).
//
// Returns:
//   - true: For all defined GroupBy constants
//   - false: For any other string values
//
// Usage Examples:
//
//	// Validate user input
//	groupBy := GroupBy(userInput)
//	if !groupBy.IsValid() {
//		return fmt.Errorf("invalid groupBy: %s", userInput)
//	}
//
//	// Safe to use in switch statements
//	switch groupBy {
//	case GroupByDaily, GroupByMonthly:
//		// Time-based processing
//	case GroupByResource, GroupByType, GroupByProvider:
//		// Resource-based processing
//	}
func (g GroupBy) IsValid() bool {
	switch g {
	case GroupByResource,
		GroupByType,
		GroupByProvider,
		GroupByDate,
		GroupByDaily,
		GroupByMonthly,
		GroupByNone:
		return true
	default:
		return false
	}
}

// IsTimeBasedGrouping returns true if the GroupBy requires time-based aggregation.
//
// Time-based groupings require cost results with valid StartDate and EndDate fields
// and are the only grouping types supported by cross-provider aggregation functions.
// This method is used internally to validate aggregation requests and determine
// processing strategies.
//
// Time-Based GroupBy Values:
//   - GroupByDaily: Requires daily cost data aggregation
//   - GroupByMonthly: Requires monthly cost data aggregation
//   - GroupByDate: Deprecated legacy date-key grouping (non time-based for cross-provider)
//
// Non-Time-Based GroupBy Values:
//   - GroupByResource: Groups by resource identity
//   - GroupByType: Groups by resource type
//   - GroupByProvider: Groups by cloud provider
//   - GroupByNone: No grouping applied
//
// Returns:
//   - true: For GroupByDaily and GroupByMonthly only
//   - false: For all other GroupBy values
//
// Usage Examples:
//
//	// Validate for cross-provider aggregation
//	if !groupBy.IsTimeBasedGrouping() {
//		return ErrInvalidGroupBy
//	}
//
//	// Route to appropriate processing
//	if groupBy.IsTimeBasedGrouping() {
//		return CreateCrossProviderAggregation(results, groupBy)
//	} else {
//		return engine.GroupResults(results, groupBy)
//	}
func (g GroupBy) IsTimeBasedGrouping() bool {
	return g == GroupByDaily || g == GroupByMonthly
}

// String returns the string representation of the GroupBy.
//
// This method implements the Stringer interface and provides a consistent
// string representation for logging, debugging, and serialization.
//
// Returns:
//   - string: The underlying string value of the GroupBy
//   - "": Empty string for GroupByNone
//
// Usage Examples:
//
//	// Logging and debugging
//	log.Printf("Processing with groupBy: %s", groupBy.String())
//
//	// CLI flag validation
//	if groupBy.String() == "" {
//		groupBy = GroupByResource // Default
//	}
//
//	// JSON serialization (automatic via json package)
//	type Request struct {
//		GroupBy GroupBy `json:"groupBy"`
//	}
func (g GroupBy) String() string {
	return string(g)
}

// ProjectedCostRequest contains resources for which projected costs should be calculated.
type ProjectedCostRequest struct {
	Resources []ResourceDescriptor
	SpecDir   string
	Adapter   string
}

// PricingSpec is an alias to the PricingSpec from the spec package to ensure type consistency.
type PricingSpec = spec.PricingSpec

// CostSummary provides aggregated cost totals grouped by provider, service, and adapter.
type CostSummary struct {
	TotalMonthly float64            `json:"totalMonthly"`
	TotalHourly  float64            `json:"totalHourly"`
	Currency     string             `json:"currency"`
	ByProvider   map[string]float64 `json:"byProvider"   datakey:"true"`
	ByService    map[string]float64 `json:"byService"    datakey:"true"`
	ByAdapter    map[string]float64 `json:"byAdapter"    datakey:"true"`
	Resources    []CostResult       `json:"resources"`
	// Spot is the spot share and weighted interruption risk of the total. It is
	// nil, and omitted, when no resource is DYNAMIC.
	Spot *SpotExposure `json:"spot,omitempty"`
}

// AggregatedResults contains cost results with summary and aggregation data.
type AggregatedResults struct {
	Summary   CostSummary  `json:"summary"`
	Resources []CostResult `json:"resources"`
}

// RecommendationError captures error information when fetching recommendations from a plugin.
type RecommendationError struct {
	PluginName string `json:"pluginName"`
	Error      string `json:"error"`
}

// RecommendationsResult contains the results of fetching recommendations from multiple plugins.
type RecommendationsResult struct {
	Recommendations []Recommendation      `json:"recommendations"`
	Errors          []RecommendationError `json:"errors"`
	Scoring         *ScoringSummary       `json:"scoring,omitempty"`
	TotalSavings    float64               `json:"totalSavings"`
	Currency        string                `json:"currency"`
	// Profile is the resolved usage profile. "default" is no preference.
	Profile string `json:"profile,omitempty"`
	// SortedBy names the sort field a user chose, when the list is already in
	// that order. Empty means the canonical order (CompareRecommendations). It
	// is display state for renderers and is never stored or serialized.
	SortedBy string `json:"-"`
}

// HasErrors returns true if any errors were encountered.
func (r *RecommendationsResult) HasErrors() bool {
	return len(r.Errors) > 0
}

// FailedPluginCount returns how many distinct plugins reported an error.
func (r *RecommendationsResult) FailedPluginCount() int {
	seen := make(map[string]struct{}, len(r.Errors))
	for _, e := range r.Errors {
		seen[e.PluginName] = struct{}{}
	}
	return len(seen)
}

// ErrorSummary returns a string summary of errors.
func (r *RecommendationsResult) ErrorSummary() string {
	if !r.HasErrors() {
		return ""
	}
	var summaries []string
	for _, e := range r.Errors {
		summaries = append(summaries, fmt.Sprintf("%s: %s", e.PluginName, e.Error))
	}
	return strings.Join(summaries, "; ")
}

// EstimateResult represents the result of a what-if cost estimation.
// It contains baseline and modified costs along with per-property deltas.
//
// Usage Examples:
//
//	result := EstimateResult{
//		Resource: &ResourceDescriptor{Provider: "aws", Type: "ec2:Instance"},
//		Baseline: &CostResult{Monthly: 8.32, Currency: "USD"},
//		Modified: &CostResult{Monthly: 83.22, Currency: "USD"},
//		TotalChange: 74.90,
//		Deltas: []CostDelta{
//			{Property: "instanceType", OriginalValue: "t3.micro", NewValue: "m5.large", CostChange: 74.90},
//		},
//	}
type EstimateResult struct {
	// Resource is the resource being estimated
	Resource *ResourceDescriptor `json:"resource"`

	// Baseline is the cost with original properties
	Baseline *CostResult `json:"baseline"`

	// Modified is the cost with property overrides applied
	Modified *CostResult `json:"modified"`

	// TotalChange is the difference between modified and baseline monthly costs
	// Positive = increase, negative = savings
	TotalChange float64 `json:"totalChange"`

	// Deltas contains per-property cost impact breakdown
	Deltas []CostDelta `json:"deltas"`

	// UsedFallback indicates if EstimateCost RPC was unavailable
	// and the result was computed from two GetProjectedCost calls
	UsedFallback bool `json:"usedFallback,omitempty"`

	// FallbackReason says why the fallback ran: the plugin did not implement
	// EstimateCost, or it rejected the request (the plugin's own message).
	// Empty when UsedFallback is false.
	FallbackReason string `json:"fallbackReason,omitempty"`

	// SupportTransition summarizes the support lifecycle change between baseline
	// and modified states when both carry lifecycle data that differs.
	SupportTransition *support.Transition `json:"supportTransition,omitempty"`
}

// CostDelta represents the cost impact of changing a single property.
//
// Usage Examples:
//
//	delta := CostDelta{
//		Property:      "instanceType",
//		OriginalValue: "t3.micro",
//		NewValue:      "m5.large",
//		CostChange:    65.70, // Positive means cost increase
//	}
type CostDelta struct {
	// Property is the name of the property that was changed
	Property string `json:"property"`

	// OriginalValue is the value before the change
	OriginalValue string `json:"originalValue"`

	// NewValue is the value after the change
	NewValue string `json:"newValue"`

	// CostChange is the monthly cost difference
	// Positive = increase, negative = savings
	CostChange float64 `json:"costChange"`
}

// EstimateRequest encapsulates parameters for EstimateCost.
//
// This is the internal request structure used by the engine layer
// for what-if cost analysis operations.
type EstimateRequest struct {
	// Resource is the base resource descriptor
	Resource *ResourceDescriptor `json:"resource,omitempty"`

	// PropertyOverrides are the changes to evaluate
	PropertyOverrides map[string]string `json:"propertyOverrides,omitempty"`

	// PricingMode optionally selects a discovered provider and billing mode by PricingMode.ID.
	PricingMode string `json:"pricingMode,omitempty"`

	// UsageProfile optionally provides context (dev, prod, etc.)
	UsageProfile string `json:"usageProfile,omitempty"`
}

// DismissRequest contains parameters for dismissing a recommendation.
type DismissRequest struct {
	// RecommendationID is the unique identifier of the recommendation to dismiss.
	RecommendationID string `json:"recommendationId"`

	// Reason is the CLI flag value (e.g., "business-constraint").
	Reason string `json:"reason"`

	// CustomReason is the free-text explanation from the --note flag.
	CustomReason string `json:"customReason,omitempty"`

	// ExpiresAt is the snooze expiry date; nil means permanent dismissal.
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`

	// Recommendation is the current recommendation details for the LastKnown snapshot.
	Recommendation *Recommendation `json:"recommendation,omitempty"`
}

// DismissResult contains the outcome of a dismiss operation.
type DismissResult struct {
	// RecommendationID is the ID of the dismissed recommendation.
	RecommendationID string `json:"recommendationId"`

	// PluginDismissed is true if a plugin accepted the dismissal via RPC.
	PluginDismissed bool `json:"pluginDismissed"`

	// PluginName identifies which plugin handled the dismissal.
	PluginName string `json:"pluginName,omitempty"`

	// PluginMessage is the plugin's response message.
	PluginMessage string `json:"pluginMessage,omitempty"`

	// PluginFailed is true if a plugin dismiss RPC was attempted but failed.
	// Local persistence still proceeds, but the upstream state may be inconsistent.
	PluginFailed bool `json:"pluginFailed"`

	// LocalPersisted is true if the dismissal was saved locally.
	LocalPersisted bool `json:"localPersisted"`

	// Warning contains a non-fatal warning (e.g., plugin failed but local succeeded).
	Warning string `json:"warning,omitempty"`
}

// UndismissResult contains the outcome of an undismiss operation.
type UndismissResult struct {
	// RecommendationID is the ID of the undismissed recommendation.
	RecommendationID string `json:"recommendationId"`

	// WasDismissed is false if the recommendation wasn't dismissed.
	WasDismissed bool `json:"wasDismissed"`

	// Message provides information about the undismiss operation.
	Message string `json:"message,omitempty"`
}

// Score signal names accepted by sorting and filtering.
const (
	ScoreSignalRisk                 = "risk"
	ScoreSignalFalsePositive        = "false_positive"
	ScoreSignalWorthActing          = "worth_acting"
	ScoreSignalPriority             = "priority"
	ScoreSignalInsufficientEvidence = "insufficient_evidence"
)

// ScoreSignalNames lists the numeric signals a recommendation can be sorted or filtered on.
func ScoreSignalNames() []string {
	return []string{
		ScoreSignalRisk, ScoreSignalFalsePositive, ScoreSignalWorthActing,
		ScoreSignalPriority, ScoreSignalInsufficientEvidence,
	}
}

// ScoreSignalMax returns the upper bound of the named signal's scale. Every signal
// starts at 0; priority runs to 3 and the others to 1, as finfocus-spec defines them.
func ScoreSignalMax(name string) float64 {
	if name == ScoreSignalPriority {
		return scorePriorityMax
	}
	return scoreUnitMax
}

const (
	scorePriorityMax = 3.0
	scoreUnitMax     = 1.0
)

// Signal returns the named numeric signal and whether the scorer computed it.
func (s *RecommendationScores) Signal(name string) (float64, bool) {
	if s == nil {
		return 0, false
	}
	var v *float64
	switch name {
	case ScoreSignalRisk:
		v = s.Risk
	case ScoreSignalFalsePositive:
		v = s.FalsePositive
	case ScoreSignalWorthActing:
		v = s.WorthActing
	case ScoreSignalPriority:
		v = s.Priority
	case ScoreSignalInsufficientEvidence:
		v = s.InsufficientEvidence
	}
	if v == nil {
		return 0, false
	}
	return *v, true
}
