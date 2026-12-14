package webui

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
)

func TestTotalsPayloadKeepsUnpricedLinkWithMixedCurrencies(t *testing.T) {
	t.Parallel()

	row := func(urn, currency string) engine.OverviewRow {
		r := engine.OverviewRow{URN: urn, Type: "aws:a:A", Status: engine.StatusActive}
		if currency != "" {
			r.ProjectedCost = &engine.ProjectedCostData{MonthlyCost: 1, Currency: currency}
		}
		return r
	}
	totals := engine.ComputeOverviewResult(
		[]engine.OverviewRow{row("a", "USD"), row("b", "EUR"), row("c", "")}, 10).Summary
	require.True(t, totals.MixedCurrencies)

	assert.Equal(t, "1 resource not priced, see unpriced", totalsPayload(totals, true).UnpricedLink)
	assert.Empty(t, totalsPayload(totals, false).UnpricedLink)
}
