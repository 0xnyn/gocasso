package azurehandlers

import (
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

// handleVNet is azure_handle_vnet: it puts each subnet into the network that its
// virtual_network_name refers to, and takes it out of everything that is not a
// network.
//
// Upstream quirk (KW-138): gateways and peerings, whose types also contain
// azurerm_virtual_network, count as networks when the subnet looks for one, but
// not when it is taken out of others.
func handleVNet(st *enrich.State, _ enrich.Env) {
	vnets := keysContaining(st, "azurerm_virtual_network")
	subnets := subnetsOf(st)
	for _, vnet := range vnets {
		for _, subnet := range subnets {
			v := st.Meta.Get(subnet)
			if !graph.Truthy(v) || !nodeMatches(st, vnet, getOr(dictOf(v), "virtual_network_name")) {
				continue
			}
			handlers.Links(st, vnet).AppendNew(subnet)
			for _, parent := range st.Parents(subnet, enrich.KW10) {
				if parent != vnet && graph.TypeOf(parent) != "azurerm_virtual_network" {
					st.RemoveLink(parent, subnet)
				}
			}
		}
	}
}

// handleNSG is azure_handle_nsg: a security group becomes the badge of the
// subnet that points at it and of the network interfaces that it points at. The
// last one found counts.
func handleNSG(st *enrich.State, _ enrich.Env) {
	const nsg = "azurerm_network_security_group"
	badge := func(node, group string) {
		if st.Badges == nil {
			st.Badges = &graph.Dict{}
		}
		st.Badges.Set(node, graph.Str(group))
	}
	for node, links := range st.Graph.All() {
		kind := typeOf(node)
		for _, target := range links.All() {
			targetKind := typeOf(target)
			switch {
			case kind == "azurerm_subnet" && targetKind == nsg:
				badge(node, target)
			case kind == nsg && targetKind == "azurerm_network_interface":
				badge(target, node)
			}
		}
	}
}

// vnetContaining is _vnet_containing: the network that holds the most of the
// subnets, the first of several, or "".
func vnetContaining(st *enrich.State, subnets []string) string {
	best, bestScore := "", 0
	for _, vnet := range keysContaining(st, "azurerm_virtual_network.") {
		if containsAny(vnet, "peering", "gateway") {
			continue
		}
		score := 0
		for _, subnet := range subnets {
			if st.Graph.Get(vnet).Contains(subnet) {
				score++
			}
		}
		if score > bestScore {
			best, bestScore = vnet, score
		}
	}
	return best
}

// placeVMsInSubnets is place_vms_in_subnets: a machine goes into the subnet that
// holds its network interfaces, or, if several do, into their network. Then
// interfaces that have numbered copies leave their subnets.
//
// Upstream quirk (KW-138): scale sets and machine extensions contain the types of
// machines in theirs and are placed like them.
//
// Upstream quirk (KW-19): numbered copies are found by the last part of the interface's
// name anywhere in theirs, so "nic" leaves its subnet because of "nic2~1", and
// the name of an interface with a dotted for_each key is the tail of the key
// (KW-19).
func placeVMsInSubnets(st *enrich.State, _ enrich.Env) {
	const nic = "azurerm_network_interface"
	subnets := subnetsOf(st)
	var vms []string
	for _, kind := range []string{
		"azurerm_virtual_machine", "azurerm_linux_virtual_machine", "azurerm_windows_virtual_machine",
		"azurerm_virtual_machine_appliance", // handle_variants makes these
	} {
		for _, vm := range keysContaining(st, kind) {
			if !slices.Contains(vms, vm) {
				vms = append(vms, vm)
			}
		}
	}

	var homes graph.Map[*graph.Names]
	for _, subnet := range subnets {
		for _, link := range st.Graph.Get(subnet).All() {
			if !strings.Contains(link, nic) {
				continue
			}
			for _, vm := range vms {
				if nodeMatches(st, link, graph.Str(searchText(st, vm, "network_interface_ids"))) {
					homes.SetDefault(vm, graph.NewNames()).AppendNew(subnet)
				}
			}
		}
	}
	for vm, home := range homes.All() {
		if home.Len() == 1 {
			st.Graph.Get(home.At(0)).AppendNew(vm)
		} else if vnet := vnetContaining(st, home.Slice()); vnet != "" {
			st.Graph.Get(vnet).AppendNew(vm)
		}
	}

	var copies []string
	for _, node := range keysContaining(st, nic) {
		if strings.Contains(node, "~") {
			copies = append(copies, node)
		}
	}
	for _, subnet := range subnets {
		for _, child := range st.Graph.Get(subnet).Slice() {
			if !strings.Contains(child, nic) || containsAny(child, "~", "association") {
				continue
			}
			name := "" // without a dot, any copy will do
			if dot := strings.LastIndex(child, "."); dot >= 0 {
				name = child[dot+1:]
			}
			if st.Corrects(enrich.KW19) {
				if slices.ContainsFunc(copies, func(c string) bool { return beforeCopy(c) == child }) {
					st.RemoveLink(subnet, child)
				} else if slices.ContainsFunc(copies, func(c string) bool { return strings.Contains(c, name) }) {
					st.MarkCorrected(enrich.KW19)
				}
				continue
			}
			if slices.ContainsFunc(copies, func(c string) bool { return strings.Contains(c, name) }) {
				st.RemoveLink(subnet, child)
			}
		}
	}
}
