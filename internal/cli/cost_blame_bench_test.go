package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/internal/stackload"
)

// steppedBillClient bills each day of the request, more from December 24 on.
type steppedBillClient struct{ parserTestPrices }

func (steppedBillClient) GetActualCost(
	_ context.Context, request *proto.GetActualCostRequest, _ ...grpc.CallOption,
) (*proto.GetActualCostResponse, error) {
	result := &proto.ActualCostResult{Currency: "USD", Provenance: pbc.CostProvenance_COST_PROVENANCE_BILLED}
	for day := time.Unix(request.StartTime, 0).UTC(); day.Unix() < request.EndTime; day = day.AddDate(0, 0, 1) {
		cost := 10.0
		if !day.Before(december(24)) {
			cost = 30
		}
		result.TotalCost += cost
		result.Observations = append(result.Observations, proto.ActualCostPoint{
			Timestamp: day, Cost: cost, Provenance: pbc.CostProvenance_COST_PROVENANCE_BILLED,
		})
	}
	return &proto.GetActualCostResponse{Results: []*proto.ActualCostResult{result}}, nil
}

func BenchmarkCostBlame200Resources(b *testing.B) {
	b.Setenv("FINFOCUS_HOME", b.TempDir())
	resources := make([]exportResource, 0, 200)
	for i := range cap(resources) {
		resources = append(resources, dbExport(fmt.Sprintf("db-%d", i), fmt.Sprintf("db-%d", i),
			map[string]any{"instanceClass": "db.t4g.large"}, nil))
	}
	export, err := json.Marshal(map[string]any{
		"version": 3, "deployment": map[string]any{"manifest": map[string]any{}, "resources": resources},
	})
	require.NoError(b, err)
	snapshot, err := stackload.LoadState(b.Context(), stackload.Source{StateData: export})
	require.NoError(b, err)
	query, err := blame.ParseQuery(blame.RawQuery{}, blameNow())
	require.NoError(b, err)
	clients := []*pluginhost.Client{newResolverTestClient(false, steppedBillClient{})}
	for b.Loop() {
		report, blameErr := executeCostBlame(b.Context(), query, newCostBlameDeps(b.Context(), blameSource{
			result: OverviewPipelineResult{
				Snapshot: snapshot, Engine: engine.New(clients, nil), Clients: clients, ProjectDir: b.TempDir(),
			},
			params: overviewParams{pulumiState: "state.json"}, now: blameNow(), historyDir: b.TempDir(),
		}))
		require.NoError(b, blameErr)
		require.Len(b, report.Inflections, 1)
		require.Len(b, report.Inflections[0].Causes, 200)
	}
}
