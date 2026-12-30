package engine

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/proto"
)

func mixedConfigRegionRow(resourceType string) OverviewRow {
	return OverviewRow{
		Type:   resourceType,
		Status: StatusUpdating,
		Properties: map[string]any{
			"instanceType": "t3.micro",
		},
		ProjectedProperties: map[string]any{
			"instanceType":               "t3.small",
			proto.ProviderRegionProperty: "us-west-2",
		},
		ProjectedCost:         &ProjectedCostData{MonthlyCost: 20},
		BaselineProjectedCost: &ProjectedCostData{MonthlyCost: 10},
		PropertyDiffs: []PropertyDiff{{
			Key: "instanceType", OldValue: "t3.micro", NewValue: "t3.small",
		}},
	}
}

func TestCalculateRowDelta_MixedConfigRegionIsUnavailable(t *testing.T) {
	t.Setenv("AWS_REGION", "us-east-1")
	_, ok := CalculateRowDelta(mixedConfigRegionRow("aws:ec2:Instance"), 15)
	assert.False(t, ok)
}

func TestReferencedDelta_MixedConfigRegionIsUnavailable(t *testing.T) {
	t.Setenv("AWS_REGION", "us-east-1")
	row := mixedConfigRegionRow("aws:ec2:Instance")
	row.Status, row.PropertyDiffs = StatusActive, nil
	require.True(t, row.PriceMovedByReference(), "precondition: both prices exist")
	_, ok := CalculateRowDelta(row, 15)
	assert.False(t, ok)
	total, _ := CalculateProjectedDelta([]OverviewRow{row}, 15)
	assert.Zero(t, total)
}

func TestCalculateRowDelta_MixedConfigRegionAwsNative(t *testing.T) {
	t.Setenv("AWS_REGION", "us-east-1")
	_, ok := CalculateRowDelta(mixedConfigRegionRow("aws-native:ec2:Instance"), 15)
	assert.False(t, ok)
}

func TestCalculateRowDelta_ConfigRegionMatchingEnvStays(t *testing.T) {
	t.Setenv("AWS_REGION", "us-west-2")
	delta, ok := CalculateRowDelta(mixedConfigRegionRow("aws:ec2:Instance"), 15)
	require.True(t, ok)
	assert.InDelta(t, 10.0, delta, 0.01)
}

func TestCalculateRowDelta_ConfigRegionMatchingDefaultEnvStays(t *testing.T) {
	t.Setenv("AWS_REGION", "")
	t.Setenv("AWS_DEFAULT_REGION", "us-west-2")
	delta, ok := CalculateRowDelta(mixedConfigRegionRow("aws:ec2:Instance"), 15)
	require.True(t, ok)
	assert.InDelta(t, 10.0, delta, 0.01)
}

func TestCalculateRowDelta_RecordedBeforeRegionStays(t *testing.T) {
	t.Setenv("AWS_REGION", "us-east-1")
	row := mixedConfigRegionRow("aws:ec2:Instance")
	row.Properties[proto.ProviderRegionProperty] = "us-east-1"
	delta, ok := CalculateRowDelta(row, 15)
	require.True(t, ok)
	assert.InDelta(t, 10.0, delta, 0.01)
}

func TestCalculateRowDelta_RegionInputDiffStays(t *testing.T) {
	t.Setenv("AWS_REGION", "us-east-1")
	row := mixedConfigRegionRow("aws:ec2:Instance")
	row.PropertyDiffs = append(row.PropertyDiffs, PropertyDiff{
		Key: "region", OldValue: "", NewValue: "us-west-2",
	})
	delta, ok := CalculateRowDelta(row, 15)
	require.True(t, ok)
	assert.InDelta(t, 10.0, delta, 0.01)
}

func TestCalculateRowDelta_OtherCloudKeepsMixedRegionDelta(t *testing.T) {
	t.Setenv("AWS_REGION", "us-east-1")
	row := mixedConfigRegionRow("azure:compute:VirtualMachine")
	delta, ok := CalculateRowDelta(row, 15)
	require.True(t, ok)
	assert.InDelta(t, 10.0, delta, 0.01)
}
