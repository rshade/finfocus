package cloudhistory

import (
	"context"
	"errors"
	"time"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/pulumicloud"
)

// UpdateListing is a stack's update list, or the reason it could not be read.
type UpdateListing struct {
	Updates []history.CloudUpdate
	// Client reads further from the same stack. It is nil when Reason is set.
	Client pulumicloud.Client
	// Reason is a safe category, never service text.
	Reason string
}

// ListUpdates returns every update Pulumi Cloud holds for the stack and stores
// no observation. The cached list is used when there is one. Unlike Import, a
// missing, disabled, or locked history store is no failure, because the list
// can be read without it.
func ListUpdates(ctx context.Context, deps Deps, req Request) (UpdateListing, error) {
	if req.Mode == config.Off {
		return UpdateListing{}, nil
	}
	unreadable := func(reason string) (UpdateListing, error) {
		result, err := unavailable(deps, req, Result{}, reason)
		return UpdateListing{Reason: result.Reason}, err
	}
	client, reason := connect(ctx, deps, req)
	if reason != "" {
		return unreadable(reason)
	}
	now := time.Now()
	if deps.Now != nil {
		now = deps.Now()
	}
	cache := deps.Cache
	if deps.Store == nil || !deps.Store.IsEnabled() {
		cache = nil
	}
	list, err := loadUpdateList(ctx, cache, client, req, now)
	if errors.Is(err, errUpdateCache) {
		list, err = loadUpdateList(ctx, nil, client, req, now)
	}
	if err != nil && !errors.Is(err, errUpdatesNotCached) {
		return unreadable(serviceReason(err))
	}
	return UpdateListing{Updates: list.Updates, Client: client}, nil
}
