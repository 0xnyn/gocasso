package explain

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// The upstream names of the steps that are run in parts or explained further.
const (
	stepRelations   = "add_relations"
	stepDataSources = "inject_data_source_nodes"
	stepAgentcore   = "inject_agentcore_project"
	stepAnnotations = "add_annotations"
	stepHandlers    = "handle_special_resources"
	stepCopies      = "create_multiple_resources"
	stepReverse     = "reverse_relations"
	stepSpecial     = "handle_special_cases"
	stepMatch       = "match_resources"
)

// StepSimplify is what [Report.Observe] is to be told of --simplified, so that
// the reasons that the state has for new links are used.
const StepSimplify = "simplify"

// Edge is a link of the graph. For a box it means that To is inside From, for
// anything else it is an arrow.
type Edge struct{ From, To string }

// String returns "a -> b".
func (e Edge) String() string { return e.From + " -> " + e.To }

// Place says where in the pipeline something happened.
type Place struct {
	// Step is the number of the step, from 1; 0 is the graph before the first.
	Step int
	// Name is the upstream name of the step, or "base graph".
	Name string
	// Part is the handler and operation within the step, or "".
	Part string

	// order numbers the comparisons, parts included.
	order int
}

// String returns "10 handle_special_resources (handler aws_subnet, ...)".
func (p Place) String() string {
	text := fmt.Sprintf("%02d %s", p.Step, p.Name)
	if p.Part != "" {
		text += " (" + p.Part + ")"
	}
	return text
}

// Relation says how a node came out of an earlier one.
type Relation string

// The relations.
const (
	MergedInto  Relation = "merged"     // several resources in one node
	CopyOf      Relation = "copied"     // a numbered copy, or one for each neighbour
	RedrawnAs   Relation = "redrawn"    // the same resource as another type
	PerhapsFrom Relation = "looks like" // no rule says so, but it took the place of the other
)

// Origin is an earlier name of a node.
type Origin struct {
	Name     string
	Relation Relation
}

// Birth is how a node or link came to be.
type Birth struct {
	Place Place
	// Because is the reason as far as it is known, or "".
	Because string
	// From are the earlier names of a node; empty if it is new.
	From []Origin
	// Follows are the earlier links that a link continues, after one of its
	// ends got another name, or it was turned round.
	Follows []Edge
	// Turned is set if Follows points the other way.
	Turned bool
}

// Death is how a node or link went away.
type Death struct {
	Place Place
	// Into are the names under which a node, or the links as which a link, goes
	// on; empty if it was dropped.
	Into []string
	// WithNode is set for a link that went with one of its ends.
	WithNode string
}

// Life is one stay of a node or link in the graph. One can be dropped and come
// back, so there can be several.
type Life struct {
	Birth Birth
	// Joined are resources that were merged into a node later on; their names are
	// in From.
	Joined []Birth
	Death  *Death // nil if it is in the finished graph
}

// StepChanges says how much a step, or a part of one, changed.
type StepChanges struct {
	Place                                           Place
	NodesAdded, NodesRemoved, LinksAdded, LinksGone int
}

// Report is the history of a graph.
type Report struct {
	// Steps lists all steps, and those parts that changed something.
	Steps []StepChanges

	nodes map[string][]Life
	edges map[Edge][]Life
	// links is the finished graph.
	links map[string][]string
	// into and out index edges by their ends, all that ever were.
	into, out map[string][]string
	// later has the names that came out of a name, each once.
	later  map[string][]string
	plan   map[string]string // node of the base graph to the plan's action
	boxes  map[string]bool   // types whose links are their content
	hidden map[string]bool
	twoWay map[Edge]bool
	// leftOut are links that are not there because of a correction.
	leftOut map[Edge]bool
}

// recorder compares the graph with what it was after the last part.
type recorder struct {
	*Report
	st     *enrich.State
	env    enrich.Env
	names  map[string]int // how often each name occurs, as a node or in a link
	merges int            // entries of consolidated_into seen
	base   map[Edge]bool  // links in Terraform's graph
}

// Trace is pipeline.Run that also records what happens. The state is changed in
// the same way and is finished afterwards. After an error the report has what
// happened until then.
//
// It keeps one copy of the graph besides the record, not one for each step.
func Trace(ctx context.Context, st *enrich.State, env enrich.Env) (*Report, error) {
	return TraceFrom(ctx, st, env, 0)
}

// TraceFrom is Trace for a state on which the first steps, as many as done, ran
// already. What is in it then counts as the base graph.
func TraceFrom(ctx context.Context, st *enrich.State, env enrich.Env, done int) (*Report, error) {
	r := newRecorder(st, env)
	r.record(Place{Name: "base graph"}, true)
	for _, step := range pipeline.Steps()[done:] {
		if err := r.run(ctx, step); err != nil {
			return r.Report, err
		}
	}
	pipeline.Finish(st)
	r.finish()
	return r.Report, nil
}

// Static is the report for a graph file, which no step changes: everything in
// it was written there.
func Static(st *enrich.State, env enrich.Env) *Report {
	r := newRecorder(st, env)
	r.record(Place{Name: "graph file"}, true)
	r.finish()
	return r.Report
}

func newRecorder(st *enrich.State, env enrich.Env) *recorder {
	r := &recorder{
		Report: &Report{
			nodes: map[string][]Life{}, edges: map[Edge][]Life{}, links: map[string][]string{},
			into: map[string][]string{}, out: map[string][]string{}, later: map[string][]string{},
			plan: planned(st), boxes: map[string]bool{}, hidden: map[string]bool{}, twoWay: map[Edge]bool{},
		},
		st: st, env: env, names: map[string]int{}, base: terraformLinks(st.TFGraph),
	}
	for _, t := range env.Rules.Tables.GroupNodes {
		r.boxes[t] = true
	}
	return r
}

// Observe records a change that was made to the finished graph outside of the
// steps, such as that of --simplified. The state must be the one that was
// traced, or have a graph that comes from it.
func (r *Report) Observe(name string, st *enrich.State, env enrich.Env) {
	rec := newRecorder(st, env)
	rec.plan, rec.nodes, rec.edges, rec.links = r.plan, r.nodes, r.edges, r.links
	rec.into, rec.out, rec.later, rec.Steps = r.into, r.out, r.later, r.Steps
	for node, links := range r.links {
		rec.names[node]++
		for _, l := range links {
			rec.names[l]++
		}
	}
	rec.merges = st.ConsolidatedInto.Len()
	rec.record(Place{Step: len(pipeline.Steps()) + 1, Name: name}, true)
	rec.finish()
	*r = *rec.Report
}

func (r *recorder) finish() {
	for _, t := range r.st.HiddenTypes() {
		r.hidden[t] = true
	}
	if r.st.BidirectionalEdges == nil {
		return
	}
	for _, pair := range r.st.BidirectionalEdges.Items() {
		set, ok := pair.(*graph.Set)
		if !ok || set.Len() != 2 {
			continue
		}
		a, b := graph.PyStr(set.Items()[0]), graph.PyStr(set.Items()[1])
		r.twoWay[Edge{a, b}], r.twoWay[Edge{b, a}] = true, true
	}
}

// run runs one step, in parts where that is the same as in one go.
func (r *recorder) run(ctx context.Context, step enrich.StepInfo) error {
	at := Place{Step: step.Number, Name: step.Name}
	switch step.Name {
	case stepHandlers:
		// The step runs the entries that match a type in the node list, in
		// order, and nothing in it changes that list.
		for i := range r.env.Rules.Handlers {
			for _, p := range parts(&r.env.Rules.Handlers[i]) {
				rules := *r.env.Rules
				rules.Handlers = []model.HandlerConfig{p.config}
				env := r.env
				env.Rules = &rules
				if err := step.Apply(ctx, r.st, env); err != nil {
					return err
				}
				at.Part = p.name
				r.record(at, false)
			}
		}
		at.Part = ""
	case stepAnnotations:
		// The step applies the automatic annotations to all nodes first.
		users := r.st.Annotations
		r.st.Annotations = nil
		err := step.Apply(ctx, r.st, r.env)
		r.st.Annotations = users
		if err != nil {
			return err
		}
		at.Part = partAutomatic
		r.record(at, false)
		if users.Len() > 0 {
			rules := *r.env.Rules
			rules.Tables.AutoAnnotations = nil
			env := r.env
			env.Rules = &rules
			if err := step.Apply(ctx, r.st, env); err != nil {
				return err
			}
			at.Part = partUser
			r.record(at, false)
		}
		at.Part = ""
	default:
		if err := step.Apply(ctx, r.st, r.env); err != nil {
			return err
		}
	}
	r.record(at, true)
	return nil
}

const (
	partAutomatic = "automatic annotations"
	partUser      = "your annotations"
)

type part struct {
	name   string
	config model.HandlerConfig
}

// parts splits a handler entry into its operations and its function, in the
// order in which they run.
func parts(h *model.HandlerConfig) []part {
	var out []part
	for i, t := range h.Transformations {
		c := model.HandlerConfig{Pattern: h.Pattern, Transformations: h.Transformations[i : i+1]}
		out = append(out, part{fmt.Sprintf("handler %s, operation %s", h.Pattern, t.Operation), c})
	}
	if h.Function == "" {
		return out
	}
	fn := part{fmt.Sprintf("handler %s, function %s", h.Pattern, h.Function), model.HandlerConfig{Pattern: h.Pattern, Function: h.Function}}
	if h.Order == model.OrderBefore {
		return append([]part{fn}, out...)
	}
	return append(out, fn)
}

// record compares the graph with the last one and notes the differences. A part
// without any is only listed if always is set.
func (r *recorder) record(at Place, always bool) {
	d := r.compare()
	if d.empty() && !always {
		return
	}
	origins := r.origins(d)
	at.order = len(r.Steps)
	c := StepChanges{Place: at}

	into := map[string][]string{} // earlier name to later ones
	for _, name := range slices.Sorted(maps.Keys(origins)) {
		for _, o := range origins[name] {
			into[o.Name] = append(into[o.Name], name)
			if !slices.Contains(r.later[o.Name], name) {
				r.later[o.Name] = append(r.later[o.Name], name)
			}
		}
	}
	for _, node := range d.nodesGone {
		c.NodesRemoved++
		end(r.nodes, node, Death{Place: at, Into: into[node]})
	}
	for _, node := range d.nodesNew {
		c.NodesAdded++
		b := Birth{Place: at, From: origins[node]}
		b.Because = r.whyNode(at, node, b.From)
		r.nodes[node] = append(r.nodes[node], Life{Birth: b})
	}
	for _, node := range slices.Sorted(maps.Keys(d.merged)) {
		if l := r.nodes[node]; len(l) > 0 && l[len(l)-1].Death == nil && !slices.Contains(d.nodesNew, node) {
			b := Birth{Place: at, From: origins[node]}
			b.Because = r.whyNode(at, node, b.From)
			l[len(l)-1].Joined = append(l[len(l)-1].Joined, b)
		}
	}
	continued := map[Edge][]string{}
	turned := map[Edge]bool{}
	for _, e := range d.linksGone {
		turned[e] = true
	}
	births := make([]Birth, len(d.linksNew))
	for i, e := range d.linksNew {
		b := Birth{Place: at, Follows: r.follows(e, origins)}
		if back := (Edge{e.To, e.From}); len(b.Follows) == 0 && turned[back] {
			b.Follows, b.Turned = []Edge{back}, true
		}
		for _, f := range b.Follows {
			continued[f] = append(continued[f], e.String())
		}
		b.Because = r.whyEdge(at, e, b)
		births[i] = b
	}
	goneNodes := map[string]bool{}
	for _, n := range d.nodesGone {
		goneNodes[n] = true
	}
	for _, e := range d.linksGone {
		c.LinksGone++
		death := Death{Place: at, Into: continued[e]}
		for _, n := range []string{e.From, e.To} {
			if len(death.Into) == 0 && death.WithNode == "" && goneNodes[n] {
				death.WithNode = n
			}
		}
		end(r.edges, e, death)
	}
	for i, e := range d.linksNew {
		c.LinksAdded++
		if len(r.edges[e]) == 0 {
			r.out[e.From] = append(r.out[e.From], e.To)
			r.into[e.To] = append(r.into[e.To], e.From)
		}
		r.edges[e] = append(r.edges[e], Life{Birth: births[i]})
	}
	r.advance(d)
	r.Steps = append(r.Steps, c)
}

// end closes the last life of a node or link.
func end[K comparable](lives map[K][]Life, key K, d Death) {
	if l := lives[key]; len(l) > 0 && l[len(l)-1].Death == nil {
		l[len(l)-1].Death = &d
	}
}

// difference is what changed between two graphs. Lists are in the order of the
// graph, or sorted.
type difference struct {
	nodesNew, nodesGone []string
	linksNew, linksGone []Edge
	// namesNew occur now and did not before, as a node or in a link; the nodes
	// that are new are among them even if links had the name already.
	namesNew []string
	// merged are the new entries of consolidated_into, by the merged node.
	merged map[string][]string
	// changed has the new links of all nodes whose links differ.
	changed map[string][]string
}

func (d difference) empty() bool {
	return len(d.nodesNew)+len(d.nodesGone)+len(d.linksNew)+len(d.linksGone) == 0
}

func (r *recorder) compare() difference {
	d := difference{merged: map[string][]string{}, changed: map[string][]string{}}
	seen := map[string]bool{}
	name := func(n string, isNode bool) {
		if (r.names[n] == 0 || isNode) && !seen[n] {
			seen[n] = true
			d.namesNew = append(d.namesNew, n)
		}
	}
	for node, now := range r.st.Graph.All() {
		before, was := r.links[node]
		if !was {
			d.nodesNew = append(d.nodesNew, node)
			name(node, true)
		}
		if was && sameLinks(before, now) {
			continue
		}
		links := now.Slice()
		slices.Sort(links) // the order says nothing, and each link counts once
		links = slices.Compact(links)
		if was && slices.Equal(before, links) {
			continue
		}
		d.changed[node] = links
		for _, to := range links {
			if _, ok := slices.BinarySearch(before, to); !ok {
				d.linksNew = append(d.linksNew, Edge{node, to})
				name(to, false)
			}
		}
		for _, to := range before {
			if _, ok := slices.BinarySearch(links, to); !ok {
				d.linksGone = append(d.linksGone, Edge{node, to})
			}
		}
	}
	for node, links := range r.links {
		if !r.st.Graph.Has(node) {
			d.nodesGone = append(d.nodesGone, node)
			for _, to := range links {
				d.linksGone = append(d.linksGone, Edge{node, to})
			}
		}
	}
	slices.Sort(d.nodesGone)
	slices.SortFunc(d.linksGone, func(a, b Edge) int { return strings.Compare(a.String(), b.String()) })
	if n := r.st.ConsolidatedInto.Len(); n != r.merges {
		for from, v := range r.st.ConsolidatedInto.All() {
			if to, ok := v.(graph.Str); ok && r.names[from] > 0 {
				d.merged[string(to)] = append(d.merged[string(to)], from)
			}
		}
	}
	return d
}

// sameLinks is a quick test that needs no copy: before is sorted, now may not
// be, and then the answer is false.
func sameLinks(before []string, now *graph.Names) bool {
	if now.Len() != len(before) {
		return false
	}
	for i, n := range before {
		if now.At(i) != n {
			return false
		}
	}
	return true
}

// advance makes the current graph the last one.
func (r *recorder) advance(d difference) {
	count := func(node string, by int) {
		for _, n := range append([]string{node}, r.links[node]...) {
			if r.names[n] += by; r.names[n] <= 0 {
				delete(r.names, n)
			}
		}
	}
	for _, node := range d.nodesGone {
		count(node, -1)
		delete(r.links, node)
	}
	for node, links := range d.changed {
		if _, was := r.links[node]; was {
			count(node, -1)
		}
		r.links[node] = links
		count(node, 1)
	}
	for _, node := range d.nodesNew {
		if _, done := d.changed[node]; !done {
			r.links[node] = nil
			count(node, 1)
		}
	}
	r.merges = r.st.ConsolidatedInto.Len()
}
