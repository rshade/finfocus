package engine

import (
	"os"
	"strings"

	"github.com/rshade/finfocus/internal/awsutil"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/internal/resourcetype"
)

const blindedPulumiSecret = "[secret]"

// baselineRegionUnestablished reports an AWS update whose after side is priced
// from the preview's stack config region while the deployed side has no region
// of its own and the process environment names a different region. The two
// prices are not one change, so the delta is left unavailable (#2405).
func baselineRegionUnestablished(row OverviewRow) bool {
	if resourcetype.ExtractProvider(row.Type) != "aws" {
		return false
	}
	if regionSourceChanged(row.PropertyDiffs) || establishedAWSRegion(row.Properties) {
		return false
	}
	after := usablePropertyText(row.ProjectedProperties[proto.ProviderRegionProperty])
	return after != "" && after != awsProcessRegion()
}

func regionSourceChanged(diffs []PropertyDiff) bool {
	for _, diff := range diffs {
		switch diff.Key {
		case "region", "availabilityZone", "arn", PropertyPulumiARN, propertyTerraformARN:
			return true
		}
	}
	return false
}

func establishedAWSRegion(props map[string]any) bool {
	if usablePropertyText(props["region"]) != "" || usablePropertyText(props["availabilityZone"]) != "" {
		return true
	}
	for _, key := range []string{"arn", PropertyPulumiARN, propertyTerraformARN} {
		if awsutil.RegionFromARN(usablePropertyText(props[key])) != "" {
			return true
		}
	}
	return usablePropertyText(props[proto.ProviderRegionProperty]) != ""
}

// usablePropertyText is value as trimmed text, or empty when it is not a string
// or is one of Pulumi's secret and unknown placeholders.
func usablePropertyText(value any) string {
	if history.IsPulumiSecret(value) {
		return ""
	}
	text, ok := value.(string)
	if !ok {
		return ""
	}
	text = strings.TrimSpace(text)
	if text == "" || text == proto.UnknownPulumiValue || text == blindedPulumiSecret {
		return ""
	}
	return text
}

func awsProcessRegion() string {
	if region := os.Getenv("AWS_REGION"); region != "" {
		return region
	}
	return os.Getenv("AWS_DEFAULT_REGION")
}
