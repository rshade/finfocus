// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProjectedDiffJSONBeforeSustainability(t *testing.T) {
	t.Parallel()
	carbonBefore := map[string]SustainabilityMetric{
		"carbon_footprint": {Value: 12.5, Unit: "kgCO2e"},
		"energy":           {Value: 40, Unit: "kWh"},
	}
	carbonAfter := map[string]SustainabilityMetric{
		"carbon_footprint": {Value: 20000, Unit: "gCO2e"},
	}
	for _, tt := range []struct {
		name       string
		entry      DiffEntry
		wantBefore string
		wantAfter  string
	}{
		{
			name: "update with metrics on both sides",
			entry: DiffEntry{
				Operation: DiffOperationUpdate,
				Before:    &CostResult{ResourceID: "web", Monthly: 10, Sustainability: carbonBefore},
				After:     &CostResult{ResourceID: "web", Monthly: 20, Sustainability: carbonAfter},
			},
			wantBefore: `{"carbon_footprint":{"value":12.5,"unit":"kgCO2e"},"energy":{"value":40,"unit":"kWh"}}`,
			wantAfter:  `{"carbon_footprint":{"value":20000,"unit":"gCO2e"}}`,
		},
		{
			name: "delete keeps the baseline metrics",
			entry: DiffEntry{
				Operation: DiffOperationDelete,
				Before:    &CostResult{ResourceID: "old", Monthly: 10, Sustainability: carbonBefore},
				After:     &CostResult{ResourceID: "old"},
			},
			wantBefore: `{"carbon_footprint":{"value":12.5,"unit":"kgCO2e"},"energy":{"value":40,"unit":"kWh"}}`,
		},
		{
			name: "same row repeats the after metrics",
			entry: buildDiffEntry(
				ResourceDescriptor{Type: "aws:s3/bucket:Bucket", ID: "assets"}, DiffOperationSame,
				nil, &CostResult{ResourceID: "assets", Monthly: 2, Sustainability: carbonAfter},
			),
			wantBefore: `{"carbon_footprint":{"value":20000,"unit":"gCO2e"}}`,
			wantAfter:  `{"carbon_footprint":{"value":20000,"unit":"gCO2e"}}`,
		},
		{
			name: "create has no before metrics",
			entry: buildDiffEntry(
				ResourceDescriptor{Type: "aws:ec2/instance:Instance", ID: "new"}, DiffOperationCreate,
				nil, &CostResult{ResourceID: "new", Monthly: 5, Sustainability: carbonAfter},
			),
			wantAfter: `{"carbon_footprint":{"value":20000,"unit":"gCO2e"}}`,
		},
		{
			name: "before priced without metrics",
			entry: DiffEntry{
				Operation: DiffOperationUpdate,
				Before:    &CostResult{ResourceID: "db", Monthly: 10},
				After:     &CostResult{ResourceID: "db", Monthly: 12, Sustainability: carbonAfter},
			},
			wantAfter: `{"carbon_footprint":{"value":20000,"unit":"gCO2e"}}`,
		},
		{
			name: "before with an empty metrics map",
			entry: DiffEntry{
				Operation: DiffOperationUpdate,
				Before: &CostResult{
					ResourceID: "db", Monthly: 10,
					Sustainability: map[string]SustainabilityMetric{},
				},
				After: &CostResult{ResourceID: "db", Monthly: 12},
			},
		},
		{
			name:  "no before side",
			entry: DiffEntry{Operation: DiffOperationUpdate, After: &CostResult{ResourceID: "x"}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			diff := &DiffResult{Entries: []DiffEntry{tt.entry}}
			var out bytes.Buffer
			require.NoError(t, RenderProjectedDiff(&out, OutputJSON, diff, false))
			var doc struct {
				Finfocus struct {
					Resources []map[string]json.RawMessage `json:"resources"`
					Diff      map[string]json.RawMessage   `json:"diff"`
				} `json:"finfocus"`
			}
			require.NoError(t, json.Unmarshal(out.Bytes(), &doc))
			require.Len(t, doc.Finfocus.Resources, 1)
			resource := doc.Finfocus.Resources[0]
			assertRawField(t, resource, "beforeSustainability", tt.wantBefore)
			assertRawField(t, resource, "sustainability", tt.wantAfter)
			for key := range doc.Finfocus.Diff {
				assert.NotContains(t, key, "arbon")
				assert.NotContains(t, key, "ustainability")
			}
		})
	}
}

func TestProjectedDiffNDJSONKeepsBeforeEntry(t *testing.T) {
	t.Parallel()
	diff := &DiffResult{Entries: []DiffEntry{{
		Operation: DiffOperationDelete,
		Before: &CostResult{ResourceID: "old", Sustainability: map[string]SustainabilityMetric{
			"carbon_footprint": {Value: 1, Unit: "kgCO2e"},
		}},
		After: &CostResult{ResourceID: "old"},
	}}}
	var out bytes.Buffer
	require.NoError(t, RenderProjectedDiff(&out, OutputNDJSON, diff, false))
	assert.NotContains(t, out.String(), "beforeSustainability")
	var line map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(out.Bytes(), &line))
	var before map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(line["before"], &before))
	assert.JSONEq(t, `{"carbon_footprint":{"value":1,"unit":"kgCO2e"}}`, string(before["sustainability"]))
}

func assertRawField(t *testing.T, fields map[string]json.RawMessage, key, want string) {
	t.Helper()
	got, ok := fields[key]
	if want == "" {
		assert.False(t, ok, "%s must be absent, got %s", key, got)
		return
	}
	require.True(t, ok, "%s missing", key)
	assert.JSONEq(t, want, string(got))
}
