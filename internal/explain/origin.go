package explain

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// origins finds out which earlier names the new names stand for. The steps do
// not say, so it goes by their side tables and by how they make names; only a
// PerhapsFrom is a guess.
func (r *recorder) origins(d difference) map[string][]Origin {
	out := map[string][]Origin{}
	if len(r.names) == 0 {
		return out // the first graph
	}
	add := func(name, from string, how Relation) {
		if name != from && !slices.ContainsFunc(out[name], func(o Origin) bool { return o.Name == from }) {
			out[name] = append(out[name], Origin{from, how})
		}
	}
	for to, list := range d.merged {
		for _, from := range list {
			add(to, from, MergedInto)
		}
	}
	isNew := map[string]bool{}
	for _, n := range d.namesNew {
		isNew[n] = true
	}
	var byLabel map[string][]string // earlier names
	for _, name := range d.namesNew {
		if len(out[name]) > 0 {
			continue
		}
		if base, ok := withoutCopy(name); ok {
			if from := r.original(base); from != "" {
				add(name, from, CopyOf)
				continue
			}
		}
		variants := r.redrawnFrom(typeOf(name))
		if len(variants) == 0 {
			continue
		}
		if byLabel == nil {
			byLabel = map[string][]string{}
			for n := range r.names {
				byLabel[label(n)] = append(byLabel[label(n)], n)
			}
		}
		var from, left []string
		for _, n := range byLabel[label(name)] {
			if !slices.ContainsFunc(variants, func(v model.NodeVariant) bool { return redraws(v, typeOf(n)) }) {
				continue
			}
			from = append(from, n)
			if _, found := slices.BinarySearch(d.nodesGone, n); found {
				left = append(left, n)
			}
		}
		if len(left) > 0 { // the others were not touched
			from = left
		}
		for _, n := range from {
			add(name, n, RedrawnAs)
		}
	}
	// A copy may be made and redrawn, or numbered and named after a neighbour,
	// in one go; then what it is a copy of is as new as itself.
	var rest []string
	for _, name := range d.namesNew {
		if len(out[name]) > 0 {
			continue
		}
		if base, ok := withoutCopy(name); ok && isNew[base] && len(out[base]) > 0 {
			for _, o := range out[base] {
				add(name, o.Name, o.Relation)
			}
			continue
		}
		rest = append(rest, name)
	}
	numbered(rest, d, add)
	r.guards(rest, add)
	r.guess(rest, out, d, add)
	for name := range out {
		slices.SortFunc(out[name], func(a, b Origin) int { return cmp.Compare(a.Name, b.Name) })
	}
	return out
}

// original finds what a copy without its number was made of: x~2 of x, or of x~1
// where copies are made of each other.
func (r *recorder) original(base string) string {
	for _, n := range []string{base, base + "~1"} {
		if r.names[n] > 0 {
			return n
		}
	}
	return ""
}

// numbered finds the copies that take the place of a node and are named after it
// with _1, _2 and so on, as an EKS cluster in auto mode gets one in each subnet.
func numbered(names []string, d difference, add func(name, from string, how Relation)) {
	for _, name := range names {
		i := strings.LastIndexByte(name, '_')
		if i < 0 || i == len(name)-1 || strings.Trim(name[i+1:], "0123456789") != "" {
			continue
		}
		if _, gone := slices.BinarySearch(d.nodesGone, name[:i]); gone {
			add(name, name[:i], CopyOf)
		}
	}
}

// guards finds the security groups that new ones are copies of: a group gets
// one for each resource it protects, named <group>_<resource>.
func (r *recorder) guards(names []string, add func(name, from string, how Relation)) {
	for _, name := range names {
		if !strings.Contains(typeOf(name), "security_group") {
			continue
		}
		base, _ := withoutCopy(name)
		for i := len(base) - 1; i > 0; i-- {
			if base[i] == '_' && r.names[base[:i]] > 0 {
				add(name, base[:i], CopyOf)
				break
			}
		}
	}
}

// guess pairs a node that went with one that came: the only two of their type,
// or, whatever the type, the only two with the same links.
func (r *recorder) guess(names []string, known map[string][]Origin, d difference, add func(name, from string, how Relation)) {
	taken := map[string]bool{}
	for _, list := range known {
		for _, o := range list {
			taken[o.Name] = true
		}
	}
	byType, byLinks := map[string][]string{}, map[string][]string{}
	for _, node := range d.nodesGone {
		if taken[node] {
			continue
		}
		byType[typeOf(node)] = append(byType[typeOf(node)], node)
		if len(r.links[node]) > 0 {
			key := strings.Join(r.links[node], "\n")
			byLinks[key] = append(byLinks[key], node)
		}
	}
	if len(byType) == 0 {
		return
	}
	newOfType, newWithLinks := map[string]int{}, map[string]int{}
	links := func(name string) string { return strings.Join(d.changed[name], "\n") }
	for _, name := range names {
		if r.st.Graph.Has(name) {
			newOfType[typeOf(name)]++
			newWithLinks[links(name)]++
		}
	}
	for _, name := range names {
		if len(known[name]) > 0 || !r.st.Graph.Has(name) {
			continue
		}
		if gone := byType[typeOf(name)]; len(gone) == 1 && newOfType[typeOf(name)] == 1 {
			add(name, gone[0], PerhapsFrom)
		} else if gone := byLinks[links(name)]; len(gone) == 1 && newWithLinks[links(name)] == 1 {
			add(name, gone[0], PerhapsFrom)
		}
	}
}

// follows finds the links that a new link continues: those between earlier
// names of its ends.
func (r *recorder) follows(e Edge, origins map[string][]Origin) []Edge {
	if len(origins[e.From])+len(origins[e.To]) == 0 {
		return nil
	}
	to := map[string]bool{e.To: true}
	for _, o := range origins[e.To] {
		to[o.Name] = true
	}
	var out []Edge
	for _, from := range append([]Origin{{Name: e.From}}, origins[e.From]...) {
		for _, t := range r.links[from.Name] {
			if old := (Edge{from.Name, t}); to[t] && old != e {
				out = append(out, old)
			}
		}
	}
	return out
}

// redrawnFrom returns the rules that redraw nodes as a type.
func (r *recorder) redrawnFrom(typ string) []model.NodeVariant {
	var rules []model.NodeVariant
	for _, v := range r.env.Rules.Tables.NodeVariants {
		if slices.ContainsFunc(v.Choices, func(c model.VariantChoice) bool { return c.Type == typ }) {
			rules = append(rules, v)
		}
	}
	return rules
}

// redraws reports whether a rule applies to a type: one that goes by a single
// attribute to just its own, others to all types that start with it.
func redraws(v model.NodeVariant, typ string) bool {
	return v.Type == typ || v.Attribute == "" && strings.HasPrefix(typ, v.Type)
}

// label is what a node keeps of its name when it is redrawn: the resource's
// label and key, the latter only up to its first dot.
func label(name string) string {
	name, _ = withoutCopy(name)
	parts := strings.SplitN(graph.NoModuleName(name), ".", 3)
	if len(parts) < 2 {
		return ""
	}
	return parts[1]
}

// withoutCopy cuts the number off a copy's name and reports whether it had one.
func withoutCopy(name string) (string, bool) {
	i := strings.LastIndexByte(name, '~')
	if i < 0 || i == len(name)-1 || strings.Trim(name[i+1:], "0123456789") != "" {
		return name, false
	}
	return name[:i], true
}

func typeOf(name string) string { return graph.TypeOf(name) }

// shortName is type.name with the resource's own key, without module path and
// copy number.
func shortName(name string) string {
	name, _ = withoutCopy(name)
	if a, err := graph.ParseAddress(name); err == nil {
		return a.Type + "." + a.Name + a.Key.String()
	}
	return name
}

// planned returns the plan's action for each address.
func planned(st *enrich.State) map[string]string {
	out := map[string]string{}
	list := st.Plan.GetList("resource_changes")
	if list == nil {
		list = st.PlannedResources
	}
	if list == nil {
		return out
	}
	for _, v := range list.Items {
		rc, ok := v.(*graph.Dict)
		if !ok {
			continue
		}
		address, _ := rc.GetStr("address")
		var words []string
		if actions := rc.GetDict("change").GetList("actions"); actions != nil {
			for _, a := range actions.Items {
				words = append(words, graph.PyStr(a))
			}
		}
		out[address] = strings.Join(words, ", then ")
	}
	return out
}

// plannedAs returns the address and action of the planned resource that a node
// of the base graph is named after.
func (r *Report) plannedAs(node string) (address, action string, ok bool) {
	address = node
	if a, err := graph.ParseAddress(node); err == nil {
		a.Copy, a.Echo = 0, graph.InstanceKey{}
		address = a.String()
	}
	action, ok = r.plan[address]
	return address, action, ok
}

// terraformLinks returns the pairs in Terraform's graph as (needed, needing),
// under names without instance keys.
func terraformLinks(g *graph.Dict) map[Edge]bool {
	out := map[Edge]bool{}
	objects, edges := g.GetList("objects"), g.GetList("edges")
	if objects == nil || edges == nil {
		return out
	}
	names := map[graph.Value]string{}
	for _, v := range objects.Items {
		o, _ := v.(*graph.Dict)
		name, _ := o.GetStr("name")
		if !strings.HasPrefix(name, "module.") {
			name, _ = o.GetStr("label")
		}
		names[o.Get("_gvid")] = name
	}
	for _, v := range edges.Items {
		e, _ := v.(*graph.Dict)
		out[Edge{names[e.Get("head")], names[e.Get("tail")]}] = true
	}
	return out
}

func (r *recorder) whyNode(at Place, node string, from []Origin) string {
	switch {
	case at.Name == "graph file":
		return "written in the graph file"
	case at.Step == 0:
		if address, action, ok := r.plannedAs(node); ok {
			return fmt.Sprintf("the resource %s in the plan (%s)", address, action)
		}
		return "added to the base graph by a link to it"
	}
	if len(from) > 0 {
		switch from[0].Relation {
		case MergedInto:
			if c := r.family(from[0].Name); c != nil {
				return fmt.Sprintf("types that start with %s are drawn as one node", c.Prefix)
			}
		case RedrawnAs:
			return fmt.Sprintf("by its attributes, the %s is the variant %s", typeOf(from[0].Name), typeOf(node))
		case CopyOf, PerhapsFrom:
		}
	}
	switch {
	case at.Name == stepAnnotations && at.Part == partAutomatic:
		if rule, by := r.automatic(node, ""); rule != nil {
			return fmt.Sprintf("added for each %s, such as %s", rule.Prefix, by)
		}
	case at.Name == stepAnnotations:
		return "your annotation file adds it"
	case at.Name == stepDataSources:
		return "a data source, or a network that one looks up"
	case at.Name == stepAgentcore:
		return "from the agentcore.json next to the code"
	case at.Name == stepCopies && len(from) > 0:
		return "one copy for each instance, by count, for_each or the size of a group"
	case at.Name == stepHandlers:
		return r.handler(at)
	case at.Name == stepReverse:
		return "a link that was turned round starts at it"
	case at.Name == stepMatch:
		return whyMatch
	}
	return ""
}

const whyMatch = "the provider's last step, which puts copies in the subnet or zone of their own"

// family returns the rule that merges a type.
func (r *recorder) family(name string) *model.ConsolidatedNode {
	list := r.env.Rules.Tables.ConsolidatedNodes
	i := slices.IndexFunc(list, func(c model.ConsolidatedNode) bool { return strings.HasPrefix(typeOf(name), c.Prefix) })
	if i < 0 {
		return nil
	}
	return &list[i]
}

// automatic finds the automatic annotation that adds a node, or a link between
// it and other, and a node that calls for it.
func (r *recorder) automatic(node, other string) (*model.AutoAnnotation, string) {
	calls := func(rule *model.AutoAnnotation, by string) bool {
		return strings.HasPrefix(graph.NoModuleName(by), rule.Prefix) && slices.ContainsFunc(rule.Link, func(l string) bool {
			typ, isPattern := strings.CutSuffix(l, ".*")
			return l == node || isPattern && strings.Contains(node, strings.TrimSuffix(typ, "."))
		})
	}
	rules := r.env.Rules.Tables.AutoAnnotations
	for i := range rules {
		if other != "" {
			if calls(&rules[i], other) {
				return &rules[i], other
			}
			continue
		}
		for by := range r.st.Graph.All() {
			if calls(&rules[i], by) {
				return &rules[i], by
			}
		}
	}
	return nil, ""
}

// handler returns what the rule tables say about the handler of a part.
func (r *recorder) handler(at Place) string {
	for i := range r.env.Rules.Handlers {
		h := &r.env.Rules.Handlers[i]
		if strings.HasPrefix(at.Part, "handler "+h.Pattern+",") {
			// The tables say first what kind of rule it is, for its maintainers.
			text := h.Description
			if kind, rest, ok := strings.Cut(text, ": "); ok && (strings.HasPrefix(kind, "Pure ") || strings.HasPrefix(kind, "Hybrid")) {
				text = rest
			}
			return "rule: " + text
		}
	}
	return ""
}

func (r *recorder) whyEdge(at Place, e Edge, b Birth) string {
	switch {
	case at.Name == "graph file":
		return "written in the graph file"
	case at.Step == 0:
		return r.whyBase(e)
	case at.Name == StepSimplify && r.st.LinkReason(e.From, e.To) != "":
		return r.st.LinkReason(e.From, e.To)
	case at.Name == stepReverse && b.Turned:
		t := &r.env.Rules.Tables
		from, to := graph.NoModuleName(e.From), graph.NoModuleName(e.To)
		for _, p := range t.ForcedDest {
			if strings.HasPrefix(to, p) {
				return fmt.Sprintf("TerraVision has a rule that no arrow starts at a resource whose type starts with %s", p)
			}
		}
		for _, p := range t.ForcedOrigin {
			if strings.HasPrefix(from, p) {
				return fmt.Sprintf("TerraVision has a rule that arrows start at a resource whose type starts with %s", p)
			}
		}
	case at.Name == stepMatch && b.Turned && r.st.Corrects(enrich.KW03) && r.env.Rules.Name == "aws":
		// For the other clouds, those of agent platforms are turned here too.
		return "it goes from what depends to what it depends on (KW-03)"
	case len(b.Follows) > 0:
		return ""
	case at.Name == stepRelations:
		return r.whyRelation(e)
	case at.Name == stepAnnotations && at.Part == partAutomatic:
		for _, ends := range [][2]string{{e.To, e.From}, {e.From, e.To}} {
			if rule, by := r.automatic(ends[0], ends[1]); rule != nil {
				return fmt.Sprintf("added for each %s, such as %s", rule.Prefix, by)
			}
		}
	case at.Name == stepAnnotations:
		return "your annotation file adds it"
	case at.Name == stepDataSources:
		return "a data source, or a network that one looks up"
	case at.Name == stepAgentcore:
		return "from the agentcore.json next to the code"
	case at.Name == stepCopies:
		return "links of the original are given to the copies with the same number"
	case at.Name == stepHandlers:
		return r.handler(at)
	case at.Name == stepMatch:
		return whyMatch
	case at.Name == stepSpecial:
		return "the provider's special cases, such as a queue that is subscribed to a topic"
	}
	return ""
}

func (r *recorder) whyBase(e Edge) string {
	from, to := graph.InstanceBase(e.From), graph.InstanceBase(e.To)
	switch {
	case r.base[Edge{from, to}]:
		return fmt.Sprintf("Terraform's graph: %s depends on %s", e.To, e.From)
	case r.base[Edge{to, from}]:
		return fmt.Sprintf("Terraform's graph: %s depends on %s", e.From, e.To)
	case typeOf(e.From) == "aws_vpc" && typeOf(e.To) == "aws_subnet":
		return "the address range of the subnet is in that of the VPC"
	}
	return "in the base graph; Terraform's graph does not have it under these names"
}

// whyRelation finds the attribute that made add_relations link two nodes. It
// searches as that step does, but by the plain address only, so there are links
// for which it finds none.
func (r *recorder) whyRelation(e Edge) string {
	for _, ends := range [][2]string{{e.From, e.To}, {e.To, e.From}} {
		holder, other := ends[0], ends[1]
		if path := r.mention(holder, func(text string) bool { return strings.Contains(text, plainName(other)) }); path != "" {
			return fmt.Sprintf("the attribute %s of %s refers to %s", path, holder, other)
		}
	}
	for _, ends := range [][2]string{{e.From, e.To}, {e.To, e.From}} {
		holder, other := ends[0], ends[1]
		for _, c := range r.env.Rules.Tables.ImpliedConnections {
			if !strings.HasPrefix(graph.NoModuleName(other), c.Value) {
				continue
			}
			if path := r.mention(holder, func(text string) bool { return strings.Contains(text, c.Key) }); path != "" {
				return fmt.Sprintf("the attribute %s of %s has the word %q, which stands for every %s", path, holder, c.Key, c.Value)
			}
		}
	}
	for _, ends := range [][2]string{{e.From, e.To}, {e.To, e.From}} {
		holder, other := ends[0], ends[1]
		found := ""
		path := r.mention(holder, func(text string) bool {
			for _, ref := range graph.ExtractTerraformResource(text) {
				if strings.Contains(other, ref) {
					found = ref
					return true
				}
			}
			return false
		})
		if path != "" {
			return fmt.Sprintf("the attribute %s of %s refers to %s, which is part of the name of %s", path, holder, found, other)
		}
	}
	return "no attribute of either names the other; most likely the arguments of a module call do"
}

// plainName is type.name: what a reference in the source has.
func plainName(node string) string {
	if a, err := graph.ParseAddress(node); err == nil {
		return a.Type + "." + a.Name
	}
	return node
}

// mention returns the path of the first attribute of a node whose name or value
// passes the test. The value itself is never part of an explanation: it may be
// a secret.
func (r *recorder) mention(node string, test func(text string) bool) string {
	meta := r.st.Meta.Get(node)
	if meta == nil {
		meta = r.st.Meta.Get(graph.WithoutOwnIndex(node))
	}
	return search(meta, "", test)
}

func search(v graph.Value, path string, test func(string) bool) string {
	switch v := v.(type) {
	case *graph.Dict:
		for key, item := range v.All() {
			at := strings.TrimPrefix(path+"."+key, ".")
			if test(key) {
				return at
			}
			if found := search(item, at, test); found != "" {
				return found
			}
		}
	case *graph.List:
		for _, item := range v.Items {
			if found := search(item, path, test); found != "" {
				return found
			}
		}
	case nil:
	default:
		if test(graph.PyStr(v)) {
			return path
		}
	}
	return ""
}
