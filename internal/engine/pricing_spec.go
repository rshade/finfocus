package engine

import (
	"context"
	"errors"
	"math"
	"sort"
	"strings"
	"time"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

const (
	adapterPluginSpec = "plugin-spec"

	billingPerHour     = "per_hour"
	billingPerDay      = "per_day"
	billingPerGBMonth  = "per_gb_month"
	billingPerRequest  = "per_request"
	billingFlat        = "flat"
	billingPerCPUHour  = "per_cpu_hour"
	billingTiered      = "tiered"
	pluginSpecNoteLead = "Calculated from plugin pricing spec"

	rawRequest  = "request"
	rawRequests = "requests"
)

// WithPricingSpecFallback enables pricing a projected resource from plugin
// GetPricingSpec after GetProjectedCost misses and before local YAML.
// The default is off, and a disabled engine does not call the RPC.
func (e *Engine) WithPricingSpecFallback(enabled bool) *Engine {
	if e == nil {
		return nil
	}
	e.pricingSpecFallback = enabled
	return e
}

// pricingSpecFeature is the feature a GetPricingSpec call checks. The router
// routes it by the ProjectedCosts rules (router.PricingSpecRoute, the same
// string; engine cannot import router), because a pricing spec prices the same
// resource.
const pricingSpecFeature = "PricingSpec"

// pricingSpecMatches returns the plugins that may answer GetPricingSpec for
// resource, in the projected route's priority order (router or fallback). A
// plugin is kept when it advertises pricing_spec and Supports accepts it, so a
// plugin that prices projected cost without listing pricing_spec is not asked,
// and one that lists only pricing_spec is, also beside a projected-capable
// plugin on a configured router.
func (e *Engine) pricingSpecMatches(ctx context.Context, resource ResourceDescriptor) []PluginMatch {
	if e.router != nil && e.projectedRouteHasPlugins(ctx, resource) &&
		len(e.router.SelectPlugins(ctx, resource, pricingSpecFeature)) == 0 {
		return nil
	}
	matches, _ := e.selectPluginMatches(ctx, resource, pricingSpecFeature, pricingSpecFeature)
	return matches
}

// projectedRouteHasPlugins reports whether the configured router routes the
// projected feature to any plugin for resource. When it does and none of them
// lists pricing_spec, the pricing-spec lookup stays empty: the empty-route
// fallback to every provider-compatible client would otherwise hand the
// resource to a plugin the routing configuration excluded from projected costs.
func (e *Engine) projectedRouteHasPlugins(ctx context.Context, resource ResourceDescriptor) bool {
	return len(e.router.SelectPlugins(ctx, resource, "ProjectedCosts")) > 0
}

// fallbackSpecMatches returns the plugins the projected fallback may ask for
// GetPricingSpec. A disabled fallback asks none, and so does a chain that
// stopped at a plugin with fallback disabled: the router said not to move on
// after that plugin's failure.
func (e *Engine) fallbackSpecMatches(
	ctx context.Context,
	resource ResourceDescriptor,
	chainStopped bool,
) []PluginMatch {
	if !e.pricingSpecFallback || chainStopped {
		return nil
	}
	return e.pricingSpecMatches(ctx, resource)
}

// supportsDeadline is the longest one Supports probe may take. A stalled probe
// then fails open, uncached, like any other transport error.
func (e *Engine) supportsDeadline() time.Duration {
	if e != nil && e.supportsTimeout > 0 {
		return e.supportsTimeout
	}
	return perResourceTimeout
}

// pricingSpecDeadline is the longest one GetPricingSpec call may take.
func (e *Engine) pricingSpecDeadline() time.Duration {
	if e != nil && e.pricingSpecTimeout > 0 {
		return e.pricingSpecTimeout
	}
	return perResourceTimeout
}

// projectedFallbackResult prices one resource after every selected plugin's
// GetProjectedCost missed. Plugin GetPricingSpec runs only when enabled.
// Local YAML remains the next source, then the no-pricing placeholder. When a
// plugin call failed with a real error (anything but ErrNoCostData, e.g.
// InvalidArgument for a missing region), the first such error is appended to
// the placeholder note after any Supports() declines.
func (e *Engine) projectedFallbackResult(
	ctx context.Context,
	resource ResourceDescriptor,
	matches []PluginMatch,
	declines []pluginDecline,
	pluginErrs []ErrorDetail,
) CostResult {
	log := logging.FromContext(ctx)
	if specRes := e.projectedCostFromPluginPricingSpec(ctx, resource, matches); specRes != nil {
		log.Info().
			Ctx(ctx).
			Str("component", "engine").
			Str("operation", "projected_pricing_spec").
			Str("resource_type", resource.Type).
			Str("resource_id", resource.ID).
			Str("adapter", specRes.Adapter).
			Float64("monthly_cost", specRes.Monthly).
			Msg("projected cost from plugin pricing spec")
		return *specRes
	}

	if e.loader != nil {
		log.Debug().
			Ctx(ctx).
			Str("component", "engine").
			Str("resource_type", resource.Type).
			Str("resource_id", resource.ID).
			Msg("no plugin data, trying spec fallback")
		if specRes := e.getProjectedCostFromSpec(ctx, resource); specRes != nil {
			log.Debug().
				Ctx(ctx).
				Str("component", "engine").
				Str("resource_type", resource.Type).
				Float64("monthly_cost", specRes.Monthly).
				Msg("spec fallback provided cost data")
			return *specRes
		}
	}

	log.Warn().
		Ctx(ctx).
		Str("component", "engine").
		Str("resource_type", resource.Type).
		Str("resource_id", resource.ID).
		Msg("no pricing data available from plugins or specs")
	notes := declineNotes(noteNoPricingInfo, declines)
	failure := pluginFailure(pluginErrs)
	if pluginErr := firstPluginFailure(pluginErrs); pluginErr != nil {
		notes += " (" + truncateDeclineReason(pluginErr.Error()) + ")"
	}
	return CostResult{
		Declines:      declineParts(declines),
		PluginFailure: failure,
		ResourceType:  resource.Type,
		ResourceID:    resource.ID,
		Adapter:       adapterNone,
		Currency:      defaultCurrency,
		Notes:         notes,
		Error: &StructuredError{
			Code:         ErrCodeNoCostData,
			Message:      notes,
			ResourceType: resource.Type,
		},
	}
}

// pluginFailure describes the failure firstPluginFailure would report.
func pluginFailure(errs []ErrorDetail) *PluginFailure {
	for _, detail := range errs {
		if !isPricingFailure(detail.Error) {
			continue
		}
		failure := &PluginFailure{
			Plugin: detail.PluginName,
			Error: truncateDeclineReason(strings.TrimPrefix(
				detail.Error.Error(), "plugin call failed: ")),
		}
		// A plugin can answer Unknown, so only an error without a status,
		// such as a deadline or cancel raised on this side, is converted.
		st, ok := status.FromError(detail.Error)
		if !ok {
			st = status.FromContextError(detail.Error)
		}
		if ok || st.Code() != codes.Unknown {
			failure.Code = st.Code().String()
		}
		return failure
	}
	return nil
}

// isPricingFailure reports whether err is a failed price lookup. ErrNoCostData
// only means "the plugin returned no rows", which the base placeholder note
// already states, and a carbon call prices nothing.
func isPricingFailure(err error) bool {
	return !errors.Is(err, ErrNoCostData) && !errors.Is(err, errCarbonEnrichment)
}

// firstPluginFailure returns the first pricing failure in errs.
func firstPluginFailure(errs []ErrorDetail) error {
	for _, detail := range errs {
		if isPricingFailure(detail.Error) {
			return detail.Error
		}
	}
	return nil
}

// projectedCostFromPluginPricingSpec returns the first usable plugin pricing
// spec. A disabled engine returns nil before any plugin call.
func (e *Engine) projectedCostFromPluginPricingSpec(
	ctx context.Context,
	resource ResourceDescriptor,
	matches []PluginMatch,
) *CostResult {
	if e == nil || !e.pricingSpecFallback {
		return nil
	}
	for _, match := range matches {
		if result := e.costFromPricingSpecMatch(ctx, resource, match); result != nil {
			return result
		}
	}
	return nil
}

func (e *Engine) costFromPricingSpecMatch(
	ctx context.Context,
	resource ResourceDescriptor,
	match PluginMatch,
) *CostResult {
	if match.Client == nil || match.Client.API == nil {
		return nil
	}
	pluginName := match.Client.Name
	spec, err := fetchPluginPricingSpec(ctx, match.Client, resource, e.pricingSpecDeadline())
	if err != nil || spec == nil {
		logging.FromContext(ctx).Debug().
			Ctx(ctx).
			Err(err).
			Str("component", "engine").
			Str("operation", "projected_pricing_spec").
			Str("plugin", pluginName).
			Str("resource_id", resource.ID).
			Msg("plugin pricing spec unavailable")
		return nil
	}
	result, ok := costFromPluginPricingSpec(resource, spec, pluginName)
	if !ok {
		logging.FromContext(ctx).Debug().
			Ctx(ctx).
			Str("component", "engine").
			Str("operation", "projected_pricing_spec").
			Str("plugin", pluginName).
			Str("resource_id", resource.ID).
			Str("billing_mode", spec.GetBillingMode()).
			Msg("plugin pricing spec could not be priced")
		return nil
	}
	return result
}

func fetchPluginPricingSpec(
	ctx context.Context,
	client *pluginhost.Client,
	resource ResourceDescriptor,
	timeout time.Duration,
) (*pbc.PricingSpec, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	descriptor := proto.PrepareProjectedDescriptor(
		ctx,
		resource.ID,
		resource.Provider,
		resource.Type,
		ConvertToProto(resource.Properties),
		BuildAttributes(ctx, resource.Properties),
	)
	resp, err := client.API.GetPricingSpec(ctx, &pbc.GetPricingSpecRequest{Resource: descriptor})
	if err != nil {
		return nil, err
	}
	if resp.GetSpec() == nil {
		return nil, ErrNoCostData
	}
	return resp.GetSpec(), nil
}

// costFromPluginPricingSpec converts a plugin PricingSpec into a monthly and
// hourly estimate. It reports false when the spec has no usable rate.
func costFromPluginPricingSpec(
	resource ResourceDescriptor,
	spec *pbc.PricingSpec,
	pluginName string,
) (*CostResult, bool) {
	if spec == nil {
		return nil, false
	}
	rate, mode, ok := pluginSpecRate(spec, resource)
	if !ok || invalidPluginRate(rate) {
		return nil, false
	}
	monthly, hourly, assumed, ok := pluginSpecAmounts(mode, rate, resource)
	if !ok {
		return nil, false
	}

	currency := strings.TrimSpace(spec.GetCurrency())
	if currency == "" {
		currency = defaultCurrency
	}
	notes := pluginSpecNotes(spec, pluginName, mode, assumed)
	if partial := partialModeNote(spec, mode); partial != "" {
		notes += "; " + partial
	}
	return &CostResult{
		ResourceType: resource.Type,
		ResourceID:   resource.ID,
		Adapter:      adapterPluginSpec,
		Currency:     currency,
		Monthly:      monthly,
		Hourly:       hourly,
		Notes:        notes,
		Breakdown:    map[string]float64{"base_cost": monthly},
	}, true
}

// partialModeNote says so when a billing mode the engine does not know, such as
// per_hour_plus_data, was priced from its unit alone. The data or capacity
// charges are not in that price, and the note keeps the total from reading as
// complete.
func partialModeNote(spec *pbc.PricingSpec, mode string) string {
	raw := strings.TrimSpace(spec.GetBillingMode())
	if raw == "" || strings.EqualFold(raw, billingTiered) || normalizeBilling(raw, "") != "" {
		return ""
	}
	return raw + ": " + billingModeAdjective(mode) + " rate only, other charges not included"
}

func billingModeAdjective(mode string) string {
	switch mode {
	case billingPerHour:
		return "hourly"
	case billingPerDay:
		return "daily"
	case billingPerGBMonth:
		return "per-GB"
	case billingPerRequest:
		return "per-request"
	case billingPerCPUHour:
		return "per-CPU-hour"
	default:
		return "flat"
	}
}

func pluginSpecNotes(spec *pbc.PricingSpec, pluginName, mode, assumed string) string {
	source := strings.TrimSpace(spec.GetSource())
	if source == "" {
		source = strings.TrimSpace(spec.GetProvider())
	}
	if source == "" {
		source = strings.TrimSpace(pluginName)
	}
	if source == "" {
		source = "plugin"
	}
	label := strings.TrimSpace(spec.GetBillingMode())
	if label == "" {
		label = strings.TrimSpace(spec.GetUnit())
	}
	if label == "" {
		label = mode
	}
	notes := pluginSpecNoteLead + ": " + source + " (" + label + ")"
	if assumed != "" {
		notes += "; assumed " + assumed
	}
	return notes
}

func pluginSpecRate(spec *pbc.PricingSpec, resource ResourceDescriptor) (float64, string, bool) {
	rawMode := strings.ToLower(strings.TrimSpace(spec.GetBillingMode()))
	if rawMode == billingTiered {
		qty := tierQuantity(spec.GetUnit(), resource)
		cost, ok := graduatedTierCost(spec.GetPricingTiers(), qty)
		if !ok {
			return 0, "", false
		}
		mode := normalizeBilling("", spec.GetUnit())
		if mode == "" {
			mode = billingFlat
		}
		// The blended rate, so the mode's rate x quantity step yields the tiered cost.
		return cost / qty, mode, true
	}
	mode := normalizeBilling(rawMode, spec.GetUnit())
	if mode == "" {
		return 0, "", false
	}
	return spec.GetRatePerUnit(), mode, true
}

func pluginSpecAmounts(
	mode string, rate float64, resource ResourceDescriptor,
) (float64, float64, string, bool) {
	switch mode {
	case billingPerHour:
		return rate * hoursPerMonth, rate, "", true
	case billingPerDay:
		// A daily rate is billed over a 30-day month, as in AWS's billing examples
		// (ELB: "$0.0225 * 24 hours * 30 days"; CloudWatch: "30 days * 24 hours = 720
		// hours"). Hourly rates use 730 hours, the Pricing Calculator's basis. Both
		// are AWS conventions, so the two do not have to agree.
		monthly := rate * daysPerMonth
		return monthly, monthly / hoursPerMonth, "", true
	case billingPerGBMonth:
		qty, assumed := sizedQuantity(resource, "gb")
		monthly := rate * qty
		return monthly, monthly / hoursPerMonth, assumed, true
	case billingPerRequest:
		qty, assumed := sizedQuantity(resource, rawRequest)
		monthly := rate * qty
		return monthly, monthly / hoursPerMonth, assumed, true
	case billingFlat:
		return rate, rate / hoursPerMonth, "", true
	case billingPerCPUHour:
		qty, assumed := sizedQuantity(resource, "cpu")
		hourly := rate * qty
		return hourly * hoursPerMonth, hourly, assumed, true
	default:
		return 0, 0, "", false
	}
}

func invalidPluginRate(rate float64) bool {
	return rate < 0 || math.IsNaN(rate) || math.IsInf(rate, 0)
}

func normalizeBilling(mode, unit string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "per_hour", "hourly", "hour":
		return billingPerHour
	case "per_day", "daily", "day":
		return billingPerDay
	case "per_gb_month", "gb-month", "gb_month", "per_gb":
		return billingPerGBMonth
	case billingPerRequest, rawRequest, rawRequests:
		return billingPerRequest
	case billingFlat, string(GroupByMonthly), "per_month":
		return billingFlat
	case "per_cpu_hour", "cpu-hour", "cpu_hour":
		return billingPerCPUHour
	}
	switch strings.ToLower(strings.TrimSpace(unit)) {
	case "hour", "hours", "hr":
		return billingPerHour
	case "day", "days":
		return billingPerDay
	case "gb-month", "gb_month", "gb":
		return billingPerGBMonth
	case rawRequest, rawRequests:
		return billingPerRequest
	case "month", string(GroupByMonthly):
		return billingFlat
	case "cpu-hour", "cpu_hour":
		return billingPerCPUHour
	default:
		return ""
	}
}

// graduatedTierCost prices qty the way finfocus-spec defines tiered pricing: each
// tier bills the part of the quantity that falls inside it, `min(qty, max) - min`
// units at that tier's rate (docs/ADVANCED_PATTERNS.md, with the S3 example "first
// 50 TB at $0.023, next 400 TB at $0.022"). Tiers are taken in ascending order of
// min_quantity, and a max of 0 is unbounded. It reports false when the tiers do not
// cover the whole quantity (a gap, a first tier above zero, or a last bounded tier
// below qty): the uncovered part has no rate, so any total would be understated.
func graduatedTierCost(tiers []*pbc.PricingTier, qty float64) (float64, bool) {
	if qty <= 0 || math.IsNaN(qty) || math.IsInf(qty, 0) {
		return 0, false
	}
	ordered := make([]*pbc.PricingTier, 0, len(tiers))
	for _, tier := range tiers {
		if tier != nil {
			ordered = append(ordered, tier)
		}
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].GetMinQuantity() < ordered[j].GetMinQuantity()
	})

	var cost, covered float64
	for _, tier := range ordered {
		if covered >= qty {
			break
		}
		start := tier.GetMinQuantity()
		if start > covered {
			return 0, false
		}
		start = covered
		end := qty
		if maxQty := tier.GetMaxQuantity(); maxQty != 0 && maxQty < end {
			end = maxQty
		}
		if end <= start {
			continue
		}
		cost += (end - start) * tier.GetRatePerUnit()
		covered = end
	}
	if covered < qty {
		return 0, false
	}
	return cost, true
}

func tierQuantity(unit string, resource ResourceDescriptor) float64 {
	switch normalizeBilling("", unit) {
	case billingPerGBMonth:
		qty, _ := sizedQuantity(resource, "gb")
		return qty
	case billingPerCPUHour:
		qty, _ := sizedQuantity(resource, "cpu")
		return qty
	case billingPerRequest:
		qty, _ := sizedQuantity(resource, rawRequest)
		return qty
	default:
		return 1
	}
}

func sizedQuantity(resource ResourceDescriptor, kind string) (float64, string) {
	var qty float64
	var ok bool
	var assumed string
	switch kind {
	case "gb":
		qty, ok = getStorageSize(resource)
		assumed = "1 GB"
	case "cpu":
		qty, ok = propertyQuantity(resource, []string{"cpu", "vcpu", "cpuCount"})
		assumed = "1 CPU"
	case rawRequest:
		qty, ok = propertyQuantity(resource, []string{
			rawRequests, "requestCount", "monthlyRequests", "invocations",
		})
		assumed = "1 request"
	default:
		return 1, ""
	}
	if ok && qty > 0 {
		return qty, ""
	}
	return 1, assumed
}

func propertyQuantity(resource ResourceDescriptor, keys []string) (float64, bool) {
	if resource.Properties == nil {
		return 0, false
	}
	for _, key := range keys {
		value, found := resource.Properties[key]
		if !found {
			continue
		}
		if qty, ok := parseFloatValue(value); ok {
			return qty, true
		}
	}
	return 0, false
}
