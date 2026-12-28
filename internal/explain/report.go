package explain

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// Status says what a name or link is in the finished graph.
type Status string

// The statuses.
const (
	// InGraph is a node or link of the finished graph. Whether it is also drawn is
	// decided by package scene/build, which warns of what it leaves out.
	InGraph Status = "in the graph"
	// OnlyLinked is a name that links point at, but that is no node.
	OnlyLinked Status = "only named by links, not a node of its own"
	// Hidden is a node of a type that is not drawn.
	Hidden Status = "in the graph, but of a type that is not drawn"
	// Gone is what was there at some point.
	Gone Status = "not in the graph"
	// LeftOut is a link that never was there, but would be without a correction:
	// see [Report.WithLeftOut].
	LeftOut Status = "not in the graph: removed by a correction of TerraVision's mistakes"
)

// Event is one thing that happened, in words and with the names it is about.
type Event struct {
	Place Place
	Text  string
}

// Link is a link of the finished graph at a node.
type Link struct {
	Edge Edge
	// Since is where it was made; for one that continues others, where the first
	// of those was.
	Since   Place
	Because string
	// Both is set if the arrow has two heads.
	Both bool
}

// Explanation is the answer for one node or link. The names in it are internal
// ones; [Explanation.Text] has those of graph files.
type Explanation struct {
	// Name is the node, or "a -> b" for a link.
	Name string
	// Edge is set for a link.
	Edge   *Edge
	Status Status
	// Contains is set for a link that says that To is inside From.
	Contains bool
	// Both is set for an arrow with two heads.
	Both bool
	// Resources are the planned resources that it stands for, by address. It is
	// empty for what the steps added.
	Resources []string
	// History is what happened, in order, earlier names included.
	History []Event
	// NowAs are all names in the finished graph under which something that is
	// gone goes on, however often it was merged, redrawn or copied.
	NowAs []string
	// Inside, Holds and Arrows are the links of a node in the finished graph.
	Inside, Holds, Arrows []Link
}

// NotFoundError means that nothing had the name at any point.
type NotFoundError struct {
	Query string
	// Near are similar names, the best first, as in a graph file.
	Near []string
}

func (e *NotFoundError) Error() string {
	text := fmt.Sprintf("%s was never in the graph", e.Query)
	if len(e.Near) > 0 {
		text += "; similar: " + strings.Join(e.Near, ", ")
	}
	return text
}

// Nodes returns the nodes of the finished graph, sorted.
func (r *Report) Nodes() []string { return slices.Sorted(maps.Keys(r.links)) }

// Edges returns the links of the finished graph, sorted.
func (r *Report) Edges() []Edge {
	var out []Edge
	for _, node := range r.Nodes() {
		for _, to := range r.links[node] {
			out = append(out, Edge{node, to})
		}
	}
	return out
}

// NodeLives and EdgeLives return the record itself, the oldest first.
func (r *Report) NodeLives(node string) []Life { return slices.Clone(r.nodes[node]) }

// EdgeLives is NodeLives for a link.
func (r *Report) EdgeLives(e Edge) []Life { return slices.Clone(r.edges[e]) }

// Explain answers for a name or for a link, written "a -> b". A name is that of
// a node at any point, or a Terraform address, which stands for all copies and
// may lack the module path, or the index if all instances are meant; or that of a
// module, for all in it. Names can be those of graph files. The error is a
// [*NotFoundError] if there is none.
func (r *Report) Explain(query string) ([]Explanation, error) {
	from, to, isEdge := strings.Cut(strings.ReplaceAll(query, "→", "->"), "->")
	if !isEdge {
		names, err := r.lookup(query)
		var out []Explanation
		for _, n := range names {
			out = append(out, r.Node(n))
		}
		return out, err
	}
	starts, err := r.lookup(from)
	if err != nil {
		return nil, err
	}
	ends, err := r.lookup(to)
	if err != nil {
		return nil, err
	}
	var present, gone, leftOut []Explanation
	for _, a := range starts {
		for _, b := range ends {
			if e := (Edge{a, b}); len(r.edges[e]) > 0 {
				x := r.Link(e)
				if x.Status == Gone {
					gone = append(gone, x)
				} else {
					present = append(present, x)
				}
			} else if r.leftOut[e] {
				leftOut = append(leftOut, Explanation{Name: e.String(), Edge: &e, Status: LeftOut, Contains: r.boxes[typeOf(a)]})
			}
		}
	}
	if out := slices.Concat(present, gone, leftOut); len(out) > 0 {
		return out, nil
	}
	near := &NotFoundError{Query: query}
	for _, a := range starts {
		for _, b := range r.out[a] {
			near.Near = append(near.Near, exportedLink(Edge{a, b}.String()))
		}
		for _, b := range r.into[a] {
			near.Near = append(near.Near, exportedLink(Edge{b, a}.String()))
		}
	}
	slices.Sort(near.Near)
	near.Near = slices.Compact(near.Near)
	near.Near = near.Near[:min(len(near.Near), maxNear)]
	return nil, near
}

// WithLeftOut returns a report that also knows links that corrections keep from
// being made. The history has nothing of them, as nothing happened.
func (r *Report) WithLeftOut(links []Edge) *Report {
	more := *r
	more.leftOut = map[Edge]bool{}
	for _, e := range links {
		more.leftOut[e] = true
	}
	return &more
}

const maxNear = 5

// known returns every name that ever was, sorted.
func (r *Report) known() []string {
	all := map[string]bool{}
	for n := range r.nodes {
		all[n] = true
	}
	for n := range r.into {
		all[n] = true
	}
	return slices.Sorted(maps.Keys(all))
}

// find returns the names that a query means. The first of these that finds any
// counts: a node of the finished graph; the planned resources of [Report.expand],
// each with all its names; an earlier name; the copies of an address; the address
// in any module; and all instances of a resource.
func (r *Report) find(query string) ([]string, error) {
	if _, ok := r.links[query]; ok {
		return []string{query}, nil
	}
	// Steps can use the name of a resource without its index for a while. Such a
	// name is gone, and says nothing about the instances.
	var all []string
	planned, _ := r.expand(query)
	for _, address := range planned {
		if names, err := r.find(address); err == nil {
			all = append(all, names...)
		}
	}
	if len(all) > 0 {
		return unique(all), nil
	}
	if len(r.nodes[query]) > 0 || len(r.into[query]) > 0 {
		return []string{query}, nil
	}
	known := r.known()
	want, err := graph.ParseAddress(query)
	if err == nil {
		same := func(same func(a graph.Address) bool) []string {
			var out []string
			for _, n := range known {
				if a, err := graph.ParseAddress(n); err == nil && a.Type == want.Type && a.Name == want.Name && a.Mode == want.Mode && same(a) {
					out = append(out, n)
				}
			}
			return out
		}
		key := func(a graph.Address) bool { return a.Key.String() == want.Key.String() }
		module := func(a graph.Address) bool { return a.ModulePath() == want.ModulePath() }
		copied := func(a graph.Address) bool { return want.Copy == 0 || a.Copy == want.Copy }
		for _, test := range []func(a graph.Address) bool{
			func(a graph.Address) bool { return key(a) && module(a) && copied(a) },
			func(a graph.Address) bool { return want.Key.Kind == graph.NoKey && module(a) && copied(a) },
			func(a graph.Address) bool { return len(want.Module) == 0 && key(a) && copied(a) },
			func(a graph.Address) bool { return len(want.Module) == 0 && want.Key.Kind == graph.NoKey && copied(a) },
		} {
			found := same(test)
			if len(found) == 0 {
				continue
			}
			if present := slices.DeleteFunc(slices.Clone(found), func(n string) bool { _, ok := r.links[n]; return !ok }); len(present) > 0 {
				return present, nil // earlier names are in their history
			}
			return found, nil
		}
	}
	return nil, &NotFoundError{Query: query, Near: nearest(query, known)}
}

// unique drops repeated names and keeps the order.
func unique(names []string) []string {
	seen := map[string]bool{}
	return slices.DeleteFunc(names, func(n string) bool {
		again := seen[n]
		seen[n] = true
		return again
	})
}

// nearest returns the names most like a query.
func nearest(query string, known []string) []string {
	type scored struct {
		name     string
		distance int
	}
	var list []scored
	low := strings.ToLower(query)
	for _, n := range known {
		n = graph.PublicName(n)
		name := strings.ToLower(n)
		d := min(distance(low, name), distance(low, strings.ToLower(shortName(n))))
		if strings.Contains(name, low) {
			d = min(d, 2)
		}
		if _, last, ok := strings.Cut(shortName(n), "."); ok {
			d = min(d, distance(low, strings.ToLower(last))+1)
		}
		if d <= max(3, len(low)/3) {
			list = append(list, scored{n, d})
		}
	}
	slices.SortStableFunc(list, func(a, b scored) int { return cmp.Compare(a.distance, b.distance) })
	var out []string
	for _, s := range list[:min(len(list), maxNear)] {
		out = append(out, s.name)
	}
	return out
}

// distance is the number of bytes to insert, delete or exchange.
func distance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		left, diagonal := i+1, row[0]
		row[0] = left
		for j := range len(b) {
			cost := diagonal
			if a[i] != b[j] {
				cost++
			}
			diagonal = row[j+1]
			left = min(cost, left+1, diagonal+1)
			row[j+1] = left
		}
	}
	return row[len(b)]
}

// Node explains a name. For one that never was, the history is empty.
func (r *Report) Node(name string) Explanation {
	x := Explanation{Name: name, Status: Gone}
	links, isNode := r.links[name]
	switch {
	case isNode && r.hidden[typeOf(name)]:
		x.Status = Hidden
	case isNode:
		x.Status = InGraph
	}
	h := history{r: r, done: map[string]bool{}, resources: map[string]bool{}}
	h.node(name)
	if !isNode {
		h.after(name, map[string]bool{name: true})
	}
	x.History, x.Resources = h.sorted()
	for _, to := range links {
		if l := r.link(Edge{name, to}); r.boxes[typeOf(name)] {
			x.Holds = append(x.Holds, l)
		} else {
			x.Arrows = append(x.Arrows, l)
		}
	}
	for _, from := range slices.Sorted(slices.Values(r.into[name])) {
		if !slices.Contains(r.links[from], name) {
			continue
		}
		if x.Status == Gone {
			x.Status = OnlyLinked
		}
		switch l := r.link(Edge{from, name}); {
		case r.boxes[typeOf(from)]:
			x.Inside = append(x.Inside, l)
		case !slices.Contains(links, from) || r.boxes[typeOf(name)]:
			x.Arrows = append(x.Arrows, l)
		}
	}
	if x.Status == Gone {
		x.NowAs = r.now(name, map[string]bool{})
	}
	return x
}

// now follows a name that is gone to those of the finished graph. A node that is
// still there can have become others too: a merged load balancer stays as the
// service, and is drawn once for each subnet.
func (r *Report) now(name string, seen map[string]bool) []string {
	var out []string
	for _, next := range r.later[name] {
		if seen[next] {
			continue
		}
		seen[next] = true
		if _, ok := r.links[next]; ok {
			out = append(out, next)
		}
		out = append(out, r.now(next, seen)...)
	}
	slices.Sort(out)
	return out
}

// linkNow is now for a link.
func (r *Report) linkNow(e string, seen map[string]bool) []string {
	from, to, _ := strings.Cut(e, " -> ")
	var out []string
	for _, life := range r.edges[Edge{from, to}] {
		if life.Death == nil {
			continue
		}
		for _, next := range life.Death.Into {
			if seen[next] {
				continue
			}
			seen[next] = true
			if from, to, _ := strings.Cut(next, " -> "); slices.Contains(r.links[from], to) {
				out = append(out, next)
			} else {
				out = append(out, r.linkNow(next, seen)...)
			}
		}
	}
	slices.Sort(out)
	return out
}

// Link explains a link. For one that never was, the history is empty.
func (r *Report) Link(e Edge) Explanation {
	x := Explanation{Name: e.String(), Edge: &e, Status: Gone, Contains: r.boxes[typeOf(e.From)]}
	if slices.Contains(r.links[e.From], e.To) {
		x.Status = InGraph
		x.Both = !x.Contains && r.both(e)
	}
	h := history{r: r, done: map[string]bool{}, resources: map[string]bool{}}
	h.link(e)
	x.History, _ = h.sorted()
	if x.Status == Gone {
		x.NowAs = r.linkNow(e.String(), map[string]bool{})
	}
	return x
}

func (r *Report) both(e Edge) bool {
	return r.twoWay[e] || slices.Contains(r.links[e.To], e.From) && !r.boxes[typeOf(e.To)]
}

// link sums up a link of the finished graph: where its oldest part comes from. A
// link that was turned round twice is there twice, so what counts is its life
// before the one that it is followed from.
func (r *Report) link(e Edge) Link {
	l := Link{Edge: e, Both: !r.boxes[typeOf(e.From)] && r.both(e)}
	for at, before := e, len(r.Steps); ; {
		lives := r.edges[at]
		i := len(lives) - 1
		for i >= 0 && lives[i].Birth.Place.order >= before {
			i--
		}
		if i < 0 {
			return l
		}
		b := lives[i].Birth
		l.Since, l.Because = b.Place, b.Because
		if len(b.Follows) == 0 {
			return l
		}
		at, before = b.Follows[0], b.Place.order
	}
}

// history collects events, each once, over all earlier names.
type history struct {
	r         *Report
	done      map[string]bool
	events    []Event
	resources map[string]bool
}

func (h *history) sorted() ([]Event, []string) {
	slices.SortStableFunc(h.events, func(a, b Event) int { return cmp.Compare(a.Place.order, b.Place.order) })
	return h.events, slices.Sorted(maps.Keys(h.resources))
}

func (h *history) add(at Place, text, because string) {
	if because != "" {
		text += ": " + because
	}
	h.events = append(h.events, Event{at, text})
}

func (h *history) node(name string) {
	if h.done[name] {
		return
	}
	h.done[name] = true
	if len(h.r.nodes[name]) == 0 {
		if linked := h.r.into[name]; len(linked) > 0 {
			born := func(from string) Place { return h.r.edges[Edge{from, name}][0].Birth.Place }
			first := slices.MinFunc(linked, func(a, b string) int {
				return cmp.Or(cmp.Compare(born(a).order, born(b).order), cmp.Compare(a, b))
			})
			h.add(born(first), name+" is first named by a link from "+first, "")
		}
		return
	}
	for _, life := range h.r.nodes[name] {
		b := life.Birth
		if b.Place.Step == 0 {
			if address, _, ok := h.r.plannedAs(name); ok {
				h.resources[address] = true
			}
		}
		h.born(name, b)
		for _, j := range life.Joined {
			h.born(name, j)
		}
		if d := life.Death; d != nil && !slices.ContainsFunc(d.Into, func(n string) bool { return h.done[n] }) {
			text := name + " is removed"
			if len(d.Into) > 0 {
				text = fmt.Sprintf("%s goes on as %s", name, list(d.Into))
			}
			h.add(d.Place, text, "")
		}
	}
}

// after adds what became of a name, up to the nodes that stand for it now.
func (h *history) after(name string, seen map[string]bool) {
	told := map[string]bool{} // by node
	for _, life := range h.r.nodes[name] {
		if life.Death != nil && h.done[name] {
			for _, next := range life.Death.Into {
				told[next] = true
			}
		}
	}
	type event struct {
		at       int // order of the place
		relation Relation
	}
	first := map[event]Birth{}
	names := map[event][]string{}
	for _, next := range h.r.later[name] {
		lives := h.r.nodes[next]
		for _, life := range lives {
			for _, b := range append([]Birth{life.Birth}, life.Joined...) {
				i := slices.IndexFunc(b.From, func(o Origin) bool { return o.Name == name })
				if i < 0 || told[next] {
					continue
				}
				e := event{b.Place.order, b.From[i].Relation}
				if len(names[e]) == 0 {
					first[e] = b
				}
				names[e] = append(names[e], next)
			}
		}
	}
	for e, list := range names {
		h.became(name, slices.Compact(slices.Sorted(slices.Values(list))), e.relation, first[e])
	}
	for _, next := range h.r.later[name] {
		if !seen[next] {
			seen[next] = true
			h.after(next, seen)
		}
	}
}

// became adds the event in which later names came out of a name.
func (h *history) became(name string, later []string, relation Relation, b Birth) {
	text := fmt.Sprintf("%s goes on as %s", name, list(later))
	switch relation {
	case CopyOf:
		text = fmt.Sprintf("%s is copied as %s", name, list(later))
	case RedrawnAs:
		text = fmt.Sprintf("%s is redrawn as %s", name, list(later))
	case MergedInto, PerhapsFrom:
	}
	h.add(b.Place, text, b.Because)
}

func (h *history) born(name string, b Birth) {
	text := name + " is added"
	if len(b.From) > 0 {
		var from []string
		for _, o := range b.From {
			h.node(o.Name)
			from = append(from, o.Name)
		}
		switch b.From[0].Relation {
		case MergedInto:
			text = fmt.Sprintf("%s merged into %s", list(from), name)
		case CopyOf:
			text = fmt.Sprintf("%s is a copy of %s", name, list(from))
		case RedrawnAs:
			text = fmt.Sprintf("%s is redrawn as %s", list(from), name)
		case PerhapsFrom:
			text = fmt.Sprintf("%s takes the place of %s, as it seems", name, list(from))
		}
	}
	h.add(b.Place, text, b.Because)
}

func (h *history) link(e Edge) {
	if h.done[e.String()] {
		return
	}
	h.done[e.String()] = true
	for _, life := range h.r.edges[e] {
		b := life.Birth
		text := e.String() + " is added"
		if len(b.Follows) > 0 {
			var from []string
			for _, f := range b.Follows {
				h.link(f)
				from = append(from, f.String())
			}
			text = fmt.Sprintf("%s continues %s", e, list(from))
			if b.Turned {
				text = fmt.Sprintf("%s is turned round to %s", list(from), e)
			}
		}
		h.add(b.Place, text, b.Because)
		if d := life.Death; d != nil && len(d.Into) == 0 {
			text := e.String() + " is removed"
			if d.WithNode != "" {
				text += " with " + d.WithNode
			}
			h.add(d.Place, text, "")
		}
	}
}

func list(names []string) string {
	const limit = 8
	if len(names) > limit {
		return fmt.Sprintf("%s and %d more", strings.Join(names[:limit], ", "), len(names)-limit)
	}
	return strings.Join(names, ", ")
}

// Text is the explanation for a terminal, ending in a newline. Names are those of
// graph files; the internal one follows where it differs, the first time.
func (x Explanation) Text() string {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	line("%s", x.Name)
	status := string(x.Status)
	if x.Edge != nil && x.Status == InGraph {
		switch {
		case x.Contains:
			status = "in the graph: the first is a box, the second is in it"
		case x.Both:
			status = "in the graph: an arrow with two heads"
		default:
			status = "in the graph: an arrow"
		}
	}
	line("  Status: %s", status)
	if len(x.NowAs) > 0 {
		line("  Now: %s", list(x.NowAs))
	}
	if len(x.Resources) > 0 {
		line("  Stands for: %s", list(x.Resources))
	} else if x.Edge == nil && x.Status != Gone {
		line("  Stands for: no planned resource")
	}
	if len(x.History) > 0 {
		line("  History:")
		for _, e := range x.History {
			line("    %s", e.Place)
			line("       %s", e.Text)
		}
	}
	for _, part := range []struct {
		title string
		links []Link
	}{{"Inside", x.Inside}, {"Holds", x.Holds}, {"Arrows", x.Arrows}} {
		if len(part.links) == 0 {
			continue
		}
		line("  %s:", part.title)
		for _, l := range part.links {
			text := l.Edge.String()
			switch {
			case part.title == "Inside":
				text = l.Edge.From
			case part.title == "Holds":
				text = l.Edge.To
			case l.Both:
				text = l.Edge.From + " <-> " + l.Edge.To
			}
			why := l.Because
			if why != "" {
				why = ": " + why
			}
			line("    %s", text)
			line("       since %02d %s%s", l.Since.Step, l.Since.Name, why)
		}
	}
	return exported(b.String())
}

// At returns the nodes and links that were there after a step, sorted; 0 is the
// base graph.
func (r *Report) At(step int) ([]string, []Edge) {
	there := func(lives []Life) bool {
		return slices.ContainsFunc(lives, func(l Life) bool {
			return l.Birth.Place.Step <= step && (l.Death == nil || l.Death.Place.Step > step)
		})
	}
	var nodes []string
	for n, lives := range r.nodes {
		if there(lives) {
			nodes = append(nodes, n)
		}
	}
	var edges []Edge
	for e, lives := range r.edges {
		if there(lives) {
			edges = append(edges, e)
		}
	}
	slices.Sort(nodes)
	slices.SortFunc(edges, func(a, b Edge) int { return strings.Compare(a.String(), b.String()) })
	return nodes, edges
}
