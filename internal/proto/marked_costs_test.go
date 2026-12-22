package proto

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

// An estimated bucket with no timestamp counts in the total but never becomes
// an observation, so its mark must not depend on the observations.
func TestMarkedCosts_CoversUndatedBuckets(t *testing.T) {
	t.Parallel()

	day := timestamppb.New(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	buckets := []*pbc.ActualCostResult{
		{Cost: 3, Timestamp: day, Provenance: pbc.CostProvenance_COST_PROVENANCE_BILLED},
		{Cost: 2, Provenance: pbc.CostProvenance_COST_PROVENANCE_ESTIMATED},
		{Cost: 1, Provenance: pbc.CostProvenance_COST_PROVENANCE_UNSPECIFIED},
	}

	require.Len(t, actualCostObservations(buckets), 1)
	assert.Equal(t, MarkedCosts{Billed: 3, Estimated: 2, HasEstimated: true}, markedCosts(buckets))
	assert.Equal(t, MarkedCosts{Billed: 3}, markedCosts(buckets[:1]))
}
