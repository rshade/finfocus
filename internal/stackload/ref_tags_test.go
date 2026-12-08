package stackload

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/ingest"
)

const (
	refGroupURN    = "urn:pulumi:dev::p::aws:autoscaling/group:Group::asg"
	refTemplateURN = "urn:pulumi:dev::p::aws:ec2/launchTemplate:LaunchTemplate::lt"
)

func refState() []ingest.StackExportResource {
	return []ingest.StackExportResource{
		{
			URN: refGroupURN, Type: "aws:autoscaling/group:Group", Custom: true,
			Inputs:               map[string]any{"desiredCapacity": float64(2), "region": "us-east-1"},
			PropertyDependencies: map[string][]string{"launchTemplate": {refTemplateURN}},
		},
		{
			URN: refTemplateURN, Type: "aws:ec2/launchTemplate:LaunchTemplate", Custom: true,
			Inputs: map[string]any{"instanceType": "p5.48xlarge", "region": "us-east-1"},
		},
	}
}

func TestRowsCarryRefTags(t *testing.T) {
	t.Parallel()
	snapshot := &Snapshot{
		RawState:    refState(),
		State:       convertStateResources(refState(), nil),
		StateStatus: Status{Loaded: true},
	}
	rows, err := snapshot.Rows(context.Background())
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, "p5.48xlarge", rows[0].RefTags["ref.launchTemplate.sku"])
	assert.Equal(t, "aws:ec2/launchTemplate:LaunchTemplate", rows[0].RefTags["ref.launchTemplate.type"])
	assert.Empty(t, rows[1].RefTags)
	assert.NotContains(t, rows[0].Properties, "ref.launchTemplate.sku", "tags stay off the row's own properties")

	deployed := snapshot.DeployedRows(context.Background())
	assert.Equal(t, rows[0].RefTags, deployed[0].RefTags)
}

func TestApplyRefTagsUsesPreviewTargets(t *testing.T) {
	t.Parallel()
	state := refState()[:1]
	plan := &ingest.PulumiPlan{Steps: []ingest.PulumiStep{{
		URN: refTemplateURN, Type: "aws:ec2/launchTemplate:LaunchTemplate", Op: "create",
		NewState: &ingest.PulumiState{Inputs: map[string]any{"instanceType": "p5.48xlarge", "region": "us-east-1"}},
	}}}
	base := &Snapshot{RawState: state, State: convertStateResources(state, nil), StateStatus: Status{Loaded: true}}
	snapshot := base.WithPlan(plan)
	rows, err := snapshot.Rows(context.Background())
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, "p5.48xlarge", rows[0].RefTags["ref.launchTemplate.sku"], "a preview-only create is a target")
}
