package stackload

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/ingest"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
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

func TestApplyRefTagsBaselineKeepsDeployedReference(t *testing.T) {
	t.Parallel()
	const newTemplateURN = "urn:pulumi:dev::p::aws:ec2/launchTemplate:LaunchTemplate::lt2"
	state := refState()
	plan := &ingest.PulumiPlan{Steps: []ingest.PulumiStep{
		{
			URN: newTemplateURN, Type: "aws:ec2/launchTemplate:LaunchTemplate", Op: "create",
			NewState: &ingest.PulumiState{Inputs: map[string]any{"instanceType": "m5.large", "region": "us-east-1"}},
		},
		{
			URN: refGroupURN, Type: "aws:autoscaling/group:Group", Op: "update",
			OldState: &ingest.PulumiState{Inputs: map[string]any{"desiredCapacity": float64(2)}},
			NewState: &ingest.PulumiState{
				Inputs:               map[string]any{"desiredCapacity": float64(2), "region": "us-east-1"},
				PropertyDependencies: map[string][]string{"launchTemplate": {newTemplateURN}},
			},
		},
	}}
	base := &Snapshot{RawState: state, State: convertStateResources(state, nil), StateStatus: Status{Loaded: true}}
	rows, err := base.WithPlan(plan).Rows(context.Background())
	require.NoError(t, err)

	var group engine.OverviewRow
	for _, row := range rows {
		if row.URN == refGroupURN {
			group = row
		}
	}
	require.NotEmpty(t, group.URN)
	assert.Equal(t, "m5.large", group.RefTags["ref.launchTemplate.sku"], "the preview points at the new template")
	assert.Equal(t, "p5.48xlarge", group.BaselineRefTags["ref.launchTemplate.sku"],
		"the baseline keeps the deployed one")
}

func TestApplyRefTagsResolvesTargetsThePreviewOmits(t *testing.T) {
	t.Parallel()
	state := refState()
	plan := &ingest.PulumiPlan{Steps: []ingest.PulumiStep{{
		URN: refGroupURN, Type: "aws:autoscaling/group:Group", Op: "update",
		OldState: &ingest.PulumiState{Inputs: map[string]any{"desiredCapacity": float64(2)}},
		NewState: &ingest.PulumiState{
			Inputs:               map[string]any{"desiredCapacity": float64(3), "region": "us-east-1"},
			PropertyDependencies: map[string][]string{"launchTemplate": {refTemplateURN}},
		},
	}}}
	base := &Snapshot{RawState: state, State: convertStateResources(state, nil), StateStatus: Status{Loaded: true}}
	rows, err := base.WithPlan(plan).Rows(context.Background())
	require.NoError(t, err)
	found := false
	for _, row := range rows {
		if row.URN != refGroupURN {
			continue
		}
		found = true
		assert.Equal(t, "p5.48xlarge", row.BaselineRefTags["ref.launchTemplate.sku"])
		assert.Equal(t, "p5.48xlarge", row.RefTags["ref.launchTemplate.sku"],
			"an unchanged target missing from the preview counts on both sides")
		attrs := engine.BuildAttributes(context.Background(), row.RefTags)
		instanceType, ok := pluginsdk.AttributeValue(attrs, "ref.launchTemplate.instanceType")
		require.True(t, ok)
		assert.Equal(t, "p5.48xlarge", instanceType.GetStringValue())
	}
	assert.True(t, found)
}

// refSKUClient prices a group at 100 per instance once it sees the launch
// template's instance type, and at 1 per instance without it.
type refSKUClient struct{ proto.CostSourceClient }

func (refSKUClient) GetProjectedCost(
	_ context.Context, in *proto.GetProjectedCostRequest, _ ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	results := make([]*proto.CostResult, 0, len(in.Resources))
	for _, resource := range in.Resources {
		rate := 1.0
		if resource.Properties["ref.launchTemplate.sku"] == "p5.48xlarge" {
			rate = 100
		}
		capacity := resource.Attributes.GetFields()["desiredCapacity"].GetNumberValue()
		results = append(results, &proto.CostResult{Currency: "USD", MonthlyCost: rate * capacity})
	}
	return &proto.GetProjectedCostResponse{Results: results}, nil
}

func (refSKUClient) Supports(
	context.Context, *pbc.SupportsRequest, ...grpc.CallOption,
) (*pbc.SupportsResponse, error) {
	return &pbc.SupportsResponse{Supported: true}, nil
}

func (refSKUClient) GetActualCost(
	context.Context, *proto.GetActualCostRequest, ...grpc.CallOption,
) (*proto.GetActualCostResponse, error) {
	return &proto.GetActualCostResponse{}, nil
}

func (refSKUClient) GetRecommendations(
	context.Context, *proto.GetRecommendationsRequest, ...grpc.CallOption,
) (*proto.GetRecommendationsResponse, error) {
	return &proto.GetRecommendationsResponse{}, nil
}

func TestOverviewOutputPricesTargetsThePreviewOmits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	state := refState()
	base := &Snapshot{RawState: state, State: convertStateResources(state, nil), StateStatus: Status{Loaded: true}}
	rows, err := base.WithPlan(&ingest.PulumiPlan{Steps: []ingest.PulumiStep{{
		URN: refGroupURN, Type: "aws:autoscaling/group:Group", Op: "update",
		OldState: &ingest.PulumiState{
			Inputs:               map[string]any{"desiredCapacity": float64(2), "region": "us-east-1"},
			PropertyDependencies: map[string][]string{"launchTemplate": {refTemplateURN}},
		},
		NewState: &ingest.PulumiState{
			Inputs:               map[string]any{"desiredCapacity": float64(3), "region": "us-east-1"},
			PropertyDependencies: map[string][]string{"launchTemplate": {refTemplateURN}},
		},
	}}}).Rows(ctx)
	require.NoError(t, err)
	eng := engine.New([]*pluginhost.Client{{Name: "aws", API: refSKUClient{}}}, nil)
	now := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	window := engine.DateRange{Start: now.AddDate(0, 0, -14), End: now}
	for i := range rows {
		engine.EnrichOverviewRow(ctx, &rows[i], eng, window)
	}
	result := engine.ComputeOverviewResult(rows, now.Day())
	stack := engine.StackContext{StackName: "dev", TimeWindow: window, HasChanges: true, TotalResources: len(rows)}

	var table, document bytes.Buffer
	require.NoError(t, engine.RenderOverviewAsTable(&table, result, stack))
	assert.Contains(t, table.String(), "$300.00")
	assert.Contains(t, table.String(), "+$100.00", "a scale-up is a cost increase")

	require.NoError(t, engine.RenderOverviewAsJSON(ctx, &document, result, stack, nil))
	var output struct {
		Summary struct {
			ProjectedDelta float64 `json:"projectedDelta"`
		} `json:"summary"`
	}
	require.NoError(t, json.Unmarshal(document.Bytes(), &output))
	assert.InDelta(t, 100, output.Summary.ProjectedDelta, 1e-9)
}

// TestOverviewOutputShowsReferencedChange resizes only the launch template, so
// the group is unchanged and the preview may omit it. The rendered overview
// shows the group's new price and its change, whether the preview was loaded up
// front or run on demand.
func TestOverviewOutputShowsReferencedChange(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	state := refState()
	state[1].Inputs = map[string]any{"instanceType": "t3.micro", "region": "us-east-1"}
	template := func(size string) *ingest.PulumiState {
		return &ingest.PulumiState{Inputs: map[string]any{"instanceType": size, "region": "us-east-1"}}
	}
	group := &ingest.PulumiState{
		Inputs: state[0].Inputs, PropertyDependencies: state[0].PropertyDependencies,
	}
	resize := ingest.PulumiStep{
		URN: refTemplateURN, Type: state[1].Type, Op: "update",
		OldState: template("t3.micro"), NewState: template("p5.48xlarge"),
	}
	same := ingest.PulumiStep{URN: refGroupURN, Type: state[0].Type, Op: "same", OldState: group, NewState: group}
	eng := engine.New([]*pluginhost.Client{{Name: "aws", API: refSKUClient{}}}, nil)
	now := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	window := engine.DateRange{Start: now.AddDate(0, 0, -14), End: now}
	base := &Snapshot{RawState: state, State: convertStateResources(state, nil), StateStatus: Status{Loaded: true}}

	for name, steps := range map[string][]ingest.PulumiStep{"listed": {resize, same}, "omitted": {resize}} {
		previewed := base.WithPlan(&ingest.PulumiPlan{Steps: steps})
		loaded, err := previewed.Rows(ctx)
		require.NoError(t, err)
		onDemand := base.DeployedRows(ctx)
		for _, rows := range [][]engine.OverviewRow{loaded, onDemand} {
			for i := range rows {
				engine.EnrichOverviewRow(ctx, &rows[i], eng, window)
			}
		}
		engine.ApplyChangesToRows(onDemand, engine.BuildStatusByURN(previewed.Steps))
		engine.ApplyProjectedPropertiesToRows(onDemand, engine.BuildProjectedPropertiesByURN(previewed.Steps))
		previewed.ApplyRefTags(ctx, onDemand)
		engine.RepricePreviewChanges(ctx, onDemand, eng, window)

		for path, rows := range map[string][]engine.OverviewRow{"loaded": loaded, "on demand": onDemand} {
			label := name + ", " + path
			result := engine.ComputeOverviewResult(rows, now.Day())
			stack := engine.StackContext{
				StackName: "dev", TimeWindow: window, HasChanges: true, PendingChanges: 1, TotalResources: len(rows),
			}
			var table, document bytes.Buffer
			require.NoError(t, engine.RenderOverviewAsTable(&table, result, stack), label)
			assert.Regexp(t, `(?m)autoscaling/group.* active.*\$200\.00.*\+\$198\.00`, table.String(), label)
			require.NoError(t, engine.RenderOverviewAsJSON(ctx, &document, result, stack, nil), label)
			var output struct {
				Summary struct {
					ProjectedDelta float64 `json:"projectedDelta"`
				} `json:"summary"`
			}
			require.NoError(t, json.Unmarshal(document.Bytes(), &output), label)
			assert.InDelta(t, 198, output.Summary.ProjectedDelta, 1e-9, label)
		}
	}
}
