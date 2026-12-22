package webui

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
)

func TestParserOverviewSnapshot(t *testing.T) {
	t.Parallel()
	s := NewSession(t.Context(), SessionOptions{})
	defer s.Close()
	source := ParserSource{Format: "cfn", Input: "demo.yaml", Plugin: "example", Warnings: 2}
	s.SetParserSource(source)
	assert.Equal(t, &source, s.runStatusLocked().ParserSource)
	s.Ready([]engine.OverviewRow{{URN: "DB", Status: engine.StatusReplacing, BaselineUnavailable: true,
		ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 42, Currency: "USD"}}})
	snapshot := s.snapshotLocked()
	assert.Equal(t, &source, snapshot.ParserSource)
	require.Len(t, snapshot.Rows, 1)
	assert.Equal(t, "DB", snapshot.Rows[0].ResourceDisplay)
	assert.Nil(t, snapshot.Rows[0].Delta)
	assert.Equal(t, "Unknown", snapshot.Rows[0].DeltaDisplay)
	assert.Equal(t, "Unknown", snapshot.Totals.TotalDeltaDisplay)
	assert.InDelta(t, 42, snapshot.Totals.TotalProjected, 1e-9)
}
