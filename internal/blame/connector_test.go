package blame

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/rshade/finfocus/internal/engine"
)

func TestConnectorEligibility(t *testing.T) {
	t.Parallel()
	free := map[string]CostEvidence{"j": {ZeroCost: true}}
	for name, tc := range map[string]struct {
		edges map[string][]string
		costs map[string]CostEvidence
		want  bool
	}{
		"free leaf with two dependencies": {map[string][]string{"j": {"x", "y"}}, free, true},
		"priced":                          {map[string][]string{"j": {"x", "y"}}, map[string]CostEvidence{"j": {}}, false},
		"no evidence, as after a failed call": {
			map[string][]string{"j": {"x", "y"}}, nil, false,
		},
		"one dependency":      {map[string][]string{"j": {"x"}}, free, false},
		"has a dependent":     {map[string][]string{"j": {"x", "y"}, "k": {"j"}}, free, false},
		"missing dependency":  {map[string][]string{"j": {"x"}, "x": nil}, free, false},
		"repeated dependency": {map[string][]string{"j": {"x", "x"}}, free, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, newPathFinder(testGraph(tc.edges), tc.costs).isConnector("j"))
		})
	}
}

func TestConnectorIgnoresProviderDependency(t *testing.T) {
	t.Parallel()
	graph := testGraph(map[string][]string{"j": {"x", "provider"}})
	graph.Nodes["provider"] = engine.DependencyNode{URN: "provider", Type: "pulumi:providers:aws"}
	finder := newPathFinder(graph, map[string]CostEvidence{"j": {ZeroCost: true}})
	assert.False(t, finder.isConnector("j"), "the provider is not something it wires together")
}
