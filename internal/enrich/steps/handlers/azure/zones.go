package azurehandlers

import (
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

// createVMZoneContainers is create_vm_zone_containers: the numbered machines of
// a subnet go into boxes for their zones.
//
// Upstream quirk (KW-29): the box is named after the zone only, so subnets with machines
// in the same zone share it (KW-29). Its name lacks the underscore that
// [createZoneContainers] uses, so a machine and a scale set in zone 1 get two
// boxes.
//
// Upstream quirk (KW-140): a zone that is only known after apply is the marker True, and
// its box is called zoneTrue.
func createVMZoneContainers(st *enrich.State, _ enrich.Env) {
	subnets := subnetsOf(st)
	var bySubnet graph.Map[*graph.Names]
	for vm := range st.Graph.All() {
		if !containsAny(vm, "azurerm_linux_virtual_machine", "azurerm_windows_virtual_machine", "azurerm_virtual_machine") ||
			!strings.Contains(vm, "~") || strings.Contains(vm, "scale_set") {
			continue
		}
		if subnet := firstHolding(st, subnets, vm); subnet != "" {
			bySubnet.SetDefault(subnet, graph.NewNames()).Append(vm)
		}
	}
	for subnet, vms := range bySubnet.All() {
		var byZone graph.Map[*graph.Names]
		for _, vm := range vms.All() {
			zone := hclMeta(st, vm).Get("zone")
			if !graph.Truthy(zone) {
				continue
			}
			name := zoneOf(vm, graph.PyStr(zone))
			if st.Corrects(enrich.KW140) && unknownZone(name) {
				st.MarkCorrected(enrich.KW140)
				if name, _ = st.OriginalMeta.GetDict(vm).GetStr("zone"); name == "" || unknownZone(name) {
					continue // it stays in its subnet
				}
			}
			byZone.SetDefault(name, graph.NewNames()).Append(vm)
		}
		for zone, members := range byZone.All() {
			box := zoneBox(st, "tv_azurerm_zone.zone", zone, subnet)
			if !st.Graph.Has(box) {
				st.Graph.SetLinks(box)
				meta := &graph.Dict{}
				meta.Set("zone_id", graph.Str(zone))
				meta.Set("type", graph.Str("tv_azurerm_zone"))
				handlers.SetMeta(st, box, meta)
			}
			for _, vm := range members.All() {
				st.RemoveLink(subnet, vm)
				st.Graph.Get(box).AppendNew(vm)
			}
			st.Graph.Get(subnet).AppendNew(box)
		}
	}
}

// unknownZone reports whether a zone is only known after apply, or what
// resolving its variables left of that.
func unknownZone(zone string) bool {
	return zone == "True" || strings.Contains(zone, "UNKNOWN") || strings.Contains(zone, "${") || strings.Contains(zone, "count.index")
}

// zoneBox returns the name of the box for a zone of a subnet. With the
// correction of KW-29 it has one form of name, and each subnet has a box of its
// own, numbered from the second on as for Google Cloud.
func zoneBox(st *enrich.State, prefix, zone, subnet string) string {
	if !st.Corrects(enrich.KW29) {
		return prefix + zone
	}
	const form = "tv_azurerm_zone.zone_"
	for n := 1; ; n++ {
		box := form + zone
		if n > 1 {
			box += "~" + strconv.Itoa(n)
		}
		if st.Graph.Get(subnet).Contains(box) || !st.Graph.Has(box) {
			if box != prefix+zone {
				st.MarkCorrected(enrich.KW29)
			}
			return box
		}
	}
}

// firstHolding returns the first subnet with a link to one of the nodes, or "".
func firstHolding(st *enrich.State, subnets []string, nodes ...string) string {
	for _, subnet := range subnets {
		if slices.ContainsFunc(nodes, st.Graph.Get(subnet).Contains) {
			return subnet
		}
	}
	return ""
}

// zoneOf returns the zone of a numbered machine, given its zone attribute, in
// which count.index stands for the machine's number less one.
//
// Upstream quirk (KW-140): every closing parenthesis is removed but only those opening
// ones that belong to tostring, so an expression with others does not parse; nor
// does one with a space after "${". What cannot be evaluated is the zone as it
// is, with the number filled in, so each machine gets a box of its own.
func zoneOf(vm, zone string) string {
	zone = strings.Trim(strings.Trim(zone, `"`), "'")
	if !strings.Contains(zone, "count.index") {
		return zone
	}
	number, ok := graph.PyInt(strings.Split(vm, "~")[1])
	if !ok {
		return zone
	}
	zone = strings.ReplaceAll(zone, "count.index", number.Sub(number, big.NewInt(1)).String())
	for _, wrapper := range []string{"${", "}", "tostring(", ")"} {
		zone = strings.ReplaceAll(zone, wrapper, "")
	}
	if v, ok := evalZoneArithmetic(zone); ok {
		return graph.PyStr(v)
	}
	return zone
}

// createZoneContainers is create_zone_containers: the numbered copies of a scale
// set or node pool go into boxes for its zones, inside its subnet, and their
// original is removed, its links passed on to the copies.
//
// Upstream quirk (KW-20): copies get zones in the order of their names as text, so ~10
// comes before ~2 (KW-20); those beyond the number of zones stay where they are.
//
// Upstream quirk (KW-140): without a subnet in the source nothing is done, and none is
// found for a resource in a module or with an index, see [subnetReference].
func createZoneContainers(st *enrich.State, _ enrich.Env) {
	subnets := subnetsOf(st)
	var byBase graph.Map[*graph.Names]
	for node := range st.Graph.All() {
		if strings.Contains(node, "~") && containsAny(node, "azurerm_linux_virtual_machine_scale_set",
			"azurerm_windows_virtual_machine_scale_set", "azurerm_virtual_machine_scale_set",
			"azurerm_kubernetes_cluster_node_pool") {
			byBase.SetDefault(beforeCopy(node), graph.NewNames()).Append(node)
		}
	}
	for base, instances := range byBase.All() {
		zones := zonesOf(st, base, instances.At(0))
		subnet := subnetReference(st, base)
		if subnet == "" && st.Corrects(enrich.KW140) {
			if subnet = firstHolding(st, subnets, instances.Slice()...); subnet != "" && len(zones) > 0 {
				st.MarkCorrected(enrich.KW140)
			}
		}
		if len(zones) == 0 || subnet == "" {
			continue
		}
		if !slices.Contains(subnets, subnet) {
			subnet = firstHolding(st, subnets, instances.Slice()...)
		}
		if subnet == "" {
			continue
		}
		copies := instances.Slice()
		st.SortNodes(copies)
		for i, node := range copies[:min(len(copies), len(zones))] {
			id := graph.PyStr(zones[i])
			box := zoneBox(st, "tv_azurerm_zone.zone_", id, subnet)
			if !st.Graph.Has(box) {
				st.Graph.SetLinks(box)
				meta := &graph.Dict{}
				meta.Set("zone_id", zones[i])
				meta.Set("name", graph.Str("Availability Zone "+id))
				handlers.SetMeta(st, box, meta)
			}
			st.Graph.Get(box).AppendNew(node)
			st.RemoveLink(subnet, node)
			st.Graph.Get(subnet).AppendNew(box)
		}
		if links, ok := st.Graph.Lookup(base); ok {
			passedOn := links.Slice()
			st.DeleteNode(base, true, false)
			for _, node := range instances.All() {
				st.Graph.Get(node).AppendNew(passedOn...)
			}
		}
	}
}

// zonesOf returns the zones attribute of a resource, from the source, the plan
// or its first copy, whichever has attributes at all. A text is read as a Python
// literal; what is not a list has no zones.
func zonesOf(st *enrich.State, base, firstCopy string) []graph.Value {
	meta := st.Meta.Get(base)
	if !graph.Truthy(meta) {
		meta = st.OriginalMeta.Get(base)
	}
	if !graph.Truthy(meta) {
		meta = st.Meta.Get(firstCopy)
	}
	if !graph.Truthy(meta) {
		return nil
	}
	zones := dictOf(meta).Get("zones")
	if text, ok := zones.(graph.Str); ok {
		v, isTuple, err := graph.LiteralEval(string(text))
		if err != nil || isTuple {
			return nil
		}
		zones = v
	}
	if list, ok := zones.(*graph.List); ok {
		return list.Items
	}
	return nil
}

// addressStart is the search \$?\{?([^.]+\.[^.}]+), which finds the type and
// name at the start of an expression.
var addressStart = regexp.MustCompile(`\$?\{?([^.]+\.[^.}]+)`)

// subnetReference returns the subnet that the source of a scale set or node pool
// names, or "".
//
// Upstream quirk (KW-140): the address is split at every dot, so for a resource in a
// module the type is "module", which no block has; and an index stays part of
// the name, which no block has either.
//
// Upstream quirk (KW-140): of a reference to a subnet in a module only "module.x" is left,
// which is no subnet, but enough for the subnet that holds a copy to be used.
func subnetReference(st *enrich.State, base string) string {
	parts := strings.Split(base, ".")
	if len(parts) < 2 || parts[1] == "" {
		return ""
	}
	kind, name := parts[0], parts[1]
	for _, blocks := range st.Resources.All() {
		list, ok := blocks.(*graph.List)
		if !ok {
			continue
		}
		for _, block := range list.Items {
			if !holds(block, kind) {
				continue
			}
			resources := dictOf(block).Get(kind)
			if !holds(resources, name) {
				continue
			}
			id := subnetID(kind, dictOf(dictOf(resources).Get(name)))
			if graph.Truthy(id) {
				if m := addressStart.FindStringSubmatch(graph.PyStr(id)); m != nil {
					return m[1]
				}
			}
			break // on to the next file
		}
	}
	return ""
}

// subnetID returns the attribute that names the subnet of a scale set or node
// pool.
func subnetID(kind string, body *graph.Dict) graph.Value {
	if strings.Contains(kind, "kubernetes_cluster_node_pool") {
		if id := body.Get("vnet_subnet_id"); graph.Truthy(id) {
			return id
		}
	}
	for _, key := range []string{"network_interface", "ip_configuration"} {
		list := body.GetList(key)
		if list == nil || len(list.Items) == 0 {
			return nil
		}
		body = dictOf(list.Items[0])
	}
	return body.Get("subnet_id")
}

// holds is text in v.
func holds(v graph.Value, text string) bool {
	switch v := v.(type) {
	case *graph.Dict:
		return v.Has(text)
	case *graph.List:
		return v.Contains(graph.Str(text))
	case graph.Str:
		return strings.Contains(string(v), text)
	}
	handlers.Raise("%s cannot be searched", graph.PyRepr(v))
	return false
}
