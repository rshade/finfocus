package stackload

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/rshade/finfocus/internal/pulumi"
	"github.com/rshade/finfocus/internal/resourcetype"
)

// ConfigRegion returns the stack config region that a resource of resourceType
// would get from its package, read from `pulumi config --json` for stack in
// projectDir (empty stack means the selected one).
// It applies the same rule as a preview's config (stackConfigRegions): only
// the aws and aws-native packages are read. It returns "" for any other
// package, a missing, secret, or blank value. secret is true when the key the
// package would read holds a Pulumi secret, which is never read.
func ConfigRegion(ctx context.Context, projectDir, stack, resourceType string) (region string, secret bool, err error) {
	if resourcetype.ExtractProvider(resourceType) != awsProvider {
		return "", false, nil
	}
	raw, err := pulumi.Config(ctx, pulumi.ConfigOptions{ProjectDir: projectDir, Stack: stack})
	if err != nil {
		return "", false, err
	}
	region, secret, err = configRegionFromJSON(raw, resourcetype.ExtractPackage(resourceType))
	return region, secret, err
}

func configRegionFromJSON(raw []byte, pkg string) (region string, secret bool, err error) {
	var entries map[string]struct {
		Value  any  `json:"value"`
		Secret bool `json:"secret"`
	}
	if err = json.Unmarshal(raw, &entries); err != nil {
		return "", false, fmt.Errorf("parsing pulumi config output: %w", err)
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
	return stackConfigRegions(config)[pkg], entries[key].Secret, nil
}
