package enrich

import "github.com/0xnyn/gocasso/internal/graph"

// SubnetRoutes says which NAT gateways the route table of a subnet leads to, as
// far as the plan says. Names are those of the base graph.
type SubnetRoutes struct {
	// Table is the route table, or "" for the main one that AWS makes with a
	// network and that no resource manages.
	Table string
	// Association is what gives the subnet its table, or "" if it has the main one.
	Association string
	// Gateways are the NAT gateways that it has routes to. If there are none, what
	// is in the subnet uses none.
	Gateways []NATRoute
	// Internet are the internet gateways that it certainly has routes to. One that
	// cannot be told is not in it, so if there are none, nothing follows.
	Internet []NATRoute
}

// NATRoute is a route to a NAT gateway, or in Internet to an internet gateway.
type NATRoute struct {
	Gateway string
	Route   string // the aws_route, or "" for a route block of the table
}

// SetSubnetRoutes keeps the routes of the subnets for which they can be told.
// Subnets that are not in it have routes that are not known.
func (s *State) SetSubnetRoutes(routes map[string]SubnetRoutes) {
	s.corrections.routes = map[string]SubnetRoutes{}
	for subnet, r := range routes {
		s.corrections.routes[SameInstance(subnet)] = r
	}
}

// RoutesOfSubnet returns the routes of a subnet, by any name that a step gave
// it, and whether they are known.
func (s *State) RoutesOfSubnet(subnet string) (SubnetRoutes, bool) {
	r, ok := s.corrections.routes[SameInstance(subnet)]
	return r, ok
}

// SubnetRoutes returns what [State.SetSubnetRoutes] was given. It is not to be
// changed.
func (s *State) SubnetRoutes() map[string]SubnetRoutes { return s.corrections.routes }

// SameInstance returns a name that all copies of a resource instance share: the
// address without a copy number.
func SameInstance(node string) string {
	a, err := graph.ParseAddress(node)
	if err != nil {
		return node
	}
	return instance(a)
}

// Rename returns the routes with other names of the resources.
func (r SubnetRoutes) Rename(name func(string) string) SubnetRoutes {
	named := func(n string) string {
		if n == "" {
			return ""
		}
		return name(n)
	}
	out := SubnetRoutes{Table: named(r.Table), Association: named(r.Association)}
	for _, g := range r.Gateways {
		out.Gateways = append(out.Gateways, NATRoute{Gateway: named(g.Gateway), Route: named(g.Route)})
	}
	for _, g := range r.Internet {
		out.Internet = append(out.Internet, NATRoute{Gateway: named(g.Gateway), Route: named(g.Route)})
	}
	return out
}

// renameRoutes changes the names in all routes, without touching a map that
// another state may share.
func (s *State) renameRoutes(name func(string) string) {
	if s.corrections.routes == nil {
		return
	}
	renamed := map[string]SubnetRoutes{}
	for subnet, r := range s.corrections.routes {
		renamed[name(subnet)] = r.Rename(name)
	}
	s.corrections.routes = renamed
}

// Link is a pair of nodes, from the one that points to its target.
type Link struct{ From, To string }

// SetLinkReasons records why links were made outside of the steps, for
// explanations.
func (s *State) SetLinkReasons(reasons map[Link]string) { s.corrections.reasons = reasons }

// LinkReason returns what [State.SetLinkReasons] was given, or "".
func (s *State) LinkReason(from, to string) string { return s.corrections.reasons[Link{from, to}] }
