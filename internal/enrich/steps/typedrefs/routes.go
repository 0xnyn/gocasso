package typedrefs

import (
	"context"
	"slices"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// The types that routing in a VPC is made of.
const (
	awsVPC          = "aws_vpc"
	awsSubnet       = "aws_subnet"
	awsNAT          = "aws_nat_gateway"
	awsInternet     = "aws_internet_gateway"
	awsTable        = "aws_route_table"
	awsDefaultTable = "aws_default_route_table"
	awsRoute        = "aws_route"
	awsAssociation  = "aws_route_table_association"
	awsMainTable    = "aws_main_route_table_association"
)

// isRouteTarget reports whether a route can lead to a type, NAT gateways aside.
func isRouteTarget(kind string) bool {
	switch kind {
	case awsInternet, "aws_egress_only_internet_gateway", "aws_vpn_gateway", "aws_ec2_carrier_gateway",
		"aws_ec2_transit_gateway", "aws_ec2_transit_gateway_vpc_attachment", "aws_vpc_peering_connection",
		"aws_vpc_peering_connection_accepter", "aws_network_interface", "aws_instance", "aws_vpc_endpoint",
		"aws_networkfirewall_firewall", "aws_networkmanager_vpc_attachment":
		return true
	}
	return false
}

// Routes finds out which NAT gateways the route table of each subnet leads to,
// for the corrections of KW-214 and KW-215, and keeps it in the state. It goes from the
// subnet to its association, the table, the routes of that and their NAT
// gateways; a subnet without an association has the main table of its network.
//
// What a resource names is found by the ids in the plan, and where they are not
// known yet by the references of [Collect], which has to run first. As soon as
// anything on the way cannot be told, the subnet is left out: then nobody can say
// that a gateway is not used. Internet gateways are found in the same way, but only
// those that are certain are kept.
func Routes(_ context.Context, st *enrich.State, _ enrich.Env) error {
	if !st.Corrects(enrich.KW214) && !st.Corrects(enrich.KW215) {
		return nil
	}
	w := newWiring(st)
	if len(w.nodes[awsNAT]) == 0 || len(w.nodes[awsSubnet]) == 0 ||
		len(w.nodes[awsTable])+len(w.nodes[awsDefaultTable])+len(w.nodes[awsRoute]) == 0 {
		return nil // nothing to tell apart, or nothing to tell it by
	}
	w.root, _ = readModules(st)
	w.mainTables()
	w.inlineRoutes()
	w.routes()
	w.internetRoutes()
	st.SetSubnetRoutes(w.subnets())
	return nil
}

// resource is a managed resource of the base graph.
type resource struct {
	node string
	a    graph.Address
	meta *graph.Dict
}

// table is a route table. The main table of a network that no resource manages
// has a node like "main table of aws_vpc.x", which is only used as a key.
type table struct {
	node string // "" if there is no resource
	nats []enrich.NATRoute
	// open is set if it may have more routes to NAT gateways.
	open bool
	// internet are the routes to internet gateways that are certain.
	internet []enrich.NATRoute
}

type wiring struct {
	st    *enrich.State
	root  *module
	nodes map[string][]resource // by type
	// changes are the planned changes by [enrich.SameInstance].
	changes map[string]*graph.Dict

	tables map[string]*table
	// mains has the key of the main table of each network. One that is missing
	// is not known.
	mains map[string]string
}

func newWiring(st *enrich.State) *wiring {
	w := &wiring{
		st: st, nodes: map[string][]resource{}, changes: map[string]*graph.Dict{},
		tables: map[string]*table{}, mains: map[string]string{},
	}
	leaving := st.Leaving()
	for _, node := range st.Graph.Keys() {
		a, err := graph.ParseAddress(node)
		if err != nil || a.Mode == graph.Data || leaving[node] {
			continue
		}
		switch a.Type {
		case awsVPC, awsSubnet, awsNAT, awsInternet, awsTable, awsDefaultTable, awsRoute, awsAssociation, awsMainTable:
			w.nodes[a.Type] = append(w.nodes[a.Type], resource{node, a, st.OriginalMeta.GetDict(node)})
		}
	}
	if len(w.nodes[awsNAT]) > 0 && st.PlannedResources != nil {
		for _, item := range st.PlannedResources.Items {
			change, _ := item.(*graph.Dict)
			if address, _ := change.GetStr("address"); address != "" {
				w.changes[enrich.SameInstance(address)] = change.GetDict("change")
			}
		}
	}
	return w
}

// found is what an attribute names.
type found struct {
	nodes []string
	how   certainty
}

type certainty int

const (
	unknown certainty = iota // it cannot be told
	nothing                  // the attribute is not set
	outside                  // something that is not in the plan
	oneOf                    // one of the nodes, or some of them
	exactly                  // the one node
)

// named returns the resources of some types that an attribute names.
func (w *wiring) named(r resource, attribute string, types ...string) found {
	v, set := r.meta.Lookup(attribute)
	if id, isText := v.(graph.Str); isText && id != "" {
		return w.byID(r, string(id), attribute, types)
	}
	if set && (v == nil || v == graph.Value(graph.Str(""))) {
		return found{how: nothing}
	}
	return w.byReference(r, []string{attribute}, types)
}

// byID finds the resources with an id. A network stands for its main table.
func (w *wiring) byID(r resource, id, attribute string, types []string) found {
	var nodes []string
	allKnown := true
	for _, kind := range types {
		keys := []string{"id"}
		if kind == awsVPC && attribute != "vpc_id" {
			keys = []string{"main_route_table_id", "default_route_table_id"}
		}
		for _, other := range w.nodes[kind] {
			for _, key := range keys {
				switch v := other.meta.Get(key).(type) {
				case graph.Str:
					if string(v) == id && !slices.Contains(nodes, other.node) {
						nodes = append(nodes, other.node)
					}
				default:
					allKnown = false
				}
			}
		}
	}
	switch {
	case len(nodes) == 1:
		return found{nodes, exactly}
	case len(nodes) > 1:
		return found{nodes, oneOf}
	}
	if f := w.byReference(r, []string{attribute}, types); f.how != unknown {
		return f
	}
	if allKnown {
		return found{how: outside}
	}
	return found{}
}

// byReference finds what the references in some attributes lead to. An attribute
// without any can have its value from the for_each of the resource.
func (w *wiring) byReference(r resource, attributes, types []string) found {
	f, has := w.references(r, attributes, types)
	if has {
		return f
	}
	f, _ = w.references(r, []string{"for_each"}, types)
	if len(f.nodes) == 0 {
		return found{}
	}
	var same []string
	for _, n := range f.nodes {
		if a, err := graph.ParseAddress(n); err == nil && a.Key.String() == r.a.Key.String() {
			same = append(same, n)
		}
	}
	if len(same) == 1 {
		return found{same, exactly} // for_each = aws_subnet.x
	}
	// An entry of a map that is written out is for one instance alone.
	if len(f.nodes) == 1 && !slices.ContainsFunc(w.nodes[r.a.Type], func(other resource) bool {
		if other.node == r.node || other.a.Resource().String() != r.a.Resource().String() {
			return false
		}
		o, _ := w.references(other, []string{"for_each"}, types)
		return slices.Contains(o.nodes, f.nodes[0])
	}) {
		return found{f.nodes, exactly}
	}
	return found{f.nodes, oneOf}
}

// references is byReference for just these attributes. has says whether they
// have a reference to one of the types.
func (w *wiring) references(r resource, attributes, types []string) (f found, has bool) {
	f.how = exactly
	for _, ref := range w.st.References()[r.node] {
		if !slices.Contains(attributes, ref.Attribute) || !slices.Contains(types, ref.Type) {
			continue
		}
		has = true
		nodes, how := w.instances(ref)
		if how == unknown {
			return found{}, true
		}
		f.how = min(f.how, how)
		for _, n := range nodes {
			if !slices.Contains(f.nodes, n) {
				f.nodes = append(f.nodes, n)
			}
		}
	}
	if !has {
		return found{}, false
	}
	if len(f.nodes) > 1 {
		f.how = oneOf
	}
	return f, true
}

// instances returns the nodes that a reference is to.
func (w *wiring) instances(ref enrich.TypedReference) ([]string, certainty) {
	if ref.Data {
		return nil, unknown
	}
	var all []string
	withKey := map[string][]string{}
	keyed := false
	for _, r := range w.nodes[ref.Type] {
		if r.a.Name == ref.Name && ref.InModule(r.a) {
			all = append(all, r.node)
			withKey[r.a.Key.String()] = append(withKey[r.a.Key.String()], r.node)
			keyed = keyed || r.a.Key.Kind != graph.NoKey
		}
	}
	if len(all) == 0 {
		return nil, unknown // such as the other side of a condition
	}
	if ref.Select == enrich.SelectKey || ref.Select == enrich.SelectPaired {
		one := withKey[ref.Key.String()]
		if len(one) == 0 && ref.Select == enrich.SelectPaired && ref.Key.Kind == graph.IntKey {
			one = withKey[graph.InstanceKey{Kind: graph.IntKey, Int: ref.Key.Int % len(all)}.String()] // as element() does
		}
		switch {
		case len(one) == 1:
			return one, exactly
		case len(one) > 1:
			return one, oneOf // of several instances of its module
		case keyed && ref.Select == enrich.SelectKey:
			return nil, unknown
		}
	}
	if len(all) == 1 {
		return all, exactly
	}
	return all, oneOf
}

// mainTables finds the main table of each network: the one that an association
// makes the main one, else the default one if a resource manages it, else one
// that has no resource and only the routes that name the network.
func (w *wiring) mainTables() {
	for _, kind := range []string{awsTable, awsDefaultTable} {
		for _, r := range w.nodes[kind] {
			w.tables[r.node] = &table{node: r.node}
		}
	}
	for _, vpc := range w.nodes[awsVPC] {
		key := "main table of " + vpc.node
		w.mains[vpc.node] = key
		w.tables[key] = &table{}
		main, isMain := vpc.meta.GetStr("main_route_table_id")
		first, isFirst := vpc.meta.GetStr("default_route_table_id")
		if !isMain || !isFirst || main == "" || main == first {
			continue
		}
		// Somebody gave it another one, which is in the plan or not.
		delete(w.mains, vpc.node)
		for _, r := range w.nodes[awsTable] {
			if id, _ := r.meta.GetStr("id"); id == main {
				w.mains[vpc.node] = r.node
			}
		}
	}
	// assign gives a network a main table, and "" stands for one that is not known.
	assign := func(vpc found, key string) {
		switch vpc.how {
		case exactly:
			w.mains[vpc.nodes[0]] = key
		case oneOf:
			for _, n := range vpc.nodes {
				delete(w.mains, n)
			}
		case unknown:
			clear(w.mains)
		case nothing, outside:
		}
	}
	for _, r := range w.nodes[awsDefaultTable] {
		vpc := w.named(r, "default_route_table_id", awsVPC)
		if vpc.how == unknown || vpc.how == outside {
			if by := w.named(r, "vpc_id", awsVPC); by.how != nothing {
				vpc = by
			}
		}
		assign(vpc, r.node)
	}
	for _, r := range w.nodes[awsMainTable] {
		vpc := w.named(r, "vpc_id", awsVPC)
		if vpc.how == exactly {
			if t := w.named(r, "route_table_id", awsTable, awsDefaultTable); t.how == exactly {
				assign(vpc, t.nodes[0])
			} else {
				delete(w.mains, vpc.nodes[0])
			}
			continue
		}
		assign(vpc, "")
	}
}

// inlineRoutes reads the route blocks of the tables.
func (w *wiring) inlineRoutes() {
	for _, kind := range []string{awsTable, awsDefaultTable} {
		for _, r := range w.nodes[kind] {
			t := w.tables[r.node]
			lead := func(f found) {
				for _, n := range f.nodes {
					t.add(n, "")
				}
				t.open = t.open || f.how == unknown
			}
			ids, hidden, whole := w.blocks(r, "nat_gateway_id")
			for _, id := range ids {
				lead(w.byID(r, id, "route", []string{awsNAT}))
			}
			if hidden == 0 && !whole {
				continue
			}
			// The plan does not know the targets of some routes yet; the code names them.
			places := []string{"route", "dynamic"}
			gateways, others := 0, 0
			for _, ref := range w.st.References()[r.node] {
				switch {
				case !slices.Contains(places, ref.Attribute):
				case ref.Type == awsNAT:
					gateways++
				case isRouteTarget(ref.Type):
					others++
				}
			}
			if gateways > 0 {
				f, _ := w.references(r, places, []string{awsNAT})
				lead(f)
			}
			if gateways < hidden || whole && gateways+others == 0 {
				t.open = true
			}
		}
	}
}

// blocks returns the ids that an attribute has in the route blocks of a table,
// and in how many blocks it may have one that is not known yet. whole is set if the plan
// does not even know which blocks there are.
func (w *wiring) blocks(r resource, attribute string) (ids []string, hidden int, whole bool) {
	routes := r.meta.Get("route")
	var unknowns graph.Value
	if change := w.changes[enrich.SameInstance(r.node)]; change != nil {
		unknowns = change.GetDict("after_unknown").Get("route")
		if after := change.GetDict("after").Get("route"); after != nil {
			routes = after
		}
	}
	if unknowns == graph.Value(graph.Bool(true)) || routes == graph.Value(graph.Bool(true)) {
		// This is also what a table without blocks has, as others may add routes.
		return nil, 0, w.mayHaveBlocks(r)
	}
	list, ok := routes.(*graph.List)
	if !ok {
		return nil, 0, routes != nil || w.mayHaveBlocks(r)
	}
	marks, _ := unknowns.(*graph.List)
	for i, item := range list.Items {
		route, _ := item.(*graph.Dict)
		id, _ := route.GetStr(attribute)
		switch {
		case id != "":
			ids = append(ids, id)
		case marks != nil && len(marks.Items) == len(list.Items):
			mark, isDict := marks.Items[i].(*graph.Dict)
			if !isDict || mark.Get(attribute) == graph.Value(graph.Bool(true)) {
				hidden++
			}
		case !route.Has(attribute) || graph.Truthy(route.Get(attribute)):
			hidden++
		}
	}
	return ids, hidden, false
}

// mayHaveBlocks reports whether a table has route blocks in the code, or may
// have some because the code is not there. A table with an aws_route has none:
// Terraform does not allow both.
func (w *wiring) mayHaveBlocks(r resource) bool {
	at := place{module: w.root}
	for _, s := range r.a.Module {
		at = at.enter(s.Name, s.Key, true)
	}
	if at.module != nil {
		if block := at.module.source.block(at.module.name, r.a.Type, r.a.Name); block != nil {
			return block.Has("route") || hasBlock(block.Get("dynamic"), "route")
		}
	}
	return !slices.ContainsFunc(w.nodes[awsRoute], func(route resource) bool {
		t := w.named(route, "route_table_id", awsTable, awsDefaultTable, awsVPC)
		return t.how == exactly && w.tableKey(t.nodes[0]) == r.node
	})
}

// hasBlock reports whether a value of the source, a block or a list of them, has
// one with a label.
func hasBlock(v graph.Value, label string) bool {
	switch v := v.(type) {
	case *graph.Dict:
		return v.Has(label)
	case *graph.List:
		return slices.ContainsFunc(v.Items, func(x graph.Value) bool { return hasBlock(x, label) })
	}
	return false
}

func (t *table) add(gateway, route string) {
	if r := (enrich.NATRoute{Gateway: gateway, Route: route}); !slices.Contains(t.nats, r) {
		t.nats = append(t.nats, r)
	}
}

// tableKey returns the key of what an attribute for a route table names: a
// network stands for its main one. It is "" if that is not known.
func (w *wiring) tableKey(node string) string {
	if graph.TypeOf(node) == awsVPC {
		return w.mains[node]
	}
	return node
}

// routes adds what the aws_route resources lead to.
func (w *wiring) routes() {
	for _, r := range w.nodes[awsRoute] {
		if !r.meta.Has("nat_gateway_id") {
			if _, has := w.references(r, []string{"nat_gateway_id"}, []string{awsNAT}); !has && r.meta.Len() > 0 {
				continue
			}
		}
		to := w.named(r, "nat_gateway_id", awsNAT)
		if to.how == nothing || to.how == outside {
			continue
		}
		in := w.named(r, "route_table_id", awsTable, awsDefaultTable, awsVPC)
		var keys []string
		for _, n := range in.nodes {
			keys = append(keys, w.tableKey(n))
		}
		switch {
		case in.how == outside:
		case in.how == exactly && keys[0] != "":
			t := w.tables[keys[0]]
			for _, n := range to.nodes {
				t.add(n, r.node)
			}
			t.open = t.open || to.how == unknown
		case in.how == oneOf && !slices.Contains(keys, ""):
			for _, key := range keys {
				w.tables[key].open = true
			}
		default:
			for _, t := range w.tables {
				t.open = true
			}
		}
	}
}

// internetRoutes adds the internet gateways that route blocks and aws_route
// resources certainly lead to.
func (w *wiring) internetRoutes() {
	types := []string{awsInternet}
	add := func(t *table, to found, route string) {
		if r := (enrich.NATRoute{Route: route}); to.how == exactly {
			if r.Gateway = to.nodes[0]; !slices.Contains(t.internet, r) {
				t.internet = append(t.internet, r)
			}
		}
	}
	for _, kind := range []string{awsTable, awsDefaultTable} {
		for _, r := range w.nodes[kind] {
			ids, hidden, whole := w.blocks(r, "gateway_id")
			for _, id := range ids {
				add(w.tables[r.node], w.byID(r, id, "route", types), "")
			}
			if hidden > 0 || whole {
				f, _ := w.references(r, []string{"route", "dynamic"}, types)
				add(w.tables[r.node], f, "")
			}
		}
	}
	for _, r := range w.nodes[awsRoute] {
		in := w.named(r, "route_table_id", awsTable, awsDefaultTable, awsVPC)
		if in.how != exactly {
			continue
		}
		if t := w.tables[w.tableKey(in.nodes[0])]; t != nil {
			add(t, w.named(r, "gateway_id", awsInternet), r.node)
		}
	}
}

// subnets returns the routes of the subnets for which they are known.
func (w *wiring) subnets() map[string]enrich.SubnetRoutes {
	type assigned struct {
		by string
		to found
	}
	with := map[string][]assigned{}
	perhaps, anyOther := map[string]bool{}, false
	for _, r := range w.nodes[awsAssociation] {
		subnet := w.named(r, "subnet_id", awsSubnet)
		switch subnet.how {
		case exactly:
			with[subnet.nodes[0]] = append(with[subnet.nodes[0]],
				assigned{r.node, w.named(r, "route_table_id", awsTable, awsDefaultTable, awsVPC)})
		case oneOf:
			for _, n := range subnet.nodes {
				perhaps[n] = true
			}
		case unknown:
			anyOther = true
		case nothing, outside: // the table is for a gateway, or for another subnet
		}
	}
	out := map[string]enrich.SubnetRoutes{}
	for _, r := range w.nodes[awsSubnet] {
		var tables []string
		by := ""
		switch own := with[r.node]; {
		case len(own) == 1:
			by = own[0].by
			for _, n := range own[0].to.nodes {
				tables = append(tables, w.tableKey(n))
			}
		case len(own) > 1 || perhaps[r.node] || anyOther:
			continue
		default:
			if vpc := w.named(r, "vpc_id", awsVPC); vpc.how == exactly {
				tables = []string{w.mains[vpc.nodes[0]]}
			}
		}
		if routes, ok := w.joined(tables); ok {
			routes.Association = by
			out[r.node] = routes
		}
	}
	return out
}

// joined returns the routes of a subnet that has one of the tables, which is
// usually just one. ok is false if they are not all known, or not the same.
func (w *wiring) joined(tables []string) (routes enrich.SubnetRoutes, ok bool) {
	same := func(a, b enrich.NATRoute) bool { return a.Gateway == b.Gateway }
	for i, key := range tables {
		t := w.tables[key]
		if t == nil || t.open {
			return routes, false
		}
		if i > 0 && !slices.EqualFunc(t.nats, routes.Gateways, same) {
			return routes, false
		}
		if i > 0 && !slices.EqualFunc(t.internet, routes.Internet, same) {
			routes.Internet = nil
		}
		if i == 0 {
			routes.Table, routes.Gateways, routes.Internet = t.node, t.nats, t.internet
		}
	}
	return routes, len(tables) > 0
}
