package cli

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/ingest"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/internal/stackload"
)

func TestBackgroundPreviewPublishesSnapshot(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_LOG_LEVEL", "error")
	t.Setenv(config.HistoryEnvEnabled, "false")
	params := overviewParams{cfg: &config.Config{}, pulumiJSON: "../../test/fixtures/estimate/preview-urn.json"}
	pipe := newOverviewPipeline(overviewPipelineConfig{params: params})
	base := &stackload.Snapshot{StackName: "dev", StateStatus: stackload.Status{Loaded: true}}
	pipe.result.Snapshot = base
	data := newWebData(&cobra.Command{}, params, engine.DateRange{}, nil)
	require.NoError(t, data.setPipelineSource(context.Background(), pipe.Result()))
	before, err := data.estimateResources(context.Background())
	require.NoError(t, err)
	assert.Empty(t, before)
	msg, _, err := pipe.previewAttempt(context.Background(), pipe.Result(), false)
	require.NoError(t, err)
	assert.Contains(t, msg.StatusByURN, "urn:pulumi:dev::proj::aws:ec2/instance:Instance::demo-instance")
	assert.Nil(t, base.Plan)
	require.NotNil(t, pipe.Result().Snapshot.Plan)
	assert.NotSame(t, base, pipe.Result().Snapshot)
	require.NoError(t, data.setPipelineSource(context.Background(), pipe.Result()))
	after, err := data.estimateResources(context.Background())
	require.NoError(t, err)
	require.Len(t, after, 1)
	assert.Equal(t, "urn:pulumi:dev::proj::aws:ec2/instance:Instance::demo-instance", after[0].ID)
}

func TestAppendPreviewRowsAddsPlanOnlyCreate(t *testing.T) {
	t.Parallel()

	plan, err := ingest.LoadPulumiPlanWithContext(
		context.Background(), "../../test/fixtures/estimate/preview-urn.json",
	)
	require.NoError(t, err)
	data := &webData{gate: make(chan struct{}, 1)}
	publishWebTestPlan(context.Background(), t, data, plan)

	existing := "urn:pulumi:dev::proj::aws:s3/bucket:Bucket::logs"
	rows, err := data.appendPreviewRows(context.Background(), []engine.OverviewRow{{
		URN: existing, Type: "aws:s3/bucket:Bucket", Status: engine.StatusActive,
	}})
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, existing, rows[0].URN)
	assert.Equal(t, "urn:pulumi:dev::proj::aws:ec2/instance:Instance::demo-instance", rows[1].URN)
	assert.Equal(t, engine.StatusCreating, rows[1].Status)
	assert.Equal(t, "t3.micro", rows[1].Properties["instanceType"])
}

func TestAppendPreviewRowsKeepsExistingURN(t *testing.T) {
	t.Parallel()

	plan, err := ingest.LoadPulumiPlanWithContext(
		context.Background(), "../../test/fixtures/estimate/preview-urn.json",
	)
	require.NoError(t, err)
	data := &webData{gate: make(chan struct{}, 1)}
	publishWebTestPlan(context.Background(), t, data, plan)
	urn := "urn:pulumi:dev::proj::aws:ec2/instance:Instance::demo-instance"
	rows, err := data.appendPreviewRows(context.Background(), []engine.OverviewRow{{
		URN: urn, Type: "aws:ec2/instance:Instance", Status: engine.StatusUpdating,
	}})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, urn, rows[0].URN)
	assert.Equal(t, engine.StatusCreating, rows[0].Status, "the row takes the plan's status")
}

func TestAppendPreviewRowsAppendsOnlyPlanCreates(t *testing.T) {
	t.Parallel()

	step := func(op, urn, typ string) ingest.PulumiStep {
		state := &ingest.PulumiState{URN: urn, Type: typ, Inputs: map[string]any{"instanceType": "t3.micro"}}
		s := ingest.PulumiStep{Op: op, URN: urn}
		switch op {
		case "delete":
			s.OldState = state
		default:
			s.NewState = state
		}
		return s
	}
	const prefix = "urn:pulumi:dev::proj::"
	plan := &ingest.PulumiPlan{Steps: []ingest.PulumiStep{
		step("create", prefix+"aws:ec2/instance:Instance::new", "aws:ec2/instance:Instance"),
		step("create", prefix+"aws:ec2/instance:Instance::dup", "aws:ec2/instance:Instance"),
		step("update", prefix+"aws:ec2/instance:Instance::upd", "aws:ec2/instance:Instance"),
		step("same", prefix+"aws:ec2/instance:Instance::same", "aws:ec2/instance:Instance"),
		step("delete", prefix+"aws:ec2/instance:Instance::gone", "aws:ec2/instance:Instance"),
		step("same", prefix+"pulumi:pulumi:Stack::proj-dev", "pulumi:pulumi:Stack"),
		step("same", prefix+"pulumi:providers:aws::default", "pulumi:providers:aws"),
	}}

	tests := []struct {
		name     string
		existing []engine.OverviewRow
		want     []string
	}{
		{
			name: "state-only rows get only the create",
			want: []string{prefix + "aws:ec2/instance:Instance::new", prefix + "aws:ec2/instance:Instance::dup"},
		},
		{
			name:     "create with an existing row is not duplicated",
			existing: []engine.OverviewRow{{URN: prefix + "aws:ec2/instance:Instance::dup"}},
			want:     []string{prefix + "aws:ec2/instance:Instance::dup", prefix + "aws:ec2/instance:Instance::new"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			data := &webData{gate: make(chan struct{}, 1)}
			publishWebTestPlan(context.Background(), t, data, plan)
			rows, err := data.appendPreviewRows(context.Background(), tt.existing)
			require.NoError(t, err)
			got := make([]string, 0, len(rows))
			for _, row := range rows {
				got = append(got, row.URN)
			}
			assert.ElementsMatch(t, tt.want, got)
		})
	}
}

type previewPricingClient struct{ includeDismissedClient }

func (c *previewPricingClient) GetProjectedCost(
	_ context.Context,
	in *proto.GetProjectedCostRequest,
	_ ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	out := &proto.GetProjectedCostResponse{}
	for range in.Resources {
		out.Results = append(out.Results, &proto.CostResult{Currency: "USD", MonthlyCost: 42})
	}
	return out, nil
}

func TestAppendPreviewRowsPricesPlanOnlyCreatesWithZeroDeployedResources(t *testing.T) {
	t.Parallel()

	const urn = "urn:pulumi:dev::proj::aws:ec2/instance:Instance::fresh"
	inputs := map[string]any{"instanceType": "t3.micro"}
	plan := &ingest.PulumiPlan{Steps: []ingest.PulumiStep{{
		Op:       "create",
		URN:      urn,
		NewState: &ingest.PulumiState{URN: urn, Type: "aws:ec2/instance:Instance", Inputs: inputs},
	}}}

	data := newWebData(&cobra.Command{}, overviewParams{cfg: &config.Config{}}, engine.DateRange{}, nil)
	data.eng = engine.New([]*pluginhost.Client{{Name: "fixture", API: &previewPricingClient{}}}, nil).
		WithDismissalStore(isolatedDismissalStore(t))
	data.loadDismissals = nil
	publishWebTestState(t, data, nil)
	publishWebTestPlan(context.Background(), t, data, plan)

	rows, err := data.appendPreviewRows(context.Background(), nil)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, urn, rows[0].URN)
	assert.Equal(t, "aws:ec2/instance:Instance", rows[0].Type)
	assert.Equal(t, engine.StatusCreating, rows[0].Status)
	require.NotNil(t, rows[0].ProjectedCost)
	assert.InDelta(t, 42, rows[0].ProjectedCost.MonthlyCost, 0.001)

	rows[0].Properties["instanceType"] = "changed"
	assert.Equal(t, "t3.micro", inputs["instanceType"])
	assert.Equal(t, "t3.micro", data.snapshot.Descriptors()[0].Properties["instanceType"])
}

func TestPublishSnapshotHonorsCancellationWhileGateHeld(t *testing.T) {
	t.Parallel()

	data := &webData{gate: make(chan struct{}, 1)}
	data.gate <- struct{}{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		plan := &ingest.PulumiPlan{Steps: []ingest.PulumiStep{{URN: "a", Type: "aws:s3/bucket:Bucket", Op: "create"}}}
		snapshot := (&stackload.Snapshot{}).WithPlan(plan)
		done <- data.setPipelineSource(ctx, OverviewPipelineResult{Snapshot: snapshot})
	}()
	cancel()
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(5 * time.Second):
		require.FailNow(t, "snapshot publication did not cancel")
	}
	assert.Nil(t, data.snapshot)
	assert.Len(t, data.gate, 1)
}

type gatedPricingClient struct {
	includeDismissedClient

	entered chan struct{}
	release chan struct{}
}

func (c *gatedPricingClient) GetProjectedCost(
	_ context.Context,
	in *proto.GetProjectedCostRequest,
	_ ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	close(c.entered)
	<-c.release
	out := &proto.GetProjectedCostResponse{}
	for range in.Resources {
		out.Results = append(out.Results, &proto.CostResult{Currency: "USD", MonthlyCost: 1})
	}
	return out, nil
}

func TestAppendPreviewRowsHoldsQueryGateWhilePricing(t *testing.T) {
	t.Parallel()

	const urn = "urn:pulumi:dev::proj::aws:ec2/instance:Instance::fresh"
	plan := &ingest.PulumiPlan{Steps: []ingest.PulumiStep{{
		Op:  "create",
		URN: urn,
		NewState: &ingest.PulumiState{
			URN: urn, Type: "aws:ec2/instance:Instance", Inputs: map[string]any{"instanceType": "t3.micro"},
		},
	}}}
	client := &gatedPricingClient{entered: make(chan struct{}), release: make(chan struct{})}
	data := newWebData(&cobra.Command{}, overviewParams{cfg: &config.Config{}}, engine.DateRange{}, nil)
	data.eng = engine.New([]*pluginhost.Client{{Name: "fixture", API: client}}, nil).
		WithDismissalStore(isolatedDismissalStore(t))
	data.loadDismissals = nil
	publishWebTestState(t, data, nil)
	publishWebTestPlan(context.Background(), t, data, plan)

	done := make(chan error, 1)
	go func() {
		_, err := data.appendPreviewRows(context.Background(), nil)
		done <- err
	}()
	<-client.entered

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	unlock, err := data.lock(ctx)
	if err == nil {
		unlock()
	}
	require.Error(t, err, "query gate must stay held while plan-only rows are priced")

	close(client.release)
	require.NoError(t, <-done)
}

func TestAppendPreviewRowsAppliesLaunchFilters(t *testing.T) {
	t.Parallel()

	const prefix = "urn:pulumi:dev::proj::"
	create := func(urn, typ string) ingest.PulumiStep {
		return ingest.PulumiStep{
			Op: "create", URN: urn,
			NewState: &ingest.PulumiState{URN: urn, Type: typ, Inputs: map[string]any{}},
		}
	}
	plan := &ingest.PulumiPlan{Steps: []ingest.PulumiStep{
		create(prefix+"aws:ec2/instance:Instance::a", "aws:ec2/instance:Instance"),
		create(prefix+"gcp:compute/instance:Instance::g", "gcp:compute/instance:Instance"),
	}}
	data := newWebData(&cobra.Command{}, overviewParams{
		cfg: &config.Config{}, filter: []string{"provider=aws"},
	}, engine.DateRange{}, nil)
	data.loadDismissals = nil
	publishWebTestPlan(context.Background(), t, data, plan)

	rows, err := data.appendPreviewRows(context.Background(), nil)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, prefix+"aws:ec2/instance:Instance::a", rows[0].URN)
}

func isolatedDismissalStore(t *testing.T) *config.DismissalStore {
	t.Helper()
	store, err := config.NewDismissalStore(filepath.Join(t.TempDir(), "dismissed.json"))
	require.NoError(t, err)
	return store
}

func TestAppendPreviewRowsAppliesDismissalDelta(t *testing.T) {
	t.Parallel()

	const urn = "urn:pulumi:dev::proj::aws:ec2/instance:Instance::fresh"
	plan := &ingest.PulumiPlan{Steps: []ingest.PulumiStep{{
		Op:       "create",
		URN:      urn,
		NewState: &ingest.PulumiState{URN: urn, Type: "aws:ec2/instance:Instance", Inputs: map[string]any{}},
	}}}
	data := newWebData(&cobra.Command{}, overviewParams{cfg: &config.Config{}}, engine.DateRange{}, nil)
	data.loadDismissals = func(context.Context) map[string]*config.DismissalRecord {
		return map[string]*config.DismissalRecord{
			"rec-1": {
				RecommendationID: "rec-1",
				Status:           config.StatusDismissed,
				LastKnown:        &config.LastKnownRecommendation{ResourceID: urn, Description: "Rightsize"},
			},
		}
	}
	publishWebTestPlan(context.Background(), t, data, plan)

	rows, err := data.appendPreviewRows(context.Background(), nil)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	active, dismissed := engine.CountRecsActiveAndDismissed(rows[0].Recommendations)
	assert.Equal(t, 0, active)
	assert.Equal(t, 1, dismissed)
}

type partialPricingClient struct {
	includeDismissedClient
}

func (c *partialPricingClient) GetProjectedCost(
	_ context.Context,
	in *proto.GetProjectedCostRequest,
	_ ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	out := &proto.GetProjectedCostResponse{}
	for _, res := range in.Resources {
		if strings.Contains(res.ID, "::bad") {
			return nil, status.Error(codes.Unavailable, "plugin unavailable")
		}
		out.Results = append(out.Results, &proto.CostResult{Currency: "USD", MonthlyCost: 7})
	}
	return out, nil
}

func TestAppendPreviewRowsReportsPricingFailure(t *testing.T) {
	t.Parallel()

	const prefix = "urn:pulumi:dev::proj::aws:ec2/instance:Instance::"
	create := func(name string) ingest.PulumiStep {
		urn := prefix + name
		return ingest.PulumiStep{
			Op: "create", URN: urn,
			NewState: &ingest.PulumiState{
				URN: urn, Type: "aws:ec2/instance:Instance", Inputs: map[string]any{"instanceType": "t3.micro"},
			},
		}
	}
	plan := &ingest.PulumiPlan{Steps: []ingest.PulumiStep{create("good"), create("bad")}}
	data := newWebData(&cobra.Command{}, overviewParams{cfg: &config.Config{}}, engine.DateRange{}, nil)
	data.eng = engine.New([]*pluginhost.Client{{Name: "fixture", API: &partialPricingClient{}}}, nil).
		WithDismissalStore(isolatedDismissalStore(t))
	data.loadDismissals = nil
	publishWebTestState(t, data, nil)
	publishWebTestPlan(context.Background(), t, data, plan)

	rows, err := data.appendPreviewRows(context.Background(), nil)
	require.ErrorIs(t, err, errPreviewPricing)
	assert.NotContains(t, err.Error(), "plugin unavailable")
	require.Len(t, rows, 2)
	require.NotNil(t, rows[0].ProjectedCost)
	assert.InDelta(t, 7, rows[0].ProjectedCost.MonthlyCost, 0.001)
	assert.Nil(t, rows[1].ProjectedCost)
}

// TestCommitPreviewPublishesGraphOnlyWithPricedRows checks that a preview
// whose rows fail to price leaves the session's dependency graph alone, since
// the session also keeps its earlier rows.
func TestCommitPreviewPublishesGraphOnlyWithPricedRows(t *testing.T) {
	t.Parallel()

	const (
		dbURN = "urn:pulumi:dev::proj::aws:rds/instance:Instance::db"
		api   = "urn:pulumi:dev::proj::aws:ec2/instance:Instance::"
	)
	create := func(name string) ingest.PulumiStep {
		urn := api + name
		return ingest.PulumiStep{
			Op: "create", URN: urn,
			NewState: &ingest.PulumiState{
				URN: urn, Type: "aws:ec2/instance:Instance", Dependencies: []string{dbURN},
				Inputs: map[string]any{"instanceType": "t3.micro"},
			},
		}
	}
	tests := []struct {
		name        string
		step        string
		wantErr     error
		wantGraphed bool
	}{
		{"priced rows publish the graph", "good", nil, true},
		{"a pricing failure keeps the earlier graph", "bad", errPreviewPricing, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			data := newWebData(&cobra.Command{}, overviewParams{cfg: &config.Config{}}, engine.DateRange{}, nil)
			data.eng = engine.New([]*pluginhost.Client{{Name: "fixture", API: &partialPricingClient{}}}, nil).
				WithDismissalStore(isolatedDismissalStore(t))
			data.loadDismissals = nil
			var published []engine.DependencyGraph
			data.publishGraph = func(graph engine.DependencyGraph) { published = append(published, graph) }
			base := &stackload.Snapshot{StateStatus: stackload.Status{Loaded: true}}
			previewed := base.WithPlan(&ingest.PulumiPlan{Steps: []ingest.PulumiStep{create(tt.step)}})

			_, err := data.commitPreview(context.Background(), OverviewPipelineResult{Snapshot: previewed}, nil)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.Empty(t, published)
				return
			}
			require.NoError(t, err)
			require.Len(t, published, 1)
			assert.Contains(t, published[0].Nodes, api+tt.step)
		})
	}
}

type skuPreviewClient struct{ includeDismissedClient }

func (c *skuPreviewClient) GetProjectedCost(
	_ context.Context,
	in *proto.GetProjectedCostRequest,
	_ ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	prices := map[string]float64{"t3.micro": 10, "m5.large": 40}
	out := &proto.GetProjectedCostResponse{}
	for _, res := range in.Resources {
		sku := res.Properties["instanceType"]
		if sku == "" {
			sku = res.Properties["ref.launchTemplate.sku"]
		}
		if sku == "down" {
			return nil, status.Error(codes.Unavailable, "plugin unavailable")
		}
		out.Results = append(out.Results, &proto.CostResult{Currency: "USD", MonthlyCost: prices[sku]})
	}
	return out, nil
}

// TestAppendPreviewRowsRepricesChangedRows checks that a deployed row the
// preview turns into an update is priced from its after state, with the
// deployed price as its baseline, and that a failed price fails the preview.
func TestAppendPreviewRowsRepricesChangedRows(t *testing.T) {
	t.Parallel()

	const urn = "urn:pulumi:dev::proj::aws:ec2/instance:Instance::web"
	actualErr := &engine.OverviewRowError{URN: urn, Message: "billing lookup failed"}
	tests := []struct {
		name      string
		after     string
		actualErr *engine.OverviewRowError
		wantErr   error
	}{
		{name: "priced from the after state", after: "m5.large"},
		{name: "a failed actual lookup does not fail the preview", after: "m5.large", actualErr: actualErr},
		{name: "a failed price fails the preview", after: "down", wantErr: errPreviewPricing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			plan := &ingest.PulumiPlan{Steps: []ingest.PulumiStep{{
				Op:  "update",
				URN: urn,
				OldState: &ingest.PulumiState{
					URN: urn, Type: "aws:ec2/instance:Instance", Inputs: map[string]any{"instanceType": "t3.micro"},
				},
				NewState: &ingest.PulumiState{
					URN: urn, Type: "aws:ec2/instance:Instance", Inputs: map[string]any{"instanceType": tt.after},
				},
			}}}
			data := newWebData(&cobra.Command{}, overviewParams{cfg: &config.Config{}}, engine.DateRange{}, nil)
			data.eng = engine.New([]*pluginhost.Client{{Name: "fixture", API: &skuPreviewClient{}}}, nil).
				WithDismissalStore(isolatedDismissalStore(t))
			data.loadDismissals = nil
			publishWebTestState(t, data, nil)
			publishWebTestPlan(context.Background(), t, data, plan)
			deployed := []engine.OverviewRow{{
				URN:           urn,
				Type:          "aws:ec2/instance:Instance",
				Status:        engine.StatusActive,
				Properties:    map[string]any{"instanceType": "t3.micro"},
				ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 10, Currency: "USD"},
				ActualError:   tt.actualErr,
				Error:         tt.actualErr,
			}}

			rows, err := data.appendPreviewRows(context.Background(), deployed)

			require.Len(t, rows, 1)
			assert.Equal(t, engine.StatusUpdating, rows[0].Status)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.Nil(t, rows[0].ProjectedCost, "the deployed price is not shown as the after price")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.actualErr, rows[0].ActualError, "the row keeps its actual lookup result")
			require.NotNil(t, rows[0].ProjectedCost)
			assert.InDelta(t, 40, rows[0].ProjectedCost.MonthlyCost, 0.001)
			base, ok := engine.GetBaselineProjectedMonthlyCost(rows[0])
			require.True(t, ok)
			assert.InDelta(t, 10, base, 0.001)
		})
	}
}

// TestAppendPreviewRowsRepricesThroughReferences checks that a row priced from
// a resource it references uses the previewed reference for its after price
// and the deployed one for its baseline.
func TestAppendPreviewRowsRepricesThroughReferences(t *testing.T) {
	t.Parallel()

	const (
		templateURN  = "urn:pulumi:dev::proj::aws:ec2/launchTemplate:LaunchTemplate::lt"
		groupURN     = "urn:pulumi:dev::proj::aws:autoscaling/group:Group::asg"
		templateType = "aws:ec2/launchTemplate:LaunchTemplate"
		groupType    = "aws:autoscaling/group:Group"
	)
	deps := map[string][]string{"launchTemplate": {templateURN}}
	before := map[string]any{"instanceType": "t3.micro", "region": "us-east-1"}
	after := map[string]any{"instanceType": "m5.large", "region": "us-east-1"}
	groupInputs := map[string]any{"desiredCapacity": float64(1), "region": "us-east-1"}
	plan := &ingest.PulumiPlan{Steps: []ingest.PulumiStep{
		{
			Op: "update", URN: templateURN,
			OldState: &ingest.PulumiState{URN: templateURN, Type: templateType, Inputs: before},
			NewState: &ingest.PulumiState{URN: templateURN, Type: templateType, Inputs: after},
		},
		{
			Op: "update", URN: groupURN,
			OldState: &ingest.PulumiState{
				URN: groupURN, Type: groupType, Inputs: groupInputs, PropertyDependencies: deps,
			},
			NewState: &ingest.PulumiState{
				URN: groupURN, Type: groupType, Inputs: groupInputs, PropertyDependencies: deps,
			},
		},
	}}
	data := newWebData(&cobra.Command{}, overviewParams{cfg: &config.Config{}}, engine.DateRange{}, nil)
	data.eng = engine.New([]*pluginhost.Client{{Name: "fixture", API: &skuPreviewClient{}}}, nil).
		WithDismissalStore(isolatedDismissalStore(t))
	data.loadDismissals = nil
	publishWebTestState(t, data, []ingest.StackExportResource{
		{URN: templateURN, Type: templateType, Custom: true, Inputs: before},
		{URN: groupURN, Type: groupType, Custom: true, Inputs: groupInputs, PropertyDependencies: deps},
	})
	publishWebTestPlan(context.Background(), t, data, plan)

	rows, err := data.appendPreviewRows(context.Background(), []engine.OverviewRow{{
		URN: groupURN, Type: groupType, Status: engine.StatusActive, Properties: groupInputs,
		ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 10, Currency: "USD"},
	}})

	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.NotNil(t, rows[0].ProjectedCost)
	assert.InDelta(t, 40, rows[0].ProjectedCost.MonthlyCost, 0.001)
	base, ok := engine.GetBaselineProjectedMonthlyCost(rows[0])
	require.True(t, ok)
	assert.InDelta(t, 10, base, 0.001)
}
