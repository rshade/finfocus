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
	if includeRetired && !d.terraformSource && (d.snapshot == nil || !d.snapshot.StateStatus.Loaded) {
		return engine.AssetRegister{}, engine.ErrRetiredNeedsState
	}
	stack, err := d.historyStack(ctx)
	if err != nil {
		return engine.AssetRegister{}, err
	}
	now := time.Now().UTC()
	resources, costs, err := d.pricedAssets(ctx, now)
	if err != nil {
		return engine.AssetRegister{}, err
	}
	var retired []engine.RetiredAsset
	if includeRetired {
		if retired, err = d.retiredAssets(ctx, resources); err != nil {
			logging.FromContext(ctx).Warn().Ctx(ctx).Str("component", "webui").Err(err).
				Msg("retired resources are not included in the asset register")
		}
	}
	return newAssetRegister(stack, resources, costs, retired, now), nil
}

func (d *webData) pricedAssets(
	ctx context.Context,
	now time.Time,
) ([]engine.ResourceDescriptor, assetCosts, error) {
	unlock, err := d.lock(ctx)
	if err != nil {
		return nil, assetCosts{}, err
	}
	defer unlock()
	resources, err := d.deployedResources()
	if err != nil {
		return nil, assetCosts{}, err
	}
	if d.eng == nil {
		return nil, assetCosts{}, errors.New("overview data unavailable")
	}
	costs, err := priceAssets(ctx, d.eng, d.clients, d.cache, d.params.adapter, resources, now)
	if err != nil {
		if ctx.Err() != nil {
			return nil, assetCosts{}, fmt.Errorf("pricing assets: %w", ctx.Err())
		}
		logging.FromContext(ctx).Warn().Ctx(ctx).Str("component", "webui").Err(err).
			Msg("some asset costs could not be read")
	}
	return resources, costs, nil
}

// deployedResources is the state inventory. A session given only a preview has
// no state, so it lists what that preview leaves in place.
func (d *webData) deployedResources() ([]engine.ResourceDescriptor, error) {
	if d.terraformSource {
		return cloneWebResources(d.terraformDeployed), nil
	}
	if d.snapshot != nil && d.snapshot.StateStatus.Loaded {
		return d.snapshot.UniqueDeployedDescriptors(), nil
	}
	return d.liveResources()
}

func (d *webData) retiredAssets(
	ctx context.Context,
	resources []engine.ResourceDescriptor,
) ([]engine.RetiredAsset, error) {
	if state := d.params.terraformState; state != "" && !stateInTerraformDir(state) {
		return nil, errStateElsewhere
	}
	unlock, err := d.lock(ctx)
	if err != nil {
		return nil, err
	}
	project := cmp.Or(d.snapshotProject(), currentProjectName())
	unlock()
	db, _, err := d.openProjectHistory(ctx, project)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	return readRetiredAssets(db, resources)
}
