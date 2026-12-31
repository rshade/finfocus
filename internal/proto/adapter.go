package proto

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/rshade/finfocus/internal/support"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk/mapping"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/awsutil"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/resourcetype"
	"github.com/rshade/finfocus/internal/skus"
)

// Sustainability metric key constants used in impact metric mapping.
const (
	metricKeyCarbonFootprint   = "carbon_footprint"
	metricKeyEnergyConsumption = "energy_consumption"
	metricKeyWaterUsage        = "water_usage"
	metricKeyUnspecified       = "unspecified"
)

// ErrEstimateCostNotSupported indicates the EstimateCost RPC is not yet implemented.
var ErrEstimateCostNotSupported = errors.New(
	"EstimateCost RPC not yet implemented in finfocus-spec v0.5.6",
)

// ErrPropertiesMultiResource indicates Properties cannot be used with multiple ResourceIDs
// because each resource requires its own cloud ID, ARN, and tag mappings.
var ErrPropertiesMultiResource = errors.New(
	"properties cannot be used with multiple ResourceIDs: each resource requires its own properties",
)

const (
	// maxErrorsToDisplay is the maximum number of errors to show in summary before truncating.
	maxErrorsToDisplay = 5
	// awsProvider is the AWS provider name constant.
	awsProvider = "aws"

	// Cloud identifier property keys injected by the ingest mappers, one pair
	// per source format. Duplicated here because proto cannot import ingest
	// (circular dependency via engine). Must stay in sync with
	// ingest.PropertyPulumiCloudID / PropertyPulumiARN and
	// ingest.PropertyTerraformCloudID / PropertyTerraformARN.
	propCloudIDPulumi    = "pulumi:cloudId"
	propCloudIDTerraform = "terraform:cloudId"
	propARNPulumi        = "pulumi:arn"
	propARNTerraform     = "terraform:arn"
)

// ProviderRegionProperty carries the AWS region configured by a resource's
// Pulumi provider. Core sets it, not Pulumi, on an AWS resource that names no
// region itself (internal/stackload). The "__" prefix keeps it out of
// attributes and the web and estimate property views, like other internal keys.
const ProviderRegionProperty = "__providerRegion"

// awsResourceRegion returns the region an AWS resource names through its
// region or availabilityZone input, an ARN region, or the region of its
// Pulumi provider, in that order.
func awsResourceRegion(properties map[string]string) string {
	if region := mapping.ExtractAWSRegion(properties); region != "" {
		return region
	}
	// A merged "arn" still names a region when it belongs to another resource.
	// pulumi:arn is only this resource's identity, so skip a value that has no
	// region and keep looking.
	for _, key := range []string{"arn", propARNPulumi, propARNTerraform} {
		if region := awsutil.RegionFromARN(properties[key]); region != "" {
			return region
		}
	}
	return firstNonEmptyValue(properties, ProviderRegionProperty)
}

// declaredRegion is the region the resource or its provider names. It never
// reads the process environment.
func declaredRegion(cloud string, properties map[string]string) string {
	switch cloud {
	case awsProvider:
		return awsResourceRegion(properties)
	case "azure":
		return mapping.ExtractAzureRegion(properties)
	case "gcp":
		return mapping.ExtractGCPRegion(properties)
	default:
		return mapping.ExtractRegion(properties)
	}
}

// DeclaredRegion is the region the resource or its provider names, or "" when
// neither does or Pulumi does not know it yet. Unlike ResolveSKUAndRegion it
// does not fall back to AWS_REGION, so a caller can tell a resource with no
// region from one in the shell's region.
func DeclaredRegion(provider string, properties map[string]string) string {
	return declaredRegion(resourcetype.NormalizeProvider(provider), knownTags(properties))
}

// DeclaredSKU is the SKU ResolveSKUAndRegion prices the resource with, or ""
// when Pulumi does not know it yet.
func DeclaredSKU(provider, resourceType string, properties map[string]string) string {
	return declaredSKU(provider, resourceType, knownTags(properties))
}

// ErrorDetail captures information about a failed resource cost calculation.
type ErrorDetail struct {
	ResourceType string
	ResourceID   string
	PluginName   string
	Error        error
	Timestamp    time.Time
}

// CostResultWithErrors wraps results and any errors encountered during cost calculation.
type CostResultWithErrors struct {
	Results []*CostResult
	Errors  []ErrorDetail
}

// HasErrors returns true if any errors were encountered during cost calculation.
func (c *CostResultWithErrors) HasErrors() bool {
	return len(c.Errors) > 0
}

// ErrorSummary returns a human-readable summary of errors.
// Truncates the output after 5 errors to keep it readable.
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

// GetProjectedCostWithErrors queries projected costs for each resource and aggregates successful results
//   - Errors: a slice of ErrorDetail with per-resource failure information and timestamps.
func GetProjectedCostWithErrors(
	ctx context.Context,
	client CostSourceClient,
	pluginName string,
	resources []*ResourceDescriptor,
) *CostResultWithErrors {
	result := &CostResultWithErrors{
		Results: []*CostResult{},
		Errors:  []ErrorDetail{},
	}

	for _, resource := range resources {
		// Pre-flight validation: construct proto request and validate before gRPC call
		descriptor := PrepareProjectedDescriptor(
			ctx, resource.ID, resource.Provider, resource.Type, resource.Properties, resource.Attributes,
		)

		// Validate request using pluginsdk validation functions.
		// Resources that carry ref.* tags and have no SKU of their own use the
		// lenient validator; see ValidateProjectedDescriptor.
		if err := ValidateProjectedDescriptor(descriptor); err != nil {
			// Log validation failure at WARN level with context
			log := logging.FromContext(ctx)
			log.Warn().
				Ctx(ctx).
				Str("component", "adapter").
				Str("operation", "GetProjectedCostWithErrors").
				Str("resource_type", resource.Type).
				Err(err).
				Msg("pre-flight validation failed")

			// Track error
			result.Errors = append(result.Errors, ErrorDetail{
				ResourceType: resource.Type,
				ResourceID:   resource.ID,
				PluginName:   pluginName,
				Error:        fmt.Errorf("pre-flight validation failed: %w", err),
				Timestamp:    time.Now(),
			})

			// Add placeholder result with structured validation error
			result.Results = append(result.Results, &CostResult{
				Currency:    defaultCurrency,
				MonthlyCost: 0,
				HourlyCost:  0,
				Notes:       fmt.Sprintf("VALIDATION: %v", err),
				StructuredError: &StructuredError{
					Code:         ErrCodeValidationError,
					Message:      err.Error(),
					ResourceType: resource.Type,
				},
			})
			continue
		}

		req := &GetProjectedCostRequest{
			Resources: []*ResourceDescriptor{resource},
		}

		resp, err := client.GetProjectedCost(ctx, req)
		if err != nil {
			// Determine error code: timeout vs generic plugin error
			errCode := ErrCodePluginError
			if errors.Is(err, context.DeadlineExceeded) || status.Code(err) == codes.DeadlineExceeded {
				errCode = ErrCodeTimeoutError
			}

			// Track error instead of silent failure
			result.Errors = append(result.Errors, ErrorDetail{
				ResourceType: resource.Type,
				ResourceID:   resource.ID,
				PluginName:   pluginName,
				Error:        fmt.Errorf("plugin call failed: %w", err),
				Timestamp:    time.Now(),
			})

			// Add placeholder result with structured error
			result.Results = append(result.Results, &CostResult{
				Currency:    defaultCurrency,
				MonthlyCost: 0,
				HourlyCost:  0,
				Notes:       fmt.Sprintf("ERROR: %v", err),
				StructuredError: &StructuredError{
					Code:         errCode,
					Message:      err.Error(),
					ResourceType: resource.Type,
				},
			})
			continue
		}

		// Add successful results
		if len(resp.Results) > 0 {
			result.Results = append(result.Results, resp.Results...)
		} else {
			// Add empty result if no results returned
			result.Results = append(result.Results, &CostResult{
				Currency:    defaultCurrency,
				MonthlyCost: 0,
				HourlyCost:  0,
			})
		}
	}

	return result
}

// validateActualCostRequest returns a non-nil *CostResultWithErrors when Properties is provided
// together with more than one ResourceID. Returns nil if the request is valid.
func validateActualCostRequest(pluginName string, req *GetActualCostRequest) *CostResultWithErrors {
	if req.Properties != nil && len(req.ResourceIDs) > 1 {
		return &CostResultWithErrors{
			Results: []*CostResult{},
			Errors: []ErrorDetail{{
				ResourceType: req.ResourceType,
				ResourceID:   strings.Join(req.ResourceIDs, ", "),
				PluginName:   pluginName,
				Error:        ErrPropertiesMultiResource,
				Timestamp:    time.Now(),
			}},
		}
	}
	return nil
}

// appendActualCostPlaceholder appends a zero-valued CostResult with USD currency and the
// provided notes to the given CostResultWithErrors' Results slice.
//
// result is the accumulator to which the placeholder result will be appended.
// notes is an informational string stored in the placeholder's Notes field.
func appendActualCostPlaceholder(result *CostResultWithErrors, notes string) {
	result.Results = append(result.Results, &CostResult{
		Currency:    defaultCurrency,
		MonthlyCost: 0,
		HourlyCost:  0,
		Notes:       notes,
	})
}

// recordActualCostValidationError records a pre-flight validation failure for an actual cost lookup.
// It logs a warning, appends an ErrorDetail (including the plugin name, resource type, resource
// and cloud IDs, the wrapped validation error, and current timestamp) to result.Errors, and
// appends a validation placeholder CostResult to result. The provided result is mutated in-place.
func recordActualCostValidationError(
	ctx context.Context,
	result *CostResultWithErrors,
	pluginName string,
	resourceType string,
	resourceID string,
	cloudID string,
	validationErr error,
) {
	log := logging.FromContext(ctx)
	log.Warn().
		Ctx(ctx).
		Str("component", "adapter").
		Str("operation", "GetActualCostWithErrors").
		Str("resource_type", resourceType).
		Str("resource_id", resourceID).
		Str("cloud_id", cloudID).
		Err(validationErr).
		Msg("pre-flight validation failed for actual cost")

	result.Errors = append(result.Errors, ErrorDetail{
		ResourceType: resourceType,
		ResourceID:   resourceID,
		PluginName:   pluginName,
		Error:        fmt.Errorf("pre-flight validation failed: %w", validationErr),
		Timestamp:    time.Now(),
	})

	result.Results = append(result.Results, &CostResult{
		Currency:    defaultCurrency,
		MonthlyCost: 0,
		HourlyCost:  0,
		Notes:       fmt.Sprintf("VALIDATION: %v", validationErr),
		StructuredError: &StructuredError{
			Code:         ErrCodeValidationError,
			Message:      validationErr.Error(),
			ResourceType: resourceType,
		},
	})
}

// recordActualCostPluginError records a plugin call failure for the specified resource and
// appends a placeholder error result.
func recordActualCostPluginError(
	result *CostResultWithErrors,
	pluginName string,
	resourceType string,
	resourceID string,
	pluginErr error,
) {
	// Determine error code: timeout vs generic plugin error
	errCode := ErrCodePluginError
	if errors.Is(pluginErr, context.DeadlineExceeded) ||
		status.Code(pluginErr) == codes.DeadlineExceeded {
		errCode = ErrCodeTimeoutError
	}

	result.Errors = append(result.Errors, ErrorDetail{
		ResourceType: resourceType,
		ResourceID:   resourceID,
		PluginName:   pluginName,
		Error:        fmt.Errorf("plugin call failed: %w", pluginErr),
		Timestamp:    time.Now(),
	})

	result.Results = append(result.Results, &CostResult{
		Currency:    defaultCurrency,
		MonthlyCost: 0,
		HourlyCost:  0,
		Notes:       fmt.Sprintf("ERROR: %v", pluginErr),
		StructuredError: &StructuredError{
			Code:         errCode,
			Message:      pluginErr.Error(),
			ResourceType: resourceType,
		},
	})
}

// appendActualCostResults converts each ActualCostResult into a CostResult and appends it to result.Results.
// It deep-copies both CostBreakdown and Sustainability metrics into new maps.
// The provided result is mutated in-place.
//
// Parameters:
//   - result: destination CostResultWithErrors whose Results slice will be extended.
//   - actualResults: slice of ActualCostResult values to convert and append.
func appendActualCostResults(result *CostResultWithErrors, actualResults []*ActualCostResult) {
	for _, actual := range actualResults {
		costResult := &CostResult{
			Currency:       actual.Currency,
			MonthlyCost:    actual.TotalCost, // Total cost for the period
			HourlyCost:     0,
			CostBreakdown:  make(map[string]float64, len(actual.CostBreakdown)),
			Sustainability: make(map[string]SustainabilityMetric),
		}
		if actual.ExpiresAt != nil {
			t := *actual.ExpiresAt
			costResult.ExpiresAt = &t
		}

		maps.Copy(costResult.CostBreakdown, actual.CostBreakdown)

		maps.Copy(costResult.Sustainability, actual.Sustainability)
		result.Results = append(result.Results, costResult)
	}
}

// GetActualCostWithErrors validates the request, then for each ResourceID it resolves cloud
// identifiers and tags (including optional SKU and region enrichment when Provider is set),
// validates the plugin-facing request, and invokes the client's GetActualCost. For each
// resource it appends either the plugin's cost results or a placeholder CostResult and records
// any per-resource validation or plugin errors in the returned ErrorDetail slice.
//
// Parameters:
//   - ctx: request context for cancellation and timeouts.
//   - client: the CostSourceClient used to call plugin GetActualCost.
//   - pluginName: human-readable name of the plugin (used in ErrorDetail entries).
//   - req: parameters for the actual cost query; must include ResourceIDs and time range.
//
// Returns:
//
//	A *CostResultWithErrors containing Results for each resource (actual or placeholder)
//	and any per-resource ErrorDetail entries. If the request is invalid (for example,
//	Properties are provided with multiple ResourceIDs) the returned CostResultWithErrors
//	will contain the validation error and no per-resource processing will be performed.
func GetActualCostWithErrors(
	ctx context.Context,
	client CostSourceClient,
	pluginName string,
	req *GetActualCostRequest,
) *CostResultWithErrors {
	if errResult := validateActualCostRequest(pluginName, req); errResult != nil {
		return errResult
	}

	result := &CostResultWithErrors{
		Results: []*CostResult{},
		Errors:  []ErrorDetail{},
	}

	descriptor := actualCostDescriptor(ctx, req)
	var resource *ResourceDescriptor
	if descriptor != nil {
		resource = req.Resource
	}

	for _, resourceID := range req.ResourceIDs {
		cloudID, arn, tags := resolveActualCostIdentifiers(resourceID, req.Properties)

		// Inject SKU and region into tags for plugins that need pricing dimensions.
		// The projected cost path calls resolveSKUAndRegion via the proto request builder,
		// but actual cost requests only carry tags. Enrich tags so plugins like aws-public
		// can look up costs by instance type / volume type.
		if req.Provider != "" {
			enrichTagsWithSKUAndRegion(ctx, tags, req.Provider, req.ResourceType, req.Properties)
		}

		// Pre-flight validation: construct proto request and validate before gRPC call
		protoReq := &pbc.GetActualCostRequest{
			ResourceId: cloudID,
			Start:      timestamppb.New(time.Unix(req.StartTime, 0)),
			End:        timestamppb.New(time.Unix(req.EndTime, 0)),
			Tags:       tags,
			Arn:        arn,
			Resource:   descriptor,
		}

		if err := pluginsdk.ValidateActualCostRequest(protoReq); err != nil {
			recordActualCostValidationError(
				ctx,
				result,
				pluginName,
				req.ResourceType,
				resourceID,
				cloudID,
				err,
			)
			continue
		}

		singleReq := &GetActualCostRequest{
			ResourceIDs:  []string{resourceID},
			StartTime:    req.StartTime,
			EndTime:      req.EndTime,
			Properties:   req.Properties,
			Provider:     req.Provider,
			ResourceType: req.ResourceType,
			Resource:     resource,
		}

		resp, err := client.GetActualCost(ctx, singleReq)
		if err != nil {
			recordActualCostPluginError(result, pluginName, req.ResourceType, resourceID, err)
			continue
		}

		// Aggregate total cost from results and convert to CostResult
		if len(resp.Results) > 0 {
			appendActualCostResults(result, resp.Results)
		} else {
			appendActualCostPlaceholder(result, "")
		}
	}

	return result
}

// Empty represents an empty request/response for compatibility with existing engine code.
type Empty struct{}

// ResourceDescriptor describes a cloud resource for cost calculation requests.
// It contains the resource type, provider, and properties needed for pricing lookups.
type ResourceDescriptor struct {
	// ID is a client-generated identifier for request/response correlation.
	// Plugins copy this to recommendation ResourceID for proper matching.
	ID         string
	Type       string
	Provider   string
	Properties map[string]string
	// Attributes holds the declared properties as nested values. finfocus-spec
	// requires hosts to redact them (no credentials, no Pulumi secrets) and keep
	// them within pluginsdk.MaxAttributesBytes; engine.BuildAttributes does both.
	Attributes *structpb.Struct
}

// GetProjectedCostRequest contains resources for which projected costs should be calculated.
type GetProjectedCostRequest struct {
	Resources []*ResourceDescriptor
	// UsageProfile is the workload hint for this run. The zero value is no preference.
	UsageProfile pbc.UsageProfile
}

// Error code constants for StructuredError. These mirror the constants in
// engine/types.go for use at the proto/adapter layer.
const (
	ErrCodePluginError     = "PLUGIN_ERROR"
	ErrCodeValidationError = "VALIDATION_ERROR"
	ErrCodeTimeoutError    = "TIMEOUT_ERROR"
	ErrCodeNoCostData      = "NO_COST_DATA"
)

// StructuredError is a machine-readable error representation that accompanies
// CostResult entries produced by error paths (validation, plugin, timeout).
type StructuredError struct {
	Code         string `json:"code"`
	Message      string `json:"message"`
	ResourceType string `json:"resourceType"`
}

// CostResult represents the calculated cost information for a single resource.
// It includes monthly and hourly costs, currency, and detailed cost breakdowns.
type CostResult struct {
	License          *IncludedLicense
	SupportLifecycle *support.Lifecycle
	Currency         string
	MonthlyCost      float64
	HourlyCost       float64
	Notes            string
	CostBreakdown    map[string]float64
	// BreakdownReported is true when the plugin sent CostBreakdown, and false
	// when it holds the unit_price entry made here.
	BreakdownReported bool
	Sustainability    map[string]SustainabilityMetric
	StructuredError   *StructuredError `json:"structuredError,omitempty"`
	ExpiresAt         *time.Time
	// GrowthType is the plugin-reported model: "none", "linear", "exponential",
	// or empty when the plugin left it unset. Empty matches none. The monthly
	// cost is the current price; cost forecast applies the model.
	GrowthType string
	// PricingCategory is the plugin-reported pricing model: "STANDARD",
	// "COMMITTED", "DYNAMIC", "OTHER", or empty when unspecified.
	PricingCategory string
	// SpotInterruptionRisk is the plugin's interruption score. It is meaningful
	// only with PricingCategory "DYNAMIC", where 0 means unknown.
	SpotInterruptionRisk float64
	// OnDemandEquivalentMonthly is what the plugin says this result would cost
	// on demand. Nil when the plugin left it unset or sent a value that cannot
	// be used; see OnDemandEquivalent.
	OnDemandEquivalentMonthly *float64
}

// SustainabilityMetric represents a single sustainability impact measurement.
type SustainabilityMetric struct {
	Value float64
	Unit  string
}

// GetProjectedCostResponse contains the results of projected cost calculations.
type GetProjectedCostResponse struct {
	Results []*CostResult
}

// GetActualCostRequest contains parameters for querying historical actual costs.
// It includes resource IDs and a time range for cost data retrieval.
type GetActualCostRequest struct {
	ResourceIDs []string
	StartTime   int64
	EndTime     int64
	// Properties carries resource context (cloud IDs, ARN, tags) from state.
	// Used by the adapter to populate proto fields (ResourceId, Arn, Tags).
	Properties map[string]any
	// Provider is the cloud provider identifier (e.g., "aws", "azure", "gcp").
	// When set, the adapter resolves SKU and region from Properties and injects
	// them into the tags sent to the plugin, enabling plugins like aws-public
	// to price resources by instance type / volume type.
	Provider string
	// ResourceType is the Pulumi type token (e.g., "aws:eks/cluster:Cluster").
	// Used by resolveSKUAndRegion as a fallback for well-known SKU resolution
	// when property-based extraction returns empty.
	ResourceType string
	// Resource is sent as GetActualCostRequest.resource (finfocus-spec v0.7.4),
	// built the same way as the projected descriptor. It is sent only for a
	// single-resource request; see actualCostDescriptor for when it is dropped.
	Resource *ResourceDescriptor
}

// ActualCostPoint is one plugin-reported actual-cost bucket.
// A nil plugin timestamp is not a point. Callers must not invent days for it.
type ActualCostPoint struct {
	Timestamp time.Time
	Cost      float64
	Currency  string
	// Provenance is this bucket's own ActualCostResult.provenance. A response
	// can mix billed days with an estimate for today.
	Provenance pbc.CostProvenance
	// Source is the bucket's ActualCostResult.source, its CostBreakdown key.
	Source string
	// CommitmentIDs are the commitments the bucket names (bucketCommitmentIDs).
	CommitmentIDs []string
}

// ActualCostResult represents the calculated actual cost data retrieved from cloud providers.
// It includes the total cost and detailed breakdowns by service or resource.
// Observations are the timestamped buckets the plugin returned. They are not
// an even split of TotalCost.
type ActualCostResult struct {
	Currency       string
	TotalCost      float64
	CostBreakdown  map[string]float64
	Sustainability map[string]SustainabilityMetric
	ExpiresAt      *time.Time
	Observations   []ActualCostPoint
	// Provenance is the most authoritative ActualCostResult.provenance in the
	// plugin response. A mixed response that includes a bill ranks as billed.
	Provenance pbc.CostProvenance
	// Marked is what the plugin marked over every bucket, dated or not.
	Marked MarkedCosts
}

// GetActualCostResponse contains the results of actual cost queries.
type GetActualCostResponse struct {
	Results []*ActualCostResult
}

// NameResponse contains the plugin name returned by the Name RPC call.
type NameResponse struct {
	Name string
}

// GetName returns the plugin name from the response.
func (n *NameResponse) GetName() string {
	return n.Name
}

// GetRecommendationsRequest contains parameters for retrieving cost optimization recommendations.
// It supports filtering by target resources, pagination, and exclusion of dismissed recommendations.
type GetRecommendationsRequest struct {
	// TargetResources specifies the resources to analyze for recommendations.
	// When empty, plugins return recommendations for all resources in scope.
	TargetResources []*ResourceDescriptor

	// ProjectionPeriod specifies the time period for savings projection.
	// Valid values: "daily", "monthly" (default), "annual".
	ProjectionPeriod string

	// PageSize is the maximum number of recommendations to return (default: 50, max: 1000).
	PageSize int32

	// PageToken is the continuation token from a previous response.
	PageToken string

	// ExcludedRecommendationIDs contains IDs of recommendations to exclude from results.
	ExcludedRecommendationIDs []string

	// IncludeDismissed asks a plugin that stores dismissals to return them.
	// ExcludedRecommendationIDs still omit those IDs when this is true.
	IncludeDismissed bool

	// UsageProfile is the workload hint for this run. The zero value is no preference.
	UsageProfile pbc.UsageProfile
}

// GetRecommendationsResponse contains the recommendations and summary from a GetRecommendations call.
type GetRecommendationsResponse struct {
	// Recommendations is the list of cost optimization recommendations.
	Recommendations []*Recommendation

	// NextPageToken is the token for retrieving the next page (empty if last page).
	NextPageToken string
}

// Recommendation represents a single cost optimization recommendation from a plugin.
// This is the internal representation that maps to the protobuf Recommendation message.
type Recommendation struct {
	// ID is a unique identifier for this recommendation.
	ID string

	// Category classifies the type of recommendation (e.g., "COST", "PERFORMANCE").
	Category string

	// ActionType specifies what action is recommended (e.g., "RIGHTSIZE", "TERMINATE").
	ActionType string

	// Description is a human-readable summary of the recommendation.
	Description string

	// ResourceID identifies the affected resource.
	ResourceID string

	// Source identifies the data source (e.g., "aws", "kubecost", "azure-advisor").
	Source string

	// Impact contains the financial impact assessment.
	Impact *RecommendationImpact

	// Metadata contains additional provider-specific information.
	Metadata map[string]string

	// Reasoning carries plugin-provided warnings and caveats mapped from
	// proto Recommendation.Reasoning (field 14). These explain prerequisites
	// or risks associated with implementing the recommendation.
	Reasoning []string

	// Priority is the proto RecommendationPriority enum name, or empty when unspecified.
	Priority string

	// ConfidenceScore is the plugin's confidence in the recommendation (0.0-1.0); nil when not reported.
	ConfidenceScore *float64

	// CreatedAt is when the plugin generated the recommendation; nil when not reported.
	CreatedAt *time.Time

	// Resource carries the plugin's description of the affected resource; nil when not reported.
	Resource *RecommendationResource

	// ActionDetail carries the provider-specific detail for the recommended action;
	// nil when not reported.
	ActionDetail *RecommendationActionDetail

	// PrimaryReason is the proto RecommendationReason enum name of the main driver,
	// or empty when unspecified.
	PrimaryReason string

	// SecondaryReasons are the proto RecommendationReason enum names of contributing
	// factors; unspecified entries are dropped.
	SecondaryReasons []string

	// PricingCategory is the pricing model of the recommended target state
	// (PricingCategoryLabel); "DYNAMIC" means a move to spot. Empty when unspecified.
	PricingCategory string

	// SpotInterruptionRisk is the target's interruption probability (0.0-1.0),
	// kept only for a DYNAMIC target (SpotRisk). 0 means unknown.
	SpotInterruptionRisk float64
}

// RecommendationActionDetail carries the provider-specific detail behind a
// recommendation's action. Exactly one field is set, matching ActionType.
type RecommendationActionDetail struct {
	// Rightsize holds detail for right-sizing recommendations.
	Rightsize *RightsizeActionDetail
	// Terminate holds detail for termination recommendations.
	Terminate *TerminateActionDetail
	// Commitment holds detail for commitment purchase recommendations.
	Commitment *CommitmentActionDetail
	// Kubernetes holds detail for Kubernetes resource adjustments.
	Kubernetes *KubernetesActionDetail
	// Modify holds detail for generic modification recommendations.
	Modify *ModifyActionDetail
	// Anomaly holds the detail of a cost anomaly the plugin's vendor detected.
	Anomaly *AnomalyActionDetail
}

// RightsizeActionDetail contains details for rightsizing recommendations.
type RightsizeActionDetail struct {
	CurrentSKU              string
	RecommendedSKU          string
	CurrentInstanceType     string
	RecommendedInstanceType string
	ProjectedUtilization    *RecommendationUtilization
}

// TerminateActionDetail contains details for termination recommendations.
type TerminateActionDetail struct {
	TerminationReason string
	IdleDays          int32
}

// CommitmentActionDetail contains details for commitment purchase recommendations.
type CommitmentActionDetail struct {
	CommitmentType      string
	Term                string
	PaymentOption       string
	RecommendedQuantity float64
	Scope               string
}

// KubernetesActionDetail contains details for Kubernetes resource adjustments.
type KubernetesActionDetail struct {
	ClusterID           string
	Namespace           string
	ControllerKind      string
	ControllerName      string
	ContainerName       string
	CurrentRequests     *KubernetesResourceValues
	RecommendedRequests *KubernetesResourceValues
	CurrentLimits       *KubernetesResourceValues
	RecommendedLimits   *KubernetesResourceValues
	Algorithm           string
}

// KubernetesResourceValues specifies CPU and memory quantities for a container.
type KubernetesResourceValues struct {
	CPU    string
	Memory string
}

// ModifyActionDetail contains details for generic modification recommendations.
type ModifyActionDetail struct {
	ModificationType  string
	CurrentConfig     map[string]string
	RecommendedConfig map[string]string
}

// AnomalyActionDetail is a cost anomaly a vendor detected, carried on an
// ANOMALY recommendation. Every number is the vendor's. A nil pointer means the
// plugin sent no value; a reported zero stays a value. WindowEnd is nil while
// the anomaly is ongoing.
type AnomalyActionDetail struct {
	WindowStart     *time.Time
	WindowEnd       *time.Time
	DetectedAt      *time.Time
	ExpectedCost    *float64
	ObservedCost    *float64
	Deviation       *float64
	DeviationUnit   string
	DetectionMethod string
	AnomalyType     string
	Metric          string
	Dimensions      map[string]string
}

// RecommendationResource describes the resource a recommendation applies to.
type RecommendationResource struct {
	Name         string
	Provider     string
	ResourceType string
	Region       string
	SKU          string
	Tags         map[string]string
	Utilization  *RecommendationUtilization
	// SupportLifecycle and Vulnerabilities are nil when the plugin sent none.
	SupportLifecycle *support.Lifecycle
	Vulnerabilities  *support.VulnerabilitySummary
}

// RecommendationUtilization carries resource utilization metrics attached to a recommendation.
type RecommendationUtilization struct {
	CPUPercent     float64
	MemoryPercent  float64
	StoragePercent float64
	NetworkInMbps  float64
	NetworkOutMbps float64
	CustomMetrics  map[string]float64
}

// ImpactMetric is a sustainability measurement reported on a recommendation's impact.
type ImpactMetric struct {
	// Kind is the proto MetricKind enum name (e.g., "METRIC_KIND_CARBON_FOOTPRINT"),
	// or empty when unspecified.
	Kind string

	// Value is the numeric measurement; 0 is a real zero.
	Value float64

	// Unit is the exact measurement unit (e.g., "gCO2e", "kWh", "L").
	Unit string

	// Provenance is the proto CostProvenance enum name (e.g., "COST_PROVENANCE_ESTIMATED"),
	// or empty when unspecified.
	Provenance string
}

// RecommendationImpact describes the financial impact of implementing a recommendation.
type RecommendationImpact struct {
	// EstimatedSavings is the estimated cost savings.
	EstimatedSavings float64

	// Currency is the ISO 4217 currency code.
	Currency string

	// CurrentCost is the current cost of the resource.
	CurrentCost float64

	// ProjectedCost is the projected cost after implementing the recommendation.
	ProjectedCost float64

	// SavingsPercentage is the savings as a percentage.
	SavingsPercentage float64

	// ProjectionPeriod is the period the figures apply to (e.g., "monthly").
	ProjectionPeriod string

	// ImplementationCost is the one-time cost of applying the recommendation; nil when not reported.
	ImplementationCost *float64

	// MigrationEffortHours is the estimated effort in hours; nil when not reported.
	MigrationEffortHours *float64

	// CurrentImpactMetrics are the resource's sustainability metrics before the recommendation.
	CurrentImpactMetrics []ImpactMetric

	// ProjectedImpactMetrics are the resource's sustainability metrics after the recommendation.
	ProjectedImpactMetrics []ImpactMetric
}

// DismissRecommendationRequest contains parameters for dismissing a recommendation via plugin RPC.
type DismissRecommendationRequest struct {
	// RecommendationID is the unique identifier of the recommendation to dismiss.
	RecommendationID string

	// Reason is the DismissalReason proto enum value.
	Reason pbc.DismissalReason

	// CustomReason is the free-text explanation (required when Reason is OTHER).
	CustomReason string

	// ExpiresAt is the snooze expiry; nil means permanent dismissal.
	ExpiresAt *time.Time

	// DismissedBy identifies the user who dismissed the recommendation.
	DismissedBy string
}

// DismissRecommendationResponse contains the result of a dismiss RPC call.
type DismissRecommendationResponse struct {
	// Success indicates whether the plugin accepted the dismissal.
	Success bool

	// Message is the plugin's response message.
	Message string

	// DismissedAt is when the plugin recorded the dismissal.
	DismissedAt time.Time

	// ExpiresAt is the snooze expiry echoed back from the plugin.
	ExpiresAt *time.Time

	// RecommendationID echoes back the dismissed recommendation's ID.
	RecommendationID string
}

// BatchMappedResult holds the mapped result for a single resource from a BatchCost response.
// For projected queries, Result is populated. For actual queries, ActualResult is populated.
// Skip is true when the plugin reports the resource type as unsupported.
type BatchMappedResult struct {
	// Result holds the projected cost result (nil if error, skip, or actual query).
	Result *CostResult

	// ActualResult holds the actual cost result (nil if error, skip, or projected query).
	ActualResult *ActualCostResult

	// Err holds a per-resource error from the plugin (nil on success or skip).
	Err error

	// Skip is true when ResourceError.ResourceTypeUnsupported is set.
	Skip bool
}

// CostSourceClient wraps the generated gRPC client from finfocus-spec.
type CostSourceClient interface {
	Name(ctx context.Context, in *Empty, opts ...grpc.CallOption) (*NameResponse, error)
	GetProjectedCost(
		ctx context.Context,
		in *GetProjectedCostRequest,
		opts ...grpc.CallOption,
	) (*GetProjectedCostResponse, error)
	GetActualCost(
		ctx context.Context,
		in *GetActualCostRequest,
		opts ...grpc.CallOption,
	) (*GetActualCostResponse, error)
	GetRecommendations(
		ctx context.Context,
		in *GetRecommendationsRequest,
		opts ...grpc.CallOption,
	) (*GetRecommendationsResponse, error)
	GetPluginInfo(
		ctx context.Context,
		in *Empty,
		opts ...grpc.CallOption,
	) (*pbc.GetPluginInfoResponse, error)
	GetBudgets(
		ctx context.Context,
		in *pbc.GetBudgetsRequest,
		opts ...grpc.CallOption,
	) (*pbc.GetBudgetsResponse, error)
	DryRun(
		ctx context.Context,
		in *pbc.DryRunRequest,
		opts ...grpc.CallOption,
	) (*pbc.DryRunResponse, error)
	DismissRecommendation(
		ctx context.Context,
		in *DismissRecommendationRequest,
		opts ...grpc.CallOption,
	) (*DismissRecommendationResponse, error)
	// GetRecommendationHistory is optional. Plugins that do not record
	// lifecycle history return a status of Unimplemented.
	GetRecommendationHistory(
		ctx context.Context,
		in *GetRecommendationHistoryRequest,
		opts ...grpc.CallOption,
	) (*GetRecommendationHistoryResponse, error)
	Supports(
		ctx context.Context,
		in *pbc.SupportsRequest,
		opts ...grpc.CallOption,
	) (*pbc.SupportsResponse, error)
	EstimateCost(
		ctx context.Context,
		in *pbc.EstimateCostRequest,
		opts ...grpc.CallOption,
	) (*pbc.EstimateCostResponse, error)
	BatchCost(
		ctx context.Context,
		in *pbc.BatchCostRequest,
		opts ...grpc.CallOption,
	) (*pbc.BatchCostResponse, error)
	ResolveResourceTypes(
		ctx context.Context,
		in *pbc.ResolveResourceTypesRequest,
		opts ...grpc.CallOption,
	) (*pbc.ResolveResourceTypesResponse, error)
	GetPricingSpec(
		ctx context.Context,
		in *pbc.GetPricingSpecRequest,
		opts ...grpc.CallOption,
	) (*pbc.GetPricingSpecResponse, error)
}

// NewCostSourceClient creates a new cost source client using the real proto client.
func NewCostSourceClient(conn grpc.ClientConnInterface) CostSourceClient {
	return &clientAdapter{
		client: pbc.NewCostSourceServiceClient(conn),
	}
}

// clientAdapter adapts the generated client to our internal interface.
type clientAdapter struct {
	client pbc.CostSourceServiceClient
}

func (c *clientAdapter) Name(
	ctx context.Context,
	_ *Empty,
	opts ...grpc.CallOption,
) (*NameResponse, error) {
	resp, err := c.client.Name(ctx, &pbc.NameRequest{}, opts...)
	if err != nil {
		return nil, err
	}
	return &NameResponse{Name: resp.GetName()}, nil
}

func (c *clientAdapter) GetPluginInfo(
	ctx context.Context,
	_ *Empty,
	opts ...grpc.CallOption,
) (*pbc.GetPluginInfoResponse, error) {
	return c.client.GetPluginInfo(ctx, &pbc.GetPluginInfoRequest{}, opts...)
}

func (c *clientAdapter) GetBudgets(
	ctx context.Context,
	in *pbc.GetBudgetsRequest,
	opts ...grpc.CallOption,
) (*pbc.GetBudgetsResponse, error) {
	return c.client.GetBudgets(ctx, in, opts...)
}

func (c *clientAdapter) DryRun(
	ctx context.Context,
	in *pbc.DryRunRequest,
	opts ...grpc.CallOption,
) (*pbc.DryRunResponse, error) {
	return c.client.DryRun(ctx, in, opts...)
}

func (c *clientAdapter) DismissRecommendation(
	ctx context.Context,
	in *DismissRecommendationRequest,
	opts ...grpc.CallOption,
) (*DismissRecommendationResponse, error) {
	req := &pbc.DismissRecommendationRequest{
		RecommendationId: in.RecommendationID,
		Reason:           in.Reason,
		CustomReason:     in.CustomReason,
		DismissedBy:      in.DismissedBy,
	}

	if in.ExpiresAt != nil {
		req.ExpiresAt = timestamppb.New(*in.ExpiresAt)
	}

	resp, err := c.client.DismissRecommendation(ctx, req, opts...)
	if err != nil {
		return nil, fmt.Errorf("DismissRecommendation RPC failed: %w", err)
	}

	result := &DismissRecommendationResponse{
		Success:          resp.GetSuccess(),
		Message:          resp.GetMessage(),
		RecommendationID: resp.GetRecommendationId(),
	}

	if resp.GetDismissedAt() != nil {
		result.DismissedAt = resp.GetDismissedAt().AsTime()
	}

	if resp.GetExpiresAt() != nil {
		expiresAt := resp.GetExpiresAt().AsTime()
		result.ExpiresAt = &expiresAt
	}

	return result, nil
}

func (c *clientAdapter) Supports(
	ctx context.Context,
	in *pbc.SupportsRequest,
	opts ...grpc.CallOption,
) (*pbc.SupportsResponse, error) {
	return c.client.Supports(ctx, in, opts...)
}

func (c *clientAdapter) EstimateCost(
	ctx context.Context,
	in *pbc.EstimateCostRequest,
	opts ...grpc.CallOption,
) (*pbc.EstimateCostResponse, error) {
	return c.client.EstimateCost(ctx, in, opts...)
}

func (c *clientAdapter) BatchCost(
	ctx context.Context,
	in *pbc.BatchCostRequest,
	opts ...grpc.CallOption,
) (*pbc.BatchCostResponse, error) {
	return c.client.BatchCost(ctx, in, opts...)
}

func (c *clientAdapter) ResolveResourceTypes(
	ctx context.Context,
	in *pbc.ResolveResourceTypesRequest,
	opts ...grpc.CallOption,
) (*pbc.ResolveResourceTypesResponse, error) {
	return c.client.ResolveResourceTypes(ctx, in, opts...)
}

func (c *clientAdapter) GetPricingSpec(
	ctx context.Context,
	in *pbc.GetPricingSpecRequest,
	opts ...grpc.CallOption,
) (*pbc.GetPricingSpecResponse, error) {
	return c.client.GetPricingSpec(ctx, in, opts...)
}

// MapBatchProjectedResults maps a BatchCostResponse to a slice of BatchMappedResult for
// projected cost queries. Each ResourceCostResult is mapped to either a CostResult (on
// success), an error (on ResourceError), or a skip (on ResourceTypeUnsupported). Nil
// CostData produces a nil Result to signal fallback.
func MapBatchProjectedResults(resp *pbc.BatchCostResponse) []BatchMappedResult {
	results := make([]BatchMappedResult, len(resp.GetResults()))
	for i, rcr := range resp.GetResults() {
		if resErr := rcr.GetError(); resErr != nil {
			if resErr.GetResourceTypeUnsupported() {
				results[i] = BatchMappedResult{Skip: true}
			} else {
				results[i] = BatchMappedResult{
					Err: resourceBatchError(rcr.GetResource().GetResourceType(), resErr),
				}
			}
			continue
		}

		costData := rcr.GetCostData()
		if costData == nil {
			// nil CostData signals fallback — not an error.
			results[i] = BatchMappedResult{}
			continue
		}

		projResp := costData.GetProjectedCost()
		if projResp == nil {
			// CostData present but no projected cost variant — treat as nil result.
			results[i] = BatchMappedResult{}
			continue
		}

		results[i] = BatchMappedResult{Result: mapProjectedProto(projResp)}
	}
	return results
}

// ReportedBreakdown is a copy of the cost_breakdown a plugin sent, or nil when
// it sent none. A map that holds NaN or an infinity counts as none: the price
// is still usable, and JSON cannot encode those values.
func ReportedBreakdown(breakdown map[string]float64) map[string]float64 {
	if len(breakdown) == 0 {
		return nil
	}
	for _, amount := range breakdown {
		if math.IsNaN(amount) || math.IsInf(amount, 0) {
			return nil
		}
	}
	return maps.Clone(breakdown)
}

// mapProjectedProto copies one plugin projected-cost response into the internal
// result. GrowthType is the plugin hint. The monthly cost stays the current price.
// When the plugin supplies a usable cost_breakdown, its components are cloned
// into CostBreakdown; otherwise CostBreakdown keeps the legacy unit_price entry.
func mapProjectedProto(resp *pbc.GetProjectedCostResponse) *CostResult {
	costBreakdown := ReportedBreakdown(resp.GetCostBreakdown())
	breakdownReported := costBreakdown != nil
	if !breakdownReported {
		costBreakdown = map[string]float64{"unit_price": resp.GetUnitPrice()}
	}
	result := &CostResult{
		License:           includedLicense(resp),
		SupportLifecycle:  support.FromProto(resp.GetSupportLifecycle()),
		Currency:          resp.GetCurrency(),
		MonthlyCost:       resp.GetCostPerMonth(),
		HourlyCost:        resp.GetUnitPrice(),
		Notes:             resp.GetBillingDetail(),
		CostBreakdown:     costBreakdown,
		BreakdownReported: breakdownReported,
		Sustainability:    make(map[string]SustainabilityMetric),
		GrowthType:        growthTypeLabel(resp.GetGrowthType()),

		PricingCategory:      PricingCategoryLabel(resp.GetPricingCategory()),
		SpotInterruptionRisk: SpotRisk(resp.GetPricingCategory(), resp.GetSpotInterruptionRiskScore()),

		OnDemandEquivalentMonthly: OnDemandEquivalent(resp.GetPricingCategory(), resp.OnDemandEquivalentMonthlyCost),
	}
	if ts := resp.GetExpiresAt(); ts != nil {
		t := ts.AsTime()
		result.ExpiresAt = &t
	}
	for _, metric := range resp.GetImpactMetrics() {
		var key string
		switch metric.GetKind() {
		case pbc.MetricKind_METRIC_KIND_CARBON_FOOTPRINT:
			key = metricKeyCarbonFootprint
		case pbc.MetricKind_METRIC_KIND_ENERGY_CONSUMPTION:
			key = metricKeyEnergyConsumption
		case pbc.MetricKind_METRIC_KIND_WATER_USAGE:
			key = metricKeyWaterUsage
		case pbc.MetricKind_METRIC_KIND_UNSPECIFIED:
			key = metricKeyUnspecified
		default:
			key = strings.ToLower(metric.GetKind().String())
		}
		result.Sustainability[key] = SustainabilityMetric{
			Value: metric.GetValue(),
			Unit:  metric.GetUnit(),
		}
	}
	return result
}

const pricingCategoryOther = "OTHER"

// SpotRisk keeps a plugin risk score only when it can be shown and stored: the
// category is DYNAMIC and the score is finite and within [0, 1]. Anything else
// is 0, which renders as unknown, and NaN never reaches JSON encoding.
func SpotRisk(category pbc.FocusPricingCategory, score float64) float64 {
	if category != pbc.FocusPricingCategory_FOCUS_PRICING_CATEGORY_DYNAMIC {
		return 0
	}
	if math.IsNaN(score) || math.IsInf(score, 0) || score < 0 || score > 1 {
		return 0
	}
	return score
}

// OnDemandEquivalent keeps the plugin's on-demand monthly price only when the
// field is present (a pointer, so an explicit 0 is kept), the category is
// DYNAMIC, and the value is finite and not negative. Anything else is nil, so
// the field is ignored on a non-spot result and a bad value never reaches
// arithmetic or JSON. It returns a copy, never the response's own pointer.
func OnDemandEquivalent(category pbc.FocusPricingCategory, value *float64) *float64 {
	if value == nil || category != pbc.FocusPricingCategory_FOCUS_PRICING_CATEGORY_DYNAMIC {
		return nil
	}
	v := *value
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return nil
	}
	return &v
}

// PricingCategoryLabel names a plugin pricing category for CostResult.
// UNSPECIFIED and values this core does not know map to "".
func PricingCategoryLabel(category pbc.FocusPricingCategory) string {
	switch category {
	case pbc.FocusPricingCategory_FOCUS_PRICING_CATEGORY_STANDARD:
		return "STANDARD"
	case pbc.FocusPricingCategory_FOCUS_PRICING_CATEGORY_COMMITTED:
		return "COMMITTED"
	case pbc.FocusPricingCategory_FOCUS_PRICING_CATEGORY_DYNAMIC:
		return "DYNAMIC"
	case pbc.FocusPricingCategory_FOCUS_PRICING_CATEGORY_OTHER:
		return pricingCategoryOther
	case pbc.FocusPricingCategory_FOCUS_PRICING_CATEGORY_UNSPECIFIED:
		return ""
	default:
		return ""
	}
}

func growthTypeLabel(growth pbc.GrowthType) string {
	switch growth {
	case pbc.GrowthType_GROWTH_TYPE_NONE:
		return "none"
	case pbc.GrowthType_GROWTH_TYPE_LINEAR:
		return "linear"
	case pbc.GrowthType_GROWTH_TYPE_EXPONENTIAL:
		return "exponential"
	case pbc.GrowthType_GROWTH_TYPE_UNSPECIFIED:
		return ""
	default:
		return ""
	}
}

// resourceBatchError keeps a valid gRPC code as a status, so the engine can
// retry rate-limited resources together and retry an Unavailable resource
// alone. A code outside the gRPC range stays a plain error.
func resourceBatchError(resourceType string, resErr *pbc.ResourceError) error {
	msg := fmt.Sprintf("resource %s: %s (code %d)", resourceType, resErr.GetMessage(), resErr.GetCode())
	if code := resErr.GetCode(); code > int32(codes.OK) && code <= int32(codes.Unauthenticated) {
		return status.Error(codes.Code(code), msg)
	}
	return errors.New(msg)
}

// MapBatchActualResults maps a BatchCostResponse to a slice of BatchMappedResult for
// actual cost queries. Each ResourceCostResult is mapped to either an ActualCostResult
// (on success), an error (on ResourceError), or a skip (on ResourceTypeUnsupported).
func MapBatchActualResults(resp *pbc.BatchCostResponse) []BatchMappedResult {
	results := make([]BatchMappedResult, len(resp.GetResults()))
	for i, rcr := range resp.GetResults() {
		if resErr := rcr.GetError(); resErr != nil {
			if resErr.GetResourceTypeUnsupported() {
				results[i] = BatchMappedResult{Skip: true}
			} else {
				results[i] = BatchMappedResult{
					Err: resourceBatchError(rcr.GetResource().GetResourceType(), resErr),
				}
			}
			continue
		}

		costData := rcr.GetCostData()
		if costData == nil {
			results[i] = BatchMappedResult{}
			continue
		}

		actualData := costData.GetActualCost()
		if actualData == nil {
			results[i] = BatchMappedResult{}
			continue
		}

		pbcResults := actualData.GetResults()
		if len(pbcResults) == 0 {
			results[i] = BatchMappedResult{}
			continue
		}

		totalCost, breakdown := totalActualCost(pbcResults)
		currency := actualCostCurrency(pbcResults)

		result := &ActualCostResult{
			Currency:       currency,
			TotalCost:      totalCost,
			CostBreakdown:  breakdown,
			Sustainability: make(map[string]SustainabilityMetric),
			ExpiresAt:      earliestExpiresAt(pbcResults),
			Observations:   actualCostObservations(pbcResults),
			Provenance:     bestActualProvenance(pbcResults),
			Marked:         markedCosts(pbcResults),
		}

		aggregateImpactMetrics(result, pbcResults)
		results[i] = BatchMappedResult{ActualResult: result}
	}
	return results
}

// ResolveSKUAndRegion is the exported entry point for resolveSKUAndRegion,
// enabling cross-package access from the engine's batch cost path.
// See resolveSKUAndRegion for full behavior documentation.
func ResolveSKUAndRegion(
	ctx context.Context,
	provider, resourceType string,
	properties map[string]string,
) (string, string) {
	return resolveSKUAndRegion(ctx, provider, resourceType, properties)
}

// resolveSKUAndRegion extracts the SKU and region for a resource from its
// properties. Region resolution sources, in priority order (AWS):
//
//  1. Resource inputs: the region property, then availabilityZone.
//  2. The region segment of an ARN property.
//  3. ProviderRegionProperty: the region of the resource's Pulumi provider, or
//     the stack's region config from the preview when the provider gives none
//     (aws:region; for aws-native, aws-native:region, then aws:region only when
//     aws-native:region is absent, since a blank or secret native value is
//     rejected without falling back).
//  4. AWS_REGION, then AWS_DEFAULT_REGION environment variables.
func resolveSKUAndRegion(
	ctx context.Context,
	provider, resourceType string,
	properties map[string]string,
) (string, string) {
	cloud := resourcetype.NormalizeProvider(provider)
	sku := declaredSKU(provider, resourceType, properties)
	region := declaredRegion(cloud, properties)

	// Fallback to AWS environment variables for region if still empty
	// IMPORTANT: Only apply AWS-specific env vars to AWS resources to avoid
	// incorrect region assignment for Azure/GCP resources (SC-001 fix)
	if region == "" && cloud == awsProvider {
		if envReg := os.Getenv("AWS_REGION"); envReg != "" {
			region = envReg
		} else {
			envReg = os.Getenv("AWS_DEFAULT_REGION")
			if envReg != "" {
				region = envReg
			}
		}
	}

	// Debug log when SKU or region is still empty after all extraction attempts (#723).
	// Use logging.FromContext(ctx) to propagate the trace ID for distributed tracing.
	if sku == "" || region == "" {
		keys := make([]string, 0, len(properties))
		for k := range properties {
			keys = append(keys, k)
		}
		logger := logging.FromContext(ctx)
		logger.Debug().
			Ctx(ctx).
			Str("component", "adapter").
			Str("provider", provider).
			Str("resource_type", resourceType).
			Strs("property_keys", keys).
			Str("resolved_sku", sku).
			Str("resolved_region", region).
			Msg("resolveSKUAndRegion: empty SKU or region after all extraction attempts")
	}

	return sku, region
}

func declaredSKU(provider, resourceType string, properties map[string]string) string {
	switch resourcetype.NormalizeProvider(provider) {
	case awsProvider:
		sku := mapping.ExtractAWSSKU(properties)
		if sku == "" {
			// Fallback for RDS and other AWS resources not covered by ExtractAWSSKU
			sku = mapping.ExtractSKU(properties, "dbInstanceClass", "sku", "type", "tier")
		}
		if sku == "" {
			// Fallback to well-known SKU mappings for resources with fixed costs
			// (e.g., EKS clusters have $0.10/hr but no SKU property in state)
			sku = skus.ResolveSKU(provider, resourceType, properties)
		}
		return sku
	case "azure":
		return mapping.ExtractAzureSKU(properties)
	case "gcp":
		return mapping.ExtractGCPSKU(properties)
	default:
		return mapping.ExtractSKU(properties)
	}
}

// resolveActualCostIdentifiers extracts the cloud identifier, ARN, and tags from a resource's properties.
// resourceID is used as the fallback cloud identifier when no cloud ID is present in properties.
//
// Returns the resolved cloudID (or the original resourceID if none found), the ARN (or an empty string),
// and a map of tags (empty if no tags are present).
func resolveActualCostIdentifiers(
	resourceID string,
	properties map[string]any,
) (string, string, map[string]string) {
	cloudID := resourceID
	var arn string
	tags := make(map[string]string)

	if properties == nil {
		return cloudID, arn, tags
	}

	// Use cloud ID if available (e.g., "i-0abc123", "db-instance-primary")
	if s := firstNonEmptyProperty(properties, propCloudIDPulumi, propCloudIDTerraform); s != "" {
		cloudID = s
	}

	arn = ActualCostARN(properties)

	// Extract tags from properties (prefer tagsAll for AWS completeness)
	tags = ResourceTags(properties)

	return cloudID, arn, tags
}

// ActualCostARN returns the resource ARN from Pulumi or Terraform properties,
// or "" when there is none. Unary actual cost sends it as the request arn and
// an actual batch as the descriptor arn.
func ActualCostARN(properties map[string]any) string {
	return firstNonEmptyProperty(properties, propARNPulumi, propARNTerraform)
}

// firstNonEmptyProperty returns the first non-empty string value among
// properties[k] for keys in lookup order, or "" when none match.
func firstNonEmptyProperty(properties map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := properties[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

// firstNonEmptyValue returns the first non-empty string among m[k] for keys
// in lookup order, or "" when none match.
func firstNonEmptyValue(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if m[k] != "" {
			return m[k]
		}
	}
	return ""
}

// ResourceTags extracts a flat map[string]string of tags from resource properties.
// Pulumi secret values are left out.
// It checks "tagsAll" first (AWS complete tag set), then "tags".
func ResourceTags(properties map[string]any) map[string]string {
	tags := make(map[string]string)

	// Try tagsAll first (AWS-specific: includes default tags + resource tags)
	if tagMap := extractTagMap(properties, "tagsAll"); len(tagMap) > 0 {
		return tagMap
	}

	// Fallback to tags
	if tagMap := extractTagMap(properties, "tags"); len(tagMap) > 0 {
		return tagMap
	}

	return tags
}

// UserTags returns the resource's own tags input, without the provider
// defaults that tagsAll adds. Pulumi secret values are left out.
func UserTags(properties map[string]any) map[string]string {
	return extractTagMap(properties, "tags")
}

// extractTagMap returns the tags stored under key in properties, in either the
// map form or the aws-native list form (see history.TagMap). Pulumi secret
// values are left out; a missing key or unsupported value returns an empty map.
func extractTagMap(properties map[string]any, key string) map[string]string {
	return history.TagMap(properties[key])
}

// toStringMap converts a map[string]interface{} to a map[string]string.
// Values are converted with valueToString, mirroring the projected-cost path
// (engine.ConvertToProto / engine.ConvertValueToString), so a nested sku object
// like {name: Standard_D2s_v5, tier: Standard, capacity: 3} collapses to its
// name instead of becoming Go map text. Entries with nil values or Pulumi
// secrets are omitted from the returned map.
func toStringMap(m map[string]any) map[string]string {
	result := make(map[string]string, len(m))
	for k, v := range m {
		if v == nil || history.IsPulumiSecret(v) {
			continue
		}
		result[k] = valueToString(v)
	}
	return result
}

// valueToString converts an interface{} value to a string representation.
// It mirrors engine.ConvertValueToString (which internal/proto cannot import,
// as engine imports this package): nested maps collapse via the well-known
// "value", "id", and "name" keys, then a single-key map's value; single-element
// slices collapse to their element and multi-element slices join with commas.
//
//nolint:gocognit // Complexity is inherent to handling multiple types in a type switch
func valueToString(v any) string {
	switch val := v.(type) {
	case string:
		return val
	case float64:
		// Protobuf numbers are always float64
		if val == float64(int64(val)) {
			return strconv.FormatInt(int64(val), 10)
		}
		return strconv.FormatFloat(val, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(val)
	case map[string]any:
		// Try common nested patterns from protobuf Struct
		// Pattern 1: {"value": "..."} - common in Pulumi outputs
		if value, ok := val["value"]; ok {
			return valueToString(value)
		}
		// Pattern 2: {"id": "..."} - common for resource references
		if id, ok := val["id"]; ok {
			return valueToString(id)
		}
		// Pattern 3: {"name": "..."} - common for named resources
		if name, ok := val["name"]; ok {
			return valueToString(name)
		}
		// Pattern 4: Single key map - extract the value
		if len(val) == 1 {
			for _, innerVal := range val {
				return valueToString(innerVal)
			}
		}
		// Fallback: convert to string representation
		return fmt.Sprintf("%v", val)
	case []any:
		// For arrays, try to extract first element if single-element array
		if len(val) == 1 {
			return valueToString(val[0])
		}
		// For multi-element arrays, join as comma-separated
		if len(val) > 0 {
			parts := make([]string, len(val))
			for i, elem := range val {
				parts[i] = valueToString(elem)
			}
			return strings.Join(parts, ",")
		}
		return ""
	default:
		return fmt.Sprintf("%v", v)
	}
}

// enrichTagsWithSKUAndRegion injects pricing dimensions into the provided tags map so that
// plugins can validate and price actual cost requests. It resolves SKU and region from the
// given provider, resourceType, and properties, then also injects "provider" and
// "resource_type" since the GetActualCostRequest proto has no explicit fields for these
// (unlike GetProjectedCostRequest which carries them on ResourceDescriptor).
//
// Existing entries in tags are preserved and never overwritten. Values are only added when
// the resolved values are non-empty.
//
// Parameters:
//   - ctx: request context for logging and trace ID propagation.
//   - tags: map to be mutated with optional "sku", "region", "provider", and "resource_type" entries.
//   - provider: cloud provider identifier (e.g., "aws", "azure") used for resolution.
//   - resourceType: resource type token used to help determine SKU/region.
//   - properties: resource properties that are converted to strings and used for resolution.
func enrichTagsWithSKUAndRegion(
	ctx context.Context,
	tags map[string]string,
	provider, resourceType string,
	properties map[string]any,
) {
	stringProps := toStringMap(properties)
	sku, region := resolveSKUAndRegion(ctx, provider, resourceType, stringProps)
	if sku != "" {
		if _, exists := tags["sku"]; !exists {
			tags["sku"] = sku
		}
	}
	if region != "" {
		if _, exists := tags["region"]; !exists {
			tags["region"] = region
		}
	}
	// Inject provider and resource_type so plugins can validate and route
	// actual cost requests. The GetActualCostRequest proto only carries Tags
	// (no explicit Provider/ResourceType fields like GetProjectedCostRequest).
	if provider != "" {
		if _, exists := tags["provider"]; !exists {
			tags["provider"] = provider
		}
	}
	if resourceType != "" {
		if _, exists := tags["resource_type"]; !exists {
			tags["resource_type"] = resourceType
		}
	}
}

func (c *clientAdapter) GetProjectedCost(
	ctx context.Context,
	in *GetProjectedCostRequest,
	opts ...grpc.CallOption,
) (*GetProjectedCostResponse, error) {
	// Convert internal request to proto request
	var results []*CostResult
	var firstErr error

	for _, resource := range in.Resources {
		req := &pbc.GetProjectedCostRequest{
			Resource: PrepareProjectedDescriptor(
				ctx, resource.ID, resource.Provider, resource.Type, resource.Properties, resource.Attributes,
			),
			UsageProfile: in.UsageProfile,
		}

		resp, err := c.client.GetProjectedCost(ctx, req, opts...)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}

		results = append(results, mapProjectedProto(resp))
	}

	if len(results) == 0 && firstErr != nil {
		return &GetProjectedCostResponse{
			Results: results,
		}, fmt.Errorf(
			"projected cost query failed: %w",
			firstErr,
		)
	}
	return &GetProjectedCostResponse{Results: results}, nil
}

func (c *clientAdapter) GetActualCost(
	ctx context.Context,
	in *GetActualCostRequest,
	opts ...grpc.CallOption,
) (*GetActualCostResponse, error) {
	// Convert internal request to proto request
	var results []*ActualCostResult
	var firstErr error
	descriptor := actualCostDescriptor(ctx, in)

	for _, resourceID := range in.ResourceIDs {
		// Resolve cloud-specific identifiers from properties
		cloudID, arn, tags := resolveActualCostIdentifiers(resourceID, in.Properties)

		// Inject SKU and region into tags so plugins can price by instance type.
		// Note: This enrichment is also performed in GetActualCostWithErrors for the
		// pre-validated path. It is intentionally idempotent — direct callers of
		// clientAdapter.GetActualCost may not have pre-enriched tags.
		if in.Provider != "" {
			enrichTagsWithSKUAndRegion(ctx, tags, in.Provider, in.ResourceType, in.Properties)
		}

		req := &pbc.GetActualCostRequest{
			ResourceId: cloudID,
			Start:      timestamppb.New(time.Unix(in.StartTime, 0)),
			End:        timestamppb.New(time.Unix(in.EndTime, 0)),
			Tags:       tags,
			Arn:        arn,
			Resource:   descriptor,
		}

		resp, err := c.client.GetActualCost(ctx, req, opts...)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}

		// Skip when plugin returned no cost data for this resource
		if len(resp.GetResults()) == 0 {
			continue
		}

		totalCost, breakdown := totalActualCost(resp.GetResults())
		currency := actualCostCurrency(resp.GetResults())

		result := &ActualCostResult{
			Currency:       currency,
			TotalCost:      totalCost,
			CostBreakdown:  breakdown,
			Sustainability: make(map[string]SustainabilityMetric),
			Observations:   actualCostObservations(resp.GetResults()),
			Provenance:     bestActualProvenance(resp.GetResults()),
			Marked:         markedCosts(resp.GetResults()),
		}

		result.ExpiresAt = earliestExpiresAt(resp.GetResults())

		// Aggregate impact metrics (summing values for same kind across results)
		aggregateImpactMetrics(result, resp.GetResults())
		results = append(results, result)
	}

	if len(results) == 0 && firstErr != nil {
		return &GetActualCostResponse{
			Results: results,
		}, fmt.Errorf(
			"actual cost query failed: %w",
			firstErr,
		)
	}
	return &GetActualCostResponse{Results: results}, nil
}

// earliestExpiresAt returns the earliest non-nil expires_at timestamp from a
// batch of actual cost results. Returns nil when no result has an expires_at set.
func earliestExpiresAt(pbcResults []*pbc.ActualCostResult) *time.Time {
	var earliest *time.Time
	for _, r := range pbcResults {
		if ts := r.GetExpiresAt(); ts != nil {
			t := ts.AsTime()
			if earliest == nil || t.Before(*earliest) {
				earliest = &t
			}
		}
	}
	return earliest
}

func totalActualCost(pbcResults []*pbc.ActualCostResult) (float64, map[string]float64) {
	totalCost := 0.0
	breakdown := make(map[string]float64)
	for _, result := range pbcResults {
		totalCost += result.GetCost()
		if result.GetSource() != "" {
			breakdown[result.GetSource()] += result.GetCost()
		}
	}
	return totalCost, breakdown
}

// actualCostObservations keeps each plugin bucket that has a timestamp and fits
// one UTC day. Buckets with no timestamp, or that span several days, stay in the
// summed total and do not become days.
func actualCostObservations(pbcResults []*pbc.ActualCostResult) []ActualCostPoint {
	points := make([]ActualCostPoint, 0, len(pbcResults))
	for _, result := range pbcResults {
		if !isDayBucket(result) {
			continue
		}
		points = append(points, ActualCostPoint{
			Timestamp:     result.GetTimestamp().AsTime().UTC(),
			Cost:          result.GetCost(),
			Currency:      pointCurrency(result),
			Provenance:    pluginsdk.ActualCostProvenance(result),
			Source:        result.GetSource(),
			CommitmentIDs: bucketCommitmentIDs(result.GetFocusRecord()),
		})
	}
	if len(points) == 0 {
		return nil
	}
	return points
}

func isDayBucket(result *pbc.ActualCostResult) bool {
	return result.GetTimestamp() != nil && fitsOneUTCDay(result.GetFocusRecord()) &&
		stampedOnPeriodDay(result.GetTimestamp().AsTime().UTC(), result.GetFocusRecord())
}

// pointCurrency is the bucket's own billing or pricing currency. A bucket that
// names none is USD: another bucket's currency says nothing about it.
// fitsOneUTCDay reports whether a bucket's stated charge period lies inside one
// UTC day. The plugin contract lets a timestamp be a bucket start, so a bucket
// that says it covers several days (or straddles midnight) is not a daily
// amount and must not be stored as one. A bucket that states no charge period
// is taken as the day of its timestamp.
func fitsOneUTCDay(focus *pbc.FocusCostRecord) bool {
	if focus == nil || focus.GetChargePeriodStart() == nil || focus.GetChargePeriodEnd() == nil {
		return true
	}
	start := focus.GetChargePeriodStart().AsTime().UTC()
	end := focus.GetChargePeriodEnd().AsTime().UTC()
	switch {
	case end.Before(start):
		return false
	case end.Equal(start):
		return true
	}
	last := end.Add(-time.Nanosecond)
	return start.Year() == last.Year() && start.YearDay() == last.YearDay()
}

// stampedOnPeriodDay reports whether a bucket's timestamp lies on the UTC day
// its charge period starts. A timestamp on another day would put the amount on
// the wrong day. A bucket that states no period is taken as stamped correctly.
func stampedOnPeriodDay(timestamp time.Time, focus *pbc.FocusCostRecord) bool {
	if focus.GetChargePeriodStart() == nil {
		return true
	}
	start := focus.GetChargePeriodStart().AsTime().UTC()
	return start.Year() == timestamp.Year() && start.YearDay() == timestamp.YearDay()
}

func pointCurrency(result *pbc.ActualCostResult) string {
	focus := result.GetFocusRecord()
	if focus != nil {
		if currency := strings.TrimSpace(focus.GetBillingCurrency()); currency != "" {
			return currency
		}
		if currency := strings.TrimSpace(focus.GetPricingCurrency()); currency != "" {
			return currency
		}
	}
	return defaultCurrency
}

func actualCostCurrency(pbcResults []*pbc.ActualCostResult) string {
	var pricingCandidate string
	for _, result := range pbcResults {
		focusRecord := result.GetFocusRecord()
		if focusRecord == nil {
			continue
		}
		if c := focusRecord.GetBillingCurrency(); c != "" {
			return c
		}
		if pricingCandidate == "" {
			if c := focusRecord.GetPricingCurrency(); c != "" {
				pricingCandidate = c
			}
		}
	}
	if pricingCandidate != "" {
		return pricingCandidate
	}
	return defaultCurrency
}

// aggregateImpactMetrics sums impact metric values by kind across all actual cost results
// into the sustainability map on the given ActualCostResult.
func aggregateImpactMetrics(result *ActualCostResult, pbcResults []*pbc.ActualCostResult) {
	for _, pbcResult := range pbcResults {
		for _, metric := range pbcResult.GetImpactMetrics() {
			var key string
			switch metric.GetKind() {
			case pbc.MetricKind_METRIC_KIND_CARBON_FOOTPRINT:
				key = metricKeyCarbonFootprint
			case pbc.MetricKind_METRIC_KIND_ENERGY_CONSUMPTION:
				key = metricKeyEnergyConsumption
			case pbc.MetricKind_METRIC_KIND_WATER_USAGE:
				key = metricKeyWaterUsage
			case pbc.MetricKind_METRIC_KIND_UNSPECIFIED:
				key = metricKeyUnspecified
			default:
				key = strings.ToLower(metric.GetKind().String())
			}

			m := result.Sustainability[key]
			m.Value += metric.GetValue()
			m.Unit = metric.GetUnit()
			result.Sustainability[key] = m
		}
	}
}

// BuildEstimateCostRequest constructs a pbc.EstimateCostRequest proto message.
// Called twice per estimation: once for baseline properties, once for modified.
func BuildEstimateCostRequest(
	resourceType string,
	properties map[string]any,
) (*pbc.EstimateCostRequest, error) {
	if resourceType == "" {
		return nil, errors.New("resource type must not be empty")
	}

	if properties == nil {
		properties = map[string]any{}
	}
	attrs, err := structpb.NewStruct(properties)
	if err != nil {
		return nil, fmt.Errorf("failed to convert properties to proto struct: %w", err)
	}

	return &pbc.EstimateCostRequest{
		ResourceType: resourceType,
		Attributes:   attrs,
	}, nil
}

func priorityName(p pbc.RecommendationPriority) string {
	if p == pbc.RecommendationPriority_RECOMMENDATION_PRIORITY_UNSPECIFIED {
		return ""
	}
	return p.String()
}

func metricKindName(k pbc.MetricKind) string {
	if k == pbc.MetricKind_METRIC_KIND_UNSPECIFIED {
		return ""
	}
	return k.String()
}

func costProvenanceName(p pbc.CostProvenance) string {
	if p == pbc.CostProvenance_COST_PROVENANCE_UNSPECIFIED {
		return ""
	}
	return p.String()
}

func convertImpactMetrics(metrics []*pbc.ImpactMetric) []ImpactMetric {
	if len(metrics) == 0 {
		return nil
	}
	out := make([]ImpactMetric, 0, len(metrics))
	for _, m := range metrics {
		if m == nil {
			continue
		}
		val := m.GetValue()
		if math.IsNaN(val) || math.IsInf(val, 0) || val < 0 {
			continue
		}
		out = append(out, ImpactMetric{
			Kind:       metricKindName(m.GetKind()),
			Value:      val,
			Unit:       m.GetUnit(),
			Provenance: costProvenanceName(m.GetProvenance()),
		})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func convertRecommendationUtilization(util *pbc.ResourceUtilization) *RecommendationUtilization {
	if util == nil {
		return nil
	}
	return &RecommendationUtilization{
		CPUPercent:     util.GetCpuPercent(),
		MemoryPercent:  util.GetMemoryPercent(),
		StoragePercent: util.GetStoragePercent(),
		NetworkInMbps:  util.GetNetworkInMbps(),
		NetworkOutMbps: util.GetNetworkOutMbps(),
		CustomMetrics:  util.GetCustomMetrics(),
	}
}

func convertRecommendationResource(info *pbc.ResourceRecommendationInfo) *RecommendationResource {
	res := &RecommendationResource{
		Name:         info.GetName(),
		Provider:     info.GetProvider(),
		ResourceType: info.GetResourceType(),
		Region:       info.GetRegion(),
		SKU:          info.GetSku(),
		Tags:         info.GetTags(),
	}
	res.Utilization = convertRecommendationUtilization(info.GetUtilization())
	res.SupportLifecycle = support.FromProto(info.GetSupportLifecycle())
	if counts, err := support.VulnerabilitiesFromProto(info.GetVulnerabilities()); err == nil {
		res.Vulnerabilities = counts
	}
	return res
}

// reasonName returns the proto RecommendationReason enum name, or "" when unspecified.
func reasonName(r pbc.RecommendationReason) string {
	if r == pbc.RecommendationReason_RECOMMENDATION_REASON_UNSPECIFIED {
		return ""
	}
	return r.String()
}

// reasonNames maps reason enums to their names, dropping unspecified entries.
func reasonNames(rs []pbc.RecommendationReason) []string {
	var out []string
	for _, r := range rs {
		if name := reasonName(r); name != "" {
			out = append(out, name)
		}
	}
	return out
}

func convertKubernetesResources(res *pbc.KubernetesResources) *KubernetesResourceValues {
	if res == nil {
		return nil
	}
	return &KubernetesResourceValues{CPU: res.GetCpu(), Memory: res.GetMemory()}
}

// convertRecommendationActionDetail maps the proto action_detail oneof to the internal
// representation. It returns nil when the recommendation carries no action detail.
func convertRecommendationActionDetail(rec *pbc.Recommendation) *RecommendationActionDetail {
	switch d := rec.GetActionDetail().(type) {
	case *pbc.Recommendation_Rightsize:
		return &RecommendationActionDetail{Rightsize: &RightsizeActionDetail{
			CurrentSKU:              d.Rightsize.GetCurrentSku(),
			RecommendedSKU:          d.Rightsize.GetRecommendedSku(),
			CurrentInstanceType:     d.Rightsize.GetCurrentInstanceType(),
			RecommendedInstanceType: d.Rightsize.GetRecommendedInstanceType(),
			ProjectedUtilization:    convertRecommendationUtilization(d.Rightsize.GetProjectedUtilization()),
		}}
	case *pbc.Recommendation_Terminate:
		return &RecommendationActionDetail{Terminate: &TerminateActionDetail{
			TerminationReason: d.Terminate.GetTerminationReason(),
			IdleDays:          d.Terminate.GetIdleDays(),
		}}
	case *pbc.Recommendation_Commitment:
		return &RecommendationActionDetail{Commitment: &CommitmentActionDetail{
			CommitmentType:      d.Commitment.GetCommitmentType(),
			Term:                d.Commitment.GetTerm(),
			PaymentOption:       d.Commitment.GetPaymentOption(),
			RecommendedQuantity: d.Commitment.GetRecommendedQuantity(),
			Scope:               d.Commitment.GetScope(),
		}}
	case *pbc.Recommendation_Kubernetes:
		return &RecommendationActionDetail{Kubernetes: &KubernetesActionDetail{
			ClusterID:           d.Kubernetes.GetClusterId(),
			Namespace:           d.Kubernetes.GetNamespace(),
			ControllerKind:      d.Kubernetes.GetControllerKind(),
			ControllerName:      d.Kubernetes.GetControllerName(),
			ContainerName:       d.Kubernetes.GetContainerName(),
			CurrentRequests:     convertKubernetesResources(d.Kubernetes.GetCurrentRequests()),
			RecommendedRequests: convertKubernetesResources(d.Kubernetes.GetRecommendedRequests()),
			CurrentLimits:       convertKubernetesResources(d.Kubernetes.GetCurrentLimits()),
			RecommendedLimits:   convertKubernetesResources(d.Kubernetes.GetRecommendedLimits()),
			Algorithm:           d.Kubernetes.GetAlgorithm(),
		}}
	case *pbc.Recommendation_Modify:
		return &RecommendationActionDetail{Modify: &ModifyActionDetail{
			ModificationType:  d.Modify.GetModificationType(),
			CurrentConfig:     d.Modify.GetCurrentConfig(),
			RecommendedConfig: d.Modify.GetRecommendedConfig(),
		}}
	case *pbc.Recommendation_Anomaly:
		return &RecommendationActionDetail{Anomaly: convertAnomalyAction(d.Anomaly)}
	default:
		return nil
	}
}

// convertAnomalyAction copies the vendor's anomaly detail, keeping which
// optional values were sent.
func convertAnomalyAction(a *pbc.AnomalyAction) *AnomalyActionDetail {
	return &AnomalyActionDetail{
		WindowStart:     optionalTime(a.GetWindowStart()),
		WindowEnd:       optionalTime(a.GetWindowEnd()),
		DetectedAt:      optionalTime(a.GetDetectedAt()),
		ExpectedCost:    a.ExpectedCost,
		ObservedCost:    a.ObservedCost,
		Deviation:       a.Deviation,
		DeviationUnit:   a.GetDeviationUnit(),
		DetectionMethod: a.GetDetectionMethod(),
		AnomalyType:     a.GetAnomalyType(),
		Metric:          a.GetMetric(),
		Dimensions:      a.GetDimensions(),
	}
}

// optionalTime returns the timestamp as a UTC time, or nil when it is unset.
func optionalTime(ts *timestamppb.Timestamp) *time.Time {
	if ts == nil {
		return nil
	}
	t := ts.AsTime().UTC()
	return &t
}

func (c *clientAdapter) GetRecommendations(
	ctx context.Context,
	in *GetRecommendationsRequest,
	opts ...grpc.CallOption,
) (*GetRecommendationsResponse, error) {
	// Convert internal request to proto request
	req := &pbc.GetRecommendationsRequest{
		ProjectionPeriod:          in.ProjectionPeriod,
		PageSize:                  in.PageSize,
		PageToken:                 in.PageToken,
		ExcludedRecommendationIds: in.ExcludedRecommendationIDs,
		IncludeDismissed:          in.IncludeDismissed,
		UsageProfile:              in.UsageProfile,
	}

	// Convert target resources if provided
	for _, resource := range in.TargetResources {
		tags := knownTags(resource.Properties)
		sku, region := resolveSKUAndRegion(ctx, resource.Provider, resource.Type, tags)
		req.TargetResources = append(req.TargetResources, &pbc.ResourceDescriptor{
			Id:           resource.ID,
			Provider:     resource.Provider,
			ResourceType: resource.Type,
			Sku:          sku,
			Region:       region,
			Tags:         tags,
			Attributes:   resource.Attributes,
		})
	}

	resp, err := c.client.GetRecommendations(ctx, req, opts...)
	if err != nil {
		return nil, err
	}

	// Convert proto recommendations to internal format
	var recommendations []*Recommendation
	for _, rec := range resp.GetRecommendations() {
		protoRec := &Recommendation{
			ID:               rec.GetId(),
			Category:         rec.GetCategory().String(),
			ActionType:       rec.GetActionType().String(),
			Description:      rec.GetDescription(),
			Source:           rec.GetSource(),
			Metadata:         rec.GetMetadata(),
			Reasoning:        rec.GetReasoning(),
			Priority:         priorityName(rec.GetPriority()),
			PrimaryReason:    reasonName(rec.GetPrimaryReason()),
			SecondaryReasons: reasonNames(rec.GetSecondaryReasons()),
			ActionDetail:     convertRecommendationActionDetail(rec),

			PricingCategory:      PricingCategoryLabel(rec.GetPricingCategory()),
			SpotInterruptionRisk: SpotRisk(rec.GetPricingCategory(), rec.GetSpotInterruptionRiskScore()),
		}

		if rec.ConfidenceScore != nil {
			score := rec.GetConfidenceScore()
			protoRec.ConfidenceScore = &score
		}
		if rec.GetCreatedAt() != nil {
			createdAt := rec.GetCreatedAt().AsTime()
			protoRec.CreatedAt = &createdAt
		}

		if info := rec.GetResource(); info != nil {
			protoRec.ResourceID = info.GetId()
			protoRec.Resource = convertRecommendationResource(info)
		}

		// Convert impact if available
		if rec.GetImpact() != nil {
			protoRec.Impact = &RecommendationImpact{
				EstimatedSavings:       rec.GetImpact().GetEstimatedSavings(),
				Currency:               rec.GetImpact().GetCurrency(),
				CurrentCost:            rec.GetImpact().GetCurrentCost(),
				ProjectedCost:          rec.GetImpact().GetProjectedCost(),
				SavingsPercentage:      rec.GetImpact().GetSavingsPercentage(),
				ProjectionPeriod:       rec.GetImpact().GetProjectionPeriod(),
				CurrentImpactMetrics:   convertImpactMetrics(rec.GetImpact().GetCurrentImpactMetrics()),
				ProjectedImpactMetrics: convertImpactMetrics(rec.GetImpact().GetProjectedImpactMetrics()),
			}
			if rec.GetImpact().ImplementationCost != nil {
				cost := rec.GetImpact().GetImplementationCost()
				protoRec.Impact.ImplementationCost = &cost
			}
			if rec.GetImpact().MigrationEffortHours != nil {
				hours := rec.GetImpact().GetMigrationEffortHours()
				protoRec.Impact.MigrationEffortHours = &hours
			}
		}

		recommendations = append(recommendations, protoRec)
	}

	return &GetRecommendationsResponse{
		Recommendations: recommendations,
		NextPageToken:   resp.GetNextPageToken(),
	}, nil
}
