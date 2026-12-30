package engine

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine/cache"
	"github.com/rshade/finfocus/internal/spec"
)

type oneSpec struct{}

func (oneSpec) LoadSpec(string, string, string) (any, error) {
	return &PricingSpec{Currency: "USD", Pricing: map[string]any{"monthlyEstimate": 12.5}}, nil
}

// A spec price is read from a local file, so it must not reach an engine that
// shares the cache and has no spec loader, nor outlive an edit to the file.
func TestLocalSpecPriceIsNotCached(t *testing.T) {
	t.Parallel()
	store, err := cache.NewBoltStore(t.Context(), t.TempDir(), true, 3600, 10)
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	resources := []ResourceDescriptor{{
		ID: "web", Provider: "aws", Type: "aws:ec2/instance:Instance",
		Properties: map[string]any{"instanceType": "t3.micro"},
	}}

	priced, err := New(nil, oneSpec{}).WithCache(store).GetProjectedCost(t.Context(), resources)
	require.NoError(t, err)
	require.Equal(t, "local-spec", priced[0].Adapter)

	other, err := New(nil, spec.NewLoader(t.TempDir())).WithCache(store).GetProjectedCost(t.Context(), resources)
	require.NoError(t, err)
	assert.Zero(t, other[0].Monthly)
}
