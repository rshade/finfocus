package cli

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/rshade/finfocus/internal/cli/pagination"
	"github.com/rshade/finfocus/internal/engine"
)

func TestApplyPaginationWindowLargeLimit(t *testing.T) {
	t.Parallel()
	recs := []engine.Recommendation{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	got := applyPaginationWindow(pagination.PaginationParams{Offset: 1, Limit: math.MaxInt}, recs)
	assert.Equal(t, recs[1:], got)
}
