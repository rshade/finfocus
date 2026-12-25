package stackload

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/ingest"
	"github.com/rshade/finfocus/internal/proto"
)

const (
	testProviderURN  = "urn:pulumi:dev::app::pulumi:providers:aws::default_us-east-1"
	testProviderID   = "provider-id-123"
	testInstanceURN  = "urn:pulumi:dev::app::aws:ec2/instance:Instance::web"
	testProviderRef  = testProviderURN + "::" + testProviderID
	testInstanceType = "aws:ec2/instance:Instance"

	testExplicitProviderURN = "urn:pulumi:dev::app::pulumi:providers:aws::explicit"
)

func awsProviderResource(inputs map[string]any) ingest.StackExportResource {
	return ingest.StackExportResource{
		URN:    testProviderURN,
		Type:   "pulumi:providers:aws",
		Custom: true,
		ID:     testProviderID,
		Inputs: inputs,
	}
}

func regionlessInstance(provider string, inputs map[string]any) ingest.StackExportResource {
	props := map[string]any{"instanceType": "t3.micro", "subnetId": "subnet-1"}
	for k, v := range inputs {
		props[k] = v
	}
	return ingest.StackExportResource{
		URN:      testInstanceURN,
		Type:     testInstanceType,
		Custom:   true,
		ID:       "i-1",
		Provider: provider,
		Inputs:   props,
	}
}

func instanceDescriptor(t *testing.T, descriptors []engine.ResourceDescriptor) engine.ResourceDescriptor {
	t.Helper()
	return descriptorFor(t, descriptors, testInstanceURN)
}

func descriptorFor(t *testing.T, descriptors []engine.ResourceDescriptor, urn string) engine.ResourceDescriptor {
	t.Helper()
	for _, d := range descriptors {
		if d.ID == urn {
			return d
		}
	}
	require.Failf(t, "descriptor missing", "no descriptor for %s", urn)
	return engine.ResourceDescriptor{}
}

func resolvedRegion(d engine.ResourceDescriptor) string {
	props := make(map[string]string, len(d.Properties))
	for k, v := range d.Properties {
		if s, ok := v.(string); ok {
			props[k] = s
		}
	}
	_, region := proto.ResolveSKUAndRegion(context.Background(), d.Provider, d.Type, props)
	return region
}

func previewWithProvider(providerRegion string) *ingest.PulumiPlan {
	return &ingest.PulumiPlan{Steps: []ingest.PulumiStep{
		{
			Op:   "create",
			URN:  testExplicitProviderURN,
			Type: "pulumi:providers:aws",
			NewState: &ingest.PulumiState{
				Type:   "pulumi:providers:aws",
				URN:    testExplicitProviderURN,
				Inputs: map[string]any{"region": providerRegion},
			},
		},
		{
			Op:   "create",
			URN:  testInstanceURN,
			Type: testInstanceType,
			NewState: &ingest.PulumiState{
				Type:     testInstanceType,
				URN:      testInstanceURN,
				Provider: testExplicitProviderURN + "::" + proto.UnknownPulumiValue,
				Inputs:   map[string]any{"instanceType": "t3.micro", "subnetId": "subnet-1"},
			},
		},
	}}
}

func TestProviderRegionFromStateOverridesEnvironment(t *testing.T) {
	state := []ingest.StackExportResource{
		awsProviderResource(map[string]any{"region": "us-east-1"}),
		regionlessInstance(testProviderRef, nil),
	}
	snapshot := &Snapshot{RawState: state, StateStatus: Status{Loaded: true}}

	for name, descriptors := range map[string][]engine.ResourceDescriptor{
		"deployed":  snapshot.DeployedDescriptors(),
		"inventory": snapshot.Descriptors(),
		"actual":    snapshot.ActualDescriptors(),
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("AWS_REGION", "us-west-2")
			desc := instanceDescriptor(t, descriptors)
			assert.Equal(t, "us-east-1", desc.Properties[proto.ProviderRegionProperty])
			assert.Equal(t, "us-east-1", resolvedRegion(desc))
		})
	}
}

func TestProviderRegionResolutionPrecedence(t *testing.T) {
	cases := []struct {
		name       string
		provider   string
		inputs     map[string]any
		wantRegion string
	}{
		{name: "provider region", provider: testProviderRef, wantRegion: "us-east-1"},
		{
			name:       "explicit region wins",
			provider:   testProviderRef,
			inputs:     map[string]any{"region": "us-west-2"},
			wantRegion: "us-west-2",
		},
		{
			name:       "availability zone wins",
			provider:   testProviderRef,
			inputs:     map[string]any{"availabilityZone": "us-west-2a"},
			wantRegion: "us-west-2",
		},
		{
			name:       "arn wins",
			provider:   testProviderRef,
			inputs:     map[string]any{"arn": "arn:aws:ec2:us-west-2:123456789012:instance/i-1"},
			wantRegion: "us-west-2",
		},
		{
			name:       "missing provider resource falls back to environment",
			provider:   "urn:pulumi:dev::app::pulumi:providers:aws::gone::x",
			wantRegion: "us-west-2",
		},
		{name: "no provider reference falls back to environment", wantRegion: "us-west-2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AWS_REGION", "us-west-2")
			state := []ingest.StackExportResource{
				awsProviderResource(map[string]any{"region": "us-east-1"}),
				regionlessInstance(tc.provider, tc.inputs),
			}
			desc := instanceDescriptor(t, (&Snapshot{RawState: state}).DeployedDescriptors())
			assert.Equal(t, tc.wantRegion, resolvedRegion(desc))
		})
	}
}

func TestProviderRegionFromPreviewOnlyCreate(t *testing.T) {
	t.Parallel()
	snapshot := (&Snapshot{}).WithPlan(previewWithProvider("us-east-1"))

	desc := instanceDescriptor(t, snapshot.Descriptors())
	assert.Equal(t, "us-east-1", desc.Properties[proto.ProviderRegionProperty])
	require.Len(t, snapshot.Steps, 2)
	assert.Equal(t, "us-east-1", snapshot.Steps[1].ProjectedProperties[proto.ProviderRegionProperty])
}

func TestProviderRegionScope(t *testing.T) {
	t.Parallel()
	secret := map[string]any{"4dabf18193072939515e22adb298388d": "1", "ciphertext": "cipher"}
	azureURN := "urn:pulumi:dev::app::azure-native:compute:VirtualMachine::vm"
	cases := []struct {
		name      string
		providers []ingest.StackExportResource
		resource  ingest.StackExportResource
		wantSet   bool
	}{
		{
			name:      "aws region from the provider",
			providers: []ingest.StackExportResource{awsProviderResource(map[string]any{"region": "us-east-1"})},
			resource:  regionlessInstance(testProviderRef, nil),
			wantSet:   true,
		},
		{
			name: "provider output region is used when its inputs name none",
			providers: []ingest.StackExportResource{{
				URN: testProviderURN, Type: "pulumi:providers:aws", Custom: true, ID: testProviderID,
				Outputs: map[string]any{"region": "us-east-1"},
			}},
			resource: regionlessInstance(testProviderRef, nil),
			wantSet:  true,
		},
		{
			name:      "secret provider region is ignored",
			providers: []ingest.StackExportResource{awsProviderResource(map[string]any{"region": secret})},
			resource:  regionlessInstance(testProviderRef, nil),
		},
		{
			name: "unknown provider region is ignored",
			providers: []ingest.StackExportResource{
				awsProviderResource(map[string]any{"region": proto.UnknownPulumiValue}),
			},
			resource: regionlessInstance(testProviderRef, nil),
		},
		{
			name: "azure provider region does not reach an aws resource",
			providers: []ingest.StackExportResource{{
				URN: testProviderURN, Type: "pulumi:providers:azure-native", Custom: true, ID: testProviderID,
				Inputs: map[string]any{"region": "eastus"},
			}},
			resource: regionlessInstance(testProviderRef, nil),
		},
		{
			name:      "non-aws resource is unaffected",
			providers: []ingest.StackExportResource{awsProviderResource(map[string]any{"region": "us-east-1"})},
			resource: ingest.StackExportResource{
				URN: azureURN, Type: "azure-native:compute:VirtualMachine", Custom: true, ID: "vm-1",
				Provider: testProviderRef, Inputs: map[string]any{"vmSize": "Standard_B1s"},
			},
			wantSet: false,
		},
		{
			name:      "aws resource naming its own region is still annotated, and the adapter prefers its region",
			providers: []ingest.StackExportResource{awsProviderResource(map[string]any{"region": "us-east-1"})},
			resource:  regionlessInstance(testProviderRef, map[string]any{"region": "us-west-2"}),
			wantSet:   true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			state := append(append([]ingest.StackExportResource{}, tc.providers...), tc.resource)
			desc := descriptorFor(t, (&Snapshot{RawState: state}).DeployedDescriptors(), tc.resource.URN)
			_, isSet := desc.Properties[proto.ProviderRegionProperty]
			assert.Equal(t, tc.wantSet, isSet)
		})
	}
}

func TestProviderRegionChangesProjectedCacheKey(t *testing.T) {
	t.Parallel()
	keyFor := func(region string) string {
		state := []ingest.StackExportResource{
			awsProviderResource(map[string]any{"region": region}),
			regionlessInstance(testProviderRef, nil),
		}
		desc := instanceDescriptor(t, (&Snapshot{RawState: state}).DeployedDescriptors())
		key, err := engine.ProjectedResourceCacheKey(desc)
		require.NoError(t, err)
		return key
	}
	east := keyFor("us-east-1")
	assert.Equal(t, east, keyFor("us-east-1"))
	assert.NotEqual(t, east, keyFor("us-west-2"))
}

func TestProviderRegionIsNotShownAsAnInput(t *testing.T) {
	t.Parallel()
	state := []ingest.StackExportResource{
		awsProviderResource(map[string]any{"region": "us-east-1"}),
		regionlessInstance(testProviderRef, nil),
	}
	desc := instanceDescriptor(t, (&Snapshot{RawState: state}).DeployedDescriptors())
	require.Contains(t, desc.Properties, proto.ProviderRegionProperty)

	attrs := engine.BuildAttributes(context.Background(), desc.Properties)
	assert.NotContains(t, attrs.AsMap(), proto.ProviderRegionProperty)
	assert.NotContains(t, attrs.AsMap(), "region")
}

func TestProviderRegionDeployedStateIgnoresPreviewProviderChange(t *testing.T) {
	t.Parallel()
	state := []ingest.StackExportResource{
		awsProviderResource(map[string]any{"region": "us-east-1"}),
		regionlessInstance(testProviderRef, nil),
	}
	plan := &ingest.PulumiPlan{Steps: []ingest.PulumiStep{{
		Op:   "update",
		URN:  testProviderURN,
		Type: "pulumi:providers:aws",
		NewState: &ingest.PulumiState{
			Type: "pulumi:providers:aws", URN: testProviderURN,
			Inputs: map[string]any{"region": "us-west-2"},
		},
	}}}
	snapshot := loadedSnapshot(state).WithPlan(plan)

	assert.Equal(
		t,
		"us-east-1",
		instanceDescriptor(t, snapshot.DeployedDescriptors()).Properties[proto.ProviderRegionProperty],
	)
	assert.Equal(t, "us-west-2", instanceDescriptor(t, snapshot.Descriptors()).Properties[proto.ProviderRegionProperty])
	require.Len(t, snapshot.State, 2)
	assert.Equal(t, "us-east-1", snapshot.State[1].Properties[proto.ProviderRegionProperty])
}

func TestProviderRegionSkipsDeleteSteps(t *testing.T) {
	t.Parallel()
	state := []ingest.StackExportResource{
		awsProviderResource(map[string]any{"region": "us-east-1"}),
		regionlessInstance(testProviderRef, nil),
	}
	plan := &ingest.PulumiPlan{Steps: []ingest.PulumiStep{{
		Op:   "delete",
		URN:  testInstanceURN,
		Type: testInstanceType,
		OldState: &ingest.PulumiState{
			Type:     testInstanceType,
			URN:      testInstanceURN,
			Provider: testProviderRef,
			Inputs:   map[string]any{"instanceType": "t3.micro"},
		},
	}}}
	snapshot := (&Snapshot{RawState: state, StateStatus: Status{Loaded: true}}).WithPlan(plan)

	require.Len(t, snapshot.Steps, 1)
	assert.Nil(t, snapshot.Steps[0].ProjectedProperties)
}

const (
	testWestProviderURN = "urn:pulumi:dev::app::pulumi:providers:aws::west"
	testWestProviderRef = testWestProviderURN + "::west-id"
)

func instanceState(provider string, inputs map[string]any) *ingest.PulumiState {
	return &ingest.PulumiState{Type: testInstanceType, URN: testInstanceURN, Provider: provider, Inputs: inputs}
}

func westProviderCreate() ingest.PulumiStep {
	return ingest.PulumiStep{
		Op:  "create",
		URN: testWestProviderURN,
		NewState: &ingest.PulumiState{
			Type: "pulumi:providers:aws", URN: testWestProviderURN,
			Inputs: map[string]any{"region": "us-west-2"},
		},
	}
}

func loadedSnapshot(state []ingest.StackExportResource) *Snapshot {
	return &Snapshot{RawState: state, State: convertStateResources(state, nil), StateStatus: Status{Loaded: true}}
}

func eastState() []ingest.StackExportResource {
	return []ingest.StackExportResource{
		awsProviderResource(map[string]any{"region": "us-east-1"}),
		regionlessInstance(testProviderRef, nil),
	}
}

func TestProviderRegionBeforeSideUsesOldProvider(t *testing.T) {
	tagged := map[string]any{"instanceType": "t3.micro", "tags": map[string]any{"team": "a"}}
	plain := map[string]any{"instanceType": "t3.micro"}
	cases := []struct {
		name      string
		state     []ingest.StackExportResource
		steps     []ingest.PulumiStep
		wantAfter string
		wantOld   string
	}{
		{
			name:  "tag-only update keeps the provider region on both sides",
			state: eastState(),
			steps: []ingest.PulumiStep{{
				Op: "update", URN: testInstanceURN,
				OldState: instanceState(testProviderRef, plain),
				NewState: instanceState(testProviderRef, tagged),
			}},
			wantAfter: "us-east-1",
			wantOld:   "us-east-1",
		},
		{
			name:  "move to another provider prices each side in its own region",
			state: eastState(),
			steps: []ingest.PulumiStep{
				westProviderCreate(),
				{
					Op: "update", URN: testInstanceURN,
					OldState: instanceState(testProviderRef, plain),
					NewState: instanceState(testWestProviderRef, plain),
				},
			},
			wantAfter: "us-west-2",
			wantOld:   "us-east-1",
		},
		{
			name:  "replacement takes the new provider forward and the old one back",
			state: eastState(),
			steps: []ingest.PulumiStep{
				westProviderCreate(),
				{
					Op: "create-replacement", URN: testInstanceURN,
					OldState: instanceState(testProviderRef, plain),
					NewState: instanceState(testWestProviderRef, plain),
				},
				{
					Op: "replace", URN: testInstanceURN,
					OldState: instanceState(testProviderRef, plain),
					NewState: instanceState(testWestProviderRef, plain),
				},
				{Op: "delete-replaced", URN: testInstanceURN, OldState: instanceState(testProviderRef, plain)},
			},
			wantAfter: "us-west-2",
			wantOld:   "us-east-1",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AWS_REGION", "us-west-2")
			snapshot := loadedSnapshot(tc.state).WithPlan(&ingest.PulumiPlan{Steps: tc.steps})
			desc := instanceDescriptor(t, engine.CollapseReplacements(snapshot.Descriptors()))
			assert.Equal(t, tc.wantAfter, resolvedRegion(desc))
			before := desc
			before.Properties = desc.OldProperties
			assert.Equal(t, tc.wantOld, resolvedRegion(before))

			rows, err := snapshot.Rows(context.Background())
			require.NoError(t, err)
			row := rowFor(t, rows, testInstanceURN)
			assert.Equal(t, tc.wantOld, row.Properties[proto.ProviderRegionProperty], "current stays deployed")
			assert.Equal(t, tc.wantAfter, row.ProjectedProperties[proto.ProviderRegionProperty])
		})
	}
}

func TestProviderRegionDeleteUsesDeployedProvider(t *testing.T) {
	t.Setenv("AWS_REGION", "us-west-2")
	plan := &ingest.PulumiPlan{Steps: []ingest.PulumiStep{
		{
			Op: "update", URN: testProviderURN,
			OldState: &ingest.PulumiState{
				Type: "pulumi:providers:aws", URN: testProviderURN, Inputs: map[string]any{"region": "us-east-1"},
			},
			NewState: &ingest.PulumiState{
				Type: "pulumi:providers:aws", URN: testProviderURN, Inputs: map[string]any{"region": "eu-west-1"},
			},
		},
		{
			Op: "delete", URN: testInstanceURN,
			OldState: instanceState(testProviderRef, map[string]any{"instanceType": "t3.micro"}),
		},
	}}
	snapshot := loadedSnapshot(eastState()).WithPlan(plan)

	desc := instanceDescriptor(t, snapshot.Descriptors())
	assert.Equal(t, "us-east-1", resolvedRegion(desc))
}

func TestProviderRegionClearedWhenPreviewMakesItUnknown(t *testing.T) {
	t.Setenv("AWS_REGION", "us-west-2")
	plan := &ingest.PulumiPlan{Steps: []ingest.PulumiStep{{
		Op: "update", URN: testProviderURN,
		NewState: &ingest.PulumiState{
			Type: "pulumi:providers:aws", URN: testProviderURN,
			Inputs: map[string]any{"region": proto.UnknownPulumiValue},
		},
	}}}
	snapshot := loadedSnapshot(eastState()).WithPlan(plan)

	desc := instanceDescriptor(t, snapshot.Descriptors())
	assert.NotContains(t, desc.Properties, proto.ProviderRegionProperty)
	assert.Equal(t, "us-west-2", resolvedRegion(desc))
	deployed := instanceDescriptor(t, snapshot.DeployedDescriptors())
	assert.Equal(t, "us-east-1", deployed.Properties[proto.ProviderRegionProperty])
}

func TestProviderRegionRejectedInputDoesNotFallBackToOutput(t *testing.T) {
	t.Parallel()
	secret := map[string]any{"4dabf18193072939515e22adb298388d": "1", "ciphertext": "cipher"}
	cases := []struct {
		name   string
		inputs map[string]any
		want   string
	}{
		{name: "absent input uses output", inputs: map[string]any{}, want: "us-east-1"},
		{name: "valid input wins", inputs: map[string]any{"region": "eu-west-1"}, want: "eu-west-1"},
		{name: "unknown input", inputs: map[string]any{"region": proto.UnknownPulumiValue}},
		{name: "secret input", inputs: map[string]any{"region": secret}},
		{name: "non-string input", inputs: map[string]any{"region": 42}},
		{name: "blank input", inputs: map[string]any{"region": ""}},
		{name: "whitespace input", inputs: map[string]any{"region": "  "}},
		{name: "blinded secret input", inputs: map[string]any{"region": "[secret]"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := AWSProviderRegion("pulumi:providers:aws", tc.inputs, map[string]any{"region": "us-east-1"})
			assert.Equal(t, tc.want, got)
		})
	}
}

func rowFor(t *testing.T, rows []engine.OverviewRow, urn string) engine.OverviewRow {
	t.Helper()
	for _, row := range rows {
		if row.URN == urn {
			return row
		}
	}
	require.Failf(t, "row missing", "no row for %s", urn)
	return engine.OverviewRow{}
}

func TestProviderRegionUsesStepProviderWhenNewStateHasNone(t *testing.T) {
	t.Parallel()
	westURN := "urn:pulumi:dev::app::pulumi:providers:aws::west"
	westRef := westURN + "::provider-id-west"
	state := []ingest.StackExportResource{
		awsProviderResource(map[string]any{"region": "us-east-1"}),
		{URN: westURN, Type: "pulumi:providers:aws", Custom: true, ID: "provider-id-west",
			Inputs: map[string]any{"region": "us-west-2"}},
		regionlessInstance(testProviderRef, nil),
	}
	plan := &ingest.PulumiPlan{Steps: []ingest.PulumiStep{{
		Op:       "update",
		URN:      testInstanceURN,
		Type:     testInstanceType,
		Provider: westRef,
		NewState: &ingest.PulumiState{
			Type:   testInstanceType,
			URN:    testInstanceURN,
			Inputs: map[string]any{"instanceType": "t3.micro", "subnetId": "subnet-1"},
		},
	}}}
	snapshot := (&Snapshot{RawState: state, StateStatus: Status{Loaded: true}}).WithPlan(plan)

	desc := instanceDescriptor(t, snapshot.Descriptors())
	assert.Equal(t, "us-west-2", desc.Properties[proto.ProviderRegionProperty])
}

const (
	v6PreviewFixture    = "testdata/preview-aws-v6-config-region.json"
	v6WebDefaultURN     = "urn:pulumi:dev::p2190v6::aws:ec2/instance:Instance::webDefault"
	v6WebExplicitURN    = "urn:pulumi:dev::p2190v6::aws:ec2/instance:Instance::webExplicit"
	v6VolDefaultURN     = "urn:pulumi:dev::p2190v6::aws:ebs/volume:Volume::volDefault"
	testDefaultProvider = "urn:pulumi:dev::app::pulumi:providers:aws::default_6_45_0::" + proto.UnknownPulumiValue
)

func loadV6Preview(t *testing.T) *ingest.PulumiPlan {
	t.Helper()
	data, err := os.ReadFile(v6PreviewFixture)
	require.NoError(t, err)
	plan, err := ingest.ParsePulumiPlan(data)
	require.NoError(t, err)
	return plan
}

// planWithConfig builds a preview through the JSON parser, as Pulumi's output
// reaches core, with config as the preview's top-level config block.
func planWithConfig(t *testing.T, config map[string]any, steps ...ingest.PulumiStep) *ingest.PulumiPlan {
	t.Helper()
	if steps == nil {
		steps = []ingest.PulumiStep{}
	}
	data, err := json.Marshal(map[string]any{"config": config, "steps": steps})
	require.NoError(t, err)
	plan, err := ingest.ParsePulumiPlan(data)
	require.NoError(t, err)
	return plan
}

func defaultProviderInstanceCreate() ingest.PulumiStep {
	return ingest.PulumiStep{
		Op:       "create",
		URN:      testInstanceURN,
		NewState: instanceState(testDefaultProvider, map[string]any{"instanceType": "t3.micro"}),
	}
}

func stepProperties(t *testing.T, steps []engine.PlanStep, urn string) map[string]any {
	t.Helper()
	for _, step := range steps {
		if step.URN == urn {
			return step.ProjectedProperties
		}
	}
	require.Failf(t, "step missing", "no step for %s", urn)
	return nil
}

func TestProviderRegionFallsBackToStackConfig(t *testing.T) {
	for _, env := range []string{"", "eu-west-1"} {
		t.Run("AWS_REGION="+env, func(t *testing.T) {
			t.Setenv("AWS_REGION", env)
			t.Setenv("AWS_DEFAULT_REGION", "")
			snapshot := (&Snapshot{}).WithPlan(loadV6Preview(t))
			descriptors := snapshot.Descriptors()

			for urn, want := range map[string]string{
				v6WebDefaultURN:  "us-west-2",
				v6WebExplicitURN: "us-west-2",
				v6VolDefaultURN:  "us-east-1",
			} {
				assert.Equal(t, want, resolvedRegion(descriptorFor(t, descriptors, urn)), urn)
			}
			assert.Equal(
				t,
				"us-west-2",
				stepProperties(t, snapshot.Steps, v6WebDefaultURN)[proto.ProviderRegionProperty],
			)
		})
	}
}

func TestProviderRegionBeatsStackConfig(t *testing.T) {
	t.Parallel()
	config := map[string]any{"aws:region": "us-west-2"}

	t.Run("explicit provider step", func(t *testing.T) {
		t.Parallel()
		snapshot := (&Snapshot{}).WithPlan(planWithConfig(t, config, previewWithProvider("ap-south-1").Steps...))
		desc := instanceDescriptor(t, snapshot.Descriptors())
		assert.Equal(t, "ap-south-1", desc.Properties[proto.ProviderRegionProperty])
		assert.Equal(t, "ap-south-1", stepProperties(t, snapshot.Steps, testInstanceURN)[proto.ProviderRegionProperty])
	})

	t.Run("provider in state", func(t *testing.T) {
		t.Parallel()
		snapshot := loadedSnapshot(eastState()).WithPlan(planWithConfig(t, config))
		desc := instanceDescriptor(t, snapshot.Descriptors())
		assert.Equal(t, "us-east-1", desc.Properties[proto.ProviderRegionProperty])
	})
}

func TestProviderRegionStackConfigRejectedValues(t *testing.T) {
	t.Parallel()
	secret := map[string]any{"4dabf18193072939515e22adb298388d": "1", "ciphertext": "cipher"}
	cases := []struct {
		name   string
		config map[string]any
		steps  []ingest.PulumiStep
		want   string
	}{
		{name: "blinded secret", config: map[string]any{"aws:region": "[secret]"}},
		{name: "blank", config: map[string]any{"aws:region": ""}},
		{name: "whitespace", config: map[string]any{"aws:region": "  "}},
		{name: "non-string", config: map[string]any{"aws:region": 42}},
		{name: "unknown", config: map[string]any{"aws:region": proto.UnknownPulumiValue}},
		{name: "secret envelope", config: map[string]any{"aws:region": secret}},
		{name: "no config and no provider"},
		{
			name:  "blinded secret provider region and no config",
			steps: previewWithProvider("[secret]").Steps,
		},
		{
			name:   "blinded secret provider region falls back to config",
			config: map[string]any{"aws:region": "us-west-2"},
			steps:  previewWithProvider("[secret]").Steps,
			want:   "us-west-2",
		},
		{
			name:   "unknown provider region falls back to config",
			config: map[string]any{"aws:region": "us-west-2"},
			steps:  previewWithProvider(proto.UnknownPulumiValue).Steps,
			want:   "us-west-2",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			steps := tc.steps
			if steps == nil {
				steps = []ingest.PulumiStep{defaultProviderInstanceCreate()}
			}
			snapshot := (&Snapshot{}).WithPlan(planWithConfig(t, tc.config, steps...))
			desc := instanceDescriptor(t, snapshot.Descriptors())
			got, _ := desc.Properties[proto.ProviderRegionProperty].(string)
			assert.Equal(t, tc.want, got)
			got, _ = stepProperties(t, snapshot.Steps, testInstanceURN)[proto.ProviderRegionProperty].(string)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestProviderRegionStackConfigStaysOffTheBeforeSide(t *testing.T) {
	t.Parallel()
	config := map[string]any{"aws:region": "us-west-2"}
	plain := map[string]any{"instanceType": "t3.micro"}

	update := planWithConfig(t, config, ingest.PulumiStep{
		Op: "update", URN: testInstanceURN,
		OldState: instanceState(testDefaultProvider, plain),
		NewState: instanceState(testDefaultProvider, map[string]any{"instanceType": "t3.small"}),
	})
	desc := instanceDescriptor(t, (&Snapshot{}).WithPlan(update).Descriptors())
	assert.NotContains(t, desc.OldProperties, proto.ProviderRegionProperty)
	assert.Equal(t, "us-west-2", desc.Properties[proto.ProviderRegionProperty])

	deletion := planWithConfig(t, config, ingest.PulumiStep{
		Op: "delete", URN: testInstanceURN, OldState: instanceState(testDefaultProvider, plain),
	})
	desc = instanceDescriptor(t, (&Snapshot{}).WithPlan(deletion).Descriptors())
	assert.NotContains(t, desc.Properties, proto.ProviderRegionProperty)
}

func TestProviderRegionStackConfigChangesProjectedCacheKey(t *testing.T) {
	t.Parallel()
	keyFor := func(region string) string {
		plan := planWithConfig(t, map[string]any{"aws:region": region}, defaultProviderInstanceCreate())
		desc := instanceDescriptor(t, (&Snapshot{}).WithPlan(plan).Descriptors())
		key, err := engine.ProjectedResourceCacheKey(desc)
		require.NoError(t, err)
		return key
	}
	east := keyFor("us-east-1")
	assert.Equal(t, east, keyFor("us-east-1"))
	assert.NotEqual(t, east, keyFor("us-west-2"))
}

func TestProviderRegionStackConfigStaysOutOfDeployedState(t *testing.T) {
	t.Parallel()
	state := []ingest.StackExportResource{
		awsProviderResource(map[string]any{}),
		regionlessInstance(testProviderRef, nil),
	}
	snapshot := loadedSnapshot(state).WithPlan(planWithConfig(t, map[string]any{"aws:region": "us-west-2"}))

	deployed := instanceDescriptor(t, snapshot.DeployedDescriptors())
	assert.NotContains(t, deployed.Properties, proto.ProviderRegionProperty)
	require.Len(t, snapshot.State, 2)
	assert.NotContains(t, snapshot.State[1].Properties, proto.ProviderRegionProperty)
	assert.Equal(t, "us-west-2", instanceDescriptor(t, snapshot.Descriptors()).Properties[proto.ProviderRegionProperty])
}

const (
	testNativeInstanceType = "aws-native:ec2:Instance"
	testNativeInstanceURN  = "urn:pulumi:dev::app::" + testNativeInstanceType + "::native"
	testNativeProvider     = "urn:pulumi:dev::app::pulumi:providers:aws-native::default_1_20_0::" +
		proto.UnknownPulumiValue
)

func TestProviderRegionStackConfigPerPackage(t *testing.T) {
	t.Parallel()
	nativeCreate := ingest.PulumiStep{
		Op:  "create",
		URN: testNativeInstanceURN,
		NewState: &ingest.PulumiState{
			Type: testNativeInstanceType, URN: testNativeInstanceURN, Provider: testNativeProvider,
			Inputs: map[string]any{"instanceType": "t3.micro"},
		},
	}
	cases := []struct {
		name   string
		urn    string
		config map[string]any
		want   string
	}{
		{
			name:   "aws-native uses aws-native:region over aws:region",
			urn:    testNativeInstanceURN,
			config: map[string]any{"aws-native:region": "eu-central-1", "aws:region": "us-west-2"},
			want:   "eu-central-1",
		},
		{
			name:   "aws-native falls back to aws:region",
			urn:    testNativeInstanceURN,
			config: map[string]any{"aws:region": "us-west-2"},
			want:   "us-west-2",
		},
		{
			name:   "aws-native rejected aws-native:region does not fall back",
			urn:    testNativeInstanceURN,
			config: map[string]any{"aws-native:region": "[secret]", "aws:region": "us-west-2"},
		},
		{
			name:   "aws ignores aws-native:region",
			urn:    testInstanceURN,
			config: map[string]any{"aws-native:region": "eu-central-1"},
		},
		{
			name:   "aws uses aws:region when both are set",
			urn:    testInstanceURN,
			config: map[string]any{"aws-native:region": "eu-central-1", "aws:region": "us-west-2"},
			want:   "us-west-2",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			plan := planWithConfig(t, tc.config, defaultProviderInstanceCreate(), nativeCreate)
			snapshot := (&Snapshot{}).WithPlan(plan)
			desc := descriptorFor(t, snapshot.Descriptors(), tc.urn)
			got, _ := desc.Properties[proto.ProviderRegionProperty].(string)
			assert.Equal(t, tc.want, got)
			got, _ = stepProperties(t, snapshot.Steps, tc.urn)[proto.ProviderRegionProperty].(string)
			assert.Equal(t, tc.want, got)
		})
	}
}

// TestUniqueDeployedDescriptors_RegionOfTheKeptCopy covers a resource that moved
// to another provider while its old copy still waits for deletion.
func TestUniqueDeployedDescriptors_RegionOfTheKeptCopy(t *testing.T) {
	t.Parallel()

	west := ingest.StackExportResource{
		URN: testExplicitProviderURN, Type: "pulumi:providers:aws", Custom: true, ID: "west",
		Inputs: map[string]any{"region": "us-west-2"},
	}
	live := regionlessInstance(testExplicitProviderURN+"::west", nil)
	old := regionlessInstance(testProviderRef, nil)
	old.ID, old.Delete = "i-old", true
	snapshot := &Snapshot{RawState: []ingest.StackExportResource{
		awsProviderResource(map[string]any{"region": "us-east-1"}), west, live, old,
	}}

	kept := instanceDescriptor(t, snapshot.UniqueDeployedDescriptors())
	assert.Equal(t, "us-west-2", kept.Properties[proto.ProviderRegionProperty])
}
