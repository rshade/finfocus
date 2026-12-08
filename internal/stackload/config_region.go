package stackload

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/rshade/finfocus/internal/pulumi"
	"github.com/rshade/finfocus/internal/resourcetype"
)

// RegionSetting is the stack config region a package reads. Secret is true
// when the key it would read holds a Pulumi secret, which is never read, so
// Region is empty.
type RegionSetting struct {
	Region string
	Secret bool
}

// ConfigRegion returns the stack config region that a resource of resourceType
// would get from its package, read from `pulumi config --json` for stack in
// projectDir (empty stack means the selected one).
// It applies the same rule as a preview's config (stackConfigRegions): only
// the aws and aws-native packages are read. It returns "" for any other
// package, a missing, secret, or blank value.
func ConfigRegion(ctx context.Context, projectDir, stack, resourceType string) (RegionSetting, error) {
	if resourcetype.ExtractProvider(resourceType) != awsProvider {
		return RegionSetting{}, nil
	}
	raw, err := pulumi.Config(ctx, pulumi.ConfigOptions{ProjectDir: projectDir, Stack: stack})
	if err != nil {
		return RegionSetting{}, err
	}
	return configRegionFromJSON(raw, resourcetype.ExtractPackage(resourceType))
}

func configRegionFromJSON(raw []byte, pkg string) (RegionSetting, error) {
	var entries map[string]struct {
		Value  any  `json:"value"`
		Secret bool `json:"secret"`
	}
	if err := json.Unmarshal(raw, &entries); err != nil {
		return RegionSetting{}, fmt.Errorf("parsing pulumi config output: %w", err)
	}
	config := make(map[string]any, len(entries))
	for key, entry := range entries {
		if entry.Secret {
			config[key] = pulumiBlindedSecret
			continue
		}
		config[key] = entry.Value
	}
	key := awsRegionConfigKey
	if _, own := entries[awsNativeRegionConfigKey]; own && pkg == awsNativePackage {
		key = awsNativeRegionConfigKey
	}
	return RegionSetting{Region: stackConfigRegions(config)[pkg], Secret: entries[key].Secret}, nil
}
