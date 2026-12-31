package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/cloudhistory"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/pulumicloud"
)

func devStack() history.StackContext { return history.StackContext{Project: "shop", Stack: "dev"} }

// exportsClient serves stack exports by version and records the reads.
type exportsClient struct {
	pulumicloud.Client

	mu      sync.Mutex
	exports map[int][]byte
	read    []int
}

func (c *exportsClient) ExportVersion(_ context.Context, _ pulumicloud.StackRef, version int) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.read = append(c.read, version)
	data, ok := c.exports[version]
	if !ok {
		return nil, errors.New("SECRET export failure")
	}
	return data, nil
}

func cloudListing(client pulumicloud.Client, updates ...history.CloudUpdate) func(
	context.Context) (cloudhistory.UpdateListing, cloudhistory.Request, error) {
	return func(context.Context) (cloudhistory.UpdateListing, cloudhistory.Request, error) {
		return cloudhistory.UpdateListing{Updates: updates, Client: client}, cloudhistory.Request{}, nil
	}
}

func cloudUpdate(version int, kind, result string, at time.Time) history.CloudUpdate {
	return history.CloudUpdate{
		Version: version, Kind: kind, Result: result, Start: at.Add(-time.Minute).Unix(), End: at.Unix(),
	}
}

func historyEntry(version int, kind, result string, at time.Time) string {
	return fmt.Sprintf(
		`{"version":%d,"kind":%q,"result":%q,"startTime":%q,"endTime":%q,"environment":{"git.head":"abc"}}`,
		version, kind, result, at.Add(-time.Minute).Format(time.RFC3339), at.Format(time.RFC3339))
}

func pages(contents ...string) (func(context.Context, int) ([]byte, error), *int) {
	reads := new(int)
	return func(_ context.Context, number int) ([]byte, error) {
		*reads++
		if number > len(contents) {
			return []byte("[]"), nil
		}
		return []byte("[" + contents[number-1] + "]"), nil
	}, reads
}

func checkpoint(version int, at time.Time, resources ...history.CostResource) history.CostSnapshot {
	return history.CostSnapshot{Version: version, Timestamp: at, Resources: resources}
}

func checkpoints(snapshots ...history.CostSnapshot) func(
	context.Context) ([]history.CostSnapshot, []history.CostAnnotation, error) {
	return func(context.Context) ([]history.CostSnapshot, []history.CostAnnotation, error) {
		return snapshots, nil, nil
	}
}

func pricedDB(name, sku string, monthly float64) history.CostResource {
	return history.CostResource{
		URN: blameURN(blameDBType, name), Type: blameDBType, Provider: "aws",
		SKU: sku, Region: "us-east-1", MonthlyCost: monthly,
	}
}

func loadHistory(t *testing.T, deps blameHistoryDeps, resources ...engine.ResourceDescriptor) blameHistory {
	t.Helper()
	deps.stack = devStack()
	loaded, err := loadBlameHistory(context.Background(), deps, december(18), december(28), resources)
	require.NoError(t, err)
	return loaded
}

func versions(loaded blameHistory) []int {
	var found []int
	for _, deployment := range loaded.deployments {
		found = append(found, deployment.Version)
	}
	return found
}

func TestBlameHistorySelectsTheSameUpdatesFromBothSources(t *testing.T) {
	t.Parallel()
	type row struct {
		kind, result string
		day          int
	}
	rows := []row{
		{"update", "succeeded", 10},
		{"update", "succeeded", 20}, {"destroy", "succeeded", 21}, {"update", "failed", 22},
		{"refresh", "succeeded", 23}, {"preview", "succeeded", 24}, {"import", "succeeded", 24},
		{"update", "in-progress", 25}, {"update", "", 25}, {"update", "succeeded", 29},
	}
	var listed []history.CloudUpdate
	var entries []string
	for i, item := range rows {
		listed = append(listed, cloudUpdate(i+1, item.kind, item.result, december(item.day)))
		entries = append([]string{historyEntry(i+1, item.kind, item.result, december(item.day))}, entries...)
	}
	page, _ := pages(strings.Join(entries, ","))
	want := []int{2, 3, 4}

	local := loadHistory(t, blameHistoryDeps{page: page})
	assert.Equal(t, want, versions(local))
	assert.Equal(t, blame.SourceLocal, local.source)
	assert.Equal(t, "abc", local.deployments[0].Commit)
	assert.Equal(t, december(20), local.deployments[0].Timestamp)

	unread := func(context.Context, int) ([]byte, error) {
		assert.Fail(t, "the Pulumi CLI is not needed when Pulumi Cloud answered")
		return nil, errors.New("unexpected")
	}
	cloud := loadHistory(t, blameHistoryDeps{cloud: cloudListing(&exportsClient{}, listed...), page: unread})
	assert.Equal(t, want, versions(cloud))
	assert.Equal(t, blame.SourcePulumiCloud, cloud.source)
}

func TestBlameHistoryStopsPagingAtThePeriodStart(t *testing.T) {
	t.Parallel()
	page, reads := pages(
		historyEntry(9, "update", "succeeded", december(25))+","+historyEntry(8, "update", "succeeded", december(22)),
		historyEntry(8, "update", "succeeded", december(22))+","+historyEntry(7, "update", "succeeded", december(17)),
		historyEntry(6, "update", "succeeded", december(16)))
	loaded := loadHistory(t, blameHistoryDeps{page: page})
	assert.Equal(t, []int{8, 9}, versions(loaded))
	assert.Equal(t, 2, *reads)
}

func TestBlameHistoryComparesAdjacentCheckpoints(t *testing.T) {
	t.Parallel()
	small, large := pricedDB("db", "db.t4g.large", 50), pricedDB("db", "db.r6g.2xlarge", 500)
	for name, tc := range map[string]struct {
		between  string
		compared bool
	}{
		"only a refresh between":  {historyEntry(5, "refresh", "succeeded", december(21)), true},
		"another update between":  {historyEntry(5, "update", "succeeded", december(21)), false},
		"a failed update between": {historyEntry(5, "update", "failed", december(21)), false},
		"an unknown version":      {historyEntry(3, "update", "succeeded", december(19)), false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			page, _ := pages(historyEntry(6, "update", "succeeded", december(24)) + "," + tc.between)
			loaded := loadHistory(t, blameHistoryDeps{page: page, checkpoints: checkpoints(
				checkpoint(4, december(20), small, pricedDB("gone", "db.t4g.large", 5)),
				checkpoint(6, december(24), large, pricedDB("new", "db.t4g.large", 5)))})
			last := loaded.deployments[len(loaded.deployments)-1]
			require.Equal(t, 6, last.Version)
			assert.False(t, last.Verified, "a checkpoint does not show every input")
			if !tc.compared {
				assert.Empty(t, last.Changes)
				return
			}
			change := last.Changes[small.URN]
			assert.Equal(t, blame.OperationUpdate, change.Operation)
			assert.Equal(t, "db.t4g.large", change.BeforeSKU)
			assert.Equal(t, "db.r6g.2xlarge", change.AfterSKU)
			assert.InDelta(t, 500, *change.AfterMonthly, 0)
			assert.Equal(t, blame.OperationDelete, last.Changes[blameURN(blameDBType, "gone")].Operation)
			assert.Equal(t, blame.OperationCreate, last.Changes[blameURN(blameDBType, "new")].Operation)
		})
	}
}

func TestBlameHistoryMergesSourcesByVersion(t *testing.T) {
	t.Parallel()
	loaded := loadHistory(t, blameHistoryDeps{
		cloud: cloudListing(&exportsClient{}, cloudUpdate(6, "update", "succeeded", december(24))),
		checkpoints: checkpoints(
			checkpoint(
				5,
				december(22),
				pricedDB("db", "small", 1),
			),
			checkpoint(6, december(24), pricedDB("db", "big", 9)),
		),
	})
	assert.Equal(t, []int{5, 6}, versions(loaded))
	assert.Equal(t, blame.SourceMerged, loaded.source)
	assert.Equal(t, blame.SourceLocal, loaded.deployments[0].Source)
	assert.Equal(t, blame.SourcePulumiCloud, loaded.deployments[1].Source)
	assert.Equal(t, "big", loaded.deployments[1].Changes[blameURN(blameDBType, "db")].AfterSKU)
}

func TestBlameHistoryFindsCreatedAndReplacedResources(t *testing.T) {
	t.Parallel()
	at := func(name, id string, properties map[string]any) engine.ResourceDescriptor {
		resource := dbResource(name)
		resource.Properties = map[string]any{
			engine.PropertyPulumiCreated: "2026-12-23T23:59:30Z", engine.PropertyPulumiCloudID: id,
		}
		for key, value := range properties {
			resource.Properties[key] = value
		}
		return resource
	}
	early := at("early", "e-1", map[string]any{engine.PropertyPulumiCreated: "2026-12-23T10:00:00Z"})
	imported := at("imported", "i-1", map[string]any{engine.PropertyPulumiExternal: "true"})
	page, _ := pages(historyEntry(6, "update", "succeeded", december(24)))
	loaded := loadHistory(t, blameHistoryDeps{
		page: page,
		identities: func(time.Time, time.Time) ([]history.ResourceHistoryEntry, error) {
			seen := func(id string, first, last int) history.ResourceHistoryEntry {
				return history.ResourceHistoryEntry{
					URN: blameURN(blameDBType, "replaced"), CloudID: id,
					FirstSeen: december(first).Unix(), LastSeen: december(last).Unix(),
				}
			}
			return []history.ResourceHistoryEntry{seen("r-0", 1, 5), seen("r-1", 6, 23), seen("r-2", 24, 28)}, nil
		},
	}, at("new", "n-1", nil), at("replaced", "r-2", nil), early, imported)

	changes := loaded.deployments[0].Changes
	assert.Len(t, changes, 2)
	assert.Equal(t, blame.OperationCreate, changes[blameURN(blameDBType, "new")].Operation)
	replaced := changes[blameURN(blameDBType, "replaced")]
	assert.Equal(t, blame.OperationReplace, replaced.Operation)
	assert.Equal(t, "r-1", replaced.BeforeCloudID)
	assert.Equal(t, "r-2", replaced.AfterCloudID)
}

func TestBlameHistoryUnavailable(t *testing.T) {
	t.Parallel()
	failing := func(context.Context, int) ([]byte, error) { return nil, errors.New("SECRET subprocess text") }
	refused := func(context.Context) (cloudhistory.UpdateListing, cloudhistory.Request, error) {
		return cloudhistory.UpdateListing{Reason: string(pulumicloud.NoPermission)}, cloudhistory.Request{}, nil
	}
	old := checkpoints(checkpoint(1, december(1)))
	var logs bytes.Buffer
	ctx := zerolog.New(&logs).Level(zerolog.InfoLevel).WithContext(context.Background())
	loaded, err := loadBlameHistory(
		ctx,
		blameHistoryDeps{
			stack:       devStack(),
			page:        failing,
			cloud:       refused,
			checkpoints: old,
		},
		december(18),
		december(28),
		nil,
	)
	require.NoError(t, err)
	assert.Equal(t, blame.SourceUnavailable, loaded.source)
	notes := strings.Join(loaded.notes, "\n")
	assert.Contains(t, notes, "no_permission")
	assert.Contains(t, notes, "finfocus cost history collect")
	assert.Contains(t, notes, "cost.history.pulumi_cloud.enabled")
	assert.NotContains(t, notes+logs.String(), "SECRET")

	page, _ := pages("")
	empty := loadHistory(t, blameHistoryDeps{page: page})
	assert.Equal(t, blame.SourceLocal, empty.source, "a stack with no update was still read")
	assert.Empty(t, empty.notes)
}

func TestBlameHistorySkipsAnotherStacksHistory(t *testing.T) {
	t.Parallel()
	for _, stack := range []history.StackContext{{Project: "shop", Stack: "prod"}, {Project: "blog", Stack: "dev"}} {
		loaded, err := loadBlameHistory(context.Background(), blameHistoryDeps{
			stack: stack,
			cloud: func(context.Context) (cloudhistory.UpdateListing, cloudhistory.Request, error) {
				assert.Fail(t, "history of another stack was read")
				return cloudhistory.UpdateListing{}, cloudhistory.Request{}, nil
			},
		}, december(18), december(28), []engine.ResourceDescriptor{dbResource("db")})
		require.NoError(t, err)
		assert.Equal(t, blame.SourceUnavailable, loaded.source)
		require.Len(t, loaded.notes, 1)
		assert.Contains(t, loaded.notes[0], "different stack")
	}
}

func TestBlameHistoryRequiredCloudFailure(t *testing.T) {
	t.Parallel()
	want := cloudhistory.UnreadableUpdates()
	_, err := loadBlameHistory(context.Background(), blameHistoryDeps{
		cloud: func(context.Context) (cloudhistory.UpdateListing, cloudhistory.Request, error) {
			return cloudhistory.UpdateListing{}, cloudhistory.Request{}, want
		},
	}, december(18), december(28), nil)
	require.ErrorIs(t, err, want)
}

func TestCompareUpdatesReadsOnlyCorrelatedPairs(t *testing.T) {
	t.Parallel()
	small := stackExportJSON(t, dbExport("db", "db-1", map[string]any{"allocatedStorage": 20}, nil))
	large := stackExportJSON(t, dbExport("db", "db-1", map[string]any{"allocatedStorage": 90}, nil))
	client := &exportsClient{exports: map[int][]byte{5: small, 6: large, 7: large, 8: stackExportJSON(t)}}
	deps := blameHistoryDeps{
		cloud: cloudListing(client,
			cloudUpdate(1, "update", "succeeded", december(19)),
			cloudUpdate(6, "update", "succeeded", december(24)),
			cloudUpdate(7, "update", "succeeded", december(24).Add(time.Hour)),
			cloudUpdate(8, "update", "failed", december(24).Add(2*time.Hour)),
			cloudUpdate(9, "update", "succeeded", december(27))),
		checkpoints: checkpoints(
			checkpoint(5, december(20), pricedDB("db", "", 10)), checkpoint(6, december(24), pricedDB("db", "", 40))),
	}
	loaded := loadHistory(t, deps)
	require.NoError(t, loaded.compareUpdates(
		context.Background(), deps, []time.Time{december(24)}, 48*time.Hour))
	assert.ElementsMatch(t, []int{5, 6, 7, 8}, client.read, "each version once, and none outside the window")
	verified := map[int]blame.Deployment{}
	for _, deployment := range loaded.deployments {
		verified[deployment.Version] = deployment
	}
	assert.True(t, verified[6].Verified)
	change := verified[6].Changes[blameURN(blameDBType, "db")]
	assert.Equal(t, []string{"allocatedStorage"}, change.ChangedInputs)
	assert.InDelta(t, 40, *change.AfterMonthly, 0)
	assert.True(t, verified[7].Verified)
	assert.Empty(t, verified[7].Changes)
	assert.True(t, verified[8].Verified, "a failed update can still change resources")
	assert.Equal(t, blame.ResultFailed, verified[8].Result)
	assert.Equal(t, blame.OperationDelete, verified[8].Changes[blameURN(blameDBType, "db")].Operation)
	for _, version := range []int{1, 9} {
		assert.False(t, verified[version].Verified, "version %d", version)
	}
	assert.Empty(t, loaded.notes)
}

func TestCompareUpdatesFirstVersionAndFailures(t *testing.T) {
	t.Parallel()
	only := stackExportJSON(t, dbExport("db", "db-1", nil, nil))
	client := &exportsClient{exports: map[int][]byte{1: only}}
	deps := blameHistoryDeps{cloud: cloudListing(client,
		cloudUpdate(1, "update", "succeeded", december(24)), cloudUpdate(2, "update", "succeeded", december(24)))}
	loaded := loadHistory(t, deps)
	days := []time.Time{december(24)}
	require.NoError(t, loaded.compareUpdates(context.Background(), deps, days, 48*time.Hour))
	assert.Equal(t, blame.OperationCreate, loaded.deployments[0].Changes[blameURN(blameDBType, "db")].Operation)
	assert.False(t, loaded.deployments[1].Verified)
	notes := loaded.comparison.notes()
	require.Len(t, notes, 1)
	assert.Contains(t, notes[0], "the resources of 1 update,")
	assert.NotContains(t, notes[0], "SECRET")

	deps.required = true
	loaded = loadHistory(t, deps)
	var required *cloudhistory.RequiredError
	require.ErrorAs(t, loaded.compareUpdates(context.Background(), deps, days, 48*time.Hour), &required)

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	loaded = loadHistory(t, deps)
	require.ErrorIs(t, loaded.compareUpdates(canceled, deps, days, 48*time.Hour), context.Canceled)
}

func TestCompareUpdatesIsBounded(t *testing.T) {
	t.Parallel()
	client := &exportsClient{exports: map[int][]byte{}}
	var listed []history.CloudUpdate
	for version := 1; version <= maxComparedUpdates+5; version++ {
		client.exports[version] = stackExportJSON(t)
		listed = append(
			listed,
			cloudUpdate(version, "update", "succeeded", december(24).Add(time.Duration(version)*time.Minute)),
		)
	}
	deps := blameHistoryDeps{cloud: cloudListing(client, listed...)}
	loaded := loadHistory(t, deps)
	require.NoError(t, loaded.compareUpdates(context.Background(), deps, []time.Time{december(24)}, 48*time.Hour))
	assert.Len(t, client.read, maxComparedUpdates+1)
	assert.NotContains(t, client.read, 4)
	require.NoError(t, loaded.compareUpdates(context.Background(), deps, []time.Time{december(24)}, 48*time.Hour))
	assert.Len(t, client.read, maxComparedUpdates+1, "the limit covers the whole report")
	notes := loaded.comparison.notes()
	require.Len(t, notes, 1)
	assert.Contains(t, notes[0], "Only 50 updates")
}
