// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package cli

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/rshade/ax-go"
	"github.com/rshade/ax-go/axtest"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/stackload"
)

func TestWebFilterResources(t *testing.T) {
	t.Parallel()

	const typ = "aws:ec2/instance:Instance"
	resources := []engine.ResourceDescriptor{
		{ID: "kept", Type: typ}, {ID: "changed", Type: typ, Operation: "update"},
		{ID: "new", Type: typ, Operation: "create"}, {ID: "bucket", Type: "aws:s3/bucket:Bucket"},
		{ID: "vm", Type: "azure:compute/virtualMachine:VirtualMachine", Operation: "create"},
		{ID: "left", Type: typ, Properties: map[string]any{engine.PropertyPulumiLastSeen: "2026-12-01T00:00:00Z"}},
	}
	steps := []engine.PlanStep{
		{URN: "changed", Op: "update"}, {URN: "new", Op: "create"}, {URN: "vm", Op: "create"},
	}
	for name, tc := range map[string]struct {
		filter []string
		want   []string
	}{
		"none":            {nil, []string{"kept", "changed", "new", "bucket", "vm", "left"}},
		"active":          {[]string{"status=active"}, []string{"kept", "bucket"}},
		"creating":        {[]string{"status=creating"}, []string{"new", "vm"}},
		"status and type": {[]string{"status=active", "type=" + typ}, []string{"kept"}},
		"whole type":      {[]string{"type=" + typ}, []string{"kept", "changed", "new", "left"}},
		"part of a type":  {[]string{"type=aws:ec2"}, []string{}},
		"provider":        {[]string{"provider=aws", "status=creating"}, []string{"new"}},
		"two statuses":    {[]string{"status=active", "status=creating"}, []string{}},
	} {
		for source, data := range map[string]*webData{
			"snapshot": {snapshot: &stackload.Snapshot{Steps: steps}},
			"input":    {hasInput: true},
		} {
			t.Run(name+" "+source, func(t *testing.T) {
				t.Parallel()
				inventory := slices.Clone(resources)
				if source == "snapshot" {
					// A deployed descriptor does not know about the preview.
					for i := range inventory {
						inventory[i].Operation = ""
					}
				}
				data.params.filter = tc.filter
				got, err := data.filterResources(inventory)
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

func TestWebFilterResources_RejectsABadFilter(t *testing.T) {
	t.Parallel()

	for filter, want := range map[string]string{
		"status=": "must be non-empty", "status=  ": "must be non-empty", "type": "expected key=value", "region=us-east-1": "unknown filter key",
	} {
		data := &webData{params: overviewParams{filter: []string{filter}}}
		_, err := data.filterResources(nil)
		require.ErrorContains(t, err, want, filter)
	}
}

// Not parallel: NewRootCmd mutates process-wide config resolution.
func TestBadLaunchFilterExitsAsAUserError(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	t.Setenv("FINFOCUS_SKIP_MIGRATION_CHECK", "1")
	t.Chdir(t.TempDir())
	for _, command := range [][]string{{"overview"}, {"cost", "anomalies"}, {"--web", "--no-browser"}} {
		for _, tc := range [][2]string{
			{"status= ", "must be non-empty"}, {" =active", "must be non-empty"}, {"region=us-east-1", "unknown filter key"},
		} {
			filter, want := tc[0], tc[1]
			args := append(slices.Clone(command), "--filter", filter)
			result := axtest.Run(t.Context(), t, NewRootCmd("test"), args)
			assert.Equal(t, int(ax.ExitValidation), result.ExitCode, "%v", args)
			assert.Contains(t, string(result.Stderr), want, "%v", args)
		}
	}
}

// A Terraform type can start with another one.
func TestWebFilterResources_TerraformTypeIsNotAPrefix(t *testing.T) {
	t.Parallel()

	data := &webData{hasInput: true, params: overviewParams{
		filter: []string{"status=active", "type=aws_s3_bucket"},
	}}
	got, err := data.filterResources([]engine.ResourceDescriptor{
		{ID: "bucket", Type: "aws_s3_bucket"}, {ID: "policy", Type: "aws_s3_bucket_policy"},
	})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "bucket", got[0].ID)
}

func TestWebPagesApplyAStatusFilter(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	client := &assetPricingClient{}
	clients := []*pluginhost.Client{{Name: "fixture", API: client}}
	now := time.Now()
	data := newWebData(&cobra.Command{}, overviewParams{filter: []string{"status=active"}},
		engine.DateRange{Start: now.AddDate(0, 0, -7), End: now}, nil)
	joinBilledDays(t, data)
	data.eng, data.clients = engine.New(clients, nil).WithJobs(1), clients
	require.NoError(t, data.setPipelineSource(t.Context(), OverviewPipelineResult{
		ParsedResources: []engine.ResourceDescriptor{
			{ID: "kept", Type: "aws:ec2/instance:Instance", Provider: "aws", Operation: engine.DiffOperationSame},
			{ID: "new", Type: "aws:ec2/instance:Instance", Provider: "aws", Operation: engine.DiffOperationCreate},
		},
	}))
	ids := func(resources []engine.ResourceDescriptor) []string {
		out := make([]string, 0, len(resources))
		for _, resource := range resources {
			out = append(out, resource.ID)
		}
		return out
	}

	estimate, err := data.estimateResources(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []string{"kept"}, ids(estimate))
	forecast, err := data.sessionForecastResources(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []string{"kept"}, ids(forecast))
	var asked []string
	data.fetchRecommendations = func(_ context.Context, _ *cobra.Command, _ *engine.Engine,
		resources []engine.ResourceDescriptor, _ bool) (*engine.RecommendationsResult, error) {
		asked = ids(resources)
		return &engine.RecommendationsResult{}, nil
	}
	_, err = data.recommendations(t.Context(), false)
	require.NoError(t, err)
	assert.Equal(t, []string{"kept"}, asked)
	actual, err := data.actualCosts(t.Context(), "", nil, false)
	require.NoError(t, err)
	require.Len(t, actual.Results, 1)
	assert.Equal(t, "kept", actual.Results[0].ResourceID)
}
