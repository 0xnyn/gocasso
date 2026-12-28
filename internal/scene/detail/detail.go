package detail

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/shaping"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/scene/label"
)

// Level is how much of a graph a diagram shows.
type Level string

// The levels.
const (
	// Full is everything.
	Full Level = "full"
	// Standard is the reference's --simplified: networks, IAM detail and copies
	// of one resource are left out. See [shaping.Simplify].
	Standard Level = "standard"
	// Services starts from Standard. In each top-level container, and among what
	// is in none, there is one icon for each resource type, with the number of
	// resources. See [View].
	Services Level = "services"
)

// Levels returns all levels, the most detailed first.
func Levels() []Level { return []Level{Full, Standard, Services} }

// Parse returns the level of a name; "" is Full.
func Parse(name string) (Level, error) {
	if name == "" {
		return Full, nil
	}
	var names []string
	for _, l := range Levels() {
		if string(l) == name {
			return l, nil
		}
		names = append(names, string(l))
	}
	return "", fmt.Errorf("unknown level of detail %q; there are %s", name, strings.Join(names, ", "))
}

// View returns a finished state with as much as a level shows, ready to be
// drawn. The state given is not changed; for Full it is what comes back.
//
// Services is defined on the graph that Standard leaves:
//
//   - A top-level container is a box that is in no other box. The boxes in it are
//     taken away, and what they hold is directly in it. A resource that is in
//     several belongs to the first.
//   - Resources of one type in one container become one node. It is labelled
//     "<service> ×<number>"; a resource with count, and one that is drawn more
//     than once, counts once, as in the counts of Standard. A type with a single
//     resource keeps its node and label.
//   - An arrow leads from one node to another if one led from anything in the
//     first to anything in the second. Arrows within a node, labels on arrows and
//     flow steps, which are about single resources, are left out.
//   - What is outside the cloud, such as users and the internet, stays as it is,
//     and so do peerings, which are lines.
func View(st *enrich.State, env enrich.Env, level Level) (*enrich.State, error) {
	switch level {
	case Full:
		return st, nil
	case Standard, Services:
	default:
		_, err := Parse(string(level))
		return nil, err
	}
	out := st.Clone()
	if err := shaping.Simplify(out, env); err != nil {
		return nil, fmt.Errorf("leave out detail: %w", err)
	}
	if level == Standard {
		return out, nil
	}
	return out, services(out, env)
}

// place is a type of resource in a container; "" is the cloud itself.
type place struct{ box, kind string }

type merger struct {
	g     *graph.Graph
	boxes map[string]bool
	outer map[string]bool // types that stay as they are
	// top is the outermost box around a node or box, home the place of a node.
	top   map[string]string
	home  map[string]place
	parts map[place][]string
	order []place
	// name is the node that stands for a place.
	name map[place]string
}

func services(st *enrich.State, env enrich.Env) error {
	m := &merger{
		g: st.Graph, boxes: set(env.Rules.Tables.GroupNodes), outer: set(env.Rules.Tables.OuterNodes),
		top: map[string]string{}, home: map[string]place{}, parts: map[place][]string{}, name: map[place]string{},
	}
	for _, l := range env.Rules.Tables.GroupLinks {
		m.outer[l.ResourceType] = true
	}
	m.sort()
	m.names()
	next := graph.NewGraph()
	link := func(from string, targets []string) {
		links := next.SetDefault(from, graph.NewNames())
		for _, t := range targets {
			if to := m.stands(t); to != from {
				links.AppendNew(to)
			}
		}
	}
	for node, links := range m.g.All() {
		switch {
		case !m.isBox(node):
			link(m.stands(node), links.Slice())
		case m.top[node] == node:
			// What is in it, directly or not, in the order of the places.
			var members []string
			for _, p := range m.order {
				if p.box == node {
					members = append(members, m.name[p])
				}
			}
			next.SetLinks(node, members...)
		}
	}
	st.Graph = next
	if st.BidirectionalEdges != nil {
		st.BidirectionalEdges = graph.MutualPairs(next)
	}
	return m.label(st, env)
}

func set(names []string) map[string]bool {
	out := map[string]bool{}
	for _, n := range names {
		out[n] = true
	}
	return out
}

func (m *merger) isBox(node string) bool { return m.boxes[graph.TypeOf(node)] }

// sort finds the place of every node.
func (m *merger) sort() {
	inner := map[string]bool{}
	for node, links := range m.g.All() {
		if m.isBox(node) {
			for _, l := range links.All() {
				if m.isBox(l) && l != node {
					inner[l] = true
				}
			}
		}
	}
	var nodes []string // all, also those that are only linked to
	for node, links := range m.g.All() {
		nodes = append(append(nodes, node), links.Slice()...)
	}
	visit := func(root string) {
		if m.top[root] != "" {
			return
		}
		for queue := []string{root}; len(queue) > 0; queue = queue[1:] {
			box := queue[0]
			if m.top[box] != "" {
				continue
			}
			m.top[box] = root
			for _, l := range m.g.Get(box).All() {
				if m.isBox(l) {
					queue = append(queue, l)
				} else {
					m.put(l, root)
				}
			}
		}
	}
	// Boxes that are only in each other have no outermost one; then the first is.
	for _, round := range []bool{false, true} {
		for _, node := range nodes {
			if m.isBox(node) && inner[node] == round {
				visit(node)
			}
		}
	}
	for _, node := range nodes {
		if !m.isBox(node) {
			m.put(node, "")
		}
	}
}

func (m *merger) put(node, box string) {
	if _, ok := m.home[node]; ok || m.outer[graph.TypeOf(node)] {
		return
	}
	p := place{box, graph.TypeOf(node)}
	m.home[node] = p
	if m.parts[p] == nil {
		m.order = append(m.order, p)
	}
	m.parts[p] = append(m.parts[p], node)
}

// names gives each place its node: the only one there, or a new one whose name
// has the type and the container.
func (m *merger) names() {
	used := map[string]bool{}
	for node, links := range m.g.All() {
		used[node] = true
		for _, l := range links.All() {
			used[l] = true
		}
	}
	for _, p := range m.order {
		if len(m.parts[p]) == 1 {
			m.name[p] = m.parts[p][0]
			continue
		}
		name := p.kind + ".services"
		if p.box != "" {
			name = p.kind + ".in_" + plain(p.box[strings.LastIndex(p.box, ".")+1:])
		}
		unique := name
		for n := 2; used[unique]; n++ {
			unique = fmt.Sprintf("%s_%d", name, n)
		}
		used[unique] = true
		m.name[p] = unique
	}
}

// plain replaces what is not a letter or digit.
func plain(s string) string {
	return strings.Trim(strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return r
		}
		return '_'
	}, s), "_")
}

// stands returns what a node or box became.
func (m *merger) stands(node string) string {
	if m.isBox(node) {
		return m.top[node]
	}
	if p, ok := m.home[node]; ok {
		return m.name[p]
	}
	return node // outside the cloud
}

// label writes the counts, as [shaping.Simplify] does: as labels in the
// annotations. That a node stands only for made-up resources is kept.
func (m *merger) label(st *enrich.State, env enrich.Env) error {
	if st.Annotations == nil {
		st.Annotations = &graph.Dict{}
	}
	if st.Meta == nil {
		st.Meta = &graph.Dict{}
	}
	labels, err := label.New(st, rules.Common(), env.Rules, label.Options{})
	if err != nil {
		return err
	}
	st.Annotations.Delete("flows")
	st.Annotations.Delete("connect")
	updates, ok := st.Annotations.SetDefault("update", &graph.Dict{}).(*graph.Dict)
	if !ok {
		return fmt.Errorf("annotations: update is not a mapping")
	}
	for _, node := range st.Graph.Keys() {
		if meta := st.NodeMeta(node); meta != nil {
			meta.Delete("edge_labels")
		}
	}
	for _, p := range m.order {
		parts := m.parts[p]
		if len(parts) == 1 {
			continue
		}
		inferred := !slices.ContainsFunc(parts, func(n string) bool { return !graph.Truthy(st.NodeMeta(n).Get(enrich.InferredKey)) })
		count := 0
		for _, n := range parts {
			count += resources(st, n)
		}
		meta := &graph.Dict{}
		if inferred {
			meta.Set(enrich.InferredKey, graph.Bool(true))
		}
		st.Meta.Set(m.name[p], meta)
		text := fmt.Sprintf("%s ×%d", labels.Pretty(p.kind+".x", false, false), count)
		updates.Set(m.name[p], dict("label", text))
	}
	return nil
}

func dict(key, text string) *graph.Dict {
	d := &graph.Dict{}
	d.Set(key, graph.Str(text))
	return d
}

// resources is the number of resources that a node of the standard view stands
// for: what its label says if that has a count, else one.
func resources(st *enrich.State, node string) int {
	text, _ := st.Annotations.GetDict("update").GetDict(node).GetStr("label")
	if _, after, ok := strings.Cut(text, "×"); ok && strings.HasSuffix(node, ".summary") {
		n := 0
		if _, err := fmt.Sscanf(after, "%d", &n); err == nil && n > 0 {
			return n
		}
	}
	return 1
}
