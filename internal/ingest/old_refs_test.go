// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package ingest

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
)

// A preview can point a resource at another target, or replace it in several
// steps. The descriptor keeps the references each side had.
func TestMapResourceKeepsOldReferences(t *testing.T) {
	t.Parallel()
	const (
		urn       = "urn:pulumi:dev::p::aws:ecs/service:Service::api"
		oldTarget = "urn:pulumi:dev::p::aws:ecs/taskDefinition:TaskDefinition::blue"
		newTarget = "urn:pulumi:dev::p::aws:ecs/taskDefinition:TaskDefinition::green"
	)
	state := func(target string) *PulumiState {
		return &PulumiState{
			Type: "aws:ecs/service:Service", Inputs: map[string]any{"desiredCount": 2.0},
			PropertyDependencies: map[string][]string{"taskDefinition": {target}, "cluster": {}},
		}
	}
	for name, steps := range map[string][]PulumiStep{
		"update": {{URN: urn, Op: "update", OldState: state(oldTarget), NewState: state(newTarget)}},
		"replacement": {
			{URN: urn, Op: "create-replacement", NewState: state(newTarget)},
			{URN: urn, Op: "delete-replaced", OldState: state(oldTarget)},
		},
	} {
		plan := &PulumiPlan{Steps: steps}
		resources, err := MapResources(plan.GetResourcesWithContext(context.Background()))
		require.NoError(t, err)
		resources = engine.CollapseReplacements(resources)
		require.Len(t, resources, 1, name)
		assert.Equal(t, map[string][]string{"taskDefinition": {newTarget}}, resources[0].Refs, name)
		assert.Equal(t, map[string][]string{"taskDefinition": {oldTarget}}, resources[0].OldRefs, name)
	}
}

func TestMapResourceOldReferencesNoneOrUnknown(t *testing.T) {
	t.Parallel()
	none, err := MapResource(PulumiResource{OldPropertyDependencies: map[string][]string{"taskDefinition": {}}})
	require.NoError(t, err)
	assert.NotNil(t, none.OldRefs, "the old state says there were none")
	assert.Empty(t, none.OldRefs)

	unknown, err := MapResource(PulumiResource{})
	require.NoError(t, err)
	assert.Nil(t, unknown.OldRefs)
}
