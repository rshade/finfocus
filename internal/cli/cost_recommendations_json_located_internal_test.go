package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/sourcepos"
)

const locatedWebURN = "urn:pulumi:dev::shop::aws:ec2/instance:Instance::web"

func locatedRecommendation(detail *engine.RecommendationActionDetail) engine.Recommendation {
	rec := fullEngineRecommendation()
	rec.URN = locatedWebURN
	rec.Location = &sourcepos.Location{File: "lib/web.ts", Line: 12, Column: 5}
	rec.ActionDetail = detail
	return rec
}

func renderedRecommendations(t *testing.T, recs ...engine.Recommendation) []map[string]any {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, renderRecommendationsJSON(&buf, &engine.RecommendationsResult{Recommendations: recs}, nil))
	var out struct {
		Recommendations []map[string]any `json:"recommendations"`
	}
	require.NoError(t, json.Unmarshal(buf.Bytes(), &out))
	require.Len(t, out.Recommendations, len(recs))
	return out.Recommendations
}

func TestRecommendationJSON_URNAndLocation(t *testing.T) {
	t.Parallel()

	rec := renderedRecommendations(t, locatedRecommendation(nil))[0]
	assert.Equal(t, locatedWebURN, rec["urn"])
	assert.Equal(t, map[string]any{"file": "lib/web.ts", "line": float64(12), "column": float64(5)}, rec["location"])
	assert.NotContains(t, rec, "action_detail")
}

func TestRecommendationJSON_OmitsAbsentLocation(t *testing.T) {
	t.Parallel()

	rec := renderedRecommendations(t, fullEngineRecommendation())[0]
	assert.NotContains(t, rec, "urn")
	assert.NotContains(t, rec, "location")
	assert.NotContains(t, rec, "action_detail")
}

func TestRecommendationJSON_ActionDetailKinds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		detail *engine.RecommendationActionDetail
		want   map[string]any
	}{
		{
			name: "rightsize",
			detail: &engine.RecommendationActionDetail{Rightsize: &engine.RightsizeActionDetail{
				CurrentSKU: "m5.large", RecommendedSKU: "m5.medium",
				CurrentInstanceType: "t3.medium", RecommendedInstanceType: "t3.small",
				ProjectedUtilization: &engine.RecommendationUtilizationInfo{
					CPUPercent: 55, MemoryPercent: 40, CustomMetrics: map[string]float64{"iops": 9},
				},
			}},
			want: map[string]any{"rightsize": map[string]any{
				"current_sku": "m5.large", "recommended_sku": "m5.medium",
				"current_instance_type": "t3.medium", "recommended_instance_type": "t3.small",
				"projected_utilization": map[string]any{
					"cpu_percent": float64(55), "memory_percent": float64(40),
					"custom_metrics": map[string]any{"iops": float64(9)},
				},
			}},
		},
		{
			name: "terminate",
			detail: &engine.RecommendationActionDetail{Terminate: &engine.TerminateActionDetail{
				TerminationReason: "idle", IdleDays: 30,
			}},
			want: map[string]any{"terminate": map[string]any{"termination_reason": "idle", "idle_days": float64(30)}},
		},
		{
			name: "commitment",
			detail: &engine.RecommendationActionDetail{Commitment: &engine.CommitmentActionDetail{
				CommitmentType: "savings_plan", Term: "1_year", PaymentOption: "no_upfront",
				RecommendedQuantity: 2.5, Scope: "account",
			}},
			want: map[string]any{"commitment": map[string]any{
				"commitment_type": "savings_plan", "term": "1_year", "payment_option": "no_upfront",
				"recommended_quantity": 2.5, "scope": "account",
			}},
		},
		{
			name: "kubernetes",
			detail: &engine.RecommendationActionDetail{Kubernetes: &engine.KubernetesActionDetail{
				ClusterID: "c1", Namespace: "shop", ControllerKind: "Deployment", ControllerName: "api",
				ContainerName:       "app",
				CurrentRequests:     &engine.KubernetesResourceValues{CPU: "500m", Memory: "1Gi"},
				RecommendedRequests: &engine.KubernetesResourceValues{CPU: "250m", Memory: "512Mi"},
				CurrentLimits:       &engine.KubernetesResourceValues{CPU: "1", Memory: "2Gi"},
				RecommendedLimits:   &engine.KubernetesResourceValues{CPU: "500m", Memory: "1Gi"},
				Algorithm:           "p95",
			}},
			want: map[string]any{"kubernetes": map[string]any{
				"cluster_id": "c1", "namespace": "shop", "controller_kind": "Deployment",
				"controller_name": "api", "container_name": "app",
				"current_requests":     map[string]any{"cpu": "500m", "memory": "1Gi"},
				"recommended_requests": map[string]any{"cpu": "250m", "memory": "512Mi"},
				"current_limits":       map[string]any{"cpu": "1", "memory": "2Gi"},
				"recommended_limits":   map[string]any{"cpu": "500m", "memory": "1Gi"},
				"algorithm":            "p95",
			}},
		},
		{
			name: "modify",
			detail: &engine.RecommendationActionDetail{Modify: &engine.ModifyActionDetail{
				ModificationType:  "volume_type",
				CurrentConfig:     map[string]string{"type": "gp2"},
				RecommendedConfig: map[string]string{"type": "gp3"},
			}},
			want: map[string]any{"modify": map[string]any{
				"modification_type":  "volume_type",
				"current_config":     map[string]any{"type": "gp2"},
				"recommended_config": map[string]any{"type": "gp3"},
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := renderedRecommendations(t, locatedRecommendation(tt.detail))[0]
			assert.Equal(t, tt.want, rec["action_detail"])
		})
	}
}

func TestRecommendationNDJSON_CarriesLocatedFields(t *testing.T) {
	t.Parallel()

	detail := &engine.RecommendationActionDetail{Rightsize: &engine.RightsizeActionDetail{
		RecommendedInstanceType: "t3.small",
	}}
	var buf bytes.Buffer
	require.NoError(t, renderRecommendationsNDJSON(&buf, &engine.RecommendationsResult{
		Recommendations: []engine.Recommendation{locatedRecommendation(detail)},
	}, nil))

	scanner := bufio.NewScanner(&buf)
	var lines []map[string]any
	for scanner.Scan() {
		var line map[string]any
		require.NoError(t, json.Unmarshal(scanner.Bytes(), &line))
		lines = append(lines, line)
	}
	require.Len(t, lines, 2)
	rec := lines[1]
	assert.Equal(t, locatedWebURN, rec["urn"])
	assert.Equal(t, "lib/web.ts", rec["location"].(map[string]any)["file"])
	assert.Equal(t, map[string]any{"rightsize": map[string]any{"recommended_instance_type": "t3.small"}},
		rec["action_detail"])
}

func TestRecommendationTable_UnchangedByLocation(t *testing.T) {
	t.Parallel()

	render := func(rec engine.Recommendation) string {
		var buf bytes.Buffer
		require.NoError(t, renderRecommendationsTableWithVerbose(&buf, &engine.RecommendationsResult{
			Recommendations: []engine.Recommendation{rec},
		}, true))
		return buf.String()
	}
	plain := fullEngineRecommendation()
	assert.Equal(t, render(plain), render(locatedRecommendation(nil)))
}
