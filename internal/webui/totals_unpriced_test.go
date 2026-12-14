package webui

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/rshade/finfocus/internal/engine"
)

func TestTotalsPayloadKeepsUnpricedLinkWithMixedCurrencies(t *testing.T) {
	t.Parallel()

	totals := engine.OverviewTotals{
		MixedCurrencies:   true,
		ProjectedCoverage: engine.TotalCoverage{Priced: 2, Unpriced: 1},
	}

	assert.Equal(t, "2 of 3 resources priced, see unpriced", totalsPayload(totals, true).UnpricedLink)
	assert.Empty(t, totalsPayload(totals, false).UnpricedLink)
}
