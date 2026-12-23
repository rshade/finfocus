package ingest_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/ingest"
	"github.com/rshade/finfocus/internal/resourcetype"
)

// The fixtures are `pulumi preview --json` output (Pulumi 3.272.0, aws 6.x)
// for the same two resources written in Pulumi HCL on its default provider
// path, in Pulumi HCL with `source = "pulumi/aws"`, and in Pulumi YAML.
func TestLoadPulumiPlan_HCLProviderPaths(t *testing.T) {
	t.Parallel()

	tests := []struct {
		fixture string
		bridged bool
		want    map[string][]string
	}{
		{
			fixture: "default-ebs-dynamodb.json",
			bridged: true,
			want: map[string][]string{
				"aws:index/ebsVolume:EbsVolume":         {"availabilityZone", "size", "tags", "type"},
				"aws:index/dynamodbTable:DynamodbTable": {"attributes", "billingMode", "hashKey", "name", "tags"},
			},
		},
		{
			fixture: "default-instance-bucket.json",
			bridged: true,
			want: map[string][]string{
				"aws:index/instance:Instance": {"ami", "instanceType", "tags"},
				"aws:index/s3Bucket:S3Bucket": {"bucketPrefix", "tags"},
			},
		},
		{
			fixture: "native-ebs-dynamodb.json",
			want: map[string][]string{
				"aws:ebs/volume:Volume":    {"availabilityZone", "size", "tags", "type"},
				"aws:dynamodb/table:Table": {"attributes", "billingMode", "hashKey", "name", "tags"},
			},
		},
		{
			fixture: "yaml-ebs-dynamodb.json",
			want: map[string][]string{
				"aws:ebs/volume:Volume":    {"availabilityZone", "size", "tags", "type"},
				"aws:dynamodb/table:Table": {"attributes", "billingMode", "hashKey", "name", "tags"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			t.Parallel()

			plan, err := ingest.LoadPulumiPlan(filepath.Join("testdata", "hcl-bridged", tt.fixture))
			require.NoError(t, err)

			seen := map[string]bool{}
			for _, res := range plan.GetResources() {
				if strings.HasPrefix(res.Type, "pulumi:") {
					continue
				}
				wantKeys, known := tt.want[res.Type]
				require.True(t, known, "core must keep the emitted token verbatim, got %q", res.Type)
				seen[res.Type] = true

				for _, key := range wantKeys {
					assert.Contains(t, res.Inputs, key, "%s input %q", res.Type, key)
				}
				assert.Equal(t, "create", res.Operation)
				assert.Equal(t, "aws", res.Provider)

				_, derived := resourcetype.BridgedTerraformType(res.Type)
				assert.Equal(t, tt.bridged, derived,
					"%s: only the default HCL provider path emits tokens that map back to a Terraform type", res.Type)
			}
			assert.Len(t, seen, len(tt.want))
		})
	}
}

func TestLoadPulumiPlan_HCLBridgedTokensDeriveTheirTerraformNames(t *testing.T) {
	t.Parallel()

	tests := []struct {
		fixture string
		want    []string
	}{
		{fixture: "default-ebs-dynamodb.json", want: []string{"aws_ebs_volume", "aws_dynamodb_table"}},
		{fixture: "default-instance-bucket.json", want: []string{"aws_instance", "aws_s3_bucket"}},
		{fixture: "default-kubernetes-workloads.json", want: []string{
			"kubernetes_cron_job_v1", "kubernetes_daemon_set_v1", "kubernetes_deployment",
			"kubernetes_job_v1", "kubernetes_stateful_set_v1",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			t.Parallel()

			plan, err := ingest.LoadPulumiPlan(filepath.Join("testdata", "hcl-bridged", tt.fixture))
			require.NoError(t, err)

			var got []string
			for _, res := range plan.GetResources() {
				if name, ok := resourcetype.BridgedTerraformType(res.Type); ok {
					got = append(got, name)
				}
			}
			assert.ElementsMatch(t, tt.want, got)
		})
	}
}
