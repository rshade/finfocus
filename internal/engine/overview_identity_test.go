// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine_test

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/ingest"
	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/internal/stackload"
)

const (
	identityOwnARN       = "arn:aws:ec2:us-east-1:123456789012:instance/i-web"
	identityOtherARN     = "arn:aws:elasticloadbalancing:us-east-1:123456789012:loadbalancer/app/web/abc"
	identityInstanceURN  = "urn:pulumi:dev::shop::aws:ec2/instance:Instance::web"
	identityInstanceType = "aws:ec2/instance:Instance"
)

func TestOverviewAndActualCostSendTheSameIdentity(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	actual, row := deployedPair(ctx, t, map[string]any{
		"instanceType": "t3.micro",
	}, map[string]any{
		"arn":          identityOwnARN,
		"instanceType": "t3.micro",
		"publicIp":     "54.1.2.3",
	})
	overview := engine.OverviewActualResource(row)

	assert.Equal(t, actual.Properties[engine.PropertyPulumiCloudID], overview.Properties[engine.PropertyPulumiCloudID])
	assert.Equal(t, actual.Properties[engine.PropertyPulumiURN], overview.Properties[engine.PropertyPulumiURN])
	assert.Equal(t, actual.Properties[engine.PropertyPulumiARN], overview.Properties[engine.PropertyPulumiARN])
	assert.Equal(t, "i-web", overview.Properties[engine.PropertyPulumiCloudID])
	assert.Equal(t, identityInstanceURN, overview.Properties[engine.PropertyPulumiURN])
	assert.Equal(t, identityOwnARN, proto.ActualCostARN(actual.Properties))
	assert.Equal(t, identityOwnARN, proto.ActualCostARN(overview.Properties))

	start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	batchARN, err := engine.OverviewActualBatchARN(ctx, overview, start, start.Add(24*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, identityOwnARN, batchARN)

	row.ProjectedCost = &engine.ProjectedCostData{MonthlyCost: 9.27, Currency: "USD"}
	billedARN, ok := engine.OverviewBilledLookupARN(ctx, &row, overview)
	require.True(t, ok, "billed lookup was not called")
	assert.Equal(t, identityOwnARN, billedARN)
}

func TestOverviewActualDescriptorOmitsAnotherResourcesARN(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		inputs, outputs map[string]any
	}{
		{
			name:    "input arn copied into outputs",
			inputs:  map[string]any{"arn": identityOtherARN, "instanceType": "t3.micro"},
			outputs: map[string]any{"arn": identityOtherARN, "instanceType": "t3.micro"},
		},
		{
			name:    "input arn differs from the output arn",
			inputs:  map[string]any{"arn": identityOtherARN},
			outputs: map[string]any{"arn": identityOwnARN},
		},
		{
			name:    "unknown output arn",
			inputs:  map[string]any{"instanceType": "t3.micro"},
			outputs: map[string]any{"arn": proto.UnknownPulumiValue},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			actual, row := deployedPair(ctx, t, tt.inputs, tt.outputs)
			overview := engine.OverviewActualResource(row)
			assert.Equal(t, proto.ActualCostARN(actual.Properties), proto.ActualCostARN(overview.Properties))
			assert.Empty(t, proto.ActualCostARN(actual.Properties))
			assert.Empty(t, proto.ActualCostARN(overview.Properties))
		})
	}
}

func TestOverviewStampLeavesDiffsAndPrintedProperties(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	snap := loadIdentityState(ctx, t, map[string]any{
		"instanceType": "t3.micro",
	}, map[string]any{
		"arn":          identityOwnARN,
		"instanceType": "t3.micro",
		"publicIp":     "54.1.2.3",
	})
	updated := snap.WithPlan(&ingest.PulumiPlan{
		Steps: []ingest.PulumiStep{{
			URN: identityInstanceURN,
			Op:  "update",
			OldState: &ingest.PulumiState{
				Type:   identityInstanceType,
				Inputs: map[string]any{"instanceType": "t3.micro"},
			},
			NewState: &ingest.PulumiState{
				Type:   identityInstanceType,
				Inputs: map[string]any{"instanceType": "m5.large"},
			},
		}},
	})
	rows, err := updated.Rows(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, rows)
	var keys []string
	for _, diff := range rows[0].PropertyDiffs {
		keys = append(keys, diff.Key)
	}
	assert.Equal(t, []string{"instanceType"}, keys)

	var ndjson bytes.Buffer
	require.NoError(t, engine.RenderOverviewAsNDJSON(&ndjson, engine.ComputeOverviewResult(rows, 1)))
	assert.NotContains(t, ndjson.String(), `"pulumi:arn"`)
	assert.Contains(t, ndjson.String(), `"publicIp"`)

	page, err := json.Marshal(engine.ComputeOverviewResult(rows, 1).Rows[0])
	require.NoError(t, err)
	assert.NotContains(t, string(page), `"pulumi:arn"`)
	assert.Contains(t, string(page), `"instanceType"`)
}

func deployedPair(
	ctx context.Context,
	t *testing.T,
	inputs, outputs map[string]any,
) (engine.ResourceDescriptor, engine.OverviewRow) {
	t.Helper()
	snap := loadIdentityState(ctx, t, inputs, outputs)
	require.Len(t, snap.RawState, 1)
	actual, err := ingest.MapStateResource(snap.RawState[0])
	require.NoError(t, err)
	rows := snap.DeployedRows(ctx)
	require.Len(t, rows, 1)
	return actual, rows[0]
}

func loadIdentityState(ctx context.Context, t *testing.T, inputs, outputs map[string]any) *stackload.Snapshot {
	t.Helper()
	body, err := json.Marshal(ingest.StackExport{
		Version: 3,
		Deployment: ingest.StackExportDeployment{
			Manifest: ingest.StackExportManifest{Time: "2026-01-01T00:00:00Z", Version: "v3.100.0"},
			Resources: []ingest.StackExportResource{{
				URN:     identityInstanceURN,
				Type:    identityInstanceType,
				Custom:  true,
				ID:      "i-web",
				Inputs:  inputs,
				Outputs: outputs,
			}},
		},
	})
	require.NoError(t, err)
	snap, err := stackload.LoadState(ctx, stackload.Source{StateData: body})
	require.NoError(t, err)
	return snap
}
