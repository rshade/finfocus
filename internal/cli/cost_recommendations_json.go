package cli

import "github.com/rshade/finfocus/internal/engine"

// recommendationActionDetailJSON is the snake_case form of
// engine.RecommendationActionDetail in cost recommendations JSON and NDJSON.
// Exactly one member is set, matching the plugin's report.
type recommendationActionDetailJSON struct {
	Rightsize  *rightsizeActionJSON  `json:"rightsize,omitempty"`
	Terminate  *terminateActionJSON  `json:"terminate,omitempty"`
	Commitment *commitmentActionJSON `json:"commitment,omitempty"`
	Kubernetes *kubernetesActionJSON `json:"kubernetes,omitempty"`
	Modify     *modifyActionJSON     `json:"modify,omitempty"`
}

type rightsizeActionJSON struct {
	CurrentSKU              string                         `json:"current_sku,omitempty"`
	RecommendedSKU          string                         `json:"recommended_sku,omitempty"`
	CurrentInstanceType     string                         `json:"current_instance_type,omitempty"`
	RecommendedInstanceType string                         `json:"recommended_instance_type,omitempty"`
	ProjectedUtilization    *recommendationUtilizationJSON `json:"projected_utilization,omitempty"`
}

type terminateActionJSON struct {
	TerminationReason string `json:"termination_reason,omitempty"`
	IdleDays          int32  `json:"idle_days,omitempty"`
}

type commitmentActionJSON struct {
	CommitmentType      string  `json:"commitment_type,omitempty"`
	Term                string  `json:"term,omitempty"`
	PaymentOption       string  `json:"payment_option,omitempty"`
	RecommendedQuantity float64 `json:"recommended_quantity,omitempty"`
	Scope               string  `json:"scope,omitempty"`
}

type kubernetesActionJSON struct {
	ClusterID           string                   `json:"cluster_id,omitempty"`
	Namespace           string                   `json:"namespace,omitempty"`
	ControllerKind      string                   `json:"controller_kind,omitempty"`
	ControllerName      string                   `json:"controller_name,omitempty"`
	ContainerName       string                   `json:"container_name,omitempty"`
	CurrentRequests     *kubernetesResourcesJSON `json:"current_requests,omitempty"`
	RecommendedRequests *kubernetesResourcesJSON `json:"recommended_requests,omitempty"`
	CurrentLimits       *kubernetesResourcesJSON `json:"current_limits,omitempty"`
	RecommendedLimits   *kubernetesResourcesJSON `json:"recommended_limits,omitempty"`
	Algorithm           string                   `json:"algorithm,omitempty"`
}

type kubernetesResourcesJSON struct {
	CPU    string `json:"cpu,omitempty"`
	Memory string `json:"memory,omitempty"`
}

type modifyActionJSON struct {
	ModificationType  string            `json:"modification_type,omitempty"`
	CurrentConfig     map[string]string `json:"current_config,omitempty"`
	RecommendedConfig map[string]string `json:"recommended_config,omitempty"`
}

// newActionDetailJSON maps the engine's action detail to its JSON form, or nil
// when the plugin reported none.
func newActionDetailJSON(d *engine.RecommendationActionDetail) *recommendationActionDetailJSON {
	if d == nil {
		return nil
	}
	out := &recommendationActionDetailJSON{}
	if r := d.Rightsize; r != nil {
		out.Rightsize = &rightsizeActionJSON{
			CurrentSKU:              r.CurrentSKU,
			RecommendedSKU:          r.RecommendedSKU,
			CurrentInstanceType:     r.CurrentInstanceType,
			RecommendedInstanceType: r.RecommendedInstanceType,
			ProjectedUtilization:    newUtilizationJSON(r.ProjectedUtilization),
		}
	}
	if r := d.Terminate; r != nil {
		out.Terminate = &terminateActionJSON{TerminationReason: r.TerminationReason, IdleDays: r.IdleDays}
	}
	if r := d.Commitment; r != nil {
		out.Commitment = &commitmentActionJSON{
			CommitmentType:      r.CommitmentType,
			Term:                r.Term,
			PaymentOption:       r.PaymentOption,
			RecommendedQuantity: r.RecommendedQuantity,
			Scope:               r.Scope,
		}
	}
	if r := d.Kubernetes; r != nil {
		out.Kubernetes = &kubernetesActionJSON{
			ClusterID:           r.ClusterID,
			Namespace:           r.Namespace,
			ControllerKind:      r.ControllerKind,
			ControllerName:      r.ControllerName,
			ContainerName:       r.ContainerName,
			CurrentRequests:     newKubernetesResourcesJSON(r.CurrentRequests),
			RecommendedRequests: newKubernetesResourcesJSON(r.RecommendedRequests),
			CurrentLimits:       newKubernetesResourcesJSON(r.CurrentLimits),
			RecommendedLimits:   newKubernetesResourcesJSON(r.RecommendedLimits),
			Algorithm:           r.Algorithm,
		}
	}
	if r := d.Modify; r != nil {
		out.Modify = &modifyActionJSON{
			ModificationType:  r.ModificationType,
			CurrentConfig:     r.CurrentConfig,
			RecommendedConfig: r.RecommendedConfig,
		}
	}
	return out
}

func newKubernetesResourcesJSON(v *engine.KubernetesResourceValues) *kubernetesResourcesJSON {
	if v == nil {
		return nil
	}
	return &kubernetesResourcesJSON{CPU: v.CPU, Memory: v.Memory}
}

// newUtilizationJSON maps utilization to its JSON form, or nil when absent.
func newUtilizationJSON(u *engine.RecommendationUtilizationInfo) *recommendationUtilizationJSON {
	if u == nil {
		return nil
	}
	return &recommendationUtilizationJSON{
		CPUPercent:     u.CPUPercent,
		MemoryPercent:  u.MemoryPercent,
		StoragePercent: u.StoragePercent,
		NetworkInMbps:  u.NetworkInMbps,
		NetworkOutMbps: u.NetworkOutMbps,
		CustomMetrics:  u.CustomMetrics,
	}
}
