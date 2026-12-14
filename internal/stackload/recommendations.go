package stackload

import (
	"context"

	"github.com/rshade/finfocus/internal/engine"
)

// LocateRecommendations sets each recommendation's URN and declaration
// location from this snapshot's overview rows, through
// engine.LocateRecommendations. The CLI and the web dashboard both call it, so
// a recommendation names the same resource and line in both. A nil snapshot
// leaves the recommendations unchanged.
func (s *Snapshot) LocateRecommendations(ctx context.Context, recs []engine.Recommendation) error {
	if s == nil || len(recs) == 0 {
		return nil
	}
	rows, err := s.Rows(ctx)
	if err != nil {
		return err
	}
	engine.LocateRecommendations(recs, rows)
	return nil
}
