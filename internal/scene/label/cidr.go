package label

import (
	"math/bits"
	"net/netip"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

const vpcRange = "aws_vpc_ipv4_cidr_block_association"

// CIDR is get_cidr_label: the address ranges of a network, or "". An
// annotation comes first, then the plan, then the node's metadata.
func (l *Labeler) CIDR(node string) string {
	typ := graph.TypeOf(node)
	attr := ""
	for _, p := range l.common.CIDRAttributes {
		if p.Key == typ {
			attr = p.Value
		}
	}
	if attr == "" {
		return ""
	}
	value := l.rangeOf(node, attr)
	if value == "" || typ != "aws_vpc" {
		return value
	}
	for _, child := range l.st.Graph.Get(node).All() {
		if graph.TypeOf(child) == vpcRange {
			if extra := l.rangeOf(child, "cidr_block"); extra != "" {
				value += ", " + extra
			}
		}
	}
	return value
}

func (l *Labeler) rangeOf(node, attr string) string {
	if text := cidrText(l.annotated(node, attr)); text != "" {
		return text
	}
	for _, view := range []*graph.Dict{l.st.OriginalMeta, l.st.Meta} {
		if text := cidrText(view.GetDict(node).Get(attr)); text != "" {
			return text
		}
	}
	return ""
}

func cidrText(v graph.Value) string {
	values := []graph.Value{v}
	if list, ok := v.(*graph.List); ok {
		values = list.Items
	}
	var found []string
	for _, v := range values {
		if s, ok := v.(graph.Str); ok {
			if text := graph.PyStrip(string(s)); isNetwork(text) {
				found = append(found, text)
			}
		}
	}
	return strings.Join(found, ", ")
}

// isNetwork is whether ipaddress.ip_network(s, strict=False) accepts a text
// with a slash: an address and a prefix length, netmask or host mask.
func isNetwork(s string) bool {
	addr, mask, ok := strings.Cut(s, "/")
	if !ok {
		return false
	}
	ip, err := netip.ParseAddr(addr)
	if err != nil || ip.Is4In6() && strings.Contains(addr, "%") {
		return false
	}
	if n, err := strconv.ParseUint(mask, 10, 16); err == nil {
		return int(n) <= ip.BitLen()
	}
	m, err := netip.ParseAddr(mask)
	if err != nil || !ip.Is4() || !m.Is4() {
		return false
	}
	b := m.As4()
	v := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
	return bits.LeadingZeros32(^v)+bits.TrailingZeros32(v) == 32 || bits.LeadingZeros32(v)+bits.TrailingZeros32(^v) == 32 || v == 0
}
