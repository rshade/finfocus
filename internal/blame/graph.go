package blame

import (
	"slices"

	"github.com/rshade/finfocus/internal/engine"
)

const (
	maxHops       = 6
	connectorHops = 2
	minWiredNodes = 2
)

// structuralPath links a changed resource to an affected one. path starts at
// the changed resource.
type structuralPath struct {
	path       []string
	connectors []string
	// reverse is true when the affected resource depends on the changed one.
	reverse bool
}

func (p structuralPath) hops() int { return len(p.path) - 1 }

// pathFinder searches one stack's graph. A path follows dependency edges in one
// direction. It turns around only at a connector: a free resource that nothing
// depends on and that wires at least two others together, such as a route. A
// shared parent (a VPC) or a workload would link unrelated siblings.
type pathFinder struct {
	dependsOn  map[string][]string
	dependents map[string][]string
	connectors map[string]bool
}

func newPathFinder(graph engine.DependencyGraph, costs map[string]CostEvidence) *pathFinder {
	finder := &pathFinder{
		dependsOn:  make(map[string][]string, len(graph.Nodes)),
		dependents: make(map[string][]string, len(graph.Nodes)),
		connectors: make(map[string]bool),
	}
	for urn, node := range graph.Nodes {
		if !traversable(node) {
			continue
		}
		targets := slices.DeleteFunc(slices.Clone(node.DependsOn), func(target string) bool {
			found, known := graph.Nodes[target]
			return target == urn || !known || !traversable(found)
		})
		slices.Sort(targets)
		finder.dependsOn[urn] = slices.Compact(targets)
	}
	for urn, targets := range finder.dependsOn {
		for _, target := range targets {
			finder.dependents[target] = append(finder.dependents[target], urn)
		}
	}
	for urn := range finder.dependsOn {
		slices.Sort(finder.dependents[urn])
		if finder.wiresOthers(urn) && costs[urn].ZeroCost {
			finder.connectors[urn] = true
		}
	}
	return finder
}

// wiresOthers reports whether urn has the shape of a connector: nothing depends
// on it, and it joins at least two resources.
func (f *pathFinder) wiresOthers(urn string) bool {
	return len(f.dependents[urn]) == 0 && len(f.dependsOn[urn]) >= minWiredNodes
}

// ConnectorCandidates lists, sorted, the resources that link others if they cost
// nothing. They are the only ones whose CostEvidence Analyze reads.
func ConnectorCandidates(graph engine.DependencyGraph) []string {
	finder := newPathFinder(graph, nil)
	var candidates []string
	for urn := range finder.dependsOn {
		if finder.wiresOthers(urn) {
			candidates = append(candidates, urn)
		}
	}
	slices.Sort(candidates)
	return candidates
}

// traversable leaves out Pulumi's own nodes and components, which own no cost
// and would join every resource of a stack.
func traversable(node engine.DependencyNode) bool {
	return !node.Component && !engine.IsPulumiInternalType(node.Type)
}

func (f *pathFinder) isConnector(urn string) bool { return f.connectors[urn] }

// pathsTo returns the shortest valid path from every resource within maxHops of
// urn, keyed by the resource the path starts at.
func (f *pathFinder) pathsTo(urn string) map[string]structuralPath {
	paths := f.search(urn, f.stepsAgainstEdges)
	for start, found := range f.search(urn, f.stepsAlongEdges) {
		if known, ok := paths[start]; !ok || found.hops() < known.hops() {
			found.reverse = true
			paths[start] = found
		}
	}
	return paths
}

// pathStep moves the start of a path one resource further from the affected one.
type pathStep struct {
	to        string
	connector string
}

// stepsAgainstEdges finds the resources from which a path reaches urn along
// dependency edges: its dependents, and what a connector wires it to.
func (f *pathFinder) stepsAgainstEdges(urn string) []pathStep {
	var steps []pathStep
	for _, dependent := range f.dependents[urn] {
		steps = append(steps, pathStep{to: dependent})
		if !f.isConnector(dependent) {
			continue
		}
		for _, other := range f.dependsOn[dependent] {
			if other != urn {
				steps = append(steps, pathStep{to: other, connector: dependent})
			}
		}
	}
	return steps
}

func (f *pathFinder) stepsAlongEdges(urn string) []pathStep {
	steps := make([]pathStep, 0, len(f.dependsOn[urn]))
	for _, target := range f.dependsOn[urn] {
		steps = append(steps, pathStep{to: target})
	}
	return steps
}

// search grows paths outward from urn, shortest first. Paths of one length are
// visited in URN order, so equal paths always resolve the same way.
func (f *pathFinder) search(urn string, steps func(string) []pathStep) map[string]structuralPath {
	settled := make(map[string]structuralPath)
	frontier := make(pathFrontier, maxHops+1)
	frontier.offer(0, urn, structuralPath{path: []string{urn}})
	for hops := range frontier {
		level := frontier[hops]
		for _, at := range sortedKeys(level) {
			if _, done := settled[at]; done {
				continue
			}
			settled[at] = level[at]
			for _, step := range steps(at) {
				extended, cost := level[at].prepend(step)
				frontier.offer(hops+cost, step.to, extended)
			}
		}
	}
	delete(settled, urn)
	return settled
}

// pathFrontier holds the paths still to visit, by length.
type pathFrontier []map[string]structuralPath

// offer keeps the first path of a length to each resource, and none that is
// longer than the frontier.
func (f pathFrontier) offer(hops int, urn string, path structuralPath) {
	if hops >= len(f) {
		return
	}
	if f[hops] == nil {
		f[hops] = make(map[string]structuralPath)
	}
	if _, known := f[hops][urn]; !known {
		f[hops][urn] = path
	}
}

func (p structuralPath) prepend(step pathStep) (structuralPath, int) {
	if step.connector == "" {
		return structuralPath{path: append([]string{step.to}, p.path...), connectors: p.connectors}, 1
	}
	return structuralPath{
		path:       append([]string{step.to, step.connector}, p.path...),
		connectors: append([]string{step.connector}, p.connectors...),
	}, connectorHops
}

func sortedKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
