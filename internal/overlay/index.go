package overlay

import (
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// Index knows which resources of the code each node of a diagram shows. The two
// have different names: gocasso, like TerraVision, numbers copies (~2), merges
// families of resources into one node, redraws some types as others and gives
// each protected resource its own copy of a security group.
//
// An Index is safe for concurrent use.
type Index struct {
	resources []string            // Terraform addresses, sorted
	keys      map[string]string   // address to its key in the state's metadata
	nodes     map[string][]string // address to drawn nodes, sorted
	sources   map[string][]string // drawn node to addresses, sorted
	into      map[string]string   // address to the node it was merged into
	why       map[string]string   // address to why no node shows it
	parsed    map[string]graph.Address
	planned   bool
}

// NewIndex makes the index of a finished state. The drawn nodes are given by
// name; nil means all nodes of the graph. A graph file has no resources besides
// its nodes, so there each node stands for the address in its name.
func NewIndex(st *enrich.State, drawn []string) *Index {
	x := &Index{
		keys: map[string]string{}, nodes: map[string][]string{}, sources: map[string][]string{},
		into: map[string]string{}, why: map[string]string{}, parsed: map[string]graph.Address{}, planned: st.OriginalMeta.Len() > 0,
	}
	if drawn == nil {
		drawn = graphNodes(st.Graph)
	}
	drawn = slices.Clone(drawn)
	slices.Sort(drawn)
	drawn = slices.Compact(drawn)

	keys := st.OriginalMeta.Keys()
	if !x.planned {
		keys = graphNodes(st.Graph)
	}
	base := baseAddresses(st)
	for _, key := range keys {
		address := Address(key)
		if base != nil && !base[address] {
			continue // the attributes of a node under the name that a step gave it
		}
		a, err := graph.ParseAddress(address)
		if err != nil || a.IsPseudo() || invented(a.Type) {
			continue
		}
		if _, ok := x.keys[address]; !ok {
			x.keys[address] = key
			x.parsed[address] = a
			x.resources = append(x.resources, address)
		}
	}
	slices.Sort(x.resources)

	m := newMatcher(x, st, drawn)
	for _, address := range x.resources {
		for _, node := range m.nodesOf(address) {
			x.link(address, node)
		}
	}
	m.leftovers()
	for _, l := range []map[string][]string{x.nodes, x.sources} {
		for key := range l {
			slices.Sort(l[key])
			l[key] = slices.Compact(l[key])
		}
	}
	for _, address := range x.resources {
		if len(x.nodes[address]) == 0 {
			x.why[address] = notDrawn(st, x, address)
		}
	}
	return x
}

func (x *Index) link(address, node string) {
	x.nodes[address] = append(x.nodes[address], node)
	x.sources[node] = append(x.sources[node], address)
}

// graphNodes returns the nodes and link targets of a graph.
func graphNodes(g *graph.Graph) []string {
	var nodes []string
	if g == nil {
		return nil
	}
	for node, links := range g.All() {
		nodes = append(append(nodes, node), links.Slice()...)
	}
	slices.Sort(nodes)
	return slices.Compact(nodes)
}

// Visible returns the nodes of the graph but those of a hidden type, for
// [NewIndex].
func Visible(st *enrich.State) []string {
	hidden := st.HiddenTypes()
	return slices.DeleteFunc(graphNodes(st.Graph), func(n string) bool {
		return slices.Contains(hidden, graph.TypeOf(n))
	})
}

// baseAddresses returns the addresses of the base graph. Steps that rename a node
// or copy it add its attributes to State.OriginalMeta under the new name, so its
// keys alone do not say what a resource is. It is nil for a state without a
// record of its base graph.
func baseAddresses(st *enrich.State) map[string]bool {
	if st.OriginalMeta.Len() == 0 || st.NodeList.Len() == 0 {
		return nil
	}
	base := map[string]bool{}
	for _, node := range st.NodeList.All() {
		base[Address(node)] = true
	}
	return base
}

// The reasons of [Index.WhyNotDrawn].
const (
	whyHidden  = "resources of this type are not drawn"
	whyRemoved = "the annotations remove it"
	whyNoBlock = "its block is not in the code"
	whyLeftOut = "it is left out as a detail of other resources"
)

// WhyNotDrawn says in a few words why no node shows a resource, or "" if one
// does.
func (x *Index) WhyNotDrawn(address string) string {
	switch address = Address(address); {
	case len(x.nodes[address]) > 0:
		return ""
	case x.keys[address] == "":
		return whyNoBlock
	}
	return x.why[address]
}

func notDrawn(st *enrich.State, x *Index, address string) string {
	if slices.Contains(st.HiddenTypes(), graph.TypeOf(address)) {
		return whyHidden
	}
	if remove := st.Annotations.GetList("remove"); remove != nil {
		for _, v := range remove.Items {
			parts := strings.Split(graph.PyStr(v), "*")
			for i := range parts {
				parts[i] = regexp.QuoteMeta(parts[i])
			}
			pattern, err := regexp.Compile("^(?s:" + strings.Join(parts, ".*") + ")$")
			if err != nil {
				continue
			}
			for _, name := range []string{address, x.parsed[address].Resource().String()} {
				if pattern.MatchString(name) || pattern.MatchString(withoutModule(name)) {
					return whyRemoved
				}
			}
		}
	}
	if into := x.into[address]; into != "" {
		return "it is part of " + into + ", which is not drawn"
	}
	return whyLeftOut
}

// invented reports whether a type without tv_ prefix is the reference's own.
func invented(typ string) bool {
	switch typ {
	case "aws_az", "aws_group", "aws_account", "aws_region", "azurerm_group", "aws_eks_service", "tv":
		return true
	}
	return false
}

// Address returns the Terraform address in the name of a node: without the
// number of a copy (~2) and without the second index of a for_each instance
// (this["a"][a]). It need not be the address of a resource.
func Address(node string) string {
	// A key may hold a "~" itself.
	from := strings.LastIndexByte(node, ']') + 1
	if i := strings.IndexByte(node[from:], '~'); i >= 0 {
		node = node[:from+i]
	}
	if a, err := graph.ParseAddress(node); err == nil && a.Echo.Kind != graph.NoKey {
		a.Echo = graph.InstanceKey{}
		return a.String()
	}
	return node
}

// Addresses returns all resources of the code, sorted.
func (x *Index) Addresses() []string { return slices.Clone(x.resources) }

// Planned reports whether the resources come from Terraform, rather than from
// the names in a graph file.
func (x *Index) Planned() bool { return x.planned }

// Nodes returns the drawn nodes that show a resource: several if it has copies,
// none if it is not drawn.
func (x *Index) Nodes(address string) []string { return slices.Clone(x.nodes[address]) }

// Sources returns the resources that a drawn node shows: several if they were
// merged, none if the node was added to the diagram.
func (x *Index) Sources(node string) []string { return slices.Clone(x.sources[node]) }

// Key returns the key of a resource in the metadata of the state.
func (x *Index) Key(address string) string { return x.keys[address] }

// MergedInto returns the node that a resource was merged into, or "".
func (x *Index) MergedInto(address string) string { return x.into[address] }

// Resources returns the resources of the code that an address from elsewhere
// means, sorted.
func (x *Index) Resources(address string, match Match) []string {
	address = Address(strings.TrimSpace(address))
	if _, ok := x.keys[address]; ok && match != ByName {
		return []string{address}
	}
	want, err := graph.ParseAddress(address)
	if err != nil {
		return nil
	}
	var found []string
	for _, r := range x.resources {
		if means(want, x.parsed[r], match) {
			found = append(found, r)
		}
	}
	return found
}

// means reports whether a resource instance is one that an address means.
func means(want, have graph.Address, match Match) bool {
	if want.Type != have.Type || want.Name != have.Name || want.Mode != have.Mode {
		return false
	}
	if match == ByName {
		return true
	}
	if !sameKey(want.Key, have.Key) && (match == ByInstance || want.Key.Kind != graph.NoKey) {
		return false
	}
	if len(want.Module) != len(have.Module) {
		return false
	}
	for i, w := range want.Module {
		h := have.Module[i]
		if w.Name != h.Name || !sameKey(w.Key, h.Key) && (match == ByInstance || w.Key.Kind != graph.NoKey) {
			return false
		}
	}
	return true
}

// sameKey compares by meaning: older graphs write for_each keys without quotes.
func sameKey(a, b graph.InstanceKey) bool {
	if a.Kind == graph.IntKey || b.Kind == graph.IntKey {
		return a.Kind == b.Kind && a.Int == b.Int
	}
	return (a.Kind == graph.NoKey) == (b.Kind == graph.NoKey) && a.Str == b.Str
}

// deployable reports whether a resource would be in a state.
func (x *Index) deployable(address string) bool { return x.parsed[address].Mode == graph.Managed }

// matcher finds the nodes of resources from names and the state's side tables.
type matcher struct {
	x     *Index
	st    *enrich.State
	drawn []string
	// at are the drawn nodes by the address in their name.
	at map[string][]string
	// variants are the types that can be redrawn as others.
	variants []model.NodeVariant
	taken    map[string]bool
	// instances is the number of instances of each resource.
	instances map[string]int
}

func newMatcher(x *Index, st *enrich.State, drawn []string) *matcher {
	m := &matcher{x: x, st: st, drawn: drawn, at: map[string][]string{}, taken: map[string]bool{}, instances: map[string]int{}}
	for _, a := range x.parsed {
		m.instances[a.Resource().String()]++
	}
	for _, node := range drawn {
		a := Address(node)
		m.at[a] = append(m.at[a], node)
	}
	name := st.Provider()
	if name == "" && st.Graph != nil {
		if p, err := graph.ProviderOfGraph(st.Graph); err == nil {
			name = string(p)
		}
	}
	// Without rules for the provider nothing was redrawn either.
	if p, err := rules.Lookup(name); err == nil {
		m.variants = p.Tables.NodeVariants
	}
	return m
}

// nodesOf returns the drawn nodes that show a resource. The first rule that
// finds any wins, from the most to the least certain.
func (m *matcher) nodesOf(address string) []string {
	key := m.x.keys[address]
	merged := m.mergedInto(key)
	m.x.into[address] = merged
	for _, find := range []func() []string{
		func() []string { return append(slices.Clone(m.at[address]), m.guards(address)...) },
		func() []string { return m.renumbered(address) },
		func() []string { return m.of(merged, address) },
		func() []string { return m.redrawn(address) },
		func() []string { return m.badge(address) },
	} {
		if nodes := find(); len(nodes) > 0 {
			for _, n := range nodes {
				m.taken[n] = true
			}
			return nodes
		}
	}
	return nil
}

// mergedInto follows consolidated_into to its end.
func (m *matcher) mergedInto(key string) string {
	into := func(name string) string {
		for _, n := range []string{name, Address(name)} {
			if to, ok := m.st.ConsolidatedInto.GetStr(n); ok && to != name {
				return to
			}
		}
		return ""
	}
	last := ""
	for next, hops := into(key), 0; next != "" && hops < 10; next, hops = into(next), hops+1 {
		last = next
	}
	return last
}

// renumbered finds nodes that lost the index of their resource: x~2 stands for
// x[1], and x without a number for all instances.
func (m *matcher) renumbered(address string) []string {
	a := m.x.parsed[address]
	if a.Key.Kind == graph.NoKey {
		return nil
	}
	resource := a.Resource().String()
	if m.instances[resource] == 1 {
		return m.at[resource] // the numbers are those of copies, all of the one instance
	}
	var all, own []string
	for _, node := range m.at[resource] {
		n, err := graph.ParseAddress(node)
		switch {
		case err != nil || n.Copy == 0:
			all = append(all, node)
		case a.Key.Kind == graph.IntKey:
			if n.Copy == a.Key.Int+1 {
				own = append(own, node)
			}
		default:
			// Which key a number stands for is not known.
			all = append(all, node)
		}
	}
	return append(own, all...)
}

// of finds the nodes for the node that a resource was merged into, which may
// have been redrawn or copied since.
func (m *matcher) of(merged, address string) []string {
	if merged == "" {
		return nil
	}
	// With gocasso's corrections it is a resource, with the number of an instance.
	merged = Address(merged)
	typ, name, _ := strings.Cut(merged, ".")
	// Upstream merges ECS clusters into the service and then draws a new box
	// for the cluster under the service's name. The box is the better place.
	if own := m.x.parsed[address].Type; own != typ {
		if nodes := m.free(own + "." + name); len(nodes) > 0 {
			return nodes
		}
	}
	// Some merged nodes are drawn twice: load balancers as aws_lb.elb and, in
	// each subnet, as aws_alb.elb~1.
	nodes := append(slices.Clone(m.at[merged]), m.redrawn(merged)...)
	if len(nodes) == 0 && m.x.keys[merged] != "" {
		return m.renumbered(merged)
	}
	return nodes
}

// free returns the nodes at an address that is not itself a resource's.
func (m *matcher) free(address string) []string {
	if _, ok := m.x.keys[address]; ok {
		return nil
	}
	return m.at[address]
}

// redrawn finds the nodes for a name whose type was exchanged for a variant,
// such as aws_rds_cluster for aws_rds_aurora_mysql. The reference drops the module
// path with it and cuts a key at its first dot; gocasso's corrections keep both,
// but take the number off the only instance of a count.
func (m *matcher) redrawn(name string) []string {
	typ, rest, _ := strings.Cut(withoutModule(name), ".")
	module := strings.TrimSuffix(name, typ+"."+rest)
	short, _, _ := strings.Cut(rest, ".")
	rests := []string{rest, short}
	if a, err := graph.ParseAddress(name); err == nil && a.Key.Kind == graph.IntKey {
		rests = append(rests, a.Name)
	}
	variants := m.variantsOf(typ)
	for _, prefix := range slices.Compact([]string{module, ""}) {
		for _, rest := range slices.Compact(rests) {
			var nodes []string
			for _, variant := range variants {
				nodes = append(nodes, m.free(prefix+variant+"."+rest)...)
				if len(nodes) > 0 {
					continue
				}
				// Copies made before numbering: aws_eks_cluster_auto.auto_1.
				for _, node := range m.drawn {
					if number, ok := strings.CutPrefix(Address(node), prefix+variant+"."+rest+"_"); ok && isNumber(number) {
						nodes = append(nodes, node)
					}
				}
			}
			if len(nodes) > 0 {
				return nodes
			}
		}
	}
	return nil
}

// variantsOf returns the types that a type can be redrawn as. A variant that is
// not chosen by one attribute applies to all types that start with its own.
func (m *matcher) variantsOf(typ string) []string {
	var types []string
	for _, v := range m.variants {
		if v.Type != typ && (v.Attribute != "" || !strings.HasPrefix(typ, v.Type)) {
			continue
		}
		for _, c := range v.Choices {
			if !slices.Contains(types, c.Type) {
				types = append(types, c.Type)
			}
		}
	}
	return types
}

func isNumber(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }

// withoutModule cuts the module path off a name.
func withoutModule(name string) string {
	if a, err := graph.ParseAddress(name); err == nil && len(a.Module) > 0 {
		return name[len(a.ModulePath())+1:]
	}
	return name
}

// guards finds the copies of a security group, one for each resource it
// protects, named <group>_<resource>.
func (m *matcher) guards(address string) []string {
	if !strings.Contains(m.x.parsed[address].Type, "security_group") {
		return nil
	}
	var nodes []string
	for a, list := range m.at {
		if !strings.HasPrefix(a, address+"_") {
			continue
		}
		if _, known := m.x.keys[a]; known || m.longer(address, a) {
			continue
		}
		nodes = append(nodes, list...)
	}
	return nodes
}

// longer reports whether another group fits the name of a copy better.
func (m *matcher) longer(address, name string) bool {
	return slices.ContainsFunc(m.x.resources, func(o string) bool {
		return len(o) > len(address) && strings.HasPrefix(name, o+"_")
	})
}

// badge finds the nodes that show a resource as a badge.
func (m *matcher) badge(address string) []string {
	var nodes []string
	for host, v := range m.st.Badges.All() {
		if s, ok := v.(graph.Str); ok && Address(string(s)) == address {
			nodes = append(nodes, m.at[Address(host)]...)
		}
	}
	return nodes
}

// leftovers joins a resource without a node to a node without a resource if
// they are the only ones of their type.
func (m *matcher) leftovers() {
	byType := func(names []string, skip func(string) bool, typ func(string) string) map[string][]string {
		out := map[string][]string{}
		for _, n := range names {
			if !skip(n) {
				out[typ(n)] = append(out[typ(n)], n)
			}
		}
		return out
	}
	addresses := make([]string, 0, len(m.at))
	for a := range m.at {
		addresses = append(addresses, a)
	}
	slices.Sort(addresses)
	free := byType(addresses, func(a string) bool {
		_, known := m.x.keys[a]
		return known || slices.ContainsFunc(m.at[a], func(n string) bool { return m.taken[n] })
	}, func(a string) string { t, _, _ := strings.Cut(withoutModule(a), "."); return t })
	lost := byType(m.x.resources, func(a string) bool { return len(m.x.nodes[a]) > 0 },
		func(a string) string { return m.x.parsed[a].Type })
	for typ, resources := range lost {
		if len(resources) == 1 && len(free[typ]) == 1 && !invented(typ) {
			for _, node := range m.at[free[typ][0]] {
				m.x.link(resources[0], node)
			}
		}
	}
}
