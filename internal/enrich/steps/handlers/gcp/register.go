package gcphandlers

import (
	"context"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

const provider = "gcp"

// Register adds the GCP functions to a registry: those that handler entries name
// today, and the others that they could name upstream, which are all public
// functions that take the state and return it.
func Register(reg handlers.Registry) {
	reg.RegisterSteps(provider, handleSpecialCases, matchResources)
	reg.RegisterGenerator(provider, "generate_region_node_name", generateRegionNodeName)
	reg.RegisterGenerator(provider, "generate_zone_node_name", generateZoneNodeName)
	reg.Register(provider, "handle_special_cases", handleSpecialCases)
	reg.Register(provider, "match_resources", matchResources)
	reg.Register(provider, "gcp_link_igms_to_subnet_zones", linkIGMsToSubnetZones)
}

// handleSpecialCases is step 3 for GCP: it removes the links from every node
// whose name contains a type of the disconnect list.
//
// Upstream quirk (KW-32): the later steps find the same links again in the attributes
// (KW-32).
func handleSpecialCases(_ context.Context, st *enrich.State, env enrich.Env) error {
	for node := range st.Graph.All() {
		for _, d := range env.Rules.Tables.DisconnectList {
			if strings.Contains(node, d) {
				st.Graph.SetLinks(node)
			}
		}
	}
	return nil
}

// matchResources is step 16 for GCP, which does nothing upstream.
func matchResources(_ context.Context, st *enrich.State, _ enrich.Env) error {
	if st.Corrects(enrich.KW30) {
		splitLoadBalancers(st)
	}
	return nil
}

// generateRegionNodeName names the region box of a resource by its region, or
// else its location.
//
// Upstream quirk (KW-142): a zonal cluster's location is a zone, which then names a
// region box; and a region only known after apply is the marker True.
func generateRegionNodeName(_ string, meta *graph.Dict) string {
	for _, key := range []string{"region", "location"} {
		if v := meta.Get(key); graph.Truthy(v) {
			return boxName("tv_gcp_region.", v)
		}
	}
	return "tv_gcp_region.unknown_region"
}

// generateZoneNodeName names the zone box of an instance.
//
// Upstream quirk (KW-142): unlike the region, a zone that is there but empty is used as
// it is, so a null gives "tv_gcp_zone.None".
func generateZoneNodeName(_ string, meta *graph.Dict) string {
	return boxName("tv_gcp_zone.", zoneIn(meta))
}

// zoneIn is meta.get("zone", "unknown-zone").
func zoneIn(meta *graph.Dict) graph.Value {
	if zone, ok := meta.Lookup("zone"); ok {
		return zone
	}
	return graph.Str("unknown-zone")
}

func boxName(prefix string, place graph.Value) string {
	return prefix + strings.ReplaceAll(graph.PyStr(place), "-", "_")
}
