package workload

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

func TestTerraformTypes_CoverEveryPricedKind(t *testing.T) {
	t.Parallel()

	for _, entry := range kindTable() {
		assert.NotEmpty(t, entry.terraformTypes,
			"%s needs its Terraform names, or a Pulumi HCL program is not priced", entry.resourceType)
	}

	// The names come from the hashicorp/kubernetes 3.6.0 provider schema.
	assert.Equal(t, map[string]string{
		"kubernetes_deployment":      "kubernetes:apps/v1:Deployment",
		"kubernetes_deployment_v1":   "kubernetes:apps/v1:Deployment",
		"kubernetes_stateful_set":    "kubernetes:apps/v1:StatefulSet",
		"kubernetes_stateful_set_v1": "kubernetes:apps/v1:StatefulSet",
		"kubernetes_daemonset":       "kubernetes:apps/v1:DaemonSet",
		"kubernetes_daemon_set_v1":   "kubernetes:apps/v1:DaemonSet",
		"kubernetes_job":             "kubernetes:batch/v1:Job",
		"kubernetes_job_v1":          "kubernetes:batch/v1:Job",
		"kubernetes_cron_job":        "kubernetes:batch/v1:CronJob",
		"kubernetes_cron_job_v1":     "kubernetes:batch/v1:CronJob",
	}, TerraformTypes())
}

func TestEstimate_ReplicasAsString(t *testing.T) {
	t.Parallel()

	number := Estimate(descriptor(t, typeDeployment, replicated(2.0)), standard())
	assert.True(t, number.Priced(), number.Reason)
	assert.Equal(t, number, Estimate(descriptor(t, typeDeployment, replicated("2")), standard()))

	zero := Estimate(descriptor(t, typeDeployment, replicated(0.0)), standard())
	assert.True(t, zero.Priced(), zero.Reason)
	assert.Equal(t, zero, Estimate(descriptor(t, typeDeployment, replicated("0")), standard()))

	for _, value := range []string{"", "two", "2.5", "-1", "+2", " 2", "2147483648"} {
		t.Run(value, func(t *testing.T) {
			t.Parallel()
			got := Estimate(descriptor(t, typeDeployment, replicated(value)), standard())
			assert.False(t, got.Priced())
			assert.Contains(t, got.Reason, "is not a whole number of pods")
		})
	}
}

func TestEstimate_DeclinesTerraformBlockLayout(t *testing.T) {
	t.Parallel()

	attrs, err := structpb.NewStruct(map[string]any{"spec": []any{map[string]any{
		"replicas": "2",
		"template": []any{map[string]any{"spec": []any{map[string]any{
			"container": []any{map[string]any{"resources": []any{map[string]any{
				"requests": map[string]any{"cpu": "250m", "memory": "256Mi"},
			}}}},
		}}}},
	}}})
	require.NoError(t, err)

	for _, entry := range kindTable() {
		got := Estimate(&pbc.ResourceDescriptor{
			Provider: provider, ResourceType: entry.resourceType, Attributes: attrs,
		}, standard())
		assert.Equal(t, ReasonTerraformLayout, got.Reason, entry.resourceType)
	}
	assert.LessOrEqual(t, len(ReasonTerraformLayout), MaxReasonLength)
}
