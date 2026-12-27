// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
)

func TestBuildAssetRegister_KeepsAZeroBillWithEstimatedDays(t *testing.T) {
	t.Parallel()

	db := engine.ResourceDescriptor{
		ID:   "urn:pulumi:prod::app::aws:rds/instance:Instance::db",
		Type: "aws:rds/instance:Instance",
		Properties: map[string]any{
			"tags": map[string]any{"owner": map[string]any{"name": "ops", "password": "CANARY"}},
		},
	}
	reg := engine.BuildAssetRegister("prod", []engine.ResourceDescriptor{db}, nil, []engine.CostResult{{
		ResourceID: db.ID, Adapter: "aws-ce", TotalCost: 4, EstimatedCost: 4, PluginEstimated: true,
		Provenance: engine.CostProvenanceBilled,
	}}, nil, time.Now())

	require.Len(t, reg.Assets, 1)
	require.NotNil(t, reg.Assets[0].ActualMtdCost, "a $0 bill, such as free tier, is still a bill")
	assert.InDelta(t, 4, *reg.Assets[0].ActualMtdCost, 1e-9)

	for format, cost := range map[string]string{
		"csv": ",4.00,", "json": `"actualMtdCost": 4`, "cyclonedx": `"4.00"`,
	} {
		var out bytes.Buffer
		require.NoError(t, engine.WriteAssetRegister(&out, format, reg))
		assert.Contains(t, out.String(), cost, format)
		assert.Contains(t, out.String(), "map[name:ops]", format)
		assert.NotContains(t, out.String(), "CANARY", format)
	}
}
