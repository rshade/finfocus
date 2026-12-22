package cli

import (
	"time"

	"github.com/rshade/finfocus/internal/engine"
)

// recommendationActionDetailJSON is the snake_case form of
// engine.RecommendationActionDetail in cost recommendations JSON and NDJSON.
// Exactly one member is set, matching the plugin's report.
type recommendationActionDetailJSON struct {
	Rightsize  *rightsizeActionJSON  `json:"rightsize,omitempty"`
	Terminate  *terminateActionJSON  `json:"terminate,omitempty"`
	Commitment *commitmentActionJSON `json:"commitment,omitempty"`
	Kubernetes *kubernetesActionJSON `json:"kubernetes,omitempty"`
	Modify     *modifyActionJSON     `json:"modify,omitempty"`
	Anomaly    *anomalyActionJSON    `json:"anomaly,omitempty"`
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

// anomalyActionJSON is a vendor-detected cost anomaly. window_end is absent
// while the anomaly is ongoing; deviation is in deviation_unit, not currency.
type anomalyActionJSON struct {
	WindowStart     *time.Time        `json:"window_start,omitempty"`
	WindowEnd       *time.Time        `json:"window_end,omitempty"`
	DetectedAt      *time.Time        `json:"detected_at,omitempty"`
	ExpectedCost    *float64          `json:"expected_cost,omitempty"`
	ObservedCost    *float64          `json:"observed_cost,omitempty"`
	Deviation       *float64          `json:"deviation,omitempty"`
	DeviationUnit   string            `json:"deviation_unit,omitempty"`
	DetectionMethod string            `json:"detection_method,omitempty"`
	AnomalyType     string            `json:"anomaly_type,omitempty"`
	Metric          string            `json:"metric,omitempty"`
	Dimensions      map[string]string `json:"dimensions,omitempty"`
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
	if r := d.Anomaly; r != nil {
		out.Anomaly = &anomalyActionJSON{
			WindowStart:     r.WindowStart,
			WindowEnd:       r.WindowEnd,
			DetectedAt:      r.DetectedAt,
			ExpectedCost:    r.ExpectedCost,
			ObservedCost:    r.ObservedCost,
			Deviation:       r.Deviation,
			DeviationUnit:   r.DeviationUnit,
			DetectionMethod: r.DetectionMethod,
			AnomalyType:     r.AnomalyType,
			Metric:          r.Metric,
			Dimensions:      r.Dimensions,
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

func newImpactMetricJSON(m *engine.ImpactMetric) *impactMetricJSON {
	if m == nil {
		return nil
	}
	return &impactMetricJSON{
		Kind:       m.Kind,
		Value:      m.Value,
		Unit:       m.Unit,
		Provenance: m.Provenance,
	}
}

func newImpactMetricsJSON(metrics []engine.ImpactMetric) []impactMetricJSON {
	if len(metrics) == 0 {
		return nil
	}
	out := make([]impactMetricJSON, len(metrics))
	for i, m := range metrics {
		out[i] = impactMetricJSON{
			Kind:       m.Kind,
			Value:      m.Value,
			Unit:       m.Unit,
			Provenance: m.Provenance,
		}
	}
	return out
}

func newImpactMetricChangesJSON(changes []engine.ImpactMetricChange) []impactMetricChangeJSON {
	if len(changes) == 0 {
		return nil
	}
	out := make([]impactMetricChangeJSON, len(changes))
	for i, c := range changes {
		out[i] = impactMetricChangeJSON{
			Kind:      c.Kind,
			Unit:      c.Unit,
			Current:   newImpactMetricJSON(c.Current),
			Projected: newImpactMetricJSON(c.Projected),
			Delta:     c.Delta,
		}
	}
	return out
}
