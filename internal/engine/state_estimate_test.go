package engine

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

// estimatePlugin answers projected cost with a fixed hourly and monthly price
// and actual cost with $0 and no breakdown, so the engine falls back to a
// state-based estimate.
type estimatePlugin struct {
	mockBatchCostSourceClient

	hourly         float64
	monthly        float64
	projectedCalls atomic.Int32
}

func (p *estimatePlugin) GetProjectedCost(
	_ context.Context, _ *proto.GetProjectedCostRequest, _ ...grpc.CallOption,
) (*proto.GetProjectedCostResponse, error) {
	p.projectedCalls.Add(1)
	return &proto.GetProjectedCostResponse{
		Results: []*proto.CostResult{{Currency: "USD", HourlyCost: p.hourly, MonthlyCost: p.monthly}},
	}, nil
}

func (p *estimatePlugin) GetActualCost(
	_ context.Context, _ *proto.GetActualCostRequest, _ ...grpc.CallOption,
) (*proto.GetActualCostResponse, error) {
	return &proto.GetActualCostResponse{
		Results: []*proto.ActualCostResult{{Currency: "USD", TotalCost: 0}},
	}, nil
}

func projectedOnlyClient(name string, api proto.CostSourceClient) *pluginhost.Client {
	return &pluginhost.Client{
		Name:     name,
		Metadata: &proto.PluginMetadata{Capabilities: []string{"projected_costs"}},
		API:      api,
		Close:    func() error { return nil },
	}
}

func estimateWindow() (time.Time, time.Time) {
	return time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
}

func estimateResource(created time.Time) ResourceDescriptor {
	return ResourceDescriptor{
		ID:       "vol-1",
		Type:     "aws:ec2/instance:Instance",
		Provider: "aws",
		Properties: map[string]any{
			PropertyPulumiCreated: created.Format(time.RFC3339),
			"instanceType":        "m5.large",
			"availabilityZone":    "us-east-1a",
		},
	}
}

func runEstimate(t *testing.T, eng *Engine, resource ResourceDescriptor, from, to time.Time) []CostResult {
	t.Helper()
	results, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), ActualCostRequest{
		Resources: []ResourceDescriptor{resource},
		From:      from,
		To:        to,
	})
	require.NoError(t, err)
	require.Len(t, results.Results, 1)
	return results.Results
}

func TestStateEstimate_UsesProjectedMonthlyForNonHourlyUnitPrice(t *testing.T) {
	t.Parallel()

	estimateFrom, estimateTo := estimateWindow()

	plugin := &estimatePlugin{hourly: 0.08, monthly: 8}
	eng := New([]*pluginhost.Client{makeNonBatchClient("gp3", plugin)}, nil)

	result := runEstimate(t, eng, estimateResource(estimateFrom.Add(-24*time.Hour)), estimateFrom, estimateTo)[0]

	assert.Equal(t, "estimate", result.Adapter)
	assert.InDelta(t, 8.0*720/730, result.TotalCost, 1e-9)
	assert.InDelta(t, 8.0, result.Monthly, 1e-12)
	assert.InDelta(t, 8.0/730, result.Hourly, 1e-12)
}

func TestStateEstimate_CreatedAfterWindowProjectedOnly(t *testing.T) {
	t.Parallel()

	estimateFrom, estimateTo := estimateWindow()

	plugin := &estimatePlugin{hourly: 0.08, monthly: 8}
	eng := New([]*pluginhost.Client{projectedOnlyClient("civo", plugin)}, nil)

	result := runEstimate(t, eng, estimateResource(estimateTo.Add(5*24*time.Hour)), estimateFrom, estimateTo)[0]

	assert.Zero(t, result.TotalCost)
	assert.Equal(t, estimateFrom, result.StartDate)
	assert.Equal(t, estimateTo, result.EndDate)
	assert.Equal(t, FormatPeriod(estimateFrom, estimateTo), result.CostPeriod)
	assert.Contains(t, result.Notes, noteCreatedAfterWindow)
	assert.Zero(t, result.Monthly, "a $0 row with a Monthly is displayed and aggregated as that Monthly")
	assert.Equal(t, "0.00", formatCostDisplay(result))
	assert.EqualValues(t, 1, plugin.projectedCalls.Load())
}

func TestStateEstimate_CreatedAfterWindowAggregatesDaily(t *testing.T) {
	t.Parallel()

	estimateFrom, estimateTo := estimateWindow()

	plugin := &estimatePlugin{hourly: 0.08, monthly: 8}
	eng := New([]*pluginhost.Client{projectedOnlyClient("civo", plugin)}, nil)

	results := runEstimate(t, eng, estimateResource(estimateTo.Add(5*24*time.Hour)), estimateFrom, estimateTo)

	_, err := CreateCrossProviderAggregation(results, GroupByDaily)
	require.NoError(t, err)
}

func TestStateEstimate_ImportedAfterWindow(t *testing.T) {
	t.Parallel()

	estimateFrom, estimateTo := estimateWindow()

	plugin := &estimatePlugin{hourly: 0.08, monthly: 8}
	eng := New([]*pluginhost.Client{projectedOnlyClient("civo", plugin)}, nil)
	resource := estimateResource(estimateTo.Add(5 * 24 * time.Hour))
	resource.Properties[PropertyPulumiExternal] = true

	result := runEstimate(t, eng, resource, estimateFrom, estimateTo)[0]

	assert.Zero(t, result.TotalCost)
	assert.Equal(t, estimateFrom, result.StartDate)
	assert.Equal(t, estimateTo, result.EndDate)
	assert.Equal(t, ConfidenceLow, result.Confidence)
	assert.Contains(t, result.Notes, noteImportedResource)
}

func TestStateEstimate_ZeroToMeansNow(t *testing.T) {
	t.Parallel()

	plugin := &estimatePlugin{hourly: 1, monthly: 730}
	eng := New([]*pluginhost.Client{projectedOnlyClient("civo", plugin)}, nil)
	now := time.Now()

	result := runEstimate(t, eng, estimateResource(now.Add(-2*time.Hour)), now.Add(-24*time.Hour), time.Time{})[0]

	assert.Equal(t, "estimate", result.Adapter)
	assert.InDelta(t, 2.0, result.TotalCost, 0.05)
	assert.NotContains(t, result.Notes, noteCreatedAfterWindow)
}

func TestStateEstimate_KeepsFirstProjectedResult(t *testing.T) {
	t.Parallel()

	estimateFrom, estimateTo := estimateWindow()

	first := &estimatePlugin{hourly: 0.023, monthly: 0}
	second := &estimatePlugin{hourly: 50.0 / 730, monthly: 50}
	eng := New([]*pluginhost.Client{
		projectedOnlyClient("a-first", first),
		projectedOnlyClient("b-second", second),
	}, nil)

	result := runEstimate(t, eng, estimateResource(estimateFrom.Add(-24*time.Hour)), estimateFrom, estimateTo)[0]

	assert.Zero(t, result.TotalCost)
	assert.Zero(t, second.projectedCalls.Load())
}

// A type no plugin prices keeps the no-data handling when it was created after
// the window, rather than becoming a $0 estimate.
func TestStateEstimate_CreatedAfterWindowWithoutPluginIsSkipped(t *testing.T) {
	t.Parallel()

	estimateFrom, estimateTo := estimateWindow()
	eng := New(nil, nil)
	request := func(fallback bool) ActualCostRequest {
		return ActualCostRequest{
			Resources:        []ResourceDescriptor{estimateResource(estimateTo.Add(5 * 24 * time.Hour))},
			From:             estimateFrom,
			To:               estimateTo,
			FallbackEstimate: fallback,
		}
	}

	t.Run("skipped without fallback", func(t *testing.T) {
		t.Parallel()
		results, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), request(false))
		require.NoError(t, err)
		assert.Empty(t, results.Results)
	})

	t.Run("placeholder with fallback", func(t *testing.T) {
		t.Parallel()
		results, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), request(true))
		require.NoError(t, err)
		require.Len(t, results.Results, 1)
		result := results.Results[0]
		assert.Equal(t, adapterNone, result.Adapter)
		assert.Equal(t, ConfidenceUnknown, result.Confidence)
		assert.Contains(t, result.Notes, noteNoActualCostData)
		assert.NotContains(t, result.Notes, noteCreatedAfterWindow)
	})
}

// A plugin can match a resource (Supports fails open) and still return no
// projected price. A resource created after the window then keeps the no-data
// handling instead of a $0 estimate.
func TestStateEstimate_CreatedAfterWindowUnpricedIsSkipped(t *testing.T) {
	t.Parallel()

	estimateFrom, estimateTo := estimateWindow()
	eng := New([]*pluginhost.Client{projectedOnlyClient("unpriced", &mockBatchCostSourceClient{})}, nil)
	request := func(fallback bool) ActualCostRequest {
		return ActualCostRequest{
			Resources:        []ResourceDescriptor{estimateResource(estimateTo.Add(5 * 24 * time.Hour))},
			From:             estimateFrom,
			To:               estimateTo,
			FallbackEstimate: fallback,
		}
	}

	t.Run("skipped without fallback", func(t *testing.T) {
		t.Parallel()
		results, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), request(false))
		require.NoError(t, err)
		assert.Empty(t, results.Results)
	})

	t.Run("placeholder with fallback", func(t *testing.T) {
		t.Parallel()
		results, err := eng.GetActualCostWithOptionsAndErrors(context.Background(), request(true))
		require.NoError(t, err)
		require.Len(t, results.Results, 1)
		result := results.Results[0]
		assert.Equal(t, adapterNone, result.Adapter)
		assert.NotContains(t, result.Notes, noteCreatedAfterWindow)
	})
}
