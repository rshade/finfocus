package cli

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
)

func completionTimes(loaded blameHistory) []time.Time {
	var found []time.Time
	for _, deployment := range loaded.deployments {
		found = append(found, deployment.Timestamp)
	}
	return found
}

func TestBlameHistoryKeepsEveryUpdateWithoutAVersion(t *testing.T) {
	t.Parallel()
	unversioned := func(day int) string { return historyEntry(0, "update", "succeeded", december(day)) }
	page, reads := pages(
		unversioned(25)+","+unversioned(22),
		unversioned(22)+","+unversioned(20),
		unversioned(20))
	loaded := loadHistory(t, blameHistoryDeps{page: page})
	assert.Equal(t, []time.Time{december(20), december(22), december(25)}, completionTimes(loaded))
	assert.Equal(t, 3, *reads, "the page that repeats a known update is the last one")
}

func TestBlameHistoryGivesAChangeToItsOwnUpdateWithoutAVersion(t *testing.T) {
	t.Parallel()
	page, _ := pages(historyEntry(0, "update", "succeeded", december(24)) + "," +
		historyEntry(0, "update", "succeeded", december(21)))
	db := dbResource("db")
	db.Properties = map[string]any{engine.PropertyPulumiCreated: "2026-12-23T23:59:30Z"}
	loaded := loadHistory(t, blameHistoryDeps{page: page}, db)
	require.Len(t, loaded.deployments, 2)
	assert.Empty(t, loaded.deployments[0].Changes)
	assert.Equal(t, blame.OperationCreate, loaded.deployments[1].Changes[db.ID].Operation)
}

func TestBlameHistoryMergesACollectedDestroyWithoutAVersion(t *testing.T) {
	t.Parallel()
	page, _ := pages(historyEntry(0, "update", "succeeded", december(24)) + "," +
		historyEntry(0, "destroy", "succeeded", december(21)))
	loaded := loadHistory(t, blameHistoryDeps{
		page: page,
		checkpoints: func(context.Context) ([]history.CostSnapshot, []history.CostAnnotation, error) {
			return []history.CostSnapshot{checkpoint(0, december(21).Add(-time.Minute))},
				[]history.CostAnnotation{{Kind: updateKindDestroy}}, nil
		},
	})
	require.Len(t, loaded.deployments, 2, "both sources hold the same destroy")
	assert.Equal(t, updateKindDestroy, loaded.deployments[0].Kind)
	assert.Equal(t, december(21), loaded.deployments[0].Timestamp, "the list knows the completion time")
	assert.Equal(t, updateKindUpdate, loaded.deployments[1].Kind)
}

func TestCheckpointChangesSkipsACheckpointWithoutAVersion(t *testing.T) {
	t.Parallel()
	changes, kept := checkpointChanges([]history.CostSnapshot{
		checkpoint(0, december(20)), checkpoint(1, december(24), pricedDB("db", "db.t4g.large", 50)),
	}, nil)
	assert.Empty(t, changes)
	assert.Empty(t, kept)
}

func TestCompareUpdatesLeavesAnUpdateWithoutAVersionUnverified(t *testing.T) {
	t.Parallel()
	page, _ := pages(historyEntry(0, "update", "succeeded", december(24)))
	client := &exportsClient{}
	for name, deps := range map[string]blameHistoryDeps{
		"no Pulumi Cloud":   {page: page},
		"with Pulumi Cloud": {cloud: cloudListing(client, cloudUpdate(0, "update", "succeeded", december(24)))},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			loaded := loadHistory(t, deps)
			require.NoError(t, loaded.compareUpdates(t.Context(), deps, []time.Time{december(24)}, 48*time.Hour))
			require.Len(t, loaded.deployments, 1)
			assert.False(t, loaded.deployments[0].Verified)
			assert.Empty(t, client.read)
			notes := loaded.comparison.notes()
			require.Len(t, notes, 1, "Pulumi Cloud is no advice for such a stack")
			assert.Contains(t, notes[0], "no version number")
		})
	}
}

func TestCompareExportsSecretInputs(t *testing.T) {
	t.Parallel()
	envelope := func(field, value string) map[string]any {
		return map[string]any{blameSecretKey: blameSecretMark, field: value}
	}
	encrypted := func(value string) map[string]any { return envelope("ciphertext", value) }
	asset := func(hash string) map[string]any {
		return map[string]any{blameSecretKey: "c44067f5952c0a294b673a41bacd8c17", "hash": hash}
	}
	for name, tc := range map[string]struct {
		input         string
		before, after any
		changed       bool
	}{
		"encrypted again":         {"setting", encrypted("a"), encrypted("b"), false},
		"encrypted again in list": {"setting", []any{"x", encrypted("a")}, []any{"x", encrypted("b")}, false},
		"encrypted again in map": {
			"setting", map[string]any{"k": encrypted("a")}, map[string]any{"k": encrypted("b")}, false,
		},
		"encrypted credential": {"masterPassword", encrypted("a"), encrypted("b"), false},
		"plain credential":     {"masterPassword", "SECRET-OLD", "SECRET-NEW", true},
		"readable secret":      {"setting", envelope("plaintext", "SECRET-OLD"), envelope("plaintext", "SECRET-NEW"), true},
		"became secret":        {"setting", "SECRET-OLD", encrypted("b"), true},
		"stopped being secret": {"setting", encrypted("a"), "SECRET-NEW", true},
		"other value beside a secret": {
			"setting", map[string]any{"k": encrypted("a"), "size": 1.0},
			map[string]any{"k": encrypted("b"), "size": 2.0}, true,
		},
		"asset content": {"code", asset("a"), asset("b"), true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			names, undisclosed := changedInputNames(
				map[string]any{tc.input: tc.before},
				map[string]any{tc.input: tc.after},
			)
			assert.Empty(t, names)
			assert.Equal(t, tc.changed, undisclosed)
		})
	}
}

func TestCompareUpdatesKeepsAPriceOnlyCheckpointsShow(t *testing.T) {
	t.Parallel()
	same := stackExportJSON(t, dbExport("db", "db-1", nil, nil))
	deps := blameHistoryDeps{
		cloud: cloudListing(&exportsClient{exports: map[int][]byte{5: same, 6: same}},
			cloudUpdate(6, "update", "succeeded", december(24))),
		checkpoints: checkpoints(
			checkpoint(5, december(10), pricedDB("db", "small", 10)),
			checkpoint(6, december(24), pricedDB("db", "big", 40))),
	}
	loaded := loadHistory(t, deps)
	require.NoError(t, loaded.compareUpdates(t.Context(), deps, []time.Time{december(24)}, 48*time.Hour))
	require.Len(t, loaded.deployments, 1)
	assert.True(t, loaded.deployments[0].Verified)
	before, after, urn := 10.0, 40.0, blameURN(blameDBType, "db")
	assert.Equal(t, map[string]blame.ResourceChangeSummary{urn: {
		URN: urn, Type: blameDBType, Provider: "aws", Operation: blame.OperationUpdate,
		BeforeMonthly: &before, AfterMonthly: &after,
	}}, loaded.deployments[0].Changes, "the exports disprove the SKU change")
}

func TestWithMonthlyCostsDropsWhatExportsDisprove(t *testing.T) {
	t.Parallel()
	ten, forty := 10.0, 40.0
	for name, tc := range map[string]struct {
		priced blame.ResourceChangeSummary
		kept   bool
	}{
		"created": {blame.ResourceChangeSummary{Operation: blame.OperationCreate, AfterMonthly: &forty}, false},
		"deleted": {blame.ResourceChangeSummary{Operation: blame.OperationDelete, BeforeMonthly: &ten}, false},
		"SKU only": {blame.ResourceChangeSummary{
			Operation: blame.OperationUpdate, BeforeSKU: "a", AfterSKU: "b", BeforeMonthly: &ten, AfterMonthly: &ten,
		}, false},
		"replaced at another price": {blame.ResourceChangeSummary{
			Operation: blame.OperationReplace, BeforeCloudID: "a", AfterCloudID: "b",
			BeforeMonthly: &ten, AfterMonthly: &forty,
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := withMonthlyCosts(map[string]blame.ResourceChangeSummary{},
				map[string]blame.ResourceChangeSummary{"urn": tc.priced})
			if !tc.kept {
				assert.Empty(t, got)
				return
			}
			assert.Equal(t, blame.ResourceChangeSummary{
				URN: "urn", Operation: blame.OperationUpdate, BeforeMonthly: &ten, AfterMonthly: &forty,
			}, got["urn"])
		})
	}
}
