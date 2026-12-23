package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"strconv"
	"time"

	"github.com/rshade/finfocus/internal/support"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

// combinedDeltaProperty is the sentinel name used for multi-property deltas
// where per-property attribution is not possible.
const combinedDeltaProperty = "combined"

var (
	// errNilEstimateResponse indicates a plugin returned a nil EstimateCostResponse.
	errNilEstimateResponse = errors.New("plugin returned nil EstimateCost response")

	// errNegativeEstimateCost indicates a plugin returned a negative CostMonthly value.
	errNegativeEstimateCost = errors.New("plugin returned negative EstimateCost cost")

	// errNonFiniteEstimateCost indicates a plugin returned NaN or Inf for CostMonthly.
	errNonFiniteEstimateCost = errors.New("plugin returned non-finite EstimateCost cost (NaN or Inf)")

	// errEmptyEstimateCurrency indicates a plugin returned an empty currency string.
	errEmptyEstimateCurrency = errors.New("plugin returned empty currency in EstimateCost response")

	// errCurrencyMismatch indicates baseline and modified responses have different currencies.
	errCurrencyMismatch = errors.New("currency mismatch between baseline and modified EstimateCost responses")
)

// EstimateCost performs what-if cost analysis with property overrides.
//
// It first attempts to use the EstimateCost RPC if the plugin implements it.
// If no plugin answers it (the RPC is unimplemented, or the plugin rejected the
// request), it falls back to calling GetProjectedCost twice: once with original
// properties (baseline) and once with overrides applied (modified).
// EstimateResult.FallbackReason records why the fallback ran.
//
// Parameters:
//   - ctx: Context for cancellation and tracing
//   - request: The estimate request containing resource and property overrides
//
// Returns:
//   - *EstimateResult: The estimation result with baseline, modified costs, and deltas
//   - error: Any error encountered during estimation
//
// The method logs at appropriate levels:
//   - DEBUG: Entry/exit, fallback decisions
//   - INFO: Successful estimations
//   - WARN: Fallback usage
//   - ERROR: Failed estimations
func (e *Engine) EstimateCost(
	ctx context.Context,
	request *EstimateRequest,
) (*EstimateResult, error) {
	return e.estimateCost(ctx, request, false)
}

// EstimateBaseline estimates unchanged properties through the same RPC and fallback
// path as EstimateCost. The public EstimateCost override requirement is preserved.
func (e *Engine) EstimateBaseline(
	ctx context.Context, resource *ResourceDescriptor, pricingMode string,
) (*EstimateResult, error) {
	return e.estimateCost(ctx, &EstimateRequest{Resource: resource, PricingMode: pricingMode}, true)
}

//nolint:gocognit,funlen // Preserves the existing ordered RPC/fallback behavior for unselected requests.
func (e *Engine) estimateCost(
	ctx context.Context,
	request *EstimateRequest,
	baselineOnly bool,
) (*EstimateResult, error) {
	log := logging.FromContext(ctx)
	start := time.Now()

	// Validate request and resource are not nil to prevent nil pointer panic
	if request == nil {
		return nil, errors.New("estimate request cannot be nil")
	}
	if request.Resource == nil {
		return nil, errors.New("estimate request resource cannot be nil")
	}

	log.Debug().
		Ctx(ctx).
		Str("component", "engine").
		Str("operation", "estimate_cost").
		Str("resource_type", request.Resource.Type).
		Str("resource_id", request.Resource.ID).
		Int("override_count", len(request.PropertyOverrides)).
		Msg("starting cost estimation")

	// Validate the properties sent to plugins. Opaque secrets and internal
	// metadata are redacted from requests and must not block cost estimation.
	validationResource := *request.Resource
	validationResource.Properties = RedactedProperties(ctx, request.Resource.Properties)
	if err := validationResource.Validate(); err != nil {
		return nil, err
	}

	// Validate that at least one property override is provided
	if !baselineOnly && len(request.PropertyOverrides) == 0 {
		return nil, errors.New("property overrides are required for cost estimation")
	}

	if request.PricingMode != "" {
		return e.estimateSelectedProvider(ctx, request)
	}

	// Try EstimateCost RPC on available plugins
	fallbackReason := noPluginFallbackReason
	for _, client := range e.clients {
		log.Debug().
			Ctx(ctx).
			Str("component", "engine").
			Str("plugin", client.Name).
			Msg("attempting EstimateCost RPC")

		result, err := e.tryEstimateCostRPC(ctx, client, request)

		if err != nil {
			// Check if the error is Unimplemented - if so, try fallback
			if st, ok := status.FromError(err); ok && st.Code() == codes.Unimplemented {
				log.Info().
					Ctx(ctx).
					Str("component", "engine").
					Str("plugin", client.Name).
					Msg("EstimateCost RPC not implemented, using fallback")
				fallbackReason = keepRejection(fallbackReason, unimplementedFallbackReason)
				continue
			}

			// Check for context cancellation - respect user interruption
			if errors.Is(err, context.Canceled) {
				log.Debug().
					Ctx(ctx).
					Str("component", "engine").
					Msg("estimation canceled by user")
				return nil, context.Canceled
			}

			// Check for context timeout specifically for better diagnostics
			if errors.Is(err, context.DeadlineExceeded) {
				log.Warn().
					Ctx(ctx).
					Str("component", "engine").
					Str("plugin", client.Name).
					Dur("timeout", perResourceTimeout).
					Msg("EstimateCost RPC timed out, trying next plugin")
				fallbackReason = keepRejection(fallbackReason, estimateRejection(client.Name, err))
				continue
			}

			// Other errors - log and try next plugin
			log.Debug().
				Ctx(ctx).
				Str("component", "engine").
				Str("plugin", client.Name).
				Err(err).
				Msg("EstimateCost RPC failed, trying next plugin")
			fallbackReason = keepRejection(fallbackReason, estimateRejection(client.Name, err))
			continue
		}

		if result != nil {
			log.Info().
				Ctx(ctx).
				Str("component", "engine").
				Str("operation", "estimate_cost").
				Str("plugin", client.Name).
				Float64("total_change", result.TotalChange).
				Int64("duration_ms", time.Since(start).Milliseconds()).
				Msg("cost estimation complete via RPC")
			return result, nil
		}
	}

	// Fallback: Use GetProjectedCost twice (baseline + modified)
	log.Info().
		Ctx(ctx).
		Str("component", "engine").
		Msg("using fallback strategy: double GetProjectedCost")

	result, err := e.estimateCostFallback(ctx, request)
	if err != nil {
		log.Error().
			Ctx(ctx).
			Str("component", "engine").
			Err(err).
			Msg("fallback cost estimation failed")
		return nil, err
	}
	result.FallbackReason = fallbackReason

	log.Info().
		Ctx(ctx).
		Str("component", "engine").
		Str("operation", "estimate_cost").
		Float64("total_change", result.TotalChange).
		Bool("used_fallback", true).
		Int64("duration_ms", time.Since(start).Milliseconds()).
		Msg("cost estimation complete via fallback")

	return result, nil
}

// validateEstimateResponse checks that a plugin's EstimateCostResponse is usable.
func validateEstimateResponse(resp *pbc.EstimateCostResponse) error {
	if resp == nil {
		return errNilEstimateResponse
	}
	cost := resp.GetCostMonthly()
	if math.IsNaN(cost) || math.IsInf(cost, 0) {
		return errNonFiniteEstimateCost
	}
	if cost < 0 {
		return errNegativeEstimateCost
	}
	if resp.GetCurrency() == "" {
		return errEmptyEstimateCurrency
	}
	return nil
}

// tryEstimateCostRPC attempts to call the EstimateCost RPC on a plugin.
// It calls the RPC twice: once with original properties (baseline) and once
// with overrides applied (modified), then computes deltas.
func (e *Engine) tryEstimateCostRPC(
	ctx context.Context,
	client *pluginhost.Client,
	request *EstimateRequest,
) (*EstimateResult, error) {
	log := logging.FromContext(ctx)
	resourceType := request.Resource.Type

	baselineReq, err := proto.BuildEstimateCostRequest(
		resourceType,
		RedactedProperties(ctx, request.Resource.Properties),
	)
	if err != nil {
		return nil, fmt.Errorf("build baseline request: %w", err)
	}

	baselineCtx, baselineCancel := context.WithTimeout(ctx, perResourceTimeout)
	baselineResp, err := client.API.EstimateCost(baselineCtx, baselineReq)
	baselineCancel()
	if err != nil {
		return nil, err
	}

	if err = validateEstimateResponse(baselineResp); err != nil {
		log.Warn().
			Ctx(ctx).
			Str("component", "engine").
			Str("plugin", client.Name).
			Err(err).
			Msg("invalid baseline response")
		return nil, err
	}

	modifiedProps := mergePropertiesWithOverrides(request.Resource.Properties, request.PropertyOverrides)

	modifiedReq, err := proto.BuildEstimateCostRequest(resourceType, RedactedProperties(ctx, modifiedProps))
	if err != nil {
		return nil, fmt.Errorf("build modified request: %w", err)
	}

	modifiedCtx, modifiedCancel := context.WithTimeout(ctx, perResourceTimeout)
	modifiedResp, err := client.API.EstimateCost(modifiedCtx, modifiedReq)
	modifiedCancel()
	if err != nil {
		return nil, err
	}

	if err = validateEstimateResponse(modifiedResp); err != nil {
		log.Warn().
			Ctx(ctx).
			Str("component", "engine").
			Str("plugin", client.Name).
			Err(err).
			Msg("invalid modified response")
		return nil, err
	}

	// Guard against cross-currency delta computation
	if baselineResp.GetCurrency() != modifiedResp.GetCurrency() {
		log.Warn().
			Ctx(ctx).
			Str("component", "engine").
			Str("plugin", client.Name).
			Str("baseline_currency", baselineResp.GetCurrency()).
			Str("modified_currency", modifiedResp.GetCurrency()).
			Msg("currency mismatch between baseline and modified responses")
		return nil, errCurrencyMismatch
	}

	baseline := estimateResponseToCostResult(baselineResp, request.Resource)
	modified := estimateResponseToCostResult(modifiedResp, request.Resource)
	if err = e.enrichEstimateSources(ctx, *request.Resource, modifiedProps, baseline, modified); err != nil {
		return nil, err
	}
	totalChange := modified.Monthly - baseline.Monthly

	return &EstimateResult{
		Resource:          request.Resource,
		Baseline:          baseline,
		Modified:          modified,
		TotalChange:       totalChange,
		Deltas:            buildCostDeltas(request.PropertyOverrides, request.Resource.Properties, totalChange),
		UsedFallback:      false,
		SupportTransition: compareSupportTransition(baseline, modified, request, totalChange),
	}, nil
}

// enrichEstimateSources fills both sides of an estimate from the source
// plugins, as GetProjectedCost does for the prices it returns. A context that
// ends during the lookup is an error, not an estimate without its support data.
func (e *Engine) enrichEstimateSources(
	ctx context.Context, resource ResourceDescriptor, modifiedProps map[string]any, baseline, modified *CostResult,
) error {
	changed := resource
	changed.Properties = modifiedProps
	sides := []CostResult{*baseline, *modified}
	e.enrichProjectedSources(ctx, []ResourceDescriptor{resource, changed}, sides)
	*baseline, *modified = sides[0], sides[1]
	return ctx.Err()
}

// compareSupportTransition returns a lifecycle transition when both baseline
// and modified carry support lifecycle data that differs. The price difference
// goes with it only when both sides have a price and one property changed: with
// more, it also holds the price of the others.
func compareSupportTransition(
	baseline, modified *CostResult, request *EstimateRequest, totalChange float64,
) *support.Transition {
	if baseline == nil || modified == nil {
		return nil
	}
	var attributable *float64
	priced := baseline.Error == nil && modified.Error == nil
	if priced && changedPropertyCount(request) == 1 {
		attributable = &totalChange
	}
	return support.Compare(baseline.SupportLifecycle, modified.SupportLifecycle, time.Now(),
		cmp.Or(baseline.Currency, modified.Currency), attributable)
}

// changedPropertyCount counts the overrides that differ from the resource's
// current value. A caller may repeat a value it leaves alone.
func changedPropertyCount(request *EstimateRequest) int {
	changed := 0
	for key, value := range request.PropertyOverrides {
		current := request.Resource.Properties[key]
		if !reflect.DeepEqual(coerceOverrideValue(value, current), current) {
			changed++
		}
	}
	return changed
}

// estimateResponseToCostResult converts a pbc.EstimateCostResponse to an engine CostResult.
func estimateResponseToCostResult(resp *pbc.EstimateCostResponse, resource *ResourceDescriptor) *CostResult {
	currency := resp.GetCurrency()
	if currency == "" {
		currency = defaultCurrency
	}

	monthly := resp.GetCostMonthly()
	hourly := monthly / hoursPerMonth

	result := &CostResult{
		ResourceType:     resource.Type,
		ResourceID:       resource.ID,
		Currency:         currency,
		Monthly:          monthly,
		SupportLifecycle: support.FromProto(resp.GetSupportLifecycle()),
		Hourly:           hourly,

		PricingCategory:      PricingCategory(proto.PricingCategoryLabel(resp.GetPricingCategory())),
		SpotInterruptionRisk: proto.SpotRisk(resp.GetPricingCategory(), resp.GetSpotInterruptionRiskScore()),
	}
	result.applyOnDemandEquivalent(
		proto.OnDemandEquivalent(resp.GetPricingCategory(), resp.OnDemandEquivalentMonthlyCost))

	result.Breakdown = proto.ReportedBreakdown(resp.GetCostBreakdown())
	result.BreakdownReported = result.Breakdown != nil

	if ts := resp.GetExpiresAt(); ts.IsValid() {
		expiresAt := ts.AsTime()
		result.ExpiresAt = &expiresAt
	}

	return result
}

// withoutUnsendableProperties returns a copy of resource without the
// credential-like keys and Pulumi secrets that ConvertToProto never sends, so
// GetProjectedCost validates only what reaches a plugin. The plugin request
// is unchanged by the filtering.
func withoutUnsendableProperties(resource ResourceDescriptor) ResourceDescriptor {
	if len(resource.Properties) == 0 {
		return resource
	}
	resource.Properties, _ = withoutCredentials(resource.Properties).(map[string]any)
	return resource
}

// estimateCostFallback calculates cost estimation using two GetProjectedCost calls.
// When multiple properties are overridden simultaneously, it reports a single
// "combined" delta since per-property attribution is not possible via this path.
func (e *Engine) estimateCostFallback(
	ctx context.Context,
	request *EstimateRequest,
) (*EstimateResult, error) {
	log := logging.FromContext(ctx)

	baselineResources := []ResourceDescriptor{withoutUnsendableProperties(*request.Resource)}
	baselineResults, err := e.GetProjectedCost(ctx, baselineResources)
	if err != nil {
		return nil, err
	}

	var baseline *CostResult
	if len(baselineResults) > 0 {
		baseline = &baselineResults[0]
	} else {
		baseline = &CostResult{
			ResourceType: request.Resource.Type,
			ResourceID:   request.Resource.ID,
			Currency:     defaultCurrency,
			Monthly:      0,
			Hourly:       0,
			Notes:        "No baseline cost data available",
		}
	}

	modifiedResource := *request.Resource
	modifiedResource.Properties = mergePropertiesWithOverrides(request.Resource.Properties, request.PropertyOverrides)
	modifiedResource = withoutUnsendableProperties(modifiedResource)

	if validateErr := modifiedResource.Validate(); validateErr != nil {
		return nil, fmt.Errorf("modified resource validation failed: %w", validateErr)
	}

	modifiedResources := []ResourceDescriptor{modifiedResource}
	modifiedResults, err := e.GetProjectedCost(ctx, modifiedResources)
	if err != nil {
		return nil, err
	}

	var modified *CostResult
	if len(modifiedResults) > 0 {
		modified = &modifiedResults[0]
	} else {
		modified = &CostResult{
			ResourceType: request.Resource.Type,
			ResourceID:   request.Resource.ID,
			Currency:     defaultCurrency,
			Monthly:      0,
			Hourly:       0,
			Notes:        "No modified cost data available",
		}
	}

	totalChange := modified.Monthly - baseline.Monthly

	log.Debug().
		Ctx(ctx).
		Str("component", "engine").
		Float64("baseline_monthly", baseline.Monthly).
		Float64("modified_monthly", modified.Monthly).
		Float64("total_change", totalChange).
		Msg("fallback estimation calculated")

	return &EstimateResult{
		Resource:          request.Resource,
		Baseline:          baseline,
		Modified:          modified,
		TotalChange:       totalChange,
		Deltas:            buildCostDeltas(request.PropertyOverrides, request.Resource.Properties, totalChange),
		UsedFallback:      true,
		SupportTransition: compareSupportTransition(baseline, modified, request, totalChange),
	}, nil
}

// coerceOverrideValue attempts to convert an override string to match the type
// of the original property value. If the original is nil or the parse fails,
// the raw string is returned unchanged.
func coerceOverrideValue(override string, original any) any {
	if original == nil {
		return override
	}

	switch original.(type) {
	case float64:
		if v, err := strconv.ParseFloat(override, 64); err == nil {
			return v
		}
	case int:
		if v, err := strconv.Atoi(override); err == nil {
			return v
		}
	case int64:
		if v, err := strconv.ParseInt(override, 10, 64); err == nil {
			return v
		}
	case bool:
		if v, err := strconv.ParseBool(override); err == nil {
			return v
		}
	}

	return override
}

// mergePropertiesWithOverrides creates a shallow copy of properties with
// overrides applied. Override values are coerced to match the original
// property's type when possible (float64, int, int64, bool). New keys
// that do not exist in properties remain as strings. The returned map
// is safe to mutate without affecting the originals.
func mergePropertiesWithOverrides(
	properties map[string]any,
	overrides map[string]string,
) map[string]any {
	merged := make(map[string]any, len(properties)+len(overrides))
	maps.Copy(merged, properties)
	for k, v := range overrides {
		merged[k] = coerceOverrideValue(v, properties[k])
	}
	return merged
}

// buildCostDeltas constructs per-property delta entries from overrides and a total cost change.
// Single-override requests get an attributed delta; multi-override requests get a "combined" entry.
func buildCostDeltas(
	overrides map[string]string,
	originalProperties map[string]any,
	totalChange float64,
) []CostDelta {
	if len(overrides) == 1 {
		for key, newValue := range overrides {
			originalValue := ""
			if originalProperties != nil {
				if v, ok := originalProperties[key]; ok {
					originalValue = ConvertValueToString(v)
				}
			}
			return []CostDelta{{
				Property:      key,
				OriginalValue: originalValue,
				NewValue:      newValue,
				CostChange:    totalChange,
			}}
		}
	}
	if len(overrides) > 1 {
		return []CostDelta{{Property: combinedDeltaProperty, CostChange: totalChange}}
	}
	return nil
}
