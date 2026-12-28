package relations

import (
	"math/big"
	"math/bits"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// AddVPCImpliedRelations is add_vpc_implied_relations of tfwrapper.py: every
// VPC gets a link to each subnet of its module whose range overlaps its own.
//
// Upstream quirk (KW-92): "module" is the first two dot-separated parts of the name, so
// all modules nested in one top-level module count as the same, and a module
// key that holds a dot is cut.
func AddVPCImpliedRelations(st *enrich.State) {
	vpcs, subnets := nodesOfType(st.Graph, "aws_vpc."), nodesOfType(st.Graph, "aws_subnet.")
	for _, vpc := range vpcs {
		vpcRange, ok := cidrNetwork(st.NodeMeta(vpc).Get("cidr_block"))
		if !ok {
			continue
		}
		links := st.Graph.Get(vpc)
		for _, subnet := range subnets {
			if topModule(vpc) != topModule(subnet) {
				continue
			}
			subnetRange, ok := cidrNetwork(st.NodeMeta(subnet).Get("cidr_block"))
			if ok && subnetRange.overlaps(vpcRange) {
				if st.Corrects(enrich.KW92) && inOtherVPC(st, subnet, vpc, vpcs) {
					st.MarkCorrected(enrich.KW92)
					continue
				}
				links.AppendNew(subnet)
			}
		}
	}
}

// inOtherVPC is the correction of KW-92: it reports whether a subnet says itself
// that it is in another VPC than one with the same range, by the id of the plan
// or, if that is not known yet, by its references.
func inOtherVPC(st *enrich.State, subnet, vpc string, vpcs []string) bool {
	planned := st.OriginalMeta
	if planned == nil { // while the base graph is made
		planned = st.Meta
	}
	id := func(node, key string) string {
		s, _ := planned.GetDict(node).GetStr(key)
		return s
	}
	if own, other := id(subnet, "vpc_id"), id(vpc, "id"); own != "" && other != "" {
		return own != other
	}
	named := func(node string) bool {
		return slices.ContainsFunc(st.References()[subnet], func(r enrich.TypedReference) bool {
			return !r.Data && r.Attribute == "vpc_id" && refersTo(r, node)
		})
	}
	return !named(vpc) && slices.ContainsFunc(vpcs, named)
}

// leaveOtherVPCs is the rest of the correction of KW-92: in a fresh plan ids are
// not known yet, and the base graph is made before there are references.
func leaveOtherVPCs(st *enrich.State) {
	if !st.Corrects(enrich.KW92) {
		return
	}
	vpcs := nodesOfType(st.Graph, "aws_vpc.")
	if len(vpcs) < 2 {
		return
	}
	for _, vpc := range vpcs {
		for _, node := range st.Graph.Get(vpc).Slice() {
			if graph.TypeOf(node) == "aws_subnet" && inOtherVPC(st, node, vpc, vpcs) {
				st.RemoveLink(vpc, node)
				st.MarkCorrected(enrich.KW92)
			}
		}
	}
}

// nodesOfType returns the nodes whose name without module path has a prefix.
func nodesOfType(g *graph.Graph, prefix string) []string {
	return slices.DeleteFunc(g.Keys(), func(n string) bool {
		return !strings.HasPrefix(graph.NoModuleName(n), prefix)
	})
}

// topModule is the idiom ".".join(name.split(".")[:2]) + "." for a node in a
// module, and "" for any other.
func topModule(name string) string {
	if !strings.HasPrefix(name, "module.") {
		return ""
	}
	parts := strings.Split(name, ".")
	return strings.Join(parts[:2], ".") + "."
}

// network is an ipaddress.IPv4Network or IPv6Network: a prefix whose address
// has no host bits. The address may have a zone, which only shows when printed.
type network struct {
	addr netip.Addr
	bits int
}

// cidrNetwork is _cidr_network: the network that a string describes. Only
// strings count, since a value that is not known yet is True, which ipaddress
// would read as the number 1.
func cidrNetwork(v graph.Value) (network, bool) {
	s, ok := v.(graph.Str)
	if !ok {
		return network{}, false
	}
	return parseNetwork(string(s))
}

// ipNetwork is ipaddress.ip_network(v, strict=False) for any value: a number is
// a single address, IPv4 if it is small enough.
func ipNetwork(v graph.Value) (network, bool) {
	var n big.Int
	switch v := v.(type) {
	case graph.Bool:
		if v {
			n.SetInt64(1)
		}
	case graph.Int:
		n.SetInt64(int64(v))
	case *graph.BigInt:
		n.Set(&v.Int)
	default:
		return parseNetwork(graph.PyStr(v))
	}
	size := 4
	if n.BitLen() > 32 {
		size = 16
	}
	if n.Sign() < 0 || n.BitLen() > 8*size {
		return network{}, false
	}
	addr, ok := netip.AddrFromSlice(n.FillBytes(make([]byte, size)))
	return network{addr, addr.BitLen()}, ok
}

// parseNetwork is ipaddress.ip_network(s, strict=False) for a string. Unlike
// netip.ParsePrefix it takes an address alone, host bits, zones, leading zeros
// in the prefix length, and for IPv4 a netmask or hostmask.
func parseNetwork(s string) (network, bool) {
	address, mask, hasMask := strings.Cut(s, "/")
	addr, err := netip.ParseAddr(address)
	if err != nil || strings.Contains(addr.Zone(), "%") {
		return network{}, false
	}
	size := addr.BitLen()
	if hasMask {
		n, ok := prefixLength(mask, size)
		if !ok && addr.Is4() {
			n, ok = maskLength(mask)
		}
		if !ok {
			return network{}, false
		}
		size = n
	}
	masked, err := addr.Prefix(size)
	if err != nil {
		return network{}, false
	}
	if masked.Addr() != addr.WithZone("") { // else the zone stays
		addr = masked.Addr()
	}
	return network{addr, size}, true
}

// prefixLength reads a decimal prefix length of at most limit.
func prefixLength(s string, limit int) (int, bool) {
	if s == "" || strings.Trim(s, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n <= limit
}

// maskLength reads an IPv4 netmask such as 255.255.0.0, or else a hostmask such
// as 0.0.255.255, and returns the prefix length it stands for.
func maskLength(s string) (int, bool) {
	addr, err := netip.ParseAddr(s)
	if err != nil || !addr.Is4() {
		return 0, false
	}
	octets := addr.As4()
	mask := uint32(octets[0])<<24 | uint32(octets[1])<<16 | uint32(octets[2])<<8 | uint32(octets[3])
	for _, m := range []uint32{mask, ^mask} {
		if ones := bits.LeadingZeros32(^m); m<<ones == 0 {
			return ones, true
		}
	}
	return 0, false
}

// overlaps is IPv4Network.overlaps and IPv6Network.overlaps. Networks of
// different versions never do.
func (n network) overlaps(o network) bool {
	if n.addr.BitLen() != o.addr.BitLen() {
		return false
	}
	shorter := min(n.bits, o.bits)
	a, errA := n.addr.Prefix(shorter)
	b, errB := o.addr.Prefix(shorter)
	return errA == nil && errB == nil && a == b
}

func (n network) String() string { return n.addr.String() + "/" + strconv.Itoa(n.bits) }
