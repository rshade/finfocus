package cloudhistory

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/esc"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/pulumicloud"
)

type brokenCache struct{ history.CloudCache }

func (brokenCache) GetUpdateList(string) (history.UpdateListRecord, bool, error) {
	return history.UpdateListRecord{}, false, errors.New("cache unreadable")
}

func TestListUpdatesWithAndWithoutACache(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*Deps){
		"cached":          func(*Deps) {},
		"no store":        func(d *Deps) { d.Store, d.Cache = nil, nil },
		"locked store":    func(d *Deps) { d.Store, d.Cache, d.StoreError = nil, nil, history.ErrHistoryLocked },
		"broken cache":    func(d *Deps) { d.Cache = brokenCache{} },
		"required, no db": func(d *Deps) { d.Store, d.Cache = nil, nil },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			deps, req, client, _ := importFixture(t)
			client.updates = []pulumicloud.UpdateRecord{{
				Version: 4, Kind: "update", Result: "failed", Start: 5, End: 9, Commit: "abc",
				ResourceChanges: map[string]int{"update": 2},
			}}
			change(&deps)
			if name == "required, no db" {
				req.Mode = config.Required
			}
			list, err := ListUpdates(context.Background(), deps, req)
			require.NoError(t, err)
			assert.Empty(t, list.Reason)
			assert.Equal(t, []history.CloudUpdate{{
				Version: 4, Kind: "update", Result: "failed", Start: 5, End: 9, Commit: "abc",
				ResourceChanges: map[string]int{"update": 2},
			}}, list.Updates)
			assert.Same(t, client, list.Client)
			assert.Empty(t, client.fetched, "listing reads no export")
		})
	}
}

func TestListUpdatesReusesTheCachedList(t *testing.T) {
	t.Parallel()
	deps, req, client, _ := importFixture(t)
	for range 2 {
		_, err := ListUpdates(context.Background(), deps, req)
		require.NoError(t, err)
	}
	assert.Equal(t, 1, client.lists)
}

func TestListUpdatesModes(t *testing.T) {
	t.Parallel()
	unavailable := func(context.Context, esc.Session, pulumicloud.StackRef) pulumicloud.Availability {
		return pulumicloud.Availability{Reason: pulumicloud.TokenRejected}
	}
	list := func(mode config.PulumiCloudMode) (UpdateListing, error) {
		deps, req, client, _ := importFixture(t)
		deps.Detect, req.Mode = unavailable, mode
		listing, err := ListUpdates(context.Background(), deps, req)
		assert.Zero(t, client.lists)
		return listing, err
	}
	off, err := list(config.Off)
	require.NoError(t, err)
	assert.Equal(t, UpdateListing{}, off)

	auto, err := list(config.Auto)
	require.NoError(t, err)
	assert.Equal(t, string(pulumicloud.TokenRejected), auto.Reason)

	_, err = list(config.Required)
	var required *RequiredError
	require.ErrorAs(t, err, &required)
}

func TestListUpdatesServiceFailure(t *testing.T) {
	t.Parallel()
	deps, req, _, _ := importFixture(t)
	deps.NewClient = func(esc.Session) pulumicloud.Client { return failureListClient{err: pulumicloud.ErrForbidden} }
	listing, err := ListUpdates(context.Background(), deps, req)
	require.NoError(t, err)
	assert.Equal(t, string(pulumicloud.NoPermission), listing.Reason)

	req.Mode = config.Required
	_, err = ListUpdates(context.Background(), deps, req)
	var required *RequiredError
	require.ErrorAs(t, err, &required)
}

type fullCache struct{ history.CloudCache }

func (fullCache) PutUpdateList(string, history.UpdateListRecord) error {
	return errors.New("no space left")
}

func TestListUpdatesKeepsAListThatCannotBeCached(t *testing.T) {
	t.Parallel()
	deps, req, client, _ := importFixture(t)
	deps.Cache = fullCache{deps.Cache}
	listing, err := ListUpdates(context.Background(), deps, req)
	require.NoError(t, err)
	assert.Empty(t, listing.Reason)
	assert.Len(t, listing.Updates, len(client.updates))
	assert.Equal(t, 1, client.lists, "the list is not downloaded again")
}
