package gcphandlers

import (
	"context"
	"fmt"
	"math"
	"math/big"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

const (
	subnetType   = "google_compute_subnetwork"
	templateType = "google_compute_instance_template"
	groupType    = "google_compute_instance_group_manager"

	// processedKey marks, in the state, that the function has run.
	processedKey = "_gcp_igm_zones_processed"
)

// hasType is get_no_module_name(node).startswith(prefix).
func hasType(node, prefix string) bool { return strings.HasPrefix(graph.NoModuleName(node), prefix) }

// isType is hasType, or with the correction of KW-141 whether the node is of just
// that type.
func isType(st *enrich.State, node, kind string) bool {
	faithful := hasType(node, kind)
	if !st.Corrects(enrich.KW141) {
		return faithful
	}
	exact := graph.TypeOf(node) == kind || kind == templateType && graph.TypeOf(node) == "google_compute_region_instance_template" ||
		kind == groupType && graph.TypeOf(node) == "google_compute_region_instance_group_manager"
	if exact != faithful {
		st.MarkCorrected(enrich.KW141)
	}
	return exact
}

// linkIGMsToSubnetZones is gcp_link_igms_to_subnet_zones: an instance group
// manager goes into a zone box in the subnet of its instance template, along
// with as many made-up instances as its target_size says. Then it removes zone
// boxes that are in no subnet. It does all this once per state.
//
// Upstream quirk (KW-17): hidden holds types, but the managers' addresses are looked up
// in it, so hiding the type does not keep them out (KW-17).
//
// Upstream quirk (KW-141): types are compared as prefixes, so an IAM member of a subnet or
// of a template counts as one too.
func linkIGMsToSubnetZones(ctx context.Context, st *enrich.State, env enrich.Env) error {
	if graph.Truthy(st.Extras.Get(processedKey)) {
		return nil
	}
	if st.Extras == nil {
		st.Extras = &graph.Dict{}
	}
	st.Extras.Set(processedKey, graph.Bool(true))

	// From the graph before enrichment, since other handlers move templates
	original := st.OriginalGraph
	if original == nil {
		original = st.Graph
	}
	subnetOf := map[string]string{}
	for node, links := range original.All() {
		if !isType(st, node, subnetType) {
			continue
		}
		for _, link := range links.All() {
			if isType(st, link, templateType) {
				subnetOf[link] = node
			}
		}
	}
	hidden := map[string]bool{}
	for _, h := range st.HiddenTypes() {
		hidden[h] = true
	}
	for _, igm := range st.Graph.Keys() {
		if !isType(st, igm, groupType) || hidden[igm] {
			continue
		}
		template := ""
		for _, link := range st.Graph.Get(igm).All() {
			if isType(st, link, templateType) {
				template = link
				break
			}
		}
		subnet := subnetOf[template]
		if subnet == "" {
			continue
		}
		if !st.Graph.Has(subnet) {
			planOf(st, igm) // raises if it is no dict
			env.Warnf("handle_special_resources", "Skipping zone creation for IGM %s: subnet %s not found in graphdict. "+
				"This prevents FR-008a violation (zones without subnet parent)", igm, subnet)
			continue
		}
		if err := placeGroupManager(ctx, st, igm, template, subnet); err != nil {
			return err
		}
	}
	removeLooseZones(st)
	return nil
}

// planOf is tfdata.get("original_metadata", {}).get(node, {}).
func planOf(st *enrich.State, node string) *graph.Dict {
	v, ok := st.OriginalMeta.Lookup(node)
	if !ok {
		return nil
	}
	plan, ok := v.(*graph.Dict)
	if !ok {
		handlers.Raise("the attributes of %s are no dict", node)
	}
	return plan
}

// placeGroupManager puts a manager and its instances into a zone box of the
// subnet.
//
// Upstream quirk (KW-141): a box of the zone is found by the start of its name, so one of
// a zone whose name continues, as "..._1" does in "..._10", is taken for it, and
// counts when a new copy gets its number.
//
// Upstream quirk (KW-141): instances are named by base_instance_name only, so managers
// with the same one share their instances, which then are in several zones. A
// target_size that is only known after apply is the marker True, which makes one
// instance.
func placeGroupManager(ctx context.Context, st *enrich.State, igm, template, subnet string) error {
	plan := planOf(st, igm)
	zone := zoneIn(plan)
	box, found := boxName("tv_gcp_zone.", zone), false
	isBox := func(node string) bool {
		if !st.Corrects(enrich.KW141) {
			return strings.HasPrefix(node, box)
		}
		name, _, _ := strings.Cut(node, "~")
		if name != box && strings.HasPrefix(node, box) {
			st.MarkCorrected(enrich.KW141)
		}
		return name == box
	}
	for _, link := range st.Graph.Get(subnet).All() {
		if isBox(link) {
			box, found = link, true
			break
		}
	}
	if !found {
		copies := 0
		for node := range st.Graph.All() {
			if isBox(node) {
				copies++
			}
		}
		if copies > 0 {
			box = fmt.Sprintf("%s~%d", box, copies+1)
		}
	}
	if !st.Graph.Has(box) {
		st.Graph.SetLinks(box)
	}
	if !st.Meta.Has(box) {
		meta := &graph.Dict{}
		meta.Set("zone", zone)
		handlers.SetMeta(st, box, meta)
	}
	st.Graph.Get(subnet).AppendNew(box)
	st.Graph.Get(box).AppendNew(igm)

	name := "instance"
	if v, ok := plan.Lookup("base_instance_name"); ok {
		name = graph.PyStr(v)
	}
	size := targetSize(plan.Get("target_size"))
	first := int64(1)
	if st.Corrects(enrich.KW141) {
		// Instances of another manager with the same base name are others.
		for st.Graph.Has(fmt.Sprintf("google_compute_instance.%s~%d", name, first)) {
			first++
			st.MarkCorrected(enrich.KW141)
		}
	}
	for i := first; i-first < size; i++ {
		if err := ctx.Err(); err != nil { // the size is whatever the plan says
			return err
		}
		vm := fmt.Sprintf("google_compute_instance.%s~%d", name, i)
		if !st.Graph.Has(vm) {
			st.Graph.SetLinks(vm)
		}
		if !st.Meta.Has(vm) {
			meta := &graph.Dict{}
			meta.Set("zone", zone)
			meta.Set("synthetic", graph.Bool(true))
			meta.Set("instance_template", graph.Str(template))
			handlers.SetMeta(st, vm, meta)
		}
		st.Graph.Get(box).AppendNew(vm)
		st.Graph.Get(igm).AppendNew(vm)
	}
	return nil
}

// targetSize is int(v), or 0 where Python raises a ValueError or TypeError.
func targetSize(v graph.Value) int64 {
	n := &big.Int{}
	switch v := v.(type) {
	case graph.Bool:
		if v {
			return 1
		}
	case graph.Int:
		return int64(v)
	case *graph.BigInt:
		n = &v.Int
	case graph.Float:
		if math.IsInf(float64(v), 0) {
			handlers.Raise("cannot convert float infinity to integer")
		}
		if !math.IsNaN(float64(v)) {
			big.NewFloat(float64(v)).Int(n)
		}
	case graph.Str:
		if parsed, ok := graph.PyInt(string(v)); ok {
			n = parsed
		}
	}
	switch {
	case n.IsInt64():
		return n.Int64()
	case n.Sign() < 0:
		return 0
	default:
		return math.MaxInt64 // never reached: one node each
	}
}

// removeLooseZones deletes the zone boxes that no subnet points at, whoever made
// them.
func removeLooseZones(st *enrich.State) {
	for _, zone := range st.Graph.Keys() {
		if !strings.HasPrefix(zone, "tv_gcp_zone.") {
			continue
		}
		inSubnet := false
		for node, links := range st.Graph.All() {
			if hasType(node, subnetType) && links.Contains(zone) {
				inSubnet = true
				break
			}
		}
		if !inSubnet {
			st.DeleteNode(zone, true, true)
		}
	}
}
