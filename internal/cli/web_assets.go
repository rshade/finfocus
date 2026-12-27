package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/logging"
)

// assetRegister answers the dashboard's `asset export` for the session's
// deployed resources, through the pricing and history steps the command uses.
// A cost or history that cannot be read leaves its cells empty, as there.
func (d *webData) assetRegister(ctx context.Context, includeRetired bool) (engine.AssetRegister, error) {
	now := time.Now().UTC()
	assets, err := d.pricedAssets(ctx, includeRetired, now)
	if err != nil {
		return engine.AssetRegister{}, err
	}
	var retired []engine.RetiredAsset
	if includeRetired {
		if retired, err = d.retiredAssets(ctx, assets.inventory); err != nil {
			logging.FromContext(ctx).Warn().Ctx(ctx).Str("component", "webui").Err(err).
				Msg("retired resources are not included in the asset register")
		}
	}
	if ctx.Err() != nil {
		return engine.AssetRegister{}, fmt.Errorf("exporting assets: %w", ctx.Err())
	}
	return newAssetRegister(assets.inventory.stack, assets.listed, assets.costs, retired, now), nil
}

// sessionAssets is one priced read of the session. The inventory is the whole
// stack, which tells a destroyed resource from one --filter hides, and listed is
// the part the register shows.
type sessionAssets struct {
	inventory assetInventory
	listed    []engine.ResourceDescriptor
	costs     assetCosts
}

// pricedAssets reads the session's source and prices it under one hold of the
// gate, because a preview can replace the source between two holds.
func (d *webData) pricedAssets(
	ctx context.Context,
	includeRetired bool,
	now time.Time,
) (sessionAssets, error) {
	unlock, err := d.lock(ctx)
	if err != nil {
		return sessionAssets{}, err
	}
	defer unlock()
	if includeRetired && !d.terraformSource && (d.snapshot == nil || !d.snapshot.StateStatus.Loaded) {
		return sessionAssets{}, engine.ErrRetiredNeedsState
	}
	resources, err := d.deployedResources()
	if err != nil {
		return sessionAssets{}, err
	}
	listed, err := d.filterResources(ctx, resources)
	if err != nil {
		return sessionAssets{}, err
	}
	if d.eng == nil {
		return sessionAssets{}, errors.New("overview data unavailable")
	}
	inventory := assetInventory{
		resources: resources, stack: d.forecastStack(), terraform: d.terraformSource,
		terraformState: cmp.Or(d.params.terraformState, d.params.terraformPlan),
	}
	if !d.terraformSource {
		project, stack := snapshotIdentity(d.snapshot)
		inventory.project = cmp.Or(project, currentProjectName())
		if d.params.pulumiState != "" || d.params.pulumiJSON != "" {
			// A file session shows its file name as the stack.
			inventory.stack = cmp.Or(stack, inventory.stack)
		}
	}
	costs, err := priceAssets(ctx, d.eng, d.clients, d.cache, d.params.adapter, listed, now)
	if err != nil {
		if ctx.Err() != nil {
			return sessionAssets{}, fmt.Errorf("pricing assets: %w", ctx.Err())
		}
		logging.FromContext(ctx).Warn().Ctx(ctx).Str("component", "webui").Err(err).
			Msg("some asset costs could not be read")
	}
	return sessionAssets{inventory: inventory, listed: listed, costs: costs}, nil
}

// deployedResources is the state inventory. A session given only a preview has
// no state, so it lists what that preview leaves in place.
func (d *webData) deployedResources() ([]engine.ResourceDescriptor, error) {
	if d.hasInput {
		return cloneWebResources(d.inputDeployed), nil
	}
	if d.snapshot != nil && d.snapshot.StateStatus.Loaded {
		return d.snapshot.UniqueDeployedDescriptors(), nil
	}
	return d.liveResources()
}

// retiredAssets returns the destroyed resources that match the launch filters.
// History keeps no properties or status, so a filter on one matches none.
func (d *webData) retiredAssets(ctx context.Context, inventory assetInventory) ([]engine.RetiredAsset, error) {
	cfg := d.historyConfig()
	includeWorkspace := cfg != nil && cfg.Cost.Terraform.IncludeWorkspace
	retired, err := loadRetiredAssets(ctx, d.historyDirOverride, includeWorkspace, inventory)
	if err != nil || len(d.params.filter) == 0 {
		return retired, err
	}
	shown := make([]engine.RetiredAsset, 0, len(retired))
	for _, asset := range retired {
		matched, filterErr := ApplyFilters(ctx, []engine.ResourceDescriptor{{
			ID: asset.URN, Type: asset.Type, Provider: asset.Provider,
		}}, d.params.filter)
		if filterErr != nil {
			return nil, filterErr
		}
		if len(matched) > 0 {
			shown = append(shown, asset)
		}
	}
	return shown, nil
}
