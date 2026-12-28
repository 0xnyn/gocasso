package gcphandlers

import (
	"slices"
	"strconv"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

const (
	balancerType = "tv_gcp_load_balancer"
	oneBalancer  = balancerType + ".http_load_balancer"
)

// splitLoadBalancers is the correction of KW-30: each load balancer has a box of
// its own, with the parts that links connect. Parts that belong to none, such
// as an address for something else, are in no such box.
//
// Upstream quirk (KW-30): the handler entry puts the parts of all load balancers
// into one box.
func splitLoadBalancers(st *enrich.State) {
	box, ok := st.Graph.Lookup(oneBalancer)
	if !ok {
		return
	}
	var balancers [][]string
	var loose []string
	seen := map[string]bool{}
	members := box.Slice()
	slices.Sort(members)
	for _, start := range members {
		if seen[start] {
			continue
		}
		seen[start] = true
		parts := []string{start}
		for i := 0; i < len(parts); i++ {
			for _, m := range members {
				if !seen[m] && (st.Graph.Get(parts[i]).Contains(m) || st.Graph.Get(m).Contains(parts[i])) {
					seen[m] = true
					parts = append(parts, m)
				}
			}
		}
		if slices.ContainsFunc(parts, func(p string) bool {
			kind := graph.TypeOf(p)
			return kind != "google_compute_global_address" && kind != "google_compute_health_check" && kind != "google_compute_http_health_check"
		}) {
			balancers = append(balancers, parts)
		} else {
			loose = append(loose, parts...)
		}
	}
	if len(balancers) == 0 || len(balancers) == 1 && len(loose) == 0 {
		return
	}
	st.MarkCorrected(enrich.KW30)
	for _, part := range loose {
		box.Remove(part)
	}
	if len(balancers) == 1 {
		return
	}
	st.DeleteNode(oneBalancer, true, true)
	for _, parts := range balancers {
		name := balancerName(parts)
		for n := 2; st.Graph.Has(name); n++ {
			name = balancerName(parts) + "_" + strconv.Itoa(n)
		}
		handlers.CreateGroupNode(st, name, parts, nil)
	}
}

// balancerName names the box of a load balancer after its forwarding rule, or
// another part if it has none, and the module that this is in.
func balancerName(parts []string) string {
	for _, kind := range []string{
		"google_compute_global_forwarding_rule", "google_compute_target_https_proxy", "google_compute_target_http_proxy",
		"google_compute_url_map", "google_compute_backend_service", "google_compute_region_backend_service", "google_compute_target_pool",
	} {
		for _, part := range parts {
			a, err := graph.ParseAddress(part)
			if err != nil || a.Type != kind {
				continue
			}
			name := a.Name
			if n := len(a.Module); n > 0 {
				name = a.Module[n-1].Name + "_" + name
			}
			return balancerType + "." + name
		}
	}
	return oneBalancer
}
