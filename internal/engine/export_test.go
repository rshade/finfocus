package engine

import (
	"context"
	"fmt"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/proto"
)

// SetRecommendationHistoryTimeoutForTest shortens one history RPC deadline
// and restores the production value when the test ends.
func SetRecommendationHistoryTimeoutForTest(t *testing.T, timeout time.Duration) {
	t.Helper()
	prev := recommendationHistoryTimeout
	recommendationHistoryTimeout = timeout
	t.Cleanup(func() { recommendationHistoryTimeout = prev })
}

// OverviewActualResource is the descriptor overview sends for a row's actual cost.
func OverviewActualResource(row OverviewRow) ResourceDescriptor {
	return actualResourceForRow(row)
}

// OverviewActualBatchARN is the arn field of the actual-cost batch descriptor.
func OverviewActualBatchARN(ctx context.Context, resource ResourceDescriptor, start, end time.Time) (string, error) {
	built := buildBatchCostRequest(ctx, []indexedResource{{resource: resource}}, batchOptions{
		queryType: pbc.CostQueryType_COST_QUERY_TYPE_ACTUAL,
		start:     timestamppb.New(start),
		end:       timestamppb.New(end),
	})
	if built.request == nil || len(built.request.GetResources()) == 0 {
		return "", fmt.Errorf("batch request rejected: %v", batchInvalidErrors(built))
	}
	return built.request.GetResources()[0].GetArn(), nil
}

// OverviewBilledLookupARN is the ARN a --basis billed lookup sends for the row.
// The bool is false when the lookup is not made.
func OverviewBilledLookupARN(ctx context.Context, row *OverviewRow, identity ResourceDescriptor) (string, bool) {
	capture := &billedARNCapture{}
	applyOverviewBasis(ctx, row, capture, identity)
	if capture.request == nil || len(capture.request.Resources) == 0 {
		return "", false
	}
	return proto.ActualCostARN(capture.request.Resources[0].Properties), true
}

func batchInvalidErrors(built buildBatchResult) []string {
	out := make([]string, 0, len(built.invalidResults))
	for _, result := range built.invalidResults {
		if result.err != nil {
			out = append(out, result.err.Error())
		}
	}
	return out
}

// billedARNCapture records the descriptor a billed-basis lookup sends.
type billedARNCapture struct {
	request *ActualCostRequest
}

func (c *billedARNCapture) ProjectedBasis() config.ProjectedBasis {
	return config.ProjectedBasisBilled
}

func (c *billedARNCapture) commitmentEnds(context.Context) map[string]time.Time {
	return nil
}

func (c *billedARNCapture) now() time.Time {
	return time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
}

func (c *billedARNCapture) GetActualCostWithOptionsAndErrors(
	_ context.Context,
	request ActualCostRequest,
) (*CostResultWithErrors, error) {
	c.request = &request
	return &CostResultWithErrors{}, nil
}

func (c *billedARNCapture) GetProjectedCostWithErrors(
	context.Context,
	[]ResourceDescriptor,
) (*CostResultWithErrors, error) {
	return &CostResultWithErrors{}, nil
}

func (c *billedARNCapture) GetRecommendationsForResources(
	context.Context,
	[]ResourceDescriptor,
) (*RecommendationsResult, error) {
	return &RecommendationsResult{}, nil
}
