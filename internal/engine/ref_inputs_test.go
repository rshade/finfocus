// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"

	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

const (
	taskURN    = "urn:pulumi:dev::p::aws:ecs/taskDefinition:TaskDefinition::api"
	serviceURN = "urn:pulumi:dev::p::aws:ecs/service:Service::api"
)

func ecsPair() []ResourceDescriptor {
	return []ResourceDescriptor{
		{
			ID: serviceURN, Provider: "aws", Type: "aws:ecs/service:Service", Operation: "create",
			Properties: map[string]any{"desiredCount": 2.0, "region": "us-east-1"},
			Refs:       map[string][]string{"taskDefinition": {taskURN}},
		},
		{
			ID: taskURN, Provider: "aws", Type: "aws:ecs/taskDefinition:TaskDefinition", Operation: "create",
			Properties: map[string]any{
				"cpu": "512", "memory": "1024", "region": "us-east-1",
				"runtimePlatform": map[string]any{"cpuArchitecture": "ARM64", "__defaults": []any{}},
			},
		},
	}
}

func refAttributes(t *testing.T, resource ResourceDescriptor, prop string) map[string]any {
	t.Helper()
	refs, _ := BuildAttributes(context.Background(), resource.Properties).AsMap()["ref"].(map[string]any)
	inputs, _ := refs[prop].(map[string]any)
	return inputs
}

func TestRefInputsReachAttributes(t *testing.T) {
	t.Parallel()
	resources := ecsPair()
	ApplyCrossResourceRefs(context.Background(), resources)

	assert.Equal(t, map[string]any{
		"cpu": "512", "memory": "1024", "region": "us-east-1",
		"runtimePlatform": map[string]any{"cpuArchitecture": "ARM64"},
	}, refAttributes(t, resources[0], "taskDefinition"))
	attrs := BuildAttributes(context.Background(), resources[0].Properties)
	assert.InDelta(t, 2.0, attrs.GetFields()["desiredCount"].GetNumberValue(), 0)
	assert.NotContains(t, attrs.GetFields(), "cpu", "a referenced input is never the resource's own")
	assert.NotContains(t, BuildAttributes(context.Background(), resources[1].Properties).GetFields(), "ref")
}

func TestRefInputsLeaveTagsUnchanged(t *testing.T) {
	t.Parallel()
	resources := ecsPair()
	ApplyCrossResourceRefs(context.Background(), resources)

	assert.Equal(t, map[string]string{
		"desiredCount": "2", "region": "us-east-1",
		"ref.taskDefinition.urn":    taskURN,
		"ref.taskDefinition.type":   "aws:ecs/taskDefinition:TaskDefinition",
		"ref.taskDefinition.region": "us-east-1",
	}, ConvertToProto(resources[0].Properties))
}

func TestRefInputsWithoutRegionOrSKU(t *testing.T) {
	t.Setenv("AWS_REGION", "")
	t.Setenv("AWS_DEFAULT_REGION", "")
	resources := ecsPair()
	delete(resources[1].Properties, "region")
	ApplyCrossResourceRefs(context.Background(), resources)

	assert.Equal(t, "512", refAttributes(t, resources[0], "taskDefinition")["cpu"])
	assert.False(t, proto.HasRefTags(ConvertToProto(resources[0].Properties)))
}

func TestRefInputsNeedSameProvider(t *testing.T) {
	t.Parallel()
	for _, provider := range []string{"azure", ""} {
		resources := ecsPair()
		resources[1].Provider = provider
		if provider == "" {
			resources[0].Provider = ""
		}
		ApplyCrossResourceRefs(context.Background(), resources)

		assert.Nil(t, refAttributes(t, resources[0], "taskDefinition"), "provider %q", provider)
	}
}

func TestRefInputsOmitSensitiveValues(t *testing.T) {
	t.Parallel()
	resources := ecsPair()
	resources[1].Properties = map[string]any{
		"cpu":           "512",
		"adminPassword": "LEAK-credential",
		"environment":   map[string]any{"apiToken": "LEAK-nested", "stage": "prod"},
		"secretValue":   "LEAK-named",
		"wrapped": map[string]any{
			"4dabf18193072939515e22adb298388d": "1b47061264138c4ac30d75fd1eb44270", "plaintext": "LEAK-pulumi",
		},
		"containerDefinitions": ` [{"environment":[{"name":"DB_PASSWORD","value":"LEAK-embedded"}]}]`,
		"policies":             []any{`{"a":"LEAK-listed"}`, "keep"},
		"executionRoleArn":     proto.UnknownPulumiValue,
		"composite":            "arn:" + proto.UnknownPulumiValue,
		"description":          "{not json",
		"doubleEncoded":        `"[{\"a\":\"LEAK-double\"}]"`,
		"pulumi:urn":           taskURN,
		"variables": []any{
			map[string]any{"name": "DB_PASSWORD", "value": "LEAK-entry"},
			map[string]any{"key": "api_token", "value": "LEAK-entry"},
			map[string]any{"name": "STAGE", "value": "prod"},
		},
	}
	ApplyCrossResourceRefs(context.Background(), resources)

	assert.Equal(t, map[string]any{
		"cpu": "512", "environment": map[string]any{"stage": "prod"},
		"policies": []any{"keep"}, "description": "{not json",
		"variables": []any{
			map[string]any{"name": "DB_PASSWORD"},
			map[string]any{"key": "api_token"},
			map[string]any{"name": "STAGE", "value": "prod"},
		},
	}, refAttributes(t, resources[0], "taskDefinition"))
}

func TestRefInputsOmitCredentialParameterValue(t *testing.T) {
	t.Parallel()
	resources := ecsPair()
	resources[1].Properties = map[string]any{
		"name": "DB_PASSWORD", "value": "LEAK-root", "tier": "Advanced",
		"settings": []any{map[string]any{"Name": "DB_PASSWORD", "Value": "LEAK-capitalized"}},
	}
	ApplyCrossResourceRefs(context.Background(), resources)

	assert.Equal(t, map[string]any{
		"name": "DB_PASSWORD", "tier": "Advanced",
		"settings": []any{map[string]any{"Name": "DB_PASSWORD"}},
	}, refAttributes(t, resources[0], "taskDefinition"))
}

func TestRefInputsMutualReferencesStayAcyclic(t *testing.T) {
	t.Parallel()
	resources := ecsPair()
	resources[1].Refs = map[string][]string{"service": {serviceURN}}
	ApplyCrossResourceRefs(context.Background(), resources)
	ApplyCrossResourceRefs(context.Background(), resources)

	assert.NotContains(t, refAttributes(t, resources[0], "taskDefinition"), "ref")
	assert.InDelta(t, 2.0, refAttributes(t, resources[1], "service")["desiredCount"], 0)
}

func TestRefInputsStayOutOfJSON(t *testing.T) {
	t.Parallel()
	resources := ecsPair()
	ApplyCrossResourceRefs(context.Background(), resources)

	data, err := json.Marshal(resources[0])
	require.NoError(t, err)
	assert.NotContains(t, string(data), refInputsPrefix)
	assert.Contains(t, resources[0].Properties, refInputsPrefix+"taskDefinition", "the caller's map is unchanged")
}

func TestRefInputsNeverInvalidateTheResource(t *testing.T) {
	t.Parallel()
	resources := ecsPair()
	resources[1].Properties["family"] = strings.Repeat("x", maxPropertyValLen+1)
	ApplyCrossResourceRefs(context.Background(), resources)

	require.Error(t, resources[1].Validate(), "precondition: the value is too large for its own resource")
	assert.NoError(t, resources[0].Validate())
}

func TestRefInputsDroppedBeforeOwnAttributes(t *testing.T) {
	t.Parallel()
	ctx, logs := ctxWithLogBuffer(zerolog.DebugLevel)
	resources := ecsPair()
	resources[1].Properties["family"] = strings.Repeat("x", pluginsdk.MaxAttributesBytes)
	ApplyCrossResourceRefs(ctx, resources)

	attrs := BuildAttributes(ctx, resources[0].Properties)

	require.NotNil(t, attrs)
	assert.NotContains(t, attrs.GetFields(), "ref")
	assert.Contains(t, attrs.GetFields(), "desiredCount")
	assert.Contains(t, logs.String(), "referenced resource properties exceed")
}

func TestRefInputsChangeProjectedCacheKey(t *testing.T) {
	t.Parallel()
	key := func(cpu string) string {
		resources := ecsPair()
		resources[1].Properties["cpu"] = cpu
		ApplyCrossResourceRefs(context.Background(), resources)
		got, err := generateProjectedCostResourceKey(resources[0])
		require.NoError(t, err)
		return got
	}
	first, again := key("512"), key("512")
	assert.Equal(t, first, again)
	assert.NotEqual(t, key("512"), key("1024"))
}

func TestRefInputsClearedWhenReferenceStopsResolving(t *testing.T) {
	t.Parallel()
	resources := ecsPair()
	ApplyCrossResourceRefs(context.Background(), resources)
	ApplyCrossResourceRefs(context.Background(), resources[:1])

	assert.Nil(t, refAttributes(t, resources[0], "taskDefinition"))
}

func TestRefInputsSurviveFilteringAndDiff(t *testing.T) {
	t.Parallel()
	inventory := ecsPair()
	ResolveInventoryRefs(context.Background(), inventory)

	tags := RefTagsByID(context.Background(), ecsPair())[serviceURN]
	row := ResourceDescriptor{Properties: propertiesWithRefTags(map[string]any{"desiredCount": 2.0}, tags)}
	assert.Equal(t, "512", refAttributes(t, row, "taskDefinition")["cpu"], "an overview row carries the inputs")

	client := &recordingCostClient{}
	_, err := New([]*pluginhost.Client{{Name: "aws", API: client}}, nil).
		GetProjectedCostDiff(context.Background(), inventory[:1])
	require.NoError(t, err)
	client.mu.Lock()
	defer client.mu.Unlock()
	require.NotEmpty(t, client.projected)
	value, ok := pluginsdk.AttributeValue(client.projected[0].Resources[0].Attributes, "ref.taskDefinition.cpu")
	require.True(t, ok)
	assert.Equal(t, "512", value.GetStringValue())
}

func TestRefInputsReachActualCost(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	whole := ecsPair()
	got := withReferencedInputs(ctx, whole)
	assert.Equal(t, "512", refAttributes(t, got[0], "taskDefinition")["cpu"])
	assert.False(t, proto.HasRefTags(ConvertToProto(got[0].Properties)), "actual cost tags do not change")
	assert.Len(t, whole[0].Properties, 2, "the caller's resource is unchanged")

	ResolveInventoryRefs(ctx, whole)
	filtered := withReferencedInputs(ctx, whole[:1])
	assert.Equal(t, "512", refAttributes(t, filtered[0], "taskDefinition")["cpu"], "filtering keeps the inputs")

	row := OverviewRow{BaselineRefTags: RefTagsByID(ctx, ecsPair())[serviceURN]}
	actual := actualResourceForRow(row)
	assert.Equal(t, "512", refAttributes(t, actual, "taskDefinition")["cpu"])
	assert.False(t, proto.HasRefTags(ConvertToProto(actual.Properties)))
}

func TestActualCostRequestsCarryRefInputs(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	request := ActualCostRequest{Resources: ecsPair(), From: now.AddDate(0, 0, -7), To: now, SkipStateEstimate: true}
	for name, call := range map[string]func(*Engine) error{
		"with errors": func(e *Engine) error {
			_, err := e.GetActualCostWithOptionsAndErrors(context.Background(), request)
			return err
		},
		"plain": func(e *Engine) error {
			_, err := e.GetActualCostWithOptions(context.Background(), request)
			return err
		},
	} {
		client := &refActualClient{}
		require.NoError(t, call(New([]*pluginhost.Client{{Name: "aws", API: client}}, nil)), name)
		assert.Equal(t, "512", client.serviceCPU.Load(), name)
		assert.False(t, client.leaked.Load(), "%s: internal keys stay out of the request", name)
	}
}

type refActualClient struct {
	mockCostSourceClient

	serviceCPU atomic.Value
	leaked     atomic.Bool
}

func (c *refActualClient) GetActualCost(
	_ context.Context, in *proto.GetActualCostRequest, _ ...grpc.CallOption,
) (*proto.GetActualCostResponse, error) {
	if value, ok := pluginsdk.AttributeValue(in.Resource.Attributes, "ref.taskDefinition.cpu"); ok {
		c.serviceCPU.Store(value.GetStringValue())
	}
	for key := range in.Properties {
		if isRefInputsKey(key) {
			c.leaked.Store(true)
		}
	}
	return &proto.GetActualCostResponse{Results: []*proto.ActualCostResult{{Currency: "USD", TotalCost: 1}}}, nil
}

func TestRefInputsChangeRecommendationsCacheKey(t *testing.T) {
	t.Parallel()
	key := func(cpu string) string {
		resources := ecsPair()
		resources[1].Properties["cpu"] = cpu
		ApplyCrossResourceRefs(context.Background(), resources)
		return (&Engine{}).generateRecommendationsCacheKey(resources[:1], nil)
	}
	assert.NotEqual(t, key("512"), key("4096"))
}

func TestRefInputsIgnoreAPlansReservedKey(t *testing.T) {
	t.Parallel()
	for name, declared := range map[string]map[string]any{
		"secret": {"4dabf18193072939515e22adb298388d": "1b47061264138c4ac30d75fd1eb44270", "value": "LEAK"},
		"values": {"cpu": "4096", "containerDefinitions": `[{"name":"LEAK"}]`},
	} {
		attrs := BuildAttributes(context.Background(), map[string]any{
			"cpu": "256", refInputsPrefix + "taskDefinition": declared,
		})
		assert.Equal(t, map[string]any{"cpu": "256"}, attrs.AsMap(), name)
	}
}

// diffReferencedCPUs returns the referenced task CPU in each pricing request a
// diff of resources makes.
func diffReferencedCPUs(t *testing.T, resources []ResourceDescriptor) []string {
	t.Helper()
	client := &recordingCostClient{}
	_, err := New([]*pluginhost.Client{{Name: "aws", API: client}}, nil).
		GetProjectedCostDiff(context.Background(), resources)
	require.NoError(t, err)
	var sent []string
	for _, request := range client.projected {
		for _, resource := range request.Resources {
			if cpu, ok := pluginsdk.AttributeValue(resource.Attributes, "ref.taskDefinition.cpu"); ok {
				sent = append(sent, cpu.GetStringValue())
				assert.Equal(t, "us-east-1", resource.Properties["ref.taskDefinition.region"])
			}
		}
	}
	return sent
}

func TestDiffPricesBeforeWithOldRefInputs(t *testing.T) {
	t.Parallel()
	oldTask := map[string]any{"cpu": "512", "memory": "1024", "region": "us-east-1"}
	newTask := map[string]any{"cpu": "1024", "memory": "2048", "region": "us-east-1"}
	service := ecsPair()[0]
	service.Operation, service.OldProperties = DiffOperationUpdate, service.Properties
	task := func(op string, old, planned map[string]any) ResourceDescriptor {
		out := ecsPair()[1]
		out.Operation, out.OldProperties, out.Properties = op, old, planned
		return out
	}
	previous := task(DiffOperationSame, nil, map[string]any{"cpu": "256", "region": "us-east-1"})
	previous.ID = taskURN + "-previous"
	unavailable := task(DiffOperationUpdate, nil, newTask)
	unavailable.BaselineUnavailable = true
	for name, tc := range map[string]struct {
		targets []ResourceDescriptor
		oldRefs map[string][]string
		sent    []string
	}{
		"update": {[]ResourceDescriptor{task(DiffOperationUpdate, oldTask, newTask)}, nil, []string{"512", "1024"}},
		"replacement": {[]ResourceDescriptor{
			task(opCreateReplacement, nil, newTask), task(opDeleteReplaced, oldTask, oldTask),
		}, nil, []string{"512", "1024"}},
		"unchanged": {[]ResourceDescriptor{task(DiffOperationSame, nil, newTask)}, nil, []string{"1024", "1024"}},
		"planned size unknown": {[]ResourceDescriptor{task(DiffOperationUpdate, oldTask, map[string]any{
			"cpu": proto.UnknownPulumiValue, "region": "us-east-1",
		})}, nil, []string{"512"}},
		"new target": {[]ResourceDescriptor{task(DiffOperationCreate, nil, newTask)}, nil, []string{"1024", "1024"}},
		"literal before": {
			[]ResourceDescriptor{task(DiffOperationUpdate, oldTask, newTask)},
			map[string][]string{},
			[]string{"1024", "1024"},
		},
		"another target before": {
			[]ResourceDescriptor{task(DiffOperationSame, nil, newTask), previous},
			map[string][]string{"taskDefinition": {previous.ID}},
			[]string{"256", "1024"},
		},
		"no baseline": {[]ResourceDescriptor{unavailable}, nil, []string{"1024", "1024"}},
	} {
		inventory := append([]ResourceDescriptor{service}, tc.targets...)
		inventory[0].OldRefs = tc.oldRefs
		resolved := slices.Clone(inventory)
		ResolveInventoryRefs(context.Background(), resolved)
		for scope, resources := range map[string][]ResourceDescriptor{
			"whole": CollapseReplacements(inventory), "filtered": resolved[:1],
		} {
			assert.ElementsMatch(t, tc.sent, diffReferencedCPUs(t, resources), "%s, %s: before and after", name, scope)
		}
	}
}

// taskSizeClient prices a service at one dollar per referenced CPU unit.
type taskSizeClient struct {
	mockCostSourceClient

	calls     atomic.Int32
	failOnCPU string
}

func (c *taskSizeClient) GetProjectedCost(
	_ context.Context, in *proto.GetProjectedCostRequest, _ ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	results := make([]*proto.CostResult, 0, len(in.Resources))
	for _, resource := range in.Resources {
		result := &proto.CostResult{Currency: "USD"}
		if cpu, ok := pluginsdk.AttributeValue(resource.Attributes, "ref.taskDefinition.cpu"); ok {
			c.calls.Add(1)
			result.MonthlyCost, _ = strconv.ParseFloat(cpu.GetStringValue(), 64)
			if cpu.GetStringValue() == c.failOnCPU {
				result = &proto.CostResult{Currency: "USD", Notes: "ERROR: down"}
			}
		}
		results = append(results, result)
	}
	return &proto.GetProjectedCostResponse{Results: results}, nil
}

func TestDiffPricesUnchangedDependentBeforeAndAfter(t *testing.T) {
	t.Parallel()
	size := func(cpu string) map[string]any { return map[string]any{"cpu": cpu, "region": "us-east-1"} }
	for name, tc := range map[string]struct {
		taskOp, oldCPU, failOnCPU string
		origin                    DescriptorOrigin
		before                    float64
		calls                     int32
	}{
		"target resized":           {DiffOperationUpdate, "512", "", OriginPlan, 512, 2},
		"target unchanged":         {DiffOperationSame, "1024", "", OriginPlan, 1024, 1},
		"before price unavailable": {DiffOperationUpdate, "512", "512", OriginPlan, 1024, 2},
		"row from deployed state":  {DiffOperationUpdate, "512", "", OriginState, 1024, 1},
	} {
		resources := ecsPair()
		resources[0].Operation, resources[0].Origin = DiffOperationSame, tc.origin
		resources[1].Operation = tc.taskOp
		resources[1].OldProperties, resources[1].Properties = size(tc.oldCPU), size("1024")
		client := &taskSizeClient{failOnCPU: tc.failOnCPU}
		result, err := New([]*pluginhost.Client{{Name: "aws", API: client}}, nil).
			GetProjectedCostDiff(context.Background(), resources)
		require.NoError(t, err, name)
		var service *DiffEntry
		for _, entry := range slices.Concat(result.Entries, result.StackUnchanged) {
			if entry.ResourceID == serviceURN {
				service = &entry
			}
		}
		require.NotNil(t, service, name)
		assert.InDelta(t, tc.before, service.Before.Monthly, 1e-9, name)
		assert.InDelta(t, 1024, service.After.Monthly, 1e-9, name)
		assert.InDelta(t, 1024-tc.before, service.DeltaMonthly, 1e-9, name)
		assert.Equal(t, tc.calls, client.calls.Load(), "%s: priced twice only when the target changes", name)
		if tc.origin == OriginPlan {
			assert.InDelta(t, 1024-tc.before, result.Summary.TotalDelta, 1e-9, name)
		}
	}
}

func TestBaselineRefTagsWithoutPlannedInputs(t *testing.T) {
	t.Parallel()
	resources := ecsPair()
	resources[1].Operation = DiffOperationUpdate
	resources[1].OldProperties = map[string]any{"cpu": "512"}
	resources[1].Properties = map[string]any{"cpu": proto.UnknownPulumiValue}

	planned := resolveDiffRefTags(context.Background(), resources)[0]
	require.NotContains(t, planned, refInputsPrefix+"taskDefinition", "precondition: nothing planned is sendable")
	before := ResourceDescriptor{Properties: baselineRefTags(resources[0], planned, baselineTargets(resources))}
	assert.Equal(t, map[string]any{"cpu": "512"}, refAttributes(t, before, "taskDefinition"))
}

func TestRefInputsSkipCredentialReferences(t *testing.T) {
	t.Parallel()
	resources := ecsPair()
	resources[0].Refs = map[string][]string{"dbPassword": {taskURN}, "taskDefinition": {taskURN}}
	ApplyCrossResourceRefs(context.Background(), resources)

	assert.Nil(t, refAttributes(t, resources[0], "dbPassword"))
	assert.NotNil(t, refAttributes(t, resources[0], "taskDefinition"))
}

// Every step of a replacement carries the merged result, whichever comes first,
// and a reference the plan removes is not resolved for one side alone.
func TestResolvedBeforeUsesTheMergedReplacement(t *testing.T) {
	t.Parallel()
	previous := ecsPair()[1]
	previous.ID, previous.Operation = taskURN+"-previous", DiffOperationSame
	previous.Properties = map[string]any{"cpu": "256"}
	oldRefs := map[string][]string{"taskDefinition": {previous.ID}, "removed": {previous.ID}}
	created, deleted := ecsPair()[0], ecsPair()[0]
	created.Operation, deleted.Operation, deleted.Refs = opCreateReplacement, opDeleteReplaced, oldRefs
	for name, steps := range map[string][]ResourceDescriptor{
		"create first": {created, deleted}, "delete first": {deleted, created},
	} {
		inventory := append(slices.Clone(steps), previous, ecsPair()[1])
		ResolveInventoryRefs(context.Background(), inventory)
		for i := range steps {
			before := ResourceDescriptor{Properties: inventory[i].Resolved.Before}
			assert.Equal(t, "256", refAttributes(t, before, "taskDefinition")["cpu"], "%s, step %d", name, i)
			assert.Nil(t, refAttributes(t, before, "removed"), "%s, step %d", name, i)
			after := ResourceDescriptor{Properties: inventory[i].Resolved.Plan}
			assert.Equal(t, "512", refAttributes(t, after, "taskDefinition")["cpu"], "%s, step %d", name, i)
		}
	}
}

// The rendered cost projected output shows the change on the unchanged row and
// in the totals.
func TestRenderedDiffShowsUnchangedDependentChange(t *testing.T) {
	t.Parallel()
	resources := ecsPair()
	resources[0].Operation, resources[1].Operation = DiffOperationSame, DiffOperationUpdate
	resources[1].OldProperties = map[string]any{"cpu": "512", "region": "us-east-1"}
	resources[1].Properties = map[string]any{"cpu": "1024", "region": "us-east-1"}
	diff, err := New([]*pluginhost.Client{{Name: "aws", API: &taskSizeClient{}}}, nil).
		GetProjectedCostDiff(context.Background(), resources)
	require.NoError(t, err)

	var table, document, lines bytes.Buffer
	require.NoError(t, RenderProjectedDiff(&table, OutputTable, diff, false))
	assert.Regexp(t, `(?m)^Before +512\.00 USD$`, table.String())
	assert.Regexp(t, `(?m)^After +1024\.00 USD$`, table.String())
	assert.Regexp(t, `(?m)^Change +\+512\.00 USD$`, table.String())
	assert.Regexp(t, `(?m)^= +aws:ecs/service:Service\S* +512\.00 +1024\.00 +\+512\.00 +USD`, table.String())

	type entry struct {
		ResourceID   string   `json:"resourceId"`
		DeltaMonthly *float64 `json:"deltaMonthly"`
	}
	var output struct {
		Finfocus struct {
			Summary struct {
				TotalMonthly float64 `json:"totalMonthly"`
			} `json:"summary"`
			Diff struct {
				TotalBefore float64 `json:"totalBefore"`
				TotalDelta  float64 `json:"totalDelta"`
			} `json:"diff"`
			Resources []entry `json:"resources"`
		} `json:"finfocus"`
	}
	require.NoError(t, RenderProjectedDiff(&document, OutputJSON, diff, false))
	require.NoError(t, json.Unmarshal(document.Bytes(), &output), document.String())
	assert.InDelta(t, 1024, output.Finfocus.Summary.TotalMonthly, 1e-9)
	assert.InDelta(t, 512, output.Finfocus.Diff.TotalBefore, 1e-9)
	assert.InDelta(t, 512, output.Finfocus.Diff.TotalDelta, 1e-9)

	require.NoError(t, RenderProjectedDiff(&lines, OutputNDJSON, diff, false))
	var streamed []entry
	for decoder := json.NewDecoder(&lines); decoder.More(); {
		var line entry
		require.NoError(t, decoder.Decode(&line))
		streamed = append(streamed, line)
	}
	for name, entries := range map[string][]entry{"json": output.Finfocus.Resources, "ndjson": streamed} {
		at := slices.IndexFunc(entries, func(e entry) bool { return e.ResourceID == serviceURN })
		require.GreaterOrEqual(t, at, 0, name)
		require.NotNil(t, entries[at].DeltaMonthly, name)
		assert.InDelta(t, 512, *entries[at].DeltaMonthly, 1e-9, name)
	}
}
