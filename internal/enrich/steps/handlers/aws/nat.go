package awshandlers

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

var firstKey = regexp.MustCompile(`\["([^"]+)"\]`)

// subnetModuleKey is _subnet_module_key: the first for_each key in the name.
func subnetModuleKey(subnet string) string {
	if m := firstKey.FindStringSubmatch(subnet); m != nil {
		return m[1]
	}
	return ""
}

// publicSubnetIDs is _collect_public_subnet_ids: the ids of the subnets whose
// route table sends 0.0.0.0/0 to an internet gateway.
func publicSubnetIDs(st *enrich.State) map[string]bool {
	nodes := metadataNodes(st)
	tables := map[string]bool{}
	isDefaultToIGW := func(destination, gateway graph.Value) bool {
		id, ok := gateway.(graph.Str)
		return destination == graph.Str("0.0.0.0/0") && ok && strings.HasPrefix(string(id), "igw-")
	}
	for _, node := range nodes {
		if hasType(node, "aws_route_table.") || strings.Contains(graph.NoModuleName(node), "aws_route_table.this") {
			routes, isList := merged(st, node, "route").(*graph.List)
			id, isText := merged(st, node, "id").(graph.Str)
			if strings.Contains(node, "association") || !isList || !isText {
				continue
			}
			for _, item := range routes.Items {
				route, ok := item.(*graph.Dict)
				if !ok {
					continue
				}
				destination := route.Get("cidr_block")
				if !graph.Truthy(destination) {
					destination = route.Get("destination_cidr_block")
				}
				if isDefaultToIGW(destination, route.Get("gateway_id")) {
					tables[string(id)] = true
				}
			}
		}
	}
	for _, node := range nodes {
		if strings.Contains(node, "aws_route.") && !strings.Contains(node, "table") &&
			isDefaultToIGW(merged(st, node, "destination_cidr_block"), merged(st, node, "gateway_id")) {
			if id, ok := merged(st, node, "route_table_id").(graph.Str); ok {
				tables[string(id)] = true
			}
		}
	}
	if len(tables) == 0 {
		return nil
	}
	public := map[string]bool{}
	for _, node := range nodes {
		if !strings.Contains(graph.NoModuleName(node), "aws_route_table_association") {
			continue
		}
		table, _ := asKey(merged(st, node, "route_table_id"))
		if id, ok := merged(st, node, "subnet_id").(graph.Str); ok && tables[table] {
			public[string(id)] = true
		}
	}
	return public
}

// isPublicSubnet is _is_public_subnet: by its routes, else by its own setting,
// else by what it is called.
func isPublicSubnet(st *enrich.State, subnet string, publicIDs map[string]bool) bool {
	if id, ok := asKey(merged(st, subnet, "id")); ok && publicIDs[id] {
		return true
	}
	if merged(st, subnet, "map_public_ip_on_launch") == graph.Bool(true) {
		return true
	}
	if tags, ok := merged(st, subnet, "tags").(*graph.Dict); ok {
		tag := func(key string) string {
			if v, ok := tags.Lookup(key); ok {
				return strings.ToLower(graph.PyStr(v))
			}
			return ""
		}
		if tier := tag("tier"); tier == "pub" || tier == "public" {
			return true
		}
		if name := tag("Name"); strings.Contains(name, "-pub") || strings.Contains(name, "public") {
			return true
		}
	}
	return strings.HasPrefix(strings.ToLower(subnetModuleKey(subnet)), "pub")
}

// placeRegionalNATGateways is place_regional_nat_gateways: a NAT gateway with
// availability_mode "regional" gets a copy in a public subnet of each zone it
// has an address in.
//
// Upstream quirk (KW-128): copies are numbered by the place of the zone in the list of
// addresses, so numbers are missing where a zone has no public subnet.
func placeRegionalNATGateways(st *enrich.State, _ enrich.Env) {
	var gateways []string
	for _, node := range keysContaining(st, "aws_nat_gateway") {
		if !strings.Contains(node, "~") {
			gateways = append(gateways, node)
		}
	}
	if len(gateways) == 0 {
		return
	}
	publicIDs := publicSubnetIDs(st)
	subnetsIn := map[string][]string{}
	for node := range st.Graph.All() {
		if hasType(node, "aws_subnet.") {
			if zone, ok := merged(st, node, "availability_zone_id").(graph.Str); ok && zone != "" {
				subnetsIn[string(zone)] = append(subnetsIn[string(zone)], node)
			}
		}
	}
	view := planFirst(st)
	for _, nat := range gateways {
		if view(nat, "availability_mode") != graph.Str("regional") {
			continue
		}
		addresses, ok := view(nat, "regional_nat_gateway_address").(*graph.List)
		if !ok {
			continue
		}
		links := st.Graph.Get(nat).Slice()
		placed := 0
		for i, item := range addresses.Items {
			address, _ := item.(*graph.Dict)
			zone, _ := address.GetStr("availability_zone_id")
			for _, subnet := range subnetsIn[zone] {
				if isPublicSubnet(st, subnet, publicIDs) {
					number := i + 1
					if placed++; placed != number && st.Corrects(enrich.KW128) {
						number = placed
						st.MarkCorrected(enrich.KW128)
					}
					numbered := fmt.Sprintf("%s~%d", nat, number)
					copyNode(st, nat, numbered, links)
					handlers.Links(st, subnet).AppendNew(numbered)
					break
				}
			}
		}
		// Any copy that exists will do, also one from before
		var copies []string
		for i := range addresses.Items {
			if numbered := fmt.Sprintf("%s~%d", nat, i+1); st.Graph.Has(numbered) {
				copies = append(copies, numbered)
			}
		}
		if len(copies) == 0 {
			continue
		}
		for _, links := range st.Graph.All() {
			if links.Remove(nat) {
				links.AppendNew(copies...)
			}
		}
		st.DeleteNode(nat, false, false)
	}
}
