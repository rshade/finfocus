package cli

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rshade/ax-go"
	"github.com/rshade/ax-go/axtest"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/ingest"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/internal/stackload"
)

func writeSampleStateFixture(t *testing.T) string {
	t.Helper()
	state := map[string]any{
		"version": 3,
		"deployment": map[string]any{
			"manifest": map[string]any{
				"time":    "2025-01-20T00:00:00Z",
				"version": "3.130.0",
			},
			"resources": []map[string]any{
				{
					"urn":      "urn:pulumi:dev::demo::aws:ec2/instance:Instance::api",
					"type":     "aws:ec2/instance:Instance",
					"id":       "i-0abc123",
					"custom":   true,
					"created":  "2025-01-05T10:00:00Z",
					"modified": "2025-01-12T15:30:00Z",
					"inputs": map[string]any{
						"region":       "us-east-1",
						"instanceType": "t3.small",
						"tags": map[string]any{
							"env": "dev",
						},
					},
					"outputs": map[string]any{
						"arn": "arn:aws:ec2:us-east-1:123456789012:instance/i-0abc123",
					},
				},
			},
		},
	}
	data, err := json.Marshal(state)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "state.json")
	require.NoError(t, os.WriteFile(path, data, 0o600))
	return path
}

const (
	assetAPIURN = "urn:pulumi:dev::demo::aws:ec2/instance:Instance::api"
	assetDBURN  = "urn:pulumi:dev::demo::aws:rds/instance:Instance::old-db"
)

// runAsset runs the command the way the binary does, with no plugins installed
// and an empty history directory. It returns that directory.
func runAsset(t *testing.T, args ...string) (axtest.Result, string) {
	t.Helper()
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	dir := t.TempDir()
	t.Setenv("FINFOCUS_HISTORY_DIR", dir)
	return axtest.Run(context.Background(), t, NewRootCmd("test"), append([]string{"asset", "export"}, args...)), dir
}

//nolint:paralleltest // runAsset sets the environment and builds a root command
func TestAssetExportFormats(t *testing.T) {
	state := writeSampleStateFixture(t)

	for _, args := range [][]string{nil, {"--format", "csv"}} {
		result, _ := runAsset(t, append([]string{"--pulumi-state", state}, args...)...)
		require.Equal(t, ax.ExitSuccess, result.ExitCode, "%s", result.Stderr)
		rows, err := csv.NewReader(bytes.NewReader(result.Stdout)).ReadAll()
		require.NoError(t, err)
		require.Len(t, rows, 2)
		assert.Equal(t, assetAPIURN, rows[1][0])
		assert.Empty(t, rows[1][11], "no plugin priced it")
		assert.Equal(t, "env=dev", rows[1][15])
	}

	result, _ := runAsset(t, "--pulumi-state", state, "--format", "json")
	require.Equal(t, ax.ExitSuccess, result.ExitCode, "%s", result.Stderr)
	var reg engine.AssetRegister
	require.NoError(t, json.Unmarshal(result.Stdout, &reg))
	assert.Equal(t, "dev", reg.Stack, "the stack comes from the state file")
	assert.Equal(t, 1, reg.Totals.ActiveCount)

	result, _ = runAsset(t, "--pulumi-state", state, "--format", "cyclonedx")
	require.Equal(t, ax.ExitSuccess, result.ExitCode, "%s", result.Stderr)
	var bom map[string]any
	require.NoError(t, json.Unmarshal(result.Stdout, &bom))
	assert.Equal(t, "CycloneDX", bom["bomFormat"])
}

//nolint:paralleltest // runAsset sets the environment and builds a root command
func TestAssetExportRejectsBadInput(t *testing.T) {
	state := writeSampleStateFixture(t)
	garbage := filepath.Join(t.TempDir(), "bad.json")
	require.NoError(t, os.WriteFile(garbage, []byte("{"), 0o600))

	for _, args := range [][]string{
		{"--pulumi-state", state, "--format", "yaml"},
		{"--pulumi-state", state, "--format", "human"},
		{"--pulumi-state", state, "--stack", "prod"},
		{"--pulumi-state", state, "--stack", "org/other/dev"},
		{"--pulumi-state", garbage},
		{"--pulumi-json", garbage},
		{"--terraform-state", garbage},
		{"--pulumi-json", state, "--include-retired"},
		{"--pulumi-json", state, "--pulumi-state", state},
		{"--pulumi-state", state, "extra"},
	} {
		result, _ := runAsset(t, args...)
		assert.Equal(t, ax.ExitValidation, result.ExitCode, "%v: %s", args, result.Stderr)
	}
}

func TestAssetExportRejectsABadUsageProfile(t *testing.T) {
	t.Setenv("FINFOCUS_PROFILE", "weekend")
	result, _ := runAsset(t, "--pulumi-state", writeSampleStateFixture(t))
	assert.Equal(t, ax.ExitValidation, result.ExitCode, "%s", result.Stderr)
	assert.Empty(t, string(result.Stdout))
}

//nolint:paralleltest // runAsset sets the environment and builds a root command
func TestAssetExportPreviewListsWhatRemains(t *testing.T) {
	step := func(op, name string) string {
		urn := "urn:pulumi:dev::demo::aws:ec2/instance:Instance::" + name
		return `{"op":"` + op + `","urn":"` + urn + `","newState":{"urn":"` + urn +
			`","type":"aws:ec2/instance:Instance","custom":true,"inputs":{"instanceType":"t3.small"}},` +
			`"oldState":{"urn":"` + urn + `","type":"aws:ec2/instance:Instance","custom":true,"id":"i-1","inputs":{}}}`
	}
	plan := filepath.Join(t.TempDir(), "plan.json")
	require.NoError(t, os.WriteFile(plan, []byte(`{"steps":[`+strings.Join([]string{
		step("create", "new"), step("delete", "gone"),
		step("create-replacement", "swap"), step("replace", "swap"), step("delete-replaced", "swap"),
	}, ",")+`],"changeSummary":{"same":4}}`), 0o600))

	result, _ := runAsset(t, "--pulumi-json", plan, "--format", "json")
	require.Equal(t, ax.ExitSuccess, result.ExitCode, "%s", result.Stderr)
	var reg engine.AssetRegister
	require.NoError(t, json.Unmarshal(result.Stdout, &reg))
	var names []string
	for _, asset := range reg.Assets {
		names = append(names, asset.Name)
	}
	assert.Equal(t, []string{"new", "swap"}, names)
	assert.Contains(t, string(result.Stderr), "the preview leaves out 4 unchanged resources")
}

func TestAssetExportRetired(t *testing.T) {
	state := writeSampleStateFixture(t)
	result, dir := runAsset(t, "--pulumi-state", state, "--include-retired")
	require.Equal(t, ax.ExitSuccess, result.ExitCode, "%s", result.Stderr)
	assert.Contains(t, string(result.Stderr), "retired resources are not included")

	snapshot := viewSnap(1, time.January, 18.25, map[string]float64{"aws": 18.25})
	snapshot.Resources = []history.CostResource{
		{URN: assetAPIURN, Type: "aws:ec2/instance:Instance"},
		{URN: assetDBURN, Type: "aws:rds/instance:Instance", MonthlyCost: 18.25},
	}
	seedHistory(t, dir, "dev", snapshot)
	t.Setenv("FINFOCUS_HISTORY_DIR", dir)

	out := filepath.Join(t.TempDir(), "sub", "assets.json")
	args := []string{
		"asset", "export", "--pulumi-state", state, "--format", "json", "--include-retired", "--output-file", out,
	}
	dry := axtest.Run(context.Background(), t, NewRootCmd("test"), append(args, "--dry-run"))
	require.Equal(t, ax.ExitSuccess, dry.ExitCode, "%s", dry.Stderr)
	assert.NoFileExists(t, out)
	assert.Contains(t, string(dry.Stderr), "Would write 2 assets to "+out)

	result = axtest.Run(context.Background(), t, NewRootCmd("test"), args)
	require.Equal(t, ax.ExitSuccess, result.ExitCode, "%s", result.Stderr)
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	var reg engine.AssetRegister
	require.NoError(t, json.Unmarshal(data, &reg))
	require.Len(t, reg.Assets, 2)
	assert.True(t, reg.Assets[1].Retired)
	assert.Equal(t, assetDBURN, reg.Assets[1].URN)
	require.NotNil(t, reg.Assets[1].ProjectedMonthlyCost)
	assert.InDelta(t, 18.25, *reg.Assets[1].ProjectedMonthlyCost, 1e-9)
	assert.Nil(t, reg.Totals.ProjectedMonthlyCost, "a retired cost stays out of the totals")
}

// TestAssetExportRetiredFromEmptiedStack checks that a stack whose resources
// are all destroyed still finds its history, from another project's directory.
func TestAssetExportRetiredFromEmptiedStack(t *testing.T) {
	const stackURN = "urn:pulumi:dev::demo::pulumi:pulumi:Stack::demo-dev"
	state := filepath.Join(t.TempDir(), "state.json")
	require.NoError(t, os.WriteFile(state, []byte(`{"version":3,"deployment":{"resources":[`+
		`{"urn":"`+stackURN+`","type":"pulumi:pulumi:Stack"}]}}`), 0o600))
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	dir := t.TempDir()
	t.Setenv("FINFOCUS_HISTORY_DIR", dir)
	snapshot := viewSnap(1, time.January, 18.25, map[string]float64{"aws": 18.25})
	snapshot.Resources = []history.CostResource{
		{URN: assetDBURN, Type: "aws:rds/instance:Instance", MonthlyCost: 18.25},
	}
	name, err := history.CostFileNameFor("demo", "dev")
	require.NoError(t, err)
	db, err := history.OpenCostDB(filepath.Join(dir, name), "dev")
	require.NoError(t, err)
	require.NoError(t, db.Put(snapshot, history.AnnotationFrom(history.StackUpdate{Version: 1, Kind: "update"})))
	require.NoError(t, db.Close())
	t.Chdir(t.TempDir())
	require.NoError(t, os.WriteFile("Pulumi.yaml", []byte("name: other\nruntime: yaml\n"), 0o600))

	result := axtest.Run(context.Background(), t, NewRootCmd("test"),
		[]string{"asset", "export", "--pulumi-state", state, "--format", "json", "--include-retired"})
	require.Equal(t, ax.ExitSuccess, result.ExitCode, "%s", result.Stderr)
	var reg engine.AssetRegister
	require.NoError(t, json.Unmarshal(result.Stdout, &reg))
	assert.Equal(t, 1, reg.Totals.RetiredCount, "%s", result.Stderr)

	session := newWebData(&cobra.Command{}, overviewParams{stack: "dev"}, engine.DateRange{},
		newAuditContext(t.Context(), "test", nil))
	session.historyDirOverride = dir
	session.eng = engine.New(nil, nil)
	require.NoError(t, session.setPipelineSource(t.Context(), OverviewPipelineResult{Snapshot: &stackload.Snapshot{
		StackName: "dev", ComponentURNs: []string{stackURN}, StateStatus: stackload.Status{Loaded: true},
	}}))
	reg, err = session.assetRegister(t.Context(), true)
	require.NoError(t, err)
	assert.Equal(t, 1, reg.Totals.RetiredCount, "the dashboard reads the loaded stack's project")

	fromFile := newWebData(&cobra.Command{}, overviewParams{pulumiState: state}, engine.DateRange{},
		newAuditContext(t.Context(), "test", nil))
	fromFile.historyDirOverride = dir
	fromFile.eng = engine.New(nil, nil)
	loaded, err := loadOverviewSnapshot(t.Context(), overviewParams{pulumiState: state}, nil, true)
	require.NoError(t, err)
	require.NoError(t, fromFile.setPipelineSource(t.Context(), OverviewPipelineResult{Snapshot: loaded}))
	reg, err = fromFile.assetRegister(t.Context(), true)
	require.NoError(t, err)
	assert.Equal(t, "dev", reg.Stack, "the file's stack, not its file name")
	assert.Equal(t, 1, reg.Totals.RetiredCount)

	require.NoError(t, os.Remove("Pulumi.yaml"))
	require.NoError(t, os.WriteFile("main.tf", []byte("terraform {}\n"), 0o600))
	reg, err = session.assetRegister(t.Context(), true)
	require.NoError(t, err)
	assert.Equal(t, 1, reg.Totals.RetiredCount, "a Terraform directory does not replace the loaded stack")
}

func TestAssetExportCancelledKeepsTheOldFile(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state.json")
	require.NoError(t, os.WriteFile(state, []byte(`{"version":3,"deployment":{"resources":[`+
		`{"urn":"`+assetAPIURN+`","type":"aws:ec2/instance:Instance","custom":true,"id":"i-1"}]}}`), 0o600))
	output := filepath.Join(t.TempDir(), "assets.csv")
	require.NoError(t, os.WriteFile(output, []byte("previous"), 0o600))
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	result := axtest.Run(ctx, t, NewRootCmd("test"),
		[]string{"asset", "export", "--pulumi-state", state, "--output-file", output})
	assert.NotEqual(t, ax.ExitSuccess, result.ExitCode)
	kept, err := os.ReadFile(output)
	require.NoError(t, err)
	assert.Equal(t, "previous", string(kept))
}

func TestWebAssetRegisterRetiredNeedsState(t *testing.T) {
	t.Parallel()

	preview := newWebData(
		&cobra.Command{},
		overviewParams{},
		engine.DateRange{},
		newAuditContext(t.Context(), "test", nil),
	)
	preview.snapshot = &stackload.Snapshot{}
	_, err := preview.assetRegister(t.Context(), true)
	require.ErrorIs(t, err, engine.ErrRetiredNeedsState)
}

// TestWebAssetRegisterAppliesTheLaunchFilter checks that --filter narrows the
// dashboard's register, and that a deployed resource it hides is not listed as
// destroyed.
func TestWebAssetRegisterAppliesTheLaunchFilter(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_HISTORY_DIR", dir)
	const (
		bucketURN = "urn:pulumi:dev::demo::aws:s3/bucket:Bucket::gone"
		oldAPIURN = "urn:pulumi:dev::demo::aws:ec2/instance:Instance::old"
	)
	snapshot := viewSnap(1, time.January, 1, map[string]float64{"aws": 1})
	snapshot.Resources = []history.CostResource{
		{URN: assetAPIURN, Type: "aws:ec2/instance:Instance"},
		// The filter matches this recorded type but not the deployed one.
		{URN: assetDBURN, Type: "aws:ec2/instance:Instance"},
		// A type that only starts with the filter's is another type.
		{URN: bucketURN, Type: "aws:ec2/instance:InstanceExtra"},
		{URN: oldAPIURN, Type: "aws:ec2/instance:Instance"},
	}
	seedHistory(t, dir, "dev", snapshot)

	client := &assetPricingClient{}
	clients := []*pluginhost.Client{{Name: "fixture", API: client}}
	data := newWebData(
		&cobra.Command{},
		overviewParams{stack: "dev", filter: []string{"type=aws:ec2/instance:Instance"}},
		engine.DateRange{},
		newAuditContext(t.Context(), "test", nil),
	)
	data.eng, data.clients = engine.New(clients, nil).WithJobs(1), clients
	data.snapshot = &stackload.Snapshot{
		StackName: "dev", StateStatus: stackload.Status{Loaded: true},
		State: []engine.StateResource{{URN: assetAPIURN}},
		RawState: []ingest.StackExportResource{
			{URN: assetAPIURN, Type: "aws:ec2/instance:Instance", Custom: true},
			{URN: assetDBURN, Type: "aws:rds/instance:Instance", Custom: true},
		},
	}

	register, err := data.assetRegister(t.Context(), true)
	require.NoError(t, err)
	urns := make([]string, 0, len(register.Assets))
	for _, asset := range register.Assets {
		urns = append(urns, asset.URN)
	}
	assert.Equal(t, []string{assetAPIURN, oldAPIURN}, urns)
	assert.Len(t, client.actual, 1, "a hidden resource is not priced")

	data.params.filter = []string{"status=active"}
	register, err = data.assetRegister(t.Context(), true)
	require.NoError(t, err)
	require.Len(t, register.Assets, 2, "a destroyed resource has no status")
	for _, asset := range register.Assets {
		assert.False(t, asset.Retired, asset.URN)
	}
}

// assetPricingClient prices every resource and bills it, except those whose
// instance type is "down".
type assetPricingClient struct {
	skuPreviewClient

	actual []*proto.GetActualCostRequest
}

func (c *assetPricingClient) GetActualCost(
	_ context.Context,
	in *proto.GetActualCostRequest,
	_ ...grpc.CallOption,
) (*proto.GetActualCostResponse, error) {
	c.actual = append(c.actual, in)
	if in.Properties["instanceType"] == "down" {
		return nil, status.Error(codes.Unavailable, "plugin unavailable")
	}
	result := &proto.ActualCostResult{Currency: "USD", TotalCost: 12}
	if in.Properties["instanceType"] != "unmarked" {
		result.Provenance = pbc.CostProvenance_COST_PROVENANCE_BILLED
	}
	return &proto.GetActualCostResponse{Results: []*proto.ActualCostResult{result}}, nil
}

func TestPriceAssets(t *testing.T) {
	t.Parallel()

	resource := func(name, size string) engine.ResourceDescriptor {
		return engine.ResourceDescriptor{
			ID:   "urn:pulumi:dev::demo::aws:ec2/instance:Instance::" + name,
			Type: "aws:ec2/instance:Instance", Provider: "aws",
			Properties: map[string]any{"instanceType": size, "region": "us-east-1"},
		}
	}
	resources := []engine.ResourceDescriptor{
		resource("a", "t3.micro"), resource("b", "down"), resource("c", "unmarked"),
	}
	client := &assetPricingClient{}
	clients := []*pluginhost.Client{{Name: "fixture", API: client}}
	now := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)

	costs, err := priceAssets(t.Context(), engine.New(clients, nil).WithJobs(1), clients, nil, "", resources, now)
	require.NoError(t, err)
	require.NotEmpty(t, client.actual)
	assert.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).Unix(), client.actual[0].StartTime)

	assets := newAssetRegister("dev", resources, costs, nil, now).Assets
	require.Len(t, assets, 3)
	require.NotNil(t, assets[0].ProjectedMonthlyCost)
	assert.InDelta(t, 10, *assets[0].ProjectedMonthlyCost, 1e-9)
	require.NotNil(t, assets[0].ActualMtdCost)
	assert.InDelta(t, 12, *assets[0].ActualMtdCost, 1e-9)
	assert.Nil(t, assets[1].ProjectedMonthlyCost, "a failed lookup empties only its own row")
	assert.Nil(t, assets[1].ActualMtdCost)
	assert.Nil(t, assets[2].ActualMtdCost, "the plugin did not say this cost is a bill")

	expired, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	_, err = priceAssets(expired, engine.New(clients, nil).WithJobs(1), clients, nil, "", resources, now)
	require.ErrorIs(t, err, context.DeadlineExceeded, "the caller must be able to say why costs are empty")
}

//nolint:paralleltest // runAsset sets the environment and builds a root command
func TestAssetExportListsEachURNOnce(t *testing.T) {
	entry := func(size, extra string) string {
		return `{"urn":"` + assetAPIURN + `","type":"aws:ec2/instance:Instance","custom":true,"id":"i-` + size +
			`","inputs":{"instanceType":"` + size + `"}` + extra + `}`
	}
	current, old := entry("t3.micro", ""), entry("t3.large", `,"delete":true`)
	for _, tc := range []struct{ resources, want string }{
		{current + "," + old, "t3.micro"},
		{old + "," + current, "t3.micro"},
		{old, "t3.large"},
	} {
		state := filepath.Join(t.TempDir(), "state.json")
		require.NoError(t, os.WriteFile(state,
			[]byte(`{"version":3,"deployment":{"resources":[`+tc.resources+`]}}`), 0o600))
		result, _ := runAsset(t, "--pulumi-state", state, "--format", "json")
		require.Equal(t, ax.ExitSuccess, result.ExitCode, "%s", result.Stderr)
		var reg engine.AssetRegister
		require.NoError(t, json.Unmarshal(result.Stdout, &reg))
		require.Len(t, reg.Assets, 1)
		assert.Equal(t, tc.want, reg.Assets[0].SKU)
	}
}

//nolint:paralleltest // runAsset sets the environment and builds a root command
func TestAssetExportTerraformState(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state.json")
	require.NoError(t, os.WriteFile(state, []byte(`{"version":4,"terraform_version":"1.9.0","resources":[{`+
		`"mode":"managed","type":"aws_instance","name":"web",`+
		`"provider":"provider[\"registry.terraform.io/hashicorp/aws\"]","instances":[{"attributes":{`+
		`"id":"i-1","instance_type":"t3.micro","arn":"arn:aws:ec2:us-east-1:123456789012:instance/i-1",`+
		`"tags":{"cost_center":"ops","note":"hidden-value"}},"sensitive_attributes":[[{"type":"get_attr","value":"tags"},`+
		`{"type":"index","value":{"value":"note","type":"string"}}]]}]}]}`), 0o600))
	result, _ := runAsset(t, "--terraform-state", state, "--format", "json")
	require.Equal(t, ax.ExitSuccess, result.ExitCode, "%s", result.Stderr)
	var reg engine.AssetRegister
	require.NoError(t, json.Unmarshal(result.Stdout, &reg))
	require.Len(t, reg.Assets, 1)
	asset := reg.Assets[0]
	assert.Equal(t, "aws_instance.web", asset.URN)
	assert.Equal(t, "arn:aws:ec2:us-east-1:123456789012:instance/i-1", asset.CloudID)
	assert.Equal(t, "t3.micro", asset.SKU)
	assert.Equal(t, map[string]string{"cost_center": "ops"}, asset.Tags)

	result, _ = runAsset(t, "--terraform-state", state)
	require.Equal(t, ax.ExitSuccess, result.ExitCode, "%s", result.Stderr)
	assert.Contains(t, string(result.Stdout), ",cost_center=ops\n")
	assert.NotContains(t, string(result.Stdout), "hidden-value")
}

func TestTerraformAssetHistoryNeedsTheStatesOwnDirectory(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_HISTORY_DIR", t.TempDir())
	project, other := t.TempDir(), t.TempDir()
	for _, dir := range []string{project, other} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "main.tf"), []byte("terraform {}\n"), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "state.json"), []byte("{}"), 0o600))
	}
	t.Chdir(project)

	history := func(statePath string) (historyTarget, error) {
		return assetHistoryTarget(t.Context(), "", false, assetInventory{terraform: true, terraformState: statePath})
	}
	target, err := history("state.json")
	require.NoError(t, err)
	assert.NotEmpty(t, target.Path)
	_, err = history(filepath.Join(other, "state.json"))
	require.ErrorIs(t, err, errStateElsewhere)

	session := newWebData(&cobra.Command{}, overviewParams{terraformPlan: filepath.Join(other, "state.json")},
		engine.DateRange{}, newAuditContext(t.Context(), "test", nil))
	session.eng = engine.New(nil, nil)
	require.NoError(t, session.setPipelineSource(t.Context(), OverviewPipelineResult{
		TerraformResources: []engine.ResourceDescriptor{
			{ID: "aws_instance.web", Type: "aws_instance", Provider: "aws"},
		},
	}))
	assets, err := session.pricedAssets(t.Context(), true, time.Now())
	require.NoError(t, err)
	_, err = session.retiredAssets(t.Context(), assets.inventory)
	require.ErrorIs(t, err, errStateElsewhere, "a saved plan does not name its project either")
}
