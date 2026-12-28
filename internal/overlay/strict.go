package overlay

import (
	"fmt"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay/redact"
	"github.com/0xnyn/gocasso/internal/rules"
)

// Strict makes the outputs of strict mode: it knows the names of a project, and
// hides all else that somebody wrote. What it returns has been put together from
// what is allowed, so a new field of a plan or a state is missing until somebody
// adds it here, and not shown by mistake.
type Strict struct {
	names *redact.Names
	r     *redact.Redactor
	marks map[string]Marks
	own   map[string]bool // texts of the user's annotations
	// networks are the IDs, links and names of boxes, by which a peering names them.
	networks []network
	nodes    map[string]bool   // the names of nodes that annotations can have
	shown    map[string]string // nodes by the names that they have here
}

type network struct{ id, address string }

// ownWords are parts of the names that enrichment makes up, besides those in the
// tables of the providers.
const ownWords = `availability zone control plane unknown shared services service summary group in of the managed account region cluster node nodes
	karpenter internet users unit default main instance instances vpc subnet security sg az true for not drawn nothing
	format title fontsize iconsize flows connect disconnect update add remove edge labels label xlabel detail description color steps resource`

// NewStrict learns the names in a state, from before or after enrichment: both give
// the same placeholders.
func NewStrict(st *enrich.State) (*Strict, error) {
	words := []string{ownWords}
	for _, name := range rules.Names() {
		p, err := rules.Lookup(name)
		if err != nil {
			return nil, err
		}
		words = append(words, fmt.Sprint(p.Tables, p.Handlers))
	}
	words = append(words, fmt.Sprint(rules.Common().Tables))
	n := redact.NewNames(words...)
	s := &Strict{names: n, r: &redact.Redactor{Strict: n}, marks: PlanMarks(st), own: map[string]bool{}}
	for _, files := range []*graph.Dict{st.Resources, st.Data} {
		eachBlock(files, func(typ string, v graph.Value) {
			n.AddNames(typ)
			if named, ok := v.(*graph.Dict); ok {
				n.AddNames(plainNames(named.Keys())...)
			}
		})
	}
	for _, files := range []*graph.Dict{st.Modules, st.Variables, st.Outputs, st.Providers} {
		eachBlock(files, func(name string, _ graph.Value) { n.AddNames(plainNames([]string{name})...) })
	}
	eachBlock(st.Locals, func(name string, _ graph.Value) { n.AddNames(plainNames([]string{name})...) })
	s.configuration(st.Plan.GetDict("configuration").GetDict("root_module"))
	n.AddNames(st.Plan.GetDict("variables").Keys()...)
	n.AddNames(st.Plan.GetDict("planned_values").GetDict("outputs").Keys()...)

	addresses := st.NodeList.Slice()
	if st.Plan.Len() == 0 && st.PlannedResources == nil && st.OriginalMeta.Len() == 0 { // a graph file
		addresses = nodesOf(st.Graph)
	}
	if d := st.Annotations.GetDict("add"); d != nil { // the user's own nodes
		addresses = append(addresses, d.Keys()...)
	}
	for _, rc := range slices.Concat(changes(st), dicts(st.Plan.GetList("resource_drift"))) {
		for _, key := range []string{"address", "previous_address"} {
			if a, ok := rc.GetStr(key); ok {
				addresses = append(addresses, a)
			}
		}
		for _, key := range []string{"before", "after"} {
			n.AddAttributes(rc.GetDict("change").GetDict(key).Keys()...)
		}
	}
	for _, part := range []*graph.Dict{st.Plan.GetDict("planned_values"), st.Plan.GetDict("prior_state").GetDict("values")} {
		for _, res := range moduleResources(part.GetDict("root_module")) {
			a, _ := res.GetStr("address")
			addresses = append(addresses, a)
			n.AddAttributes(res.GetDict("values").Keys()...)
		}
	}
	n.AddAddresses(addresses...)
	for _, nodes := range []*graph.Dict{st.OriginalMeta} {
		for node := range nodes.All() {
			for _, key := range []string{"id", "arn", "self_link"} {
				if id, ok := nodes.GetDict(node).GetStr(key); ok {
					n.Explain(id, Address(node))
				}
			}
		}
	}
	s.peerings(st)
	s.allow(st.Annotations)
	return s, nil
}

// peerings remembers how a peering can name its networks.
func (s *Strict) peerings(st *enrich.State) {
	for _, nodes := range []*graph.Dict{st.OriginalMeta, st.Meta} {
		for node := range nodes.All() {
			for _, key := range []string{"id", "self_link", "name"} {
				id, _ := nodes.GetDict(node).GetStr(key)
				if typ := graph.TypeOf(node); id != "" && !strings.Contains(id, "${") && slices.Contains(networkTypes(), typ) {
					s.networks = append(s.networks, network{id, Address(node)})
				}
			}
		}
	}
}

func networkTypes() []string {
	return []string{"aws_vpc", "azurerm_virtual_network", "google_compute_network"}
}

// plainNames leaves out what is no name of Terraform: after step 2 the names of
// resources in modules are addresses.
func plainNames(names []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(s string) bool { return strings.ContainsAny(s, ". []\"") })
}

// eachBlock calls visit for the entries of all blocks in the parsed code: files, or
// after step 2 modules.
func eachBlock(files *graph.Dict, visit func(name string, v graph.Value)) {
	for _, v := range files.All() {
		blocks := []graph.Value{v}
		if l, ok := v.(*graph.List); ok {
			blocks = l.Items
		}
		for _, b := range blocks {
			if d, ok := b.(*graph.Dict); ok {
				for name, x := range d.All() {
					visit(name, x)
				}
			}
		}
	}
}

func nodesOf(g *graph.Graph) []string {
	var nodes []string
	for node, links := range g.All() {
		nodes = append(append(nodes, node), links.Slice()...)
	}
	return nodes
}

// configuration adds the names in a module of a plan's configuration, and the
// attributes in its expressions, which are those of the provider's schema.
func (s *Strict) configuration(m *graph.Dict) {
	s.names.AddNames(m.GetDict("variables").Keys()...)
	s.names.AddNames(m.GetDict("outputs").Keys()...)
	var expressions func(v graph.Value)
	expressions = func(v graph.Value) {
		switch v := v.(type) {
		case *graph.Dict:
			if v.Has("references") || v.Has("constant_value") {
				return // a value, whose keys anybody can choose
			}
			s.names.AddAttributes(v.Keys()...)
			for _, x := range v.All() {
				expressions(x)
			}
		case *graph.List:
			for _, x := range v.Items {
				expressions(x)
			}
		}
	}
	for _, res := range dicts(m.GetList("resources")) {
		typ, _ := res.GetStr("type")
		name, _ := res.GetStr("name")
		s.names.AddNames(typ, name)
		expressions(res.Get("expressions"))
	}
	calls := m.GetDict("module_calls")
	s.names.AddNames(calls.Keys()...)
	for name := range calls.All() {
		s.configuration(calls.GetDict(name).GetDict("module"))
	}
}

// allow adds the texts of annotations: they are the user's own and stay.
func (s *Strict) allow(v graph.Value) {
	switch v := v.(type) {
	case *graph.Dict:
		for key, x := range v.All() {
			s.own[key] = true // the name of a flow is written in the legend
			s.allow(x)
		}
	case *graph.List:
		for _, x := range v.Items {
			s.allow(x)
		}
	case graph.Str:
		s.own[string(v)] = true
	}
}

// AllowTexts adds texts that a model or the user gave for this diagram, such as labels.
func (s *Strict) AllowTexts(texts ...string) {
	for _, t := range texts {
		s.own[t] = true
	}
}

// Redactor returns the redactor of strict mode, for the overlays.
func (s *Strict) Redactor() *redact.Redactor { return s.r }

// Address is the name of a node or resource as it may be seen.
func (s *Strict) Address(name string) string { return s.names.Address(name) }

// Text replaces the keys of instances in a message.
func (s *Strict) Text(message string) string { return s.names.Text(message) }

// Real is the reverse of Address for the nodes of the state that State was last called
// with, and else of Text.
func (s *Strict) Real(text string) string {
	if node, ok := s.shown[text]; ok {
		return node
	}
	return s.names.Real(text)
}

// State returns a copy of a finished state for drawing, for the page and for the
// prompt. It has no code, no comments and no plan but the addresses and actions in
// it, and only what is allowed of the attributes. Nothing that is made from it can
// have more.
func (s *Strict) State(st *enrich.State) *enrich.State {
	s.nodes, s.shown = map[string]bool{}, map[string]string{}
	for _, node := range nodesOf(st.Graph) {
		s.shown[s.Address(node)] = node
	}
	for _, g := range []*graph.Graph{st.OriginalGraph, st.Graph} {
		for _, node := range nodesOf(g) {
			s.nodes[node] = true
			base, _, _ := strings.Cut(node, "~")
			s.nodes[base] = true
		}
	}
	out := &enrich.State{
		Graph: s.graph(st.Graph), OriginalGraph: s.graph(st.OriginalGraph), GraphWithRelations: s.graph(st.GraphWithRelations),
		NodeList: s.nodeNames(st.NodeList), Hidden: graph.DeepCopy(st.Hidden), ProviderDetection: st.ProviderDetection.DeepCopy(),
		OriginalMeta: s.attributes(st.OriginalMeta, true), Meta: s.attributes(st.Meta, false), Annotations: s.annotations(st.Annotations),
		CodePath:         graph.DeepCopy(st.CodePath),
		ConsolidatedInto: s.byNode(st.ConsolidatedInto), ResourceNameMap: s.byNode(st.ResourceNameMap), Badges: s.byNode(st.Badges),
		Extras: &graph.Dict{},
	}
	if st.Resources != nil {
		out.Resources = &graph.Dict{} // that there is code, not what is in it
	}
	if st.AutoGrouped != nil {
		out.AutoGrouped, _ = s.nodeValue(st.AutoGrouped).(*graph.Set)
	}
	if st.BidirectionalEdges != nil {
		out.BidirectionalEdges, _ = s.nodeValue(st.BidirectionalEdges).(*graph.Set)
	}
	if st.Plan != nil {
		out.Plan = &graph.Dict{}
		if list := st.Plan.GetList("resource_changes"); list != nil {
			out.Plan.Set("resource_changes", s.actions(list))
		}
	}
	if st.PlannedResources != nil {
		out.PlannedResources = s.actions(st.PlannedResources)
	}
	out.InheritCorrections(st)
	out.Veil = veil{s, st}
	return out
}

func (s *Strict) graph(g *graph.Graph) *graph.Graph {
	if g == nil {
		return nil
	}
	out := graph.NewGraph()
	for node, links := range g.All() {
		var to []string
		for _, l := range links.All() {
			to = append(to, s.Address(l))
		}
		out.SetLinks(s.Address(node), to...)
	}
	return out
}

func (s *Strict) nodeNames(names *graph.Names) *graph.Names {
	if names == nil {
		return nil
	}
	out := graph.NewNames()
	for _, name := range names.All() {
		out.Append(s.Address(name))
	}
	return out
}

// nodeValue is a value made of the names of nodes.
func (s *Strict) nodeValue(v graph.Value) graph.Value {
	switch v := v.(type) {
	case graph.Str:
		return graph.Str(s.Address(string(v)))
	case *graph.List:
		out := graph.NewList()
		for _, x := range v.Items {
			out.Append(s.nodeValue(x))
		}
		return out
	case *graph.Set:
		out := graph.NewSet()
		for _, x := range v.Items() {
			out.Add(s.nodeValue(x))
		}
		return out
	case *graph.Dict:
		return s.byNode(v)
	case nil, graph.Bool, graph.Int:
		return v
	}
	return hidden
}

func (s *Strict) byNode(d *graph.Dict) *graph.Dict {
	if d == nil {
		return nil
	}
	out := &graph.Dict{}
	for node, v := range d.All() {
		out.Set(s.Address(node), s.nodeValue(v))
	}
	return out
}

// attributes has those of all nodes. planned says that they have the shape of the
// plan, and so of its marks.
func (s *Strict) attributes(nodes *graph.Dict, planned bool) *graph.Dict {
	if nodes == nil {
		return nil
	}
	out := &graph.Dict{}
	for node, v := range nodes.All() {
		attrs, ok := v.(*graph.Dict)
		if !ok {
			out.Set(s.Address(node), hidden)
			continue
		}
		mask := s.marks[Address(node)].Sensitive
		var clean *graph.Dict
		if planned {
			clean = s.r.Attributes(attrs, mask)
		} else {
			clean = s.r.Loose(attrs, mask)
		}
		// What enrichment adds: the names of other nodes, and labels.
		if v, ok := attrs.Lookup("permission_edges"); ok {
			clean.Set("permission_edges", s.nodeValue(v))
		}
		if v, ok := attrs.Lookup("edge_labels"); ok {
			clean.Set("edge_labels", s.edgeLabels(v))
		}
		s.boxLinks(graph.TypeOf(node), attrs, clean)
		out.Set(s.Address(node), clean)
	}
	return out
}

// edgeLabels keeps those texts on arrows that come from annotations. Others were
// made from attributes, such as the name of a role.
func (s *Strict) edgeLabels(v graph.Value) graph.Value {
	list, ok := v.(*graph.List)
	if !ok {
		return graph.NewList()
	}
	out := graph.NewList()
	for _, item := range list.Items {
		d, ok := item.(*graph.Dict)
		if !ok {
			out.Append(s.nodeValue(item))
			continue
		}
		entry := &graph.Dict{}
		for to, text := range d.All() {
			label, _ := text.(graph.Str)
			if !s.own[string(label)] {
				label = ""
			}
			entry.Set(s.Address(to), graph.Str(s.Text(string(label))))
		}
		out.Append(entry)
	}
	return out
}

// boxLinks keeps the attributes by which a peering finds its networks, if they are
// of resources that are known.
func (s *Strict) boxLinks(typ string, attrs, clean *graph.Dict) {
	for _, name := range rules.Names() {
		p, err := rules.Lookup(name)
		if err != nil {
			return
		}
		for _, l := range p.Tables.GroupLinks {
			if l.ResourceType != typ {
				continue
			}
			for _, attr := range []string{l.LocalAttribute, l.RemoteAttribute} {
				text, _ := attrs.GetStr(attr)
				i := slices.IndexFunc(s.networks, func(n network) bool { return strings.Contains(text, n.id) })
				if i >= 0 && attr != "" {
					clean.Set(attr, graph.Str(s.Address(s.networks[i].address)))
				}
			}
		}
	}
}

// annotations are the user's own texts, with the names that nodes have here. What
// gocasso added, such as the label of a summary, keeps only words that are names.
func (s *Strict) annotations(d *graph.Dict) *graph.Dict {
	if d == nil {
		return nil
	}
	out, _ := s.annotation(d).(*graph.Dict)
	return out
}

func (s *Strict) annotation(v graph.Value) graph.Value {
	switch v := v.(type) {
	case *graph.Dict:
		out := &graph.Dict{}
		for key, x := range v.All() {
			out.Set(s.nodeIn(key), s.annotation(x))
		}
		return out
	case *graph.List:
		out := graph.NewList()
		for _, x := range v.Items {
			out.Append(s.annotation(x))
		}
		return out
	case graph.Str:
		return graph.Str(s.nodeIn(string(v)))
	}
	return graph.DeepCopy(v)
}

// nodeIn is a text of an annotation, which can be the name of a node, or two with an
// arrow, or anything.
func (s *Strict) nodeIn(text string) string {
	from, to, arrow := strings.Cut(text, "->")
	if from, to = strings.TrimSpace(from), strings.TrimSpace(to); arrow && (s.nodes[from] || s.nodes[to]) {
		return s.nodeIn(from) + " -> " + s.nodeIn(to)
	}
	switch {
	case s.nodes[text]:
		return s.Address(text)
	case s.own[text]:
		return s.Text(text)
	}
	return s.names.Label(text)
}

// actions are the resource changes of a plan, without any values.
func (s *Strict) actions(list *graph.List) *graph.List {
	out := graph.NewList()
	for _, rc := range dicts(list) {
		c, change := rc.GetDict("change"), &graph.Dict{}
		change.Set("actions", s.words(c.Get("actions")))
		unknown := &graph.Dict{}
		for key, v := range c.GetDict("after_unknown").All() {
			unknown.Set(key, graph.Bool(anyTrue(v)))
		}
		change.Set("after_unknown", unknown)
		entry := &graph.Dict{}
		s.head(rc, entry)
		entry.Set("change", change)
		out.Append(entry)
	}
	return out
}

// head copies what names a resource.
func (s *Strict) head(from, to *graph.Dict) {
	for key, v := range from.All() {
		text, _ := v.(graph.Str)
		switch key {
		case "address", "previous_address":
			to.Set(key, graph.Str(s.Address(string(text))))
		case "module_address":
			to.Set(key, graph.Str(strings.TrimSuffix(s.Address(string(text)+".aws_x.x"), ".aws_x.x")))
		case "mode":
			if text == "managed" || text == "data" {
				to.Set(key, text)
			}
		case "type", "name", "provider_name":
			to.Set(key, graph.Str(s.known(string(text))))
		case "action_reason":
			to.Set(key, s.words(text))
		case "index":
			if text, ok := v.(graph.Str); ok {
				v = graph.Str(s.names.Key(string(text)))
			}
			to.Set(key, v)
		case "schema_version":
			if n, ok := v.(graph.Int); ok {
				to.Set(key, n)
			}
		case "deposed":
			if text != "" {
				to.Set(key, hidden)
			}
		}
	}
}

// known is a name of the code or of a provider in one of the public registries.
func (s *Strict) known(name string) string {
	for _, registry := range []string{"registry.terraform.io/hashicorp/", "registry.opentofu.org/hashicorp/"} {
		if rest, ok := strings.CutPrefix(name, registry); ok && s.names.Label(rest) == rest {
			return name
		}
	}
	if s.names.Label(name) == name {
		return name
	}
	return redact.Placeholder
}

// words are Terraform's own: the actions of a plan and the reasons for them.
func (s *Strict) words(v graph.Value) graph.Value {
	switch v := v.(type) {
	case *graph.List:
		out := graph.NewList()
		for _, x := range v.Items {
			out.Append(s.words(x))
		}
		return out
	case graph.Str:
		if slices.Contains([]string{
			"no-op", "create", "read", "update", "delete", "forget", "replace_because_tainted", "replace_because_cannot_update",
			"replace_by_request", "replace_by_triggers", "delete_because_no_resource_config", "delete_because_no_module",
			"delete_because_wrong_repetition", "delete_because_count_index", "delete_because_each_key", "delete_because_no_move_target",
			"read_because_config_unknown", "read_because_dependency_pending", "read_because_check_nested",
		}, string(v)) {
			return v
		}
	}
	return hidden
}
