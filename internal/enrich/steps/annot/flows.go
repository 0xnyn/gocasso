package annot

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
)

// DefaultFlowColor is the colour of a flow that sets none (DEFAULT_FLOW_COLOR).
const DefaultFlowColor = "#E74C3C"

// Badges says which step numbers to draw where.
type Badges struct {
	// Nodes has the numbers on each node, in order of first use.
	Nodes *graph.Map[[]int]
	// Edges has the numbers on each arrow, in order of first use.
	Edges []EdgeBadge
	// Legend has one entry per step.
	Legend []LegendEntry
}

// EdgeBadge holds the step numbers on the arrow between two nodes, as the flow
// names them; the arrow in the graph may point the other way.
type EdgeBadge struct {
	From, To string
	Steps    []int
}

// LegendEntry describes a step. The texts are as the file has them, so they may
// be of any type in an annotation file that was not checked.
type LegendEntry struct {
	Step                               int
	Flow                               string
	Description, XLabel, Detail, Color graph.Value
}

// FlowBadges is compute_flow_step_numbers: it numbers the steps of all flows in
// one sequence.
//
// Upstream quirk (KW-150): only " -> " with spaces makes an arrow. A step without a
// resource puts its number on the node "".
func FlowBadges(flows graph.Value) (b Badges, err error) {
	defer catch(&err)
	b.Nodes = &graph.Map[[]int]{}
	number := 0
	for name, flow := range dictOr(flows, "flows").All() {
		flow := dictOr(flow, "flow "+name)
		for _, step := range itemsOr(flow.Get("steps"), "steps of flow "+name) {
			number++
			step := dictOf(step, "a step of flow "+name)
			ref := strOf(getOr(step, "resource", graph.Str("")), "the resource of a step of flow "+name)
			if from, to, arrow := strings.Cut(ref, " -> "); arrow {
				b.addEdge(graph.PyStrip(from), graph.PyStrip(to), number)
			} else {
				b.Nodes.Set(ref, append(b.Nodes.Get(ref), number))
			}
			b.Legend = append(b.Legend, LegendEntry{
				Step: number, Flow: name,
				Description: getOr(flow, "description", graph.Str("")),
				XLabel:      getOr(step, "xlabel", graph.Str("")),
				Detail:      getOr(step, "detail", graph.Str("")),
				Color:       getOr(flow, "color", graph.Str(DefaultFlowColor)),
			})
		}
	}
	return b, nil
}

func (b *Badges) addEdge(from, to string, step int) {
	for i, e := range b.Edges {
		if e.From == from && e.To == to {
			b.Edges[i].Steps = append(e.Steps, step)
			return
		}
	}
	b.Edges = append(b.Edges, EdgeBadge{From: from, To: to, Steps: []int{step}})
}

// getOr is d.get(key, fallback): a key that is there with None gives None.
func getOr(d *graph.Dict, key string, fallback graph.Value) graph.Value {
	if v, ok := d.Lookup(key); ok {
		return v
	}
	return fallback
}

func quoted(s string) string { return graph.PyRepr(graph.Str(s)) }

// unknownKeys returns the repr of the sorted keys that are not allowed, or "".
func unknownKeys(d *graph.Dict, allowed ...string) string {
	extra := slices.DeleteFunc(d.Keys(), func(k string) bool { return slices.Contains(allowed, k) })
	if len(extra) == 0 {
		return ""
	}
	slices.Sort(extra)
	return graph.PyRepr(graph.NewStrList(extra...))
}

// CheckFlows is check_flows: it returns an [*InvalidError] that names the first
// problem in the shape of a flows section.
func CheckFlows(flows graph.Value) (err error) {
	defer catch(&err)
	fail := func(format string, args ...any) {
		refuse(`Invalid flows: %s. Expected {<flow name>: {"description": ..., "steps": `+
			`[{"resource": "<node>" or "<node> -> <node>", "detail": ...}]}}.`, fmt.Sprintf(format, args...))
	}
	isStr := func(d *graph.Dict, key string) bool {
		v, ok := d.Lookup(key)
		_, str := v.(graph.Str)
		return !ok || str
	}
	all, ok := flows.(*graph.Dict)
	if !ok || all.Len() == 0 {
		fail("flows must be a non-empty object keyed by flow name")
	}
	for name, v := range all.All() {
		name := quoted(name)
		flow, ok := v.(*graph.Dict)
		if !ok {
			fail("flow %s must be an object", name)
		}
		if extra := unknownKeys(flow, "description", "color", "steps"); extra != "" {
			fail("flow %s has unknown keys %s", name, extra)
		}
		for _, key := range []string{"description", "color"} {
			if !isStr(flow, key) {
				fail("%s of flow %s must be a string", key, name)
			}
		}
		steps := flow.GetList("steps")
		if steps == nil || len(steps.Items) == 0 {
			fail("flow %s needs a non-empty list of steps", name)
		}
		for i, v := range steps.Items {
			step, ok := v.(*graph.Dict)
			if !ok {
				fail("step %d of flow %s must be an object", i+1, name)
			}
			if extra := unknownKeys(step, "resource", "detail", "xlabel"); extra != "" {
				fail("step %d of flow %s has unknown keys %s", i+1, name, extra)
			}
			if resource, _ := step.GetStr("resource"); resource == "" {
				fail("step %d of flow %s needs a resource", i+1, name)
			}
			for _, key := range []string{"detail", "xlabel"} {
				if !isStr(step, key) {
					fail("%s of step %d in flow %s must be a string", key, i+1, name)
				}
			}
		}
	}
	return nil
}

// containerTypes is _container_types: the types drawn as boxes, of all
// providers.
func containerTypes() map[string]bool {
	types := map[string]bool{}
	for _, name := range rules.Names() {
		p, err := rules.Lookup(name)
		if err != nil {
			raise("%w", err)
		}
		for _, t := range p.Tables.GroupNodes {
			types[t] = true
		}
	}
	return types
}

var missingNode = regexp.MustCompile(`(\S+) is not in the graph\.$`)

// WithSuggestion adds to a text of [FlowWarnings] about a missing node the name of
// the most similar one.
func WithSuggestion(warning string, g *graph.Graph) string {
	if m := missingNode.FindStringSubmatch(warning); m != nil {
		return warning + didYouMean(m[1], g.Keys())
	}
	return warning
}

// FlowWarnings is flow_warnings: a text for each step whose badge will not be
// drawn on this graph. The flows must have passed [CheckFlows].
func FlowWarnings(flows graph.Value, g *graph.Graph) (found []string, err error) {
	defer catch(&err)
	nodes, containers := nodesOf(g), containerTypes()
	missing := func(address string) string {
		for _, n := range nodes {
			if strings.HasPrefix(n, address+"~") {
				return fmt.Sprintf("%s has numbered copies; name one, such as %s", address, n)
			}
		}
		return address + " is not in the graph"
	}
	number := 0
	for name, flow := range dictOf(flows, "flows").All() {
		for _, step := range itemsOr(dictOf(flow, "flow "+name).Get("steps"), "steps of flow "+name) {
			number++
			ref := strOf(dictOf(step, "a step of flow "+name).Get("resource"), "the resource of a step of flow "+name)
			problem := ""
			if from, to, arrow := strings.Cut(ref, " -> "); arrow {
				from, to = graph.PyStrip(from), graph.PyStrip(to)
				switch {
				case !hasNode(nodes, from):
					problem = missing(from)
				case !hasNode(nodes, to):
					problem = missing(to)
				case !g.Get(from).Contains(to) && !g.Get(to).Contains(from):
					problem = fmt.Sprintf("there is no arrow between %s and %s", from, to)
				case containers[typeOf(from)] || containers[typeOf(to)]:
					problem = "arrows to and from containers are not drawn"
				}
			} else if !hasNode(nodes, ref) {
				problem = missing(ref)
			} else if containers[typeOf(ref)] {
				problem = ref + " is a container; name a node inside it"
			}
			if problem != "" {
				found = append(found, fmt.Sprintf("Step %d of flow %s draws no badge: %s.", number, quoted(name), problem))
			}
		}
	}
	return found, nil
}
