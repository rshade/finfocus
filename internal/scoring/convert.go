package scoring

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/types/known/timestamppb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
)

const (
	tokenHexLen    = 16
	minScrubLength = 3
	redacted       = "[redacted]"
	keyBytes       = 32
)

// identifiers applies the identifier mode to resource ids, names and recommendation ids.
type identifiers struct {
	mode string
	key  []byte
}

// newIdentifiers returns a transformer with a fresh random per-run key.
func newIdentifiers(mode string) (*identifiers, error) {
	key := make([]byte, keyBytes)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generating pseudonymization key: %w", err)
	}
	return &identifiers{mode: mode, key: key}, nil
}

func newSessionID() (string, error) {
	value := make([]byte, keyBytes)
	if _, err := rand.Read(value); err != nil {
		return "", fmt.Errorf("generating scorer session id: %w", err)
	}
	return hex.EncodeToString(value), nil
}

// omittedFields names the paths cleared by the configured allowlist. Resource
// support fields are nested, while every other optional field is top level.
func omittedFields(allowlist []string) []string {
	if len(allowlist) == 0 {
		return nil
	}
	var paths []string
	for _, name := range config.ScoringFieldNames {
		if name == "support_lifecycle" || name == "vulnerabilities" {
			continue
		}
		if !slices.Contains(allowlist, name) {
			paths = append(paths, name)
		}
	}
	if slices.Contains(allowlist, "resource") {
		for _, name := range []string{"support_lifecycle", "vulnerabilities"} {
			if !slices.Contains(allowlist, name) {
				paths = append(paths, "resource."+name)
			}
		}
	}
	return paths
}

// normalizeID makes ids that differ only in case or padding pseudonymize identically.
func normalizeID(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func (i *identifiers) token(prefix, raw string) string {
	mac := hmac.New(sha256.New, i.key)
	mac.Write([]byte(prefix))
	mac.Write([]byte{0})
	mac.Write([]byte(normalizeID(raw)))
	return prefix + "-" + hex.EncodeToString(mac.Sum(nil))[:tokenHexLen]
}

func (i *identifiers) resourceID(raw string) string {
	switch {
	case raw == "" || i.mode == config.ScoringIdentifierRaw:
		return raw
	case i.mode == config.ScoringIdentifierOmitted:
		return ""
	default:
		return i.token("res", raw)
	}
}

func (i *identifiers) resourceName(raw string) string {
	switch {
	case raw == "" || i.mode == config.ScoringIdentifierRaw:
		return raw
	case i.mode == config.ScoringIdentifierOmitted:
		return ""
	default:
		return i.token("name", raw)
	}
}

// scrubber replaces raw resource ids and names inside free text and map values.
type scrubber struct {
	pairs []string
}

func newScrubber(ids *identifiers, rawID, rawName string) scrubber {
	if ids.mode == config.ScoringIdentifierRaw {
		return scrubber{}
	}
	var pairs []string
	add := func(raw, replacement string) {
		if len(raw) >= minScrubLength {
			pairs = append(pairs, raw, replacement)
		}
	}
	idRepl, nameRepl := ids.resourceID(rawID), ids.resourceName(rawName)
	if idRepl == "" {
		idRepl = redacted
	}
	if nameRepl == "" {
		nameRepl = redacted
	}
	add(rawID, idRepl)
	add(rawName, nameRepl)
	return scrubber{pairs: pairs}
}

func (s scrubber) text(v string) string {
	if len(s.pairs) == 0 {
		return v
	}
	return strings.NewReplacer(s.pairs...).Replace(v)
}

// withhold drops v when it names the resource. A lifecycle product must stay a
// slug, which the omitted mode's replacement text is not.
func (s scrubber) withhold(v string) string {
	if s.text(v) != v {
		return ""
	}
	return v
}

func (s scrubber) texts(vs []string) []string {
	if len(vs) == 0 {
		return vs
	}
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = s.text(v)
	}
	return out
}

func (s scrubber) mapValues(m map[string]string) map[string]string {
	if len(m) == 0 || len(s.pairs) == 0 {
		return m
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = s.text(v)
	}
	return out
}

// toProto converts an engine recommendation to the wire message with the identifier mode
// applied. The recommendation id is left as the plugin assigned it; callers replace it.
// It returns false when the recommendation has no usable id.
func toProto(rec engine.Recommendation, ids *identifiers) (*pbc.Recommendation, bool) {
	if rec.ID == "" {
		return nil, false
	}

	rawID := rec.ResourceID
	rawName := ""
	if rec.ResourceInfo != nil {
		rawName = rec.ResourceInfo.Name
	}
	scrub := newScrubber(ids, rawID, rawName)

	out := &pbc.Recommendation{
		Id:               rec.ID,
		Description:      scrub.text(rec.Description),
		Reasoning:        scrub.texts(rec.Reasoning),
		Source:           rec.Source,
		Metadata:         scrub.mapValues(rec.Metadata),
		Category:         enumValue(pbc.RecommendationCategory_value, rec.Category, pbc.RecommendationCategory(0)),
		ActionType:       enumValue(pbc.RecommendationActionType_value, rec.Type, pbc.RecommendationActionType(0)),
		Priority:         enumValue(pbc.RecommendationPriority_value, rec.Priority, pbc.RecommendationPriority(0)),
		PrimaryReason:    enumValue(pbc.RecommendationReason_value, rec.PrimaryReason, pbc.RecommendationReason(0)),
		SecondaryReasons: reasonValues(rec.SecondaryReasons),
		PricingCategory: enumValue(
			pbc.FocusPricingCategory_value,
			"FOCUS_PRICING_CATEGORY_"+string(rec.PricingCategory),
			pbc.FocusPricingCategory(0),
		),
		SpotInterruptionRiskScore: rec.SpotInterruptionRisk,
	}
	out.ConfidenceScore = rec.ConfidenceScore
	if rec.CreatedAt != nil {
		out.CreatedAt = timestamppb.New(*rec.CreatedAt)
	}

	out.Impact = impactToProto(rec)
	out.Resource = resourceToProto(rec, ids, scrub)
	setActionDetail(out, rec.ActionDetail, ids, scrub)
	return out, true
}

// reasonValues maps reason enum names back to proto values; unknown names become
// RECOMMENDATION_REASON_UNSPECIFIED.
func reasonValues(names []string) []pbc.RecommendationReason {
	if len(names) == 0 {
		return nil
	}
	out := make([]pbc.RecommendationReason, 0, len(names))
	for _, name := range names {
		out = append(out, enumValue(pbc.RecommendationReason_value, name, pbc.RecommendationReason(0)))
	}
	return out
}

func enumValue[E ~int32](values map[string]int32, name string, zero E) E {
	if v, ok := values[name]; ok {
		return E(v)
	}
	return zero
}

func impactToProto(rec engine.Recommendation) *pbc.RecommendationImpact {
	if rec.ImpactDetail == nil && rec.EstimatedSavings == 0 && rec.Currency == "" {
		return nil
	}
	impact := &pbc.RecommendationImpact{
		EstimatedSavings: rec.EstimatedSavings,
		Currency:         rec.Currency,
	}
	if d := rec.ImpactDetail; d != nil {
		impact.ProjectionPeriod = d.ProjectionPeriod
		impact.CurrentCost = d.CurrentCost
		impact.ProjectedCost = d.ProjectedCost
		impact.SavingsPercentage = d.SavingsPercentage
		impact.ImplementationCost = d.ImplementationCost
		impact.MigrationEffortHours = d.MigrationEffortHours
	}
	return impact
}

func resourceToProto(rec engine.Recommendation, ids *identifiers, scrub scrubber) *pbc.ResourceRecommendationInfo {
	if rec.ResourceInfo == nil && rec.ResourceID == "" {
		return nil
	}
	res := &pbc.ResourceRecommendationInfo{Id: ids.resourceID(rec.ResourceID)}
	info := rec.ResourceInfo
	if info == nil {
		return res
	}
	res.Name = ids.resourceName(info.Name)
	res.Provider = info.Provider
	res.ResourceType = info.ResourceType
	res.Region = info.Region
	res.Sku = info.SKU
	res.Tags = scrub.mapValues(info.Tags)
	res.Utilization = utilizationToProto(info.Utilization)
	if lifecycle := info.SupportLifecycle.ToProto(); lifecycle != nil {
		lifecycle.Product = scrub.withhold(lifecycle.GetProduct())
		lifecycle.Version = scrub.withhold(lifecycle.GetVersion())
		res.SupportLifecycle = lifecycle
	}
	res.Vulnerabilities = info.Vulnerabilities.ToProto()
	return res
}

func utilizationToProto(u *engine.RecommendationUtilizationInfo) *pbc.ResourceUtilization {
	if u == nil {
		return nil
	}
	return &pbc.ResourceUtilization{
		CpuPercent:     u.CPUPercent,
		MemoryPercent:  u.MemoryPercent,
		StoragePercent: u.StoragePercent,
		NetworkInMbps:  u.NetworkInMbps,
		NetworkOutMbps: u.NetworkOutMbps,
		CustomMetrics:  u.CustomMetrics,
	}
}

func kubernetesResourcesToProto(res *engine.KubernetesResourceValues) *pbc.KubernetesResources {
	if res == nil {
		return nil
	}
	return &pbc.KubernetesResources{Cpu: res.CPU, Memory: res.Memory}
}

// setActionDetail converts the engine action detail to the proto oneof. Identifiers
// inside it (cluster id, namespace, controller and container names) get the same
// identifier mode as the resource id and name, and free text is scrubbed of the raw
// resource id and name.
func setActionDetail(
	out *pbc.Recommendation,
	d *engine.RecommendationActionDetail,
	ids *identifiers,
	scrub scrubber,
) {
	if d == nil {
		return
	}
	switch {
	case d.Rightsize != nil:
		out.ActionDetail = &pbc.Recommendation_Rightsize{Rightsize: &pbc.RightsizeAction{
			CurrentSku:              d.Rightsize.CurrentSKU,
			RecommendedSku:          d.Rightsize.RecommendedSKU,
			CurrentInstanceType:     d.Rightsize.CurrentInstanceType,
			RecommendedInstanceType: d.Rightsize.RecommendedInstanceType,
			ProjectedUtilization:    utilizationToProto(d.Rightsize.ProjectedUtilization),
		}}
	case d.Terminate != nil:
		out.ActionDetail = &pbc.Recommendation_Terminate{Terminate: &pbc.TerminateAction{
			TerminationReason: scrub.text(d.Terminate.TerminationReason),
			IdleDays:          d.Terminate.IdleDays,
		}}
	case d.Commitment != nil:
		out.ActionDetail = &pbc.Recommendation_Commitment{Commitment: &pbc.CommitmentAction{
			CommitmentType:      d.Commitment.CommitmentType,
			Term:                d.Commitment.Term,
			PaymentOption:       d.Commitment.PaymentOption,
			RecommendedQuantity: d.Commitment.RecommendedQuantity,
			Scope:               d.Commitment.Scope,
		}}
	case d.Kubernetes != nil:
		k := d.Kubernetes
		out.ActionDetail = &pbc.Recommendation_Kubernetes{Kubernetes: &pbc.KubernetesAction{
			ClusterId:           ids.resourceID(k.ClusterID),
			Namespace:           ids.resourceName(k.Namespace),
			ControllerKind:      k.ControllerKind,
			ControllerName:      ids.resourceName(k.ControllerName),
			ContainerName:       ids.resourceName(k.ContainerName),
			CurrentRequests:     kubernetesResourcesToProto(k.CurrentRequests),
			RecommendedRequests: kubernetesResourcesToProto(k.RecommendedRequests),
			CurrentLimits:       kubernetesResourcesToProto(k.CurrentLimits),
			RecommendedLimits:   kubernetesResourcesToProto(k.RecommendedLimits),
			Algorithm:           k.Algorithm,
		}}
	case d.Modify != nil:
		out.ActionDetail = &pbc.Recommendation_Modify{Modify: &pbc.ModifyAction{
			ModificationType:  d.Modify.ModificationType,
			CurrentConfig:     scrub.mapValues(d.Modify.CurrentConfig),
			RecommendedConfig: scrub.mapValues(d.Modify.RecommendedConfig),
		}}
	case d.Anomaly != nil:
		out.ActionDetail = &pbc.Recommendation_Anomaly{Anomaly: anomalyToProto(d.Anomaly, scrub)}
	}
}

// anomalyToProto sends the vendor's anomaly detail. Its text fields and
// dimension values go through the scrubber, as a termination reason and
// Modify configs do, because they are free text that can repeat the
// resource's raw id or name.
func anomalyToProto(a *engine.AnomalyActionDetail, scrub scrubber) *pbc.AnomalyAction {
	out := &pbc.AnomalyAction{
		ExpectedCost:    a.ExpectedCost,
		ObservedCost:    a.ObservedCost,
		Deviation:       a.Deviation,
		DeviationUnit:   scrub.text(a.DeviationUnit),
		DetectionMethod: scrub.text(a.DetectionMethod),
		AnomalyType:     scrub.text(a.AnomalyType),
		Metric:          scrub.text(a.Metric),
		Dimensions:      scrub.mapValues(a.Dimensions),
	}
	if a.WindowStart != nil {
		out.WindowStart = timestamppb.New(*a.WindowStart)
	}
	if a.WindowEnd != nil {
		out.WindowEnd = timestamppb.New(*a.WindowEnd)
	}
	if a.DetectedAt != nil {
		out.DetectedAt = timestamppb.New(*a.DetectedAt)
	}
	return out
}

// SendsResourceSupport reports whether allowlist lets a resource's support
// lifecycle or vulnerability counts reach the scorer.
func SendsResourceSupport(allowlist []string) bool {
	return len(allowlist) == 0 || slices.Contains(allowlist, "resource") &&
		(slices.Contains(allowlist, "support_lifecycle") || slices.Contains(allowlist, "vulnerabilities"))
}

// applyAllowlist clears every optional field not named in the allowlist. An empty
// allowlist keeps everything. The recommendation id is never cleared.
func applyAllowlist(rec *pbc.Recommendation, allowlist []string) {
	if len(allowlist) == 0 {
		return
	}
	keep := func(name string) bool { return slices.Contains(allowlist, name) }
	if !keep("category") {
		rec.Category = 0
	}
	if !keep("action_type") {
		rec.ActionType = 0
	}
	if !keep("resource") {
		rec.Resource = nil
	}
	applyResourceAllowlist(rec.GetResource(), keep)
	if !keep("impact") {
		rec.Impact = nil
	}
	if !keep("priority") {
		rec.Priority = 0
	}
	if !keep("confidence_score") {
		rec.ConfidenceScore = nil
	}
	if !keep("description") {
		rec.Description = ""
	}
	if !keep("reasoning") {
		rec.Reasoning = nil
	}
	if !keep("source") {
		rec.Source = ""
	}
	if !keep("created_at") {
		rec.CreatedAt = nil
	}
	if !keep("metadata") {
		rec.Metadata = nil
	}
	if !keep("action_detail") {
		rec.ActionDetail = nil
	}
	if !keep("primary_reason") {
		rec.PrimaryReason = 0
	}
	if !keep("secondary_reasons") {
		rec.SecondaryReasons = nil
	}
	if !keep("pricing_category") {
		rec.PricingCategory = 0
	}
	if !keep("spot_interruption_risk_score") {
		rec.SpotInterruptionRiskScore = 0
	}
}

func applyResourceAllowlist(resource *pbc.ResourceRecommendationInfo, keep func(string) bool) {
	if resource == nil {
		return
	}
	if !keep("support_lifecycle") {
		resource.SupportLifecycle = nil
	}
	if !keep("vulnerabilities") {
		resource.Vulnerabilities = nil
	}
}

func identifierModeProto(mode string) pbc.IdentifierMode {
	switch mode {
	case config.ScoringIdentifierRaw:
		return pbc.IdentifierMode_IDENTIFIER_MODE_RAW
	case config.ScoringIdentifierOmitted:
		return pbc.IdentifierMode_IDENTIFIER_MODE_OMITTED
	default:
		return pbc.IdentifierMode_IDENTIFIER_MODE_PSEUDONYMIZED
	}
}
