// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package cli

import (
	"context"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

const refServiceFilter = "type=aws:ecs/service:Service"

func fargateDescriptors() []engine.ResourceDescriptor {
	const taskURN = "urn:pulumi:dev::p::aws:ecs/taskDefinition:TaskDefinition::api"
	return []engine.ResourceDescriptor{
		{
			ID: "urn:pulumi:dev::p::aws:ecs/service:Service::api", Type: "aws:ecs/service:Service",
			Provider: "aws", Properties: map[string]any{"desiredCount": 2.0, "region": "us-east-1"},
			Refs: map[string][]string{"taskDefinition": {taskURN}},
		},
		{
			ID: taskURN, Type: "aws:ecs/taskDefinition:TaskDefinition", Provider: "aws",
			Properties: map[string]any{"cpu": "512", "memory": "1024", "region": "us-east-1"},
		},
	}
}

// refActualClient records actual-cost requests. The web page also asks for
// recommendations, so it answers those with none.
type refActualClient struct{ cloudBillingClient }

func (*refActualClient) GetRecommendations(
	context.Context, *proto.GetRecommendationsRequest, ...grpc.CallOption,
) (*proto.GetRecommendationsResponse, error) {
	return &proto.GetRecommendationsResponse{}, nil
}

func requireReferencedCPU(t *testing.T, client *refActualClient) {
	t.Helper()
	require.Len(t, client.requests, 1, "the filter leaves only the service")
	cpu, ok := pluginsdk.AttributeValue(client.requests[0].Resource.Attributes, "ref.taskDefinition.cpu")
	require.True(t, ok, "the filtered request keeps the task definition's inputs")
	assert.Equal(t, "512", cpu.GetStringValue())
}

func TestCostActualFilterKeepsReferencedInputs(t *testing.T) {
	t.Parallel()
	now := time.Now()
	window := actualWindow{
		params: costActualParams{filter: []string{refServiceFilter}}, base: fargateDescriptors(), skipHistory: true,
	}
	request, err := window.request(t.Context(), now.AddDate(0, 0, -7), now)
	require.NoError(t, err)

	client := &refActualClient{}
	eng := engine.New([]*pluginhost.Client{{Name: "aws", API: client}}, nil).WithJobs(1)
	_, err = eng.GetActualCostWithOptionsAndErrors(t.Context(), request)
	require.NoError(t, err)
	requireReferencedCPU(t, client)
}

func TestWebActualFilterKeepsReferencedInputs(t *testing.T) {
	t.Setenv("FINFOCUS_HOME", t.TempDir())
	client := &refActualClient{}
	clients := []*pluginhost.Client{{Name: "aws", API: client}}
	now := time.Now()
	data := newWebData(&cobra.Command{}, overviewParams{filter: []string{refServiceFilter}},
		engine.DateRange{Start: now.AddDate(0, 0, -7), End: now}, nil)
	joinBilledDays(t, data)
	data.eng, data.clients = engine.New(clients, nil).WithJobs(1), clients
	require.NoError(t, data.setPipelineSource(t.Context(), OverviewPipelineResult{
		ParsedResources: fargateDescriptors(),
	}))

	_, err := data.actualCosts(t.Context(), "", nil, false)
	require.NoError(t, err)
	requireReferencedCPU(t, client)
}
