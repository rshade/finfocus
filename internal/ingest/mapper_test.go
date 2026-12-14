package ingest_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/ingest"
)

func TestMapResource_CloudIdentity(t *testing.T) {
	t.Parallel()

	const unknown = "04da6b54-80e4-46f7-96ec-b56ff0331ba9"
	const arn = "arn:aws:ec2:us-east-1:123456789012:instance/i-abc"
	urn := "urn:pulumi:dev::app::aws:ec2/instance:Instance::web"

	tests := []struct {
		name          string
		resource      ingest.PulumiResource
		wantCloudID   string
		wantARN       string
		wantOldID     string
		wantOldARN    string
		wantNilOld    bool
		absentForward bool
	}{
		{
			name: "same carries deployed id and arn on both sides",
			resource: ingest.PulumiResource{
				URN: urn, Type: "aws:ec2/instance:Instance", Operation: "same",
				NewID: "i-abc", OldID: "i-abc",
				Inputs:     map[string]any{"instanceType": "t3.micro"},
				Outputs:    map[string]any{"arn": arn},
				OldInputs:  map[string]any{"instanceType": "t3.micro"},
				OldOutputs: map[string]any{"arn": arn},
			},
			wantCloudID: "i-abc", wantARN: arn, wantOldID: "i-abc", wantOldARN: arn,
		},
		{
			name: "update keeps the deployed id when the new id is unknown",
			resource: ingest.PulumiResource{
				URN: urn, Type: "aws:ec2/instance:Instance", Operation: "update",
				NewID: unknown, OldID: "i-abc",
				Inputs:    map[string]any{"instanceType": "m5.large"},
				OldInputs: map[string]any{"instanceType": "t3.micro"},
			},
			wantCloudID: "i-abc", wantOldID: "i-abc",
		},
		{
			name: "create keeps a known new id",
			resource: ingest.PulumiResource{
				URN: urn, Type: "aws:ec2/instance:Instance", Operation: "create",
				NewID:  "i-new",
				Inputs: map[string]any{"instanceType": "t3.micro"},
			},
			wantCloudID: "i-new", wantNilOld: true,
		},
		{
			name: "replace keeps a known new id off the old id",
			resource: ingest.PulumiResource{
				URN: urn, Type: "aws:ec2/instance:Instance", Operation: "replace",
				NewID:     "i-new",
				OldID:     "i-old",
				Inputs:    map[string]any{"instanceType": "m5.large"},
				OldInputs: map[string]any{"instanceType": "t3.micro"},
			},
			wantCloudID: "i-new", wantOldID: "i-old",
		},
		{
			name: "create copies neither a missing id nor another resource",
			resource: ingest.PulumiResource{
				URN: urn, Type: "aws:ec2/instance:Instance", Operation: "create",
				NewID:  unknown,
				Inputs: map[string]any{"instanceType": "t3.micro"},
			},
			absentForward: true, wantNilOld: true,
		},
		{
			name: "replace keeps the old id off the new resource",
			resource: ingest.PulumiResource{
				URN:       urn,
				Type:      "aws:ec2/instance:Instance",
				Operation: "replace",
				NewID:     unknown,
				OldID:     "i-old",
				Inputs:    map[string]any{"instanceType": "m5.large"},
				OldInputs: map[string]any{
					"instanceType": "t3.micro",
				},
				OldOutputs: map[string]any{
					"arn": "arn:aws:ec2:us-east-1:123456789012:instance/i-old",
				},
			},
			absentForward: true,
			wantOldID:     "i-old",
			wantOldARN:    "arn:aws:ec2:us-east-1:123456789012:instance/i-old",
		},
		{
			name: "delete uses the removed resource id",
			resource: ingest.PulumiResource{
				URN: urn, Type: "aws:ec2/instance:Instance", Operation: "delete",
				OldID:      "i-gone",
				Inputs:     map[string]any{"instanceType": "t3.micro"},
				Outputs:    map[string]any{"arn": arn},
				OldInputs:  map[string]any{"instanceType": "t3.micro"},
				OldOutputs: map[string]any{"arn": arn},
			},
			wantCloudID: "i-gone", wantARN: arn, wantOldID: "i-gone", wantOldARN: arn,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			desc, err := ingest.MapResource(tt.resource)
			require.NoError(t, err)
			if tt.absentForward {
				assert.NotContains(t, desc.Properties, ingest.PropertyPulumiCloudID)
				assert.NotContains(t, desc.Properties, ingest.PropertyPulumiARN)
			} else {
				assert.Equal(t, tt.wantCloudID, desc.Properties[ingest.PropertyPulumiCloudID])
				if tt.wantARN != "" {
					assert.Equal(t, tt.wantARN, desc.Properties[ingest.PropertyPulumiARN])
				}
			}
			if tt.wantNilOld {
				assert.Nil(t, desc.OldProperties)
				return
			}
			assert.Equal(t, tt.wantOldID, desc.OldProperties[ingest.PropertyPulumiCloudID])
			if tt.wantOldARN != "" {
				assert.Equal(t, tt.wantOldARN, desc.OldProperties[ingest.PropertyPulumiARN])
			}
		})
	}
}

func TestMapResource_PriorARNFromOutputsWhenInputsAreAbsent(t *testing.T) {
	t.Parallel()

	desc, err := ingest.MapResource(ingest.PulumiResource{
		URN:       "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
		Type:      "aws:ec2/instance:Instance",
		Operation: "update",
		OldID:     "i-old",
		Inputs:    map[string]any{"instanceType": "m5.large"},
		OldOutputs: map[string]any{
			"arn":      "arn:aws:ec2:us-east-1:123456789012:instance/i-old",
			"publicIp": "1.2.3.4",
		},
	})
	require.NoError(t, err)
	assert.Nil(t, desc.OldProperties)
	assert.Equal(t, "i-old", desc.Properties["pulumi:cloudId"])
	assert.Equal(t, "arn:aws:ec2:us-east-1:123456789012:instance/i-old", desc.Properties["pulumi:arn"])
	assert.Equal(t, "m5.large", desc.Properties["instanceType"])
}

func TestMapResource_UnknownARNIsNotCopied(t *testing.T) {
	t.Parallel()

	const unknown = "04da6b54-80e4-46f7-96ec-b56ff0331ba9"
	desc, err := ingest.MapResource(ingest.PulumiResource{
		URN:        "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
		Type:       "aws:ec2/instance:Instance",
		Operation:  "same",
		NewID:      "i-abc",
		OldID:      "i-abc",
		Inputs:     map[string]any{"instanceType": "t3.micro"},
		Outputs:    map[string]any{"arn": unknown},
		OldInputs:  map[string]any{"instanceType": "t3.micro"},
		OldOutputs: map[string]any{"arn": unknown},
	})
	require.NoError(t, err)
	assert.Equal(t, "i-abc", desc.Properties["pulumi:cloudId"])
	assert.NotContains(t, desc.Properties, "pulumi:arn")
	assert.Equal(t, "i-abc", desc.OldProperties["pulumi:cloudId"])
	assert.NotContains(t, desc.OldProperties, "pulumi:arn")
}

func TestMapResource_CreateDoesNotCopyAnotherResourcesARN(t *testing.T) {
	t.Parallel()

	desc, err := ingest.MapResource(ingest.PulumiResource{
		URN:       "urn:pulumi:dev::app::aws:cloudwatch/eventTarget:EventTarget::hook",
		Type:      "aws:cloudwatch/eventTarget:EventTarget",
		Operation: "create",
		Inputs: map[string]any{
			"arn": "arn:aws:lambda:us-east-1:123456789012:function:handler",
		},
		Outputs: map[string]any{
			"arn": "arn:aws:lambda:us-east-1:123456789012:function:handler",
		},
	})
	require.NoError(t, err)
	assert.NotContains(t, desc.Properties, "pulumi:arn")
	assert.NotContains(t, desc.Properties, "pulumi:cloudId")
}

func TestMapResource_UnknownInputARNDoesNotTakeTheOutput(t *testing.T) {
	t.Parallel()

	const unknown = "04da6b54-80e4-46f7-96ec-b56ff0331ba9"
	desc, err := ingest.MapResource(ingest.PulumiResource{
		URN:        "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
		Type:       "aws:ec2/instance:Instance",
		Operation:  "update",
		OldID:      "i-old",
		OldInputs:  map[string]any{"arn": unknown},
		OldOutputs: map[string]any{"arn": "arn:aws:ec2:us-east-1:123456789012:instance/i-old"},
		Inputs:     map[string]any{"instanceType": "m5.large"},
	})
	require.NoError(t, err)
	assert.Equal(t, unknown, desc.OldProperties["arn"])
	assert.NotContains(t, desc.OldProperties, "pulumi:arn")
}

func TestMapResource_InputARNIsNotCopiedOnUpdate(t *testing.T) {
	t.Parallel()

	const foreign = "arn:aws:lambda:us-east-1:123456789012:function:handler"
	desc, err := ingest.MapResource(ingest.PulumiResource{
		URN:        "urn:pulumi:dev::app::aws:cloudwatch/eventTarget:EventTarget::hook",
		Type:       "aws:cloudwatch/eventTarget:EventTarget",
		Operation:  "same",
		NewID:      "hook",
		OldID:      "hook",
		Inputs:     map[string]any{"arn": foreign},
		Outputs:    map[string]any{"arn": foreign},
		OldInputs:  map[string]any{"arn": foreign},
		OldOutputs: map[string]any{"arn": foreign},
	})
	require.NoError(t, err)
	assert.NotContains(t, desc.Properties, "pulumi:arn")
	assert.NotContains(t, desc.OldProperties, "pulumi:arn")
}

func TestMapResource_NewOutputARNWinsOverTheDeployedARN(t *testing.T) {
	t.Parallel()

	desc, err := ingest.MapResource(ingest.PulumiResource{
		URN:        "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
		Type:       "aws:ec2/instance:Instance",
		Operation:  "update",
		NewID:      "i-new",
		OldID:      "i-old",
		Inputs:     map[string]any{"instanceType": "m5.large"},
		Outputs:    map[string]any{"arn": "arn:aws:ec2:us-east-1:123456789012:instance/i-new"},
		OldInputs:  map[string]any{"instanceType": "t3.micro"},
		OldOutputs: map[string]any{"arn": "arn:aws:ec2:us-east-1:123456789012:instance/i-old"},
	})
	require.NoError(t, err)
	assert.Equal(t, "arn:aws:ec2:us-east-1:123456789012:instance/i-new", desc.Properties["pulumi:arn"])
	assert.Equal(t, "i-new", desc.Properties["pulumi:cloudId"])
	assert.Equal(t, "arn:aws:ec2:us-east-1:123456789012:instance/i-old", desc.OldProperties["pulumi:arn"])
	assert.Equal(t, "i-old", desc.OldProperties["pulumi:cloudId"])
}

func TestMapResource_UnknownForwardARNKeepsTheDeployedARN(t *testing.T) {
	t.Parallel()

	const unknown = "04da6b54-80e4-46f7-96ec-b56ff0331ba9"
	const deployed = "arn:aws:ec2:us-east-1:123456789012:instance/i-old"
	desc, err := ingest.MapResource(ingest.PulumiResource{
		URN:        "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
		Type:       "aws:ec2/instance:Instance",
		Operation:  "update",
		NewID:      "i-old",
		OldID:      "i-old",
		Inputs:     map[string]any{"instanceType": "m5.large"},
		Outputs:    map[string]any{"arn": unknown},
		OldInputs:  map[string]any{"instanceType": "t3.micro"},
		OldOutputs: map[string]any{"arn": deployed},
	})
	require.NoError(t, err)
	assert.Equal(t, deployed, desc.Properties["pulumi:arn"])
	assert.Equal(t, unknown, desc.Properties["arn"])
}

func TestMapResource_ReplacementOpsKeepIdentitiesApart(t *testing.T) {
	t.Parallel()

	const unknown = "04da6b54-80e4-46f7-96ec-b56ff0331ba9"
	urn := "urn:pulumi:dev::app::aws:ec2/instance:Instance::web"

	created, err := ingest.MapResource(ingest.PulumiResource{
		URN: urn, Type: "aws:ec2/instance:Instance", Operation: "create-replacement",
		NewID: unknown, OldID: "i-old",
		Inputs:     map[string]any{"instanceType": "m5.large"},
		OldInputs:  map[string]any{"instanceType": "t3.micro"},
		OldOutputs: map[string]any{"arn": "arn:aws:ec2:us-east-1:123456789012:instance/i-old"},
	})
	require.NoError(t, err)
	assert.NotContains(t, created.Properties, "pulumi:cloudId")
	assert.NotContains(t, created.Properties, "pulumi:arn")
	assert.Equal(t, "i-old", created.OldProperties["pulumi:cloudId"])

	removed, err := ingest.MapResource(ingest.PulumiResource{
		URN: urn, Type: "aws:ec2/instance:Instance", Operation: "delete-replaced",
		NewID: "i-new", OldID: "i-old",
		Inputs: map[string]any{"instanceType": "t3.micro"},
	})
	require.NoError(t, err)
	assert.Equal(t, "i-old", removed.Properties["pulumi:cloudId"])
}

func TestMapResource_DeleteKeepsOldIDWhenNewIDIsSet(t *testing.T) {
	t.Parallel()

	desc, err := ingest.MapResource(ingest.PulumiResource{
		URN:       "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
		Type:      "aws:ec2/instance:Instance",
		Operation: "delete",
		NewID:     "i-new",
		OldID:     "i-gone",
		Inputs:    map[string]any{"instanceType": "t3.micro"},
	})
	require.NoError(t, err)
	assert.Equal(t, "i-gone", desc.Properties["pulumi:cloudId"])
}

func TestMapResource_PreviewSameKeepsStateID(t *testing.T) {
	t.Parallel()

	plan, err := ingest.ParsePulumiPlan([]byte(`{"steps":[{
		"op": "same",
		"urn": "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
		"oldState": {
			"type": "aws:ec2/instance:Instance",
			"id": "i-deployed",
			"inputs": {"instanceType": "t3.micro"},
			"outputs": {"arn": "arn:aws:ec2:us-east-1:123456789012:instance/i-deployed"}
		},
		"newState": {
			"type": "aws:ec2/instance:Instance",
			"id": "i-deployed",
			"inputs": {"instanceType": "t3.micro"},
			"outputs": {"arn": "arn:aws:ec2:us-east-1:123456789012:instance/i-deployed"}
		}
	}]}`))
	require.NoError(t, err)
	resources := plan.GetResources()
	require.Len(t, resources, 1)

	desc, err := ingest.MapResource(resources[0])
	require.NoError(t, err)
	assert.Equal(t, "i-deployed", desc.Properties[ingest.PropertyPulumiCloudID])
	assert.Equal(t, "arn:aws:ec2:us-east-1:123456789012:instance/i-deployed", desc.Properties[ingest.PropertyPulumiARN])
	assert.Equal(t, "i-deployed", desc.OldProperties[ingest.PropertyPulumiCloudID])
}

func TestMapResource_OperationAndOldProperties(t *testing.T) {
	t.Parallel()

	resource := ingest.PulumiResource{
		URN:       "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
		Type:      "aws:ec2/instance:Instance",
		Operation: "update",
		Inputs:    map[string]any{"instanceType": "m5.large"},
		OldInputs: map[string]any{"instanceType": "t3.micro"},
		PropertyDependencies: map[string][]string{
			"subnetId": {"urn:pulumi:dev::app::aws:ec2/subnet:Subnet::net"},
		},
	}

	descriptor, err := ingest.MapResource(resource)
	require.NoError(t, err)
	assert.Equal(t, "update", descriptor.Operation)
	assert.Equal(t, "m5.large", descriptor.Properties["instanceType"])
	assert.Equal(t, "t3.micro", descriptor.OldProperties["instanceType"])
	assert.Equal(t, []string{"urn:pulumi:dev::app::aws:ec2/subnet:Subnet::net"}, descriptor.Refs["subnetId"])
}

func TestMapResource_OldPropertiesKeepOutputs(t *testing.T) {
	t.Parallel()

	resource := ingest.PulumiResource{
		URN:        "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
		Type:       "aws:ec2/instance:Instance",
		Operation:  "update",
		Outputs:    map[string]any{"availabilityZone": "us-east-1b", "instanceType": "stale"},
		Inputs:     map[string]any{"instanceType": "m5.large", "iops": 3000},
		OldInputs:  map[string]any{"instanceType": "t3.micro"},
		OldOutputs: map[string]any{"availabilityZone": "us-east-1a", "instanceType": "stale"},
	}

	descriptor, err := ingest.MapResource(resource)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{
		"availabilityZone": "us-east-1a",
		"instanceType":     "t3.micro",
	}, descriptor.OldProperties)
}

func TestMapResource_PreviewUpdateOldPropertiesComeFromOldState(t *testing.T) {
	t.Parallel()

	const unknown = "04da6b54-80e4-46f7-96ec-b56ff0331ba9"
	plan, err := ingest.ParsePulumiPlan([]byte(`{"steps":[{
		"op": "update",
		"urn": "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
		"oldState": {
			"type": "aws:ec2/instance:Instance",
			"urn": "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
			"inputs": {"instanceType": "t3.micro", "rootBlockDevice": {"volumeSize": 8}},
			"outputs": {
				"availabilityZone": "us-east-1a",
				"instanceType": "t3.micro",
				"rootBlockDevice": {"volumeId": "vol-old", "volumeSize": 8, "volumeType": "gp2"}
			}
		},
		"newState": {
			"type": "aws:ec2/instance:Instance",
			"urn": "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
			"inputs": {"instanceType": "m5.large", "rootBlockDevice": {"volumeSize": 100, "iops": 4000}},
			"outputs": {
				"availabilityZone": "us-east-1b",
				"instanceType": "m5.large",
				"rootBlockDevice": {"volumeId": "` + unknown + `", "volumeSize": 100, "iops": 4000}
			}
		}
	}]}`))
	require.NoError(t, err)
	resources := plan.GetResources()
	require.Len(t, resources, 1)

	descriptor, err := ingest.MapResource(resources[0])
	require.NoError(t, err)
	assert.Equal(t, map[string]any{
		"availabilityZone": "us-east-1a",
		"instanceType":     "t3.micro",
		"rootBlockDevice": map[string]any{
			"volumeId":   "vol-old",
			"volumeSize": float64(8),
			"volumeType": "gp2",
		},
	}, descriptor.OldProperties)
	assert.Equal(t, map[string]any{
		"availabilityZone": "us-east-1b",
		"instanceType":     "m5.large",
		"rootBlockDevice": map[string]any{
			"volumeId":   unknown,
			"volumeSize": float64(100),
			"iops":       float64(4000),
		},
	}, descriptor.Properties)
}

func TestMapResource_OldPropertiesWithoutOldOutputsAreOldInputs(t *testing.T) {
	t.Parallel()

	plan, err := ingest.ParsePulumiPlan([]byte(`{"steps":[{
		"op": "update",
		"urn": "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
		"oldState": {
			"type": "aws:ec2/instance:Instance",
			"urn": "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
			"inputs": {"instanceType": "t3.micro", "rootBlockDevice": {"volumeSize": 8}}
		},
		"newState": {
			"type": "aws:ec2/instance:Instance",
			"urn": "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
			"inputs": {"instanceType": "m5.large"},
			"outputs": {"availabilityZone": "us-east-1b", "rootBlockDevice": {"volumeId": "vol-new", "iops": 4000}}
		}
	}]}`))
	require.NoError(t, err)
	resources := plan.GetResources()
	require.Len(t, resources, 1)

	descriptor, err := ingest.MapResource(resources[0])
	require.NoError(t, err)
	assert.Equal(t, map[string]any{
		"instanceType":    "t3.micro",
		"rootBlockDevice": map[string]any{"volumeSize": float64(8)},
	}, descriptor.OldProperties)
}

func TestMapResource_ForwardIDWithoutProperties(t *testing.T) {
	t.Parallel()

	desc, err := ingest.MapResource(ingest.PulumiResource{
		URN:       "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
		Type:      "aws:ec2/instance:Instance",
		Operation: "delete",
		OldID:     "i-gone",
	})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"pulumi:cloudId": "i-gone"}, desc.Properties)
	assert.Nil(t, desc.OldProperties)
}

func TestMapResource_NoOldInputsLeavesOldPropertiesNil(t *testing.T) {
	t.Parallel()

	descriptor, err := ingest.MapResource(ingest.PulumiResource{
		URN:       "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
		Type:      "aws:ec2/instance:Instance",
		Operation: "create",
		Outputs:   map[string]any{"availabilityZone": "us-east-1a"},
		Inputs:    map[string]any{"instanceType": "m5.large"},
	})
	require.NoError(t, err)
	assert.Nil(t, descriptor.OldProperties)
}

// TestMapResource_ValidResource tests mapping a valid Pulumi resource to ResourceDescriptor.
func TestMapResource_ValidResource(t *testing.T) {
	t.Parallel()

	resource := ingest.PulumiResource{
		URN:      "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
		Type:     "aws:ec2/instance:Instance",
		Provider: "aws",
		Inputs: map[string]interface{}{
			"instanceType": "t3.micro",
			"ami":          "ami-12345678",
		},
	}

	descriptor, err := ingest.MapResource(resource)

	require.NoError(t, err)
	assert.Equal(t, "aws:ec2/instance:Instance", descriptor.Type)
	assert.Equal(t, "aws", descriptor.Provider)
	assert.Equal(t, "t3.micro", descriptor.Properties["instanceType"])
	assert.Equal(t, "ami-12345678", descriptor.Properties["ami"])
}

// TestMapResource_EmptyInputs tests mapping a resource with no inputs.
func TestMapResource_EmptyInputs(t *testing.T) {
	t.Parallel()

	resource := ingest.PulumiResource{
		URN:      "urn:pulumi:dev::app::aws:s3/bucket:Bucket::assets",
		Type:     "aws:s3/bucket:Bucket",
		Provider: "aws",
		Inputs:   map[string]interface{}{},
	}

	descriptor, err := ingest.MapResource(resource)

	require.NoError(t, err)
	assert.Equal(t, "aws:s3/bucket:Bucket", descriptor.Type)
	assert.Equal(t, "aws", descriptor.Provider)
	assert.Empty(t, descriptor.Properties)
}

// TestMapResource_NilInputs tests mapping a resource with nil inputs.
func TestMapResource_NilInputs(t *testing.T) {
	t.Parallel()

	resource := ingest.PulumiResource{
		URN:      "urn:pulumi:dev::app::aws:s3/bucket:Bucket::assets",
		Type:     "aws:s3/bucket:Bucket",
		Provider: "aws",
		Inputs:   nil,
	}

	descriptor, err := ingest.MapResource(resource)

	require.NoError(t, err)
	assert.Equal(t, "aws:s3/bucket:Bucket", descriptor.Type)
	assert.Equal(t, "aws", descriptor.Provider)
	assert.Empty(t, descriptor.Properties)
}

// TestMapResource_ComplexInputs tests mapping a resource with nested inputs.
func TestMapResource_ComplexInputs(t *testing.T) {
	t.Parallel()

	resource := ingest.PulumiResource{
		URN:      "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
		Type:     "aws:ec2/instance:Instance",
		Provider: "aws",
		Inputs: map[string]interface{}{
			"instanceType": "t3.micro",
			"tags": map[string]interface{}{
				"Name":        "Web Server",
				"Environment": "dev",
			},
			"blockDeviceMappings": []interface{}{
				map[string]interface{}{
					"deviceName": "/dev/sda1",
					"ebs": map[string]interface{}{
						"volumeSize": 30,
						"volumeType": "gp3",
					},
				},
			},
		},
	}

	descriptor, err := ingest.MapResource(resource)

	require.NoError(t, err)
	assert.Equal(t, "aws:ec2/instance:Instance", descriptor.Type)
	assert.Equal(t, "aws", descriptor.Provider)
	assert.Equal(t, "t3.micro", descriptor.Properties["instanceType"])

	// Verify nested structures are preserved as interface{}
	tags, ok := descriptor.Properties["tags"].(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, "Web Server", tags["Name"])
}

// TestMapResource_StringProperties tests that all properties are converted to strings.
func TestMapResource_StringProperties(t *testing.T) {
	t.Parallel()

	resource := ingest.PulumiResource{
		URN:      "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
		Type:     "aws:ec2/instance:Instance",
		Provider: "aws",
		Inputs: map[string]interface{}{
			"stringProp": "value",
			"intProp":    123,
			"floatProp":  45.67,
			"boolProp":   true,
		},
	}

	descriptor, err := ingest.MapResource(resource)

	require.NoError(t, err)
	// All properties should be present
	assert.Contains(t, descriptor.Properties, "stringProp")
	assert.Contains(t, descriptor.Properties, "intProp")
	assert.Contains(t, descriptor.Properties, "floatProp")
	assert.Contains(t, descriptor.Properties, "boolProp")
}

// TestMapResource_DifferentProviders tests mapping resources from different cloud providers.
func TestMapResource_DifferentProviders(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name             string
		resource         ingest.PulumiResource
		expectedProvider string
		expectedType     string
	}{
		{
			name: "AWS Resource",
			resource: ingest.PulumiResource{
				URN:      "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
				Type:     "aws:ec2/instance:Instance",
				Provider: "aws",
				Inputs:   map[string]interface{}{},
			},
			expectedProvider: "aws",
			expectedType:     "aws:ec2/instance:Instance",
		},
		{
			name: "Azure Resource",
			resource: ingest.PulumiResource{
				URN:      "urn:pulumi:dev::app::azure:compute/virtualMachine:VirtualMachine::vm",
				Type:     "azure:compute/virtualMachine:VirtualMachine",
				Provider: "azure",
				Inputs:   map[string]interface{}{},
			},
			expectedProvider: "azure",
			expectedType:     "azure:compute/virtualMachine:VirtualMachine",
		},
		{
			name: "GCP Resource",
			resource: ingest.PulumiResource{
				URN:      "urn:pulumi:dev::app::gcp:compute/instance:Instance::worker",
				Type:     "gcp:compute/instance:Instance",
				Provider: "gcp",
				Inputs:   map[string]interface{}{},
			},
			expectedProvider: "gcp",
			expectedType:     "gcp:compute/instance:Instance",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			descriptor, err := ingest.MapResource(tc.resource)

			require.NoError(t, err)
			assert.Equal(t, tc.expectedProvider, descriptor.Provider)
			assert.Equal(t, tc.expectedType, descriptor.Type)
		})
	}
}

// TestMapResources_MultipleResources tests mapping a slice of resources.
func TestMapResources_MultipleResources(t *testing.T) {
	t.Parallel()

	resources := []ingest.PulumiResource{
		{
			URN:      "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
			Type:     "aws:ec2/instance:Instance",
			Provider: "aws",
			Inputs: map[string]interface{}{
				"instanceType": "t3.micro",
			},
		},
		{
			URN:      "urn:pulumi:dev::app::aws:s3/bucket:Bucket::assets",
			Type:     "aws:s3/bucket:Bucket",
			Provider: "aws",
			Inputs: map[string]interface{}{
				"bucket": "my-bucket",
			},
		},
		{
			URN:      "urn:pulumi:dev::app::aws:rds/instance:Instance::db",
			Type:     "aws:rds/instance:Instance",
			Provider: "aws",
			Inputs: map[string]interface{}{
				"instanceClass": "db.t3.micro",
			},
		},
	}

	descriptors, err := ingest.MapResources(resources)

	require.NoError(t, err)
	require.Len(t, descriptors, 3)
	assert.Equal(t, "aws:ec2/instance:Instance", descriptors[0].Type)
	assert.Equal(t, "aws:s3/bucket:Bucket", descriptors[1].Type)
	assert.Equal(t, "aws:rds/instance:Instance", descriptors[2].Type)
}

// TestMapResources_EmptySlice tests mapping an empty resource slice.
func TestMapResources_EmptySlice(t *testing.T) {
	t.Parallel()

	resources := []ingest.PulumiResource{}

	descriptors, err := ingest.MapResources(resources)

	require.NoError(t, err)
	assert.Empty(t, descriptors)
}

// TestMapResources_NilSlice tests mapping a nil resource slice.
func TestMapResources_NilSlice(t *testing.T) {
	t.Parallel()

	var resources []ingest.PulumiResource

	descriptors, err := ingest.MapResources(resources)

	require.NoError(t, err)
	assert.Empty(t, descriptors)
}

// TestMapResources_PreservesOrder tests that resource order is maintained.
func TestMapResources_PreservesOrder(t *testing.T) {
	t.Parallel()

	resources := []ingest.PulumiResource{
		{
			URN:      "urn:pulumi:dev::app::aws:s3/bucket:Bucket::first",
			Type:     "aws:s3/bucket:Bucket",
			Provider: "aws",
			Inputs:   map[string]interface{}{},
		},
		{
			URN:      "urn:pulumi:dev::app::aws:s3/bucketPolicy:BucketPolicy::second",
			Type:     "aws:s3/bucketPolicy:BucketPolicy",
			Provider: "aws",
			Inputs:   map[string]interface{}{},
		},
		{
			URN:      "urn:pulumi:dev::app::aws:ec2/instance:Instance::third",
			Type:     "aws:ec2/instance:Instance",
			Provider: "aws",
			Inputs:   map[string]interface{}{},
		},
	}

	descriptors, err := ingest.MapResources(resources)

	require.NoError(t, err)
	require.Len(t, descriptors, 3)
	assert.Equal(t, "aws:s3/bucket:Bucket", descriptors[0].Type)
	assert.Equal(t, "aws:s3/bucketPolicy:BucketPolicy", descriptors[1].Type)
	assert.Equal(t, "aws:ec2/instance:Instance", descriptors[2].Type)
}

// TestMapResources_MixedProviders tests mapping resources from multiple providers.
func TestMapResources_MixedProviders(t *testing.T) {
	t.Parallel()

	resources := []ingest.PulumiResource{
		{
			URN:      "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
			Type:     "aws:ec2/instance:Instance",
			Provider: "aws",
			Inputs:   map[string]interface{}{},
		},
		{
			URN:      "urn:pulumi:dev::app::azure:compute/virtualMachine:VirtualMachine::vm",
			Type:     "azure:compute/virtualMachine:VirtualMachine",
			Provider: "azure",
			Inputs:   map[string]interface{}{},
		},
		{
			URN:      "urn:pulumi:dev::app::gcp:compute/instance:Instance::worker",
			Type:     "gcp:compute/instance:Instance",
			Provider: "gcp",
			Inputs:   map[string]interface{}{},
		},
	}

	descriptors, err := ingest.MapResources(resources)

	require.NoError(t, err)
	require.Len(t, descriptors, 3)
	assert.Equal(t, "aws", descriptors[0].Provider)
	assert.Equal(t, "azure", descriptors[1].Provider)
	assert.Equal(t, "gcp", descriptors[2].Provider)
}

// TestMapResources_VerifyDescriptorStructure tests that mapped descriptors have correct structure.
func TestMapResources_VerifyDescriptorStructure(t *testing.T) {
	t.Parallel()

	resources := []ingest.PulumiResource{
		{
			URN:      "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
			Type:     "aws:ec2/instance:Instance",
			Provider: "aws",
			Inputs: map[string]interface{}{
				"instanceType": "t3.micro",
				"ami":          "ami-12345",
			},
		},
	}

	descriptors, err := ingest.MapResources(resources)

	require.NoError(t, err)
	require.Len(t, descriptors, 1)

	descriptor := descriptors[0]
	assert.Equal(t, "aws:ec2/instance:Instance", descriptor.Type)
	assert.Equal(t, "aws", descriptor.Provider)
	assert.IsType(t, map[string]interface{}{}, descriptor.Properties)
	assert.Len(t, descriptor.Properties, 2)
}

// TestMapResource_ProviderExtraction tests provider extraction from resource type.
func TestMapResource_ProviderExtraction(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name             string
		resourceType     string
		expectedProvider string
	}{
		{
			name:             "AWS Provider",
			resourceType:     "aws:ec2/instance:Instance",
			expectedProvider: "aws",
		},
		{
			name:             "Azure Provider",
			resourceType:     "azure:compute/virtualMachine:VirtualMachine",
			expectedProvider: "azure",
		},
		{
			name:             "GCP Provider",
			resourceType:     "gcp:compute/instance:Instance",
			expectedProvider: "gcp",
		},
		{
			name:             "Kubernetes Provider",
			resourceType:     "kubernetes:core/v1:Service",
			expectedProvider: "kubernetes",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resource := ingest.PulumiResource{
				URN:      "urn:pulumi:dev::app::" + tc.resourceType + "::test",
				Type:     tc.resourceType,
				Provider: tc.expectedProvider,
				Inputs:   map[string]interface{}{},
			}

			descriptor, err := ingest.MapResource(resource)
			require.NoError(t, err)
			assert.Equal(t, tc.expectedProvider, descriptor.Provider)
		})
	}
}

// TestMapResource_VerifyEngineDescriptorType tests that mapped result is engine.ResourceDescriptor.
func TestMapResource_VerifyEngineDescriptorType(t *testing.T) {
	t.Parallel()

	resource := ingest.PulumiResource{
		URN:      "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
		Type:     "aws:ec2/instance:Instance",
		Provider: "aws",
		Inputs: map[string]interface{}{
			"instanceType": "t3.micro",
		},
	}

	descriptor, err := ingest.MapResource(resource)

	require.NoError(t, err)
	// Verify it's the correct type
	assert.IsType(t, engine.ResourceDescriptor{}, descriptor)
}

// TestMapResource_OutputsMergedWithInputs tests that Outputs are merged as base with Inputs overlay.
func TestMapResource_OutputsMergedWithInputs(t *testing.T) {
	t.Parallel()

	resource := ingest.PulumiResource{
		URN:      "urn:pulumi:dev::app::aws:ebs/volume:Volume::data",
		Type:     "aws:ebs/volume:Volume",
		Provider: "aws",
		Inputs: map[string]interface{}{
			"availabilityZone": "us-east-1a",
			"snapshotId":       "snap-012345",
		},
		Outputs: map[string]interface{}{
			"size": float64(100),
			"iops": float64(3000),
			"arn":  "arn:aws:ec2:us-east-1:123:volume/vol-abc",
		},
	}

	descriptor, err := ingest.MapResource(resource)

	require.NoError(t, err)
	// Inputs preserved
	assert.Equal(t, "us-east-1a", descriptor.Properties["availabilityZone"])
	assert.Equal(t, "snap-012345", descriptor.Properties["snapshotId"])
	// Outputs merged in
	assert.InDelta(t, float64(100), descriptor.Properties["size"], 1e-9)
	assert.InDelta(t, float64(3000), descriptor.Properties["iops"], 1e-9)
	assert.Equal(t, "arn:aws:ec2:us-east-1:123:volume/vol-abc", descriptor.Properties["arn"])
}

// TestMapResource_InputsOverrideOutputs tests that Inputs win on conflict with Outputs.
func TestMapResource_InputsOverrideOutputs(t *testing.T) {
	t.Parallel()

	resource := ingest.PulumiResource{
		URN:      "urn:pulumi:dev::app::aws:ec2/instance:Instance::resize",
		Type:     "aws:ec2/instance:Instance",
		Provider: "aws",
		Inputs: map[string]interface{}{
			"instanceType": "t3.large",
		},
		Outputs: map[string]interface{}{
			"instanceType": "t3.micro",
			"publicIp":     "54.1.2.3",
		},
	}

	descriptor, err := ingest.MapResource(resource)

	require.NoError(t, err)
	// Input value wins
	assert.Equal(t, "t3.large", descriptor.Properties["instanceType"])
	// Output-only value still present
	assert.Equal(t, "54.1.2.3", descriptor.Properties["publicIp"])
}

// TestMapResources_WithOutputs tests that MapResources handles Outputs on multiple resources.
func TestMapResources_WithOutputs(t *testing.T) {
	t.Parallel()

	resources := []ingest.PulumiResource{
		{
			URN:      "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
			Type:     "aws:ec2/instance:Instance",
			Provider: "aws",
			Inputs:   map[string]interface{}{"instanceType": "t3.micro"},
			Outputs:  map[string]interface{}{"publicIp": "10.0.0.1"},
		},
		{
			URN:      "urn:pulumi:dev::app::aws:ebs/volume:Volume::data",
			Type:     "aws:ebs/volume:Volume",
			Provider: "aws",
			Inputs:   map[string]interface{}{"availabilityZone": "us-east-1a"},
			Outputs:  map[string]interface{}{"size": float64(50)},
		},
	}

	descriptors, err := ingest.MapResources(resources)

	require.NoError(t, err)
	require.Len(t, descriptors, 2)

	// First resource: input + output merged
	assert.Equal(t, "t3.micro", descriptors[0].Properties["instanceType"])
	assert.Equal(t, "10.0.0.1", descriptors[0].Properties["publicIp"])

	// Second resource: input + output merged
	assert.Equal(t, "us-east-1a", descriptors[1].Properties["availabilityZone"])
	assert.InDelta(t, float64(50), descriptors[1].Properties["size"], 1e-9)
}

func TestReplacePlanBecomesOneDiffEntry(t *testing.T) {
	t.Parallel()

	const urn = "urn:pulumi:dev::app::aws:ec2/instance:Instance::web"
	data := []byte(`{
		"steps": [
			{"op": "create-replacement", "urn": "` + urn + `", "type": "aws:ec2/instance:Instance",
			 "oldState": {"id": "i-old", "type": "aws:ec2/instance:Instance", "urn": "` + urn + `",
			   "inputs": {"instanceType": "t3.micro"}},
			 "newState": {"type": "aws:ec2/instance:Instance", "urn": "` + urn + `",
			   "inputs": {"instanceType": "m5.large"}}},
			{"op": "replace", "urn": "` + urn + `", "type": "aws:ec2/instance:Instance",
			 "oldState": {"id": "i-old", "type": "aws:ec2/instance:Instance", "urn": "` + urn + `",
			   "inputs": {"instanceType": "t3.micro"}},
			 "newState": {"type": "aws:ec2/instance:Instance", "urn": "` + urn + `",
			   "inputs": {"instanceType": "m5.large"}}},
			{"op": "delete-replaced", "urn": "` + urn + `", "type": "aws:ec2/instance:Instance",
			 "oldState": {"id": "i-old", "type": "aws:ec2/instance:Instance", "urn": "` + urn + `",
			   "inputs": {"instanceType": "t3.micro"}}}
		]
	}`)

	plan, err := ingest.ParsePulumiPlan(data)
	require.NoError(t, err)
	resources, err := ingest.MapResources(plan.GetResources())
	require.NoError(t, err)
	require.Len(t, resources, 3)

	diff, err := engine.New(nil, nil).GetProjectedCostDiff(context.Background(), resources)
	require.NoError(t, err)

	require.Len(t, diff.Entries, 1)
	assert.Equal(t, urn, diff.Entries[0].ResourceID)
	assert.Equal(t, engine.DiffOperationUpdate, diff.Entries[0].Operation)
	assert.Equal(t, 1, diff.Summary.Updates)
	assert.Equal(t, 0, diff.Summary.Deletes)
}
