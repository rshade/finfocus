package resourcetype

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsFullTypeToken(t *testing.T) {
	t.Parallel()

	tests := []struct {
		resourceType string
		want         bool
	}{
		{resourceType: "aws:ec2/instance:Instance", want: true},
		{resourceType: "aws:ec2:Instance", want: true},
		{resourceType: "aws-native:ec2:Instance", want: true},
		{resourceType: "aws_instance", want: true},
		{resourceType: "ec2:Instance", want: false},
		{resourceType: "Instance", want: false},
		{resourceType: "", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.resourceType, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, IsFullTypeToken(tt.resourceType))
		})
	}
}

func TestExtractPackage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		resourceType string
		want         string
	}{
		// Standard Pulumi resource types
		{"AWS EC2 instance", "aws:ec2/instance:Instance", "aws"},
		{"GCP compute instance", "gcp:compute:Instance", "gcp"},
		{"Azure VM", "azure:compute/vm:VM", "azure"},
		{"Kubernetes pod", "kubernetes:core/v1:Pod", "kubernetes"},
		{"AWS native provider", "aws-native:ec2:Instance", "aws-native"},
		{"Pulumi provider reference", "pulumi:providers:aws", "pulumi"},
		{"single colon", "aws:ec2", "aws"},
		// Terraform-style types (no colon)
		{"terraform aws", "aws_instance", "aws"},
		{"terraform azure", "azurerm_linux_virtual_machine", "azurerm"},
		{"terraform random", "random_pet", "random"},
		{"no colon no underscore", "kubernetes", "kubernetes"},
		{"dashes only", "aws-ec2-instance", "aws-ec2-instance"},
		// Edge cases
		{"empty string", "", ProviderUnknown},
		{"starts with colon", ":ec2:Instance", ProviderUnknown},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, ExtractPackage(tt.resourceType))
		})
	}
}

func TestExtractProvider(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		resourceType string
		want         string
	}{
		{"aws", "aws:ec2/instance:Instance", "aws"},
		{"aws native", "aws-native:ec2:Instance", "aws"},
		{"aws native mixed case", "AWS-Native:ec2:Instance", "aws"},
		{"terraform aws", "aws_instance", "aws"},
		{"azure", "azure:compute/virtualMachine:VirtualMachine", "azure"},
		{"azure native", "azure-native:compute:VirtualMachine", "azure"},
		{"terraform azure", "azurerm_linux_virtual_machine", "azure"},
		{"gcp", "gcp:compute:Instance", "gcp"},
		{"google native", "google-native:compute/v1:Instance", "gcp"},
		{"terraform google", "google_compute_instance", "gcp"},
		{"kubernetes", "kubernetes:apps/v1:Deployment", "kubernetes"},
		{"pulumi provider reference", "pulumi:providers:aws", "pulumi"},
		{"custom", "custom:foo:Bar", "custom"},
		{"unmapped terraform provider", "random_pet", "random"},
		{"empty string", "", ProviderUnknown},
		{"starts with colon", ":ec2:Instance", ProviderUnknown},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, ExtractProvider(tt.resourceType))
		})
	}
}

func TestNormalizeProvider(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"aws", "aws", "aws"},
		{"aws native", "aws-native", "aws"},
		{"azure", "azure", "azure"},
		{"azure native", "azure-native", "azure"},
		{"azurerm", "azurerm", "azure"},
		{"gcp", "gcp", "gcp"},
		{"google native", "google-native", "gcp"},
		{"google", "google", "gcp"},
		{"kubernetes", "kubernetes", "kubernetes"},
		{"trims and lowercases", "  AWS-Native ", "aws"},
		{"unknown passes through lowercased", "Pulumi", "pulumi"},
		{"wildcard passes through", "*", "*"},
		{"empty passes through", "", ""},
		{"no substring guessing", "awsx", "awsx"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, NormalizeProvider(tt.input))
		})
	}
}

func TestShortTypeToken(t *testing.T) {
	t.Parallel()
	tests := []struct {
		token string
		want  string
		ok    bool
	}{
		{"aws:ec2/instance:Instance", "aws:ec2/instance", true},
		{"azure:compute/virtualMachine:VirtualMachine", "azure:compute/virtualMachine", true},
		{"aws-native:ec2:Instance", "", false},
		{"kubernetes:apps/v1:Deployment", "", false},
		{"aws:ec2/instance", "", false},
		{"aws:ec2/instance:", "", false},
		{"aws_instance", "", false},
		{"", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.token, func(t *testing.T) {
			t.Parallel()
			got, ok := ShortTypeToken(tt.token)
			assert.Equal(t, tt.ok, ok)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestBridgedTerraformType(t *testing.T) {
	t.Parallel()

	tests := []struct {
		token string
		want  string
		ok    bool
	}{
		{token: "aws:index/instance:Instance", want: "aws_instance", ok: true},
		{token: "aws:index/s3Bucket:S3Bucket", want: "aws_s3_bucket", ok: true},
		{token: "aws:index/ebsVolume:EbsVolume", want: "aws_ebs_volume", ok: true},
		{token: "aws:index/dynamodbTable:DynamodbTable", want: "aws_dynamodb_table", ok: true},
		{token: "aws:index/vpcEndpoint:VpcEndpoint", want: "aws_vpc_endpoint", ok: true},
		{token: "aws:index/rDSInstance:RDSInstance", want: "aws_rds_instance", ok: true},
		{token: "google:index/computeDisk:ComputeDisk", want: "google_compute_disk", ok: true},
		{token: ":index/instance:Instance"},
		{token: "aws:ec2/instance:Instance"},
		{token: "aws:s3/bucket:Bucket"},
		{token: "aws:index:Provider"},
		{token: "pulumi:providers:aws"},
		{token: "aws:index/Instance:Instance"},
		{token: "aws:index/other:Instance"},
		{token: "aws:index/:Instance"},
		{token: "aws:index/instance:"},
		{token: "aws_instance"},
		{token: ""},
	}
	for _, tt := range tests {
		t.Run(tt.token, func(t *testing.T) {
			t.Parallel()

			got, ok := BridgedTerraformType(tt.token)
			assert.Equal(t, tt.ok, ok)
			assert.Equal(t, tt.want, got)
		})
	}
}
