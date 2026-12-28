package paritytest

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/graph"
)

// Changes is how one exported graph differs from another, in the layers a
// reader of the diagram sees. Links are written "a -> b".
type Changes struct {
	// Nodes that were added or removed, link targets that are no nodes included.
	NodesAdded, NodesRemoved []string
	// Inside has what boxes hold now and did not before, Outside the reverse.
	Inside, Outside []string
	// LinksAdded and LinksRemoved are links between two nodes that had none, in
	// either direction, or have none now.
	LinksAdded, LinksRemoved []string
	// OneWay are links that went both ways and now go in the direction given,
	// TwoWay the reverse, and Turned those that point the other way now.
	OneWay, TwoWay, Turned []string
}

// Empty reports whether there is no difference.
func (c Changes) Empty() bool { return len(c.lines()) == 0 }

func (c Changes) layers() []struct {
	Name  string
	Items []string
} {
	return []struct {
		Name  string
		Items []string
	}{
		{"nodes added", c.NodesAdded},
		{"nodes removed", c.NodesRemoved},
		{"put in a box", c.Inside},
		{"taken out of a box", c.Outside},
		{"links added", c.LinksAdded},
		{"links removed", c.LinksRemoved},
		{"two-way links made one-way", c.OneWay},
		{"one-way links made two-way", c.TwoWay},
		{"links turned round", c.Turned},
	}
}

func (c Changes) lines() []string {
	var lines []string
	for _, l := range c.layers() {
		for _, item := range l.Items {
			lines = append(lines, l.Name+": "+item)
		}
	}
	return lines
}

// String lists every difference, one a line.
func (c Changes) String() string { return strings.Join(c.lines(), "\n") }

// Summary counts the differences of each layer: "2 nodes added, 1 links added".
func (c Changes) Summary() string {
	var parts []string
	for _, l := range c.layers() {
		if len(l.Items) > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", len(l.Items), l.Name))
		}
	}
	return strings.Join(parts, ", ")
}

// CompareGraphs returns the changes from one exported graph to another. boxes
// are the types whose links are their content.
func CompareGraphs(before, after *graph.Graph, boxes []string) Changes {
	var c Changes
	nodesBefore, nodesAfter := allNodes(before), allNodes(after)
	c.NodesAdded, c.NodesRemoved = missingFrom(nodesBefore, nodesAfter), missingFrom(nodesAfter, nodesBefore)
	isBox := func(node string) bool { return slices.Contains(boxes, graph.TypeOf(graph.InternalName(node))) }
	has := func(g *graph.Graph, a, b string) bool { return g.Get(a).Contains(b) }
	// each visits the links of a graph, a link listed twice once.
	each := func(g *graph.Graph, visit func(a, b, text string)) {
		seen := map[string]bool{}
		for a, links := range g.All() {
			for _, b := range links.All() {
				if text := a + " -> " + b; !seen[text] {
					seen[text] = true
					visit(a, b, text)
				}
			}
		}
	}
	each(after, func(a, b, text string) {
		forward, back := has(before, a, b), !isBox(b) && has(before, b, a)
		switch twoWay := !isBox(b) && has(after, b, a); {
		case isBox(a):
			if !forward {
				c.Inside = append(c.Inside, text)
			}
		case !forward && !back:
			c.LinksAdded = append(c.LinksAdded, text)
		case forward && back && !twoWay:
			c.OneWay = append(c.OneWay, text)
		case twoWay && forward && !back:
			c.TwoWay = append(c.TwoWay, text)
		case !twoWay && !forward:
			c.Turned = append(c.Turned, text)
		}
	})
	each(before, func(a, b, text string) {
		switch {
		case has(after, a, b):
		case isBox(a):
			c.Outside = append(c.Outside, text)
		case isBox(b) || !has(after, b, a):
			c.LinksRemoved = append(c.LinksRemoved, text)
		}
	})
	return c
}

func allNodes(g *graph.Graph) []string {
	var nodes []string
	for node, links := range g.All() {
		nodes = append(append(nodes, node), links.Slice()...)
	}
	slices.Sort(nodes)
	return slices.Compact(nodes)
}

func missingFrom(there, from []string) []string {
	return slices.DeleteFunc(slices.Clone(from), func(n string) bool { return slices.Contains(there, n) })
}

// CorrectedRun is a run of all steps on a golden case with some corrections.
type CorrectedRun struct {
	Export []byte
	Graph  *graph.Graph
	Report enrich.CorrectionReport
	Boxes  []string // the provider's box types
	State  *enrich.State
}

// RunCorrected runs all steps on an input with the given corrections, and
// otherwise as [RecordedEnv].
func RunCorrected(ctx context.Context, st *enrich.State, set enrich.Corrections) (CorrectedRun, error) {
	env, err := RecordedEnv(st)
	if err != nil {
		return CorrectedRun{}, err
	}
	env.Options.Corrections = set
	if err := pipeline.Run(ctx, st, env); err != nil {
		return CorrectedRun{}, err
	}
	run := CorrectedRun{Export: pipeline.Export(st), Report: st.CorrectionReport(), Boxes: env.Rules.Tables.GroupNodes, State: st}
	v, err := graph.DecodeJSON(run.Export)
	if err != nil {
		return run, err
	}
	run.Graph, err = graph.FromValue(v)
	return run, err
}
