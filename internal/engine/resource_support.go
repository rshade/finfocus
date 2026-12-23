package engine

import (
	"context"

	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/internal/support"
)

// ResourceSupport is the support data one priced stack resource carries.
type ResourceSupport struct {
	URN     string
	CloudID string
	SKU     string
	// Region is empty when neither the resource nor its provider names one.
	Region          string
	Lifecycle       *support.Lifecycle
	Vulnerabilities *support.VulnerabilitySummary
}

// ResourceSupport prices the selected resources, through the projected cost
// cache, and returns every inventory resource with the support dates and
// vulnerability counts of its cost result. One without either, or not selected,
// stays in the list, so that a cloud ID it shares with another resource is not
// taken as naming that one.
//
// Without a caller's deadline the call has its own limit, and what priced before
// that limit is still returned. The caller's own cancellation is an error.
func (e *Engine) ResourceSupport(
	ctx context.Context, inventory, selected []ResourceDescriptor,
) ([]ResourceSupport, error) {
	caller := ctx
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultQueryTimeout)
		defer cancel()
	}
	priced, err := e.GetProjectedCostWithErrors(ctx, selected)
	if err != nil && (caller.Err() != nil || priced == nil) {
		return nil, err
	}
	if err != nil || priced.HasErrors() {
		logging.FromContext(ctx).Warn().Ctx(ctx).Err(err).Str("component", "engine").Int("failed", len(priced.Errors)).
			Msg("some resources failed to price; their support data may be incomplete")
	}
	byID := make(map[string]*CostResult, len(priced.Results))
	for i := range priced.Results {
		if r := &priced.Results[i]; r.SupportLifecycle != nil || r.Vulnerabilities != nil {
			byID[r.ResourceID] = r
		}
	}
	out := make([]ResourceSupport, 0, len(inventory))
	for _, resource := range inventory {
		cost, ok := byID[resource.ID]
		if !ok {
			cost = &CostResult{}
		}
		props := ConvertToProto(resource.Properties)
		sku, _ := proto.ResolveSKUAndRegion(ctx, resource.Provider, resource.Type, props)
		out = append(out, ResourceSupport{
			URN: resource.ID, CloudID: resourceCloudID(resource),
			SKU: sku, Region: proto.DeclaredRegion(resource.Provider, props),
			Lifecycle: cost.SupportLifecycle, Vulnerabilities: cost.Vulnerabilities,
		})
	}
	return out, nil
}

// AttachResourceSupport gives each recommendation the support data of the one
// stack resource it names, by the rule LocateRecommendations uses. What the
// recommending plugin sent wins.
func AttachResourceSupport(recs []Recommendation, resources []ResourceSupport) {
	index := newResourceIndex(len(resources), func(i int) (string, string) {
		return resources[i].URN, resources[i].CloudID
	})
	for i := range recs {
		found, ok := index.match(recs[i].ResourceID)
		if !ok || resources[found].Lifecycle == nil && resources[found].Vulnerabilities == nil {
			continue
		}
		var info RecommendationResourceInfo
		if recs[i].ResourceInfo != nil {
			info = *recs[i].ResourceInfo
		}
		if info.SupportLifecycle == nil {
			info.SupportLifecycle = resources[found].Lifecycle
		}
		if info.Vulnerabilities == nil {
			info.Vulnerabilities = resources[found].Vulnerabilities
		}
		recs[i].ResourceInfo = &info
	}
}

// resourceCloudID is the cloud ID of the resource that was priced. A replacement
// has none yet: its old ID names the resource being removed, which the priced
// properties do not describe.
func resourceCloudID(resource ResourceDescriptor) string {
	for _, key := range []string{PropertyPulumiCloudID, propertyTerraformCloudID} {
		if id, _ := resource.Properties[key].(string); id != "" {
			return id
		}
	}
	return ""
}
