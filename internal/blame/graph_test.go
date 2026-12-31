package blame

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/stackload"
)

// stackFixture is a recorded graph addressed by logical name. The wiring types
// cost nothing, as a plugin reports them.
type stackFixture struct {
	graph engine.DependencyGraph
	costs map[string]CostEvidence
	urns  map[string]string
}

func loadFixture(t *testing.T, name string) stackFixture {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name+".json"))
	require.NoError(t, err)
	snapshot, err := stackload.LoadState(context.Background(), stackload.Source{StateData: data})
	require.NoError(t, err)
	fixture := stackFixture{graph: snapshot.Graph(), costs: map[string]CostEvidence{}, urns: map[string]string{}}
	for urn, node := range fixture.graph.Nodes {
		fixture.urns[engine.ExtractResourceDisplayName(urn)] = urn
		for _, wiring := range []string{"route:", "routeTableAssociation:", "listener:", "targetGroupAttachment:"} {
			if strings.Contains(node.Type, "/"+wiring) {
				fixture.costs[urn] = CostEvidence{ZeroCost: true}
			}
		}
	}
	return fixture
}

func (f stackFixture) path(t *testing.T, from, to string) (structuralPath, bool) {
	t.Helper()
	require.Contains(t, f.urns, from)
	require.Contains(t, f.urns, to)
	found, ok := newPathFinder(f.graph, f.costs).pathsTo(f.urns[to])[f.urns[from]]
	return found, ok
}

func names(urns []string) string {
	short := make([]string, len(urns))
	for i, urn := range urns {
		short[i] = engine.ExtractResourceDisplayName(urn)
	}
	return strings.Join(short, " ")
}

func TestPathsOnRecordedTopologies(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		fixture, from, to, path, connectors string
		reverse                             bool
	}{
		{
			fixture: "nat_private_subnet", from: "worker-svc", to: "nat-main",
			path: "worker-svc priv-subnet priv-rta priv-rt priv-route nat-main", connectors: "priv-rta priv-route",
		},
		{
			fixture: "alb_target_group", from: "web", to: "alb",
			path: "web tga tg listener alb", connectors: "tga listener",
		},
		{fixture: "bucket_object", from: "demo-file", to: "demo-bucket", path: "demo-file demo-bucket"},
		{fixture: "bucket_object", from: "demo-bucket", to: "demo-file", path: "demo-bucket demo-file", reverse: true},
		{
			fixture: "nat_private_subnet", from: "vpc", to: "nat-main",
			path: "vpc pub-subnet nat-main", reverse: true,
		},
	} {
		t.Run(tc.from+" to "+tc.to, func(t *testing.T) {
			t.Parallel()
			found, ok := loadFixture(t, tc.fixture).path(t, tc.from, tc.to)
			require.True(t, ok)
			assert.Equal(t, tc.path, names(found.path))
			assert.Equal(t, tc.connectors, names(found.connectors))
			assert.Equal(t, tc.reverse, found.reverse)
			assert.Equal(t, len(found.path)-1, found.hops())
		})
	}
}

func TestPathsLinkNoUnrelatedResources(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ fixture, from, to string }{
		{"nat_private_subnet", "public-web", "nat-main"},
		{"nat_private_subnet", "public-db", "nat-main"},
		{"nat_private_subnet", "public-db", "public-web"},
		{"nat_private_subnet", "worker-svc", "public-web"},
		{"alb_target_group", "batch", "alb"},
		{"alb_target_group", "batch", "web"},
		{"bucket_object", "demo-file", "other-bucket"},
		{"shared_group", "demo-instance", "legacy-instance"},
		{"shared_group", "demo-instance", "demo-alb"},
		{"shared_group", "legacy-instance", "demo-alb"},
	} {
		_, ok := loadFixture(t, tc.fixture).path(t, tc.from, tc.to)
		assert.False(t, ok, "%s must not link to %s", tc.from, tc.to)
	}
}

func TestBillableLeafIsNoConnector(t *testing.T) {
	t.Parallel()
	fixture := loadFixture(t, "nat_private_subnet")
	delete(fixture.costs, fixture.urns["priv-route"])
	_, ok := fixture.path(t, "worker-svc", "nat-main")
	assert.False(t, ok, "no evidence of zero cost")
}

func testGraph(edges map[string][]string) engine.DependencyGraph {
	graph := engine.DependencyGraph{Available: true, Nodes: map[string]engine.DependencyNode{}}
	add := func(urn string) {
		if _, known := graph.Nodes[urn]; !known {
			graph.Nodes[urn] = engine.DependencyNode{URN: urn, Type: "aws:x/y:Z"}
		}
	}
	for urn, targets := range edges {
		add(urn)
		node := graph.Nodes[urn]
		node.DependsOn = targets
		graph.Nodes[urn] = node
		for _, target := range targets {
			add(target)
		}
	}
	return graph
}

func chain(length int) map[string][]string {
	edges := map[string][]string{}
	for i := range length {
		edges[fmt.Sprint("n", i)] = []string{fmt.Sprint("n", i+1)}
	}
	return edges
}

func TestPathsStopAtSixHops(t *testing.T) {
	t.Parallel()
	forward := newPathFinder(testGraph(chain(8)), nil).pathsTo("n7")
	assert.Contains(t, forward, "n1")
	assert.NotContains(t, forward, "n0")
	reverse := newPathFinder(testGraph(chain(8)), nil).pathsTo("n0")
	assert.Contains(t, reverse, "n6")
	assert.NotContains(t, reverse, "n7")

	edges := chain(5)
	edges["j"] = []string{"n5", "u"}
	free := map[string]CostEvidence{"j": {ZeroCost: true}}
	across := newPathFinder(testGraph(edges), free).pathsTo("u")
	assert.Contains(t, across, "n1", "four edges and one connector are six hops")
	assert.NotContains(t, across, "n0", "a connector counts as two hops")
}

func TestPathsAreShortestAndStable(t *testing.T) {
	t.Parallel()
	graph := testGraph(map[string][]string{
		"c": {"long1", "b", "a"}, "long1": {"long2"}, "long2": {"u"}, "a": {"u"}, "b": {"u"},
	})
	for range 20 {
		assert.Equal(t, []string{"c", "a", "u"}, newPathFinder(graph, nil).pathsTo("u")["c"].path)
	}
}

func TestPathsSkipFrameworkNodesAndEndOnCycles(t *testing.T) {
	t.Parallel()
	graph := testGraph(map[string][]string{"a": {"p"}, "p": {"u"}, "m": {"group"}, "group": {"u"}})
	provider := graph.Nodes["p"]
	provider.Type = "pulumi:providers:aws"
	graph.Nodes["p"] = provider
	component := graph.Nodes["group"]
	component.Component = true
	graph.Nodes["group"] = component
	assert.Empty(t, newPathFinder(graph, nil).pathsTo("u"))

	cyclic := testGraph(map[string][]string{"a": {"b"}, "b": {"a", "u"}, "u": {"a"}})
	paths := newPathFinder(cyclic, nil).pathsTo("u")
	assert.Len(t, paths, 2)
	assert.NotContains(t, paths, "u")
	assert.Empty(t, newPathFinder(cyclic, nil).pathsTo("missing"))
}
