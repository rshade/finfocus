package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/blame"
)

const (
	blameSecretKey  = "4dabf18193072939515e22adb298388d"
	blameSecretMark = "1b47061264138c4ac30d75fd1eb44270"
	blameDBType     = "aws:rds/instance:Instance"
	blameProvider   = "urn:pulumi:dev::shop::pulumi:providers:aws::main"
)

func blameURN(resourceType, name string) string {
	return "urn:pulumi:dev::shop::" + resourceType + "::" + name
}

type exportResource map[string]any

func dbExport(name, id string, inputs, outputs map[string]any) exportResource {
	return exportResource{
		"urn": blameURN(blameDBType, name), "type": blameDBType, "id": id, "custom": true,
		"provider": blameProvider + "::p1", "inputs": inputs, "outputs": outputs,
	}
}

func providerExport(region string) exportResource {
	return exportResource{
		"urn": blameProvider, "type": "pulumi:providers:aws", "id": "p1", "custom": true,
		"inputs": map[string]any{"region": region}, "outputs": map[string]any{"region": region},
	}
}

func stackExportJSON(t *testing.T, resources ...exportResource) []byte {
	t.Helper()
	if resources == nil {
		resources = []exportResource{}
	}
	data, err := json.Marshal(map[string]any{
		"version": 3, "deployment": map[string]any{"manifest": map[string]any{}, "resources": resources},
	})
	require.NoError(t, err)
	return data
}

func compared(t *testing.T, before, after []byte) map[string]blame.ResourceChangeSummary {
	t.Helper()
	changes, err := compareExports(context.Background(), before, after)
	require.NoError(t, err)
	return changes
}

func TestCompareExportsOperations(t *testing.T) {
	t.Parallel()
	small := map[string]any{"instanceClass": "db.t4g.large", "engine": "postgres"}
	large := map[string]any{"instanceClass": "db.r6g.2xlarge", "engine": "postgres"}
	component := exportResource{"urn": blameURN("my:Component", "c"), "type": "my:Component", "custom": false}
	before := stackExportJSON(t, providerExport("us-east-1"),
		dbExport("same", "db-1", small, nil), dbExport("resized", "db-2", small, nil),
		dbExport("replaced", "db-3", small, nil), dbExport("gone", "db-4", small, nil))
	after := stackExportJSON(t, providerExport("us-east-1"), component,
		dbExport("same", "db-1", small, map[string]any{"status": "available"}), dbExport("resized", "db-2", large, nil),
		dbExport("replaced", "db-3b", small, nil), dbExport("new", "db-5", large, nil))

	changes := compared(t, before, after)

	assert.Len(t, changes, 4, "components, providers, and output-only changes are left out")
	resized := changes[blameURN(blameDBType, "resized")]
	assert.Equal(t, blame.ResourceChangeSummary{
		URN: blameURN(blameDBType, "resized"), Type: blameDBType, BeforeType: blameDBType, Provider: "aws",
		Operation: blame.OperationUpdate, BeforeCloudID: "db-2", AfterCloudID: "db-2",
		BeforeSKU: "db.t4g.large", AfterSKU: "db.r6g.2xlarge",
		BeforeRegion: "us-east-1", AfterRegion: "us-east-1", ChangedInputs: []string{"instanceClass"},
	}, resized)
	replaced := changes[blameURN(blameDBType, "replaced")]
	assert.Equal(t, blame.OperationReplace, replaced.Operation)
	assert.Equal(t, "db-3", replaced.BeforeCloudID)
	assert.Equal(t, "db-3b", replaced.AfterCloudID)
	created := changes[blameURN(blameDBType, "new")]
	assert.Equal(t, blame.OperationCreate, created.Operation)
	assert.Empty(t, created.BeforeSKU)
	assert.Equal(t, "db.r6g.2xlarge", created.AfterSKU)
	assert.Empty(t, created.ChangedInputs, "a new resource has no changed input")
	gone := changes[blameURN(blameDBType, "gone")]
	assert.Equal(t, blame.OperationDelete, gone.Operation)
	assert.Equal(t, "db.t4g.large", gone.BeforeSKU)
	assert.Empty(t, gone.AfterSKU)
}

func TestCompareExportsReplacementKeepsTheCloudID(t *testing.T) {
	t.Parallel()
	database := func(created string) []byte {
		resource := dbExport("db", "db-1", nil, nil)
		if created != "" {
			resource["created"] = created
		}
		return stackExportJSON(t, resource)
	}
	const early, late = "2026-12-01T00:00:00Z", "2026-12-24T00:59:30Z"
	for name, tc := range map[string]struct {
		before, after string
		replaced      bool
	}{
		"made again":                      {early, late, true},
		"made again, no time before":      {"", late, true},
		"the same resource":               {early, early, false},
		"no time after it":                {early, "", false},
		"no time recorded on either side": {"", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			changes := compared(t, database(tc.before), database(tc.after))
			if !tc.replaced {
				assert.Empty(t, changes)
				return
			}
			assert.Equal(t, blame.OperationReplace, changes[blameURN(blameDBType, "db")].Operation)
		})
	}
}

func TestCompareExportsFirstVersion(t *testing.T) {
	t.Parallel()
	changes := compared(t, nil, stackExportJSON(t, dbExport("db", "db-1", map[string]any{}, nil)))
	require.Len(t, changes, 1)
	assert.Equal(t, blame.OperationCreate, changes[blameURN(blameDBType, "db")].Operation)
}

func TestCompareExportsProviderRegion(t *testing.T) {
	t.Parallel()
	inputs := map[string]any{"instanceClass": "db.t4g.large"}
	changes := compared(t,
		stackExportJSON(t, providerExport("us-east-1"), dbExport("db", "db-1", inputs, nil)),
		stackExportJSON(t, providerExport("eu-west-1"), dbExport("db", "db-1", inputs, nil)))
	change := changes[blameURN(blameDBType, "db")]
	assert.Equal(t, blame.OperationUpdate, change.Operation)
	assert.Equal(t, "us-east-1", change.BeforeRegion)
	assert.Equal(t, "eu-west-1", change.AfterRegion)
	assert.Empty(t, change.ChangedInputs)
}

func TestCompareExportsNamesNoSecretAndNoValue(t *testing.T) {
	t.Parallel()
	inputs := func(marker string) map[string]any {
		return map[string]any{
			"zones":            []any{marker},
			"allocatedStorage": marker,
			"masterPassword":   marker,
			"__defaults":       []any{marker},
			"direct":           map[string]any{blameSecretKey: blameSecretMark, "ciphertext": marker},
			"nested": map[string]any{
				"list": []any{map[string]any{blameSecretKey: blameSecretMark, "plaintext": marker}},
			},
		}
	}
	changes := compared(t,
		stackExportJSON(t, dbExport("db", "db-1", inputs("SECRET-OLD"), nil)),
		stackExportJSON(t, dbExport("db", "db-1", inputs("SECRET-NEW"), nil)))
	require.Len(t, changes, 1)
	change := changes[blameURN(blameDBType, "db")]
	assert.Equal(t, []string{"allocatedStorage", "zones"}, change.ChangedInputs)
	assert.NotContains(t, fmt.Sprintf("%+v", change), "SECRET")
}

func TestCompareExportsSecretSKUAndUnknownID(t *testing.T) {
	t.Parallel()
	secret := func(value string) map[string]any {
		return map[string]any{"instanceClass": map[string]any{blameSecretKey: blameSecretMark, "plaintext": value}}
	}
	changes := compared(t,
		stackExportJSON(t, dbExport("db", "04da6b54-80e4-46f7-96ec-b56ff0331ba9", secret("db.old"), nil)),
		stackExportJSON(t, dbExport("db", "db-1", secret("db.new"), nil)))
	change := changes[blameURN(blameDBType, "db")]
	assert.True(t, change.Undisclosed, "the change is known, and what changed is not said")
	assert.Equal(t, blame.OperationUpdate, change.Operation, "an unknown id proves no replacement")
	assert.Empty(t, change.ChangedInputs)
	assert.Empty(t, change.BeforeSKU+change.AfterSKU)
}

func TestCompareExportsKeepsTheLiveCopy(t *testing.T) {
	t.Parallel()
	old := dbExport("db", "db-1", map[string]any{"instanceClass": "db.t4g.large"}, nil)
	pending := dbExport("db", "db-1", map[string]any{"instanceClass": "db.t4g.large"}, nil)
	pending["delete"] = true
	live := dbExport("db", "db-2", map[string]any{"instanceClass": "db.r6g.2xlarge"}, nil)
	for _, order := range [][]exportResource{{live, pending}, {pending, live}} {
		changes := compared(t, stackExportJSON(t, old), stackExportJSON(t, order...))
		assert.Equal(t, "db-2", changes[blameURN(blameDBType, "db")].AfterCloudID)
	}
}

func TestCompareExportsRejectsMalformedState(t *testing.T) {
	t.Parallel()
	good := stackExportJSON(t)
	for _, pair := range [][2][]byte{{[]byte("{SECRET"), good}, {good, []byte("{SECRET")}} {
		_, err := compareExports(context.Background(), pair[0], pair[1])
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "SECRET")
	}
}
