package tui

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/support"
)

func TestGolden_EstimateSupportTransition(t *testing.T) {
	t.Parallel()

	side := &engine.CostResult{Monthly: 100, Currency: "USD"}
	change := &support.Transition{BeforePhase: "extended", AfterPhase: "standard", PhaseChanged: true}
	model := &EstimateModel{resource: &engine.ResourceDescriptor{ID: "db"}}

	model.applyResult(&engine.EstimateResult{Baseline: side, Modified: side, SupportTransition: change})
	testGolden(t, "estimate_support_transition", model.View().Content)
	assert.Equal(t, change, model.GetResult().SupportTransition)

	model.applyResult(&engine.EstimateResult{Baseline: side, Modified: side})
	assert.NotContains(t, model.View().Content, "Support:")
	assert.Nil(t, model.GetResult().SupportTransition)
}

func TestEstimateSupportTransitionClearsWhenAnEditStarts(t *testing.T) {
	t.Parallel()

	side := &engine.CostResult{Monthly: 100, Currency: "USD"}
	change := &support.Transition{BeforePhase: "extended", AfterPhase: "standard", PhaseChanged: true}
	model := NewEstimateModelWithCallback(
		context.Background(), &engine.ResourceDescriptor{ID: "db"},
		&engine.EstimateResult{Baseline: side, Modified: side, SupportTransition: change},
		func(context.Context, *engine.ResourceDescriptor, map[string]string) (*engine.EstimateResult, error) {
			return nil, errors.New("lookup failed")
		},
	)
	require.Equal(t, change, model.GetResult().SupportTransition)

	recalculate := model.triggerRecalculation()
	assert.Nil(t, model.GetResult().SupportTransition, "quitting while the new edit is calculated")

	model.Update(recalculate())
	assert.Nil(t, model.GetResult().SupportTransition, "quitting after the new edit failed")
}
