package cloudhistory

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/esc"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/pulumicloud"
)

func TestImportListFreshnessAnd304(t *testing.T) {
	t.Parallel()
	deps, req, client, store := importFixture(t)
	now := deps.Now()
	deps.Now = func() time.Time { return now }
	client.updates = []pulumicloud.UpdateRecord{{Version: 1, Kind: "update", End: req.From.Unix() + 1}}
	_, err := Import(context.Background(), deps, req)
	require.NoError(t, err)
	_, err = Import(context.Background(), deps, req)
	require.NoError(t, err)
	assert.Equal(t, 1, client.lists)
	now = now.Add(time.Hour)
	client.notModified = true
	result, err := Import(context.Background(), deps, req)
	require.NoError(t, err)
	assert.Equal(t, 2, client.lists)
	assert.Equal(t, "tag", client.etag)
	assert.Equal(t, 1, result.FromCache)
	rec, found, err := store.GetUpdateList(cloudCacheNamespace(req))
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, now.Unix(), rec.FetchedAt)
	require.Len(t, rec.Updates, 1)
}

func TestUpdateListKeepsDeploymentMetadata(t *testing.T) {
	t.Parallel()
	deps, req, client, store := importFixture(t)
	client.updates = []pulumicloud.UpdateRecord{{
		Version: 1, Kind: "update", Result: "succeeded", End: req.From.Unix() + 1,
		Commit: "a91f3c2", Branch: "main", PullRequest: "312", ResourceChanges: map[string]int{"update": 1},
	}}
	_, err := Import(context.Background(), deps, req)
	require.NoError(t, err)
	rec, found, err := store.GetUpdateList(cloudCacheNamespace(req))
	require.NoError(t, err)
	require.True(t, found)
	require.Len(t, rec.Updates, 1)
	assert.Equal(t, "a91f3c2", rec.Updates[0].Commit)
	assert.Equal(t, "main", rec.Updates[0].Branch)
	assert.Equal(t, "312", rec.Updates[0].PullRequest)
	assert.Equal(t, map[string]int{"update": 1}, rec.Updates[0].ResourceChanges)
}

func TestUpdateListRefetchesOlderMetadataOnce(t *testing.T) {
	t.Parallel()
	deps, req, client, store := importFixture(t)
	client.updates = []pulumicloud.UpdateRecord{{
		Version: 1, Kind: "update", End: req.From.Unix() + 1, Commit: "a91f3c2",
	}}
	require.NoError(t, store.PutUpdateList(cloudCacheNamespace(req), history.UpdateListRecord{
		FetchedAt: deps.Now().Unix(),
		ETag:      "old-tag",
		Updates:   []history.CloudUpdate{{Version: 1, Kind: "update", End: req.From.Unix() + 1}},
	}))

	_, err := Import(context.Background(), deps, req)
	require.NoError(t, err)
	assert.Equal(t, 1, client.lists, "an old record is refetched inside its freshness hour")
	assert.Empty(t, client.etag, "an old record is refetched without its ETag, or a 304 would keep it")
	rec, _, err := store.GetUpdateList(cloudCacheNamespace(req))
	require.NoError(t, err)
	require.Len(t, rec.Updates, 1)
	assert.Equal(t, "a91f3c2", rec.Updates[0].Commit)

	_, err = Import(context.Background(), deps, req)
	require.NoError(t, err)
	assert.Equal(t, 1, client.lists, "a current record honors the freshness hour again")
}

type concurrentClient struct {
	*fakeClient

	active, peak atomic.Int64
}

func (*concurrentClient) ExportVersion(context.Context, pulumicloud.StackRef, int) ([]byte, error) {
	return nil, errors.New("export not expected")
}

func (c *concurrentClient) ExportIdentities(
	ctx context.Context,
	stack pulumicloud.StackRef,
	v int,
) ([]pulumicloud.Identity, error) {
	active := c.active.Add(1)
	defer c.active.Add(-1)
	for {
		peak := c.peak.Load()
		if peak >= active || c.peak.CompareAndSwap(peak, active) {
			break
		}
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(10 * time.Millisecond):
	}
	return c.fakeClient.ExportIdentities(ctx, stack, v)
}

func TestImportBoundedConcurrency(t *testing.T) {
	t.Parallel()
	deps, req, base, _ := importFixture(t)
	client := &concurrentClient{fakeClient: base}
	deps.NewClient = func(esc.Session) pulumicloud.Client { return client }
	for v := 1; v <= 100; v++ {
		base.updates = append(
			base.updates,
			pulumicloud.UpdateRecord{Version: v, Kind: "update", End: req.From.Unix() + int64(v)},
		)
	}
	start := time.Now()
	result, err := Import(context.Background(), deps, req)
	require.NoError(t, err)
	assert.Equal(t, 100, result.Fetched)
	assert.Greater(t, client.peak.Load(), int64(1))
	assert.LessOrEqual(t, client.peak.Load(), int64(5))
	assert.Less(t, time.Since(start), 60*time.Second)
	client.fetched = nil
	result, err = Import(context.Background(), deps, req)
	require.NoError(t, err)
	assert.Zero(t, result.Fetched)
	assert.Equal(t, 100, result.FromCache)
	assert.Empty(t, client.fetched)
}
