package engine_test

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/proto"
)

func TestValidateAssetFormat(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		input       string
		want        string
		wantErr     bool
		errContains string
	}{
		{name: "empty defaults to csv", input: "", want: engine.AssetFormatCSV},
		{name: "csv", input: "csv", want: engine.AssetFormatCSV},
		{name: "json", input: "json", want: engine.AssetFormatJSON},
		{name: "cyclonedx", input: "cyclonedx", want: engine.AssetFormatCycloneDX},
		{name: "uppercase trimmed", input: "  JSON ", want: engine.AssetFormatJSON},
		{name: "invalid format", input: "xml", wantErr: true, errContains: "unsupported export format"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := engine.ValidateAssetFormat(tc.input)
			if tc.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.errContains)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestRetiredAssetsFromSnapshots(t *testing.T) {
	t.Parallel()

	t1 := time.Date(2025, 1, 10, 12, 0, 0, 0, time.UTC)
	t2 := time.Date(2025, 1, 20, 12, 0, 0, 0, time.UTC)

	activeURN := "urn:pulumi:prod::app::aws:ec2/instance:Instance::web"
	retiredURN := "urn:pulumi:prod::app::aws:rds/instance:Instance::old-db"

	snapshots := []history.CostSnapshot{
		{
			Timestamp: t2,
			Version:   2,
			Currency:  "USD",
			Resources: []history.CostResource{
				{
					URN:         activeURN,
					Type:        "aws:ec2/instance:Instance",
					Provider:    "aws",
					Region:      "us-east-1",
					SKU:         "t3.small",
					MonthlyCost: 15.0,
				},
			},
		},
		{
			Timestamp: t1,
			Version:   1,
			Currency:  "USD",
			Resources: []history.CostResource{
				{
					URN:         activeURN,
					Type:        "aws:ec2/instance:Instance",
					Provider:    "aws",
					Region:      "us-east-1",
					SKU:         "t3.small",
					MonthlyCost: 15.0,
				},
				{
					URN:         retiredURN,
					Type:        "aws:rds/instance:Instance",
					Provider:    "aws",
					Region:      "us-east-1",
					SKU:         "db.t3.micro",
					MonthlyCost: 22.5,
				},
			},
		},
	}

	activeURNs := map[string]struct{}{activeURN: {}}
	retired := engine.RetiredAssetsFromSnapshots(snapshots, activeURNs)
	require.Len(t, retired, 1)
	assert.Equal(t, retiredURN, retired[0].URN)
	assert.Equal(t, "aws:rds/instance:Instance", retired[0].Type)
	assert.Equal(t, "aws", retired[0].Provider)
	assert.Equal(t, "us-east-1", retired[0].Region)
	assert.Equal(t, "db.t3.micro", retired[0].SKU)
	assert.Equal(t, "USD", retired[0].Currency)
	assert.Equal(t, t2, retired[0].Destroyed)
	require.NotNil(t, retired[0].MonthlyCost)
	assert.InDelta(t, 22.5, *retired[0].MonthlyCost, 0.001)

	retired = engine.RetiredAssetsFromSnapshots(snapshots, nil)
	require.Len(t, retired, 2)
	assert.Equal(t, t2, retired[0].Destroyed, "still in the last snapshot, so that is when it was last seen")
}

func TestBuildAssetRegisterAndRenderers(t *testing.T) {
	t.Parallel()

	now := time.Date(2025, 2, 1, 0, 0, 0, 0, time.UTC)
	retiredCost := 40.0

	activeURN := "urn:pulumi:prod::app::aws:ec2/instance:Instance::web"
	retiredURN := "urn:pulumi:prod::app::aws:ec2/instance:Instance::old-worker"

	descriptors := []engine.ResourceDescriptor{
		{
			ID:       activeURN,
			Type:     "aws:ec2/instance:Instance",
			Provider: "aws",
			Properties: map[string]any{
				"region":                      "us-west-2",
				"instanceType":                "t3.medium",
				engine.PropertyPulumiURN:      activeURN,
				engine.PropertyPulumiARN:      "arn:aws:ec2:us-west-2:123456789012:instance/i-012345",
				engine.PropertyPulumiCreated:  "2025-01-01T00:00:00Z",
				engine.PropertyPulumiModified: "2025-01-15T00:00:00Z",
				"tags": map[string]any{
					"env":  "prod",
					"team": "platform",
				},
			},
		},
	}

	projected := []engine.CostResult{
		{
			ResourceID: activeURN,
			Adapter:    "aws-public",
			Currency:   "USD",
			Monthly:    30.37,
		},
	}
	actual := []engine.CostResult{
		{
			ResourceID: activeURN,
			Adapter:    "aws-ce",
			Currency:   "USD",
			TotalCost:  12.10,
			Provenance: engine.CostProvenanceBilled,
		},
	}
	retired := []engine.RetiredAsset{
		{
			URN:         retiredURN,
			Type:        "aws:ec2/instance:Instance",
			Provider:    "aws",
			Region:      "us-west-2",
			SKU:         "t3.large",
			Destroyed:   time.Date(2025, 1, 20, 0, 0, 0, 0, time.UTC),
			MonthlyCost: &retiredCost,
			Currency:    "USD",
		},
	}

	t.Run("without retired assets", func(t *testing.T) {
		t.Parallel()

		reg := engine.BuildAssetRegister("prod", descriptors, projected, actual, nil, now)
		require.Len(t, reg.Assets, 1)
		assert.Equal(t, 1, reg.Totals.ActiveCount)
		assert.Equal(t, 0, reg.Totals.RetiredCount)
		require.NotNil(t, reg.Totals.ProjectedMonthlyCost)
		assert.InDelta(t, 30.37, *reg.Totals.ProjectedMonthlyCost, 0.001)
		require.NotNil(t, reg.Totals.ActualMtdCost)
		assert.InDelta(t, 12.10, *reg.Totals.ActualMtdCost, 0.001)
	})

	t.Run("includes retired but excludes from totals", func(t *testing.T) {
		t.Parallel()

		reg := engine.BuildAssetRegister("prod", descriptors, projected, actual, retired, now)
		reg.ToolVersion = "1.2.3"
		require.Len(t, reg.Assets, 2)
		assert.Equal(t, 1, reg.Totals.ActiveCount)
		assert.Equal(t, 1, reg.Totals.RetiredCount)
		require.NotNil(t, reg.Totals.ProjectedMonthlyCost)
		assert.InDelta(t, 30.37, *reg.Totals.ProjectedMonthlyCost, 0.001)
		require.NotNil(t, reg.Totals.ActualMtdCost)
		assert.InDelta(t, 12.10, *reg.Totals.ActualMtdCost, 0.001)
		assert.Equal(t, "USD", reg.Totals.Currency)

		// Verify CSV output
		var csvBuf bytes.Buffer
		require.NoError(t, engine.WriteAssetRegister(&csvBuf, engine.AssetFormatCSV, reg))
		rows, err := csv.NewReader(bytes.NewReader(csvBuf.Bytes())).ReadAll()
		require.NoError(t, err)
		require.Len(t, rows, 3)
		assert.Equal(t, []string{
			"urn", "name", "type", "provider", "region", "sku", "cloudId",
			"created", "lastChanged", "destroyed", "retired",
			"projectedMonthlyCost", "actualMtdCost", "currency", "pluginSource", "tags",
		}, rows[0])
		assert.Equal(t, []string{
			activeURN, "web", "aws:ec2/instance:Instance", "aws", "us-west-2", "t3.medium",
			"arn:aws:ec2:us-west-2:123456789012:instance/i-012345",
			"2025-01-01T00:00:00Z", "2025-01-15T00:00:00Z", "", "false",
			"30.37", "12.10", "USD", "aws-public", "env=prod;team=platform",
		}, rows[1])
		assert.Equal(t, []string{
			retiredURN, "old-worker", "aws:ec2/instance:Instance", "aws", "us-west-2", "t3.large",
			"", "", "", "2025-01-20T00:00:00Z", "true",
			"40.00", "", "USD", "", "",
		}, rows[2])

		assertAssetGolden(t, "assets.csv", csvBuf.Bytes())

		// Verify JSON output
		var jsonBuf bytes.Buffer
		require.NoError(t, engine.WriteAssetRegister(&jsonBuf, engine.AssetFormatJSON, reg))
		assertAssetGolden(t, "assets.json", jsonBuf.Bytes())
		var decoded engine.AssetRegister
		require.NoError(t, json.Unmarshal(jsonBuf.Bytes(), &decoded))
		require.Len(t, decoded.Assets, 2)
		assert.True(t, decoded.Assets[1].Retired)
		assert.InDelta(t, 30.37, *decoded.Totals.ProjectedMonthlyCost, 0.001)

		// Verify CycloneDX BOM output
		var cdxBuf bytes.Buffer
		require.NoError(t, engine.WriteAssetRegister(&cdxBuf, engine.AssetFormatCycloneDX, reg))
		assertAssetGolden(t, "bom.json", cdxBuf.Bytes())
		var bom map[string]any
		require.NoError(t, json.Unmarshal(cdxBuf.Bytes(), &bom))
		assert.Equal(t, "CycloneDX", bom["bomFormat"])
		assert.Equal(t, "1.5", bom["specVersion"])
		assert.InDelta(t, 1, bom["version"], 0)
		comps, ok := bom["components"].([]any)
		require.True(t, ok)
		require.Len(t, comps, 2)
	})

	t.Run("no plugins leaves costs empty", func(t *testing.T) {
		t.Parallel()

		reg := engine.BuildAssetRegister("prod", descriptors, nil, nil, nil, now)
		require.Len(t, reg.Assets, 1)
		assert.Nil(t, reg.Assets[0].ProjectedMonthlyCost)
		assert.Nil(t, reg.Assets[0].ActualMtdCost)
		assert.Empty(t, reg.Assets[0].Currency)
		assert.Nil(t, reg.Totals.ProjectedMonthlyCost)

		var csvBuf bytes.Buffer
		require.NoError(t, engine.WriteAssetRegister(&csvBuf, engine.AssetFormatCSV, reg))
		rows, err := csv.NewReader(bytes.NewReader(csvBuf.Bytes())).ReadAll()
		require.NoError(t, err)
		require.Len(t, rows, 2)
		assert.Empty(t, rows[1][11]) // projectedMonthlyCost
		assert.Empty(t, rows[1][12]) // actualMtdCost
	})
}

func TestBuildAssetRegister_LeavesOutWhatNoPluginBilled(t *testing.T) {
	t.Parallel()

	resource := engine.ResourceDescriptor{
		ID: "urn:pulumi:prod::app::aws:ec2/eip:Eip::ip", Type: "aws:ec2/eip:Eip", Provider: "aws",
		Properties: map[string]any{
			"arn":                        "arn:aws:s3:::someone-elses-bucket",
			proto.ProviderRegionProperty: "eu-west-1",
		},
	}
	reg := engine.BuildAssetRegister("prod", []engine.ResourceDescriptor{resource},
		[]engine.CostResult{{ResourceID: resource.ID, Adapter: "none"}},
		[]engine.CostResult{{ResourceID: resource.ID, Adapter: "estimate", TotalCost: 9}},
		nil, time.Now())

	require.Len(t, reg.Assets, 1)
	asset := reg.Assets[0]
	assert.Nil(t, asset.ProjectedMonthlyCost, "an unpriced resource is not free")
	assert.Nil(t, asset.ActualMtdCost, "an estimate from state is not an actual cost")
	assert.Empty(t, asset.CloudID, "a plain arn input can name another resource")
	assert.Equal(t, "eu-west-1", asset.Region, "the region comes from the resource's provider")
}

func TestBuildAssetRegister_CostsAndIdentity(t *testing.T) {
	t.Parallel()

	resource := func(name string) engine.ResourceDescriptor {
		return engine.ResourceDescriptor{
			ID: "urn:pulumi:prod::app::aws:rds/instance:Instance::" + name, Type: "aws:rds/instance:Instance",
			Provider: "aws", Properties: map[string]any{
				"instanceClass": "db.t4g.micro",
				"tags": map[string]any{
					"env": "prod", "apiToken": "plain-value",
					"note": map[string]any{"4dabf18193072939515e22adb298388d": "x", "plaintext": "secret-value"},
				},
			},
		}
	}
	billed, estimated, partly, unpriced := resource("a"), resource("b"), resource("c"), resource("d")
	reg := engine.BuildAssetRegister("prod",
		[]engine.ResourceDescriptor{billed, estimated, partly, unpriced},
		[]engine.CostResult{
			{ResourceID: billed.ID, Adapter: "aws-public (cached)", Monthly: 14, Currency: "USD"},
			{ResourceID: estimated.ID, Adapter: "aws-public", Monthly: 0, Currency: "USD"},
			{ResourceID: partly.ID, Adapter: "aws-public", Monthly: 14, Currency: "USD"},
		},
		[]engine.CostResult{
			{
				ResourceID: billed.ID, Adapter: "aws-ce", TotalCost: 0, Currency: "USD",
				Provenance: engine.CostProvenanceBilled,
			},
			{ResourceID: estimated.ID, Adapter: "aws-public", TotalCost: 9, EstimatedCost: 9, PluginEstimated: true},
			{
				ResourceID: partly.ID, Adapter: "aws-ce", TotalCost: 9, BilledCost: 5, EstimatedCost: 4,
				PluginEstimated: true, Provenance: engine.CostProvenanceBilled,
			},
			{ResourceID: unpriced.ID, Adapter: "aws-public", TotalCost: 7, Currency: "USD"},
		}, nil, time.Now())

	require.Len(t, reg.Assets, 4)
	assert.Equal(t, "aws-public", reg.Assets[0].PluginSource, "a cached price names the same plugin")
	assert.Equal(t, "db.t4g.micro", reg.Assets[0].SKU)
	assert.Equal(t, map[string]string{"env": "prod"}, reg.Assets[0].Tags, "no credential or secret tag")
	require.NotNil(t, reg.Assets[0].ActualMtdCost)
	assert.Zero(t, *reg.Assets[0].ActualMtdCost, "a billed zero is a cost")
	assert.Nil(t, reg.Assets[1].ActualMtdCost, "a plugin's estimate is not an actual cost")
	require.NotNil(t, reg.Assets[2].ActualMtdCost)
	assert.InDelta(t, 9, *reg.Assets[2].ActualMtdCost, 1e-9, "the bill plus the days it lacks, as cost actual prints")
	assert.Nil(t, reg.Assets[3].ActualMtdCost, "a cost the plugin does not mark as a bill is not actual cost")
	assert.Equal(t, 1, reg.Totals.UnpricedCount, "a zero price is a price")
}

func TestBuildAssetRegister_LeavesOutPulumiInternalTags(t *testing.T) {
	t.Parallel()

	reg := engine.BuildAssetRegister("prod", []engine.ResourceDescriptor{{
		ID: "urn:pulumi:prod::app::azure-native:storage:StorageAccount::a", Type: "azure-native:storage:StorageAccount",
		Properties: map[string]any{"tags": map[string]any{"__defaults": []any{}, "env": "prod"}},
	}}, nil, nil, nil, time.Now())
	require.Len(t, reg.Assets, 1)
	assert.Equal(t, map[string]string{"env": "prod"}, reg.Assets[0].Tags)
}

func TestAssetCSVEscapesTagSeparators(t *testing.T) {
	t.Parallel()

	reg := engine.AssetRegister{Assets: []engine.AssetRecord{{
		URN: "a", Tags: map[string]string{"note": `blue;env=prod\x`, "k=1": "v"},
	}}}
	var out bytes.Buffer
	require.NoError(t, engine.WriteAssetRegister(&out, engine.AssetFormatCSV, reg))
	rows, err := csv.NewReader(&out).ReadAll()
	require.NoError(t, err)
	assert.Equal(t, `k\=1=v;note=blue\;env=prod\\x`, rows[1][15])
}

func TestBuildAssetRegister_NamesTerraformAddress(t *testing.T) {
	t.Parallel()

	const address = `aws_instance.web["team::prod"]`
	reg := engine.BuildAssetRegister("", []engine.ResourceDescriptor{{ID: address, Type: "aws_instance"}},
		nil, nil, nil, time.Now())
	require.Len(t, reg.Assets, 1)
	assert.Equal(t, address, reg.Assets[0].Name)
}

func TestAssetCSVNeutralizesFormulas(t *testing.T) {
	t.Parallel()

	price := -1.5
	reg := engine.AssetRegister{Assets: []engine.AssetRecord{{
		URN: "a", Name: "=1+1", Type: "\tx", CloudID: "-x", Region: "us-east-1", ProjectedMonthlyCost: &price,
		Tags: map[string]string{"@k": "v"},
	}}}
	var out bytes.Buffer
	require.NoError(t, engine.WriteAssetRegister(&out, engine.AssetFormatCSV, reg))
	rows, err := csv.NewReader(&out).ReadAll()
	require.NoError(t, err)
	row := rows[1]
	assert.Equal(t, []string{"a", "'=1+1", "'\tx", "", "us-east-1", "", "'-x"}, row[:7])
	assert.Equal(t, "-1.50", row[11], "a number stays a number")
	assert.Equal(t, "'@k=v", row[15])
}

// assertAssetGolden compares got with testdata/assets/<name>, rewriting the
// file instead when UPDATE_GOLDEN is set.
func assertAssetGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", "assets", name)
	if os.Getenv("UPDATE_GOLDEN") != "" {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, got, 0o600))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got))
}
