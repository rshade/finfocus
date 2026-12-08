package engine

import (
	"slices"
	"strings"

	"google.golang.org/grpc/status"
)

const (
	unimplementedFallbackReason = "plugin EstimateCost not available"
	noPluginFallbackReason      = "no plugin available"
	estimateRejectedPrefix      = "plugin EstimateCost failed: "
)

// estimateRejection words an EstimateCost failure with the plugin's own
// message, so the fallback note names what the plugin said.
func estimateRejection(plugin string, err error) string {
	message := err.Error()
	if st, ok := status.FromError(err); ok {
		message = st.Message()
	}
	return estimateRejectedPrefix + strings.TrimSpace(plugin) + ": " + message
}

// keepRejection keeps the first plugin rejection over a plugin that merely
// does not implement EstimateCost, because a rejection explains the fallback
// and a missing RPC does not.
func keepRejection(current, next string) string {
	if strings.HasPrefix(current, estimateRejectedPrefix) {
		return current
	}
	return next
}

// FallbackNote words why the estimate used the GetProjectedCost fallback, or
// returns "" when it did not. It says EstimateCost is not available only when
// the plugin did not implement it.
func (r *EstimateResult) FallbackNote() string {
	if r == nil || !r.UsedFallback {
		return ""
	}
	if r.FallbackReason == "" {
		return unimplementedFallbackReason
	}
	return r.FallbackReason
}

// UnpricedReasons lists why the baseline or modified result has no price, one
// line each, in the wording cost projected prints under a row. A reason shared
// by both sides is listed once.
func (r *EstimateResult) UnpricedReasons() []string {
	if r == nil {
		return nil
	}
	var reasons []string
	for _, result := range []*CostResult{r.Baseline, r.Modified} {
		if reason := unpricedReason(result); reason != "" && !slices.Contains(reasons, reason) {
			reasons = append(reasons, reason)
		}
	}
	return reasons
}

// ModifiedUnpricedReason returns why the modified result has no price, or ""
// when it is priced. A one-off estimate that cannot price its modified side
// has nothing to report.
func (r *EstimateResult) ModifiedUnpricedReason() string {
	if r == nil {
		return ""
	}
	if r.Modified == nil {
		return "no modified cost returned"
	}
	return unpricedReason(r.Modified)
}

func unpricedReason(result *CostResult) string {
	if result == nil || result.Error == nil {
		return ""
	}
	if message := strings.TrimSpace(result.Error.Message); message != "" {
		return message
	}
	return strings.TrimSpace(result.Notes)
}
