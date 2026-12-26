// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/stackload"
)

func TestWebFilterResources(t *testing.T) {
	t.Parallel()

	const typ = "aws:ec2/instance:Instance"
	resources := []engine.ResourceDescriptor{
		{ID: "kept", Type: typ}, {ID: "changed", Type: typ, Operation: "update"},
		{ID: "new", Type: typ, Operation: "create"}, {ID: "bucket", Type: "aws:s3/bucket:Bucket"},
		{ID: "left", Type: typ, Properties: map[string]any{engine.PropertyPulumiLastSeen: "2026-12-01T00:00:00Z"}},
	}
	steps := []engine.PlanStep{
		{URN: "changed", Op: "update"}, {URN: "new", Op: "create"},
	}
	for name, tc := range map[string]struct {
		filter []string
		want   []string
	}{
		"none":            {nil, []string{"kept", "changed", "new", "bucket", "left"}},
		"active":          {[]string{"status=active"}, []string{"kept", "bucket"}},
		"creating":        {[]string{"status=creating"}, []string{"new"}},
		"status and type": {[]string{"status=active", "type=aws:ec2"}, []string{"kept"}},
		"two statuses":    {[]string{"status=active", "status=creating"}, []string{}},
	} {
		for source, data := range map[string]*webData{
			"snapshot": {snapshot: &stackload.Snapshot{Steps: steps}},
			"input":    {hasInput: true},
		} {
			t.Run(name+" "+source, func(t *testing.T) {
				t.Parallel()
				data.params.filter = tc.filter
				got, err := data.filterResources(t.Context(), resources)
				require.NoError(t, err)
				ids := make([]string, 0, len(got))
				for _, resource := range got {
					ids = append(ids, resource.ID)
				}
				assert.Equal(t, tc.want, ids)
			})
		}
	}
}
